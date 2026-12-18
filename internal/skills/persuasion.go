// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// persuadeOathChance is the percent chance of success per 7-day USE 1330
// attempt.
//
// SIMPLIFIED: Refs #49 — olympia/swear.c:1173 uses 2% (rnd(1,100) > 2) while
// doc/r.texi "Persuade oathbound noble [1330]" states 10%. Using C's 2% until
// #49 is resolved.
const persuadeOathChance = 2

func ensureIndepPlayer(w *world.World) id.EntityID {
	ip := w.System.IndepPlayer
	if ip == id.Zero {
		ip = id.EntityID(100)
		w.System.IndepPlayer = ip
	}
	if _, ok := w.Get(ip); !ok {
		_ = w.Add(&model.Entity{
			ID:      ip,
			Kind:    model.KindPlayer,
			Subkind: model.SubPlayerNPC,
			Name:    "Independent",
			Player:  &model.Player{FullName: "Independent"},
		})
	}
	return ip
}

func ensureDesertedPlayer(w *world.World) id.EntityID {
	dp := w.System.DesertedPlayer
	if dp == id.Zero {
		dp = id.EntityID(206)
		w.System.DesertedPlayer = dp
	}
	if _, ok := w.Get(dp); !ok {
		_ = w.Add(&model.Entity{
			ID:      dp,
			Kind:    model.KindPlayer,
			Subkind: model.SubPlayerNPC,
			Name:    "Deserted",
			Player:  &model.Player{FullName: "Deserted"},
		})
	}
	return dp
}

func flushUnitOrders(w *world.World, who id.EntityID) {
	pl := w.Player(who)
	if pl == id.Zero {
		return
	}
	pe, ok := w.Get(pl)
	if !ok || pe.Player == nil {
		return
	}
	pe.Player.Orders = slices.DeleteFunc(pe.Player.Orders, func(ol model.OrderList) bool {
		return ol.Unit == who
	})
}

// --- Cookie NPC spawning (olympia/npc.c:may_cookie_npc, do_cookie_npc) ---

type cookieSpec struct {
	kind       model.Kind
	subkind    model.Subkind
	unitItem   id.EntityID
	terrain    model.Subkind // SubNone = any; provOrCity checked separately
	provOrCity bool
	manKind    id.EntityID
	low, high  int
	name       string
	notHere    string
	noCookies  string
}

var cookieTable = map[id.EntityID]cookieSpec{
	ItemMobCookie: {
		kind:       model.KindChar,
		subkind:    model.SubNI,
		unitItem:   ItemAngryPeasant,
		provOrCity: true,
		manKind:    ItemAngryPeasant,
		low:        12,
		high:       36,
		name:       "Peasant mob",
		notHere:    "Mobs can only be raised in provinces and cities.",
		noCookies:  "A mob has already been raised from this place.",
	},
	ItemUndeadCookie: {
		kind:      model.KindChar,
		subkind:   model.SubDemonLord,
		terrain:   model.SubGraveyard,
		manKind:   ItemCorpse,
		low:       15,
		high:      25,
		name:      "Demon lord",
		notHere:   "Demon lords may only be summoned in graveyards.",
		noCookies: "A demon lord may not be summoned here.",
	},
	ItemRainCookie: {
		kind:      model.KindStorm,
		subkind:   model.SubRain,
		name:      "Rain",
		notHere:   "Rain may not be summoned here.",
		noCookies: "There is no storm to be summoned from this province.",
	},
	ItemWindCookie: {
		kind:      model.KindStorm,
		subkind:   model.SubWind,
		name:      "Wind",
		notHere:   "Wind may not be summoned here.",
		noCookies: "There is no storm to be summoned from this province.",
	},
	ItemFogCookie: {
		kind:      model.KindStorm,
		subkind:   model.SubFog,
		name:      "Fog",
		notHere:   "Fog may not be summoned here.",
		noCookies: "There is no storm to be summoned from this province.",
	},
}

