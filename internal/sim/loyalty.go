// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"strconv"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

func (e *Engine) registerLoyaltyCommands() {
	e.Register(CommandSpec{Name: "honor", Priority: 3, Start: cmdHonor})
	// INTENT: olympia/glob.c gives "honour" a one-day time and "honor" none;
	// doc/r.texi "honor" gives no time, and HONOUR is only its spelling.
	e.Register(CommandSpec{Name: "honour", Priority: 3, Start: cmdHonor})
	e.Register(CommandSpec{Name: "oath", Priority: 3, Start: cmdOath})
	e.Register(CommandSpec{Name: "swear", Priority: 1, Start: cmdSwear})
	e.Register(CommandSpec{Name: "terrorize", Priority: 3, Start: cmdTerrorizeStart, Finish: cmdTerrorizeFinish})
}

func loyalString(ch *model.Entity) string {
	return fmt.Sprintf("%s-%d", ch.Char.LoyaltyKind, ch.Char.LoyaltyRate)
}

// cmdHonor implements HONOR <amount>: a noble spends its own gold to raise
// its contract loyalty, turning fear into contract (olympia/swear.c:v_honor).
func cmdHonor(ctx *Context) (int, bool) {
	w := ctx.World
	amount := 0
	if len(ctx.Args) > 0 {
		amount, _ = strconv.Atoi(ctx.Args[0])
	}
	// INTENT: olympia/swear.c:v_honor refuses only 0, so a negative amount
	// reaches charge and u.c:sub_item's assert(qty >= 0) and crashes the
	// turn; a gift must be positive.
	if amount <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "honor_no_amount", "Must specify an amount of gold to use as a gift.", nil)
		return 0, false
	}
	me, _ := w.Get(ctx.Who)
	if me.Char.LoyaltyKind == model.LoyOath {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "honor_declined",
			fmt.Sprintf("%s graciously declines the offer.", me.Name), nil)
		return 0, false
	}
	if w.HasItem(ctx.Who, ItemGold) < amount {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "honor_no_gold", fmt.Sprintf("Do not have %d gold.", amount), nil)
		return 0, false
	}
	w.SubItem(ctx.Who, ItemGold, amount)
	if me.Char.LoyaltyKind != model.LoyContract {
		me.Char.LoyaltyKind, me.Char.LoyaltyRate = model.LoyContract, 0
	}
	me.Char.LoyaltyRate += amount
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "honor",
		fmt.Sprintf("%s now bound with %s.", me.Name, loyalString(me)),
		map[string]any{"gold": amount, "loyalty": loyalString(me)})
	return 0, true
}

// cmdOath implements OATH <1|2>: the faction spends Noble Points to bind a
// noble by oath; oath-1 rises to oath-2 for one more point
// (olympia/swear.c:v_oath).
func cmdOath(ctx *Context) (int, bool) {
	w := ctx.World
	me, _ := w.Get(ctx.Who)
	pe, ok := w.Get(w.Player(ctx.Who))
	if !ok || pe.Player == nil {
		return 0, false
	}
	flag := 1
	if len(ctx.Args) > 0 {
		if v, err := strconv.Atoi(ctx.Args[0]); err == nil {
			flag = min(max(v, 1), 2)
		}
	}
	lk, lr := me.Char.LoyaltyKind, me.Char.LoyaltyRate
	if lk == model.LoyOath && lr >= 2 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "oath_max",
			fmt.Sprintf("%s already is at %s, the maximum loyalty.", me.Name, loyalString(me)), nil)
		return 0, false
	}
	if flag == 2 && lk == model.LoyOath && lr == 1 {
		flag = 1
	}
	cost := flag
	np := pe.Player.NoblePoints
	if np < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "oath_no_np", fmt.Sprintf("Player %s has no Noble Points.", pe.ID.Code()), nil)
		return 0, false
	}
	if np < cost {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "oath_short_np",
			fmt.Sprintf("Player %s only has %d Noble Points.", pe.ID.Code(), np), nil)
		cost = np
	}
	if lk != model.LoyOath {
		me.Char.LoyaltyKind, me.Char.LoyaltyRate = model.LoyOath, 0
	}
	me.Char.LoyaltyRate += cost
	pe.Player.NoblePoints -= cost
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "oath",
		fmt.Sprintf("%s now bound with %s.", me.Name, loyalString(me)),
		map[string]any{"np": cost, "loyalty": loyalString(me)})
	return 1, true
}

