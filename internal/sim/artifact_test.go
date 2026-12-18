// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// holdArtifact gives holder an artifact with a fixed id.
func holdArtifact(t *testing.T, sc *Scenario, eid, holder id.EntityID, a model.Artifact) {
	t.Helper()
	art := &model.Entity{ID: eid, Kind: model.KindItem, Subkind: model.SubMagicArtifact, Name: "Strange ring",
		Item: &model.Item{Weight: 5, WhoHas: holder, Artifact: &a}}
	if err := sc.World.Add(art); err != nil {
		t.Fatal(err)
	}
	sc.Give(holder, eid, 1)
}

// An Improve Bargaining artifact takes its percentage off a purchase from a
// city market, but not from another player (olympia/buy.c:380, doc/r.texi
// "Improve Bargaining").
func TestBargainingArtifact(t *testing.T) {
	sc := NewScenario(t, 81, 82)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Port", prov.ID)
	city.Trades = []model.Trade{{Kind: model.TradeSell, Item: sim.ItemIron, Qty: 10, Cost: 30, OldQty: 10}}
	pl := sc.AddPlayer(500, "Hagglers", 10)
	other := sc.AddPlayer(501, "Smiths", 10)
	haggler := sc.AddNoble(5000, pl.ID, city.ID, "Haggler")
	plain := sc.AddNoble(5001, pl.ID, city.ID, "Plain")
	seller := sc.AddNoble(5002, other.ID, city.ID, "Seller")
	sc.Give(haggler.ID, sim.ItemGold, 1000).Give(plain.ID, sim.ItemGold, 1000)
	sc.Give(seller.ID, sim.ItemWood, 5)
	holdArtifact(t, sc, 7001, haggler.ID, model.Artifact{Type: model.ArtBargain, Param1: 20})
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuy %d 3 30\nbuy %d 5 10\nunit %s\nbuy %d 3 30\nend\n",
		pl.ID, haggler.ID, sim.ItemIron, sim.ItemWood, plain.ID, sim.ItemIron))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %d 5 10\nend\n", other.ID, seller.ID, sim.ItemWood))
	sc.RunTurn()

	if got := sc.World.HasItem(plain.ID, sim.ItemGold); got != 910 {
		t.Fatalf("plain buyer gold = %d, want 910", got)
	}
	// 3 iron at 30 is 90, less 20% (18) from the city; 5 wood at 10 from a
	// player is full price.
	if sc.World.HasItem(haggler.ID, sim.ItemIron) != 3 || sc.World.HasItem(haggler.ID, sim.ItemWood) != 5 {
		t.Fatal("haggler did not get his goods")
	}
	if got := sc.World.HasItem(haggler.ID, sim.ItemGold); got != 1000-72-50 {
		t.Fatalf("haggler gold = %d, want %d", got, 1000-72-50)
	}
}

// A Fast Training artifact doubles a day's TRAIN or MAKE output for its item
// (olympia/make.c:d_generic_make), and does nothing for other items.
func TestFastTrainingArtifact(t *testing.T) {
	sc := NewScenario(t, 83, 84)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Drillers", 10)
	fast := sc.AddNoble(5000, pl.ID, prov.ID, "Fast")
	slow := sc.AddNoble(5001, pl.ID, prov.ID, "Slow")
	wrong := sc.AddNoble(5002, pl.ID, prov.ID, "Wrong")
	smith := sc.AddNoble(5003, pl.ID, prov.ID, "Smith")
	for _, n := range []id.EntityID{fast.ID, slow.ID, wrong.ID} {
		sc.Give(n, sim.ItemSkirmisher, 50).Give(n, sim.ItemGold, 5000)
		sc.Teach(n, sim.SkillCombatDiscipline)
	}
	holdArtifact(t, sc, 7001, fast.ID, model.Artifact{Type: model.ArtTraining, Param1: int(sim.ItemSoldier)})
	holdArtifact(t, sc, 7002, wrong.ID, model.Artifact{Type: model.ArtTraining, Param1: int(sim.ItemSailor)})
	sc.Teach(smith.ID, sim.SkillWeaponsmith)
	sc.Give(smith.ID, sim.ItemYew, 60).Give(smith.ID, sim.ItemGold, 1000)
	holdArtifact(t, sc, 7003, smith.ID, model.Artifact{Type: model.ArtTraining, Param1: int(sim.ItemLongbow)})

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ntrain %d 45\nunit %s\ntrain %d 45\nunit %s\ntrain %d 45\nunit %s\nmake %d 60\nend\n",
		pl.ID, fast.ID, sim.ItemSoldier, slow.ID, sim.ItemSoldier, wrong.ID, sim.ItemSoldier, smith.ID, sim.ItemLongbow))
	sc.RunTurn()

	// 45 men take 23 days at two a day, and 45 days at one a day.
	if got := sc.World.HasItem(fast.ID, sim.ItemSoldier); got != 45 {
		t.Fatalf("fast trainer soldiers = %d, want 45", got)
	}
	if got := sc.World.HasItem(fast.ID, sim.ItemSkirmisher); got != 5 {
		t.Fatalf("fast trainer skirmishers = %d, want 5", got)
	}
	for _, n := range []id.EntityID{slow.ID, wrong.ID} {
		if got := sc.World.HasItem(n, sim.ItemSoldier); got >= 45 || got < 25 {
			t.Fatalf("%s soldiers = %d, want one a day", n, got)
		}
	}
	if got := sc.World.HasItem(smith.ID, sim.ItemLongbow); got != 60 {
		t.Fatalf("smith longbows = %d, want 60 at two a day", got)
	}
}

