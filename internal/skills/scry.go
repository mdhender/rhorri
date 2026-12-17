// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

const (
	inhibitBarrierDays = 120 // 4 months (4 * 30 days)
	dataScryTarget     = "scry_target"
	dataScryAura       = "scry_aura"
	dataScryWhere      = "scry_where"
)

func locShroud(w *world.World, loc id.EntityID) int {
	if le, ok := w.Get(loc); ok && le.Loc != nil {
		return le.Loc.Shroud
	}
	return 0
}

func hasShieldArtifact(e *sim.Engine, where id.EntityID) bool {
	w := e.World
	var walk func(eid id.EntityID) bool
	walk = func(eid id.EntityID) bool {
		if hasArtifact(e, eid, model.ArtShieldProv, 0, 0) != id.Zero {
			return true
		}
		ent, ok := w.Get(eid)
		if !ok {
			return false
		}
		for _, child := range ent.Here {
			if walk(child) {
				return true
			}
		}
		return false
	}
	return walk(where)
}

// alertScryAttempt notifies nobles at where who know Detect location scry
// [2936] (olympia/scry.c:alert_scry_attempt).
func alertScryAttempt(e *sim.Engine, who, where id.EntityID, failed bool) {
	w := e.World
	verb := "cast"
	if failed {
		verb = "unsuccessfully cast"
	}
	for _, n := range w.AllCharsIn(where) {
		lvl := SkillLevel(e, n, SkillDetectScry)
		if lvl <= 0 {
			continue
		}
		source := "Someone"
		data := map[string]any{"where": where.Code(), "failed": failed}
		if lvl > ExpNovice {
			source = entityName(w, who)
			data["caster"] = who.Code()
		}
		if lvl >= ExpMaster {
			data["caster_where"] = w.Subloc(who).Code()
		}
		e.Emit(n, model.EventSkill, "scry_detected",
			fmt.Sprintf("%s %s Scry location on this location.", source, verb), data)
	}
}

// alertPalantirScry notifies Master+ Detect location scry [2936] mages when a
// Palantir / Orb of Scrying views their location (olympia/scry.c:alert_palantir_scry).
func alertPalantirScry(e *sim.Engine, who, where id.EntityID) {
	w := e.World
	for _, n := range w.AllCharsIn(where) {
		lvl := SkillLevel(e, n, SkillDetectScry)
		if lvl < ExpMaster {
			continue
		}
		data := map[string]any{"where": where.Code(), "caster": who.Code()}
		if lvl > ExpMaster {
			data["caster_where"] = w.Subloc(who).Code()
		}
		e.Emit(n, model.EventSkill, "palantir_scry_detected",
			fmt.Sprintf("%s used a palantir to scry this location.", entityName(w, who)), data)
	}
}

func notifyLocShroud(e *sim.Engine, where id.EntityID, shroud int) {
	w := e.World
	for _, cid := range w.AllCharsIn(where) {
		if SkillLevel(e, cid, SkillShroudRegion) > 0 || SkillLevel(e, cid, SkillPrShroudLoc) > 0 {
			if shroud > 0 {
				e.Emit(cid, model.EventSkill, "loc_shroud_diminished",
					fmt.Sprintf("The magical shroud over %s has diminished to %d aura.", entityName(w, where), shroud),
					map[string]any{"where": where.Code(), "shroud": shroud})
			} else {
				e.Emit(cid, model.EventSkill, "loc_shroud_dissipated",
					fmt.Sprintf("The magical shroud over %s has dissipated.", entityName(w, where)),
					map[string]any{"where": where.Code(), "shroud": 0})
			}
		}
	}
}

// decrementRegionShroud decays every location's magical shroud by 1 at month
// end (olympia/day.c:decrement_region_shroud).
func decrementRegionShroud(e *sim.Engine) {
	for _, loc := range e.World.ByKind(model.KindLoc) {
		if loc.Loc != nil && loc.Loc.Shroud > 0 {
			loc.Loc.Shroud--
			notifyLocShroud(e, loc.ID, loc.Loc.Shroud)
		}
	}
}

