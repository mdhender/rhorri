// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// entityName returns "Name [code]" for eid, or its code when unnamed.
func entityName(w *world.World, eid id.EntityID) string {
	if ent, ok := w.Get(eid); ok && ent.Name != "" {
		return fmt.Sprintf("%s %s", ent.Name, eid)
	}
	return eid.String()
}

// justName returns the entity's Name, or its code when unnamed.
func justName(w *world.World, eid id.EntityID) string {
	if ent, ok := w.Get(eid); ok && ent.Name != "" {
		return ent.Name
	}
	return eid.String()
}

// ghostWarriorDecay evaporates 1 ghost warrior per month from each non-NPC
// noble (olympia/day.c:ghost_warrior_decay).
func ghostWarriorDecay(e *sim.Engine) {
	w := e.World
	for _, ch := range w.ByKind(model.KindChar) {
		if w.IsNPC(ch.ID) {
			continue
		}
		if w.HasItem(ch.ID, ItemGhostWarrior) <= 0 {
			continue
		}
		w.SubItem(ch.ID, ItemGhostWarrior, 1)
		e.Emit(ch.ID, model.EventSkill, "ghost_warrior_decay",
			fmt.Sprintf("1 %s evaporated.", e.ItemName(ItemGhostWarrior)),
			map[string]any{"item": ItemGhostWarrior.Code(), "qty": 1})
	}
}

// ---------------------------------------------------------------------------
// Summon demon lord [3231] (olympia/necro.c:v_undead_lord, d_undead_lord)
// ---------------------------------------------------------------------------

func startUndeadLord(ctx *sim.Context) (int, bool) {
	w := ctx.World
	who := ctx.Who
	where := w.Subloc(who)

	aura := 3
	if len(ctx.Args) >= 1 && ctx.Args[0] != "" {
		if v, err := strconv.Atoi(ctx.Args[0]); err == nil {
			aura = v
		}
	}
	aura = max(3, min(8, aura))

	if !sim.MayCookieNPC(ctx.Engine, ctx.Who, where, ItemUndeadCookie) {
		return 0, false
	}
	if !checkAura(ctx.Engine, who, aura) {
		return 0, false
	}

	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data["aura"] = aura
	return ctx.Cmd.Wait, true
}

func finishUndeadLord(ctx *sim.Context) (bool, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	where := w.Subloc(who)
	aura := max(3, min(8, ctx.Cmd.Data["aura"]))

	if !sim.MayCookieNPC(ctx.Engine, ctx.Who, where, ItemUndeadCookie) {
		return true, false
	}
	if !chargeAura(e, who, aura) {
		return true, false
	}

	undead := sim.DoCookieNPC(ctx.Engine, ctx.Who, where, ItemUndeadCookie, who)
	if undead == id.Zero {
		e.Emit(who, model.EventSkill, "undead_lord_failed", "Unable to summon a demon lord.", nil)
		return true, false
	}

	var rating int
	switch aura {
	case 3:
		rating = 100
	case 4:
		rating = 150
	case 5:
		rating = 190
	case 6:
		rating = 220
	case 7:
		rating = 240
	default:
		rating = 250
	}

	if ue, ok := w.Get(undead); ok && ue.Char != nil {
		ue.Char.Attack = rating
		ue.Char.Defense = rating
		ue.Char.LoyaltyKind = model.LoySummon
		ue.Char.LoyaltyRate = 5
	}

	e.Emit(who, model.EventSkill, "undead_lord_summoned",
		fmt.Sprintf("Summoned %s.", entityName(w, undead)),
		map[string]any{"unit": undead.Code(), "aura": aura, "rating": rating})
	e.EmitLocation(where, who, model.EventSkill, "undead_lord_summoned_loc",
		fmt.Sprintf("%s has summoned %s.", entityName(w, who), entityName(w, undead)),
		map[string]any{"caster": who.Code(), "unit": undead.Code()})
	return true, true
}

