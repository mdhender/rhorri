// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"slices"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

// Scenario is an alias to simtest.Scenario for internal/sim tests.
type Scenario = simtest.Scenario

// NewScenario creates a fresh World with a root region and a simulation Engine.
func NewScenario(t *testing.T, seed1, seed2 uint64) *Scenario {
	t.Helper()
	return simtest.New(t, seed1, seed2)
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
