// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"slices"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
)

func addMage(sc *simtest.Scenario, eid, pl, loc id.EntityID, name string, curAura, maxAura int) *model.Entity {
	n := sc.AddNoble(eid, pl, loc, name)
	n.Char.Magic = &model.CharMagic{
		Magician: true,
		CurAura:  curAura,
		MaxAura:  maxAura,
	}
	sc.Teach(eid, skills.SkillBasicMagic)
	return n
}

func findEvent(sc *simtest.Scenario, unit id.EntityID, code string) *model.Event {
	for i := range sc.World.Events {
		ev := &sc.World.Events[i]
		if ev.Actor == unit && ev.Code == code {
			return ev
		}
	}
	return nil
}

func TestAuraPoolMonthlyRegenStoneRingAndDecays(t *testing.T) {
	sc := newCombatSkillScenario(t, 11, 22)
	prov := sc.AddProvince(10000, model.SubPlain, "Vale")
	circle := sc.AddSubloc(20000, model.SubStoneCir, "Standing Stones", prov.ID)
	pl := sc.AddPlayer(500, "Mages", 10)

	// Base mage with shroud, hinder, and hide_mage timers.
	m1 := addMage(sc, 5000, pl.ID, prov.ID, "Apprentice", 1, 10)
	m1.Char.Magic.AbilityShroud = 3
	m1.Char.Magic.HinderMeditation = 2
	m1.Char.Magic.HideMage = 2

	// Mage in stone circle with auraculum (+5 max aura, +2 monthly regen),
	// aura-bonus item (+2 max aura, +1 monthly regen), and 2 Sun Staff pieces (+4 monthly regen).
	m2 := addMage(sc, 5001, pl.ID, circle.ID, "Archmage", 0, 20)
	auraObj, err := sc.World.CreateUniqueItem(m2.ID, model.SubNone, "Auraculum")
	if err != nil {
		t.Fatal(err)
	}
	auraObj.Item.Artifact = &model.Artifact{Type: model.ArtNone, Param2: 5}
	m2.Char.Magic.Auraculum = auraObj.ID

	jewel, err := sc.World.CreateUniqueItem(m2.ID, model.SubNone, "Aura Ring")
	if err != nil {
		t.Fatal(err)
	}
	jewel.Item.Magic = &model.ItemMagic{AuraBonus: 2}

	if _, err := sc.World.CreateUniqueItem(m2.ID, model.SubSpecialStaff, "Staff Piece 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.World.CreateUniqueItem(m2.ID, model.SubSpecialStaff, "Staff Piece 2"); err != nil {
		t.Fatal(err)
	}

	if got := sc.World.MaxEffAura(m2.ID); got != 27 {
		t.Fatalf("MaxEffAura = %d, want 27 (20+5+2)", got)
	}

	sc.RunTurn()
	assertWorldValid(t, sc.World)

	// m1 regenerated +2 base aura (1 -> 3) and decayed all three timers by 1.
	if m1.Char.Magic.CurAura != 3 {
		t.Fatalf("m1 CurAura = %d, want 3", m1.Char.Magic.CurAura)
	}
	if m1.Char.Magic.AbilityShroud != 2 || m1.Char.Magic.HinderMeditation != 1 || m1.Char.Magic.HideMage != 1 {
		t.Fatalf("m1 timers = shroud:%d hinder:%d hide:%d, want 2/1/1",
			m1.Char.Magic.AbilityShroud, m1.Char.Magic.HinderMeditation, m1.Char.Magic.HideMage)
	}

	// m2 gained +1 on day 15 in stone circle + 2 (base) + 2 (auraculum) + 1 (ring) + 4 (2^2 staff) = 10.
	if m2.Char.Magic.CurAura != 10 {
		t.Fatalf("m2 CurAura = %d, want 10", m2.Char.Magic.CurAura)
	}
	if findEvent(sc, m2.ID, "aura_stone_ring") == nil {
		t.Fatalf("expected aura_stone_ring event on day 15")
	}

	// AddAura caps at 5 * MaxEffAura (doc/r.texi "Aura").
	sc.World.AddAura(m1.ID, 999)
	if m1.Char.Magic.CurAura != 50 {
		t.Fatalf("AddAura cap = %d, want 50 (5*10)", m1.Char.Magic.CurAura)
	}
}