// ---------------------------------------------------------------------------
// Renew demon bond [3232] (olympia/necro.c:v_keep_undead, d_keep_undead)
// ---------------------------------------------------------------------------

func checkDemonLordHere(ctx *sim.Context, target id.EntityID, checkBond bool) bool {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar || te.Subkind != model.SubDemonLord {
		e.Emit(who, model.EventSkill, "not_demon_lord",
			fmt.Sprintf("%s is not a demon lord.", target), nil)
		return false
	}
	if w.Subloc(target) != w.Subloc(who) {
		e.Emit(who, model.EventSkill, "demon_lord_not_here",
			fmt.Sprintf("%s is not here.", target), nil)
		return false
	}
	if checkBond && (te.Char == nil || te.Char.LoyaltyKind != model.LoySummon) {
		e.Emit(who, model.EventSkill, "demon_lord_unbonded",
			fmt.Sprintf("%s is no longer bonded.", target), nil)
		return false
	}
	return true
}

func startRenewUndead(ctx *sim.Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "renew_undead_usage",
			"Must specify a demon lord to renew.", nil)
		return 0, false
	}
	target, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "not_demon_lord",
			fmt.Sprintf("%s is not a demon lord.", ctx.Args[0]), nil)
		return 0, false
	}
	if !checkDemonLordHere(ctx, target, true) {
		return 0, false
	}
	if !checkAura(ctx.Engine, ctx.Who, 3) {
		return 0, false
	}
	ctx.Cmd.Target = target
	return ctx.Cmd.Wait, true
}

func finishRenewUndead(ctx *sim.Context) (bool, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	target := ctx.Cmd.Target

	if !checkDemonLordHere(ctx, target, true) {
		return true, false
	}
	if !chargeAura(e, who, 3) {
		return true, false
	}

	te, _ := w.Get(target)
	// INTENT: doc/r.texi "Renew demon bond [3232]" says renewal extends a
	// demon lord's bond by 4 months up to a maximum of 8 months;
	// olympia/necro.c:63 mistakenly uses max(loyal_rate + 4, 8) instead of
	// min(loyal_rate + 4, 8), which jumped every bond to at least 8 and never
	// capped it. Use min(rate + 4, 8).
	newRate := min(te.Char.LoyaltyRate+4, 8)
	te.Char.LoyaltyKind = model.LoySummon
	te.Char.LoyaltyRate = newRate

	e.Emit(who, model.EventSkill, "renew_undead_done",
		fmt.Sprintf("%s will remain for %d months.", target, newRate),
		map[string]any{"target": target.Code(), "months": newRate})
	return true, true
}

// ---------------------------------------------------------------------------
// Banish demon lord [3233] (olympia/necro.c:v_banish_undead, d_banish_undead)
// ---------------------------------------------------------------------------

func startBanishUndead(ctx *sim.Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "banish_undead_usage",
			"Must specify a demon lord to banish.", nil)
		return 0, false
	}
	target, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "not_demon_lord",
			fmt.Sprintf("%s is not a demon lord.", ctx.Args[0]), nil)
		return 0, false
	}
	if !checkDemonLordHere(ctx, target, false) {
		return 0, false
	}
	if !checkAura(ctx.Engine, ctx.Who, 6) {
		return 0, false
	}
	if !castCheckCharHere(ctx.Engine, ctx.Who, target) {
		return 0, false
	}
	ctx.Cmd.Target = target
	return ctx.Cmd.Wait, true
}

func finishBanishUndead(ctx *sim.Context) (bool, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	where := w.Subloc(who)
	target := ctx.Cmd.Target

	if !checkDemonLordHere(ctx, target, false) {
		return true, false
	}
	if !chargeAura(e, who, 6) {
		return true, false
	}

	head := w.StackLeader(target)
	msg := fmt.Sprintf("%s banishes %s!", entityName(w, who), entityName(w, target))
	data := map[string]any{"caster": who.Code(), "target": target.Code()}
	e.Emit(who, model.EventSkill, "banish_undead_done", msg, data)
	if head != id.Zero && head != who {
		e.Emit(head, model.EventSkill, "banish_undead_done", msg, data)
	}
	e.EmitLocation(where, who, model.EventSkill, "banish_undead_loc", msg, data)

	_ = w.ExtractStackedUnit(target)
	e.KillChar(target, id.Zero)
	return true, true
}

