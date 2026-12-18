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

// TestSeedCapitals applies the owner's ruling on #85 to a row of provinces
// A-B-C-D-E with cities of 900, 1200, 1000 and 800 peasants in A, B, D
// and E, plus a larger city in Faery. Imperial takes the largest city (B);
// Mandor the farthest from it (E, three provinces away); Pen finds A and D
// each one province from a capital and takes the larger, D.
func TestSeedCapitals(t *testing.T) {
	build := func(t *testing.T, withCities bool) *world.World {
		sc := simtest.New(t, 85, 1)
		w := sc.World
		if err := mapgen.SeedNations(w, w.Catalog); err != nil {
			t.Fatal(err)
		}
		var provs []id.EntityID
		for i, name := range []string{"A", "B", "C", "D", "E"} {
			p := sc.AddProvince(id.EntityID(10000+i), model.SubPlain, name)
			if i > 0 {
				sc.LinkProvinces(provs[i-1], p.ID, model.DirEast)
			}
			provs = append(provs, p.ID)
		}
		faery := sc.AddProvince(10010, model.SubForest, "Glade")
		reg := &model.Entity{ID: 1001, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Faery"}
		if err := w.Add(reg); err != nil {
			t.Fatal(err)
		}
		if err := w.SetWhere(faery.ID, reg.ID); err != nil {
			t.Fatal(err)
		}
		w.System.FaeryRegion = reg.ID
		sc.AddSubloc(20010, model.SubCity, "Faery city", faery.ID)
		sc.Give(faery.ID, 10, 5000)
		pops := map[int]int{0: 900, 1: 1200, 3: 1000, 4: 800}
		if !withCities {
			pops = map[int]int{1: 1200, 3: 1000}
		}
		for i, pop := range pops {
			sc.AddSubloc(id.EntityID(20000+i), model.SubCity, "City", provs[i])
			sc.Give(provs[i], 10, pop)
		}
		return w
	}

	w := build(t, true)
	if err := mapgen.SeedCapitals(w); err != nil {
		t.Fatal(err)
	}
	for nat, want := range map[id.EntityID]id.EntityID{900: 20001, 901: 20004, 902: 20003} {
		if got := w.NationDef(nat).Capital; got != want {
			t.Errorf("nation %s capital %s, want %s", nat, got, want)
		}
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}

	// Two overworld cities cannot hold three capitals; Faery's does not count.
	if err := mapgen.SeedCapitals(build(t, false)); err == nil || !strings.Contains(err.Error(), "2 overworld cities for 3 nations") {
		t.Fatalf("err = %v, want too few cities", err)
	}
}
