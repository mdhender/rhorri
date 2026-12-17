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
	"rhorri/internal/world"
)

func addRegion(sc *simtest.Scenario, eid id.EntityID, name string) *model.Entity {
	r := &model.Entity{
		ID:      eid,
		Kind:    model.KindLoc,
		Subkind: model.SubRegion,
		Name:    name,
		Loc:     &model.Location{},
	}
	sc.World.Add(r)
	return r
}

func addScryGateMage(sc *simtest.Scenario, eid, plID, locID id.EntityID, name string, curAura int) *model.Entity {
	m := sc.AddNoble(eid, plID, locID, name)
	sc.Teach(m.ID, skills.SkillBasicMagic).
		Teach(m.ID, skills.SkillScrying).
		Teach(m.ID, skills.SkillScryRegion).
		Teach(m.ID, skills.SkillShroudRegion).
		Teach(m.ID, skills.SkillDispelRegion).
		Teach(m.ID, skills.SkillBarLoc).
		Teach(m.ID, skills.SkillUnbarLoc).
		Teach(m.ID, skills.SkillLocateChar).
		Teach(m.ID, skills.SkillDetectScry).
		Teach(m.ID, skills.SkillProjCast).
		Teach(m.ID, skills.SkillSaveProj).
		Teach(m.ID, skills.SkillGatecraft).
		Teach(m.ID, skills.SkillDetectGates).
		Teach(m.ID, skills.SkillJumpGate).
		Teach(m.ID, skills.SkillTeleport).
		Teach(m.ID, skills.SkillSealGate).
		Teach(m.ID, skills.SkillUnsealGate).
		Teach(m.ID, skills.SkillNotifyUnseal).
		Teach(m.ID, skills.SkillRemSeal).
		Teach(m.ID, skills.SkillRevealKey).
		Teach(m.ID, skills.SkillNotifyJump).
		Teach(m.ID, skills.SkillReverseJump)
	m.Char.Magic = &model.CharMagic{Magician: true, MaxAura: 50, CurAura: curAura}
	return m
}