func TestMeditateTowerAuraculumGolemAndRefusals(t *testing.T) {
	sc := newCombatSkillScenario(t, 21, 32)
	prov := sc.AddProvince(10000, model.SubPlain, "Vale")
	tower := sc.AddSubloc(20000, model.SubTower, "Mage Tower", prov.ID)
	safeCity := sc.AddSubloc(20001, model.SubCity, "Haven", prov.ID)
	safeCity.Subloc.Safe = true
	pl := sc.AddPlayer(500, "Mages", 10)

	// Solo mage in plain with a dirt golem (golems do not break alone check): +2 meditate + 2 monthly = +4.
	plainMage := addMage(sc, 5000, pl.ID, prov.ID, "Solo", 2, 10)
	sc.Teach(plainMage.ID, skills.SkillMeditate)
	sc.Give(plainMage.ID, skills.ItemDirtGolem, 1)

	// Mage alone in tower with auraculum: +6 meditate + 4 monthly = +10 (capped at MaxEffAura=15).
	towerMage := addMage(sc, 5001, pl.ID, tower.ID, "TowerMage", 1, 10)
	sc.Teach(towerMage.ID, skills.SkillMeditate)
	ac, err := sc.World.CreateUniqueItem(towerMage.ID, model.SubNone, "Auraculum")
	if err != nil {
		t.Fatal(err)
	}
	ac.Item.Artifact = &model.Artifact{Param2: 5}
	towerMage.Char.Magic.Auraculum = ac.ID

	// Mage with peasants -> refused as not alone.
	crowded := addMage(sc, 5002, pl.ID, prov.ID, "Crowded", 1, 10)
	sc.Teach(crowded.ID, skills.SkillMeditate)
	sc.Give(crowded.ID, skills.ItemPeasant, 2)

	// Mage already at max aura -> refused.
	fullMage := addMage(sc, 5003, pl.ID, prov.ID, "Full", 10, 10)
	sc.Teach(fullMage.ID, skills.SkillMeditate)

	// Mage in safe haven -> refused.
	safeMage := addMage(sc, 5004, pl.ID, safeCity.ID, "Safe", 1, 10)
	sc.Teach(safeMage.ID, skills.SkillMeditate)

	submit(sc, pl.ID, plainMage.ID, "use 2801")
	submit(sc, pl.ID, towerMage.ID, "use 2801")
	submit(sc, pl.ID, crowded.ID, "use 2801")
	submit(sc, pl.ID, fullMage.ID, "use 2801")
	submit(sc, pl.ID, safeMage.ID, "use 2801")

	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if plainMage.Char.Magic.CurAura != 6 {
		t.Fatalf("plainMage CurAura = %d, want 6 (2 + 2 meditate + 2 regen)", plainMage.Char.Magic.CurAura)
	}
	if towerMage.Char.Magic.CurAura != 11 {
		t.Fatalf("towerMage CurAura = %d, want 11 (1 + 6 meditate + 4 regen)", towerMage.Char.Magic.CurAura)
	}
	if findEvent(sc, crowded.ID, "meditate_not_alone") == nil {
		t.Fatalf("expected meditate_not_alone for mage with peasants")
	}
	if findEvent(sc, fullMage.ID, "meditate_full") == nil {
		t.Fatalf("expected meditate_full for mage at max aura")
	}
	if findEvent(sc, safeMage.ID, "use_safe_haven") == nil {
		t.Fatalf("expected use_safe_haven in safe haven")
	}
}

