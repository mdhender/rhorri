// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world_test

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

func artifactScenario(t *testing.T, seed uint64) (*simtest.Scenario, id.EntityID) {
	t.Helper()
	sc := simtest.New(t, seed, seed+1)
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	pl := sc.AddPlayer(500, "P", 0)
	noble := sc.AddNoble(5000, pl.ID, prov.ID, "Holder")
	return sc, noble.ID
}

// giveArtifact makes a unique artifact with the given properties for who.
func giveArtifact(t *testing.T, w *world.World, who id.EntityID, a model.Artifact) id.EntityID {
	t.Helper()
	piece, err := w.CreateUniqueItem(who, model.SubMagicArtifact, "Test artifact")
	if err != nil {
		t.Fatal(err)
	}
	piece.Item.Artifact = &a
	return piece.ID
}

type artSummary struct {
	t              model.ArtifactType
	p1, p2, uses   int
	weight         int
	holderHasPiece bool
}

func randomArtifacts(t *testing.T, seed uint64, n int) []artSummary {
	sc, holder := artifactScenario(t, seed)
	w := sc.World
	usable := func(sk id.EntityID) bool { return true }
	var out []artSummary
	for range n {
		piece, err := w.CreateRandomArtifact(holder, usable)
		if err != nil {
			t.Fatal(err)
		}
		a := piece.Item.Artifact
		out = append(out, artSummary{a.Type, a.Param1, a.Param2, a.Uses, piece.Item.Weight, w.HasItem(holder, piece.ID) == 1})
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
	return out
}

// Random artifacts are deterministic for a seed, about one in five is
// unenchanted (rnd(1,100) < 20 in olympia/artifacts.c:create_random_artifact),
// and each enchanted one has parameters inside its table range.
func TestCreateRandomArtifact(t *testing.T) {
	const n = 400
	a, b := randomArtifacts(t, 7, n), randomArtifacts(t, 7, n)
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("artifact %d differs between runs: %+v vs %+v", i, a[i], b[i])
		}
	}
	none := 0
	seen := map[model.ArtifactType]bool{}
	for i, s := range a {
		if !s.holderHasPiece || s.weight != 5 {
			t.Fatalf("artifact %d: held=%v weight=%d", i, s.holderHasPiece, s.weight)
		}
		seen[s.t] = true
		switch s.t {
		case model.ArtNone:
			none++
		case model.ArtCombat:
			if s.p1 < 5 || s.p1 > 50 || s.p2 <= 0 || s.p2 > 4095 {
				t.Fatalf("combat artifact %d: %+v", i, s)
			}
		case model.ArtImprvAtt, model.ArtImprvDef:
			if s.p1 < 5 || s.p1 > 25 || s.p2 == 0 {
				t.Fatalf("improve artifact %d has no soldier: %+v", i, s)
			}
		case model.ArtTerrain:
			if s.p2 < int(model.SubOcean) || s.p2 > int(model.SubPoppyField) {
				t.Fatalf("terrain artifact %d: %+v", i, s)
			}
		case model.ArtSkill:
			t.Fatalf("artifact %d is ART_SKILL, disabled under #if 0 in C", i)
		case model.ArtOrb:
			if s.uses < 3 || s.uses > 9 {
				t.Fatalf("orb %d has %d uses", i, s.uses)
			}
		}
	}
	if none < n*12/100 || none > n*27/100 {
		t.Fatalf("%d of %d artifacts unenchanted, want about 19%%", none, n)
	}
	if !seen[model.ArtCombat] || !seen[model.ArtBargain] {
		t.Fatalf("common artifact types missing from %d draws: %v", n, seen)
	}
}

func TestHasAndBestArtifact(t *testing.T) {
	sc, who := artifactScenario(t, 3)
	w := sc.World
	if got := w.HasArtifact(who, model.ArtTeleport, 0, 0, false); got != id.Zero {
		t.Fatalf("empty holder has teleport %s", got)
	}
	spent := giveArtifact(t, w, who, model.Artifact{Type: model.ArtTeleport, Param1: 100, Uses: 0})
	if got := w.HasArtifact(who, model.ArtTeleport, 0, 0, true); got != id.Zero {
		t.Fatalf("spent teleport counted with charges: %s", got)
	}
	if got := w.HasArtifact(who, model.ArtTeleport, 0, 0, false); got != spent {
		t.Fatalf("HasArtifact without charges = %s, want %s", got, spent)
	}
	if got := w.HasArtifact(who, model.ArtTeleport, 200, 0, false); got != id.Zero {
		t.Fatalf("param1 mismatch matched %s", got)
	}

	small := giveArtifact(t, w, who, model.Artifact{Type: model.ArtImprvAtt, Param1: 5, Param2: 20})
	big := giveArtifact(t, w, who, model.Artifact{Type: model.ArtImprvAtt, Param1: 25, Param2: 21})
	if got, p := w.BestArtifact(who, model.ArtImprvAtt, 0); got != big || p != 25 {
		t.Fatalf("BestArtifact any = %s/%d, want %s/25", got, p, big)
	}
	if got, p := w.BestArtifact(who, model.ArtImprvAtt, 20); got != small || p != 5 {
		t.Fatalf("BestArtifact p2=20 = %s/%d, want %s/5", got, p, small)
	}
	if got, _ := w.BestArtifact(who, model.ArtImprvAtt, 22); got != id.Zero {
		t.Fatalf("BestArtifact for unmatched soldier = %s", got)
	}

	giveArtifact(t, w, who, model.Artifact{Type: model.ArtCombat, Param1: 10, Param2: world.CANMelee | world.CAMMissileD})
	giveArtifact(t, w, who, model.Artifact{Type: model.ArtCombat, Param1: 30, Param2: world.CANMelee})
	for _, tc := range []struct{ part, want int }{
		{world.CANMelee, 30}, {world.CAMMissileD, 10}, {world.CANSpecial, 0},
	} {
		if got := w.CombatArtifactBonus(who, tc.part); got != tc.want {
			t.Fatalf("CombatArtifactBonus(%d) = %d, want %d", tc.part, got, tc.want)
		}
	}
}