// ---------------------------------------------------------------------------
// Eating of the dead [3234] (olympia/necro.c:v_eat_dead, d_eat_dead)
// ---------------------------------------------------------------------------

func validateEatDeadTarget(ctx *sim.Context, body id.EntityID) bool {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	be, ok := w.Get(body)
	if !ok {
		e.Emit(who, model.EventSkill, "eat_dead_missing",
			fmt.Sprintf("Don't have %s.", body), nil)
		return false
	}
	switch be.Kind {
	case model.KindItem:
		if be.Subkind != model.SubDeadBody {
			e.Emit(who, model.EventSkill, "eat_dead_not_body",
				fmt.Sprintf("%s is not a dead body.", body), nil)
			return false
		}
		if w.HasItem(who, body) < 1 {
			e.Emit(who, model.EventSkill, "eat_dead_not_possessed",
				"You do not possess that body.", nil)
			return false
		}
		return true
	case model.KindChar:
		if be.Subkind != model.SubLostSoul {
			e.Emit(who, model.EventSkill, "eat_dead_not_soul",
				fmt.Sprintf("%s is not a lost soul.", body), nil)
			return false
		}
		if !w.IsPrisoner(body) || be.Where != who {
			e.Emit(who, model.EventSkill, "eat_dead_not_prisoner",
				"You have not captured that lost soul.", nil)
			return false
		}
		return true
	default:
		// INTENT: olympia/necro.c:v_eat_dead/d_eat_dead checks KindItem and
		// KindChar with no else branch, letting a location or player ID pass
		// validation. Reject any other entity kind.
		e.Emit(who, model.EventSkill, "eat_dead_invalid",
			fmt.Sprintf("%s is not a dead body or lost soul.", body), nil)
		return false
	}
}

func startEatDead(ctx *sim.Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "eat_dead_usage",
			"Must specify a dead body or captured lost soul.", nil)
		return 0, false
	}
	body, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "eat_dead_missing",
			fmt.Sprintf("Don't have %s.", ctx.Args[0]), nil)
		return 0, false
	}
	if !validateEatDeadTarget(ctx, body) {
		return 0, false
	}
	ctx.Cmd.Target = body
	return ctx.Cmd.Wait, true
}

func absorbBodySkills(e *sim.Engine, who, body id.EntityID, chance int) []id.EntityID {
	w := e.World
	be, ok := w.Get(body)
	if !ok || be.Char == nil {
		return nil
	}
	var learned []id.EntityID

	// Pass 1: category skills (olympia/necro.c:get_some_skills).
	for _, s := range slices.Clone(be.Char.Skills) {
		if s.Know != model.SkillKnown {
			continue
		}
		parent := skillSchool(e, s.Skill)
		if parent != s.Skill {
			continue
		}
		if w.HasSkill(who, s.Skill) == model.SkillKnown {
			continue
		}
		if s.Skill == SkillAdvSorcery {
			continue
		}
		if isReligionSkill(e, s.Skill) {
			continue
		}
		if roll, err := w.System.RNG.Range(1, 100); err != nil || roll > chance {
			continue
		}
		if learnSkill(e, who, s.Skill) {
			learned = append(learned, s.Skill)
		}
	}

	// Pass 2: subskills (only when who knows the parent school).
	for _, s := range slices.Clone(be.Char.Skills) {
		if s.Know != model.SkillKnown {
			continue
		}
		parent := skillSchool(e, s.Skill)
		if parent == s.Skill {
			continue
		}
		if isReligionSkill(e, s.Skill) {
			continue
		}
		if w.HasSkill(who, s.Skill) == model.SkillKnown || w.HasSkill(who, parent) != model.SkillKnown {
			continue
		}
		if roll, err := w.System.RNG.Range(1, 100); err != nil || roll > chance {
			continue
		}
		if learnSkill(e, who, s.Skill) {
			learned = append(learned, s.Skill)
		}
	}
	return learned
}

