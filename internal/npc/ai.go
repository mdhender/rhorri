// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

// Fighters a stack can bring to battle when estimating its strength
// (DEFAULT_CONTROLLED and GARRISON_CONTROLLED in olympia/oly3.h).
const (
	defaultControlled  = 10
	garrisonControlled = 20
	defaultBeasts      = 15
	npcControlled      = 10000
)

// strengthFunc estimates how strong a stack is.
type strengthFunc func(w *world.World, who id.EntityID) int

// npcMove sends who one province onward, keeping to its last heading 90% of
// the time. Units in a sublocation step out first, and a beast stranded on
// an island behind others of its kind gives up (olympia/npc.c:npc_move).
func npcMove(e *sim.Engine, who id.EntityID) {
	w := e.World
	where := w.Subloc(who)
	if w.LocDepth(where) != model.DepthProvince {
		if loc, ok := w.Get(where); ok && loc.Subkind == model.SubIsland && placeHere(w, where, who) != 0 {
			say(e, who, "npc_island_suicide", "Island suicide.")
			queue(e, who, "die")
			return
		}
		queue(e, who, "move out")
		return
	}
	avoidGarrisons, avoidCities, avoidCiv := false, true, false
	switch npcProgram(w, who) {
	case ProgBandit:
		avoidCities, avoidGarrisons = false, true
	case ProgBalrog, ProgOrc:
		avoidCities = false
	case ProgDumbMonster:
		avoidCiv = true
	case ProgSmartMonster:
		avoidGarrisons = true
	}
	ent, _ := w.Get(who)
	if ent.Misc == nil {
		ent.Misc = &model.Misc{}
	}
	ex := chooseDirection(w, who, where, ent.Misc.NPCDir, avoidGarrisons, avoidCities, avoidCiv)
	if ex == nil {
		return
	}
	ent.Misc.NPCDir = ex.Direction
	queue(e, who, "move %s", ex.Direction)
}

// chooseDirection picks a land exit from where that who can enter without a
// fight, skipping garrisoned, city, or crowded provinces when asked
// (olympia/npc.c:choose_npc_direction).
func chooseDirection(w *world.World, who, where id.EntityID, dir model.Direction, avoidGarrisons, avoidCities, avoidCiv bool) *world.ExitView {
	exits := landExits(w, who, where)
	exits = slices.DeleteFunc(exits, func(ex world.ExitView) bool {
		return !sim.PeacefulEnter(w, who, where, ex.Destination) ||
			(avoidGarrisons && w.GarrisonHere(ex.Destination) != id.Zero) ||
			(avoidCities && w.CityHere(ex.Destination) != id.Zero) ||
			(avoidCiv && w.HasItem(ex.Destination, sim.ItemPeasant) > 100)
	})
	if len(exits) == 0 {
		return nil
	}
	passable := func(ex world.ExitView) bool { return !ex.Impassable && !ex.Hidden && !ex.MagicBarrier }
	if dir != model.DirNone {
		for i := range exits {
			if exits[i].Direction == dir && passable(exits[i]) && rnd(w, 1, 10) < 10 {
				return &exits[i]
			}
		}
	}
	for i := range exits {
		if passable(exits[i]) {
			return &exits[i]
		}
	}
	return nil
}

// landExits returns where's land exits in random order
// (olympia/dir.c:exits_from_loc_nsew_select with LAND and RAND).
func landExits(w *world.World, who, where id.EntityID) []world.ExitView {
	exits := slices.DeleteFunc(w.ExitsFromLocNSEW(who, where), func(ex world.ExitView) bool { return ex.Water })
	w.System.RNG.Shuffle(len(exits), func(i, j int) { exits[i], exits[j] = exits[j], exits[i] })
	return exits
}

// placeHere counts the characters of who's player that stand ahead of who's
// stack in where (olympia/day.c:place_here).
func placeHere(w *world.World, where, who id.EntityID) int {
	leader, pl, n := w.StackLeader(who), w.Player(who), 0
	for _, c := range charsHere(w, where) {
		if c == leader {
			break
		}
		if w.Player(c) == pl {
			n++
		}
	}
	return n
}

