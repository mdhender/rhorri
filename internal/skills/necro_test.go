// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

func addNecro(sc *simtest.Scenario, eid, pl, loc id.EntityID, name string, curAura, maxAura int) *model.Entity {
	n := sc.AddNoble(eid, pl, loc, name)
	n.Char.Magic = &model.CharMagic{
		Magician: true,
		CurAura:  curAura,
		MaxAura:  maxAura,
	}
	sc.Teach(eid, skills.SkillNecromancy)
	return n
}

func TestRaiseCorpsesAndSummonGhostWarriors(t *testing.T) {
	// INTENT: doc/r.texi "Raise undead [3202]" documents COLLECT 31 as the
	// Raise undead [3202] skill; olympia/produce.c:336 left skill=0 in
	// harv_tbl. Verify skill 3202 is required for COLLECT 31 and USE 3202 works.
	sc := newCombatSkillScenario(t, 301, 302)
	prov := sc.AddProvince(10000, model.SubPlain, "Ashen Vale")
	grave := sc.AddSubloc(20000, model.SubGraveyard, "Old Barrows", prov.ID)
	sc.Give(grave.ID, skills.ItemCorpse, 10)
	pl := sc.AddPlayer(500, "Necros", 5)

	necro := addNecro(sc, 5000, pl.ID, grave.ID, "Graveraiser", 5, 10)
	sc.Teach(necro.ID, skills.SkillRaiseCorpses)
	sc.Teach(necro.ID, skills.SkillSummonGhost)
	mortal := sc.AddNoble(5001, pl.ID, grave.ID, "PeasantLord")

	// Refusal: mortal without 3202 cannot COLLECT 31; necro without aura cannot MAKE 18.
	noAura := addNecro(sc, 5002, pl.ID, grave.ID, "Drained", 0, 10)
	sc.Teach(noAura.ID, skills.SkillSummonGhost)

	sc.SubmitOrders(fmt.Sprintf(
		"begin %s\nunit %s\nuse 3202 3\nmake 18 2\nunit %s\ncollect 31 2\nunit %s\nmake 18 1\nend\n",
		pl.ID, necro.ID, mortal.ID, noAura.ID,
	))
	sc.RunTurn()

	if got := sc.World.HasItem(necro.ID, skills.ItemCorpse); got != 3 {
		t.Fatalf("necro undead raised = %d, want 3", got)
	}
	if got := sc.World.HasItem(mortal.ID, skills.ItemCorpse); got != 0 {
		t.Fatalf("mortal without 3202 raised %d undead, want 0", got)
	}
	if findEvent(sc, mortal.ID, "harvest_missing_skill") == nil {
		t.Fatalf("expected harvest_missing_skill for mortal running COLLECT 31 without 3202")
	}
	// MAKE 18 2 summons 4 ghost warriors (2 per day, 1 aura per day), then
	// end-of-month ghostWarriorDecay evaporates 1 -> 3 remain.
	if got := sc.World.HasItem(necro.ID, skills.ItemGhostWarrior); got != 3 {
		t.Fatalf("necro ghost warriors after summon(4) + monthly decay(1) = %d, want 3", got)
	}
	if findEvent(sc, necro.ID, "ghost_warrior_decay") == nil {
		t.Fatalf("expected ghost_warrior_decay event at month end")
	}
	if findEvent(sc, noAura.ID, "make_missing_aura") == nil {
		t.Fatalf("expected make_missing_aura when summoning ghost warriors with 0 aura")
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed: %v", diags)
	}
}