// cmdSwear refuses SWEAR: olympia/swear.c:v_swear removes it from the game
// and doc/r.texi does not list it.
func cmdSwear(ctx *Context) (int, bool) {
	ctx.Engine.emit(ctx.Who, model.EventOrder, "swear_removed", "The SWEAR order has been removed from the game.", nil)
	return 0, false
}

// terrorizeTarget checks TERRORIZE <who> <severity> at its start and end:
// the target is a prisoner of our stack, or our own unit stacked beneath us
// without oath loyalty (olympia/swear.c:v_terrorize, d_terrorize).
func terrorizeTarget(ctx *Context, start bool) (id.EntityID, bool) {
	w := ctx.World
	var target id.EntityID
	if len(ctx.Args) > 0 {
		target, _ = id.ParseBracketed(ctx.Args[0])
	}
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar || te.Char == nil || !w.CharHere(ctx.Who, target) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "terrorize_not_here", fmt.Sprintf("%s is not here.", target), nil)
		return id.Zero, false
	}
	if w.IsPrisoner(target) {
		if w.StackLeader(target) != w.StackLeader(ctx.Who) {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "terrorize_not_prisoner",
				fmt.Sprintf("%s is not a prisoner of %s.", target.Code(), ctx.Who.Bracketed()), nil)
			return id.Zero, false
		}
		if start && w.IsNPC(target) {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "terrorize_npc", "NPC's cannot swear to player factions.", nil)
			return id.Zero, false
		}
		return target, true
	}
	if w.Player(target) != w.Player(ctx.Who) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "terrorize_foreign",
			fmt.Sprintf("%s does not belong to our faction.", target.Code()), nil)
		return id.Zero, false
	}
	if !w.StackedBeneath(ctx.Who, target) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "terrorize_not_beneath", "Unit to be terrorized must be stacked beneath us.", nil)
		return id.Zero, false
	}
	if te.Char.LoyaltyKind == model.LoyOath {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "terrorize_oath",
			"Oathbound units do not need to have their loyalty reinforced through terror.", nil)
		return id.Zero, false
	}
	return target, true
}

func cmdTerrorizeStart(ctx *Context) (int, bool) {
	if me, _ := ctx.World.Get(ctx.Who); me.Char.LoyaltyKind == model.LoyFear {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "terrorize_fear", "Units of fear loyalty may not terrorize.", nil)
		return 0, false
	}
	if _, ok := terrorizeTarget(ctx, true); !ok {
		return 0, false
	}
	return 7, true
}

// cmdTerrorizeFinish wounds the target by the severity, then binds our own
// unit by fear or gives a prisoner a severity-percent chance to join us
// (olympia/swear.c:terrorize_vassal, terrorize_prisoner).
func cmdTerrorizeFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	target, ok := terrorizeTarget(ctx, false)
	if !ok {
		return true, false
	}
	severity := 1
	if len(ctx.Args) > 1 {
		if v, err := strconv.Atoi(ctx.Args[1]); err == nil && v > 1 {
			severity = v
		}
	}
	prisoner := w.IsPrisoner(target)
	ctx.Engine.AddCharDamage(target, severity, ctx.Who)
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar || te.Char == nil || te.Char.Health == 0 {
		return true, false
	}
	if !prisoner {
		if te.Char.LoyaltyKind != model.LoyFear {
			te.Char.LoyaltyKind, te.Char.LoyaltyRate = model.LoyFear, 0
		}
		te.Char.LoyaltyRate += severity
		ctx.Engine.emitTarget(ctx.Who, target, model.EventGeneral, "terrorize",
			fmt.Sprintf("%s now bound with %s.", te.Name, loyalString(te)),
			map[string]any{"severity": severity, "loyalty": loyalString(te)})
		return true, true
	}

	ctx.Engine.emit(ctx.Who, model.EventGeneral, "terrorize_health",
		fmt.Sprintf("Health of %s is now %d.", te.Name, te.Char.Health), nil)
	if te.Char.LoyaltyKind != model.LoyOath {
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= severity {
			oldPl := w.Player(target)
			if w.UnitDeserts(target, w.Player(ctx.Who), model.LoyFear, severity) == nil {
				// The new lord's orders replace the old one's (swear.c:set_lord).
				ctx.Engine.TransferOrders(target, oldPl)
				te.Char.FreshHire = true
				ctx.Engine.emitTarget(ctx.Who, target, model.EventGeneral, "terrorize_converted",
					fmt.Sprintf("%s has been convinced to join us.", te.Name),
					map[string]any{"loyalty": loyalString(te)})
				return true, true
			}
		}
	}
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "terrorize_refused",
		fmt.Sprintf("%s refuses to swear fealty to us.", te.Name), nil)
	return true, true
}
