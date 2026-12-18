// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat

import (
	"fmt"
	"slices"
	"strconv"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

func totalNonDamage(side []*Fighter) int {
	sum := 0
	for _, f := range side {
		if !f.IsFort {
			sum += f.Num
		}
	}
	return sum
}

func cannotTakePrisoners(w *world.World, who id.EntityID) bool {
	if w.OnlyDefeatable(who) != id.Zero {
		return true
	}
	if ent, ok := w.Get(who); ok && ent.Subkind == model.SubGarrison {
		return true
	}
	return false
}

func (bc *BattleContext) reconcileVictory(winSide, loseSide []*Fighter) {
	w := bc.World
	winner := leadChar(winSide)
	loser := leadChar(loseSide)
	loserWhere := w.Subloc(loser)
	loserPos := bestHerePos(w, loseSide, loserWhere)

	bc.determinePrisoners(winSide, loseSide)
	bc.combatStopMovement(loser, loseSide)
	if le, ok := w.Get(loser); ok && le.Char != nil {
		le.Char.Guard = false
	}

	bc.deductDead(winSide, id.Zero)
	bc.deductDead(loseSide, winner)
	bc.takePrisoners(winner, loseSide)

	if pos := leadCharPos(winSide); pos >= 0 && winSide[pos].SeizeSlot {
		bc.seizePosition(winner, loserWhere, loserPos)
	}
	bc.demoteUnits(winner, loseSide)
}

// determinePrisoners rolls capture chances for surviving nobles on loseSide
// (olympia/combat.c:determine_prisoners).
func (bc *BattleContext) determinePrisoners(winSide, loseSide []*Fighter) {
	w := bc.World
	leadW := leadChar(winSide)
	noTake := cannotTakePrisoners(w, leadW)

	numW := totalNonDamage(winSide)
	numL := totalNonDamage(loseSide)

	var chance int
	if len(loseSide) > 0 && loseSide[0].IsFort && w.IsShip(loseSide[0].Unit) &&
		subkindOf(w, w.Subloc(loseSide[0].Unit)) == model.SubOcean &&
		leadCharPos(winSide) >= 0 && winSide[leadCharPos(winSide)].SeizeSlot {
		chance = 100
	} else {
		if numL <= 0 {
			chance = 100
		} else {
			chance = 25 * numW / numL
		}
		if chance < 25 {
			chance = 25
		}
		if chance > 75 {
			chance = 75
		}
	}

	for _, f := range loseSide {
		if !f.IsNoble || f.NewHealth <= 0 {
			continue
		}
		// Garrisons cannot be taken prisoner.
		if subkindOf(w, f.Unit) == model.SubGarrison {
			continue
		}
		roll, err := w.System.RNG.Range(1, 100)
		if err != nil || roll > chance {
			continue
		}
		if noTake {
			f.NewHealth = 0
		} else {
			f.Prisoner = true
		}
	}
}

func (bc *BattleContext) takePrisoners(winner id.EntityID, loseSide []*Fighter) {
	w := bc.World
	winLoc := w.Subloc(winner)
	for _, f := range loseSide {
		if !f.IsNoble || !f.Prisoner || f.NewHealth <= 0 {
			continue
		}
		pe, ok := w.Get(f.Unit)
		if !ok || pe.Kind != model.KindChar || pe.Char == nil {
			continue
		}
		bc.Engine.InterruptOrder(f.Unit)

		// Release or transfer any prisoners currently held by the captured noble.
		for _, child := range slices.Clone(pe.Here) {
			if !w.IsPrisoner(child) {
				continue
			}
			ce, ok := w.Get(child)
			if !ok || ce.Char == nil {
				continue
			}
			_ = w.Unstack(child)
			if w.Player(child) == w.Player(winner) || w.IsDefend(winner, child) {
				ce.Char.Prisoner = false
				if w.Subloc(child) != winLoc {
					_ = w.SetWhere(child, winLoc)
				}
				w.TouchLoc(child)
				bc.Engine.EmitTarget(winner, child, model.EventCombat, "combat_prisoner_freed",
					fmt.Sprintf("%s freed prisoner %s!", entityName(w, winner), entityName(w, child)),
					map[string]any{"prisoner": child.Code()})
			} else {
				if w.Subloc(child) != winLoc {
					_ = w.SetWhere(child, winLoc)
				}
				_ = w.JoinStack(child, winner)
				bc.Engine.EmitTarget(winner, child, model.EventCombat, "combat_prisoner_transferred",
					fmt.Sprintf("%s seized prisoner %s.", entityName(w, winner), entityName(w, child)),
					map[string]any{"prisoner": child.Code()})
			}
		}

		// Align location so world.TakePrisoner succeeds even across a structure boundary.
		if w.Subloc(f.Unit) != winLoc {
			_ = w.ExtractStackedUnit(f.Unit)
			_ = w.SetWhere(f.Unit, winLoc)
		}
		if err := w.TakePrisoner(winner, f.Unit); err == nil {
			bc.Engine.EmitTarget(winner, f.Unit, model.EventCombat, "combat_prisoner_taken",
				fmt.Sprintf("%s took %s prisoner!", entityName(w, winner), entityName(w, f.Unit)),
				map[string]any{"captor": winner.Code(), "prisoner": f.Unit.Code()})
		}
	}
}

func (bc *BattleContext) combatStopMovement(loser id.EntityID, loseSide []*Fighter) {
	w := bc.World
	ship := w.Subloc(loser)
	if w.IsShip(ship) {
		if se, ok := w.Get(ship); ok && se.Subloc != nil && se.Subloc.Moving > 0 {
			bc.Engine.InterruptOrder(loser)
			se.Subloc.Moving = 0
			return
		}
	}
	for _, f := range loseSide {
		if !f.IsNoble {
			continue
		}
		if ent, ok := w.Get(f.Unit); ok && ent.Char != nil && ent.Char.Moving > 0 {
			bc.Engine.InterruptOrder(f.Unit)
		}
	}
}

func bestHerePos(w *world.World, side []*Fighter, where id.EntityID) int {
	best := 99999
	for _, f := range side {
		if !f.IsNoble || w.Subloc(f.Unit) != where {
			continue
		}
		if pos := w.HerePos(f.Unit); pos >= 0 && pos < best {
			best = pos
		}
	}
	return best
}

func (bc *BattleContext) seizePosition(winner, loserWhere id.EntityID, loserPos int) {
	w := bc.World
	if loserWhere != w.Subloc(winner) {
		return
	}
	if cur := w.HerePos(winner); loserPos >= 0 && cur >= 0 && loserPos < cur {
		_ = w.PromotePos(winner, loserPos)
	}
}

// demoteUnits causes surviving non-prisoner defeated stack leaders to flee
// from a lost building/ship to the enclosing province or island
// (olympia/combat.c:demote_units).
func (bc *BattleContext) demoteUnits(winner id.EntityID, loseSide []*Fighter) {
	w := bc.World
	for _, f := range loseSide {
		if !f.IsNoble || f.Prisoner {
			continue
		}
		ent, ok := w.Get(f.Unit)
		if !ok || ent.Kind != model.KindChar || ent.Char == nil || ent.Char.Health <= 0 {
			continue
		}
		// INTENT: olympia/combat.c:demote_units() line 3222 writes
		// `!stack_leader(l[i]->unit) == l[i]->unit` which due to C operator
		// precedence evaluates `(!stack_leader) == unit` (always false).
		// We check `w.StackLeader(f.Unit) != f.Unit` so only stack leaders flee.
		if w.StackLeader(f.Unit) != f.Unit {
			continue
		}
		bc.stackFlee(f.Unit, winner)
	}
}

func (bc *BattleContext) stackFlee(who, winner id.EntityID) {
	w := bc.World
	where := w.Subloc(who)
	var toWhere id.EntityID
	if w.IsShip(where) && subkindOf(w, w.Subloc(where)) == model.SubIsland {
		toWhere = w.Subloc(where)
	} else {
		toWhere = w.Province(who)
	}
	if toWhere == id.Zero || subkindOf(w, toWhere) == model.SubOcean {
		return
	}
	if toWhere == where {
		// Move to the end of the location list.
		_ = w.SetWhere(who, where)
		return
	}
	_ = w.Unstack(who)
	_ = w.SetWhere(who, toWhere)
	w.TouchLoc(who)
	bc.Engine.EmitTarget(who, winner, model.EventCombat, "combat_flee",
		fmt.Sprintf("%s flees to %s.", entityName(w, who), entityName(w, toWhere)),
		map[string]any{"to": toWhere.Code()})
}

func subkindOf(w *world.World, eid id.EntityID) model.Subkind {
	if e, ok := w.Get(eid); ok {
		return e.Subkind
	}
	return model.SubNone
}

// checkAllAutoAttacks scans co-located units at priority 3 and triggers
// battles for stack leaders hostile to co-located targets
// (olympia/combat.c:check_all_auto_attacks).
func checkAllAutoAttacks(e *sim.Engine) {
	w := e.World
	chars := w.ByKind(model.KindChar)
	for _, ch := range chars {
		if ch.Kind != model.KindChar || ch.Char == nil {
			continue
		}
		if w.StackParent(ch.ID) != id.Zero || w.IsPrisoner(ch.ID) {
			continue
		}
		if ch.Char.Health != 100 && ch.Char.Health != -1 {
			continue
		}
		checkAutoAttackUnit(e, ch.ID)
	}
}

func checkAutoAttackUnit(e *sim.Engine, who id.EntityID) {
	w := e.World
	if inSafeHaven(w, who) {
		return
	}
	where := w.Subloc(who)
	if where == id.Zero {
		return
	}
	if w.LocDepth(where) == model.DepthProvince &&
		(w.WeatherHere(where, model.SubFog) > 0 || w.WeatherHere(where, model.SubMist) > 0) {
		return
	}

	attacked := false
	for _, cand := range w.AllHere(where) {
		if cand == who {
			continue
		}
		hostile := w.IsHostile(who, cand)
		if !hostile {
			if we, ok := w.Get(who); ok && we.Subkind == model.SubGarrison && we.Misc != nil &&
				slices.Contains(we.Misc.GarrHost, cand) {
				hostile = true
			}
		}
		if !hostile {
			continue
		}
		ce, ok := w.Get(cand)
		if !ok {
			continue
		}
		var target id.EntityID
		if ce.Kind == model.KindChar {
			if w.IsPrisoner(cand) || w.Subloc(cand) != where {
				continue
			}
			target = w.StackLeader(cand)
			if target == w.StackLeader(who) {
				continue
			}
			if n := w.OnlyDefeatable(target); n != id.Zero && w.HasItem(who, n) == 0 {
				continue
			}
		} else if w.IsLocOrShip(cand) {
			if ce.Kind == model.KindLoc && ce.Loc != nil && ce.Loc.Hidden && !w.IsKnown(who, cand) {
				continue
			}
			targWho := locTarget(w, cand)
			if targWho == id.Zero || (w.Player(who) != id.Zero && w.Player(who) == w.Player(targWho)) {
				continue
			}
			target = cand
		} else {
			continue
		}

		e.EmitTarget(who, target, model.EventCombat, "auto_attack",
			fmt.Sprintf("%s auto-attacks %s!", entityName(w, who), entityName(w, target)),
			map[string]any{"attacker": who.Code(), "target": target.Code()})
		RegularCombat(e, who, target, false, id.Zero)
		attacked = true
		break
	}

	if !attacked && w.IsShip(where) {
		outer := w.Subloc(where)
		if oe, ok := w.Get(outer); ok {
			for _, shipID := range slices.Clone(oe.Here) {
				if shipID == where || !w.IsShip(shipID) || !w.IsHostile(who, shipID) {
					continue
				}
				if w.BuildingOwner(shipID) == id.Zero {
					continue
				}
				e.EmitTarget(who, shipID, model.EventCombat, "auto_attack",
					fmt.Sprintf("%s auto-attacks %s!", entityName(w, who), entityName(w, shipID)),
					map[string]any{"attacker": who.Code(), "target": shipID.Code()})
				RegularCombat(e, selectAttacker(w, who, shipID), shipID, false, id.Zero)
				break
			}
		}
	}
}

// cmdExecute implements EXECUTE [prisoner] (olympia/combat.c:v_execute).
func cmdExecute(ctx *sim.Context) (int, bool) {
	w := ctx.World
	ent, ok := w.Get(ctx.Who)
	if !ok {
		return 0, false
	}
	if len(ctx.Args) < 1 {
		anyExec := false
		for _, child := range slices.Clone(ent.Here) {
			if w.IsPrisoner(child) {
				executePrisoner(ctx.Engine, ctx.Who, child)
				anyExec = true
			}
		}
		if !anyExec {
			ctx.Engine.Emit(ctx.Who, model.EventCombat, "execute_none", "No prisoners to execute.", nil)
		}
		return 0, true
	}

	prisID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil || !w.HasPrisoner(ctx.Who, prisID) {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "execute_error",
			fmt.Sprintf("Don't have a prisoner %s.", ctx.Args[0]), nil)
		return 0, false
	}
	executePrisoner(ctx.Engine, ctx.Who, prisID)
	return 0, true
}

