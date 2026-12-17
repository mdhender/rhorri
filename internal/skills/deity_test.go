// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
)

const (
	churchEres   = id.EntityID(2000)
	churchAnteus = id.EntityID(2100)
	churchTimeid = id.EntityID(2300)
	churchHam    = id.EntityID(2400)
	churchKireus = id.EntityID(2500)
	churchHalon  = id.EntityID(2600)
)

// deityPriest adds a priest of church with 50 piety, a holy symbol, five
// holy plants, and the given prayers.
func deityPriest(t *testing.T, sc *simtest.Scenario, eid, pl, loc, church id.EntityID, prayers ...id.EntityID) *model.Entity {
	t.Helper()
	p := sc.AddNoble(eid, pl, loc, fmt.Sprintf("Priest %d", eid))
	sc.Teach(eid, church).Teach(eid, skills.SkillBasicReligion)
	for _, sk := range prayers {
		sc.Teach(eid, sk)
	}
	p.Char.Religion = &model.CharReligion{Piety: 50}
	sym, err := sc.World.CreateUniqueItem(eid, model.SubHolySymbol, "Holy symbol")
	if err != nil {
		t.Fatal(err)
	}
	sym.Item.Magic = &model.ItemMagic{Religion: church}
	sc.Give(eid, sc.World.SkillDef(church).Religion.Plant, 5)
	return p
}

func deityScenario(t *testing.T, s1, s2 uint64) (*simtest.Scenario, *model.Entity) {
	t.Helper()
	sc := newCombatSkillScenario(t, s1, s2)
	sc.World.System.PietyLimit = 3
	sc.World.System.HeadPriestPietyLimit = 5
	return sc, sc.AddPlayer(500, "Faithful", 5)
}

func departDays(t *testing.T, sc *simtest.Scenario, who id.EntityID) int {
	t.Helper()
	evs := events(sc, who, "move_depart")
	if len(evs) != 1 {
		t.Fatalf("%s departures = %d", who, len(evs))
	}
	return evs[0].Data["days"].(int)
}

func one(t *testing.T, sc *simtest.Scenario, who id.EntityID, code string) {
	t.Helper()
	if n := len(events(sc, who, code)); n != 1 {
		t.Fatalf("%s %q events = %d, want 1", who, code, n)
	}
}

// Obscure Mountain Trails [2131] works only in a mountain province and then
// doubles the trip into it, except for priests of Anteus; Find Mountain
// Trail [2130] halves the priest's next trip into mountains and is used up
// (doc/r.texi, olympia/relig.c, olympia/move.c:move_exit_land).
func TestMountainTrails(t *testing.T) {
	sc, pl := deityScenario(t, 61, 62)
	plain := sc.AddProvince(10000, model.SubPlain, "Plain")
	mtn := sc.AddProvince(10001, model.SubMountain, "Peaks")
	sc.LinkProvinces(plain.ID, mtn.ID, model.DirNorth)
	obscurer := deityPriest(t, sc, 5000, pl.ID, mtn.ID, churchAnteus, 2131)
	wrong := deityPriest(t, sc, 5001, pl.ID, plain.ID, churchAnteus, 2131)
	run(sc, pl.ID, unitOrders(obscurer.ID, "use 2131"), unitOrders(wrong.ID, "use 2131"))
	one(t, sc, wrong.ID, "trail_wrong_terrain")
	if sc.World.GetEffect(mtn.ID, model.EffectSlowMove, 0) == 0 {
		t.Fatal("mountain trails not obscured")
	}

	// Turn 1's month-end piety ranking gave the first priests angels to
	// ride, so turn 2 uses new units.
	traveler := sc.AddNoble(5002, pl.ID, plain.ID, "Traveler")
	finder := deityPriest(t, sc, 5003, pl.ID, plain.ID, churchAnteus, 2130)
	native := deityPriest(t, sc, 5004, pl.ID, plain.ID, churchAnteus)
	run(sc, pl.ID, unitOrders(native.ID, "move north"), unitOrders(traveler.ID, "move north"),
		unitOrders(finder.ID, "use 2130", "move north"))
	base := departDays(t, sc, native.ID)
	if base < 2 {
		t.Fatalf("base mountain trip = %d days", base)
	}
	if got := departDays(t, sc, traveler.ID); got != 2*base {
		t.Fatalf("traveler days = %d, want %d", got, 2*base)
	}
	if got := departDays(t, sc, finder.ID); got != base-base/2 {
		t.Fatalf("trail finder days = %d, want %d", got, base-base/2)
	}
	if sc.World.GetEffect(finder.ID, model.EffectFastMove, 0) != 0 {
		t.Fatal("found trail not used up")
	}
}

