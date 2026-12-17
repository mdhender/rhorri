// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rhorri"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

func TestCLIVersion(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run(context.Background(), []string{"version"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, errBuf.String())
	}
	want := "rhorri " + rhorri.Version().String()
	if !strings.Contains(out.String(), want) {
		t.Fatalf("stdout = %q, want substring %q", out.String(), want)
	}
}

func TestCLICheckValidAndInvalid(t *testing.T) {
	dir := t.TempDir()
	w := world.New(1, 2)
	if err := w.Add(&model.Entity{
		ID:      id.EntityID(500),
		Kind:    model.KindLoc,
		Subkind: model.SubRegion,
		Name:    "Provinia",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(dir, w); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	code := run(context.Background(), []string{"check", "--store", dir}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("valid check exit code = %d, stderr = %q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "ok (1 entities)") {
		t.Fatalf("stdout = %q, want ok (1 entities)", out.String())
	}

	// Add a character with no location so check fails.
	if err := w.Add(&model.Entity{
		ID:   id.MinLuckyChar,
		Kind: model.KindChar,
		Name: "Lost Noble",
		Char: &model.Character{},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(dir, w); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errBuf.Reset()
	code = run(context.Background(), []string{"check", "--store", dir}, &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected non-zero exit code on invalid world")
	}
	if !strings.Contains(errBuf.String(), "containment.nowhere") {
		t.Fatalf("stderr = %q, want containment.nowhere", errBuf.String())
	}
}

func TestCLICheckMissingFlagAndNoSubcommand(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run(context.Background(), []string{"check"}, &out, &errBuf); code == 0 {
		t.Fatal("expected non-zero exit when --store is omitted")
	}

	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), nil, &out, &errBuf); code == 0 {
		t.Fatal("expected non-zero exit when no subcommand is provided")
	}
}

func TestCLIMapgenDeterminismAndCheck(t *testing.T) {
	dir1 := filepath.Join(t.TempDir(), "world1")
	dir2 := filepath.Join(t.TempDir(), "world2")
	dir3 := filepath.Join(t.TempDir(), "world3")

	args := func(dir string) []string {
		return []string{
			"mapgen",
			"--store", dir,
			"--seed", "12345",
			"--width", "16",
			"--height", "16",
			"--islands", "3",
			"--island-size", "20",
			"--border", "1",
			"--shelf", "1",
		}
	}

	var out, errBuf bytes.Buffer
	if code := run(context.Background(), args(dir1), &out, &errBuf); code != 0 {
		t.Fatalf("mapgen dir1 exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "generated world") {
		t.Fatalf("unexpected stdout: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), args(dir2), &out, &errBuf); code != 0 {
		t.Fatalf("mapgen dir2 exit %d: %s", code, errBuf.String())
	}

	// Verify rhorri check passes on the generated store.
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"check", "--store", dir1}, &out, &errBuf); code != 0 {
		t.Fatalf("check dir1 exit %d: %s", code, errBuf.String())
	}
	if !strings.HasPrefix(out.String(), "ok (") {
		t.Fatalf("unexpected check stdout: %q", out.String())
	}

	// Verify two runs with the same seed produce byte-identical store directories.
	assertDirsByteIdentical(t, dir1, dir2)

	// Verify save -> reload -> save produces byte-identical files and preserves PCG stream.
	w1, err := store.Load(dir1)
	if err != nil {
		t.Fatalf("store.Load(dir1): %v", err)
	}
	if err := store.Save(dir3, w1); err != nil {
		t.Fatalf("store.Save(dir3): %v", err)
	}
	assertDirsByteIdentical(t, dir1, dir3)

	w2, err := store.Load(dir3)
	if err != nil {
		t.Fatalf("store.Load(dir3): %v", err)
	}
	for i := range 5 {
		if a, b := w1.System.RNG.Uint64(), w2.System.RNG.Uint64(); a != b {
			t.Fatalf("RNG draw %d diverged after reload: %d vs %d", i, a, b)
		}
	}
}

func assertDirsByteIdentical(t *testing.T, dirA, dirB string) {
	t.Helper()
	entriesA, err := os.ReadDir(dirA)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dirA, err)
	}
	entriesB, err := os.ReadDir(dirB)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dirB, err)
	}
	var namesA, namesB []string
	for _, e := range entriesA {
		namesA = append(namesA, e.Name())
	}
	for _, e := range entriesB {
		namesB = append(namesB, e.Name())
	}
	if !slices.Equal(namesA, namesB) {
		t.Fatalf("file lists differ: %v vs %v", namesA, namesB)
	}
	for _, name := range namesA {
		a, err := os.ReadFile(filepath.Join(dirA, name))
		if err != nil {
			t.Fatalf("read %s/%s: %v", dirA, name, err)
		}
		b, err := os.ReadFile(filepath.Join(dirB, name))
		if err != nil {
			t.Fatalf("read %s/%s: %v", dirB, name, err)
		}
		if !bytes.Equal(a, b) {
			t.Fatalf("file %s differs between %s and %s", name, dirA, dirB)
		}
	}
}
