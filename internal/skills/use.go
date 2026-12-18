// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"slices"
	"strconv"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
)

// useEntry says how USE runs one skill (struct use_tbl_ent in olympia/use.c).
//
// An entry either names an existing command that USE runs on the noble's
// behalf (command, with prefix placed before the player's arguments), or
// gives its own start, finish, and interrupt functions. An entry with
// neither is a production skill: the noble works for the skill's use time
// and receives one Skill.Produced item.
type useEntry struct {
	command     string
	prefix      []string
	defaultWait int  // fallback wait days when catalog Skill.TimeToUse is 0
	noUseExp    bool // skip addSkillExperience when finish handles experience (e.g. practice)

	start     func(ctx *sim.Context) (int, bool)
	finish    func(ctx *sim.Context) (bool, bool)
	interrupt func(ctx *sim.Context)
}

// bridge returns a useEntry that runs an existing command.
func bridge(command string, prefix ...string) useEntry {
	return useEntry{command: command, prefix: prefix}
}

// runAs sets the unit's command line to a bridged command's name, since
// some commands look themselves up by name, and returns a function that
// restores "use" so the engine keeps dispatching to USE.
func runAs(ctx *sim.Context, name string) (restore func()) {
	line := ctx.Cmd.Line
	ctx.Cmd.Line = name
	return func() { ctx.Cmd.Line = line }
}

