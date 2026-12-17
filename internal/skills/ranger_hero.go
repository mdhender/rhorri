// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"

	"rhorri/internal/model"
	"rhorri/internal/sim"
)

const (
	tacticsFactor  = 0.02
	tacticsLimit   = 2.0
	forcedMarchFee = 10
)

// --- Find Food in Wilderness [1903] (olympia/ranger.c:v_find_food, d_find_food) ---

func checkWilderness(ctx *sim.Context) bool {
	w, who := ctx.World, ctx.Who
	if w.HasItem(w.Province(who), ItemPeasant) >= 100 {
		ctx.Engine.Emit(who, model.EventSkill, "find_food_not_wilderness",
			"You may only search for food in wilderness provinces.", nil)
		return false
	}
	return true
}

func startFindFood(ctx *sim.Context) (int, bool) {
	if !checkWilderness(ctx) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishFindFood(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !checkWilderness(ctx) {
		return true, false
	}
	prev := w.GetEffect(who, model.EffectFoodFound, 0)
	w.DeleteAllEffects(who, model.EffectFoodFound, 0)

	exp := 0
	if se := w.GetSkillEntry(who, SkillFindFood); se != nil && se.Know == model.SkillKnown {
		exp = se.Experience
	}
	// INTENT: olympia/ranger.c:d_find_food adds 10 before halving/quartering
	// only skill_exp for mountains/deserts; doc/r.texi "Find Food in Wilderness
	// [1903]" states the total amount of food found (10 + experience) is halved
	// in mountains and quartered in deserts.
	found := 10 + exp
	switch subkindOf(e, w.Province(who)) {
	case model.SubMountain:
		found /= 2
	case model.SubDesert:
		found /= 4
	}
	total := prev + found
	if err := w.AddEffect(who, model.Effect{Type: model.EffectFoodFound, Days: 35, Data: total}); err != nil {
		e.Emit(who, model.EventSkill, "find_food_failed",
			"Through some odd circumstance you cannot find any food!", nil)
		return true, false
	}
	e.Emit(who, model.EventSkill, "find_food",
		fmt.Sprintf("Found food for %d men (%d total).", found, total),
		map[string]any{"found": found, "total": total})
	return true, true
}

// --- Personal Fight to the Death [3403] (olympia/hero.c:v_personal_fight_to_death) ---

func startPersonalFightToDeath(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	flag := max(0, min(100, parseIntArg(ctx.Args, 0, 0)))
	if ch, ok := w.Get(who); ok && ch.Char != nil {
		ch.Char.PersonalBreakPoint = flag
	}
	e.Emit(who, model.EventSkill, "personal_break_set",
		fmt.Sprintf("%s will now leave battle when he has %d health remaining.", entityName(w, who), flag),
		map[string]any{"break_point": flag})
	return 0, true
}

// --- Forced March [3484] (olympia/hero.c:v_forced_march) ---

func startForcedMarch(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !charge(w, who, forcedMarchFee) {
		e.Emit(who, model.EventSkill, "forced_march_no_gold",
			fmt.Sprintf("Can't afford %d gold to prepare for a forced march.", forcedMarchFee), nil)
		return 0, false
	}
	if w.GetEffect(who, model.EffectForcedMarch, 0) > 0 {
		e.Emit(who, model.EventSkill, "forced_march_already",
			"You are already prepared for a forced march.", nil)
		return ctx.Cmd.Wait, true
	}
	if err := w.AddEffect(who, model.Effect{Type: model.EffectForcedMarch, Days: -1, Data: 1}); err != nil {
		e.Emit(who, model.EventSkill, "forced_march_failed",
			"For some reason, you cannot prepare for a forced march!", nil)
		return 0, false
	}
	e.Emit(who, model.EventSkill, "forced_march_ready",
		"Now prepared to make the next move as a forced march.", nil)
	return ctx.Cmd.Wait, true
}

// --- Combat & Heroism training skills (olympia/c2.c, olympia/combat.c) ---

func startFightToDeath(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	flag := max(0, min(100, parseIntArg(ctx.Args, 0, 0)))
	if ch, ok := w.Get(who); ok && ch.Char != nil {
		ch.Char.BreakPoint = flag
	}
	e.Emit(who, model.EventSkill, "break_set",
		fmt.Sprintf("Troops led by %s will break at %d%%.", entityName(w, who), flag),
		map[string]any{"break_point": flag})
	return 0, true
}

func startTrainStat(ctx *sim.Context) (int, bool) {
	return ctx.Cmd.Wait, true
}

func finishArchery(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil {
		return true, false
	}
	ch.Char.Missile++
	e.Emit(who, model.EventSkill, "archery_trained",
		fmt.Sprintf("Missile rating now %d.", ch.Char.Missile),
		map[string]any{"missile": ch.Char.Missile})
	return true, true
}

func finishDefense(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil {
		return true, false
	}
	ch.Char.Defense++
	e.Emit(who, model.EventSkill, "defense_trained",
		fmt.Sprintf("Defense rating now %d.", ch.Char.Defense),
		map[string]any{"defense": ch.Char.Defense})
	return true, true
}

func finishSwordplay(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil {
		return true, false
	}
	ch.Char.Attack++
	e.Emit(who, model.EventSkill, "swordplay_trained",
		fmt.Sprintf("Attack rating now %d.", ch.Char.Attack),
		map[string]any{"attack": ch.Char.Attack})
	return true, true
}

func startAttackTactics(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if se := w.GetSkillEntry(who, SkillAttackTactics); se != nil &&
		1.0+float64(se.Experience)*tacticsFactor >= tacticsLimit {
		e.Emit(who, model.EventSkill, "tactics_maxed",
			"You will not benefit from further practice of this skill.", nil)
		return 0, false
	}
	return startPracticeSkill(ctx, SkillAttackTactics)
}

func startDefenseTactics(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if se := w.GetSkillEntry(who, SkillDefenseTactics); se != nil &&
		1.0+float64(se.Experience)*tacticsFactor >= tacticsLimit {
		e.Emit(who, model.EventSkill, "tactics_maxed",
			"You will not benefit from further practice of this skill.", nil)
		return 0, false
	}
	return startPracticeSkill(ctx, SkillDefenseTactics)
}
