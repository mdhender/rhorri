// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"slices"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

const (
	dataStormID     = "storm_id"
	dataStormTarget = "storm_target"
	dataStormPiety  = "storm_piety"
	dataStormWhere  = "storm_where"
)

func stormPlaceDesc(w *world.World, who, where id.EntityID) string {
	if where == w.Province(who) {
		return "here"
	}
	return fmt.Sprintf("in %s", entityName(w, where))
}

func startSummonStorm(cookie id.EntityID) func(*sim.Context) (int, bool) {
	return func(ctx *sim.Context) (int, bool) {
		e, w, who := ctx.Engine, ctx.World, ctx.Who
		where := w.Province(w.CastWhere(who))
		if w.CrossesOcean(where, who) {
			e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
			return 0, false
		}
		pietyReq := max(3, parseIntArg(ctx.Args, 0, 3))
		if !sim.MayCookieNPC(ctx.Engine, ctx.Who, where, cookie) {
			return 0, false
		}
		if !hasPiety(e, who, pietyReq) {
			e.Emit(who, model.EventReligion, "prayer_no_piety", "You haven't the piety for that prayer.", nil)
			return 0, false
		}
		if ctx.Cmd.Data == nil {
			ctx.Cmd.Data = make(map[string]int)
		}
		ctx.Cmd.Data[dataStormPiety] = pietyReq
		ctx.Cmd.Data[dataStormWhere] = int(where)
		return ctx.Cmd.Wait, true
	}
}

func finishSummonStorm(cookie id.EntityID, sk model.Subkind) func(*sim.Context) (bool, bool) {
	return func(ctx *sim.Context) (bool, bool) {
		e, w, who := ctx.Engine, ctx.World, ctx.Who
		pietyReq := ctx.Cmd.Data[dataStormPiety]
		where := id.EntityID(ctx.Cmd.Data[dataStormWhere])

		// INTENT: olympia/storm.c:d_summon_fog checks may_cookie_npc against
		// subloc(who) instead of where = province(cast_where(who)), breaking
		// summoning from a sublocation or ship; check where consistently as
		// d_summon_rain and d_summon_wind do.
		if !sim.MayCookieNPC(ctx.Engine, ctx.Who, where, cookie) {
			return true, false
		}
		if w.CrossesOcean(where, who) {
			e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
			return true, false
		}
		if !usePiety(e, who, pietyReq) {
			e.Emit(who, model.EventReligion, "prayer_no_piety", "You haven't the piety for that prayer.", nil)
			return true, false
		}
		stormID := sim.DoCookieNPC(ctx.Engine, ctx.Who, where, cookie, where)
		if stormID == id.Zero {
			e.Emit(who, model.EventSkill, "storm_summon_failed", "Failed to summon a storm.", nil)
			return true, false
		}
		w.ResetCastWhere(who)
		if len(ctx.Args) > 1 && strings.TrimSpace(ctx.Args[1]) != "" {
			if se, ok := w.Get(stormID); ok {
				se.Name = strings.TrimSpace(ctx.Args[1])
			}
		}
		sim.NewStorm(e, stormID, sk, pietyReq*2, where)
		w.SetKnown(who, where)
		e.Emit(who, model.EventSkill, "storm_summoned",
			fmt.Sprintf("Summoned %s.", entityName(w, stormID)),
			map[string]any{"storm": stormID.Code(), "kind": sk.String(), "where": where.Code(), "strength": pietyReq * 2})
		return true, true
	}
}

// --- Direct storm [2039] (olympia/storm.c:v_direct_storm) ---

func startDirectStorm(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID, ok := parseEntityArg(ctx.Args, 0)
	if !ok || entity(e, stormID) == nil || entity(e, stormID).Kind != model.KindStorm || w.StormSummoner(stormID) != who {
		e.Emit(who, model.EventSkill, "storm_not_controlled",
			fmt.Sprintf("You don't control any storm %s.", stormID), nil)
		return 0, false
	}
	if len(ctx.Args) < 2 {
		e.Emit(who, model.EventSkill, "storm_bad_dir", "Must specify a direction or adjacent province.", nil)
		return 0, false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return 0, false
	}
	where := w.Subloc(stormID)
	exits := w.ExitsFromLocNSEW(who, where)
	dest, dir, ok := parseStormDir(w, exits, stormID, where, ctx.Args[1], e, who)
	if !ok {
		return 0, false
	}
	if w.LocDepth(dest) != model.DepthProvince {
		e.Emit(who, model.EventSkill, "storm_bad_dir",
			fmt.Sprintf("Can't direct storm to %s.", dest), nil)
		return 0, false
	}
	st, _ := w.Get(stormID)
	if st.Misc == nil {
		st.Misc = &model.Misc{}
	}
	st.Misc.StormMove = dest
	st.Misc.NPCDir = dir
	e.Emit(who, model.EventSkill, "storm_directed",
		fmt.Sprintf("%s will move to %s at month end.", entityName(w, stormID), entityName(w, dest)),
		map[string]any{"storm": stormID.Code(), "dest": dest.Code(), "dir": dir.String()})
	return ctx.Cmd.Wait, true
}

