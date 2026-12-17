// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package report

import (
	"strings"
	"testing"

	"rhorri/internal/catalog"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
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
	pl := &model.Entity{ID: 20001, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Name: "House Valen", Player: &model.Player{NoblePoints: 3}}
	_ = w.Add(p0)
	_ = w.Add(p1)
	_ = w.Add(pl)
	_ = w.SetExit(p0.ID, model.DirEast, p1.ID)
	_ = w.SetExit(p1.ID, model.DirWest, p0.ID)

	u1, err := w.NewChar(model.SubNone, 0, p0.ID, 100, pl.ID, model.LoyOath, 2, "Arin")
	if err != nil {
		t.Fatalf("NewChar: %v", err)
	}
	_ = w.AddItem(u1.ID, sim.ItemGold, 200)

	sub := "begin " + pl.ID.Code() + "\nunit " + u1.ID.Code() + "\nrecruit 3\nmove e\nend\n"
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
	for _, want := range []string{"House Valen", "Turn 1", "Arin", "Darkwood", "Recruited 3 peasants", "Arrived at aa01"} {
		if !strings.Contains(out1, want) {
			t.Fatalf("report missing %q:\n%s", want, out1)
		}
	}
}
