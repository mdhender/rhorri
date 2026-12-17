// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package rng

import "time"

// Clock provides wall-clock time when needed (e.g. report mastheads).
// Game simulation logic must never call time.Now() directly.
type Clock interface {
	Now() time.Time
}

// FixedClock always returns a constant timestamp for deterministic tests.
type FixedClock struct {
	T time.Time
}

// Now returns the fixed timestamp.
func (c FixedClock) Now() time.Time {
	return c.T
}

// RealClock returns the current system wall-clock time.
type RealClock struct{}

// Now returns time.Now().
func (RealClock) Now() time.Time {
	return time.Now()
}
