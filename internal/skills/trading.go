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

// --- Smuggle Goods [1830] & Smuggle Men [1831] (olympia/trading.c:779-869) ---

func startSmuggle(ctx *sim.Context, ef model.EffectType, label string) (int, bool) {
	flag := parseIntArg(ctx.Args, 0, 0)
	active := ctx.World.GetEffect(ctx.Who, ef, 0) != 0
	if flag != 0 && active {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "smuggle_already_on",
			fmt.Sprintf("You are already prepared to smuggle %s.", label), nil)
		return 0, false
	}
	if flag == 0 && !active {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "smuggle_not_on",
			"You are not smuggling at this time.", nil)
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishSmuggle(ctx *sim.Context, ef model.EffectType, label string) (bool, bool) {
	flag := parseIntArg(ctx.Args, 0, 0)
	active := ctx.World.GetEffect(ctx.Who, ef, 0) != 0
	if flag != 0 {
		if active {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "smuggle_already_on",
				fmt.Sprintf("You are already prepared to smuggle %s.", label), nil)
			return true, false
		}
		_ = ctx.World.AddEffect(ctx.Who, model.Effect{Type: ef, Days: -1, Data: 1})
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "smuggle_on",
			fmt.Sprintf("You are now prepared to smuggle %s.", label),
			map[string]any{"kind": label})
		return true, true
	}
	if !active {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "smuggle_not_on",
			"You are not smuggling at this time.", nil)
		return true, false
	}
	ctx.World.DeleteEffect(ctx.Who, ef, 0)
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "smuggle_off",
		fmt.Sprintf("You are no longer smuggling %s.", label),
		map[string]any{"kind": label})
	return true, true
}

func startSmuggleGoods(ctx *sim.Context) (int, bool) {
	return startSmuggle(ctx, model.EffectSmuggleGoods, "goods")
}

func finishSmuggleGoods(ctx *sim.Context) (bool, bool) {
	return finishSmuggle(ctx, model.EffectSmuggleGoods, "goods")
}

func startSmuggleMen(ctx *sim.Context) (int, bool) {
	return startSmuggle(ctx, model.EffectSmuggleMen, "men")
}

func finishSmuggleMen(ctx *sim.Context) (bool, bool) {
	return finishSmuggle(ctx, model.EffectSmuggleMen, "men")
}

// --- Market Manipulation [1802-1805] (olympia/trading.c:936-1340) ---

func findMarketTrade(w *world.World, where, good id.EntityID, buySell bool) *model.Trade {
	le, ok := w.Get(where)
	if !ok {
		return nil
	}
	for i := range le.Trades {
		t := &le.Trades[i]
		if t.Item != good {
			continue
		}
		if buySell && (t.Kind == model.TradeBuy || t.Kind == model.TradeSell) {
			return t
		}
		if !buySell && (t.Kind == model.TradeProduce || t.Kind == model.TradeConsume) {
			return t
		}
	}
	return nil
}

func checkMarketGood(ctx *sim.Context, requireProd bool) (id.EntityID, *model.Trade, *model.Trade, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	if sim.MarketHere(w, where) == id.Zero {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "market_required",
			"You must be in a market to use this skill.", nil)
		return id.Zero, nil, nil, false
	}
	good, ok := parseEntityArg(ctx.Args, 0)
	if !ok {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "market_not_traded",
			"That good is not traded here.", nil)
		return id.Zero, nil, nil, false
	}
	t := findMarketTrade(w, where, good, true)
	p := findMarketTrade(w, where, good, false)
	if t == nil || (requireProd && p == nil) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "market_not_traded",
			"That good is not traded here.",
			map[string]any{"item": good.Code()})
		return id.Zero, nil, nil, false
	}
	return good, t, p, true
}

func startIncreaseDemand(ctx *sim.Context) (int, bool) {
	good, _, _, ok := checkMarketGood(ctx, false)
	if !ok {
		return 0, false
	}
	ctx.Cmd.Target = good
	return ctx.Cmd.Wait, true
}