// useTable lists every skill that USE can run (use_tbl in olympia/use.c).
// Skills that are missing have no use yet; later Phase 6 slices add theirs.
var useTable = map[id.EntityID]useEntry{
	// Shipcraft [1000]
	1001: bridge("sail"),
	1002: {start: useShipbuild},
	1004: bridge("fish"),
	1005: bridge("add-sails"),
	1006: bridge("add-ports"),
	1090: bridge("add-keel"),
	1091: bridge("add-fort"),
	1092: bridge("remove-keel"),
	1093: bridge("remove-fort"),
	1095: bridge("add-ram"),
	1096: bridge("remove-sails"),
	1097: bridge("remove-ports"),
	1098: bridge("remove-ram"),
	// Combat [1100]
	1102: {start: startFightToDeath},
	// INTENT: olympia/use.c:148,151 still give 1104 and 1105 the G1-era
	// personal Defense and Swordplay uses (d_defense, d_swordplay). TAG
	// dropped 1104 from new/skill and made 1105 Train Swordsmen, which
	// doc/r.texi "Train Swordsmen [1105]" says only enables TRAIN
	// (make.c:111,121); personal training moved to Heroism [3401]/[3402].
	// Neither has a USE entry here (playbymail/olympia-tag#41).
	1106: {start: useImplicit}, // weaponsmith
	1131: {noUseExp: true, start: startAttackTactics, finish: finishPracticeViaUse},
	1132: {noUseExp: true, start: startDefenseTactics, finish: finishPracticeViaUse},
	1194: {}, // construct catapult
	1195: {noUseExp: true, start: startUseBeasts, finish: finishPracticeViaUse},
	// Stealth [1200]
	1201: {start: startPettyThief, finish: finishPettyThief},
	1202: {start: startSpyInv, finish: finishSpyInv},
	1203: {start: startSpySkills, finish: finishSpySkills},
	1204: {start: startSpyLord, finish: finishSpyLord},
	1205: {start: useImplicit}, // hide lord
	1230: {start: startFindRich, finish: finishFindRich},
	1231: bridge("torture"),
	1233: bridge("sneak"),
	1290: bridge("hide"),
	1291: {start: startConcealNation, finish: finishConcealNation},
	1292: {start: startAssassinate, finish: finishAssassinate},
	// Persuasion [1300]
	1301: bridge("bribe"),
	1302: bridge("raise"),
	1303: bridge("rally"),
	1304: {start: useImplicit}, // train angry peasants
	1330: {start: startPersuadeOath, finish: finishPersuadeOath},
	1331: bridge("incite"),
	1332: {start: startSummonSavage},
	1333: {start: startKeepSavage, finish: finishKeepSavage},
	1390: {start: startGrowPop, finish: finishGrowPop},
	// Construction [1400]
	1401: {}, // construct siege tower
	1402: bridge("quarry"),
	1491: bridge("fortify"),
	1492: bridge("strengthen"),
	1493: bridge("moat"),
	// Alchemy [1500]
	1501: {defaultWait: 7, start: startBrew, finish: finishBrew(UseKeyHealPotion)},
	1502: {defaultWait: 10, start: startBrew, finish: finishBrew(UseKeyDeathPotion)},
	1503: {start: useImplicit}, // collect rare elements
	1530: {},                   // extract venom
	1531: {defaultWait: 7, start: startBrew, finish: finishBrew(UseKeySlavePotion)},
	1532: {start: startWriteSpell, finish: finishWriteSpell},
	1533: {defaultWait: 7, start: startLeadToGold, finish: finishLeadToGold},
	1590: {defaultWait: 7, start: startBrew, finish: finishBrew(UseKeyWeightlessnessPotion)},
	1591: {defaultWait: 14, start: startBrew, finish: finishBrew(UseKeyFieryPotion)},
	// Forestry [1600]
	1601: {}, // construct battering ram
	1602: bridge("wood"),
	1603: bridge("collect", "yew"),
	1604: {start: useImplicit}, // collect rare foliage
	1605: {start: useImplicit}, // harvest opium
	1631: {start: startImproveOpium, finish: finishImproveOpium},
	// Mining [1700]
	1701: bridge("mine", "iron"),
	1702: bridge("mine", "gold"),
	1730: bridge("mine", "mithril"),
	1731: bridge("mine", "crystal"),
	1790: bridge("shore", "wood"),
	1791: bridge("shore", "iron"),
	// Trading [1800]
	1801: {}, // build wagons
	1802: {start: startIncreaseDemand, finish: finishIncreaseDemand},
	1803: {start: startDecreaseDemand, finish: finishDecreaseDemand},
	1804: {start: startIncreaseSupply, finish: finishIncreaseSupply},
	1805: {start: startDecreaseSupply, finish: finishDecreaseSupply},
	1830: {defaultWait: 7, start: startSmuggleGoods, finish: finishSmuggleGoods},
	1831: {defaultWait: 7, start: startSmuggleMen, finish: finishSmuggleMen},
	1832: {start: useImplicit}, // avoid taxes
	1890: {start: startHideMoney, finish: finishHideMoney},
	1891: {start: startHideItem, finish: finishHideItem},
	// Ranger [1900]
	1902: {defaultWait: 7, start: startTrainStat, finish: finishArchery},
	1903: {defaultWait: 7, start: startFindFood, finish: finishFindFood},
	1930: bridge("catch"),
	1931: bridge("make", strconv.Itoa(int(sim.ItemRidingHorse))),
	1932: bridge("make", strconv.Itoa(int(sim.ItemWarmount))),
	// Religion & weather scroll-scribing skills (olympia/use.c:v_write_spell)
	2041: {start: startWriteSpell, finish: finishWriteSpell},
	2138: {start: startWriteSpell, finish: finishWriteSpell},
	2236: {start: startWriteSpell, finish: finishWriteSpell},
	2337: {start: startWriteSpell, finish: finishWriteSpell},
	2435: {start: startWriteSpell, finish: finishWriteSpell},
	2535: {start: startWriteSpell, finish: finishWriteSpell},
	2636: {start: startWriteSpell, finish: finishWriteSpell},
	2734: {start: startWriteSpell, finish: finishWriteSpell},
	// Basic magic [2800]
	2801: {start: startMeditate, finish: finishMeditate},
	2802: {start: startMageMenial, finish: finishMageMenial},
	2803: {start: startAppearCommon},
	2804: {start: startViewAura, finish: finishViewAura},
	2830: {start: startQuickCast, finish: finishQuickCast},
	2831: {start: startRevealMage, finish: finishRevealMage},
	2832: {start: startTapHealth, finish: finishTapHealth},
	2833: {start: startWriteSpell, finish: finishWriteSpell},
	2834: {start: startShroudAbil, finish: finishShroudAbil},
	2835: {start: startDetectAbil, finish: finishDetectAbil},
	2836: {start: startDispelAbil, finish: finishDispelAbil},
	2837: {start: startAdvMed, finish: finishAdvMed},
	2838: {start: startHinderMed, finish: finishHinderMed},
	2839: {start: startSaveQuick, finish: finishSaveQuick},
	2840: {start: startUseCombatSpell},
	2841: {start: startCreateDirtGolem, finish: finishCreateDirtGolem},
	// Scrying [2900] (olympia/scry.c)
	2901: {defaultWait: 7, start: startScryRegion, finish: finishScryRegion},
	2930: {defaultWait: 3, start: startShroudRegion, finish: finishShroudRegion},
	2931: {defaultWait: 3, start: startDispelRegion, finish: finishDispelRegion},
	2932: {start: startWriteSpell, finish: finishWriteSpell},
	2933: {defaultWait: 10, start: startBarLoc, finish: finishBarLoc},
	2934: {defaultWait: 7, start: startUnbarLoc, finish: finishUnbarLoc},
	2935: {defaultWait: 10, start: startLocateChar, finish: finishLocateChar},
	2936: {defaultWait: 7, start: startDetectScry, finish: finishDetectScry},
	2937: {defaultWait: 7, start: startProjCast, finish: finishProjCast},
	2938: {defaultWait: 7, start: startSaveProj, finish: finishSaveProj},
	2939: {defaultWait: 7, start: startBanishCorpses, finish: finishBanishCorpses},
	2940: {start: startUseCombatSpell},
	// Gatecraft [3000] (olympia/gate.c)
	3001: {defaultWait: 7, start: startDetectGates, finish: finishDetectGates},
	3002: {defaultWait: 1, start: startJumpGate},
	3030: {defaultWait: 1, start: startTeleport},
	3031: {defaultWait: 7, start: startSealGate, finish: finishSealGate},
	3032: {defaultWait: 7, start: startUnsealGate, finish: finishUnsealGate},
	3033: {defaultWait: 7, start: startNotifyUnseal, finish: finishNotifyUnseal},
	3034: {defaultWait: 7, start: startRemSeal, finish: finishRemSeal},
	3035: {defaultWait: 7, start: startRevealKey, finish: finishRevealKey},
	3036: {defaultWait: 7, start: startNotifyJump, finish: finishNotifyJump},
	3037: {start: startWriteSpell, finish: finishWriteSpell},
	3038: {defaultWait: 1, start: startReverseJump},
	3039: {start: startUseCombatSpell},
	// Artifact construction [3100] (olympia/art.c)
	3101: {start: startDetectArts, finish: finishDetectArts},
	3102: {start: startCharSpell("reveal_arts_start", "Will attempt to reveal the artifacts of %s."), finish: finishRevealArts},
	3103: {start: startDestroyArt, finish: finishDestroyArt},
	3104: {start: startDeepIdentify},
	3130: {start: startForgeAura, finish: finishForgeAura},
	// 3131 Mutate Artifact is added in artcraft.go's init.
	3132: {start: startCharSpell("conceal_arts_start", "Will attempt to conceal the artifacts of %s."), finish: finishConcealArts},
	3133: {start: startObscure("You must possess an artifact to obscure it."), finish: finishObscureArt},
	3134: {start: startForgeArt, finish: finishForgeArt},
	3135: {start: startForgeArt, finish: finishForgeArt},
	3136: {start: startForgeArt, finish: finishForgeArt},
	3137: {start: startObscure("You must possess an artifact to remove an obscurity."), finish: finishUnobscureArt},
	3138: {start: startWriteSpell, finish: finishWriteSpell},
	3139: {start: startForgePalantir, finish: finishForgePalantir},
	// Necromancy [3200]
	3201: {start: useImplicit}, // summon ghost warriors
	3202: bridge("collect", "31"),
	3203: {defaultWait: 1, start: startAuraBlast, finish: finishAuraBlast},
	3230: {start: startWriteSpell, finish: finishWriteSpell},
	3231: {defaultWait: 7, start: startUndeadLord, finish: finishUndeadLord},
	3232: {defaultWait: 7, start: startRenewUndead, finish: finishRenewUndead},
	3233: {defaultWait: 7, start: startBanishUndead, finish: finishBanishUndead},
	3234: {defaultWait: 14, start: startEatDead, finish: finishEatDead},
	3235: {start: startAbsorbBlast},
	3236: {start: startUseCombatSpell},
	3237: {defaultWait: 14, start: startCreateFleshGolem, finish: finishCreateFleshGolem},
	3238: {start: useImplicit}, // transcend death
	// Advanced sorcery [3300]
	3330: {start: startTrance, finish: finishTrance},
	3331: {start: startTeleportItem, finish: finishTeleportItem},
	3332: {start: startUseCombatSpell},
	3333: {start: startCreateIronGolem, finish: finishCreateIronGolem},
	// Heroism [3400] (olympia/hero.c, olympia/c2.c)
	3401: {defaultWait: 3, start: startTrainStat, finish: finishSwordplay},
	3402: {defaultWait: 3, start: startTrainStat, finish: finishDefense},
	3403: {start: startPersonalFightToDeath},
	3480: {start: useImplicit},
	3481: {start: useImplicit},
	3482: {start: useImplicit},
	3483: {start: useImplicit},
	3484: {defaultWait: 1, start: startForcedMarch},
	3485: {start: useImplicit},
	3486: {start: useImplicit},
	3487: {start: useImplicit},
	3488: {start: useImplicit},
	3489: {start: useImplicit},
	3490: {start: useImplicit},
	// Deity prayers (olympia/use.c:192-242, relig.c)
	// Church of Eres [2000] weather prayers (olympia/storm.c)
	2030: {defaultWait: 7, start: startFierceWind, finish: finishFierceWind},
	2031: {defaultWait: 7, start: startDissipateStorm, finish: finishDissipateStorm},
	2032: {defaultWait: 3, start: startRenewStorm, finish: finishRenewStorm},
	2033: {defaultWait: 7, start: startLightning, finish: finishLightning},
	2034: {defaultWait: 7, start: startSeizeStorm, finish: finishSeizeStorm},
	2035: {defaultWait: 7, start: startDeathFog, finish: finishDeathFog},
	2036: {defaultWait: 7, start: startSummonStorm(ItemRainCookie), finish: finishSummonStorm(ItemRainCookie, model.SubRain)},
	2037: {defaultWait: 7, start: startSummonStorm(ItemWindCookie), finish: finishSummonStorm(ItemWindCookie, model.SubWind)},
	2038: {defaultWait: 7, start: startSummonStorm(ItemFogCookie), finish: finishSummonStorm(ItemFogCookie, model.SubFog)},
	2039: {defaultWait: 1, start: startDirectStorm},
	2040: {start: startTrap, finish: finishTrap},
	2130: {start: startFindTrail},
	2131: {start: startCheck(obscureTrailCheck(model.SubMountain, "mountain")), finish: finishObscureTrail(model.SubMountain, "mountain")},
	2132: {start: startCheck(inMineShaft), finish: finishMineEffect(model.EffectImproveMine, "production improved")},
	2133: {start: startCheck(inMineShaft), finish: finishConcealMine},
	2134: {start: startCheck(inMineShaft), finish: finishMineEffect(model.EffectProtectMine, "protected against calamities")},
	2135: {start: startBuildingEffect("bless"), finish: finishBuildingEffect(model.EffectBlessFort, 1, "bless", "blessed")},
	2136: {start: startWeakenFort, finish: finishWeakenFort},
	2137: {start: startTrap, finish: finishTrap},
	// Church of Dol [2200] beastmastery prayers (olympia/beast.c)
	2231: {defaultWait: 3, start: startBirdSpy, finish: finishBirdSpy},
	2232: {defaultWait: 7, start: startCaptureBeasts, finish: finishCaptureBeasts},
	2233: bridge("breed"),
	2234: {start: startPrayer, finish: finishDetectBeasts},
	2235: {start: startTrap, finish: finishTrap},
	2330: {start: startFindTrail},
	2331: {start: startCheck(obscureTrailCheck(model.SubForest, "forest")), finish: finishObscureTrail(model.SubForest, "forest")},
	2332: {start: startCheck(func(ctx *sim.Context) bool { _, ok := forestryTarget(ctx); return ok }), finish: finishImproveForestry},
	2333: {start: startCheck(holyProvinceCheck), finish: finishRevealForest},
	2334: {start: startBuildingEffect("improve"), finish: finishBuildingEffect(model.EffectImproveFort, 25, "improve", "improved")},
	2335: {start: startTrap, finish: finishTrap},
	2336: {start: startCheck(holyProvinceCheck), finish: finishRecruitElves},
	2430: {start: startHamTarget, finish: finishEnchantGuard},
	2431: {start: startUrchinSpy, finish: finishUrchinSpy},
	2432: {start: startCheck(inHolyTerrainCheck), finish: finishDrawCrowds},
	2433: {start: startHamTarget, finish: finishArrangeMugging},
	2530: {start: startPrayer, finish: finishImproveQuarry},
	2531: {start: startImproveSmithing, finish: finishImproveSmithing},
	2532: {start: startPrayer, finish: finishEdgeOfKireus},
	2533: {start: startCheck(mithrilCheck), finish: finishCreateMithril},
	2534: {start: startTrap, finish: finishTrap},
	2630: {start: startPrayer, finish: finishCalmPeasants},
	2631: {start: startCharisma, finish: finishCharisma},
	2632: {start: startPrayer, finish: finishMesmerize},
	2633: {start: startPrayer, finish: finishImproveTaxes},
	2634: {start: startPrayer, finish: finishGuardLoyalty},
	2635: {start: startCheck(convertCheck), finish: finishConvertSoldiers(ItemFanatic)},
	2730: {start: startPrayer, finish: finishFindHidden},
	2731: {start: startConcealLoc, finish: finishConcealLoc},
	2732: {start: startPrayer, finish: finishMists},
	2733: {start: startCheck(convertCheck), finish: finishConvertSoldiers(ItemNinja)},
	// Church of Ham [2400]
	2434: {start: startRevealVision, finish: finishRevealVision},
	2436: {defaultWait: 3, start: startShroudRegion, finish: finishShroudRegion},
	// Basic religion [3500] (olympia/use.c:287-301)
	3501: {start: startHeal, finish: finishHeal},
	3502: {start: startLastRites, finish: finishLastRites},
	3503: {start: startCreateHolySymbol, finish: finishCreateHolySymbol},
	3504: {start: startDedicateTemple, finish: finishDedicateTemple},
	3505: {start: startPray, finish: finishPray},
	3506: {start: startBless},
	3507: {start: startGatherHolyPlant, finish: finishGatherHolyPlant},
	3508: {start: startWriteSpell, finish: finishWriteSpell},
	3509: bridge("collect", strconv.Itoa(int(sim.ItemPostulant))),
	3510: {start: startBanishUndeadB, finish: finishBanishUndeadB},
	3530: {start: startResurrect, finish: finishResurrect},
	3531: {start: useImplicit}, // protection from aura blast
	3532: {start: startHinderMedB, finish: finishHinderMedB},
	3533: {start: startScryB, finish: finishScryB},
}