func finishEatDead(ctx *sim.Context) (bool, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	body := ctx.Cmd.Target

	if !validateEatDeadTarget(ctx, body) {
		return true, false
	}
	if !chargeAura(e, who, 5) {
		return true, false
	}

	be, _ := w.Get(body)
	e.Emit(who, model.EventSkill, "eat_dead_consumed",
		fmt.Sprintf("Consumed %s.", entityName(w, body)),
		map[string]any{"body": body.Code()})

	absorbBodySkills(e, who, body, 100)

	// Inhibit NP return to the dead noble's old faction (olympia/necro.c:330).
	if be.Misc != nil && be.Misc.OldLord != id.Zero {
		oldPl := be.Misc.OldLord
		if _, ok := w.Get(oldPl); ok {
			saveName := be.Misc.SaveName
			if saveName == "" {
				saveName = be.Name
			}
			e.Emit(oldPl, model.EventGeneral, "spirit_defiled",
				fmt.Sprintf("The spirit of %s [%s] has been defiled by Necromancy.", saveName, body.Code()),
				map[string]any{"body": body.Code()})
		}
		be.Misc.OldLord = id.Zero
	}

	// Optional mage/priest antipathy bonus: +15 aura for consuming a priest
	// (olympia/necro.c:347).
	if w.System.MPAntipathy && priestOf(e, body) != id.Zero {
		if ch, ok := w.Get(who); ok && ch.Char != nil && ch.Char.Magic != nil {
			e.Emit(who, model.EventSkill, "eat_dead_priest_aura",
				"Your mana grows stronger on the soul of a priest!",
				map[string]any{"aura": 15})
			w.AddAura(who, 15)
		}
	}

	if be.Kind == model.KindItem && be.Item != nil && be.Item.WhoHas == id.Zero {
		be.Item.WhoHas = who
	}
	e.KillChar(body, id.Zero)

	// 25% chance to fall ill unless already sick or protected by ArtSickness
	// (olympia/necro.c:357).
	if ch, ok := w.Get(who); ok && ch.Char != nil && !ch.Char.Sick &&
		hasArtifact(e, who, model.ArtSickness, 0, 0) == id.Zero {
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= 25 {
			ch.Char.Sick = true
			e.Emit(who, model.EventSkill, "eat_dead_sick",
				fmt.Sprintf("%s has fallen ill.", entityName(w, who)),
				map[string]any{"unit": who.Code()})
		}
	}
	return true, true
}

// ---------------------------------------------------------------------------
// EXHUME [body] (olympia/necro.c:368-483, #if 0 in C -> World.System.AllowExhume)
// ---------------------------------------------------------------------------

func randomBodyHere(w *world.World, where id.EntityID) id.EntityID {
	loc, ok := w.Get(where)
	if !ok {
		return id.Zero
	}
	var cands []id.EntityID
	for _, entry := range loc.Items {
		if entry.Qty <= 0 {
			continue
		}
		be, ok := w.Get(entry.Item)
		if !ok || be.Subkind != model.SubDeadBody {
			continue
		}
		if be.Char != nil && be.Char.DeathTime != nil && w.System.Clock.Turn <= be.Char.DeathTime.Turn {
			continue
		}
		cands = append(cands, entry.Item)
	}
	if len(cands) == 0 {
		return id.Zero
	}
	slices.Sort(cands)
	idx, err := w.System.RNG.Range(0, len(cands)-1)
	if err != nil {
		idx = 0
	}
	return cands[idx]
}