func TestUndeadLordRenewAndBanish(t *testing.T) {
	sc := newCombatSkillScenario(t, 303, 304)
	prov := sc.AddProvince(10000, model.SubPlain, "Wasteland")
	grave := sc.AddSubloc(20000, model.SubGraveyard, "Crypt", prov.ID)
	sc.Give(grave.ID, skills.ItemUndeadCookie, 1)
	pl := sc.AddPlayer(500, "Cabal", 5)

	necro := addNecro(sc, 5000, pl.ID, grave.ID, "Summoner", 25, 25)
	sc.Teach(necro.ID, skills.SkillUndeadLord)
	sc.Teach(necro.ID, skills.SkillRenewUndead)
	sc.Teach(necro.ID, skills.SkillBanishUndead)

	outsider := addNecro(sc, 5001, pl.ID, prov.ID, "PlainsMage", 10, 10)
	sc.Teach(outsider.ID, skills.SkillUndeadLord)

	// Summon demon lord with 6 aura (rating 220); outsider in plain is refused.
	sc.SubmitOrders(fmt.Sprintf(
		"begin %s\nunit %s\nuse 3231 6\nunit %s\nuse 3231 3\nend\n",
		pl.ID, necro.ID, outsider.ID,
	))
	sc.RunTurn()

	if findEvent(sc, outsider.ID, "cookie_wrong_loc") == nil {
		t.Fatalf("expected cookie_wrong_loc for summoning demon lord outside graveyard")
	}
	if sc.World.HasItem(grave.ID, skills.ItemUndeadCookie) != 0 {
		t.Fatalf("expected graveyard undead cookie to be consumed")
	}

	var dl *model.Entity
	for _, ch := range sc.World.ByKind(model.KindChar) {
		if ch.Subkind == model.SubDemonLord {
			dl = ch
			break
		}
	}
	if dl == nil {
		t.Fatalf("expected demon lord entity to be summoned")
	}
	if dl.Char.Attack != 220 || dl.Char.Defense != 220 {
		t.Fatalf("demon lord combat stats = (%d,%d), want (220,220)", dl.Char.Attack, dl.Char.Defense)
	}
	// Bound for 5 months, one of which passes at the end of this turn
	// (olympia/day.c:loyalty_decay, LOY_summon).
	if dl.Char.LoyaltyKind != model.LoySummon || dl.Char.LoyaltyRate != 4 {
		t.Fatalf("demon lord loyalty = (%v,%d), want (LoySummon,4)", dl.Char.LoyaltyKind, dl.Char.LoyaltyRate)
	}
	if corpses := sc.World.HasItem(dl.ID, skills.ItemCorpse); corpses < 15 || corpses > 25 {
		t.Fatalf("demon lord undead retinue = %d, want 15..25", corpses)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after summon: %v", diags)
	}

	// Second summon in same graveyard fails (cookie depleted).
	// INTENT: doc/r.texi "Renew demon bond [3232]" says renewal adds 4 months
	// capped at 8 (min(rate+4, 8)), whereas olympia/necro.c:63 used max(rate+4, 8).
	// Check both below-cap (2 -> 6) and at-cap (6 -> 8).
	dl.Char.LoyaltyRate = 2
	sc.SubmitOrders(fmt.Sprintf(
		"begin %s\nunit %s\nuse 3231 3\nuse 3232 %s\nuse 3232 %s\nend\n",
		pl.ID, necro.ID, dl.ID, dl.ID,
	))
	sc.RunTurn()

	if findEvent(sc, necro.ID, "cookie_depleted") == nil {
		t.Fatalf("expected cookie_depleted on second summon in same graveyard")
	}
	// 2 -> 6 -> 8, less the month that passes at the end of the turn.
	if dl.Char.LoyaltyRate != 7 {
		t.Fatalf("demon lord bond after 2->6->8 renewals and a month = %d, want 7", dl.Char.LoyaltyRate)
	}
	// Verify the intermediate renewal emitted months=6 (not 8 from C's max bug).
	sawSix := false
	for _, ev := range sc.World.Events {
		if ev.Actor == necro.ID && ev.Code == "renew_undead_done" && ev.Data["months"] == 6 {
			sawSix = true
			break
		}
	}
	if !sawSix {
		t.Fatalf("expected first renewal from 2 to set bond to 6 months (min(2+4,8)), not 8")
	}

	// Banish demon lord [3233] destroys it and returns ItemUndeadCookie to grave.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nuse 3233 %s\nend\n", pl.ID, necro.ID, dl.ID))
	sc.RunTurn()

	if _, exists := sc.World.Get(dl.ID); exists {
		t.Fatalf("expected banished demon lord to be removed from world")
	}
	if sc.World.HasItem(grave.ID, skills.ItemUndeadCookie) != 1 {
		t.Fatalf("expected ItemUndeadCookie to return to home graveyard after banish")
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after banish: %v", diags)
	}
}

