// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"reflect"
	"slices"
	"testing"

	"rhorri/internal/catalog"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

func TestSeedWorldFullBootstrap(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatalf("catalog.Load: %v", err)
	}

	w := world.New(55, 66)
	g, err := GenerateGrid(w.System.RNG, 16, 16, 3, IslandOptions{Border: 1, Shelf: 1, TargetSize: 22})
	if err != nil {
		t.Fatalf("GenerateGrid: %v", err)
	}
	if err := BuildOverworld(w, g, OverworldOptions{}); err != nil {
		t.Fatalf("BuildOverworld: %v", err)
	}
	if err := CreateSpecialPlanes(w); err != nil {
		t.Fatalf("CreateSpecialPlanes: %v", err)
	}
	if err := SeedWorld(w, cat); err != nil {
		t.Fatalf("SeedWorld: %v", err)
	}

	if !w.System.SeedHasRun {
		t.Errorf("expected SeedHasRun to be true")
	}
	if diags := world.Check(w); len(diags) != 0 {
		t.Fatalf("world.Check failed with %d diagnostics: %v", len(diags), diags[0])
	}

	// Verify system players exist.
	for _, pid := range []struct {
		name string
		id   int
	}{
		{"Indep", int(w.System.IndepPlayer)},
		{"GM", int(w.System.GMPlayer)},
		{"Deserted", int(w.System.DesertedPlayer)},
		{"Skill", int(w.System.SkillPlayer)},
		{"NPC", int(w.System.NPCPlayer)},
		{"Garrison", int(w.System.GarrisonPlayer)},
	} {
		if _, ok := w.Get(w.System.IndepPlayer); !ok {
			t.Errorf("missing system player %s (%d)", pid.name, pid.id)
		}
	}

	// Verify every city got a Trader's Guild and petty thief / mage menial cookies.
	cities := w.BySubkind(model.SubCity)
	if len(cities) == 0 {
		t.Fatalf("expected at least one city")
	}
	for _, c := range cities {
		if g := w.SublocHere(c.ID, model.SubGuild); g == 0 {
			t.Errorf("city %s (%s) missing Trader's Guild", c.Name, c.ID)
		} else if ge, _ := w.Get(g); !slices.Equal(ge.Subloc.Teaches, []id.EntityID{skillTradingID}) {
			// tag/new/system sets guild_teaching=1 (olympia/trading.c:make_tower_guild).
			t.Errorf("Trader's Guild %s teaches %v, want [%s]", g, ge.Subloc.Teaches, skillTradingID)
		}
		if w.HasItem(c.ID, itemPettyThiefID) != 1 {
			t.Errorf("city %s missing petty thief cookie", c.ID)
		}
		if w.HasItem(c.ID, itemMageMenialID) != 1 {
			t.Errorf("city %s missing mage menial cookie", c.ID)
		}
		provID := w.Province(c.ID)
		if w.HasItem(provID, itemPeasantID) < 800 {
			t.Errorf("city province %s has fewer than 800 peasants: %d", provID, w.HasItem(provID, itemPeasantID))
		}
	}
}

// SeedWorld adds every catalog nation as a live nation entity with the same
// data, including the neutral, player-limited Pen.
func TestSeedWorldSeedsNations(t *testing.T) {
	cat, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	w := world.New(7, 8)
	g, err := GenerateGrid(w.System.RNG, 16, 16, 3, IslandOptions{Border: 1, Shelf: 1, TargetSize: 22})
	if err != nil {
		t.Fatal(err)
	}
	if err := BuildOverworld(w, g, OverworldOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := SeedWorld(w, cat); err != nil {
		t.Fatal(err)
	}
	if diags := world.Check(w); len(diags) != 0 {
		t.Fatalf("world.Check: %v", diags)
	}
	nations := w.ByKind(model.KindNation)
	if len(nations) != len(cat.NationIDs()) || len(nations) != 3 {
		t.Fatalf("nations = %d, catalog has %d", len(nations), len(cat.NationIDs()))
	}
	for _, n := range nations {
		src := cat.Nation(n.ID)
		// SeedCapitals fills in the capital the catalog leaves blank.
		live := *n.Nation
		if c, ok := w.Get(live.Capital); !ok || c.Subkind != model.SubCity {
			t.Fatalf("nation %s capital %s is not a city", n.ID, live.Capital)
		}
		live.Capital = 0
		if src == nil || n.Name != src.Name || !reflect.DeepEqual(&live, src.Nation) {
			t.Fatalf("nation %s = %+v, catalog %+v", n.ID, n.Nation, src)
		}
		if n.Nation == src.Nation {
			t.Fatalf("nation %s shares its data with the catalog", n.ID)
		}
	}
	pen, _ := w.Get(902)
	if !pen.Nation.Neutral || pen.Nation.PlayerLimit != 5 || len(pen.Nation.ProscribedSkills) != 14 {
		t.Fatalf("Pen = %+v", pen.Nation)
	}
	if w.FindNation("mandor") != 901 {
		t.Fatalf("FindNation(mandor) = %s", w.FindNation("mandor"))
	}
	// Seeding again adds nothing.
	if err := SeedNations(w, cat); err != nil || len(w.ByKind(model.KindNation)) != 3 {
		t.Fatalf("reseeding: %v, %d nations", err, len(w.ByKind(model.KindNation)))
	}
}