func parseStormDir(w *world.World, exits []world.ExitView, stormID, where id.EntityID, arg string, e *sim.Engine, who id.EntityID) (id.EntityID, model.Direction, bool) {
	if targ, err := id.Parse(arg); err == nil {
		if targ == where {
			e.Emit(who, model.EventSkill, "storm_already_there",
				fmt.Sprintf("%s is already in %s.", entityName(w, stormID), entityName(w, where)), nil)
			return id.Zero, 0, false
		}
		for _, ex := range exits {
			if ex.Destination == targ {
				return ex.Destination, ex.Direction, true
			}
		}
		e.Emit(who, model.EventSkill, "storm_bad_dir",
			fmt.Sprintf("No route from %s to %s.", entityName(w, where), arg), nil)
		return id.Zero, 0, false
	}
	dir, err := model.ParseDirection(strings.ToLower(arg))
	if err != nil || dir == model.DirNone {
		e.Emit(who, model.EventSkill, "storm_bad_dir",
			fmt.Sprintf("Unknown direction or destination '%s'.", arg), nil)
		return id.Zero, 0, false
	}
	if dir < model.DirNorth || dir > model.DirWest {
		e.Emit(who, model.EventSkill, "storm_bad_dir", "Direction must be N, S, E or W.", nil)
		return id.Zero, 0, false
	}
	for _, ex := range exits {
		if ex.Direction == dir {
			return ex.Destination, ex.Direction, true
		}
	}
	e.Emit(who, model.EventSkill, "storm_bad_dir",
		fmt.Sprintf("No %s route from %s.", dir, entityName(w, where)), nil)
	return id.Zero, 0, false
}

// --- Dissipate storm [2031] (olympia/storm.c:v_dissipate, d_dissipate) ---

func startDissipateStorm(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID, ok := parseEntityArg(ctx.Args, 0)
	if !ok || entity(e, stormID) == nil || entity(e, stormID).Kind != model.KindStorm || w.StormSummoner(stormID) != who {
		e.Emit(who, model.EventSkill, "storm_not_controlled",
			fmt.Sprintf("You don't control any storm %s.", stormID), nil)
		return 0, false
	}
	where := w.Province(w.CastWhere(who))
	if w.Subloc(stormID) != where {
		e.Emit(who, model.EventSkill, "storm_not_here",
			fmt.Sprintf("%s is not %s.", entityName(w, stormID), stormPlaceDesc(w, who, where)), nil)
		return 0, false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataStormID] = int(stormID)
	ctx.Cmd.Data[dataStormWhere] = int(where)
	return ctx.Cmd.Wait, true
}

func finishDissipateStorm(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID := id.EntityID(ctx.Cmd.Data[dataStormID])
	where := id.EntityID(ctx.Cmd.Data[dataStormWhere])
	st := entity(e, stormID)
	if st == nil || st.Kind != model.KindStorm || w.StormSummoner(stormID) != who {
		e.Emit(who, model.EventSkill, "storm_not_controlled",
			fmt.Sprintf("You don't control any storm %s.", stormID), nil)
		return true, false
	}
	if w.Subloc(stormID) != where {
		e.Emit(who, model.EventSkill, "storm_not_here",
			fmt.Sprintf("%s is not %s.", entityName(w, stormID), stormPlaceDesc(w, who, where)), nil)
		return true, false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return true, false
	}
	gain := w.StormStrength(stormID) / 2
	addPiety(e, who, gain, true)
	if st.Misc != nil {
		st.Misc.StormStrength = 0
	}
	sim.DissipateStorm(e, stormID, true)
	e.Emit(who, model.EventSkill, "storm_dissipated_by_caster",
		fmt.Sprintf("Current piety is now %d.", piety(e, who)),
		map[string]any{"storm": stormID.Code(), "piety_gained": gain, "piety": piety(e, who)})
	return true, true
}