// --- Scry location [2901] (olympia/scry.c:v_scry_region, d_scry_region) ---

func startScryRegion(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	targ, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !isLocOrShip(w, targ) {
		e.Emit(who, model.EventSkill, "scry_bad_target", "Target is not a location.", nil)
		return 0, false
	}
	if w.CrossesOcean(targ, who) {
		e.Emit(who, model.EventSkill, "scry_ocean_blocked", "Something seems to block your magic.", nil)
		return 0, false
	}
	aura := max(1, parseIntArg(ctx.Args, 1, 1))
	if !checkAura(ctx.Engine, ctx.Who, aura) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataScryTarget] = int(targ)
	ctx.Cmd.Data[dataScryAura] = aura
	return ctx.Cmd.Wait, true
}

func finishScryRegion(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	targ := id.EntityID(ctx.Cmd.Data[dataScryTarget])
	aura := ctx.Cmd.Data[dataScryAura]
	if !isLocOrShip(w, targ) {
		e.Emit(who, model.EventSkill, "scry_bad_target",
			fmt.Sprintf("%s is no longer a valid location.", targ), nil)
		return true, false
	}
	if w.CrossesOcean(targ, who) {
		e.Emit(who, model.EventSkill, "scry_ocean_blocked", "Something seems to block your magic.", nil)
		return true, false
	}
	if !chargeAura(ctx.Engine, ctx.Who, aura) {
		return true, false
	}
	if aura <= locShroud(w, w.Province(targ)) {
		e.Emit(who, model.EventSkill, "scry_shrouded",
			fmt.Sprintf("%s is shrouded from your scry.", targ), map[string]any{"target": targ.Code()})
		alertScryAttempt(e, who, targ, true)
		return true, false
	}
	if hasShieldArtifact(e, targ) {
		e.Emit(who, model.EventSkill, "scry_shielded", "A grey mist blocks your vision.",
			map[string]any{"target": targ.Code()})
		alertScryAttempt(e, who, targ, true)
		return true, false
	}

	var chars []string
	for _, cid := range w.AllCharsIn(targ) {
		if !w.CharReallyHidden(cid) {
			chars = append(chars, cid.Code())
		}
	}
	e.Emit(who, model.EventSkill, "scry_region",
		fmt.Sprintf("A vision of %s appears.", entityName(w, targ)),
		map[string]any{"target": targ.Code(), "chars": chars})
	alertScryAttempt(e, who, targ, false)
	return true, true
}

// --- Shroud location from magical scry [2930] & [2436] (olympia/scry.c:v_shroud_region, d_shroud_region) ---

// INTENT: olympia/scry.c:v_shroud_region and d_shroud_region call has_piety() /
// use_piety() for both Scrying [2930] and Church of Ham [2436], breaking [2930]
// for mages; doc/r.texi specifies aura for [2930] and piety for [2436].
func startShroudRegion(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	where := w.Province(w.CastWhere(who))
	if where == id.Zero {
		e.Emit(who, model.EventSkill, "shroud_error", "Not in a valid province.", nil)
		return 0, false
	}
	if w.CrossesOcean(where, who) {
		e.Emit(who, model.EventSkill, "shroud_ocean_blocked", "Something seems to block your magic.", nil)
		return 0, false
	}
	amount := max(1, parseIntArg(ctx.Args, 0, 1))
	if isReligionSkill(e, ctx.Cmd.UseSkill) {
		if !hasPiety(e, who, amount) {
			return 0, religionFail(ctx, "shroud_no_piety", "You do not have that much piety.")
		}
	} else {
		if !checkAura(ctx.Engine, ctx.Who, amount) {
			return 0, false
		}
	}
	w.ResetCastWhere(who)
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataScryAura] = amount
	ctx.Cmd.Data[dataScryWhere] = int(where)
	return ctx.Cmd.Wait, true
}

