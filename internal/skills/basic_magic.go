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

// Keys stored in model.Command.Data while basic/advanced magic spells run.
const (
	dataMagicTarget   = "magic_target"
	dataMagicCategory = "magic_category"
	dataMagicAura     = "magic_aura"
	dataMagicWhere    = "magic_where"
	dataWriteSpell    = "write_spell"
	dataWriteBook     = "write_book"
	dataMenialGold    = "menial_gold"
	dataTapAmount     = "tap_amount"
	dataTeleItem      = "tele_item"
	dataTeleQty       = "tele_qty"
	dataTeleHaveLeft  = "tele_have_left"
)

// dailyMagicHook runs day-specific magic updates (olympia/day.c:3465).
func dailyMagicHook(e *sim.Engine) {
	if e.World.System.Clock.Day == 15 {
		incrementStoneRingAura(e)
	}
}

// incrementStoneRingAura gives magicians inside a stone circle +1 aura on day
// 15, up to their effective maximum (olympia/day.c:increment_stone_ring_aura).
func incrementStoneRingAura(e *sim.Engine) {
	w := e.World
	for _, ch := range w.ByKind(model.KindChar) {
		if !w.IsMagician(ch.ID) {
			continue
		}
		loc, ok := w.Get(w.Subloc(ch.ID))
		if !ok || loc.Subkind != model.SubStoneCir {
			continue
		}
		ma := w.MaxEffAura(ch.ID)
		if w.CurAura(ch.ID) < ma {
			w.AddAura(ch.ID, 1)
			e.Emit(ch.ID, model.EventSkill, "aura_stone_ring",
				fmt.Sprintf("Current aura is now %d.", w.CurAura(ch.ID)),
				map[string]any{"cur_aura": w.CurAura(ch.ID)})
		}
	}
}

// monthlyMagicHook runs end-of-month aura regeneration and magic timer decays
// (olympia/day.c:3301-3306).
func monthlyMagicHook(e *sim.Engine) {
	incrementCurrentAura(e)
	decrementAbilityShroud(e.World)
	decrementRegionShroud(e)
	decrementMeditationHinder(e.World)
	hideMageDecay(e.World)
	ghostWarriorDecay(e)
}

// incrementCurrentAura regenerates each magician's current aura at the end of
// the month up to MaxEffAura: +2 base, +2 with auraculum, +1 per carried
// aura-bonus item, and +2^N for N pieces of the Sun Staff
// (olympia/day.c:increment_current_aura).
func incrementCurrentAura(e *sim.Engine) {
	w := e.World
	for _, ch := range w.ByKind(model.KindChar) {
		if !w.IsMagician(ch.ID) {
			continue
		}
		ma := w.MaxEffAura(ch.ID)
		p := w.EnsureMagic(ch.ID)
		total := 0
		bump := func(n int) {
			for range n {
				if p.CurAura >= ma {
					return
				}
				w.AddAura(ch.ID, 1)
				total++
			}
		}
		bump(2)
		if w.HasAuraculum(ch.ID) != id.Zero {
			bump(2)
		}
		staffCount := 0
		for _, entry := range ch.Items {
			if entry.Qty <= 0 {
				continue
			}
			if w.ItemAuraBonus(entry.Item) != 0 {
				bump(1)
			}
			if ie := entity(e, entry.Item); ie != nil && ie.Subkind == model.SubSpecialStaff {
				staffCount++
			}
		}
		if staffCount > 0 {
			bump(1 << min(staffCount, 10))
		}
		if total > 0 {
			e.Emit(ch.ID, model.EventSkill, "aura_regen",
				fmt.Sprintf("You regenerate %d point(s) of mana.", total),
				map[string]any{"gained": total, "cur_aura": p.CurAura})
		}
	}
}

func decrementAbilityShroud(w *world.World) {
	for _, ch := range w.ByKind(model.KindChar) {
		if ch.Char != nil && ch.Char.Magic != nil && ch.Char.Magic.AbilityShroud > 0 {
			ch.Char.Magic.AbilityShroud--
		}
	}
}

func decrementMeditationHinder(w *world.World) {
	for _, ch := range w.ByKind(model.KindChar) {
		if ch.Char != nil && ch.Char.Magic != nil && ch.Char.Magic.HinderMeditation > 0 {
			ch.Char.Magic.HinderMeditation--
		}
	}
}

func hideMageDecay(w *world.World) {
	for _, ch := range w.ByKind(model.KindChar) {
		if ch.Char != nil && ch.Char.Magic != nil && ch.Char.Magic.HideMage > 0 {
			ch.Char.Magic.HideMage--
		}
	}
}

// magicallySpeedCasting applies stored QuickCast speedup to the next magic
// spell, down to a minimum of 1 day (olympia/use.c:magically_speed_casting).
func magicallySpeedCasting(ctx *sim.Context, sk id.EntityID, wait int) int {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !isMagicSkill(e, sk) || sk == SkillSaveQuick || sk == SkillTrance || wait <= 0 {
		return wait
	}
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil || ch.Char.Magic == nil || ch.Char.Magic.QuickCast <= 0 {
		return wait
	}
	p := ch.Char.Magic
	var speeded int
	if p.QuickCast < wait {
		speeded = p.QuickCast
		wait -= p.QuickCast
	} else {
		speeded = wait - 1
		wait = 1
	}
	p.QuickCast = 0
	e.Emit(who, model.EventSkill, "use_quick_cast_speedup",
		fmt.Sprintf("(speeded cast by %d day(s))", speeded),
		map[string]any{"days": speeded})
	return wait
}

// checkAura emits the standard insufficient-aura message and returns false
// when who has less than amount current aura (olympia/u.c:check_aura).
func checkAura(e *sim.Engine, who id.EntityID, amount int) bool {
	if e.World.CurAura(who) < amount {
		e.Emit(who, model.EventSkill, "aura_insufficient",
			fmt.Sprintf("%d aura required, current level is %d.", amount, e.World.CurAura(who)),
			map[string]any{"required": amount, "current": e.World.CurAura(who)})
		return false
	}
	return true
}