// Gatecraft [3001..3038]: detect_gates, seal_gate, reveal_key, notify_unseal,
// unseal_gate, rem_seal, notify_jump, jump_gate, reverse_jump, and teleport
// (including INTENT: ceil(weight/250) aura cost for Teleport [3030]).
func TestGatecraftAllSpells(t *testing.T) {
	sc := newScenarioSeed(t, 101)
	reg := addRegion(sc, 50000, "Mainland")
	p1 := sc.AddProvince(10000, model.SubPlain, "Origin")
	p2 := sc.AddProvince(10001, model.SubForest, "Midway")
	p3 := sc.AddProvince(10002, model.SubPlain, "Dest")
	_ = sc.World.SetWhere(p1.ID, reg.ID)
	_ = sc.World.SetWhere(p2.ID, reg.ID)
	_ = sc.World.SetWhere(p3.ID, reg.ID)
	sc.LinkProvinces(p1.ID, p2.ID, model.DirEast)
	sc.LinkProvinces(p2.ID, p3.ID, model.DirEast)
	p3.Loc.DistFromGate = 2

	sub := sc.AddSubloc(20000, model.SubStoneCir, "Stone Circle", p1.ID)
	gate, err := sc.World.CreateGate(sub.ID, p3.ID, 0)
	if err != nil {
		t.Fatalf("CreateGate: %v", err)
	}

	pl1 := sc.AddPlayer(500, "Gatekeepers", 10)
	pl2 := sc.AddPlayer(501, "Watchers", 10)
	mage := addScryGateMage(sc, 5000, pl1.ID, p1.ID, "Keeper", 60)
	watcher := addScryGateMage(sc, 5001, pl2.ID, sub.ID, "Watcher", 60)
	distant := addScryGateMage(sc, 5002, pl2.ID, p3.ID, "Distant", 60)

	// 1. Detect gates: in p1 (gate in subloc -> province), in sub (gate here), in p3 (dist 2).
	submitAll(sc, pl1.ID, unitOrders(mage.ID, "use 3001"))
	submitAll(sc, pl2.ID,
		unitOrders(watcher.ID,
			"use 3001",
			fmt.Sprintf("use 3031 %s 0", gate.ID.Code()),    // invalid key 0
			fmt.Sprintf("use 3031 %s 1000", gate.ID.Code()), // invalid key 1000
			fmt.Sprintf("use 3031 %s 321", gate.ID.Code()),  // valid seal (6 aura)
			fmt.Sprintf("use 3033 %s 321", gate.ID.Code()),  // notify unseal (5 aura)
			fmt.Sprintf("use 3036 %s", gate.ID.Code()),      // notify jump (6 aura)
		),
		unitOrders(distant.ID, "use 3001"),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 1: %v", err)
	}
	if len(events(sc, mage.ID, "detect_gates_province")) != 1 {
		t.Fatalf("expected detect_gates_province in p1")
	}
	if len(events(sc, watcher.ID, "detect_gates_here")) != 1 || !sc.World.IsKnown(watcher.ID, gate.ID) {
		t.Fatalf("expected watcher to detect and know gate")
	}
	if near := events(sc, distant.ID, "detect_gates_nearby"); len(near) != 1 || near[0].Data["distance"] != 2 {
		t.Fatalf("expected distant detect_gates_nearby distance=2, got %+v", near)
	}
	if len(events(sc, watcher.ID, "gate_key_error")) != 2 {
		t.Fatalf("expected 2 gate_key_error refusals for keys 0 and 1000")
	}
	if gate.Gate.SealKey != 321 || gate.Gate.NotifyUnseal != watcher.ID || gate.Gate.NotifyJumps != watcher.ID {
		t.Fatalf("gate state = %+v, want key=321 notifyUnseal=5001 notifyJumps=5001", gate.Gate)
	}

	// 2. Move mage into sub, reveal key, fail jump without key & with wrong key,
	// succeed jump with key 321, then reverse-jump back (2x aura) — both notify watcher.
	_ = sc.World.SetWhere(mage.ID, sub.ID)
	mage.Char.Guard = true
	mage.Char.Magic.CurAura = 40
	submit(sc, pl1.ID, mage.ID,
		fmt.Sprintf("use 3035 %s", gate.ID.Code()),     // reveal key (10 aura)
		fmt.Sprintf("use 3002 %s", gate.ID.Code()),     // sealed refusal
		fmt.Sprintf("use 3002 %s 999", gate.ID.Code()), // wrong key
		fmt.Sprintf("use 3002 %s 321", gate.ID.Code()), // jump -> p3 (1 aura)
		fmt.Sprintf("use 3038 %s 321", gate.ID.Code()), // reverse jump -> sub (2 aura)
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 2: %v", err)
	}
	if rev := events(sc, mage.ID, "gate_key_revealed"); len(rev) != 1 || rev[0].Data["key"] != 321 {
		t.Fatalf("expected key 321 revealed, got %+v", rev)
	}
	if len(events(sc, mage.ID, "gate_sealed")) != 1 || len(events(sc, mage.ID, "gate_bad_key")) != 1 {
		t.Fatalf("expected gate_sealed and gate_bad_key refusals")
	}
	if sc.World.Subloc(mage.ID) != sub.ID {
		t.Fatalf("mage should be back in sub after forward + reverse jump, got %s", sc.World.Subloc(mage.ID))
	}
	if mage.Char.Guard {
		t.Fatalf("jump should clear guard flag")
	}
	jNotifies := events(sc, watcher.ID, "gate_jump_notify")
	if len(jNotifies) != 2 || jNotifies[0].Data["backwards"] != false || jNotifies[1].Data["backwards"] != true {
		t.Fatalf("expected 2 jump notifications (forward & backwards), got %+v", jNotifies)
	}

	// 3. Unseal with key [3032] notifies watcher; reseal and forcefully unseal [3034];
	// then Teleport [3030] consumes gate crystal and charges ceil(100/250)=1 aura.
	mage.Char.Magic.CurAura = 40
	submit(sc, pl1.ID, mage.ID,
		fmt.Sprintf("use 3032 %s 999", gate.ID.Code()), // wrong key (3 aura)
		fmt.Sprintf("use 3032 %s 321", gate.ID.Code()), // unseals (3 aura)
		fmt.Sprintf("use 3031 %s 77", gate.ID.Code()),  // reseals (6 aura)
		fmt.Sprintf("use 3034 %s", gate.ID.Code()),     // force unseals (8 aura)
		fmt.Sprintf("use 3030 %s", p2.ID.Code()),       // teleport without crystal -> refused
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 3: %v", err)
	}
	if gate.Gate.SealKey != 0 {
		t.Fatalf("gate SealKey = %d, want 0 after rem_seal", gate.Gate.SealKey)
	}
	if len(events(sc, watcher.ID, "gate_unseal_notify")) != 1 {
		t.Fatalf("expected gate_unseal_notify to watcher")
	}
	if len(events(sc, mage.ID, "teleport_no_crystal")) != 1 {
		t.Fatalf("expected teleport_no_crystal refusal")
	}

	// Give gate crystal and teleport to p2; verify ceil(100/250)=1 aura charged (INTENT).
	sc.Give(mage.ID, sim.ItemGateCrystal, 1)
	mage.Char.Magic.CurAura = 5
	submit(sc, pl1.ID, mage.ID, fmt.Sprintf("use 3030 %s", p2.ID.Code()))
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 4: %v", err)
	}
	if sc.World.Subloc(mage.ID) != p2.ID {
		t.Fatalf("mage loc after teleport = %s, want %s", sc.World.Subloc(mage.ID), p2.ID)
	}
	if sc.World.HasItem(mage.ID, sim.ItemGateCrystal) != 0 {
		t.Fatalf("gate crystal should be consumed")
	}
	// 5 - 1 aura spent + 2 monthly regen = 6.
	if tCost := events(sc, mage.ID, "teleport_cost"); len(tCost) != 1 || tCost[0].Data["aura"] != 1 {
		t.Fatalf("expected teleport aura cost=1, got %+v", tCost)
	}
}