func checkExhumeTarget(ctx *sim.Context, where, targ id.EntityID) (id.EntityID, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	if !w.System.AllowExhume {
		e.Emit(who, model.EventOrder, "exhume_disabled",
			"Exhuming bodies is not enabled in this game.", nil)
		return id.Zero, false
	}
	loc, ok := w.Get(where)
	if !ok || loc.Subkind != model.SubGraveyard {
		e.Emit(who, model.EventOrder, "exhume_not_graveyard",
			"Bodies may only be exhumed in graveyards.", nil)
		return id.Zero, false
	}
	if targ != id.Zero {
		be, ok := w.Get(targ)
		if !ok || be.Subkind != model.SubDeadBody || w.HasItem(where, targ) < 1 {
			e.Emit(who, model.EventOrder, "exhume_missing",
				fmt.Sprintf("No body %s is buried here.", targ), nil)
			return id.Zero, false
		}
	} else {
		targ = randomBodyHere(w, where)
		if targ == id.Zero {
			e.Emit(who, model.EventOrder, "exhume_none",
				"There are no fresh graves here to dig up.", nil)
			return id.Zero, false
		}
	}
	if be, ok := w.Get(targ); ok && be.Char != nil && be.Char.DeathTime != nil &&
		be.Char.DeathTime.Turn == w.System.Clock.Turn {
		e.Emit(who, model.EventOrder, "exhume_too_soon",
			fmt.Sprintf("%s may not be exhumed until next month.", entityName(w, targ)), nil)
		return id.Zero, false
	}
	return targ, true
}

func cmdExhumeStart(ctx *sim.Context) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	var targ id.EntityID
	if len(ctx.Args) >= 1 && ctx.Args[0] != "" {
		parsed, err := id.ParseBracketed(ctx.Args[0])
		if err != nil {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "exhume_missing",
				fmt.Sprintf("No body %s is buried here.", ctx.Args[0]), nil)
			return 0, false
		}
		targ = parsed
	}
	if _, ok := checkExhumeTarget(ctx, where, targ); !ok {
		return 0, false
	}
	ctx.Cmd.Target = targ
	return 7, true
}

func cmdExhumeFinish(ctx *sim.Context) (bool, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	where := w.Subloc(who)

	targ, ok := checkExhumeTarget(ctx, where, ctx.Cmd.Target)
	if !ok {
		return true, false
	}

	w.SubItem(where, targ, 1)
	_ = w.AddItem(who, targ, 1)
	if be, ok := w.Get(targ); ok && be.Item != nil {
		be.Item.WhoHas = who
	}

	e.Emit(who, model.EventOrder, "exhume_done",
		fmt.Sprintf("Exhumed %s.", entityName(w, targ)),
		map[string]any{"body": targ.Code()})
	e.EmitLocation(where, who, model.EventOrder, "exhume_loc",
		fmt.Sprintf("%s exhumed %s.", entityName(w, who), entityName(w, targ)),
		map[string]any{"unit": who.Code(), "body": targ.Code()})
	return true, true
}

// ---------------------------------------------------------------------------
// Aura blast [3203] & Absorb aura blast [3235] (olympia/necro.c:510-635)
// ---------------------------------------------------------------------------

func startAuraBlast(ctx *sim.Context) (int, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	where := w.Subloc(who)

	if len(ctx.Args) < 1 {
		e.Emit(who, model.EventSkill, "aura_blast_usage", "Must specify a target for Aura blast.", nil)
		return 0, false
	}
	target, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		e.Emit(who, model.EventSkill, "cast_not_in_range",
			fmt.Sprintf("%s is not a character in range of this cast.", ctx.Args[0]), nil)
		return 0, false
	}
	if inSafeNow(w, where) {
		e.Emit(who, model.EventSkill, "aura_blast_safe", "Not allowed in a safe haven.", nil)
		return 0, false
	}

	aura := 0
	if len(ctx.Args) >= 2 && ctx.Args[1] != "" {
		if v, err := strconv.Atoi(ctx.Args[1]); err == nil {
			aura = v
		}
	}
	haveLeft := 0
	if len(ctx.Args) >= 3 && ctx.Args[2] != "" {
		if v, err := strconv.Atoi(ctx.Args[2]); err == nil && v > 0 {
			haveLeft = v
		}
	}

	ctx.Cmd.Target = target
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data["aura"] = aura
	ctx.Cmd.Data["have_left"] = haveLeft
	return ctx.Cmd.Wait, true
}

