// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package game wires the simulation engine together with all registered
// subsystems (core sim, combat, and future skills/NPC packages) without
// introducing circular imports between internal/sim and subsystem packages.
package game

import (
	"rhorri/internal/catalog"
	"rhorri/internal/combat"
	"rhorri/internal/npc"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

// Option customizes a newly created simulation Engine.
type Option func(*sim.Engine)

// NewEngine creates a sim.Engine bound to w and cat and attaches all
// built-in game subsystems. Additional subsystem registrars or test hooks may
// be passed via opts.
func NewEngine(w *world.World, cat *catalog.Catalog, opts ...Option) (*sim.Engine, error) {
	eng, err := sim.New(w, cat)
	if err != nil {
		return nil, err
	}
	combat.Register(eng)
	skills.Register(eng)
	npc.Register(eng)
	for _, opt := range opts {
		if opt != nil {
			opt(eng)
		}
	}
	return eng, nil
}
