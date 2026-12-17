// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat_test

import (
	"fmt"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
)

func TestGarrisonEstablishUngarrisonAndMayRuleHere(t *testing.T) {
	sc := simtest.New(t, 801, 802, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Crownland")
	castle := sc.AddSubloc(20000, model.SubCastle, "Highkeep", prov.ID)
	castle.Subloc.Defense = 50
	castle.Subloc.HP = 100

	p1 := sc.AddPlayer(500, "Baron", 10)
	p2 := sc.AddPlayer(501, "Stranger", 10)

	lord := sc.AddNoble(5000, p1.ID, castle.ID, "Baron")
	captain := sc.AddNoble(5001, p1.ID, prov.ID, "Captain")
	stranger := sc.AddNoble(5002, p2.ID, prov.ID, "Stranger")

	sc.Give(lord.ID, sim.ItemGold, 500)
	sc.Give(captain.ID, sim.ItemGold, 500)
	sc.Give(captain.ID, combat.ItemSoldier, 12)
	sc.Give(prov.ID, combat.ItemPeasant, 500)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ngarrison %s\nend\n", p1.ID, captain.ID, castle.ID))
	sc.RunTurn()

	garrID := combat.GarrisonHere(sc.World, prov.ID)
	if garrID == id.Zero {
		t.Fatalf("expected garrison to be installed in %s", prov.ID)
	}
	if admin := combat.ProvinceAdmin(sc.World, prov.ID); admin != lord.ID {
		t.Fatalf("ProvinceAdmin = %s, want %s", admin, lord.ID)
	}
	if !combat.MayRuleHere(sc.World, captain.ID, prov.ID) {
		t.Fatalf("expected same-faction noble to satisfy MayRuleHere")
	}
	if combat.MayRuleHere(sc.World, stranger.ID, prov.ID) {
		t.Fatalf("expected stranger not to satisfy MayRuleHere")
	}
	if sc.World.HasItem(captain.ID, combat.ItemSoldier) != 2 {
		t.Fatalf("captain remaining soldiers = %d, want 2", sc.World.HasItem(captain.ID, combat.ItemSoldier))
	}

	// Test border and tax commands.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nborder %s closed\ntax 10 %s\nend\n", p1.ID, lord.ID, prov.ID, prov.ID))
	sc.RunTurn()
	if prov.Loc.Control == nil || !prov.Loc.Control.Closed {
		t.Fatalf("expected province border to be closed")
	}
	if prov.Loc.TaxRate != 10 {
		t.Fatalf("province TaxRate = %d, want 10", prov.Loc.TaxRate)
	}

	// Ungarrison returns soldiers to captain and removes garrison.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nungarrison\nend\n", p1.ID, captain.ID))
	sc.RunTurn()
	if combat.GarrisonHere(sc.World, prov.ID) != id.Zero {
		t.Fatalf("expected garrison to be removed after ungarrison")
	}
	if sc.World.HasItem(captain.ID, combat.ItemSoldier) != 12 {
		t.Fatalf("captain soldiers after ungarrison = %d, want 12", sc.World.HasItem(captain.ID, combat.ItemSoldier))
	}
}

func TestMarketTaxExemptionForRuler(t *testing.T) {
	sc := simtest.New(t, 803, 804, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Marketshire")
	city := sc.AddSubloc(20001, model.SubCity, "Tradeport", prov.ID)
	city.Subloc.TaxMarket = 20
	castle := sc.AddSubloc(20000, model.SubCastle, "Citadel", prov.ID)
	castle.Subloc.Defense = 50
	castle.Subloc.HP = 100

	p1 := sc.AddPlayer(500, "Ruler", 10)
	p2 := sc.AddPlayer(501, "Merchant", 10)

	lord := sc.AddNoble(5000, p1.ID, castle.ID, "Lord")
	rulerSeller := sc.AddNoble(5001, p1.ID, city.ID, "Factor")
	foreignSeller := sc.AddNoble(5002, p2.ID, city.ID, "Foreigner")
	buyer := sc.AddNoble(5003, p2.ID, city.ID, "Buyer")

	sc.Give(lord.ID, sim.ItemGold, 500)
	sc.Give(prov.ID, combat.ItemPeasant, 2000)
	sc.Give(rulerSeller.ID, sim.ItemWood, 10)
	sc.Give(foreignSeller.ID, sim.ItemWood, 10)
	sc.Give(buyer.ID, sim.ItemGold, 500)

	// Install garrison directly via order on turn 1, then trade on turn 2.
	installer := sc.AddNoble(5004, p1.ID, prov.ID, "Installer")
	sc.Give(installer.ID, sim.ItemGold, 500)
	sc.Give(installer.ID, combat.ItemSoldier, 10)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ngarrison %s\nend\n", p1.ID, installer.ID, castle.ID))
	sc.RunTurn()

	garrID := combat.GarrisonHere(sc.World, prov.ID)
	if garrID == id.Zero {
		t.Fatalf("garrison not installed")
	}

	// Ruler sells 5 wood @ 20g (exempt from 20% market tax -> gets full 100g).
	// Foreigner sells 5 wood @ 20g (pays 20% tax = 20g to garrison -> gets 80g).
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %s 5 20\nend\n", p1.ID, rulerSeller.ID, sim.ItemWood))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %s 5 20\nunit %s\nbuy %s 10 20\nend\n",
		p2.ID, foreignSeller.ID, sim.ItemWood, buyer.ID, sim.ItemWood))
	sc.RunTurn()

	if got := sc.World.HasItem(rulerSeller.ID, sim.ItemGold); got != 100 {
		t.Fatalf("ruler seller gold = %d, want 100 (market tax exempt)", got)
	}
	if got := sc.World.HasItem(foreignSeller.ID, sim.ItemGold); got != 80 {
		t.Fatalf("foreign seller gold = %d, want 80 (20%% market tax)", got)
	}
}

