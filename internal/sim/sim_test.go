// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"strings"
	"testing"

	"rhorri/internal/catalog"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/world"
)

func setupSimWorld(t *testing.T) (*world.World, *catalog.Catalog, id.EntityID, id.EntityID, id.EntityID) {
	t.Helper()
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}
	w := world.New(42, 99)

	// Load essential catalog items into world so UnitWeights and maintenance see them.
	for _, itemID := range []id.EntityID{ItemGold, ItemPeasant, ItemWorker, ItemSoldier, ItemSailor, ItemWood, ItemStone, 52, 54} {
		if it := cat.Item(itemID); it != nil {
			cp := *it
			if err := w.Add(&cp); err != nil {
				t.Fatalf("add item %s: %v", itemID, err)
			}
		}
	}

	reg := &model.Entity{ID: 50000, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Testland"}
	p00 := &model.Entity{ID: 10000, Kind: model.KindLoc, Subkind: model.SubPlain, Name: "Plain A", Loc: &model.Location{}}
	p01 := &model.Entity{ID: 10001, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Forest B", Loc: &model.Location{}}
	p02 := &model.Entity{ID: 10002, Kind: model.KindLoc, Subkind: model.SubOcean, Name: "Ocean C", Loc: &model.Location{SeaLane: true}}
	p03 := &model.Entity{ID: 10003, Kind: model.KindLoc, Subkind: model.SubMountain, Name: "Mountain D", Loc: &model.Location{}}
	city := &model.Entity{ID: 33520, Kind: model.KindLoc, Subkind: model.SubCity, Name: "Portside", Subloc: &model.Sublocation{}}

	for _, e := range []*model.Entity{reg, p00, p01, p02, p03, city} {
		if err := w.Add(e); err != nil {
			t.Fatalf("add loc %s: %v", e.ID, err)
		}
	}
	_ = w.SetWhere(p00.ID, reg.ID)
	_ = w.SetWhere(p01.ID, reg.ID)
	_ = w.SetWhere(p02.ID, reg.ID)
	_ = w.SetWhere(p03.ID, reg.ID)
	_ = w.SetWhere(city.ID, p01.ID)

	// East-West chain: p00 <-> p01 <-> p02 <-> p03
	_ = w.SetExit(p00.ID, model.DirEast, p01.ID)
	_ = w.SetExit(p01.ID, model.DirWest, p00.ID)
	_ = w.SetExit(p01.ID, model.DirEast, p02.ID)
	_ = w.SetExit(p02.ID, model.DirWest, p01.ID)
	_ = w.SetExit(p02.ID, model.DirEast, p03.ID)
	_ = w.SetExit(p03.ID, model.DirWest, p02.ID)

	pl := &model.Entity{
		ID:      20001,
		Kind:    model.KindPlayer,
		Subkind: model.SubPlayerRegular,
		Name:    "House Stark",
		Player:  &model.Player{NoblePoints: 5},
	}
	_ = w.Add(pl)

	u1, err := w.NewChar(model.SubNone, 0, p00.ID, 100, pl.ID, model.LoyOath, 2, "Eddard")
	if err != nil {
		t.Fatalf("NewChar u1: %v", err)
	}
	u2, err := w.NewChar(model.SubNone, 0, p00.ID, 100, pl.ID, model.LoyOath, 1, "Benjen")
	if err != nil {
		t.Fatalf("NewChar u2: %v", err)
	}
	_ = w.AddItem(u1.ID, ItemGold, 500)
	return w, cat, pl.ID, u1.ID, u2.ID
}

func TestNearRockyCoastMountainIntentFix(t *testing.T) {
	// Regression test for INTENT fix in NearRockyCoast (olympia/day.c:32):
	// ocean adjacent to mountain must return 2 (dangerous rocky coast).
	w, _, _, _, _ := setupSimWorld(t)

	// p02 is ocean adjacent to p01 (forest) and p03 (mountain) -> must be 2!
	if got := NearRockyCoast(w, 10002); got != 2 {
		t.Fatalf("NearRockyCoast(ocean next to mountain) = %d, want 2", got)
	}

	// Change p03 to plain -> regular coast (1).
	e3, _ := w.Get(10003)
	e3.Subkind = model.SubPlain
	if got := NearRockyCoast(w, 10002); got != 1 {
		t.Fatalf("NearRockyCoast(ocean next to plain/forest) = %d, want 1", got)
	}

	// Land province -> 0.
	if got := NearRockyCoast(w, 10000); got != 0 {
		t.Fatalf("NearRockyCoast(plain) = %d, want 0", got)
	}
}

func TestBasicOrdersAndTurnLoop(t *testing.T) {
	w, cat, pl, u1, u2 := setupSimWorld(t)
	eng, err := New(w, cat)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}

	// Queue orders via EatOrders: give, drop, get, recruit, train, study, name, banner, post, message.
	sub := strings.Join([]string{
		"begin " + pl.Code(),
		"unit " + u1.Code(),
		`  name "Lord Eddard"`,
		`  banner "Winter is Coming"`,
		"  give " + u2.Code() + " 1 100",
		"  drop 1 50",
		"  recruit 5",
		"  train 12 3",
		`  post "Welcome to Plain A"`,
		"  message " + u2.Code() + " Hold the fort",
		"unit " + u2.Code(),
		"  wait item 1 100",
		"  get 1 50",
		"  study 1000 7",
		"end",
	}, "\n")
	if _, err := orders.EatOrders(w, strings.NewReader(sub)); err != nil {
		t.Fatalf("EatOrders: %v", err)
	}

	if err := eng.RunTurn(); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	e1, _ := w.Get(u1)
	if e1.Name != "Lord Eddard" {
		t.Fatalf("u1.Name = %q, want Lord Eddard", e1.Name)
	}
	if e1.Misc == nil || e1.Misc.Banner != "Winter is Coming" {
		t.Fatalf("u1 banner not set")
	}
	if got := w.HasItem(u1, ItemPeasant); got != 2 {
		t.Fatalf("u1 peasants = %d, want 2 (5 recruited - 3 trained)", got)
	}
	if got := w.HasItem(u1, ItemSoldier); got != 3 {
		t.Fatalf("u1 soldiers = %d, want 3", got)
	}
	if got := w.HasItem(u2, ItemGold); got != 150 {
		t.Fatalf("u2 gold = %d, want 150 (100 given + 50 picked up)", got)
	}
	// Skill 1000 (Shipcraft) has TimeToLearn=7 in TAG catalog -> u2 should know it.
	if got := w.HasSkill(u2, 1000); got != model.SkillKnown {
		t.Fatalf("u2 skill 1000 = %v, want known", got)
	}
	// Player received +1 NP at end of month (5 -> 6, minus any NPReq for skill 121).
	pe, _ := w.Get(pl)
	if pe.Player.NoblePoints < 5 {
		t.Fatalf("unexpected noble points %d", pe.Player.NoblePoints)
	}
	if !w.System.PostHasRun || w.System.Clock.Turn != 1 || w.System.Clock.Day != MonthDays {
		t.Fatalf("unexpected clock/post state: %+v post=%v", w.System.Clock, w.System.PostHasRun)
	}
}

