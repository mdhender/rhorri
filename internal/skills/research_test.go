// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"path/filepath"
	"strings"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/report"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/store"
)

// RESEARCH is off by default (standard TAG): issuing it fails with
// research_disabled, and unteachable subskills remain directly studyable.
func TestResearchDisabledByDefault(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Tower", city.ID)
	pl := sc.AddPlayer(500, "Scholars", 10)
	n := sc.AddNoble(5000, pl.ID, tower.ID, "Scholar")
	sc.Teach(n.ID, skills.SkillCombat).Give(n.ID, sim.ItemGold, 300)

	submit(sc, pl.ID, n.ID, "research 1131", "study 1131")
	sc.RunTurn()

	if len(events(sc, n.ID, "research_disabled")) != 1 {
		t.Fatalf("expected research_disabled when AllowResearch is false")
	}
	if know(sc, n.ID, 1131) == model.SkillDont {
		t.Fatalf("unteachable skill 1131 should still be directly studyable when AllowResearch is false")
	}
}

// When AllowResearch is enabled, solo research in a tower unlocks both
// category skills (allowing study without a teacher) and unteachable
// subskills (which otherwise cannot be studied).
func TestResearchSoloAndStudyUnlock(t *testing.T) {
	sc := newScenario(t)
	sc.World.System.AllowResearch = true
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Tower", city.ID)
	pl := sc.AddPlayer(500, "Scholars", 10)
	n := sc.AddNoble(5000, pl.ID, tower.ID, "Scholar")
	sc.Give(n.ID, sim.ItemGold, 1000)

	// Repeat research 1100 across turns until it succeeds (20% chance each 7-day attempt).
	succeeded := false
	failedOnce := false
	attempts := 0
	for turn := 0; turn < 10 && !succeeded; turn++ {
		submit(sc, pl.ID, n.ID, "research 1100", "research 1100", "research 1100", "research 1100")
		sc.RunTurn()
		failedOnce = failedOnce || len(events(sc, n.ID, "research_failed")) > 0
		attempts += len(events(sc, n.ID, "research_failed")) + len(events(sc, n.ID, "research_success"))
		if len(events(sc, n.ID, "research_success")) > 0 {
			succeeded = true
		}
	}
	if !succeeded || !failedOnce {
		t.Fatalf("expected both failure and success with 20%% chance (failedOnce=%v succeeded=%v attempts=%d)",
			failedOnce, succeeded, attempts)
	}
	if got := sc.World.HasItem(n.ID, sim.ItemGold); got != 1000-attempts*25 {
		t.Fatalf("gold = %d, want %d after %d attempts at 25 gold", got, 1000-attempts*25, attempts)
	}
	entry := sc.World.GetSkillEntry(n.ID, skills.SkillCombat)
	if entry == nil || entry.Know != model.SkillDont || !entry.Researched {
		t.Fatalf("skill entry = %+v, want Know=unknown Researched=true", entry)
	}
	// Report labels researched-but-not-yet-started skills clearly.
	rep, err := report.RenderPlayerReport(sc.World, pl.ID, sc.World.System.Clock.Turn)
	if err != nil {
		t.Fatalf("RenderPlayerReport: %v", err)
	}
	if !strings.Contains(rep, "[1100] (researched, 0.00 days)") {
		t.Fatalf("report did not show researched state:\n%s", rep)
	}

	// Save and reload must preserve AllowResearch and Researched.
	dir := filepath.Join(t.TempDir(), "store")
	if err := store.Save(dir, sc.World); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	loaded, err := store.Load(dir)
	if err != nil {
		t.Fatalf("store.Load: %v", err)
	}
	if !loaded.System.AllowResearch {
		t.Fatalf("AllowResearch lost across save/load")
	}
	if le := loaded.GetSkillEntry(n.ID, skills.SkillCombat); le == nil || !le.Researched || le.Know != model.SkillDont {
		t.Fatalf("loaded skill entry = %+v, want Know=unknown Researched=true", le)
	}

	// Now study 1100 in the tower with no teacher: beginStudy charges 100 gold and
	// solitude finishes Combat in 6 days. Then try studying unteachable 1131
	// before researching it: must be refused.
	goldBefore := sc.World.HasItem(n.ID, sim.ItemGold)
	submit(sc, pl.ID, n.ID, "study 1100", "study 1131")
	sc.RunTurn()
	if know(sc, n.ID, skills.SkillCombat) != model.SkillKnown {
		t.Fatalf("researched category skill 1100 should be learnable without a teacher")
	}
	if got := sc.World.HasItem(n.ID, sim.ItemGold); got != goldBefore-100 {
		t.Fatalf("gold = %d, want %d after 100 gold beginStudy fee", got, goldBefore-100)
	}
	if len(events(sc, n.ID, "study_needs_research")) != 1 {
		t.Fatalf("studying unresearched unteachable 1131 should emit study_needs_research")
	}
}