// charsHere returns the characters standing directly in where.
func charsHere(w *world.World, where id.EntityID) []id.EntityID {
	loc, ok := w.Get(where)
	if !ok {
		return nil
	}
	var out []id.EntityID
	for _, c := range loc.Here {
		if ce, ok := w.Get(c); ok && ce.Kind == model.KindChar {
			out = append(out, c)
		}
	}
	return out
}

func npcProgram(w *world.World, who id.EntityID) int {
	if e, ok := w.Get(who); ok && e.Char != nil {
		return e.Char.NPCProg
	}
	return 0
}

func setProgram(w *world.World, who id.EntityID, prog int) {
	if e, ok := w.Get(who); ok && e.Char != nil {
		e.Char.NPCProg = prog
	}
}

// topDog reports whether who's stack is the first in its location.
func topDog(w *world.World, who id.EntityID) bool {
	return w.FirstCharacter(w.Subloc(who)) == w.StackLeader(who)
}

// breedOkay reports whether who may breed: it is the strongest stack in its
// location, the only one of its kind there, and not more than twice its
// split size (olympia/npc.c:breed_okay).
func breedOkay(w *world.World, who id.EntityID) bool {
	mm := w.MonsterMark(who)
	if mm < 1 || mm > w.MonsterMark(itemNazgul) {
		return false
	}
	where, item := w.Subloc(who), unitItem(w, who)
	for _, c := range charsHere(w, where) {
		if c == who {
			break
		}
		if unitItem(w, c) == item {
			return false
		}
	}
	if !topDog(w, who) {
		return false
	}
	return w.HasItem(who, item) <= itemSplit(w, item)*2
}

// autoDrop has who drop everything but gold, trade goods, unique items, and
// fighters, and reports whether it found anything to drop
// (olympia/npc.c:auto_drop).
//
// INTENT: auto_drop tests "!subkind(e->item) == sub_trade_good", which is
// always false, so the C never drops anything; its comment "Drop useless
// stuff" and its callers' "get rid of it... We like money, though" mean to
// drop the rest (owner's ruling on #60).
func autoDrop(e *sim.Engine, who id.EntityID) bool {
	w := e.World
	ent, ok := w.Get(who)
	if !ok {
		return false
	}
	found := false
	for _, it := range ent.Items {
		if it.Qty <= 0 || it.Item == sim.ItemGold || w.ItemSubkind(it.Item) == model.SubTradeGood {
			continue
		}
		if def := w.ItemDef(it.Item); def != nil && (def.WhoHas != id.Zero || def.Attack != 0) {
			continue
		}
		queue(e, who, "drop %s %d", it.Item.Code(), it.Qty)
		found = true
	}
	return found
}

// executePrisoners has who execute its prisoners, sparing unsworn hostages
// of the independent player (olympia/npc.c:execute_prisoners).
//
// INTENT: execute_prisoners compares loyal_rate(pris) with LOY_unsworn; its
// comment says to spare LOY_unsworn independent nobles, which is the
// prisoner's loyalty kind.
func executePrisoners(e *sim.Engine, who id.EntityID, format string) {
	w := e.World
	ent, ok := w.Get(who)
	if !ok {
		return
	}
	for _, pris := range slices.Clone(ent.Here) {
		pe, ok := w.Get(pris)
		if !ok || pe.Char == nil || !pe.Char.Prisoner {
			continue
		}
		if pe.Char.LoyaltyKind == model.LoyUnsworn && w.Player(pris) == w.System.IndepPlayer {
			continue
		}
		e.EmitLocation(w.ViewLoc(w.Subloc(who)), who, model.EventGeneral, "npc_execute",
			fmt.Sprintf(format, name(w, who), name(w, pris)), map[string]any{"prisoner": pris.Code()})
		queue(e, who, "execute %s", pris.Code())
	}
}

