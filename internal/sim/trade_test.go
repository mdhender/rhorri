// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"maps"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/mapgen"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

func TestTradeUnitToUnitAndHaveLeft(t *testing.T) {
	sc := NewScenario(t, 10, 20)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Marketville", prov.ID)
	p1 := sc.AddPlayer(500, "BuyerCo", 10)
	p2 := sc.AddPlayer(501, "SellerCo", 10)
	buyer := sc.AddNoble(5000, p1.ID, city.ID, "Buyer")
	seller := sc.AddNoble(5001, p2.ID, city.ID, "Seller")

	sc.Give(buyer.ID, sim.ItemGold, 200)
	sc.Give(seller.ID, sim.ItemWood, 10)

	// Buyer wants 10 wood at up to 20g each, keeping 100g reserve (can afford 100/15 = 6).
	// Seller offers 10 wood at 15g each, keeping 6 wood (can sell 4).
	// Expected fill: 4 wood at 15g = 60g.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuy %d 10 20 100\nend\n", p1.ID, buyer.ID, sim.ItemWood))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %d 10 15 6\nend\n", p2.ID, seller.ID, sim.ItemWood))
	sc.RunTurn()

	if got := sc.World.HasItem(buyer.ID, sim.ItemWood); got != 4 {
		t.Fatalf("buyer wood = %d, want 4", got)
	}
	if got := sc.World.HasItem(buyer.ID, sim.ItemGold); got != 140 {
		t.Fatalf("buyer gold = %d, want 140", got)
	}
	if got := sc.World.HasItem(seller.ID, sim.ItemWood); got != 6 {
		t.Fatalf("seller wood = %d, want 6", got)
	}
	if got := sc.World.HasItem(seller.ID, sim.ItemGold); got != 60 {
		t.Fatalf("seller gold = %d, want 60", got)
	}
}

func TestTradeUnitToCityAndCancelOrder(t *testing.T) {
	sc := NewScenario(t, 11, 22)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Port", prov.ID)
	city.Trades = []model.Trade{
		{Kind: model.TradeSell, Item: sim.ItemIron, Qty: 5, Cost: 30, OldQty: 5},
		{Kind: model.TradeBuy, Item: sim.ItemWood, Qty: 10, Cost: 12, OldQty: 10},
	}

	p1 := sc.AddPlayer(500, "Merchant", 10)
	u := sc.AddNoble(5000, p1.ID, city.ID, "Trader")
	sc.Give(u.ID, sim.ItemGold, 100) // can afford 3 iron at 30g = 90g
	sc.Give(u.ID, sim.ItemWood, 4)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuy %d 5 35\nsell %d 4 10\nend\n",
		p1.ID, u.ID, sim.ItemIron, sim.ItemWood))
	sc.RunTurn()

	// Trader starts with 100g, buys 3 iron @30g (-90g), sells 4 wood @10g (+40g -> 50g),
	// then buys a 4th iron @30g (-30g -> 20g), leaving 1 iron still pending.
	if got := sc.World.HasItem(u.ID, sim.ItemIron); got != 4 {
		t.Fatalf("iron = %d, want 4", got)
	}
	if got := sc.World.HasItem(u.ID, sim.ItemWood); got != 0 {
		t.Fatalf("wood = %d, want 0", got)
	}
	if got := sc.World.HasItem(u.ID, sim.ItemGold); got != 20 {
		t.Fatalf("gold = %d, want 20", got)
	}

	// Cancel remaining pending iron buy with qty 0.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuy %d 0\nend\n", p1.ID, u.ID, sim.ItemIron))
	sc.RunTurn()
	for _, tr := range u.Trades {
		if tr.Kind == model.TradeBuy && tr.Item == sim.ItemIron {
			t.Fatalf("expected pending iron buy to be cleared, still have %+v", tr)
		}
	}
}