func TestMovementLandRideFlySailAndStop(t *testing.T) {
	w, cat, pl, u1, u2 := setupSimWorld(t)
	eng, err := New(w, cat)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}

	// u1 walks east from p00 (plain) to p01 (forest, 8 days) then enters city 33520 (1 day).
	// u2 has a pegasus (item 54: flying mount) and flies east across forest (3d) and ocean (3d) to mountain p03 (3d).
	_ = w.AddItem(u2, 54, 1)

	sub := strings.Join([]string{
		"begin " + pl.Code(),
		"unit " + u1.Code(),
		"  move e 33520",
		"unit " + u2.Code(),
		"  fly e e e",
		"end",
	}, "\n")
	if _, err := orders.EatOrders(w, strings.NewReader(sub)); err != nil {
		t.Fatalf("EatOrders: %v", err)
	}
	if err := eng.RunTurn(); err != nil {
		t.Fatalf("RunTurn 1: %v", err)
	}

	if got := w.Subloc(u1); got != 33520 {
		t.Fatalf("u1 subloc = %s, want 33520 (city)", got)
	}
	if got := w.Subloc(u2); got != 10003 {
		t.Fatalf("u2 subloc = %s, want 10003 (mountain)", got)
	}

	// Put a completed ship in port city 33520, board u1 with 8 sailors, and sail east into ocean 10002.
	ship, err := w.Alloc(model.KindShip, model.SubRoundship, false)
	if err != nil {
		t.Fatalf("alloc ship: %v", err)
	}
	ship.Name = "Sea Wolf"
	ship.Subloc = &model.Sublocation{}
	_ = w.SetWhere(ship.ID, 33520)
	_ = w.AddItem(u1, ItemSailor, 8)

	sub2 := strings.Join([]string{
		"begin " + pl.Code(),
		"unit " + u1.Code(),
		"  move " + ship.ID.Code(),
		"  sail e",
		"end",
	}, "\n")
	if _, err := orders.EatOrders(w, strings.NewReader(sub2)); err != nil {
		t.Fatalf("EatOrders 2: %v", err)
	}
	if err := eng.RunTurn(); err != nil {
		t.Fatalf("RunTurn 2: %v", err)
	}

	if got := w.Subloc(u1); got != ship.ID {
		t.Fatalf("u1 should be aboard ship %s, got %s", ship.ID, got)
	}
	if got := w.Subloc(ship.ID); got != 10002 {
		t.Fatalf("ship should have sailed to ocean 10002, got %s", got)
	}
}