// releasePrisoners has who let its prisoners go and then move on, so it
// does not capture them again (olympia/npc.c:release_prisoners).
func releasePrisoners(e *sim.Engine, who id.EntityID, format string) {
	w := e.World
	ent, ok := w.Get(who)
	if !ok {
		return
	}
	found := false
	for _, pris := range slices.Clone(ent.Here) {
		if !w.IsPrisoner(pris) {
			continue
		}
		e.EmitLocation(w.ViewLoc(w.Subloc(who)), who, model.EventGeneral, "npc_release",
			fmt.Sprintf(format, name(w, who), name(w, pris)), map[string]any{"prisoner": pris.Code()})
		queue(e, who, "unstack %s", pris.Code())
		found = true
	}
	if found {
		npcMove(e, who)
	}
}

// studySkill queues the study of sk, or of its school first when who does
// not know that yet (olympia/npc.c:study_skill).
func studySkill(e *sim.Engine, who, sk id.EntityID) {
	w := e.World
	if w.HasSkill(who, sk) == model.SkillKnown {
		return
	}
	if school := w.SkillSchool(sk); school != sk && w.HasSkill(who, school) != model.SkillKnown {
		studySkill(e, who, school)
		return
	}
	queue(e, who, "study %s", sk.Code())
}

// useSkill queues the use of sk, studying it first if who does not know it
// (olympia/npc.c:use_skill).
func useSkill(e *sim.Engine, who, sk id.EntityID) {
	if e.World.HasSkill(who, sk) != model.SkillKnown {
		studySkill(e, who, sk)
		return
	}
	queue(e, who, "use %s", sk.Code())
}

// needToStudy reports whether who has started but not finished learning sk
// (olympia/npc.c:need_to_study).
func needToStudy(w *world.World, who, sk id.EntityID) bool {
	se := w.GetSkillEntry(who, sk)
	return se != nil && se.Know < model.SkillKnown
}

// trainTactics has who finish learning attack and defense tactics, then
// practice one of them, picking attack with odds attackOdds in outOf.
func trainTactics(e *sim.Engine, who id.EntityID, attackOdds, outOf int) {
	w := e.World
	switch {
	case needToStudy(w, who, skills.SkillAttackTactics):
		useSkill(e, who, skills.SkillAttackTactics)
	case needToStudy(w, who, skills.SkillDefenseTactics):
		useSkill(e, who, skills.SkillDefenseTactics)
	case rnd(w, 1, outOf) <= attackOdds:
		useSkill(e, who, skills.SkillAttackTactics)
	default:
		useSkill(e, who, skills.SkillDefenseTactics)
	}
}

// smartEstimate grades a stack by the fighters each member can lead, times
// the men in it (olympia/npc.c:smart_estimate).
func smartEstimate(w *world.World, who id.EntityID) int {
	total, figures := 0, 0
	garrison := false
	if e, ok := w.Get(who); ok {
		garrison = e.Subkind == model.SubGarrison
	}
	for _, m := range w.StackMembers(who) {
		me, ok := w.Get(m)
		if !ok || me.Char == nil {
			continue
		}
		beasts, men := npcControlled, npcControlled
		switch {
		case !w.IsNPC(m):
			beasts, men = defaultBeasts, defaultControlled
		case garrison:
			beasts, men = 0, garrisonControlled
		}
		for _, it := range me.Items {
			def := w.ItemDef(it.Item)
			if def == nil || (def.Attack == 0 && def.Defense == 0 && def.Missile == 0) {
				continue
			}
			var n int
			if def.Animal {
				n = min(beasts, it.Qty)
				beasts -= n
			} else {
				n = min(men, it.Qty)
				men -= n
			}
			total += n * (def.Attack + def.Defense)
		}
		total += me.Char.Attack + me.Char.Defense
		figures += w.CountManItems(m)
	}
	return total * figures
}

