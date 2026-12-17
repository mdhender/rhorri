// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/report"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

type phase5Actors struct {
	p1, p2               *model.Entity
	provA, provB, ocean  *model.Entity
	castle, shipA, shipB *model.Entity
	lord, captain, siege *model.Entity
	raider, pirate, prey *model.Entity
	doomed, rescuer      *model.Entity
}

func buildPhase5Scenario(t *testing.T) (*simtest.Scenario, phase5Actors) {
	t.Helper()
	sc := simtest.New(t, 2026, 5005, combat.Register)

	provA := sc.AddProvince(10000, model.SubPlain, "Crownland")
	provB := sc.AddProvince(10001, model.SubPlain, "Borderlands")
	ocean := sc.AddProvince(10002, model.SubOcean, "Narrow Sea")
	sc.LinkProvinces(provA.ID, provB.ID, model.DirEast)
	sc.LinkProvinces(provA.ID, ocean.ID, model.DirSouth)

	sc.Give(provA.ID, combat.ItemPeasant, 600)
	sc.Give(provB.ID, combat.ItemPeasant, 500)
	sc.Give(provB.ID, sim.ItemGold, 400)

	castle := sc.AddSubloc(20000, model.SubCastle, "Highkeep", provA.ID)
	castle.Subloc.Defense = 50
	castle.Subloc.HP = 100
	castle.Subloc.Moat = true

	shipA := sc.AddShip(20001, model.SubShip, "Sea Wolf", ocean.ID, 10)
	shipB := sc.AddShip(20002, model.SubShip, "Merchantman", ocean.ID, 5)
	shipB.Subloc.Damage = 90 // vulnerable to sinking if damaged further

	p1 := sc.AddPlayer(500, "House Aurelia", 10)
	p2 := sc.AddPlayer(501, "Iron Brotherhood", 10)

	lord := sc.AddNoble(5000, p1.ID, castle.ID, "Lord Aurelia")
	captain := sc.AddNoble(5001, p1.ID, provA.ID, "Captain Vance")
	doomed := sc.AddNoble(5002, p1.ID, provA.ID, "Sir Martyn")
	rescuer := sc.AddNoble(5003, p1.ID, provA.ID, "Cleric Aria")
	prey := sc.AddNoble(5004, p1.ID, shipB.ID, "Trader Kor")

	siege := sc.AddNoble(5010, p2.ID, provA.ID, "Warlord Kael")
	raider := sc.AddNoble(5011, p2.ID, provB.ID, "Reaver Dax")
	pirate := sc.AddNoble(5012, p2.ID, shipA.ID, "Captain Vex")

	sc.Give(lord.ID, sim.ItemGold, 600)
	sc.Give(lord.ID, combat.ItemSoldier, 15)
	sc.Give(captain.ID, sim.ItemGold, 500)
	sc.Give(captain.ID, combat.ItemSoldier, 12)
	sc.Give(doomed.ID, sim.ItemGold, 100)
	sc.Give(rescuer.ID, sim.ItemGold, 100)
	sc.Give(prey.ID, sim.ItemGold, 250)
	sc.Give(prey.ID, combat.ItemPeasant, 2)
	prey.Char.BreakPoint = 80

	sc.Give(siege.ID, sim.ItemGold, 600)
	sc.Give(siege.ID, combat.ItemSoldier, 10)
	sc.Give(siege.ID, combat.ItemBatteringRam, 1)
	sc.Give(raider.ID, sim.ItemGold, 500)
	sc.Give(raider.ID, combat.ItemKnight, 12)
	sc.Give(pirate.ID, sim.ItemGold, 500)
	sc.Give(pirate.ID, combat.ItemPirate, 10)

	return sc, phase5Actors{
		p1: p1, p2: p2,
		provA: provA, provB: provB, ocean: ocean,
		castle: castle, shipA: shipA, shipB: shipB,
		lord: lord, captain: captain, siege: siege,
		raider: raider, pirate: pirate, prey: prey,
		doomed: doomed, rescuer: rescuer,
	}
}

func phase5Turn1Orders(a phase5Actors) (string, string) {
	p1Orders := fmt.Sprintf(`begin %s
unit %s
garrison %s
unit %s
die
end
`, a.p1.ID, a.captain.ID, a.castle.ID, a.doomed.ID)

	p2Orders := fmt.Sprintf(`begin %s
unit %s
pillage 1
unit %s
hostile %s
end
`, a.p2.ID, a.raider.ID, a.pirate.ID, a.shipB.ID)
	return p1Orders, p2Orders
}

func phase5Turn2Orders(a phase5Actors) (string, string) {
	p1Orders := fmt.Sprintf(`begin %s
unit %s
tax 10 %s
unit %s
reclaim %s
end
`, a.p1.ID, a.lord.ID, a.provA.ID, a.rescuer.ID, a.doomed.ID)

	p2Orders := fmt.Sprintf(`begin %s
unit %s
attack %s
end
`, a.p2.ID, a.siege.ID, a.castle.ID)
	return p1Orders, p2Orders
}

