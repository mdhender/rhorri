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
	"rhorri/internal/world"
)

// Keys stored in Command.Data by stealth skills.
const dataThiefGold = "thief_gold"

// checkStandaloneSkill verifies who knows sk when a skill-backed command is
// issued directly (e.g. HIDE, BRIBE) rather than via USE (which checks
// mayUseSkill including scrolls and artifacts).
func checkStandaloneSkill(ctx *sim.Context, sk id.EntityID) bool {
	if ctx.Cmd.UseSkill != id.Zero {
		return true
	}
	if SkillLevel(ctx.Engine, ctx.Who, sk) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "skill_required",
			fmt.Sprintf("Requires %s.", ctx.World.SkillName(sk)),
			map[string]any{"skill": sk.Code()})
		return false
	}
	return true
}

// awardStandaloneExp awards skill experience when a command runs directly
// rather than through USE (which awards experience in completeUse).
func awardStandaloneExp(ctx *sim.Context, sk id.EntityID) {
	if ctx.Cmd.UseSkill == id.Zero {
		ctx.World.AddSkillExp(ctx.Who, sk)
	}
}

func ensureCharMagic(w *world.World, who id.EntityID) *model.CharMagic {
	ent, ok := w.Get(who)
	if !ok || ent.Char == nil {
		return nil
	}
	if ent.Char.Magic == nil {
		ent.Char.Magic = &model.CharMagic{}
	}
	return ent.Char.Magic
}

func parseEntityArg(args []string, idx int) (id.EntityID, bool) {
	if idx >= len(args) {
		return id.Zero, false
	}
	eid, err := id.ParseBracketed(args[idx])
	if err != nil {
		return id.Zero, false
	}
	return eid, true
}

func parseIntArg(args []string, idx, defVal int) int {
	if idx >= len(args) {
		return defVal
	}
	v, err := strconv.Atoi(args[idx])
	if err != nil {
		return defVal
	}
	return v
}

func checkCharHere(ctx *sim.Context, target id.EntityID) bool {
	if target == id.Zero || !ctx.World.CharHere(ctx.Who, target) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "target_not_here",
			fmt.Sprintf("%s is not here.", target),
			map[string]any{"target": target.Code()})
		return false
	}
	return true
}

func checkStillHere(ctx *sim.Context, target id.EntityID) bool {
	ent, ok := ctx.World.Get(target)
	if !ok || ent.Kind != model.KindChar {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "target_not_char",
			fmt.Sprintf("%s is not a character.", target),
			map[string]any{"target": target.Code()})
		return false
	}
	if !ctx.World.CharHere(ctx.Who, target) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "target_gone",
			fmt.Sprintf("%s can no longer be seen here.", ent.Name),
			map[string]any{"target": target.Code()})
		return false
	}
	return true
}

func checkCharGone(ctx *sim.Context, target id.EntityID) bool {
	if !checkStillHere(ctx, target) {
		return false
	}
	if ent, ok := ctx.World.Get(target); ok && ent.Char != nil && ent.Char.Moving > 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "target_left",
			fmt.Sprintf("%s has left.", ent.Name),
			map[string]any{"target": target.Code()})
		return false
	}
	return true
}

func garrisonHere(w *world.World, where id.EntityID) id.EntityID {
	prov := w.Province(where)
	if prov == id.Zero {
		return id.Zero
	}
	pe, ok := w.Get(prov)
	if !ok {
		return id.Zero
	}
	for _, child := range pe.Here {
		if ce, ok := w.Get(child); ok && ce.Kind == model.KindChar && ce.Subkind == model.SubGarrison {
			return child
		}
	}
	return id.Zero
}

func cloakLord(e *sim.Engine, who id.EntityID) bool {
	return SkillLevel(e, who, SkillHideLord) > 0
}

// --- Spy Inventory [1202] (olympia/stealth.c:v_spy_inv, d_spy_inv) ---

func startSpyInv(ctx *sim.Context) (int, bool) {
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !checkCharHere(ctx, target) {
		return 0, false
	}
	ctx.Cmd.Target = target
	return ctx.Cmd.Wait, true
}