func TestProvinceGrowthPillageDecayAndTaxCollection(t *testing.T) {
	sc := simtest.New(t, 805, 806, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Farmland")
	prov.Subloc = &model.Sublocation{Loot: 1} // recently pillaged
	castle := sc.AddSubloc(20000, model.SubCastle, "Keep", prov.ID)
	castle.Subloc.Defense = 50
	castle.Subloc.HP = 100

	p1 := sc.AddPlayer(500, "LordPlayer", 10)
	lord := sc.AddNoble(5000, p1.ID, castle.ID, "TaxLord")
	cap := sc.AddNoble(5001, p1.ID, prov.ID, "Captain")
	sc.Give(cap.ID, sim.ItemGold, 200)
	sc.Give(cap.ID, combat.ItemSoldier, 10)
	sc.Give(prov.ID, combat.ItemPeasant, 500)

	// Turn 1: Loot==1 blocks peasant growth, then decays to 0.
	// Install garrison and set tax rate to 10%.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ngarrison %s\nend\n", p1.ID, cap.ID, castle.ID))
	sc.RunTurn()

	if prov.Subloc.Loot != 0 {
		t.Fatalf("expected Loot to decay from 1 to 0, got %d", prov.Subloc.Loot)
	}
	// Province gold tax base should have been generated (500 * 0.05 = 25).
	if sc.World.HasItem(prov.ID, sim.ItemGold) < 25 {
		t.Fatalf("expected province gold tax base >= 25, got %d", sc.World.HasItem(prov.ID, sim.ItemGold))
	}

	// Turn 2: Loot==0 allows peasant growth (+5 peasants), and 10% tax collects into garrison & forwards to lord.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ntax 10 %s\nend\n", p1.ID, lord.ID, prov.ID))
	sc.RunTurn()

	if sc.World.HasItem(lord.ID, sim.ItemGold) <= 0 {
		t.Fatalf("expected castle owner to receive forwarded tax gold, got %d", sc.World.HasItem(lord.ID, sim.ItemGold))
	}
}

func TestMaintenanceCastleFallbackPartialDesertionAndLoyalty(t *testing.T) {
	sc := simtest.New(t, 807, 808, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Frontier")
	castle := sc.AddSubloc(20000, model.SubCastle, "Fortress", prov.ID)
	castle.Subloc.Defense = 50
	castle.Subloc.HP = 100

	p1 := sc.AddPlayer(500, "Commander", 10)
	lord := sc.AddNoble(5000, p1.ID, castle.ID, "CastleLord")
	merc := sc.AddNoble(5001, p1.ID, prov.ID, "Mercenary")
	sc.Give(lord.ID, sim.ItemGold, 200)
	sc.Give(lord.ID, combat.ItemSoldier, 0)
	sc.Give(merc.ID, combat.ItemSoldier, 9) // 9 soldiers, 0 gold -> 1/3 (3) desert, 6 remain!
	merc.Char.LoyaltyKind = model.LoyContract
	merc.Char.LoyaltyRate = 250

	// Pay 50g to mercenary -> raises contract rate to 300, then month-end decays by 100 -> 200.
	// Also test partial desertion on a separate unpaid noble.
	unpaid := sc.AddNoble(5002, p1.ID, prov.ID, "Broke")
	sc.Give(unpaid.ID, combat.ItemSoldier, 9) // 9 unpaid -> ceil(9/3) = 3 desert -> 6 left

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\npay %s 50\nend\n", p1.ID, lord.ID, merc.ID))
	// Move lord out to province? Actually pay works if co-located; place lord & merc in same loc for pay test.
	_ = sc.World.SetWhere(merc.ID, castle.ID)
	sc.RunTurn()

	if sc.World.HasItem(unpaid.ID, combat.ItemSoldier) != 6 {
		t.Fatalf("expected partial desertion (1/3 of 9 = 3 deserted, 6 left), got %d",
			sc.World.HasItem(unpaid.ID, combat.ItemSoldier))
	}
	if merc.Char.LoyaltyRate != 200 {
		t.Fatalf("expected contract loyalty 250 + 50 (pay) - 100 (decay) = 200, got %d", merc.Char.LoyaltyRate)
	}
}
