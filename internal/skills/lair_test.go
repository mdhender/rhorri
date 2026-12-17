// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

// lairMonsters lists the subloc monsters standing in the scenario's caves.
func lairMonsters(w *world.World, caves []id.EntityID) []id.EntityID {
	var out []id.EntityID
	for _, c := range caves {
		e, _ := w.Get(c)
		for _, who := range e.Here {
			if m, ok := w.Get(who); ok && m.Char != nil && m.Char.NPCProg == world.ProgSublocMonster {
				out = append(out, who)
			}
		}
	}
	return out
}

// A seeded world gets a monster in every wild sublocation on its first
// turn, once (olympia/io.c "ms", quest.c:seed_monster_sublocs); at each
// month's end lairs are restocked to a third of the sites
// (olympia/day.c:adjust_monsters, quest.c:reseed_monster_sublocs).
// world.Check runs after every turn.
func TestLairSeedingAndReseedingHooks(t *testing.T) {
	sc := newScenario(t)
	w := sc.World
	wild := sc.AddProvince(10000, model.SubForest, "Wood")
	var caves []id.EntityID
	for i := range 6 {
		caves = append(caves, sc.AddSubloc(id.EntityID(20000+i), model.SubCave, "Cave", wild.ID).ID)
	}

	// A hand-built world that never ran the initial seeding gets no lairs.
	sc.RunTurn()
	if w.System.MonsterSublocInit || len(lairMonsters(w, caves)) != 0 {
		t.Fatalf("unseeded world got lairs")
	}

	w.System.SeedHasRun = true
	sc.RunTurn()
	if !w.System.MonsterSublocInit {
		t.Fatalf("lairs not marked seeded")
	}
	first := lairMonsters(w, caves)
	if len(first) != 6 {
		t.Fatalf("seeded %d lairs, want 6", len(first))
	}

	// Driving every monster out of its lair leaves the monthly reseed to
	// bring back 6*33/100 = 1.
	for _, m := range first {
		if err := w.SetWhere(m, wild.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(lairMonsters(w, caves)); n != 0 {
		t.Fatalf("caves still hold %d monsters", n)
	}
	sc.RunTurn()
	if n := len(lairMonsters(w, caves)); n != 1 {
		t.Fatalf("after clearing, reseeded %d lairs, want 1", n)
	}
	sc.RunTurn()
	if n := len(lairMonsters(w, caves)); n != 1 {
		t.Fatalf("a stocked world reseeded to %d lairs, want 1", n)
	}
}
