// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"strings"
	"testing"

	"rhorri/internal/model"
	"rhorri/internal/world"
)

func TestBuildOverworldProceduralValidAndDeterministic(t *testing.T) {
	build := func() *world.World {
		w := world.New(100, 200)
		g, err := GenerateGrid(w.System.RNG, 16, 16, 3, IslandOptions{Border: 1, Shelf: 1, TargetSize: 20})
		if err != nil {
			t.Fatalf("GenerateGrid: %v", err)
		}
		if err := BuildOverworld(w, g, OverworldOptions{}); err != nil {
			t.Fatalf("BuildOverworld: %v", err)
		}
		return w
	}

	w1 := build()
	w2 := build()

	if diags := world.Check(w1); len(diags) != 0 {
		t.Fatalf("world.Check failed with %d diagnostics: %v", len(diags), diags[0])
	}
	if w1.Count() != w2.Count() {
		t.Fatalf("entity count mismatch: %d vs %d", w1.Count(), w2.Count())
	}

	ids1, ids2 := w1.IDs(), w2.IDs()
	for i := range ids1 {
		if ids1[i] != ids2[i] {
			t.Fatalf("ID mismatch at %d: %s vs %s", i, ids1[i], ids2[i])
		}
	}

	if len(w1.BySubkind(model.SubRegion)) < 2 {
		t.Errorf("expected at least 2 regions (land + ocean)")
	}
	if len(w1.BySubkind(model.SubStoneCir)) == 0 {
		t.Errorf("expected stone circles in land regions")
	}
	if len(w1.BySubkind(model.SubGraveyard)) == 0 {
		t.Errorf("expected at least one graveyard")
	}
	if len(w1.ByKind(model.KindGate)) == 0 {
		t.Errorf("expected gates to be generated")
	}
}

func TestBuildOverworldAuthoredMapWithRegionsAndHoles(t *testing.T) {
	raw := strings.Join([]string{
		"........",
		".ppAAff.",
		".p*#mff.",
		".ppmmff.",
		"........",
	}, "\n")
	g, err := ParseGrid(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("ParseGrid: %v", err)
	}
	g.Regions = map[string]string{"AA": "Provinia"}
	g.Cities = []string{"Drassa", "Harn"}

	w := world.New(7, 8)
	if err := BuildOverworld(w, g, OverworldOptions{}); err != nil {
		t.Fatalf("BuildOverworld: %v", err)
	}
	if diags := world.Check(w); len(diags) != 0 {
		t.Fatalf("world.Check failed: %v", diags)
	}

	// Verify Provinia region was named from AA tag.
	foundProvinia := false
	for _, r := range w.BySubkind(model.SubRegion) {
		if r.Name == "Provinia" {
			foundProvinia = true
		}
	}
	if !foundProvinia {
		t.Errorf("expected region named Provinia")
	}

	// Verify '#' hole at (2,3) was skipped and bridged by roads.
	holeID, _ := world.RCToProvince(2, 3)
	if _, exists := w.Get(holeID); exists {
		t.Errorf("expected '#' hole %s not to exist", holeID)
	}
	if len(w.ByKind(model.KindRoad)) == 0 {
		t.Errorf("expected hole-bridging roads to be created")
	}

	// Verify '*' at (2,2) received a named city.
	cityProv, _ := world.RCToProvince(2, 2)
	if w.CityHere(cityProv) == 0 {
		t.Errorf("expected city at '*' marker province %s", cityProv)
	}
}