// chargeAura deducts amount aura or emits an error and returns false
// (olympia/u.c:charge_aura).
func chargeAura(e *sim.Engine, who id.EntityID, amount int) bool {
	if !e.World.DeductAura(who, amount) {
		e.Emit(who, model.EventSkill, "aura_insufficient",
			fmt.Sprintf("%d aura required, current level is %d.", amount, e.World.CurAura(who)),
			map[string]any{"required": amount, "current": e.World.CurAura(who)})
		return false
	}
	return true
}

// castCheckCharHere validates that target is in range of who's cast, emitting
// the appropriate refusal message on failure (olympia/scry.c:cast_check_char_here).
func castCheckCharHere(e *sim.Engine, who, target id.EntityID) bool {
	ok, blocked := e.World.CastCheckCharHere(who, target)
	if blocked {
		e.Emit(who, model.EventSkill, "cast_blocked", "Something seems to block your magic.", nil)
		return false
	}
	if !ok {
		e.Emit(who, model.EventSkill, "cast_not_in_range",
			fmt.Sprintf("%s is not a character in range of this cast.", target), nil)
		return false
	}
	return true
}

func hinderMedChance(w *world.World, who id.EntityID) int {
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil || ch.Char.Magic == nil || ch.Char.Magic.HinderMeditation < 1 {
		return 0
	}
	switch ch.Char.Magic.HinderMeditation {
	case 1:
		return 50
	case 2:
		return 75
	default:
		return 90
	}
}

// --- Meditate [2801] (olympia/basic.c:v_meditate, d_meditate) ---

func startMeditate(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !w.CharAlone(who) {
		e.Emit(who, model.EventSkill, "meditate_not_alone", "You cannot meditate unless completely alone.", nil)
		return 0, false
	}
	if w.CurAura(who) >= w.MaxEffAura(who) {
		e.Emit(who, model.EventSkill, "meditate_full",
			fmt.Sprintf("Current aura is already %d. It may not be increased further via meditation.", w.CurAura(who)), nil)
		return 0, false
	}
	e.Emit(who, model.EventSkill, "meditate_start", fmt.Sprintf("Meditate for %d day(s).", ctx.Cmd.Wait), nil)
	return ctx.Cmd.Wait, true
}

func finishMeditate(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !w.CharAlone(who) {
		e.Emit(who, model.EventSkill, "meditate_not_alone", "You cannot meditate unless completely alone.", nil)
		return true, false
	}
	if w.CurAura(who) >= w.MaxEffAura(who) {
		e.Emit(who, model.EventSkill, "meditate_full",
			fmt.Sprintf("Current aura is already %d. It may not be increased further via meditation.", w.CurAura(who)), nil)
		return true, false
	}
	if ctx.Cmd.DaysExecuting < ctx.Cmd.Wait {
		return false, true
	}
	chance := hinderMedChance(w, who)
	p := w.EnsureMagic(who)
	p.HinderMeditation = 0
	if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= chance {
		e.Emit(who, model.EventSkill, "meditate_hindered",
			"Disturbing images and unquiet thoughts ruin the meditative trance. Meditation fails.", nil)
		return true, false
	}
	gained := 2
	if loc, ok := w.Get(w.Subloc(who)); ok && loc.Subkind == model.SubTower && w.AloneHere(who) {
		gained += 2
	}
	if w.HasAuraculum(who) != id.Zero {
		gained += 2
	}
	w.AddAura(who, gained)
	e.Emit(who, model.EventSkill, "meditate_done",
		fmt.Sprintf("Current aura is now %d.", p.CurAura),
		map[string]any{"cur_aura": p.CurAura, "gained": gained})
	return true, true
}

// --- Advanced meditation [2837] (olympia/basic.c:v_adv_med, d_adv_med) ---

func startAdvMed(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	loc, ok := w.Get(w.Subloc(who))
	if !ok || loc.Subkind != model.SubTower || !w.AloneHere(who) {
		e.Emit(who, model.EventSkill, "adv_med_not_tower",
			"You must be alone in a tower to use Advanced Meditation.", nil)
		return 0, false
	}
	e.Emit(who, model.EventSkill, "adv_med_start", fmt.Sprintf("Advanced meditation for %d day(s).", ctx.Cmd.Wait), nil)
	return ctx.Cmd.Wait, true
}

func finishAdvMed(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	loc, ok := w.Get(w.Subloc(who))
	if !ok || loc.Subkind != model.SubTower || !w.AloneHere(who) {
		e.Emit(who, model.EventSkill, "adv_med_not_tower",
			"You must be alone in a tower to use Advanced Meditation.", nil)
		return true, false
	}
	if ctx.Cmd.DaysExecuting < ctx.Cmd.Wait {
		return false, true
	}
	chance := hinderMedChance(w, who)
	p := w.EnsureMagic(who)
	p.HinderMeditation = 0
	if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= chance {
		e.Emit(who, model.EventSkill, "adv_med_hindered",
			"Disturbing images and unquiet thoughts hamper the meditative trance!", nil)
		return true, false
	}
	p.MaxAura++
	e.Emit(who, model.EventSkill, "adv_med_done",
		fmt.Sprintf("Maximum aura is now %d.", p.MaxAura),
		map[string]any{"max_aura": p.MaxAura})
	return true, true
}

// --- Hinder meditation [2838] (olympia/basic.c:v_hinder_med, d_hinder_med) ---

func startHinderMed(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || target == id.Zero {
		e.Emit(who, model.EventSkill, "hinder_med_error", "Must specify a target character.", nil)
		return 0, false
	}
	aura := min(max(parseIntArg(ctx.Args, 1, 1), 1), 3)
	if !castCheckCharHere(e, who, target) {
		return 0, false
	}
	if !checkAura(e, who, aura) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicTarget] = int(target)
	ctx.Cmd.Data[dataMagicAura] = aura
	e.Emit(who, model.EventSkill, "hinder_med_start",
		fmt.Sprintf("Attempt to hinder attempts at meditation by %s.", target), nil)
	return ctx.Cmd.Wait, true
}

