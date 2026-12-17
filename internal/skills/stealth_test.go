// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

func newCombatSkillScenario(t *testing.T, s1, s2 uint64) *simtest.Scenario {
	t.Helper()
	return simtest.New(t, s1, s2, combat.Register, skills.Register)
}

func assertWorldValid(t *testing.T, w *world.World) {
	t.Helper()
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check failed: %v", diags)
	}
}

func TestSpyInvSkillsLordAndHideLord(t *testing.T) {
	sc := newCombatSkillScenario(t, 101, 202)
	prov := sc.AddProvince(10000, model.SubPlain, "Vale")
	p1 := sc.AddPlayer(500, "Spies", 10)
	p2 := sc.AddPlayer(501, "Targets", 10)

	spy := sc.AddNoble(5000, p1.ID, prov.ID, "Spy")
	sc.Teach(spy.ID, skills.SkillStealth).
		Teach(spy.ID, skills.SkillSpyInv).
		Teach(spy.ID, skills.SkillSpySkills).
		Teach(spy.ID, skills.SkillSpyLord)

	target := sc.AddNoble(5001, p2.ID, prov.ID, "Mark")
	sc.Give(target.ID, sim.ItemGold, 350).Give(target.ID, sim.ItemWood, 12)
	sc.Teach(target.ID, skills.SkillCombat)

	cloaked := sc.AddNoble(5002, p2.ID, prov.ID, "Shadow")
	sc.Teach(cloaked.ID, skills.SkillStealth).Teach(cloaked.ID, skills.SkillHideLord)

	// Conceal faction [1205] prevents automatic same-faction defense.
	if sc.World.IsDefend(cloaked.ID, target.ID) {
		t.Fatal("cloaked noble should not auto-defend same-faction noble")
	}
	if !sc.World.IsDefend(target.ID, cloaked.ID) {
		t.Fatal("normal noble should auto-defend same-faction noble")
	}

	submit(sc, p1.ID, spy.ID,
		fmt.Sprintf("use 1202 %s", target.ID),
		fmt.Sprintf("use 1203 %s", target.ID),
		fmt.Sprintf("use 1204 %s", target.ID),
		fmt.Sprintf("use 1204 %s", cloaked.ID),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if evs := events(sc, spy.ID, "spy_inv"); len(evs) != 1 {
		t.Fatalf("spy_inv events = %d, want 1", len(evs))
	}
	if evs := events(sc, spy.ID, "spy_skills"); len(evs) != 1 {
		t.Fatalf("spy_skills events = %d, want 1", len(evs))
	}
	lordEvs := events(sc, spy.ID, "spy_lord")
	if len(lordEvs) != 1 || lordEvs[0].Data["lord"] != p2.ID.Code() {
		t.Fatalf("spy_lord events = %v, want lord %s", lordEvs, p2.ID.Code())
	}
	if evs := events(sc, spy.ID, "spy_lord_failed"); len(evs) != 1 {
		t.Fatalf("spy_lord_failed for HideLord target = %d, want 1", len(evs))
	}
}

func TestHideSelfSeekAndClosedBorderSneak(t *testing.T) {
	sc := newCombatSkillScenario(t, 7, 13)
	pA := sc.AddProvince(10000, model.SubPlain, "West")
	pB := sc.AddProvince(10001, model.SubPlain, "East")
	sc.LinkProvinces(pA.ID, pB.ID, model.DirEast)

	p1 := sc.AddPlayer(500, "Stealthy", 10)
	p2 := sc.AddPlayer(501, "Watchers", 10)

	// Close East border with a watcher owner.
	owner := sc.AddNoble(5010, p2.ID, pB.ID, "BorderGuard")
	_ = owner
	pB.Loc.Control = &model.LocControl{Closed: true}

	rogue := sc.AddNoble(5000, p1.ID, pA.ID, "Rogue")
	sc.Teach(rogue.ID, skills.SkillStealth).Teach(rogue.ID, skills.SkillHideSelf)
	// Ninjas are permitted while hiding.
	sc.Give(rogue.ID, skills.ItemNinja, 2)

	crowded := sc.AddNoble(5001, p1.ID, pA.ID, "Crowded")
	sc.Teach(crowded.ID, skills.SkillStealth).Teach(crowded.ID, skills.SkillHideSelf)
	sc.Give(crowded.ID, sim.ItemSoldier, 3)

	seeker := sc.AddNoble(5002, p2.ID, pA.ID, "Seeker")
	sc.Teach(seeker.ID, skills.SkillRanger).Teach(seeker.ID, skills.SkillSpotHidden)
	sc.World.GetSkillEntry(seeker.ID, skills.SkillSpotHidden).Experience = 8

	submitAll(sc, p1.ID,
		unitOrders(rogue.ID, "hide 1"),
		unitOrders(crowded.ID, "hide 1"),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if !sc.World.CharReallyHidden(rogue.ID) {
		t.Fatal("rogue with only ninjas should be hidden")
	}
	if sc.World.CharReallyHidden(crowded.ID) {
		t.Fatal("crowded noble with soldiers must not hide")
	}
	if len(events(sc, crowded.ID, "hide_not_alone")) == 0 {
		t.Fatal("expected hide_not_alone event for noble with soldiers")
	}
	if sc.World.CharHere(seeker.ID, rogue.ID) {
		t.Fatal("hidden rogue should not be visible to enemy before seek")
	}

	// Seeker finds hidden rogue via SEEK.
	submit(sc, p2.ID, seeker.ID, fmt.Sprintf("seek %s", rogue.ID))
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if len(events(sc, seeker.ID, "seek_found")) == 0 {
		t.Fatal("expected seeker with Spot Hidden to find rogue")
	}
	if !sc.World.CharHere(seeker.ID, rogue.ID) {
		t.Fatal("rogue should be visible to seeker after SEEK succeeds")
	}

	// Hidden rogue moves east past closed border; moving clears contacts,
	// and HIDE 0 unhides immediately.
	submit(sc, p1.ID, rogue.ID, "move e", "hide 0")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if sc.World.Subloc(rogue.ID) != pB.ID {
		t.Fatalf("rogue loc = %s, want %s (hidden noble sneaks past closed province border)", sc.World.Subloc(rogue.ID), pB.ID)
	}
	if len(rogue.Char.Contact) != 0 {
		t.Fatalf("moving must clear contacts, got %v", rogue.Char.Contact)
	}
	if sc.World.CharReallyHidden(rogue.ID) {
		t.Fatal("hide 0 should unhide immediately")
	}
}

func TestConcealNation(t *testing.T) {
	sc := newCombatSkillScenario(t, 21, 34)
	prov := sc.AddProvince(10000, model.SubPlain, "Crossroads")
	p1 := sc.AddPlayer(500, "Envoy", 10)
	p1.Player.Nation = id.EntityID(901) // Mandor

	noble := sc.AddNoble(5000, p1.ID, prov.ID, "Agent")
	sc.Teach(noble.ID, skills.SkillStealth).Teach(noble.ID, skills.SkillConcealNation)

	// Invalid nation prefix fails; valid prefix "Pen" disguises as Pen (902).
	submit(sc, p1.ID, noble.ID, "use 1291 Nonexistent", "use 1291 Pen")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if len(events(sc, noble.ID, "conceal_nation_error")) != 1 {
		t.Fatal("expected conceal_nation_error for unknown prefix")
	}
	if len(events(sc, noble.ID, "conceal_nation")) != 1 {
		t.Fatal("expected conceal_nation event for Pen")
	}
	// Effect lasts 14 days starting day 7 -> expires on day 21, so check by
	// starting on day 22 of next turn so it is still active at turn end.
	submit(sc, p1.ID, noble.ID, "wait time 18", "use 1291 Pen")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if got := sc.World.Nation(noble.ID); got != id.EntityID(902) {
		t.Fatalf("Nation = %s, want 902 (Pen)", got)
	}
}

func TestSneakBuild(t *testing.T) {
	sc := newCombatSkillScenario(t, 55, 66)
	prov := sc.AddProvince(10000, model.SubPlain, "Keep")
	tower := sc.AddSubloc(20000, model.SubTower, "ClosedTower", prov.ID)
	tower.Subloc.Control = &model.LocControl{Closed: true}

	p1 := sc.AddPlayer(500, "Infiltrators", 10)
	p2 := sc.AddPlayer(501, "Owners", 10)
	_ = sc.AddNoble(5010, p2.ID, tower.ID, "TowerLord")

	thief := sc.AddNoble(5000, p1.ID, prov.ID, "Burglar")
	sc.Teach(thief.ID, skills.SkillStealth).Teach(thief.ID, skills.SkillSneakBuild)

	// Normal MOVE is refused by Closed tower, SNEAK enters, then SNEAK exits.
	submit(sc, p1.ID, thief.ID,
		fmt.Sprintf("move %s", tower.ID),
		fmt.Sprintf("sneak %s", tower.ID),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if len(events(sc, thief.ID, "move_refused")) != 1 {
		t.Fatal("expected normal move into closed tower to be refused")
	}
	if sc.World.Subloc(thief.ID) != tower.ID {
		t.Fatalf("thief loc = %s, want %s after SNEAK", sc.World.Subloc(thief.ID), tower.ID)
	}

	submit(sc, p1.ID, thief.ID, "sneak")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if sc.World.Subloc(thief.ID) != prov.ID {
		t.Fatalf("thief loc = %s, want %s after SNEAK out", sc.World.Subloc(thief.ID), prov.ID)
	}
}

func TestFindRich(t *testing.T) {
	sc := newCombatSkillScenario(t, 12, 34)
	pA := sc.AddProvince(10000, model.SubPlain, "Home")
	pB := sc.AddProvince(10001, model.SubPlain, "Near")
	pC := sc.AddProvince(10002, model.SubPlain, "TwoHops")
	pD := sc.AddProvince(10003, model.SubPlain, "TooFar")
	sc.LinkProvinces(pA.ID, pB.ID, model.DirEast)
	sc.LinkProvinces(pB.ID, pC.ID, model.DirEast)
	sc.LinkProvinces(pC.ID, pD.ID, model.DirEast)

	inn := sc.AddSubloc(20000, model.SubInn, "Tavern", pA.ID)
	p1 := sc.AddPlayer(500, "Listeners", 10)
	p2 := sc.AddPlayer(501, "Merchants", 10)

	spy := sc.AddNoble(5000, p1.ID, pA.ID, "Spy")
	sc.Teach(spy.ID, skills.SkillStealth).Teach(spy.ID, skills.SkillFindRich)

	// Own-faction rich noble is ignored; noble 3 hops away is out of range;
	// noble 2 hops away with 2500 gold is found ("vast quantity").
	ownRich := sc.AddNoble(5001, p1.ID, pA.ID, "Ally")
	sc.Give(ownRich.ID, sim.ItemGold, 9000)
	nearRich := sc.AddNoble(5002, p2.ID, pC.ID, "Croesus")
	sc.Give(nearRich.ID, sim.ItemGold, 2500)
	farRich := sc.AddNoble(5003, p2.ID, pD.ID, "Distant")
	sc.Give(farRich.ID, sim.ItemGold, 9999)

	// Fails outside inn, succeeds inside inn.
	submit(sc, p1.ID, spy.ID, "use 1230", fmt.Sprintf("move %s", inn.ID), "use 1230")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if len(events(sc, spy.ID, "find_rich_needs_inn")) != 1 {
		t.Fatal("expected refusal outside inn")
	}
	evs := events(sc, spy.ID, "find_rich")
	if len(evs) != 1 || evs[0].Data["target"] != nearRich.ID.Code() || evs[0].Data["tier"] != "vast quantity" {
		t.Fatalf("find_rich events = %v, want target %s vast quantity", evs, nearRich.ID.Code())
	}
}

func TestTorture(t *testing.T) {
	sc := newCombatSkillScenario(t, 44, 55)
	prov := sc.AddProvince(10000, model.SubPlain, "Dungeon")
	p1 := sc.AddPlayer(500, "Inquisitors", 10)
	p2 := sc.AddPlayer(501, "Captives", 10)

	inq := sc.AddNoble(5000, p1.ID, prov.ID, "Inquisitor")
	sc.Teach(inq.ID, skills.SkillStealth).Teach(inq.ID, skills.SkillTorture)

	fearPris := sc.AddNoble(5001, p2.ID, prov.ID, "Weakling")
	fearPris.Char.LoyaltyKind = model.LoyFear
	fearPris.Char.LoyaltyRate = 10
	_ = sc.World.TakePrisoner(inq.ID, fearPris.ID)

	guardedPris := sc.AddNoble(5002, p2.ID, prov.ID, "Steadfast")
	guardedPris.Char.LoyaltyKind = model.LoyFear
	_ = sc.World.AddEffect(guardedPris.ID, model.Effect{Type: model.EffectGuardLoyalty, Days: 30, Data: 1})
	_ = sc.World.TakePrisoner(inq.ID, guardedPris.ID)

	fragilePris := sc.AddNoble(5003, p2.ID, prov.ID, "Fragile")
	fragilePris.Char.Health = 40
	fragilePris.Char.LoyaltyKind = model.LoyFear
	_ = sc.World.TakePrisoner(inq.ID, fragilePris.ID)

	submit(sc, p1.ID, inq.ID,
		fmt.Sprintf("torture %s", fearPris.ID),
		fmt.Sprintf("torture %s", guardedPris.ID),
		fmt.Sprintf("torture %s", fragilePris.ID),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	evs := events(sc, inq.ID, "torture_success")
	if len(evs) != 1 || evs[0].Data["lord"] != p2.ID.Code() {
		t.Fatalf("torture_success = %v, want lord %s", evs, p2.ID.Code())
	}
	if fearPris.Char.Health >= 100 {
		t.Fatalf("fearPris health = %d, expected wound from torture", fearPris.Char.Health)
	}
	if len(events(sc, inq.ID, "torture_resisted")) != 1 {
		t.Fatal("expected EffectGuardLoyalty to resist torture")
	}
	if len(events(sc, inq.ID, "torture_died")) != 1 {
		t.Fatal("expected fragile prisoner to die under torture")
	}
	if fragilePris.Kind == model.KindChar {
		t.Fatal("fragile prisoner should no longer be a living character")
	}
}

func TestPettyThief(t *testing.T) {
	sc := newCombatSkillScenario(t, 88, 99)
	prov := sc.AddProvince(10000, model.SubPlain, "MarketShire")
	sc.Give(prov.ID, sim.ItemPeasant, 200).Give(prov.ID, sim.ItemGold, 50)
	barren := sc.AddProvince(10001, model.SubDesert, "Barren")
	sc.Give(barren.ID, sim.ItemPeasant, 50)

	p1 := sc.AddPlayer(500, "Guild", 10)
	thief := sc.AddNoble(5000, p1.ID, prov.ID, "Pickpocket")
	sc.Teach(thief.ID, skills.SkillStealth).Teach(thief.ID, skills.SkillPettyThief)

	desertThief := sc.AddNoble(5001, p1.ID, barren.ID, "Stranded")
	sc.Teach(desertThief.ID, skills.SkillStealth).Teach(desertThief.ID, skills.SkillPettyThief)

	submitAll(sc, p1.ID,
		unitOrders(thief.ID, "use 1201"),
		unitOrders(desertThief.ID, "use 1201"),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	// Novice earns 1 gold/day for 7 days = 7 gold.
	if got := sc.World.HasItem(thief.ID, sim.ItemGold); got != 7 {
		t.Fatalf("thief gold = %d, want 7", got)
	}
	if got := sc.World.HasItem(prov.ID, sim.ItemPeasant); got >= 200 {
		t.Fatalf("province peasants = %d, want < 200 driven away by thievery", got)
	}
	if len(events(sc, desertThief.ID, "thief_no_peasants")) != 1 {
		t.Fatal("expected thief_no_peasants in barren province")
	}
}

func TestAssassinateAndBodyguardCaptureRegression(t *testing.T) {
	// INTENT regression test: doc/r.texi "Assassinate Noble [1292]" states
	// bodyguards have a 25% chance to capture the assassin even after a slain
	// target; olympia/stealth.c:961 called take_prisoner(target, c->who) on the
	// dead target. Verify both kill+capture into surviving bodyguard and wrong
	// location refusal while keeping world.Check(w) clean.
	var capturedAfterKill bool
	for seed := uint64(1); seed <= 60; seed++ {
		sc := newCombatSkillScenario(t, seed, seed*31+7)
		prov := sc.AddProvince(10000, model.SubPlain, "CapitalProv")
		city := sc.AddSubloc(20000, model.SubCity, "Capital", prov.ID)
		p1 := sc.AddPlayer(500, "Assassins", 10)
		p2 := sc.AddPlayer(501, "Royals", 10)

		assassin := sc.AddNoble(5000, p1.ID, city.ID, "Blade")
		sc.Teach(assassin.ID, skills.SkillStealth).Teach(assassin.ID, skills.SkillAssassinate)
		sc.World.GetSkillEntry(assassin.ID, skills.SkillAssassinate).Experience = 20

		victim := sc.AddNoble(5001, p2.ID, city.ID, "Duke")
		guard := sc.AddNoble(5002, p2.ID, city.ID, "Bodyguard")
		sc.Teach(guard.ID, skills.SkillRanger).Teach(guard.ID, skills.SkillProtectNoble)
		sc.World.GetSkillEntry(guard.ID, skills.SkillProtectNoble).Experience = 1
		_ = sc.World.JoinStack(guard.ID, victim.ID)

		submit(sc, p1.ID, assassin.ID, fmt.Sprintf("use 1292 %s", victim.ID))
		sc.RunTurn()
		assertWorldValid(t, sc.World)

		if victim.Kind != model.KindChar && sc.World.HasPrisoner(guard.ID, assassin.ID) {
			capturedAfterKill = true
			break
		}
	}
	if !capturedAfterKill {
		t.Fatal("expected at least one seed where assassin kills victim and is captured by surviving bodyguard")
	}

	// Refusal in open province (must be city or castle).
	sc := newCombatSkillScenario(t, 1, 2)
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	p1 := sc.AddPlayer(500, "Assassins", 10)
	p2 := sc.AddPlayer(501, "Targets", 10)
	a := sc.AddNoble(5000, p1.ID, prov.ID, "Blade")
	v := sc.AddNoble(5001, p2.ID, prov.ID, "Mark")
	sc.Teach(a.ID, skills.SkillStealth).Teach(a.ID, skills.SkillAssassinate)

	submit(sc, p1.ID, a.ID, fmt.Sprintf("use 1292 %s", v.ID))
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	if len(events(sc, a.ID, "assassinate_wrong_loc")) != 1 {
		t.Fatal("expected assassinate_wrong_loc in open province")
	}
}