func finishSpyInv(ctx *sim.Context) (bool, bool) {
	target := ctx.Cmd.Target
	if !checkStillHere(ctx, target) {
		return true, false
	}
	te, _ := ctx.World.Get(target)
	items := make([]map[string]any, 0, len(te.Items))
	for _, it := range te.Items {
		if it.Qty > 0 {
			items = append(items, map[string]any{
				"item": it.Item.Code(),
				"name": ctx.Engine.ItemName(it.Item),
				"qty":  it.Qty,
			})
		}
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "spy_inv",
		fmt.Sprintf("Discovered the inventory of %s.", te.Name),
		map[string]any{"target": target.Code(), "items": items})
	return true, true
}

// --- Spy Skills [1203] (olympia/stealth.c:v_spy_skills, d_spy_skills) ---

func startSpySkills(ctx *sim.Context) (int, bool) {
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !checkCharHere(ctx, target) {
		return 0, false
	}
	ctx.Cmd.Target = target
	return ctx.Cmd.Wait, true
}

func finishSpySkills(ctx *sim.Context) (bool, bool) {
	target := ctx.Cmd.Target
	if !checkStillHere(ctx, target) {
		return true, false
	}
	te, _ := ctx.World.Get(target)
	var known []string
	if te.Char != nil {
		for _, s := range te.Char.Skills {
			if s.Know == model.SkillKnown {
				known = append(known, s.Skill.Code())
			}
		}
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "spy_skills",
		fmt.Sprintf("Learned the skills of %s.", te.Name),
		map[string]any{"target": target.Code(), "skills": known})
	return true, true
}

// --- Spy Lord [1204] (olympia/stealth.c:v_spy_lord, d_spy_lord) ---

func startSpyLord(ctx *sim.Context) (int, bool) {
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !checkCharHere(ctx, target) {
		return 0, false
	}
	ctx.Cmd.Target = target
	return ctx.Cmd.Wait, true
}

func finishSpyLord(ctx *sim.Context) (bool, bool) {
	target := ctx.Cmd.Target
	if !checkStillHere(ctx, target) {
		return true, false
	}
	if cloakLord(ctx.Engine, target) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "spy_lord_failed",
			fmt.Sprintf("Failed to learn the lord of %s.", target),
			map[string]any{"target": target.Code()})
		return true, false
	}
	parent := ctx.World.Player(target)
	te, _ := ctx.World.Get(target)
	parentName := parent.Code()
	if pe, ok := ctx.World.Get(parent); ok && pe.Name != "" {
		parentName = pe.Name
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "spy_lord",
		fmt.Sprintf("%s is sworn to %s.", te.Name, parentName),
		map[string]any{"target": target.Code(), "lord": parent.Code()})
	return true, true
}

// --- Conceal Self [1290] / HIDE (olympia/stealth.c:v_hide, d_hide) ---

func cmdHideStart(ctx *sim.Context) (int, bool) {
	if !checkStandaloneSkill(ctx, SkillHideSelf) {
		return 0, false
	}
	flag := parseIntArg(ctx.Args, 0, 0)
	if flag != 0 && !ctx.World.CharAloneStealth(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_not_alone", "Must be alone to hide.", nil)
		return 0, false
	}
	if flag == 0 {
		if m := ensureCharMagic(ctx.World, ctx.Who); m != nil {
			m.HideSelf = false
		}
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_off", "No longer hidden.", nil)
		return 0, true
	}
	return 3, true
}

func cmdHideFinish(ctx *sim.Context) (bool, bool) {
	if !ctx.World.CharAloneStealth(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_not_alone", "Must be alone to hide.", nil)
		return true, false
	}
	if m := ensureCharMagic(ctx.World, ctx.Who); m != nil {
		m.HideSelf = true
	}
	awardStandaloneExp(ctx, SkillHideSelf)
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_on", "Now hidden.", nil)
	return true, true
}

// --- Conceal Nation [1291] (olympia/stealth.c:v_conceal_nation, d_conceal_nation) ---