// Reduced Maintenance takes its percentage off a noble's monthly upkeep
// (olympia/day.c:unit_maint_cost).
func TestReducedMaintenanceArtifact(t *testing.T) {
	sc := NewScenario(t, 85, 86)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Thrifty", 10)
	full := sc.AddNoble(5000, pl.ID, prov.ID, "Full")
	thrifty := sc.AddNoble(5001, pl.ID, prov.ID, "Thrifty")
	for _, n := range []id.EntityID{full.ID, thrifty.ID} {
		sc.Give(n, sim.ItemSoldier, 40).Give(n, sim.ItemGold, 1000)
	}
	holdArtifact(t, sc, 7001, thrifty.ID, model.Artifact{Type: model.ArtMaintenance, Param1: 25})
	sc.RunTurn()
	paidFull := 1000 - sc.World.HasItem(full.ID, sim.ItemGold)
	paidThrifty := 1000 - sc.World.HasItem(thrifty.ID, sim.ItemGold)
	if paidFull <= 0 {
		t.Fatalf("soldiers cost nothing: %d", paidFull)
	}
	if want := paidFull - paidFull*25/100; paidThrifty != want {
		t.Fatalf("thrifty paid %d, want %d (full %d less 25%%)", paidThrifty, want, paidFull)
	}
}

// Increased Income raises an inn's take and a temple's offerings, past the
// temple's 100-gold cap, and only for its kind of building
// (olympia/day.c:inn_income, temple_income).
func TestIncreasedIncomeArtifact(t *testing.T) {
	income := func(art *model.Artifact) (inn, temple int) {
		sc := NewScenario(t, 87, 88)
		prov := sc.AddProvince(10000, model.SubPlain, "Valley")
		sc.Give(prov.ID, sim.ItemPeasant, 2000)
		innLoc := sc.AddSubloc(20001, model.SubInn, "Wayfarer", prov.ID)
		templeLoc := sc.AddSubloc(20002, model.SubTemple, "Shrine", prov.ID)
		templeLoc.Subloc.Guild = 2200
		pl := sc.AddPlayer(500, "Hosts", 10)
		keeper := sc.AddNoble(5001, pl.ID, innLoc.ID, "Innkeeper")
		priest := sc.AddNoble(5002, pl.ID, templeLoc.ID, "Priest")
		sc.Teach(priest.ID, 2200)
		if art != nil {
			holdArtifact(t, sc, 7001, keeper.ID, *art)
			holdArtifact(t, sc, 7002, priest.ID, *art)
		}
		sc.RunTurn()
		return sc.World.HasItem(keeper.ID, sim.ItemGold), sc.World.HasItem(priest.ID, sim.ItemGold)
	}
	baseInn, baseTemple := income(nil)
	if baseTemple != 100 {
		t.Fatalf("temple income = %d, want the 100 cap", baseTemple)
	}
	innArt := &model.Artifact{Type: model.ArtIncome, Param1: 50, Param2: int(model.SubInn)}
	if inn, temple := income(innArt); inn != baseInn+baseInn*50/100 || temple != baseTemple {
		t.Fatalf("inn artifact: inn %d temple %d, want %d and %d", inn, temple, baseInn+baseInn/2, baseTemple)
	}
	templeArt := &model.Artifact{Type: model.ArtIncome, Param1: 25, Param2: int(model.SubTemple)}
	if inn, temple := income(templeArt); inn != baseInn || temple != 125 {
		t.Fatalf("temple artifact: inn %d temple %d, want %d and 125", inn, temple, baseInn)
	}
}

