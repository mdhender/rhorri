// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package combat implements Olympia: TAG's combat resolver, auto-attacks,
// prisoner capture, pillaging, garrisons, taxation, character death, Hades
// reformation, ship sinking, and building collapse (olympia/combat.c, garr.c,
// kill.c, hades.c).
package combat

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Combat item and skill IDs (olympia/oly.h, internal/catalog).
const (
	ItemPeasant        id.EntityID = 10
	ItemWorker         id.EntityID = 11
	ItemSoldier        id.EntityID = 12
	ItemArcher         id.EntityID = 13
	ItemKnight         id.EntityID = 14
	ItemEliteGuard     id.EntityID = 15
	ItemPikeman        id.EntityID = 16
	ItemBlessedSoldier id.EntityID = 17
	ItemSwordsman      id.EntityID = 20
	ItemEliteArcher    id.EntityID = 22
	ItemPirate         id.EntityID = 24
	ItemSkirmisher     id.EntityID = 36
	ItemHvyFoot        id.EntityID = 37
	ItemHorseArcher    id.EntityID = 41
	ItemCavalier       id.EntityID = 43
	ItemWarmount       id.EntityID = 53
	ItemBatteringRam   id.EntityID = 60
	ItemCatapult       id.EntityID = 61
	ItemSiegeTower     id.EntityID = 62
	ItemCentaur        id.EntityID = 271

	SkillControlBattle       id.EntityID = 1107
	SkillAttackTactics       id.EntityID = 1131
	SkillDefenseTactics      id.EntityID = 1132
	SkillUseBeasts           id.EntityID = 1195
	SkillBrewFiery           id.EntityID = 1591
	SkillLightningBolt       id.EntityID = 2840
	SkillForeseeDefense      id.EntityID = 2940
	SkillDrainMana           id.EntityID = 3039
	SkillRaiseSoldiers       id.EntityID = 3236
	SkillFireball            id.EntityID = 3332
	SkillPersonalFTTD        id.EntityID = 3403
	SkillAvoidWounds         id.EntityID = 3480
	SkillExtraAttacks        id.EntityID = 3485
	SkillExtraMissileAttacks id.EntityID = 3486
	SkillUncannyAccuracy     id.EntityID = 3489
	SkillBlindingSpeed       id.EntityID = 3490

	useKeyFieryPotion = 17
)

// TAG combat constants (olympia/oly3.h).
const (
	DefaultControlled    = 10
	GarrisonControlled   = 20
	DefenderControlBonus = 20
	TacticsFactor        = 0.02
	TacticsLimit         = 2.0
	CityDefenseBonus     = 1.25
	ForestDefenseBonus   = 1.50
	MountainDefenseBonus = 2.00
	SwampDefenseBonus    = 0.75
	ShipFortsProtect     = 10

	maxCombatRounds = 500
)

// Phase identifies the combat attack phase within a round.
type Phase int

const (
	PhaseSpecial Phase = 1
	PhaseMissile Phase = 2
	PhaseMelee   Phase = 3
	PhaseUncanny Phase = 4
)

// Outcome is the result of a battle.
type Outcome int

const (
	OutcomeTie Outcome = iota
	OutcomeAttackerWon
	OutcomeDefenderWon
	OutcomeNoCombat
)

// String returns a human-readable outcome label.
func (o Outcome) String() string {
	switch o {
	case OutcomeAttackerWon:
		return "attacker_won"
	case OutcomeDefenderWon:
		return "defender_won"
	case OutcomeTie:
		return "tie"
	case OutcomeNoCombat:
		return "no_combat"
	default:
		return "unknown"
	}
}

// Fighter represents a single slot on one side of a battle: either a
// fortification, a noble, or a group of fighting men/beasts belonging to a
// noble (struct fight in olympia/combat.c).
type Fighter struct {
	Unit      id.EntityID
	IsFort    bool
	IsNoble   bool
	Item      id.EntityID // non-zero for troop/beast/siege slots
	SavNum    int         // starting count, noble health, or fort remaining HP
	Num       int         // current count (0/1 for nobles, remaining HP for forts)
	TmpNum    int         // hits accumulated during current phase
	TmpNum2   int         // temporarily raised soldiers (returned to dead after battle)
	NewHealth int         // noble's health after wounds
	Attack    int
	Defense   int
	Missile   int
	Behind    int
	Protects  int // index of protected fighter in side slice (-1 if none)
	NProt     int // number of active fighter slots protecting this slot
	Ally      bool
	Inside    bool
	Prisoner  bool
	SeizeSlot bool
}

// BattleContext holds per-battle environmental state (replacing combat.c's
// file-scope static globals).
type BattleContext struct {
	Engine       *sim.Engine
	World        *world.World
	DefLoc       id.EntityID
	Swampy       bool
	Sea          bool
	Rain         bool
	Wind         bool
	Round        int
	DefendersRef []*Fighter
}

// Register attaches all combat commands and lifecycle hooks to e.
func Register(e *sim.Engine) {
	e.Register(sim.CommandSpec{
		Name:     "attack",
		Priority: 3,
		Start:    cmdAttackStart,
		Finish:   cmdAttackFinish,
	})
	e.Register(sim.CommandSpec{
		Name:     "break",
		Priority: 0,
		Start:    cmdBreak,
	})
	e.Register(sim.CommandSpec{
		Name:     "pbreak",
		Priority: 0,
		Start:    cmdPersonalBreak,
	})
	e.Register(sim.CommandSpec{
		Name:     "execute",
		Priority: 0,
		Start:    cmdExecute,
	})
	e.Register(sim.CommandSpec{
		Name:     "pillage",
		Priority: 3,
		Poll:     true,
		Start:    cmdPillageStart,
		Finish:   cmdPillageFinish,
	})
	e.OnAutoAttack(checkAllAutoAttacks)
	e.AttackTarget = func(attacker, target id.EntityID, seizeSlot bool) bool {
		return RegularCombat(e, attacker, target, seizeSlot, attacker) == OutcomeAttackerWon
	}
	registerGarrisonSubsystem(e)
	registerDeathSubsystem(e)
}

func cmdBreak(ctx *sim.Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "break_error", "BREAK requires a percentage (0-100).", nil)
		return 0, false
	}
	pct, err := strconv.Atoi(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "break_error", fmt.Sprintf("Invalid break point %q.", ctx.Args[0]), nil)
		return 0, false
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	if ent, ok := ctx.World.Get(ctx.Who); ok && ent.Char != nil {
		ent.Char.BreakPoint = pct
	}
	ctx.Engine.Emit(ctx.Who, model.EventOrder, "break_set",
		fmt.Sprintf("Break point set to %d%%.", pct),
		map[string]any{"break_point": pct})
	return 0, true
}

func cmdPersonalBreak(ctx *sim.Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "pbreak_error", "PBREAK requires a percentage (0-100).", nil)
		return 0, false
	}
	pct, err := strconv.Atoi(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "pbreak_error", fmt.Sprintf("Invalid personal break point %q.", ctx.Args[0]), nil)
		return 0, false
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	if ent, ok := ctx.World.Get(ctx.Who); ok && ent.Char != nil {
		ent.Char.PersonalBreakPoint = pct
	}
	ctx.Engine.Emit(ctx.Who, model.EventOrder, "pbreak_set",
		fmt.Sprintf("Personal break point set to %d%%.", pct),
		map[string]any{"personal_break_point": pct})
	return 0, true
}

func cmdAttackStart(ctx *sim.Context) (int, bool) {
	w := ctx.World
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "attack_error", "ATTACK requires a target.", nil)
		return 0, false
	}
	if inSafeHaven(w, ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "attack_safe", "Combat is not permitted in safe havens.", nil)
		return 0, false
	}
	if w.StackLeader(ctx.Who) != ctx.Who {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "attack_not_leader", "Only the stack leader may initiate combat.", nil)
		return 0, false
	}

	targetID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "attack_error", fmt.Sprintf("Invalid attack target %q.", ctx.Args[0]), nil)
		return 0, false
	}

	target, ok := selectTarget(ctx.Engine, ctx.Who, targetID)
	if !ok {
		return 0, false
	}

	attacker := selectAttacker(w, ctx.Who, target)
	targWho := resolveTargetLeader(w, target)
	if targWho != id.Zero && w.Player(ctx.Who) != id.Zero && w.Player(ctx.Who) == w.Player(targWho) {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "attack_same_faction",
			"Units in the same faction may not engage in combat.", nil)
		return 0, false
	}

	seizeSlot := true
	if len(ctx.Args) >= 2 {
		if flag, err := strconv.Atoi(ctx.Args[1]); err == nil && flag != 0 {
			seizeSlot = false
		}
	}

	RegularCombat(ctx.Engine, attacker, target, seizeSlot, ctx.Who)
	return 1, true
}

func cmdAttackFinish(_ *sim.Context) (bool, bool) {
	return true, true
}

func inSafeHaven(w *world.World, who id.EntityID) bool {
	sub := w.Subloc(who)
	if se, ok := w.Get(sub); ok && se.Subloc != nil && se.Subloc.Safe {
		return true
	}
	prov := w.Province(who)
	if pe, ok := w.Get(prov); ok && pe.Subloc != nil && pe.Subloc.Safe {
		return true
	}
	return false
}