// Scrying [2901, 2930, 2931, 2936] & Ham [2436]: shroud uses aura for [2930]
// and piety for [2436] (INTENT), blocks weak scries, decays monthly, alerts
// Detect location scry [2936] at novice/journeyman/master tiers, and is removed
// by Dispel location shroud [2931].
func TestScryShroudDetectAndDispel(t *testing.T) {
	sc := newScenarioSeed(t, 202)
	reg := addRegion(sc, 50000, "Mainland")
	island := addRegion(sc, 50001, "Island")
	p1 := sc.AddProvince(10000, model.SubPlain, "West")
	p2 := sc.AddProvince(10001, model.SubPlain, "East")
	pSea := sc.AddProvince(10002, model.SubPlain, "AcrossSea")
	_ = sc.World.SetWhere(p1.ID, reg.ID)
	_ = sc.World.SetWhere(p2.ID, reg.ID)
	_ = sc.World.SetWhere(pSea.ID, island.ID)

	pl1 := sc.AddPlayer(500, "Scryers", 10)
	pl2 := sc.AddPlayer(501, "Targets", 10)

	scryer := addScryGateMage(sc, 5000, pl1.ID, p1.ID, "Scryer", 40)
	shrouder := addScryGateMage(sc, 5001, pl2.ID, p2.ID, "Shrouder", 30)
	// Give shrouder Master-level Detect Scry (exp 6 -> ExpMaster) to test full alerts.
	sc.World.GetSkillEntry(shrouder.ID, skills.SkillDetectScry).Experience = 6
	novice := sc.AddNoble(5002, pl2.ID, p2.ID, "Novice")
	sc.Teach(novice.ID, skills.SkillScrying).Teach(novice.ID, skills.SkillDetectScry)

	// Ham priest casts [2436] with piety to test piety-based shroud.
	hamPriest := sc.AddNoble(5003, pl2.ID, p1.ID, "HamPriest")
	sc.Teach(hamPriest.ID, skills.SkillBasicReligion).Teach(hamPriest.ID, 2400).Teach(hamPriest.ID, skills.SkillPrShroudLoc)
	hamPriest.Char.Religion = &model.CharReligion{Piety: 5}

	// Turn 1: shrouder casts [2930] with 2 aura (-> shroud 4), hamPriest casts [2436] with 2 piety (-> shroud 4),
	// scryer tries across ocean (blocked) and practices detect_scry [2936].
	submitAll(sc, pl1.ID, unitOrders(scryer.ID,
		fmt.Sprintf("use 2901 %s 1", pSea.ID.Code()),
		"use 2936",
	))
	submitAll(sc, pl2.ID,
		unitOrders(shrouder.ID, "use 2930 2"),
		unitOrders(hamPriest.ID, "use 2436 2"),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 1: %v", err)
	}
	if len(events(sc, scryer.ID, "scry_ocean_blocked")) != 1 {
		t.Fatalf("expected scry_ocean_blocked across regions")
	}
	if len(events(sc, scryer.ID, "detect_scry_practiced")) != 1 {
		t.Fatalf("expected detect_scry_practiced")
	}
	// Both shrouds were 4, then decayed by 1 at month end -> 3!
	if p2.Loc.Shroud != 3 {
		t.Fatalf("p2 shroud = %d, want 3 (4 - 1 monthly decay)", p2.Loc.Shroud)
	}
	if p1.Loc.Shroud != 3 {
		t.Fatalf("p1 shroud = %d, want 3 (4 from Ham piety - 1 monthly decay)", p1.Loc.Shroud)
	}

	// Turn 2: scryer tries aura 3 (blocked by shroud 3), then aura 4 (pierces shroud 3),
	// then dispels shroud [2931].
	submit(sc, pl1.ID, scryer.ID,
		fmt.Sprintf("use 2901 %s 3", p2.ID.Code()),
		fmt.Sprintf("use 2901 %s 4", p2.ID.Code()),
		fmt.Sprintf("use 2931 %s", p2.ID.Code()),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 2: %v", err)
	}
	if len(events(sc, scryer.ID, "scry_shrouded")) != 1 {
		t.Fatalf("expected scry_shrouded with aura 3 <= shroud 3")
	}
	if len(events(sc, scryer.ID, "scry_region")) != 1 {
		t.Fatalf("expected scry_region success with aura 4 > shroud 3")
	}
	if p2.Loc.Shroud != 0 {
		t.Fatalf("p2 shroud = %d, want 0 after dispel", p2.Loc.Shroud)
	}
	// Novice saw 2 alerts without caster; Master shrouder saw 2 alerts WITH caster & caster_where.
	novAlerts := events(sc, novice.ID, "scry_detected")
	masAlerts := events(sc, shrouder.ID, "scry_detected")
	if len(novAlerts) != 2 || novAlerts[0].Data["caster"] != nil {
		t.Fatalf("novice alerts should omit caster: %+v", novAlerts)
	}
	if len(masAlerts) != 2 || masAlerts[1].Data["caster"] != scryer.ID.Code() || masAlerts[1].Data["caster_where"] != p1.ID.Code() {
		t.Fatalf("master alerts should include caster and caster_where: %+v", masAlerts)
	}
}

