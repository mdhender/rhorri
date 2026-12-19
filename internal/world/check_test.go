// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"slices"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

func buildValidWorld(t *testing.T) *World {
	t.Helper()
	w := New(1, 2)

	region := &model.Entity{
		ID:      id.EntityID(500),
		Kind:    model.KindLoc,
		Subkind: model.SubRegion,
		Name:    "Provinia",
		Here:    []id.EntityID{id.MinProvince},
	}
	prov := &model.Entity{
		ID:      id.MinProvince,
		Kind:    model.KindLoc,
		Subkind: model.SubPlain,
		Name:    "Plain",
		Where:   region.ID,
		Here:    []id.EntityID{id.MinLuckyChar},
		Loc:     &model.Location{},
	}
	pl := &model.Entity{
		ID:      id.MinPlayer,
		Kind:    model.KindPlayer,
		Subkind: model.SubPlayerRegular,
		Name:    "Player One",
		Player:  &model.Player{Units: []id.EntityID{id.MinLuckyChar}},
	}
	ch := &model.Entity{
		ID:    id.MinLuckyChar,
		Kind:  model.KindChar,
		Name:  "Noble One",
		Where: prov.ID,
		Items: []model.ItemEntry{{Item: 1, Qty: 100}},
		Char:  &model.Character{Lord: pl.ID, Health: 100},
	}

	for _, e := range []*model.Entity{region, prov, pl, ch} {
		if err := w.Add(e); err != nil {
			t.Fatalf("Add %s: %v", e.ID, err)
		}
	}
	return w
}

func TestCheckValidWorld(t *testing.T) {
	w := buildValidWorld(t)
	if diags := Check(w); len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics on valid world, got %v", diags)
	}
}

func TestCheckDetectsCorruption(t *testing.T) {
	hasCode := func(diags []Diagnostic, code string) bool {
		return slices.ContainsFunc(diags, func(d Diagnostic) bool { return d.Code == code })
	}

	t.Run("dangling_where", func(t *testing.T) {
		w := buildValidWorld(t)
		ch, _ := w.Get(id.MinLuckyChar)
		ch.Where = id.MinProvince + 99
		diags := Check(w)
		if !hasCode(diags, "containment.dangling_where") {
			t.Fatalf("expected containment.dangling_where, got %v", diags)
		}
	})

	t.Run("containment_cycle", func(t *testing.T) {
		w := buildValidWorld(t)
		reg, _ := w.Get(500)
		reg.Where = id.MinProvince
		diags := Check(w)
		if !hasCode(diags, "containment.cycle") {
			t.Fatalf("expected containment.cycle, got %v", diags)
		}
	})

	t.Run("unique_item", func(t *testing.T) {
		w := buildValidWorld(t)
		ring, err := w.CreateUniqueItem(id.MinLuckyChar, model.SubNone, "Ring")
		if err != nil {
			t.Fatal(err)
		}
		ring.Item.WhoHas = id.MinProvince
		if d := Check(w); !hasCode(d, "inventory.wrong_holder") || ring.Item.WhoHas != id.MinProvince {
			t.Errorf("expected a stale holder diagnostic without repair, got %v", d)
		}
		w.SubItem(id.MinLuckyChar, ring.ID, 1)
		if d := Check(w); !hasCode(d, "inventory.unique_count") {
			t.Errorf("missing ring: %v", d)
		}
		if err := w.AddItem(id.MinProvince, ring.ID, 2); err != nil {
			t.Fatal(err)
		}
		if d := Check(w); !hasCode(d, "inventory.unique_count") {
			t.Errorf("duplicate ring: %v", d)
		}
	})

	t.Run("negative_inventory", func(t *testing.T) {
		w := buildValidWorld(t)
		ch, _ := w.Get(id.MinLuckyChar)
		ch.Items[0].Qty = -5
		diags := Check(w)
		if !hasCode(diags, "inventory.negative_qty") {
			t.Fatalf("expected inventory.negative_qty, got %v", diags)
		}
	})

	t.Run("swear_mismatch", func(t *testing.T) {
		w := buildValidWorld(t)
		pl, _ := w.Get(id.MinPlayer)
		pl.Player.Units = nil
		diags := Check(w)
		if !hasCode(diags, "swear.missing_unit") {
			t.Fatalf("expected swear.missing_unit, got %v", diags)
		}
	})

	t.Run("dangling_exit_and_gate", func(t *testing.T) {
		w := buildValidWorld(t)
		prov, _ := w.Get(id.MinProvince)
		prov.Loc.Exits[0] = id.MinProvince + 1
		if err := w.Add(&model.Entity{
			ID:    id.MinRunoff,
			Kind:  model.KindGate,
			Where: prov.ID,
			Gate:  &model.Gate{ToLoc: id.MinProvince + 2},
		}); err != nil {
			t.Fatal(err)
		}
		prov.Here = append(prov.Here, id.MinRunoff)

		diags := Check(w)
		if !hasCode(diags, "loc.dangling_exit") || !hasCode(diags, "gate.dangling_dest") {
			t.Fatalf("expected loc.dangling_exit and gate.dangling_dest, got %v", diags)
		}
	})
}
