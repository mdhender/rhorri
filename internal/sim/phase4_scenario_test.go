// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"rhorri/internal/model"
	"rhorri/internal/report"
	"rhorri/internal/sim"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

func buildPhase4Scenario(t *testing.T) (*Scenario, *model.Entity, *model.Entity, *model.Entity, *model.Entity) {
	t.Helper()
	sc := NewScenario(t, 2026, 4004)
	forest := sc.AddProvince(10000, model.SubForest, "Timberland")
	mtn := sc.AddProvince(10001, model.SubMountain, "Ironcrag")
	ocean := sc.AddProvince(10002, model.SubOcean, "EastSea")
	sc.LinkProvinces(forest.ID, mtn.ID, model.DirNorth)
	sc.LinkProvinces(forest.ID, ocean.ID, model.DirEast)

	city := sc.AddSubloc(20000, model.SubCity, "Portside", forest.ID)
	city.Subloc.TaxMarket = 10
	city.Trades = []model.Trade{
		{Kind: model.TradeConsume, Item: sim.ItemWood, Qty: 20, Cost: 15},
		{Kind: model.TradeBuy, Item: sim.ItemWood, Qty: 20, Cost: 15, OldQty: 20},
		{Kind: model.TradeProduce, Item: sim.ItemIron, Qty: 10, Cost: 30},
		{Kind: model.TradeSell, Item: sim.ItemIron, Qty: 10, Cost: 30, OldQty: 10},
	}
	mine := sc.AddSubloc(20001, model.SubMine, "CragMine", mtn.ID)
	mine.Loc = &model.Location{}

	pl := sc.AddPlayer(500, "House Aurelia", 10)
	trader := sc.AddNoble(5000, pl.ID, city.ID, "Merchant")
	miner := sc.AddNoble(5001, pl.ID, mine.ID, "Delver")
	wright := sc.AddNoble(5002, pl.ID, forest.ID, "Shipwright")

	// Equip nobles with skills and starting inventories.
	sc.Teach(trader.ID, sim.SkillWeaponsmith)
	sc.Give(trader.ID, sim.ItemWood, 10)
	sc.Give(trader.ID, sim.ItemGold, 500)

	sc.Teach(miner.ID, sim.SkillBuildShaft)
	sc.Teach(miner.ID, sim.SkillMineIron)
	sc.Give(miner.ID, sim.ItemWorker, 20)
	sc.Give(miner.ID, sim.ItemWood, 40)
	sc.Give(miner.ID, sim.ItemGold, 500)

	sc.Teach(wright.ID, sim.SkillHarvestLumber)
	sc.Teach(wright.ID, sim.SkillConstruction)
	sc.Teach(wright.ID, sim.SkillShipcraft)
	sc.Teach(wright.ID, sim.SkillBuildHull)
	sc.Give(wright.ID, sim.ItemWorker, 10)
	sc.Give(wright.ID, sim.ItemSailor, 5)
	sc.Give(wright.ID, sim.ItemWood, 15)
	sc.Give(wright.ID, sim.ItemGold, 800)

	return sc, pl, trader, miner, wright
}

func TestPhase4EndToEndAndSaveReloadDeterminism(t *testing.T) {
	turn1Orders := func(pl, trader, miner, wright *model.Entity) string {
		return fmt.Sprintf(`begin %s
unit %s
sell %d 10 15
buy %d 5 30
unit %s
dig
mine iron 7
unit %s
wood 10
build ship Seastar 1
add-sails
end
`, pl.ID, trader.ID, sim.ItemWood, sim.ItemIron, miner.ID, wright.ID)
	}
	turn2Orders := func(pl, trader, miner, wright *model.Entity) string {
		return fmt.Sprintf(`begin %s
unit %s
make %d 3
unit %s
shore wood
unit %s
sail east
end
`, pl.ID, trader.ID, sim.ItemLongsword, miner.ID, wright.ID)
	}

	// Run A: 2 turns continuously in memory.
	scA, plA, traderA, minerA, wrightA := buildPhase4Scenario(t)
	scA.SubmitOrders(turn1Orders(plA, traderA, minerA, wrightA))
	scA.RunTurn()
	scA.SubmitOrders(turn2Orders(plA, traderA, minerA, wrightA))
	scA.RunTurn()

	dirA := filepath.Join(t.TempDir(), "mem")
	if err := store.Save(dirA, scA.World); err != nil {
		t.Fatalf("save A: %v", err)
	}
	repA, err := report.RenderPlayerReport(scA.World, plA.ID, 2)
	if err != nil {
		t.Fatalf("report A: %v", err)
	}

	// Verify key Phase 4 outcomes on Run A.
	if got := scA.World.HasItem(traderA.ID, sim.ItemLongsword); got != 3 {
		t.Fatalf("trader longswords = %d, want 3", got)
	}
	shipID := scA.World.Subloc(wrightA.ID)
	if ship, ok := scA.World.Get(shipID); !ok || ship.Subkind != model.SubShip {
		t.Fatalf("expected shipwright aboard completed custom ship, got %v", ship)
	}
	if loc := scA.World.Subloc(shipID); loc != 10002 {
		t.Fatalf("custom ship loc = %s, want 10002 (EastSea)\nReport:\n%s", loc, repA)
	}

	// Run B: Turn 1 -> Save -> Reload -> Turn 2.
	scB, plB, traderB, minerB, wrightB := buildPhase4Scenario(t)
	scB.SubmitOrders(turn1Orders(plB, traderB, minerB, wrightB))
	scB.RunTurn()

	midDir := filepath.Join(t.TempDir(), "mid")
	if err := store.Save(midDir, scB.World); err != nil {
		t.Fatalf("save mid: %v", err)
	}
	reloaded, err := store.Load(midDir)
	if err != nil {
		t.Fatalf("load mid: %v", err)
	}
	engB, err := sim.New(reloaded, nil)
	if err != nil {
		t.Fatalf("sim.New reloaded: %v", err)
	}
	scB2 := &Scenario{t: t, World: reloaded, Engine: engB}
	scB2.SubmitOrders(turn2Orders(plB, traderB, minerB, wrightB))
	scB2.RunTurn()

	if diags := world.Check(reloaded); len(diags) > 0 {
		t.Fatalf("world.Check failed after reload turn 2: %v", diags)
	}

	dirB := filepath.Join(t.TempDir(), "reloaded")
	if err := store.Save(dirB, reloaded); err != nil {
		t.Fatalf("save B: %v", err)
	}
	repB, err := report.RenderPlayerReport(reloaded, plB.ID, 2)
	if err != nil {
		t.Fatalf("report B: %v", err)
	}

	if repA != repB {
		t.Fatalf("Turn 2 reports diverged between in-memory and save/reload!\n--- A ---\n%s\n--- B ---\n%s", repA, repB)
	}

	// Verify store directories are byte-identical.
	entriesA, err := os.ReadDir(dirA)
	if err != nil {
		t.Fatal(err)
	}
	entriesB, err := os.ReadDir(dirB)
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesA) != len(entriesB) {
		t.Fatalf("store file count mismatch: %d vs %d", len(entriesA), len(entriesB))
	}
	for i := range entriesA {
		name := entriesA[i].Name()
		if name != entriesB[i].Name() {
			t.Fatalf("store filename mismatch: %s vs %s", name, entriesB[i].Name())
		}
		bA, err := os.ReadFile(filepath.Join(dirA, name))
		if err != nil {
			t.Fatal(err)
		}
		bB, err := os.ReadFile(filepath.Join(dirB, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bA, bB) {
			t.Fatalf("store file %s diverged between in-memory and save/reload", name)
		}
	}
}