func TestUseArtifactCharge(t *testing.T) {
	sc, who := artifactScenario(t, 4)
	w := sc.World
	art := giveArtifact(t, w, who, model.Artifact{Type: model.ArtOrb, Uses: 2})
	if w.UseArtifactCharge(who, art) {
		t.Fatal("artifact vanished with a charge left")
	}
	if a := w.ArtifactOf(art); a == nil || a.Uses != 1 {
		t.Fatalf("after one use: %+v", a)
	}
	if !w.UseArtifactCharge(who, art) {
		t.Fatal("artifact did not vanish on its last charge")
	}
	if w.HasItem(who, art) != 0 {
		t.Fatal("holder still has the spent artifact")
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}

// A teaching book holds at least 7 days of instruction, never in Advanced
// Sorcery or Basic Religion, and a rare book holds only magic or religion
// (olympia/quest.c:make_teach_book).
func TestMakeTeachBook(t *testing.T) {
	sc, who := artifactScenario(t, 5)
	w := sc.World
	for i := range 60 {
		rare := i%2 == 1
		book, err := w.MakeTeachBook(who, rare, false, model.SubBook)
		if err != nil {
			t.Fatal(err)
		}
		m := book.Item.Magic
		if m == nil || len(m.MayStudy) == 0 || m.OrbUseCount < 7 || book.Item.Weight != 5 {
			t.Fatalf("book %d: %+v magic %+v", i, book.Item, m)
		}
		for _, sk := range m.MayStudy {
			if sk == 3300 || sk == 3500 {
				t.Fatalf("book %d teaches excluded skill %s", i, sk)
			}
		}
		if rare && len(m.MayStudy) == 1 {
			sk := m.MayStudy[0]
			for w.SkillDef(sk) != nil && w.SkillDef(sk).RequiredSkill != id.Zero {
				sk = w.SkillDef(sk).RequiredSkill
			}
			if sub := w.Catalog.Skill(sk).Subkind; sub != model.SubMagic && sub != model.SubReligion {
				t.Fatalf("rare book %d teaches %s from common school %s", i, m.MayStudy[0], sk)
			}
		}
	}
	scroll, err := w.MakeTeachBook(who, false, false, model.SubScroll)
	if err != nil {
		t.Fatal(err)
	}
	if scroll.Name != "scroll" || scroll.Item.Weight != 1 {
		t.Fatalf("scroll = %q weight %d", scroll.Name, scroll.Item.Weight)
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}

// A Speed Use artifact names one of the skills USE can run, and a specific
// artifact takes its parameters from the first table entry of its type
// (olympia/artifacts.c:create_specific_artifact, random_use).
func TestCreateSpecificArtifact(t *testing.T) {
	sc, who := artifactScenario(t, 6)
	w := sc.World
	const only = id.EntityID(3505) // Devotional Prayer, a subskill
	piece, err := w.CreateSpecificArtifact(who, model.ArtSpeedUse, func(sk id.EntityID) bool { return sk == only })
	if err != nil {
		t.Fatal(err)
	}
	if a := piece.Item.Artifact; a.Type != model.ArtSpeedUse || id.EntityID(a.Param2) != only || a.Param1 < 1 || a.Param1 > 2 {
		t.Fatalf("speed use artifact = %+v", a)
	}
	piece, err = w.CreateSpecificArtifact(who, model.ArtRestore, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a := piece.Item.Artifact; a.Type != model.ArtRestore || a.Uses != 1 {
		t.Fatalf("restore artifact = %+v", a)
	}
	if _, err := w.CreateSpecificArtifact(who, model.ArtSkill, nil); err == nil {
		t.Fatal("made an ART_SKILL artifact, which C disables")
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}

// INTENT: olympia/quest.c:make_teach_book tests the book's id against
// sk_basic_religion when filling the Tome of All Knowledge; the skill is
// meant, so the tome holds every school except Advanced Sorcery and Basic
// Religion.
func TestTomeOfAllKnowledge(t *testing.T) {
	sc, who := artifactScenario(t, 8)
	w := sc.World
	for range 5000 {
		book, err := w.MakeTeachBook(who, false, false, model.SubBook)
		if err != nil {
			t.Fatal(err)
		}
		if book.Name != "Tome of All Knowledge" {
			w.DestroyUniqueItem(who, book.ID)
			continue
		}
		if len(book.Item.Magic.MayStudy) < 5 {
			t.Fatalf("tome teaches only %v", book.Item.Magic.MayStudy)
		}
		for _, sk := range book.Item.Magic.MayStudy {
			if sk == 3300 || sk == 3500 {
				t.Fatalf("tome teaches excluded school %s", sk)
			}
		}
		return
	}
	t.Fatal("no Tome of All Knowledge in 5000 books")
}
