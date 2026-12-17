// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
)

func TestSmuggleGoodsAndMenOnMove(t *testing.T) {
	sc := newCombatSkillScenario(t, 123, 456)
	prov := sc.AddProvince(10000, model.SubPlain, "Coast")
	city := sc.AddSubloc(20000, model.SubCity, "TollPort", prov.ID)
	city.Subloc.Control = &model.LocControl{Weight: 100, Men: 100, Nobles: 50}

	p1 := sc.AddPlayer(500, "Smugglers", 10)
	p2 := sc.AddPlayer(501, "Mayor", 10)
	mayor := sc.AddNoble(5010, p2.ID, city.ID, "Mayor")

	trader := sc.AddNoble(5000, p1.ID, prov.ID, "Smuggler")
	trader.Char.Pay = 1000
	sc.Teach(trader.ID, skills.SkillTrading).
		Teach(trader.ID, skills.SkillSmuggleGoods).
		Teach(trader.ID, skills.SkillSmuggleMen)
	// High experience guarantees smuggling success.
	sc.World.GetSkillEntry(trader.ID, skills.SkillSmuggleGoods).Experience = 60
	sc.World.GetSkillEntry(trader.ID, skills.SkillSmuggleMen).Experience = 60
	sc.Give(trader.ID, sim.ItemGold, 500).
		Give(trader.ID, sim.ItemWood, 35).    // weight 1050 -> base weight fee 105
		Give(trader.ID, id.EntityID(76), 2).  // oxen for carrying capacity
		Give(trader.ID, sim.ItemSoldier, 100) // 101 count -> base men fee 101, noble fee 50

	// Disable while off fails; enable both succeeds; then enter TollPort.
	submit(sc, p1.ID, trader.ID,
		"use 1830 0",
		"use 1830 1",
		"use 1831 1",
		fmt.Sprintf("move %s", city.ID),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if len(events(sc, trader.ID, "smuggle_not_on")) != 1 {
		t.Fatal("expected smuggle_not_on when disabling before enabling")
	}
	if sc.World.GetEffect(trader.ID, model.EffectSmuggleGoods, 0) == 0 ||
		sc.World.GetEffect(trader.ID, model.EffectSmuggleMen, 0) == 0 {
		t.Fatal("expected both smuggling effects active")
	}
	if sc.World.Subloc(trader.ID) != city.ID {
		t.Fatalf("trader loc = %s, want %s", sc.World.Subloc(trader.ID), city.ID)
	}
	// Normal fee would be 105 + 101 + 50 = 256; smuggling reduces it by 50-100%.
	paid := sc.World.HasItem(mayor.ID, sim.ItemGold)
	if paid >= 256 {
		t.Fatalf("mayor received %d gold, expected reduced fee < 256 from smuggling", paid)
	}

	// Verify caught smuggling men computes fine from mCost/nCost, NOT wCost
	// (INTENT regression: olympia/move.c:815,851 passed w_cost=0 -> fine 1).
	var sawMenFine bool
	for seed := uint64(1); seed <= 40; seed++ {
		sc2 := newCombatSkillScenario(t, seed, seed*13+5)
		p := sc2.AddProvince(10000, model.SubPlain, "Road")
		c := sc2.AddSubloc(20000, model.SubCity, "Gate", p.ID)
		c.Subloc.Control = &model.LocControl{Nobles: 200} // weight=0, nobles=200
		plA := sc2.AddPlayer(500, "A", 10)
		plB := sc2.AddPlayer(501, "B", 10)
		_ = sc2.AddNoble(5010, plB.ID, c.ID, "Warden")

		u := sc2.AddNoble(5000, plA.ID, p.ID, "Runner")
		u.Char.Pay = 1000
		sc2.Teach(u.ID, skills.SkillTrading).Teach(u.ID, skills.SkillSmuggleMen)
		sc2.Give(u.ID, sim.ItemGold, 1000)
		_ = sc2.World.AddEffect(u.ID, model.Effect{Type: model.EffectSmuggleMen, Days: -1, Data: 1})

		submit(sc2, plA.ID, u.ID, fmt.Sprintf("move %s", c.ID))
		sc2.RunTurn()
		assertWorldValid(t, sc2.World)

		if evs := events(sc2, u.ID, "smuggle_caught_fined"); len(evs) > 0 {
			fine := evs[0].Data["fine"].(int)
			// 200 * [5..13] / 8 = [125..325]; C bug with w_cost=0 gave 1.
			if fine < 100 {
				t.Fatalf("men/noble smuggle fine = %d, expected >= 125 based on nCost=200 (not wCost=0)", fine)
			}
			sawMenFine = true
			break
		}
	}
	if !sawMenFine {
		t.Fatal("expected at least one seed to catch noble smuggling and charge proportional fine")
	}
}

func TestMarketDemandAndSupply(t *testing.T) {
	sc := newCombatSkillScenario(t, 77, 88)
	prov := sc.AddProvince(10000, model.SubPlain, "Valley")
	city := sc.AddSubloc(20000, model.SubCity, "Bazaar", prov.ID)

	const wovenBaskets id.EntityID = 94 // base_price=4 in catalog
	city.Trades = []model.Trade{
		{Kind: model.TradeProduce, Item: wovenBaskets, Qty: 160, Cost: 100},
		{Kind: model.TradeSell, Item: wovenBaskets, Qty: 40, Cost: 100},
	}
	// Put a custom trade good definition in world so BasePrice=100, TradeGood=160.
	_ = sc.World.Add(&model.Entity{
		ID:   wovenBaskets,
		Kind: model.KindItem,
		Name: "woven baskets",
		Item: &model.Item{BasePrice: 100, TradeGood: 160, Weight: 1},
	})

	p1 := sc.AddPlayer(500, "Merchants", 10)
	m := sc.AddNoble(5000, p1.ID, city.ID, "Broker")
	sc.Teach(m.ID, skills.SkillTrading).
		Teach(m.ID, skills.SkillIncreaseDemand).
		Teach(m.ID, skills.SkillDecreaseDemand).
		Teach(m.ID, skills.SkillIncreaseSupply).
		Teach(m.ID, skills.SkillDecreaseSupply)

	submit(sc, p1.ID, m.ID,
		fmt.Sprintf("use 1802 %d", wovenBaskets),
		fmt.Sprintf("use 1804 %d", wovenBaskets),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	incPrice := events(sc, m.ID, "demand_increased")
	if len(incPrice) != 1 {
		t.Fatalf("demand_increased events = %d, want 1", len(incPrice))
	}
	newPrice := incPrice[0].Data["price"].(int)
	if newPrice < 106 || newPrice > 108 {
		t.Fatalf("increased price = %d, want 106..108", newPrice)
	}
	// Matching TradeProduce and TradeSell costs remain synchronized (even after
	// postMonth UpdateMarkets adjusts prices).
	if city.Trades[0].Cost != city.Trades[1].Cost {
		t.Fatalf("TradeProduce cost = %d != TradeSell cost = %d", city.Trades[0].Cost, city.Trades[1].Cost)
	}
	incSup := events(sc, m.ID, "supply_increased")
	if len(incSup) != 1 || incSup[0].Data["delta"].(int) < 1 {
		t.Fatalf("supply_increased events = %v, want positive delta", incSup)
	}

	// Test decrease demand & decrease supply, plus floor/cap refusals.
	submit(sc, p1.ID, m.ID,
		fmt.Sprintf("use 1803 %d", wovenBaskets),
		fmt.Sprintf("use 1805 %d", wovenBaskets),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	if len(events(sc, m.ID, "demand_decreased")) != 1 {
		t.Fatal("expected demand_decreased")
	}
	if len(events(sc, m.ID, "supply_decreased")) != 1 {
		t.Fatal("expected supply_decreased")
	}

	// Cap checks: price >= 2*BasePrice cannot increase; price <= BasePrice/2 cannot decrease.
	city.Trades[1].Cost = 200
	city.Trades[1].Qty = 160
	submit(sc, p1.ID, m.ID,
		fmt.Sprintf("use 1802 %d", wovenBaskets),
		fmt.Sprintf("use 1804 %d", wovenBaskets),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	if len(events(sc, m.ID, "demand_capped")) != 1 {
		t.Fatal("expected demand_capped at 2*BasePrice")
	}
	if len(events(sc, m.ID, "supply_capped")) != 1 {
		t.Fatal("expected supply_capped at yearly TradeGood limit")
	}
}

func TestHideItemAndHideMoney(t *testing.T) {
	sc := newCombatSkillScenario(t, 61, 71)
	prov := sc.AddProvince(10000, model.SubPlain, "Vault")
	p1 := sc.AddPlayer(500, "Hoarders", 10)

	m := sc.AddNoble(5000, p1.ID, prov.ID, "Miser")
	sc.Teach(m.ID, skills.SkillTrading).
		Teach(m.ID, skills.SkillHideItem).
		Teach(m.ID, skills.SkillHideMoney)
	sc.Give(m.ID, sim.ItemGold, 200).Give(m.ID, sim.ItemWood, 5)

	// Create a unique artifact item owned by m.
	relic := &model.Entity{
		ID:      id.EntityID(80000),
		Kind:    model.KindItem,
		Subkind: model.SubArtifact,
		Name:    "Secret Ring",
		Item: &model.Item{
			Weight:   1,
			WhoHas:   m.ID,
			Artifact: &model.Artifact{Type: model.ArtCombat, Param1: 10},
		},
	}
	_ = sc.World.Add(relic)
	_ = sc.World.AddItem(m.ID, relic.ID, 1)

	// Hide unique item, then hide stackable wood (which auto-unhides relic),
	// then unhide wood (0).
	submit(sc, p1.ID, m.ID,
		fmt.Sprintf("use 1891 %s", relic.ID),
		fmt.Sprintf("use 1891 %d", sim.ItemWood),
		"use 1891 0",
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if sc.World.HasItem(m.ID, relic.ID) != 1 || relic.Item.WhoHas != m.ID {
		t.Fatalf("relic should be back in m's inventory, qty=%d who_has=%s", sc.World.HasItem(m.ID, relic.ID), relic.Item.WhoHas)
	}
	if sc.World.HasItem(m.ID, sim.ItemWood) != 5 {
		t.Fatalf("wood = %d, want 5 after unhide", sc.World.HasItem(m.ID, sim.ItemWood))
	}
	if sc.World.GetEffect(m.ID, model.EffectHideItem, 0) != 0 {
		t.Fatal("EffectHideItem should be cleared after unhide")
	}

	// Hide money INTENT regression test: requesting 500 when holding 200 must
	// cap to 200 (never duplicate gold), and unhiding to 0 must restore all 200
	// and remove EffectHideMoney.
	submit(sc, p1.ID, m.ID, "use 1890 500")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if got := sc.World.HasItem(m.ID, sim.ItemGold); got != 0 {
		t.Fatalf("carried gold = %d, want 0", got)
	}
	if hidden := sc.World.GetEffect(m.ID, model.EffectHideMoney, 0); hidden != 200 {
		t.Fatalf("hidden gold = %d, want 200 (capped to available gold)", hidden)
	}

	submit(sc, p1.ID, m.ID, "use 1890 0")
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	if got := sc.World.HasItem(m.ID, sim.ItemGold); got != 200 {
		t.Fatalf("restored gold = %d, want 200", got)
	}
	if hidden := sc.World.GetEffect(m.ID, model.EffectHideMoney, 0); hidden != 0 {
		t.Fatalf("hidden gold after unhide = %d, want 0", hidden)
	}
}

func TestGrowPop(t *testing.T) {
	sc := newCombatSkillScenario(t, 91, 92)
	prov := sc.AddProvince(10000, model.SubPlain, "Fertile")
	sc.Give(prov.ID, sim.ItemPeasant, 500)
	city := sc.AddSubloc(20000, model.SubCity, "Town", prov.ID)

	p1 := sc.AddPlayer(500, "Orators", 10)
	speaker := sc.AddNoble(5000, p1.ID, city.ID, "Speaker")
	sc.Teach(speaker.ID, skills.SkillPersuasion).Teach(speaker.ID, skills.SkillGrowPop)

	// Refused inside city; succeeds in province.
	submit(sc, p1.ID, speaker.ID, "use 1390", "move out", "use 1390")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if len(events(sc, speaker.ID, "grow_pop_wrong_loc")) != 1 {
		t.Fatal("expected grow_pop_wrong_loc inside city")
	}
	if sc.World.GetEffect(prov.ID, model.EffectGrow, 0) == 0 {
		t.Fatal("expected EffectGrow on province")
	}

	// Next turn preMonth grows province by base 3% (has city) + 2% EffectGrow = 5%.
	before := sc.World.HasItem(prov.ID, sim.ItemPeasant)
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	after := sc.World.HasItem(prov.ID, sim.ItemPeasant)
	want := before + int(float64(before)*0.05)
	if after != want {
		t.Fatalf("province peasants after EffectGrow = %d, want %d (5%% of %d)", after, want, before)
	}
}
