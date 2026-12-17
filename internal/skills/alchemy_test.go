// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

func findBrewedPotion(w *world.World, who id.EntityID, useKey int) id.EntityID {
	ent, ok := w.Get(who)
	if !ok {
		return id.Zero
	}
	for _, entry := range ent.Items {
		ie, ok := w.Get(entry.Item)
		if ok && ie.Item != nil && ie.Item.Magic != nil && ie.Item.Magic.UseKey == useKey {
			return entry.Item
		}
	}
	return id.Zero
}

// Alchemy brewing skills [1501, 1502, 1531, 1590, 1591] consume their reagents
// and produce unlabeled unique potions whose USE handlers apply the right
// effects, including the 500-weight reduction from EffectWeightlessness
// (INTENT: doc/r.texi "Make potion of weightlessness [1590]").
func TestAlchemyPotionsBrewAndUse(t *testing.T) {
	sc := newScenarioSeed(t, 11)
	prov := sc.AddProvince(10000, model.SubPlain, "Plains")
	pl1 := sc.AddPlayer(500, "Alchemists", 10)
	pl2 := sc.AddPlayer(501, "Subjects", 10)

	alch := sc.AddNoble(5000, pl1.ID, prov.ID, "Brewmaster")
	sc.Teach(alch.ID, skills.SkillAlchemy).
		Teach(alch.ID, skills.SkillBrewHeal).
		Teach(alch.ID, skills.SkillBrewDeath).
		Teach(alch.ID, skills.SkillBrewSlave).
		Teach(alch.ID, skills.SkillBrewWeightless).
		Teach(alch.ID, skills.SkillBrewFiery)

	// Missing reagent refused.
	submit(sc, pl1.ID, alch.ID, "use 1501")
	sc.RunTurn()
	if len(events(sc, alch.ID, "use_missing_item")) != 1 {
		t.Fatalf("expected use_missing_item without avinia leaf")
	}

	// Give reagents and brew heal [1501], death [1502], slave [1531] in turn 2.
	sc.Give(alch.ID, 65, 1) // avinia leaf
	sc.Give(alch.ID, 64, 1) // lana bark
	sc.Give(alch.ID, 63, 1) // ratspider venom
	submit(sc, pl1.ID, alch.ID, "use 1501", "use 1502", "use 1531")
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	healPot := findBrewedPotion(sc.World, alch.ID, skills.UseKeyHealPotion)
	deathPot := findBrewedPotion(sc.World, alch.ID, skills.UseKeyDeathPotion)
	slavePot := findBrewedPotion(sc.World, alch.ID, skills.UseKeySlavePotion)
	if healPot == id.Zero || deathPot == id.Zero || slavePot == id.Zero {
		t.Fatalf("missing brewed potions: heal=%s death=%s slave=%s", healPot, deathPot, slavePot)
	}

	// Brew weightlessness [1590] and fiery death [1591] in turn 3.
	sc.Give(alch.ID, 71, 1) // pretus bones
	sc.Give(alch.ID, 66, 1) // spiny root
	submit(sc, pl1.ID, alch.ID, "use 1590", "use 1591")
	sc.RunTurn()
	weightPot := findBrewedPotion(sc.World, alch.ID, skills.UseKeyWeightlessnessPotion)
	fieryPot := findBrewedPotion(sc.World, alch.ID, skills.UseKeyFieryPotion)
	if weightPot == id.Zero || fieryPot == id.Zero {
		t.Fatalf("missing brewed potions: weight=%s fiery=%s", weightPot, fieryPot)
	}

	// Transfer potions to test subjects and drink each.
	wounded := sc.AddNoble(5010, pl2.ID, prov.ID, "Wounded")
	wounded.Char.Health = 40
	wounded.Char.Sick = true
	poisoned := sc.AddNoble(5011, pl2.ID, prov.ID, "Poisoned")
	burned := sc.AddNoble(5012, pl2.ID, prov.ID, "Burned")
	thrall := sc.AddNoble(5013, pl2.ID, prov.ID, "Thrall")
	porter := sc.AddNoble(5014, pl2.ID, prov.ID, "Porter")

	moveUnique := func(from, to, item id.EntityID) {
		sc.World.SubItem(from, item, 1)
		_ = sc.World.AddItem(to, item, 1)
		ie, _ := sc.World.Get(item)
		ie.Item.WhoHas = to
	}
	moveUnique(alch.ID, wounded.ID, healPot)
	moveUnique(alch.ID, poisoned.ID, deathPot)
	moveUnique(alch.ID, burned.ID, fieryPot)
	moveUnique(alch.ID, thrall.ID, slavePot)
	moveUnique(alch.ID, porter.ID, weightPot)

	// Give porter 5 stone (weight 500): overloaded before potion, able to walk after.
	sc.Give(porter.ID, 78, 5)
	if sc.World.CanWalk(porter.ID) {
		t.Fatalf("porter carrying 5 stone should be overloaded before weightlessness potion")
	}

	submitAll(sc, pl2.ID,
		unitOrders(wounded.ID, fmt.Sprintf("use %s", healPot.Code())),
		unitOrders(poisoned.ID, fmt.Sprintf("use %s", deathPot.Code())),
		// Drink fiery potion on day 29 (after the last weekly heal) so health drop persists to turn end.
		unitOrders(burned.ID, "wait day 29", fmt.Sprintf("use %s", fieryPot.Code())),
		unitOrders(thrall.ID, fmt.Sprintf("use %s", slavePot.Code())),
		unitOrders(porter.ID, fmt.Sprintf("use %s", weightPot.Code())),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check after drinking potions: %v", err)
	}

	if wounded.Char.Health != 100 || wounded.Char.Sick {
		t.Fatalf("wounded after heal potion: health=%d sick=%v", wounded.Char.Health, wounded.Char.Sick)
	}
	if poisoned.Char.Health != 50 || !poisoned.Char.Sick {
		t.Fatalf("poisoned after death potion: health=%d sick=%v, want 50 true", poisoned.Char.Health, poisoned.Char.Sick)
	}
	if burned.Char.Health >= 90 || burned.Char.Health < 80 {
		t.Fatalf("burned after fiery potion: health=%d, want 80..89", burned.Char.Health)
	}
	// Contract 250 decays by 100 at month end -> 150.
	if sc.World.Player(thrall.ID) != pl1.ID || thrall.Char.LoyaltyKind != model.LoyContract || thrall.Char.LoyaltyRate != 150 {
		t.Fatalf("thrall after slave potion: lord=%s loy=%v/%d", sc.World.Player(thrall.ID), thrall.Char.LoyaltyKind, thrall.Char.LoyaltyRate)
	}
	// EffectWeightlessness expires after 7 days (so test it mid-turn via a fresh potion).
	sc.Give(alch.ID, 71, 1)
	wPot2, _ := sc.World.CreateUniqueItem(porter.ID, model.SubNone, "Magic potion")
	wPot2.Item.Weight = 1
	wPot2.Item.Magic = &model.ItemMagic{Creator: alch.ID, UseKey: skills.UseKeyWeightlessnessPotion}
	// Test Guard Loyalty blocks slave potion.
	guarded := sc.AddNoble(5015, pl2.ID, prov.ID, "Guarded")
	_ = sc.World.AddEffect(guarded.ID, model.Effect{Type: model.EffectGuardLoyalty, Days: 30, Data: 1})
	sPot2, _ := sc.World.CreateUniqueItem(guarded.ID, model.SubNone, "Strange potion")
	sPot2.Item.Weight = 1
	sPot2.Item.Magic = &model.ItemMagic{Creator: alch.ID, UseKey: skills.UseKeySlavePotion}

	submitAll(sc, pl2.ID,
		unitOrders(porter.ID, "wait day 28", fmt.Sprintf("use %s", wPot2.ID.Code())),
		unitOrders(guarded.ID, fmt.Sprintf("use %s", sPot2.ID.Code())),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	if sc.World.Player(guarded.ID) != pl2.ID {
		t.Fatalf("guarded noble should resist slave potion")
	}
	// Porter still has EffectWeightlessness at day 30 (started day 28, lasts 7 days):
	// 5 stone (500 wt) -> reduced by 500 -> LandWeight 0 <= 100 -> can walk.
	if !sc.World.CanWalk(porter.ID) {
		t.Fatalf("porter with EffectWeightlessness should walk with 5 stone")
	}
	// Adding 2 more stone (700 total wt) -> 700 - 500 = 200 > 100 -> overloaded!
	sc.Give(porter.ID, 78, 2)
	if sc.World.CanWalk(porter.ID) {
		t.Fatalf("porter with EffectWeightlessness should be overloaded with 7 stone (500 reduction, not unlimited)")
	}
}

// Turn lead into gold [1533] respects the requested amount (up to 20)
// (INTENT: olympia/alchem.c:v_lead_to_gold ignores amount; doc/r.texi "Turn
// lead into gold [1533]"), defaults to min(have, 20), and refuses missing inputs.
func TestLeadToGold(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plains")
	pl := sc.AddPlayer(500, "Goldmakers", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Transmuter")
	sc.Teach(n.ID, skills.SkillAlchemy).Teach(n.ID, skills.SkillLeadToGold)

	// Missing farrenstone.
	sc.Give(n.ID, skills.ItemLead, 30)
	submit(sc, pl.ID, n.ID, "use 1533 5")
	sc.RunTurn()
	if len(events(sc, n.ID, "lead_to_gold_error")) != 1 {
		t.Fatalf("expected error without farrenstone")
	}

	// Request exact amount 5 out of 30 lead -> converts 5 -> 50 gold, leaves 25 lead.
	// Then default amount -> capped at 20 -> 200 gold, leaves 5 lead.
	sc.Give(n.ID, skills.ItemFarrenstone, 2)
	submit(sc, pl.ID, n.ID, "use 1533 5", "use 1533")
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	if got := sc.World.HasItem(n.ID, skills.ItemLead); got != 5 {
		t.Fatalf("lead = %d, want 5 (30 - 5 - 20)", got)
	}
	if got := sc.World.HasItem(n.ID, skills.ItemGold); got != 250 {
		t.Fatalf("gold = %d, want 250", got)
	}
	if got := sc.World.HasItem(n.ID, skills.ItemFarrenstone); got != 0 {
		t.Fatalf("farrenstone = %d, want 0", got)
	}
}