func startConcealNation(ctx *sim.Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "conceal_nation_error", "Must specify a nation prefix.", nil)
		return 0, false
	}
	natID := ctx.World.FindNation(ctx.Args[0])
	if natID == id.Zero {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "conceal_nation_error",
			fmt.Sprintf("The prefix %q doesn't match any nation.", ctx.Args[0]), nil)
		return 0, false
	}
	if ctx.World.GetEffect(ctx.Who, model.EffectConcealNation, 0) != 0 {
		ctx.World.DeleteEffect(ctx.Who, model.EffectConcealNation, 0)
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "conceal_nation_removed",
			"You remove your previous disguise to reveal your true nation.", nil)
	}
	ctx.Cmd.Target = natID
	return ctx.Cmd.Wait, true
}

func finishConcealNation(ctx *sim.Context) (bool, bool) {
	natID := ctx.Cmd.Target
	if natID == id.Zero && len(ctx.Args) > 0 {
		natID = ctx.World.FindNation(ctx.Args[0])
	}
	natDef := ctx.World.NationDef(natID)
	if natID == id.Zero || natDef == nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "conceal_nation_error",
			"For some reason, you cannot conceal your nation.", nil)
		return true, false
	}
	ctx.World.DeleteAllEffects(ctx.Who, model.EffectConcealNation, 0)
	_ = ctx.World.AddEffect(ctx.Who, model.Effect{
		Type: model.EffectConcealNation,
		Days: 14,
		Data: int(natID),
	})
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "conceal_nation",
		fmt.Sprintf("You now have the appearance of a citizen of the %s.", natDef.Name),
		map[string]any{"nation": natID.Code(), "name": natDef.Name})
	return true, true
}

// --- Sneak Into Structure [1233] / SNEAK (olympia/stealth.c:v_sneak, d_sneak) ---

func resolveSneakDest(ctx *sim.Context) (dest id.EntityID, exiting bool, ok bool) {
	w := ctx.World
	if !w.CharAloneStealth(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_not_alone", "Must be alone in order to sneak.", nil)
		return id.Zero, false, false
	}
	where := w.Subloc(ctx.Who)
	outside := w.Subloc(where)
	var ex *world.ExitView
	if len(ctx.Args) > 0 {
		var reason string
		ex, reason = sim.ResolveExit(w, ctx.Who, where, ctx.Args[0], false, false)
		if ex == nil {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_blocked", reason, nil)
			return id.Zero, false, false
		}
		dest = ex.Destination
	} else {
		dest = outside
	}
	if dest == outside {
		if w.LocDepth(where) != model.DepthBuild {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_error", "Not in a structure.", nil)
			return id.Zero, false, false
		}
		if oe, ok := w.Get(outside); ok && oe.Subkind == model.SubOcean {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_error", "May not leave while on the ocean.", nil)
			return id.Zero, false, false
		}
		return outside, true, true
	}
	if w.LocDepth(dest) != model.DepthBuild {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_error", "May only sneak into buildings and ships.", nil)
		return id.Zero, false, false
	}
	if ex != nil && ex.Impassable {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_blocked", "That route is impassable.", nil)
		return id.Zero, false, false
	}
	if de, ok := w.Get(dest); ok && de.Subloc != nil && de.Subloc.Moving > 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_blocked",
			fmt.Sprintf("%s is underway. Boarding is not possible.", de.Name), nil)
		return id.Zero, false, false
	}
	return dest, false, true
}

func cmdSneakStart(ctx *sim.Context) (int, bool) {
	if !checkStandaloneSkill(ctx, SkillSneakBuild) {
		return 0, false
	}
	dest, _, ok := resolveSneakDest(ctx)
	if !ok {
		return 0, false
	}
	ctx.Cmd.Target = dest
	return 3, true
}