// --- Renew storm strength [2032] (olympia/storm.c:v_renew_storm, d_renew_storm) ---

func startRenewStorm(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID, ok := parseEntityArg(ctx.Args, 0)
	if !ok || entity(e, stormID) == nil || entity(e, stormID).Kind != model.KindStorm {
		e.Emit(who, model.EventSkill, "storm_invalid",
			fmt.Sprintf("%s is not a storm.", stormID), nil)
		return 0, false
	}
	pietyReq := max(1, parseIntArg(ctx.Args, 1, 1))
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return 0, false
	}
	if !hasPiety(e, who, pietyReq) {
		e.Emit(who, model.EventReligion, "prayer_no_piety", "You haven't the piety for that prayer.", nil)
		return 0, false
	}
	where := w.Province(w.CastWhere(who))
	if w.Subloc(stormID) != where {
		e.Emit(who, model.EventSkill, "storm_not_here",
			fmt.Sprintf("%s is not %s.", entityName(w, stormID), stormPlaceDesc(w, who, where)), nil)
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataStormID] = int(stormID)
	ctx.Cmd.Data[dataStormPiety] = pietyReq
	ctx.Cmd.Data[dataStormWhere] = int(where)
	return ctx.Cmd.Wait, true
}

func finishRenewStorm(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID := id.EntityID(ctx.Cmd.Data[dataStormID])
	pietyReq := ctx.Cmd.Data[dataStormPiety]
	where := id.EntityID(ctx.Cmd.Data[dataStormWhere])
	st := entity(e, stormID)
	if st == nil || st.Kind != model.KindStorm {
		e.Emit(who, model.EventSkill, "storm_invalid",
			fmt.Sprintf("%s is not a storm.", stormID), nil)
		return true, false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return true, false
	}
	if w.Subloc(stormID) != where {
		e.Emit(who, model.EventSkill, "storm_not_here",
			fmt.Sprintf("%s is not %s.", entityName(w, stormID), stormPlaceDesc(w, who, where)), nil)
		return true, false
	}
	if !usePiety(e, who, pietyReq) {
		e.Emit(who, model.EventReligion, "prayer_no_piety", "You haven't the piety for that prayer.", nil)
		return true, false
	}
	if st.Misc == nil {
		st.Misc = &model.Misc{}
	}
	st.Misc.StormStrength += pietyReq * 2
	e.Emit(who, model.EventSkill, "storm_renewed",
		fmt.Sprintf("%s is now strength %d.", entityName(w, stormID), st.Misc.StormStrength),
		map[string]any{"storm": stormID.Code(), "strength": st.Misc.StormStrength})
	return true, true
}

// --- Seize control of storm [2034] (olympia/storm.c:v_seize_storm, d_seize_storm) ---

func startSeizeStorm(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID, ok := parseEntityArg(ctx.Args, 0)
	if !ok || entity(e, stormID) == nil || entity(e, stormID).Kind != model.KindStorm {
		e.Emit(who, model.EventSkill, "storm_invalid",
			fmt.Sprintf("%s isn't a storm.", stormID), nil)
		return 0, false
	}
	if w.StormSummoner(stormID) == who {
		e.Emit(who, model.EventSkill, "storm_already_owned",
			fmt.Sprintf("You already control %s.", entityName(w, stormID)), nil)
		return 0, false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return 0, false
	}
	where := w.Province(w.CastWhere(who))
	if w.Subloc(stormID) != where {
		e.Emit(who, model.EventSkill, "storm_not_here",
			fmt.Sprintf("%s is not %s.", entityName(w, stormID), stormPlaceDesc(w, who, where)), nil)
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataStormID] = int(stormID)
	ctx.Cmd.Data[dataStormWhere] = int(where)
	return ctx.Cmd.Wait, true
}