func finishIncreaseDemand(ctx *sim.Context) (bool, bool) {
	good, t, p, ok := checkMarketGood(ctx, false)
	if !ok {
		return true, false
	}
	it := ctx.Engine.ItemDef(good)
	if it == nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "market_error", "Unknown trade good.", nil)
		return true, false
	}
	if it.BasePrice*2 <= t.Cost {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "demand_capped",
			fmt.Sprintf("The demand for %s is straining the market and cannot be further increased.", ctx.Engine.ItemName(good)),
			map[string]any{"item": good.Code(), "price": t.Cost})
		return true, false
	}
	r, err := ctx.World.System.RNG.Range(1, 3)
	if err != nil {
		return true, false
	}
	change := max((t.Cost*(5+r))/100, 1)
	t.Cost += change
	if p != nil {
		p.Cost += change
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "demand_increased",
		fmt.Sprintf("The demand for %s increases; the new price is %d gold.", ctx.Engine.ItemName(good), t.Cost),
		map[string]any{"item": good.Code(), "price": t.Cost, "delta": change})
	return true, true
}

func startDecreaseDemand(ctx *sim.Context) (int, bool) {
	good, _, _, ok := checkMarketGood(ctx, false)
	if !ok {
		return 0, false
	}
	ctx.Cmd.Target = good
	return ctx.Cmd.Wait, true
}

func finishDecreaseDemand(ctx *sim.Context) (bool, bool) {
	good, t, p, ok := checkMarketGood(ctx, false)
	if !ok {
		return true, false
	}
	it := ctx.Engine.ItemDef(good)
	if it == nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "market_error", "Unknown trade good.", nil)
		return true, false
	}
	if it.BasePrice/2 >= t.Cost {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "demand_floored",
			fmt.Sprintf("The demand for %s has bottomed out and cannot be further decreased.", ctx.Engine.ItemName(good)),
			map[string]any{"item": good.Code(), "price": t.Cost})
		return true, false
	}
	r, err := ctx.World.System.RNG.Range(1, 3)
	if err != nil {
		return true, false
	}
	change := max((t.Cost*(5+r))/100, 1)
	t.Cost -= change
	if p != nil {
		p.Cost -= change
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "demand_decreased",
		fmt.Sprintf("The demand for %s decreases; the new price is %d gold.", ctx.Engine.ItemName(good), t.Cost),
		map[string]any{"item": good.Code(), "price": t.Cost, "delta": -change})
	return true, true
}

func calcSupplyDelta(w *world.World, annualQty int) int {
	r, err := w.System.RNG.Range(1, 19)
	if err != nil {
		return 0
	}
	change := (float64(annualQty/8) * float64(14+r)) / 100.0
	if change < 1 {
		if roll, err := w.System.RNG.Range(1, 100); err == nil && float64(roll) < change*100 {
			return 1
		}
		return 0
	}
	return int(change)
}

func startIncreaseSupply(ctx *sim.Context) (int, bool) {
	good, _, _, ok := checkMarketGood(ctx, true)
	if !ok {
		return 0, false
	}
	ctx.Cmd.Target = good
	return ctx.Cmd.Wait, true
}

func finishIncreaseSupply(ctx *sim.Context) (bool, bool) {
	good, t, p, ok := checkMarketGood(ctx, true)
	if !ok {
		return true, false
	}
	it := ctx.Engine.ItemDef(good)
	if it == nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "market_error", "Unknown trade good.", nil)
		return true, false
	}
	if it.TradeGood > 0 && it.TradeGood <= t.Qty {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "supply_capped",
			fmt.Sprintf("The supply of %s is exhausted and cannot be further increased.", ctx.Engine.ItemName(good)),
			map[string]any{"item": good.Code(), "qty": t.Qty})
		return true, false
	}
	delta := calcSupplyDelta(ctx.World, p.Qty)
	t.Qty += delta
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "supply_increased",
		fmt.Sprintf("The supply of %s increases; the new amount available is %d.", ctx.Engine.ItemName(good), t.Qty),
		map[string]any{"item": good.Code(), "qty": t.Qty, "delta": delta})
	return true, true
}