// estimateStrength grades target as a victim for who, or 0 when who will
// not attack it. A sublocation is judged by the first character inside
// (olympia/npc.c:estimate_strength).
func estimateStrength(w *world.World, who, target id.EntityID, fn strengthFunc) int {
	te, ok := w.Get(target)
	if !ok {
		return 0
	}
	if te.Kind == model.KindLoc {
		if first := w.FirstCharacter(target); first != id.Zero {
			return estimateStrength(w, who, first, fn)
		}
		return 0
	}
	if te.Kind != model.KindChar || te.Char == nil || w.IsRealNPC(target) {
		return 0
	}
	if beastCapturable(w, who) && priestInStack(w, target, skills.SkillDol) {
		return 0
	}
	if w.HasArtifact(target, model.ArtSafety, int(unitItem(w, who)), 0, false) != id.Zero {
		return 0
	}
	if w.CharReallyHidden(target) || te.Char.Moving > 0 {
		return 0
	}
	return fn(w, target)
}

// findWeakest returns the weakest stack in where that who is at least 25%
// stronger than, or id.Zero. In Hades, lone wizards who transcend death are
// left alone (olympia/npc.c:find_weakest).
func findWeakest(w *world.World, who, where id.EntityID, fn strengthFunc) id.EntityID {
	loc, ok := w.Get(where)
	if !ok {
		return id.Zero
	}
	inHades := w.System.HadesRegion != id.Zero && w.Region(who) == w.System.HadesRegion
	victim, victimStrength := id.Zero, 0
	for _, i := range loc.Here {
		if inHades && w.HasSkill(i, skills.SkillTranscendDeath) == model.SkillKnown && w.CharAlone(i) {
			continue
		}
		s := estimateStrength(w, who, i, fn)
		if s == 0 {
			continue
		}
		if victim == id.Zero || s < victimStrength {
			victim, victimStrength = i, s
		}
	}
	if victim != id.Zero && 4*fn(w, who) > 5*victimStrength {
		return victim
	}
	return id.Zero
}

// findWeakGarrison has who march on a neighboring province it cannot enter
// peacefully when its ruler is no stronger (olympia/npc.c:find_weak_garrison).
func findWeakGarrison(e *sim.Engine, who id.EntityID, fn strengthFunc) bool {
	w := e.World
	where := w.Subloc(who)
	mine := fn(w, who)
	for _, ex := range landExits(w, who, where) {
		if !sim.PeacefulEnter(w, who, where, ex.Destination) && fn(w, w.ControlsLoc(ex.Destination)) <= mine {
			queue(e, who, "move %s", ex.Destination.Code())
			queue(e, who, "attack %s", ex.Destination.Code())
			return true
		}
	}
	return false
}

func beastCapturable(w *world.World, who id.EntityID) bool {
	e, ok := w.Get(who)
	if !ok || e.Subkind != model.SubNI {
		return false
	}
	def := w.ItemDef(unitItem(w, who))
	return def != nil && def.Capturable
}

// priestInStack reports whether a priest of religion travels in who's
// stack (olympia/relig.c:priest_in_stack).
func priestInStack(w *world.World, who, religion id.EntityID) bool {
	return slices.ContainsFunc(w.StackMembers(who), func(m id.EntityID) bool { return w.PriestOf(m) == religion })
}

// countFighters counts the men and beasts in who's stack with at least
// minAttack attack (olympia/u.c:count_fighters). NPC stacks control up to
// 10,000 of each, so no limit applies to the monsters that ask.
func countFighters(w *world.World, who id.EntityID, minAttack int) int {
	n := 0
	for _, m := range w.StackMembers(who) {
		me, _ := w.Get(m)
		for _, it := range me.Items {
			if def := w.ItemDef(it.Item); def != nil && def.Attack >= minAttack {
				n += it.Qty
			}
		}
	}
	return n
}

