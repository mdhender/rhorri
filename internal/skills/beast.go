// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Beastmastery item IDs (olympia/oly.h).
const (
	ItemWildHorse   id.EntityID = 51
	ItemRidingHorse id.EntityID = 52
	ItemWarmount    id.EntityID = 53
	ItemPegasus     id.EntityID = 54
	ItemNazgul      id.EntityID = 55
	ItemOx          id.EntityID = 76
	ItemRatspider   id.EntityID = 81
	ItemCentaur     id.EntityID = 271
	ItemMinotaur    id.EntityID = 272
	ItemSpider      id.EntityID = 278
	ItemRat         id.EntityID = 279
	ItemLion        id.EntityID = 280
	ItemBird        id.EntityID = 281
	ItemLizard      id.EntityID = 282
	ItemChimera     id.EntityID = 284
	ItemHarpie      id.EntityID = 285
	ItemDragon      id.EntityID = 286
	ItemGorgon      id.EntityID = 288
)

const (
	breedPietyCost    = 3
	breedBaseAccident = 5
	breedDragonAcc    = 13
	dataBreedItem1    = "breed_item1"
	dataBreedItem2    = "breed_item2"
	dataCaptureTarget = "capture_target"
)

type breedPair struct {
	i1, i2 id.EntityID
	result id.EntityID
}

// breedTable mirrors breed_tbl in olympia/beast.c.
var breedTable = []breedPair{
	{ItemPeasant, ItemOx, ItemMinotaur},
	{ItemPeasant, ItemWildHorse, ItemCentaur},
	{ItemWildHorse, ItemWildHorse, ItemWildHorse},
	{ItemLion, ItemLizard, ItemChimera},
	{ItemPeasant, ItemLion, ItemHarpie},
	{ItemLizard, ItemBird, ItemDragon},
	{ItemWildHorse, ItemBird, ItemPegasus},
	{ItemPeasant, ItemLizard, ItemGorgon},
	{ItemRat, ItemSpider, ItemRatspider},
	{ItemPegasus, ItemDragon, ItemNazgul},
}

// normalBreedUnion reports whether breeding b1 and b2 is a normal livestock
// union that requires no piety or holy symbol (olympia/beast.c:normal_union).
func normalBreedUnion(b1, b2 id.EntityID) bool {
	return (b1 == ItemRidingHorse || b1 == ItemWarmount || b1 == ItemOx) && b1 == b2
}

func breedTranslate(item id.EntityID) id.EntityID {
	switch item {
	case ItemRidingHorse, ItemWarmount:
		return ItemWildHorse
	default:
		return item
	}
}

func findBreedOffspring(e *sim.Engine, i1, i2 id.EntityID) id.EntityID {
	a := breedTranslate(i1)
	b := breedTranslate(i2)
	for _, entry := range breedTable {
		if (entry.i1 == a && entry.i2 == b) || (entry.i1 == b && entry.i2 == a) {
			return entry.result
		}
	}
	if a == b {
		if it := e.ItemDef(a); it != nil && it.Animal {
			return a
		}
	}
	return id.Zero
}

// --- Bird spy [2231] (olympia/beast.c:v_bird_spy, d_bird_spy) ---

func isLocOrShip(w *world.World, eid id.EntityID) bool {
	ent, ok := w.Get(eid)
	if !ok {
		return false
	}
	return ent.Kind == model.KindLoc || w.IsShip(eid)
}

func startBirdSpy(ctx *sim.Context) (int, bool) {
	w, who := ctx.World, ctx.Who
	where := w.Subloc(who)
	if w.IsShip(where) {
		where = w.Subloc(where)
	}
	if len(ctx.Args) < 1 {
		return 0, religionFail(ctx, "bird_spy_error", "Specify what location the bird should spy on.")
	}

	var targ id.EntityID
	if parsed, ok := parseEntityArg(ctx.Args, 0); ok && isLocOrShip(w, parsed) {
		targ = parsed
	} else {
		ex, reason := sim.ResolveExit(w, who, where, ctx.Args[0], true, true)
		if ex == nil {
			return 0, religionFail(ctx, "bird_spy_error", reason)
		}
		targ = ex.Destination
	}

	if w.Province(targ) != w.Province(who) {
		adjacent := false
		for _, ex := range w.ExitsFromLoc(who, where) {
			if ex.Destination == targ {
				adjacent = true
				break
			}
		}
		if !adjacent {
			return 0, religionFail(ctx, "bird_spy_range",
				"The location to be spied upon must be a sublocation in the same province or a neighboring location.")
		}
	}

	ctx.Cmd.Target = targ
	return ctx.Cmd.Wait, true
}

