// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"testing"

	"rhorri/internal/model"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

// Find Food in Wilderness [1903] yields 10+exp in plains/forest, half in
// mountains, quarter in deserts (INTENT: doc/r.texi "Find Food in Wilderness
// [1903]" vs olympia/ranger.c:d_find_food), reduces monthly maintenance once,
// and refuses settled provinces (>=100 peasants).
func TestFindFoodAndMaintenance(t *testing.T) {
	sc := newScenario(t)
	plains := sc.AddProvince(10000, model.SubPlain, "Wild Plains")
	mountain := sc.AddProvince(10001, model.SubMountain, "Wild Peak")
	desert := sc.AddProvince(10002, model.SubDesert, "Wild Dunes")
	settled := sc.AddProvince(10003, model.SubPlain, "Settled")
	sc.Give(settled.ID, skills.ItemPeasant, 100)

	pl := sc.AddPlayer(500, "Rangers", 10)
	rPlain := sc.AddNoble(5000, pl.ID, plains.ID, "PlainRanger")
	rMtn := sc.AddNoble(5001, pl.ID, mountain.ID, "MtnRanger")
	rDes := sc.AddNoble(5002, pl.ID, desert.ID, "DesRanger")
	rSet := sc.AddNoble(5003, pl.ID, settled.ID, "TownRanger")

	for _, r := range []*model.Entity{rPlain, rMtn, rDes, rSet} {
		sc.Teach(r.ID, skills.SkillRanger).Teach(r.ID, skills.SkillFindFood)
		sc.World.GetSkillEntry(r.ID, skills.SkillFindFood).Experience = 6
	}
	// Give rPlain 20 soldiers (maintenance 2 gold each = 40 gold) and 40 gold.
	// With 16 food found (10 + 6), maintenance is reduced by 16 -> 24 gold paid, 16 gold left.
	sc.Give(rPlain.ID, skills.ItemSoldier, 20)
	sc.Give(rPlain.ID, skills.ItemGold, 40)

	submitAll(sc, pl.ID,
		unitOrders(rPlain.ID, "use 1903"),
		unitOrders(rMtn.ID, "use 1903"),
		unitOrders(rDes.ID, "use 1903"),
		unitOrders(rSet.ID, "use 1903"),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}

	// Settled province refused.
	if len(events(sc, rSet.ID, "find_food_not_wilderness")) != 1 {
		t.Fatalf("expected find_food_not_wilderness in settled province")
	}

	// Verify amounts found in events: plains=16, mountain=8, desert=4.
	checkFound := func(who *model.Entity, want int) {
		t.Helper()
		evs := events(sc, who.ID, "find_food")
		if len(evs) != 1 {
			t.Fatalf("%s: expected 1 find_food event, got %d", who.Name, len(evs))
		}
		if got, _ := evs[0].Data["found"].(int); got != want {
			t.Fatalf("%s: found = %d, want %d", who.Name, got, want)
		}
	}
	checkFound(rPlain, 16)
	checkFound(rMtn, 8)
	checkFound(rDes, 4)

	// Maintenance consumed EffectFoodFound (16 gold discount: 40 - 24 = 16 left).
	if got := sc.World.HasItem(rPlain.ID, skills.ItemGold); got != 16 {
		t.Fatalf("rPlain gold after maintenance = %d, want 16", got)
	}
	if sc.World.GetEffect(rPlain.ID, model.EffectFoodFound, 0) != 0 {
		t.Fatalf("EffectFoodFound should be deleted after monthly maintenance")
	}
}