func finishSeizeStorm(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID := id.EntityID(ctx.Cmd.Data[dataStormID])
	where := id.EntityID(ctx.Cmd.Data[dataStormWhere])
	st := entity(e, stormID)
	if st == nil || st.Kind != model.KindStorm {
		e.Emit(who, model.EventSkill, "storm_invalid",
			fmt.Sprintf("%s isn't a storm.", stormID), nil)
		return true, false
	}
	owner := w.StormSummoner(stormID)
	if owner == who {
		e.Emit(who, model.EventSkill, "storm_already_owned",
			fmt.Sprintf("You already control %s.", entityName(w, stormID)), nil)
		return true, false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return true, false
	}
	if w.Subloc(stormID) != where {
		e.Emit(who, model.EventSkill, "storm_not_here",
			fmt.Sprintf("%s is not %s.", entityName(w, stormID), stormPlaceDesc(w, who, where)), nil)
		return true, false
	}
	if st.Misc == nil {
		st.Misc = &model.Misc{}
	}
	st.Misc.SummonedBy = who
	w.SetKnown(who, where)
	msg := fmt.Sprintf("%s seized control of %s!", entityName(w, who), entityName(w, stormID))
	data := map[string]any{"storm": stormID.Code(), "seizer": who.Code()}
	e.Emit(who, model.EventSkill, "storm_seized", msg, data)
	if owner != id.Zero {
		e.Emit(owner, model.EventSkill, "storm_seized", msg, data)
	}
	return true, true
}

// --- Storm Fury / Lightning [2033] (olympia/storm.c:v_lightning, d_lightning) ---

func checkLightning(ctx *sim.Context, stormID, target id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	st := entity(e, stormID)
	if st == nil || st.Kind != model.KindStorm || w.StormSummoner(stormID) != who {
		e.Emit(who, model.EventSkill, "storm_not_controlled",
			fmt.Sprintf("You don't control any storm %s.", stormID), nil)
		return false
	}
	if st.Subkind != model.SubRain {
		e.Emit(who, model.EventSkill, "storm_wrong_kind",
			fmt.Sprintf("%s is not a rain storm.", entityName(w, stormID)), nil)
		return false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return false
	}
	te := entity(e, target)
	if te == nil || (te.Kind != model.KindChar && !isLocOrShip(w, target)) {
		e.Emit(who, model.EventSkill, "storm_bad_target",
			fmt.Sprintf("%s is not a valid target.", target), nil)
		return false
	}
	if isLocOrShip(w, target) && w.LocDepth(target) != model.DepthBuild {
		e.Emit(who, model.EventSkill, "storm_bad_target",
			fmt.Sprintf("%s is not a valid target.", target), nil)
		return false
	}
	where := w.Subloc(stormID)
	if w.Subloc(target) != where {
		e.Emit(who, model.EventSkill, "storm_target_away",
			fmt.Sprintf("Target %s isn't in the same place as the storm.", target), nil)
		return false
	}
	if inSafeNow(w, target) {
		e.Emit(who, model.EventSkill, "storm_safe_haven", "Not allowed in a safe haven.", nil)
		return false
	}
	return true
}

func startLightning(ctx *sim.Context) (int, bool) {
	stormID, _ := parseEntityArg(ctx.Args, 0)
	target, _ := parseEntityArg(ctx.Args, 1)
	if !checkLightning(ctx, stormID, target) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataStormID] = int(stormID)
	ctx.Cmd.Data[dataStormTarget] = int(target)
	ctx.Cmd.Data[dataStormPiety] = parseIntArg(ctx.Args, 2, 0)
	return ctx.Cmd.Wait, true
}

func finishLightning(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID := id.EntityID(ctx.Cmd.Data[dataStormID])
	target := id.EntityID(ctx.Cmd.Data[dataStormTarget])
	if !checkLightning(ctx, stormID, target) {
		return true, false
	}
	st := entity(e, stormID)
	where := w.Subloc(stormID)
	str := ctx.Cmd.Data[dataStormPiety]
	if str <= 0 || str > st.Misc.StormStrength {
		str = st.Misc.StormStrength
	}
	st.Misc.StormStrength -= str

	e.Emit(who, model.EventSkill, "lightning_cast",
		fmt.Sprintf("%s strikes %s with a lightning bolt!", entityName(w, stormID), entityName(w, target)),
		map[string]any{"storm": stormID.Code(), "target": target.Code(), "strength": str})

	data := map[string]any{"storm": stormID.Code(), "target": target.Code(), "strength": str}
	if isLocOrShip(w, target) {
		if sim.HasEresPriestInStack(w, target) {
			msg := fmt.Sprintf("Lightning narrowly misses %s!", entityName(w, target))
			e.Emit(where, model.EventSkill, "lightning_eres_protected", msg, data)
			e.Emit(target, model.EventSkill, "lightning_eres_protected", msg, data)
		} else {
			msg := fmt.Sprintf("%s was struck by lightning!", entityName(w, target))
			e.Emit(where, model.EventSkill, "lightning_hit", msg, data)
			e.Emit(target, model.EventSkill, "lightning_hit", msg, data)
			e.AddStructureDamage(target, str)
		}
	} else {
		if priestOf(e, target) == SkillEres {
			msg := fmt.Sprintf("Lightning strikes %s but does no harm!", entityName(w, target))
			e.Emit(where, model.EventSkill, "lightning_eres_protected", msg, data)
			e.Emit(target, model.EventSkill, "lightning_eres_protected", msg, data)
		} else {
			msg := fmt.Sprintf("%s was struck by lightning!", entityName(w, target))
			e.Emit(where, model.EventSkill, "lightning_hit", msg, data)
			e.Emit(target, model.EventSkill, "lightning_hit", msg, data)
			e.AddCharDamage(target, str, id.Zero)
		}
	}

	if st.Misc.StormStrength <= 0 {
		sim.DissipateStorm(e, stormID, true)
	}
	return true, true
}