// A trap is set only in the priest's holy terrain and only by gods that
// have one; it ignores a stack with a priest of its god and springs once on
// the next stack, killing some of its men (doc/r.texi "Boulder Trap
// [2137]", olympia/relig.c:d_generic_trap, olympia/move.c, combat.c).
func TestBoulderTrap(t *testing.T) {
	sc, pl := deityScenario(t, 63, 64)
	plain := sc.AddProvince(10000, model.SubPlain, "Plain")
	mtn := sc.AddProvince(10001, model.SubMountain, "Peaks")
	sc.LinkProvinces(plain.ID, mtn.ID, model.DirNorth)
	setter := deityPriest(t, sc, 5000, pl.ID, mtn.ID, churchAnteus, 2137)
	lowland := deityPriest(t, sc, 5001, pl.ID, plain.ID, churchAnteus, 2137)
	halon := deityPriest(t, sc, 5002, pl.ID, plain.ID, churchHalon)
	sc.Teach(halon.ID, 2137) // skill of another god: USE refuses it
	run(sc, pl.ID, unitOrders(setter.ID, "use 2137"), unitOrders(lowland.ID, "use 2137"))
	one(t, sc, lowland.ID, "trap_terrain")
	if sc.World.GetEffect(mtn.ID, model.EffectReligionTrap, int(churchAnteus)) == 0 {
		t.Fatal("trap not set")
	}

	sc.Give(lowland.ID, sim.ItemSoldier, 20).Give(lowland.ID, sim.ItemGold, 500)
	run(sc, pl.ID, unitOrders(lowland.ID, "move north"))
	one(t, sc, lowland.ID, "trap_ignored")
	if sc.World.HasItem(lowland.ID, sim.ItemSoldier) != 20 || sc.World.GetEffect(mtn.ID, model.EffectReligionTrap, 0) == 0 {
		t.Fatal("trap sprang on a priest of Anteus")
	}

	captain := sc.AddNoble(5003, pl.ID, plain.ID, "Captain")
	sc.Give(captain.ID, sim.ItemSoldier, 20).Give(captain.ID, sim.ItemGold, 500)
	run(sc, pl.ID, unitOrders(captain.ID, "move north"))
	one(t, sc, captain.ID, "trap_attack")
	if left := sc.World.HasItem(captain.ID, sim.ItemSoldier); left >= 20 || left < 10 {
		t.Fatalf("soldiers after trap = %d, want 10-19", left)
	}
	if sc.World.GetEffect(mtn.ID, model.EffectReligionTrap, 0) != 0 {
		t.Fatal("trap still set after springing")
	}
}

// Mine prayers need the priest in a mine shaft; Conceal Mine hides it while
// his faction keeps knowing it (doc/r.texi "Improve Mining [2132]",
// "Conceal Mine [2133]").
func TestMinePrayers(t *testing.T) {
	sc, pl := deityScenario(t, 65, 66)
	mtn := sc.AddProvince(10000, model.SubMountain, "Peaks")
	shaft := sc.AddSubloc(20000, model.SubMineShaft, "Shaft", mtn.ID)
	outside := deityPriest(t, sc, 5000, pl.ID, mtn.ID, churchAnteus, 2132)
	miner := deityPriest(t, sc, 5001, pl.ID, shaft.ID, churchAnteus, 2132)
	hider := deityPriest(t, sc, 5002, pl.ID, shaft.ID, churchAnteus, 2133)
	run(sc, pl.ID, unitOrders(outside.ID, "use 2132"), unitOrders(miner.ID, "use 2132"), unitOrders(hider.ID, "use 2133"))
	one(t, sc, outside.ID, "prayer_needs_mine")
	if sc.World.GetEffect(shaft.ID, model.EffectImproveMine, 0) == 0 {
		t.Fatal("mine not improved")
	}
	if shaft.Loc == nil || !shaft.Loc.Hidden || !sc.World.IsKnown(pl.ID, shaft.ID) {
		t.Fatal("mine not concealed from others while known to the priest's faction")
	}
}