func finishHinderMed(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := id.EntityID(ctx.Cmd.Data[dataMagicTarget])
	aura := ctx.Cmd.Data[dataMagicAura]
	if !chargeAura(e, who, aura) {
		return true, false
	}
	p := w.EnsureMagic(target)
	if p == nil {
		return true, false
	}
	p.HinderMeditation = min(p.HinderMeditation+aura, 3)
	e.Emit(who, model.EventSkill, "hinder_med_done",
		fmt.Sprintf("Successfully cast Hinder meditation on %s.", target),
		map[string]any{"target": target.Code(), "level": p.HinderMeditation})
	hinderMedOmen(e, target, who)
	return true, true
}

func hinderMedOmen(e *sim.Engine, target, caster id.EntityID) {
	roll, err := e.World.System.RNG.Range(1, 100)
	if err != nil || roll < 50 {
		return
	}
	which, _ := e.World.System.RNG.Range(1, 3)
	var msg string
	switch which {
	case 1:
		msg = fmt.Sprintf("A disturbing image of %s appeared last night in a dream.", caster)
	case 2:
		msg = "As a cloud drifts across the moon, it seems for an instant that it takes the shape of a ghoulish face, looking straight at you."
	default:
		msg = "You are shocked out of your slumber in the middle of the night by cold fingers touching your neck, but when you glance about, there is no one to be seen."
	}
	e.Emit(target, model.EventSkill, "hinder_med_omen", msg, nil)
}

// --- Reveal abilities of another mage [2831] (olympia/basic.c:v_reveal_mage, d_reveal_mage) ---

func startRevealMage(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || target == id.Zero {
		e.Emit(who, model.EventSkill, "reveal_mage_error", "Must specify a target character.", nil)
		return 0, false
	}
	category, _ := parseEntityArg(ctx.Args, 1)
	aura := max(parseIntArg(ctx.Args, 2, 1), 1)
	if !castCheckCharHere(e, who, target) {
		return 0, false
	}
	if !checkAura(e, who, aura) {
		return 0, false
	}
	if category == id.Zero || !isMagicSkill(e, category) || skillSchool(e, category) != category {
		e.Emit(who, model.EventSkill, "reveal_mage_default_category",
			fmt.Sprintf("%s is not a magical skill category. Assuming %s.", category, e.World.SkillName(SkillBasicMagic)), nil)
		category = SkillBasicMagic
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicTarget] = int(target)
	ctx.Cmd.Data[dataMagicCategory] = int(category)
	ctx.Cmd.Data[dataMagicAura] = aura
	e.Emit(who, model.EventSkill, "reveal_mage_start",
		fmt.Sprintf("Attempt to scry the magical abilities of %s within %s.", target, e.World.SkillName(category)), nil)
	return ctx.Cmd.Wait, true
}

func finishRevealMage(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := id.EntityID(ctx.Cmd.Data[dataMagicTarget])
	category := id.EntityID(ctx.Cmd.Data[dataMagicCategory])
	aura := ctx.Cmd.Data[dataMagicAura]
	if !chargeAura(e, who, aura) {
		return true, false
	}
	hasDetect := SkillLevel(e, target, SkillDetectAbil)
	source := "Someone"
	if hasDetect > ExpNovice {
		source = who.String()
	}
	shroud := 0
	if te, ok := w.Get(target); ok && te.Char != nil && te.Char.Magic != nil {
		shroud = te.Char.Magic.AbilityShroud
	}
	if aura <= shroud {
		e.Emit(who, model.EventSkill, "reveal_mage_shrouded",
			fmt.Sprintf("The abilities of %s are shrouded from your scry.", target),
			map[string]any{"target": target.Code()})
		if hasDetect > 0 {
			msg := fmt.Sprintf("%s cast Reveal abilities on us, but failed to learn anything.", source)
			if hasDetect > ExpTeacher {
				msg += fmt.Sprintf(" They sought to learn what we know of %s.", w.SkillName(category))
			}
			e.Emit(target, model.EventSkill, "detect_abil_scry", msg,
				map[string]any{"revealed": false, "category": category.Code()})
		}
		return true, false
	}

	var known []string
	if te, ok := w.Get(target); ok && te.Char != nil {
		for _, s := range te.Char.Skills {
			if s.Know != model.SkillKnown || s.Skill == category || skillSchool(e, s.Skill) != category {
				continue
			}
			known = append(known, fmt.Sprintf("%s [%s]", w.SkillName(s.Skill), s.Skill.Code()))
		}
	}
	if len(known) == 0 {
		e.Emit(who, model.EventSkill, "reveal_mage_none",
			fmt.Sprintf("%s knows no %s spells.", target, w.SkillName(category)),
			map[string]any{"target": target.Code(), "category": category.Code()})
	} else {
		e.Emit(who, model.EventSkill, "reveal_mage_done",
			fmt.Sprintf("%s knows the following %s spells: %s.", target, w.SkillName(category), strings.Join(known, ", ")),
			map[string]any{"target": target.Code(), "category": category.Code(), "spells": known})
	}
	if hasDetect > 0 {
		msg := fmt.Sprintf("%s successfully cast Reveal abilities on us.", source)
		if hasDetect > ExpTeacher {
			msg += fmt.Sprintf(" Our knowledge of %s was revealed.", w.SkillName(category))
		}
		e.Emit(target, model.EventSkill, "detect_abil_scry", msg,
			map[string]any{"revealed": true, "category": category.Code()})
	}
	return true, true
}

// --- View current aura level of others [2804] (olympia/basic.c:v_view_aura, d_view_aura) ---

func startViewAura(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	aura := max(parseIntArg(ctx.Args, 0, 1), 1)
	if !checkAura(e, who, aura) {
		return 0, false
	}
	if w.CrossesOcean(w.CastWhere(who), who) {
		e.Emit(who, model.EventSkill, "cast_blocked", "Something seems to block your magic.", nil)
		return 0, false
	}
	where := w.ResetCastWhere(who)
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicAura] = aura
	ctx.Cmd.Data[dataMagicWhere] = int(where)
	e.Emit(who, model.EventSkill, "view_aura_start",
		fmt.Sprintf("Will scry the current aura ratings of other mages in %s.", where), nil)
	return ctx.Cmd.Wait, true
}