func selectTarget(e *sim.Engine, who, targetID id.EntityID) (id.EntityID, bool) {
	w := e.World
	te, ok := w.Get(targetID)
	if !ok || te.Kind == model.KindDeadChar {
		e.Emit(who, model.EventCombat, "attack_missing", fmt.Sprintf("%s is not here.", targetID), nil)
		return id.Zero, false
	}

	where := w.Subloc(who)
	if te.Kind == model.KindChar {
		if w.Subloc(targetID) != where {
			e.Emit(who, model.EventCombat, "attack_missing", fmt.Sprintf("%s is not here.", targetID), nil)
			return id.Zero, false
		}
		if w.IsPrisoner(targetID) {
			e.Emit(who, model.EventCombat, "attack_prisoner", "Cannot attack prisoners.", nil)
			return id.Zero, false
		}
		if who == targetID {
			e.Emit(who, model.EventCombat, "attack_self", "Can't attack oneself.", nil)
			return id.Zero, false
		}
		if w.StackLeader(who) == w.StackLeader(targetID) {
			e.Emit(who, model.EventCombat, "attack_stackmate", "Can't attack a member of the same stack.", nil)
			return id.Zero, false
		}
		return w.StackLeader(targetID), true
	}

	if w.IsLocOrShip(targetID) {
		// Target must be directly inside where, or another ship in the same ocean/province.
		if te.Where == where {
			return targetID, true
		}
		if w.IsShip(where) && w.IsShip(targetID) {
			if we, ok := w.Get(where); ok && we.Where == te.Where {
				return targetID, true
			}
		}
		e.Emit(who, model.EventCombat, "attack_unreachable",
			fmt.Sprintf("%s cannot be attacked from here.", targetID), nil)
		return id.Zero, false
	}

	e.Emit(who, model.EventCombat, "attack_invalid", fmt.Sprintf("Cannot attack %s.", targetID), nil)
	return id.Zero, false
}

func selectAttacker(w *world.World, who, target id.EntityID) id.EntityID {
	where := w.Subloc(who)
	if w.LocDepth(where) == model.DepthBuild &&
		w.BuildingOwner(where) == who &&
		!w.SomewhereInside(where, target) {
		return where
	}
	return who
}

func resolveTargetLeader(w *world.World, target id.EntityID) id.EntityID {
	if !w.IsLocOrShip(target) {
		return target
	}
	return locTarget(w, target)
}

func locTarget(w *world.World, target id.EntityID) id.EntityID {
	te, ok := w.Get(target)
	if !ok {
		return id.Zero
	}
	if te.Subkind == model.SubCity || (te.Kind == model.KindLoc && w.LocDepth(target) == model.DepthProvince) {
		prov := w.Province(target)
		if g := garrisonHere(w, prov); g != id.Zero {
			return g
		}
	}
	if w.LocDepth(target) == model.DepthBuild {
		return w.BuildingOwner(target)
	}
	return firstCharacter(w, target)
}

func garrisonHere(w *world.World, prov id.EntityID) id.EntityID {
	return w.GarrisonHere(prov)
}

func firstCharacter(w *world.World, locID id.EntityID) id.EntityID {
	le, ok := w.Get(locID)
	if !ok {
		return id.Zero
	}
	for _, child := range le.Here {
		if ce, ok := w.Get(child); ok && ce.Kind == model.KindChar && !w.IsPrisoner(child) {
			return child
		}
	}
	return id.Zero
}

func isSiegeEngine(item id.EntityID) bool {
	return item == ItemBatteringRam || item == ItemCatapult || item == ItemSiegeTower
}

func isFighterItem(e *sim.Engine, item id.EntityID) bool {
	it := e.ItemDef(item)
	if it == nil {
		return false
	}
	return it.Attack > 0 || it.Defense > 0 || it.Missile > 0 || isSiegeEngine(item)
}

func fortCovers(w *world.World, locID id.EntityID) int {
	le, ok := w.Get(locID)
	if !ok {
		return 0
	}
	switch le.Subkind {
	case model.SubCastle, model.SubCastleNotDone:
		return 500
	case model.SubTower, model.SubTowerNotDone, model.SubOrcStronghold, model.SubOrcStrongholdNotDone:
		return 100
	case model.SubGalley, model.SubGalleyNotDone,
		model.SubRoundship, model.SubRoundshipNotDone,
		model.SubTemple, model.SubTempleNotDone,
		model.SubInn, model.SubInnNotDone,
		model.SubMine, model.SubMineNotDone,
		model.SubGuild:
		return 50
	case model.SubShip, model.SubShipNotDone:
		if le.Subloc != nil && le.Subloc.Ship != nil && le.Subloc.Ship.Hulls > 0 {
			s := le.Subloc.Ship
			return int(math.Floor((float64(s.Forts)/float64(s.Hulls))*ShipFortsProtect + 0.5))
		}
		return 0
	default:
		return 0
	}
}

func siegeTowerFactor(w *world.World, fortID id.EntityID) int {
	le, ok := w.Get(fortID)
	if !ok {
		return 10
	}
	switch le.Subkind {
	case model.SubCastle:
		return 1
	case model.SubTower:
		return 5
	default:
		return 10
	}
}

func leadCharPos(side []*Fighter) int {
	if len(side) > 0 && side[0].IsNoble {
		return 0
	}
	if len(side) > 1 && side[1].IsNoble {
		return 1
	}
	return -1
}

func leadChar(side []*Fighter) id.EntityID {
	pos := leadCharPos(side)
	if pos < 0 {
		return id.Zero
	}
	return side[pos].Unit
}

func siegeEngineUseful(enemy []*Fighter) bool {
	return len(enemy) > 0 && enemy[0].IsFort && enemy[0].Num > 0
}

func containsUnit(side []*Fighter, unit id.EntityID) bool {
	for _, f := range side {
		if f.IsNoble && f.Unit == unit {
			return true
		}
	}
	return false
}

// RegularCombat executes a full battle between attacker (char or fort/ship)
// and target (char or loc/ship), returning the Outcome (olympia/combat.c:regular_combat).
func RegularCombat(e *sim.Engine, attacker, target id.EntityID, seizeSlot bool, alreadyWaiting id.EntityID) Outcome {
	w := e.World
	if attacker == target {
		return OutcomeNoCombat
	}

	bc := &BattleContext{
		Engine: e,
		World:  w,
		DefLoc: w.Subloc(target),
	}

	// Determine environmental conditions from battle location.
	attLoc := w.Subloc(attacker)
	defLoc := w.Subloc(target)
	if w.IsLocOrShip(target) {
		defLoc = target
	}
	if attLoc != defLoc {
		if prov, ok := w.Get(w.Province(defLoc)); ok && prov.Subkind == model.SubOcean {
			bc.Sea = true
		}
	}
	if prov, ok := w.Get(w.Province(defLoc)); ok && prov.Subkind == model.SubSwamp {
		bc.Swampy = true
	}

	sideA := bc.constructFightList(attacker, false)
	sideB := bc.constructFightList(target, true)
	if len(sideA) == 0 {
		return OutcomeNoCombat
	}
	if len(sideB) == 0 {
		if w.IsLocOrShip(target) {
			e.Emit(leadChar(sideA), model.EventCombat, "combat_unoccupied",
				fmt.Sprintf("%s is unoccupied.", target), map[string]any{"target": target.Code()})
		}
		return OutcomeNoCombat
	}

	bc.readyFightList(sideA)
	bc.readyFightList(sideB)
	bc.setSecondWaits(sideA, alreadyWaiting)

	// A defender tied to an artifact turns away anyone not holding it
	// (olympia/combat.c:fail_defeat_check).
	//
	// INTENT: fail_defeat_check tests has_item(a, n), where a is a castle
	// when its owner attacks from inside, so the owner's artifact never
	// counts; its message, "Only one who possesses ... can defeat ...",
	// means the leading noble.
	if n := w.OnlyDefeatable(leadChar(sideB)); n != id.Zero && w.HasItem(leadChar(sideA), n) == 0 {
		e.Emit(leadChar(sideA), model.EventCombat, "combat_need_artifact",
			fmt.Sprintf("Only one who possesses %s can defeat %s.", entityName(w, n), entityName(w, leadChar(sideB))),
			map[string]any{"artifact": n.Code(), "defender": leadChar(sideB).Code()})
		return OutcomeTie
	}

	if seizeSlot {
		if pos := leadCharPos(sideA); pos >= 0 {
			sideA[pos].SeizeSlot = true
		}
	}

	leadA := leadChar(sideA)
	leadB := leadChar(sideB)
	e.EmitLocation(w.ViewLoc(w.Subloc(leadB)), leadA, model.EventCombat, "combat_start",
		fmt.Sprintf("%s attacks %s!", entityName(w, leadA), entityName(w, sideB[0].Unit)),
		map[string]any{
			"attacker":          leadA.Code(),
			"defender":          sideB[0].Unit.Code(),
			"attacker_strength": totalCombatSum(sideA),
			"defender_strength": totalCombatSum(sideB),
		},
		collectSidePlayers(w, sideA, sideB)...)

	outcome, rounds := bc.runCombat(&sideA, &sideB)

	bc.reconcile(outcome, rounds, sideA, sideB)
	return outcome
}