// finishBirdSpy delivers the bird's report on the target location.
//
// INTENT: olympia/beast.c:d_bird_spy calls use_piety() before olympia/use.c:d_use
// also calls use_piety(), charging 2 piety instead of 1; doc/r.texi "Bird spy
// [2231]" states a cost of 1 piety, which spendReligionUse deducts once.
func finishBirdSpy(ctx *sim.Context) (bool, bool) {
	w, targ := ctx.World, ctx.Cmd.Target
	if !isLocOrShip(w, targ) {
		return true, religionFail(ctx, "bird_spy_error", fmt.Sprintf("%s is not a location.", targ))
	}
	var chars []string
	for _, cid := range w.AllCharsIn(targ) {
		if !w.CharReallyHidden(cid) {
			chars = append(chars, cid.Code())
		}
	}
	var sublocs []string
	if te, ok := w.Get(targ); ok {
		for _, child := range te.Here {
			ce, ok := w.Get(child)
			if !ok {
				continue
			}
			if ce.Kind == model.KindLoc || w.IsShip(child) {
				if ce.Loc != nil && ce.Loc.Hidden && !w.IsKnown(ctx.Who, child) {
					continue
				}
				sublocs = append(sublocs, child.Code())
			}
		}
	}
	ctx.Engine.Emit(ctx.Who, model.EventReligion, "bird_spy_report",
		fmt.Sprintf("The bird returns with a report on %s.", entityName(w, targ)),
		map[string]any{
			"target":  targ.Code(),
			"chars":   chars,
			"sublocs": sublocs,
		})
	return true, true
}

// --- Breed beasts [2233] / BREED (olympia/beast.c:v_breed, d_breed) ---

func checkBreedArgs(ctx *sim.Context) (id.EntityID, id.EntityID, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if len(ctx.Args) < 2 {
		e.Emit(who, model.EventSkill, "breed_error", "Usage: breed <item> <item>", nil)
		return id.Zero, id.Zero, false
	}
	i1, ok1 := parseEntityArg(ctx.Args, 0)
	if !ok1 || entity(e, i1) == nil || entity(e, i1).Kind != model.KindItem {
		e.Emit(who, model.EventSkill, "breed_error", fmt.Sprintf("%s is not an item.", ctx.Args[0]), nil)
		return id.Zero, id.Zero, false
	}
	i2, ok2 := parseEntityArg(ctx.Args, 1)
	if !ok2 || entity(e, i2) == nil || entity(e, i2).Kind != model.KindItem {
		e.Emit(who, model.EventSkill, "breed_error", fmt.Sprintf("%s is not an item.", ctx.Args[1]), nil)
		return id.Zero, id.Zero, false
	}
	if w.HasItem(who, i1) < 1 {
		e.Emit(who, model.EventSkill, "breed_missing", fmt.Sprintf("Don't have any %s.", i1), nil)
		return id.Zero, id.Zero, false
	}
	if w.HasItem(who, i2) < 1 {
		e.Emit(who, model.EventSkill, "breed_missing", fmt.Sprintf("Don't have any %s.", i2), nil)
		return id.Zero, id.Zero, false
	}
	if i1 == i2 && w.HasItem(who, i1) < 2 {
		e.Emit(who, model.EventSkill, "breed_missing", fmt.Sprintf("Don't have two %s.", i1), nil)
		return id.Zero, id.Zero, false
	}
	return i1, i2, true
}

func cmdBreedStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !checkStandaloneSkill(ctx, SkillBreedBeasts) {
		return 0, false
	}
	i1, i2, ok := checkBreedArgs(ctx)
	if !ok {
		return 0, false
	}
	if !normalBreedUnion(i1, i2) {
		if inSafeNow(w, who) {
			return 0, religionFail(ctx, "prayer_safe_haven", "The gods cannot answer prayers in safe havens.")
		}
		if priestOf(e, who) != SkillDol {
			return 0, religionFail(ctx, "prayer_wrong_god", "You must be a priest of Dol to use that prayer.")
		}
		if !hasHolySymbol(e, who) {
			return 0, religionFail(ctx, "prayer_no_symbol", "A holy symbol is required for that breeding.")
		}
		// INTENT: olympia/beast.c:v_breed checks has_piety(who, skill_piety(2233))
		// which is 0 because piety was moved into d_breed (3 piety); doc/r.texi
		// "Breed beasts [2233]" specifies 3 piety for non-normal unions, so check
		// for 3 piety up front to avoid wasting 7 days.
		if !hasPiety(e, who, breedPietyCost) {
			return 0, religionFail(ctx, "prayer_no_piety", "You don't have the piety required to use that prayer.")
		}
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataBreedItem1] = int(i1)
	ctx.Cmd.Data[dataBreedItem2] = int(i2)
	wait := 7
	if ctx.Cmd.Line != "use" && SkillLevel(e, who, SkillBreedBeasts) > 1 {
		wait--
	}
	return wait, true
}

func cmdBreedFinish(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	i1 := id.EntityID(ctx.Cmd.Data[dataBreedItem1])
	i2 := id.EntityID(ctx.Cmd.Data[dataBreedItem2])
	if i1 == id.Zero || i2 == id.Zero {
		return true, false
	}
	if w.HasItem(who, i1) < 1 {
		e.Emit(who, model.EventSkill, "breed_missing", fmt.Sprintf("Don't have any %s.", i1), nil)
		return true, false
	}
	if w.HasItem(who, i2) < 1 {
		e.Emit(who, model.EventSkill, "breed_missing", fmt.Sprintf("Don't have any %s.", i2), nil)
		return true, false
	}
	if i1 == i2 && w.HasItem(who, i1) < 2 {
		e.Emit(who, model.EventSkill, "breed_missing", fmt.Sprintf("Don't have two %s.", i1), nil)
		return true, false
	}

	if normalBreedUnion(i1, i2) {
		offspring := findBreedOffspring(e, i1, i2)
		_ = w.AddItem(who, offspring, 1)
		e.Emit(who, model.EventSkill, "breed_produced",
			fmt.Sprintf("Produced one %s.", e.ItemName(offspring)),
			map[string]any{"item": offspring.Code(), "normal": true})
		awardStandaloneExp(ctx, SkillBreedBeasts)
		return true, true
	}

	if inSafeNow(w, who) {
		return true, religionFail(ctx, "prayer_safe_haven", "The gods cannot answer prayers in safe havens.")
	}
	if priestOf(e, who) != SkillDol {
		return true, religionFail(ctx, "prayer_wrong_god", "You must be a priest of Dol to use that prayer.")
	}
	if !hasHolySymbol(e, who) {
		return true, religionFail(ctx, "prayer_no_symbol", "A holy symbol is required for that breeding.")
	}
	if !usePiety(e, who, breedPietyCost) {
		return true, religionFail(ctx, "prayer_no_piety", "You don't have the piety required to use that prayer.")
	}

	offspring := findBreedOffspring(e, i1, i2)
	acc := breedBaseAccident
	if offspring == ItemDragon {
		acc = breedDragonAcc
	}
	if i1 == i2 {
		acc *= 2
	}
	if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= acc {
		w.SubItem(who, i1, 1)
		e.Emit(who, model.EventSkill, "breed_accident",
			fmt.Sprintf("One %s was killed in the breeding attempt.", e.ItemName(i1)),
			map[string]any{"item": i1.Code()})
	}
	if i1 != i2 {
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= acc {
			w.SubItem(who, i2, 1)
			e.Emit(who, model.EventSkill, "breed_accident",
				fmt.Sprintf("One %s was killed in the breeding attempt.", e.ItemName(i2)),
				map[string]any{"item": i2.Code()})
		}
	}

	if offspring == id.Zero {
		e.Emit(who, model.EventSkill, "breed_failed", "No offspring was produced.", nil)
		return true, false
	}
	if roll, err := w.System.RNG.Range(1, 4); err == nil && roll == 1 {
		e.Emit(who, model.EventSkill, "breed_failed", "No offspring was produced.", nil)
		return true, false
	}

	_ = w.AddItem(who, offspring, 1)
	e.Emit(who, model.EventSkill, "breed_produced",
		fmt.Sprintf("Produced one %s.", e.ItemName(offspring)),
		map[string]any{"item": offspring.Code(), "normal": false})
	awardStandaloneExp(ctx, SkillBreedBeasts)
	return true, true
}

