// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Deity prayers of the eight churches (olympia/relig.c lines 851-2482).
// Each start runs the C v_ check and each finish the d_ check and effect;
// USE checks and spends piety, holy symbols, and holy plants.

// Items the deity prayers make or bless (olympia/oly.h).
const (
	ItemElf     id.EntityID = 25
	ItemFanatic id.EntityID = 28
)

// Church school ids (olympia/oly.h).
const (
	SkillHalon  id.EntityID = 2600
	SkillHam    id.EntityID = 2400
	SkillTimeid id.EntityID = 2300
)

// prayerDays is how long most deity blessings last.
const prayerDays = 30

func addPrayerEffect(ctx *sim.Context, on id.EntityID, ef model.Effect) bool {
	if err := ctx.World.AddEffect(on, ef); err != nil {
		return religionFail(ctx, "prayer_no_effect", "For some reason, the prayer fails to take effect.")
	}
	return true
}

func prayerDone(ctx *sim.Context, code, msg string, data map[string]any) {
	ctx.Engine.Emit(ctx.Who, model.EventReligion, code, msg, data)
}

// startCheck adapts a check used both when a prayer starts and when it
// completes into a start function.
func startCheck(check func(ctx *sim.Context) bool) func(ctx *sim.Context) (int, bool) {
	return func(ctx *sim.Context) (int, bool) {
		if !check(ctx) {
			return 0, false
		}
		return ctx.Cmd.Wait, true
	}
}

// startPrayer starts a prayer with no checks of its own.
func startPrayer(ctx *sim.Context) (int, bool) { return ctx.Cmd.Wait, true }

// --- Trails (Anteus [2130, 2131], Timeid [2330, 2331]) ---

// startFindTrail speeds the priest's next move into his holy terrain
// (olympia/relig.c:v_find_mountain_trail, v_find_forest_trail).
func startFindTrail(ctx *sim.Context) (int, bool) {
	if !addPrayerEffect(ctx, ctx.Who, model.Effect{Type: model.EffectFastMove, Days: 2, Data: 1}) {
		return 0, false
	}
	god := "Anteus"
	terrain := "mountains"
	if priestOf(ctx.Engine, ctx.Who) == SkillTimeid {
		god, terrain = "Timeid", "forests"
	}
	prayerDone(ctx, "trail_found", fmt.Sprintf("%s reveals to %s all the trails into adjacent %s.", god, ctx.Who, terrain), nil)
	return ctx.Cmd.Wait, true
}

func obscureTrailCheck(terrain model.Subkind, name string) func(ctx *sim.Context) bool {
	return func(ctx *sim.Context) bool {
		if subkindOf(ctx.Engine, ctx.World.Province(ctx.Who)) != terrain {
			return religionFail(ctx, "trail_wrong_terrain",
				fmt.Sprintf("You must be in a %s province to obscure its trails.", name))
		}
		return true
	}
}

// finishObscureTrail doubles the trip into the priest's province for 30
// days (olympia/relig.c:d_obscure_mountain_trail, d_obscure_forest_trail).
func finishObscureTrail(terrain model.Subkind, name string) func(ctx *sim.Context) (bool, bool) {
	check := obscureTrailCheck(terrain, name)
	return func(ctx *sim.Context) (bool, bool) {
		if !check(ctx) {
			return true, false
		}
		prov := ctx.World.Province(ctx.Who)
		if !addPrayerEffect(ctx, prov, model.Effect{Type: model.EffectSlowMove, Days: prayerDays, Data: 1}) {
			return true, false
		}
		prayerDone(ctx, "trail_obscured", fmt.Sprintf("The trails into %s are obscured.", prov),
			map[string]any{"province": prov.Code()})
		return true, true
	}
}

// --- Mines (Anteus [2132-2134]) ---

func inMineShaft(ctx *sim.Context) bool {
	if subkindOf(ctx.Engine, ctx.World.Subloc(ctx.Who)) != model.SubMineShaft {
		return religionFail(ctx, "prayer_needs_mine", "The target of this prayer should be a mine shaft.")
	}
	return true
}

// finishMineEffect hangs a 30-day blessing on the priest's mine shaft
// (olympia/relig.c:d_improve_mining, d_protect_mine).
func finishMineEffect(t model.EffectType, what string) func(ctx *sim.Context) (bool, bool) {
	return func(ctx *sim.Context) (bool, bool) {
		if !inMineShaft(ctx) {
			return true, false
		}
		where := ctx.World.Subloc(ctx.Who)
		if !addPrayerEffect(ctx, where, model.Effect{Type: t, Days: prayerDays, Data: 1}) {
			return true, false
		}
		prayerDone(ctx, "mine_blessed", fmt.Sprintf("%s %s for one month.", where, what),
			map[string]any{"mine": where.Code()})
		return true, true
	}
}

