// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"slices"
	"strconv"

	"rhorri/internal/catalog"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

// Economy-related item and skill IDs (internal/catalog/data/).
const (
	ItemWildHorse   id.EntityID = 51
	ItemRidingHorse id.EntityID = 52
	ItemLanaBark    id.EntityID = 64
	ItemAviniaLeaf  id.EntityID = 65
	ItemSpinyRoot   id.EntityID = 66
	ItemFarrenstone id.EntityID = 67
	ItemYew         id.EntityID = 68
	ItemMallornWood id.EntityID = 70
	ItemPretusBones id.EntityID = 71
	ItemIron        id.EntityID = 79
	ItemMithril     id.EntityID = 82
	ItemGateCrystal id.EntityID = 83
	ItemFish        id.EntityID = 87
	ItemOpium       id.EntityID = 93

	SkillCloakTrade id.EntityID = 1232
	SkillTrading    id.EntityID = 1800
	SkillAvoidTaxes id.EntityID = 1832

	defaultMarketAge = 12
	maxOpiumEcon     = 7
)

var opiumSchedule = [maxOpiumEcon + 1]struct {
	qty  int
	cost int
}{
	{15, 17},
	{28, 17},
	{37, 18},
	{50, 18},
	{55, 19},
	{66, 19},
	{70, 20},
	{80, 20},
}

func (e *Engine) registerTradeSubsystem() {
	e.Register(CommandSpec{Name: "buy", Priority: 0, Start: cmdBuy})
	e.Register(CommandSpec{Name: "sell", Priority: 0, Start: cmdSell})

	e.OnDailyStart(func(eng *Engine) {
		eng.MatchAllTrades()
	})
	e.OnPostMonth(func(eng *Engine) {
		UpdateMarkets(eng.World)
		UpdateBounties(eng.World)
		eng.emit(id.Zero, model.EventTrade, "markets_updated", "Monthly city and guild markets updated.", nil)
	})
}

// MarketHere returns the enclosing market location (city or Trader's Guild) for
// who, or id.Zero if who is not in a market (olympia/buy.c:market_here).
func MarketHere(w *world.World, who id.EntityID) id.EntityID {
	cur := who
	for steps := 0; cur != id.Zero && steps < 64; steps++ {
		ent, ok := w.Get(cur)
		if !ok {
			return id.Zero
		}
		if ent.Subkind == model.SubCity {
			return cur
		}
		if ent.Subkind == model.SubGuild && ent.Subloc != nil && ent.Subloc.Guild == SkillTrading {
			return cur
		}
		if w.IsShip(cur) {
			return id.Zero
		}
		cur = ent.Where
	}
	return id.Zero
}

func cmdBuy(ctx *Context) (int, bool) {
	return handleTradeOrder(ctx, model.TradeBuy)
}

func cmdSell(ctx *Context) (int, bool) {
	return handleTradeOrder(ctx, model.TradeSell)
}

