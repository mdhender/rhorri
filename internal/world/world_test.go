// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

func TestWorldAddGetAllocOrder(t *testing.T) {
	w := New(10, 20)

	if err := w.Add(&model.Entity{ID: id.MinProvince, Kind: model.KindLoc, Subkind: model.SubPlain, Name: "Plain"}); err != nil {
		t.Fatalf("Add province failed: %v", err)
	}
	if err := w.Add(&model.Entity{ID: id.MinProvince, Kind: model.KindLoc}); err == nil {
		t.Fatal("expected error on duplicate entity ID")
	}

	pl, err := w.Alloc(model.KindPlayer, model.SubPlayerRegular, false)
	if err != nil {
		t.Fatalf("Alloc player failed: %v", err)
	}
	if pl.ID < id.MinPlayer || pl.ID > id.MaxPlayer {
		t.Fatalf("player ID %d outside player range", pl.ID)
	}

	ch, err := w.Alloc(model.KindChar, model.SubNone, true)
	if err != nil {
		t.Fatalf("Alloc prime char failed: %v", err)
	}
	if ch.ID < id.MinLuckyChar || ch.ID > id.MaxLuckyChar {
		t.Fatalf("prime char ID %d outside lucky char range", ch.ID)
	}

	ids := w.IDs()
	if len(ids) != 3 {
		t.Fatalf("len(IDs) = %d, want 3", len(ids))
	}
	for i := 1; i < len(ids); i++ {
		if ids[i-1] >= ids[i] {
			t.Fatalf("IDs not sorted: %v", ids)
		}
	}

	if got := len(w.ByKind(model.KindLoc)); got != 1 {
		t.Fatalf("ByKind(KindLoc) = %d, want 1", got)
	}
}