// Forced March [3484] halves land travel time for a solo hero (walking costs
// 1 health/day; riding has 20%/day mount-death chance) and is consumed without
// speedup when not alone.
func TestForcedMarch(t *testing.T) {
	// 1. Solo walking forced march: 8-day plains becomes 4 days, costs 4 health.
	sc := newScenarioSeed(t, 1)
	p1 := sc.AddProvince(10000, model.SubPlain, "Start")
	p2 := sc.AddProvince(10001, model.SubPlain, "East")
	sc.LinkProvinces(p1.ID, p2.ID, model.DirEast)

	pl := sc.AddPlayer(500, "Heroes", 10)
	hero := sc.AddNoble(5000, pl.ID, p1.ID, "Runner")
	sc.Teach(hero.ID, skills.SkillHeroism).Teach(hero.ID, skills.SkillForcedMarch)

	// Refusal without 10 gold.
	submit(sc, pl.ID, hero.ID, "use 3484")
	sc.RunTurn()
	if len(events(sc, hero.ID, "forced_march_no_gold")) != 1 {
		t.Fatalf("expected forced_march_no_gold")
	}

	sc.Give(hero.ID, skills.ItemGold, 20)
	// Wait until day 25 so the 1+4 day forced march completes on day 30 (after weekly heal).
	submit(sc, pl.ID, hero.ID, "wait day 25", "use 3484", "move east")
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	if sc.World.Subloc(hero.ID) != p2.ID {
		t.Fatalf("hero did not arrive in p2")
	}
	if hero.Char.Health != 96 {
		t.Fatalf("hero health = %d, want 96 (100 - 4 days)", hero.Char.Health)
	}
	if sc.World.GetEffect(hero.ID, model.EffectForcedMarch, 0) != 0 {
		t.Fatalf("EffectForcedMarch should be cleared after move")
	}
	departs := events(sc, hero.ID, "move_depart")
	if len(departs) != 1 || departs[0].Data["days"] != 4 || departs[0].Data["mode"] != "forced_march" {
		t.Fatalf("unexpected move_depart: %+v", departs)
	}

	// 2. Non-solo hero (carrying a soldier) gets normal 7-day plains walk and loses the effect.
	_ = sc.World.SetWhere(hero.ID, p1.ID)
	hero.Char.Health = 100
	sc.Give(hero.ID, skills.ItemSoldier, 1)
	submit(sc, pl.ID, hero.ID, "use 3484", "move east")
	sc.RunTurn()
	departs = events(sc, hero.ID, "move_depart")
	if len(departs) != 1 || departs[0].Data["days"] != 7 || departs[0].Data["mode"] != "walk" {
		t.Fatalf("non-solo hero should walk in 7 days, got %+v", departs)
	}
	if hero.Char.Health != 100 {
		t.Fatalf("non-solo hero should take no forced march damage, got health %d", hero.Char.Health)
	}
	if sc.World.GetEffect(hero.ID, model.EffectForcedMarch, 0) != 0 {
		t.Fatalf("EffectForcedMarch should be consumed even when non-solo")
	}

	// 3. Forced ride (solo with riding horse): 8-day plains -> 4 riding -> 2 forced ride,
	// with 40% mount death chance across fixed seeds.
	var sawLived, sawDied bool
	for seed := uint64(1); seed <= 30 && !(sawLived && sawDied); seed++ {
		sc2 := newScenarioSeed(t, seed)
		a := sc2.AddProvince(10000, model.SubPlain, "A")
		b := sc2.AddProvince(10001, model.SubPlain, "B")
		sc2.LinkProvinces(a.ID, b.ID, model.DirEast)
		pl2 := sc2.AddPlayer(500, "Riders", 10)
		rider := sc2.AddNoble(5000, pl2.ID, a.ID, "Rider")
		sc2.Teach(rider.ID, skills.SkillHeroism).Teach(rider.ID, skills.SkillForcedMarch)
		sc2.Give(rider.ID, skills.ItemGold, 10)
		sc2.Give(rider.ID, skills.ItemRidingHorse, 1)

		submit(sc2, pl2.ID, rider.ID, "use 3484", "move east")
		sc2.RunTurn()
		if err := world.Check(sc2.World); err != nil {
			t.Fatalf("seed %d world.Check: %v", seed, err)
		}
		deps := events(sc2, rider.ID, "move_depart")
		if len(deps) != 1 || deps[0].Data["days"] != 2 || deps[0].Data["mode"] != "forced_ride" {
			t.Fatalf("seed %d expected 2-day forced_ride, got %+v", seed, deps)
		}
		if sc2.World.HasItem(rider.ID, skills.ItemRidingHorse) == 0 {
			sawDied = true
		} else {
			sawLived = true
		}
	}
	if !sawLived || !sawDied {
		t.Fatalf("expected both forced ride mount survival and death: lived=%v died=%v", sawLived, sawDied)
	}
}