// --- Capture beasts [2232] (olympia/beast.c:v_capture_beasts, d_capture_beasts) ---

func checkCaptureBeastsTarget(ctx *sim.Context, target id.EntityID) bool {
	w, who := ctx.World, ctx.Who
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar {
		return religionFail(ctx, "capture_bad_target", fmt.Sprintf("You cannot capture beasts from %s.", target))
	}
	if !w.CharHere(who, target) {
		return religionFail(ctx, "capture_not_here", fmt.Sprintf("%s is not here.", entityName(w, target)))
	}
	if w.IsPrisoner(target) {
		return religionFail(ctx, "capture_prisoner", "Cannot capture beasts from prisoners.")
	}
	if who == target {
		return religionFail(ctx, "capture_self", "Can't capture beasts from oneself.")
	}
	if w.StackLeader(who) == w.StackLeader(target) {
		return religionFail(ctx, "capture_same_stack", "Can't capture beasts from a member of the same stack.")
	}
	return true
}

func startCaptureBeasts(ctx *sim.Context) (int, bool) {
	target, ok := targetArg(ctx, "a target")
	if !ok {
		return 0, false
	}
	if !checkCaptureBeastsTarget(ctx, target) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataCaptureTarget] = int(target)
	return ctx.Cmd.Wait, true
}

// selectRandomBeast picks a random animal from target's stack via reservoir
// sampling (olympia/beast.c:get_random_beast).
func selectRandomBeast(e *sim.Engine, target id.EntityID) (beastItem id.EntityID, from id.EntityID, isNI bool) {
	w := e.World
	sum := 0
	for _, member := range w.StackMembers(target) {
		me, ok := w.Get(member)
		if !ok || me.Char == nil {
			continue
		}
		if me.Subkind == model.SubNI && me.Char.UnitItem != id.Zero {
			if it := e.ItemDef(me.Char.UnitItem); it != nil && it.Animal {
				sum++
				if roll, err := w.System.RNG.Range(1, sum); err == nil && roll == 1 {
					beastItem = me.Char.UnitItem
					from = member
					isNI = true
				}
			}
		}
		for _, entry := range me.Items {
			if entry.Qty <= 0 {
				continue
			}
			if it := e.ItemDef(entry.Item); it != nil && it.Animal {
				sum += entry.Qty
				if roll, err := w.System.RNG.Range(1, sum); err == nil && roll <= entry.Qty {
					beastItem = entry.Item
					from = member
					isNI = false
				}
			}
		}
	}
	return beastItem, from, isNI
}

