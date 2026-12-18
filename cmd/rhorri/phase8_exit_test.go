// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rhorri/internal/game"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/report"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

// TestPhase8ExitCheck is the Phase 8 exit check (PORTING.md): on a world
// built with CLI defaults, two factions use submitted orders to form a
// second noble each, coordinate units with WAIT STACK and a cross-faction
// WAIT FLAG, and walk from their own capitals to a neighbouring province,
// where one of them discovers a hidden site with EXPLORE. The walk and the
// discovery finish in turn 1; the CLI saves and reloads the store between
// every turn, in the middle of the eight-order search that follows;
// the store and both reports must match an uninterrupted in-memory run byte
// for byte, and only the explorer's faction may know the site (Refs #85).
func TestPhase8ExitCheck(t *testing.T) {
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
	var pls []*model.Entity
	for _, pl := range w0.ByKind(model.KindPlayer) {
		if pl.Subkind == model.SubPlayerRegular {
			pls = append(pls, pl)
		}
	}
	if len(pls) != 2 {
		t.Fatalf("%d factions, want 2", len(pls))
	}
	a, b := pls[0], pls[1]
	lordA, lordB := a.Player.Units[0], b.Player.Units[0]
	heirA, heirB := a.Player.Unformed[0], b.Player.Unformed[0]
	npA, npB := a.Player.NoblePoints, b.Player.NoblePoints

	// Each lord's goal: the first hidden inner location in a province beside
	// its capital, nearest first.
	goal := func(pl, lord id.EntityID) (model.Direction, id.EntityID, id.EntityID) {
		prov := w0.Province(lord)
		exits := w0.ExitsFromLocNSEW(pl, prov)
		slices.SortStableFunc(exits, func(x, y world.ExitView) int { return x.Distance - y.Distance })
		for _, ex := range exits {
			for _, in := range w0.ExitsFromLoc(pl, ex.Destination) {
				if in.Hidden && in.Direction == model.DirIn {
					return ex.Direction, ex.Destination, in.Destination
				}
			}
		}
		t.Fatalf("no hidden site beside %s", prov)
		return 0, 0, 0
	}
	dirA, targetA, site := goal(a.ID, lordA)
	dirB, targetB, _ := goal(b.ID, lordB)

	orderDir := t.TempDir()
	submit := func(name, text string) {
		t.Helper()
		path := filepath.Join(orderDir, name)
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		cli("eat-orders", "--store", dir, "--orders", path)
	}
	explores := strings.Repeat("explore\n", 8)
	submit("a.txt", fmt.Sprintf(`begin %s
unit %s
form %s "Heir"
wait flag ready %s
exit
move %s
%sunit %s
flag ready
end
`, a.ID, lordA, heirA, heirA, dirA, explores, heirA))
	submit("b.txt", fmt.Sprintf(`begin %s
unit %s
form %s "Ward"
wait flag ready %s
exit
move %s
end
`, b.ID, lordB, heirB, heirA, dirB))

	const turns = 4
	w0 = load()
	for range turns {
		cli("run-turn", "--store", dir)
		load()
	}
	w := load()
	// Both factions formed a noble, which FORM stacks under its lord, and
	// both lords left once A's new noble raised its flag.
	for _, c := range []struct {
		pl                 *model.Entity
		heir, lord, target id.EntityID
		np                 int
	}{{a, heirA, lordA, targetA, npA}, {b, heirB, lordB, targetB, npB}} {
		if e, ok := w.Get(c.heir); !ok || e.Kind != model.KindChar || w.Player(c.heir) != c.pl.ID {
			t.Fatalf("%s: noble %s not formed", c.pl.Name, c.heir)
		}
		pe, _ := w.Get(c.pl.ID)
		if pe.Player.NoblePoints != c.np-1 {
			t.Fatalf("%s NP = %d, want %d", c.pl.Name, pe.Player.NoblePoints, c.np-1)
		}
		if w.Province(c.lord) != c.target {
			t.Fatalf("%s lord in %s, want %s", c.pl.Name, w.Province(c.lord), c.target)
		}
	}
	if w.StackParent(heirA) != lordA || w.StackParent(heirB) != lordB {
		t.Fatalf("heirs under %s and %s", w.StackParent(heirA), w.StackParent(heirB))
	}
	for _, c := range []struct {
		lord   id.EntityID
		signal string
	}{{lordA, "Heir"}, {lordB, "Heir"}} {
		var got []string
		for _, ev := range w.Events {
			if ev.Actor == c.lord && ev.Code == "wait_done" {
				got = append(got, ev.Message)
			}
		}
		if len(got) != 1 || !strings.Contains(got[0], c.signal+" "+heirA.Bracketed()+" signaled 'ready'") {
			t.Fatalf("%s waits: %q", c.lord, got)
		}
	}

	// Only A knows the site, and only A's report shows it.
	if !w.IsKnown(a.ID, site) || w.IsKnown(b.ID, site) {
		t.Fatalf("site known: A %v, B %v; want true, false", w.IsKnown(a.ID, site), w.IsKnown(b.ID, site))
	}
	siteLine := " " + site.Bracketed() + " ("
	if rep := cli("report", "--store", dir, "--player", a.ID.Code()); !strings.Contains(rep, siteLine) {
		t.Fatalf("A's report lacks the site %s:\n%s", site, rep)
	}
	if rep := cli("report", "--store", dir, "--player", b.ID.Code()); strings.Contains(rep, siteLine) {
		t.Fatalf("B's report shows the site %s:\n%s", site, rep)
	}

	// The same turns without saving and reloading give the same store:
	// knowledge, balances and the RNG state.
	eng, err := game.NewEngine(w0, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range turns {
		if err := eng.RunTurn(); err != nil {
			t.Fatal(err)
		}
	}
	memDir := filepath.Join(t.TempDir(), "memory")
	if err := store.Save(memDir, w0); err != nil {
		t.Fatal(err)
	}
	assertDirsByteIdentical(t, dir, memDir)
	for _, pl := range []id.EntityID{a.ID, b.ID} {
		mem, err := report.RenderPlayerReport(w0, pl, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := cli("report", "--store", dir, "--player", pl.Code()); got != mem {
			t.Fatalf("%s's report differs after reloads", pl)
		}
	}
	for _, pl := range []id.EntityID{a.ID, b.ID} {
		cp, _ := w.Get(pl)
		mp, _ := w0.Get(pl)
		if !slices.Equal(cp.Player.Known, mp.Player.Known) || cp.Player.NoblePoints != mp.Player.NoblePoints {
			t.Fatalf("%s knowledge or NP differ after reloads", pl)
		}
	}
}
