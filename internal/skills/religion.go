// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"cmp"
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Monthly piety awards by follower rank (options.top_piety, middle_piety,
// bottom_piety defaults in olympia/io.c; doc/r.texi "Piety").
const (
	topPiety    = 12
	middlePiety = 6
	bottomPiety = 3
)

// piety returns who's current piety.
func piety(e *sim.Engine, who id.EntityID) int {
	if ent, ok := e.World.Get(who); ok && ent.Char != nil && ent.Char.Religion != nil {
		return ent.Char.Religion.Piety
	}
	return 0
}

// hasPiety reports whether who is a priest with at least amount piety
// (olympia/relig.c:has_piety).
func hasPiety(e *sim.Engine, who id.EntityID, amount int) bool {
	return priestOf(e, who) != id.Zero && piety(e, who) >= amount
}

// addPiety grants a priest amount piety. With useLimit, a priest already at
// his game's limit of piety per follower gains nothing
// (olympia/relig.c:add_piety).
func addPiety(e *sim.Engine, who id.EntityID, amount int, useLimit bool) {
	w := e.World
	religion := priestOf(e, who)
	ent, ok := w.Get(who)
	if religion == id.Zero || !ok || ent.Char == nil {
		return
	}
	if ent.Char.Religion == nil {
		ent.Char.Religion = &model.CharReligion{}
	}
	rel := ent.Char.Religion
	if useLimit && w.System.PietyLimit > 0 && w.System.HeadPriestPietyLimit > 0 {
		limit := w.System.PietyLimit * len(rel.Followers)
		if c := w.ClergyOf(religion); c != nil && c.HighPriest == who {
			limit = w.System.HeadPriestPietyLimit * len(rel.Followers)
		}
		if rel.Piety >= limit {
			return
		}
	}
	rel.Piety += amount
}

// usePiety spends amount of a priest's piety if he has it all
// (olympia/relig.c:use_piety).
func usePiety(e *sim.Engine, who id.EntityID, amount int) bool {
	if !hasPiety(e, who, amount) {
		return false
	}
	if amount > 0 {
		ent, _ := e.World.Get(who)
		ent.Char.Religion.Piety -= amount
	}
	return true
}

// hasHolySymbol reports whether a priest carries a holy symbol of his own
// religion (olympia/relig.c:has_holy_symbol).
func hasHolySymbol(e *sim.Engine, who id.EntityID) bool {
	religion := priestOf(e, who)
	ent, ok := e.World.Get(who)
	if religion == id.Zero || !ok {
		return false
	}
	for _, it := range ent.Items {
		ie := entity(e, it.Item)
		if ie != nil && ie.Subkind == model.SubHolySymbol && ie.Item != nil && ie.Item.Magic != nil && ie.Item.Magic.Religion == religion {
			return true
		}
	}
	return false
}

// holyPlant returns the holy plant of who's religion, or id.Zero
// (holy_plant in olympia/oly.h).
func holyPlant(e *sim.Engine, who id.EntityID) id.EntityID {
	if rel := religionDef(e, priestOf(e, who)); rel != nil {
		return rel.Plant
	}
	return id.Zero
}

// hasHolyPlant reports whether a priest carries his god's holy plant
// (olympia/relig.c:has_holy_plant).
func hasHolyPlant(e *sim.Engine, who id.EntityID) bool {
	plant := holyPlant(e, who)
	return plant != id.Zero && e.World.HasItem(who, plant) > 0
}

// locHidden reports whether a location is hidden (olympia/u.c:loc_hidden).
func locHidden(e *sim.Engine, where id.EntityID) bool {
	ent, ok := e.World.Get(where)
	return ok && ent.Loc != nil && ent.Loc.Hidden
}

// subkindOf returns the subkind of an entity, or SubNone.
func subkindOf(e *sim.Engine, eid id.EntityID) model.Subkind {
	if ent, ok := e.World.Get(eid); ok {
		return ent.Subkind
	}
	return model.SubNone
}

// isHolyTerrain reports whether where is holy to who's god: hidden places
// for Domingo, provinces beside the sea for Eres, and otherwise a province,
// enclosing location, or location of the god's terrain
// (olympia/relig.c:is_holy_terrain).
func isHolyTerrain(e *sim.Engine, who, where id.EntityID) bool {
	w := e.World
	religion := priestOf(e, who)
	rel := religionDef(e, religion)
	if rel == nil {
		return false
	}
	if religion == SkillDomingo {
		return locHidden(e, where)
	}
	prov := w.Province(where)
	if rel.Terrain == model.SubOcean {
		pe, ok := w.Get(prov)
		return ok && pe.Loc != nil && pe.Loc.DistFromSea == 1
	}
	parent := id.Zero
	if ent, ok := w.Get(where); ok {
		parent = ent.Where
	}
	return rel.Terrain == subkindOf(e, prov) || rel.Terrain == subkindOf(e, parent) || rel.Terrain == subkindOf(e, where)
}

// checkReligionUse applies the gates every prayer passes before it starts
// and again before it completes: no prayers in safe havens, only a priest
// of the right god (any priest for Basic Religion), and enough piety plus
// a holy symbol or plant when the prayer needs one
// (olympia/use.c:v_use, d_use).
func checkReligionUse(e *sim.Engine, who, sk id.EntityID, def *model.Skill) bool {
	fail := func(code, msg string) bool {
		e.Emit(who, model.EventReligion, code, msg, nil)
		return false
	}
	if inSafeNow(e.World, who) {
		return fail("prayer_safe_haven", "The gods cannot answer prayers in safe havens.")
	}
	if school := skillSchool(e, sk); school != SkillBasicReligion && priestOf(e, who) != school {
		god := e.World.SkillName(school)
		if rel := religionDef(e, school); rel != nil {
			god = rel.GodName
		}
		return fail("prayer_wrong_god", fmt.Sprintf("You must be a priest of %s to use that prayer.", god))
	}
	if !hasPiety(e, who, def.Piety) {
		return fail("prayer_no_piety", "You don't have the piety required to use that prayer.")
	}
	if def.Flags&model.FlagReqHolySymbol != 0 && !hasHolySymbol(e, who) {
		return fail("prayer_no_symbol", "You must have a holy symbol to use that prayer.")
	}
	if def.Flags&model.FlagReqHolyPlant != 0 && !hasHolyPlant(e, who) {
		return fail("prayer_no_plant", "You must have a holy plant to use that prayer.")
	}
	return true
}

// spendReligionUse uses up a completed prayer's holy plant and piety
// (olympia/use.c:d_use).
func spendReligionUse(e *sim.Engine, who id.EntityID, def *model.Skill) {
	if def.Flags&model.FlagReqHolyPlant != 0 {
		plant := holyPlant(e, who)
		e.World.SubItem(who, plant, 1)
		e.Emit(who, model.EventReligion, "prayer_used_plant", fmt.Sprintf("Used one %s.", e.ItemName(plant)), nil)
	}
	if def.Piety > 0 && usePiety(e, who, def.Piety) {
		e.Emit(who, model.EventReligion, "prayer_used_piety", fmt.Sprintf("Used %d piety.", def.Piety),
			map[string]any{"piety": def.Piety})
	}
}

// religionFail reports a failed prayer check.
func religionFail(ctx *sim.Context, code, msg string) bool {
	ctx.Engine.Emit(ctx.Who, model.EventReligion, code, msg, nil)
	return false
}

// inOwnTemple reports whether who stands in a temple of his own god,
// naming the task in the refusal.
func inOwnTemple(ctx *sim.Context, task string) bool {
	religion := priestOf(ctx.Engine, ctx.Who)
	if religion == id.Zero || ctx.World.TempleReligion(ctx.World.Subloc(ctx.Who)) != religion {
		return religionFail(ctx, "prayer_needs_temple", fmt.Sprintf("You must be in a temple to %s.", task))
	}
	return true
}

// targetArg parses the prayer's first argument into ctx.Cmd.Target.
func targetArg(ctx *sim.Context, what string) (id.EntityID, bool) {
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || target == id.Zero {
		return id.Zero, religionFail(ctx, "prayer_no_target", fmt.Sprintf("Must specify %s.", what))
	}
	ctx.Cmd.Target = target
	return target, true
}

// --- DEDICATE <priest> (olympia/c2.c:v_dedicate, d_dedicate) ---

func checkDedicate(ctx *sim.Context, priest id.EntityID, start bool) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if priestOf(e, who) != id.Zero {
		return religionFail(ctx, "dedicate_priest", "Priests are already dedicated to the church.")
	}
	if start && isWizard(e, who) {
		return religionFail(ctx, "dedicate_wizard", "Wizards may not dedicate themselves to the church.")
	}
	if p := followedPriest(w, who); p != id.Zero {
		return religionFail(ctx, "dedicate_already", fmt.Sprintf("You are already dedicated to %s.", p))
	}
	if priestOf(e, priest) == id.Zero || w.Subloc(priest) != w.Subloc(who) {
		return religionFail(ctx, "dedicate_no_priest", "You must be with a priest to dedicate yourself.")
	}
	return true
}

