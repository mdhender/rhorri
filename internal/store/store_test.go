// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

func TestSaveReloadDeterminismAndRNGContinuation(t *testing.T) {
	dir1 := filepath.Join(t.TempDir(), "save1")
	dir2 := filepath.Join(t.TempDir(), "save2")

	w := world.New(123, 456)
	w.System.Clock = model.GameTime{Turn: 3, Day: 12, DaysSinceEpoch: 72}

	prov := &model.Entity{
		ID:      id.MinProvince,
		Kind:    model.KindLoc,
		Subkind: model.SubPlain,
		Name:    "Drassa Plain",
		Here:    []id.EntityID{id.MinLuckyChar},
		Loc:     &model.Location{Exits: [4]id.EntityID{0, id.MinProvince + 1, 0, 0}},
	}
	pl := &model.Entity{
		ID:      id.MinPlayer,
		Kind:    model.KindPlayer,
		Subkind: model.SubPlayerRegular,
		Name:    "House Stark",
		Player: &model.Player{
			NoblePoints: 10,
			Units:       []id.EntityID{id.MinLuckyChar},
		},
	}
	ch := &model.Entity{
		ID:    id.MinLuckyChar,
		Kind:  model.KindChar,
		Name:  "Eddard",
		Where: id.MinProvince,
		Items: []model.ItemEntry{{Item: 1, Qty: 250}},
		Char:  &model.Character{Health: 100, Lord: id.MinPlayer, LoyaltyKind: model.LoyOath, LoyaltyRate: 2},
	}

	for _, e := range []*model.Entity{prov, pl, ch} {
		if err := w.Add(e); err != nil {
			t.Fatalf("Add %s failed: %v", e.ID, err)
		}
	}
	w.Emit(model.Event{
		Category: model.EventGeneral,
		Code:     "turn.start",
		Actor:    ch.ID,
		Message:  "Turn started.",
	})

	// Advance RNG a few draws before saving.
	for i := 0; i < 5; i++ {
		_ = w.System.RNG.Uint64()
	}

	if err := Save(dir1, w); err != nil {
		t.Fatalf("Save dir1 failed: %v", err)
	}

	reloaded, err := Load(dir1)
	if err != nil {
		t.Fatalf("Load dir1 failed: %v", err)
	}

	// Save reloaded world to dir2 and verify every file is byte-identical.
	if err := Save(dir2, reloaded); err != nil {
		t.Fatalf("Save dir2 failed: %v", err)
	}

	entries1, err := os.ReadDir(dir1)
	if err != nil {
		t.Fatalf("ReadDir dir1: %v", err)
	}
	entries2, err := os.ReadDir(dir2)
	if err != nil {
		t.Fatalf("ReadDir dir2: %v", err)
	}
	if len(entries1) != len(entries2) {
		t.Fatalf("file count mismatch: %d vs %d", len(entries1), len(entries2))
	}
	for i := range entries1 {
		if entries1[i].Name() != entries2[i].Name() {
			t.Fatalf("file name mismatch: %s vs %s", entries1[i].Name(), entries2[i].Name())
		}
		b1, err := os.ReadFile(filepath.Join(dir1, entries1[i].Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entries1[i].Name(), err)
		}
		b2, err := os.ReadFile(filepath.Join(dir2, entries2[i].Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entries2[i].Name(), err)
		}
		if !bytes.Equal(b1, b2) {
			t.Fatalf("file %s not byte-identical across save -> reload -> save", entries1[i].Name())
		}
	}

	// Verify exact RNG stream continuation after reload.
	for i := 0; i < 20; i++ {
		if w.System.RNG.Uint64() != reloaded.System.RNG.Uint64() {
			t.Fatalf("RNG diverged at draw %d after reload", i)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	// Missing directory.
	if _, err := Load(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected error for missing store directory")
	}

	// Unsupported schema version.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, systemFileName), []byte(`{"schema_version":999}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("expected error for unsupported schema version")
	}

	// Corrupt JSON.
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, systemFileName), []byte(`{bad json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir2); err == nil {
		t.Fatal("expected error for corrupt JSON")
	}
}