func finishViewAura(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	aura := ctx.Cmd.Data[dataMagicAura]
	where := id.EntityID(ctx.Cmd.Data[dataMagicWhere])
	if !w.IsLocOrShip(where) {
		e.Emit(who, model.EventSkill, "view_aura_invalid_loc",
			fmt.Sprintf("%s is no longer a valid location.", where), nil)
		return true, false
	}
	if !chargeAura(e, who, aura) {
		return true, false
	}
	found := false
	for _, n := range w.AllCharsIn(where) {
		if !w.IsMagician(n) {
			continue
		}
		found = true
		shroud := 0
		if ne, ok := w.Get(n); ok && ne.Char != nil && ne.Char.Magic != nil {
			shroud = ne.Char.Magic.AbilityShroud
		}
		var rating string
		learned := false
		if aura <= shroud {
			rating = "???"
		} else {
			rating = strconv.Itoa(w.CurAura(n))
			learned = true
		}
		e.Emit(who, model.EventSkill, "view_aura_entry",
			fmt.Sprintf("%s, current aura: %s", n, rating),
			map[string]any{"target": n.Code(), "aura": rating, "learned": learned})

		hasDetect := SkillLevel(e, n, SkillDetectAbil)
		if hasDetect > 0 {
			source := "Someone"
			if hasDetect > ExpNovice {
				source = who.String()
			}
			msg := fmt.Sprintf("%s cast View aura here.", source)
			if hasDetect > ExpJourneyman {
				if learned {
					msg += " Our current aura rating was learned."
				} else {
					msg += " Our current aura rating was not revealed."
				}
			}
			e.Emit(n, model.EventSkill, "detect_abil_view_aura", msg,
				map[string]any{"learned": learned})
		}
	}
	if !found {
		e.Emit(who, model.EventSkill, "view_aura_none", "No mages are seen here.", nil)
	}
	return true, true
}

// --- Shroud abilities from scry [2834] (olympia/basic.c:v_shroud_abil, d_shroud_abil) ---

func startShroudAbil(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	aura := max(parseIntArg(ctx.Args, 0, 1), 1)
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicAura] = aura
	e.Emit(who, model.EventSkill, "shroud_abil_start",
		"Attempt to create a magical shroud to conceal our abilities.", nil)
	return ctx.Cmd.Wait, true
}

func finishShroudAbil(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	aura := ctx.Cmd.Data[dataMagicAura]
	if !chargeAura(e, who, aura) {
		return true, false
	}
	p := w.EnsureMagic(who)
	p.AbilityShroud += aura
	e.Emit(who, model.EventSkill, "shroud_abil_done",
		fmt.Sprintf("Now cloaked in an aura %d ability shroud.", p.AbilityShroud),
		map[string]any{"shroud": p.AbilityShroud})
	return true, true
}

// --- Detect ability scry [2835] (olympia/basic.c:v_detect_abil, d_detect_abil) ---

func startDetectAbil(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	if !checkAura(e, who, 1) {
		return 0, false
	}
	e.Emit(who, model.EventSkill, "detect_abil_start", "Will practice ability scry detection.", nil)
	return ctx.Cmd.Wait, true
}

func finishDetectAbil(ctx *sim.Context) (bool, bool) {
	if !chargeAura(ctx.Engine, ctx.Who, 1) {
		return true, false
	}
	return true, true
}

// --- Dispel ability shroud [2836] (olympia/basic.c:v_dispel_abil, d_dispel_abil) ---

func startDispelAbil(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || target == id.Zero {
		e.Emit(who, model.EventSkill, "dispel_abil_error", "Must specify a target character.", nil)
		return 0, false
	}
	if !castCheckCharHere(e, who, target) {
		return 0, false
	}
	if !checkAura(e, who, 3) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicTarget] = int(target)
	e.Emit(who, model.EventSkill, "dispel_abil_start",
		fmt.Sprintf("Attempt to dispel any ability shroud from %s.", target), nil)
	return ctx.Cmd.Wait, true
}

func finishDispelAbil(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := id.EntityID(ctx.Cmd.Data[dataMagicTarget])
	te, ok := w.Get(target)
	if ok && te.Char != nil && te.Char.Magic != nil && te.Char.Magic.AbilityShroud > 0 {
		if !chargeAura(e, who, 3) {
			return true, false
		}
		old := te.Char.Magic.AbilityShroud
		te.Char.Magic.AbilityShroud = 0
		e.Emit(who, model.EventSkill, "dispel_abil_done",
			fmt.Sprintf("Dispelled an aura %d ability shroud from %s.", old, target),
			map[string]any{"target": target.Code(), "shroud": old})
		e.Emit(target, model.EventSkill, "ability_shroud_dispelled",
			"The magical ability shroud has dissipated.", nil)
	} else {
		e.Emit(who, model.EventSkill, "dispel_abil_none",
			fmt.Sprintf("%s had no ability shroud.", target), nil)
	}
	return true, true
}

// --- Speed casting of next spell [2830] (olympia/basic.c:v_quick_cast, d_quick_cast) ---

func startQuickCast(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	aura := max(parseIntArg(ctx.Args, 0, 1), 1)
	if aura > 3 {
		// INTENT: doc/r.texi "Speed casting of next spell [2830]" caps the
		// investment at 3 aura; olympia/basic.c:v_quick_cast() caps local
		// aura = 3 without updating c->a, so d_quick_cast() charges the
		// uncapped c->a. Store the clamped value so at most 3 aura is charged.
		e.Emit(who, model.EventSkill, "quick_cast_capped", "You may only speed casting by 3 days.", nil)
		aura = 3
	}
	if !checkAura(e, who, aura) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicAura] = aura
	e.Emit(who, model.EventSkill, "quick_cast_start", "Attempt to speed next spell cast.", nil)
	return ctx.Cmd.Wait, true
}

func finishQuickCast(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	aura := ctx.Cmd.Data[dataMagicAura]
	if !chargeAura(e, who, aura) {
		return true, false
	}
	p := w.EnsureMagic(who)
	p.QuickCast = min(p.QuickCast+aura, 3)
	e.Emit(who, model.EventSkill, "quick_cast_done",
		fmt.Sprintf("Spell cast speedup now %d.", p.QuickCast),
		map[string]any{"quick_cast": p.QuickCast})
	return true, true
}

// --- Save speeded cast [2839] and potion drinking (olympia/basic.c:v_save_quick, d_save_quick, v_use_quick_cast) ---