func cmdDedicateStart(ctx *sim.Context) (int, bool) {
	priest, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !checkDedicate(ctx, priest, true) {
		if !ok {
			religionFail(ctx, "dedicate_no_priest", "You must be with a priest to dedicate yourself.")
		}
		return 0, false
	}
	ctx.Cmd.Target = priest
	return 7, true
}

func cmdDedicateFinish(ctx *sim.Context) (bool, bool) {
	e, w, who, priest := ctx.Engine, ctx.World, ctx.Who, ctx.Cmd.Target
	if !checkDedicate(ctx, priest, false) {
		return true, false
	}
	ch, _ := w.Get(who)
	pe, _ := w.Get(priest)
	if ch.Char.Religion == nil {
		ch.Char.Religion = &model.CharReligion{}
	}
	if pe.Char.Religion == nil {
		pe.Char.Religion = &model.CharReligion{}
	}
	ch.Char.Religion.Priest = priest
	pe.Char.Religion.Followers = append(pe.Char.Religion.Followers, who)
	e.Emit(who, model.EventReligion, "dedicated",
		fmt.Sprintf("You are now dedicated to %s of %s.", priest, w.SkillName(priestOf(e, priest))),
		map[string]any{"priest": priest.Code()})
	e.EmitTarget(priest, who, model.EventReligion, "follower_gained",
		fmt.Sprintf("%s has dedicated himself to you.", who), nil)
	return true, true
}