func (bc *BattleContext) constructFightList(target id.EntityID, defender bool) []*Fighter {
	w := bc.World
	var side []*Fighter
	var who id.EntityID

	if w.IsLocOrShip(target) {
		who = locTarget(w, target)
		if who == id.Zero {
			return nil
		}
		if w.LocDepth(target) == model.DepthBuild {
			hp := 100
			damage := 0
			if te, ok := w.Get(target); ok && te.Subloc != nil {
				if te.Subloc.HP > 0 {
					hp = te.Subloc.HP
				}
				damage = te.Subloc.Damage
			}
			rating := hp - damage
			if rating < 1 {
				rating = 1
			}
			side = append(side, &Fighter{
				Unit:      target,
				IsFort:    true,
				SavNum:    rating,
				Num:       rating,
				NewHealth: rating,
				Protects:  -1,
			})
		}
	} else {
		who = target
	}

	bc.addFightStack(&side, who, false, defender)
	return side
}

func (bc *BattleContext) addFightStack(side *[]*Fighter, who id.EntityID, ally, defender bool) {
	w := bc.World
	we, ok := w.Get(who)
	if !ok || we.Kind != model.KindChar {
		return
	}
	inside := len(*side) > 0 && (*side)[0].IsFort && w.SomewhereInside((*side)[0].Unit, who)
	bc.addFighters(side, who, ally, inside, defender)

	for _, member := range w.StackMembers(who) {
		if member == who {
			continue
		}
		bc.addFighters(side, member, ally, inside, defender)
	}
}

func (bc *BattleContext) calcManLimit(who id.EntityID, defender bool) int {
	w := bc.World
	ent, ok := w.Get(who)
	if !ok {
		return DefaultControlled
	}
	var limit int
	if !w.IsRealNPC(who) {
		if ent.Subkind != model.SubNone {
			limit = GarrisonControlled
		} else if se := w.GetSkillEntry(who, SkillControlBattle); se != nil && se.Know == model.SkillKnown {
			limit = se.Experience + DefaultControlled
		} else {
			limit = DefaultControlled
		}
	} else if ent.Subkind == model.SubGarrison {
		limit = GarrisonControlled
	} else {
		limit = 10000
	}
	if defender {
		limit += DefenderControlBonus
	}
	if !w.IsRealNPC(who) && ent.Char != nil {
		limit += ent.Char.Rank
	}
	if w.GetEffect(who, model.EffectCharisma, 0) != 0 {
		limit *= 2
	}
	return limit
}

func (bc *BattleContext) calcBeastLimit(who id.EntityID) int {
	w := bc.World
	ent, ok := w.Get(who)
	if !ok {
		return 0
	}
	if !w.IsRealNPC(who) {
		if se := w.GetSkillEntry(who, SkillUseBeasts); se != nil && se.Know == model.SkillKnown {
			return se.Experience
		}
		return 0
	}
	if ent.Subkind == model.SubGarrison {
		return 0
	}
	return 10000
}

func (bc *BattleContext) addFighters(side *[]*Fighter, who id.EntityID, ally, inside, defender bool) {
	w := bc.World
	ent, ok := w.Get(who)
	if !ok || ent.Kind != model.KindChar || ent.Char == nil || w.IsPrisoner(who) {
		return
	}

	health := ent.Char.Health
	if health <= 0 {
		health = 1
	}
	*side = append(*side, &Fighter{
		Unit:      who,
		IsNoble:   true,
		SavNum:    health,
		Num:       1,
		NewHealth: health,
		Ally:      ally,
		Inside:    inside,
		Protects:  -1,
	})

	manLimit := bc.calcManLimit(who, defender)
	beastLimit := bc.calcBeastLimit(who)

	// Sort inventory by combat strength descending (olympia/combat.c:combat_comp),
	// tie-breaking by ascending ItemID for determinism.
	inv := slices.Clone(ent.Items)
	slices.SortFunc(inv, func(a, b model.ItemEntry) int {
		ia := bc.Engine.ItemDef(a.Item)
		ib := bc.Engine.ItemDef(b.Item)
		aAtt, aDef, aMis := 0, 0, 0
		bAtt, bDef, bMis := 0, 0, 0
		if ia != nil {
			aAtt, aDef, aMis = ia.Attack, ia.Defense, ia.Missile
		}
		if ib != nil {
			bAtt, bDef, bMis = ib.Attack, ib.Defense, ib.Missile
		}
		aSum := aAtt + aDef + aMis
		bSum := bAtt + bDef + bMis
		if aSum != bSum {
			return bSum - aSum
		}
		if aAtt+aMis != bAtt+bMis {
			return (bAtt + bMis) - (aAtt + aMis)
		}
		if a.Item < b.Item {
			return -1
		}
		if a.Item > b.Item {
			return 1
		}
		return 0
	})

	for _, entry := range inv {
		if entry.Qty <= 0 {
			continue
		}
		if ie, ok := w.Get(entry.Item); ok && ie.Subkind == model.SubDeadBody {
			continue
		}
		if !isFighterItem(bc.Engine, entry.Item) {
			continue
		}
		if bc.Sea && isSiegeEngine(entry.Item) {
			continue
		}
		it := bc.Engine.ItemDef(entry.Item)
		var num int
		if it != nil && it.Animal {
			num = min(entry.Qty, beastLimit)
			beastLimit -= num
		} else {
			num = min(entry.Qty, manLimit)
			manLimit -= num
		}
		if num <= 0 {
			continue
		}
		*side = append(*side, &Fighter{
			Unit:      who,
			Item:      entry.Item,
			SavNum:    num,
			Num:       num,
			NewHealth: num,
			Ally:      ally,
			Inside:    inside,
			Protects:  -1,
		})
		if manLimit < 1 && beastLimit < 1 {
			break
		}
	}
}

func (bc *BattleContext) readyFightList(side []*Fighter) {
	initProt(side)
	bc.initAttackDefense(side)
}

func initProt(side []*Fighter) {
	leadPos := leadCharPos(side)
	for i, f := range side {
		f.Protects = -1
		if f.Num <= 0 {
			continue
		}
		if f.IsFort {
			continue
		}
		if f.IsNoble {
			if leadPos >= 0 && leadPos != i {
				f.Protects = leadPos
			}
			continue
		}
		if isSiegeEngine(f.Item) {
			continue
		}
		// Find owning noble slot immediately preceding this troop slot.
		for j := i - 1; j >= 0; j-- {
			if side[j].IsNoble && side[j].Unit == f.Unit {
				f.Protects = j
				break
			}
		}
	}
	for _, f := range side {
		f.NProt = 0
	}
	for _, f := range side {
		if f.Protects >= 0 && f.Num > 0 {
			side[f.Protects].NProt++
		}
	}
}

func (bc *BattleContext) initAttackDefense(side []*Fighter) {
	w := bc.World
	for _, f := range side {
		if f.IsFort {
			f.Attack = 0
			f.Missile = 0
			f.Behind = 0
			def := 0
			if fe, ok := w.Get(f.Unit); ok && fe.Subloc != nil {
				def = fe.Subloc.Defense
			}
			def += w.GetEffect(f.Unit, model.EffectImproveFort, 0)
			f.Defense = def
			continue
		}
		if f.IsNoble {
			ent, ok := w.Get(f.Unit)
			if !ok || ent.Char == nil {
				continue
			}
			if ent.Char.UnitItem != id.Zero {
				if it := bc.Engine.ItemDef(ent.Char.UnitItem); it != nil {
					f.Attack = it.Attack
					f.Defense = it.Defense
					f.Missile = it.Missile
				}
			} else {
				f.Attack = ent.Char.Attack
				f.Defense = ent.Char.Defense
				f.Missile = ent.Char.Missile
			}
			f.Behind = ent.Char.Behind
			continue
		}

		it := bc.Engine.ItemDef(f.Item)
		if it != nil {
			f.Attack = it.Attack
			f.Defense = it.Defense
			f.Missile = it.Missile
		}
		if ent, ok := w.Get(f.Unit); ok && ent.Char != nil {
			f.Behind = ent.Char.Behind
		}

		if (bc.Swampy || bc.Sea) &&
			(f.Item == ItemEliteGuard || f.Item == ItemCavalier || f.Item == ItemKnight) {
			f.Attack = max(1, f.Attack-50)
			f.Defense = max(1, f.Defense-50)
		}
		if bc.Wind {
			f.Missile /= 2
		}
		if bc.Rain && (f.Item == ItemArcher || f.Item == ItemHorseArcher || f.Item == ItemEliteArcher) {
			f.Missile = 0
		}
		if f.Item == ItemPirate && w.IsShip(w.Subloc(f.Unit)) {
			f.Attack *= 3
			f.Defense *= 3
		}
	}
}

func (bc *BattleContext) setSecondWaits(side []*Fighter, alreadyWaiting id.EntityID) {
	for _, f := range side {
		if f.IsNoble && f.Unit != alreadyWaiting {
			if ent, ok := bc.World.Get(f.Unit); ok {
				if ent.Command == nil {
					ent.Command = &model.Command{State: sim.StateDone}
				}
				ent.Command.SecondWait = max(ent.Command.SecondWait, 1)
			}
		}
	}
}