// useImplicit answers USE for skills that work automatically (v_implicit).
func useImplicit(ctx *sim.Context) (int, bool) {
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "use_implicit",
		"Use of this skill is automatic when appropriate. No direct USE function exists.", nil)
	return 0, false
}

// useShipbuild points the player at BUILD (v_shipbuild).
func useShipbuild(ctx *sim.Context) (int, bool) {
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "use_shipbuild", "Use the BUILD order to build ships.", nil)
	return 0, false
}

// Keys USE keeps in model.Command.Data while a skill runs.
const (
	dataUseBasis = "use_basis" // the skill, artifact, or scroll that lets the noble use it
	dataUseExp   = "use_exp"   // the noble's experience level when the use began
)

// cmdUseStart implements USE <skill|item> [args...] (olympia/use.c:v_use).
func cmdUseStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	fail := func(code, msg string) (int, bool) {
		e.Emit(who, model.EventSkill, code, msg, nil)
		return 0, false
	}
	if len(ctx.Args) < 1 {
		return fail("use_error", "USE requires a skill or item.")
	}
	target, err := id.ParseBracketed(ctx.Args[0])
	if err != nil || entity(e, target) == nil {
		return fail("use_error", fmt.Sprintf("%s is not a valid skill to use.", ctx.Args[0]))
	}
	sk := target
	if entity(e, target).Kind == model.KindItem {
		if sk = correctUseItem(e, target); sk == target {
			return useItem(ctx, target)
		}
	}
	def := skillDef(e, sk)
	if def == nil {
		return fail("use_error", fmt.Sprintf("%s is not a valid skill to use.", ctx.Args[0]))
	}
	parent := skillSchool(e, sk)
	if parent == sk {
		return fail("use_school", "Skill schools have no direct use. Only subskills within a school may be used.")
	}
	basis := mayUseSkill(e, who, sk)
	if basis == id.Zero {
		return fail("use_unknown", fmt.Sprintf("%s does not know %s.", who, sk))
	}
	if mayUseSkill(e, who, parent) == id.Zero {
		return fail("use_unknown_school",
			fmt.Sprintf("Knowledge of %s is first required before %s may be used.", w.SkillName(parent), sk))
	}
	entry, ok := useTable[sk]
	if !ok {
		return fail("use_none", fmt.Sprintf("There's no way to use %s.", sk))
	}
	// INTENT: olympia/use.c:v_use checks safe-haven and skill_aura before
	// dispatching to v_use_cs, even though USE <combat_spell> [rounds...] only
	// configures which battle rounds a combat spell will fire (doc/r.texi
	// "Selection of Spells"), costing 0 days and 0 aura. Skip those cast-time
	// gates for combat-spell configuration; combat.go checks aura at battle time.
	if isMagicSkill(e, sk) && def.Flags&model.FlagCombatSkill == 0 {
		if inSafeNow(w, who) {
			return fail("use_safe_haven", "Magic may not be used in safe havens.")
		}
		if def.Piety > 0 && curAura(e, who) < def.Piety {
			return fail("use_no_aura", "You don't have the aura required to use that spell.")
		}
	}
	if isReligionSkill(e, sk) && sk != SkillBreedBeasts && !checkReligionUse(e, who, sk, def) {
		return 0, false
	}
	if entry.command == "" && !meetsRequirements(e, who, sk) {
		return 0, false
	}

	level := SkillLevel(e, who, sk)
	ctx.Args = append(slices.Clone(entry.prefix), ctx.Args[1:]...)
	ctx.Cmd.Args = slices.Clone(ctx.Args)
	ctx.Cmd.UseSkill = sk
	ctx.Cmd.Poll = def.Flags&model.FlagIsPolled != 0

	var wait int
	switch {
	case entry.command != "":
		spec, ok := e.Command(entry.command)
		if !ok || spec.Start == nil {
			return fail("use_none", fmt.Sprintf("There's no way to use %s.", sk))
		}
		restore := runAs(ctx, entry.command)
		wait, ok = spec.Start(ctx)
		restore()
		if !ok {
			return 0, false
		}
		ctx.Cmd.Poll = spec.Poll
		wait = useSpeedups(ctx, sk, wait, level)
	case entry.start != nil:
		baseWait := def.TimeToUse
		if baseWait == 0 && entry.defaultWait != 0 {
			baseWait = entry.defaultWait
		}
		ctx.Cmd.Wait = useSpeedups(ctx, sk, baseWait, level)
		if wait, ok = entry.start(ctx); !ok {
			return 0, false
		}
		wait = magicallySpeedCasting(ctx, sk, wait)
	case def.Produced != id.Zero:
		wait = useSpeedups(ctx, sk, def.TimeToUse, level)
		wait = magicallySpeedCasting(ctx, sk, wait)
		e.Emit(who, model.EventSkill, "use_produce_start",
			fmt.Sprintf("Work to produce one %s.", e.ItemName(def.Produced)), nil)
	default:
		return fail("use_none", fmt.Sprintf("There's no way to use %s.", sk))
	}

	ctx.Cmd.UseSkill = sk // a bridged command may have set its own
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataUseBasis] = int(basis)
	ctx.Cmd.Data[dataUseExp] = level

	if wait == 0 {
		// A use that takes no time finishes at once (olympia/input.c:do_command).
		// A bridged command that took no time has already done its work.
		if entry.command != "" {
			completeUse(ctx, entry, def, true)
			return 0, true
		}
		_, ok := cmdUseFinish(ctx)
		return 0, ok
	}
	return wait, true
}

