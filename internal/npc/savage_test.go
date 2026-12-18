// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

const (
	skillPersuasion   id.EntityID = 1300
	skillSummonSavage id.EntityID = 1332
	skillKeepSavage   id.EntityID = 1333
)

// savageLand is two linked plains: Home, where the nobles are, and Wilds
// to its east, where savages live.
func savageLand(t *testing.T, seed uint64) (*simtest.Scenario, *model.Entity, *model.Entity) {
	t.Helper()
	sc := simtest.New(t, seed, seed+1, register)
	sc.World.EnsureIndepPlayer()
	home := sc.AddProvince(10000, model.SubPlain, "Home")
	wilds := sc.AddProvince(10001, model.SubPlain, "Wilds")
	sc.LinkProvinces(home.ID, wilds.ID, model.DirEast)
	return sc, home, wilds
}

// newSavage makes a savage stack running the savage program.
func newSavage(t *testing.T, w *world.World, where id.EntityID) *model.Entity {
	t.Helper()
	s, err := w.CreateMonsterStack(skills.ItemSavage, 10, where)
	if err != nil {
		t.Fatal(err)
	}
	s.Char.NPCProg = 0
	return s
}

// errand returns who's loaded order and the orders queued after it.
func errand(w *world.World, who id.EntityID) []string {
	var out []string
	if e, ok := w.Get(who); ok && e.Command != nil && e.Command.State == sim.StateLoad {
		out = append(out, strings.Join(append([]string{e.Command.Line}, e.Command.Args...), " "))
	}
	return append(out, unitOrders(w, who)...)
}

func checkWorld(t *testing.T, w *world.World) {
	t.Helper()
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}