// finishConcealMine hides the priest's mine shaft for good; his faction
// still knows it (olympia/relig.c:d_conceal_mine).
func finishConcealMine(ctx *sim.Context) (bool, bool) {
	if !inMineShaft(ctx) {
		return true, false
	}
	where := ctx.World.Subloc(ctx.Who)
	concealLoc(ctx, where)
	return true, true
}

func concealLoc(ctx *sim.Context, where id.EntityID) {
	ent, _ := ctx.World.Get(where)
	if ent.Loc == nil {
		ent.Loc = &model.Location{}
	}
	ent.Loc.Hidden = true
	ctx.World.SetKnown(ctx.Who, where)
	prayerDone(ctx, "loc_concealed", fmt.Sprintf("%s is now concealed.", where), map[string]any{"where": where.Code()})
}

// --- Buildings (Anteus [2135, 2136], Timeid [2334]) ---

// buildingTarget reads the prayer's target building and checks the priest
// is in it or in its province.
func buildingTarget(ctx *sim.Context, verb string) (id.EntityID, bool) {
	w := ctx.World
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || w.LocDepth(target) != model.DepthBuild {
		return id.Zero, religionFail(ctx, "prayer_needs_building", "The target of this prayer should be a building.")
	}
	ctx.Cmd.Target = target
	if w.Subloc(ctx.Who) != target && w.Province(ctx.Who) != w.Province(target) {
		return id.Zero, religionFail(ctx, "prayer_building_far",
			fmt.Sprintf("You must be in the same province as a building to %s it.", verb))
	}
	return target, true
}

// startBuildingEffect and finishBuildingEffect hang a 30-day blessing on a
// building (olympia/relig.c:v_bless_fort, d_bless_fort, v_improve_fort,
// d_improve_fort).
func startBuildingEffect(verb string) func(ctx *sim.Context) (int, bool) {
	return func(ctx *sim.Context) (int, bool) {
		if _, ok := buildingTarget(ctx, verb); !ok {
			return 0, false
		}
		return ctx.Cmd.Wait, true
	}
}

func finishBuildingEffect(t model.EffectType, data int, verb, done string) func(ctx *sim.Context) (bool, bool) {
	return func(ctx *sim.Context) (bool, bool) {
		target, ok := buildingTarget(ctx, verb)
		if !ok {
			return true, false
		}
		if !addPrayerEffect(ctx, target, model.Effect{Type: t, Days: prayerDays, Data: data}) {
			return true, false
		}
		prayerDone(ctx, "building_blessed", fmt.Sprintf("%s %s for one month.", target, done),
			map[string]any{"building": target.Code()})
		return true, true
	}
}

// weakenPiety returns the piety Weaken Building spends: its second
// argument, or 5.
func weakenPiety(ctx *sim.Context) int {
	if n := parseIntArg(ctx.Args, 1, 0); n >= 1 {
		return n
	}
	return 5
}

// startWeakenFort checks the target building and the priest's piety
// (olympia/relig.c:v_weaken_fort).
func startWeakenFort(ctx *sim.Context) (int, bool) {
	if _, ok := buildingTarget(ctx, "weaken"); !ok {
		return 0, false
	}
	if !hasPiety(ctx.Engine, ctx.Who, weakenPiety(ctx)) {
		return 0, religionFail(ctx, "prayer_no_piety", "You don't have the piety required to use that prayer.")
	}
	return ctx.Cmd.Wait, true
}

// finishWeakenFort spends the piety and does 3 damage per point to a
// building not blessed by Anteus (olympia/relig.c:d_weaken_fort).
//
// INTENT: olympia/relig.c:v_weaken_fort allows any building in the province
// while d_weaken_fort then refuses one not in the priest's location;
// doc/r.texi "Weaken Building [2136]" says the priest must be inside or in
// the same location as the building, which both checks now use.
func finishWeakenFort(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target, ok := buildingTarget(ctx, "weaken")
	if !ok {
		return true, false
	}
	if w.Subloc(who) != target && w.Subloc(who) != w.Subloc(target) {
		return true, religionFail(ctx, "prayer_building_far", "You must be in the same location as a building to weaken it.")
	}
	if w.GetEffect(target, model.EffectBlessFort, 0) != 0 {
		return true, religionFail(ctx, "building_blessed",
			fmt.Sprintf("%s is blessed by Anteus and cannot be weakened.", target))
	}
	piety := weakenPiety(ctx)
	if !usePiety(e, who, piety) {
		return true, religionFail(ctx, "prayer_no_piety", "You don't have the piety required to use that prayer.")
	}
	ent, _ := w.Get(target)
	if ent.Subloc == nil {
		ent.Subloc = &model.Sublocation{}
	}
	ent.Subloc.Damage = min(ent.Subloc.Damage+piety*3, 100)
	prayerDone(ctx, "building_weakened", fmt.Sprintf("%s takes %d points of damage!", target, piety*3),
		map[string]any{"building": target.Code(), "damage": piety * 3})
	if ent.Subloc.Damage >= 100 {
		if w.IsShip(target) && e.SinkShip != nil {
			e.SinkShip(target)
		} else if !w.IsShip(target) && e.BuildingCollapses != nil {
			e.BuildingCollapses(target)
		}
	}
	return true, true
}

