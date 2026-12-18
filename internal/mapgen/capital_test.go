// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen_test

import (
	"strings"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/mapgen"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

// TestSeedCapitals applies the owner's ruling on #85, "capitals are the
// largest overworld city in separate regions", to three regions: North with
// cities of 1200 (A) and 1180 (B) peasants, South with 1000 (C) and 1150
// (D), and West with 800 (E), plus a larger city in Faery. Imperial takes A;
// Mandor cannot take B, in North, so takes D; Pen takes E, the only city in
// a region without a capital, though C is larger.
func TestSeedCapitals(t *testing.T) {
	build := func(t *testing.T, withWest bool) *world.World {
		sc := simtest.New(t, 85, 1)
		w := sc.World
		if err := mapgen.SeedNations(w, w.Catalog); err != nil {
			t.Fatal(err)
		}
		region := func(rid id.EntityID, name string) id.EntityID {
			if err := w.Add(&model.Entity{ID: rid, Kind: model.KindLoc, Subkind: model.SubRegion, Name: name}); err != nil {
				t.Fatal(err)
			}
			return rid
		}
		north, south, west := region(1001, "North"), region(1002, "South"), region(1003, "West")
		faeryReg := region(1004, "Faery")
		w.System.FaeryRegion = faeryReg
		city := func(i int, reg id.EntityID, pop int) {
			p := sc.AddProvince(id.EntityID(10000+i), model.SubPlain, "Province")
			if err := w.SetWhere(p.ID, reg); err != nil {
				t.Fatal(err)
			}
			sc.AddSubloc(id.EntityID(20000+i), model.SubCity, "City", p.ID)
			sc.Give(p.ID, 10, pop)
		}
		city(0, north, 1200)
		city(1, north, 1180)
		city(2, south, 1000)
		city(3, south, 1150)
		if withWest {
			city(4, west, 800)
		}
		city(9, faeryReg, 5000)
		return w
	}

	w := build(t, true)
	if err := mapgen.SeedCapitals(w); err != nil {
		t.Fatal(err)
	}
	for nat, want := range map[id.EntityID]id.EntityID{900: 20000, 901: 20003, 902: 20004} {
		if got := w.NationDef(nat).Capital; got != want {
			t.Errorf("nation %s capital %s, want %s", nat, got, want)
		}
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}

	// Four overworld cities in two regions cannot hold three capitals;
	// Faery's region does not count.
	if err := mapgen.SeedCapitals(build(t, false)); err == nil || !strings.Contains(err.Error(), "2 overworld regions with cities and no capital for 3 nations") {
		t.Fatalf("err = %v, want too few regions", err)
	}
}

// TestSeedCapitalsTiesPresetAndPlanes covers the rest of the owner's ruling
// on #85. North holds two cities of 1200 peasants (A, B), so the tie goes to
// the lower ID, A. Imperial's capital is already set to C, a small city in
// South, so it is kept and South counts as used: nobody takes D there,
// though it is far larger. Hades and the Cloudlands, like Faery, hold the
// largest cities of all and are never chosen. Mandor takes A; Pen takes E,
// the only city in West.
func TestSeedCapitalsTiesPresetAndPlanes(t *testing.T) {
	sc := simtest.New(t, 85, 2)
	w := sc.World
	if err := mapgen.SeedNations(w, w.Catalog); err != nil {
		t.Fatal(err)
	}
	region := func(rid id.EntityID, name string) id.EntityID {
		if err := w.Add(&model.Entity{ID: rid, Kind: model.KindLoc, Subkind: model.SubRegion, Name: name}); err != nil {
			t.Fatal(err)
		}
		return rid
	}
	north, south, west := region(1001, "North"), region(1002, "South"), region(1003, "West")
	w.System.FaeryRegion = region(1004, "Faery")
	w.System.HadesRegion = region(1005, "Hades")
	w.System.CloudRegion = region(1006, "Cloudlands")
	city := func(i int, reg id.EntityID, pop int) id.EntityID {
		p := sc.AddProvince(id.EntityID(10000+i), model.SubPlain, "Province")
		if err := w.SetWhere(p.ID, reg); err != nil {
			t.Fatal(err)
		}
		sc.AddSubloc(id.EntityID(20000+i), model.SubCity, "City", p.ID)
		sc.Give(p.ID, 10, pop)
		return id.EntityID(20000 + i)
	}
	a := city(0, north, 1200)
	city(1, north, 1200)
	c := city(2, south, 500)
	city(3, south, 3000)
	e := city(4, west, 800)
	city(5, w.System.HadesRegion, 6000)
	city(6, w.System.CloudRegion, 5000)
	city(7, w.System.FaeryRegion, 7000)
	w.NationDef(900).Capital = c

	if err := mapgen.SeedCapitals(w); err != nil {
		t.Fatal(err)
	}
	for nat, want := range map[id.EntityID]id.EntityID{900: c, 901: a, 902: e} {
		if got := w.NationDef(nat).Capital; got != want {
			t.Errorf("nation %s capital %s, want %s", nat, got, want)
		}
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}