func executePrisoner(e *sim.Engine, who, pris id.EntityID) {
	w := e.World
	e.EmitTarget(who, pris, model.EventCombat, "prisoner_executed",
		fmt.Sprintf("%s executes %s!", entityName(w, who), entityName(w, pris)),
		map[string]any{"executioner": who.Code(), "prisoner": pris.Code()})
	KillChar(e, pris, who, DeathBody)
	// If the prisoner survived via Survive fatal wound [3483], they escape
	// captivity (olympia/combat.c:204-208).
	if pe, ok := w.Get(pris); ok && pe.Kind == model.KindChar && pe.Char != nil && pe.Char.Health > 0 && pe.Char.Prisoner {
		pe.Char.Prisoner = false
		_ = w.Unstack(pris)
		w.TouchLoc(pris)
		e.EmitTarget(who, pris, model.EventCombat, "prisoner_survived_execution",
			fmt.Sprintf("%s miraculously is still alive and escapes!", entityName(w, pris)),
			map[string]any{"prisoner": pris.Code()})
	}
}

func countFighters(e *sim.Engine, who id.EntityID, minAttack int) int {
	w := e.World
	total := 0
	for _, member := range w.StackMembers(who) {
		me, ok := w.Get(member)
		if !ok {
			continue
		}
		for _, entry := range me.Items {
			if entry.Qty <= 0 {
				continue
			}
			it := e.ItemDef(entry.Item)
			if it != nil && it.Attack >= minAttack {
				total += entry.Qty
			}
		}
	}
	return total
}

