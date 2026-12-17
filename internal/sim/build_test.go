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

func TestBuildTowerAcrossMultipleTurnsAndRaze(t *testing.T) {
	sc := NewScenario(t, 60, 70)
	prov := sc.AddProvince(10000, model.SubPlain, "Highland")
	pl := sc.AddPlayer(500, "Builders", 10)
	b := sc.AddNoble(5000, pl.ID, prov.ID, "Mason")
	sc.Teach(b.ID, sim.SkillConstruction)
	sc.Give(b.ID, sim.ItemWorker, 5)
	sc.Give(b.ID, sim.ItemStone, 30)
	sc.Give(b.ID, sim.ItemGold, 500)

	// Tower requires 2000 effort (20 worker-days). With 5 workers, 2 days = 1000 effort (unfinished).
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuild tower Watchtower 2\nend\n", pl.ID, b.ID))
	sc.RunTurn()

	towerID := sc.World.Subloc(b.ID)
	tower, ok := sc.World.Get(towerID)
	if !ok || tower.Subkind != model.SubTowerNotDone {
		t.Fatalf("expected unfinished tower after 2 days, got %v", tower)
	}
	if tower.Name != "Watchtower" {
		t.Fatalf("tower name = %q, want Watchtower", tower.Name)
	}

	// Turn 2: resume building tower to completion (needs 2 more days with 5 workers).
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuild tower\nend\n", pl.ID, b.ID))
	sc.RunTurn()

	if tower.Subkind != model.SubTower {
		t.Fatalf("expected completed SubTower, got %s", tower.Subkind)
	}
	if tower.Subloc.Defense != 20 {
		t.Fatalf("tower defense = %d, want 20", tower.Subloc.Defense)
	}
	if len(tower.Subloc.Builds) != 0 {
		t.Fatalf("expected BuildConstruct job cleared on completion, got %+v", tower.Subloc.Builds)
	}

	// Turn 3: raze the owned tower from inside -> tower destroyed and builder moved back to province.
	sc.Give(b.ID, sim.ItemWorker, 20)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nraze\nend\n", pl.ID, b.ID))
	sc.RunTurn()

	if _, exists := sc.World.Get(towerID); exists {
		t.Fatalf("expected razed tower %s to be removed", towerID)
	}
	if gotLoc := sc.World.Subloc(b.ID); gotLoc != prov.ID {
		t.Fatalf("builder loc after raze = %s, want %s", gotLoc, prov.ID)
	}
}

func TestCastleFortifyMoatRepairAndUpkeepIncome(t *testing.T) {
	sc := NewScenario(t, 61, 71)
	prov := sc.AddProvince(10000, model.SubPlain, "Valley")
	sc.Give(prov.ID, sim.ItemPeasant, 600)

	castle := sc.AddSubloc(20000, model.SubCastle, "Keep", prov.ID)
	castle.Subloc.HP = 100
	castle.Subloc.Defense = 40
	castle.Subloc.Damage = 10

	inn := sc.AddSubloc(20001, model.SubInn, "Wayfarer", prov.ID)
	temple := sc.AddSubloc(20002, model.SubTemple, "Shrine", prov.ID)

	pl := sc.AddPlayer(500, "Lord", 10)
	lord := sc.AddNoble(5000, pl.ID, castle.ID, "Castellan")
	innkeeper := sc.AddNoble(5001, pl.ID, inn.ID, "Innkeeper")
	priest := sc.AddNoble(5002, pl.ID, temple.ID, "Priest")
	// Only a priest of the temple's god collects offerings (olympia/day.c:temple_income).
	temple.Subloc.Guild = 2200 // Church of Dol
	sc.Teach(priest.ID, 2200)

	sc.Teach(lord.ID, sim.SkillConstruction)
	sc.Give(lord.ID, sim.ItemWorker, 30)
	sc.Give(lord.ID, sim.ItemStone, 100)
	sc.Give(lord.ID, sim.ItemGold, 1000)

	// Repair 10 damage (30 workers -> 10 dmg/day = 1 day), then build moat (2500 effort -> 1 day with 30 workers),
	// then fortify castle (40*500 = 20000 effort -> 7 days with 30 workers).
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nrepair\nmoat\nfortify\nend\n", pl.ID, lord.ID))
	sc.RunTurn()

	if castle.Subloc.Damage != 0 {
		t.Fatalf("castle damage = %d, want 0", castle.Subloc.Damage)
	}
	if !castle.Subloc.Moat {
		t.Fatal("expected castle moat to be completed")
	}
	if castle.Subloc.Defense != 41 {
		t.Fatalf("castle defense = %d, want 41", castle.Subloc.Defense)
	}

	// Verify monthly inn and temple income.
	if got := sc.World.HasItem(innkeeper.ID, sim.ItemGold); got < 50 || got > 75 {
		t.Fatalf("innkeeper income = %d, want 50..75", got)
	}
	if got := sc.World.HasItem(priest.ID, sim.ItemGold); got != 60 {
		t.Fatalf("priest temple income = %d, want 60 (600 peasants / 10)", got)
	}

	// Verify unattended damaged building decays and collapsed mine vanishes cleanly.
	ruined := sc.AddSubloc(20003, model.SubTower, "Old Tower", prov.ID)
	ruined.Subloc.Damage = 96
	collapsed := sc.AddSubloc(20004, model.SubMineCollapsed, "Collapsed Mine", prov.ID)
	collapsed.Misc = &model.Misc{MineDelay: 1}

	sc.RunTurn()

	if _, ok := sc.World.Get(id.EntityID(20003)); ok {
		t.Fatal("expected unattended damaged tower at 96+5>=100 damage to decay and be removed")
	}
	if _, ok := sc.World.Get(id.EntityID(20004)); ok {
		t.Fatal("expected collapsed mine with MineDelay 1 to vanish after postMonth")
	}
}