// savageHates reports whether where is a structure monsters tear down
// (olympia/savage.c:savage_hates).
func savageHates(w *world.World, where id.EntityID) bool {
	e, ok := w.Get(where)
	if !ok {
		return false
	}
	switch e.Subkind {
	case model.SubInn, model.SubInnNotDone, model.SubCastle, model.SubCastleNotDone,
		model.SubTower, model.SubTowerNotDone, model.SubGalley, model.SubGalleyNotDone,
		model.SubRoundship, model.SubRoundshipNotDone, model.SubTemple, model.SubTempleNotDone:
		return true
	}
	return false
}

// razeStructures has who raze a hated building it owns or one left empty
// (olympia/npc.c:raze_structures).
func razeStructures(e *sim.Engine, who id.EntityID) bool {
	w := e.World
	where := w.Subloc(who)
	if savageHates(w, where) && w.BuildingOwner(where) == who {
		queue(e, who, "raze")
		return true
	}
	loc, _ := w.Get(where)
	for _, i := range loc.Here {
		if savageHates(w, i) && w.FirstCharacter(i) == id.Zero {
			queue(e, who, "raze %s", i.Code())
			return true
		}
	}
	return false
}

// grabSubloc makes who a lair monster when it holds a sublocation, or sends
// it into an empty one nearby (olympia/npc.c:grab_subloc).
func grabSubloc(e *sim.Engine, who id.EntityID) bool {
	w := e.World
	if npcProgram(w, who) == ProgSublocMonster {
		return false
	}
	where := w.Subloc(who)
	if w.LocDepth(where) > model.DepthProvince && topDog(w, who) {
		setProgram(w, who, ProgSublocMonster)
		say(e, who, "npc_subloc", fmt.Sprintf("Established as subloc monster in %s.", name(w, where)))
		return true
	}
	loc, _ := w.Get(where)
	for _, i := range loc.Here {
		ie, ok := w.Get(i)
		if !ok || ie.Kind != model.KindLoc || w.LocDepth(i) <= model.DepthProvince ||
			ie.Subkind == model.SubCity || w.FirstCharacter(i) != id.Zero {
			continue
		}
		say(e, who, "npc_subloc", fmt.Sprintf("Moving into %s to establish residency.", name(w, i)))
		queue(e, who, "move %s", i.Code())
		setProgram(w, who, ProgSublocMonster)
		return true
	}
	return false
}

// mergeStacks folds who into another stack of its kind here when together
// they stay under the split size (olympia/npc.c:merge_stacks).
func mergeStacks(e *sim.Engine, who id.EntityID) bool {
	w := e.World
	item := unitItem(w, who)
	for _, i := range charsHere(w, w.Subloc(who)) {
		if i == who || !w.IsRealNPC(i) || unitItem(w, i) != item ||
			w.HasItem(i, item)+w.HasItem(who, item) >= itemSplit(w, item)-2 {
			continue
		}
		say(e, who, "npc_merge", fmt.Sprintf("Merging stacks with %s.", name(w, i)))
		queue(e, who, "stack %s", i.Code())
		queue(e, who, "give %s %s %d 0", i.Code(), item.Code(), w.HasItem(who, item))
		queue(e, who, "die")
		return true
	}
	return false
}

// autoSmart is a clever monster: it attacks the weak, breaks weak
// garrisons, pillages, razes, takes lairs, merges, breeds and trains when it
// rules its location, and otherwise moves on (olympia/npc.c:auto_smart).
func autoSmart(e *sim.Engine, who id.EntityID) {
	w := e.World
	where := w.Subloc(who)
	if victim := findWeakest(w, who, where, smartEstimate); victim != id.Zero {
		queue(e, who, "attack %s", victim.Code())
		return
	}
	if findWeakGarrison(e, who, smartEstimate) {
		return
	}
	if countFighters(w, who, 1) >= 10 && w.HasItem(where, sim.ItemPeasant) > 100 && rnd(w, 1, 100) < 50 {
		queue(e, who, "pillage 1")
		return
	}
	if razeStructures(e, who) || grabSubloc(e, who) || mergeStacks(e, who) {
		return
	}
	if topDog(w, who) {
		if breedOkay(w, who) && rnd(w, 1, 10) < 6 {
			queue(e, who, "breed")
		} else {
			trainTactics(e, who, 1, 2)
		}
		return
	}
	if rnd(w, 1, 10) == 5 {
		executePrisoners(e, who, "%s feasts on the body of %s.")
	} else {
		releasePrisoners(e, who, "%s releases %s.")
	}
	if autoDrop(e, who) {
		return
	}
	npcMove(e, who)
}