func TestStopInterruptsRunningOrder(t *testing.T) {
	w, cat, pl, u1, _ := setupSimWorld(t)
	eng, err := New(w, cat)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}

	// Start a 25-day wait on turn 1 that is still running if we set a long wait,
	// or wait for a condition that never triggers, then STOP on turn 2.
	_ = orders.QueueOrder(w, pl, u1, "wait loc 10003")
	if err := eng.RunTurn(); err != nil {
		t.Fatalf("RunTurn 1: %v", err)
	}
	e1, _ := w.Get(u1)
	if e1.Command == nil || e1.Command.State != StateRun {
		t.Fatalf("expected u1 still waiting at end of turn 1, got %+v", e1.Command)
	}

	// Turn 2: STOP interrupts the wait, then NAME executes immediately.
	_ = orders.QueueOrder(w, pl, u1, "stop")
	_ = orders.QueueOrder(w, pl, u1, `name "Unblocked"`)
	if err := eng.RunTurn(); err != nil {
		t.Fatalf("RunTurn 2: %v", err)
	}
	if e1.Name != "Unblocked" {
		t.Fatalf("u1.Name = %q, want Unblocked after STOP", e1.Name)
	}
}

func TestClaimDiscardDefaultContactEmote(t *testing.T) {
	w, cat, pl, u1, u2 := setupSimWorld(t)
	_ = w.AddItem(pl, ItemGold, 250)

	eng, err := New(w, cat)
	if err != nil {
		t.Fatalf("sim.New: %v", err)
	}

	sub := strings.Join([]string{
		"begin " + pl.Code(),
		"unit " + u1.Code(),
		"  claim 1 100",
		"  discard 1 25",
		"  hostile " + u2.Code(),
		"  default " + u2.Code(),
		"  contact " + u2.Code(),
		`  emote "raises a banner"`,
		"end",
	}, "\n")
	if _, err := orders.EatOrders(w, strings.NewReader(sub)); err != nil {
		t.Fatalf("EatOrders: %v", err)
	}
	if err := eng.RunTurn(); err != nil {
		t.Fatalf("RunTurn: %v", err)
	}

	if got := w.HasItem(pl, ItemGold); got != 150 {
		t.Fatalf("player reserve gold = %d, want 150", got)
	}
	if got := w.HasItem(u1, ItemGold); got != 575 {
		t.Fatalf("u1 gold = %d, want 575 (500 + 100 claimed - 25 discarded)", got)
	}
	if got := w.HasItem(10000, ItemGold); got != 25 {
		t.Fatalf("ground gold = %d, want 25", got)
	}
	if w.IsHostile(u1, u2) {
		t.Fatalf("expected u1 attitude toward u2 reset to default")
	}
	e1, _ := w.Get(u1)
	if len(e1.Char.Contact) != 1 || e1.Char.Contact[0] != u2 {
		t.Fatalf("u1 Contact = %v, want [%s]", e1.Char.Contact, u2)
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check failed: %v", diags)
	}
}