func TestAdvMedAndHinderMeditation(t *testing.T) {
	// The seed decides the 90% hindrance roll on turn 2; seed 7 drew the
	// 10% once month-end unformed noble IDs drew from the stream (Refs #64).
	sc := newCombatSkillScenario(t, 8, 13)
	prov := sc.AddProvince(10000, model.SubPlain, "Vale")
	tower1 := sc.AddSubloc(20000, model.SubTower, "East Tower", prov.ID)
	tower2 := sc.AddSubloc(20001, model.SubTower, "West Tower", prov.ID)
	pl1 := sc.AddPlayer(500, "Order", 10)
	pl2 := sc.AddPlayer(501, "Rivals", 10)

	// Solo mage in tower1 raises MaxAura via Advanced Meditation [2837].
	solo := addMage(sc, 5000, pl1.ID, tower1.ID, "Hermit", 5, 10)
	sc.Teach(solo.ID, skills.SkillAdvMed)

	// Shared tower2 -> refused.
	shared1 := addMage(sc, 5001, pl1.ID, tower2.ID, "SharedA", 5, 10)
	sc.Teach(shared1.ID, skills.SkillAdvMed)
	sc.AddNoble(5002, pl1.ID, tower2.ID, "Visitor")

	// Hinder target in province -> two casts cap HinderMeditation at 3.
	caster := addMage(sc, 5003, pl2.ID, prov.ID, "Hexer", 10, 10)
	sc.Teach(caster.ID, skills.SkillHinderMed)
	victim := addMage(sc, 5004, pl1.ID, prov.ID, "Victim", 2, 10)
	sc.Teach(victim.ID, skills.SkillMeditate)

	submit(sc, pl1.ID, solo.ID, "use 2837")
	submit(sc, pl1.ID, shared1.ID, "use 2837")
	submit(sc, pl2.ID, caster.ID, fmt.Sprintf("use 2838 %s 2\nuse 2838 %s 2", victim.ID, victim.ID))

	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if solo.Char.Magic.MaxAura != 11 {
		t.Fatalf("solo MaxAura = %d, want 11", solo.Char.Magic.MaxAura)
	}
	if findEvent(sc, shared1.ID, "adv_med_not_tower") == nil {
		t.Fatalf("expected adv_med_not_tower when tower is occupied by another noble")
	}
	// Two casts of 2 capped at 3, then monthly decay -> 2.
	if victim.Char.Magic.HinderMeditation != 2 {
		t.Fatalf("victim HinderMeditation = %d, want 2 (capped at 3 then decayed by 1)", victim.Char.Magic.HinderMeditation)
	}

	// Next turn, set HinderMeditation to 3 (90% fail) and verify victim meditation fails and clears hinder.
	victim.Char.Magic.HinderMeditation = 3
	victim.Char.Magic.CurAura = 2
	submit(sc, pl1.ID, victim.ID, "use 2801")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if victim.Char.Magic.HinderMeditation != 0 {
		t.Fatalf("victim HinderMeditation = %d, want 0 after meditation attempt", victim.Char.Magic.HinderMeditation)
	}
	if findEvent(sc, victim.ID, "meditate_hindered") == nil {
		t.Fatalf("expected meditate_hindered on hindered meditation")
	}
}