// autoOrc executes its prisoners, takes over or builds an orc stronghold,
// raids the province from it, and otherwise acts as a smart monster
// (olympia/npc.c:auto_orc).
//
// SIMPLIFIED: BORDER handles only provinces so far, so an orc's order to
// close its stronghold fails and the stronghold stays open.
func autoOrc(e *sim.Engine, who id.EntityID) {
	w := e.World
	where := w.Subloc(who)
	executePrisoners(e, who, "%s chops %s into pieces and defiles the body.")
	if autoDrop(e, who) {
		return
	}
	found := false
	loc, _ := w.Get(where)
	for _, i := range loc.Here {
		ie, ok := w.Get(i)
		if !ok || (ie.Subkind != model.SubOrcStronghold && ie.Subkind != model.SubOrcStrongholdNotDone) {
			continue
		}
		found = true
		if w.BuildingOwner(i) != id.Zero {
			continue
		}
		// ENTER is MOVE into a sublocation (olympia/glob.c "enter").
		queue(e, who, "move %s", i.Code())
		queue(e, who, "border %s close", i.Code())
		if ie.Subkind == model.SubOrcStrongholdNotDone {
			queue(e, who, "build stronghold")
		}
		return
	}
	if !found && sim.OrcStrongholdLocOK(w, who, where) == "" {
		queue(e, who, "build stronghold")
		return
	}
	if loc.Subkind == model.SubOrcStronghold {
		if victim := findWeakest(w, who, loc.Where, smartEstimate); victim != id.Zero {
			queue(e, who, "move %s", loc.Where.Code())
			queue(e, who, "attack %s", victim.Code())
			queue(e, who, "move %s", where.Code())
			queue(e, who, "border %s close", where.Code())
			return
		}
	}
	autoSmart(e, who)
}

// autoSubloc guards a lair: it attacks intruders, keeps its border closed,
// breeds, gathers a little treasure, and, if clever, trains. A monster that
// no longer rules its lair dies, so the world does not fill with them
// (olympia/npc.c:auto_subloc).
func autoSubloc(e *sim.Engine, who id.EntityID) {
	w := e.World
	where := w.Subloc(who)
	if target := findWeakest(w, who, where, smartEstimate); target != id.Zero {
		// INTENT: auto_subloc queues "Subloc attack." as an order, which
		// is not a command; it is a note for the monster's report.
		say(e, who, "npc_subloc_attack", "Subloc attack.")
		queue(e, who, "attack %s", target.Code())
		return
	}
	if !topDog(w, who) {
		say(e, who, "npc_subloc_abandon", fmt.Sprintf("Abandoning my subloc %s.", name(w, where)))
		queue(e, who, "die")
		if def := w.ItemDef(unitItem(w, who)); def != nil {
			setProgram(w, who, def.Wild)
		}
		return
	}
	if loc, ok := w.Get(where); ok && where != w.Province(where) &&
		(loc.Subloc == nil || loc.Subloc.Control == nil || !loc.Subloc.Control.Closed) {
		queue(e, who, "border %s close", where.Code())
	}
	// INTENT: auto_subloc calls auto_drop here, which never dropped
	// anything in the C; now that it does, lair monsters skip it and keep
	// the treasure quest.c:generate_one_treasure gives them, as they keep
	// their prisoners because "they're treasure!" (owner's ruling on #60).
	if breedOkay(w, who) && rnd(w, 1, 10) < 6 {
		queue(e, who, "breed")
		return
	}
	if rnd(w, 1, 200) == 100 && countArtifacts(w, who) < 2 {
		say(e, who, "npc_treasure", "Found a big treasure!")
		_ = skills.GenerateOneTreasure(e, who)
	} else {
		_ = w.AddItem(who, sim.ItemGold, rnd(w, 1, 5))
	}
	if def := w.ItemDef(unitItem(w, who)); def == nil || def.Wild != ProgSmartMonster {
		queue(e, who, "wait time 7")
		return
	}
	trainTactics(e, who, 5, 10)
}