// Combat and Heroism training skills: Fight to the death [1102], Personal Fight
// to the Death [3403], Swordplay [3401], Defense [3402], Archery [1902],
// Combat Tactics [1131], and Defense Tactics [1132].
//
// INTENT: olympia/use.c:151 lets USE 1105 raise attack like Swordplay; in TAG
// 1105 is Train Swordsmen, which doc/r.texi "Train Swordsmen [1105]" says only
// enables TRAIN, so USE refuses it (playbymail/olympia-tag#41).
func TestCombatAndHeroTrainingSkills(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Training Ground")
	pl := sc.AddPlayer(500, "Warriors", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Champion")
	sc.Teach(n.ID, skills.SkillCombat).
		Teach(n.ID, skills.SkillFightToDeath).
		Teach(n.ID, skills.SkillTrainSwordsmen).
		Teach(n.ID, skills.SkillAttackTactics).
		Teach(n.ID, skills.SkillDefenseTactics).
		Teach(n.ID, skills.SkillRanger).
		Teach(n.ID, skills.SkillArchery).
		Teach(n.ID, skills.SkillHeroism).
		Teach(n.ID, skills.SkillSwordplay2).
		Teach(n.ID, skills.SkillDefense2).
		Teach(n.ID, skills.SkillPersonalFTTD)

	n.Char.Attack = 80
	n.Char.Defense = 80
	n.Char.Missile = 50

	// 0-day break settings + 3-day Heroism Swordplay/Defense + 7-day Archery + 7-day Attack/Defense Tactics.
	submit(sc, pl.ID, n.ID,
		"use 1102 25",
		"use 3403 40",
		"use 3401",
		"use 3402",
		"use 1902",
		"use 1131",
		"use 1132",
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	if n.Char.BreakPoint != 25 {
		t.Fatalf("BreakPoint = %d, want 25", n.Char.BreakPoint)
	}
	if n.Char.PersonalBreakPoint != 40 {
		t.Fatalf("PersonalBreakPoint = %d, want 40", n.Char.PersonalBreakPoint)
	}
	if n.Char.Attack != 81 {
		t.Fatalf("Attack = %d, want 81", n.Char.Attack)
	}
	if n.Char.Defense != 81 {
		t.Fatalf("Defense = %d, want 81", n.Char.Defense)
	}
	if n.Char.Missile != 51 {
		t.Fatalf("Missile = %d, want 51", n.Char.Missile)
	}
	if got := sc.World.GetSkillEntry(n.ID, skills.SkillAttackTactics).Experience; got != 1 {
		t.Fatalf("attack tactics exp = %d, want 1 (no double increment)", got)
	}
	if got := sc.World.GetSkillEntry(n.ID, skills.SkillDefenseTactics).Experience; got != 1 {
		t.Fatalf("defense tactics exp = %d, want 1 (no double increment)", got)
	}

	// Tactics refuse further practice once multiplier reaches 2.0 (50 experience).
	sc.World.GetSkillEntry(n.ID, skills.SkillAttackTactics).Experience = 50
	sc.World.GetSkillEntry(n.ID, skills.SkillDefenseTactics).Experience = 50
	// Train Swordsmen [1105] has no use; Swordplay [3401] still trains attack.
	// Also test clamping of break points.
	submit(sc, pl.ID, n.ID, "use 1131", "use 1132", "use 1105", "use 3401", "use 1102 150", "use 3403 -5")
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	if len(events(sc, n.ID, "tactics_maxed")) != 2 {
		t.Fatalf("expected 2 tactics_maxed refusals, got %d", len(events(sc, n.ID, "tactics_maxed")))
	}
	if len(events(sc, n.ID, "use_none")) != 1 {
		t.Fatalf("USE 1105 (Train Swordsmen) was not refused")
	}
	if n.Char.Attack != 82 {
		t.Fatalf("Attack after USE 1105 and USE 3401 = %d, want 82 (only Swordplay [3401] trains)", n.Char.Attack)
	}
	if n.Char.BreakPoint != 100 || n.Char.PersonalBreakPoint != 0 {
		t.Fatalf("clamped breaks = %d/%d, want 100/0", n.Char.BreakPoint, n.Char.PersonalBreakPoint)
	}
}