func (bc *BattleContext) lookForAllies(side *[]*Fighter, where, def1, def2, attacker id.EntityID) bool {
	w := bc.World
	le, ok := w.Get(where)
	if !ok {
		return false
	}
	added := false
	for _, child := range le.Here {
		ce, ok := w.Get(child)
		if !ok || ce.Kind != model.KindChar || ce.Char == nil {
			continue
		}
		if child == def1 || child == def2 || child == attacker {
			continue
		}
		if w.IsPrisoner(child) || w.StackLeader(child) != child {
			continue
		}
		if w.Player(attacker) != id.Zero && w.Player(attacker) == w.Player(child) {
			continue
		}
		if containsUnit(*side, child) {
			continue
		}
		if !w.IsDefend(child, def1) && (def2 == id.Zero || !w.IsDefend(child, def2)) {
			continue
		}
		bc.addFightStack(side, child, true, true)
		added = true
		bc.Engine.EmitTarget(child, def1, model.EventCombat, "combat_ally_join",
			fmt.Sprintf("%s joins the battle in defense of %s!", entityName(w, child), entityName(w, def1)),
			map[string]any{"ally": child.Code(), "defending": def1.Code()})
	}
	return added
}

func combatSum(f *Fighter) int {
	if f.IsFort || isSiegeEngine(f.Item) {
		return 0
	}
	return (max(f.Attack, f.Missile) + f.Defense) * f.Num
}

func totalCombatSum(side []*Fighter) int {
	sum := 0
	for _, f := range side {
		sum += combatSum(f)
	}
	return sum
}

func specialCombatSum(f *Fighter) int {
	if f.IsFort || isSiegeEngine(f.Item) {
		return 0
	}
	if f.IsNoble {
		return max(f.Attack, f.Missile) + f.Defense
	}
	return (max(f.Attack, f.Missile) + f.Defense) * f.SavNum
}

func specialTotalCombatSum(side []*Fighter) int {
	sum := 0
	for _, f := range side {
		sum += specialCombatSum(f)
	}
	return sum
}

func charBreakPoint(w *world.World, who id.EntityID) int {
	if ent, ok := w.Get(who); ok && ent.Char != nil {
		return ent.Char.BreakPoint
	}
	return 50
}

func advanceBehind(side []*Fighter) bool {
	least := 0
	for _, f := range side {
		if f.Behind > 0 && !f.IsFort && f.Num > 0 {
			if least == 0 || f.Behind < least {
				least = f.Behind
			}
		}
	}
	if least == 0 {
		return false
	}
	for _, f := range side {
		if f.Behind == least && !f.IsFort {
			f.Behind = 0
		}
	}
	return true
}

func numDefenders(f *Fighter, enemy []*Fighter, phase Phase) int {
	if f.NProt > 0 {
		return 0
	}
	if phase != PhaseSpecial && phase != PhaseUncanny && f.Behind > 0 {
		return 0
	}
	// Uncanny Accuracy targets only non-noble missile troops in the back row
	// (olympia/combat.c:1438).
	if phase == PhaseUncanny && (f.IsNoble || f.Behind == 0 || f.Missile <= 0) {
		return 0
	}
	if f.IsFort && f.Num > 0 {
		return 1
	}
	if isSiegeEngine(f.Item) && !siegeEngineUseful(enemy) {
		return 0
	}
	return f.Num
}

func totalDefenders(side, enemy []*Fighter, phase Phase) int {
	sum := 0
	for _, f := range side {
		sum += numDefenders(f, enemy, phase)
	}
	for phase != PhaseSpecial && phase != PhaseUncanny && sum == 0 && advanceBehind(side) {
		for _, f := range side {
			sum += numDefenders(f, enemy, phase)
		}
	}
	return sum
}

func findDefender(side []*Fighter, man int, enemy []*Fighter, phase Phase) *Fighter {
	for _, f := range side {
		man -= numDefenders(f, enemy, phase)
		if man <= 0 {
			return f
		}
	}
	return nil
}

func numAttackers(f *Fighter, enemy []*Fighter, phase Phase) int {
	if f.IsFort || f.Num <= 0 {
		return 0
	}
	if f.Behind > 0 && phase == PhaseMelee {
		return 0
	}
	if f.Behind == 0 && phase == PhaseMissile {
		return 0
	}
	if phase == PhaseMelee && f.Attack <= 0 {
		return 0
	}
	if phase == PhaseMissile && f.Missile <= 0 {
		return 0
	}
	if isSiegeEngine(f.Item) && !siegeEngineUseful(enemy) {
		return 0
	}
	return f.Num
}

func totalAttackers(side, enemy []*Fighter, phase Phase) int {
	sum := 0
	for _, f := range side {
		sum += numAttackers(f, enemy, phase)
	}
	if phase == PhaseMelee && sum == 0 && advanceBehind(side) {
		for _, f := range side {
			sum += numAttackers(f, enemy, phase)
		}
	}
	return sum
}

func findAttacker(side []*Fighter, man int, enemy []*Fighter, phase Phase) *Fighter {
	for _, f := range side {
		man -= numAttackers(f, enemy, phase)
		if man <= 0 {
			return f
		}
	}
	return nil
}

func countSiegeTowers(side []*Fighter) int {
	n := 0
	for _, f := range side {
		if f.Item == ItemSiegeTower {
			n += f.Num
		}
	}
	return n
}

func (bc *BattleContext) runCombat(sideAPtr, sideBPtr *[]*Fighter) (Outcome, int) {
	w := bc.World
	sideA := *sideAPtr
	sideB := *sideBPtr
	leadA := leadChar(sideA)
	leadB := leadChar(sideB)

	threshA := totalCombatSum(sideA) * charBreakPoint(w, leadA) / 100
	threshB := totalCombatSum(sideB) * charBreakPoint(w, leadB) / 100

	bc.Round = 0
	bc.DefendersRef = sideB

	// Defender gets an initial missile round (olympia/combat.c:3748).
	if totalAttackers(sideB, sideA, PhaseMissile) > 0 {
		hits := bc.attackRound(sideB, sideA, PhaseMissile)
		bc.resolveDead(sideA)
		if hits > 0 {
			bc.Engine.EmitLocation(w.ViewLoc(w.Subloc(leadB)), leadB, model.EventCombat, "combat_initial_missile",
				fmt.Sprintf("Initial missile round for %s: %d hit(s).", entityName(w, leadB), hits),
				map[string]any{"hits": hits},
				collectSidePlayers(w, sideA, sideB)...)
		}
	}

	numA := totalCombatSum(sideA)
	numB := totalCombatSum(sideB)

	for numA > threshA && numB > threshB && bc.Round < maxCombatRounds {
		bc.Round++

		// On round 2, pull in co-located defenders' allies (olympia/combat.c:3775).
		if bc.Round == 2 {
			var added bool
			if sideB[0].IsFort && len(sideB) > 1 {
				if bc.lookForAllies(sideBPtr, w.Subloc(sideB[0].Unit), sideB[0].Unit, sideB[1].Unit, leadA) {
					added = true
				}
				if bc.lookForAllies(sideBPtr, w.Subloc(sideB[1].Unit), sideB[0].Unit, sideB[1].Unit, leadA) {
					added = true
				}
			} else {
				added = bc.lookForAllies(sideBPtr, w.Subloc(sideB[0].Unit), sideB[0].Unit, id.Zero, leadA)
			}
			if added {
				sideB = *sideBPtr
				bc.DefendersRef = sideB
				bc.readyFightList(sideB)
				threshB = specialTotalCombatSum(sideB) * charBreakPoint(w, leadB) / 100
			}
		}

		// Special attacks phase (olympia/combat.c:3821, doc/r.texi "Combat Spells").
		// Combat spells and Fiery Death potions wait until round 2; hero Blinding
		// Speed [3490] fires in every round including round 1.
		var specA, specB int
		if bc.sideHasSpecialAttacks(sideA) || bc.sideHasSpecialAttacks(sideB) {
			first, err := w.System.RNG.Range(1, 2)
			if err != nil || first == 1 {
				specA = bc.specialAttacks(sideA, sideB)
				specB = bc.specialAttacks(sideB, sideA)
			} else {
				specB = bc.specialAttacks(sideB, sideA)
				specA = bc.specialAttacks(sideA, sideB)
			}
			bc.resolveDead(sideA)
			bc.resolveDead(sideB)

			numA = totalCombatSum(sideA)
			numB = totalCombatSum(sideB)
			if numA <= threshA || numB <= threshB {
				bc.clearScryOffense(sideA)
				bc.clearScryOffense(sideB)
				bc.emitRoundSummary(sideA, sideB, -1, -1, -1, -1)
				break
			}
		}

		// Missile phase.
		mHitsA := bc.attackRound(sideA, sideB, PhaseMissile)
		mHitsB := bc.attackRound(sideB, sideA, PhaseMissile)
		bc.resolveDead(sideA)
		bc.resolveDead(sideB)

		numA = totalCombatSum(sideA)
		numB = totalCombatSum(sideB)
		if numA <= threshA || numB <= threshB {
			bc.clearScryOffense(sideA)
			bc.clearScryOffense(sideB)
			bc.emitRoundSummary(sideA, sideB, mHitsA, mHitsB, -1, -1)
			break
		}

		// Melee phase.
		hitsA := bc.attackRound(sideA, sideB, PhaseMelee)
		hitsB := bc.attackRound(sideB, sideA, PhaseMelee)
		bc.resolveDead(sideA)
		bc.resolveDead(sideB)

		bc.emitRoundSummary(sideA, sideB, mHitsA, mHitsB, hitsA, hitsB)

		numA = totalCombatSum(sideA)
		numB = totalCombatSum(sideB)

		// Remove round-scoped Foresee Defense effects (olympia/combat.c:3910).
		bc.clearScryOffense(sideA)
		bc.clearScryOffense(sideB)

		// If neither side could make any attack at all, avoid stalling.
		if specA <= 0 && specB <= 0 && mHitsA < 0 && mHitsB < 0 && hitsA < 0 && hitsB < 0 {
			break
		}
	}

	// Any soldiers temporarily raised by Raise soldiers [3236] return to the
	// dead at battle end before casualties are deducted (olympia/combat.c:3925).
	returnRaisedSoldiers(sideA)
	returnRaisedSoldiers(sideB)

	if numA <= threshA && numB > threshB {
		return OutcomeDefenderWon, bc.Round
	}
	if numB <= threshB && numA > threshA {
		return OutcomeAttackerWon, bc.Round
	}
	return OutcomeTie, bc.Round
}

