// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"slices"
	"testing"

	"rhorri/internal/model"
	"rhorri/internal/world"
)

func TestCreateSpecialPlanes(t *testing.T) {
	w := world.New(42, 99)
	g, err := GenerateGrid(w.System.RNG, 14, 14, 3, IslandOptions{Border: 1, Shelf: 1, TargetSize: 18})
	if err != nil {
		t.Fatalf("GenerateGrid: %v", err)
	}
	if err := BuildOverworld(w, g, OverworldOptions{}); err != nil {
		t.Fatalf("BuildOverworld: %v", err)
	}
	if err := CreateSpecialPlanes(w); err != nil {
		t.Fatalf("CreateSpecialPlanes: %v", err)
	}

	if diags := world.Check(w); len(diags) != 0 {
		t.Fatalf("world.Check failed with %d diagnostics: %v", len(diags), diags[0])
	}

	// Faery checks: 11x11 = 121 provinces, player 204, Faery cities & hills.
	faeryReg, ok := w.Get(w.System.FaeryRegion)
	if !ok || faeryReg.Name != "Faery" {
		t.Fatalf("missing Faery region")
	}
	if len(faeryReg.Here) != 121 {
		t.Errorf("Faery province count = %d, want 121", len(faeryReg.Here))
	}
	if w.System.FaeryPlayer != faeryPlayerID {
		t.Errorf("FaeryPlayer = %s, want %s", w.System.FaeryPlayer, faeryPlayerID)
	}
	if len(w.BySubkind(model.SubFaeryHill)) == 0 {
		t.Errorf("expected Faery hills linked to land regions")
	}

	// Hades checks: 7x7 = 49 provinces, player 205, Pit of Hades, City of the Dead teaching Necromancy.
	hadesReg, ok := w.Get(w.System.HadesRegion)
	if !ok || hadesReg.Name != "Hades" {
		t.Fatalf("missing Hades region")
	}
	if len(hadesReg.Here) != 49 {
		t.Errorf("Hades province count = %d, want 49", len(hadesReg.Here))
	}
	pit, ok := w.Get(w.System.HadesPit)
	if !ok || pit.Subkind != model.SubHadesPit {
		t.Fatalf("missing Pit of Hades")
	}
	deadCity, ok := w.Get(pit.Where)
	if !ok || deadCity.Name != "City of the Dead" || !slices.Contains(deadCity.Subloc.Teaches, skillNecromancyID) {
		t.Errorf("City of the Dead missing Necromancy teaching")
	}

	// Cloudlands checks: 5x5 = 25 provinces, Nimbus/Aerovia/Stratos, UP/DOWN mountain link.
	cloudReg, ok := w.Get(w.System.CloudRegion)
	if !ok || cloudReg.Name != "Cloudlands" {
		t.Fatalf("missing Cloudlands region")
	}
	if len(cloudReg.Here) != 25 {
		t.Errorf("Cloudlands province count = %d, want 25", len(cloudReg.Here))
	}
	foundCloudCities := map[string]bool{}
	for _, c := range w.BySubkind(model.SubCity) {
		if w.Region(c.ID) == w.System.CloudRegion {
			foundCloudCities[c.Name] = true
		}
	}
	for _, want := range []string{"Nimbus", "Aerovia", "Stratos"} {
		if !foundCloudCities[want] {
			t.Errorf("missing Cloudlands city %q", want)
		}
	}
}