// countArtifacts counts the magic artifacts who carries
// (count_generic(who, 0, is_sub_artifact) in olympia/npc.c).
func countArtifacts(w *world.World, who id.EntityID) int {
	ent, _ := w.Get(who)
	n := 0
	for _, it := range ent.Items {
		if ie, ok := w.Get(it.Item); ok && ie.Subkind == model.SubMagicArtifact {
			n += it.Qty
		}
	}
	return n
}

// autoElf is a Faery Hunt: it challenges every intruding stack where it
// stands, deals with prisoners, breeds, and trains while it rules its
// province, otherwise patrolling onward (olympia/npc.c:auto_elf).
//
// A hunt's archers ride stacked beneath its leader and only wait; the
// leader acts for the stack.
func autoElf(e *sim.Engine, who id.EntityID) {
	w := e.World
	if w.StackParent(who) != id.Zero {
		queue(e, who, "wait time 7")
		return
	}
	if elfAttack(e, who) {
		return
	}
	if rnd(w, 1, 10) == 5 {
		executePrisoners(e, who, "%s burns %s at a pyre to the Elven Gods.")
	} else {
		releasePrisoners(e, who, "%s releases %s.")
	}
	if autoDrop(e, who) {
		return
	}
	if breedOkay(w, who) && rnd(w, 1, 10) < 6 {
		queue(e, who, "breed")
		return
	}
	if topDog(w, who) {
		trainTactics(e, who, 5, 10)
		return
	}
	npcMove(e, who)
}

// elfAttack has hunt meet every regular player's stack where it stands,
// and in the sublocations there: friends are greeted, strangers warned, and
// the first warned intruder whose warning has run out is attacked
// (olympia/npc.c:elf_attack).
func elfAttack(e *sim.Engine, hunt id.EntityID) bool {
	if e.World.System.FaeryPlayer == id.Zero {
		return false
	}
	return elfAttackIn(e, hunt, e.World.Subloc(hunt))
}

// elfAttackIn looks for an intruder to attack in where. Having queued an
// attack on the warned noble, it prepends an attack on the stack or
// sublocation that holds him, so the hunt strikes there first and then
// follows up on the noble, as elf_attack does.
func elfAttackIn(e *sim.Engine, hunt, where id.EntityID) bool {
	w := e.World
	loc, ok := w.Get(where)
	if !ok {
		return false
	}
	for _, i := range slices.Clone(loc.Here) {
		ie, ok := w.Get(i)
		if !ok {
			continue
		}
		hit := false
		switch ie.Kind {
		case model.KindLoc:
			hit = elfAttackIn(e, hunt, i)
		case model.KindChar:
			if i == w.StackLeader(hunt) {
				continue
			}
			if target := sim.FaeryHuntEncounter(e, hunt, i, where); target != id.Zero {
				_ = w.SetAttitude(w.System.FaeryPlayer, target, model.AttHostile)
				e.Emit(id.Zero, model.EventSystem, "faery_hunt_attack",
					fmt.Sprintf("Faery hunt attacking %s.", name(w, target)),
					map[string]any{"hunt": hunt.Code(), "target": target.Code()})
				queue(e, hunt, "attack %s", target.Code())
				hit = true
			}
		}
		if hit {
			_ = orders.PrependOrder(w, w.Player(hunt), hunt, "attack "+i.Code())
			return true
		}
	}
	return false
}
