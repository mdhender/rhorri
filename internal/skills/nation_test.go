// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/mapgen"
	"rhorri/internal/model"
	"rhorri/internal/sim"
)

// A noble may not study a skill his nation forbids, or a spell of a
// forbidden school, but a noble of a nation that allows it may
// (doc/r.texi "The Imperial Empire", olympia/use.c:check_study).
func TestStudyRefusesProscribedSkills(t *testing.T) {
	sc := newScenario(t)
	if err := mapgen.SeedNations(sc.World, sc.World.Catalog); err != nil {
		t.Fatal(err)
	}
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Academy", city.ID)
	tower.Subloc.Teaches = []id.EntityID{2800}
	imp := sc.AddPlayer(500, "Imperial", 10)
	imp.Player.Nation = 900
	man := sc.AddPlayer(501, "Mandor", 10)
	man.Player.Nation = 901

	baron := sc.AddNoble(5000, imp.ID, tower.ID, "Baron")
	spellBaron := sc.AddNoble(5001, imp.ID, tower.ID, "Spell baron")
	mage := sc.AddNoble(5002, man.ID, tower.ID, "Mage")
	for _, n := range []id.EntityID{baron.ID, spellBaron.ID, mage.ID} {
		sc.Give(n, sim.ItemGold, 500)
	}
	// Even a noble who somehow knows Magic may not study its spells.
	sc.Teach(spellBaron.ID, 2800)
	submitAll(sc, imp.ID, unitOrders(baron.ID, "study 2800"), unitOrders(spellBaron.ID, "study 2801"))
	submitAll(sc, man.ID, unitOrders(mage.ID, "study 2800"))
	sc.RunTurn()

	for _, n := range []id.EntityID{baron.ID, spellBaron.ID} {
		if len(events(sc, n, "study_proscribed")) != 1 {
			t.Fatalf("%s: no proscribed refusal", n)
		}
	}
	if know(sc, baron.ID, 2800) != model.SkillDont || know(sc, spellBaron.ID, 2801) != model.SkillDont {
		t.Fatal("an Imperial noble began studying Magic")
	}
	if len(events(sc, mage.ID, "study_proscribed")) != 0 || know(sc, mage.ID, 2800) == model.SkillDont {
		t.Fatalf("Mandor mage could not study Magic")
	}
}