// Weaken Building does 3 damage per piety spent (5 by default) and cannot
// harm a building blessed by Anteus (doc/r.texi "Weaken Building [2136]").
func TestWeakenBuilding(t *testing.T) {
	sc, pl := deityScenario(t, 67, 68)
	mtn := sc.AddProvince(10000, model.SubMountain, "Peaks")
	keep := sc.AddSubloc(20000, model.SubCastle, "Keep", mtn.ID)
	blessed := sc.AddSubloc(20001, model.SubCastle, "Holy keep", mtn.ID)
	_ = sc.World.AddEffect(blessed.ID, model.Effect{Type: model.EffectBlessFort, Days: 30, Data: 1})
	breaker := deityPriest(t, sc, 5000, pl.ID, mtn.ID, churchAnteus, 2136)
	other := deityPriest(t, sc, 5001, pl.ID, mtn.ID, churchAnteus, 2136)
	poor := deityPriest(t, sc, 5002, pl.ID, mtn.ID, churchAnteus, 2136)
	poor.Char.Religion.Piety = 2
	run(sc, pl.ID,
		unitOrders(breaker.ID, fmt.Sprintf("use 2136 %s 4", keep.ID)),
		unitOrders(other.ID, fmt.Sprintf("use 2136 %s", blessed.ID)),
		unitOrders(poor.ID, fmt.Sprintf("use 2136 %s", keep.ID)))
	// Monthly decay adds to the damage later, so read the prayer's report.
	if evs := events(sc, breaker.ID, "building_weakened"); len(evs) != 1 || evs[0].Data["damage"] != 12 || breaker.Char.Religion.Piety != 46 {
		t.Fatalf("weaken events %+v, breaker piety %d; want 12 damage and 46 piety", evs, breaker.Char.Religion.Piety)
	}
	one(t, sc, other.ID, "building_blessed")
	if len(events(sc, other.ID, "building_weakened")) != 0 {
		t.Fatal("blessed keep damaged")
	}
	one(t, sc, poor.ID, "prayer_no_piety")
}

// Enchant City Guards detains a noble for 7 days, which run out; Urchin Spy
// needs 50 gold and reports the target's orders; neither fools another
// priest of Ham (doc/r.texi "Enchant City Guards [2430]", "Urchin Spy [2431]").
func TestHamPrayers(t *testing.T) {
	sc, pl := deityScenario(t, 69, 70)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Town", prov.ID)
	other := sc.AddPlayer(501, "Others", 5)
	guard := deityPriest(t, sc, 5000, pl.ID, city.ID, churchHam, 2430)
	fellow := deityPriest(t, sc, 5001, pl.ID, city.ID, churchHam, 2430)
	broke := deityPriest(t, sc, 5002, pl.ID, city.ID, churchHam, 2431)
	spymaster := deityPriest(t, sc, 5003, pl.ID, city.ID, churchHam, 2431)
	sc.Give(spymaster.ID, sim.ItemGold, 100)
	mark := sc.AddNoble(5010, other.ID, city.ID, "Mark")
	watched := sc.AddNoble(5011, other.ID, city.ID, "Watched")
	submitAll(sc, other.ID, unitOrders(watched.ID, "wait time 3", "wait time 2"))
	run(sc, pl.ID,
		unitOrders(guard.ID, fmt.Sprintf("use 2430 %s", mark.ID)),
		unitOrders(fellow.ID, fmt.Sprintf("use 2430 %s", guard.ID)),
		unitOrders(broke.ID, fmt.Sprintf("use 2431 %s", watched.ID)),
		unitOrders(spymaster.ID, fmt.Sprintf("use 2431 %s", watched.ID)))

	one(t, sc, guard.ID, "guard_detained")
	one(t, sc, mark.ID, "detained")
	// INTENT: olympia/combat.c:clear_second_waits never releases a unit
	// detained by a prayer; doc/r.texi holds him for 7 days.
	if mark.Command == nil || mark.Command.SecondWait != 0 {
		t.Fatalf("mark still detained at month end: %+v", mark.Command)
	}
	one(t, sc, fellow.ID, "guard_talked_out")
	one(t, sc, broke.ID, "urchin_no_gold")
	if got := sc.World.HasItem(spymaster.ID, sim.ItemGold); got != 50 {
		t.Fatalf("spymaster gold = %d, want 50", got)
	}
	if len(events(sc, spymaster.ID, "urchin_report")) == 0 {
		t.Fatal("urchin reported nothing")
	}
}

