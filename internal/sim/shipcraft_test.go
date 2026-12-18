// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"testing"

	"rhorri/internal/model"
	"rhorri/internal/sim"
)

func TestCustomShipcraftBuildModsSailAndRepair(t *testing.T) {
	// INTENT: olympia/shipcraft.c:739 omits return FALSE on duplicate ram and
	// 780-829 copy-pasted add_ram into remove_ram; verify add-ram and remove-ram
	// toggle GalleyRam cleanly.
	sc := NewScenario(t, 70, 80)
	coast := sc.AddProvince(10000, model.SubPlain, "Harborcoast")
	ocean := sc.AddProvince(10001, model.SubOcean, "BlueSea")
	sc.LinkProvinces(coast.ID, ocean.ID, model.DirEast)
	port := sc.AddSubloc(20000, model.SubCity, "Seaport", coast.ID)

	pl := sc.AddPlayer(500, "Shipwrights", 10)
	cap := sc.AddNoble(5000, pl.ID, port.ID, "Captain")
	sc.Teach(cap.ID, sim.SkillShipcraft)
	sc.Teach(cap.ID, sim.SkillBuildHull)
	sc.Give(cap.ID, sim.ItemWorker, 10)
	sc.Give(cap.ID, sim.ItemSailor, 10)
	sc.Give(cap.ID, sim.ItemWood, 50)
	sc.Give(cap.ID, sim.ItemIron, 20)
	sc.Give(cap.ID, sim.ItemStone, 10)
	sc.Give(cap.ID, sim.ItemGold, 1000)
	sc.Give(cap.ID, sim.ItemGlue, 2)

	// Turn 1: build 2-hull custom ship "Vanguard" (2000 effort = 2 days with 10 workers),
	// then add sails (3d), keel (5d), ports (3d), fort (7d), ram (10d) -> 30 days total.
	sc.SubmitOrders(fmt.Sprintf(
		"begin %s\nunit %s\nbuild ship Vanguard 2\nadd-sails\nadd-keel\nadd-ports\nadd-fort\nadd-ram\nend\n",
		pl.ID, cap.ID))
	sc.RunTurn()

	shipID := sc.World.Subloc(cap.ID)
	ship, ok := sc.World.Get(shipID)
	if !ok || ship.Kind != model.KindShip || ship.Subkind != model.SubShip {
		t.Fatalf("expected completed custom SubShip, got %v", ship)
	}
	if ship.Subloc == nil || ship.Subloc.Ship == nil {
		t.Fatal("expected Ship component on custom ship")
	}
	s := ship.Subloc.Ship
	if s.Hulls != 2 || s.Sails != 1 || s.Keels != 1 || s.Ports != 1 || s.Forts != 1 || !s.GalleyRam {
		t.Fatalf("unexpected ship stats: %+v", s)
	}
	if ship.Subloc.Defense != 10 {
		t.Fatalf("ship defense with 1 fort / 2 hulls = %d, want 10", ship.Subloc.Defense)
	}

	// Damage ship, then Turn 2: repair ship (consumes 1 glue), remove ram, and sail out to ocean.
	ship.Subloc.Damage = 15
	sc.SubmitOrders(fmt.Sprintf(
		"begin %s\nunit %s\nrepair\nremove-ram\nsail out\nsail east\nend\n",
		pl.ID, cap.ID))
	sc.RunTurn()

	// The ship may strike a reef after the repair as it sails out, so
	// whatever damage it ends with must come from that.
	repaired, reefs := 0, 0
	for _, ev := range sc.World.Events {
		switch ev.Code {
		case "repair_complete":
			repaired = ev.Data["repaired"].(int)
		case "ship_coastal_damage":
			reefs += ev.Data["damage"].(int)
		}
	}
	if repaired != 15 || ship.Subloc.Damage != reefs {
		t.Fatalf("repaired %d of 15 damage, ship damage %d with %d from reefs", repaired, ship.Subloc.Damage, reefs)
	}
	if s.GalleyRam {
		t.Fatal("expected remove-ram to clear GalleyRam")
	}
	if gotLoc := sc.World.Subloc(shipID); gotLoc != ocean.ID {
		t.Fatalf("ship location after sailing = %s, want %s (ocean)", gotLoc, ocean.ID)
	}
}