func TestTradeAuctionIntentAffordability(t *testing.T) {
	// INTENT: olympia/buy.c:281 calls reduce_qty(buyer, seller->cost) instead of
	// reduce_qty(buyer, cost), which could overcharge when auction bidding raises
	// the clearing price above seller->cost.
	sc := NewScenario(t, 12, 23)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "AuctionTown", prov.ID)
	p1 := sc.AddPlayer(500, "P1", 10)
	p2 := sc.AddPlayer(501, "P2", 10)
	p3 := sc.AddPlayer(502, "P3", 10)
	b1 := sc.AddNoble(5000, p1.ID, city.ID, "HighBid")
	b2 := sc.AddNoble(5001, p2.ID, city.ID, "SecondBid")
	s1 := sc.AddNoble(5002, p3.ID, city.ID, "Seller")

	// Seller asks 10g for 5 iron.
	// SecondBid bids 19g (with 100g), so clearing price is 20g.
	// HighBid bids 25g for 5 iron, but only has 50g -> at clearing price 20g, can only buy 2 (40g), NOT 5!
	sc.Give(s1.ID, sim.ItemIron, 5)
	sc.Give(b1.ID, sim.ItemGold, 50)
	sc.Give(b2.ID, sim.ItemGold, 100)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuy %d 5 25\nend\n", p1.ID, b1.ID, sim.ItemIron))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuy %d 5 19\nend\n", p2.ID, b2.ID, sim.ItemIron))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %d 5 10\nend\n", p3.ID, s1.ID, sim.ItemIron))
	sc.RunTurn()

	if got := sc.World.HasItem(b1.ID, sim.ItemIron); got != 2 {
		t.Fatalf("HighBid iron = %d, want 2", got)
	}
	if got := sc.World.HasItem(b1.ID, sim.ItemGold); got != 10 {
		t.Fatalf("HighBid gold = %d, want 10 (never negative)", got)
	}
	if got := sc.World.HasItem(b2.ID, sim.ItemIron); got != 3 {
		t.Fatalf("SecondBid iron = %d, want 3 (bought remaining at 10g)", got)
	}
}

func TestTradeMarketTaxesAndAvoidTaxes(t *testing.T) {
	sc := NewScenario(t, 13, 24)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "TaxCity", prov.ID)
	city.Subloc.TaxMarket = 20 // 20% market tax
	city.Trades = []model.Trade{
		{Kind: model.TradeBuy, Item: sim.ItemIron, Qty: 10, Cost: 50, OldQty: 10},
	}

	p1 := sc.AddPlayer(500, "S1", 10)
	p2 := sc.AddPlayer(501, "S2", 10)
	u1 := sc.AddNoble(5000, p1.ID, city.ID, "Taxed")
	u2 := sc.AddNoble(5001, p2.ID, city.ID, "Avoider")
	sc.Give(u1.ID, sim.ItemIron, 2)
	sc.Give(u2.ID, sim.ItemIron, 2)
	sc.Teach(u2.ID, sim.SkillAvoidTaxes)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %d 2 50\nend\n", p1.ID, u1.ID, sim.ItemIron))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %d 2 50\nend\n", p2.ID, u2.ID, sim.ItemIron))
	sc.RunTurn()

	// u1: 100g gross, 20% tax = 20g -> 80g net
	if got := sc.World.HasItem(u1.ID, sim.ItemGold); got != 80 {
		t.Fatalf("u1 gold = %d, want 80", got)
	}
	// u2: 100g gross, 20% tax halved by Avoid Taxes = 10g -> 90g net
	if got := sc.World.HasItem(u2.ID, sim.ItemGold); got != 90 {
		t.Fatalf("u2 gold = %d, want 90", got)
	}
	// City collected 20 + 10 = 30g
	if got := sc.World.HasItem(city.ID, sim.ItemGold); got != 30 {
		t.Fatalf("city tax gold = %d, want 30", got)
	}
}