// cmdUseFinish completes a skill use, or runs one day of a polled use
// (olympia/use.c:d_use): it runs the skill's finish, then on success
// consumes its requirements, produces its item, and on completion awards
// experience and uses up the scroll it was cast from.
func cmdUseFinish(ctx *sim.Context) (bool, bool) {
	e, who := ctx.Engine, ctx.Who
	sk := ctx.Cmd.UseSkill
	entry, ok := useTable[sk]
	def := skillDef(e, sk)
	if !ok || def == nil {
		return true, false
	}
	if !ctx.Cmd.Poll && entry.command == "" && !meetsRequirements(e, who, sk) {
		return true, false
	}
	// A bridged prayer (Proselytise runs COLLECT) has paid its own piety and
	// runs as that command from here on, as after oly_parse in C.
	if entry.command == "" && isReligionSkill(e, sk) && !checkReligionUse(e, who, sk, def) {
		return true, false
	}

	done, succeeded := true, true
	switch {
	case entry.command != "":
		if spec, ok := e.Command(entry.command); ok && spec.Finish != nil {
			restore := runAs(ctx, entry.command)
			done, succeeded = spec.Finish(ctx)
			restore()
		}
	case entry.finish != nil:
		done, succeeded = entry.finish(ctx)
	}
	if !succeeded {
		return true, false
	}
	completeUse(ctx, entry, def, done)
	return done, true
}