func finishCaptureBeasts(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := id.EntityID(ctx.Cmd.Data[dataCaptureTarget])
	if !checkCaptureBeastsTarget(ctx, target) {
		return true, false
	}

	beastType, from, isNI := selectRandomBeast(e, target)
	if beastType == id.Zero {
		return true, religionFail(ctx, "capture_none",
			fmt.Sprintf("%s has no beasts that you can capture.", entityName(w, target)))
	}
	it := e.ItemDef(beastType)
	if it == nil || !it.Animal {
		return true, religionFail(ctx, "capture_none",
			fmt.Sprintf("%s has no beasts that you can capture.", entityName(w, target)))
	}

	cost := int(float64(it.Attack+it.Defense)/50.0 + 1.5)
	if !hasPiety(e, who, cost) {
		return true, religionFail(ctx, "capture_no_piety",
			fmt.Sprintf("You lack the piety to lure a beast from %s.", entityName(w, target)))
	}

	if !isNI {
		if w.SubItem(from, beastType, 1) < 1 {
			return true, religionFail(ctx, "capture_failed", "For some reason, you capture no beast.")
		}
		_ = w.AddItem(who, beastType, 1)
		usePiety(e, who, cost)
		e.Emit(who, model.EventReligion, "capture_beasts",
			fmt.Sprintf("You capture a %s from %s!", e.ItemName(beastType), entityName(w, target)),
			map[string]any{"item": beastType.Code(), "from": target.Code(), "piety": cost})
		return true, true
	}

	// Capturing a SubNI beast unit disbands the unit wrapper, transfers its
	// giveable inventory, and adds the beast item to the priest (olympia/beast.c:602,
	// olympia/stack.c:take_prisoner).
	usePiety(e, who, cost)
	disbandCapturedBeast(ctx, from)
	_ = w.AddItem(who, beastType, 1)
	e.Emit(who, model.EventReligion, "capture_beasts",
		fmt.Sprintf("You capture %s!", entityName(w, target)),
		map[string]any{"item": beastType.Code(), "from": target.Code(), "piety": cost, "disbanded": from.Code()})
	return true, true
}

func disbandCapturedBeast(ctx *sim.Context, beast id.EntityID) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ent, ok := w.Get(beast)
	if !ok {
		return
	}
	// Release any prisoners held by the beast.
	for _, child := range slices.Clone(ent.Here) {
		if w.IsPrisoner(child) {
			if ce, ok := w.Get(child); ok && ce.Char != nil {
				ce.Char.Prisoner = false
			}
			_ = w.Unstack(child)
			w.TouchLoc(child)
		}
	}
	// Transfer giveable items to captor.
	for _, entry := range slices.Clone(ent.Items) {
		if entry.Qty <= 0 {
			continue
		}
		if it := e.ItemDef(entry.Item); it != nil && it.Ungiveable {
			w.SubItem(beast, entry.Item, entry.Qty)
			continue
		}
		taken := w.SubItem(beast, entry.Item, entry.Qty)
		if taken > 0 {
			_ = w.AddItem(who, entry.Item, taken)
			if ie, ok := w.Get(entry.Item); ok && ie.Item != nil && ie.Item.WhoHas == beast {
				ie.Item.WhoHas = who
			}
		}
	}
	// Return NPC spawning cookie to home location if any.
	if ent.Misc != nil && ent.Misc.NPCHome != id.Zero && ent.Misc.NPCCookie != id.Zero {
		if _, ok := w.Get(ent.Misc.NPCHome); ok {
			_ = w.AddItem(ent.Misc.NPCHome, ent.Misc.NPCCookie, 1)
		}
		ent.Misc.NPCHome = id.Zero
		ent.Misc.NPCCookie = id.Zero
	}
	e.InterruptOrder(beast)
	_ = w.ExtractStackedUnit(beast)
	flushUnitOrders(w, beast)
	_ = w.SetLord(beast, id.Zero)
	_ = w.SetWhere(beast, id.Zero)
	ent.Trades = nil
	ent.Command = nil
	ent.Kind = model.KindDeadChar
	ent.Subkind = model.SubNone
	ent.Char = nil
}

// --- Use beasts in battle [1195] (olympia/combat.c:v_use_beasts) ---

func startPracticeSkill(ctx *sim.Context, sk id.EntityID) (int, bool) {
	ctx.Args = []string{sk.Code()}
	ctx.Cmd.Args = slices.Clone(ctx.Args)
	return cmdPracticeStart(ctx)
}

func startUseBeasts(ctx *sim.Context) (int, bool) {
	return startPracticeSkill(ctx, SkillUseBeasts)
}

func finishPracticeViaUse(ctx *sim.Context) (bool, bool) {
	return cmdPracticeFinish(ctx)
}
