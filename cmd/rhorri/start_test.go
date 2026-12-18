// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

// TestCLIStartingCities adds a faction of each nation to worlds built with
// CLI defaults and runs idle turns past turn 3. Each starts in its own
// nation's capital, never on Faery, Hades or the Cloudlands; a requested
// city the nation does not control is ignored; and every faction's noble is
// alive at the end
// (olympia/add.c:pick_starting_city; Refs #85).
func TestCLIStartingCities(t *testing.T) {
	for _, seed := range []int{1, 2, 3} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "world")
			cli := func(args ...string) {
				t.Helper()
				var out, errBuf bytes.Buffer
				if code := run(context.Background(), args, &out, &errBuf); code != 0 {
					t.Fatalf("%v exit %d: %s", args, code, errBuf.String())
				}
			}
			load := func() *world.World {
				t.Helper()
				w, err := store.Load(dir)
				if err != nil {
					t.Fatal(err)
				}
				if diags := world.Check(w); len(diags) > 0 {
					t.Fatalf("world.Check: %v", diags)
				}
				return w
			}
			cli("mapgen", "--store", dir, "--seed", fmt.Sprint(seed))
			w := load()
			var faery model.Entity
			for _, c := range w.BySubkind(model.SubCity) {
				if w.Region(c.ID) == w.System.FaeryRegion {
					faery = *c
					break
				}
			}
			if faery.ID == 0 {
				t.Fatal("no Faery city to request")
			}
			cli("add-player", "--store", dir, "--name", "Atreides", "--nation", "Imperial Empire")
			cli("add-player", "--store", dir, "--name", "Harkonnen", "--nation", "Mandor", "--city", faery.ID.Code())
			cli("add-player", "--store", dir, "--name", "Fremen", "--nation", "Pen", "--city", "random")

			w = load()
			var nobles []model.Entity
			capitals := map[id.EntityID]bool{}
			for _, pl := range w.ByKind(model.KindPlayer) {
				if pl.Subkind != model.SubPlayerRegular {
					continue
				}
				n, _ := w.Get(pl.Player.Units[0])
				city, _ := w.Get(w.Subloc(n.ID))
				capital := w.NationDef(pl.Player.Nation).Capital
				if city.ID != capital || city.Subkind != model.SubCity || w.OnSpecialPlane(city.ID) {
					t.Fatalf("%s starts in %s %s, want its capital %s", pl.Name, city.Name, city.ID, capital)
				}
				capitals[capital] = true
				nobles = append(nobles, *n)
			}
			if len(capitals) != 3 {
				t.Fatalf("%d distinct capitals, want 3", len(capitals))
			}
			if len(nobles) != 3 {
				t.Fatalf("%d factions, want 3", len(nobles))
			}
			for range 4 {
				cli("run-turn", "--store", dir)
				w = load()
			}
			for _, n := range nobles {
				if e, ok := w.Get(n.ID); !ok || e.Kind != model.KindChar || e.Char.Health <= 0 {
					t.Fatalf("%s [%s] did not survive four turns", n.Name, n.ID)
				}
			}
		})
	}
}