// --- Religious traps (Eres [2040], Anteus [2137], Dol [2235], Timeid [2335], Kireus [2534]) ---

// trapSite returns where a priest's trap goes: his location when it is
// holy to his god, else his province when that is.
func trapSite(ctx *sim.Context) (id.EntityID, sim.Trap, bool) {
	w, who := ctx.World, ctx.Who
	religion := priestOf(ctx.Engine, who)
	trap, ok := sim.Traps[religion]
	if !ok {
		return id.Zero, trap, religionFail(ctx, "trap_none", "Priests of your god cannot set traps.")
	}
	if here := w.Subloc(who); isHolyTerrain(ctx.Engine, who, here) {
		return here, trap, true
	}
	if prov := w.Province(who); isHolyTerrain(ctx.Engine, who, prov) {
		return prov, trap, true
	}
	return id.Zero, trap, religionFail(ctx, "trap_terrain",
		fmt.Sprintf("You may only create a %s trap in your holy terrain.", trap.Name))
}

func startTrap(ctx *sim.Context) (int, bool) {
	if _, _, ok := trapSite(ctx); !ok {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

// finishTrap sets a trap that waits up to 300 days for a stack to arrive
// (olympia/relig.c:d_generic_trap).
func finishTrap(ctx *sim.Context) (bool, bool) {
	where, trap, ok := trapSite(ctx)
	if !ok {
		return true, false
	}
	religion := priestOf(ctx.Engine, ctx.Who)
	if !addPrayerEffect(ctx, where, model.Effect{Type: model.EffectReligionTrap, Subtype: int(religion), Days: 300, Data: 1}) {
		return true, false
	}
	prayerDone(ctx, "trap_set", fmt.Sprintf("A %s trap is now set in %s.", trap.Name, where),
		map[string]any{"where": where.Code(), "trap": trap.Name})
	return true, true
}

// --- Detect Beasts [2234] (olympia/relig.c:d_detect_beasts) ---

// finishDetectBeasts lists the capturable wild beasts in the priest's
// province and the provinces next to it.
func finishDetectBeasts(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	var found []string
	var look func(where id.EntityID)
	look = func(where id.EntityID) {
		ent, ok := w.Get(where)
		if !ok {
			return
		}
		for _, n := range ent.Here {
			ne, ok := w.Get(n)
			if !ok {
				continue
			}
			if ne.Kind == model.KindChar && ne.Subkind == model.SubNI && w.IsNPC(n) && ne.Char != nil {
				if def := w.ItemDef(ne.Char.UnitItem); def != nil && def.Capturable {
					found = append(found, fmt.Sprintf("%s in %s", n, where))
				}
			}
			if w.IsLocOrShip(n) {
				look(n)
			}
		}
	}
	prov := w.Province(ctx.Who)
	look(prov)
	for _, ex := range w.ExitsFromLocNSEW(ctx.Who, prov) {
		look(ex.Destination)
	}
	msg := "Your prayer reveals: no beasts nearby."
	if len(found) > 0 {
		msg = "Your prayer reveals: " + strings.Join(found, "; ") + "."
	}
	prayerDone(ctx, "beasts_detected", msg, map[string]any{"count": len(found)})
	return true, true
}

// --- Timeid [2332, 2333, 2336] ---

// forestryTarget returns the place Improve Forestry blesses: its argument
// or the priest's location.
//
// INTENT: olympia/relig.c:v_improve_logging accepts a forest or yew grove;
// doc/r.texi "Improve Forestry [2332]" also names the mallorn grove, whose
// mallorn wood the prayer already improves, so it is accepted too.
func forestryTarget(ctx *sim.Context) (id.EntityID, bool) {
	w := ctx.World
	target := w.Subloc(ctx.Who)
	if t, ok := parseEntityArg(ctx.Args, 0); ok && t != id.Zero {
		target = t
	}
	switch subkindOf(ctx.Engine, target) {
	case model.SubForest, model.SubYewGrove, model.SubMallornGrove:
	default:
		return id.Zero, religionFail(ctx, "forestry_target", "You may only bless a forest, yew grove, or mallorn grove with this prayer.")
	}
	if w.Province(target) != w.Province(ctx.Who) {
		return id.Zero, religionFail(ctx, "forestry_far", "You must be in the same province as the logging operation.")
	}
	return target, true
}

// finishImproveForestry improves collecting every kind of wood by half for
// 30 days (olympia/relig.c:d_improve_logging).
func finishImproveForestry(ctx *sim.Context) (bool, bool) {
	target, ok := forestryTarget(ctx)
	if !ok {
		return true, false
	}
	for _, it := range []id.EntityID{sim.ItemWood, sim.ItemMallornWood, sim.ItemYew} {
		if !addPrayerEffect(ctx, target, model.Effect{Type: model.EffectImproveProduction, Subtype: int(it), Days: prayerDays, Data: 1}) {
			return true, false
		}
	}
	prayerDone(ctx, "production_improved", fmt.Sprintf("Production in %s improved for one month.", target),
		map[string]any{"where": target.Code()})
	return true, true
}

// revealHidden shows the priest every hidden exit from his location
// (olympia/relig.c:d_find_hidden_features, d_find_all_hidden_features).
func revealHidden(ctx *sim.Context) bool {
	w, who := ctx.World, ctx.Who
	where := w.Subloc(who)
	if w.IsShip(where) {
		where = w.Subloc(where)
	}
	found := 0
	for _, ex := range w.ExitsFromLoc(who, where) {
		if !ex.Hidden {
			continue
		}
		found++
		if ex.Road != id.Zero {
			w.SetKnown(who, ex.Road)
		} else {
			w.SetKnown(who, ex.Destination)
		}
		prayerDone(ctx, "hidden_found", fmt.Sprintf("A hidden route to %s has been found in %s!", ex.Destination, where),
			map[string]any{"where": where.Code(), "to": ex.Destination.Code()})
	}
	if found == 0 {
		return religionFail(ctx, "hidden_none", "There are no hidden features here.")
	}
	return true
}

func inHolyTerrainCheck(ctx *sim.Context) bool {
	if !isHolyTerrain(ctx.Engine, ctx.Who, ctx.World.Subloc(ctx.Who)) {
		return religionFail(ctx, "prayer_terrain", "You must be in your holy terrain to use this prayer.")
	}
	return true
}

func finishRevealForest(ctx *sim.Context) (bool, bool) {
	if !inHolyTerrainCheck(ctx) {
		return true, false
	}
	return true, revealHidden(ctx)
}

func finishFindHidden(ctx *sim.Context) (bool, bool) {
	return true, revealHidden(ctx)
}

func holyProvinceCheck(ctx *sim.Context) bool {
	if !isHolyTerrain(ctx.Engine, ctx.Who, ctx.World.Province(ctx.Who)) {
		return religionFail(ctx, "prayer_terrain", "You must be in your holy terrain to use this prayer.")
	}
	return true
}

// finishRecruitElves entices 5-10 elves to join the priest
// (olympia/relig.c:d_recruit_elves).
func finishRecruitElves(ctx *sim.Context) (bool, bool) {
	if !holyProvinceCheck(ctx) {
		return true, false
	}
	qty, _ := ctx.World.System.RNG.Range(5, 10)
	_ = ctx.World.AddItem(ctx.Who, ItemElf, qty)
	prayerDone(ctx, "elves_joined", fmt.Sprintf("%d elves join you.", qty), map[string]any{"qty": qty})
	return true, true
}

// loseElves lets some elves wander off at the end of each month
// (olympia/day.c:lose_monsters).
//
// INTENT: olympia/day.c gives every elf a 25% chance (rnd(1,100) < 25, so
// 24%) to leave; doc/r.texi "Recruit Elves [2336]" gives 25% when the
// holder ends the month in a forest province and 50% elsewhere.
func loseElves(e *sim.Engine) {
	w := e.World
	for _, ch := range w.ByKind(model.KindChar) {
		if ch.Char != nil && ch.Char.UnitItem == ItemElf && w.IsNPC(ch.ID) {
			continue
		}
		num := w.HasItem(ch.ID, ItemElf)
		if num == 0 {
			continue
		}
		chance := 50
		if subkindOf(e, w.Province(ch.ID)) == model.SubForest {
			chance = 25
		}
		loss := 0
		for range min(num, 100) {
			if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= chance {
				loss++
			}
		}
		if loss == 0 {
			continue
		}
		w.SubItem(ch.ID, ItemElf, loss)
		e.Emit(ch.ID, model.EventReligion, "elves_wander", fmt.Sprintf("%d elves wander off into the wilderness.", loss),
			map[string]any{"qty": loss})
	}
}

// --- Ham [2430-2433] ---

// hamTarget reads a Ham prayer's target noble, who must be with the priest
// in the priest's holy terrain.
func hamTarget(ctx *sim.Context) (id.EntityID, bool) {
	w := ctx.World
	target, ok := parseEntityArg(ctx.Args, 0)
	te, exists := w.Get(target)
	if !ok || !exists || te.Kind != model.KindChar || te.Char == nil {
		return id.Zero, religionFail(ctx, "prayer_needs_noble", "You must cast this prayer on a noble.")
	}
	ctx.Cmd.Target = target
	if w.Subloc(ctx.Who) != w.Subloc(target) {
		return id.Zero, religionFail(ctx, "prayer_target_far", "You must be in the same location as the target.")
	}
	if !inHolyTerrainCheck(ctx) {
		return id.Zero, false
	}
	return target, true
}

// sameGod reports whether target is a priest of who's god, whom Ham's
// tricks do not fool.
func sameGod(ctx *sim.Context, target id.EntityID) bool {
	return priestOf(ctx.Engine, target) == priestOf(ctx.Engine, ctx.Who)
}

func startHamTarget(ctx *sim.Context) (int, bool) {
	if _, ok := hamTarget(ctx); !ok {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

// detain keeps who from starting or finishing orders for days.
func detain(w *world.World, who id.EntityID, days int) {
	ent, ok := w.Get(who)
	if !ok {
		return
	}
	if ent.Command == nil {
		ent.Command = &model.Command{State: sim.StateDone}
	}
	ent.Command.SecondWait = max(ent.Command.SecondWait, days)
}

// finishEnchantGuard has the city guard detain the target for 7 days
// (olympia/relig.c:d_enchant_guard).
func finishEnchantGuard(ctx *sim.Context) (bool, bool) {
	target, ok := hamTarget(ctx)
	if !ok {
		return true, false
	}
	if sameGod(ctx, target) {
		prayerDone(ctx, "guard_talked_out", fmt.Sprintf("%s glibly talks the city guards out of detaining him.", target), nil)
		return true, true
	}
	detain(ctx.World, target, 7)
	prayerDone(ctx, "guard_detained", fmt.Sprintf("%s detained for questioning for 7 days.", target),
		map[string]any{"target": target.Code()})
	ctx.Engine.Emit(target, model.EventReligion, "detained", "City guards detain you for questioning for 7 days.", nil)
	return true, true
}

func startUrchinSpy(ctx *sim.Context) (int, bool) {
	if _, ok := hamTarget(ctx); !ok {
		return 0, false
	}
	if ctx.World.HasItem(ctx.Who, ItemGold) < 50 {
		return 0, religionFail(ctx, "urchin_no_gold", "Can't afford 50 gold to hire an urchin.")
	}
	return ctx.Cmd.Wait, true
}

// finishUrchinSpy pays an urchin 50 gold to report the target's orders for
// 7 days (olympia/relig.c:d_urchin_spy, olympia/input.c:do_urchin_spies).
func finishUrchinSpy(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	target, ok := hamTarget(ctx)
	if !ok {
		return true, false
	}
	if !charge(w, ctx.Who, 50) {
		return true, religionFail(ctx, "urchin_no_gold", "Can't afford 50 gold to hire an urchin.")
	}
	if sameGod(ctx, target) {
		prayerDone(ctx, "urchin_talked_out", fmt.Sprintf("Somehow, %s talks the urchin out of spying on him.", target), nil)
		return true, true
	}
	ef := model.Effect{Type: model.EffectUrchinSpy, Subtype: int(ctx.Who), Days: 7, Data: int(w.Subloc(ctx.Who))}
	if !addPrayerEffect(ctx, target, ef) {
		return true, false
	}
	prayerDone(ctx, "urchin_sent", fmt.Sprintf("Urchin spy sent to report on %s.", target), map[string]any{"target": target.Code()})
	return true, true
}

// finishDrawCrowds improves recruiting peasants and postulants and petty
// thievery in the priest's city for 30 days (olympia/relig.c:d_draw_crowds).
func finishDrawCrowds(ctx *sim.Context) (bool, bool) {
	if !inHolyTerrainCheck(ctx) {
		return true, false
	}
	where := ctx.World.Subloc(ctx.Who)
	for _, it := range []id.EntityID{ItemPeasant, sim.ItemPostulant, ItemPettyThief} {
		if !addPrayerEffect(ctx, where, model.Effect{Type: model.EffectImproveProduction, Subtype: int(it), Days: prayerDays, Data: 1}) {
			return true, false
		}
	}
	prayerDone(ctx, "crowds_drawn", "You attract large crowds to the city.", map[string]any{"where": where.Code()})
	return true, true
}

// finishArrangeMugging robs the target of 20-50% of his gold, and one time
// in four beats him for 5-15 damage (olympia/relig.c:d_arrange_mugging).
//
// INTENT: olympia/relig.c:d_arrange_mugging beats the victim on rnd(1,100)
// < 25 (24%); doc/r.texi "Arrange Mugging [2433]" gives 25%.
func finishArrangeMugging(ctx *sim.Context) (bool, bool) {
	e, w := ctx.Engine, ctx.World
	target, ok := hamTarget(ctx)
	if !ok {
		return true, false
	}
	if sameGod(ctx, target) {
		prayerDone(ctx, "mugging_avoided", fmt.Sprintf("Somehow, %s avoids the muggers.", target), nil)
		return true, true
	}
	prayerDone(ctx, "mugging_sent", fmt.Sprintf("Muggers dispatched to accost %s.", target), map[string]any{"target": target.Code()})
	e.Emit(target, model.EventReligion, "mugged", "Muggers attack you!", nil)
	pct, _ := w.System.RNG.Range(20, 50)
	if loss := w.HasItem(target, ItemGold) * pct / 100; loss > 0 {
		w.SubItem(target, ItemGold, loss)
		e.Emit(target, model.EventReligion, "mugged_gold", fmt.Sprintf("They rob you of %d gold.", loss),
			map[string]any{"gold": loss})
	}
	te, _ := w.Get(target)
	if roll, _ := w.System.RNG.Range(1, 100); roll <= 25 && te.Char.Health > 25 {
		dmg, _ := w.System.RNG.Range(5, 15)
		e.Emit(target, model.EventReligion, "mugged_beaten", fmt.Sprintf("They beat you for %d points of damage!", dmg),
			map[string]any{"damage": dmg})
		e.AddCharDamage(target, dmg, id.Zero)
	}
	return true, true
}

// --- Kireus [2530-2533] ---

// finishImproveQuarry doubles collecting stone in the province for 30
// days (olympia/relig.c:d_improve_quarrying).
func finishImproveQuarry(ctx *sim.Context) (bool, bool) {
	prov := ctx.World.Province(ctx.Who)
	ef := model.Effect{Type: model.EffectImproveProduction, Subtype: int(sim.ItemStone), Days: prayerDays, Data: sim.ImproveProductionDouble}
	if !addPrayerEffect(ctx, prov, ef) {
		return true, false
	}
	prayerDone(ctx, "production_improved", fmt.Sprintf("Production in %s improved for one month.", prov),
		map[string]any{"where": prov.Code()})
	return true, true
}

// smithTarget reads the smith Improve Smithing blesses, who must be with
// the priest.
func smithTarget(ctx *sim.Context) (id.EntityID, bool) {
	target, ok := parseEntityArg(ctx.Args, 0)
	te, exists := ctx.World.Get(target)
	if !ok || !exists || te.Kind != model.KindChar || te.Char == nil {
		return id.Zero, religionFail(ctx, "prayer_needs_noble", "You must cast improve smithing on a smith.")
	}
	ctx.Cmd.Target = target
	if ctx.World.Subloc(ctx.Who) != ctx.World.Subloc(target) {
		return id.Zero, religionFail(ctx, "prayer_target_far", "You must be in the same location as the smith you are blessing.")
	}
	return target, true
}

func startImproveSmithing(ctx *sim.Context) (int, bool) {
	if _, ok := smithTarget(ctx); !ok {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

// finishImproveSmithing lets the smith make two longswords or plate armors
// a day for 30 days (olympia/relig.c:d_improve_smithing).
func finishImproveSmithing(ctx *sim.Context) (bool, bool) {
	target, ok := smithTarget(ctx)
	if !ok {
		return true, false
	}
	for _, it := range []id.EntityID{sim.ItemLongsword, sim.ItemPlateArmor} {
		if !addPrayerEffect(ctx, target, model.Effect{Type: model.EffectImproveMake, Subtype: int(it), Days: prayerDays, Data: 1}) {
			return true, false
		}
	}
	prayerDone(ctx, "smithing_improved", fmt.Sprintf("Smithing by %s improved for one month.", target),
		map[string]any{"target": target.Code()})
	return true, true
}

// finishEdgeOfKireus blesses the edged weapons of the priest's stack for 7
// days (olympia/relig.c:d_edge_of_kireus).
func finishEdgeOfKireus(ctx *sim.Context) (bool, bool) {
	if !addPrayerEffect(ctx, ctx.Who, model.Effect{Type: model.EffectEdgeOfKireus, Days: 7, Data: 1}) {
		return true, false
	}
	prayerDone(ctx, "edge_blessed", fmt.Sprintf("Kireus now blesses the edged weapons of %s.", ctx.Who), nil)
	return true, true
}

func mithrilCheck(ctx *sim.Context) bool {
	if ctx.World.HasItem(ctx.Who, sim.ItemIron) < 10 {
		return religionFail(ctx, "mithril_no_iron", "Creating mithril requires 10 units iron.")
	}
	if ctx.World.HasItem(ctx.Who, ItemGold) < 100 {
		return religionFail(ctx, "mithril_no_gold", "Creating mithril requires 100 units gold.")
	}
	return true
}

// finishCreateMithril turns 10 iron and 100 gold into one mithril
// (olympia/relig.c:d_create_mithril).
func finishCreateMithril(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	if !mithrilCheck(ctx) {
		return true, false
	}
	w.SubItem(ctx.Who, ItemGold, 100)
	w.SubItem(ctx.Who, sim.ItemIron, 10)
	_ = w.AddItem(ctx.Who, sim.ItemMithril, 1)
	prayerDone(ctx, "mithril_created", "One unit mithril created.", nil)
	return true, true
}

// --- Halon [2630-2635] ---

// finishCalmPeasants disperses angry mobs in the priest's location and
// calms angry peasants held by nobles, except those of priests of Halon
// (olympia/relig.c:d_calm_peasants).
func finishCalmPeasants(ctx *sim.Context) (bool, bool) {
	e, w := ctx.Engine, ctx.World
	where := w.Subloc(ctx.Who)
	ent, _ := w.Get(where)
	for _, n := range append([]id.EntityID(nil), ent.Here...) {
		ne, ok := w.Get(n)
		if !ok || ne.Kind != model.KindChar || priestOf(e, n) == SkillHalon {
			continue
		}
		if w.IsNPC(n) && ne.Char != nil && ne.Char.UnitItem == ItemAngryPeasant {
			if priestOf(e, w.StackParent(n)) != SkillHalon && e.KillChar != nil {
				e.EmitLocation(where, ctx.Who, model.EventReligion, "mob_calmed",
					fmt.Sprintf("%s is calmed by %s's speech.", n, ctx.Who), nil)
				e.KillChar(n, id.Zero)
			}
			continue
		}
		for _, m := range w.StackMembers(n) {
			if priestOf(e, m) == SkillHalon || priestOf(e, w.StackParent(m)) == SkillHalon {
				continue
			}
			if qty := w.HasItem(m, ItemAngryPeasant); qty > 0 {
				w.SubItem(m, ItemAngryPeasant, qty)
				_ = w.AddItem(m, ItemPeasant, qty)
				e.Emit(m, model.EventReligion, "peasants_calmed", fmt.Sprintf("%s calms your angry peasants.", ctx.Who), nil)
			}
		}
	}
	prayerDone(ctx, "peasants_calmed", fmt.Sprintf("You calm the angry peasants in %s.", where), nil)
	return true, true
}

// charismaTarget reads the follower Improve Charisma blesses.
func charismaTarget(ctx *sim.Context) (id.EntityID, bool) {
	w := ctx.World
	target, ok := parseEntityArg(ctx.Args, 0)
	te, exists := w.Get(target)
	if !ok || !exists || te.Kind != model.KindChar || te.Char == nil {
		return id.Zero, religionFail(ctx, "prayer_needs_noble", "You must cast this prayer on a noble.")
	}
	ctx.Cmd.Target = target
	if w.Subloc(ctx.Who) != w.Subloc(target) {
		return id.Zero, religionFail(ctx, "prayer_target_far", "You must be in the same location as the target.")
	}
	if !w.IsMember(target, priestOf(ctx.Engine, ctx.Who)) {
		return id.Zero, religionFail(ctx, "charisma_not_follower", fmt.Sprintf("%s is not a follower of your god!", target))
	}
	return target, true
}

func startCharisma(ctx *sim.Context) (int, bool) {
	if _, ok := charismaTarget(ctx); !ok {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

// finishCharisma lets a follower command twice as many men for 30 days
// (olympia/relig.c:d_improve_charisma).
func finishCharisma(ctx *sim.Context) (bool, bool) {
	target, ok := charismaTarget(ctx)
	if !ok {
		return true, false
	}
	if !addPrayerEffect(ctx, target, model.Effect{Type: model.EffectCharisma, Days: prayerDays, Data: 1}) {
		return true, false
	}
	prayerDone(ctx, "charisma_blessed", fmt.Sprintf("Halon blesses %s with great charisma!", target), map[string]any{"target": target.Code()})
	if target != ctx.Who {
		ctx.Engine.Emit(target, model.EventReligion, "charisma_received", "Halon blesses you with great charisma!", nil)
	}
	return true, true
}

// finishMesmerize leaves each other noble in the priest's location dazed
// for 7 days with a 35% chance, and occupies the priest for 7 days
// (olympia/relig.c:d_mesmerize_crowd).
//
// INTENT: olympia/relig.c:d_mesmerize_crowd tries only the stack leaders
// directly in the location, on rnd(1,100) < 35 (34%); doc/r.texi "Mesmerize
// Crowd [2632]" says all nobles in the location have a 35% chance.
func finishMesmerize(ctx *sim.Context) (bool, bool) {
	e, w := ctx.Engine, ctx.World
	where := w.Subloc(ctx.Who)
	for _, n := range w.AllCharHere(where) {
		if w.Subloc(n) != where || priestOf(e, n) == SkillHalon || w.IsNPC(n) {
			continue
		}
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= 35 {
			detain(w, n, 7)
			e.Emit(n, model.EventReligion, "mesmerized",
				fmt.Sprintf("You find yourself captivated for 7 days by %s's mesmerizing speech!", ctx.Who), nil)
		}
	}
	prayerDone(ctx, "mesmerize_done", fmt.Sprintf("You give a mesmerizing speech in %s.", where), nil)
	detain(w, ctx.Who, 7)
	return true, true
}

// finishImproveTaxes doubles the province's taxes this month
// (olympia/relig.c:d_improve_taxes).
func finishImproveTaxes(ctx *sim.Context) (bool, bool) {
	prov := ctx.World.Province(ctx.Who)
	if !addPrayerEffect(ctx, prov, model.Effect{Type: model.EffectImproveTaxes, Days: prayerDays, Data: 1}) {
		return true, false
	}
	prayerDone(ctx, "taxes_improved", fmt.Sprintf("Taxes in %s will be doubled this month.", prov), map[string]any{"province": prov.Code()})
	return true, true
}

// finishGuardLoyalty protects a unit's loyalty for 30 days
// (olympia/relig.c:d_guard_loyalty).
//
// INTENT: olympia/relig.c:d_guard_loyalty refuses a missing target, but
// doc/r.texi "Guard Loyalty [2634]" gives the usage as plain USE 2634; with
// no target the priest guards himself.
func finishGuardLoyalty(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	target := ctx.Who
	if len(ctx.Args) > 0 {
		t, ok := parseEntityArg(ctx.Args, 0)
		te, exists := w.Get(t)
		if !ok || !exists || te.Kind != model.KindChar {
			return true, religionFail(ctx, "prayer_needs_noble", "You must cast this prayer on a noble.")
		}
		target = t
	}
	if w.Subloc(target) != w.Subloc(ctx.Who) {
		return true, religionFail(ctx, "prayer_target_far", "You must be in the same location as the target.")
	}
	if !addPrayerEffect(ctx, target, model.Effect{Type: model.EffectGuardLoyalty, Days: prayerDays, Data: 1}) {
		return true, false
	}
	prayerDone(ctx, "loyalty_guarded", fmt.Sprintf("%s is now unswervingly loyal for one month.", target), map[string]any{"target": target.Code()})
	return true, true
}

// convertCount returns how many soldiers a conversion prayer converts: its
// argument when 1 to 10, else 10.
func convertCount(ctx *sim.Context) int {
	if n := parseIntArg(ctx.Args, 0, 10); n >= 1 && n <= 10 {
		return n
	}
	return 10
}

func convertCheck(ctx *sim.Context) bool {
	if ctx.World.HasItem(ctx.Who, ItemSoldier) < convertCount(ctx) {
		return religionFail(ctx, "convert_no_soldiers", "You do not have enough soldiers for this prayer.")
	}
	return true
}

// finishConvertSoldiers turns soldiers into fanatics or ninjas
// (olympia/relig.c:d_instill_fanaticism, d_create_ninja).
func finishConvertSoldiers(into id.EntityID) func(ctx *sim.Context) (bool, bool) {
	return func(ctx *sim.Context) (bool, bool) {
		if !convertCheck(ctx) {
			return true, false
		}
		n := convertCount(ctx)
		ctx.World.SubItem(ctx.Who, ItemSoldier, n)
		_ = ctx.World.AddItem(ctx.Who, into, n)
		prayerDone(ctx, "soldiers_converted", fmt.Sprintf("You create %d %s.", n, ctx.Engine.ItemName(into)),
			map[string]any{"item": into.Code(), "qty": n})
		return true, true
	}
}

// --- Domingo [2731, 2732] ---

// concealTarget returns the sublocation Conceal Wilderness Location hides.
//
// INTENT: olympia/relig.c:v_conceal_location and d_conceal_location check
// the target's province but then test and hide the priest's own location;
// doc/r.texi "Conceal Wilderness Location [2731]" says the priest conceals
// the given sublocation from inside it or its province. The target (default
// the priest's location) is tested and hidden.
func concealTarget(ctx *sim.Context) (id.EntityID, bool) {
	w := ctx.World
	target := w.Subloc(ctx.Who)
	if t, ok := parseEntityArg(ctx.Args, 0); ok && t != id.Zero {
		target = t
	}
	ctx.Cmd.Target = target
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindLoc {
		return id.Zero, religionFail(ctx, "conceal_target", "You may only conceal a sublocation.")
	}
	if w.Subloc(ctx.Who) != target && w.Province(ctx.Who) != w.Province(target) {
		return id.Zero, religionFail(ctx, "conceal_far", "You must be in the same province as a location to conceal it.")
	}
	if w.LocDepth(target) <= model.DepthProvince {
		return id.Zero, religionFail(ctx, "conceal_target", "You may only conceal a sublocation.")
	}
	if w.HasItem(w.Province(target), ItemPeasant) >= 100 {
		return id.Zero, religionFail(ctx, "conceal_civilized", "You may only conceal a sublocation in a wilderness province.")
	}
	return target, true
}

func startConcealLoc(ctx *sim.Context) (int, bool) {
	if _, ok := concealTarget(ctx); !ok {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishConcealLoc(ctx *sim.Context) (bool, bool) {
	target, ok := concealTarget(ctx)
	if !ok {
		return true, false
	}
	concealLoc(ctx, target)
	return true, true
}

// finishMists raises a concealing mist over the province
// (olympia/relig.c:d_create_mist).
func finishMists(ctx *sim.Context) (bool, bool) {
	prov := ctx.World.Province(ctx.Who)
	if _, ok := sim.NewStorm(ctx.Engine, id.Zero, model.SubMist, 2, prov); !ok {
		prayerDone(ctx, "mists_failed", "The mists fail to rise.", nil)
	} else {
		prayerDone(ctx, "mists_risen", "Mists begin to seep from the ground.",
			map[string]any{"where": prov.Code()})
	}
	return true, true
}
