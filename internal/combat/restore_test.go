// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat_test

import (
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/mapgen"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

// TestRestoreLifeReturnsToCapital checks where Restore Life brings a noble
// back (combat/death.go:pickRestoreCity): his nation's capital
// (olympia/add.c:pick_starting_city). A noble whose nation has no capital,
// or who has no nation, falls back to the first safe-haven city (the
// SIMPLIFIED note on pickRestoreCity). The capital, which is not a safe
// haven, has the lower city ID, so the fallback must check for a safe haven
// and the capital is reached only through the nation.
func TestRestoreLifeReturnsToCapital(t *testing.T) {
	sc := simtest.New(t, 925, 926, combat.Register)
	w := sc.World
	if err := mapgen.SeedNations(w, w.Catalog); err != nil {
		t.Fatal(err)
	}
	prov := sc.AddProvince(10000, model.SubPlain, "Battlefield")
	home := sc.AddProvince(10001, model.SubPlain, "Home")
	haven := sc.AddSubloc(56001, model.SubCity, "Haven", home.ID)
	haven.Subloc.Safe = true
	seat := sc.AddProvince(10002, model.SubPlain, "Seat")
	capital := sc.AddSubloc(56000, model.SubCity, "Capital", seat.ID)
	w.NationDef(900).Capital = capital.ID
	w.NationDef(901).Capital = id.Zero

	for i, tc := range []struct {
		name   string
		nation id.EntityID
		want   id.EntityID
	}{
		{"nation with capital", 900, capital.ID},
		{"nation without capital", 901, haven.ID},
		{"no nation", id.Zero, haven.ID},
	} {
		pl := sc.AddPlayer(id.EntityID(500+i), "Lucky", 5)
		pl.Player.Nation = tc.nation
		hero := sc.AddNoble(id.EntityID(5000+i), pl.ID, prov.ID, "Hero")
		art, err := w.CreateUniqueItem(hero.ID, model.SubMagicArtifact, "Amulet")
		if err != nil {
			t.Fatal(err)
		}
		art.Item.Artifact = &model.Artifact{Type: model.ArtRestore, Uses: 2}

		combat.KillChar(sc.Engine, hero.ID, id.Zero, combat.DeathBody)
		if hero.Kind != model.KindChar || hero.Subkind != model.SubNone {
			t.Fatalf("%s: hero not restored: kind %v subkind %v", tc.name, hero.Kind, hero.Subkind)
		}
		if got := w.Subloc(hero.ID); got != tc.want {
			t.Errorf("%s: restored at %s, want %s", tc.name, got, tc.want)
		}
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}