func locGuarded(w *world.World, where, exceptPlayer id.EntityID) id.EntityID {
	le, ok := w.Get(where)
	if !ok {
		return id.Zero
	}
	for _, child := range le.Here {
		ce, ok := w.Get(child)
		if !ok || ce.Kind != model.KindChar || ce.Char == nil {
			continue
		}
		if ce.Char.Guard && w.Player(child) != exceptPlayer {
			return child
		}
	}
	// Also check province garrison if present and not owned by same player.
	if g := garrisonHere(w, w.Province(where)); g != id.Zero && w.Player(g) != exceptPlayer {
		return g
	}
	return id.Zero
}

// cmdPillageStart implements PILLAGE [flag] (olympia/combat.c:v_pillage).
func cmdPillageStart(ctx *sim.Context) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	flag := 0
	if len(ctx.Args) >= 1 {
		if f, err := strconv.Atoi(ctx.Args[0]); err == nil {
			flag = f
		}
	}

	skirmAtt := 1
	if it := ctx.Engine.ItemDef(ItemSkirmisher); it != nil && it.Attack > 0 {
		skirmAtt = it.Attack
	}
	if countFighters(ctx.Engine, ctx.Who, skirmAtt) < 10 {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "pillage_error",
			"At least 10 fighters are needed to pillage.", nil)
		return 0, false
	}
	if inSafeHaven(w, ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "pillage_safe",
			"Pillaging is not permitted in safe havens.", nil)
		return 0, false
	}
	if w.StackLeader(ctx.Who) != ctx.Who {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "pillage_not_leader",
			"Only the stack leader may pillage.", nil)
		return 0, false
	}

	if guard := locGuarded(w, where, w.Player(ctx.Who)); guard != id.Zero {
		ctx.Engine.EmitTarget(ctx.Who, guard, model.EventCombat, "pillage_guarded",
			fmt.Sprintf("%s is protected by guards.", entityName(w, where)),
			map[string]any{"guard": guard.Code()})
		if flag == 0 {
			return 0, false
		}
		if RegularCombat(ctx.Engine, ctx.Who, guard, false, ctx.Who) != OutcomeAttackerWon {
			return 0, false
		}
	}

	ctx.Cmd.Data = map[string]int{"flag": flag, "looted": 0}
	return 7, true
}