func cmdSneakFinish(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	dest, exiting, ok := resolveSneakDest(ctx)
	if !ok {
		return true, false
	}
	if err := w.SetWhere(ctx.Who, dest); err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_error", err.Error(), nil)
		return true, false
	}
	w.ClearContacts(ctx.Who)
	w.TouchLoc(ctx.Who)
	awardStandaloneExp(ctx, SkillSneakBuild)
	if exiting {
		name := where.Code()
		if we, ok := w.Get(where); ok && we.Name != "" {
			name = we.Name
		}
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_out",
			fmt.Sprintf("Now outside of %s.", name),
			map[string]any{"from": where.Code(), "to": dest.Code()})
	} else {
		name := dest.Code()
		if de, ok := w.Get(dest); ok && de.Name != "" {
			name = de.Name
		}
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "sneak_in",
			fmt.Sprintf("Now inside %s.", name),
			map[string]any{"from": where.Code(), "to": dest.Code()})
	}
	return true, true
}

// --- SEEK [target] (olympia/stealth.c:v_seek, d_seek) ---

func cmdSeekStart(ctx *sim.Context) (int, bool) {
	w := ctx.World
	if len(ctx.Args) > 0 {
		target, ok := parseEntityArg(ctx.Args, 0)
		if !ok {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "seek_error",
				fmt.Sprintf("%s is not a character.", ctx.Args[0]), nil)
			return 0, false
		}
		te, exists := w.Get(target)
		if !exists || te.Kind != model.KindChar {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "seek_error",
				fmt.Sprintf("%s is not a character.", target), nil)
			return 0, false
		}
		if w.CharHere(ctx.Who, target) {
			w.AddContact(target, ctx.Who)
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "seek_found",
				fmt.Sprintf("%s is here.", te.Name),
				map[string]any{"target": target.Code()})
			return 0, true
		}
		ctx.Cmd.Target = target
	}
	return 7, true
}

func cmdSeekFinish(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	done := ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait
	chance := 50
	if SkillLevel(ctx.Engine, ctx.Who, SkillSpotHidden) > 0 {
		chance += 5 * w.SkillExp(ctx.Who, SkillSpotHidden)
	}

	if target := ctx.Cmd.Target; target != id.Zero {
		te, ok := w.Get(target)
		if !ok || te.Kind != model.KindChar {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "seek_error",
				fmt.Sprintf("%s is not a character.", target), nil)
			return true, false
		}
		if w.CharHere(ctx.Who, target) {
			w.AddContact(target, ctx.Who)
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "seek_found",
				fmt.Sprintf("%s is here.", te.Name),
				map[string]any{"target": target.Code()})
			return true, true
		}
		if SkillLevel(ctx.Engine, target, SkillHideSelf) > 0 && w.CharReallyHidden(target) {
			chance -= 5 * w.SkillExp(target, SkillHideSelf)
		}
		if w.Subloc(ctx.Who) == w.Subloc(target) {
			if roll, err := w.System.RNG.Range(1, 100); err == nil && roll < chance {
				w.AddContact(target, ctx.Who)
				ctx.Engine.Emit(ctx.Who, model.EventSkill, "seek_found",
					fmt.Sprintf("Found %s.", te.Name),
					map[string]any{"target": target.Code()})
				return true, true
			}
		}
		return done, true
	}

	// General seek: check hidden nobles in the same sublocation.
	where := w.Subloc(ctx.Who)
	if loc, ok := w.Get(where); ok {
		for _, child := range loc.Here {
			ce, ok := w.Get(child)
			if !ok || ce.Kind != model.KindChar || w.CharHere(ctx.Who, child) {
				continue
			}
			tmp := chance
			if SkillLevel(ctx.Engine, child, SkillHideSelf) > 0 && w.CharReallyHidden(child) {
				tmp -= 5 * w.SkillExp(child, SkillHideSelf)
			}
			if roll, err := w.System.RNG.Range(1, 200); err == nil && roll <= tmp {
				w.AddContact(child, ctx.Who)
				ctx.Engine.Emit(ctx.Who, model.EventSkill, "seek_found",
					fmt.Sprintf("Found %s.", ce.Name),
					map[string]any{"target": child.Code()})
				break
			}
		}
	}
	return done, true
}

// --- Learn of Richest Nearby Noble [1230] (olympia/stealth.c:v_find_rich, d_find_rich) ---