func hasProtFromAuraBlastPrayer(e *sim.Engine, target id.EntityID) bool {
	te, ok := e.World.Get(target)
	if !ok || te.Char == nil {
		return false
	}
	for _, s := range te.Char.Skills {
		if s.Know != model.SkillKnown {
			continue
		}
		if se := entity(e, s.Skill); se != nil &&
			strings.HasPrefix(strings.ToLower(se.Name), "protection from aura blast") {
			return true
		}
	}
	return false
}

func finishAuraBlast(ctx *sim.Context) (bool, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	where := w.Subloc(who)
	target := ctx.Cmd.Target
	aura := ctx.Cmd.Data["aura"]
	haveLeft := ctx.Cmd.Data["have_left"]

	if !castCheckCharHere(e, who, target) {
		return true, false
	}
	if inSafeNow(w, where) || inSafeNow(w, target) {
		e.Emit(who, model.EventSkill, "aura_blast_safe", "Not allowed in a safe haven.", nil)
		return true, false
	}

	if aura < 1 {
		aura = w.CurAura(who)
	}
	if haveLeft > 0 {
		m := max(w.CurAura(who)-haveLeft, 0)
		if aura > m {
			aura = m
		}
	}
	if aura <= 0 {
		e.Emit(who, model.EventSkill, "aura_blast_no_aura", "No aura available for blast.", nil)
		return true, false
	}
	if !chargeAura(e, who, aura) {
		return true, false
	}

	blastMsg := fmt.Sprintf("%s blasts %s with a burst of aura!", entityName(w, who), entityName(w, target))
	blastData := map[string]any{"caster": who.Code(), "target": target.Code(), "aura": aura}
	e.EmitTarget(who, target, model.EventSkill, "aura_blast", blastMsg, blastData)
	e.EmitLocation(where, who, model.EventSkill, "aura_blast_loc", blastMsg, blastData)

	if SkillLevel(e, target, SkillAbsorbBlast) > 0 || SkillLevel(e, target, SkillProtBlastB) > 0 {
		te, _ := w.Get(target)
		reflect := te != nil && te.Char != nil && te.Char.Magic != nil && te.Char.Magic.AuraReflect
		if reflect {
			refMsg := fmt.Sprintf("%s reflected the blast back to %s!", justName(w, target), justName(w, who))
			e.EmitTarget(who, target, model.EventSkill, "aura_blast_reflected", refMsg,
				map[string]any{"caster": who.Code(), "target": target.Code(), "damage": aura * 2})
			e.EmitLocation(where, who, model.EventSkill, "aura_blast_reflected_loc", refMsg, nil)
			e.AddCharDamage(who, aura*2, id.Zero)
		} else {
			absMsg := fmt.Sprintf("%s absorbed the blast!", justName(w, target))
			e.EmitTarget(who, target, model.EventSkill, "aura_blast_absorbed", absMsg,
				map[string]any{"target": target.Code(), "gained": aura / 2})
			e.EmitLocation(where, who, model.EventSkill, "aura_blast_absorbed_loc", absMsg, nil)
			w.AddAura(target, aura/2)
			e.Emit(target, model.EventSkill, "aura_current",
				fmt.Sprintf("Current aura is now %d.", w.CurAura(target)),
				map[string]any{"cur_aura": w.CurAura(target)})
		}
		return true, true
	}

	if hasProtFromAuraBlastPrayer(e, target) {
		protMsg := fmt.Sprintf("The blast dissipates harmlessly against %s's holy aura!", justName(w, target))
		e.EmitTarget(who, target, model.EventSkill, "aura_blast_holy_prot", protMsg, nil)
		e.EmitLocation(where, who, model.EventSkill, "aura_blast_holy_prot_loc", protMsg, nil)
		return true, true
	}

	if hasArtifact(e, target, model.ArtProtSkill, int(SkillAuraBlast), 0) != id.Zero {
		e.Emit(target, model.EventSkill, "aura_blast_art_prot",
			fmt.Sprintf("%s briefly gives off a blinding light.", justName(w, target)), nil)
		return true, true
	}

	e.AddCharDamage(target, aura*2, id.Zero)
	return true, true
}

