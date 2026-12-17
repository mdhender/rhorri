// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"rhorri/internal/catalog"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

// Scenario is a typed Go fluent builder for deterministic multi-turn tests
// paired with plain-text begin/unit/end order blocks.
type Scenario struct {
	t      *testing.T
	World  *world.World
	Engine *sim.Engine
	Region id.EntityID
}

// NewScenario creates a fresh World with a root region and a simulation Engine.
func NewScenario(t *testing.T, seed1, seed2 uint64) *Scenario {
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
	return &Scenario{
		t:      t,
		World:  w,
		Engine: eng,
		Region: reg.ID,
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
	if err := s.World.SetSkill(charID, skillID, model.SkillKnown, 7); err != nil {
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

func TestEngineLifecycleHooksOrder(t *testing.T) {
	sc := NewScenario(t, 42, 99)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Tester", 10)
	noble := sc.AddNoble(5000, pl.ID, prov.ID, "Hero")

	var trace []string
	sc.Engine.OnPreMonth(func(e *sim.Engine) {
		trace = append(trace, fmt.Sprintf("pre:%d", e.World.System.Clock.Day))
	})
	sc.Engine.OnDailyStart(func(e *sim.Engine) {
		if e.World.System.Clock.Day == 1 {
			trace = append(trace, "daily_start:1")
		}
	})
	sc.Engine.OnAutoAttack(func(e *sim.Engine) {
		if e.World.System.Clock.Day == 1 {
			trace = append(trace, "auto_attack:1")
		}
	})
	sc.Engine.OnDailyEnd(func(e *sim.Engine) {
		if e.World.System.Clock.Day == 1 {
			trace = append(trace, "daily_end:1")
		}
	})
	sc.Engine.OnPostMonth(func(e *sim.Engine) {
		trace = append(trace, fmt.Sprintf("post:%d", e.World.System.Clock.Day))
	})

	// Register a priority-1 command and priority-4 wait to verify AutoAttack runs at priority 3.
	sc.Engine.Register(sim.CommandSpec{
		Name:     "probe",
		Priority: 1,
		Start: func(ctx *sim.Context) (int, bool) {
			trace = append(trace, fmt.Sprintf("probe:%d", ctx.World.System.Clock.Day))
			return 0, true
		},
	})

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nprobe\nwait day 2\nend\n", pl.ID, noble.ID))
	sc.RunTurn()

	wantPrefix := []string{
		"pre:0",
		"daily_start:1",
		"probe:1",
		"auto_attack:1",
		"daily_end:1",
		"post:30",
	}
	if !slices.Equal(trace, wantPrefix) {
		t.Fatalf("hook trace = %v, want %v", trace, wantPrefix)
	}
}

func TestCommandTargetAndDataStoreRoundTrip(t *testing.T) {
	sc := NewScenario(t, 7, 11)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Tester", 10)
	noble := sc.AddNoble(5000, pl.ID, prov.ID, "Hero")

	noble.Command = &model.Command{
		State:         sim.StateRun,
		Line:          "build",
		Target:        id.EntityID(10000),
		Data:          map[string]int{"effort": 12, "wood": 5},
		Args:          []string{"tower"},
		Wait:          10,
		DaysExecuting: 3,
		Priority:      1,
	}

	dir := t.TempDir()
	if err := store.Save(dir, sc.World); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	reloaded, err := store.Load(dir)
	if err != nil {
		t.Fatalf("store.Load: %v", err)
	}
	got, ok := reloaded.Get(noble.ID)
	if !ok || got.Command == nil {
		t.Fatalf("reloaded noble missing Command")
	}
	if got.Command.Target != id.EntityID(10000) {
		t.Fatalf("Target = %s, want %s", got.Command.Target, id.EntityID(10000))
	}
	if got.Command.Data["effort"] != 12 || got.Command.Data["wood"] != 5 {
		t.Fatalf("Data = %v, want effort=12 wood=5", got.Command.Data)
	}
}

func TestUnifiedCatalogLookupInWorld(t *testing.T) {
	// Even without adding item entities into world.entities, world.UnitWeights
	// and world.CountManItems resolve static definitions from internal/catalog.
	w := world.New(1, 2)
	prov := &model.Entity{
		ID:      id.EntityID(10000),
		Kind:    model.KindLoc,
		Subkind: model.SubPlain,
		Name:    "Plain",
		Loc:     &model.Location{},
	}
	_ = w.Add(prov)
	pl := &model.Entity{
		ID:      id.EntityID(500),
		Kind:    model.KindPlayer,
		Subkind: model.SubPlayerRegular,
		Name:    "P1",
		Player:  &model.Player{},
	}
	_ = w.Add(pl)
	ch, err := w.NewChar(model.SubNone, id.Zero, prov.ID, 100, pl.ID, model.LoyOath, 2, "Noble")
	if err != nil {
		t.Fatalf("NewChar: %v", err)
	}
	// Add 5 peasants (item 10) and 2 riding horses (item 52) without inserting item entities.
	_ = w.AddItem(ch.ID, sim.ItemPeasant, 5)
	_ = w.AddItem(ch.ID, id.EntityID(52), 2)

	if men := w.CountManItems(ch.ID); men != 5 {
		t.Fatalf("CountManItems = %d, want 5", men)
	}
	wt := w.UnitWeights(ch.ID)
	if wt.LandCap <= world.NobleBaseLandCap {
		t.Fatalf("expected LandCap > NobleBaseLandCap from catalog peasants/horses, got %+v", wt)
	}
	if wt.RideCap <= 0 {
		t.Fatalf("expected RideCap > 0 from catalog riding horses, got %+v", wt)
	}
}