func returnRaisedSoldiers(side []*Fighter) {
	for _, f := range side {
		if f.TmpNum2 > 0 {
			drop := min(f.Num, f.TmpNum2)
			f.Num -= drop
			f.TmpNum2 = 0
		}
	}
}

func (bc *BattleContext) clearScryOffense(side []*Fighter) {
	for _, f := range side {
		if f.IsNoble {
			bc.World.DeleteAllEffects(f.Unit, model.EffectScryOffense, 0)
		}
	}
}

func (bc *BattleContext) hasMagicCombatAttack(who id.EntityID) bool {
	ent, ok := bc.World.Get(who)
	if !ok || ent.Char == nil {
		return false
	}
	for _, se := range ent.Char.Skills {
		if se.Know != model.SkillKnown {
			continue
		}
		if def := bc.Engine.SkillDef(se.Skill); def != nil && def.Flags&model.FlagCombatSkill != 0 {
			return true
		}
	}
	return false
}

func (bc *BattleContext) hasFieryPotion(who id.EntityID) id.EntityID {
	ent, ok := bc.World.Get(who)
	if !ok {
		return id.Zero
	}
	for _, entry := range ent.Items {
		if entry.Qty <= 0 {
			continue
		}
		ie, ok := bc.World.Get(entry.Item)
		if ok && ie.Kind == model.KindItem && ie.Item != nil && ie.Item.Magic != nil &&
			ie.Item.Magic.UseKey == useKeyFieryPotion {
			return entry.Item
		}
	}
	return id.Zero
}

func (bc *BattleContext) hasBlindingSpeed(f *Fighter) bool {
	w := bc.World
	return f.IsNoble && f.Num > 0 && f.Behind == 0 && f.Attack > 0 &&
		w.CountAnyReal(f.Unit, false, false) <= 1 &&
		w.HasSkill(f.Unit, SkillBlindingSpeed) == model.SkillKnown &&
		w.HasItem(f.Unit, ItemWarmount) > 0
}

func (bc *BattleContext) sideHasSpecialAttacks(side []*Fighter) bool {
	for _, f := range side {
		if !f.IsNoble || f.Num <= 0 {
			continue
		}
		if bc.Round > 1 && f.Behind > 0 {
			if bc.hasMagicCombatAttack(f.Unit) {
				return true
			}
			if bc.World.HasSkill(f.Unit, SkillBrewFiery) == model.SkillKnown && bc.hasFieryPotion(f.Unit) != id.Zero {
				return true
			}
		}
		if bc.hasBlindingSpeed(f) {
			return true
		}
	}
	return false
}

func (bc *BattleContext) specialAttacks(sideA, sideB []*Fighter) int {
	w := bc.World
	total := 0
	for _, f := range sideA {
		if !f.IsNoble || f.Num <= 0 {
			continue
		}
		if bc.Round > 1 && f.Behind > 0 && bc.hasMagicCombatAttack(f.Unit) {
			total += bc.doMagicCombatAttacks(sideA, f, sideB)
			continue
		}
		if bc.Round > 1 && f.Behind > 0 && w.HasSkill(f.Unit, SkillBrewFiery) == model.SkillKnown {
			if pot := bc.hasFieryPotion(f.Unit); pot != id.Zero {
				total += bc.doFieryAttack(sideA, f, sideB, pot)
				continue
			}
		}
		if bc.hasBlindingSpeed(f) {
			total += bc.doBlindingSpeedAttack(sideA, f, sideB)
		}
	}
	return total
}

// doFieryAttack throws a Potion of Fiery Death during the special attacks phase
// (olympia/combat.c:do_fiery_attack, doc/r.texi "Make potion of fiery death [1591]").
func (bc *BattleContext) doFieryAttack(sideA []*Fighter, f *Fighter, sideB []*Fighter, potion id.EntityID) int {
	w := bc.World
	// INTENT: olympia/combat.c:do_fiery_attack never consumes the thrown potion;
	// doc/r.texi "Make potion of fiery death [1591]" says the alchemist hurls
	// one potion per round until he has exhausted his supply.
	w.SubItem(f.Unit, potion, 1)
	if pe, ok := w.Get(potion); ok && pe.Item != nil && pe.Item.WhoHas == f.Unit {
		pe.Item.WhoHas = id.Zero
		_ = w.Remove(potion)
	}

	loc := w.ViewLoc(w.Subloc(leadChar(sideB)))
	players := collectSidePlayers(w, sideA, sideB)
	if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= 5 {
		bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_fiery_potion",
			fmt.Sprintf("%s throws a potion of Fiery Death, but it lands harmlessly.", entityName(w, f.Unit)),
			map[string]any{"dud": true, "hits": 0, "round": bc.Round}, players...)
		return 0
	}

	sum := 0
	for range 5 {
		numDef := totalDefenders(sideB, sideA, PhaseMelee)
		if numDef < 1 {
			break
		}
		man, err := w.System.RNG.Range(1, numDef)
		if err != nil {
			man = 1
		}
		g := findDefender(sideB, man, sideA, PhaseMelee)
		if g == nil {
			break
		}
		sum += bc.resolveHit(sideA, f, sideB, g, man, PhaseSpecial, 30, g.Defense)
	}
	bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_fiery_potion",
		fmt.Sprintf("%s throws a potion of Fiery Death, hitting %d.", entityName(w, f.Unit), sum),
		map[string]any{"dud": false, "hits": sum, "round": bc.Round}, players...)
	return sum
}

// doBlindingSpeedAttack performs the solo warmount melee strike during the
// special attacks phase for Blinding Speed [3490] (olympia/combat.c:2511).
func (bc *BattleContext) doBlindingSpeedAttack(sideA []*Fighter, f *Fighter, sideB []*Fighter) int {
	w := bc.World
	numDef := totalDefenders(sideB, sideA, PhaseMelee)
	if numDef < 1 {
		return 0
	}
	man, err := w.System.RNG.Range(1, numDef)
	if err != nil {
		man = 1
	}
	g := findDefender(sideB, man, sideA, PhaseMelee)
	if g == nil {
		return 0
	}
	hits := bc.resolveHit(sideA, f, sideB, g, man, PhaseMelee, f.Attack, g.Defense)
	loc := w.ViewLoc(w.Subloc(leadChar(sideB)))
	players := collectSidePlayers(w, sideA, sideB)
	bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_blinding_speed",
		fmt.Sprintf("%s dashes out and attacks!", entityName(w, f.Unit)),
		map[string]any{"hits": hits, "round": bc.Round}, players...)
	return hits
}

func (bc *BattleContext) doMagicCombatAttacks(sideA []*Fighter, f *Fighter, sideB []*Fighter) int {
	ent, ok := bc.World.Get(f.Unit)
	if !ok || ent.Char == nil {
		return 0
	}
	sum := 0
	for _, se := range ent.Char.Skills {
		if se.Know != model.SkillKnown {
			continue
		}
		def := bc.Engine.SkillDef(se.Skill)
		if def == nil || def.Flags&model.FlagCombatSkill == 0 {
			continue
		}
		sum += bc.doMagicCombatAttack(sideA, f, sideB, se.Skill, def.Piety)
	}
	return sum
}

func toughestDefender(side, enemy []*Fighter, phase Phase) *Fighter {
	// Ensure behind units advance if front line is empty (olympia/combat.c:1526).
	_ = totalDefenders(side, enemy, phase)
	bestAttack := 0
	var ret *Fighter
	for _, f := range side {
		if numDefenders(f, enemy, phase) > 0 && f.Attack > bestAttack {
			bestAttack = f.Attack
			ret = f
		}
	}
	return ret
}

func containsPriest(w *world.World, side []*Fighter) bool {
	for _, f := range side {
		if f.IsNoble && f.Num > 0 && w.IsPriest(f.Unit) {
			return true
		}
	}
	return false
}

func containsMUOrUndead(w *world.World, side []*Fighter) bool {
	for _, f := range side {
		if f.IsFort || f.Num <= 0 {
			continue
		}
		if f.IsNoble {
			if ent, ok := w.Get(f.Unit); ok && ent.Char != nil && ent.Char.Magic != nil &&
				ent.Char.Magic.Magician && ent.Char.Magic.HideMage == 0 {
				return true
			}
			continue
		}
		if ie, ok := w.Get(f.Item); ok && (ie.Subkind == model.SubUndead || ie.Subkind == model.SubDemonLord) {
			return true
		}
		if w.Catalog != nil {
			if ie := w.Catalog.Item(f.Item); ie != nil && (ie.Subkind == model.SubUndead || ie.Subkind == model.SubDemonLord) {
				return true
			}
		}
	}
	return false
}