func mayCookieNPC(ctx *sim.Context, where, cookie id.EntityID) bool {
	spec, ok := cookieTable[cookie]
	if !ok {
		return false
	}
	w := ctx.World
	we, exists := w.Get(where)
	if !exists {
		return false
	}
	badPlace := false
	if spec.terrain != model.SubNone && we.Subkind != spec.terrain {
		badPlace = true
	}
	if spec.provOrCity && we.Subkind != model.SubCity && w.LocDepth(where) != model.DepthProvince {
		badPlace = true
	}
	if badPlace {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "cookie_wrong_loc", spec.notHere, nil)
		return false
	}
	if w.HasItem(where, cookie) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "cookie_depleted", spec.noCookies, nil)
		return false
	}
	return true
}

func doCookieNPC(ctx *sim.Context, where, cookie, place id.EntityID) id.EntityID {
	if !mayCookieNPC(ctx, where, cookie) {
		return id.Zero
	}
	spec := cookieTable[cookie]
	w := ctx.World
	indep := ensureIndepPlayer(w)

	var spawned *model.Entity
	var err error
	if spec.kind == model.KindChar {
		health := 100
		if spec.subkind == model.SubNI {
			health = -1
		}
		spawned, err = w.NewChar(spec.subkind, spec.unitItem, place, health, indep, model.LoyNPC, 0, spec.name)
	} else {
		spawned, err = w.Alloc(spec.kind, spec.subkind, true)
		if err == nil {
			spawned.Name = spec.name
			err = w.SetWhere(spawned.ID, place)
		}
	}
	if err != nil || spawned == nil {
		return id.Zero
	}
	if spawned.Misc == nil {
		spawned.Misc = &model.Misc{}
	}
	spawned.Misc.NPCHome = where
	spawned.Misc.NPCCookie = cookie
	spawned.Misc.SummonedBy = ctx.Who
	spawned.Misc.NPCCreated = w.System.Clock.Turn

	if spec.manKind != id.Zero && spec.high >= spec.low {
		if qty, err := w.System.RNG.Range(spec.low, spec.high); err == nil && qty > 0 {
			_ = w.AddItem(spawned.ID, spec.manKind, qty)
		}
	}
	w.SubItem(where, cookie, 1)
	return spawned.ID
}

// --- Bribe Noble [1301] / BRIBE (olympia/swear.c:v_bribe, d_bribe) ---

func cmdBribeStart(ctx *sim.Context) (int, bool) {
	if !checkStandaloneSkill(ctx, SkillBribeNoble) {
		return 0, false
	}
	w := ctx.World
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !checkCharHere(ctx, target) {
		return 0, false
	}
	te, _ := w.Get(target)
	if te.Char != nil && te.Char.NewLord {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_new_lord",
			fmt.Sprintf("%s just switched employers this month, and is not looking for a new one so soon.", te.Name),
			map[string]any{"target": target.Code()})
		return 0, false
	}
	if w.IsNPC(target) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_npc", "NPCs cannot be bribed.", nil)
		return 0, false
	}
	if w.Player(target) == w.Player(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_same_faction",
			fmt.Sprintf("%s already belongs to our faction.", te.Name), nil)
		return 0, false
	}
	amount := parseIntArg(ctx.Args, 1, 0)
	if amount <= 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_error",
			"Must specify an amount of gold to use as a bribe.", nil)
		return 0, false
	}
	if w.HasItem(ctx.Who, ItemGold) < amount {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_no_gold",
			fmt.Sprintf("Don't have %d gold for a bribe.", amount), nil)
		return 0, false
	}
	ctx.Cmd.Target = target
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_start",
		fmt.Sprintf("Attempt to bribe %s with a gift of %d gold.", te.Name, amount),
		map[string]any{"target": target.Code(), "gold": amount})
	return 7, true
}