func addFillProvinces(w *world.World, where id.EntityID, list *[]id.EntityID, maxDepth, depth int) {
	if slices.Contains(*list, where) {
		return
	}
	*list = append(*list, where)
	if depth >= maxDepth {
		return
	}
	le, ok := w.Get(where)
	if !ok || le.Loc == nil {
		return
	}
	for _, next := range le.Loc.Exits {
		if next != id.Zero {
			addFillProvinces(w, next, list, maxDepth, depth+1)
		}
	}
}

func startFindRich(ctx *sim.Context) (int, bool) {
	where := ctx.World.Subloc(ctx.Who)
	if we, ok := ctx.World.Get(where); !ok || we.Subkind != model.SubInn {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "find_rich_needs_inn", "May only be used in an inn.", nil)
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishFindRich(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	if we, ok := w.Get(where); !ok || we.Subkind != model.SubInn {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "find_rich_needs_inn", "May only be used in an inn.", nil)
		return true, false
	}
	prov := w.Province(where)
	var provs []id.EntityID
	addFillProvinces(w, prov, &provs, 3, 1)

	pl := w.Player(ctx.Who)
	maxGold := 500
	var richest id.EntityID
	for _, p := range provs {
		for _, chID := range w.AllCharHere(p) {
			if w.Player(chID) == pl {
				continue
			}
			if n := w.HasItem(chID, ItemGold); n >= maxGold {
				maxGold = n
				richest = chID
			}
		}
	}
	if richest == id.Zero {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "find_rich_none",
			"No wealthy nobles are rumored to be nearby.", nil)
		return true, true
	}
	desc := "vast quantity"
	if maxGold <= 1000 {
		desc = "large sum"
	} else if maxGold <= 2000 {
		desc = "considerable amount"
	}
	name := richest.Code()
	if re, ok := w.Get(richest); ok && re.Name != "" {
		name = re.Name
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "find_rich",
		fmt.Sprintf("Rumors claim that one %s is nearby, and possesses a %s of gold.", name, desc),
		map[string]any{"target": richest.Code(), "tier": desc})
	return true, true
}

// --- Torture Prisoner [1231] / TORTURE (olympia/stealth.c:v_torture, d_torture) ---

func checkTortureTarget(ctx *sim.Context, target id.EntityID) bool {
	w := ctx.World
	if !w.IsPrisoner(target) || w.StackLeader(target) != w.StackLeader(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "torture_not_prisoner",
			fmt.Sprintf("%s is not a prisoner of %s.", target, ctx.Who), nil)
		return false
	}
	te, ok := w.Get(target)
	if !ok || te.Char == nil || w.IsNPC(target) ||
		te.Char.LoyaltyKind == model.LoyNPC || te.Char.LoyaltyKind == model.LoySummon {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "torture_npc", "NPCs cannot be tortured.", nil)
		return false
	}
	return true
}

func cmdTortureStart(ctx *sim.Context) (int, bool) {
	if !checkStandaloneSkill(ctx, SkillTorture) {
		return 0, false
	}
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !checkTortureTarget(ctx, target) {
		return 0, false
	}
	ctx.Cmd.Target = target
	return 7, true
}

func cmdTortureFinish(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	target := ctx.Cmd.Target
	if !checkTortureTarget(ctx, target) {
		return true, false
	}
	ctx.Engine.AddCharDamage(target, 50, ctx.Who)
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar || te.Char == nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "torture_died",
			fmt.Sprintf("%s died under torture.", target),
			map[string]any{"target": target.Code()})
		return true, false
	}
	if w.GetEffect(target, model.EffectGuardLoyalty, 0) != 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "torture_resisted",
			"The prisoner laughs at your torture!",
			map[string]any{"target": target.Code()})
		return true, false
	}
	chance := 0
	switch te.Char.LoyaltyKind {
	case model.LoyOath:
		if te.Char.LoyaltyRate == 1 {
			chance = 10
		}
	case model.LoyContract:
		chance = 50
	case model.LoyFear:
		chance = 100
	}
	roll, err := w.System.RNG.Range(1, 100)
	if err != nil || roll > chance {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "torture_refused",
			"The prisoner refused to talk.",
			map[string]any{"target": target.Code()})
		return true, false
	}
	awardStandaloneExp(ctx, SkillTorture)
	pl := w.Player(target)
	plName := pl.Code()
	if pe, ok := w.Get(pl); ok && pe.Name != "" {
		plName = pe.Name
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "torture_success",
		fmt.Sprintf("%s belongs to faction %s.", te.Name, plName),
		map[string]any{"target": target.Code(), "lord": pl.Code()})
	return true, true
}