// doMagicCombatAttack executes a single combat spell for noble f during the
// special attacks phase (olympia/combat.c:do_magic_combat_attack).
func (bc *BattleContext) doMagicCombatAttack(sideA []*Fighter, f *Fighter, sideB []*Fighter, sk id.EntityID, cost int) int {
	w := bc.World
	if w.CurAura(f.Unit) < cost {
		return 0
	}
	if !w.HasCombatSpellRound(f.Unit, sk, bc.Round) {
		return 0
	}

	loc := w.ViewLoc(w.Subloc(leadChar(sideB)))
	players := collectSidePlayers(w, sideA, sideB)

	switch sk {
	case SkillLightningBolt:
		g := toughestDefender(sideB, sideA, PhaseMelee)
		// INTENT: doc/r.texi "Lightning bolt [2840]" states the spell is only
		// used if the toughest front-row defender has defense >= 80;
		// olympia/combat.c:1597 charges 10 aura before checking g->defense < 80.
		// Check g.Defense >= 80 before deducting aura.
		if g == nil || g.Defense < 80 {
			return 0
		}
		if !w.DeductAura(f.Unit, cost) {
			return 0
		}
		sum := bc.resolveHit(sideA, f, sideB, g, 1, PhaseSpecial, 500, g.Defense)
		bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_spell",
			fmt.Sprintf("%s uses a lightning bolt, striking %d.", entityName(w, f.Unit), sum),
			map[string]any{"skill": sk.Code(), "hits": sum, "round": bc.Round}, players...)
		return sum

	case SkillFireball:
		if totalDefenders(sideB, sideA, PhaseMelee) < 10 && totalDefenders(sideA, sideB, PhaseMelee) > 10 {
			return 0
		}
		if totalDefenders(sideB, sideA, PhaseMelee) < 1 {
			return 0
		}
		if !w.DeductAura(f.Unit, cost) {
			return 0
		}
		sum := 0
		for range 50 {
			numDef := totalDefenders(sideB, sideA, PhaseMelee)
			if numDef < 1 {
				break
			}
			man, err := w.System.RNG.Range(1, numDef)
			if err != nil {
				man = 1
			}
			g := findDefender(sideB, man, sideA, PhaseMelee)
			if g == nil {
				break
			}
			sum += bc.resolveHit(sideA, f, sideB, g, man, PhaseSpecial, 500, g.Defense)
		}
		bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_spell",
			fmt.Sprintf("%s casts a fireball and engulfs %d victim(s)!", entityName(w, f.Unit), sum),
			map[string]any{"skill": sk.Code(), "hits": sum, "round": bc.Round}, players...)
		return sum

	case SkillDrainMana:
		// INTENT: doc/r.texi "Drain Mana [3039]" costs 10 aura, opens a gate
		// only when opposing mages/priests/undead are present or on a 25% false
		// positive, drains up to 10 aura or piety from each opposing mage or
		// priest, and siphons 1/10 of the drained total; olympia/combat.c:1637
		// skips charging the caster, prints the banner even when no gate opens,
		// ignores priests' piety, and sums charge_aura()'s boolean (1 per
		// noble) instead of drained amount before calling add_aura(sum/10).
		roll, err := w.System.RNG.Range(1, 100)
		if (err == nil && roll <= 75) && !containsMUOrUndead(w, sideB) && !containsPriest(w, sideB) {
			return 0
		}
		if !w.DeductAura(f.Unit, cost) {
			return 0
		}
		drained := 0
		for _, g := range sideB {
			if !g.IsNoble || g.Num <= 0 {
				continue
			}
			if cur := w.CurAura(g.Unit); cur > 0 {
				amt := min(cur, cost)
				if w.DeductAura(g.Unit, amt) {
					drained += amt
				}
			}
			if ge, ok := w.Get(g.Unit); ok && ge.Char != nil && ge.Char.Religion != nil && ge.Char.Religion.Piety > 0 {
				amt := min(ge.Char.Religion.Piety, cost)
				ge.Char.Religion.Piety -= amt
				drained += amt
			}
		}
		siphoned := drained / 10
		if siphoned > 0 {
			w.AddAura(f.Unit, siphoned)
		}
		bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_spell",
			fmt.Sprintf("%s opens a mana-draining gate!", entityName(w, f.Unit)),
			map[string]any{"skill": sk.Code(), "drained": drained, "siphoned": siphoned, "round": bc.Round}, players...)
		return max(drained, 1)

	case SkillRaiseSoldiers:
		if !w.DeductAura(f.Unit, cost) {
			return 0
		}
		maxRaise := 10
		for _, slot := range sideA {
			if maxRaise <= 0 {
				break
			}
			if slot.IsNoble || slot.IsFort || slot.Num >= slot.SavNum {
				continue
			}
			n := min(slot.SavNum-slot.Num, maxRaise)
			slot.Num += n
			slot.TmpNum2 += n
			maxRaise -= n
		}
		raised := 10 - maxRaise
		if raised > 0 {
			bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_spell",
				fmt.Sprintf("%s raises %d fallen soldier(s).", entityName(w, f.Unit), raised),
				map[string]any{"skill": sk.Code(), "raised": raised, "round": bc.Round}, players...)
		}
		return raised

	case SkillForeseeDefense:
		if !w.DeductAura(f.Unit, cost) {
			return 0
		}
		// INTENT: doc/r.texi "Foresee Defense [2940]" grants +10% attack to
		// the scryer's troops for the round; olympia/combat.c:1678 calls
		// add_effect(..., ef_scry_offense, 0, 0, 0) with data=0 so get_effect
		// always returns 0. Store Data=1 so the bonus takes effect.
		_ = w.AddEffect(f.Unit, model.Effect{Type: model.EffectScryOffense, Days: -1, Data: 1})
		bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_spell",
			fmt.Sprintf("%s foresees the next moments of battle.", entityName(w, f.Unit)),
			map[string]any{"skill": sk.Code(), "round": bc.Round}, players...)
		return 1
	}
	return 0
}

func (bc *BattleContext) emitRoundSummary(sideA, sideB []*Fighter, mA, mB, meleeA, meleeB int) {
	w := bc.World
	leadA := leadChar(sideA)
	leadB := leadChar(sideB)
	bc.Engine.EmitLocation(w.ViewLoc(w.Subloc(leadB)), leadA, model.EventCombat, "combat_round",
		fmt.Sprintf("Round %d: %s vs %s.", bc.Round, entityName(w, leadA), entityName(w, leadB)),
		map[string]any{
			"round":       bc.Round,
			"missile_a":   max(0, mA),
			"missile_b":   max(0, mB),
			"melee_a":     max(0, meleeA),
			"melee_b":     max(0, meleeB),
			"remaining_a": totalCombatSum(sideA),
			"remaining_b": totalCombatSum(sideB),
		},
		collectSidePlayers(w, sideA, sideB)...)
}

func (bc *BattleContext) attackRound(sideA, sideB []*Fighter, phase Phase) int {
	w := bc.World
	numDefendA := totalDefenders(sideA, sideB, PhaseMelee)
	orderSize := totalAttackers(sideA, sideB, phase)
	if orderSize < 1 {
		return -1
	}

	numDefendB := totalDefenders(sideB, sideA, phase)
	if numDefendB < 1 {
		return -1
	}

	totalAtt := orderSize
	if phase == PhaseMissile && totalAtt > numDefendA {
		totalAtt = numDefendA
	}
	if phase == PhaseMelee {
		numDefendSpec := totalDefenders(sideB, sideA, PhaseSpecial)
		if numDefendSpec-numDefendB > numDefendB {
			numDefendB = numDefendSpec / 2
		}
		if numDefendB < 1 {
			numDefendB = 1
		}
		if totalAtt > numDefendB*4 {
			totalAtt = numDefendB * 4
		}
	}

	// Deterministic Fisher-Yates shuffle of 1..orderSize (olympia/combat.c:2411).
	order := make([]int, orderSize)
	for i := range orderSize {
		order[i] = i + 1
	}
	for i := 0; i < orderSize-1; i++ {
		r, err := w.System.RNG.Range(i, orderSize-1)
		if err == nil && r != i {
			order[i], order[r] = order[r], order[i]
		}
	}

	hits := 0
	for i := range totalAtt {
		hits += bc.doAttack(order[i], sideA, sideB, phase)
	}
	return hits
}

// numAttacks returns how many attacks f makes when selected in phase: 1 by
// default, plus 1 per 8 weeks of Extra Melee Attacks [3485] or Extra Missile
// Attacks [3486] for a solo hero (olympia/combat.c:num_attacks).
func (bc *BattleContext) numAttacks(f *Fighter, phase Phase) int {
	w := bc.World
	if !f.IsNoble || w.CountAnyReal(f.Unit, false, false) > 1 {
		return 1
	}
	var sk id.EntityID
	switch phase {
	case PhaseMelee:
		sk = SkillExtraAttacks
	case PhaseMissile:
		sk = SkillExtraMissileAttacks
	default:
		return 1
	}
	se := w.GetSkillEntry(f.Unit, sk)
	if se == nil || se.Know != model.SkillKnown {
		return 1
	}
	// INTENT: olympia/combat.c:num_attacks returns max(1, p->experience/8),
	// giving 1 attack at 8 weeks and 3 at 27 weeks; doc/r.texi "Extra Melee
	// Attacks [3485]" and "Extra Missile Attacks [3486]" state one extra
	// attack per 8 weeks (2 attacks at 8 weeks, 4 at 27 weeks).
	return 1 + se.Experience/8
}