// handleTradeOrder implements BUY and SELL <item> <qty> [price] [have-left] [cloak]
// (olympia/buy.c:v_buy, v_sell).
func handleTradeOrder(ctx *Context, kind model.TradeKind) (int, bool) {
	verb := "BUY"
	if kind == model.TradeSell {
		verb = "SELL"
	}
	if len(ctx.Args) < 2 {
		ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error", fmt.Sprintf("%s requires item and quantity.", verb), nil)
		return 0, false
	}
	itemID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error", fmt.Sprintf("Invalid item %q.", ctx.Args[0]), nil)
		return 0, false
	}
	it := ctx.Engine.itemDef(itemID)
	if it == nil {
		ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error", fmt.Sprintf("%s is not a known item.", itemID), nil)
		return 0, false
	}
	if itemID == ItemGold {
		ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error", "Cannot buy or sell gold.", nil)
		return 0, false
	}
	if it.Ungiveable {
		ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error", fmt.Sprintf("Cannot trade %s.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}

	qty, err := strconv.Atoi(ctx.Args[1])
	if err != nil || qty < 0 {
		ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error", fmt.Sprintf("Invalid quantity %q.", ctx.Args[1]), nil)
		return 0, false
	}

	cost := 1
	if len(ctx.Args) >= 3 {
		c, err := strconv.Atoi(ctx.Args[2])
		if err != nil {
			ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error", fmt.Sprintf("Invalid price %q.", ctx.Args[2]), nil)
			return 0, false
		}
		if c > 1 {
			cost = c
		}
	}

	haveLeft := 0
	if len(ctx.Args) >= 4 {
		hl, err := strconv.Atoi(ctx.Args[3])
		if err != nil || hl < 0 {
			ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error", fmt.Sprintf("Invalid have-left %q.", ctx.Args[3]), nil)
			return 0, false
		}
		haveLeft = hl
	}

	cloak := false
	if len(ctx.Args) >= 5 {
		cl, err := strconv.Atoi(ctx.Args[4])
		if err == nil && cl != 0 {
			if ctx.World.HasSkill(ctx.Who, SkillCloakTrade) != model.SkillKnown {
				ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_error",
					fmt.Sprintf("Must know %s to conceal trades.", SkillCloakTrade), nil)
				return 0, false
			}
			cloak = true
		}
	}

	ent, ok := ctx.World.Get(ctx.Who)
	if !ok {
		return 0, false
	}

	if qty == 0 {
		removed := removeTrade(ent, kind, itemID)
		if removed {
			ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_clear",
				fmt.Sprintf("Cleared pending %s for %s.", kind, ctx.Engine.itemName(itemID)),
				map[string]any{"kind": kind.String(), "item": itemID.Code()})
		} else {
			ctx.Engine.emit(ctx.Who, model.EventTrade, "trade_clear_none",
				fmt.Sprintf("No pending %s for %s.", kind, ctx.Engine.itemName(itemID)),
				map[string]any{"kind": kind.String(), "item": itemID.Code()})
		}
		return 0, true
	}

	tr := upsertTrade(ent, kind, itemID)
	tr.Qty = qty
	tr.Cost = cost
	tr.HaveLeft = haveLeft
	tr.Cloak = cloak

	code := "trade_buy_order"
	if kind == model.TradeSell {
		code = "trade_sell_order"
	}
	ctx.Engine.emit(ctx.Who, model.EventTrade, code,
		fmt.Sprintf("Try to %s %d %s for %d gold each.", kind, qty, ctx.Engine.itemName(itemID), cost),
		map[string]any{"kind": kind.String(), "item": itemID.Code(), "qty": qty, "cost": cost, "have_left": haveLeft})
	return 0, true
}

func findTrade(ent *model.Entity, kind model.TradeKind, item id.EntityID) *model.Trade {
	for i := range ent.Trades {
		if ent.Trades[i].Kind == kind && ent.Trades[i].Item == item {
			return &ent.Trades[i]
		}
	}
	return nil
}

func upsertTrade(ent *model.Entity, kind model.TradeKind, item id.EntityID) *model.Trade {
	if t := findTrade(ent, kind, item); t != nil {
		return t
	}
	ent.Trades = append(ent.Trades, model.Trade{
		Kind: kind,
		Item: item,
	})
	return &ent.Trades[len(ent.Trades)-1]
}

func removeTrade(ent *model.Entity, kind model.TradeKind, item id.EntityID) bool {
	for i := range ent.Trades {
		if ent.Trades[i].Kind == kind && ent.Trades[i].Item == item {
			ent.Trades = slices.Delete(ent.Trades, i, i+1)
			return true
		}
	}
	return false
}