// Researching via a held book/scroll or a teacher completes immediately.
//
// INTENT: olympia/use.c:correct_study_item sets c->c without checking has_item
// while v_research checks c->b; we require inventory ownership and spend 7 days
// from the held book.
func TestResearchImmediateBookAndTeacher(t *testing.T) {
	sc := newScenario(t)
	sc.World.System.AllowResearch = true
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Tower", city.ID)
	pl := sc.AddPlayer(500, "Readers", 10)

	reader := sc.AddNoble(5000, pl.ID, prov.ID, "Reader")
	sc.Teach(reader.ID, skills.SkillCombat).Give(reader.ID, sim.ItemGold, 200)
	book := &model.Entity{
		ID: 60001, Kind: model.KindItem, Subkind: model.SubBook, Name: "Tactics tome",
		Item: &model.Item{
			WhoHas: reader.ID,
			Magic:  &model.ItemMagic{MayStudy: []id.EntityID{1131}, OrbUseCount: 10},
		},
	}
	if err := sc.World.Add(book); err != nil {
		t.Fatal(err)
	}
	sc.Give(reader.ID, book.ID, 1)

	thief := sc.AddNoble(5001, pl.ID, prov.ID, "Non-holder")
	sc.Teach(thief.ID, skills.SkillCombat).Give(thief.ID, sim.ItemGold, 200)

	teacher := sc.AddNoble(5002, pl.ID, tower.ID, "Teacher")
	sc.Teach(teacher.ID, skills.SkillForestry)
	pupil := sc.AddNoble(5003, pl.ID, tower.ID, "Pupil")
	sc.Give(pupil.ID, sim.ItemGold, 200)

	submitAll(sc, pl.ID,
		unitOrders(reader.ID, "research 60001", "study 1131"),
		unitOrders(thief.ID, "research 60001"),
		unitOrders(teacher.ID, "teach 1600"),
		unitOrders(pupil.ID, "research 1600"),
	)
	sc.RunTurn()

	if len(events(sc, reader.ID, "research_immediate_book")) != 1 {
		t.Fatalf("reader should research 1131 immediately from held book")
	}
	// Book started with 10 charges, spent 7 on research; unteachable 1131 doesn't consume book on study.
	if book.Item.Magic.OrbUseCount != 3 {
		t.Fatalf("book charges = %d, want 3 (10 - 7)", book.Item.Magic.OrbUseCount)
	}
	if know(sc, reader.ID, 1131) != model.SkillLearning {
		t.Fatalf("reader should have begun studying 1131 after researching it, got %s", know(sc, reader.ID, 1131))
	}
	if len(events(sc, thief.ID, "research_error")) != 1 || sc.World.GetSkillEntry(thief.ID, 1131) != nil {
		t.Fatalf("non-holder should not be able to research from another noble's book")
	}
	if len(events(sc, pupil.ID, "research_immediate_teacher")) != 1 {
		t.Fatalf("pupil should research 1600 immediately with a teacher")
	}
	if got := sc.World.HasItem(pupil.ID, sim.ItemGold); got != 200 {
		t.Fatalf("teacher-assisted research should cost 0 gold, got %d", got)
	}
	if pe := sc.World.GetSkillEntry(pupil.ID, skills.SkillForestry); pe == nil || !pe.Researched {
		t.Fatalf("pupil should have Forestry marked researched, got %+v", pe)
	}
}