func (bc *BattleContext) doAttack(attackerNum int, sideA, sideB []*Fighter, phase Phase) int {
	f := findAttacker(sideA, attackerNum, sideB, phase)
	if f == nil {
		return 0
	}

	w := bc.World
	attacks := bc.numAttacks(f, phase)
	kills := 0
	uncanny := 0
	for range attacks {
		var g *Fighter
		man := -1
		if isSiegeEngine(f.Item) && siegeEngineUseful(sideB) {
			g = sideB[0]
		} else {
			defPhase := phase
			// INTENT: olympia/combat.c:do_attack overwrites type = UNCANNY,
			// causing resolve_hit() to fall through to MELEE attack and skip
			// missile bonuses; doc/r.texi "Uncanny Accuracy [3489]" says the
			// hero fires his missile attack at back-row non-noble missile troops.
			if phase == PhaseMissile && f.IsNoble &&
				w.HasSkill(f.Unit, SkillUncannyAccuracy) == model.SkillKnown &&
				totalDefenders(sideB, sideA, PhaseUncanny) > 0 {
				defPhase = PhaseUncanny
				uncanny++
			}
			numDef := totalDefenders(sideB, sideA, defPhase)
			if numDef < 1 {
				break
			}
			var err error
			man, err = w.System.RNG.Range(1, numDef)
			if err != nil {
				man = 1
			}
			g = findDefender(sideB, man, sideA, defPhase)
		}
		if g == nil {
			break
		}

		att := f.Attack
		if phase == PhaseMissile {
			att = f.Missile
		}
		kills += bc.resolveHit(sideA, f, sideB, g, man, phase, att, g.Defense)
	}
	if uncanny > 0 {
		loc := w.ViewLoc(w.Subloc(leadChar(sideB)))
		players := collectSidePlayers(w, sideA, sideB)
		bc.Engine.EmitLocation(loc, f.Unit, model.EventCombat, "combat_uncanny_accuracy",
			fmt.Sprintf("With uncanny accuracy, %s fires into the back row %d time(s)!", entityName(w, f.Unit), uncanny),
			map[string]any{"shots": uncanny, "round": bc.Round}, players...)
	}
	return kills
}

// artifactPart returns the combat artifact part (world.CA*) that improves a
// noble's own attack or defense, or his men's, in phase.
func artifactPart(noble bool, phase Phase, defense bool) int {
	var part int
	switch phase {
	case PhaseMelee:
		part = world.CANMelee
	case PhaseMissile:
		part = world.CANMissile
	default:
		part = world.CANSpecial
	}
	if !noble {
		part <<= 3 // CAN* to CAM*
	}
	if defense {
		part <<= 6 // attack parts to defense parts
	}
	return part
}

func (bc *BattleContext) resolveHit(sideA []*Fighter, f *Fighter, sideB []*Fighter, g *Fighter, man int, phase Phase, attack, defense int) int {
	w := bc.World
	attack *= 100
	defense *= 100

	// Attack bonuses.
	// A priest in the attacking stack gives +10 attack against a side with a
	// magician or undead when antipathy is on (olympia/combat.c:1924).
	if w.System.MPAntipathy && containsPriest(w, sideA) && containsMUOrUndead(w, sideB) {
		attack += 10 * 100
	}
	if w.GetEffect(f.Unit, model.EffectEdgeOfKireus, 0) != 0 && phase == PhaseMelee &&
		(f.Item == ItemSwordsman || f.Item == ItemHvyFoot || f.Item == ItemKnight ||
			f.Item == ItemEliteGuard || f.Item == ItemCavalier || f.Item == ItemPirate) {
		attack += 2500
	}
	// Combat artifacts held by the noble add to his own attack (N parts) or
	// to the men he commands (M parts) (olympia/combat.c:1956).
	attack += 100 * w.CombatArtifactBonus(f.Unit, artifactPart(f.IsNoble, phase, false))
	// Improved Attack helps one kind of soldier; a noble's own slot never
	// matches, as FK_noble is no item (olympia/combat.c:1986).
	if !f.IsNoble && f.Item != id.Zero {
		if _, p := w.BestArtifact(f.Unit, model.ArtImprvAtt, int(f.Item)); p > 0 {
			attack += 100 * p
		}
	}
	if se := w.GetSkillEntry(f.Unit, SkillAttackTactics); se != nil && se.Know == model.SkillKnown {
		mult := min(1.0+float64(se.Experience)*TacticsFactor, TacticsLimit)
		attack = int(mult * float64(attack))
	}
	// Foresee Defense [2940] +10% attack bonus (olympia/combat.c:2006).
	if w.GetEffect(f.Unit, model.EffectScryOffense, 0) != 0 {
		attack = int(float64(attack) * 1.1)
	}

	// Defense bonuses: fortification, moat, effects, tactics, terrain, pikemen.
	if g.Inside && len(sideB) > 0 && sideB[0].IsFort && man >= 1 && man <= fortCovers(w, sideB[0].Unit) {
		hp := 100.0
		if fe, ok := w.Get(sideB[0].Unit); ok && fe.Subloc != nil && fe.Subloc.HP > 0 {
			hp = float64(fe.Subloc.HP)
		}
		defBonus := int(float64(sideB[0].Defense*sideB[0].Num) / hp)
		siegeTowers := countSiegeTowers(sideA) * siegeTowerFactor(w, sideB[0].Unit)
		if siegeTowers > defBonus {
			siegeTowers = defBonus
		}
		defBonus -= siegeTowers
		// INTENT: olympia/combat.c:real_resolve_hit() scales attack and defense by 100
		// at lines 1910-1911 but adds unscaled defense_bonus at line 2036, reducing a
		// 50-defense castle to +0.5 defense. We scale defBonus by 100 to match TAG's
		// documented fortification defense rating (r.texi "Fortifications").
		defense += defBonus * 100

		// Moat defense against non-siege missile attacks (olympia/combat.c:2044).
		if phase == PhaseMissile && !isSiegeEngine(f.Item) {
			if fe, ok := w.Get(sideB[0].Unit); ok && fe.Subloc != nil && fe.Subloc.Moat {
				defense += 100 * 100
			}
		}
	}

	// A blessing does not protect a magician or a noble with undead when
	// antipathy is on (olympia/combat.c:2059).
	if effDef := w.GetEffect(g.Unit, model.EffectDefense, 0); effDef != 0 &&
		(!w.System.MPAntipathy || !w.ContainsMUUndead(g.Unit)) {
		defense += effDef * 100
	}
	// INTENT: doc/r.texi "Combat Artifacts" grants defense bonuses to the
	// noble bearing the artifact or the men he commands, and "Improved
	// Defense" helps "a specific type of soldier in the owner's control";
	// olympia/combat.c:2070-2100 reads the attacker's artifacts (f->unit) and
	// the attacker's soldier kind (f->kind) instead. We use the defender's.
	defense += 100 * w.CombatArtifactBonus(g.Unit, artifactPart(g.IsNoble, phase, true))
	if !g.IsNoble && g.Item != id.Zero {
		if _, p := w.BestArtifact(g.Unit, model.ArtImprvDef, int(g.Item)); p > 0 {
			defense += 100 * p
		}
	}
	// Defensive Terrain Enchantment multiplies defense in one kind of
	// terrain (olympia/combat.c:2110).
	if de, ok := w.Get(bc.DefLoc); ok {
		if _, p := w.BestArtifact(g.Unit, model.ArtTerrain, int(de.Subkind)); p > 0 {
			defense = (100 + p) * defense / 100
		}
	}
	if se := w.GetSkillEntry(g.Unit, SkillDefenseTactics); se != nil && se.Know == model.SkillKnown {
		mult := min(1.0+float64(se.Experience)*TacticsFactor, TacticsLimit)
		defense = int(mult * float64(defense))
	}

	// Terrain defense bonus for the defending side (olympia/combat.c:2128).
	if len(sideB) > 0 && len(bc.DefendersRef) > 0 && sideB[0] == bc.DefendersRef[0] && phase != PhaseSpecial {
		if de, ok := w.Get(bc.DefLoc); ok {
			switch de.Subkind {
			case model.SubForest:
				defense = int(float64(defense) * ForestDefenseBonus)
			case model.SubMountain:
				defense = int(float64(defense) * MountainDefenseBonus)
			case model.SubCity:
				defense = int(float64(defense) * CityDefenseBonus)
			case model.SubSwamp:
				defense = int(float64(defense) * SwampDefenseBonus)
			}
		}
	}

	// Pikemen double defense vs mounted troops (olympia/combat.c:2150).
	if g.Item == ItemPikeman &&
		(f.Item == ItemKnight || f.Item == ItemEliteGuard || f.Item == ItemCavalier || f.Item == ItemCentaur) {
		defense *= 2
	}

	total := attack + defense
	if total <= 0 {
		return 0
	}
	roll, err := w.System.RNG.Range(1, total)
	if err != nil || roll > attack {
		return 0
	}

	bc.decrementNum(f, g)
	return 1
}

