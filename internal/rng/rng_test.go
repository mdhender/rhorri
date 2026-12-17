// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package rng

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDeterminismAndStateContinuation(t *testing.T) {
	a := New(42, 99)
	b := New(42, 99)

	for i := 0; i < 25; i++ {
		va := a.Uint64()
		vb := b.Uint64()
		if va != vb {
			t.Fatalf("draw %d diverged: %d != %d", i, va, vb)
		}
	}

	// Save state mid-stream via JSON and resume into c.
	data, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var c RNG
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	for i := 0; i < 50; i++ {
		va := a.Uint64()
		vc := c.Uint64()
		if va != vc {
			t.Fatalf("post-restore draw %d diverged: %d != %d", i, va, vc)
		}
	}
}

func TestRange(t *testing.T) {
	g := New(1, 2)

	// Degenerate single-value range.
	v, err := g.Range(7, 7)
	if err != nil || v != 7 {
		t.Fatalf("Range(7, 7) = (%d, %v), want (7, nil)", v, err)
	}

	// Inclusive bounds including negative numbers.
	seen := make(map[int]bool)
	for i := 0; i < 200; i++ {
		v, err := g.Range(-2, 2)
		if err != nil {
			t.Fatalf("Range(-2, 2) error: %v", err)
		}
		if v < -2 || v > 2 {
			t.Fatalf("Range(-2, 2) out of bounds: %d", v)
		}
		seen[v] = true
	}
	for want := -2; want <= 2; want++ {
		if !seen[want] {
			t.Errorf("Range(-2, 2) never produced %d in 200 draws", want)
		}
	}

	// INTENT: lib/prng.c:rnd() uses a legacy drand48 formula when high < low;
	// Range returns an error instead.
	if _, err := g.Range(10, 5); err == nil {
		t.Fatalf("Range(10, 5) expected error, got nil")
	}
}

func TestChanceAndPick(t *testing.T) {
	g := New(7, 13)

	if g.Chance(0) || g.Chance(-10) {
		t.Fatalf("Chance(<=0) must be false")
	}
	if !g.Chance(100) || !g.Chance(150) {
		t.Fatalf("Chance(>=100) must be true")
	}

	if _, ok := Pick(g, []string(nil)); ok {
		t.Fatalf("Pick on empty slice must return false")
	}
	elem, ok := Pick(g, []string{"north", "south", "east", "west"})
	if !ok || elem == "" {
		t.Fatalf("Pick returned (%q, %v)", elem, ok)
	}
}

func TestFromStateInvalid(t *testing.T) {
	for _, bad := range []string{"", "not-hex", "deadbeef"} {
		if _, err := FromState(bad); err == nil {
			t.Errorf("FromState(%q) expected error, got nil", bad)
		}
	}
}

func TestFixedClock(t *testing.T) {
	ts := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	var clk Clock = FixedClock{T: ts}
	if !clk.Now().Equal(ts) {
		t.Fatalf("FixedClock.Now() = %v, want %v", clk.Now(), ts)
	}
}
