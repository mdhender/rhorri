// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

const (
	ItemSavage id.EntityID = 32
	ItemDrum   id.EntityID = 98

	// MaxSavages caps the savage stacks in the world (MAX_SAVAGES in
	// olympia/savage.c).
	MaxSavages = 200

	// UseKeyDrum is the use key of the drum [98] (use_drum in olympia/oly.h).
	UseKeyDrum = 7

	// maxSummonedSavages is how many summoned savage stacks one noble may
	// lead (olympia/savage.c:v_summon_savage).
	maxSummonedSavages = 3
)

// Why a savage answers a drum (the why argument of
// olympia/savage.c:call_savage, and the drum's speed).
const (
	SavageChallenge  = 0 // battle challenge: come and attack the drummer
	SavageCallToArms = 1 // call to arms: come and stack with the drummer
	SavageRaid       = 2 // come, drum for help, wait, then attack a structure
)

// CountSavages counts the savage stacks in the world.
func CountSavages(w *world.World) int {
	n := 0
	for _, c := range w.ByKind(model.KindChar) {
		if c.Char != nil && c.Char.UnitItem == ItemSavage {
			n++
		}
	}
	return n
}

// CallSavage raises a stack of savages in from, a province without sworn
// nobles, and sends it to to: to attack who, to stack with who for three
// months, or to raid the structure who (olympia/savage.c:call_savage). It
// reports whether savages came.
//
// INTENT: create_savage makes the stack with create_monster_stack, which
// gives it item_prog(item_savage), the bandit program, so
// olympia/npc.c:do_npc_orders never reaches auto_savage, which handles
// "case item_savage" under program 0, and raiding savages wander and
// breed as bandits. Drum-called savages run program 0, so auto_savage
// razes, drums, attacks, and disperses them as savage.c means.
//
// INTENT: call_savage has init_load_sup under #if 0, so savages called
// mid-month do nothing until the next month, when queue_npc_orders flushes
// a challenger's or raider's errand. doc/r.texi "Summon wild men [1332]"
// tells the noble to "allow time for the savage men to hear and follow the
// drumbeats" with "wait time 15"; called savages set out at once.
//
// A challenger or raider thinks once its errand is done, so it acts as a
// savage then rather than idling until the next month.
func CallSavage(e *sim.Engine, from, to, who id.EntityID, why int) bool {
	w := e.World
	if w.ControlledHumansHere(from) != id.Zero {
		return false
	}
	stack, err := w.CreateMonsterStack(ItemSavage, rnd(w, 4, 26), from)
	if err != nil {
		return false
	}
	stack.Char.NPCProg = 0
	_ = w.AddItem(stack.ID, ItemDrum, 1)
	q := func(format string, args ...any) {
		_ = orders.QueueOrder(w, w.Player(stack.ID), stack.ID, fmt.Sprintf(format, args...))
	}
	q("move %s", to.Code())
	switch why {
	case SavageChallenge:
		q("attack %s", who.Code())
		q("think")
	case SavageCallToArms:
		_ = w.SetLoyalty(stack.ID, model.LoySummon, 3)
		q("stack %s", who.Code())
	case SavageRaid:
		q("use %s %d", ItemDrum.Code(), SavageCallToArms)
		q("wait time %d", rnd(w, 35, 50))
		q("attack %s", who.Code())
		q("think")
	}
	e.LoadOrders(stack.ID)
	return true
}

// soundDrum beats who's drum at speed. In a province, the drumbeat is heard
// in every neighboring land province, and a challenge or call to arms
// brings savages from the first one that has any to spare
// (olympia/savage.c:v_use_drum).
func soundDrum(e *sim.Engine, who id.EntityID, speed int) bool {
	w := e.World
	where := w.Subloc(who)
	speedS := ""
	switch speed {
	case 1:
		speedS = "slow "
	case 2:
		speedS = "fast "
	}
	msg := fmt.Sprintf("%s sounds a %sdrumbeat.", entityName(w, who), speedS)
	e.Emit(who, model.EventSkill, "drum_sounded", msg, map[string]any{"speed": speed})
	e.EmitLocation(where, who, model.EventGeneral, "drum_sounded_loc", msg, nil)

	if w.LocDepth(where) != model.DepthProvince {
		e.EmitLocation(w.Subloc(where), who, model.EventGeneral, "drum_heard",
			capitalize(fmt.Sprintf("%sbeating drums may be heard coming from %s.", speedS, entityName(w, where))), nil)
		return true
	}

	summons := speed == SavageChallenge || speed == SavageCallToArms
	came := false
	exits := w.ExitsFromLocNSEW(who, w.Province(where))
	w.System.RNG.Shuffle(len(exits), func(i, j int) { exits[i], exits[j] = exits[j], exits[i] })
	for _, ex := range exits {
		if ex.Water {
			continue
		}
		e.EmitLocation(ex.Destination, who, model.EventGeneral, "drum_heard",
			capitalize(fmt.Sprintf("%sbeating drums may be heard to the %s.", speedS, ex.Direction.Opposite())), nil)
		if summons && !came && CountSavages(w) < MaxSavages && subkindOf(e, ex.Destination) != model.SubOcean {
			came = CallSavage(e, ex.Destination, where, who, speed)
		}
	}
	if !summons {
		return true
	}
	call := "battle challenge"
	if speed == SavageCallToArms {
		call = "call to arms"
	}
	if came {
		e.Emit(who, model.EventSkill, "drum_answered", fmt.Sprintf("Savages will surely respond to the %s.", call), nil)
	} else {
		e.Emit(who, model.EventSkill, "drum_unanswered", fmt.Sprintf("No savages are responding to the %s.", call), nil)
	}
	return true
}

