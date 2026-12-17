// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat_test

import (
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

func addCombatItems(sc *simtest.Scenario) {
	items := []*model.Entity{
		{ID: combat.ItemPeasant, Kind: model.KindItem, Name: "peasant", Item: &model.Item{Weight: 100, LandCap: 100, Attack: 1, Defense: 1, IsManItem: true, Maintenance: 1}},
		{ID: combat.ItemSoldier, Kind: model.KindItem, Name: "soldier", Item: &model.Item{Weight: 100, LandCap: 100, Attack: 5, Defense: 5, IsManItem: true, Maintenance: 2}},
		{ID: combat.ItemArcher, Kind: model.KindItem, Name: "archer", Item: &model.Item{Weight: 100, LandCap: 100, Attack: 5, Defense: 5, Missile: 50, IsManItem: true, Maintenance: 3}},
		{ID: combat.ItemWarmount, Kind: model.KindItem, Name: "warmount", Item: &model.Item{Weight: 300, LandCap: 400, RideCap: 200, Animal: true}},
	}
	for _, it := range items {
		_ = sc.World.Add(it)
	}
}

// Extra Melee Attacks [3485] and Extra Missile Attacks [3486] give a solo hero
// 1 + experience/8 attacks per phase (INTENT: doc/r.texi "Extra Melee Attacks
// [3485]" gives 2 attacks at 8 weeks and 4 at 27 weeks, vs olympia/combat.c
// max(1, experience/8)).
func TestHeroExtraAttacksInCombat(t *testing.T) {
	runDuel := func(seed uint64, exp int, withSoldier bool) int {
		sc := simtest.New(t, seed, seed+1, combat.Register)
		addCombatItems(sc)

		prov := sc.AddProvince(10000, model.SubPlain, "Arena")
		pl1 := sc.AddPlayer(500, "HeroPl", 10)
		pl2 := sc.AddPlayer(501, "FoePl", 10)

		hero := sc.AddNoble(5000, pl1.ID, prov.ID, "Hero")
		hero.Char.Attack = 500
		hero.Char.Defense = 500
		hero.Char.BreakPoint = 0
		if exp > 0 {
			sc.Teach(hero.ID, 3400).Teach(hero.ID, combat.SkillExtraAttacks)
			sc.World.GetSkillEntry(hero.ID, combat.SkillExtraAttacks).Experience = exp
		}
		if withSoldier {
			sc.Give(hero.ID, combat.ItemSoldier, 1)
		}

		foe := sc.AddNoble(5010, pl2.ID, prov.ID, "Foe")
		foe.Char.Attack = 1
		foe.Char.Defense = 1
		foe.Char.BreakPoint = 0
		sc.Give(foe.ID, combat.ItemSoldier, 10)

		combat.RegularCombat(sc.Engine, hero.ID, foe.ID, false, hero.ID)
		if err := world.Check(sc.World); err != nil {
			t.Fatalf("world.Check: %v", err)
		}
		// Count melee hits scored by attacker in round 1.
		for _, ev := range sc.World.Events {
			if ev.Code == "combat_round" && ev.Data["round"] == 1 {
				return ev.Data["melee_a"].(int)
			}
		}
		return 0
	}

	// At 27 weeks exp, solo hero makes 1 + 27/8 = 4 melee attacks (against 1-def soldiers -> 4 hits).
	if hits := runDuel(42, 27, false); hits != 4 {
		t.Fatalf("solo hero (exp 27) round-1 melee hits = %d, want 4", hits)
	}
	// At 8 weeks exp, solo hero makes 1 + 8/8 = 2 melee attacks.
	if hits := runDuel(42, 8, false); hits != 2 {
		t.Fatalf("solo hero (exp 8) round-1 melee hits = %d, want 2", hits)
	}
	// With a soldier in inventory, hero does NOT get extra attacks (max 2 hits: 1 hero + 1 soldier).
	if hits := runDuel(42, 27, true); hits > 2 {
		t.Fatalf("non-solo hero (exp 27) round-1 melee hits = %d, want <= 2", hits)
	}
}

// Uncanny Accuracy [3489] targets back-row non-noble missile troops using the
// hero's missile attack rating (INTENT: doc/r.texi "Uncanny Accuracy [3489]" vs
// olympia/combat.c overwriting type to UNCANNY).
func TestHeroUncannyAccuracyInCombat(t *testing.T) {
	sc := simtest.New(t, 7, 8, combat.Register)
	addCombatItems(sc)

	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	pl1 := sc.AddPlayer(500, "SniperPl", 10)
	pl2 := sc.AddPlayer(501, "EnemyPl", 10)

	// Attacker stack: front-row tank + back-row Uncanny Accuracy hero with high missile and 1 melee.
	tank := sc.AddNoble(5000, pl1.ID, prov.ID, "Tank")
	tank.Char.Attack = 1
	tank.Char.Defense = 500
	tank.Char.BreakPoint = 0
	sc.Give(tank.ID, combat.ItemSoldier, 5)

	sniper := sc.AddNoble(5001, pl1.ID, prov.ID, "Sniper")
	sniper.Char.Attack = 1
	sniper.Char.Defense = 500
	sniper.Char.Missile = 500
	sniper.Char.Behind = 1
	sc.Teach(sniper.ID, 3400).Teach(sniper.ID, combat.SkillUncannyAccuracy)
	_ = sc.World.JoinStack(sniper.ID, tank.ID)

	// Defender stack: front-row noble with soldiers + back-row noble with archers.
	defFront := sc.AddNoble(5010, pl2.ID, prov.ID, "DefFront")
	defFront.Char.Attack = 1
	defFront.Char.Defense = 500
	defFront.Char.BreakPoint = 0
	sc.Give(defFront.ID, combat.ItemSoldier, 5)

	defBack := sc.AddNoble(5011, pl2.ID, prov.ID, "DefBack")
	defBack.Char.Attack = 1
	defBack.Char.Defense = 500
	defBack.Char.Behind = 1
	sc.Give(defBack.ID, combat.ItemArcher, 3)
	_ = sc.World.JoinStack(defBack.ID, defFront.ID)

	combat.RegularCombat(sc.Engine, tank.ID, defFront.ID, false, tank.ID)
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}

	uncannyEvents := 0
	for _, ev := range sc.World.Events {
		if ev.Code == "combat_uncanny_accuracy" {
			uncannyEvents++
		}
	}
	if uncannyEvents == 0 {
		t.Fatalf("expected combat_uncanny_accuracy event when firing at back-row archers")
	}
	if sc.World.HasItem(defBack.ID, combat.ItemArcher) >= 3 {
		t.Fatalf("expected back-row archers to suffer casualties from Uncanny Accuracy")
	}
}

