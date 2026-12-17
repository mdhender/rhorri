// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Alchemy item IDs (olympia/oly.h).
const (
	ItemFarrenstone id.EntityID = 67
	ItemLead        id.EntityID = 102
)

const (
	leadToGoldMaxQty = 20
	leadToGoldRate   = 10
	dataLeadQty      = "lead_qty"
)

// newPotion creates a unique unlabeled potion item in who's inventory with
// useKey set (olympia/alchem.c:new_potion).
func newPotion(e *sim.Engine, who id.EntityID, useKey int) (id.EntityID, bool) {
	w := e.World
	name := "Magic potion"
	if roll, err := w.System.RNG.Range(1, 2); err == nil && roll == 2 {
		name = "Strange potion"
	}
	ent, err := w.CreateUniqueItem(who, model.SubNone, name)
	if err != nil {
		e.Emit(who, model.EventSkill, "brew_failed", "Attempt to brew potion failed.", nil)
		return id.Zero, false
	}
	ent.Item.Weight = 1
	ent.Item.Magic = &model.ItemMagic{
		Creator: who,
		UseKey:  useKey,
	}
	e.Emit(who, model.EventSkill, "brew_produced",
		fmt.Sprintf("Produced one %s.", ent.Name),
		map[string]any{"item": ent.ID.Code(), "name": ent.Name})
	return ent.ID, true
}

func startBrew(ctx *sim.Context) (int, bool) {
	return ctx.Cmd.Wait, true
}

func finishBrew(useKey int) func(ctx *sim.Context) (bool, bool) {
	return func(ctx *sim.Context) (bool, bool) {
		_, ok := newPotion(ctx.Engine, ctx.Who, useKey)
		return true, ok
	}
}

func destroyPotion(w *world.World, who, item id.EntityID) {
	w.SubItem(who, item, 1)
	if ie, ok := w.Get(item); ok && ie.Item != nil && ie.Item.WhoHas == who {
		ie.Item.WhoHas = id.Zero
		_ = w.Remove(item)
	}
}

// --- Drinking potions via USE <item> (olympia/alchem.c:v_use_*) ---

func useHealPotion(ctx *sim.Context, item id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil {
		return 0, false
	}
	destroyPotion(w, who, item)
	if ch.Char.Health == 100 && !ch.Char.Sick {
		e.Emit(who, model.EventSkill, "potion_heal_none",
			fmt.Sprintf("%s drinks the potion... Nothing happens.", entityName(w, who)),
			map[string]any{"item": item.Code()})
		return 0, true
	}
	ch.Char.Sick = false
	ch.Char.Health = 100
	e.Emit(who, model.EventSkill, "potion_heal",
		fmt.Sprintf("%s drinks the potion and is immediately healed of all wounds!", entityName(w, who)),
		map[string]any{"item": item.Code()})
	return 0, true
}

func useDeathPotion(ctx *sim.Context, item id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil {
		return 0, false
	}
	destroyPotion(w, who, item)
	ch.Char.Sick = true
	e.Emit(who, model.EventSkill, "potion_death",
		fmt.Sprintf("%s drinks the potion... It's poison!", entityName(w, who)),
		map[string]any{"item": item.Code(), "damage": 50})
	e.AddCharDamage(who, 50, id.Zero)
	return 0, true
}

func useFieryPotion(ctx *sim.Context, item id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	destroyPotion(w, who, item)
	roll, err := w.System.RNG.Range(1, 10)
	if err != nil {
		roll = 5
	}
	dmg := 10 + roll
	e.Emit(who, model.EventSkill, "potion_fiery",
		fmt.Sprintf("%s drinks the potion... It burns horribly!", entityName(w, who)),
		map[string]any{"item": item.Code(), "damage": dmg})
	e.AddCharDamage(who, dmg, id.Zero)
	return 0, true
}