func cmdBribeFinish(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	target := ctx.Cmd.Target
	amount := parseIntArg(ctx.Args, 1, 0)
	flag := parseIntArg(ctx.Args, 2, 0)

	if !checkStillHere(ctx, target) {
		return true, false
	}
	te, _ := w.Get(target)
	// INTENT: olympia/swear.c:469 checks char_new_lord(c->who) while printing
	// box_name(target); the employer-switch guard belongs on target (r.texi
	// "Bribe noble [1301]").
	if te.Char != nil && te.Char.NewLord {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_new_lord",
			fmt.Sprintf("%s just switched employers this month, and is not looking for a new one so soon.", te.Name),
			map[string]any{"target": target.Code()})
		return true, false
	}
	if !charge(w, ctx.Who, amount) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_no_gold",
			fmt.Sprintf("Don't have %d gold for a bribe.", amount), nil)
		return true, false
	}

	bribeThresh := 0
	switch te.Char.LoyaltyKind {
	case model.LoyUnsworn, model.LoyContract:
		bribeThresh = max(te.Char.LoyaltyRate, 249)
	case model.LoyFear:
		bribeThresh = 249
	case model.LoyOath:
		bribeThresh = 0
	}

	const (
		outcomeSwitch = iota + 1
		outcomePocket
		outcomeReport
		outcomeHeadForHills
	)
	var outcome int
	if w.GetEffect(target, model.EffectGuardLoyalty, 0) != 0 {
		outcome = outcomeReport
	} else if bribeThresh <= 0 || amount < bribeThresh {
		if roll, err := w.System.RNG.Range(1, 2); err == nil && roll == 1 {
			outcome = outcomePocket
		} else {
			outcome = outcomeReport
		}
	} else if amount == bribeThresh {
		outcome = outcomeHeadForHills
	} else {
		outcome = outcomeSwitch
	}

	awardStandaloneExp(ctx, SkillBribeNoble)

	switch outcome {
	case outcomeSwitch:
		newRate := (amount - bribeThresh) / 2
		if err := w.UnitDeserts(target, w.Player(ctx.Who), model.LoyContract, newRate); err == nil {
			flushUnitOrders(w, target)
			ctx.Engine.InterruptOrder(target)
			te.Char.FreshHire = true
			if flag != 0 {
				_ = w.JoinStack(target, ctx.Who)
			}
			ctx.Engine.EmitTarget(ctx.Who, target, model.EventSkill, "bribe_switch",
				fmt.Sprintf("%s accepts the gift, and has decided to join us.", te.Name),
				map[string]any{"target": target.Code(), "gold": amount, "loyalty": newRate})
		}
	case outcomeHeadForHills:
		dp := ensureDesertedPlayer(w)
		if w.Player(target) != dp {
			oldPl := w.Player(target)
			if err := w.UnitDeserts(target, dp, model.LoyUnsworn, 0); err == nil {
				flushUnitOrders(w, target)
				ctx.Engine.InterruptOrder(target)
				ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_deserted",
					fmt.Sprintf("%s left the service of %s, but didn't join us.", te.Name, oldPl),
					map[string]any{"target": target.Code(), "gold": amount})
			}
		}
	case outcomePocket:
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_pocketed",
			fmt.Sprintf("%s pockets the gold.", te.Name),
			map[string]any{"target": target.Code(), "gold": amount})
	case outcomeReport:
		// INTENT: olympia/swear.c:575 calls gen_item(c->who, item_gold, amount),
		// refunding the briber while announcing that target accepted the gift
		// and reported the bribe. Giving the gold to target matches r.texi
		// "Bribe noble [1301]" ("They may accept the gift, but they will not
		// renounce loyalty to their lord").
		_ = w.AddItem(target, ItemGold, amount)
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "bribe_rejected",
			fmt.Sprintf("%s accepts the gift but remains loyal.", te.Name),
			map[string]any{"target": target.Code(), "gold": amount})
		ctx.Engine.Emit(target, model.EventSkill, "bribe_reported",
			fmt.Sprintf("%s tried to bribe us with %d gold.", ctx.Who, amount),
			map[string]any{"briber": ctx.Who.Code(), "gold": amount})
	}
	return true, true
}