// completeUse does the work that follows a successful day or completion of
// a use: a skill without its own command consumes its requirements and
// produces its item, and a completed use earns experience and spends the
// scroll it was cast from.
func completeUse(ctx *sim.Context, entry useEntry, def *model.Skill, done bool) {
	e, who, sk := ctx.Engine, ctx.Who, ctx.Cmd.UseSkill
	if entry.command == "" {
		if done && isReligionSkill(e, sk) {
			spendReligionUse(e, who, def)
		}
		consumeRequirements(e, who, sk)
		if def.Produced != id.Zero {
			_ = ctx.World.AddItem(who, def.Produced, 1)
			e.Emit(who, model.EventSkill, "use_produced",
				fmt.Sprintf("Produced one %s.", e.ItemName(def.Produced)),
				map[string]any{"item": def.Produced.Code(), "qty": 1})
		}
	}
	if !done {
		return
	}
	if !entry.noUseExp && ctx.Cmd.Data[dataUseExp] > 0 {
		addSkillExperience(ctx, sk)
	}
	// INTENT: olympia/use.c:d_use calls consume_scroll(who, basis, c->wait)
	// after olympia/input.c:finish_command has counted c->wait down to 0, so
	// a one-charge scroll is never used up, while any other granting item
	// (charges 0) crumbles after its first use. The comments in
	// may_use_skill ("Items other than scrolls should take precedence, to
	// preserve the one-shot scrolls") and basic.c:new_scroll ("Let the
	// scroll get one use") show the reverse was meant: the days the use took
	// (at least one) are taken from a scroll or book, and other items last.
	basis := id.EntityID(ctx.Cmd.Data[dataUseBasis])
	if be := entity(e, basis); be != nil && (be.Subkind == model.SubScroll || be.Subkind == model.SubBook) {
		consumeScroll(e, who, basis, max(ctx.Cmd.DaysExecuting, 1))
	}
}