func finishShroudRegion(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	amount := ctx.Cmd.Data[dataScryAura]
	where := id.EntityID(ctx.Cmd.Data[dataScryWhere])
	le, ok := w.Get(where)
	if !ok || le.Kind != model.KindLoc {
		return true, false
	}
	if isReligionSkill(e, ctx.Cmd.UseSkill) {
		if !usePiety(e, who, amount) {
			return true, religionFail(ctx, "shroud_no_piety", "You do not have that much piety.")
		}
	} else {
		if !chargeAura(ctx.Engine, ctx.Who, amount) {
			return true, false
		}
	}
	if le.Loc == nil {
		le.Loc = &model.Location{}
	}
	le.Loc.Shroud += amount * 2
	e.Emit(who, model.EventSkill, "shroud_region",
		fmt.Sprintf("%s is now cloaked with a strength %d location shroud.", entityName(w, where), le.Loc.Shroud),
		map[string]any{"where": where.Code(), "shroud": le.Loc.Shroud})

	for _, cid := range w.AllCharsIn(where) {
		if cid == who {
			continue
		}
		if SkillLevel(e, cid, SkillShroudRegion) > 0 || SkillLevel(e, cid, SkillPrShroudLoc) > 0 {
			e.Emit(cid, model.EventSkill, "shroud_region_notice",
				fmt.Sprintf("%s cast Shroud location here. %s is now cloaked with a strength %d location shroud.",
					entityName(w, who), where, le.Loc.Shroud),
				map[string]any{"where": where.Code(), "caster": who.Code(), "shroud": le.Loc.Shroud})
		}
	}
	return true, true
}

// --- Detect location scry [2936] (olympia/scry.c:v_detect_scry, d_detect_scry) ---

func startDetectScry(ctx *sim.Context) (int, bool) {
	if !checkAura(ctx.Engine, ctx.Who, 1) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishDetectScry(ctx *sim.Context) (bool, bool) {
	if !chargeAura(ctx.Engine, ctx.Who, 1) {
		return true, false
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "detect_scry_practiced",
		"Practiced location scry detection.", nil)
	return true, true
}

// --- Dispel location shroud [2931] (olympia/scry.c:v_dispel_region, d_dispel_region) ---

func startDispelRegion(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	targ, ok := parseEntityArg(ctx.Args, 0)
	if !ok {
		e.Emit(who, model.EventSkill, "dispel_region_error", "Must specify a location.", nil)
		return 0, false
	}
	prov := w.Province(targ)
	if !isLocOrShip(w, prov) {
		e.Emit(who, model.EventSkill, "dispel_region_error", fmt.Sprintf("%s is not a location.", targ), nil)
		return 0, false
	}
	if !checkAura(ctx.Engine, ctx.Who, 3) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataScryTarget] = int(prov)
	return ctx.Cmd.Wait, true
}

func finishDispelRegion(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	prov := id.EntityID(ctx.Cmd.Data[dataScryTarget])
	le, ok := w.Get(prov)
	if !ok || !isLocOrShip(w, prov) {
		e.Emit(who, model.EventSkill, "dispel_region_error",
			fmt.Sprintf("%s is no longer a valid location.", prov), nil)
		return true, false
	}
	if le.Loc != nil && le.Loc.Shroud > 0 {
		if !chargeAura(ctx.Engine, ctx.Who, 3) {
			return true, false
		}
		old := le.Loc.Shroud
		le.Loc.Shroud = 0
		e.Emit(who, model.EventSkill, "dispel_region",
			fmt.Sprintf("Removed an aura %d magical shroud from %s.", old, entityName(w, prov)),
			map[string]any{"where": prov.Code(), "removed": old})
		notifyLocShroud(e, prov, 0)
	} else {
		e.Emit(who, model.EventSkill, "dispel_region_none",
			fmt.Sprintf("%s was not magically shrouded.", entityName(w, prov)),
			map[string]any{"where": prov.Code()})
	}
	return true, true
}