func useSlavePotion(ctx *sim.Context, item id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	var creator id.EntityID
	if ie, ok := w.Get(item); ok && ie.Item != nil && ie.Item.Magic != nil {
		creator = ie.Item.Magic.Creator
	}
	destroyPotion(w, who, item)

	ce, ok := w.Get(creator)
	creatorPlayer := id.Zero
	if ok && ce.Kind == model.KindChar {
		creatorPlayer = w.Player(creator)
	}
	if !ok || ce.Kind != model.KindChar || creatorPlayer == id.Zero ||
		creatorPlayer == w.Player(who) || w.GetEffect(who, model.EffectGuardLoyalty, 0) != 0 {
		e.Emit(who, model.EventSkill, "potion_slave_none",
			fmt.Sprintf("%s drinks the potion... Nothing happens.", entityName(w, who)),
			map[string]any{"item": item.Code()})
		return 0, true
	}
	if err := w.UnitDeserts(who, creatorPlayer, model.LoyContract, 250); err != nil {
		e.Emit(who, model.EventSkill, "potion_slave_none",
			fmt.Sprintf("%s drinks the potion... Nothing happens.", entityName(w, who)),
			map[string]any{"item": item.Code()})
		return 0, true
	}
	e.Emit(who, model.EventSkill, "potion_slave",
		fmt.Sprintf("%s is suddenly overcome with an irresistible desire to serve %s.",
			entityName(w, who), entityName(w, creator)),
		map[string]any{"item": item.Code(), "creator": creator.Code(), "new_lord": creatorPlayer.Code()})
	return 0, true
}

func useWeightlessnessPotion(ctx *sim.Context, item id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	destroyPotion(w, who, item)
	if w.GetEffect(who, model.EffectWeightlessness, 0) > 0 {
		e.Emit(who, model.EventSkill, "potion_weightless_already",
			fmt.Sprintf("%s is already weightless.", entityName(w, who)),
			map[string]any{"item": item.Code()})
		return 0, true
	}
	if err := w.AddEffect(who, model.Effect{Type: model.EffectWeightlessness, Days: 7, Data: 1}); err != nil {
		e.Emit(who, model.EventSkill, "potion_weightless_none",
			"Oddly enough, the potion has no effect.", map[string]any{"item": item.Code()})
		return 0, true
	}
	e.Emit(who, model.EventSkill, "potion_weightless",
		fmt.Sprintf("%s feels weightless!", entityName(w, who)),
		map[string]any{"item": item.Code(), "days": 7})
	return 0, true
}

// --- Turn lead into gold [1533] (olympia/alchem.c:v_lead_to_gold, d_lead_to_gold) ---

func startLeadToGold(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if w.HasItem(who, ItemFarrenstone) < 1 {
		e.Emit(who, model.EventSkill, "lead_to_gold_error",
			fmt.Sprintf("Requires one %s.", e.ItemName(ItemFarrenstone)), nil)
		return 0, false
	}
	have := w.HasItem(who, ItemLead)
	amount := parseIntArg(ctx.Args, 0, 0)
	// INTENT: olympia/alchem.c:v_lead_to_gold clamps amount to qty and then
	// ignores amount by setting qty = min(qty, 20); doc/r.texi "Turn lead into
	// gold [1533]" says amount chooses how many lead (up to 20) to convert.
	if amount <= 0 || amount > have {
		amount = have
	}
	qty := min(amount, leadToGoldMaxQty)
	if qty <= 0 {
		e.Emit(who, model.EventSkill, "lead_to_gold_error",
			fmt.Sprintf("Don't have any %s.", e.ItemName(ItemLead)), nil)
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataLeadQty] = qty
	return ctx.Cmd.Wait, true
}

func finishLeadToGold(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if w.HasItem(who, ItemFarrenstone) < 1 {
		e.Emit(who, model.EventSkill, "lead_to_gold_error",
			fmt.Sprintf("Requires one %s.", e.ItemName(ItemFarrenstone)), nil)
		return true, false
	}
	qty := min(ctx.Cmd.Data[dataLeadQty], w.HasItem(who, ItemLead))
	if qty <= 0 {
		e.Emit(who, model.EventSkill, "lead_to_gold_error",
			fmt.Sprintf("Don't have any %s.", e.ItemName(ItemLead)), nil)
		return true, false
	}
	gold := qty * leadToGoldRate
	w.SubItem(who, ItemLead, qty)
	w.SubItem(who, ItemFarrenstone, 1)
	_ = w.AddItem(who, ItemGold, gold)
	e.Emit(who, model.EventSkill, "lead_to_gold",
		fmt.Sprintf("Turned %d %s into %d gold.", qty, e.ItemName(ItemLead), gold),
		map[string]any{"lead": qty, "gold": gold})
	return true, true
}
