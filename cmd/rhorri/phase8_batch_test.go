// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rhorri/internal/game"
	"rhorri/internal/model"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

// TestPhase8FormAndOathOnDefaultWorld connects the first Phase 8 batch:
// a world from CLI defaults (#62), two factions that each FORM a noble from
// their reported unformed IDs (#64) with orders for it submitted the same
// turn, which then takes an OATH (#65), and Noble Points that follow the
// yearly schedule (#63). The CLI saves and reloads between submitting orders
// and running turns; the result must match an in-memory run byte for byte (Refs #62, #63, #64, #65).
func TestPhase8FormAndOathOnDefaultWorld(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "world")
	cli := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		if code := run(context.Background(), args, &out, &errBuf); code != 0 {
			t.Fatalf("%v exit %d: %s", args, code, errBuf.String())
		}
		return out.String()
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

	cli("mapgen", "--store", dir)
	cli("add-player", "--store", dir, "--name", "Atreides", "--nation", "Imperial Empire")
	cli("add-player", "--store", dir, "--name", "Harkonnen", "--nation", "Mandor")

	w0 := load()
	type faction struct {
		pl, noble *model.Entity
		np        int
	}
	var fs []faction
	for _, pl := range w0.ByKind(model.KindPlayer) {
		if pl.Subkind == model.SubPlayerRegular {
			n, _ := w0.Get(pl.Player.Units[0])
			if c, _ := w0.Get(w0.Subloc(n.ID)); c.Subkind != model.SubCity {
				t.Fatalf("%s starts outside a city", pl.Name)
			}
			fs = append(fs, faction{pl, n, pl.Player.NoblePoints})
		}
	}
	if len(fs) != 2 {
		t.Fatalf("%d regular factions, want 2", len(fs))
	}

	orderDir := t.TempDir()
	for i, f := range fs {
		rep := cli("report", "--store", dir, "--player", f.pl.ID.Code())
		if !strings.Contains(rep, "The next five nobles formed will be: ") {
			t.Fatalf("%s report lacks unformed IDs:\n%s", f.pl.Name, rep)
		}
		u := f.pl.Player.Unformed[0]
		path := filepath.Join(orderDir, fmt.Sprintf("o%d.txt", i))
		text := fmt.Sprintf("begin %s\nunit %s\nform %s \"Heir\"\nunit %s\noath 1\nend\n", f.pl.ID.Code(), f.noble.ID.Code(), u.Code(), u.Code())
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		cli("eat-orders", "--store", dir, "--orders", path)
	}

	// add-player starts every faction in the Faery city, where elves kill
	// them in turn 3 (see #81), so check the results after turn 2.
	w0 = load()
	cli("run-turn", "--store", dir, "--turns", "2")
	w := load()
	for _, f := range fs {
		heirID := f.pl.Player.Unformed[0]
		heir, ok := w.Get(heirID)
		if !ok || heir.Kind != model.KindChar || w.Player(heirID) != f.pl.ID || heir.Name != "Heir" {
			t.Fatalf("%s: heir %s not formed", f.pl.Name, heirID)
		}
		if heir.Char.LoyaltyKind != model.LoyOath || heir.Char.LoyaltyRate != 1 {
			t.Fatalf("%s heir loyalty %s-%d, want oath-1", f.pl.Name, heir.Char.LoyaltyKind, heir.Char.LoyaltyRate)
		}
		pe, _ := w.Get(f.pl.ID)
		// FORM and OATH cost one NP each; the first yearly NP comes at turn 7.
		if got, want := pe.Player.NoblePoints, f.np-2; got != want {
			t.Fatalf("%s NP = %d, want %d", f.pl.Name, got, want)
		}
		if len(pe.Player.Unformed) != world.MaxUnformed {
			t.Fatalf("%s holds %d unformed IDs", f.pl.Name, len(pe.Player.Unformed))
		}
	}

	eng, err := game.NewEngine(w0, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := eng.RunTurn(); err != nil {
			t.Fatal(err)
		}
	}
	memDir := filepath.Join(t.TempDir(), "memory")
	if err := store.Save(memDir, w0); err != nil {
		t.Fatal(err)
	}
	assertDirsByteIdentical(t, dir, memDir)
}