// useDrum implements USE 98 [speed]: 0 (the default) is a battle
// challenge, 1 a call to arms, and 2 a fast beat that calls no one
// (olympia/savage.c:v_use_drum).
//
// INTENT: v_use_drum reads its speed from c->a, written for the
// cmd_shift that olympia/use.c:v_use_item has under #if 0, so c->a is
// always the drum's own number and no drumbeat ever calls savages. The
// speed is the argument after the drum, which auto_savage's "use 98 1"
// ("beat drums to attract other savages") and call_savage's why argument
// expect.
func useDrum(ctx *sim.Context) (int, bool) {
	return 0, soundDrum(ctx.Engine, ctx.Who, parseIntArg(ctx.Args, 1, SavageChallenge))
}

// startSummonSavage implements USE 1332: with a drum and fewer than three
// savage stacks behind it, the noble sounds a call to arms
// (olympia/savage.c:v_summon_savage).
func startSummonSavage(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if w.HasItem(who, ItemDrum) < 1 {
		e.Emit(who, model.EventSkill, "summon_savage_no_drum", "Must first make a drum with MAKE 98 1.", nil)
		return 0, false
	}
	n := 0
	for _, m := range w.StackMembers(who) {
		if me, ok := w.Get(m); ok && me.Subkind == model.SubNI && me.Char != nil && me.Char.UnitItem == ItemSavage {
			n++
		}
	}
	if n >= maxSummonedSavages {
		e.Emit(who, model.EventSkill, "summon_savage_limit", "You may only summon 3 savage stacks at a time.", nil)
		return 0, false
	}
	soundDrum(e, who, SavageCallToArms)
	return ctx.Cmd.Wait, true
}

// keepSavageCheck reports whether the target of USE 1333 is a bonded
// savage stack here (olympia/savage.c:keep_savage_check).
func keepSavageCheck(ctx *sim.Context) (id.EntityID, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target, ok := parseEntityArg(ctx.Args, 0)
	te, found := w.Get(target)
	if !ok || !found || te.Kind != model.KindChar || te.Char == nil || te.Char.UnitItem != ItemSavage {
		e.Emit(who, model.EventSkill, "keep_savage_not_savage", fmt.Sprintf("%s is not a group of savages.", target), nil)
		return id.Zero, false
	}
	if w.Subloc(target) != w.Subloc(who) {
		e.Emit(who, model.EventSkill, "keep_savage_not_here", fmt.Sprintf("%s is not here.", target), nil)
		return id.Zero, false
	}
	if te.Char.LoyaltyKind != model.LoySummon {
		e.Emit(who, model.EventSkill, "keep_savage_unbonded", fmt.Sprintf("%s is no longer bonded.", target), nil)
		return id.Zero, false
	}
	return target, true
}

func startKeepSavage(ctx *sim.Context) (int, bool) {
	if _, ok := keepSavageCheck(ctx); !ok {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

// finishKeepSavage adds two months to a savage stack's bond
// (olympia/savage.c:d_keep_savage).
//
// INTENT: d_keep_savage sets the bond to max(loyal_rate + 2, 4), at least
// four months and without limit; doc/r.texi "Persuade wild men to remain
// [1333]" says it adds two months "to a maximum of four months".
func finishKeepSavage(ctx *sim.Context) (bool, bool) {
	target, ok := keepSavageCheck(ctx)
	if !ok {
		return true, false
	}
	te, _ := ctx.World.Get(target)
	months := min(te.Char.LoyaltyRate+2, 4)
	_ = ctx.World.SetLoyalty(target, model.LoySummon, months)
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "keep_savage",
		fmt.Sprintf("%s will remain for %d months.", target, months),
		map[string]any{"savage": target.Code(), "months": months})
	return true, true
}

// rnd returns a random number in [lo, hi] from the world's generator.
func rnd(w *world.World, lo, hi int) int {
	n, err := w.System.RNG.Range(lo, hi)
	if err != nil {
		return lo
	}
	return n
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