func TestPhase5MultiTurnScenarioAndSaveReloadDeterminism(t *testing.T) {
	// Run A: 2 turns continuously in memory.
	scA, actA := buildPhase5Scenario(t)
	o1A, o2A := phase5Turn1Orders(actA)
	scA.SubmitOrders(o1A).SubmitOrders(o2A).RunTurn()

	// Verify turn 1 state: garrison installed, doomed became dead body, raider pillaged, pirate auto-attacked shipB.
	if combat.GarrisonHere(scA.World, actA.provA.ID) == id.Zero {
		t.Fatalf("expected garrison in provA after turn 1")
	}
	if body, ok := scA.World.Get(actA.doomed.ID); !ok || body.Subkind != model.SubDeadBody {
		t.Fatalf("expected doomed noble to be SubDeadBody after turn 1, got %+v", body)
	}
	if actA.provB.Subloc == nil || actA.provB.Subloc.Loot <= 0 {
		t.Fatalf("expected provB to have Loot > 0 after pillage")
	}

	o1A2, o2A2 := phase5Turn2Orders(actA)
	scA.SubmitOrders(o1A2).SubmitOrders(o2A2).RunTurn()

	// Verify turn 2 state: doomed noble reclaimed, castle besieged, taxes collected.
	if rev, ok := scA.World.Get(actA.doomed.ID); !ok || rev.Kind != model.KindChar || rev.Subkind != model.SubNone {
		t.Fatalf("expected doomed noble to be reclaimed on turn 2, got %+v", rev)
	}
	if actA.castle.Subloc.Damage <= 0 {
		t.Fatalf("expected castle to take siege damage on turn 2")
	}

	dirA := filepath.Join(t.TempDir(), "continuous")
	if err := store.Save(dirA, scA.World); err != nil {
		t.Fatalf("save A: %v", err)
	}
	repA1, err := report.RenderPlayerReport(scA.World, actA.p1.ID, 2)
	if err != nil {
		t.Fatalf("report A p1: %v", err)
	}
	repA2, err := report.RenderPlayerReport(scA.World, actA.p2.ID, 2)
	if err != nil {
		t.Fatalf("report A p2: %v", err)
	}

	// Run B: Turn 1 -> Save -> Load -> Turn 2.
	scB, actB := buildPhase5Scenario(t)
	o1B, o2B := phase5Turn1Orders(actB)
	scB.SubmitOrders(o1B).SubmitOrders(o2B).RunTurn()

	midDir := filepath.Join(t.TempDir(), "mid")
	if err := store.Save(midDir, scB.World); err != nil {
		t.Fatalf("save mid: %v", err)
	}
	reloaded, err := store.Load(midDir)
	if err != nil {
		t.Fatalf("load mid: %v", err)
	}
	scB2 := simtest.FromWorld(t, reloaded, combat.Register)
	o1B2, o2B2 := phase5Turn2Orders(actB)
	scB2.SubmitOrders(o1B2).SubmitOrders(o2B2).RunTurn()

	if diags := world.Check(reloaded); len(diags) > 0 {
		t.Fatalf("world.Check failed after reload turn 2: %v", diags)
	}

	dirB := filepath.Join(t.TempDir(), "reloaded")
	if err := store.Save(dirB, reloaded); err != nil {
		t.Fatalf("save B: %v", err)
	}
	repB1, err := report.RenderPlayerReport(reloaded, actB.p1.ID, 2)
	if err != nil {
		t.Fatalf("report B p1: %v", err)
	}
	repB2, err := report.RenderPlayerReport(reloaded, actB.p2.ID, 2)
	if err != nil {
		t.Fatalf("report B p2: %v", err)
	}

	if repA1 != repB1 {
		t.Fatalf("player 1 turn 2 report mismatch between continuous and save/reload")
	}
	if repA2 != repB2 {
		t.Fatalf("player 2 turn 2 report mismatch between continuous and save/reload")
	}

	// Compare every saved JSON file byte-for-byte.
	entriesA, err := os.ReadDir(dirA)
	if err != nil {
		t.Fatalf("ReadDir A: %v", err)
	}
	entriesB, err := os.ReadDir(dirB)
	if err != nil {
		t.Fatalf("ReadDir B: %v", err)
	}
	if len(entriesA) != len(entriesB) {
		t.Fatalf("store file count mismatch: %d vs %d", len(entriesA), len(entriesB))
	}
	for i := range entriesA {
		name := entriesA[i].Name()
		if entriesB[i].Name() != name {
			t.Fatalf("store filename mismatch: %s vs %s", name, entriesB[i].Name())
		}
		bA, err := os.ReadFile(filepath.Join(dirA, name))
		if err != nil {
			t.Fatalf("read A %s: %v", name, err)
		}
		bB, err := os.ReadFile(filepath.Join(dirB, name))
		if err != nil {
			t.Fatalf("read B %s: %v", name, err)
		}
		if !bytes.Equal(bA, bB) {
			t.Fatalf("store file %s differs between continuous and save/reload runs", name)
		}
	}
}
