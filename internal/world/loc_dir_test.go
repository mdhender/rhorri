// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

func TestLocationHierarchyAndSetWhere(t *testing.T) {
	w := New(1, 2)

	reg, err := w.Alloc(model.KindLoc, model.SubRegion, false)
	if err != nil {
		t.Fatalf("alloc region: %v", err)
	}
	reg.Name = "Provinia"

	provID, err := RCToProvince(1, 2)
	if err != nil {
		t.Fatalf("RCToProvince: %v", err)
	}
	if RegionRow(provID) != 1 || RegionCol(provID) != 2 {
		t.Fatalf("coords mismatch for %s: (%d, %d)", provID, RegionRow(provID), RegionCol(provID))
	}

	prov := &model.Entity{
		ID:      provID,
		Kind:    model.KindLoc,
		Subkind: model.SubPlain,
		Name:    "Plain",
		Loc:     &model.Location{},
	}
	if err := w.Add(prov); err != nil {
		t.Fatalf("add province: %v", err)
	}
	if err := w.SetWhere(prov.ID, reg.ID); err != nil {
		t.Fatalf("set_where province: %v", err)
	}

	city, err := w.Alloc(model.KindLoc, model.SubCity, true)
	if err != nil {
		t.Fatalf("alloc city: %v", err)
	}
	city.Name = "Drassa"
	city.Subloc = &model.Sublocation{Control: &model.LocControl{Nobles: 5}}
	if err := w.SetWhere(city.ID, prov.ID); err != nil {
		t.Fatalf("set_where city: %v", err)
	}

	tower, err := w.Alloc(model.KindLoc, model.SubTower, true)
	if err != nil {
		t.Fatalf("alloc tower: %v", err)
	}
	if err := w.SetWhere(tower.ID, city.ID); err != nil {
		t.Fatalf("set_where tower: %v", err)
	}

	noble, err := w.Alloc(model.KindChar, model.SubNone, true)
	if err != nil {
		t.Fatalf("alloc noble: %v", err)
	}
	noble.Char = &model.Character{}
	if err := w.SetWhere(noble.ID, tower.ID); err != nil {
		t.Fatalf("set_where noble: %v", err)
	}

	if w.LocDepth(reg.ID) != model.DepthRegion {
		t.Errorf("region depth = %s", w.LocDepth(reg.ID))
	}
	if w.LocDepth(prov.ID) != model.DepthProvince {
		t.Errorf("province depth = %s", w.LocDepth(prov.ID))
	}
	if w.LocDepth(city.ID) != model.DepthSubloc {
		t.Errorf("city depth = %s", w.LocDepth(city.ID))
	}
	if w.LocDepth(tower.ID) != model.DepthBuild {
		t.Errorf("tower depth = %s", w.LocDepth(tower.ID))
	}

	if w.Region(noble.ID) != reg.ID {
		t.Errorf("Region(noble) = %s, want %s", w.Region(noble.ID), reg.ID)
	}
	if w.Province(noble.ID) != prov.ID {
		t.Errorf("Province(noble) = %s, want %s", w.Province(noble.ID), prov.ID)
	}
	if w.Subloc(noble.ID) != tower.ID {
		t.Errorf("Subloc(noble) = %s, want %s", w.Subloc(noble.ID), tower.ID)
	}
	if w.ViewLoc(noble.ID) != city.ID {
		t.Errorf("ViewLoc(noble) = %s, want %s", w.ViewLoc(noble.ID), city.ID)
	}
	if !w.SomewhereInside(reg.ID, noble.ID) {
		t.Errorf("expected noble to be somewhere inside region")
	}
	if w.CityHere(prov.ID) != city.ID {
		t.Errorf("CityHere(prov) = %s, want %s", w.CityHere(prov.ID), city.ID)
	}

	// INTENT: olympia/loc.c:set_where notes a full cycle check should be added.
	if err := w.SetWhere(reg.ID, tower.ID); err == nil {
		t.Fatalf("expected error on containment cycle")
	}

	// Moving noble out of tower into city, then out of city should keep Check clean.
	if err := w.SetWhere(noble.ID, city.ID); err != nil {
		t.Fatalf("move noble to city: %v", err)
	}
	if w.InHereList(tower.ID, noble.ID) {
		t.Errorf("noble still in tower Here list")
	}
	if diags := Check(w); len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
}