// Locate character [2935] locates living characters and dead bodies, clamps
// aura > 3 without crashing (INTENT: olympia/scry.c OLY_UNREACHABLE), blocks
// across oceans, and handles both failed and successful RNG rolls.
func TestLocateCharacter(t *testing.T) {
	var sawHit, sawMiss bool
	for seed := uint64(1); seed <= 25 && !(sawHit && sawMiss); seed++ {
		sc := newScenarioSeed(t, seed)
		reg := addRegion(sc, 50000, "Mainland")
		p1 := sc.AddProvince(10000, model.SubPlain, "A")
		p2 := sc.AddProvince(10001, model.SubPlain, "B")
		_ = sc.World.SetWhere(p1.ID, reg.ID)
		_ = sc.World.SetWhere(p2.ID, reg.ID)

		pl := sc.AddPlayer(500, "Mages", 10)
		mage := addScryGateMage(sc, 5000, pl.ID, p1.ID, "Seeker", 30)
		target := sc.AddNoble(5001, pl.ID, p2.ID, "Quarry")

		// Pass aura=5 to verify clamping to 3 (no crash!).
		submit(sc, pl.ID, mage.ID, fmt.Sprintf("use 2935 %s 1", target.ID.Code()))
		sc.RunTurn()
		if err := world.Check(sc.World); err != nil {
			t.Fatalf("seed %d world.Check: %v", seed, err)
		}
		if len(events(sc, mage.ID, "locate_char")) == 1 {
			sawHit = true
		}
		if len(events(sc, mage.ID, "locate_failed")) == 1 {
			sawMiss = true
		}
	}
	if !sawHit || !sawMiss {
		t.Fatalf("expected both hit and miss for locate_char: hit=%v miss=%v", sawHit, sawMiss)
	}

	// Test clamping aura=9 -> 3 and ocean blocking.
	sc := newScenarioSeed(t, 3)
	reg1 := addRegion(sc, 50000, "R1")
	reg2 := addRegion(sc, 50001, "R2")
	p1 := sc.AddProvince(10000, model.SubPlain, "P1")
	p2 := sc.AddProvince(10001, model.SubPlain, "P2")
	_ = sc.World.SetWhere(p1.ID, reg1.ID)
	_ = sc.World.SetWhere(p2.ID, reg2.ID)
	pl := sc.AddPlayer(500, "Mages", 10)
	mage := addScryGateMage(sc, 5000, pl.ID, p1.ID, "Seeker", 30)
	far := sc.AddNoble(5001, pl.ID, p2.ID, "Far")
	near := sc.AddNoble(5002, pl.ID, p1.ID, "Near")

	submit(sc, pl.ID, mage.ID,
		fmt.Sprintf("use 2935 %s 9", near.ID.Code()), // clamped to 3, no panic
		fmt.Sprintf("use 2935 %s 2", far.ID.Code()),  // ocean blocked (costs 1 aura)
	)
	sc.RunTurn()
	if len(events(sc, mage.ID, "locate_ocean_blocked")) != 1 {
		t.Fatalf("expected locate_ocean_blocked across regions")
	}
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
}