// Religion skills require a temple (not a tower), and research enforces
// teachable/guild/prereq/owner/gold checks.
//
// INTENT: olympia/use.c:3207 checks legacy sk_religion (150) rather than TAG's
// religion_skill(sk) (schools 2000..2700); here any religion skill requires a
// temple.
func TestResearchValidationAndTempleForReligion(t *testing.T) {
	sc := newScenario(t)
	sc.World.System.AllowResearch = true
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Tower", city.ID)
	temple := sc.AddSubloc(20002, model.SubTemple, "Temple", city.ID)
	pl := sc.AddPlayer(500, "Seekers", 10)

	owner := sc.AddNoble(5000, pl.ID, tower.ID, "Owner")
	sc.Teach(owner.ID, skills.SkillCombat).Teach(owner.ID, skills.SkillTrading).Give(owner.ID, sim.ItemGold, 200)
	guest := sc.AddNoble(5001, pl.ID, tower.ID, "Guest")
	sc.Give(guest.ID, sim.ItemGold, 200)
	outside := sc.AddNoble(5002, pl.ID, prov.ID, "Outside")
	sc.Give(outside.ID, sim.ItemGold, 200)
	acolyte := sc.AddNoble(5003, pl.ID, temple.ID, "Acolyte")
	sc.Give(acolyte.ID, sim.ItemGold, 200)

	submitAll(sc, pl.ID,
		// Owner in tower: teachable (1105), guild (1890), unteachable without parent (1230), religion (2000).
		unitOrders(owner.ID, "research 1105", "research 1890", "research 1230", "research 2000"),
		// Guest in tower: not first character.
		unitOrders(guest.ID, "research 1600"),
		// Outside tower: not in a tower.
		unitOrders(outside.ID, "research 1600"),
		// Acolyte in temple: non-religion fails, religion starts!
		unitOrders(acolyte.ID, "research 1600", "research 2000"),
	)
	sc.RunTurn()

	for _, code := range []string{"research_not_required", "research_guild", "research_missing_prereq", "research_needs_temple"} {
		if len(events(sc, owner.ID, code)) != 1 {
			t.Errorf("owner missing %s", code)
		}
	}
	if len(events(sc, guest.ID, "research_not_owner")) != 1 {
		t.Errorf("guest missing research_not_owner")
	}
	if len(events(sc, outside.ID, "research_needs_tower")) != 1 {
		t.Errorf("outside missing research_needs_tower")
	}
	if len(events(sc, acolyte.ID, "research_needs_tower")) != 1 {
		t.Errorf("acolyte researching non-religion in temple should get research_needs_tower")
	}
	if len(events(sc, acolyte.ID, "research_start")) != 1 {
		t.Errorf("acolyte researching religion 2000 in temple should start research")
	}
}

// Followers gain +10% research chance on their god's strength school and -10%
// on its weakness school (olympia/use.c:d_research).
func TestResearchFollowerStrengthWeaknessChance(t *testing.T) {
	runRate := func(sk id.EntityID) int {
		wins := 0
		for seed := uint64(1); seed <= 200; seed++ {
			sc := simtest.New(t, seed, seed+1000, skills.Register)
			sc.World.System.AllowResearch = true
			prov := sc.AddProvince(10000, model.SubPlain, "Plain")
			city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
			tower := sc.AddSubloc(20001, model.SubTower, "Tower", city.ID)
			pl := sc.AddPlayer(500, "Faithful", 10)
			priest := sc.AddNoble(5000, pl.ID, prov.ID, "Priest of Eres")
			sc.Teach(priest.ID, 2000) // Eres: strength Shipcraft (1000), weakness Mining (1700)
			follower := sc.AddNoble(5001, pl.ID, tower.ID, "Follower")
			follower.Char.Religion = &model.CharReligion{Priest: priest.ID}
			sc.Give(follower.ID, sim.ItemGold, 100)
			submit(sc, pl.ID, follower.ID, "research "+sk.String())
			sc.RunTurn()
			if len(events(sc, follower.ID, "research_success")) == 1 {
				wins++
			}
		}
		return wins
	}

	strengthWins := runRate(skills.SkillShipcraft) // 30%
	weaknessWins := runRate(skills.SkillMining)    // 10%
	if strengthWins <= weaknessWins+20 {
		t.Fatalf("expected strength school (30%%) to succeed far more often than weakness (10%%): got %d vs %d out of 200",
			strengthWins, weaknessWins)
	}
}