// A savage razes structures it holds or finds empty, drums up help before
// attacking an occupied one, and otherwise moves on, or disperses where
// no sworn noble remains (olympia/savage.c:auto_savage).
func TestAutoSavage(t *testing.T) {
	sc, home, wilds := savageLand(t, 21)
	w := sc.World

	lone := newSavage(t, w, wilds.ID)
	sc.Engine.QueueNPCOrders(lone.ID)
	if got, want := unitOrders(w, lone.ID), []string{"die", "think"}; !slices.Equal(got, want) {
		t.Fatalf("savage alone in the wilds: orders %q, want %q", got, want)
	}

	pl := sc.AddPlayer(500, "Settlers", 10)
	settler := sc.AddNoble(5000, pl.ID, home.ID, "Settler")
	tower := sc.AddSubloc(20000, model.SubTower, "Tower", home.ID)
	raider := newSavage(t, w, home.ID)
	sc.Engine.QueueNPCOrders(raider.ID)
	if got, want := unitOrders(w, raider.ID), []string{"move " + tower.ID.Code(), "raze", "think"}; !slices.Equal(got, want) {
		t.Fatalf("savage beside an empty tower: orders %q, want %q", got, want)
	}

	if err := w.SetWhere(settler.ID, tower.ID); err != nil {
		t.Fatal(err)
	}
	drummer := newSavage(t, w, home.ID)
	sc.Engine.QueueNPCOrders(drummer.ID)
	got := unitOrders(w, drummer.ID)
	if len(got) != 4 || got[0] != "use 98 1" || !strings.HasPrefix(got[1], "wait time ") ||
		got[2] != "attack "+tower.ID.Code() || got[3] != "think" {
		t.Fatalf("savage beside an occupied tower: orders %q", got)
	}
	if w.HasItem(drummer.ID, skills.ItemDrum) != 1 {
		t.Fatal("drumming savage has no drum")
	}

	owner := newSavage(t, w, tower.ID)
	if err := w.SetWhere(settler.ID, home.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.PromotePos(owner.ID, 0); err != nil {
		t.Fatal(err)
	}
	sc.Engine.QueueNPCOrders(owner.ID)
	if got, want := unitOrders(w, owner.ID), []string{"raze", "think"}; !slices.Equal(got, want) {
		t.Fatalf("savage holding a tower: orders %q, want %q", got, want)
	}

	// With a sworn noble about and nothing to raze, savages roam.
	if err := w.SetWhere(owner.ID, home.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.Remove(tower.ID); err != nil {
		t.Fatal(err)
	}
	rover := newSavage(t, w, home.ID)
	sc.Engine.QueueNPCOrders(rover.ID)
	if got, want := unitOrders(w, rover.ID), []string{"move east", "think"}; !slices.Equal(got, want) {
		t.Fatalf("roaming savage: orders %q, want %q", got, want)
	}
}

// A drum or Summon wild men [1332] calls savages from a neighboring
// province without sworn nobles: a challenge brings them to attack the
// drummer, a call to arms to stack with him for three months, and a raid
// to drum, wait, and attack a structure (olympia/savage.c:call_savage).
func TestCallSavage(t *testing.T) {
	sc, home, wilds := savageLand(t, 31)
	w := sc.World
	pl := sc.AddPlayer(500, "Drummers", 10)
	drummer := sc.AddNoble(5000, pl.ID, home.ID, "Drummer")

	if !skills.CallSavage(sc.Engine, wilds.ID, home.ID, drummer.ID, skills.SavageChallenge) {
		t.Fatal("no savages came to the challenge")
	}
	ch := sc.World.ByKind(model.KindChar)
	s := ch[len(ch)-1]
	if s.Char.UnitItem != skills.ItemSavage || s.Char.NPCProg != 0 || w.Subloc(s.ID) != wilds.ID {
		t.Fatalf("challenger %+v in %s, want a savage running program 0 in the wilds", s.Char, w.Subloc(s.ID))
	}
	if n := w.HasItem(s.ID, skills.ItemSavage) + 1; n < 4 || n > 26 || w.HasItem(s.ID, skills.ItemDrum) != 1 {
		t.Fatalf("challenger has %d savages and %d drums, want 4-26 and 1", n, w.HasItem(s.ID, skills.ItemDrum))
	}
	if got, want := errand(w, s.ID), []string{"move " + home.ID.Code(), "attack " + drummer.ID.Code(), "think"}; !slices.Equal(got, want) {
		t.Fatalf("challenger orders %q, want %q", got, want)
	}

	tower := sc.AddSubloc(20000, model.SubTower, "Tower", home.ID)
	skills.CallSavage(sc.Engine, wilds.ID, home.ID, tower.ID, skills.SavageRaid)
	ch = sc.World.ByKind(model.KindChar)
	got := errand(w, ch[len(ch)-1].ID)
	if len(got) != 5 || got[0] != "move "+home.ID.Code() || got[1] != "use 98 1" || got[3] != "attack "+tower.ID.Code() {
		t.Fatalf("raider orders %q", got)
	}

	// Savages never come from where sworn nobles are.
	sc.AddNoble(5001, pl.ID, wilds.ID, "Scout")
	if skills.CallSavage(sc.Engine, wilds.ID, home.ID, drummer.ID, skills.SavageChallenge) {
		t.Fatal("savages came from a province with a sworn noble")
	}
}

// Summon wild men [1332] calls savages to stack with the noble for three
// months; Persuade wild men to remain [1333] adds two, to at most four.
// A fast drumbeat calls no one, and a bond that runs out frees the
// savages to act on their own.
func TestSummonAndKeepSavages(t *testing.T) {
	sc, home, _ := savageLand(t, 41)
	w := sc.World
	pl := sc.AddPlayer(500, "Chiefs", 10)
	chief := sc.AddNoble(5000, pl.ID, home.ID, "Chief")
	sc.Teach(chief.ID, skillPersuasion).Teach(chief.ID, skillSummonSavage).Teach(chief.ID, skillKeepSavage)
	sc.Give(chief.ID, sim.ItemGold, 1000)
	sc.Give(chief.ID, skills.ItemDrum, 1)

	before := skills.CountSavages(w)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nuse 98 2\nuse 1332\nwait time 20\nend\n", pl.ID, chief.ID))
	sc.RunTurn()
	checkWorld(t, w)
	fast := slices.ContainsFunc(w.Events, func(ev model.Event) bool {
		return ev.Actor == chief.ID && ev.Code == "drum_sounded" && ev.Data["speed"] == 2
	})
	if !fast {
		t.Fatal("USE 98 2 did not sound a fast drumbeat")
	}
	if got := skills.CountSavages(w); got != before+1 {
		t.Fatalf("savage stacks = %d, want %d: only the call to arms calls savages", got, before+1)
	}
	var band *model.Entity
	for _, m := range w.StackMembers(chief.ID) {
		if me, _ := w.Get(m); me.Char.UnitItem == skills.ItemSavage {
			band = me
		}
	}
	// Three months, one of which passes at the end of this turn.
	if band == nil || band.Char.LoyaltyKind != model.LoySummon || band.Char.LoyaltyRate != 2 {
		t.Fatalf("summoned band %+v, want stacked with the chief, bonded for 2 more months", band)
	}

	// INTENT: doc/r.texi "Persuade wild men to remain [1333]" adds two
	// months "to a maximum of four"; savage.c:d_keep_savage's
	// max(rate + 2, 4) would make it 5.
	band.Char.LoyaltyRate = 3
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nuse 1333 %s\nend\n", pl.ID, chief.ID, band.ID))
	sc.RunTurn()
	checkWorld(t, w)
	if band.Char.LoyaltyRate != 3 {
		t.Fatalf("band bond after persuading = %d, want 4 less a month", band.Char.LoyaltyRate)
	}

	// When the bond runs out, the band leaves the chief and roams as
	// savages do (olympia/day.c:loyalty_decay, LOY_summon).
	band.Char.LoyaltyRate = 1
	sc.RunTurn()
	checkWorld(t, w)
	if w.StackParent(band.ID) != id.Zero || band.Char.LoyaltyKind != model.LoyNPC {
		t.Fatalf("expired band: parent %s, loyalty %s; want free, npc", w.StackParent(band.ID), band.Char.LoyaltyKind)
	}
	sc.RunTurn()
	checkWorld(t, w)
	// Free savages leave a province with sworn nobles in it, and disperse
	// where there are none.
	if _, alive := w.Get(band.ID); alive && w.Subloc(band.ID) == home.ID {
		t.Fatalf("freed band stayed with the chief: orders %q", errand(w, band.ID))
	}

	// Three savage stacks are all one noble may lead.
	for range 3 {
		s := newSavage(t, w, home.ID)
		if err := w.JoinStack(s.ID, chief.ID); err != nil {
			t.Fatal(err)
		}
	}
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nuse 1332\nend\n", pl.ID, chief.ID))
	sc.RunTurn()
	if !hasEvent(w, chief.ID, "summon_savage_limit") {
		t.Fatal("a noble leading three savage stacks summoned more")
	}
}

// Each month, every structure in a province without a garrison has a 5%
// chance that savages from next door come to raid it: they arrive, drum
// for help, wait, and attack (olympia/savage.c:init_savage_attacks).
func TestSavageRaids(t *testing.T) {
	sc, home, wilds := savageLand(t, 51)
	w := sc.World
	towers := map[id.EntityID]bool{}
	for i := range 20 {
		towers[sc.AddSubloc(id.EntityID(20000+i), model.SubTower, "Tower", home.ID).ID] = true
	}
	// A garrisoned province next door is never raided.
	fort := sc.AddProvince(10002, model.SubPlain, "Fort")
	sc.LinkProvinces(wilds.ID, fort.ID, model.DirEast)
	for i := range 20 {
		sc.AddSubloc(id.EntityID(21000+i), model.SubTower, "Keep", fort.ID)
	}
	garr, err := w.NewChar(model.SubGarrison, 0, fort.ID, 100, w.System.IndepPlayer, model.LoyNPC, 0, "Garrison")
	if err != nil {
		t.Fatal(err)
	}
	sc.Give(garr.ID, combat.ItemSoldier, 20)

	raided := false
	for range 3 {
		sc.RunTurn()
		checkWorld(t, w)
		for _, c := range w.ByKind(model.KindChar) {
			if c.Char.UnitItem != skills.ItemSavage || w.StackParent(c.ID) != id.Zero {
				continue
			}
			got := unitOrders(w, c.ID)
			if len(got) == 0 || !strings.HasPrefix(got[0], "attack ") {
				continue
			}
			target, err := id.ParseBracketed(strings.TrimPrefix(got[0], "attack "))
			if err != nil || !towers[target] || w.Subloc(c.ID) != home.ID {
				t.Fatalf("raider %s in %s has orders %q, want to attack a tower in Home", c.ID, w.Subloc(c.ID), got)
			}
			raided = true
		}
	}
	if !raided {
		t.Fatal("no savages raided Home's twenty towers in three months")
	}
}

// INTENT: init_savage_attacks counts the world's savages once, so a month
// could raise any number of raiders past MAX_SAVAGES ("max # of savage
// units allowed", olympia/savage.c); the limit holds.
func TestSavageRaidsStopAtLimit(t *testing.T) {
	sc, home, _ := savageLand(t, 61)
	w := sc.World
	for i := range 60 {
		sc.AddSubloc(id.EntityID(20000+i), model.SubTower, "Tower", home.ID)
	}
	far := sc.AddProvince(10009, model.SubPlain, "Far")
	// The other savages belong to a player of their own, so they count
	// toward the limit without acting or being culled for crowding.
	tribe := &model.Entity{ID: 300, Kind: model.KindPlayer, Subkind: model.SubPlayerNPC, Name: "Tribes",
		Player: &model.Player{}}
	if err := w.Add(tribe); err != nil {
		t.Fatal(err)
	}
	for range skills.MaxSavages - 1 {
		s, err := w.CreateMonsterStack(skills.ItemSavage, 5, far.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.SetLord(s.ID, tribe.ID); err != nil {
			t.Fatal(err)
		}
	}
	sc.RunTurn()
	checkWorld(t, w)
	if got := skills.CountSavages(w); got != skills.MaxSavages {
		t.Fatalf("savage stacks = %d, want the limit %d", got, skills.MaxSavages)
	}
}
