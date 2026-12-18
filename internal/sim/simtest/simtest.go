// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package simtest provides a typed Go fluent scenario builder for
// deterministic multi-turn tests paired with plain-text begin/unit/end order
// blocks. It is usable by internal/sim as well as external subsystem packages
// such as internal/combat, internal/skills, and internal/npc.
package simtest

import (
	"strings"
	"testing"

	"rhorri/internal/catalog"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Option configures the Scenario's sim.Engine (for example, registering
// external subsystems like combat.Register).
type Option func(*sim.Engine)

// Scenario is a typed Go fluent builder for deterministic multi-turn tests
// paired with plain-text begin/unit/end order blocks.
type Scenario struct {
	t      *testing.T
	World  *world.World
	Engine *sim.Engine
	Region id.EntityID
}

// New creates a fresh World with a root region and a simulation Engine,
// applying any optional subsystem registration functions.
func New(t *testing.T, seed1, seed2 uint64, opts ...Option) *Scenario {
	t.Helper()
	w := world.New(seed1, seed2)
	cat, err := catalog.Default()
	if err != nil {
		t.Fatalf("catalog.Default: %v", err)
	}
	w.Catalog = cat
	reg := &model.Entity{
		ID:      id.EntityID(1000),
		Kind:    model.KindLoc,
		Subkind: model.SubRegion,
		Name:    "Testland",
	}
	if err := w.Add(reg); err != nil {
		t.Fatalf("add region: %v", err)
	}
	eng, err := sim.New(w, cat)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}
	for _, opt := range opts {
		if opt != nil {
			opt(eng)
		}
	}
	return &Scenario{
		t:      t,
		World:  w,
		Engine: eng,
		Region: reg.ID,
	}
}

// FromWorld wraps an existing World (e.g. after store.Load) in a Scenario
// with a freshly wired simulation Engine.
func FromWorld(t *testing.T, w *world.World, opts ...Option) *Scenario {
	t.Helper()
	eng, err := sim.New(w, w.Catalog)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}
	for _, opt := range opts {
		if opt != nil {
			opt(eng)
		}
	}
	return &Scenario{
		t:      t,
		World:  w,
		Engine: eng,
	}
}

// AddProvince creates a province inside the scenario region.
func (s *Scenario) AddProvince(eid id.EntityID, sk model.Subkind, name string) *model.Entity {
	s.t.Helper()
	e := &model.Entity{
		ID:      eid,
		Kind:    model.KindLoc,
		Subkind: sk,
		Name:    name,
		Loc:     &model.Location{},
	}
	if err := s.World.Add(e); err != nil {
		s.t.Fatalf("AddProvince %s: %v", eid, err)
	}
	if err := s.World.SetWhere(e.ID, s.Region); err != nil {
		s.t.Fatalf("SetWhere province %s: %v", eid, err)
	}
	return e
}

// LinkProvinces connects two provinces bidirectionally along dir and dir.Opposite().
func (s *Scenario) LinkProvinces(a, b id.EntityID, dir model.Direction) *Scenario {
	s.t.Helper()
	ea, ok := s.World.Get(a)
	if !ok || ea.Loc == nil {
		s.t.Fatalf("LinkProvinces: %s missing Loc", a)
	}
	eb, ok := s.World.Get(b)
	if !ok || eb.Loc == nil {
		s.t.Fatalf("LinkProvinces: %s missing Loc", b)
	}
	setExit := func(loc *model.Location, d model.Direction, dest id.EntityID) {
		switch d {
		case model.DirNorth:
			loc.Exits[0] = dest
		case model.DirEast:
			loc.Exits[1] = dest
		case model.DirSouth:
			loc.Exits[2] = dest
		case model.DirWest:
			loc.Exits[3] = dest
		case model.DirUp:
			loc.Up = dest
		case model.DirDown:
			loc.Down = dest
		default:
			s.t.Fatalf("LinkProvinces: unsupported dir %s", d)
		}
	}
	setExit(ea.Loc, dir, b)
	setExit(eb.Loc, dir.Opposite(), a)
	return s
}

// AddSubloc creates a sublocation (city, grove, building, etc.) inside parent.
func (s *Scenario) AddSubloc(eid id.EntityID, sk model.Subkind, name string, parent id.EntityID) *model.Entity {
	s.t.Helper()
	e := &model.Entity{
		ID:      eid,
		Kind:    model.KindLoc,
		Subkind: sk,
		Name:    name,
		Subloc:  &model.Sublocation{},
	}
	if err := s.World.Add(e); err != nil {
		s.t.Fatalf("AddSubloc %s: %v", eid, err)
	}
	if err := s.World.SetWhere(e.ID, parent); err != nil {
		s.t.Fatalf("SetWhere subloc %s: %v", eid, err)
	}
	return e
}