func startSaveQuick(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil || ch.Char.Magic == nil || ch.Char.Magic.QuickCast < 1 {
		e.Emit(who, model.EventSkill, "save_quick_none", "No stored spell cast speedup.", nil)
		return 0, false
	}
	if !checkAura(e, who, 3) {
		return 0, false
	}
	e.Emit(who, model.EventSkill, "save_quick_start", "Attempt to save speeded cast state.", nil)
	return ctx.Cmd.Wait, true
}

func finishSaveQuick(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil || ch.Char.Magic == nil || ch.Char.Magic.QuickCast < 1 {
		e.Emit(who, model.EventSkill, "save_quick_none", "No stored spell cast speedup.", nil)
		return true, false
	}
	if !chargeAura(e, who, 3) {
		return true, false
	}
	name := "Magic potion"
	if r, err := w.System.RNG.Range(1, 2); err == nil && r == 2 {
		name = "Strange potion"
	}
	pot, err := w.CreateUniqueItem(who, model.SubNone, name)
	if err != nil {
		e.Emit(who, model.EventSkill, "save_quick_failed", "Spell failed.", nil)
		return true, false
	}
	pot.Item.Weight = 1
	pot.Item.Magic = &model.ItemMagic{
		Creator:   who,
		UseKey:    UseKeyQuickCast,
		QuickCast: ch.Char.Magic.QuickCast,
	}
	ch.Char.Magic.QuickCast = 0
	e.Emit(who, model.EventSkill, "save_quick_done",
		fmt.Sprintf("Produced %s [%s].", pot.Name, pot.ID.Code()),
		map[string]any{"item": pot.ID.Code(), "quick_cast": pot.Item.Magic.QuickCast})
	return true, true
}

func useQuickCastPotion(ctx *sim.Context, item id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	e.Emit(who, model.EventSkill, "drink_potion", fmt.Sprintf("%s drinks the potion...", who), nil)
	ie, ok := w.Get(item)
	if !ok || ie.Item == nil || ie.Item.Magic == nil || ie.Item.Magic.QuickCast < 1 || !w.IsMagician(who) {
		e.Emit(who, model.EventSkill, "drink_potion_nothing", "Nothing happens.", nil)
		w.DestroyUniqueItem(who, item)
		return 0, false
	}
	bonus := ie.Item.Magic.QuickCast
	p := w.EnsureMagic(who)
	// INTENT: doc/r.texi "Speed casting of next spell [2830]" states no spell
	// may be sped by more than 3 days (enforced in basic.c:d_quick_cast),
	// whereas olympia/basic.c:v_use_quick_cast adds im->quick_cast uncapped.
	// Cap QuickCast at 3 here as well.
	p.QuickCast = min(p.QuickCast+bonus, 3)
	e.Emit(who, model.EventSkill, "quick_cast_done",
		fmt.Sprintf("Spell cast speedup now %d.", p.QuickCast),
		map[string]any{"quick_cast": p.QuickCast})
	w.DestroyUniqueItem(who, item)
	return 0, true
}

// --- Scroll / book scribing (olympia/basic.c:v_write_spell, d_write_spell) ---

