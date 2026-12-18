// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc_test

import (
	"slices"
	"strings"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/npc"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

const (
	itemWolf   id.EntityID = 289
	itemBalrog id.EntityID = 310
)

// PROG_dumb_monster: wolves attack a party they far outnumber, and a pack
// that does not rule its province wanders on (olympia/npc.c:auto_dumb).
func TestWanderingBeastsAttackOrMoveOn(t *testing.T) {
	sc := simtest.New(t, 61, 62, register)
	w := sc.World
	a := sc.AddProvince(10000, model.SubForest, "Wood A")
	b := sc.AddProvince(10001, model.SubForest, "Wood B")
	sc.LinkProvinces(a.ID, b.ID, model.DirEast)

	if _, err := w.CreateMonsterStack(itemOrc, 5, a.ID); err != nil {
		t.Fatal(err)
	}
	wolves, err := w.CreateMonsterStack(itemWolf, 5, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if wolves.Char.NPCProg != npc.ProgDumbMonster {
		t.Fatalf("wolf program = %d, want %d", wolves.Char.NPCProg, npc.ProgDumbMonster)
	}
	// Each wolf carries itself on land, but all five need carrying in
	// the air (olympia/u.c:add_item_weight, TAG item 289).
	want := world.Weights{TotalWeight: 500, FlyWeight: 500, Animals: 5}
	if got := w.UnitWeights(wolves.ID); got != want {
		t.Fatalf("wolf weights = %+v, want %+v", got, want)
	}
	sc.Engine.QueueNPCOrders(wolves.ID)
	if got, want := unitOrders(w, wolves.ID), []string{"move east", "think"}; !slices.Equal(got, want) {
		t.Fatalf("wolf orders = %q, want %q", got, want)
	}

	pack, err := w.CreateMonsterStack(itemWolf, 20, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	pl := sc.AddPlayer(500, "Travellers", 10)
	walker := sc.AddNoble(5000, pl.ID, b.ID, "Walker")
	sc.Give(walker.ID, sim.ItemSoldier, 2)
	sc.Engine.QueueNPCOrders(pack.ID)
	if got, want := unitOrders(w, pack.ID), []string{"attack " + walker.ID.Code(), "think"}; !slices.Equal(got, want) {
		t.Fatalf("pack orders = %q, want %q", got, want)
	}
	sc.RunTurn()
	if !hasEvent(w, wolves.ID, "move_arrive") {
		t.Errorf("wolves never reached the next forest: weights %+v", w.UnitWeights(wolves.ID))
	}
}

// hadesWorld builds a two-province Hades with its king.
func hadesWorld(t *testing.T) (*simtest.Scenario, *model.Entity, *model.Entity) {
	t.Helper()
	sc := simtest.New(t, 71, 72, register)
	w := sc.World
	w.EnsureIndepPlayer()
	hades := &model.Entity{ID: 58100, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Hades"}
	king := &model.Entity{ID: 205, Kind: model.KindPlayer, Subkind: model.SubPlayerNPC, Name: "King of Hades",
		Player: &model.Player{}}
	for _, e := range []*model.Entity{hades, king} {
		if err := w.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	w.System.HadesRegion, w.System.HadesPlayer = hades.ID, king.ID
	a := sc.AddProvince(10000, model.SubPlain, "Pit A")
	b := sc.AddProvince(10001, model.SubPlain, "Pit B")
	for _, p := range []*model.Entity{a, b} {
		if err := w.SetWhere(p.ID, hades.ID); err != nil {
			t.Fatal(err)
		}
	}
	sc.LinkProvinces(a.ID, b.ID, model.DirEast)
	return sc, a, b
}

// Hades fills to 25 denizens of its king, every one running PROG_balrog,
// and they attack the living there but spare a lone wizard who transcends
// death (olympia/hades.c:auto_hades, npc.c:auto_balrog).
//
// INTENT: queue_npc_orders never thinks for hades_player's units, and
// create_hades_nasty gives its undead to indep_player; the denizens act
// and serve the King of Hades.
func TestHadesDenizens(t *testing.T) {
	sc, a, _ := hadesWorld(t)
	w := sc.World
	npc.AutoHades(sc.Engine)
	king, _ := w.Get(w.System.HadesPlayer)
	if got := len(king.Player.Units); got != 25 {
		t.Fatalf("Hades has %d denizens, want 25", got)
	}
	for _, u := range king.Player.Units {
		ue, _ := w.Get(u)
		if ue.Char.NPCProg != npc.ProgBalrog || w.Region(u) != w.System.HadesRegion {
			t.Fatalf("denizen %s runs %d in %s", u, ue.Char.NPCProg, w.Region(u))
		}
	}
	npc.AutoHades(sc.Engine)
	if got := len(king.Player.Units); got != 25 {
		t.Fatalf("a full Hades grew to %d denizens", got)
	}
	checkWorld(t, w)

	// A fresh Hades, so the denizens made above stay out of the way.
	sc, a, _ = hadesWorld(t)
	w = sc.World
	demon, err := w.NewChar(model.SubNI, 314, a.ID, 100, w.System.HadesPlayer, model.LoyNPC, 0, "Lesser Demon")
	if err != nil {
		t.Fatal(err)
	}
	demon.Char.NPCProg = npc.ProgBalrog
	pl := sc.AddPlayer(500, "Mourners", 10)
	wizard := sc.AddNoble(5000, pl.ID, a.ID, "Wizard")
	sc.Teach(wizard.ID, skills.SkillTranscendDeath)
	sc.Engine.QueueNPCOrders(demon.ID)
	if got := unitOrders(w, demon.ID); slices.Contains(got, "attack "+wizard.ID.Code()) {
		t.Fatalf("demon orders %q attack the lone wizard", got)
	}
	mourner := sc.AddNoble(5001, pl.ID, a.ID, "Mourner")
	sc.Engine.QueueNPCOrders(demon.ID)
	got := unitOrders(w, demon.ID)
	if !slices.Contains(got, "attack "+mourner.ID.Code()) {
		t.Fatalf("demon orders %q do not attack the mourner", got)
	}
}

// Balrogs from the deep mines attack anyone who is not an NPC
// (olympia/npc.c:auto_balrog).
func TestBalrogsAttackEveryone(t *testing.T) {
	sc := simtest.New(t, 81, 82, register)
	w := sc.World
	mtn := sc.AddProvince(10000, model.SubMountain, "Crag")
	b, err := w.CreateMonsterStack(itemBalrog, 3, mtn.ID)
	if err != nil {
		t.Fatal(err)
	}
	b.Char.NPCProg = npc.ProgBalrog
	pl := sc.AddPlayer(500, "Miners", 10)
	miner := sc.AddNoble(5000, pl.ID, mtn.ID, "Miner")
	sc.Engine.QueueNPCOrders(b.ID)
	if got, want := unitOrders(w, b.ID), []string{"attack " + miner.ID.Code(), "think"}; !slices.Equal(got, want) {
		t.Fatalf("balrog orders = %q, want %q", got, want)
	}
}

// A demon lord free of its bond turns on its summoner, and otherwise
// roams and pillages (olympia/necro.c:auto_undead).
func TestDemonLordTurnsOnSummoner(t *testing.T) {
	sc := simtest.New(t, 91, 92, register)
	w := sc.World
	yard := sc.AddProvince(10000, model.SubPlain, "Barrows")
	pl := sc.AddPlayer(500, "Necromancers", 10)
	caster := sc.AddNoble(5000, pl.ID, yard.ID, "Caster")
	lord, err := w.NewChar(model.SubDemonLord, id.Zero, yard.ID, 100, w.EnsureIndepPlayer(), model.LoyNPC, 0, "Demon lord")
	if err != nil {
		t.Fatal(err)
	}
	lord.Misc = &model.Misc{SummonedBy: caster.ID}
	sc.Engine.QueueNPCOrders(lord.ID)
	if got, want := unitOrders(w, lord.ID), []string{"attack " + caster.ID.Code(), "think"}; !slices.Equal(got, want) {
		t.Fatalf("demon lord orders = %q, want %q", got, want)
	}
	if lord.Misc.SummonedBy != id.Zero {
		t.Fatal("demon lord still remembers its summoner")
	}
	for range 10 {
		sc.Engine.QueueNPCOrders(lord.ID)
		if got := unitOrders(w, lord.ID); slices.Contains(got, "pillage 1") {
			return
		}
	}
	t.Fatal("demon lord never pillaged in ten tries")
}

// A peasant mob that has left home waits a while, so it can be rallied,
// and then disperses (olympia/npc.c:auto_mob).
func TestPeasantMobDisperses(t *testing.T) {
	sc := simtest.New(t, 93, 94, register)
	w := sc.World
	home := sc.AddProvince(10000, model.SubPlain, "Home")
	away := sc.AddProvince(10001, model.SubPlain, "Away")
	sc.Give(home.ID, sim.ItemMobCookie, 1)
	mob := sim.CreatePeasantMob(sc.Engine, home.ID)
	if mob == id.Zero {
		t.Fatal("no mob raised")
	}
	sc.Engine.QueueNPCOrders(mob)
	if got, want := unitOrders(w, mob), []string{"think"}; !slices.Equal(got, want) {
		t.Fatalf("new mob orders = %q, want %q", got, want)
	}
	if err := w.SetWhere(mob, away.ID); err != nil {
		t.Fatal(err)
	}
	sc.Engine.QueueNPCOrders(mob)
	got := unitOrders(w, mob)
	if len(got) != 4 || !strings.HasPrefix(got[1], "wait time ") || got[2] != "die" {
		t.Fatalf("roaming mob orders = %q, want a wait and then die", got)
	}
	sc.RunTurn()
	if _, ok := w.Get(mob); ok {
		t.Fatal("mob did not disperse")
	}
	if w.HasItem(home.ID, sim.ItemMobCookie) != 1 {
		t.Fatal("the dispersed mob's cookie did not return home")
	}
}

// Monster stacks crowded behind others of the independent player weaken,
// and the sixth and later die (olympia/day.c:weaken_monsters).
func TestCrowdedMonstersWeaken(t *testing.T) {
	sc := simtest.New(t, 95, 96, register)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubMountain, "Crowd")
	var stacks []*model.Entity
	for range 7 {
		s, err := w.CreateMonsterStack(itemOrc, 5, prov.ID)
		if err != nil {
			t.Fatal(err)
		}
		stacks = append(stacks, s)
	}
	npc.WeakenMonsters(sc.Engine)
	for i, s := range stacks {
		_, alive := w.Get(s.ID)
		switch {
		case i >= 5:
			if alive {
				t.Errorf("stack %d survived", i)
			}
		case i >= 2:
			if n := w.HasItem(s.ID, itemOrc); !alive || n != 3 {
				t.Errorf("stack %d has %d orcs, want 3", i, n)
			}
		default:
			if n := w.HasItem(s.ID, itemOrc); !alive || n != 4 {
				t.Errorf("stack %d has %d orcs, want 4", i, n)
			}
		}
	}
	checkWorld(t, w)
}

// New wandering beast stacks appear in thinly settled wild provinces while
// there are fewer independent units than half of them, each with orders
// (olympia/day.c:reseed_monster_provinces).
func TestWanderingBeastsReseed(t *testing.T) {
	sc := simtest.New(t, 97, 98, register)
	w := sc.World
	w.System.SeedHasRun = true
	w.EnsureIndepPlayer()
	var provs []id.EntityID
	for i := range 300 {
		p := sc.AddProvince(id.EntityID(10000+i), model.SubForest, "Wild")
		provs = append(provs, p.ID)
	}
	sc.RunTurn()
	ip, _ := w.Get(w.System.IndepPlayer)
	if len(ip.Player.Units) == 0 {
		t.Fatal("no beasts reseeded in 300 wild provinces")
	}
	for _, u := range ip.Player.Units {
		if !slices.Contains(provs, w.Subloc(u)) {
			t.Errorf("beast %s in %s", u, w.Subloc(u))
		}
		if got := unitOrders(w, u); len(got) == 0 || got[len(got)-1] != "think" {
			t.Errorf("beast %s orders = %q, want a closing think", u, got)
		}
	}
}
