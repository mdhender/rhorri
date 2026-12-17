// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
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