func startWriteSpell(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	useSk := ctx.Cmd.UseSkill
	spell, ok := parseEntityArg(ctx.Args, 0)
	if !ok || spell == id.Zero || skillDef(e, spell) == nil {
		e.Emit(who, model.EventSkill, "write_spell_unknown", fmt.Sprintf("%s does not know that skill.", who), nil)
		return 0, false
	}
	if SkillLevel(e, who, spell) < 1 {
		e.Emit(who, model.EventSkill, "write_spell_unknown", fmt.Sprintf("%s does not know %s.", who, spell), nil)
		return 0, false
	}
	if !isMagicSkill(e, useSk) && isMagicSkill(e, spell) {
		e.Emit(who, model.EventSkill, "write_spell_wrong_school",
			fmt.Sprintf("Magical skills may not be scribed with %s.", w.SkillName(useSk)), nil)
		return 0, false
	}
	if isMagicSkill(e, useSk) && skillSchool(e, spell) != skillSchool(e, useSk) {
		e.Emit(who, model.EventSkill, "write_spell_wrong_school",
			fmt.Sprintf("%s only allows %s spells to be scribed.", useSk, w.SkillName(skillSchool(e, useSk))), nil)
		return 0, false
	}
	if !isReligionSkill(e, useSk) && isReligionSkill(e, spell) {
		e.Emit(who, model.EventSkill, "write_spell_wrong_school",
			fmt.Sprintf("Religion skills may not be scribed with %s.", w.SkillName(useSk)), nil)
		return 0, false
	}
	if isReligionSkill(e, useSk) && skillSchool(e, spell) != skillSchool(e, useSk) {
		e.Emit(who, model.EventSkill, "write_spell_wrong_school",
			fmt.Sprintf("%s only allows %s spells to be scribed.", useSk, w.SkillName(skillSchool(e, useSk))), nil)
		return 0, false
	}

	parent := skillSchool(e, spell)
	isCategory := parent == spell
	teachable := isCategory
	if !isCategory {
		if pdef := skillDef(e, parent); pdef != nil && slices.Contains(pdef.Offered, spell) {
			teachable = true
		}
	}
	if !teachable {
		e.Emit(who, model.EventSkill, "write_spell_unteachable",
			fmt.Sprintf("%s is an unteachable subskill, so you cannot write it down.", w.SkillName(spell)), nil)
		return 0, false
	}

	// INTENT: doc/r.texi "Modern magic script [2833]" defaults omitted days to
	// 7 and checks 2 aura/piety per day before consuming gold or scrolls;
	// olympia/basic.c:v_write_spell checks check_aura(2*days) while days is
	// still 0, consumes 100 gold and scrolls, then fails charge_aura(14).
	// Default days to 7 first and validate all resources before charging.
	days := parseIntArg(ctx.Args, 1, 0)
	if days <= 0 {
		e.Emit(who, model.EventSkill, "write_spell_default_days",
			"Assuming 7 days of instruction to record.", nil)
		days = 7
	}

	// INTENT: olympia/basic.c:v_write_spell prints "requires 2 piety" for
	// religion skills but calls check_aura/charge_aura instead of checking
	// Char.Religion.Piety. Check and deduct piety for religion write skills.
	if isMagicSkill(e, useSk) && !checkAura(e, who, 2*days) {
		e.Emit(who, model.EventSkill, "write_spell_no_aura",
			"Recording a spell requires 2 aura for each day recorded.", nil)
		return 0, false
	}
	if isReligionSkill(e, useSk) {
		ch, ok := w.Get(who)
		if !ok || ch.Char == nil || ch.Char.Religion == nil || ch.Char.Religion.Piety < 2*days {
			e.Emit(who, model.EventSkill, "write_spell_no_piety",
				"Recording a spell requires 2 piety for each day recorded.", nil)
			return 0, false
		}
	}

	scrollsNeeded := (days + 6) / 7
	if w.HasItem(who, ItemBlankScroll) < scrollsNeeded {
		e.Emit(who, model.EventSkill, "write_spell_no_scrolls",
			fmt.Sprintf("You need %d blank scroll(s) to record %d day(s).", scrollsNeeded, days), nil)
		return 0, false
	}

	// INTENT: olympia/basic.c:786 uses truthy ilist_lookup(p->may_study, spell)
	// instead of != -1, inverting book matching (-1 is truthy, 0 is falsy) even
	// though d_write_spell (line 857) checks != -1. Match with slices.Contains.
	book, hasBookArg := parseEntityArg(ctx.Args, 2)
	addingToBook := false
	if hasBookArg && book != id.Zero && w.HasItem(who, book) >= 1 {
		if be, ok := w.Get(book); ok && be.Item != nil && be.Item.Magic != nil &&
			slices.Contains(be.Item.Magic.MayStudy, spell) {
			addingToBook = true
		}
	}

	if !addingToBook && w.HasItem(who, ItemGold) < 100 {
		e.Emit(who, model.EventSkill, "write_spell_no_gold",
			"You cannot afford to start a new book.", nil)
		return 0, false
	}

	// All preconditions verified: consume resources and create book if needed.
	if isMagicSkill(e, useSk) {
		w.DeductAura(who, 2*days)
	} else if isReligionSkill(e, useSk) {
		if ch, ok := w.Get(who); ok && ch.Char != nil && ch.Char.Religion != nil {
			ch.Char.Religion.Piety -= 2 * days
		}
	}
	w.SubItem(who, ItemBlankScroll, scrollsNeeded)

	if addingToBook {
		e.Emit(who, model.EventSkill, "write_spell_append",
			fmt.Sprintf("Adding pages to %s.", book),
			map[string]any{"book": book.Code(), "spell": spell.Code()})
	} else {
		charge(w, who, 100)
		newBook, err := w.CreateUniqueItem(who, model.SubBook, "Study Guide")
		if err != nil {
			e.Emit(who, model.EventSkill, "write_spell_failed", "Could not create book.", nil)
			return 0, false
		}
		newBook.Item.Weight = 5
		newBook.Item.Magic = &model.ItemMagic{
			Creator:     who,
			MayStudy:    []id.EntityID{spell},
			OrbUseCount: 0,
		}
		book = newBook.ID
	}

	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataWriteSpell] = int(spell)
	ctx.Cmd.Data[dataWriteBook] = int(book)
	ctx.Cmd.Poll = true // ensure Record skill [1532] also writes one page per day
	e.Emit(who, model.EventSkill, "write_spell_start",
		fmt.Sprintf("Spend %d day(s) writing %s into %s.", days, w.SkillName(spell), book),
		map[string]any{"book": book.Code(), "spell": spell.Code(), "days": days})
	return days, true
}

func finishWriteSpell(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	spell := id.EntityID(ctx.Cmd.Data[dataWriteSpell])
	book := id.EntityID(ctx.Cmd.Data[dataWriteBook])
	be, ok := w.Get(book)
	if !ok || w.HasItem(who, book) < 1 || be.Item == nil || be.Item.Magic == nil ||
		!slices.Contains(be.Item.Magic.MayStudy, spell) {
		e.Emit(who, model.EventSkill, "write_spell_lost_book", "You seem to have lost your book.", nil)
		return true, false
	}
	be.Item.Magic.OrbUseCount++
	if ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		return true, true
	}
	return false, true
}

// --- Perform common tasks for gold [2802] (olympia/basic.c:v_mage_menial, d_mage_menial) ---

func provinceHasSubkind(w *world.World, prov id.EntityID, sub model.Subkind) bool {
	var walk func(locID id.EntityID) bool
	walk = func(locID id.EntityID) bool {
		ent, ok := w.Get(locID)
		if !ok {
			return false
		}
		for _, child := range ent.Here {
			ce, ok := w.Get(child)
			if !ok {
				continue
			}
			if ce.Kind == model.KindLoc {
				if ce.Subkind == sub {
					return true
				}
				if walk(child) {
					return true
				}
			}
		}
		return false
	}
	return walk(prov)
}

func startMageMenial(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	where := w.Province(who)
	if w.HasItem(where, ItemPeasant) < 100 {
		e.Emit(who, model.EventSkill, "mage_menial_no_peasants",
			"Not enough peasantry here to use this skill.", nil)
		return 0, false
	}
	if provinceHasSubkind(w, where, model.SubTemple) {
		e.Emit(who, model.EventSkill, "mage_menial_temple",
			"No peasants will be seen with you in this province.", nil)
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMenialGold] = 0
	return ctx.Cmd.Wait, true
}

