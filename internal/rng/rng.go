// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package rng provides a deterministic PCG random number generator with
// serializable state and an injectable wall-clock interface.
//
// See lib/prng.c for the C engine's PRNG wrapper.
package rng

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
)

// RNG wraps a math/rand/v2 PCG stream so state can be persisted in the JSON
// store and resumed identically across save/reload boundaries.
type RNG struct {
	pcg *rand.PCG
	r   *rand.Rand
}

// New constructs a deterministic RNG seeded with (seed1, seed2).
func New(seed1, seed2 uint64) *RNG {
	pcg := rand.NewPCG(seed1, seed2)
	return &RNG{
		pcg: pcg,
		r:   rand.New(pcg),
	}
}

// FromState restores an RNG from a hex-encoded PCG binary state previously
// returned by State().
func FromState(hexState string) (*RNG, error) {
	raw, err := hex.DecodeString(hexState)
	if err != nil {
		return nil, fmt.Errorf("rng: decode state: %w", err)
	}
	var pcg rand.PCG
	if err := pcg.UnmarshalBinary(raw); err != nil {
		return nil, fmt.Errorf("rng: unmarshal PCG state: %w", err)
	}
	return &RNG{
		pcg: &pcg,
		r:   rand.New(&pcg),
	}, nil
}

// State returns the hex-encoded binary representation of the underlying PCG state.
func (g *RNG) State() (string, error) {
	if g == nil || g.pcg == nil {
		return "", fmt.Errorf("rng: nil RNG")
	}
	raw, err := g.pcg.MarshalBinary()
	if err != nil {
		return "", fmt.Errorf("rng: marshal PCG state: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

// MarshalJSON encodes the RNG state as a JSON string.
func (g *RNG) MarshalJSON() ([]byte, error) {
	s, err := g.State()
	if err != nil {
		return nil, err
	}
	return json.Marshal(s)
}

// UnmarshalJSON restores the RNG state from a JSON string.
func (g *RNG) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("rng: unmarshal JSON: %w", err)
	}
	restored, err := FromState(s)
	if err != nil {
		return err
	}
	*g = *restored
	return nil
}

// Uint64 returns a pseudo-random uint64 from the stream.
func (g *RNG) Uint64() uint64 {
	return g.r.Uint64()
}

// IntN returns a pseudo-random int in [0, n). Panics if n <= 0.
func (g *RNG) IntN(n int) int {
	return g.r.IntN(n)
}

// Range returns a pseudo-random integer in the inclusive interval [low, high].
//
// INTENT: lib/prng.c:rnd() computes a legacy drand48 fallback formula when
// high < low (e.g. rnd(0, len-1) on an empty list) instead of failing.
// Range returns an explicit error when high < low so callers cannot silently
// draw from an inverted or empty range.
func (g *RNG) Range(low, high int) (int, error) {
	if high < low {
		return 0, fmt.Errorf("rng: invalid range [%d, %d]", low, high)
	}
	if low == high {
		return low, nil
	}
	span := uint64(high) - uint64(low) + 1
	return int(uint64(low) + g.r.Uint64N(span)), nil
}

// Chance returns true with probability pct% (1..100). Values <= 0 always return
// false and values >= 100 always return true without consuming a draw.
func (g *RNG) Chance(pct int) bool {
	if pct <= 0 {
		return false
	}
	if pct >= 100 {
		return true
	}
	return g.r.IntN(100)+1 <= pct
}

// Perm returns a pseudo-random permutation of the integers in [0, n).
func (g *RNG) Perm(n int) []int {
	return g.r.Perm(n)
}

// Shuffle pseudo-randomizes the order of elements using swap.
func (g *RNG) Shuffle(n int, swap func(i, j int)) {
	g.r.Shuffle(n, swap)
}

// Pick selects a uniform random element from items. Returns the zero value and
// false if items is empty (without consuming a draw).
func Pick[T any](g *RNG, items []T) (T, bool) {
	var zero T
	if len(items) == 0 {
		return zero, false
	}
	return items[g.IntN(len(items))], true
}