func startDecreaseSupply(ctx *sim.Context) (int, bool) {
	good, _, _, ok := checkMarketGood(ctx, true)
	if !ok {
		return 0, false
	}
	ctx.Cmd.Target = good
	return ctx.Cmd.Wait, true
}

func finishDecreaseSupply(ctx *sim.Context) (bool, bool) {
	good, t, p, ok := checkMarketGood(ctx, true)
	if !ok {
		return true, false
	}
	if ctx.Engine.ItemDef(good) == nil {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "market_error", "Unknown trade good.", nil)
		return true, false
	}
	if t.Qty < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "supply_floored",
			fmt.Sprintf("The supply of %s cannot be further decreased.", ctx.Engine.ItemName(good)),
			map[string]any{"item": good.Code(), "qty": t.Qty})
		return true, false
	}
	delta := calcSupplyDelta(ctx.World, p.Qty)
	t.Qty = max(t.Qty-delta, 0)
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "supply_decreased",
		fmt.Sprintf("The supply of %s decreases; the new amount available is %d.", ctx.Engine.ItemName(good), t.Qty),
		map[string]any{"item": good.Code(), "qty": t.Qty, "delta": -delta})
	return true, true
}

// --- Hide Item [1891] (olympia/trading.c:v_hide_item, d_hide_item) ---

func isUniqueItem(w *world.World, item id.EntityID) bool {
	ent, ok := w.Get(item)
	return ok && ent.Kind == model.KindItem && ent.Item != nil && ent.Item.WhoHas != id.Zero
}

func moveHiddenUnique(w *world.World, from, to, item id.EntityID) {
	w.SubItem(from, item, 1)
	_ = w.AddItem(to, item, 1)
	if ie, ok := w.Get(item); ok && ie.Item != nil {
		ie.Item.WhoHas = to
	}
}

func unhideExistingItem(ctx *sim.Context, what id.EntityID) {
	w := ctx.World
	w.DeleteEffect(ctx.Who, model.EffectHideItem, 0)
	if isUniqueItem(w, what) {
		moveHiddenUnique(w, ensureIndepPlayer(w), ctx.Who, what)
	} else {
		_ = w.AddItem(ctx.Who, what, 1)
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "item_unhidden",
		fmt.Sprintf("You unhide one %s.", ctx.Engine.ItemName(what)),
		map[string]any{"item": what.Code()})
}

func startHideItem(ctx *sim.Context) (int, bool) {
	item, hasArg := parseEntityArg(ctx.Args, 0)
	if !hasArg || item == id.Zero {
		if ctx.World.GetEffect(ctx.Who, model.EffectHideItem, 0) == 0 {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_item_none",
				"You don't have anything to unhide.", nil)
			return 0, false
		}
		ctx.Cmd.Target = id.Zero
		return ctx.Cmd.Wait, true
	}
	ie := entity(ctx.Engine, item)
	if ie == nil || ie.Kind != model.KindItem {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_item_invalid",
			"You can't hide such a thing.", nil)
		return 0, false
	}
	if ctx.World.HasItem(ctx.Who, item) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_item_missing",
			"You do not have that item to hide.", nil)
		return 0, false
	}
	ctx.Cmd.Target = item
	return ctx.Cmd.Wait, true
}