// --- Petty Thievery [1201] (olympia/stealth.c:v_petty_thief, d_petty_thief) ---

func startPettyThief(ctx *sim.Context) (int, bool) {
	w := ctx.World
	if !w.CharAloneStealth(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "thief_not_alone", "Must be alone to thieve.", nil)
		return 0, false
	}
	where := w.Subloc(ctx.Who)
	prov := w.Province(where)
	if w.HasItem(prov, ItemPeasant) < 100 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "thief_no_peasants",
			"This area is so deserted there's no opportunity for thievery.", nil)
		return 0, false
	}
	chance := 0
	switch SkillLevel(ctx.Engine, ctx.Who, SkillPettyThief) {
	case ExpNovice:
		chance = 5
	case ExpJourneyman:
		chance = 3
	case ExpTeacher:
		chance = 1
	}
	if garr := garrisonHere(w, where); garr != id.Zero && chance > 0 {
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= chance {
			_ = w.TakePrisoner(garr, ctx.Who)
			ctx.Engine.EmitLocation(where, ctx.Who, model.EventSkill, "thief_caught",
				fmt.Sprintf("%s was caught thieving the local peasants!", ctx.Who),
				map[string]any{"garrison": garr.Code()}, w.Player(garr))
			return 0, false
		}
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataThiefGold] = 0
	return ctx.Cmd.Wait, true
}

func finishPettyThief(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	if we, ok := w.Get(where); ok && we.Subkind == model.SubCity {
		where = w.Province(where)
	}
	earned := ctx.Cmd.Data[dataThiefGold]
	if !w.CharAloneStealth(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "thief_not_alone", "Must be alone to thieve.",
			map[string]any{"gold": earned})
		return true, false
	}
	if w.HasItem(where, ItemPeasant) < 100 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "thief_no_peasants",
			"Not enough peasantry here to use this skill.", map[string]any{"gold": earned})
		return true, false
	}
	avail := w.HasItem(where, ItemGold)
	if avail < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "thief_no_gold",
			"The peasants here have no more gold.", map[string]any{"gold": earned})
		return true, false
	}
	amount := 0
	switch ctx.Cmd.Data[dataUseExp] {
	case ExpNovice:
		amount = 1
	case ExpJourneyman:
		amount = 2
	case ExpTeacher:
		amount = 4
	case ExpMaster:
		amount = 7
	case ExpGrand:
		amount = 10
	}
	if amount > avail {
		amount = avail
	}
	w.SubItem(where, ItemGold, amount)
	// "Draw Crowds" improves the take by 50% (rounded).
	if w.GetEffect(where, model.EffectImproveProduction, int(ItemPettyThief)) != 0 {
		amount += int(float64(amount)*0.50 + 0.50)
	}
	_ = w.AddItem(ctx.Who, ItemGold, amount)
	earned += amount
	ctx.Cmd.Data[dataThiefGold] = earned

	// Drive away 1-3 peasants from the province.
	if flee, err := w.System.RNG.Range(1, 3); err == nil {
		prov := w.Province(where)
		w.SubItem(prov, ItemPeasant, min(flee, w.HasItem(prov, ItemPeasant)))
	}

	done := ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait
	if done {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "thief_earned",
			fmt.Sprintf("Earned %d gold thieving.", earned),
			map[string]any{"gold": earned})
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll < 10 {
			ctx.Engine.EmitLocation(where, ctx.Who, model.EventSkill, "thief_rumor",
				"There are rumors that a thief is loose in the area.", nil)
		}
	}
	return done, true
}