func startAbsorbBlast(ctx *sim.Context) (int, bool) {
	flag := false
	if len(ctx.Args) >= 1 && ctx.Args[0] != "" {
		if v, err := strconv.Atoi(ctx.Args[0]); err == nil && v != 0 {
			flag = true
		}
	}
	p := ctx.World.EnsureMagic(ctx.Who)
	if p != nil {
		p.AuraReflect = flag
	}
	if flag {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "aura_reflect_set",
			"Will reflect aura blasts back at the attacker.", map[string]any{"reflect": true})
	} else {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "aura_reflect_set",
			"Will absorb aura blasts.", map[string]any{"reflect": false})
	}
	return 0, true
}

// ---------------------------------------------------------------------------
// Create Flesh Golem [3237] (olympia/necro.c:v_create_flesh_golem, d_create_flesh_golem)
// ---------------------------------------------------------------------------

func validateFleshGolemBody(ctx *sim.Context, body id.EntityID) bool {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	be, ok := w.Get(body)
	if !ok || be.Kind != model.KindItem || be.Subkind != model.SubDeadBody {
		e.Emit(who, model.EventSkill, "flesh_golem_not_body",
			fmt.Sprintf("%s is not the dead body of a noble.", body), nil)
		return false
	}
	if w.HasItem(who, body) < 1 {
		e.Emit(who, model.EventSkill, "flesh_golem_missing",
			fmt.Sprintf("Don't have %s.", body), nil)
		return false
	}
	return true
}

func startCreateFleshGolem(ctx *sim.Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "flesh_golem_usage",
			"Must specify a dead body.", nil)
		return 0, false
	}
	body, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "flesh_golem_not_body",
			fmt.Sprintf("%s is not the dead body of a noble.", ctx.Args[0]), nil)
		return 0, false
	}
	if !validateFleshGolemBody(ctx, body) {
		return 0, false
	}
	ctx.Cmd.Target = body
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "flesh_golem_start",
		"Begin construction of a flesh golem.", map[string]any{"body": body.Code()})
	return ctx.Cmd.Wait, true
}

func finishCreateFleshGolem(ctx *sim.Context) (bool, bool) {
	e := ctx.Engine
	w := ctx.World
	who := ctx.Who
	body := ctx.Cmd.Target

	cost := 15
	if def := skillDef(e, ctx.Cmd.UseSkill); def != nil && def.Piety > 0 {
		cost = def.Piety
	}
	if !chargeAura(e, who, cost) {
		return true, false
	}
	if !validateFleshGolemBody(ctx, body) {
		return true, false
	}

	bonus, err := w.System.RNG.Range(1, 120)
	if err != nil {
		bonus = 60
	}
	if err := w.AddEffect(who, model.Effect{
		Type: model.EffectKillFleshGolem,
		Days: 360 + bonus,
		Data: 1,
	}); err != nil {
		e.Emit(who, model.EventSkill, "flesh_golem_failed",
			"For some reason, the spell fails to take effect.", nil)
		return true, false
	}

	_ = w.AddItem(who, ItemFleshGolem, 1)
	e.Emit(who, model.EventSkill, "flesh_golem_done",
		"You have created a flesh golem.",
		map[string]any{"item": ItemFleshGolem.Code(), "body": body.Code()})

	// Destroy the dead body while leaving OldLord intact so the deceased noble's
	// faction regains its NP (dead_body_np = TRUE in olympia/necro.c:696).
	if be, ok := w.Get(body); ok && be.Item != nil && be.Item.WhoHas == id.Zero {
		be.Item.WhoHas = who
	}
	e.KillChar(body, id.Zero)
	return true, true
}