// Instill Fanaticism converts at most 10 soldiers and needs that many;
// Improve Taxes blesses the province; Improve Charisma needs a follower
// (doc/r.texi "Instill Fanaticism [2635]", "Improve Taxes [2633]",
// "Improve Charisma [2631]").
func TestHalonPrayers(t *testing.T) {
	sc, pl := deityScenario(t, 71, 72)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Town", prov.ID)
	preacher := deityPriest(t, sc, 5000, pl.ID, city.ID, churchHalon, 2635)
	sc.Give(preacher.ID, sim.ItemSoldier, 15).Give(preacher.ID, sim.ItemGold, 500)
	short := deityPriest(t, sc, 5001, pl.ID, city.ID, churchHalon, 2635)
	sc.Give(short.ID, sim.ItemSoldier, 3)
	taxer := deityPriest(t, sc, 5002, pl.ID, city.ID, churchHalon, 2633, 2631)
	stranger := sc.AddNoble(5010, pl.ID, city.ID, "Stranger")
	run(sc, pl.ID,
		unitOrders(preacher.ID, "use 2635 12"),
		unitOrders(short.ID, "use 2635"),
		unitOrders(taxer.ID, "use 2633", fmt.Sprintf("use 2631 %s", stranger.ID)))
	if sc.World.HasItem(preacher.ID, sim.ItemSoldier) != 5 || sc.World.HasItem(preacher.ID, skills.ItemFanatic) != 10 {
		t.Fatalf("preacher soldiers %d fanatics %d; want 5 and 10",
			sc.World.HasItem(preacher.ID, sim.ItemSoldier), sc.World.HasItem(preacher.ID, skills.ItemFanatic))
	}
	one(t, sc, short.ID, "convert_no_soldiers")
	if sc.World.GetEffect(prov.ID, model.EffectImproveTaxes, 0) == 0 {
		t.Fatal("taxes not improved")
	}
	one(t, sc, taxer.ID, "charisma_not_follower")
	if sc.World.GetEffect(stranger.ID, model.EffectCharisma, 0) != 0 {
		t.Fatal("non-follower blessed with charisma")
	}
}

// Create Mithril needs 10 iron and 100 gold; Improve Quarrying doubles
// stone in the province (doc/r.texi "Create Mithril [2533]",
// "Improve Quarrying [2530]").
func TestKireusPrayers(t *testing.T) {
	sc, pl := deityScenario(t, 73, 74)
	swamp := sc.AddProvince(10000, model.SubSwamp, "Fen")
	smith := deityPriest(t, sc, 5000, pl.ID, swamp.ID, churchKireus, 2533)
	sc.Give(smith.ID, sim.ItemIron, 10).Give(smith.ID, sim.ItemGold, 100)
	short := deityPriest(t, sc, 5001, pl.ID, swamp.ID, churchKireus, 2533)
	sc.Give(short.ID, sim.ItemIron, 9).Give(short.ID, sim.ItemGold, 100)
	quarrier := deityPriest(t, sc, 5002, pl.ID, swamp.ID, churchKireus, 2530)
	run(sc, pl.ID, unitOrders(smith.ID, "use 2533"), unitOrders(short.ID, "use 2533"), unitOrders(quarrier.ID, "use 2530"))
	w := sc.World
	if w.HasItem(smith.ID, sim.ItemMithril) != 1 || w.HasItem(smith.ID, sim.ItemIron) != 0 || w.HasItem(smith.ID, sim.ItemGold) != 0 {
		t.Fatal("mithril not made from 10 iron and 100 gold")
	}
	one(t, sc, short.ID, "mithril_no_iron")
	if w.GetEffect(swamp.ID, model.EffectImproveProduction, int(sim.ItemStone)) != sim.ImproveProductionDouble {
		t.Fatal("quarrying not doubled")
	}
}

// Recruit Elves works only in the forest and brings 5-10 elves
// (doc/r.texi "Recruit Elves [2336]").
func TestRecruitElves(t *testing.T) {
	sc, pl := deityScenario(t, 75, 76)
	forest := sc.AddProvince(10000, model.SubForest, "Wood")
	plain := sc.AddProvince(10001, model.SubPlain, "Plain")
	woodsman := deityPriest(t, sc, 5000, pl.ID, forest.ID, churchTimeid, 2336)
	lost := deityPriest(t, sc, 5001, pl.ID, plain.ID, churchTimeid, 2336)
	run(sc, pl.ID, unitOrders(woodsman.ID, "use 2336"), unitOrders(lost.ID, "use 2336"))
	evs := events(sc, woodsman.ID, "elves_joined")
	if len(evs) != 1 {
		t.Fatal("no elves joined")
	}
	qty := evs[0].Data["qty"].(int)
	if qty < 5 || qty > 10 || sc.World.HasItem(woodsman.ID, skills.ItemElf) > qty {
		t.Fatalf("elves joined %d, held %d", qty, sc.World.HasItem(woodsman.ID, skills.ItemElf))
	}
	one(t, sc, lost.ID, "prayer_terrain")
}