func TestMonthlyMarketReplenishmentAndOpiumEcon(t *testing.T) {
	sc := NewScenario(t, 14, 25)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	sc.Give(prov.ID, sim.ItemPeasant, 1000)
	city := sc.AddSubloc(20000, model.SubCity, "OpiumPort", prov.ID)
	city.Trades = []model.Trade{
		{Kind: model.TradeConsume, Item: sim.ItemOpium, Qty: 15, Cost: 17},
		{Kind: model.TradeBuy, Item: sim.ItemOpium, Qty: 15, Cost: 17, OldQty: 15},
	}

	p1 := sc.AddPlayer(500, "Smuggler", 10)
	u := sc.AddNoble(5000, p1.ID, city.ID, "Dealer")
	sc.Give(u.ID, sim.ItemOpium, 15)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %d 15 17\nend\n", p1.ID, u.ID, sim.ItemOpium))
	sc.RunTurn()

	// Selling all 15 opium raises OpiumEcon from 0 to 1 (next month buys 28).
	if city.Subloc.OpiumEcon != 1 {
		t.Fatalf("OpiumEcon = %d, want 1", city.Subloc.OpiumEcon)
	}
	foundOpiumBuy := false
	for _, tr := range city.Trades {
		if tr.Kind == model.TradeBuy && tr.Item == sim.ItemOpium && tr.Qty == 28 {
			foundOpiumBuy = true
		}
	}
	if !foundOpiumBuy {
		t.Fatalf("expected replenished opium BUY qty 28, trades = %+v", city.Trades)
	}

	// Next turn with no opium sold decays OpiumEcon back to 0.
	sc.RunTurn()
	if city.Subloc.OpiumEcon != 0 {
		t.Fatalf("OpiumEcon after idle month = %d, want 0", city.Subloc.OpiumEcon)
	}
}

func TestMapgenSeededMarketsPassCheck(t *testing.T) {
	w, err := mapgen.GenerateWorld(mapgen.Config{
		Seed:       42,
		Width:      14,
		Height:     14,
		Islands:    2,
		IslandSize: 18,
		Border:     1,
		Shelf:      1,
	})
	if err != nil {
		t.Fatalf("GenerateWorld: %v", err)
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check failed: %v", diags)
	}

	cities := w.BySubkind(model.SubCity)
	if len(cities) == 0 {
		t.Fatal("expected at least one seeded city")
	}
	activeMarketTrades := 0
	for _, c := range cities {
		for _, tr := range c.Trades {
			if (tr.Kind == model.TradeBuy || tr.Kind == model.TradeSell) && tr.Qty > 0 {
				activeMarketTrades++
			}
		}
	}
	if activeMarketTrades == 0 {
		t.Fatal("expected seeded cities to have active BUY/SELL market trades from initial turnover")
	}

	guilds := w.BySubkind(model.SubGuild)
	guildTrades := 0
	for _, g := range guilds {
		if g.Subloc != nil && g.Subloc.Guild == sim.SkillTrading {
			for _, tr := range g.Trades {
				if (tr.Kind == model.TradeBuy || tr.Kind == model.TradeSell) && tr.Qty > 0 {
					guildTrades++
				}
			}
		}
	}
	if guildTrades == 0 {
		t.Fatal("expected Trader's Guilds to have seeded BUY/SELL trade goods")
	}
}

// bounties returns the animal parts city posts bounties for, checking that
// each has both halves, a CONSUME and a BUY of the same size and price.
func bounties(t *testing.T, w *world.World, city *model.Entity) map[id.EntityID]model.Trade {
	t.Helper()
	out := map[id.EntityID]model.Trade{}
	consume := map[id.EntityID]model.Trade{}
	for _, tr := range city.Trades {
		if w.ItemSubkind(tr.Item) != model.SubAnimalPart {
			continue
		}
		switch tr.Kind {
		case model.TradeBuy:
			out[tr.Item] = tr
		case model.TradeConsume:
			consume[tr.Item] = tr
		}
	}
	if len(out) != len(consume) {
		t.Fatalf("bounties: %d BUY but %d CONSUME in %v", len(out), len(consume), city.Trades)
	}
	for part, buy := range out {
		if c, ok := consume[part]; !ok || c.Qty != buy.Qty || c.Cost != buy.Cost {
			t.Fatalf("bounty %s: BUY %+v, CONSUME %+v", part, buy, c)
		}
	}
	return out
}