// --- Persuade Oathbound Noble [1330] (olympia/swear.c:v_persuade_oath, d_persuade_oath) ---

func startPersuadeOath(ctx *sim.Context) (int, bool) {
	w := ctx.World
	target, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !checkCharHere(ctx, target) {
		return 0, false
	}
	te, _ := w.Get(target)
	if te.Char != nil && te.Char.NewLord {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "persuade_new_lord",
			fmt.Sprintf("%s just switched employers this month, and is not looking for a new one so soon.", te.Name),
			map[string]any{"target": target.Code()})
		return 0, false
	}
	if w.HasItem(ctx.Who, ItemGold) < 25 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "persuade_no_gold", "Don't have 25 gold.", nil)
		return 0, false
	}
	ctx.Cmd.Target = target
	return ctx.Cmd.Wait, true
}

func finishPersuadeOath(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	target := ctx.Cmd.Target
	flag := parseIntArg(ctx.Args, 1, 0)

	if !checkStillHere(ctx, target) {
		return true, false
	}
	te, _ := w.Get(target)
	// INTENT: olympia/swear.c:1152 checks char_new_lord(c->who) while printing
	// box_name(target); check target.Char.NewLord instead.
	if te.Char != nil && te.Char.NewLord {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "persuade_new_lord",
			fmt.Sprintf("%s just switched employers this month, and is not looking for a new one so soon.", te.Name),
			map[string]any{"target": target.Code()})
		return true, false
	}
	if te.Char == nil || te.Char.LoyaltyKind != model.LoyOath {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "persuade_not_oath",
			fmt.Sprintf("%s does not have oath loyalty.", te.Name),
			map[string]any{"target": target.Code()})
		return true, false
	}
	if !charge(w, ctx.Who, 25) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "persuade_no_gold", "Don't have 25 gold.", nil)
		return true, false
	}
	roll, err := w.System.RNG.Range(1, 100)
	if te.Char.LoyaltyRate != 1 || err != nil || roll > persuadeOathChance ||
		w.GetEffect(target, model.EffectGuardLoyalty, 0) != 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "persuade_failed",
			fmt.Sprintf("Failed to convince %s to join us.", te.Name),
			map[string]any{"target": target.Code()})
		return true, true
	}
	if err := w.UnitDeserts(target, w.Player(ctx.Who), model.LoyContract, 250); err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "persuade_failed",
			fmt.Sprintf("Failed to convince %s to join us.", te.Name),
			map[string]any{"target": target.Code()})
		return true, true
	}
	flushUnitOrders(w, target)
	ctx.Engine.InterruptOrder(target)
	te.Char.FreshHire = true
	if flag != 0 {
		_ = w.JoinStack(target, ctx.Who)
	}
	ctx.Engine.EmitTarget(ctx.Who, target, model.EventSkill, "persuade_success",
		fmt.Sprintf("%s has been convinced to join us!", te.Name),
		map[string]any{"target": target.Code()})
	return true, true
}

// --- Raise Peasant Mob [1302] / RAISE (olympia/swear.c:v_raise, d_raise) ---

func cmdRaiseMobStart(ctx *sim.Context) (int, bool) {
	if !checkStandaloneSkill(ctx, SkillRaiseMob) {
		return 0, false
	}
	where := ctx.World.Subloc(ctx.Who)
	if !mayCookieNPC(ctx, where, ItemMobCookie) {
		return 0, false
	}
	if ctx.World.HasItem(where, ItemPeasant) < 100 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "raise_no_peasants",
			"Insufficient peasantry to raise a mob.", nil)
		return 0, false
	}
	return 7, true
}