// resistPillage raises a peasant mob in prov one time in three when a
// pillage ends, and one mob in three attacks the pillager at once
// (olympia/combat.c:end_pillage).
func resistPillage(e *sim.Engine, pillager, prov id.EntityID) {
	w := e.World
	if n, err := w.System.RNG.Range(1, 3); err != nil || n != 1 {
		return
	}
	mob := sim.CreatePeasantMob(e, prov)
	if mob == id.Zero {
		return
	}
	msg := fmt.Sprintf("%s has formed to resist pillaging.", entityName(w, mob))
	data := map[string]any{"mob": mob.Code(), "pillager": pillager.Code()}
	e.Emit(pillager, model.EventCombat, "pillage_mob", msg, data)
	e.EmitLocation(prov, mob, model.EventCombat, "pillage_mob_formed", msg, data)
	if n, err := w.System.RNG.Range(1, 3); err == nil && n == 1 {
		_ = orders.QueueOrder(w, w.Player(mob), mob, "attack "+pillager.Code())
		e.LoadOrders(mob)
	}
}

// cmdPillageFinish executes one day of pillaging (olympia/combat.c:d_pillage).
func cmdPillageFinish(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	prov := w.Province(ctx.Who)
	flag := ctx.Cmd.Data["flag"]
	men := countFighters(ctx.Engine, ctx.Who, 1)

	finishPillage := func() {
		looted := ctx.Cmd.Data["looted"]
		ctx.Engine.EmitLocation(prov, ctx.Who, model.EventCombat, "pillage_complete",
			fmt.Sprintf("%s pillaged %s, yielding %d gold.", entityName(w, ctx.Who), entityName(w, prov), looted),
			map[string]any{"province": prov.Code(), "gold": looted})
		resistPillage(ctx.Engine, ctx.Who, prov)
	}

	if men < 10 {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "pillage_error",
			"At least 10 fighters are needed to pillage.", nil)
		finishPillage()
		return true, false
	}
	peasants := w.HasItem(prov, ItemPeasant)
	if peasants < 100 {
		ctx.Engine.Emit(ctx.Who, model.EventCombat, "pillage_no_peasants",
			"Too few peasants to pillage.", nil)
		finishPillage()
		return true, false
	}
	if inSafeHaven(w, ctx.Who) || w.StackLeader(ctx.Who) != ctx.Who {
		finishPillage()
		return true, false
	}

	if guard := locGuarded(w, w.Subloc(ctx.Who), w.Player(ctx.Who)); guard != id.Zero {
		if flag == 0 {
			finishPillage()
			return true, false
		}
		if RegularCombat(ctx.Engine, ctx.Who, guard, false, ctx.Who) != OutcomeAttackerWon {
			finishPillage()
			return true, false
		}
	}

	amount := men / 10
	if peasants-amount < 100 {
		amount = peasants - 99
	}
	if amount < 0 {
		amount = 0
	}
	w.SubItem(prov, ItemPeasant, amount)

	goldAmt := amount * 2
	if avail := w.HasItem(prov, sim.ItemGold); avail < goldAmt {
		goldAmt = avail
	}
	if goldAmt > 0 {
		w.SubItem(prov, sim.ItemGold, goldAmt)
		_ = w.AddItem(ctx.Who, sim.ItemGold, goldAmt)
		ctx.Cmd.Data["looted"] += goldAmt
	}

	if pe, ok := w.Get(prov); ok {
		if pe.Subloc == nil {
			pe.Subloc = &model.Sublocation{}
		}
		pe.Subloc.Loot++
	}

	if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		finishPillage()
		return true, true
	}
	return false, true
}