func TestEatDeadBodyLostSoulAntipathyAndRefusals(t *testing.T) {
	sc := newCombatSkillScenario(t, 305, 306)
	sc.World.System.MPAntipathy = true
	prov := sc.AddProvince(10000, model.SubPlain, "Carrion Field")
	pl1 := sc.AddPlayer(500, "Eaters", 5)
	pl2 := sc.AddPlayer(501, "Victims", 5)

	necro := addNecro(sc, 5000, pl1.ID, prov.ID, "Ghoul", 20, 40)
	sc.Teach(necro.ID, skills.SkillEatDead)
	sc.Give(necro.ID, skills.ItemRatspiderVenom, 3)

	// Victim 1: a noble knowing Stealth + SpyInv, AdvSorcery (excluded), and a religion school (excluded).
	victim := sc.AddNoble(5001, pl2.ID, prov.ID, "ScholarPriest")
	sc.Teach(victim.ID, skills.SkillStealth)
	sc.Teach(victim.ID, skills.SkillSpyInv)
	sc.Teach(victim.ID, skills.SkillAdvSorcery)
	sc.Teach(victim.ID, skills.SkillBasicReligion)
	sc.Teach(victim.ID, skills.SkillWriteReligionB)
	combat.KillChar(sc.Engine, victim.ID, id.Zero, combat.DeathBody)

	// Pick up the dead body so necro possesses it.
	sc.World.SubItem(prov.ID, victim.ID, 1)
	_ = sc.World.AddItem(necro.ID, victim.ID, 1)
	victim.Item.WhoHas = necro.ID

	// Victim 2: a captured lost soul knowing Trading.
	hadesReg := &model.Entity{ID: id.EntityID(1001), Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Hades"}
	_ = sc.World.Add(hadesReg)
	hadesPit := &model.Entity{ID: id.EntityID(10001), Kind: model.KindLoc, Subkind: model.SubUnder, Name: "Pit", Loc: &model.Location{}}
	_ = sc.World.Add(hadesPit)
	_ = sc.World.SetWhere(hadesPit.ID, hadesReg.ID)
	sc.World.System.HadesRegion = hadesReg.ID
	sc.World.System.HadesPit = hadesPit.ID

	soul := sc.AddNoble(5002, pl2.ID, prov.ID, "WanderingSoul")
	sc.Teach(soul.ID, skills.SkillTrading)
	combat.KillChar(sc.Engine, soul.ID, id.Zero, combat.DeathSoul)
	_ = sc.World.SetWhere(soul.ID, prov.ID)
	_ = sc.World.JoinStack(soul.ID, necro.ID)
	soul.Char.Prisoner = true

	// INTENT: olympia/necro.c:v_eat_dead has no else branch for non-item/non-char IDs.
	// Passing prov.ID must be rejected cleanly with eat_dead_invalid.
	npsBefore := pl2.Player.NoblePoints
	auraBefore := sc.World.CurAura(necro.ID)
	sc.SubmitOrders(fmt.Sprintf(
		"begin %s\nunit %s\nuse 3234 %s\nuse 3234 %s\nuse 3234 %s\nend\n",
		pl1.ID, necro.ID, prov.ID, victim.ID, soul.ID,
	))
	sc.RunTurn()

	if findEvent(sc, necro.ID, "eat_dead_invalid") == nil {
		t.Fatalf("expected eat_dead_invalid when passing a province ID to USE 3234")
	}
	if sc.World.HasSkill(necro.ID, skills.SkillStealth) != model.SkillKnown ||
		sc.World.HasSkill(necro.ID, skills.SkillSpyInv) != model.SkillKnown {
		t.Fatalf("expected necro to absorb Stealth and SpyInv from dead body")
	}
	if sc.World.HasSkill(necro.ID, skills.SkillTrading) != model.SkillKnown {
		t.Fatalf("expected necro to absorb Trading from captured lost soul")
	}
	if sc.World.HasSkill(necro.ID, skills.SkillAdvSorcery) == model.SkillKnown {
		t.Fatalf("AdvSorcery [3300] must not be absorbed via eat_dead")
	}
	if sc.World.HasSkill(necro.ID, skills.SkillBasicReligion) == model.SkillKnown ||
		sc.World.HasSkill(necro.ID, skills.SkillWriteReligionB) == model.SkillKnown {
		t.Fatalf("religion skills must not be absorbed via eat_dead")
	}
	if _, exists := sc.World.Get(victim.ID); exists {
		t.Fatalf("expected consumed dead body to be destroyed")
	}
	if _, exists := sc.World.Get(soul.ID); exists {
		t.Fatalf("expected consumed lost soul to be destroyed")
	}
	if findEvent(sc, pl2.ID, "noble_passed_on") != nil {
		t.Fatalf("expected eat_dead to inhibit noble_passed_on NP return")
	}
	// pl2 receives +1 monthly turn NP only, not +1 from the defiled body.
	if pl2.Player.NoblePoints != npsBefore+1 {
		t.Fatalf("expected eat_dead to inhibit NP return to old lord (monthly +1 only): before=%d after=%d", npsBefore, pl2.Player.NoblePoints)
	}
	if findEvent(sc, pl2.ID, "spirit_defiled") == nil {
		t.Fatalf("expected spirit_defiled notification to old lord")
	}
	if findEvent(sc, necro.ID, "eat_dead_priest_aura") == nil {
		t.Fatalf("expected +15 aura antipathy bonus when consuming a priest")
	}
	// Spent 5+5=10 aura, gained +15 from priest antipathy (+ monthly regen): net aura > auraBefore.
	if sc.World.CurAura(necro.ID) <= auraBefore {
		t.Fatalf("expected net aura increase from priest antipathy bonus: before=%d after=%d", auraBefore, sc.World.CurAura(necro.ID))
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after eat_dead: %v", diags)
	}
}

func TestEatDeadSicknessAndArtSickness(t *testing.T) {
	// Find a deterministic seed where eat_dead triggers sickness, and confirm
	// ArtSickness prevents falling ill under the same seed.
	var sickSeed uint64
	for seed := uint64(1); seed <= 200; seed++ {
		sc := newCombatSkillScenario(t, seed, seed+1)
		prov := sc.AddProvince(10000, model.SubPlain, "Mire")
		pl := sc.AddPlayer(500, "Eaters", 5)
		necro := addNecro(sc, 5000, pl.ID, prov.ID, "Ghoul", 10, 10)
		sc.Teach(necro.ID, skills.SkillEatDead)
		sc.Give(necro.ID, skills.ItemRatspiderVenom, 1)
		body := sc.AddNoble(5001, pl.ID, prov.ID, "Body")
		combat.KillChar(sc.Engine, body.ID, id.Zero, combat.DeathBody)
		sc.World.SubItem(prov.ID, body.ID, 1)
		_ = sc.World.AddItem(necro.ID, body.ID, 1)
		body.Item.WhoHas = necro.ID

		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nuse 3234 %s\nend\n", pl.ID, necro.ID, body.ID))
		sc.RunTurn()
		if findEvent(sc, necro.ID, "eat_dead_sick") != nil {
			sickSeed = seed
			break
		}
	}
	if sickSeed == 0 {
		t.Fatalf("expected eat_dead sickness roll to trigger within 200 seeds")
	}

	// Re-run with the exact same seed while holding an ArtSickness amulet: must stay healthy.
	sc := newCombatSkillScenario(t, sickSeed, sickSeed+1)
	prov := sc.AddProvince(10000, model.SubPlain, "Mire")
	pl := sc.AddPlayer(500, "Eaters", 5)
	necro := addNecro(sc, 5000, pl.ID, prov.ID, "Ghoul", 10, 10)
	sc.Teach(necro.ID, skills.SkillEatDead)
	sc.Give(necro.ID, skills.ItemRatspiderVenom, 1)
	amulet, err := sc.World.CreateUniqueItem(necro.ID, model.SubNone, "Health Charm")
	if err != nil {
		t.Fatal(err)
	}
	amulet.Item.Artifact = &model.Artifact{Type: model.ArtSickness}
	body := sc.AddNoble(5001, pl.ID, prov.ID, "Body")
	combat.KillChar(sc.Engine, body.ID, id.Zero, combat.DeathBody)
	sc.World.SubItem(prov.ID, body.ID, 1)
	_ = sc.World.AddItem(necro.ID, body.ID, 1)
	body.Item.WhoHas = necro.ID

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nuse 3234 %s\nend\n", pl.ID, necro.ID, body.ID))
	sc.RunTurn()
	if findEvent(sc, necro.ID, "eat_dead_sick") != nil || necro.Char.Sick {
		t.Fatalf("expected ArtSickness artifact to prevent eat_dead illness")
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after eat_dead sickness test: %v", diags)
	}
}

func TestExhumeDisabledAndEnabled(t *testing.T) {
	sc := newCombatSkillScenario(t, 307, 308)
	prov := sc.AddProvince(10000, model.SubPlain, "Moor")
	grave := sc.AddSubloc(20000, model.SubGraveyard, "Barrow", prov.ID)
	pl := sc.AddPlayer(500, "Diggers", 5)

	digger := sc.AddNoble(5000, pl.ID, grave.ID, "Gravedigger")
	dead1 := sc.AddNoble(5001, pl.ID, prov.ID, "CorpseOne")
	dead2 := sc.AddNoble(5002, pl.ID, prov.ID, "CorpseTwo")
	combat.KillChar(sc.Engine, dead1.ID, id.Zero, combat.DeathBody)
	combat.KillChar(sc.Engine, dead2.ID, id.Zero, combat.DeathBody)
	// Place both bodies in the graveyard.
	for _, b := range []*model.Entity{dead1, dead2} {
		sc.World.SubItem(prov.ID, b.ID, 1)
		_ = sc.World.AddItem(grave.ID, b.ID, 1)
		b.Item.WhoHas = grave.ID
	}

	// Default AllowExhume=false refuses EXHUME.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexhume %s\nend\n", pl.ID, digger.ID, dead1.ID))
	sc.RunTurn()
	if findEvent(sc, digger.ID, "exhume_disabled") == nil {
		t.Fatalf("expected exhume_disabled when AllowExhume is false")
	}

	// Enable AllowExhume; same-turn death must still be refused until next month.
	sc.World.System.AllowExhume = true
	dead1.Char.DeathTime.Turn = sc.World.System.Clock.Turn + 1 // turn 2 (the turn we are about to run)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexhume %s\nexhume\nend\n", pl.ID, digger.ID, dead1.ID))
	sc.RunTurn()

	if findEvent(sc, digger.ID, "exhume_too_soon") == nil {
		t.Fatalf("expected exhume_too_soon for body that died on the same turn")
	}
	// No-arg EXHUME picks dead2 (died turn 1 < turn 2).
	if sc.World.HasItem(digger.ID, dead2.ID) != 1 || dead2.Item.WhoHas != digger.ID {
		t.Fatalf("expected no-arg EXHUME to exhume dead2 into digger's inventory")
	}
	// Next turn, specific EXHUME dead1 succeeds.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexhume %s\nend\n", pl.ID, digger.ID, dead1.ID))
	sc.RunTurn()
	if sc.World.HasItem(digger.ID, dead1.ID) != 1 || dead1.Item.WhoHas != digger.ID {
		t.Fatalf("expected EXHUME %s to transfer body to digger on following turn", dead1.ID)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after exhume: %v", diags)
	}
}

func TestAuraBlastAbsorbReflectAndProtections(t *testing.T) {
	sc := newCombatSkillScenario(t, 309, 310)
	prov := sc.AddProvince(10000, model.SubPlain, "Arena")
	safeCity := sc.AddSubloc(20000, model.SubCity, "Sanctuary", prov.ID)
	safeCity.Subloc.Safe = true
	pl1 := sc.AddPlayer(500, "Blasters", 5)
	pl2 := sc.AddPlayer(501, "Targets", 5)

	caster := addNecro(sc, 5000, pl1.ID, prov.ID, "Blaster", 30, 30)
	sc.Teach(caster.ID, skills.SkillAuraBlast)

	plainTarget := sc.AddNoble(5001, pl2.ID, prov.ID, "Target")
	absorber := addNecro(sc, 5002, pl2.ID, prov.ID, "Absorber", 4, 20)
	sc.Teach(absorber.ID, skills.SkillAbsorbBlast)
	artTarget := sc.AddNoble(5003, pl2.ID, prov.ID, "Shielded")
	shield, err := sc.World.CreateUniqueItem(artTarget.ID, model.SubNone, "Blast Ward")
	if err != nil {
		t.Fatal(err)
	}
	shield.Item.Artifact = &model.Artifact{Type: model.ArtProtSkill, Param1: int(skills.SkillAuraBlast)}
	safeTarget := sc.AddNoble(5004, pl2.ID, safeCity.ID, "Citizen")

	// 1. Blast plainTarget with 15 aura -> 30 damage; blast absorber (absorb mode) with 6 aura -> +3 aura, 0 damage;
	// 2. Blast artTarget with 4 aura -> 0 damage; blast safeTarget -> refused (safe haven).
	// Wait until day 25 so monthly healing does not restore plainTarget to 100 before turn end.
	sc.SubmitOrders(fmt.Sprintf(
		"begin %s\nunit %s\nwait day 25\nuse 3203 %s 15\nuse 3203 %s 6\nuse 3203 %s 4\nuse 3203 %s 4\nend\n",
		pl1.ID, caster.ID, plainTarget.ID, absorber.ID, artTarget.ID, safeTarget.ID,
	))
	sc.RunTurn()

	if plainTarget.Char.Health >= 100 {
		t.Fatalf("expected plainTarget to take aura blast damage, health=%d", plainTarget.Char.Health)
	}
	if findEvent(sc, caster.ID, "aura_blast_absorbed") == nil {
		t.Fatalf("expected absorber to absorb the aura blast")
	}
	if absorber.Char.Health != 100 {
		t.Fatalf("absorber health = %d, want 100", absorber.Char.Health)
	}
	if findEvent(sc, artTarget.ID, "aura_blast_art_prot") == nil || artTarget.Char.Health != 100 {
		t.Fatalf("expected artifact protection to block aura blast")
	}
	if findEvent(sc, caster.ID, "aura_blast_safe") == nil && findEvent(sc, caster.ID, "cast_not_in_range") == nil {
		t.Fatalf("expected refusal when targeting noble in safe haven")
	}

	// Now absorber enables reflection via USE 3235 1; caster blasts with all aura leaving 2 ->
	// caster has 2 aura left and takes reflected damage!
	caster.Char.Magic.CurAura = 10
	casterHealthBefore := caster.Char.Health
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nuse 3235 1\nend\n", pl2.ID, absorber.ID))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwait day 26\nuse 3203 %s 0 2\nend\n", pl1.ID, caster.ID, absorber.ID))
	sc.RunTurn()

	if !absorber.Char.Magic.AuraReflect {
		t.Fatalf("expected USE 3235 1 to set AuraReflect=true")
	}
	if findEvent(sc, caster.ID, "aura_blast_reflected") == nil {
		t.Fatalf("expected aura_blast_reflected event")
	}
	if caster.Char.Health >= casterHealthBefore {
		t.Fatalf("expected reflected blast to wound caster: before=%d after=%d", casterHealthBefore, caster.Char.Health)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after aura blast tests: %v", diags)
	}
}