// Blinding Speed [3490] grants a solo front-row hero on a warmount a melee
// attack during the special attacks phase starting in round 1.
func TestHeroBlindingSpeedInCombat(t *testing.T) {
	run := func(giveWarmount bool) int {
		sc := simtest.New(t, 13, 14, combat.Register)
		addCombatItems(sc)

		prov := sc.AddProvince(10000, model.SubPlain, "Plains")
		pl1 := sc.AddPlayer(500, "FastPl", 10)
		pl2 := sc.AddPlayer(501, "SlowPl", 10)

		hero := sc.AddNoble(5000, pl1.ID, prov.ID, "Blinder")
		hero.Char.Attack = 500
		hero.Char.Defense = 500
		hero.Char.BreakPoint = 0
		sc.Teach(hero.ID, 3400).Teach(hero.ID, combat.SkillBlindingSpeed)
		if giveWarmount {
			sc.Give(hero.ID, combat.ItemWarmount, 1)
		}

		foe := sc.AddNoble(5010, pl2.ID, prov.ID, "Target")
		foe.Char.Attack = 1
		foe.Char.Defense = 1
		foe.Char.BreakPoint = 0
		sc.Give(foe.ID, combat.ItemSoldier, 3)

		combat.RegularCombat(sc.Engine, hero.ID, foe.ID, false, hero.ID)
		if err := world.Check(sc.World); err != nil {
			t.Fatalf("world.Check: %v", err)
		}
		count := 0
		for _, ev := range sc.World.Events {
			if ev.Code == "combat_blinding_speed" {
				count++
			}
		}
		return count
	}

	if got := run(true); got == 0 {
		t.Fatalf("expected Blinding Speed special attacks with warmount")
	}
	if got := run(false); got != 0 {
		t.Fatalf("Blinding Speed should not trigger without warmount, got %d", got)
	}
}

// Back-row alchemist with Make Potion of Fiery Death [1591] throws one potion
// per round starting in round 2 and consumes each potion (INTENT: doc/r.texi
// "Make potion of fiery death [1591]" vs olympia/combat.c:do_fiery_attack).
func TestAlchemistFieryPotionInCombat(t *testing.T) {
	sc := simtest.New(t, 9, 10, combat.Register)
	addCombatItems(sc)

	prov := sc.AddProvince(10000, model.SubPlain, "Battlefield")
	pl1 := sc.AddPlayer(500, "AlchPl", 10)
	pl2 := sc.AddPlayer(501, "FoePl", 10)

	guard := sc.AddNoble(5000, pl1.ID, prov.ID, "Guard")
	guard.Char.Attack = 1
	guard.Char.Defense = 500
	guard.Char.BreakPoint = 0
	sc.Give(guard.ID, combat.ItemSoldier, 5)

	alch := sc.AddNoble(5001, pl1.ID, prov.ID, "Alchemist")
	alch.Char.Behind = 1
	alch.Char.Attack = 1
	alch.Char.Defense = 500
	sc.Teach(alch.ID, 1500).Teach(alch.ID, combat.SkillBrewFiery)
	_ = sc.World.JoinStack(alch.ID, guard.ID)

	pot, err := sc.World.CreateUniqueItem(alch.ID, model.SubNone, "Strange potion")
	if err != nil {
		t.Fatalf("create fiery potion: %v", err)
	}
	pot.Item.Weight = 1
	pot.Item.Magic = &model.ItemMagic{Creator: alch.ID, UseKey: 17}

	foe := sc.AddNoble(5010, pl2.ID, prov.ID, "Enemy")
	foe.Char.Attack = 1
	foe.Char.Defense = 1
	foe.Char.BreakPoint = 0
	sc.Give(foe.ID, combat.ItemPeasant, 10)

	combat.RegularCombat(sc.Engine, guard.ID, foe.ID, false, guard.ID)
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}

	fieryEvents := 0
	for _, ev := range sc.World.Events {
		if ev.Code == "combat_fiery_potion" {
			fieryEvents++
		}
	}
	if fieryEvents != 1 {
		t.Fatalf("expected 1 fiery potion throw (consumed after 1 round), got %d", fieryEvents)
	}
	if sc.World.HasItem(alch.ID, pot.ID) != 0 {
		t.Fatalf("fiery potion should be consumed after throwing")
	}
}