// cmdUseInterrupt passes an interrupted use on to the skill (olympia/use.c:i_use).
func cmdUseInterrupt(ctx *sim.Context) {
	entry, ok := useTable[ctx.Cmd.UseSkill]
	if !ok {
		return
	}
	if entry.command != "" {
		if spec, ok := ctx.Engine.Command(entry.command); ok && spec.Interrupt != nil {
			restore := runAs(ctx, entry.command)
			spec.Interrupt(ctx)
			restore()
		}
		return
	}
	if entry.interrupt != nil {
		entry.interrupt(ctx)
	}
}

// addSkillExperience raises who's experience in sk by one, at most once a
// turn, and only when who knows the skill rather than using it from a
// scroll or artifact (olympia/use.c:add_skill_experience).
func addSkillExperience(ctx *sim.Context, sk id.EntityID) {
	ctx.World.AddSkillExp(ctx.Who, sk)
}

// useSpeedups shortens or lengthens a use time for experience, a follower's
// god, and speed artifacts (olympia/use.c:experience_use_speedup,
// religion_use_speedup, artifact_use_speedup).
//
// INTENT: religion_use_speedup adds two days for a weakness skill even when
// c->wait is -1 (use until done) or 0 (instant), which turns those uses into
// fixed one- and two-day jobs. Speedups apply only to uses with a set length.
func useSpeedups(ctx *sim.Context, sk id.EntityID, wait, level int) int {
	if wait <= 0 {
		return wait
	}
	e := ctx.Engine
	if exp := max(level-1, 0); exp > 0 && wait >= 7 {
		switch {
		case wait >= 14:
			wait -= exp
		case wait >= 10:
			wait -= exp / 2
		case exp >= 2:
			wait--
		}
	}
	if rel := followerReligion(e, ctx.Who); rel != nil {
		school := skillSchool(e, sk)
		if rel.Strength == school && wait >= 5 {
			wait--
		}
		if rel.Weakness == school {
			wait += 2
		}
	}
	if art, days := bestArtifact(e, ctx.Who, model.ArtSpeedUse, int(sk)); art != id.Zero {
		wait = max(wait-days, 1)
		e.Emit(ctx.Who, model.EventSkill, "use_artifact_speedup",
			fmt.Sprintf("Using this skill is magically sped by %d day(s).", days), nil)
	}
	return wait
}

