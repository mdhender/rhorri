// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package report

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rhorri/internal/catalog"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

func TestRenderPlayerReport(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	w := world.New(7, 11)
	if gold := cat.Item(sim.ItemGold); gold != nil {
		cp := *gold
		_ = w.Add(&cp)
	}
	if peasant := cat.Item(sim.ItemPeasant); peasant != nil {
		cp := *peasant
		_ = w.Add(&cp)
	}

	p0 := &model.Entity{ID: 10000, Kind: model.KindLoc, Subkind: model.SubPlain, Name: "Greenfield", Loc: &model.Location{}}
	p1 := &model.Entity{ID: 10001, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Darkwood", Loc: &model.Location{}}
	city := &model.Entity{ID: 33520, Kind: model.KindLoc, Subkind: model.SubCity, Name: "Oakholm", Subloc: &model.Sublocation{}}
	pl := &model.Entity{ID: 20001, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Name: "House Valen", Player: &model.Player{NoblePoints: 3}}
	_ = w.Add(p0)
	_ = w.Add(p1)
	_ = w.Add(city)
	_ = w.Add(pl)
	_ = w.SetWhere(city.ID, p1.ID)
	_ = w.SetExit(p0.ID, model.DirEast, p1.ID)
	_ = w.SetExit(p1.ID, model.DirWest, p0.ID)

	u1, err := w.NewChar(model.SubNone, 0, p0.ID, 100, pl.ID, model.LoyOath, 2, "Arin")
	if err != nil {
		t.Fatalf("NewChar u1: %v", err)
	}
	u2, err := w.NewChar(model.SubNone, 0, p0.ID, 100, pl.ID, model.LoyOath, 1, "Bram")
	if err != nil {
		t.Fatalf("NewChar u2: %v", err)
	}
	_ = w.JoinStack(u2.ID, u1.ID)
	_ = w.AddItem(u1.ID, sim.ItemGold, 200)

	sub := "begin " + pl.ID.Code() + "\nunit " + u1.ID.Code() + "\nrecruit 3\nmove e\nwait day 30\nmove w\nmove e\nend\n"
	if _, err := orders.EatOrders(w, strings.NewReader(sub)); err != nil {
		t.Fatalf("EatOrders: %v", err)
	}
	eng, err := sim.New(w, cat)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}
	if err := eng.RunTurn(); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	// Snapshot store before and after rendering to verify zero world mutation.
	dirBefore := t.TempDir()
	dirAfter := t.TempDir()
	if err := store.Save(dirBefore, w); err != nil {
		t.Fatalf("store.Save before: %v", err)
	}

	out1, err := RenderPlayerReport(w, pl.ID, 1)
	if err != nil {
		t.Fatalf("RenderPlayerReport: %v", err)
	}
	out2, err := RenderPlayerReport(w, pl.ID, 1)
	if err != nil {
		t.Fatalf("RenderPlayerReport 2: %v", err)
	}
	if out1 != out2 {
		t.Fatalf("report output not deterministic")
	}
	if err := store.Save(dirAfter, w); err != nil {
		t.Fatalf("store.Save after: %v", err)
	}
	entries, err := os.ReadDir(dirBefore)
	if err != nil {
		t.Fatalf("ReadDir before: %v", err)
	}
	for _, entry := range entries {
		a, err := os.ReadFile(filepath.Join(dirBefore, entry.Name()))
		if err != nil {
			t.Fatalf("read before %s: %v", entry.Name(), err)
		}
		b, err := os.ReadFile(filepath.Join(dirAfter, entry.Name()))
		if err != nil {
			t.Fatalf("read after %s: %v", entry.Name(), err)
		}
		if !bytes.Equal(a, b) {
			t.Fatalf("RenderPlayerReport mutated world (%s differs)", entry.Name())
		}
	}

	for _, want := range []string{
		"House Valen",
		"Turn 1 — Fierce winds, Year 1",
		"Arin",
		"Bram",
		"Stacked under " + u1.ID.Bracketed(),
		"Darkwood",
		"Recruited 3 peasants",
		"Arrived at aa01",
		"Pending Orders:",
		"move e",
		"Sublocations:",
		"Oakholm",
		"Seen Here:",
	} {
		if !strings.Contains(out1, want) {
			t.Fatalf("report missing %q:\n%s", want, out1)
		}
	}
}