// --- Locate character [2935] (olympia/scry.c:v_locate_char, d_locate_char) ---

func startLocateChar(ctx *sim.Context) (int, bool) {
	targ, ok := parseEntityArg(ctx.Args, 0)
	if !ok {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "locate_error", "Must specify a character to locate.", nil)
		return 0, false
	}
	// INTENT: olympia/scry.c:v_locate_char clamps aura >= 1 but never <= 3,
	// causing OLY_UNREACHABLE() in d_locate_char if aura > 3; doc/r.texi
	// "Locate character [2935]" defines aura 1..3 (50%, 75%, 90%).
	aura := max(1, min(3, parseIntArg(ctx.Args, 1, 1)))
	if !checkAura(ctx.Engine, ctx.Who, aura) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataScryTarget] = int(targ)
	ctx.Cmd.Data[dataScryAura] = aura
	return ctx.Cmd.Wait, true
}

func finishLocateChar(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	targ := id.EntityID(ctx.Cmd.Data[dataScryTarget])
	aura := max(1, min(3, ctx.Cmd.Data[dataScryAura]))

	te, ok := w.Get(targ)
	isBody := ok && te.Kind == model.KindItem && te.Subkind == model.SubDeadBody
	if !ok || (te.Kind != model.KindChar && !isBody) {
		e.Emit(who, model.EventSkill, "locate_bad_target",
			fmt.Sprintf("%s is not a character.", targ), nil)
		_ = chargeAura(ctx.Engine, ctx.Who, 1)
		return true, false
	}

	targetLoc := w.Subloc(targ)
	if isBody && te.Item != nil {
		targetLoc = te.Item.WhoHas
	}
	if w.CrossesOcean(targetLoc, who) {
		e.Emit(who, model.EventSkill, "locate_ocean_blocked", "Something seems to block your magic.", nil)
		_ = chargeAura(ctx.Engine, ctx.Who, 1)
		return true, false
	}
	if !chargeAura(ctx.Engine, ctx.Who, aura) {
		return true, false
	}

	chance := 50
	switch aura {
	case 2:
		chance = 75
	case 3:
		chance = 90
	}
	if roll, err := w.System.RNG.Range(1, 100); err == nil && roll > chance {
		e.Emit(who, model.EventSkill, "locate_failed", "Character location failed.",
			map[string]any{"target": targ.Code(), "aura": aura})
		return true, false
	}

	prov := w.Province(targetLoc)
	if isBody {
		e.Emit(who, model.EventSkill, "locate_char",
			fmt.Sprintf("%s is at %s, in %s.", entityName(w, targ), entityName(w, targetLoc), entityName(w, prov)),
			map[string]any{"target": targ.Code(), "where": targetLoc.Code(), "province": prov.Code(), "body": true})
		return true, true
	}
	e.Emit(who, model.EventSkill, "locate_char",
		fmt.Sprintf("%s is in %s (%s).", entityName(w, targ), entityName(w, targetLoc), entityName(w, prov)),
		map[string]any{"target": targ.Code(), "where": targetLoc.Code(), "province": prov.Code()})
	return true, true
}

// --- Create magical barrier [2933] (olympia/scry.c:v_bar_loc, d_bar_loc) ---

func checkBarLoc(ctx *sim.Context, where id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	le, ok := w.Get(where)
	if !ok || le.Kind != model.KindLoc {
		e.Emit(who, model.EventSkill, "barrier_error", fmt.Sprintf("%s is not a location.", where), nil)
		return false
	}
	if inSafeNow(w, where) {
		e.Emit(who, model.EventSkill, "barrier_safe_haven", "Can't put a barrier around a safe haven.", nil)
		return false
	}
	if w.LocDepth(where) < model.DepthSubloc {
		e.Emit(who, model.EventSkill, "barrier_province", fmt.Sprintf("Can't put a barrier around %s.", where), nil)
		return false
	}
	if w.HasLocBarrier(where) {
		e.Emit(who, model.EventSkill, "barrier_exists", fmt.Sprintf("%s already has a barrier.", entityName(w, where)), nil)
		return false
	}
	if w.GetEffect(where, model.EffectInhibitBarrier, 0) > 0 {
		e.Emit(who, model.EventSkill, "barrier_inhibited",
			fmt.Sprintf("You cannot cast another barrier on %s.", entityName(w, where)), nil)
		return false
	}
	return true
}