func cmdRaiseMobFinish(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	if w.HasItem(where, ItemPeasant) < 100 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "raise_no_peasants",
			"Insufficient peasantry to raise a mob.", nil)
		return true, false
	}
	mob := doCookieNPC(ctx, where, ItemMobCookie, where)
	if mob == id.Zero {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "raise_failed", "Failed to raise peasant mob.", nil)
		return true, false
	}
	if me, ok := w.Get(mob); ok && me.Char != nil {
		me.Char.Guard = true
	}
	// INTENT: olympia/swear.c:921 subtracts has_item(mob, item_peasant)+1,
	// which is always 1 because do_cookie_npc stocks the mob with
	// item_angry_peasant (23), not item_peasant (10). Deduct the mob's actual
	// angry peasants (+1 for the mob leader) from the province peasantry.
	mobSize := w.HasItem(mob, ItemAngryPeasant) + 1
	w.SubItem(where, ItemPeasant, min(mobSize, w.HasItem(where, ItemPeasant)))

	awardStandaloneExp(ctx, SkillRaiseMob)
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "raise_mob",
		fmt.Sprintf("Raised %s.", mob),
		map[string]any{"mob": mob.Code(), "size": mobSize})
	ctx.Engine.EmitLocation(where, ctx.Who, model.EventSkill, "mob_raised",
		fmt.Sprintf("A speech by %s has raised a peasant mob (%s).", ctx.Who, mob),
		map[string]any{"mob": mob.Code(), "size": mobSize})
	return true, true
}

// --- Rally Peasant Mob [1303] / RALLY (olympia/swear.c:v_rally, d_rally) ---

func isPeasantMob(w *world.World, mob id.EntityID) bool {
	me, ok := w.Get(mob)
	if !ok || me.Kind != model.KindChar || me.Char == nil {
		return false
	}
	return me.Char.UnitItem == ItemPeasant || me.Char.UnitItem == ItemAngryPeasant
}

func cmdRallyMobStart(ctx *sim.Context) (int, bool) {
	if !checkStandaloneSkill(ctx, SkillRallyMob) {
		return 0, false
	}
	mob, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !checkCharHere(ctx, mob) {
		return 0, false
	}
	if !isPeasantMob(ctx.World, mob) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "rally_not_mob",
			fmt.Sprintf("%s is not a peasant mob.", mob), nil)
		return 0, false
	}
	numMobs := 0
	for _, m := range ctx.World.StackMembers(ctx.Who) {
		if isPeasantMob(ctx.World, m) {
			numMobs++
		}
	}
	if ctx.World.StackParent(mob) == id.Zero && numMobs > 2 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "rally_mob_limit",
			"No more peasant mobs will stack with you.", nil)
		return 0, false
	}
	ctx.Cmd.Target = mob
	return 7, true
}

func cmdRallyMobFinish(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	mob := ctx.Cmd.Target
	if !checkCharGone(ctx, mob) {
		return true, false
	}
	if !isPeasantMob(w, mob) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "rally_not_mob",
			fmt.Sprintf("%s is not a peasant mob.", mob), nil)
		return true, false
	}
	awardStandaloneExp(ctx, SkillRallyMob)

	if parent := w.StackParent(mob); parent != id.Zero {
		me, _ := w.Get(mob)
		newRate := min(me.Char.LoyaltyRate+3, 5)
		_ = w.SetLoyalty(mob, model.LoySummon, newRate)
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "rally_renewed",
			fmt.Sprintf("Renewed enthusiasm of %s for %s (%d months).", mob, parent, newRate),
			map[string]any{"mob": mob.Code(), "months": newRate})
		return true, true
	}

	if err := w.JoinStack(mob, ctx.Who); err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "rally_error", err.Error(), nil)
		return true, false
	}
	_ = w.SetLoyalty(mob, model.LoySummon, 3)
	flushUnitOrders(w, mob)
	ctx.Engine.InterruptOrder(mob)
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "rally_mob",
		fmt.Sprintf("Rallied %s to stack with us for 3 months.", mob),
		map[string]any{"mob": mob.Code(), "months": 3})
	return true, true
}

// --- Incite Mob Violence [1331] / INCITE (olympia/swear.c:v_incite, d_incite) ---