// --- Fierce wind [2030] (olympia/storm.c:v_fierce_wind, d_fierce_wind) ---
//
// INTENT: olympia/storm.c:v_fierce_wind/d_fierce_wind has four bugs:
// (1) v_fierce_wind requires sub_wind while d_fierce_wind requires sub_rain,
// so the prayer can never succeed; (2) d_fierce_wind clamps with
// `if (p->storm_str > aura) aura = p->storm_str` (backwards, always draining
// the entire storm); (3) v_fierce_wind/d_fierce_wind require and consume a
// holy plant and spend piety a second time on top of d_use, contradicting
// skills.json (flags: 2, piety: 1) and doc/r.texi "Fierce wind [2030]" (holy
// symbol only, 1 piety); (4) safe haven check is omitted. Follow doc/r.texi:
// require a SubWind storm, clamp strength to [1..storm_str], check safe haven,
// and let checkReligionUse/spendReligionUse enforce the holy symbol and 1 piety.

func checkFierceWind(ctx *sim.Context, stormID, target id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	st := entity(e, stormID)
	if st == nil || st.Kind != model.KindStorm || w.StormSummoner(stormID) != who {
		e.Emit(who, model.EventSkill, "storm_not_controlled",
			fmt.Sprintf("You don't control any storm %s.", stormID), nil)
		return false
	}
	if st.Subkind != model.SubWind {
		e.Emit(who, model.EventSkill, "storm_wrong_kind",
			fmt.Sprintf("%s is not a wind storm.", entityName(w, stormID)), nil)
		return false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return false
	}
	if !isLocOrShip(w, target) || w.LocDepth(target) != model.DepthBuild {
		e.Emit(who, model.EventSkill, "storm_bad_target",
			fmt.Sprintf("%s is not a valid target.", target), nil)
		return false
	}
	if w.Subloc(target) != w.Subloc(stormID) {
		e.Emit(who, model.EventSkill, "storm_target_away",
			fmt.Sprintf("Target %s isn't in the same place as the storm.", target), nil)
		return false
	}
	if inSafeNow(w, target) {
		e.Emit(who, model.EventSkill, "storm_safe_haven", "Not allowed in a safe haven.", nil)
		return false
	}
	return true
}

func startFierceWind(ctx *sim.Context) (int, bool) {
	stormID, _ := parseEntityArg(ctx.Args, 0)
	target, _ := parseEntityArg(ctx.Args, 1)
	if !checkFierceWind(ctx, stormID, target) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataStormID] = int(stormID)
	ctx.Cmd.Data[dataStormTarget] = int(target)
	ctx.Cmd.Data[dataStormPiety] = parseIntArg(ctx.Args, 2, 0)
	return ctx.Cmd.Wait, true
}