func startBarLoc(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	where := w.CastWhere(who)
	if !checkBarLoc(ctx, where) {
		return 0, false
	}
	if w.CrossesOcean(where, who) {
		e.Emit(who, model.EventSkill, "barrier_ocean_blocked", "Something seems to block your magic.", nil)
		return 0, false
	}
	strength := max(1, min(4, parseIntArg(ctx.Args, 0, 1)))
	cost := strength * strength
	if !checkAura(ctx.Engine, ctx.Who, cost) {
		return 0, false
	}
	w.ResetCastWhere(who)
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataScryAura] = strength
	ctx.Cmd.Data[dataScryWhere] = int(where)
	return ctx.Cmd.Wait, true
}

func finishBarLoc(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	strength := max(1, min(4, ctx.Cmd.Data[dataScryAura]))
	where := id.EntityID(ctx.Cmd.Data[dataScryWhere])
	if !checkBarLoc(ctx, where) {
		return true, false
	}
	cost := strength * strength
	if !chargeAura(ctx.Engine, ctx.Who, cost) {
		return true, false
	}
	_ = w.AddEffect(where, model.Effect{Type: model.EffectMagicBarrier, Days: strength * 30, Data: 1})
	e.Emit(who, model.EventSkill, "barrier_created",
		fmt.Sprintf("Cast a %d strength barrier over %s.", strength, entityName(w, where)),
		map[string]any{"where": where.Code(), "strength": strength, "aura": cost, "days": strength * 30})
	return true, true
}

// --- Remove magical barrier [2934] (olympia/scry.c:v_unbar_loc, d_unbar_loc) ---

func resolveBarrierTarget(w *world.World, who, origin id.EntityID, arg string) (id.EntityID, bool) {
	if arg == "" || arg == "0" {
		return origin, true
	}
	exits := w.ExitsFromLoc(who, origin)
	if dir, err := model.ParseDirection(strings.ToLower(arg)); err == nil && dir != model.DirNone {
		for _, ex := range exits {
			if ex.Direction == dir && !ex.Hidden {
				return ex.Destination, true
			}
		}
	}
	if parsed, err := id.ParseBracketed(arg); err == nil {
		for _, ex := range exits {
			if (ex.Destination == parsed || ex.Road == parsed) && !ex.Hidden {
				return ex.Destination, true
			}
		}
	}
	return id.Zero, false
}

func startUnbarLoc(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if len(ctx.Args) < 1 {
		e.Emit(who, model.EventSkill, "unbar_error", "Specify direction (or 0 for current location).", nil)
		return 0, false
	}
	origin := w.CastWhere(who)
	where, ok := resolveBarrierTarget(w, who, origin, ctx.Args[0])
	if !ok {
		e.Emit(who, model.EventSkill, "unbar_error", fmt.Sprintf("No exit %s from %s.", ctx.Args[0], origin), nil)
		return 0, false
	}
	if w.CrossesOcean(where, who) {
		e.Emit(who, model.EventSkill, "unbar_ocean_blocked", "Something seems to block your magic.", nil)
		return 0, false
	}
	aura := max(1, min(4, parseIntArg(ctx.Args, 1, 1)))
	if !checkAura(ctx.Engine, ctx.Who, aura) {
		return 0, false
	}
	if !w.HasLocBarrier(where) {
		e.Emit(who, model.EventSkill, "unbar_none",
			fmt.Sprintf("There is no barrier over %s.", entityName(w, where)), nil)
		return 0, false
	}
	w.ResetCastWhere(who)
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataScryAura] = aura
	ctx.Cmd.Data[dataScryWhere] = int(where)
	return ctx.Cmd.Wait, true
}