func checkInciteArgs(ctx *sim.Context, mob, target id.EntityID, finish bool) bool {
	w := ctx.World
	if finish {
		if !checkCharGone(ctx, mob) {
			return false
		}
	} else {
		if !checkCharHere(ctx, mob) {
			return false
		}
	}
	if !isPeasantMob(w, mob) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "incite_not_mob",
			fmt.Sprintf("%s is not a peasant mob.", mob), nil)
		return false
	}
	if w.Subloc(target) != w.Subloc(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "incite_target_missing",
			fmt.Sprintf("%s is not here.", target), nil)
		return false
	}
	if w.StackParent(mob) != id.Zero {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "incite_stacked",
			fmt.Sprintf("%s is stacked under a leader.", mob), nil)
		return false
	}
	return true
}

func cmdInciteMobStart(ctx *sim.Context) (int, bool) {
	if !checkStandaloneSkill(ctx, SkillInciteMob) {
		return 0, false
	}
	mob, ok := parseEntityArg(ctx.Args, 0)
	if !ok {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "incite_error", "Must specify a mob and target.", nil)
		return 0, false
	}
	target, ok := parseEntityArg(ctx.Args, 1)
	if !ok {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "incite_error", "Must specify a target to incite against.", nil)
		return 0, false
	}
	if !checkInciteArgs(ctx, mob, target, false) {
		return 0, false
	}
	ctx.Cmd.Target = mob
	return 7, true
}

func cmdInciteMobFinish(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	mob := ctx.Cmd.Target
	target, ok := parseEntityArg(ctx.Args, 1)
	if !ok || !checkInciteArgs(ctx, mob, target, true) {
		return true, false
	}
	awardStandaloneExp(ctx, SkillInciteMob)

	where := w.Subloc(ctx.Who)
	if roll, err := w.System.RNG.Range(1, 3); err == nil && roll == 1 {
		if loc, ok := w.Get(where); ok {
			for _, child := range loc.Here {
				if ce, ok := w.Get(child); ok && ce.Kind == model.KindLoc && ce.Subkind == model.SubInn {
					ctx.Engine.EmitLocation(child, ctx.Who, model.EventSkill, "incite_rumor",
						fmt.Sprintf("Rumors claim that %s is trying to incite a mob to attack %s.", ctx.Who, target),
						map[string]any{"mob": mob.Code(), "target": target.Code()})
				}
			}
		}
	}

	if roll, err := w.System.RNG.Range(1, 2); err != nil || roll == 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "incite_failed",
			"Failed to incite the mob to violence.",
			map[string]any{"mob": mob.Code(), "target": target.Code()})
		return true, false
	}

	flushUnitOrders(w, mob)
	ctx.Engine.InterruptOrder(mob)
	if pl := w.Player(mob); pl != id.Zero {
		_ = orders.PrependOrder(w, pl, mob, "attack "+target.Code())
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "incite_success",
		fmt.Sprintf("%s will attack %s!", mob, target),
		map[string]any{"mob": mob.Code(), "target": target.Code()})
	return true, true
}

// --- Improve Opium Production [1631] (olympia/c2.c:v_improve_opium, d_improve_opium) ---

func startImproveOpium(ctx *sim.Context) (int, bool) {
	where := ctx.World.Subloc(ctx.Who)
	if we, ok := ctx.World.Get(where); !ok || we.Subkind != model.SubPoppyField {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "opium_wrong_loc",
			"Opium is produced only in poppy fields.", nil)
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishImproveOpium(ctx *sim.Context) (bool, bool) {
	where := ctx.World.Subloc(ctx.Who)
	we, ok := ctx.World.Get(where)
	if !ok || we.Subkind != model.SubPoppyField {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "opium_wrong_loc",
			"Not in a poppy field anymore.", nil)
		return true, false
	}
	if we.Misc == nil {
		we.Misc = &model.Misc{}
	}
	we.Misc.OpiumDouble = true
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "improve_opium",
		"Poppy field tended; opium production will double next month.",
		map[string]any{"loc": where.Code()})
	return true, true
}