// AddMineShafts links depth shafts below mine and shores the bottom in iron.
func (s *Scenario) AddMineShafts(mine *model.Entity, first id.EntityID, depth int) id.EntityID {
	s.t.Helper()
	mine.Loc = &model.Location{}
	up := mine.ID
	for i := range depth {
		shaft := s.AddSubloc(first+id.EntityID(i), model.SubMineShaft, "Shaft", mine.Where)
		shaft.Loc = &model.Location{Up: up}
		shaft.Subloc.HP = 100
		if err := s.World.SetExit(up, model.DirDown, shaft.ID); err != nil {
			s.t.Fatal(err)
		}
		up = shaft.ID
	}
	if got := sim.MineDepth(s.World, up); got != depth {
		s.t.Fatalf("MineDepth = %d, want %d", got, depth)
	}
	sim.EnsureMineInfo(s.World, mine.ID)[depth-1].Shoring = sim.ShoringIron
	return up
}

// AddShip creates a completed ship inside parent (province or ocean).
func (s *Scenario) AddShip(eid id.EntityID, sk model.Subkind, name string, parent id.EntityID, defense int) *model.Entity {
	s.t.Helper()
	e := &model.Entity{
		ID:      eid,
		Kind:    model.KindShip,
		Subkind: sk,
		Name:    name,
		Subloc: &model.Sublocation{
			Defense: defense,
			Ship: &model.Ship{
				Hulls: 2,
				Sails: 2,
			},
		},
	}
	if err := s.World.Add(e); err != nil {
		s.t.Fatalf("AddShip %s: %v", eid, err)
	}
	if err := s.World.SetWhere(e.ID, parent); err != nil {
		s.t.Fatalf("SetWhere ship %s: %v", eid, err)
	}
	return e
}

// AddPlayer creates a regular player entity.
func (s *Scenario) AddPlayer(eid id.EntityID, name string, nps int) *model.Entity {
	s.t.Helper()
	e := &model.Entity{
		ID:      eid,
		Kind:    model.KindPlayer,
		Subkind: model.SubPlayerRegular,
		Name:    name,
		Player: &model.Player{
			FullName:    name,
			NoblePoints: nps,
		},
	}
	if err := s.World.Add(e); err != nil {
		s.t.Fatalf("AddPlayer %s: %v", eid, err)
	}
	return e
}

// AddNoble creates a noble owned by playerID at locID.
func (s *Scenario) AddNoble(eid id.EntityID, playerID, locID id.EntityID, name string) *model.Entity {
	s.t.Helper()
	e := &model.Entity{
		ID:   eid,
		Kind: model.KindChar,
		Name: name,
		Char: &model.Character{
			Health:      100,
			BreakPoint:  50,
			LoyaltyKind: model.LoyOath,
			LoyaltyRate: 2,
			Attack:      60,
			Defense:     60,
		},
	}
	if err := s.World.Add(e); err != nil {
		s.t.Fatalf("AddNoble %s: %v", eid, err)
	}
	if err := s.World.SetWhere(e.ID, locID); err != nil {
		s.t.Fatalf("SetWhere noble %s: %v", eid, err)
	}
	if err := s.World.SetLord(e.ID, playerID); err != nil {
		s.t.Fatalf("SetLord noble %s: %v", eid, err)
	}
	s.World.TouchLoc(e.ID)
	return e
}

// Give adds qty of itemID to entID.
func (s *Scenario) Give(entID, itemID id.EntityID, qty int) *Scenario {
	s.t.Helper()
	if err := s.World.AddItem(entID, itemID, qty); err != nil {
		s.t.Fatalf("Give %s item %s: %v", entID, itemID, err)
	}
	return s
}

// Teach marks skillID as known by charID.
func (s *Scenario) Teach(charID, skillID id.EntityID) *Scenario {
	s.t.Helper()
	if err := s.World.SetSkill(charID, skillID, model.SkillKnown, 0); err != nil {
		s.t.Fatalf("Teach %s skill %s: %v", charID, skillID, err)
	}
	return s
}

// SubmitOrders feeds a plain-text begin/unit/end order block into the world.
func (s *Scenario) SubmitOrders(orderBlock string) *Scenario {
	s.t.Helper()
	if _, err := orders.EatOrders(s.World, strings.NewReader(orderBlock)); err != nil {
		s.t.Fatalf("EatOrders: %v", err)
	}
	return s
}

// RunTurn simulates a single 30-day turn and asserts world.Check passes.
func (s *Scenario) RunTurn() *Scenario {
	s.t.Helper()
	if err := s.Engine.RunTurn(); err != nil {
		s.t.Fatalf("RunTurn: %v", err)
	}
	if diags := world.Check(s.World); len(diags) > 0 {
		s.t.Fatalf("world.Check failed after turn %d: %v", s.World.System.Clock.Turn, diags)
	}
	return s
}