func deleteCityTradesForItem(ent *model.Entity, item id.EntityID) {
	kept := ent.Trades[:0]
	for _, t := range ent.Trades {
		if t.Item != item {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		ent.Trades = nil
	} else {
		ent.Trades = kept
	}
}

type tradeRef struct {
	who   id.EntityID
	trade *model.Trade
}

// MatchAllTrades resolves compatible BUY/SELL orders in every market location
// (olympia/buy.c:match_all_trades, resolve_trades_here).
func (e *Engine) MatchAllTrades() {
	for _, loc := range e.World.ByKind(model.KindLoc) {
		if MarketHere(e.World, loc.ID) == loc.ID {
			e.resolveTradesHere(loc.ID)
		}
	}
}

func (e *Engine) resolveTradesHere(where id.EntityID) {
	w := e.World
	loc, ok := w.Get(where)
	if !ok {
		return
	}

	var buyers, sellers []tradeRef
	collect := func(ent *model.Entity) {
		for i := range ent.Trades {
			t := &ent.Trades[i]
			if t.Qty <= 0 {
				continue
			}
			switch t.Kind {
			case model.TradeBuy:
				buyers = append(buyers, tradeRef{who: ent.ID, trade: t})
			case model.TradeSell:
				sellers = append(sellers, tradeRef{who: ent.ID, trade: t})
			}
		}
	}

	for _, cid := range w.AllCharHere(where) {
		ch, ok := w.Get(cid)
		if !ok || ch.Char == nil || ch.Char.Prisoner || ch.Char.Moving > 0 {
			continue
		}
		collect(ch)
	}
	collect(loc)

	if len(buyers) == 0 || len(sellers) == 0 {
		return
	}

	// Deterministic order: buyers high-to-low price then ascending EntityID;
	// sellers low-to-high price then ascending EntityID.
	slices.SortFunc(buyers, func(a, b tradeRef) int {
		if a.trade.Cost != b.trade.Cost {
			return b.trade.Cost - a.trade.Cost
		}
		if a.who < b.who {
			return -1
		}
		if a.who > b.who {
			return 1
		}
		return 0
	})
	slices.SortFunc(sellers, func(a, b tradeRef) int {
		if a.trade.Cost != b.trade.Cost {
			return a.trade.Cost - b.trade.Cost
		}
		if a.who < b.who {
			return -1
		}
		if a.who > b.who {
			return 1
		}
		return 0
	})

	curBuyer := 0
	for curBuyer < len(buyers) {
		b := buyers[curBuyer]
		if b.trade.Qty <= 0 {
			curBuyer++
			continue
		}

		traded := false
		for curSeller := 0; curSeller < len(sellers) && b.trade.Qty > 0; curSeller++ {
			s := sellers[curSeller]
			if s.who == b.who || s.trade.Item != b.trade.Item || s.trade.Qty <= 0 {
				continue
			}

			// Compute next-best competing bid for auction clearing price.
			nextBid := 0
			for nb := curBuyer + 1; nb < len(buyers); nb++ {
				ob := buyers[nb]
				if ob.who != s.who && ob.trade.Item == b.trade.Item && ob.trade.Qty > 0 && ob.trade.Cost > nextBid {
					if e.reduceTradeQty(ob, ob.trade.Cost) > 0 {
						nextBid = ob.trade.Cost
					}
				}
			}
			clearCost := 0
			if nextBid > 0 {
				clearCost = nextBid + 1
			}
			if e.attemptTrade(where, b, s, clearCost) {
				traded = true
			}
		}

		if traded {
			curBuyer = 0
		} else {
			curBuyer++
		}
	}

	// Prune exhausted player trades cleanly.
	for _, cid := range w.AllCharHere(where) {
		if ch, ok := w.Get(cid); ok {
			pruneEmptyTrades(ch)
		}
	}
}

func pruneEmptyTrades(ent *model.Entity) {
	if len(ent.Trades) == 0 {
		return
	}
	kept := ent.Trades[:0]
	for _, t := range ent.Trades {
		if t.Qty > 0 {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		ent.Trades = nil
	} else {
		ent.Trades = kept
	}
}

func (e *Engine) reduceTradeQty(ref tradeRef, unitCost int) int {
	ent, ok := e.World.Get(ref.who)
	if !ok {
		return 0
	}
	if ent.Kind == model.KindLoc {
		return ref.trade.Qty
	}
	if ref.trade.Kind == model.TradeBuy {
		if unitCost <= 0 {
			return 0
		}
		avail := e.World.HasItem(ref.who, ItemGold) - ref.trade.HaveLeft
		if avail <= 0 {
			return 0
		}
		return min(ref.trade.Qty, avail/unitCost)
	}
	if ref.trade.Kind == model.TradeSell {
		avail := e.World.HasItem(ref.who, ref.trade.Item) - ref.trade.HaveLeft
		if avail <= 0 {
			return 0
		}
		return min(ref.trade.Qty, avail)
	}
	return 0
}

func (e *Engine) attemptTrade(where id.EntityID, buyer, seller tradeRef, minCost int) bool {
	w := e.World
	unitPrice := minCost
	if unitPrice == 0 || unitPrice < seller.trade.Cost {
		unitPrice = seller.trade.Cost
	}
	if buyer.trade.Cost < unitPrice || seller.trade.Cost > buyer.trade.Cost {
		return false
	}

	// INTENT: olympia/buy.c:281 calls reduce_qty(buyer, seller->cost) instead of
	// reduce_qty(buyer, cost), which can overcharge a buyer when auction bidding
	// raises cost above seller->cost. Use unitPrice so buyers never spend beyond
	// their available gold minus HaveLeft.
	buyerQty := e.reduceTradeQty(buyer, unitPrice)
	sellerQty := e.reduceTradeQty(seller, unitPrice)
	qty := min(buyerQty, sellerQty)
	if qty <= 0 {
		return false
	}

	totalCost := unitPrice * qty
	itemID := buyer.trade.Item

	buyerEnt, _ := w.Get(buyer.who)
	sellerEnt, _ := w.Get(seller.who)
	if buyerEnt == nil || sellerEnt == nil {
		return false
	}

	// Calculate city market tax (olympia/buy.c:318-326).
	// Rulers of the province (may_rule_here) are exempt from market taxes.
	tariff := 0
	var taxRecipient id.EntityID
	if loc, ok := w.Get(where); ok && loc.Subloc != nil && loc.Subloc.TaxMarket > 0 && sellerEnt.Kind != model.KindLoc {
		exempt := e.MayRuleHere != nil && e.MayRuleHere(seller.who, where)
		if !exempt {
			tariff = (totalCost * loc.Subloc.TaxMarket) / 100
			if w.HasSkill(seller.who, SkillAvoidTaxes) == model.SkillKnown {
				tariff /= 2
			}
			if tariff > 0 {
				if garr := findProvinceGarrison(w, w.Province(where)); garr != id.Zero {
					taxRecipient = garr
				} else {
					taxRecipient = where
				}
			}
		}
	}

	buyer.trade.Qty -= qty
	seller.trade.Qty -= qty

	switch {
	case buyerEnt.Kind == model.KindLoc:
		_ = w.AddItem(seller.who, ItemGold, totalCost-tariff)
		w.SubItem(seller.who, itemID, qty)
		if itemID == ItemOpium {
			provID := w.Province(buyer.who)
			if provID != id.Zero {
				treasury := min(totalCost, w.HasItem(provID, ItemGold))
				if totalCost-treasury > 0 {
					kill := min(qty, w.HasItem(provID, ItemPeasant))
					if kill > 0 {
						w.SubItem(provID, ItemPeasant, kill)
					}
				}
			}
		}
	case sellerEnt.Kind == model.KindLoc:
		// A Bargaining artifact earns a discount from a market
		// (olympia/buy.c:380).
		if art := w.HasArtifact(buyer.who, model.ArtBargain, 0, 0, false); art != id.Zero {
			discount := totalCost * w.ArtifactOf(art).Param1 / 100
			totalCost -= discount
			e.emit(buyer.who, model.EventTrade, "trade_bargain",
				fmt.Sprintf("The merchant admires your artifact and gives you a %d discount.", discount),
				map[string]any{"discount": discount})
		}
		w.SubItem(buyer.who, ItemGold, totalCost)
		// A market's unique item (a book or ring) moves to the buyer
		// (move_item in olympia/buy.c).
		if ie, ok := w.Get(itemID); ok && ie.Item != nil && ie.Item.WhoHas == seller.who {
			w.SubItem(seller.who, itemID, qty)
			ie.Item.WhoHas = buyer.who
		}
		_ = w.AddItem(buyer.who, itemID, qty)
	default:
		w.SubItem(buyer.who, ItemGold, totalCost)
		_ = w.AddItem(seller.who, ItemGold, totalCost-tariff)
		w.SubItem(seller.who, itemID, qty)
		_ = w.AddItem(buyer.who, itemID, qty)
	}

	if tariff > 0 && taxRecipient != id.Zero {
		_ = w.AddItem(taxRecipient, ItemGold, tariff)
		e.emitTarget(seller.who, taxRecipient, model.EventTrade, "trade_tax",
			fmt.Sprintf("Paid %d gold in market tax at %s.", tariff, where),
			map[string]any{"tariff": tariff, "where": where.Code(), "recipient": taxRecipient.Code()})
	}

	itemName := e.itemName(itemID)
	if buyerEnt.Kind != model.KindLoc {
		e.emitTarget(buyer.who, seller.who, model.EventTrade, "trade_bought",
			fmt.Sprintf("Bought %d %s for %d gold (%d each).", qty, itemName, totalCost, unitPrice),
			map[string]any{"item": itemID.Code(), "qty": qty, "unit_price": unitPrice, "total": totalCost})
	}
	if sellerEnt.Kind != model.KindLoc {
		e.emitTarget(seller.who, buyer.who, model.EventTrade, "trade_sold",
			fmt.Sprintf("Sold %d %s for %d gold (%d each, net %d).", qty, itemName, totalCost, unitPrice, totalCost-tariff),
			map[string]any{"item": itemID.Code(), "qty": qty, "unit_price": unitPrice, "total": totalCost, "tariff": tariff})
	}

	return true
}

func findProvinceGarrison(w *world.World, provID id.EntityID) id.EntityID {
	if provID == id.Zero {
		return id.Zero
	}
	prov, ok := w.Get(provID)
	if !ok {
		return id.Zero
	}
	for _, cid := range prov.Here {
		if c, ok := w.Get(cid); ok && c.Kind == model.KindChar && c.Subkind == model.SubGarrison {
			return cid
		}
	}
	return id.Zero
}

// DoProduction populates active BUY/SELL market orders on where from its
// PRODUCE/CONSUME definitions (olympia/trading.c:do_production).
func DoProduction(w *world.World, where id.EntityID, override bool) {
	loc, ok := w.Get(where)
	if !ok {
		return
	}
	// Snapshot existing trades because upsertTrade may append to loc.Trades.
	snapshot := slices.Clone(loc.Trades)
	thisMonth := w.System.Clock.Month()
	nextMonth := (thisMonth % 8) + 1 // 1..8

	for _, t := range snapshot {
		if t.Qty <= 0 {
			continue
		}
		if t.Kind == model.TradeProduce {
			if t.MonthProd > 0 && !override && nextMonth != t.MonthProd {
				continue
			}
			dst := upsertTrade(loc, model.TradeSell, t.Item)
			if dst.Qty < t.Qty {
				dst.Qty = t.Qty
			}
			dst.Cost = t.Cost
			dst.Cloak = t.Cloak
			dst.OldQty = dst.Qty
		} else if t.Kind == model.TradeConsume {
			dst := upsertTrade(loc, model.TradeBuy, t.Item)
			if dst.Qty < t.Qty {
				dst.Qty = t.Qty
			}
			dst.Cost = t.Cost
			dst.Cloak = t.Cloak
			dst.OldQty = dst.Qty
		}
	}
}

// UpdateMarkets runs monthly market turnover for all Trader's Guilds and cities
// (olympia/trading.c:update_markets, update_market, add_trade_goods,
// olympia/buy.c:opium_market_delta).
func UpdateMarkets(w *world.World) {
	if w == nil || w.System.RNG == nil {
		return
	}

	// 1. Trader's Guilds
	for _, g := range w.BySubkind(model.SubGuild) {
		if g.Subloc != nil && g.Subloc.Guild == SkillTrading {
			updateMarket(w, g)
			addTradeGoods(w, g)
		}
	}

	// 2. Cities
	for _, city := range w.BySubkind(model.SubCity) {
		if city.Subloc == nil {
			city.Subloc = &model.Sublocation{}
		}
		// INTENT: olympia/trading.c:732 checks has_item(where, item_peasant) on
		// the city itself, whereas peasants are stored on the enclosing province
		// (as in update_small_city_trades line 358). Check the province's peasant count.
		provID := w.Province(city.ID)
		peasants := 0
		if provID != id.Zero {
			peasants = w.HasItem(provID, ItemPeasant)
		}
		if peasants > 9500 {
			updateBigCityTrades(w, city)
		} else {
			updateSmallCityTrades(w, city, peasants)
		}

		// All cities buy 1..10 wild horses.
		if qty, err := w.System.RNG.Range(1, 10); err == nil {
			bp := itemBasePrice(w, ItemWildHorse, 15)
			updateCityTrade(city, model.TradeConsume, ItemWildHorse, qty, bp, 0)
		}

		updateMarket(w, city)
		opiumMarketDelta(w, city)

		reg := w.Region(city.ID)
		faery := reg != id.Zero && reg == w.System.FaeryRegion
		clouds := reg != id.Zero && reg == w.System.CloudRegion
		hades := reg != id.Zero && reg == w.System.HadesRegion
		if faery || clouds {
			tradeSuffuseRing(w, city)
		}
		if !faery && !clouds && !hades {
			addScrolls(w, city)
		}
	}
}

// bountiesPerCity is how many monster bounties each city posts
// (olympia/day.c:update_bounties).
const bountiesPerCity = 3

// UpdateBounties keeps three monster bounties posted in every city outside
// Faery, Hades, and the Cloudlands: a city buys the parts of monsters,
// such as rat tails, at their base price. Excess bounties are dropped, and
// new ones replace those that went unfulfilled long enough to age out of
// the market (olympia/day.c:update_bounties, add_bounty).
//
// INTENT: update_bounties drops only the CONSUME half of an excess bounty
// and leaves its BUY in the market for good; both halves go.
func UpdateBounties(w *world.World) {
	if w == nil || w.System.RNG == nil {
		return
	}
	for _, city := range w.BySubkind(model.SubCity) {
		reg := w.Region(city.ID)
		if reg != id.Zero && (reg == w.System.FaeryRegion || reg == w.System.HadesRegion || reg == w.System.CloudRegion) {
			continue
		}
		var posted []id.EntityID
		for _, t := range city.Trades {
			if t.Kind == model.TradeConsume && w.ItemSubkind(t.Item) == model.SubAnimalPart {
				posted = append(posted, t.Item)
			}
		}
		for _, part := range posted[min(len(posted), bountiesPerCity):] {
			deleteCityTradesForItem(city, part)
		}
		for range bountiesPerCity - len(posted) {
			addBounty(w, city)
		}
	}
}

// addBounty posts a bounty in city for the part of a random wild beast,
// picked as often as such beasts roam the wilderness, that the city is not
// already buying, giving up after 1000 tries as add_bounty's assert does
// (olympia/day.c:add_bounty).
func addBounty(w *world.World, city *model.Entity) {
	var part id.EntityID
	for range 1000 {
		beast := w.RandomBeast(model.SubNone)
		def := w.ItemDef(beast)
		if def == nil || def.AnimalPart == id.Zero || findTrade(city, model.TradeBuy, def.AnimalPart) != nil {
			continue
		}
		part = def.AnimalPart
		break
	}
	if part == id.Zero {
		return
	}
	qty, _ := w.System.RNG.Range(5, 20)
	cost := itemBasePrice(w, part, 1)
	for _, kind := range []model.TradeKind{model.TradeConsume, model.TradeBuy} {
		t := upsertTrade(city, kind, part)
		t.Qty, t.OldQty, t.Cost = qty, qty, cost
	}
}

// tradeSuffuseRing offers a one-charge Destroy Monster ring in a city of
// Faery or the Cloudlands, one month in three, when none is for sale
// (olympia/buy.c:trade_suffuse_ring).
func tradeSuffuseRing(w *world.World, city *model.Entity) {
	for _, t := range city.Trades {
		if a := w.ArtifactOf(t.Item); a != nil && a.Type == model.ArtDestroy && t.Kind == model.TradeSell && t.Qty > 0 {
			return
		}
	}
	if roll, _ := w.System.RNG.Range(1, 3); roll < 3 {
		return
	}
	ring, err := w.NewSuffuseRing(city.ID)
	if err != nil {
		return
	}
	step, _ := w.System.RNG.Range(0, 12)
	city.Trades = append(city.Trades, model.Trade{Kind: model.TradeSell, Item: ring.ID, Qty: 1, Cost: 450 + step*50})
}

// addScrolls offers a new book of instruction in a city half the time,
// while it sells fewer than the game's NumBooks (olympia/buy.c:add_scrolls).
// NumBooks defaults to 0, which offers none, as options.num_books does.
func addScrolls(w *world.World, city *model.Entity) {
	found := 0
	for _, t := range city.Trades {
		if def := w.ItemDef(t.Item); def != nil && def.Magic != nil && len(def.Magic.MayStudy) > 0 {
			found++
		}
	}
	if found >= w.System.NumBooks {
		return
	}
	if roll, _ := w.System.RNG.Range(1, 100); roll > scrollChance {
		return
	}
	book, err := w.MakeTeachBook(city.ID, false, true, model.SubBook)
	if err != nil {
		return
	}
	step, _ := w.System.RNG.Range(0, 6)
	cost := 100 + book.Item.Magic.OrbUseCount*25 + step*50
	book.Item.BasePrice = cost
	city.Trades = append(city.Trades, model.Trade{Kind: model.TradeSell, Item: book.ID, Qty: 1, Cost: cost})
}

// scrollChance is the percent chance a book appears in a city each month
// (SCROLL_CHANCE in olympia/oly3.h).
const scrollChance = 50

func itemBasePrice(w *world.World, itemID id.EntityID, fallback int) int {
	if it := w.ItemDef(itemID); it != nil && it.BasePrice > 0 {
		return it.BasePrice
	}
	return fallback
}

func updateCityTrade(city *model.Entity, kind model.TradeKind, item id.EntityID, qty, cost, monthProd int) {
	if qty <= 0 {
		return
	}
	t := upsertTrade(city, kind, item)
	t.Qty = qty
	if t.Cost == 0 {
		t.Cost = cost
	}
	t.MonthProd = monthProd
}

func updateBigCityTrades(w *world.World, city *model.Entity) {
	deleteCityTradesForItem(city, ItemWood)
	deleteCityTradesForItem(city, ItemStone)
	rareItems := []id.EntityID{
		ItemLanaBark, ItemPretusBones, ItemMallornWood,
		ItemYew, ItemFarrenstone, ItemSpinyRoot, ItemAviniaLeaf,
	}
	for _, itemID := range rareItems {
		qty, _ := w.System.RNG.Range(1, 5)
		updateCityTrade(city, model.TradeConsume, itemID, qty, itemBasePrice(w, itemID, 25), 0)
	}
}

func updateSmallCityTrades(w *world.World, city *model.Entity, peasants int) {
	amount := (10000 - peasants) / 400
	if amount < 2 {
		amount = 2
	}
	updateCityTrade(city, model.TradeConsume, ItemWood, amount/2, itemBasePrice(w, ItemWood, 13), 0)
	updateCityTrade(city, model.TradeConsume, ItemStone, amount, itemBasePrice(w, ItemStone, 8), 0)
}

func updateMarket(w *world.World, loc *model.Entity) {
	r := w.System.RNG

	// Pass 1: adjust prices & counters on existing BUY/SELL entries.
	var toDelete []id.EntityID
	for i := range loc.Trades {
		t := &loc.Trades[i]
		if t.Item == ItemOpium || (t.Kind != model.TradeSell && t.Kind != model.TradeBuy) {
			continue
		}
		pctRoll, _ := r.Range(1, 11)
		change := (t.Cost * (9 + pctRoll)) / 100
		if change < 1 {
			change = 1
		}
		otherKind := model.TradeConsume
		if t.Kind == model.TradeSell {
			change = -change
			otherKind = model.TradeProduce
		}

		other := findTrade(loc, otherKind, t.Item)
		if t.OldQty == 0 || t.OldQty == t.Qty {
			t.Counter++
			t.Cost += change
			if other != nil {
				other.Cost += change
			}
		} else {
			t.Counter = 0
			t.Cost -= change
			if other != nil {
				other.Cost -= change
			}
		}

		// INTENT: update_market ages out only trade goods and unique
		// items, so a bounty stays forever; doc/r.texi "Monsters" says "An
		// unfulfilled bounty will eventually be dropped and replaced with
		// a different bounty", so unsold animal parts age out as well.
		it := w.ItemDef(t.Item)
		if t.Counter > defaultMarketAge && ((it != nil && it.TradeGood > 0) || w.ItemSubkind(t.Item) == model.SubAnimalPart) {
			toDelete = append(toDelete, t.Item)
			continue
		}

		bp := 0
		if it != nil {
			bp = it.BasePrice
		}
		if bp > 0 {
			if t.Cost > bp*2 {
				t.Cost = bp * 2
			}
			if t.Cost < bp/2 {
				t.Cost = bp / 2
			}
		} else {
			if t.Cost < 1 {
				t.Cost = 1
			}
			if t.Cost > 50 {
				t.Cost = 50
			}
		}
		if other != nil {
			other.Cost = t.Cost
		}
		t.OldQty = t.Qty
	}
	for _, itemID := range toDelete {
		deleteCityTradesForItem(loc, itemID)
	}

	// Pass 2: replenish BUY/SELL from CONSUME/PRODUCE.
	snapshot := slices.Clone(loc.Trades)
	thisMonth := w.System.Clock.Month()
	nextMonth := (thisMonth % 8) + 1

	for _, t := range snapshot {
		if t.Item == ItemOpium || (t.Kind != model.TradeConsume && t.Kind != model.TradeProduce) {
			continue
		}
		if t.Qty <= 0 {
			removeTrade(loc, t.Kind, t.Item)
			continue
		}
		if t.Kind == model.TradeProduce && t.MonthProd > 0 && nextMonth != t.MonthProd {
			continue
		}
		otherKind := model.TradeSell
		if t.Kind == model.TradeConsume {
			otherKind = model.TradeBuy
		}
		dst := upsertTrade(loc, otherKind, t.Item)
		if dst.Qty < t.Qty {
			it := w.ItemDef(t.Item)
			if it != nil && it.TradeGood > 0 {
				step := t.Qty / 8
				if step < 1 {
					step = 1
				}
				dst.Qty += step
				if dst.Qty > t.Qty {
					dst.Qty = t.Qty
				}
			} else {
				dst.Qty = t.Qty
			}
			dst.OldQty = dst.Qty
		}
		dst.Cost = t.Cost
		dst.Cloak = t.Cloak
	}
}

func addTradeGoods(w *world.World, guild *model.Entity) {
	produceCount := 0
	consumeCount := 0
	for _, t := range guild.Trades {
		switch t.Kind {
		case model.TradeProduce:
			produceCount++
		case model.TradeConsume:
			consumeCount++
		}
	}
	for range max(0, 3-produceCount) {
		addRandomTradeGood(w, guild, model.TradeProduce)
	}
	for range max(0, 3-consumeCount) {
		addRandomTradeGood(w, guild, model.TradeConsume)
	}
}

func addRandomTradeGood(w *world.World, guild *model.Entity, kind model.TradeKind) {
	itemID := randomTradeGood(w, guild)
	if itemID == id.Zero {
		return
	}
	it := w.ItemDef(itemID)
	if it == nil || it.TradeGood <= 0 {
		return
	}
	qty := it.TradeGood
	cost := it.BasePrice
	if cost < 1 {
		cost = 10
	}
	p := upsertTrade(guild, kind, itemID)
	p.Qty = qty
	p.Cost = cost

	activeKind := model.TradeSell
	if kind == model.TradeConsume {
		activeKind = model.TradeBuy
	}
	a := upsertTrade(guild, activeKind, itemID)
	a.Qty = max(1, qty/8)
	a.Cost = cost
	a.OldQty = a.Qty
}

func randomTradeGood(w *world.World, guild *model.Entity) id.EntityID {
	// Collect eligible trade goods from catalog in deterministic sorted order.
	cat := w.Catalog
	if cat == nil {
		cat, _ = catalog.Default()
	}
	if cat == nil {
		return id.Zero
	}
	totalWeight := 0
	var chosen id.EntityID
	for _, itemID := range cat.ItemIDs() {
		ent := cat.Item(itemID)
		if ent == nil || ent.Item == nil || ent.Item.TradeGood <= 0 {
			continue
		}
		if findTrade(guild, model.TradeProduce, itemID) != nil || findTrade(guild, model.TradeConsume, itemID) != nil {
			continue
		}
		totalWeight += ent.Item.TradeGood
		roll, err := w.System.RNG.Range(1, totalWeight)
		if err == nil && roll <= ent.Item.TradeGood {
			chosen = itemID
		}
	}
	return chosen
}

func opiumMarketDelta(w *world.World, city *model.Entity) {
	if city.Subloc == nil {
		city.Subloc = &model.Sublocation{}
	}
	if t := findTrade(city, model.TradeBuy, ItemOpium); t != nil {
		if t.Qty < 1 {
			city.Subloc.OpiumEcon++
		} else if t.Qty >= opiumSchedule[city.Subloc.OpiumEcon].qty {
			city.Subloc.OpiumEcon--
		}
	}
	if city.Subloc.OpiumEcon > maxOpiumEcon {
		city.Subloc.OpiumEcon = maxOpiumEcon
	}
	if city.Subloc.OpiumEcon < 0 {
		city.Subloc.OpiumEcon = 0
	}

	sched := opiumSchedule[city.Subloc.OpiumEcon]
	c := upsertTrade(city, model.TradeConsume, ItemOpium)
	c.Qty = sched.qty
	c.Cost = sched.cost
	c.Cloak = true

	b := upsertTrade(city, model.TradeBuy, ItemOpium)
	b.Qty = sched.qty
	b.Cost = sched.cost
	b.OldQty = sched.qty
	b.Cloak = true
}