func TestExitsGatesAndRoads(t *testing.T) {
	w := New(3, 4)
	w.System.MapWidth = 10
	w.System.MapHeight = 10

	reg, _ := w.Alloc(model.KindLoc, model.SubRegion, false)
	p1ID, _ := RCToProvince(0, 0)
	p2ID, _ := RCToProvince(0, 1)
	p3ID, _ := RCToProvince(0, 9)

	p1 := &model.Entity{ID: p1ID, Kind: model.KindLoc, Subkind: model.SubPlain, Loc: &model.Location{}}
	p2 := &model.Entity{ID: p2ID, Kind: model.KindLoc, Subkind: model.SubOcean, Loc: &model.Location{SeaLane: true}}
	p3 := &model.Entity{ID: p3ID, Kind: model.KindLoc, Subkind: model.SubMountain, Loc: &model.Location{}}
	for _, p := range []*model.Entity{p1, p2, p3} {
		if err := w.Add(p); err != nil {
			t.Fatalf("add %s: %v", p.ID, err)
		}
		if err := w.SetWhere(p.ID, reg.ID); err != nil {
			t.Fatalf("set_where %s: %v", p.ID, err)
		}
	}

	if err := w.SetExit(p1.ID, model.DirEast, p2.ID); err != nil {
		t.Fatalf("SetExit: %v", err)
	}
	if err := w.SetExit(p2.ID, model.DirWest, p1.ID); err != nil {
		t.Fatalf("SetExit: %v", err)
	}
	if err := w.SetExit(p1.ID, model.DirWest, p3.ID); err != nil {
		t.Fatalf("SetExit: %v", err)
	}
	if err := w.SetExit(p3.ID, model.DirEast, p1.ID); err != nil {
		t.Fatalf("SetExit: %v", err)
	}

	// Wrapping LOS distance between col 0 and col 9 on width 10 is 1.
	if d := w.LOSProvinceDistance(p1.ID, p3.ID); d != 1 {
		t.Errorf("LOSProvinceDistance(0,0 -> 0,9) = %d, want 1", d)
	}

	city, _ := w.Alloc(model.KindLoc, model.SubCity, true)
	city.Subloc = &model.Sublocation{}
	_ = w.SetWhere(city.ID, p1.ID)

	if !w.IsPortCity(city.ID) {
		t.Errorf("expected %s to be a port city", city.ID)
	}

	// Ocean -> land with port city adds direct port city exit + impassable province exit.
	oceanExits := w.ExitsFromLoc(id.Zero, p2.ID)
	foundPort := false
	for _, ex := range oceanExits {
		if ex.Destination == city.ID && !ex.Impassable {
			foundPort = true
		}
	}
	if !foundPort {
		t.Errorf("expected passable exit from ocean %s into port city %s, got %+v", p2.ID, city.ID, oceanExits)
	}

	// Roads and gates.
	r1, r2, err := w.LinkRoads(p1.ID, p3.ID, "Secret Pass", true)
	if err != nil {
		t.Fatalf("LinkRoads: %v", err)
	}
	g, err := w.CreateGate(city.ID, p3.ID, 42)
	if err != nil {
		t.Fatalf("CreateGate: %v", err)
	}
	if len(w.GatesHere(city.ID)) != 1 || w.GatesHere(city.ID)[0].ID != g.ID {
		t.Errorf("GatesHere mismatch")
	}
	if w.ProvinceGateHere(p1.ID) != g.ID {
		t.Errorf("ProvinceGateHere = %s, want %s", w.ProvinceGateHere(p1.ID), g.ID)
	}

	// Verify hidden road is hidden to unknown viewer, visible once known.
	pl, _ := w.Alloc(model.KindPlayer, model.SubPlayerRegular, false)
	pl.Player = &model.Player{}
	exitsBefore := w.ExitsFromLoc(pl.ID, p1.ID)
	sawHiddenRoad := false
	for _, ex := range exitsBefore {
		if ex.Road == r1.ID && ex.Hidden {
			sawHiddenRoad = true
		}
	}
	if !sawHiddenRoad {
		t.Errorf("expected road %s to be hidden before discovery", r1.ID)
	}
	w.SetKnown(pl.ID, r1.ID)
	exitsAfter := w.ExitsFromLoc(pl.ID, p1.ID)
	for _, ex := range exitsAfter {
		if ex.Road == r1.ID && ex.Hidden {
			t.Errorf("expected road %s to be visible after SetKnown", r1.ID)
		}
	}
	_ = r2

	if diags := Check(w); len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
}