func finishFierceWind(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID := id.EntityID(ctx.Cmd.Data[dataStormID])
	target := id.EntityID(ctx.Cmd.Data[dataStormTarget])
	if !checkFierceWind(ctx, stormID, target) {
		return true, false
	}
	st := entity(e, stormID)
	where := w.Subloc(stormID)
	str := ctx.Cmd.Data[dataStormPiety]
	if str <= 0 || str > st.Misc.StormStrength {
		str = st.Misc.StormStrength
	}
	st.Misc.StormStrength -= str

	data := map[string]any{"storm": stormID.Code(), "target": target.Code(), "strength": str}
	if sim.HasEresPriestInStack(w, target) {
		msg := fmt.Sprintf("A fierce wind blows around %s but does no harm!", entityName(w, target))
		e.Emit(where, model.EventSkill, "fierce_wind_eres_protected", msg, data)
		e.Emit(target, model.EventSkill, "fierce_wind_eres_protected", msg, data)
		e.Emit(who, model.EventSkill, "fierce_wind_eres_protected", msg, data)
	} else {
		msg := fmt.Sprintf("%s is buffeted by a fierce wind!", entityName(w, target))
		e.Emit(where, model.EventSkill, "fierce_wind_hit", msg, data)
		e.Emit(target, model.EventSkill, "fierce_wind_hit", msg, data)
		e.Emit(who, model.EventSkill, "fierce_wind_hit", msg, data)
		e.AddStructureDamage(target, str)
	}

	if st.Misc.StormStrength <= 0 {
		sim.DissipateStorm(e, stormID, true)
	}
	return true, true
}

// --- Fog of death [2035] (olympia/storm.c:v_death_fog, d_death_fog) ---

func checkDeathFog(ctx *sim.Context, stormID, target id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	st := entity(e, stormID)
	if st == nil || st.Kind != model.KindStorm || w.StormSummoner(stormID) != who {
		e.Emit(who, model.EventSkill, "storm_not_controlled",
			fmt.Sprintf("You don't control any storm %s.", stormID), nil)
		return false
	}
	if st.Subkind != model.SubFog {
		e.Emit(who, model.EventSkill, "storm_wrong_kind",
			fmt.Sprintf("%s is not a fog.", entityName(w, stormID)), nil)
		return false
	}
	if w.CrossesOcean(stormID, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your prayer.", nil)
		return false
	}
	te := entity(e, target)
	if te == nil || te.Kind != model.KindChar {
		e.Emit(who, model.EventSkill, "storm_bad_target",
			fmt.Sprintf("%s is not a valid target.", target), nil)
		return false
	}
	if inSafeNow(w, target) {
		e.Emit(who, model.EventSkill, "storm_safe_haven", "Not allowed in a safe haven.", nil)
		return false
	}
	if w.Subloc(target) != w.Subloc(stormID) {
		e.Emit(who, model.EventSkill, "storm_target_away",
			fmt.Sprintf("Target %s isn't in the same place as the fog.", target), nil)
		return false
	}
	return true
}

func startDeathFog(ctx *sim.Context) (int, bool) {
	stormID, _ := parseEntityArg(ctx.Args, 0)
	target, _ := parseEntityArg(ctx.Args, 1)
	if !checkDeathFog(ctx, stormID, target) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataStormID] = int(stormID)
	ctx.Cmd.Data[dataStormTarget] = int(target)
	ctx.Cmd.Data[dataStormPiety] = parseIntArg(ctx.Args, 2, 0)
	return ctx.Cmd.Wait, true
}

func fogExcuse(w *world.World) string {
	roll, _ := w.System.RNG.Range(1, 3)
	switch roll {
	case 1:
		return "wandered off in the fog and were lost."
	case 2:
		return "choked to death in the poisonous fog."
	default:
		return "disappeared in the fog."
	}
}

