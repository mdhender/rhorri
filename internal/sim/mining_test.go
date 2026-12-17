// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

func TestMiningDigMultiLevelShaftAndExtractUntilDepleted(t *testing.T) {
	// INTENT: olympia/mining.c:141-153 & 211 had an off-by-one leaving level 1
	// shafts empty; rhorri indexes level 1 against mineQtyBounds[0] (iron).
	sc := NewScenario(t, 50, 60)
	mtn := sc.AddProvince(10000, model.SubMountain, "Ironpeak")
	mine := sc.AddSubloc(20000, model.SubMine, "Deep Mine", mtn.ID)
	mine.Loc = &model.Location{}

	pl := sc.AddPlayer(500, "Dwarves", 10)
	miner := sc.AddNoble(5000, pl.ID, mine.ID, "Thorin")
	sc.Teach(miner.ID, sim.SkillBuildShaft)
	sc.Teach(miner.ID, sim.SkillMineIron)
	sc.Give(miner.ID, sim.ItemWorker, 20)
	sc.Give(miner.ID, sim.ItemWood, 50)
	sc.Give(miner.ID, sim.ItemGold, 500)

	// Dig level 1 shaft (50 worker-days with 20 workers = 3 days), then dig level 2 shaft (3 days),
	// then mine iron for 10 days.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ndig\ndig\nmine iron 10\nend\n", pl.ID, miner.ID))
	sc.RunTurn()

	shaft2ID := sc.World.Subloc(miner.ID)
	if depth := sim.MineDepth(sc.World, shaft2ID); depth != 2 {
		t.Fatalf("miner depth = %d, want 2", depth)
	}
	if got := sc.World.HasItem(miner.ID, sim.ItemIron); got <= 0 {
		t.Fatalf("expected iron extracted from level 2 shaft, got %d", got)
	}

	// Keep mining level 2 until depleted.
	for range 6 {
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nmine iron 10\nend\n", pl.ID, miner.ID))
		sc.RunTurn()
	}
	if len(mine.Loc.Mine) != sim.MaxMineDepth {
		t.Fatalf("mine levels = %d, want %d", len(mine.Loc.Mine), sim.MaxMineDepth)
	}
	for _, it := range mine.Loc.Mine[1].Items {
		if it.Item == sim.ItemIron && it.Qty > 0 {
			t.Fatalf("expected level 2 iron depleted after repeated mining, remaining=%d", it.Qty)
		}
	}
}

func TestMiningShoringAndCollapseEvacuation(t *testing.T) {
	sc := NewScenario(t, 51, 61)
	mtn := sc.AddProvince(10000, model.SubMountain, "Crag")
	mine := sc.AddSubloc(20000, model.SubMine, "Old Mine", mtn.ID)
	mine.Loc = &model.Location{}

	pl := sc.AddPlayer(500, "Miners", 10)
	miner := sc.AddNoble(5000, pl.ID, mine.ID, "Digger")
	sc.Teach(miner.ID, sim.SkillBuildShaft)
	sc.Give(miner.ID, sim.ItemWorker, 20)
	sc.Give(miner.ID, sim.ItemWood, 40)
	sc.Give(miner.ID, sim.ItemGold, 500)

	// Dig 2 levels and shore level 2 with wood (25 wood).
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ndig\ndig\nshore wood\nend\n", pl.ID, miner.ID))
	sc.RunTurn()

	shaft2ID := sc.World.Subloc(miner.ID)
	shaft1ID := mine.Loc.Down
	if shaft1ID == id.Zero || shaft2ID == shaft1ID {
		t.Fatalf("expected two distinct shafts: shaft1=%s shaft2=%s", shaft1ID, shaft2ID)
	}
	if mine.Loc.Mine[1].Shoring != sim.ShoringWood {
		t.Fatalf("level 2 shoring = %d, want %d", mine.Loc.Mine[1].Shoring, sim.ShoringWood)
	}

	// Verify EffectProtectMine prevents calamity roll.
	_ = sc.World.AddEffect(shaft1ID, model.Effect{Type: model.EffectProtectMine, Days: 30, Data: 1})
	if collapsed := sc.Engine.CheckMineCalamity(shaft1ID); collapsed {
		t.Fatal("protected shaft should not collapse")
	}

	// Now collapse shaft 1 directly: both shaft 1 and shaft 2 must be removed,
	// miner evacuated up to mine, health reduced, and world.Check completely clean.
	sc.Engine.CollapseMine(shaft1ID)

	if gotLoc := sc.World.Subloc(miner.ID); gotLoc != mine.ID {
		t.Fatalf("evacuated miner loc = %s, want %s", gotLoc, mine.ID)
	}
	if miner.Char.Health >= 100 {
		t.Fatalf("expected miner to take evacuation damage, health=%d", miner.Char.Health)
	}
	if mine.Loc.Down != id.Zero {
		t.Fatalf("expected mine.Loc.Down cleared after collapse, got %s", mine.Loc.Down)
	}
	if _, ok := sc.World.Get(shaft1ID); ok {
		t.Fatalf("collapsed shaft1 %s should be removed", shaft1ID)
	}
	if _, ok := sc.World.Get(shaft2ID); ok {
		t.Fatalf("collapsed shaft2 %s should be removed", shaft2ID)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after mine collapse: %v", diags)
	}
}
