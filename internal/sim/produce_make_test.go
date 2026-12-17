// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
)

func TestHarvestWoodMonthlyCapAndReset(t *testing.T) {
	sc := NewScenario(t, 30, 40)
	forest := sc.AddProvince(10000, model.SubForest, "Greenwood")
	pl := sc.AddPlayer(500, "Foresters", 10)
	u := sc.AddNoble(5000, pl.ID, forest.ID, "Lumberjack")
	sc.Teach(u.ID, sim.SkillHarvestLumber)
	sc.Give(u.ID, sim.ItemWorker, 10)
	sc.Give(u.ID, sim.ItemGold, 500)

	// Turn 1: cut all available wood (forest cap = 30).
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwood\nend\n", pl.ID, u.ID))
	sc.RunTurn()

	if got := sc.World.HasItem(u.ID, sim.ItemWood); got != 30 {
		t.Fatalf("wood after turn 1 = %d, want 30", got)
	}
	if rem := sc.World.HasItem(forest.ID, sim.ItemWood); rem != 0 {
		t.Fatalf("forest remaining wood = %d, want 0", rem)
	}

	// Turn 2: forest replenishes 30 wood in preMonth; cut 15 more.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwood 15\nend\n", pl.ID, u.ID))
	sc.RunTurn()

	if got := sc.World.HasItem(u.ID, sim.ItemWood); got != 45 {
		t.Fatalf("wood after turn 2 = %d, want 45", got)
	}
	if rem := sc.World.HasItem(forest.ID, sim.ItemWood); rem != 15 {
		t.Fatalf("forest remaining wood = %d, want 15", rem)
	}
}

func TestHarvestPrerequisitesAndTerrainGating(t *testing.T) {
	sc := NewScenario(t, 31, 41)
	plain := sc.AddProvince(10000, model.SubPlain, "Flatland")
	mtn := sc.AddProvince(10001, model.SubMountain, "Crag")
	pl := sc.AddPlayer(500, "Miners", 10)
	u1 := sc.AddNoble(5000, pl.ID, plain.ID, "NoTimber")
	u2 := sc.AddNoble(5001, pl.ID, mtn.ID, "NoWorker")

	sc.Teach(u1.ID, sim.SkillHarvestLumber)
	sc.Give(u1.ID, sim.ItemWorker, 5)
	sc.Give(u1.ID, sim.ItemGold, 200)

	// u2 has Quarry Stone skill but no workers.
	sc.Teach(u2.ID, sim.SkillQuarryStone)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwood\nunit %s\nquarry\nend\n", pl.ID, u1.ID, u2.ID))
	sc.RunTurn()

	if got := sc.World.HasItem(u1.ID, sim.ItemWood); got != 0 {
		t.Fatalf("u1 should not cut wood on plain, got %d", got)
	}
	if got := sc.World.HasItem(u2.ID, sim.ItemStone); got != 0 {
		t.Fatalf("u2 should not quarry without workers, got %d", got)
	}
}

func TestHarvestImproveProductionAndShipFishing(t *testing.T) {
	sc := NewScenario(t, 32, 42)
	mtn := sc.AddProvince(10000, model.SubMountain, "RichCrag")
	ocean := sc.AddProvince(10001, model.SubOcean, "DeepSea")

	// Place a ship on the ocean.
	ship := &model.Entity{
		ID:      id.EntityID(30000),
		Kind:    model.KindShip,
		Subkind: model.SubRoundship,
		Name:    "Fisher",
		Subloc:  &model.Sublocation{HP: 100},
	}
	_ = sc.World.Add(ship)
	_ = sc.World.SetWhere(ship.ID, ocean.ID)

	// Bless mtn with EffectImproveProduction for stone.
	_ = sc.World.AddEffect(mtn.ID, model.Effect{
		Type:    model.EffectImproveProduction,
		Subtype: int(sim.ItemStone),
		Days:    30,
		Data:    1,
	})

	pl := sc.AddPlayer(500, "Guild", 10)
	quarrier := sc.AddNoble(5000, pl.ID, mtn.ID, "Quarrier")
	sc.Teach(quarrier.ID, sim.SkillQuarryStone)
	sc.Give(quarrier.ID, sim.ItemWorker, 4)
	sc.Give(quarrier.ID, sim.ItemGold, 200)

	fisher := sc.AddNoble(5001, pl.ID, ship.ID, "Captain")
	sc.Teach(fisher.ID, sim.SkillFishing)
	sc.Give(fisher.ID, sim.ItemSailor, 4)
	sc.Give(fisher.ID, sim.ItemGold, 200)

	// Quarrier asks for 1 day with 4 workers -> 4 base + 2 bonus (50%) = 6 stone.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nquarry 0 1\nunit %s\nfish 10\nend\n", pl.ID, quarrier.ID, fisher.ID))
	sc.RunTurn()

	if got := sc.World.HasItem(quarrier.ID, sim.ItemStone); got != 6 {
		t.Fatalf("quarrier stone with EffectImproveProduction = %d, want 6", got)
	}
	if got := sc.World.HasItem(fisher.ID, sim.ItemFish); got < 10 {
		t.Fatalf("fisher fish = %d, want >= 10", got)
	}
}