// --- Assassinate Noble [1292] (olympia/stealth.c:v_assassinate, d_assassinate) ---

func startAssassinate(ctx *sim.Context) (int, bool) {
	where := ctx.World.Subloc(ctx.Who)
	we, ok := ctx.World.Get(where)
	if !ok || (we.Subkind != model.SubCity && we.Subkind != model.SubCastle) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "assassinate_wrong_loc",
			"You may only assassinate in cities and castles.", nil)
		return 0, false
	}
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "assassinate_error", "Must specify a target noble.", nil)
		return 0, false
	}
	ctx.Cmd.Target = target
	return ctx.Cmd.Wait, true
}

func finishAssassinate(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	we, ok := w.Get(where)
	if !ok || (we.Subkind != model.SubCity && we.Subkind != model.SubCastle) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "assassinate_wrong_loc",
			"You may only assassinate in cities and castles.", nil)
		return true, false
	}
	target := ctx.Cmd.Target
	if !checkStillHere(ctx, target) {
		return true, false
	}
	te, _ := w.Get(target)
	targetName := te.Name

	baseRoll, err := w.System.RNG.Range(1, 50)
	if err != nil {
		return true, false
	}
	chance := baseRoll - 25 + 5*w.SkillExp(ctx.Who, SkillAssassinate)

	var bodyguard id.EntityID
	for _, member := range w.StackMembers(w.StackLeader(target)) {
		if member == target {
			continue
		}
		if exp := w.SkillExp(member, SkillProtectNoble); exp > 0 {
			chance -= 5 * exp
			if bodyguard == id.Zero {
				bodyguard = member
			}
		}
	}
	if chance > 75 {
		chance = 75
	}

	roll, err := w.System.RNG.Range(1, 100)
	killed := err == nil && roll < chance
	if killed {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "assassinate_success",
			fmt.Sprintf("You assassinate %s!", targetName),
			map[string]any{"target": target.Code()})
		ctx.Engine.EmitLocation(where, id.Zero, model.EventSkill, "assassinate_killed",
			fmt.Sprintf("An assassin kills %s!", targetName),
			map[string]any{"target": target.Code()}, w.Player(target))
		if ctx.Engine.KillChar != nil {
			ctx.Engine.KillChar(target, id.Zero)
		}
	} else {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "assassinate_failed",
			"Your assassination attempt fails!",
			map[string]any{"target": target.Code()})
		ctx.Engine.Emit(target, model.EventSkill, "assassinate_survived",
			"An assassin nearly kills you!", nil)
		ctx.Engine.EmitLocation(where, id.Zero, model.EventSkill, "assassinate_attempt",
			fmt.Sprintf("An assassin attempts to kill %s!", targetName),
			map[string]any{"target": target.Code()}, w.Player(target))
	}

	// INTENT: doc/r.texi "Assassinate Noble [1292]" states "If the assassination
	// fails, or the slain target has bodyguards, there is a 25% chance that the
	// assassin will be captured after the assassination." olympia/stealth.c:961
	// calls take_prisoner(target, c->who) even when target was just killed and
	// converted to a dead body, and skips capture on failed attempts without
	// bodyguards. Capture into target when target survives, or into the first
	// surviving bodyguard when target was slain.
	var capturer id.EntityID
	if !killed {
		capturer = target
	} else if bodyguard != id.Zero {
		if be, ok := w.Get(bodyguard); ok && be.Kind == model.KindChar {
			capturer = bodyguard
		}
	}
	if capturer != id.Zero {
		if capRoll, err := w.System.RNG.Range(1, 100); err == nil && capRoll < 25 {
			_ = w.TakePrisoner(capturer, ctx.Who)
			ctx.Engine.EmitTarget(capturer, ctx.Who, model.EventSkill, "assassinate_captured",
				"You capture the assassin!",
				map[string]any{"assassin": ctx.Who.Code(), "capturer": capturer.Code()})
			return true, false
		}
	}
	return true, true
}