// Eres's water elemental is set in a coastal province (doc/r.texi "Summon
// Water Elemental [2040]").
func TestWaterElementalNeedsCoast(t *testing.T) {
	sc, pl := deityScenario(t, 77, 78)
	coast := sc.AddProvince(10000, model.SubPlain, "Coast")
	coast.Loc.DistFromSea = 1
	inland := sc.AddProvince(10001, model.SubPlain, "Inland")
	inland.Loc.DistFromSea = 3
	a := deityPriest(t, sc, 5000, pl.ID, coast.ID, churchEres, 2040)
	b := deityPriest(t, sc, 5001, pl.ID, inland.ID, churchEres, 2040)
	run(sc, pl.ID, unitOrders(a.ID, "use 2040"), unitOrders(b.ID, "use 2040"))
	if sc.World.GetEffect(coast.ID, model.EffectReligionTrap, int(churchEres)) == 0 {
		t.Fatal("water elemental not summoned on the coast")
	}
	one(t, sc, b.ID, "trap_terrain")
}

// Detect Beasts finds capturable wild beasts in the priest's province and
// the provinces next to it, but not farther (doc/r.texi "Detect Beasts [2234]").
func TestDetectBeasts(t *testing.T) {
	sc, pl := deityScenario(t, 79, 80)
	home := sc.AddProvince(10000, model.SubPlain, "Home")
	next := sc.AddProvince(10001, model.SubPlain, "Next")
	far := sc.AddProvince(10002, model.SubPlain, "Far")
	sc.LinkProvinces(home.ID, next.ID, model.DirEast).LinkProvinces(next.ID, far.ID, model.DirEast)
	for _, where := range []id.EntityID{next.ID, far.ID} {
		if _, err := sc.World.NewChar(model.SubNI, 272, where, 100, id.Zero, model.LoyNPC, 0, "Minotaur"); err != nil {
			t.Fatal(err)
		}
	}
	dol := deityPriest(t, sc, 5000, pl.ID, home.ID, churchOfDol, 2234)
	run(sc, pl.ID, unitOrders(dol.ID, "use 2234"))
	evs := events(sc, dol.ID, "beasts_detected")
	if len(evs) != 1 || evs[0].Data["count"] != 1 {
		t.Fatalf("detect beasts = %+v, want one beast", evs)
	}
}

// Conceal Wilderness Location hides a sublocation of a wilderness province
// and is refused where 100 or more peasants live (doc/r.texi "Conceal
// Wilderness Location [2731]").
//
// INTENT: olympia/relig.c:d_conceal_location tests and hides the priest's
// own location, not the one named; the named one is hidden.
func TestConcealWildernessLocation(t *testing.T) {
	sc, pl := deityScenario(t, 81, 82)
	wild := sc.AddProvince(10000, model.SubForest, "Wild")
	grove := sc.AddSubloc(20000, model.SubYewGrove, "Grove", wild.ID)
	town := sc.AddProvince(10001, model.SubPlain, "Settled")
	sc.Give(town.ID, skills.ItemPeasant, 500)
	inn := sc.AddSubloc(20001, model.SubYewGrove, "Copse", town.ID)
	hider := deityPriest(t, sc, 5000, pl.ID, wild.ID, skills.SkillDomingo, 2731)
	refused := deityPriest(t, sc, 5001, pl.ID, town.ID, skills.SkillDomingo, 2731)
	run(sc, pl.ID, unitOrders(hider.ID, fmt.Sprintf("use 2731 %s", grove.ID)),
		unitOrders(refused.ID, fmt.Sprintf("use 2731 %s", inn.ID)))
	if grove.Loc == nil || !grove.Loc.Hidden || wild.Loc.Hidden {
		t.Fatal("grove not concealed, or the priest's province was")
	}
	one(t, sc, refused.ID, "conceal_civilized")
}