func TestCraftingWeaponsWagonsAndImproveMake(t *testing.T) {
	sc := NewScenario(t, 33, 43)
	prov := sc.AddProvince(10000, model.SubPlain, "Forgeplain")
	pl := sc.AddPlayer(500, "Smiths", 10)
	smith := sc.AddNoble(5000, pl.ID, prov.ID, "Smith")
	wright := sc.AddNoble(5001, pl.ID, prov.ID, "Wainwright")

	sc.Teach(smith.ID, sim.SkillWeaponsmith)
	sc.Give(smith.ID, sim.ItemYew, 4)
	sc.Give(smith.ID, sim.ItemIron, 4)
	// EffectImproveMake doubles daily crafting output (2 items/day).
	_ = sc.World.AddEffect(smith.ID, model.Effect{
		Type: model.EffectImproveMake,
		Days: 30,
		Data: 1,
	})

	sc.Teach(wright.ID, sim.SkillBuildWagons)
	sc.Give(wright.ID, sim.ItemRidingHorse, 2)
	sc.Give(wright.ID, sim.ItemWood, 5)

	// Smith crafts 4 longbows (2 days with ImproveMake) and 4 plate armor (2 days).
	// Wainwright crafts 1 wagon (7 days).
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nmake %d 4\nmake %d 4\nunit %s\nmake %d 1\nend\n",
		pl.ID, smith.ID, sim.ItemLongbow, sim.ItemPlateArmor, wright.ID, sim.ItemWagon))
	sc.RunTurn()

	if got := sc.World.HasItem(smith.ID, sim.ItemLongbow); got != 4 {
		t.Fatalf("longbows = %d, want 4", got)
	}
	if got := sc.World.HasItem(smith.ID, sim.ItemPlateArmor); got != 4 {
		t.Fatalf("plate armor = %d, want 4", got)
	}
	if got := sc.World.HasItem(smith.ID, sim.ItemYew); got != 0 {
		t.Fatalf("remaining yew = %d, want 0", got)
	}
	if got := sc.World.HasItem(smith.ID, sim.ItemIron); got != 0 {
		t.Fatalf("remaining iron = %d, want 0", got)
	}
	if got := sc.World.HasItem(wright.ID, sim.ItemWagon); got != 1 {
		t.Fatalf("wagons = %d, want 1", got)
	}
	if got := sc.World.HasItem(wright.ID, sim.ItemWood); got != 0 {
		t.Fatalf("remaining wood = %d, want 0", got)
	}
	if got := sc.World.HasItem(wright.ID, sim.ItemRidingHorse); got != 0 {
		t.Fatalf("remaining riding horses = %d, want 0", got)
	}
}

// INTENT: doc/r.texi "Improve Quarrying [2530]" improves stone by 100%;
// olympia/produce.c gives every improve-production blessing 50%. A blessing
// with ImproveProductionDouble doubles the day's stone.
func TestImproveProductionDouble(t *testing.T) {
	sc := NewScenario(t, 34, 44)
	mtn := sc.AddProvince(10000, model.SubMountain, "Quarryhill")
	_ = sc.World.AddEffect(mtn.ID, model.Effect{Type: model.EffectImproveProduction, Subtype: int(sim.ItemStone),
		Days: 30, Data: sim.ImproveProductionDouble})
	pl := sc.AddPlayer(500, "Guild", 10)
	q := sc.AddNoble(5000, pl.ID, mtn.ID, "Quarrier")
	sc.Teach(q.ID, sim.SkillQuarryStone).Give(q.ID, sim.ItemWorker, 4).Give(q.ID, sim.ItemGold, 200)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nquarry 0 1\nend\n", pl.ID, q.ID))
	sc.RunTurn()
	if got := sc.World.HasItem(q.ID, sim.ItemStone); got != 8 {
		t.Fatalf("stone with doubled production = %d, want 8", got)
	}
}
