// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// deepShaft digs a mine in a mountain down to depth levels and returns the
// bottom shaft.
func deepShaft(t *testing.T, sc *Scenario, depth int) id.EntityID {
	t.Helper()
	w := sc.World
	mtn := sc.AddProvince(10000, model.SubMountain, "Crag")
	mine := sc.AddSubloc(20000, model.SubMine, "Deep Mine", mtn.ID)
	mine.Loc = &model.Location{}
	up := mine.ID
	for i := range depth {
		s := &model.Entity{ID: id.EntityID(30000 + i), Kind: model.KindLoc, Subkind: model.SubMineShaft,
			Name: "Shaft", Loc: &model.Location{Up: up}, Subloc: &model.Sublocation{HP: 100}}
		if err := w.Add(s); err != nil {
			t.Fatal(err)
		}
		if err := w.SetWhere(s.ID, mtn.ID); err != nil {
			t.Fatal(err)
		}
		if err := w.SetExit(up, model.DirDown, s.ID); err != nil {
			t.Fatal(err)
		}
		up = s.ID
	}
	if got := sim.MineDepth(w, up); got != depth {
		t.Fatalf("MineDepth = %d, want %d", got, depth)
	}
	// Iron shoring keeps a deep level from collapsing every time.
	sim.EnsureMineInfo(w, mine.ID)[depth-1].Shoring = sim.ShoringIron
	return up
}

func balrogsIn(w *world.World, where id.EntityID) []*model.Entity {
	var out []*model.Entity
	loc, _ := w.Get(where)
	for _, c := range loc.Here {
		if ce, ok := w.Get(c); ok && ce.Char != nil && ce.Char.UnitItem == world.ItemBalrog {
			out = append(out, ce)
		}
	}
	return out
}

// Balrogs come out of hiding a quarter of the time in a shaft deeper than
// level 16 that does not collapse, never shallower
// (olympia/day.c:check_mine_calamity, "depth > 15" with the first shaft at
// depth 0).
//
// INTENT: the balrog item has no NPC program, so the C's mine balrogs never
// act; they run PROG_balrog, which npc.c:npc_move names for them.
func TestDeepMinesUncoverBalrogs(t *testing.T) {
	found := 0
	for seed := uint64(1); seed <= 40; seed++ {
		sc := NewScenario(t, seed, seed+7)
		bottom := deepShaft(t, sc, 17)
		if sc.Engine.CheckMineCalamity(bottom) {
			continue
		}
		bs := balrogsIn(sc.World, bottom)
		if len(bs) == 0 {
			continue
		}
		found++
		b := bs[0]
		if len(bs) != 1 || b.Char.NPCProg != world.ProgBalrog || sc.World.Player(b.ID) != sc.World.System.IndepPlayer {
			t.Fatalf("seed %d: %d stacks, program %d, player %s", seed, len(bs), b.Char.NPCProg, sc.World.Player(b.ID))
		}
		if n := sc.World.HasItem(b.ID, world.ItemBalrog) + 1; n < 3 || n > 8 {
			t.Fatalf("seed %d: %d balrogs, want 3-8", seed, n)
		}
		if diags := world.Check(sc.World); len(diags) > 0 {
			t.Fatalf("seed %d: world.Check: %v", seed, diags)
		}
	}
	if found == 0 {
		t.Fatal("no balrogs in forty deep-mine calamity checks")
	}

	for seed := uint64(1); seed <= 40; seed++ {
		sc := NewScenario(t, seed, seed+7)
		bottom := deepShaft(t, sc, 16)
		if !sc.Engine.CheckMineCalamity(bottom) && len(balrogsIn(sc.World, bottom)) > 0 {
			t.Fatalf("seed %d: balrogs at level 16", seed)
		}
	}
}
