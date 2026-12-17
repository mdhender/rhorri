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

func TestAutoAttackViaHostileAttitude(t *testing.T) {
	sc := simtest.New(t, 111, 222, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Borderland")
	p1 := sc.AddPlayer(500, "Aggressor", 10)
	p2 := sc.AddPlayer(501, "Target", 10)

	att := sc.AddNoble(5000, p1.ID, prov.ID, "Raider")
	def := sc.AddNoble(5001, p2.ID, prov.ID, "Merchant")
	sc.Give(att.ID, sim.ItemGold, 500)
	sc.Give(att.ID, combat.ItemKnight, 10)
	sc.Give(def.ID, sim.ItemGold, 200)
	sc.Give(def.ID, combat.ItemSoldier, 3)

	// No explicit attack order — only a hostile attitude!
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nhostile %s\nend\n", p1.ID, att.ID, def.ID))
	sc.RunTurn()

	sawAuto := false
	for _, ev := range sc.World.Events {
		if ev.Code == "auto_attack" && ev.Actor == att.ID && ev.Target == def.ID {
			sawAuto = true
			break
		}
	}
	if !sawAuto {
		t.Fatalf("expected auto_attack event triggered by hostile attitude")
	}
}

func TestPrisonerCaptureLootingAndExecute(t *testing.T) {
	// Overwhelming force captures defeated noble and loots gold/items.
	// Try a few deterministic seeds or run a naval capture (100% capture chance on ocean).
	sc := simtest.New(t, 333, 444, combat.Register)
	ocean := sc.AddProvince(10000, model.SubOcean, "High Seas")
	shipA := sc.AddShip(20000, model.SubShip, "Corsair", ocean.ID, 10)
	shipB := sc.AddShip(20001, model.SubShip, "Trader", ocean.ID, 5)

	p1 := sc.AddPlayer(500, "Pirate", 10)
	p2 := sc.AddPlayer(501, "Victim", 10)

	att := sc.AddNoble(5000, p1.ID, shipA.ID, "Captain")
	def := sc.AddNoble(5001, p2.ID, shipB.ID, "Merchant")
	sc.Give(att.ID, sim.ItemGold, 500)
	sc.Give(att.ID, combat.ItemPirate, 10)
	sc.Give(def.ID, sim.ItemGold, 300)
	sc.Give(def.ID, sim.ItemWood, 5)
	sc.Give(def.ID, combat.ItemPeasant, 2)
	def.Char.BreakPoint = 80 // routs cleanly while alive

	outcome := combat.RegularCombat(sc.Engine, shipA.ID, shipB.ID, true, att.ID)
	if outcome != combat.OutcomeAttackerWon {
		t.Fatalf("outcome = %v, want OutcomeAttackerWon", outcome)
	}
	if !sc.World.HasPrisoner(att.ID, def.ID) {
		t.Fatalf("expected %s to hold %s prisoner after ocean ship victory", att.ID, def.ID)
	}
	if sc.World.HasItem(att.ID, sim.ItemGold) < 800 {
		t.Fatalf("expected attacker to loot defender gold, got %d", sc.World.HasItem(att.ID, sim.ItemGold))
	}
	if sc.World.HasItem(att.ID, sim.ItemWood) != 5 {
		t.Fatalf("expected attacker to loot defender wood, got %d", sc.World.HasItem(att.ID, sim.ItemWood))
	}

	// Execute the prisoner via order.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexecute %s\nend\n", p1.ID, att.ID, def.ID))
	sc.RunTurn()
	if sc.World.HasPrisoner(att.ID, def.ID) {
		t.Fatalf("expected prisoner to no longer be held after execute")
	}
	if def.Char.Health != 0 {
		t.Fatalf("expected executed prisoner health=0, got %d", def.Char.Health)
	}
}

func TestPillageLootAndGuardDefense(t *testing.T) {
	sc := simtest.New(t, 555, 666, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Richland")
	sc.Give(prov.ID, combat.ItemPeasant, 500)
	sc.Give(prov.ID, sim.ItemGold, 500)

	p1 := sc.AddPlayer(500, "Pillager", 10)
	p2 := sc.AddPlayer(501, "GuardPlayer", 10)

	raider := sc.AddNoble(5000, p1.ID, prov.ID, "Raider")
	guard := sc.AddNoble(5001, p2.ID, prov.ID, "Warden")

	sc.Give(raider.ID, sim.ItemGold, 500)
	sc.Give(raider.ID, combat.ItemKnight, 20)
	sc.Give(guard.ID, sim.ItemGold, 500)
	sc.Give(guard.ID, combat.ItemSoldier, 2)
	guard.Char.Guard = true

	// First try `pillage` without flag -> blocked by guard.
	// Then `pillage 1` -> defeats guard and pillages province for 7 days.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\npillage\npillage 1\nend\n", p1.ID, raider.ID))
	sc.RunTurn()

	sawGuarded := false
	sawPillageDone := false
	for _, ev := range sc.World.Events {
		if ev.Code == "pillage_guarded" {
			sawGuarded = true
		}
		if ev.Code == "pillage_complete" {
			sawPillageDone = true
		}
	}
	if !sawGuarded {
		t.Fatalf("expected pillage_guarded event when province is guarded")
	}
	if !sawPillageDone {
		t.Fatalf("expected pillage_complete event after defeating guard with pillage 1")
	}
	if prov.Subloc == nil || prov.Subloc.Loot <= 0 {
		t.Fatalf("expected province Subloc.Loot > 0 after pillage")
	}
	if sc.World.HasItem(prov.ID, combat.ItemPeasant) >= 500 {
		t.Fatalf("expected province peasants to decrease after pillage")
	}
	if sc.World.HasItem(prov.ID, sim.ItemGold) >= 500 {
		t.Fatalf("expected province gold to decrease after pillage")
	}
}

func TestContestedRaze(t *testing.T) {
	// Regression test for INTENT fix in demoteUnits (olympia/combat.c:3222):
	// defeating an occupied tower's defenders from outside via `raze` drives
	// them out (or captures them) and allows razing the tower to the ground.
	sc := simtest.New(t, 777, 999, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Siegefield")
	tower := sc.AddSubloc(20000, model.SubTower, "Watchtower", prov.ID)
	tower.Subloc.Defense = 10
	tower.Subloc.HP = 100

	p1 := sc.AddPlayer(500, "Razer", 10)
	p2 := sc.AddPlayer(501, "Owner", 10)

	att := sc.AddNoble(5000, p1.ID, prov.ID, "Demolisher")
	def := sc.AddNoble(5001, p2.ID, tower.ID, "Watchman")

	sc.Give(att.ID, sim.ItemGold, 1000)
	sc.Give(att.ID, combat.ItemKnight, 10)
	sc.Give(att.ID, combat.ItemWorker, 20)
	sc.Give(def.ID, sim.ItemGold, 100)
	sc.Give(def.ID, combat.ItemPeasant, 2)
	def.Char.BreakPoint = 80

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nraze %s\nend\n", p1.ID, att.ID, tower.ID))
	sc.RunTurn()

	if _, exists := sc.World.Get(tower.ID); exists {
		t.Fatalf("expected tower %s to be destroyed after winning contested raze", tower.ID)
	}
}