func TestShroudViewRevealDetectAndDispel(t *testing.T) {
	sc := newCombatSkillScenario(t, 42, 99)
	prov := sc.AddProvince(10000, model.SubPlain, "Vale")
	pl1 := sc.AddPlayer(500, "Scryers", 10)
	pl2 := sc.AddPlayer(501, "Targets", 10)

	scryer := addMage(sc, 5000, pl1.ID, prov.ID, "Scryer", 30, 30)
	sc.Teach(scryer.ID, skills.SkillViewAura).
		Teach(scryer.ID, skills.SkillRevealMage).
		Teach(scryer.ID, skills.SkillDispelAbil)

	target := addMage(sc, 5001, pl2.ID, prov.ID, "Veiled", 15, 20)
	sc.Teach(target.ID, skills.SkillShroudAbil).
		Teach(target.ID, skills.SkillDetectAbil).
		Teach(target.ID, skills.SkillMeditate)
	// Give target adept Detect ability scry so source and category/learned details are reported.
	if se := sc.World.GetSkillEntry(target.ID, skills.SkillDetectAbil); se != nil {
		se.Experience = 6
	}

	// Turn 1: target raises aura-3 shroud (3 days) and practices detect_abil (7 days, 1 aura).
	// Scryer views aura with 2 aura (blocked by shroud=3) and tries reveal_mage with 3 aura (blocked: 3 <= 3).
	submit(sc, pl2.ID, target.ID, "use 2834 3\nuse 2835")
	submit(sc, pl1.ID, scryer.ID, fmt.Sprintf("wait time 4\nuse 2804 2\nuse 2831 %s 2800 3", target.ID))

	sc.RunTurn()
	assertWorldValid(t, sc.World)

	// Target spent 3 (shroud) + 1 (detect) = 4 aura (15 -> 11 + 2 regen = 13).
	if target.Char.Magic.CurAura != 13 {
		t.Fatalf("target CurAura = %d, want 13", target.Char.Magic.CurAura)
	}
	// Shroud was 3, decayed to 2 at month end.
	if target.Char.Magic.AbilityShroud != 2 {
		t.Fatalf("target AbilityShroud = %d, want 2", target.Char.Magic.AbilityShroud)
	}
	if findEvent(sc, scryer.ID, "reveal_mage_shrouded") == nil {
		t.Fatalf("expected reveal_mage_shrouded when aura <= shroud")
	}
	if findEvent(sc, target.ID, "detect_abil_scry") == nil {
		t.Fatalf("expected target to detect reveal_mage scry attempt")
	}
	if findEvent(sc, target.ID, "detect_abil_view_aura") == nil {
		t.Fatalf("expected target to detect view_aura attempt")
	}

	// Turn 2: scryer dispels target's shroud (3 aura), then casts reveal_mage with 1 aura (succeeds),
	// then dispels again when no shroud exists (costs 0 aura).
	sc.World.Events = nil
	auraBefore := scryer.Char.Magic.CurAura
	submit(sc, pl1.ID, scryer.ID, fmt.Sprintf(
		"use 2836 %s\nuse 2831 %s 2800 1\nuse 2836 %s",
		target.ID, target.ID, target.ID))
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if target.Char.Magic.AbilityShroud != 0 {
		t.Fatalf("target AbilityShroud = %d, want 0 after dispel", target.Char.Magic.AbilityShroud)
	}
	if findEvent(sc, scryer.ID, "dispel_abil_done") == nil {
		t.Fatalf("expected dispel_abil_done")
	}
	if findEvent(sc, scryer.ID, "dispel_abil_none") == nil {
		t.Fatalf("expected dispel_abil_none on second dispel")
	}
	if findEvent(sc, scryer.ID, "reveal_mage_done") == nil {
		t.Fatalf("expected reveal_mage_done after shroud dispelled")
	}
	// Spent 3 (dispel) + 1 (reveal) + 0 (second dispel) = 4, plus +2 monthly regen (capped at 30).
	wantAura := min(auraBefore-4+2, 30)
	if scryer.Char.Magic.CurAura != wantAura {
		t.Fatalf("scryer CurAura = %d, want %d", scryer.Char.Magic.CurAura, wantAura)
	}
}

func TestQuickCastSavePotionAndSpeedup(t *testing.T) {
	sc := newCombatSkillScenario(t, 55, 66)
	prov := sc.AddProvince(10000, model.SubPlain, "Vale")
	pl := sc.AddPlayer(500, "Mages", 10)

	mage := addMage(sc, 5000, pl.ID, prov.ID, "Quick", 20, 20)
	sc.Teach(mage.ID, skills.SkillQuickCast).
		Teach(mage.ID, skills.SkillSaveQuick).
		Teach(mage.ID, skills.SkillShroudAbil)

	// INTENT (doc/r.texi "Speed casting of next spell [2830]", olympia/basic.c:v_quick_cast):
	// requesting 5 aura caps at 3 and charges only 3 aura, not 5.
	// Save speeded cast [2839] costs 3 aura (not speeded by QuickCast) and creates a potion.
	submit(sc, pl.ID, mage.ID, "use 2830 5\nuse 2839")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if mage.Char.Magic.QuickCast != 0 {
		t.Fatalf("QuickCast = %d, want 0 after save_quick", mage.Char.Magic.QuickCast)
	}
	// Spent 3 (quick_cast) + 3 (save_quick) = 6, +2 regen = 16.
	if mage.Char.Magic.CurAura != 16 {
		t.Fatalf("CurAura = %d, want 16 (3+3 spent, +2 regen)", mage.Char.Magic.CurAura)
	}

	var potID id.EntityID
	for _, it := range mage.Items {
		if ie, ok := sc.World.Get(it.Item); ok && ie.Item != nil && ie.Item.Magic != nil &&
			ie.Item.Magic.UseKey == skills.UseKeyQuickCast {
			potID = it.Item
		}
	}
	if potID == id.Zero {
		t.Fatalf("expected quick-cast potion in mage inventory")
	}

	// Turn 2: drink potion (restores QuickCast=3 and destroys potion), then cast
	// Shroud abilities [2834] (normally 3 days) -> sped by 2 days to minimum 1 day!
	sc.World.Events = nil
	submit(sc, pl.ID, mage.ID, fmt.Sprintf("use %s\nuse 2834 2", potID))
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if sc.World.HasItem(mage.ID, potID) != 0 {
		t.Fatalf("expected potion to be consumed")
	}
	if _, exists := sc.World.Get(potID); exists {
		t.Fatalf("expected unique potion entity to be deleted")
	}
	ev := findEvent(sc, mage.ID, "use_quick_cast_speedup")
	if ev == nil {
		t.Fatalf("expected use_quick_cast_speedup event when casting 2834")
	}
	if ev.Data["days"] != 2 {
		t.Fatalf("speedup days = %v, want 2 (3-day spell clamped to 1 day)", ev.Data["days"])
	}
	if mage.Char.Magic.QuickCast != 0 {
		t.Fatalf("QuickCast = %d, want 0 after sped cast", mage.Char.Magic.QuickCast)
	}
}