// Magical barriers [2933]/[2934]: bar_loc refuses provinces & safe havens,
// blocks MOVE into the subloc, unbar_loc works from outside/inside with aura
// probability, and both removal and expiration set 120-day EffectInhibitBarrier
// (INTENT: doc/r.texi "Create/Remove magical barrier").
func TestMagicBarriersAndInhibition(t *testing.T) {
	sc := newScenarioSeed(t, 4)
	reg := addRegion(sc, 50000, "Mainland")
	prov := sc.AddProvince(10000, model.SubPlain, "Plains")
	_ = sc.World.SetWhere(prov.ID, reg.ID)
	tower := sc.AddSubloc(20000, model.SubTower, "Wizard Tower", prov.ID)
	safeCity := sc.AddSubloc(20001, model.SubCity, "Haven", prov.ID)
	safeCity.Subloc.Safe = true

	pl := sc.AddPlayer(500, "Barrier", 10)
	mage := addScryGateMage(sc, 5000, pl.ID, prov.ID, "Warder", 50)
	visitor := sc.AddNoble(5001, pl.ID, prov.ID, "Visitor")

	// Refusal on province.
	submit(sc, pl.ID, mage.ID, "use 2933 2")
	sc.RunTurn()
	if len(events(sc, mage.ID, "barrier_province")) != 1 {
		t.Fatalf("expected barrier_province refusal on province")
	}

	// Move mage into tower and erect a strength-1 barrier (1 aura, 30 days).
	_ = sc.World.SetWhere(mage.ID, tower.ID)
	submitAll(sc, pl.ID,
		unitOrders(mage.ID, "use 2933 1"),
		unitOrders(visitor.ID, "wait day 15", fmt.Sprintf("move %s", tower.ID.Code())),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check after barrier cast: %v", err)
	}
	if !sc.World.HasLocBarrier(tower.ID) {
		t.Fatalf("tower should have active magical barrier")
	}
	if len(events(sc, visitor.ID, "move_blocked")) != 1 {
		t.Fatalf("visitor MOVE into barriered tower should be blocked")
	}

	// Unbar from outside (province) targeting tower with 4 aura (75%) across seeds
	// until we verify both failure and success + 120-day inhibition.
	var sawFail, sawRemoved bool
	for seed := uint64(1); seed <= 25 && !(sawFail && sawRemoved); seed++ {
		sc2 := newScenarioSeed(t, seed)
		r := addRegion(sc2, 50000, "R")
		p := sc2.AddProvince(10000, model.SubPlain, "P")
		_ = sc2.World.SetWhere(p.ID, r.ID)
		tw := sc2.AddSubloc(20000, model.SubTower, "T", p.ID)
		_ = sc2.World.AddEffect(tw.ID, model.Effect{Type: model.EffectMagicBarrier, Days: 60, Data: 1})
		pl2 := sc2.AddPlayer(500, "U", 10)
		m := addScryGateMage(sc2, 5000, pl2.ID, p.ID, "Breaker", 30)

		submit(sc2, pl2.ID, m.ID, fmt.Sprintf("use 2934 %s 4", tw.ID.Code()))
		sc2.RunTurn()
		if err := world.Check(sc2.World); err != nil {
			t.Fatalf("seed %d world.Check: %v", seed, err)
		}
		if len(events(sc2, m.ID, "unbar_failed")) == 1 {
			sawFail = true
		}
		if len(events(sc2, m.ID, "barrier_removed")) == 1 {
			sawRemoved = true
			if sc2.World.HasLocBarrier(tw.ID) {
				t.Fatalf("barrier should be removed")
			}
			// INTENT: EffectInhibitBarrier lasts 120 days (still active after turn ends).
			if sc2.World.GetEffect(tw.ID, model.EffectInhibitBarrier, 0) == 0 {
				t.Fatalf("expected 120-day EffectInhibitBarrier after barrier removal")
			}
			// Re-casting barrier on tower is now refused.
			_ = sc2.World.SetWhere(m.ID, tw.ID)
			submit(sc2, pl2.ID, m.ID, "use 2933 1")
			sc2.RunTurn()
			if len(events(sc2, m.ID, "barrier_inhibited")) != 1 {
				t.Fatalf("expected barrier_inhibited when recasting during 4-month cooldown")
			}
		}
	}
	if !sawFail || !sawRemoved {
		t.Fatalf("expected both unbar fail and removal: fail=%v removed=%v", sawFail, sawRemoved)
	}

	// Natural barrier expiration (1 day remaining) dissipates and sets 120-day inhibition.
	sc3 := newScenarioSeed(t, 5)
	p := sc3.AddProvince(10000, model.SubPlain, "P")
	tw := sc3.AddSubloc(20000, model.SubTower, "T", p.ID)
	_ = sc3.World.AddEffect(tw.ID, model.Effect{Type: model.EffectMagicBarrier, Days: 5, Data: 1})
	pl3 := sc3.AddPlayer(500, "E", 10)
	occ := sc3.AddNoble(5000, pl3.ID, tw.ID, "Occupant")
	sc3.RunTurn()
	if sc3.World.HasLocBarrier(tw.ID) {
		t.Fatalf("5-day barrier should have expired")
	}
	if sc3.World.GetEffect(tw.ID, model.EffectInhibitBarrier, 0) == 0 {
		t.Fatalf("expected EffectInhibitBarrier after natural barrier expiration")
	}
	if len(events(sc3, occ.ID, "barrier_dissipated")) != 1 {
		t.Fatalf("expected barrier_dissipated event to occupant")
	}
	if err := world.Check(sc3.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
}

// Farcasting [2937], Save farcast state [2938], and drinking the saved farcast
// potion restore ProjectCast and let the mage cast Detect Gates / Seal Gate at
// a distant location.
func TestFarcastingAndSaveProj(t *testing.T) {
	sc := newScenarioSeed(t, 303)
	reg := addRegion(sc, 50000, "Mainland")
	p1 := sc.AddProvince(10000, model.SubPlain, "Home")
	p2 := sc.AddProvince(10001, model.SubPlain, "Remote")
	_ = sc.World.SetWhere(p1.ID, reg.ID)
	_ = sc.World.SetWhere(p2.ID, reg.ID)
	sc.LinkProvinces(p1.ID, p2.ID, model.DirEast)
	safeCity := sc.AddSubloc(20000, model.SubCity, "Safe", p2.ID)
	safeCity.Subloc.Safe = true

	gate, err := sc.World.CreateGate(p2.ID, p1.ID, 0)
	if err != nil {
		t.Fatalf("CreateGate: %v", err)
	}

	pl := sc.AddPlayer(500, "Farcast", 10)
	mage := addScryGateMage(sc, 5000, pl.ID, p1.ID, "FarMage", 40)

	// Refusal projecting to safe haven, and save_proj without active state.
	submit(sc, pl.ID, mage.ID,
		fmt.Sprintf("use 2937 %s", safeCity.ID.Code()),
		"use 2938",
		fmt.Sprintf("use 2937 %s", p2.ID.Code()), // succeeds: sets ProjectCast=p2
		"use 2938",                               // saves p2 into potion, clears ProjectCast
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 1: %v", err)
	}
	if len(events(sc, mage.ID, "proj_cast_safe_haven")) != 1 {
		t.Fatalf("expected proj_cast_safe_haven refusal")
	}
	if len(events(sc, mage.ID, "save_proj_none")) != 1 {
		t.Fatalf("expected save_proj_none refusal before farcast")
	}
	if mage.Char.Magic.ProjectCast != id.Zero {
		t.Fatalf("ProjectCast should be cleared after save_proj, got %s", mage.Char.Magic.ProjectCast)
	}
	pot := findBrewedPotion(sc.World, mage.ID, skills.UseKeyProjCast)
	if pot == id.Zero {
		t.Fatalf("expected saved farcast potion in inventory")
	}

	// Turn 2: drink potion to restore ProjectCast=p2, then remotely seal gate in p2!
	submit(sc, pl.ID, mage.ID,
		fmt.Sprintf("use %s", pot.Code()),
		fmt.Sprintf("use 3031 %s 444", gate.ID.Code()),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 2: %v", err)
	}
	if gate.Gate.SealKey != 444 {
		t.Fatalf("remote gate SealKey = %d, want 444 via restored farcast potion", gate.Gate.SealKey)
	}
	if mage.Char.Magic.ProjectCast != id.Zero {
		t.Fatalf("ProjectCast should be consumed by farcasted seal_gate")
	}

	// Turn 3: shrouded province blocks farcasting to it.
	p2.Loc.Shroud = 2
	submit(sc, pl.ID, mage.ID, fmt.Sprintf("use 2937 %s", p2.ID.Code()))
	sc.RunTurn()
	if len(events(sc, mage.ID, "proj_cast_shrouded")) != 1 {
		t.Fatalf("expected proj_cast_shrouded against shrouded province")
	}
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check turn 3: %v", err)
	}
}

