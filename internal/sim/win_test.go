// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

// winScenario gives the Imperial Empire three nobles to Mandor's one, enough
// to win once the minimum turn has passed.
func winScenario(t *testing.T) *simtest.Scenario {
	t.Helper()
	sc := simtest.New(t, 70, 71)
	for _, nid := range []id.EntityID{900, 901} {
		src := sc.World.Catalog.Nation(nid)
		nat := *src.Nation
		if err := sc.World.Add(&model.Entity{ID: nid, Kind: model.KindNation, Name: src.Name, Nation: &nat}); err != nil {
			t.Fatal(err)
		}
	}
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	imp := sc.AddPlayer(500, "Imperial", 0)
	imp.Player.Nation = 900
	man := sc.AddPlayer(501, "Mandor", 0)
	man.Player.Nation = 901
	for i := range 3 {
		sc.AddNoble(id.EntityID(5000+i), imp.ID, prov.ID, "Baron")
		sc.Give(id.EntityID(5000+i), sim.ItemGold, 100)
	}
	sc.AddNoble(5010, man.ID, prov.ID, "Rebel")
	sc.Give(5010, sim.ItemGold, 100)
	sc.World.System.Clock.Turn = world.NationMinTurns - 2
	return sc
}

func winEvents(w *world.World) []model.Event {
	var out []model.Event
	for _, ev := range w.Events {
		if ev.Code == "nation_win" {
			out = append(out, ev)
		}
	}
	return out
}

// The engine checks the win conditions at the end of each month and tells
// every player when a nation wins (olympia/main.c, win.c).
func TestRunTurnAnnouncesNationWin(t *testing.T) {
	sc := winScenario(t)
	sc.RunTurn() // turn 11: too early
	sc.RunTurn() // turn 12: first winning month
	if evs := winEvents(sc.World); len(evs) != 0 || sc.World.NationDef(900).Win != 1 {
		t.Fatalf("after turn 12: events %v, count %d", evs, sc.World.NationDef(900).Win)
	}
	sc.RunTurn() // turn 13: second winning month
	evs := winEvents(sc.World)
	if len(evs) != 1 || evs[0].Actor != 900 || evs[0].Turn != world.NationMinTurns+1 {
		t.Fatalf("win events = %+v", evs)
	}
	if len(evs[0].Audience) != 2 {
		t.Fatalf("audience = %v, want both players", evs[0].Audience)
	}
	if nat := sc.World.NationDef(900); nat.Nobles != 3 || nat.NPs != 9 {
		t.Fatalf("Imperial totals = %+v", nat)
	}
}

// An open-ended game never checks for a winner (options.open_ended).
func TestOpenEndedGameHasNoWinner(t *testing.T) {
	sc := winScenario(t)
	sc.World.System.OpenEnded = true
	for range 4 {
		sc.RunTurn()
	}
	if evs := winEvents(sc.World); len(evs) != 0 || sc.World.NationDef(900).Win != 0 {
		t.Fatalf("open-ended game: events %v, count %d", evs, sc.World.NationDef(900).Win)
	}
}