func TestWriteSpellBookCreationAppendAndIntentFixes(t *testing.T) {
	sc := newCombatSkillScenario(t, 77, 88)
	prov := sc.AddProvince(10000, model.SubPlain, "Vale")
	pl := sc.AddPlayer(500, "Scribes", 10)

	// INTENT (doc/r.texi "Modern magic script [2833]", olympia/basic.c:v_write_spell):
	// Omitting days defaults to 7 BEFORE aura check; with only 10 aura (needs 14),
	// it must fail cleanly without taking gold or blank scrolls.
	lowAura := addMage(sc, 5000, pl.ID, prov.ID, "LowAura", 10, 20)
	sc.Teach(lowAura.ID, skills.SkillWriteBasic).Teach(lowAura.ID, skills.SkillMeditate)
	sc.Give(lowAura.ID, skills.ItemGold, 200).Give(lowAura.ID, skills.ItemBlankScroll, 2)

	// Full scribe creates a 4-day book of Meditate [2801], then appends 3 more days
	// to the same book with no second 100 gold fee (INTENT: fixes C ilist_lookup bug).
	scribe := addMage(sc, 5001, pl.ID, prov.ID, "Scribe", 25, 25)
	sc.Teach(scribe.ID, skills.SkillWriteBasic).
		Teach(scribe.ID, skills.SkillMeditate).
		Teach(scribe.ID, skills.SkillQuickCast) // unteachable subskill (not in 2800 offered)
	sc.Give(scribe.ID, skills.ItemGold, 250).Give(scribe.ID, skills.ItemBlankScroll, 3)

	// Priest with Create Holy Instruction [3508] uses piety, not aura (INTENT).
	priest := sc.AddNoble(5002, pl.ID, prov.ID, "Priest")
	priest.Char.Religion = &model.CharReligion{Priest: skills.SkillBasicReligion, Piety: 6}
	sc.Teach(priest.ID, skills.SkillBasicReligion).
		Teach(priest.ID, skills.SkillWriteReligionB)
	sc.Give(priest.ID, skills.ItemGold, 200).Give(priest.ID, skills.ItemBlankScroll, 2)

	submit(sc, pl.ID, lowAura.ID, "use 2833 2801")
	submit(sc, pl.ID, scribe.ID, "use 2833 2830 2\nuse 2833 2801 4")
	submit(sc, pl.ID, priest.ID, "use 3508 3500 5") // needs 10 piety, has 6 -> fails

	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if findEvent(sc, lowAura.ID, "write_spell_no_aura") == nil {
		t.Fatalf("expected write_spell_no_aura when omitted days defaults to 7 (needs 14 aura)")
	}
	if sc.World.HasItem(lowAura.ID, skills.ItemGold) != 200 || sc.World.HasItem(lowAura.ID, skills.ItemBlankScroll) != 2 {
		t.Fatalf("lowAura lost resources on failed write_spell: gold=%d scrolls=%d",
			sc.World.HasItem(lowAura.ID, skills.ItemGold), sc.World.HasItem(lowAura.ID, skills.ItemBlankScroll))
	}
	if findEvent(sc, scribe.ID, "write_spell_unteachable") == nil {
		t.Fatalf("expected write_spell_unteachable for 2830")
	}
	if findEvent(sc, priest.ID, "write_spell_no_piety") == nil {
		t.Fatalf("expected write_spell_no_piety for religion write skill with insufficient piety")
	}

	var bookID id.EntityID
	for _, it := range scribe.Items {
		if ie, ok := sc.World.Get(it.Item); ok && ie.Subkind == model.SubBook {
			bookID = it.Item
		}
	}
	if bookID == id.Zero {
		t.Fatalf("expected Study Guide book in scribe inventory")
	}
	bookEnt, _ := sc.World.Get(bookID)
	if !slices.Contains(bookEnt.Item.Magic.MayStudy, skills.SkillMeditate) || bookEnt.Item.Magic.OrbUseCount != 4 {
		t.Fatalf("book = may_study:%v days:%d, want [2801] / 4",
			bookEnt.Item.Magic.MayStudy, bookEnt.Item.Magic.OrbUseCount)
	}
	if sc.World.HasItem(scribe.ID, skills.ItemGold) != 150 {
		t.Fatalf("scribe gold = %d, want 150 (paid 100 for new book)", sc.World.HasItem(scribe.ID, skills.ItemGold))
	}

	// Turn 2: append 3 more days to bookID without paying another 100 gold.
	submit(sc, pl.ID, scribe.ID, fmt.Sprintf("use 2833 2801 3 %s", bookID))
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if bookEnt.Item.Magic.OrbUseCount != 7 {
		t.Fatalf("book days after append = %d, want 7", bookEnt.Item.Magic.OrbUseCount)
	}
	if sc.World.HasItem(scribe.ID, skills.ItemGold) != 150 {
		t.Fatalf("scribe gold = %d, want 150 (no gold fee when appending to book)", sc.World.HasItem(scribe.ID, skills.ItemGold))
	}
}