// Cities offer books of instruction up to the game's NumBooks, none in
// Hades, and a Faery city offers at most one suffuse ring
// (olympia/buy.c:add_scrolls, trade_suffuse_ring).
func TestMarketBooksAndRings(t *testing.T) {
	sc := NewScenario(t, 89, 90)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Library", prov.ID)

	faery := &model.Entity{ID: 1001, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Faery"}
	hades := &model.Entity{ID: 1002, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Hades"}
	for _, r := range []*model.Entity{faery, hades} {
		if err := sc.World.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	addCity := func(pid, cid, reg id.EntityID) *model.Entity {
		p := &model.Entity{ID: pid, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Wood", Loc: &model.Location{}}
		if err := sc.World.Add(p); err != nil {
			t.Fatal(err)
		}
		if err := sc.World.SetWhere(pid, reg); err != nil {
			t.Fatal(err)
		}
		return sc.AddSubloc(cid, model.SubCity, "City", pid)
	}
	faeryCity := addCity(10001, 20001, faery.ID)
	hadesCity := addCity(10002, 20002, hades.ID)
	sc.World.System.FaeryRegion = faery.ID
	sc.World.System.HadesRegion = hades.ID

	books := func(c *model.Entity) int {
		n := 0
		for _, tr := range c.Trades {
			if def := sc.World.ItemDef(tr.Item); def != nil && def.Magic != nil && len(def.Magic.MayStudy) > 0 {
				n++
			}
		}
		return n
	}
	rings := func(c *model.Entity) int {
		n := 0
		for _, tr := range c.Trades {
			if a := sc.World.ArtifactOf(tr.Item); a != nil && a.Type == model.ArtDestroy {
				n++
			}
		}
		return n
	}

	// NumBooks 0, the default, offers none.
	for range 10 {
		sim.UpdateMarkets(sc.World)
	}
	if books(city) != 0 {
		t.Fatalf("city offers %d books with NumBooks 0", books(city))
	}
	sc.World.System.NumBooks = 2
	for range 20 {
		sim.UpdateMarkets(sc.World)
	}
	if books(city) != 2 {
		t.Fatalf("city offers %d books, want NumBooks 2", books(city))
	}
	if books(hadesCity) != 0 || books(faeryCity) != 0 {
		t.Fatal("a Hades or Faery city offers books")
	}
	if rings(faeryCity) != 1 || rings(city) != 0 {
		t.Fatalf("faery city rings %d, mortal city rings %d; want 1 and 0", rings(faeryCity), rings(city))
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}

	// Buying a book moves the unique item to the buyer.
	var book model.Trade
	for _, tr := range city.Trades {
		if def := sc.World.ItemDef(tr.Item); def != nil && def.Magic != nil && len(def.Magic.MayStudy) > 0 {
			book = tr
			break
		}
	}
	pl := sc.AddPlayer(500, "Readers", 10)
	reader := sc.AddNoble(5000, pl.ID, city.ID, "Reader")
	sc.Give(reader.ID, sim.ItemGold, 5000)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbuy %d 1 %d\nend\n", pl.ID, reader.ID, book.Item, book.Cost))
	sc.RunTurn()
	be, ok := sc.World.Get(book.Item)
	if !ok || be.Item.WhoHas != reader.ID || sc.World.HasItem(reader.ID, book.Item) != 1 || sc.World.HasItem(city.ID, book.Item) != 0 {
		t.Fatalf("book %s not moved to the reader", book.Item)
	}
	if got := sc.World.HasItem(reader.ID, sim.ItemGold); got != 5000-book.Cost {
		t.Fatalf("reader gold = %d, want %d", got, 5000-book.Cost)
	}
}