// mayUseSkill returns what lets who use sk: sk itself when who knows it, an
// item that grants it, or a scroll or book that grants it. Other items take
// precedence over scrolls and books so one-shot scrolls are kept
// (olympia/use.c:may_use_skill).
func mayUseSkill(e *sim.Engine, who, sk id.EntityID) id.EntityID {
	if SkillLevel(e, who, sk) > 0 {
		return sk
	}
	ent, ok := e.World.Get(who)
	if !ok {
		return id.Zero
	}
	var item, scroll id.EntityID
	for _, it := range ent.Items {
		ie := entity(e, it.Item)
		if ie == nil || ie.Item == nil || ie.Item.Magic == nil || !slices.Contains(ie.Item.Magic.MayUse, sk) {
			continue
		}
		if ie.Subkind == model.SubScroll || ie.Subkind == model.SubBook {
			scroll = it.Item
		} else {
			item = it.Item
		}
	}
	if item != id.Zero {
		return item
	}
	return scroll
}

// correctUseItem turns USE <scroll> into USE <first skill on the scroll>
// unless the item has its own use (olympia/use.c:correct_use_item).
func correctUseItem(e *sim.Engine, item id.EntityID) id.EntityID {
	ie := entity(e, item)
	if ie == nil || ie.Item == nil || ie.Item.Magic == nil || ie.Item.Magic.UseKey != 0 || len(ie.Item.Magic.MayUse) == 0 {
		return item
	}
	return ie.Item.Magic.MayUse[0]
}

