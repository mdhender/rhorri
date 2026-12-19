// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world_test

import (
	"slices"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

const (
	imperial id.EntityID = 900
	mandor   id.EntityID = 901
	pen      id.EntityID = 902
)

// nationScenario has live Imperial, Mandor, and neutral Pen nations, one
// player in each, and a castle no one holds yet.
type nationScenario struct {
	sc                    *simtest.Scenario
	prov, castle, city    id.EntityID
	impPl, manPl, penPl   id.EntityID
	nextNoble, nextPlayer id.EntityID
}

func newNationScenario(t *testing.T) *nationScenario {
	t.Helper()
	sc := simtest.New(t, 40, 41)
	for _, nid := range []id.EntityID{imperial, mandor, pen} {
		src := sc.World.Catalog.Nation(nid)
		nat := *src.Nation
		if err := sc.World.Add(&model.Entity{ID: nid, Kind: model.KindNation, Name: src.Name, Nation: &nat}); err != nil {
			t.Fatal(err)
		}
	}
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	castle := sc.AddSubloc(20000, model.SubCastle, "Keep", prov.ID)
	city := sc.AddSubloc(20001, model.SubCity, "Town", prov.ID)
	ns := &nationScenario{sc: sc, prov: prov.ID, castle: castle.ID, city: city.ID, nextNoble: 5000, nextPlayer: 500}
	ns.impPl = ns.player(imperial)
	ns.manPl = ns.player(mandor)
	ns.penPl = ns.player(pen)
	sc.World.System.Clock.Turn = world.NationMinTurns
	return ns
}

func (ns *nationScenario) player(nat id.EntityID) id.EntityID {
	pl := ns.sc.AddPlayer(ns.nextPlayer, "P", 0)
	pl.Player.Nation = nat
	ns.nextPlayer++
	return pl.ID
}

// nobles adds n nobles for pl at where; each is worth 3 NPs (one for the
// noble plus oath loyalty 2).
func (ns *nationScenario) nobles(pl, where id.EntityID, n int) []id.EntityID {
	var out []id.EntityID
	for range n {
		out = append(out, ns.sc.AddNoble(ns.nextNoble, pl, where, "Noble").ID)
		ns.nextNoble++
	}
	return out
}

// garrison garrisons the province from the castle.
func (ns *nationScenario) garrison(t *testing.T) {
	t.Helper()
	w := ns.sc.World
	gp := ns.sc.AddPlayer(600, "Garrison", 0)
	gp.Subkind = model.SubPlayerNPC
	garr, err := w.NewChar(model.SubGarrison, 0, ns.prov, 100, gp.ID, model.LoyNPC, 0, "Garrison")
	if err != nil {
		t.Fatal(err)
	}
	garr.Misc = &model.Misc{GarrCastle: ns.castle}
}

func natWin(w *world.World, nat id.EntityID) int { return w.NationDef(nat).Win }

func checkWorld(t *testing.T, w *world.World) {
	t.Helper()
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}

// A noble's NPs are one for himself, the cost of each known skill, his oath
// loyalty, and one per school past the third (olympia/add.c:nps_invested).
func TestNPsInvested(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	n := ns.nobles(ns.impPl, ns.prov, 1)[0]
	if got := w.NPsInvested(n); got != 3 {
		t.Fatalf("bare noble NPs = %d, want 3", got)
	}
	want := 3
	for _, sk := range []id.EntityID{1000, 1100, 1200, 1400} { // four schools
		ns.sc.Teach(n, sk)
		want += w.SkillDef(sk).NPReq
	}
	want++ // the fourth school
	// A skill still being learned adds no cost.
	if err := w.SetSkill(n, 1101, model.SkillLearning, 0); err != nil {
		t.Fatal(err)
	}
	if got := w.NPsInvested(n); got != want {
		t.Fatalf("NPs = %d, want %d", got, want)
	}
	if w.NPsInvested(ns.prov) != 0 {
		t.Fatal("a location has NPs")
	}
}

func TestCalculateNationNPs(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	imp := ns.nobles(ns.impPl, ns.prov, 2)
	ns.nobles(ns.manPl, ns.prov, 1)
	ns.sc.Give(imp[0], 1, 70).Give(ns.impPl, 1, 5)
	w.NationDef(imperial).NPs = 999 // stale totals are replaced
	w.CalculateNationNPs()
	got := w.NationDef(imperial)
	if got.NPs != 6 || got.Nobles != 2 || got.Players != 1 || got.Gold != 75 {
		t.Fatalf("Imperial totals = %+v", got)
	}
	if m := w.NationDef(mandor); m.NPs != 3 || m.Nobles != 1 {
		t.Fatalf("Mandor totals = %+v", m)
	}
	if p := w.NationDef(pen); p.NPs != 0 || p.Players != 1 {
		t.Fatalf("Pen totals = %+v", p)
	}
}

// A nation wins on the second month in a row with more than twice the NPs
// of the other non-neutral nations and no rival holding a city or castle;
// none wins before NationMinTurns (doc/r.texi "Winning the Game",
// olympia/win.c:check_nation_win).
func TestCheckNationWinNeedsTwoMonths(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	ns.nobles(ns.impPl, ns.prov, 3) // 9 NPs
	ns.nobles(ns.manPl, ns.prov, 1) // 3 NPs: 9 > 2*3
	// The Pen are neutral and their NPs do not count against Imperial.
	ns.nobles(ns.penPl, ns.prov, 5)

	w.System.Clock.Turn = world.NationMinTurns - 1
	if got := w.CheckNationWin(); got != id.Zero || natWin(w, imperial) != 0 {
		t.Fatalf("turn %d: winner %s, count %d", w.System.Clock.Turn, got, natWin(w, imperial))
	}
	w.System.Clock.Turn++
	if got := w.CheckNationWin(); got != id.Zero || natWin(w, imperial) != 1 {
		t.Fatalf("first qualifying month: winner %s, count %d", got, natWin(w, imperial))
	}
	w.System.Clock.Turn++
	if got := w.CheckNationWin(); got != imperial {
		t.Fatalf("second qualifying month: winner %s, want %s", got, imperial)
	}
	if natWin(w, mandor) != 0 || natWin(w, pen) != 0 {
		t.Fatalf("other nations counted: Mandor %d, Pen %d", natWin(w, mandor), natWin(w, pen))
	}
	// The win is announced once, not every month after.
	w.System.Clock.Turn++
	if got := w.CheckNationWin(); got != id.Zero {
		t.Fatalf("third month announced %s again", got)
	}
	checkWorld(t, w)
}

// Exactly twice the rivals' NPs is not enough (olympia/win.c uses
// total*2 >= nps as the failing test).
func TestCheckNationWinNPBoundary(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	ns.nobles(ns.impPl, ns.prov, 2) // 6 NPs
	ns.nobles(ns.manPl, ns.prov, 1) // 3 NPs: 6 == 2*3
	w.CheckNationWin()
	if natWin(w, imperial) != 0 {
		t.Fatalf("exactly double counted as a winning month")
	}
	ns.nobles(ns.impPl, ns.prov, 1) // 9 NPs
	w.CheckNationWin()
	if natWin(w, imperial) != 1 {
		t.Fatalf("more than double not counted: %d", natWin(w, imperial))
	}
}

// INTENT: doc/r.texi "Winning the Game" requires two months in a row;
// olympia/win.c:check_nation_win keeps the count when a rival holds a city
// or castle, so a nation could win with two months apart. The count resets.
func TestCheckNationWinResetsWhenRivalHoldsCastle(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	ns.nobles(ns.impPl, ns.prov, 4)
	rival := ns.nobles(ns.manPl, ns.prov, 1)[0]

	w.CheckNationWin()
	if natWin(w, imperial) != 1 {
		t.Fatalf("first month count = %d", natWin(w, imperial))
	}
	if err := w.SetWhere(rival, ns.castle); err != nil {
		t.Fatal(err)
	}
	w.System.Clock.Turn++
	if got := w.CheckNationWin(); got != id.Zero || natWin(w, imperial) != 0 {
		t.Fatalf("rival in castle: winner %s, count %d", got, natWin(w, imperial))
	}
	if err := w.SetWhere(rival, ns.prov); err != nil {
		t.Fatal(err)
	}
	w.System.Clock.Turn++
	if got := w.CheckNationWin(); got != id.Zero || natWin(w, imperial) != 1 {
		t.Fatalf("after rival leaves: winner %s, count %d", got, natWin(w, imperial))
	}
	checkWorld(t, w)
}

// INTENT: doc/r.texi "Winning the Game" and "The Pen" say only non-neutral
// nations block a win; olympia/win.c also lets a neutral Pen castle block it.
// A rival's garrisoned city does block it.
func TestCheckNationWinControlOfCitiesAndCastles(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	ns.nobles(ns.impPl, ns.prov, 4)
	ns.nobles(ns.manPl, ns.prov, 1)
	penLord := ns.nobles(ns.penPl, ns.castle, 1)[0]

	w.CheckNationWin()
	if natWin(w, imperial) != 1 {
		t.Fatalf("Pen castle blocked the win: count %d", natWin(w, imperial))
	}

	// A Mandor lord takes the castle and garrisons the province, so Mandor
	// rules the province and its city.
	if err := w.SetWhere(penLord, ns.prov); err != nil {
		t.Fatal(err)
	}
	mandorLord := ns.nobles(ns.manPl, ns.castle, 1)[0]
	ns.garrison(t)
	if got := w.PlayerControlsLoc(ns.city); got != ns.manPl {
		t.Fatalf("city controlled by %s, want %s", got, ns.manPl)
	}
	if got := w.PlayerControlsLoc(ns.prov); got != ns.manPl {
		t.Fatalf("province controlled by %s, want %s", got, ns.manPl)
	}
	if got := w.ProvinceAdmin(ns.city); got != mandorLord {
		t.Fatalf("province admin %s, want %s", got, mandorLord)
	}
	ns.nobles(ns.impPl, ns.prov, 4) // keep the NP lead despite the new Mandor noble
	w.System.Clock.Turn++
	if got := w.CheckNationWin(); got != id.Zero || natWin(w, imperial) != 0 {
		t.Fatalf("Mandor city: winner %s, count %d", got, natWin(w, imperial))
	}
}

// Seeded nation entities are copies: changing them leaves the catalog alone.
func TestNationsAreLiveCopies(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	if got := len(w.Nations()); got != 3 {
		t.Fatalf("nations = %d", got)
	}
	w.NationDef(imperial).Win = 1
	if w.Catalog.Nation(imperial).Nation.Win != 0 {
		t.Fatal("live nation shares state with the catalog")
	}
	if !slices.Contains(w.NationDef(pen).ProscribedSkills, 2800) {
		t.Fatal("Pen lost its proscribed skills")
	}
}

// Books are never made in a skill forbidden where they are made: by the
// ruling nation, by the nation whose capital it is, or by every nation with
// a city in the region (olympia/quest.c:make_teach_book).
//
// INTENT: olympia/quest.c:make_teach_book checks only the skill's own id
// against the list of forbidden schools; a spell of a forbidden school is
// refused too.
func TestMakeTeachBookHonorsProscriptions(t *testing.T) {
	school := func(w *world.World, sk id.EntityID) id.EntityID {
		for w.SkillDef(sk) != nil && w.SkillDef(sk).RequiredSkill != id.Zero {
			sk = w.SkillDef(sk).RequiredSkill
		}
		return sk
	}
	forbidden := func(w *world.World, nats ...id.EntityID) func(id.EntityID) bool {
		return func(sk id.EntityID) bool {
			for _, n := range nats {
				if !slices.Contains(w.NationDef(n).ProscribedSkills, school(w, sk)) {
					return false
				}
			}
			return true
		}
	}
	books := func(t *testing.T, w *world.World, holder id.EntityID, bad func(id.EntityID) bool) {
		t.Helper()
		for i := range 300 {
			book, err := w.MakeTeachBook(holder, i%2 == 0, false, model.SubBook)
			if err != nil {
				t.Fatal(err)
			}
			for _, sk := range book.Item.Magic.MayStudy {
				if bad(sk) {
					t.Fatalf("book %d (%s) teaches forbidden %s", i, book.Name, sk)
				}
			}
			w.DestroyUniqueItem(holder, book.ID)
		}
	}

	t.Run("capital", func(t *testing.T) {
		ns := newNationScenario(t)
		w := ns.sc.World
		w.NationDef(imperial).Capital = ns.city
		books(t, w, ns.city, forbidden(w, imperial))
	})
	t.Run("controlled", func(t *testing.T) {
		ns := newNationScenario(t)
		w := ns.sc.World
		w.NationDef(imperial).Capital = ns.city // control wins over capital
		ns.nobles(ns.manPl, ns.castle, 1)
		ns.garrison(t)
		books(t, w, ns.city, forbidden(w, mandor))
		// A Mandor city still sells magic books.
		sawMagic := false
		for range 300 {
			book, _ := w.MakeTeachBook(ns.city, true, false, model.SubBook)
			if len(book.Item.Magic.MayStudy) == 1 && school(w, book.Item.Magic.MayStudy[0]) == 2800 {
				sawMagic = true
				break
			}
		}
		if !sawMagic {
			t.Fatal("a Mandor city never made a Magic book")
		}
	})
	t.Run("region", func(t *testing.T) {
		ns := newNationScenario(t)
		w := ns.sc.World
		other := ns.sc.AddProvince(10001, model.SubForest, "Wood")
		otherCity := ns.sc.AddSubloc(20002, model.SubCity, "Other", other.ID)
		w.NationDef(imperial).Capital = ns.city
		w.NationDef(pen).Capital = otherCity.ID
		holder := ns.nobles(ns.impPl, other.ID, 1)[0]
		// Imperial forbids magic; the Pen forbid magic and religion: only
		// magic is forbidden everywhere in the region.
		books(t, w, holder, forbidden(w, imperial, pen))
		checkWorld(t, w)
	})
}

// TestUnitDesertsNPCost checks who pays a converted noble's NP cost
// (olympia/swear.c:unit_deserts; doc/r.texi "Converting Nobles to a New
// Faction", "When a Noble Deserts") (Refs #65).
//
// INTENT: unit_deserts lets any two factions of one nation trade nobles free;
// its comment and r.texi say another player of your nation pays and only a
// faction reclaiming its own noble goes free.
func TestUnitDesertsNPCost(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	imp2 := ns.player(imperial)
	nationless := ns.player(id.Zero)
	np := func(pl id.EntityID) *int {
		e, _ := w.Get(pl)
		return &e.Player.NoblePoints
	}
	noble := func(pl id.EntityID) id.EntityID {
		ns.nobles(pl, ns.city, 1) // oath-2: worth 3 NPs
		return ns.nextNoble - 1
	}

	cases := []struct {
		name           string
		from, to       id.EntityID
		wantTo, wantFr int
	}{
		{"same nation pays and refunds", ns.impPl, imp2, 2, 8},
		{"war between nations is free", ns.manPl, ns.impPl, 5, 5},
		{"capture from a neutral nation pays", ns.penPl, ns.manPl, 2, 5}, // no refund until #84
		{"neutral nation captures and pays", ns.impPl, ns.penPl, 2, 5},
		// INTENT: owner ruling for #65: unlike swear.c:unit_deserts,
		// one nationless regular faction makes the transfer free either way.
		{"from nationless", nationless, ns.impPl, 5, 5},
		{"to nationless", ns.impPl, nationless, 5, 5},
	}
	for _, c := range cases {
		for _, pl := range []id.EntityID{ns.impPl, ns.manPl, ns.penPl, imp2, nationless} {
			*np(pl) = 5
		}
		n := noble(c.from)
		if err := w.UnitDeserts(n, c.to, model.LoyContract, 100); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if w.Player(n) != c.to || *np(c.to) != c.wantTo || *np(c.from) != c.wantFr {
			t.Fatalf("%s: owner %s, NP to %d from %d; want %s, %d, %d",
				c.name, w.Player(n), *np(c.to), *np(c.from), c.to, c.wantTo, c.wantFr)
		}
	}

	// Too few NPs: the transfer fails and changes nothing.
	*np(imp2), *np(ns.impPl) = 2, 5
	n := noble(ns.impPl)
	if err := w.UnitDeserts(n, imp2, model.LoyContract, 100); err != world.ErrNPCost {
		t.Fatalf("short of NPs: err %v, want ErrNPCost", err)
	}
	if e, _ := w.Get(n); w.Player(n) != ns.impPl || e.Char.LoyaltyKind != model.LoyOath || *np(imp2) != 2 || *np(ns.impPl) != 5 {
		t.Fatalf("failed transfer changed the noble or NPs")
	}

	// A faction reclaiming its own deserted noble pays nothing.
	dp := ns.sc.AddPlayer(ns.nextPlayer, "Deserters", 0)
	dp.Subkind = model.SubPlayerNPC
	w.System.DesertedPlayer = dp.ID
	if err := w.UnitDeserts(n, id.Zero, model.LoyUnsworn, 0); err != nil {
		t.Fatal(err)
	}
	if err := w.UnitDeserts(n, ns.impPl, model.LoyContract, 100); err != nil || w.Player(n) != ns.impPl || *np(ns.impPl) != 5 {
		t.Fatalf("reclaim own: err %v owner %s NP %d; want Imperial free", err, w.Player(n), *np(ns.impPl))
	}
}

// TestStartingCity follows olympia/add.c:pick_starting_city: a requested city
// the nation controls, else at random one it controls, else its capital, and
// never a city on Faery, Hades or the Cloudlands (Refs #85).
func TestStartingCity(t *testing.T) {
	ns := newNationScenario(t)
	w := ns.sc.World
	other := ns.sc.AddSubloc(20002, model.SubCity, "Other", ns.sc.AddProvince(10002, model.SubPlain, "Far").ID)
	faery := &model.Entity{ID: 1001, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Faery"}
	if err := w.Add(faery); err != nil {
		t.Fatal(err)
	}
	w.System.FaeryRegion = faery.ID
	fprov := &model.Entity{ID: 10001, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Glade", Loc: &model.Location{}}
	if err := w.Add(fprov); err != nil {
		t.Fatal(err)
	}
	if err := w.SetWhere(fprov.ID, faery.ID); err != nil {
		t.Fatal(err)
	}
	fcity := ns.sc.AddSubloc(19999, model.SubCity, "Faery city", fprov.ID)
	ns.nobles(ns.manPl, ns.castle, 1)
	ns.garrison(t)
	w.NationDef(imperial).Capital = other.ID

	for _, c := range []struct {
		name     string
		nat, req id.EntityID
		random   bool
		want     id.EntityID
	}{
		{"own city on request", mandor, ns.city, false, ns.city},
		{"rival's city falls back to the capital", imperial, ns.city, false, other.ID},
		{"Faery city falls back to the capital", imperial, fcity.ID, false, other.ID},
		{"random picks a controlled city", mandor, id.Zero, true, ns.city},
		{"random with none controlled", imperial, id.Zero, true, other.ID},
		{"no capital: lowest overworld city", pen, fcity.ID, false, ns.city},
		// A faction added without a nation controls nothing: an unheld city
		// has no nation either, but must not count (#85).
		{"no nation: Faery city falls back", id.Zero, fcity.ID, false, ns.city},
		{"no nation: unheld city falls back", id.Zero, other.ID, false, ns.city},
		{"no nation: random falls back", id.Zero, id.Zero, true, ns.city},
	} {
		got, err := w.StartingCity(c.nat, c.req, c.random)
		if err != nil || got != c.want {
			t.Errorf("%s: got %s, %v; want %s", c.name, got, err, c.want)
		}
	}
	checkWorld(t, w)
}
