// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package skills implements TAG's skill system: the USE dispatcher, skill
// experience, timed effect behavior, and how nobles learn, teach, practice,
// and forget skills (olympia/use.c, olympia/effect.c, olympia/trading.c).
//
// Register attaches the package to a sim.Engine; internal/game calls it for
// every engine it builds.
package skills

import (
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Skill ids referred to by name (olympia/oly.h).
const (
	SkillShipcraft      id.EntityID = 1000
	SkillCombat         id.EntityID = 1100
	SkillFightToDeath   id.EntityID = 1102
	SkillTrainSwordsmen id.EntityID = 1105
	SkillAttackTactics  id.EntityID = 1131
	SkillDefenseTactics id.EntityID = 1132
	SkillUseBeasts      id.EntityID = 1195
	SkillStealth        id.EntityID = 1200
	SkillPettyThief     id.EntityID = 1201
	SkillSpyInv         id.EntityID = 1202
	SkillSpySkills      id.EntityID = 1203
	SkillSpyLord        id.EntityID = 1204
	SkillHideLord       id.EntityID = 1205
	SkillFindRich       id.EntityID = 1230
	SkillTorture        id.EntityID = 1231
	SkillCloakTrade     id.EntityID = 1232
	SkillSneakBuild     id.EntityID = 1233
	SkillHideSelf       id.EntityID = 1290
	SkillConcealNation  id.EntityID = 1291
	SkillAssassinate    id.EntityID = 1292
	SkillPersuasion     id.EntityID = 1300
	SkillBribeNoble     id.EntityID = 1301
	SkillRaiseMob       id.EntityID = 1302
	SkillRallyMob       id.EntityID = 1303
	SkillPersuadeOath   id.EntityID = 1330
	SkillInciteMob      id.EntityID = 1331
	SkillGrowPop        id.EntityID = 1390
	SkillConstruction   id.EntityID = 1400
	SkillAlchemy        id.EntityID = 1500
	SkillBrewHeal       id.EntityID = 1501
	SkillBrewDeath      id.EntityID = 1502
	SkillBrewSlave      id.EntityID = 1531
	SkillRecordSkill    id.EntityID = 1532
	SkillLeadToGold     id.EntityID = 1533
	SkillBrewWeightless id.EntityID = 1590
	SkillBrewFiery      id.EntityID = 1591
	SkillForestry       id.EntityID = 1600
	SkillImproveOpium   id.EntityID = 1631
	SkillMining         id.EntityID = 1700
	SkillTrading        id.EntityID = 1800
	SkillIncreaseDemand id.EntityID = 1802
	SkillDecreaseDemand id.EntityID = 1803
	SkillIncreaseSupply id.EntityID = 1804
	SkillDecreaseSupply id.EntityID = 1805
	SkillSmuggleGoods   id.EntityID = 1830
	SkillSmuggleMen     id.EntityID = 1831
	SkillHideMoney      id.EntityID = 1890
	SkillHideItem       id.EntityID = 1891
	SkillRanger         id.EntityID = 1900
	SkillSpotHidden     id.EntityID = 1901
	SkillArchery        id.EntityID = 1902
	SkillFindFood       id.EntityID = 1903
	SkillProtectNoble   id.EntityID = 1990
	SkillEres           id.EntityID = 2000
	SkillFierceWind     id.EntityID = 2030
	SkillDissipateStorm id.EntityID = 2031
	SkillRenewStorm     id.EntityID = 2032
	SkillLightning      id.EntityID = 2033
	SkillSeizeStorm     id.EntityID = 2034
	SkillDeathFog       id.EntityID = 2035
	SkillSummonRain     id.EntityID = 2036
	SkillSummonWind     id.EntityID = 2037
	SkillSummonFog      id.EntityID = 2038
	SkillDirectStorm    id.EntityID = 2039
	SkillWriteWeather   id.EntityID = 2041
	SkillWriteAnteus    id.EntityID = 2138
	SkillDol            id.EntityID = 2200
	SkillBirdSpy        id.EntityID = 2231
	SkillCaptureBeasts  id.EntityID = 2232
	SkillBreedBeasts    id.EntityID = 2233
	SkillWriteDol       id.EntityID = 2236
	SkillWriteTimeid    id.EntityID = 2337
	SkillWriteHam       id.EntityID = 2435
	SkillWriteKireus    id.EntityID = 2535
	SkillWriteHalon     id.EntityID = 2636
	SkillWriteDomingo   id.EntityID = 2734
	SkillBasicMagic     id.EntityID = 2800
	SkillMeditate       id.EntityID = 2801
	SkillMageMenial     id.EntityID = 2802
	SkillAppearCommon   id.EntityID = 2803
	SkillViewAura       id.EntityID = 2804
	SkillQuickCast      id.EntityID = 2830
	SkillRevealMage     id.EntityID = 2831
	SkillTapHealth      id.EntityID = 2832
	SkillWriteBasic     id.EntityID = 2833
	SkillShroudAbil     id.EntityID = 2834
	SkillDetectAbil     id.EntityID = 2835
	SkillDispelAbil     id.EntityID = 2836
	SkillAdvMed         id.EntityID = 2837
	SkillHinderMed      id.EntityID = 2838
	SkillSaveQuick      id.EntityID = 2839
	SkillLightningBolt  id.EntityID = 2840
	SkillDirtGolem      id.EntityID = 2841
	SkillScrying        id.EntityID = 2900
	SkillScryRegion     id.EntityID = 2901
	SkillShroudRegion   id.EntityID = 2930
	SkillDispelRegion   id.EntityID = 2931
	SkillWriteScry      id.EntityID = 2932
	SkillBarLoc         id.EntityID = 2933
	SkillUnbarLoc       id.EntityID = 2934
	SkillLocateChar     id.EntityID = 2935
	SkillDetectScry     id.EntityID = 2936
	SkillProjCast       id.EntityID = 2937
	SkillSaveProj       id.EntityID = 2938
	SkillBanishCorpses  id.EntityID = 2939
	SkillForeseeDefense id.EntityID = 2940
	SkillGatecraft      id.EntityID = 3000
	SkillDetectGates    id.EntityID = 3001
	SkillJumpGate       id.EntityID = 3002
	SkillTeleport       id.EntityID = 3030
	SkillSealGate       id.EntityID = 3031
	SkillUnsealGate     id.EntityID = 3032
	SkillNotifyUnseal   id.EntityID = 3033
	SkillRemSeal        id.EntityID = 3034
	SkillRevealKey      id.EntityID = 3035
	SkillNotifyJump     id.EntityID = 3036
	SkillWriteGate      id.EntityID = 3037
	SkillReverseJump    id.EntityID = 3038
	SkillDrainMana      id.EntityID = 3039
	SkillWriteArt       id.EntityID = 3138
	SkillNecromancy     id.EntityID = 3200
	SkillSummonGhost    id.EntityID = 3201
	SkillRaiseCorpses   id.EntityID = 3202
	SkillAuraBlast      id.EntityID = 3203
	SkillWriteNecro     id.EntityID = 3230
	SkillUndeadLord     id.EntityID = 3231
	SkillRenewUndead    id.EntityID = 3232
	SkillBanishUndead   id.EntityID = 3233
	SkillEatDead        id.EntityID = 3234
	SkillAbsorbBlast    id.EntityID = 3235
	SkillRaiseSoldiers  id.EntityID = 3236
	SkillFleshGolem     id.EntityID = 3237
	SkillTranscendDeath id.EntityID = 3238
	SkillAdvSorcery     id.EntityID = 3300
	SkillTrance         id.EntityID = 3330
	SkillTeleportItem   id.EntityID = 3331
	SkillFireball       id.EntityID = 3332
	SkillIronGolem      id.EntityID = 3333
	SkillHeroism        id.EntityID = 3400
	SkillSwordplay2     id.EntityID = 3401
	SkillDefense2       id.EntityID = 3402
	SkillPersonalFTTD   id.EntityID = 3403
	SkillAvoidWounds    id.EntityID = 3480
	SkillAvoidIllness   id.EntityID = 3481
	SkillImprvRecovery  id.EntityID = 3482
	SkillSurviveFatal   id.EntityID = 3483
	SkillForcedMarch    id.EntityID = 3484
	SkillExtraAttacks   id.EntityID = 3485
	SkillExtraMissiles  id.EntityID = 3486
	SkillAcuteSenses    id.EntityID = 3487
	SkillImprvExplore   id.EntityID = 3488
	SkillUncannyAcc     id.EntityID = 3489
	SkillBlindingSpeed  id.EntityID = 3490
	SkillReceiveVision  id.EntityID = 2434
	SkillPrShroudLoc    id.EntityID = 2436
	SkillDomingo        id.EntityID = 2700
	SkillBasicReligion  id.EntityID = 3500
	SkillHealB          id.EntityID = 3501
	SkillLastRitesB     id.EntityID = 3502
	SkillCreateHolyB    id.EntityID = 3503
	SkillDedicateTemple id.EntityID = 3504
	SkillPrayB          id.EntityID = 3505
	SkillBlessB         id.EntityID = 3506
	SkillGatherHolyB    id.EntityID = 3507
	SkillProselytiseB   id.EntityID = 3509
	SkillWriteReligionB id.EntityID = 3508
	SkillBanishUndeadB  id.EntityID = 3510
	SkillResurrectB     id.EntityID = 3530
	SkillProtBlastB     id.EntityID = 3531
	SkillHinderMedB     id.EntityID = 3532
	SkillScryB          id.EntityID = 3533
)

// Item ids referred to by name (olympia/oly.h).
const (
	ItemGold           id.EntityID = 1
	ItemPeasant        id.EntityID = 10
	ItemSoldier        id.EntityID = 12
	ItemBlessedSoldier id.EntityID = 17
	ItemGhostWarrior   id.EntityID = 18
	ItemAngryPeasant   id.EntityID = 23
	ItemNinja          id.EntityID = 29
	ItemAngel          id.EntityID = 30
	ItemCorpse         id.EntityID = 31
	ItemRatspiderVenom id.EntityID = 63
	ItemBlankScroll    id.EntityID = 84
	ItemMobCookie      id.EntityID = 101
	ItemUndeadCookie   id.EntityID = 273
	ItemFogCookie      id.EntityID = 274
	ItemWindCookie     id.EntityID = 275
	ItemRainCookie     id.EntityID = 276
	ItemPettyThief     id.EntityID = 294
	ItemDirtGolem      id.EntityID = 311
	ItemFleshGolem     id.EntityID = 312
	ItemIronGolem      id.EntityID = 313
)

// Item magic use keys (use_* in olympia/oly.h).
const (
	UseKeyDeathPotion          = 1
	UseKeyHealPotion           = 2
	UseKeySlavePotion          = 3
	UseKeyProjCast             = 5
	UseKeyQuickCast            = 6
	UseKeyFaeryStone           = 8
	UseKeyWeightlessnessPotion = 16
	UseKeyFieryPotion          = 17
)

// Experience levels returned by SkillLevel (exp_novice .. exp_grand in olympia/oly.h).
const (
	ExpNovice     = 1 // apprentice
	ExpJourneyman = 2
	ExpTeacher    = 3 // adept
	ExpMaster     = 4
	ExpGrand      = 5 // grand master
)

// Register attaches TAG's skill commands, USE dispatch, monthly experience
// reset, and timed effect behavior to e.
func Register(e *sim.Engine) {
	e.TaughtSpecific = func(who, sk id.EntityID) bool {
		t, _, _ := beingTaught(e, who, sk)
		return t == taughtSpecific
	}
	e.Register(sim.CommandSpec{Name: "use", Priority: 3, Start: cmdUseStart, Finish: cmdUseFinish, Interrupt: cmdUseInterrupt})
	e.Register(sim.CommandSpec{Name: "study", Priority: 3, Poll: true, Start: cmdStudyStart, Finish: cmdStudyFinish})
	e.Register(sim.CommandSpec{Name: "research", Priority: 3, Start: cmdResearchStart, Finish: cmdResearchFinish})
	e.Register(sim.CommandSpec{Name: "teach", Priority: 2, Start: cmdTeachStart})
	e.Register(sim.CommandSpec{Name: "practice", Priority: 3, Start: cmdPracticeStart, Finish: cmdPracticeFinish})
	e.Register(sim.CommandSpec{Name: "forget", Priority: 1, Start: cmdForget})
	e.Register(sim.CommandSpec{Name: "guild", Priority: 3, Start: cmdGuildStart, Finish: cmdGuildFinish})
	// Stealth & espionage commands (olympia/glob.c, olympia/stealth.c).
	e.Register(sim.CommandSpec{Name: "hide", Priority: 3, Start: cmdHideStart, Finish: cmdHideFinish})
	e.Register(sim.CommandSpec{Name: "sneak", Priority: 3, Start: cmdSneakStart, Finish: cmdSneakFinish})
	e.Register(sim.CommandSpec{Name: "seek", Priority: 3, Poll: true, Start: cmdSeekStart, Finish: cmdSeekFinish})
	e.Register(sim.CommandSpec{Name: "torture", Priority: 3, Start: cmdTortureStart, Finish: cmdTortureFinish})
	// Persuasion & crowd control commands (olympia/glob.c, olympia/swear.c).
	e.Register(sim.CommandSpec{Name: "bribe", Priority: 3, Start: cmdBribeStart, Finish: cmdBribeFinish})
	e.Register(sim.CommandSpec{Name: "raise", Priority: 3, Start: cmdRaiseMobStart, Finish: cmdRaiseMobFinish})
	e.Register(sim.CommandSpec{Name: "rally", Priority: 3, Start: cmdRallyMobStart, Finish: cmdRallyMobFinish})
	// INTENT: olympia/glob.c:163 omits d_incite on the standalone "incite"
	// command while olympia/use.c:121 wires both v_incite and d_incite; both
	// are attached here so standalone INCITE completes like USE 1331.
	e.Register(sim.CommandSpec{Name: "incite", Priority: 3, Start: cmdInciteMobStart, Finish: cmdInciteMobFinish})
	// Advanced sorcery standalone command (olympia/glob.c:255).
	e.Register(sim.CommandSpec{Name: "trance", Priority: 3, Start: cmdTranceStart, Finish: finishTrance})
	// Necromancy optional EXHUME command (disabled under #if 0 in olympia/necro.c:395,
	// enabled via World.System.AllowExhume).
	e.Register(sim.CommandSpec{Name: "exhume", Priority: 3, Start: cmdExhumeStart, Finish: cmdExhumeFinish})
	// Artifacts (olympia/glob.c:161, artifacts.c:v_identify).
	e.Register(sim.CommandSpec{Name: "identify", Priority: 3, Start: cmdIdentifyStart})
	// Religion: a noble dedicates himself to a priest (olympia/glob.c:101, c2.c).
	e.Register(sim.CommandSpec{Name: "dedicate", Priority: 3, Start: cmdDedicateStart, Finish: cmdDedicateFinish})
	// Optional UNBLESS (olympia/relig.c:v_remove_bless, unreachable in C;
	// enabled via World.System.AllowUnbless).
	e.Register(sim.CommandSpec{Name: "unbless", Priority: 3, Start: cmdUnblessStart})
	// Beastmastery standalone BREED command (olympia/glob.c:81, beast.c).
	e.Register(sim.CommandSpec{Name: "breed", Priority: 3, Start: cmdBreedStart, Finish: cmdBreedFinish})
	// Weather optional LIST-STORMS and BIND commands (#if 0 in olympia/storm.c;
	// enabled via World.System.AllowListStorms / AllowBindStorm).
	e.Register(sim.CommandSpec{Name: "list-storms", Priority: 3, Start: cmdListStormsStart, Finish: cmdListStormsFinish})
	e.Register(sim.CommandSpec{Name: "bind", Priority: 3, Start: cmdBindStormStart, Finish: cmdBindStormFinish})
	e.OnDailyEnd(dailyMagicHook)
	e.OnPostMonth(resetMonthlyStudy)
	e.OnPostMonth(monthlyMagicHook)
	e.OnPostMonth(monthlyPiety)
	e.OnPostMonth(loseElves)
	e.OnPreMonth(seedLairs)
	e.OnPostMonth(reseedLairs)
	registerEffectTickers(e)
}

// resetMonthlyStudy clears each character's study tally and once-a-month
// experience flags at the end of the turn (olympia/immed.c:v_postproc).
func resetMonthlyStudy(e *sim.Engine) {
	for _, ch := range e.World.ByKind(model.KindChar) {
		if ch.Char == nil {
			continue
		}
		ch.Char.Studied = 0
		for i := range ch.Char.Skills {
			ch.Char.Skills[i].ExpThisMonth = false
		}
	}
}

// entity returns the world entity for eid, falling back to the static
// catalog for item and skill definitions that are not in the world.
func entity(e *sim.Engine, eid id.EntityID) *model.Entity {
	if ent, ok := e.World.Get(eid); ok {
		return ent
	}
	if e.Catalog != nil {
		if ent := e.Catalog.Skill(eid); ent != nil {
			return ent
		}
		if ent := e.Catalog.Item(eid); ent != nil {
			return ent
		}
	}
	return nil
}

// skillDef returns the definition of sk, or nil when sk is not a skill.
func skillDef(e *sim.Engine, sk id.EntityID) *model.Skill {
	if sk == id.Zero {
		return nil
	}
	return e.SkillDef(sk)
}

// skillSchool returns the category skill at the root of sk's required-skill
// chain, or id.Zero when sk is not a skill (olympia/use.c:skill_school).
func skillSchool(e *sim.Engine, sk id.EntityID) id.EntityID {
	for range 1000 {
		def := skillDef(e, sk)
		if def == nil {
			return id.Zero
		}
		if def.RequiredSkill == id.Zero {
			return sk
		}
		sk = def.RequiredSkill
	}
	return id.Zero
}

// schoolSubkind returns the subkind of sk's school: magic, religion, or none.
func schoolSubkind(e *sim.Engine, sk id.EntityID) model.Subkind {
	if ent := entity(e, skillSchool(e, sk)); ent != nil {
		return ent.Subkind
	}
	return model.SubNone
}

// isMagicSkill reports whether sk belongs to a magic school (magic_skill).
func isMagicSkill(e *sim.Engine, sk id.EntityID) bool {
	return schoolSubkind(e, sk) == model.SubMagic
}

// isReligionSkill reports whether sk belongs to a religion school (religion_skill).
func isReligionSkill(e *sim.Engine, sk id.EntityID) bool {
	return schoolSubkind(e, sk) == model.SubReligion
}

// expLevel converts an experience count to a level (olympia/use.c:exp_level).
func expLevel(exp int) int {
	switch {
	case exp <= 1:
		return ExpNovice
	case exp <= 3:
		return ExpJourneyman
	case exp <= 5:
		return ExpTeacher
	case exp <= 8:
		return ExpMaster
	default:
		return ExpGrand
	}
}

// SkillLevel returns who's experience level in sk, or 0 when who cannot use
// it. A known skill gives its experience level; an artifact that grants the
// skill gives adept level (olympia/use.c:has_skill).
func SkillLevel(e *sim.Engine, who, sk id.EntityID) int {
	if entry := e.World.GetSkillEntry(who, sk); entry != nil && entry.Know == model.SkillKnown {
		return expLevel(entry.Experience)
	}
	if hasArtifact(e, who, model.ArtSkill, int(sk), 0) != id.Zero {
		return ExpTeacher
	}
	return 0
}

// artifactOf returns the artifact properties of item, or nil.
func artifactOf(e *sim.Engine, item id.EntityID) *model.Artifact {
	return e.World.ArtifactOf(item)
}

// hasArtifact returns the first artifact who carries of type t whose Param1
// and Param2 match p1 and p2 (zero matches anything) (olympia/artifacts.c:has_artifact).
func hasArtifact(e *sim.Engine, who id.EntityID, t model.ArtifactType, p1, p2 int) id.EntityID {
	return e.World.HasArtifact(who, t, p1, p2, false)
}

// bestArtifact returns the artifact of type t with the largest Param1 that
// who carries, restricted to Param2 == p2 when p2 is non-zero
// (olympia/artifacts.c:best_artifact).
func bestArtifact(e *sim.Engine, who id.EntityID, t model.ArtifactType, p2 int) (id.EntityID, int) {
	return e.World.BestArtifact(who, t, p2)
}

// hasSubskill returns the first known skill of who whose entity subkind is
// sub, checking artifacts that grant skills too (olympia/use.c:has_subskill).
func hasSubskill(e *sim.Engine, who id.EntityID, sub model.Subkind) id.EntityID {
	ent, ok := e.World.Get(who)
	if !ok || ent.Char == nil {
		return id.Zero
	}
	for _, s := range ent.Char.Skills {
		if s.Know != model.SkillKnown {
			continue
		}
		if se := entity(e, s.Skill); se != nil && se.Subkind == sub {
			return s.Skill
		}
	}
	for _, it := range ent.Items {
		if a := artifactOf(e, it.Item); a != nil && a.Type == model.ArtSkill {
			if se := entity(e, id.EntityID(a.Param1)); se != nil && se.Subkind == sub {
				return id.EntityID(a.Param1)
			}
		}
	}
	return id.Zero
}

// priestOf returns the religion school who is a priest of, or id.Zero
// (is_priest in olympia/oly.h).
func priestOf(e *sim.Engine, who id.EntityID) id.EntityID {
	return e.World.PriestOf(who)
}

// isWizard reports whether who knows a magic school (is_wizard in olympia/oly.h).
func isWizard(e *sim.Engine, who id.EntityID) bool {
	return hasSubskill(e, who, model.SubMagic) != id.Zero
}

// followedPriest returns the priest who is dedicated to, or id.Zero
// (is_follower in olympia/oly.h).
func followedPriest(w *world.World, who id.EntityID) id.EntityID {
	if ent, ok := w.Get(who); ok && ent.Char != nil && ent.Char.Religion != nil {
		return ent.Char.Religion.Priest
	}
	return id.Zero
}

// followerReligion returns the religion definition of the god who follows
// through a priest, or nil when who is not a follower.
func followerReligion(e *sim.Engine, who id.EntityID) *model.ReligionSkill {
	priest := followedPriest(e.World, who)
	if priest == id.Zero {
		return nil
	}
	return religionDef(e, priestOf(e, priest))
}

// religionDef returns the religion data of a religion school, or nil.
func religionDef(e *sim.Engine, school id.EntityID) *model.ReligionSkill {
	if def := skillDef(e, school); def != nil {
		return def.Religion
	}
	return nil
}

// guildMember returns the skill school of who's guild, or id.Zero.
func guildMember(w *world.World, who id.EntityID) id.EntityID {
	if ent, ok := w.Get(who); ok && ent.Char != nil {
		return ent.Char.Guild
	}
	return id.Zero
}

// guildOf returns the skill school of a guild hall, or id.Zero when where is
// not a guild (is_guild in olympia/oly.h).
func guildOf(w *world.World, where id.EntityID) id.EntityID {
	if ent, ok := w.Get(where); ok && ent.Subkind == model.SubGuild && ent.Subloc != nil {
		return ent.Subloc.Guild
	}
	return id.Zero
}

// inSafeNow reports whether who is inside a safe haven at any level
// (olympia/loc.c:in_safe_now).
func inSafeNow(w *world.World, who id.EntityID) bool {
	for cur := who; cur != id.Zero; {
		ent, ok := w.Get(cur)
		if !ok {
			return false
		}
		if ent.Subloc != nil && ent.Subloc.Safe {
			return true
		}
		cur = ent.Where
	}
	return false
}

// charge takes amount gold from who if who has it all (olympia/u.c:charge).
func charge(w *world.World, who id.EntityID, amount int) bool {
	if amount <= 0 {
		return true
	}
	if w.HasItem(who, ItemGold) < amount {
		return false
	}
	w.SubItem(who, ItemGold, amount)
	return true
}

// consumeScroll uses up amount days of a scroll or book's charges and
// destroys it when none are left (olympia/use.c:consume_scroll).
func consumeScroll(e *sim.Engine, who, item id.EntityID, amount int) {
	ent, ok := e.World.Get(item)
	if !ok || ent.Kind != model.KindItem || ent.Item == nil || ent.Item.Magic == nil {
		return
	}
	ent.Item.Magic.OrbUseCount -= amount
	if ent.Item.Magic.OrbUseCount >= 1 {
		return
	}
	e.Emit(who, model.EventSkill, "scroll_crumbles", ent.Name+" crumbles into dust.",
		map[string]any{"item": item.Code()})
	e.World.SubItem(who, item, 1)
	if ent.Item.WhoHas != id.Zero {
		ent.Item.WhoHas = id.Zero
		_ = e.World.Remove(item)
	}
}