func finishUnbarLoc(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	aura := max(1, min(4, ctx.Cmd.Data[dataScryAura]))
	where := id.EntityID(ctx.Cmd.Data[dataScryWhere])
	le, ok := w.Get(where)
	if !ok || le.Kind != model.KindLoc {
		e.Emit(who, model.EventSkill, "unbar_error", fmt.Sprintf("%s is not a location.", where), nil)
		return true, false
	}
	if !w.HasLocBarrier(where) {
		e.Emit(who, model.EventSkill, "unbar_none",
			fmt.Sprintf("There is no barrier over %s.", entityName(w, where)), nil)
		return true, false
	}
	if !chargeAura(ctx.Engine, ctx.Who, aura) {
		return true, false
	}
	chance := 10
	switch aura {
	case 2:
		chance = 25
	case 3:
		chance = 50
	case 4:
		chance = 75
	}
	if roll, err := w.System.RNG.Range(1, 100); err == nil && roll > chance {
		e.Emit(who, model.EventSkill, "unbar_failed", "Attempt to remove barrier fails.",
			map[string]any{"where": where.Code(), "aura": aura})
		return true, false
	}

	w.DeleteAllEffects(where, model.EffectMagicBarrier, 0)
	if le.Loc != nil && le.Loc.Barrier > 0 {
		le.Loc.Barrier = 0
	}
	// INTENT: olympia/scry.c:d_unbar_loc adds ef_inhibit_barrier for 4 days
	// instead of 4 months; doc/r.texi "Remove magical barrier [2934]" states
	// lingering effects prevent another barrier for four months (120 days).
	_ = w.AddEffect(where, model.Effect{Type: model.EffectInhibitBarrier, Days: inhibitBarrierDays, Data: 1})

	e.Emit(who, model.EventSkill, "barrier_removed",
		fmt.Sprintf("The barrier over %s has been removed.", entityName(w, where)),
		map[string]any{"where": where.Code()})
	for _, cid := range w.AllCharsIn(where) {
		if cid != who {
			e.Emit(cid, model.EventSkill, "barrier_dissipated",
				fmt.Sprintf("The barrier over %s has dissipated.", entityName(w, where)),
				map[string]any{"where": where.Code()})
		}
	}
	return true, true
}

// --- Farcasting [2937] (olympia/scry.c:v_proj_cast, d_proj_cast) ---

func startProjCast(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	toWhere := w.Subloc(who)
	if len(ctx.Args) >= 1 && ctx.Args[0] != "0" {
		parsed, ok := parseEntityArg(ctx.Args, 0)
		if !ok {
			e.Emit(who, model.EventSkill, "proj_cast_error",
				fmt.Sprintf("%s is not a location.", ctx.Args[0]), nil)
			return 0, false
		}
		toWhere = parsed
	}
	if !isLocOrShip(w, toWhere) {
		e.Emit(who, model.EventSkill, "proj_cast_error",
			fmt.Sprintf("%s is not a location.", toWhere), nil)
		return 0, false
	}
	if inSafeNow(w, toWhere) {
		e.Emit(who, model.EventSkill, "proj_cast_safe_haven",
			"Magic may not be projected to safe havens.", nil)
		return 0, false
	}
	currWhere := w.CastWhere(who)
	if w.CrossesOcean(currWhere, who) || w.CrossesOcean(toWhere, who) {
		e.Emit(who, model.EventSkill, "proj_cast_ocean_blocked",
			"Something seems to block your magic.", nil)
		return 0, false
	}
	aura := w.LOSProvinceDistance(currWhere, toWhere) + 1
	if curAura(e, who) < aura {
		e.Emit(who, model.EventSkill, "proj_cast_no_aura", "Not enough current aura.", nil)
		return 0, false
	}
	w.ResetCastWhere(who)
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataScryTarget] = int(toWhere)
	ctx.Cmd.Data[dataScryAura] = aura
	return ctx.Cmd.Wait, true
}