func (bc *BattleContext) decrementNum(attacker, g *Fighter) {
	w := bc.World
	if g.Num <= 0 {
		return
	}
	// Check if swing hit an already-dead member of the slot (olympia/combat.c:1329).
	if roll, err := w.System.RNG.Range(1, g.Num); err == nil && roll <= g.TmpNum {
		return
	}
	if g.IsFort {
		if w.GetEffect(g.Unit, model.EffectBlessFort, 0) != 0 {
			if roll, err := w.System.RNG.Range(1, 2); err == nil && roll == 2 {
				return
			}
		}
		hit := 1
		if attacker != nil && isSiegeEngine(attacker.Item) {
			if r, err := w.System.RNG.Range(5, 10); err == nil {
				hit = r
			}
		}
		g.TmpNum += hit
		return
	}
	if g.Item == ItemBlessedSoldier {
		if roll, err := w.System.RNG.Range(1, 2); err == nil && roll == 2 {
			return
		}
	}
	g.TmpNum++
}

func (bc *BattleContext) resolveDead(side []*Fighter) {
	w := bc.World
	for _, g := range side {
		if g.Num <= 0 || g.TmpNum <= 0 {
			continue
		}
		if g.TmpNum > g.Num {
			g.TmpNum = g.Num
		}
		if g.IsFort {
			g.Num -= g.TmpNum
		} else if g.IsNoble {
			dmg, err := w.System.RNG.Range(1, 100)
			if err != nil {
				dmg = 50
			}
			if se := w.GetSkillEntry(g.Unit, SkillAvoidWounds); se != nil && se.Know == model.SkillKnown && w.CountAnyReal(g.Unit, true, true) <= 1 {
				red := min(2*se.Experience, 80)
				dmg -= (dmg * red) / 100
			}
			g.NewHealth = max(g.NewHealth-dmg, 0)

			// Noble leaves battle on hit unless hero Personal Fight to the Death
			// keeps them fighting above PersonalBreakPoint (olympia/combat.c:2613).
			pbreak := 0
			if ent, ok := w.Get(g.Unit); ok && ent.Char != nil {
				pbreak = ent.Char.PersonalBreakPoint
			}
			staysInFight := w.HasSkill(g.Unit, SkillPersonalFTTD) == model.SkillKnown &&
				w.CountAnyReal(g.Unit, true, true) <= 1 &&
				g.NewHealth > pbreak
			if !staysInFight {
				g.Num -= g.TmpNum
			}
		} else {
			g.Num -= g.TmpNum
			// Peasants, workers, and skirmishers may break and flee the battle (olympia/combat.c:2631).
			if g.Item == ItemSkirmisher || g.Item == ItemPeasant || g.Item == ItemWorker {
				limit := 2
				if g.Item == ItemSkirmisher {
					limit = 3
				}
				brk := 0
				for range g.Num {
					if r, err := w.System.RNG.Range(1, limit); err == nil && r == 1 {
						brk++
					}
				}
				g.Num -= brk
			}
		}
		g.TmpNum = 0

		if g.Num <= 0 && g.Protects >= 0 && side[g.Protects].NProt > 0 {
			side[g.Protects].NProt--
		}
	}
}

func (bc *BattleContext) reconcile(outcome Outcome, rounds int, sideA, sideB []*Fighter) {
	w := bc.World
	leadA := leadChar(sideA)
	leadB := leadChar(sideB)

	var winner id.EntityID
	var msg string
	switch outcome {
	case OutcomeAttackerWon:
		winner = leadA
		msg = fmt.Sprintf("%s is victorious over %s after %d round(s)!", entityName(w, leadA), entityName(w, leadB), rounds)
	case OutcomeDefenderWon:
		winner = leadB
		msg = fmt.Sprintf("%s is victorious over %s after %d round(s)!", entityName(w, leadB), entityName(w, leadA), rounds)
	default:
		msg = fmt.Sprintf("Neither %s nor %s prevailed after %d round(s).", entityName(w, leadA), entityName(w, leadB), rounds)
	}

	bc.Engine.EmitLocation(w.ViewLoc(w.Subloc(leadB)), leadA, model.EventCombat, "combat_result", msg,
		map[string]any{
			"outcome":  outcome.String(),
			"winner":   winner.Code(),
			"attacker": leadA.Code(),
			"defender": leadB.Code(),
			"rounds":   rounds,
		},
		collectSidePlayers(w, sideA, sideB)...)

	switch outcome {
	case OutcomeAttackerWon:
		bc.reconcileVictory(sideA, sideB)
	case OutcomeDefenderWon:
		bc.reconcileVictory(sideB, sideA)
	default:
		bc.deductDead(sideA, id.Zero)
		bc.deductDead(sideB, id.Zero)
	}
	bc.applyStructureDamage(sideA)
	bc.applyStructureDamage(sideB)
}

// deductDead removes side's slain men and beasts, and lets gatherer, the
// leader of the side that beat them, collect their animal parts
// (olympia/combat.c:deduct_dead). With no gatherer, nobody collects parts.
func (bc *BattleContext) deductDead(side []*Fighter, gatherer id.EntityID) {
	w := bc.World
	for _, f := range side {
		if f.Item != id.Zero {
			lost := f.SavNum - f.Num
			if lost > 0 {
				w.SubItem(f.Unit, f.Item, lost)
				bc.Engine.Emit(f.Unit, model.EventCombat, "combat_casualties",
					fmt.Sprintf("%s lost %d %s.", entityName(w, f.Unit), lost, bc.Engine.ItemName(f.Item)),
					map[string]any{"item": f.Item.Code(), "lost": lost})
				bc.generateAnimalParts(gatherer, f.Item, lost)
			}
		}
	}
	for _, f := range side {
		if !f.IsNoble {
			continue
		}
		ent, ok := w.Get(f.Unit)
		if !ok || ent.Char == nil {
			continue
		}
		if f.NewHealth < ent.Char.Health {
			ent.Char.Health = f.NewHealth
			if f.NewHealth == 0 {
				bc.Engine.Emit(f.Unit, model.EventCombat, "combat_slain",
					fmt.Sprintf("%s was slain in battle!", entityName(w, f.Unit)),
					map[string]any{"health": 0})
				KillChar(bc.Engine, f.Unit, id.Zero, DeathBody)
			} else {
				bc.Engine.Emit(f.Unit, model.EventCombat, "combat_wounded",
					fmt.Sprintf("%s was wounded (health %d).", entityName(w, f.Unit), f.NewHealth),
					map[string]any{"health": f.NewHealth})
			}
		}
	}
}

// generateAnimalParts gives who between none and half as many parts as
// there were slain beasts of kind what, such as a rat tail per two rats,
// for him to sell to a city's bounty (olympia/combat.c:generate_animal_parts).
//
// INTENT: deduct_dead calls generate_animal_parts for every fighter kind,
// slain or not, and rnd(0, max(0/2, 1)) gives a part for half of the
// beasts that lost no one; doc/r.texi "Monsters" adds parts "when a rat
// (or other monster) is killed", so only slain beasts yield them.
func (bc *BattleContext) generateAnimalParts(who, what id.EntityID, slain int) {
	w := bc.World
	def := w.ItemDef(what)
	if who == id.Zero || def == nil || def.AnimalPart == id.Zero {
		return
	}
	n, _ := w.System.RNG.Range(0, max(slain/2, 1))
	if n == 0 {
		return
	}
	_ = w.AddItem(who, def.AnimalPart, n)
	bc.Engine.Emit(who, model.EventCombat, "combat_animal_parts",
		fmt.Sprintf("%s gathers %d %s.", entityName(w, who), n, bc.Engine.ItemName(def.AnimalPart)),
		map[string]any{"item": def.AnimalPart.Code(), "qty": n})
}

func (bc *BattleContext) applyStructureDamage(side []*Fighter) {
	w := bc.World
	if len(side) == 0 || !side[0].IsFort {
		return
	}
	dmg := side[0].SavNum - side[0].Num
	if dmg <= 0 {
		return
	}
	ent, ok := w.Get(side[0].Unit)
	if !ok {
		return
	}
	if ent.Subloc == nil {
		ent.Subloc = &model.Sublocation{}
	}
	ent.Subloc.Damage += dmg
	if ent.Subloc.Damage > 100 {
		ent.Subloc.Damage = 100
	}
	bc.Engine.EmitLocation(w.ViewLoc(ent.ID), ent.ID, model.EventCombat, "combat_structure_damage",
		fmt.Sprintf("%s took %d damage (total %d%%).", entityName(w, ent.ID), dmg, ent.Subloc.Damage),
		map[string]any{"structure": ent.ID.Code(), "damage": dmg, "total_damage": ent.Subloc.Damage})
	if ent.Subloc.Damage >= 100 {
		if w.IsShip(ent.ID) {
			SinkShip(bc.Engine, ent.ID)
		} else {
			BuildingCollapses(bc.Engine, ent.ID)
		}
	}
}

func entityName(w *world.World, eid id.EntityID) string {
	if e, ok := w.Get(eid); ok && e.Name != "" {
		return fmt.Sprintf("%s [%s]", e.Name, eid.Code())
	}
	return fmt.Sprintf("[%s]", eid.Code())
}

func collectSidePlayers(w *world.World, sideA, sideB []*Fighter) []id.EntityID {
	var pls []id.EntityID
	add := func(side []*Fighter) {
		for _, f := range side {
			if f.IsNoble {
				if pl := w.Player(f.Unit); pl != id.Zero && !slices.Contains(pls, pl) {
					pls = append(pls, pl)
				}
			}
		}
	}
	add(sideA)
	add(sideB)
	slices.Sort(pls)
	return pls
}