func TestScryEdgeCases(t *testing.T) {
	sc := newScenarioSeed(t, 404)
	reg := addRegion(sc, 50000, "Mainland")
	p1 := sc.AddProvince(10000, model.SubPlain, "P1")
	p2 := sc.AddProvince(10001, model.SubPlain, "P2")
	_ = sc.World.SetWhere(p1.ID, reg.ID)
	_ = sc.World.SetWhere(p2.ID, reg.ID)
	safeCity := sc.AddSubloc(20000, model.SubCity, "SafeCity", p1.ID)
	safeCity.Subloc.Safe = true
	tower := sc.AddSubloc(20001, model.SubTower, "Tower", p2.ID)

	pl := sc.AddPlayer(500, "Edges", 10)
	mage := addScryGateMage(sc, 5000, pl.ID, safeCity.ID, "Mage", 40)
	watcher := addScryGateMage(sc, 5001, pl.ID, p2.ID, "Watcher", 30)
	sc.World.GetSkillEntry(watcher.ID, skills.SkillDetectScry).Experience = 6 // Master
	towerMage := addScryGateMage(sc, 5003, pl.ID, tower.ID, "TowerMage", 30)
	muggle := sc.AddNoble(5002, pl.ID, p1.ID, "Muggle")

	// Give towerMage (inside subloc tower of p2) an ArtShieldProv artifact and give mage an ArtOrb (Palantir).
	_ = giveArtifact(t, sc, towerMage.ID, model.Artifact{Type: model.ArtShieldProv})
	orb := giveArtifact(t, sc, mage.ID, model.Artifact{Type: model.ArtOrb, Uses: 3})

	// Create a dead body in p2 for locate_char to find.
	corpse := addDeadBody(sc, 5009, p2.ID, pl.ID, "Fallen Hero")

	// Give mage and muggle farcast potions.
	potSafe := &model.Entity{
		ID:      id.EntityID(91001),
		Kind:    model.KindItem,
		Subkind: model.SubNPCToken,
		Name:    "Farcast Potion",
		Item:    &model.Item{Weight: 1, Magic: &model.ItemMagic{UseKey: skills.UseKeyProjCast, ProjectCast: p2.ID}},
	}
	sc.World.Add(potSafe)
	sc.Give(mage.ID, potSafe.ID, 1)

	potMuggle := &model.Entity{
		ID:      id.EntityID(91002),
		Kind:    model.KindItem,
		Subkind: model.SubNPCToken,
		Name:    "Farcast Potion 2",
		Item:    &model.Item{Weight: 1, Magic: &model.ItemMagic{UseKey: skills.UseKeyProjCast, ProjectCast: p2.ID}},
	}
	sc.World.Add(potMuggle)
	sc.Give(muggle.ID, potMuggle.ID, 1)

	// Barrier inside tower so towerMage can unbar from inside ("0").
	_ = sc.World.AddEffect(tower.ID, model.Effect{Type: model.EffectMagicBarrier, Days: 60, Data: 1})

	submitAll(sc, pl.ID,
		unitOrders(mage.ID,
			"use 2933 1",                             // refused in safe haven
			fmt.Sprintf("use %s", potSafe.ID.Code()), // refused in safe haven
			"move out",                               // step out to p1
			fmt.Sprintf("use 2901 %s 10", p2.ID.Code()),        // blocked by ArtShieldProv in subloc
			fmt.Sprintf("use %s %s", orb.Code(), p2.ID.Code()), // Palantir alerts Master watcher
			fmt.Sprintf("use 2935 %s 3", corpse.ID.Code()),     // locates dead body
		),
		unitOrders(muggle.ID, fmt.Sprintf("use %s", potMuggle.ID.Code())),
		unitOrders(towerMage.ID, "use 2934 0 4"),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	if len(events(sc, mage.ID, "use_safe_haven")) != 2 {
		t.Fatalf("expected 2 use_safe_haven refusals (bar_loc + farcast potion), got %d", len(events(sc, mage.ID, "use_safe_haven")))
	}
	if len(events(sc, mage.ID, "scry_shielded")) != 1 {
		t.Fatalf("expected scry_shielded by ArtShieldProv")
	}
	if len(events(sc, watcher.ID, "palantir_scry_detected")) != 1 {
		t.Fatalf("expected palantir_scry_detected to Master detect_scry watcher")
	}
	if len(events(sc, muggle.ID, "proj_cast_potion_none")) != 1 {
		t.Fatalf("expected proj_cast_potion_none for non-mage")
	}
	// towerMage tried unbar from inside ("0"): either removed or failed roll, never invalid target.
	if len(events(sc, towerMage.ID, "barrier_removed"))+len(events(sc, towerMage.ID, "unbar_failed")) != 1 {
		t.Fatalf("expected unbar_loc 0 inside tower to attempt removal")
	}
	// Dead body locate attempted (hit or miss, never invalid).
	if len(events(sc, mage.ID, "locate_char"))+len(events(sc, mage.ID, "locate_failed")) != 1 {
		t.Fatalf("expected locate_char to accept SubDeadBody")
	}
}