// --- Devotional Prayer [3505] (olympia/relig.c:v_prep_ritual, d_prep_ritual) ---

func startPray(ctx *sim.Context) (int, bool) {
	if !inOwnTemple(ctx, "pray") {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishPray(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	chance := hinderMedChance(w, who)
	if ch, ok := w.Get(who); ok && ch.Char.Magic != nil {
		ch.Char.Magic.HinderMeditation = 0
	}
	if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= chance {
		religionFail(ctx, "pray_hindered", "Disturbing images and unquiet thoughts ruin your concentration, and your prayer fails.")
		return true, false
	}
	addPiety(e, who, 2, false)
	god := ""
	if rel := religionDef(e, priestOf(e, who)); rel != nil {
		god = rel.GodName
	}
	e.Emit(who, model.EventReligion, "pray_done", fmt.Sprintf("Your devotions have been noted by %s.", god),
		map[string]any{"piety": piety(e, who)})
	return true, true
}

// --- Heal [3501] (olympia/relig.c:v_heal, d_heal) ---

func checkHeal(ctx *sim.Context, target id.EntityID) bool {
	if !checkCharHere(ctx, target) {
		return false
	}
	te, _ := ctx.World.Get(target)
	if te.Char == nil || !te.Char.Sick {
		return religionFail(ctx, "heal_not_sick", fmt.Sprintf("%s is not sick.", target))
	}
	if !ctx.World.IsMember(target, priestOf(ctx.Engine, ctx.Who)) {
		return religionFail(ctx, "heal_not_member", "You may only heal members of your own religion.")
	}
	return true
}

func startHeal(ctx *sim.Context) (int, bool) {
	target, ok := targetArg(ctx, "a noble to heal")
	if !ok || !checkHeal(ctx, target) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishHeal(ctx *sim.Context) (bool, bool) {
	target := ctx.Cmd.Target
	if !checkHeal(ctx, target) {
		return true, false
	}
	te, _ := ctx.World.Get(target)
	te.Char.Sick = false
	msg := fmt.Sprintf("%s heals %s. %s has been cured, and should now recover.", ctx.Who, target, target)
	ctx.Engine.Emit(ctx.Who, model.EventReligion, "heal_done", msg, map[string]any{"target": target.Code()})
	if target != ctx.Who {
		ctx.Engine.Emit(target, model.EventReligion, "heal_done", msg, map[string]any{"healer": ctx.Who.Code()})
	}
	return true, true
}

// --- Bless follower [3506] (olympia/relig.c:v_bless_follower) ---

// startBless gives the blessing when the prayer starts; the day it takes
// and its piety follow, as in C where bless has no finish routine.
func startBless(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target, ok := targetArg(ctx, "a noble to bless")
	if !ok {
		return 0, false
	}
	if te, ok := w.Get(target); !ok || te.Kind != model.KindChar || !w.CharHere(who, target) {
		return 0, religionFail(ctx, "bless_not_here", "You must be with the noble you bless.")
	}
	if !w.IsMember(target, priestOf(e, who)) {
		return 0, religionFail(ctx, "bless_not_member", "You may only bless members of your own religion.")
	}
	// INTENT: olympia/relig.c:v_bless_follower refuses magicians and nobles
	// with undead whatever the antipathy option says; doc/r.texi
	// "Mage/Priest Antipathy" says that with antipathy off "Bless Follower can
	// be used on nobles possessing undead". Refuse only when antipathy is on.
	if w.System.MPAntipathy && w.ContainsMUUndead(target) {
		return 0, religionFail(ctx, "bless_mu_undead", "The gods will not bless magicians or undead.")
	}
	if w.GetEffect(target, model.EffectDefense, 0) != 0 {
		return 0, religionFail(ctx, "bless_already", fmt.Sprintf("%s has already been blessed.", target))
	}
	if err := w.AddEffect(target, model.Effect{Type: model.EffectDefense, Days: 30, Data: 10}); err != nil {
		return 0, religionFail(ctx, "bless_failed", "For some reason, the blessing fails to take effect.")
	}
	e.Emit(who, model.EventReligion, "bless_done", fmt.Sprintf("%s is now blessed for 30 days.", target),
		map[string]any{"target": target.Code()})
	if target != who {
		e.Emit(target, model.EventReligion, "blessed", fmt.Sprintf("You have been blessed by %s for 30 days.", who), nil)
	}
	return ctx.Cmd.Wait, true
}

// --- Gather Holy Plant [3507] (olympia/relig.c:v_gather_holy_plant, d_gather_holy_plant) ---

func startGatherHolyPlant(ctx *sim.Context) (int, bool) {
	if !isHolyTerrain(ctx.Engine, ctx.Who, ctx.World.Subloc(ctx.Who)) {
		return 0, religionFail(ctx, "gather_plant_terrain", "You must be in your holy terrain to use this prayer.")
	}
	return ctx.Cmd.Wait, true
}

func finishGatherHolyPlant(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !isHolyTerrain(e, who, w.Subloc(who)) {
		return true, religionFail(ctx, "gather_plant_terrain", "You must be in your holy terrain to use this prayer.")
	}
	plant := holyPlant(e, who)
	// INTENT: olympia/relig.c:d_gather_holy_plant succeeds on rnd(1,100) < 50,
	// a 49% chance; doc/r.texi "Gather Holy Plant [3507]" and "Holy Plants"
	// give 50%.
	if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= 50 {
		_ = w.AddItem(who, plant, 1)
		e.Emit(who, model.EventReligion, "gather_plant_found",
			fmt.Sprintf("You find a %s and collect it.", e.ItemName(plant)), map[string]any{"item": plant.Code()})
	} else {
		e.Emit(who, model.EventReligion, "gather_plant_none",
			fmt.Sprintf("You cannot find any %s.", e.ItemName(plant)), nil)
	}
	return true, true
}

// --- Create Holy Symbol [3503] (olympia/relig.c:v_create_holy_symbol, d_create_holy_symbol) ---

func startCreateHolySymbol(ctx *sim.Context) (int, bool) {
	if !inOwnTemple(ctx, "create a holy symbol") {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishCreateHolySymbol(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !inOwnTemple(ctx, "create a holy symbol") {
		return true, false
	}
	religion := priestOf(e, who)
	name := "Holy symbol"
	if rel := religionDef(e, religion); rel != nil {
		name = "Holy symbol of " + rel.GodName
	}
	sym, err := w.CreateUniqueItem(who, model.SubHolySymbol, name)
	if err != nil {
		return true, religionFail(ctx, "holy_symbol_failed", "Unable to create holy symbol.")
	}
	weight, _ := w.System.RNG.Range(1, 3)
	sym.Item.Weight = weight
	sym.Item.Magic = &model.ItemMagic{Creator: who, Religion: religion}
	e.Emit(who, model.EventReligion, "holy_symbol_created", fmt.Sprintf("%s [%s] created.", name, sym.ID.Code()),
		map[string]any{"item": sym.ID.Code()})
	return true, true
}

// --- Dedicate Temple [3504] (olympia/relig.c:v_dedicate_temple, d_dedicate_temple) ---

func checkDedicateTemple(ctx *sim.Context) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	where := w.Subloc(who)
	temple, ok := w.Get(where)
	if !ok || temple.Subkind != model.SubTemple || temple.Subloc == nil {
		return religionFail(ctx, "dedicate_temple_outside", "To dedicate a temple, you must be inside the temple.")
	}
	if w.BuildingOwner(where) != who {
		return religionFail(ctx, "dedicate_temple_owner", "Must be the first character inside a temple to dedicate.")
	}
	// INTENT: doc/r.texi "Dedicate Temple [3504]" lets a temple be dedicated
	// only if "it has never been dedicated before"; olympia/relig.c never
	// checks, so a second priest could rededicate a temple to his own god.
	if w.TempleReligion(where) != id.Zero {
		return religionFail(ctx, "dedicate_temple_done", fmt.Sprintf("%s is already dedicated.", temple.Name))
	}
	religion := priestOf(e, who)
	if !isHolyTerrain(e, who, temple.Where) {
		return religionFail(ctx, "dedicate_temple_terrain",
			fmt.Sprintf("Temples of the %s must be built in holy terrain.", w.SkillName(religion)))
	}
	// INTENT: olympia/relig.c:v_dedicate_temple looks for another temple of
	// the religion inside the temple itself, where none can be; doc/r.texi
	// "Temples" allows "only one temple (of any particular religion)" in a
	// location, so look across the province.
	for _, sub := range w.AllHere(w.Province(where)) {
		if w.TempleReligion(sub) == religion {
			return religionFail(ctx, "dedicate_temple_exists", "There is already a temple of your religion here.")
		}
	}
	return true
}

func startDedicateTemple(ctx *sim.Context) (int, bool) {
	if !checkDedicateTemple(ctx) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishDedicateTemple(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !checkDedicateTemple(ctx) {
		return true, false
	}
	religion := priestOf(e, who)
	temple, _ := w.Get(w.Subloc(who))
	temple.Subloc.Guild = religion
	temple.Subloc.Teaches = append(temple.Subloc.Teaches, religion)
	god := w.SkillName(religion)
	if rel := religionDef(e, religion); rel != nil {
		god = rel.GodName
	}
	e.Emit(who, model.EventReligion, "temple_dedicated", fmt.Sprintf("%s now dedicated to %s.", temple.Name, god),
		map[string]any{"temple": temple.ID.Code(), "religion": religion.Code()})
	return true, true
}

// --- Last rites [3502] (olympia/relig.c:v_last_rites, d_last_rites) ---

func checkLastRites(ctx *sim.Context, body id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !inOwnTemple(ctx, "perform last rites") {
		return false
	}
	be, ok := w.Get(body)
	if !ok {
		return religionFail(ctx, "last_rites_missing", fmt.Sprintf("Don't have %s.", body))
	}
	follower := priestOf(e, body) == id.Zero && followedPriest(w, body) == who
	switch {
	case be.Kind == model.KindItem:
		if be.Subkind != model.SubDeadBody {
			return religionFail(ctx, "last_rites_not_body", fmt.Sprintf("%s is not a dead body.", body))
		}
		if w.HasItem(who, body) < 1 && !follower {
			return religionFail(ctx, "last_rites_not_possessed", "You do not possess that body.")
		}
	case be.Kind == model.KindChar:
		if be.Subkind != model.SubLostSoul {
			return religionFail(ctx, "last_rites_not_soul", fmt.Sprintf("%s is not a lost soul.", body))
		}
		if !w.HasPrisoner(who, body) && !follower {
			return religionFail(ctx, "last_rites_not_captured", "You have not captured that lost soul.")
		}
	default:
		// INTENT: olympia/relig.c:v_last_rites/d_last_rites test only items
		// and characters, letting any other entity through to kill_char.
		return religionFail(ctx, "last_rites_invalid", fmt.Sprintf("%s is not a dead body or lost soul.", body))
	}
	return true
}

func startLastRites(ctx *sim.Context) (int, bool) {
	body, ok := targetArg(ctx, "a dead noble")
	if !ok || !checkLastRites(ctx, body) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishLastRites(ctx *sim.Context) (bool, bool) {
	e, w, who, body := ctx.Engine, ctx.World, ctx.Who, ctx.Cmd.Target
	if !checkLastRites(ctx, body) {
		return true, false
	}
	be, _ := w.Get(body)
	owner := w.StackLeader(body)
	if be.Kind == model.KindItem && be.Item != nil {
		owner = be.Item.WhoHas
	}
	if oe, ok := w.Get(owner); ok && oe.Kind == model.KindChar && owner != who {
		e.Emit(owner, model.EventReligion, "body_vanished", fmt.Sprintf("%s vanished.", entityName(w, body)), nil)
	}
	name := body.Code()
	if be.Misc != nil && be.Misc.SaveName != "" {
		name = be.Misc.SaveName
	}
	e.Emit(who, model.EventReligion, "last_rites_done", fmt.Sprintf("Last rites performed for %s.", name),
		map[string]any{"body": body.Code()})
	// A god rewards laying a magician to rest when antipathy is on.
	if w.System.MPAntipathy && be.Char != nil && be.Char.Magic != nil && be.Char.Magic.Magician {
		god := ""
		if rel := religionDef(e, priestOf(e, who)); rel != nil {
			god = rel.GodName
		}
		e.Emit(who, model.EventReligion, "last_rites_magician",
			fmt.Sprintf("%s rewards you with extra piety for destroying a magician.", god), nil)
		addPiety(e, who, 10, true)
	}
	// A body or lost soul killed with no inheritor passes on for good.
	e.KillChar(body, id.Zero)
	return true, true
}

// --- Resurrect dead noble [3530] (olympia/relig.c:v_resurrect, d_resurrect) ---

// resurrectCost returns the piety resurrection costs: 10 with the body in
// hand, 50 without (doc/r.texi "Resurrect dead noble [3530]").
func resurrectCost(ctx *sim.Context, body id.EntityID) int {
	if ctx.World.HasItem(ctx.Who, body) > 0 {
		return 10
	}
	return 50
}

// checkResurrect validates a resurrection.
//
// INTENT: olympia/relig.c:v_resurrect prints "Don't have" for a target that
// is not an item and "You don't have the piety" without returning FALSE, so
// the prayer runs on anyway; those checks refuse here. A lost soul is
// accepted, as the C comment and restore_dead_body intend.
func checkResurrect(ctx *sim.Context, body id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !inOwnTemple(ctx, "perform a resurrection") {
		return false
	}
	be, ok := w.Get(body)
	if !ok || !(be.Kind == model.KindItem && be.Subkind == model.SubDeadBody || be.Kind == model.KindChar && be.Subkind == model.SubLostSoul) {
		return religionFail(ctx, "resurrect_missing", fmt.Sprintf("Don't have %s.", body))
	}
	bodyPriest := priestOf(e, body)
	if bodyPriest == id.Zero && followedPriest(w, body) != who {
		return religionFail(ctx, "resurrect_not_follower", "You may only resurrect your own followers.")
	}
	if bodyPriest != id.Zero && bodyPriest != priestOf(e, who) {
		return religionFail(ctx, "resurrect_wrong_religion", "You may only resurrect priests of your own religion.")
	}
	if !hasPiety(e, who, resurrectCost(ctx, body)) {
		return religionFail(ctx, "resurrect_no_piety", "You don't have the piety required to resurrect.")
	}
	return true
}

func startResurrect(ctx *sim.Context) (int, bool) {
	body, ok := targetArg(ctx, "a dead noble")
	if !ok || !checkResurrect(ctx, body) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishResurrect(ctx *sim.Context) (bool, bool) {
	e, w, who, body := ctx.Engine, ctx.World, ctx.Who, ctx.Cmd.Target
	if !checkResurrect(ctx, body) || e.RestoreDeadBody == nil {
		return true, false
	}
	usePiety(e, who, resurrectCost(ctx, body))
	be, _ := w.Get(body)
	name := be.Name
	if be.Misc != nil && be.Misc.SaveName != "" {
		name = be.Misc.SaveName
	}
	if !e.RestoreDeadBody(who, body) {
		return true, false
	}
	e.Emit(who, model.EventReligion, "resurrect_done", fmt.Sprintf("Brought %s back to life!", name),
		map[string]any{"body": body.Code()})
	return true, true
}

// --- Banish undead [3510] (olympia/storm.c:v_banish_corpses, d_banish_corpses) ---

// INTENT: olympia/use.c:301 runs Banish undead [3510] through necromancy's
// v_banish_undead, which banishes a demon lord for 6 aura that no priest can
// ever have. doc/r.texi "Banish undead [3510]" describes banishing the undead
// in a target's inventory for one piety each, which is d_banish_corpses (it
// already spends a priest's piety). Prayers cannot cross oceans
// (doc/r.texi "Miracles"), so the target must be in the priest's region.
func checkBanishUndeadB(ctx *sim.Context, target id.EntityID) bool {
	w := ctx.World
	if _, ok := w.Get(target); !ok || w.CrossesOcean(ctx.Who, target) {
		return religionFail(ctx, "banish_b_blocked", "Something seems to block your vision.")
	}
	if w.HasItem(target, ItemCorpse) == 0 {
		return religionFail(ctx, "banish_b_none", fmt.Sprintf("There are no %s here.", "undead"))
	}
	return true
}

func startBanishUndeadB(ctx *sim.Context) (int, bool) {
	target, ok := targetArg(ctx, "a target")
	if !ok || !checkBanishUndeadB(ctx, target) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishBanishUndeadB(ctx *sim.Context) (bool, bool) {
	e, w, who, target := ctx.Engine, ctx.World, ctx.Who, ctx.Cmd.Target
	if !checkBanishUndeadB(ctx, target) {
		return true, false
	}
	n := min(w.HasItem(target, ItemCorpse), piety(e, who))
	if n == 0 {
		return true, religionFail(ctx, "banish_b_weak", "You lack the strength to challenge the undead.")
	}
	if limit := parseIntArg(ctx.Args, 1, 0); limit > 0 {
		n = min(n, limit)
	}
	usePiety(e, who, n)
	w.SubItem(target, ItemCorpse, n)
	e.Emit(who, model.EventReligion, "banish_b_done", fmt.Sprintf("Banished %d undead.", n),
		map[string]any{"target": target.Code(), "qty": n})
	if target != who {
		e.Emit(target, model.EventReligion, "banish_b_victim", fmt.Sprintf("%s banished our undead!", who), nil)
	}
	return true, true
}

// --- Hinder meditation [3532] (olympia/relig.c:v_hinder_med_b, d_hinder_med_b) ---

func checkHinderMedB(ctx *sim.Context, target id.EntityID) bool {
	te, ok := ctx.World.Get(target)
	if !ok || te.Kind != model.KindChar || ctx.World.CrossesOcean(ctx.Who, target) {
		return religionFail(ctx, "hinder_b_blocked", "Something seems to block your vision.")
	}
	return true
}

func startHinderMedB(ctx *sim.Context) (int, bool) {
	target, ok := targetArg(ctx, "a target character")
	if !ok || !checkHinderMedB(ctx, target) {
		return 0, false
	}
	ctx.Engine.Emit(ctx.Who, model.EventReligion, "hinder_b_start",
		fmt.Sprintf("Attempt to hinder attempts at meditation by %s.", target), nil)
	return ctx.Cmd.Wait, true
}

func finishHinderMedB(ctx *sim.Context) (bool, bool) {
	target := ctx.Cmd.Target
	if !checkHinderMedB(ctx, target) {
		return true, false
	}
	ctx.World.EnsureMagic(target).HinderMeditation = 3
	ctx.Engine.Emit(ctx.Who, model.EventReligion, "hinder_b_done",
		fmt.Sprintf("Successfully cast Hinder meditation on %s.", target), map[string]any{"target": target.Code()})
	hinderMedOmen(ctx.Engine, target, ctx.Who)
	return true, true
}

// emitVision reports what who sees of target.
//
// SIMPLIFIED: C prints a full location report (show_loc), character report
// (char_rep_sup), or item whereabouts (show_item_where); rendering those
// waits for the Phase 8 report work. The event names the target, where it
// is, and who is there.
func emitVision(ctx *sim.Context, code string, target id.EntityID) {
	w := ctx.World
	te, _ := w.Get(target)
	data := map[string]any{"target": target.Code(), "kind": te.Kind.String()}
	switch te.Kind {
	case model.KindLoc:
		var here []string
		for _, c := range w.AllCharsIn(target) {
			here = append(here, c.Code())
		}
		data["chars"] = here
	case model.KindItem:
		if te.Item != nil {
			data["where"] = te.Item.WhoHas.Code()
		}
	default:
		data["where"] = w.Subloc(target).Code()
	}
	ctx.Engine.Emit(ctx.Who, model.EventReligion, code,
		fmt.Sprintf("%s receives a vision of %s.", ctx.Who, entityName(w, target)), data)
}

// --- Receive vision [2434] (olympia/relig.c:v_reveal_vision, d_reveal_vision) ---

func startRevealVision(ctx *sim.Context) (int, bool) {
	target, ok := targetArg(ctx, "a target")
	if !ok {
		return 0, false
	}
	if ch, ok := ctx.World.Get(ctx.Who); ok && ch.Char.Magic != nil && slices.Contains(ch.Char.Magic.Visions, target) {
		return 0, religionFail(ctx, "vision_already",
			fmt.Sprintf("Already have received a vision of %s. A vision may only be received once for a particular target.", target))
	}
	return ctx.Cmd.Wait, true
}

func finishRevealVision(ctx *sim.Context) (bool, bool) {
	e, w, who, target := ctx.Engine, ctx.World, ctx.Who, ctx.Cmd.Target
	te, ok := w.Get(target)
	switch {
	case !ok:
		return true, religionFail(ctx, "vision_bad_target", fmt.Sprintf("Cannot receive a vision for %s.", target))
	case te.Kind == model.KindItem && (te.Item == nil || te.Item.WhoHas == id.Zero):
		return true, religionFail(ctx, "vision_not_unique", fmt.Sprintf("%s is not a unique item.", target))
	case te.Kind != model.KindChar && te.Kind != model.KindLoc && te.Kind != model.KindItem:
		return true, religionFail(ctx, "vision_bad_target", fmt.Sprintf("Cannot receive a vision for %s.", target))
	}
	if hasArtifact(e, target, model.ArtProtSkill, int(SkillReceiveVision), 0) != id.Zero {
		return true, religionFail(ctx, "vision_blocked", "A grey mist blocks your vision.")
	}
	p := w.EnsureMagic(who)
	p.Visions = append(p.Visions, target)
	slices.Sort(p.Visions)
	emitVision(ctx, "vision", target)
	return true, true
}

// --- Vision of Holy Terrain [3533] (olympia/relig.c:v_vision_reg, d_vision_reg) ---

func checkScryB(ctx *sim.Context, target id.EntityID) bool {
	w := ctx.World
	if _, ok := w.Get(target); !ok || w.Province(target) != target {
		return religionFail(ctx, "scry_b_not_province", "The target of your vision must be a province.")
	}
	if w.CrossesOcean(ctx.Who, target) {
		return religionFail(ctx, "scry_b_blocked", "Something seems to block your vision.")
	}
	return true
}

func startScryB(ctx *sim.Context) (int, bool) {
	target, ok := targetArg(ctx, "a province")
	if !ok || !checkScryB(ctx, target) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

// holyVisionTarget reports whether a province is or contains who's holy
// terrain.
//
// INTENT: olympia/relig.c:d_vision_reg refuses a province that is not holy
// terrain only for city, ocean, and Domingo religions, so a priest of Anteus
// could see any plain; doc/r.texi "Vision of Holy Terrain [3533]" says the
// province "must be or contain the priest's holy terrain" for every god.
func holyVisionTarget(e *sim.Engine, who, prov id.EntityID) bool {
	w := e.World
	if isHolyTerrain(e, who, prov) {
		return true
	}
	religion := priestOf(e, who)
	rel := religionDef(e, religion)
	switch {
	case rel == nil:
		return false
	case religion == SkillDomingo:
		return slices.ContainsFunc(w.AllHere(prov), func(n id.EntityID) bool { return locHidden(e, n) })
	case rel.Terrain == model.SubCity:
		return w.CityHere(prov) != id.Zero
	case rel.Terrain == model.SubOcean:
		pe, ok := w.Get(prov)
		return ok && pe.Loc != nil && pe.Loc.DistFromSea <= 1
	}
	return false
}

func finishScryB(ctx *sim.Context) (bool, bool) {
	e, w, who, target := ctx.Engine, ctx.World, ctx.Who, ctx.Cmd.Target
	if !checkScryB(ctx, target) {
		return true, false
	}
	if hasArtifact(e, target, model.ArtProtSkill, int(SkillReceiveVision), 0) != id.Zero {
		return true, religionFail(ctx, "vision_blocked", "A grey mist blocks your vision.")
	}
	pe, _ := w.Get(target)
	if def := skillDef(e, ctx.Cmd.UseSkill); def != nil && pe.Loc != nil && pe.Loc.Shroud >= def.Piety {
		return true, religionFail(ctx, "scry_b_shrouded", fmt.Sprintf("%s is shrouded from your vision.", target))
	}
	if !holyVisionTarget(e, who, target) {
		return true, religionFail(ctx, "scry_b_not_holy", "May only vision holy terrain.")
	}
	emitVision(ctx, "vision_holy_terrain", target)
	return true, true
}

// monthlyPiety recalls last month's angels and grants each religion's
// priests piety by how many followers they have: the High Priest gets 12
// piety and 10 angels, two Bishops 6 piety and 5 angels, and the better
// half of the rest 3 piety (olympia/day.c:increment_current_piety).
func monthlyPiety(e *sim.Engine) {
	w := e.World
	chars := w.ByKind(model.KindChar)
	for _, ch := range chars {
		if n := w.HasItem(ch.ID, ItemAngel); n > 0 {
			w.SubItem(ch.ID, ItemAngel, n)
			e.Emit(ch.ID, model.EventReligion, "angels_return", "Your angels return to the spiritual realm.", nil)
		}
	}

	byReligion := map[id.EntityID][]id.EntityID{}
	for _, ch := range chars {
		religion := priestOf(e, ch.ID)
		if religion == id.Zero || religion == SkillBasicReligion {
			continue
		}
		if ch.Subkind != model.SubLostSoul && !w.IsPrisoner(ch.ID) {
			byReligion[religion] = append(byReligion[religion], ch.ID)
		}
		staves := 0
		for _, it := range ch.Items {
			if ie := entity(e, it.Item); ie != nil && ie.Subkind == model.SubSpecialStaff {
				staves++
			}
		}
		if staves > 0 {
			bonus := 1 << staves
			e.Emit(ch.ID, model.EventReligion, "piety_staff",
				fmt.Sprintf("Your god rewards you with %d piety for the parts of the Staff of the Sun you hold.", bonus), nil)
			addPiety(e, ch.ID, bonus, false)
		}
	}

	followers := func(who id.EntityID) int {
		if ent, ok := w.Get(who); ok && ent.Char.Religion != nil {
			return len(ent.Char.Religion.Followers)
		}
		return 0
	}
	religions := make([]id.EntityID, 0, len(byReligion))
	for r := range byReligion {
		religions = append(religions, r)
	}
	slices.Sort(religions)
	for _, religion := range religions {
		priests := byReligion[religion]
		// Most followers first; ties go to the poorer priest
		// (olympia/day.c:followers_comp), then to the lower id.
		slices.SortStableFunc(priests, func(a, b id.EntityID) int {
			return cmp.Or(cmp.Compare(followers(b), followers(a)), cmp.Compare(piety(e, a), piety(e, b)), cmp.Compare(a, b))
		})
		god := w.SkillName(religion)
		if rel := religionDef(e, religion); rel != nil {
			god = rel.GodName
		}
		clergy := w.ClergyOf(religion)
		if clergy == nil {
			w.System.Clergy = append(w.System.Clergy, world.Clergy{Religion: religion})
			slices.SortFunc(w.System.Clergy, func(a, b world.Clergy) int { return cmp.Compare(a.Religion, b.Religion) })
			clergy = w.ClergyOf(religion)
		}

		award := func(p id.EntityID, amount, angels int, code, msg string) {
			addPiety(e, p, amount, true)
			if angels > 0 {
				_ = w.AddItem(p, ItemAngel, angels)
			}
			e.Emit(p, model.EventReligion, code, msg, map[string]any{"piety": amount, "angels": angels})
		}
		award(priests[0], topPiety, 10, "high_priest",
			fmt.Sprintf("%s honors you as High Priest of his worshippers! You gain %d piety and %s sends you 10 angels.", god, topPiety, god))
		clergy.HighPriest = priests[0]
		for i := 1; i < len(priests) && i < 3; i++ {
			award(priests[i], middlePiety, 5, "bishop",
				fmt.Sprintf("%s honors you as a great Bishop of the faithful! You gain %d piety and %s sends you 5 angels.", god, middlePiety, god))
			clergy.Bishops[i-1] = priests[i]
		}
		cut := 3 + (len(priests)-2)/2
		for i := 3; i < len(priests); i++ {
			if i < cut {
				award(priests[i], bottomPiety, 0, "faithful_priest",
					fmt.Sprintf("As a faithful priest, %s blesses you with %d piety.", god, bottomPiety))
				continue
			}
			e.Emit(priests[i], model.EventReligion, "priest_disappoints",
				fmt.Sprintf("%s is disappointed that you haven't brought more faithful to the church. %s grants you no benefits this month.", god, god), nil)
		}
	}
}

// --- UNBLESS [unit] (olympia/relig.c:v_remove_bless, d_remove_bless) ---

// cmdUnblessStart turns a noble's blessed soldiers back into soldiers.
//
// The C has v_remove_bless and d_remove_bless but no command or skill runs
// them (olympia/use.c, glob.c). The routines are complete, so they are
// ported as the GM-optional UNBLESS command behind World.System.AllowUnbless;
// with no use time in C, it takes no days.
func cmdUnblessStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !w.System.AllowUnbless {
		return 0, religionFail(ctx, "unbless_disabled", "UNBLESS is not enabled in this game.")
	}
	target := who
	if len(ctx.Args) > 0 {
		t, ok := parseEntityArg(ctx.Args, 0)
		if !ok {
			return 0, religionFail(ctx, "unbless_error", fmt.Sprintf("%s is not a character here.", ctx.Args[0]))
		}
		target = t
	}
	if target != who && !checkCharHere(ctx, target) {
		return 0, false
	}
	n := w.HasItem(target, ItemBlessedSoldier)
	if n < 1 {
		return 0, religionFail(ctx, "unbless_none", fmt.Sprintf("%s has no blessed soldiers.", target))
	}
	w.SubItem(target, ItemBlessedSoldier, n)
	_ = w.AddItem(target, ItemSoldier, n)
	e.Emit(who, model.EventReligion, "unbless_done", "Removed blessing from soldiers.",
		map[string]any{"target": target.Code(), "qty": n})
	if target != who {
		e.Emit(target, model.EventReligion, "unblessed",
			fmt.Sprintf("%s removed the blessing from %d of our soldiers!", who, n), nil)
	}
	return 0, true
}
