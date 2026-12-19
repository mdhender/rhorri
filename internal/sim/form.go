// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"slices"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// formCost is the Noble Points FORM spends (olympia/c1.c:noble_cost).
const formCost = 1

func (e *Engine) registerFormCommand() {
	e.Register(CommandSpec{Name: "form", Priority: 3, Start: cmdFormStart, Finish: cmdFormFinish})
}

// cmdFormStart implements FORM <unit> ["name"]: a noble standing directly in
// a city spends seven days and a Noble Point to form a new noble
// (olympia/c1.c:v_form).
func cmdFormStart(ctx *Context) (int, bool) {
	if !canForm(ctx) {
		return 0, false
	}
	return 7, true
}

// cmdFormFinish forms the noble, taking the requested unformed ID when it is
// one of the faction's, else the first it holds (olympia/c1.c:d_form).
func cmdFormFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	// INTENT: olympia/c1.c:d_form rechecks only NP. A stack leader can
	// carry the former away, so doc/r.texi "form" (ruling on #87) requires
	// the former to be directly in a city at completion too.
	if !canForm(ctx) {
		return true, false
	}
	pl := w.Player(ctx.Who)
	pe, _ := w.Get(pl)
	var want id.EntityID
	if len(ctx.Args) > 0 {
		want, _ = id.ParseBracketed(ctx.Args[0])
	}
	if want != id.Zero {
		if ent, ok := w.Get(want); ok && ent.Kind == model.KindChar && w.Player(want) == pl {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "form_already", "You've already created that noble.", nil)
			return true, false
		}
		if ent, ok := w.Get(want); !ok || ent.Kind != model.KindUnform || !slices.Contains(pe.Player.Unformed, want) {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "form_invalid_id",
				fmt.Sprintf("%s is not a valid unformed noble entity. I will use one of your unformed noble codes at random.", ctx.Args[0]), nil)
			want = id.Zero
		}
	}
	if want == id.Zero {
		if len(pe.Player.Unformed) == 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "form_none", "No further nobles may be formed this turn.", nil)
			return true, false
		}
		want = pe.Player.Unformed[0]
	}
	// The name is one argument, quoted when it has spaces (c1.c:v_form
	// uses parse[2]; doc/r.texi "name").
	name := "New noble"
	if len(ctx.Args) > 1 && strings.TrimSpace(ctx.Args[1]) != "" {
		name = ctx.Args[1]
	}

	// olympia/c1.c:form_new_noble
	former, _ := w.Get(ctx.Who)
	noble, _ := w.Get(want)
	noble.Kind = model.KindChar
	noble.Subkind = model.SubNone
	noble.Name = name
	noble.Char = &model.Character{
		Health:      100,
		Attack:      80,
		Defense:     80,
		BreakPoint:  50,
		Behind:      former.Char.Behind,
		FreshHire:   true,
		LoyaltyKind: model.LoyContract,
		LoyaltyRate: 500,
	}
	if err := w.SetWhere(want, w.Subloc(ctx.Who)); err != nil {
		return true, false
	}
	if err := w.SetLord(want, pl); err != nil {
		return true, false
	}
	if err := w.JoinStack(want, ctx.Who); err != nil {
		return true, false
	}
	pe.Player.Unformed = slices.DeleteFunc(pe.Player.Unformed, func(u id.EntityID) bool { return u == want })
	pe.Player.NoblePoints -= formCost
	w.TouchLoc(want)
	ctx.Engine.emitTarget(ctx.Who, want, model.EventGeneral, "form",
		fmt.Sprintf("%s %s stacks beneath us.", name, want.Bracketed()),
		map[string]any{"noble": want.Code(), "name": name})

	// INTENT: olympia/c1.c:form_new_noble never loads the new noble's
	// orders, so they wait for next turn; r.texi "form" says "As soon as the
	// new unit comes into existence, it will begin to execute its commands."
	ctx.Engine.LoadOrders(want)
	return true, true
}

func canForm(ctx *Context) bool {
	if loc, ok := ctx.World.Get(ctx.World.Subloc(ctx.Who)); !ok || loc.Subkind != model.SubCity {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "form_not_city", "Nobles may only be formed in cities.", nil)
		return false
	}
	pe, ok := ctx.World.Get(ctx.World.Player(ctx.Who))
	if !ok || pe.Player == nil || pe.Player.NoblePoints < formCost {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "form_needs_np",
			fmt.Sprintf("To form another noble requires %d Noble Point.", formCost), nil)
		return false
	}
	return true
}