func TestCreateFleshGolemAndDecay(t *testing.T) {
	sc := newCombatSkillScenario(t, 311, 312)
	prov := sc.AddProvince(10000, model.SubPlain, "Lab")
	pl1 := sc.AddPlayer(500, "Creators", 5)
	pl2 := sc.AddPlayer(501, "Donors", 5)

	necro := addNecro(sc, 5000, pl1.ID, prov.ID, "Victor", 20, 20)
	sc.Teach(necro.ID, skills.SkillFleshGolem)

	donor := sc.AddNoble(5001, pl2.ID, prov.ID, "Donor")
	combat.KillChar(sc.Engine, donor.ID, id.Zero, combat.DeathBody)
	sc.World.SubItem(prov.ID, donor.ID, 1)
	_ = sc.World.AddItem(necro.ID, donor.ID, 1)
	donor.Item.WhoHas = necro.ID

	npsBefore := pl2.Player.NoblePoints
	sc.SubmitOrders(fmt.Sprintf(
		"begin %s\nunit %s\nuse 3237 %s\nuse 3237 %s\nend\n",
		pl1.ID, necro.ID, prov.ID, donor.ID,
	))
	sc.RunTurn()

	if findEvent(sc, necro.ID, "flesh_golem_not_body") == nil {
		t.Fatalf("expected flesh_golem_not_body when targeting non-body entity")
	}
	if sc.World.HasItem(necro.ID, skills.ItemFleshGolem) != 1 {
		t.Fatalf("expected 1 flesh golem created, got %d", sc.World.HasItem(necro.ID, skills.ItemFleshGolem))
	}
	if _, exists := sc.World.Get(donor.ID); exists {
		t.Fatalf("expected donor dead body to be consumed")
	}
	// Unlike eat_dead, Create Flesh Golem leaves OldLord intact so donor's player regains +1 NP
	// (on top of +1 monthly turn NP -> +2 total).
	if findEvent(sc, pl2.ID, "noble_passed_on") == nil {
		t.Fatalf("expected noble_passed_on event for donor faction")
	}
	if pl2.Player.NoblePoints != npsBefore+2 {
		t.Fatalf("expected +1 monthly and +1 body NP returned to donor faction: before=%d after=%d", npsBefore, pl2.Player.NoblePoints)
	}
	// Verify decay effect is attached and crumbles the flesh golem on its last day.
	foundEff := false
	for i := range necro.Effects {
		if necro.Effects[i].Type == model.EffectKillFleshGolem {
			foundEff = true
			if necro.Effects[i].Days < 300 {
				t.Fatalf("expected ~1-year decay effect, got %d days", necro.Effects[i].Days)
			}
			necro.Effects[i].Days = 1
		}
	}
	if !foundEff {
		t.Fatalf("expected EffectKillFleshGolem to be attached to caster")
	}
	sc.RunTurn()
	if sc.World.HasItem(necro.ID, skills.ItemFleshGolem) != 0 {
		t.Fatalf("expected flesh golem to crumble when EffectKillFleshGolem expires")
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after flesh golem test: %v", diags)
	}
}