func finishHideItem(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	item := ctx.Cmd.Target
	what := id.EntityID(w.GetEffect(ctx.Who, model.EffectHideItem, 0))

	if item == id.Zero {
		if what == id.Zero {
			ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_item_none",
				"You don't have anything to unhide.", nil)
			return true, false
		}
		unhideExistingItem(ctx, what)
		return true, true
	}

	ie := entity(ctx.Engine, item)
	if ie == nil || ie.Kind != model.KindItem {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_item_invalid",
			"You can't hide such a thing.", nil)
		return true, false
	}
	if w.HasItem(ctx.Who, item) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_item_missing",
			"You do not have that item to hide.", nil)
		return true, false
	}

	if what != id.Zero {
		unhideExistingItem(ctx, what)
	}
	if isUniqueItem(w, item) {
		moveHiddenUnique(w, ctx.Who, ensureIndepPlayer(w), item)
	} else {
		w.SubItem(ctx.Who, item, 1)
	}
	_ = w.AddEffect(ctx.Who, model.Effect{
		Type: model.EffectHideItem,
		Days: 1,
		Data: int(item),
	})
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "item_hidden",
		fmt.Sprintf("You hide one %s.", ctx.Engine.ItemName(item)),
		map[string]any{"item": item.Code()})
	return true, true
}

// --- Hide Money [1890] (olympia/trading.c:v_hide_money, d_hide_money) ---

func startHideMoney(ctx *sim.Context) (int, bool) {
	amount := parseIntArg(ctx.Args, 0, 0)
	if amount < 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_money_error",
			"Amount to hide must not be negative.", nil)
		return 0, false
	}
	what := ctx.World.GetEffect(ctx.Who, model.EffectHideMoney, 0)
	if amount == 0 && what == 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_money_none",
			"You don't have any money to unhide.", nil)
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishHideMoney(ctx *sim.Context) (bool, bool) {
	w := ctx.World
	amount := parseIntArg(ctx.Args, 0, 0)
	if amount < 0 {
		return true, false
	}
	what := w.GetEffect(ctx.Who, model.EffectHideMoney, 0)
	if amount == 0 && what == 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "hide_money_none",
			"You don't have any money to unhide.", nil)
		return true, false
	}

	// INTENT: olympia/trading.c:1508 overwrites `what = has_item(who, gold)`
	// when `what + gold < amount` instead of capping `amount = what + gold`,
	// which fails to charge gold and creates free hidden gold; it also leaves a
	// 0-gold EffectHideMoney behind when unhiding to 0. Cap amount to total
	// available gold and delete the effect cleanly when amount reaches 0.
	avail := w.HasItem(ctx.Who, ItemGold)
	if what+avail < amount {
		amount = what + avail
	}
	if delta := amount - what; delta > 0 {
		charge(w, ctx.Who, delta)
	} else if delta < 0 {
		_ = w.AddItem(ctx.Who, ItemGold, -delta)
	}
	w.DeleteAllEffects(ctx.Who, model.EffectHideMoney, 0)
	if amount > 0 {
		_ = w.AddEffect(ctx.Who, model.Effect{
			Type: model.EffectHideMoney,
			Days: 1,
			Data: amount,
		})
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "money_hidden",
		fmt.Sprintf("You now have %d gold in hiding.", amount),
		map[string]any{"gold": amount})
	return true, true
}

// --- Encourage Population Growth [1390] (olympia/produce.c:v_grow_pop, d_grow_pop) ---

func checkGrowPop(ctx *sim.Context) (id.EntityID, bool) {
	w := ctx.World
	prov := w.Province(ctx.Who)
	if prov == id.Zero || prov != w.Subloc(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "grow_pop_wrong_loc",
			"You must be in the province to encourage the population to grow.", nil)
		return id.Zero, false
	}
	if w.HasItem(prov, ItemPeasant) < 100 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "grow_pop_no_peasants",
			"There are not enough peasants here to encourage.", nil)
		return id.Zero, false
	}
	return prov, true
}

func startGrowPop(ctx *sim.Context) (int, bool) {
	if _, ok := checkGrowPop(ctx); !ok {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishGrowPop(ctx *sim.Context) (bool, bool) {
	prov, ok := checkGrowPop(ctx)
	if !ok {
		return true, false
	}
	_ = ctx.World.AddEffect(prov, model.Effect{
		Type: model.EffectGrow,
		Days: 30,
		Data: 1,
	})
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "grow_pop",
		"You encourage the peasants to procreate more.",
		map[string]any{"loc": prov.Code()})
	return true, true
}