func finishMageMenial(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	where := w.Province(who)
	earned := ctx.Cmd.Data[dataMenialGold]
	if w.HasItem(where, ItemPeasant) < 100 {
		e.Emit(who, model.EventSkill, "mage_menial_no_peasants",
			fmt.Sprintf("Not enough peasantry here to use this skill. Earned a total of %d gold.", earned), nil)
		return true, false
	}
	if provinceHasSubkind(w, where, model.SubTemple) {
		e.Emit(who, model.EventSkill, "mage_menial_temple",
			fmt.Sprintf("No peasants will be seen with you in this province. Earned a total of %d gold.", earned), nil)
		return true, false
	}
	avail := w.HasItem(where, ItemGold)
	if avail < 1 {
		e.Emit(who, model.EventSkill, "mage_menial_no_gold",
			"The peasants here have no more gold to spend.",
			map[string]any{"earned": earned})
		return true, false
	}
	var daily int
	switch ctx.Cmd.Data[dataUseExp] {
	case ExpNovice:
		daily = 5
	case ExpJourneyman:
		daily = 8
	case ExpTeacher:
		daily = 10
	case ExpMaster:
		daily = 12
	case ExpGrand:
		daily = 14
	}
	amount := min(daily, avail)
	w.SubItem(where, ItemGold, amount)
	_ = w.AddItem(who, ItemGold, amount)
	earned += amount
	ctx.Cmd.Data[dataMenialGold] = earned

	if addP, err := w.System.RNG.Range(1, 5); err == nil {
		_ = w.AddItem(where, ItemPeasant, addP)
	}

	if ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		e.Emit(who, model.EventSkill, "mage_menial_done",
			fmt.Sprintf("Earned %d gold working at common magic.", earned),
			map[string]any{"gold": earned})
		return true, true
	}
	return false, true
}

// --- Appear common [2803] (olympia/basic.c:v_appear_common) ---

func startAppearCommon(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	aura := max(parseIntArg(ctx.Args, 0, 1), 1)
	if !chargeAura(e, who, aura) {
		return 0, false
	}
	p := w.EnsureMagic(who)
	if p.HideMage == 0 {
		p.HideMage = 1
	}
	p.HideMage += aura
	until := w.System.Clock.Turn + p.HideMage - 1
	e.Emit(who, model.EventSkill, "appear_common",
		fmt.Sprintf("Will appear common until the end of turn %d.", until),
		map[string]any{"hide_mage": p.HideMage, "until_turn": until})
	return ctx.Cmd.Wait, true
}

// --- Tap health for aura [2832] (olympia/basic.c:v_tap_health, d_tap_health) ---

func startTapHealth(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	amount := parseIntArg(ctx.Args, 0, 0)
	if amount < 1 {
		e.Emit(who, model.EventSkill, "tap_health_error", "Must specify a positive amount of aura to tap.", nil)
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataTapAmount] = amount
	return ctx.Cmd.Wait, true
}

func finishTapHealth(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil {
		return true, false
	}
	amount := min(ctx.Cmd.Data[dataTapAmount], ch.Char.Health/5)
	if amount < 1 {
		e.Emit(who, model.EventSkill, "tap_health_too_weak", "Health is too low to tap for aura.", nil)
		return true, false
	}
	w.AddAura(who, amount)
	delay, err := w.System.RNG.Range(1, 60)
	if err != nil {
		delay = 30
	}
	_ = w.AddEffect(who, model.Effect{
		Type: model.EffectTapWound,
		Days: delay,
		Data: amount * 5,
	})
	e.Emit(who, model.EventSkill, "tap_health_done",
		fmt.Sprintf("Current aura is now %d.", w.CurAura(who)),
		map[string]any{"cur_aura": w.CurAura(who), "gained": amount, "wound": amount * 5})
	return true, true
}

// --- Create Dirt Golem [2841] (olympia/basic.c:v_create_dirt_golem, d_create_dirt_golem) ---

func startCreateDirtGolem(ctx *sim.Context) (int, bool) {
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "create_dirt_golem_start",
		"Begin construction of a dirt golem.", nil)
	return ctx.Cmd.Wait, true
}

func finishCreateDirtGolem(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	cost := 10
	if def := skillDef(e, ctx.Cmd.UseSkill); def != nil && def.Piety > 0 {
		cost = def.Piety
	}
	if !chargeAura(e, who, cost) {
		return true, false
	}
	delay, err := w.System.RNG.Range(1, 60)
	if err != nil {
		delay = 30
	}
	_ = w.AddEffect(who, model.Effect{
		Type: model.EffectKillDirtGolem,
		Days: 150 + delay,
		Data: 1,
	})
	_ = w.AddItem(who, ItemDirtGolem, 1)
	e.Emit(who, model.EventSkill, "create_dirt_golem_done",
		"You have created a dirt golem.",
		map[string]any{"item": ItemDirtGolem.Code()})
	return true, true
}

// --- Trance [3330] and standalone TRANCE (olympia/adv.c:v_trance, d_trance) ---

func cmdTranceStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if SkillLevel(e, who, SkillTrance) < 1 {
		e.Emit(who, model.EventSkill, "trance_unknown",
			fmt.Sprintf("Requires knowledge of %s.", w.SkillName(SkillTrance)), nil)
		return 0, false
	}
	if inSafeNow(w, who) {
		e.Emit(who, model.EventSkill, "use_safe_haven", "Magic may not be used in safe havens.", nil)
		return 0, false
	}
	return 28, true
}