// Cities post three monster bounties at their parts' base price, and a
// noble collects one by selling parts to the city. Bounties nobody fills
// drop out after the market age and are replaced; Faery, Hades, and the
// Cloudlands post none (olympia/day.c:update_bounties, add_bounty).
func TestCityMonsterBounties(t *testing.T) {
	sc := NewScenario(t, 31, 41)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Town", prov.ID)

	sim.UpdateBounties(w)
	posted := bounties(t, w, city)
	if len(posted) != 3 {
		t.Fatalf("posted %d bounties, want 3: %v", len(posted), city.Trades)
	}
	for part, buy := range posted {
		if buy.Qty < 5 || buy.Qty > 20 || buy.Cost != w.ItemDef(part).BasePrice {
			t.Fatalf("bounty %s = %+v, want 5-20 at base price %d", part, buy, w.ItemDef(part).BasePrice)
		}
	}
	sim.UpdateBounties(w)
	if again := bounties(t, w, city); !maps.Equal(again, posted) {
		t.Fatalf("a full city posted more bounties: %v, was %v", again, posted)
	}

	// A hunter sells parts into one bounty and is paid its price.
	var part id.EntityID
	for p := range posted {
		part = max(part, p)
	}
	price := posted[part].Cost
	pl := sc.AddPlayer(500, "Hunters", 10)
	hunter := sc.AddNoble(5000, pl.ID, city.ID, "Hunter")
	sc.Give(hunter.ID, part, 4)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %s 4 %d\nend\n", pl.ID, hunter.ID, part.Code(), price))
	sc.RunTurn()
	if got, gold := w.HasItem(hunter.ID, part), w.HasItem(hunter.ID, sim.ItemGold); got != 0 || gold != 4*price {
		t.Fatalf("hunter has %d parts and %d gold, want 0 and %d", got, gold, 4*price)
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check after turn: %v", diags)
	}

	// INTENT: doc/r.texi "Monsters": "An unfulfilled bounty will eventually
	// be dropped and replaced with a different bounty"; update_market ages
	// out only trade goods, so in the C bounties never go. Bounties age
	// one month per market update while unsold and go after the 13th.
	city.Trades = nil
	sim.UpdateBounties(w)
	for range 12 {
		sim.UpdateMarkets(w)
	}
	if got := bounties(t, w, city); len(got) != 3 {
		t.Fatalf("after 12 months, %d bounties remain, want 3", len(got))
	}
	sim.UpdateMarkets(w)
	if got := bounties(t, w, city); len(got) != 0 {
		t.Fatalf("after 13 unsold months, bounties remain: %v", got)
	}
	sim.UpdateBounties(w)
	if got := bounties(t, w, city); len(got) != 3 {
		t.Fatalf("expired bounties were not replaced: %v", city.Trades)
	}

	// Bounties beyond three are dropped, both halves together.
	city.Trades = nil
	for _, p := range []id.EntityID{323, 324, 325, 326, 327} {
		city.Trades = append(city.Trades,
			model.Trade{Kind: model.TradeConsume, Item: p, Qty: 5, Cost: 1},
			model.Trade{Kind: model.TradeBuy, Item: p, Qty: 5, Cost: 1})
	}
	sim.UpdateBounties(w)
	if got := bounties(t, w, city); len(got) != 3 || len(city.Trades) != 6 {
		t.Fatalf("excess bounties not trimmed to 3: %v", city.Trades)
	}

	w.System.FaeryRegion = sc.Region
	city.Trades = nil
	sim.UpdateBounties(w)
	if len(city.Trades) != 0 {
		t.Fatalf("a Faery city posted bounties: %v", city.Trades)
	}
}