func finishProjCast(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	toWhere := id.EntityID(ctx.Cmd.Data[dataScryTarget])
	aura := ctx.Cmd.Data[dataScryAura]
	if !isLocOrShip(w, toWhere) {
		e.Emit(who, model.EventSkill, "proj_cast_error",
			fmt.Sprintf("%s is not a valid location.", toWhere), nil)
		return true, false
	}
	if w.CrossesOcean(toWhere, who) {
		e.Emit(who, model.EventSkill, "proj_cast_ocean_blocked",
			"Something seems to block your magic.", nil)
		return true, false
	}
	if !chargeAura(ctx.Engine, ctx.Who, aura) {
		return true, false
	}
	if w.Subloc(who) != toWhere && locShroud(w, w.Province(toWhere)) > 0 {
		e.Emit(who, model.EventSkill, "proj_cast_shrouded",
			fmt.Sprintf("%s is protected with a magical shroud. Spell fails.", entityName(w, toWhere)),
			map[string]any{"target": toWhere.Code()})
		return true, false
	}
	w.EnsureMagic(who).ProjectCast = toWhere
	e.Emit(who, model.EventSkill, "proj_cast",
		fmt.Sprintf("Next cast will be based from %s.", entityName(w, toWhere)),
		map[string]any{"target": toWhere.Code(), "aura": aura})
	return true, true
}

// --- Save farcast state [2938] & USE potion (olympia/scry.c:v_save_proj, d_save_proj, v_use_proj_cast) ---

func startSaveProj(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil || ch.Char.Magic == nil || !isLocOrShip(w, ch.Char.Magic.ProjectCast) {
		e.Emit(who, model.EventSkill, "save_proj_none", "No projected cast state is active.", nil)
		return 0, false
	}
	if !checkAura(ctx.Engine, ctx.Who, 3) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishSaveProj(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	m := w.EnsureMagic(who)
	if m == nil || !isLocOrShip(w, m.ProjectCast) {
		e.Emit(who, model.EventSkill, "save_proj_none", "No projected cast state is active.", nil)
		return true, false
	}
	if !chargeAura(ctx.Engine, ctx.Who, 3) {
		return true, false
	}
	pot, ok := newPotion(e, who, UseKeyProjCast)
	if !ok {
		return true, false
	}
	pe, _ := w.Get(pot)
	pe.Item.Magic.ProjectCast = m.ProjectCast
	savedLoc := m.ProjectCast
	m.ProjectCast = id.Zero
	e.Emit(who, model.EventSkill, "save_proj",
		fmt.Sprintf("Saved projected cast to %s in %s.", entityName(w, savedLoc), pe.Name),
		map[string]any{"item": pot.Code(), "target": savedLoc.Code()})
	return true, true
}

func useProjCastPotion(ctx *sim.Context, item id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	var target id.EntityID
	if ie, ok := w.Get(item); ok && ie.Item != nil && ie.Item.Magic != nil {
		target = ie.Item.Magic.ProjectCast
	}
	destroyPotion(w, who, item)
	if !isLocOrShip(w, target) || !isWizard(e, who) {
		e.Emit(who, model.EventSkill, "proj_cast_potion_none",
			fmt.Sprintf("%s drinks the potion... Nothing happens.", entityName(w, who)),
			map[string]any{"item": item.Code()})
		return 0, false
	}
	w.EnsureMagic(who).ProjectCast = target
	e.Emit(who, model.EventSkill, "proj_cast_restored",
		fmt.Sprintf("Project next cast to %s.", entityName(w, target)),
		map[string]any{"item": item.Code(), "target": target.Code()})
	return 0, true
}