func finishDeathFog(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID := id.EntityID(ctx.Cmd.Data[dataStormID])
	target := id.EntityID(ctx.Cmd.Data[dataStormTarget])
	if !checkDeathFog(ctx, stormID, target) {
		return true, false
	}
	st := entity(e, stormID)

	// INTENT: olympia/storm.c:d_death_fog has two bugs: (1) omitting the
	// optional strength argument leaves aura == 0 so min(0, storm_str) kills
	// nothing, contradicting doc/r.texi "Fog of death [2035]" ("If piety is
	// not given, all of the remaining strength of the storm will be used");
	// (2) aura is never decremented inside loop_inv, allowing a single cast
	// to kill up to aura men of every vulnerable unit type and exceed
	// storm_str. Default 0 to storm_str and decrement remaining budget.
	rem := ctx.Cmd.Data[dataStormPiety]
	if rem <= 0 || rem > st.Misc.StormStrength {
		rem = st.Misc.StormStrength
	}

	te := entity(e, target)
	killed := 0
	for _, entry := range slices.Clone(te.Items) {
		if rem < 1 {
			break
		}
		def := e.ItemDef(entry.Item)
		if def == nil || def.Attack <= 0 || def.Attack+def.Defense+def.Missile >= 25 {
			continue
		}
		have := w.HasItem(target, entry.Item)
		if have < 1 {
			continue
		}
		amt := min(have, rem)
		w.SubItem(target, entry.Item, amt)
		e.Emit(target, model.EventSkill, "death_fog_losses",
			fmt.Sprintf("%d %s %s", amt, e.ItemName(entry.Item), fogExcuse(w)),
			map[string]any{"item": entry.Item.Code(), "qty": amt})
		killed += amt
		rem -= amt
	}

	if killed == 0 {
		e.Emit(who, model.EventSkill, "death_fog_no_victims",
			fmt.Sprintf("%s has no vulnerable men.", entityName(w, target)), nil)
		return true, false
	}
	e.Emit(who, model.EventSkill, "death_fog_killed",
		fmt.Sprintf("Killed %d men of %s.", killed, entityName(w, target)),
		map[string]any{"storm": stormID.Code(), "target": target.Code(), "killed": killed})
	st.Misc.StormStrength -= killed
	if st.Misc.StormStrength <= 0 {
		sim.DissipateStorm(e, stormID, true)
	}
	return true, true
}

// --- Banish undead / corpses [2939] (olympia/storm.c:v_banish_corpses, d_banish_corpses) ---

func checkBanishCorpsesTarget(ctx *sim.Context, target id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if target == id.Zero || entity(e, target) == nil {
		e.Emit(who, model.EventSkill, "banish_corpses_none", "There are no corpses here.", nil)
		return 0, false
	}
	// INTENT: olympia/storm.c:v_banish_corpses/d_banish_corpses omits a
	// locality check even though it reports "There are no corpses here." and
	// broadcasts the banishment to province(who); require target to be in
	// the caster's province (or farcast province).
	where := w.Province(w.CastWhere(who))
	if w.Province(target) != where {
		e.Emit(who, model.EventSkill, "banish_corpses_none", "There are no corpses here.", nil)
		return 0, false
	}
	sum := w.HasItem(target, ItemCorpse)
	if sum == 0 {
		e.Emit(who, model.EventSkill, "banish_corpses_none", "There are no corpses here.", nil)
		return 0, false
	}
	return sum, true
}

func startBanishCorpses(ctx *sim.Context) (int, bool) {
	target, _ := parseEntityArg(ctx.Args, 0)
	if _, ok := checkBanishCorpsesTarget(ctx, target); !ok {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataStormTarget] = int(target)
	ctx.Cmd.Data[dataStormPiety] = parseIntArg(ctx.Args, 1, 0)
	return ctx.Cmd.Wait, true
}

func finishBanishCorpses(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := id.EntityID(ctx.Cmd.Data[dataStormTarget])
	maxSpend := ctx.Cmd.Data[dataStormPiety]
	sum, ok := checkBanishCorpsesTarget(ctx, target)
	if !ok {
		return true, false
	}

	isPr := priestOf(e, who) != id.Zero
	avail := curAura(e, who)
	if isPr {
		avail = piety(e, who)
	}
	if avail == 0 {
		e.Emit(who, model.EventSkill, "banish_corpses_no_power",
			"You lack the strength to challenge the undead.", nil)
		return true, false
	}
	if avail < sum {
		sum = avail
	}
	if maxSpend > 0 && sum > maxSpend {
		sum = maxSpend
	}
	if isPr {
		_ = usePiety(e, who, sum)
	} else {
		_ = chargeAura(e, who, sum)
	}
	w.ResetCastWhere(who)
	w.SubItem(target, ItemCorpse, sum)

	data := map[string]any{"target": target.Code(), "banished": sum}
	e.Emit(who, model.EventSkill, "banish_corpses",
		fmt.Sprintf("Banished %d corpses.", sum), data)
	e.Emit(w.Province(who), model.EventSkill, "banish_corpses_notice",
		fmt.Sprintf("%s banished %d corpses!", entityName(w, who), sum), data)
	e.Emit(target, model.EventSkill, "banish_corpses_target",
		fmt.Sprintf("%s banished our corpses!", entityName(w, who)), data)
	return true, true
}

// --- GM-optional LIST-STORMS (olympia/storm.c:1080-1140, #if 0 -> AllowListStorms) ---

func cmdListStormsStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !w.System.AllowListStorms {
		e.Emit(who, model.EventOrder, "list_storms_disabled",
			"LIST-STORMS is not enabled in this game.", nil)
		return 0, false
	}
	if !hasPiety(e, who, 1) {
		e.Emit(who, model.EventReligion, "prayer_no_piety",
			"You haven't the piety for that prayer.", nil)
		return 0, false
	}
	return 1, true
}

func cmdListStormsFinish(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !usePiety(e, who, 1) {
		e.Emit(who, model.EventReligion, "prayer_no_piety",
			"You haven't the piety for that prayer.", nil)
		return true, false
	}
	where := w.Province(w.ResetCastWhere(who))
	if w.CrossesOcean(where, who) {
		e.Emit(who, model.EventSkill, "storm_ocean_blocked", "Something seems to block your magic.", nil)
		return true, false
	}
	var found []string
	if pe, ok := w.Get(where); ok {
		for _, cid := range pe.Here {
			if ce, ok := w.Get(cid); ok && ce.Kind == model.KindStorm {
				found = append(found, fmt.Sprintf("%s (%s, strength %d)", ce.Name, ce.Subkind, w.StormStrength(cid)))
			}
		}
	}
	if len(found) == 0 {
		e.Emit(who, model.EventSkill, "list_storms_none",
			fmt.Sprintf("There are no storms %s.", stormPlaceDesc(w, who, where)),
			map[string]any{"where": where.Code()})
		return true, true
	}
	e.Emit(who, model.EventSkill, "list_storms",
		fmt.Sprintf("Storms %s: %s", stormPlaceDesc(w, who, where), strings.Join(found, "; ")),
		map[string]any{"where": where.Code(), "count": len(found)})
	return true, true
}

// --- GM-optional BIND <storm> (olympia/storm.c:18-85, #if 0 -> AllowBindStorm) ---

func cmdBindStormStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !w.System.AllowBindStorm {
		e.Emit(who, model.EventOrder, "bind_storm_disabled",
			"Binding storms to ships is not enabled in this game.", nil)
		return 0, false
	}
	stormID, ok := parseEntityArg(ctx.Args, 0)
	if !ok || entity(e, stormID) == nil || entity(e, stormID).Kind != model.KindStorm || w.StormSummoner(stormID) != who {
		e.Emit(who, model.EventSkill, "storm_not_controlled",
			fmt.Sprintf("%s doesn't control any storm %s.", entityName(w, who), stormID), nil)
		return 0, false
	}
	shipID := w.Subloc(who)
	if !w.IsShip(shipID) {
		e.Emit(who, model.EventSkill, "bind_not_on_ship",
			fmt.Sprintf("%s must be on a ship to bind the storm to.", entityName(w, who)), nil)
		return 0, false
	}
	if !hasPiety(e, who, 3) {
		e.Emit(who, model.EventReligion, "prayer_no_piety",
			"You haven't the piety for that prayer.", nil)
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataStormID] = int(stormID)
	return 7, true
}

func cmdBindStormFinish(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	stormID := id.EntityID(ctx.Cmd.Data[dataStormID])
	st := entity(e, stormID)
	if st == nil || st.Kind != model.KindStorm || w.StormSummoner(stormID) != who {
		e.Emit(who, model.EventSkill, "storm_not_controlled",
			fmt.Sprintf("%s doesn't control storm %s anymore.", entityName(w, who), stormID), nil)
		return true, false
	}
	shipID := w.Subloc(who)
	if !w.IsShip(shipID) {
		e.Emit(who, model.EventSkill, "bind_not_on_ship",
			fmt.Sprintf("%s is no longer on a ship.", entityName(w, who)), nil)
		return true, false
	}
	if !usePiety(e, who, 3) {
		e.Emit(who, model.EventReligion, "prayer_no_piety",
			"You haven't the piety for that prayer.", nil)
		return true, false
	}
	if st.Misc == nil {
		st.Misc = &model.Misc{}
	}
	// INTENT: olympia/storm.c:78 writes `p_misc(storm)->bind_storm = storm;`
	// instead of `= ship`, so the storm pointed to itself instead of the ship.
	st.Misc.BindStorm = shipID
	e.Emit(who, model.EventSkill, "storm_bound",
		fmt.Sprintf("Bound %s to %s.", entityName(w, stormID), entityName(w, shipID)),
		map[string]any{"storm": stormID.Code(), "ship": shipID.Code()})
	return true, true
}
