// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat_test

import (
	"fmt"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
)

func TestCombatMissileMeleeAndBehindFormation(t *testing.T) {
	sc := simtest.New(t, 101, 202, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	p1 := sc.AddPlayer(500, "Attacker", 10)
	p2 := sc.AddPlayer(501, "Defender", 10)

	att := sc.AddNoble(5000, p1.ID, prov.ID, "Sir Attacker")
	defFront := sc.AddNoble(5001, p2.ID, prov.ID, "Sir Shield")
	defRear := sc.AddNoble(5002, p2.ID, prov.ID, "Lady Archer")

	sc.Give(att.ID, sim.ItemGold, 500)
	sc.Give(att.ID, combat.ItemSoldier, 10)
	sc.Give(defFront.ID, sim.ItemGold, 500)
	sc.Give(defFront.ID, combat.ItemSoldier, 8)
	sc.Give(defRear.ID, sim.ItemGold, 500)
	sc.Give(defRear.ID, combat.ItemArcher, 8)

	// Stack rear archers behind front shield wall.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbehind 2\nstack %s\nend\n", p2.ID, defRear.ID, defFront.ID))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nattack %s\nend\n", p1.ID, att.ID, defFront.ID))
	sc.RunTurn()

	// Verify defender got an initial missile round and combat events were emitted.
	sawStart := false
	sawInitialMissile := false
	sawResult := false
	for _, ev := range sc.World.Events {
		if ev.Category != model.EventCombat {
			continue
		}
		switch ev.Code {
		case "combat_start":
			sawStart = true
		case "combat_initial_missile":
			sawInitialMissile = true
		case "combat_result":
			sawResult = true
		}
	}
	if !sawStart || !sawResult {
		t.Fatalf("expected combat_start and combat_result events (start=%v, result=%v)", sawStart, sawResult)
	}
	if !sawInitialMissile {
		t.Fatalf("expected initial missile round event from rear archers")
	}
	// Rear archers should be protected while front soldiers exist.
	if sc.World.HasItem(defRear.ID, combat.ItemArcher) != 8 {
		t.Fatalf("expected rear archers to take no hits while protected, remaining=%d",
			sc.World.HasItem(defRear.ID, combat.ItemArcher))
	}
}

func TestCombatFortificationDefenseAndMoatRegression(t *testing.T) {
	// Regression test for INTENT fix: olympia/combat.c:real_resolve_hit() scales
	// attack/defense by 100 (lines 1910-1911) but adds unscaled defense_bonus at
	// line 2036. With proper *100 scaling (r.texi "Fortifications"), a castle with
	// defense 50 + EffectImproveFort 25 + Moat gives strong protection to defenders
	// against an attacking army with archers.
	runSiege := func(withFort, withMoat bool) (defSoldiersLeft, attSoldiersLeft int) {
		sc := simtest.New(t, 777, 888, combat.Register)
		prov := sc.AddProvince(10000, model.SubPlain, "Plain")
		p1 := sc.AddPlayer(500, "Besieger", 10)
		p2 := sc.AddPlayer(501, "Castellan", 10)

		att := sc.AddNoble(5000, p1.ID, prov.ID, "Attacker")
		attArch := sc.AddNoble(5002, p1.ID, prov.ID, "Bowmaster")
		sc.Give(att.ID, combat.ItemSoldier, 10)
		sc.Give(attArch.ID, combat.ItemArcher, 10)
		attArch.Char.Behind = 1
		if err := sc.World.JoinStack(attArch.ID, att.ID); err != nil {
			t.Fatalf("JoinStack: %v", err)
		}

		var targetID = prov.ID
		var def *model.Entity
		if withFort {
			castle := sc.AddSubloc(20000, model.SubCastle, "Ironhold", prov.ID)
			castle.Subloc.Defense = 50
			castle.Subloc.HP = 100
			castle.Subloc.Moat = withMoat
			_ = sc.World.AddEffect(castle.ID, model.Effect{Type: model.EffectImproveFort, Data: 25, Days: 30})
			_ = sc.World.AddEffect(castle.ID, model.Effect{Type: model.EffectBlessFort, Data: 1, Days: 30})
			def = sc.AddNoble(5001, p2.ID, castle.ID, "Defender")
			targetID = castle.ID
		} else {
			def = sc.AddNoble(5001, p2.ID, prov.ID, "Defender")
			targetID = def.ID
		}
		sc.Give(def.ID, combat.ItemSoldier, 20)
		att.Char.BreakPoint = 50
		def.Char.BreakPoint = 50

		combat.RegularCombat(sc.Engine, att.ID, targetID, true, att.ID)
		return sc.World.HasItem(def.ID, combat.ItemSoldier), sc.World.HasItem(att.ID, combat.ItemSoldier)
	}

	openDef, _ := runSiege(false, false)
	fortDef, _ := runSiege(true, false)
	moatDef, _ := runSiege(true, true)

	if fortDef <= openDef {
		t.Fatalf("expected castle defense to preserve more defenders than open plain: fort=%d, open=%d", fortDef, openDef)
	}
	if moatDef < fortDef {
		t.Fatalf("expected moat to provide at least as much protection against archers as fort alone: moat=%d, fort=%d", moatDef, fortDef)
	}
}

func TestCombatBreakPointAndPersonalBreakPoint(t *testing.T) {
	// High break point (80%) causes early rout with fewer battle casualties than 0%.
	runWithBreak := func(bp int) int {
		sc := simtest.New(t, 303, 404, combat.Register)
		prov := sc.AddProvince(10000, model.SubPlain, "Plain")
		p1 := sc.AddPlayer(500, "P1", 10)
		p2 := sc.AddPlayer(501, "P2", 10)

		att := sc.AddNoble(5000, p1.ID, prov.ID, "Crusher")
		def := sc.AddNoble(5001, p2.ID, prov.ID, "Defender")
		sc.Give(att.ID, sim.ItemGold, 500)
		sc.Give(att.ID, combat.ItemKnight, 10)
		sc.Give(def.ID, sim.ItemGold, 500)
		sc.Give(def.ID, combat.ItemSoldier, 10)

		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbreak %d\nend\n", p2.ID, def.ID, bp))
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nattack %s\nend\n", p1.ID, att.ID, def.ID))
		sc.RunTurn()
		lost := 0
		for _, ev := range sc.World.Events {
			if ev.Code == "combat_casualties" && ev.Actor == def.ID {
				if v, ok := ev.Data["lost"].(int); ok {
					lost += v
				}
			}
		}
		return lost
	}

	highBPLost := runWithBreak(80)
	zeroBPLost := runWithBreak(0)
	if highBPLost >= zeroBPLost {
		t.Fatalf("expected 80%% break point to lose fewer soldiers than 0%%: highLost=%d, zeroLost=%d", highBPLost, zeroBPLost)
	}

	// Verify pbreak command sets PersonalBreakPoint.
	sc := simtest.New(t, 1, 2, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	p1 := sc.AddPlayer(500, "HeroPlayer", 10)
	hero := sc.AddNoble(5000, p1.ID, prov.ID, "Hero")
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\npbreak 35\nend\n", p1.ID, hero.ID))
	sc.RunTurn()
	if hero.Char.PersonalBreakPoint != 35 {
		t.Fatalf("PersonalBreakPoint = %d, want 35", hero.Char.PersonalBreakPoint)
	}
}

func TestCombatAlliesJoinOnRound2AndSiegeDamage(t *testing.T) {
	sc := simtest.New(t, 505, 606, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	castle := sc.AddSubloc(20000, model.SubCastle, "Keep", prov.ID)
	castle.Subloc.Defense = 40
	castle.Subloc.HP = 100

	p1 := sc.AddPlayer(500, "Attacker", 10)
	p2 := sc.AddPlayer(501, "Defender", 10)
	p3 := sc.AddPlayer(502, "Ally", 10)

	att := sc.AddNoble(5000, p1.ID, prov.ID, "SiegeLord")
	def := sc.AddNoble(5001, p2.ID, castle.ID, "KeepLord")
	ally := sc.AddNoble(5002, p3.ID, prov.ID, "SwornAlly")

	sc.Give(att.ID, combat.ItemSoldier, 10)
	sc.Give(att.ID, combat.ItemBatteringRam, 2)
	sc.Give(def.ID, combat.ItemSoldier, 10)
	sc.Give(ally.ID, combat.ItemKnight, 5)
	_ = sc.World.SetAttitude(ally.ID, def.ID, model.AttDefend)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nattack %s\nend\n", p1.ID, att.ID, castle.ID))
	sc.RunTurn()

	sawAlly := false
	for _, ev := range sc.World.Events {
		if ev.Code == "combat_ally_join" && ev.Actor == ally.ID {
			sawAlly = true
			break
		}
	}
	if !sawAlly {
		t.Fatalf("expected ally to join defense in round 2")
	}
	if castle.Subloc.Damage <= 0 {
		t.Fatalf("expected battering rams to inflict damage on castle, got %d", castle.Subloc.Damage)
	}
}