func TestMageMenialAppearCommonTapHealthAndGolems(t *testing.T) {
	sc := newCombatSkillScenario(t, 123, 456)
	prov1 := sc.AddProvince(10000, model.SubPlain, "Rich Vale")
	prov2 := sc.AddProvince(10001, model.SubPlain, "Temple Vale")
	sc.AddSubloc(20000, model.SubTemple, "Shrine", prov2.ID)
	sc.Give(prov1.ID, skills.ItemPeasant, 150).Give(prov1.ID, skills.ItemGold, 22) // enough for 4 full days + partial 5th
	sc.Give(prov2.ID, skills.ItemPeasant, 150).Give(prov2.ID, skills.ItemGold, 100)
	pl := sc.AddPlayer(500, "Mages", 10)

	worker := addMage(sc, 5000, pl.ID, prov1.ID, "Worker", 20, 20)
	sc.Teach(worker.ID, skills.SkillMageMenial).
		Teach(worker.ID, skills.SkillAppearCommon).
		Teach(worker.ID, skills.SkillTapHealth)

	shunned := addMage(sc, 5001, pl.ID, prov2.ID, "Shunned", 10, 10)
	sc.Teach(shunned.ID, skills.SkillMageMenial)

	maker := addMage(sc, 5002, pl.ID, prov1.ID, "GolemMaker", 35, 35)
	sc.Teach(maker.ID, skills.SkillDirtGolem).
		Teach(maker.ID, skills.SkillAdvSorcery).
		Teach(maker.ID, skills.SkillIronGolem)
	sc.Give(maker.ID, sim.ItemIron, 100)

	// Worker performs menial tasks (stops early when prov1's 22 gold runs out),
	// appears common for 3 aura, and taps 4 health -> +4 aura, schedules 20-pt wound.
	submit(sc, pl.ID, worker.ID, "use 2802\nuse 2803 3\nuse 2832 4")
	submit(sc, pl.ID, shunned.ID, "use 2802")
	submit(sc, pl.ID, maker.ID, "use 2841\nuse 3333")

	sc.RunTurn()
	assertWorldValid(t, sc.World)

	// prov1 started with 22 gold plus preMonth peasant production (7 gold) = 29 total;
	// novice earns 5/day, exhausting all 29 gold in 6 days and stopping early on day 7.
	if sc.World.HasItem(worker.ID, skills.ItemGold) != 29 || sc.World.HasItem(prov1.ID, skills.ItemGold) != 0 {
		t.Fatalf("worker/prov1 gold = %d/%d, want 29/0",
			sc.World.HasItem(worker.ID, skills.ItemGold), sc.World.HasItem(prov1.ID, skills.ItemGold))
	}
	if findEvent(sc, worker.ID, "mage_menial_no_gold") == nil {
		t.Fatalf("expected mage_menial_no_gold when province gold runs out mid-task")
	}
	if sc.World.HasItem(prov1.ID, skills.ItemPeasant) <= 150 {
		t.Fatalf("expected mage_menial to attract peasants to province")
	}
	if findEvent(sc, shunned.ID, "mage_menial_temple") == nil {
		t.Fatalf("expected mage_menial_temple refusal in province with temple")
	}
	// Appear common spent 3 aura -> HideMage = 1+3 = 4, decayed to 3 at month end.
	if worker.Char.Magic.HideMage != 3 {
		t.Fatalf("worker HideMage = %d, want 3", worker.Char.Magic.HideMage)
	}
	if sc.World.StackContainsMUUndead(worker.ID) {
		t.Fatalf("expected StackContainsMUUndead=false while HideMage > 0")
	}
	if sc.World.GetEffect(worker.ID, model.EffectTapWound, 0) != 20 {
		t.Fatalf("expected EffectTapWound data=20, got %d", sc.World.GetEffect(worker.ID, model.EffectTapWound, 0))
	}

	// Golems created: 1 dirt golem (with decay effect) and 1 iron golem (100 iron consumed, no decay effect).
	if sc.World.HasItem(maker.ID, skills.ItemDirtGolem) != 1 || sc.World.HasItem(maker.ID, skills.ItemIronGolem) != 1 {
		t.Fatalf("golems = dirt:%d iron:%d, want 1/1",
			sc.World.HasItem(maker.ID, skills.ItemDirtGolem), sc.World.HasItem(maker.ID, skills.ItemIronGolem))
	}
	if sc.World.HasItem(maker.ID, sim.ItemIron) != 0 {
		t.Fatalf("expected 100 iron consumed for iron golem")
	}
	if sc.World.GetEffect(maker.ID, model.EffectKillDirtGolem, 0) != 1 {
		t.Fatalf("expected EffectKillDirtGolem on maker")
	}

	// Run 2 more turns (60 days) so EffectTapWound definitely fires and wounds worker.
	wounded := false
	for range 2 {
		sc.RunTurn()
		assertWorldValid(t, sc.World)
		if findEvent(sc, worker.ID, "tap_wound") != nil {
			wounded = true
		}
	}
	if !wounded {
		t.Fatalf("expected EffectTapWound to fire within 60 days")
	}
}