// useItem handles USE <item> for items with their own use
// (olympia/use.c:v_use_item).
func useItem(ctx *sim.Context, item id.EntityID) (int, bool) {
	e := ctx.Engine
	if ctx.World.HasItem(ctx.Who, item) < 1 {
		e.Emit(ctx.Who, model.EventSkill, "use_item_missing", fmt.Sprintf("%s has no %s.", ctx.Who, item), nil)
		return 0, false
	}
	ie := entity(e, item)
	key := 0
	if ie.Item != nil && ie.Item.Magic != nil {
		key = ie.Item.Magic.UseKey
	}
	if key == 0 && ie.Subkind != model.SubSpecialStaff && artifactOf(e, item) == nil {
		e.Emit(ctx.Who, model.EventSkill, "use_item_nothing", "Nothing special happens.", nil)
		return 0, false
	}
	if key == 0 && ie.Subkind == model.SubSpecialStaff {
		return useSpecialStaff(ctx)
	}
	if a := artifactOf(e, item); key == 0 && a != nil {
		return useArtifact(ctx, item, a)
	}
	switch key {
	case UseKeyHealPotion:
		return useHealPotion(ctx, item)
	case UseKeyDeathPotion:
		return useDeathPotion(ctx, item)
	case UseKeySlavePotion:
		return useSlavePotion(ctx, item)
	case UseKeyWeightlessnessPotion:
		return useWeightlessnessPotion(ctx, item)
	case UseKeyFieryPotion:
		return useFieryPotion(ctx, item)
	case UseKeyProjCast:
		if inSafeNow(ctx.World, ctx.Who) {
			e.Emit(ctx.Who, model.EventSkill, "use_safe_haven", "Magic may not be used in safe havens.", nil)
			return 0, false
		}
		return useProjCastPotion(ctx, item)
	case UseKeyQuickCast:
		if inSafeNow(ctx.World, ctx.Who) {
			e.Emit(ctx.Who, model.EventSkill, "use_safe_haven", "Magic may not be used in safe havens.", nil)
			return 0, false
		}
		return useQuickCastPotion(ctx, item)
	case UseKeyFaeryStone:
		return useFaeryStone(ctx, item)
	case UseKeyDrum:
		return useDrum(ctx)
	}
	e.Emit(ctx.Who, model.EventSkill, "use_item_nothing", "Nothing happens.", nil)
	return 0, false
}

// curAura returns who's current aura.
func curAura(e *sim.Engine, who id.EntityID) int {
	if ent, ok := e.World.Get(who); ok && ent.Char != nil && ent.Char.Magic != nil {
		return ent.Char.Magic.CurAura
	}
	return 0
}

// reqGroups splits a skill's requirements into groups of alternatives: each
// group is a run of "or" entries ended by one entry that is not "or", and
// the group's last entry says whether the chosen item is consumed.
func reqGroups(reqs []model.SkillReq) [][]model.SkillReq {
	var groups [][]model.SkillReq
	start := 0
	for i, r := range reqs {
		if r.Consume != model.ReqOr || i == len(reqs)-1 {
			groups = append(groups, reqs[start:i+1])
			start = i + 1
		}
	}
	return groups
}

// chooseReq returns the first entry of a group that who has enough of.
func chooseReq(e *sim.Engine, who id.EntityID, group []model.SkillReq) (model.SkillReq, bool) {
	for _, r := range group {
		if e.World.HasItem(who, r.Item) >= r.Qty {
			return r, true
		}
	}
	return group[len(group)-1], false
}

// meetsRequirements reports whether who has the items sk needs, naming the
// first missing one (olympia/use.c:meets_requirements).
func meetsRequirements(e *sim.Engine, who, sk id.EntityID) bool {
	def := skillDef(e, sk)
	if def == nil {
		return true
	}
	for _, group := range reqGroups(def.Req) {
		if r, ok := chooseReq(e, who, group); !ok {
			e.Emit(who, model.EventSkill, "use_missing_item",
				fmt.Sprintf("%s does not have %d %s.", who, r.Qty, e.ItemName(r.Item)),
				map[string]any{"item": r.Item.Code(), "qty": r.Qty})
			return false
		}
	}
	return true
}

// consumeRequirements takes the consumed items sk needs from who
// (olympia/use.c:consume_requirements).
func consumeRequirements(e *sim.Engine, who, sk id.EntityID) {
	def := skillDef(e, sk)
	if def == nil {
		return
	}
	for _, group := range reqGroups(def.Req) {
		r, _ := chooseReq(e, who, group)
		if group[len(group)-1].Consume == model.ReqYes {
			e.World.SubItem(who, r.Item, r.Qty)
		}
	}
}