func startTrance(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	if SkillLevel(e, who, SkillTrance) < 1 {
		e.Emit(who, model.EventSkill, "trance_unknown",
			fmt.Sprintf("Requires knowledge of %s.", e.World.SkillName(SkillTrance)), nil)
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishTrance(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	p := w.EnsureMagic(who)
	if p == nil {
		return true, false
	}
	p.CurAura = w.MaxEffAura(who)
	e.Emit(who, model.EventSkill, "trance_aura",
		fmt.Sprintf("Current aura is now %d.", p.CurAura),
		map[string]any{"cur_aura": p.CurAura})
	if ch, ok := w.Get(who); ok && ch.Char != nil && (ch.Char.Health < 100 || ch.Char.Sick) {
		ch.Char.Sick = false
		ch.Char.Health = 100
		e.Emit(who, model.EventSkill, "trance_healed",
			fmt.Sprintf("%s is fully healed.", who), nil)
	}
	return true, true
}

// --- Teleport items [3331] (olympia/adv.c:v_teleport_item, d_teleport_item) ---

func startTeleportItem(ctx *sim.Context) (int, bool) {
	target, _ := parseEntityArg(ctx.Args, 0)
	item, _ := parseEntityArg(ctx.Args, 1)
	qty := parseIntArg(ctx.Args, 2, 0)
	haveLeft := parseIntArg(ctx.Args, 3, 0)
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicTarget] = int(target)
	ctx.Cmd.Data[dataTeleItem] = int(item)
	ctx.Cmd.Data[dataTeleQty] = qty
	ctx.Cmd.Data[dataTeleHaveLeft] = haveLeft
	return ctx.Cmd.Wait, true
}

func finishTeleportItem(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := id.EntityID(ctx.Cmd.Data[dataMagicTarget])
	item := id.EntityID(ctx.Cmd.Data[dataTeleItem])
	qtyArg := ctx.Cmd.Data[dataTeleQty]
	haveLeft := max(ctx.Cmd.Data[dataTeleHaveLeft], 0)

	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar {
		e.Emit(who, model.EventSkill, "teleport_not_char", fmt.Sprintf("%s is not a character.", target), nil)
		return true, false
	}
	if w.IsPrisoner(target) {
		e.Emit(who, model.EventSkill, "teleport_prisoner", "Prisoners may not be given anything.", nil)
		return true, false
	}
	ie := entity(e, item)
	if ie == nil || ie.Kind != model.KindItem {
		e.Emit(who, model.EventSkill, "teleport_not_item", fmt.Sprintf("%s is not an item.", item), nil)
		return true, false
	}
	have := w.HasItem(who, item)
	if have < 1 {
		e.Emit(who, model.EventSkill, "teleport_missing_item",
			fmt.Sprintf("%s does not have any %s.", who, item), nil)
		return true, false
	}
	if ie.Item != nil && ie.Item.Ungiveable {
		e.Emit(who, model.EventSkill, "teleport_ungiveable",
			fmt.Sprintf("You cannot teleport %s to another noble.", e.ItemName(item)), nil)
		return true, false
	}
	if w.CrossesOcean(target, who) {
		e.Emit(who, model.EventSkill, "cast_blocked", "Something seems to block your magic.", nil)
		return true, false
	}

	avail := have - haveLeft
	qty := avail
	if qtyArg > 0 && qtyArg < qty {
		qty = qtyArg
	}
	if qty <= 0 {
		e.Emit(who, model.EventSkill, "teleport_none",
			fmt.Sprintf("Have no %s to teleport.", e.ItemName(item)), nil)
		return true, false
	}

	weight := 0
	if ie.Item != nil {
		weight = ie.Item.Weight
	}
	aura := 3 + (weight*qty)/250
	if !checkAura(e, who, aura) {
		return true, false
	}

	// SIMPLIFIED: TAG's ACCEPT permission list (olympia/c1.c:will_accept) is
	// not implemented in rhorri's GIVE yet; enforce garrison MayRuleHere and
	// prisoner/ungiveable checks here to match cmdGive.
	if te.Subkind == model.SubGarrison && item != ItemGold && w.Player(target) != w.Player(who) {
		if e.MayRuleHere == nil || !e.MayRuleHere(who, target) {
			e.Emit(who, model.EventSkill, "teleport_refused",
				fmt.Sprintf("%s is not under your control.", target), nil)
			return true, false
		}
	}

	if !chargeAura(e, who, aura) {
		return true, false
	}
	taken := w.SubItem(who, item, qty)
	if err := w.AddItem(target, item, taken); err != nil {
		_ = w.AddItem(who, item, taken)
		return true, false
	}
	if isUniqueItem(w, item) {
		if uent, ok := w.Get(item); ok && uent.Item != nil {
			uent.Item.WhoHas = target
		}
	}
	e.Emit(who, model.EventSkill, "teleport_item_sent",
		fmt.Sprintf("Teleported %d %s to %s.", taken, e.ItemName(item), target),
		map[string]any{"target": target.Code(), "item": item.Code(), "qty": taken, "aura": aura})
	e.Emit(target, model.EventSkill, "teleport_item_received",
		fmt.Sprintf("%s teleported %d %s to us.", who, taken, e.ItemName(item)),
		map[string]any{"from": who.Code(), "item": item.Code(), "qty": taken})
	return true, true
}

// --- Create Iron Golem [3333] (olympia/adv.c:v_create_iron_golem, d_create_iron_golem) ---

func startCreateIronGolem(ctx *sim.Context) (int, bool) {
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "create_iron_golem_start",
		"Begin construction of an iron golem.", nil)
	return ctx.Cmd.Wait, true
}

func finishCreateIronGolem(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	cost := 20
	if def := skillDef(e, ctx.Cmd.UseSkill); def != nil && def.Piety > 0 {
		cost = def.Piety
	}
	if !chargeAura(e, who, cost) {
		return true, false
	}
	_ = w.AddItem(who, ItemIronGolem, 1)
	e.Emit(who, model.EventSkill, "create_iron_golem_done",
		"You have created an iron golem.",
		map[string]any{"item": ItemIronGolem.Code()})
	return true, true
}

// --- Combat spell round scheduling (olympia/use.c:v_use_cs) ---

func startUseCombatSpell(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	sk := ctx.Cmd.UseSkill
	if len(ctx.Args) == 0 {
		w.DeleteAllEffects(who, model.EffectCombatSpell, int(sk))
		e.Emit(who, model.EventSkill, "combat_spell_cleared",
			fmt.Sprintf("Cleared all uses of %s.", w.SkillName(sk)),
			map[string]any{"skill": sk.Code()})
		return 0, true
	}
	var scheduled []string
	for _, raw := range ctx.Args {
		r, err := strconv.Atoi(raw)
		if err != nil || r <= 0 {
			continue
		}
		if r == 1 {
			e.Emit(who, model.EventSkill, "combat_spell_round_one",
				"You cannot use combat spells during the first round of combat.", nil)
			continue
		}
		if r > 10 {
			e.Emit(who, model.EventSkill, "combat_spell_round_max",
				"You can only specify combat spell use up to round ten.", nil)
			continue
		}
		_ = w.AddEffect(who, model.Effect{
			Type:    model.EffectCombatSpell,
			Subtype: int(sk),
			Days:    -1,
			Data:    r,
		})
		scheduled = append(scheduled, strconv.Itoa(r))
	}
	if len(scheduled) > 0 {
		e.Emit(who, model.EventSkill, "combat_spell_set",
			fmt.Sprintf("Use %s in rounds: %s.", w.SkillName(sk), strings.Join(scheduled, " ")),
			map[string]any{"skill": sk.Code(), "rounds": scheduled})
	}
	return 0, true
}