func TestTranceTeleportItemAndCombatSpellConfig(t *testing.T) {
	sc := newCombatSkillScenario(t, 88, 99)
	reg1 := &model.Entity{ID: 1000, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Mainland", Loc: &model.Location{}}
	reg2 := &model.Entity{ID: 1001, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Far Isle", Loc: &model.Location{}}
	_ = sc.World.Add(reg1)
	_ = sc.World.Add(reg2)
	provA := sc.AddProvince(10000, model.SubPlain, "West")
	provB := sc.AddProvince(10001, model.SubPlain, "East")
	provFar := sc.AddProvince(10002, model.SubPlain, "Island")
	_ = sc.World.SetWhere(provA.ID, reg1.ID)
	_ = sc.World.SetWhere(provB.ID, reg1.ID)
	_ = sc.World.SetWhere(provFar.ID, reg2.ID)
	safeCity := sc.AddSubloc(20000, model.SubCity, "Safe Port", provA.ID)
	safeCity.Subloc.Safe = true

	pl := sc.AddPlayer(500, "Sorcerers", 10)

	// Trance restores aura to MaxEffAura and cures injury & sickness.
	trancer := addMage(sc, 5000, pl.ID, provA.ID, "Trancer", 2, 18)
	trancer.Char.Health = 45
	trancer.Char.Sick = true
	sc.Teach(trancer.ID, skills.SkillAdvSorcery).Teach(trancer.ID, skills.SkillTrance)

	// Teleport items across provinces in same region, blocked across ocean, respects have-left and weight aura cost.
	sender := addMage(sc, 5001, pl.ID, provA.ID, "Sender", 20, 20)
	sc.Teach(sender.ID, skills.SkillAdvSorcery).Teach(sender.ID, skills.SkillTeleportItem)
	sc.Give(sender.ID, sim.ItemGold, 100).Give(sender.ID, sim.ItemWood, 10) // wood weight=30 -> 10 wood = 300 wt -> 3+1=4 aura
	recvNear := sc.AddNoble(5002, pl.ID, provB.ID, "NearRecv")
	recvFar := sc.AddNoble(5003, pl.ID, provFar.ID, "FarRecv")

	// Combat spell configuration works even in a safe haven at 0 aura (INTENT).
	safeBattler := addMage(sc, 5004, pl.ID, safeCity.ID, "Planner", 0, 15)
	sc.Teach(safeBattler.ID, skills.SkillLightningBolt)

	submit(sc, pl.ID, trancer.ID, "trance")
	submit(sc, pl.ID, sender.ID, fmt.Sprintf(
		"use 3331 %s 1 0 25\nuse 3331 %s 77 10\nuse 3331 %s 1 10",
		recvNear.ID, recvNear.ID, recvFar.ID))
	submit(sc, pl.ID, safeBattler.ID, "use 2840 1 2 4 11")

	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if trancer.Char.Magic.CurAura != 18 || trancer.Char.Health != 100 || trancer.Char.Sick {
		t.Fatalf("trancer after trance = aura:%d health:%d sick:%v, want 18/100/false",
			trancer.Char.Magic.CurAura, trancer.Char.Health, trancer.Char.Sick)
	}
	if sc.World.HasItem(recvNear.ID, sim.ItemGold) != 75 || sc.World.HasItem(sender.ID, sim.ItemGold) != 25 {
		t.Fatalf("gold teleport = recv:%d sender:%d, want 75/25",
			sc.World.HasItem(recvNear.ID, sim.ItemGold), sc.World.HasItem(sender.ID, sim.ItemGold))
	}
	if sc.World.HasItem(recvNear.ID, sim.ItemWood) != 10 {
		t.Fatalf("wood teleport = %d, want 10", sc.World.HasItem(recvNear.ID, sim.ItemWood))
	}
	if sc.World.HasItem(recvFar.ID, sim.ItemGold) != 0 {
		t.Fatalf("expected ocean teleport to be blocked")
	}
	if findEvent(sc, sender.ID, "cast_blocked") == nil {
		t.Fatalf("expected cast_blocked across ocean")
	}
	// Spent 3 (gold, 0 weight) + 4 (10 wood = 300 weight -> 3+1) = 7 aura, +2 regen = 15.
	if sender.Char.Magic.CurAura != 15 {
		t.Fatalf("sender CurAura = %d, want 15", sender.Char.Magic.CurAura)
	}

	// Safe battler rejected round 1 and 11, kept rounds 2 and 4.
	if sc.World.HasCombatSpellRound(safeBattler.ID, skills.SkillLightningBolt, 1) ||
		!sc.World.HasCombatSpellRound(safeBattler.ID, skills.SkillLightningBolt, 2) ||
		!sc.World.HasCombatSpellRound(safeBattler.ID, skills.SkillLightningBolt, 4) ||
		sc.World.HasCombatSpellRound(safeBattler.ID, skills.SkillLightningBolt, 3) {
		t.Fatalf("unexpected combat spell round schedule on safeBattler")
	}
	if findEvent(sc, safeBattler.ID, "combat_spell_round_one") == nil ||
		findEvent(sc, safeBattler.ID, "combat_spell_round_max") == nil {
		t.Fatalf("expected round 1 and round > 10 rejection events")
	}

	// Clearing combat spell with no args removes all rounds.
	submit(sc, pl.ID, safeBattler.ID, "use 2840")
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	if sc.World.HasCombatSpellRound(safeBattler.ID, skills.SkillLightningBolt, 2) ||
		sc.World.HasCombatSpellRound(safeBattler.ID, skills.SkillLightningBolt, 4) {
		t.Fatalf("expected combat spell rounds cleared")
	}
}
