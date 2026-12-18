// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc_test

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/npc"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

const (
	itemElf id.EntityID = 25
	itemOrc id.EntityID = 287
)

func register(e *sim.Engine) {
	combat.Register(e)
	skills.Register(e)
	npc.Register(e)
}

func unitOrders(w *world.World, who id.EntityID) []string {
	return orders.UnitOrders(w, w.Player(who), who)
}

func hasEvent(w *world.World, actor id.EntityID, code string) bool {
	return slices.ContainsFunc(w.Events, func(ev model.Event) bool { return ev.Actor == actor && ev.Code == code })
}

// QueueNPCOrders is nil until npc.Register runs, so lower packages can
// tell whether NPC AI is wired in.
func TestQueueNPCOrdersOnlyWhenRegistered(t *testing.T) {
	plain := simtest.New(t, 1, 2, func(e *sim.Engine) { combat.Register(e); skills.Register(e) })
	if plain.Engine.QueueNPCOrders != nil {
		t.Fatal("QueueNPCOrders set without npc.Register")
	}
	sc := simtest.New(t, 1, 2, register)
	if sc.Engine.QueueNPCOrders == nil {
		t.Fatal("npc.Register did not set QueueNPCOrders")
	}
}

// PROG_orc: an orc stack in a wild mountain builds a stronghold, and an
// orc stack beside an empty stronghold moves in and closes it
// (olympia/npc.c:auto_orc).
func TestOrcBuildsOrOccupiesStronghold(t *testing.T) {
	sc := simtest.New(t, 7, 8, register)
	w := sc.World
	peak := sc.AddProvince(10000, model.SubMountain, "Peak")
	orc, err := w.CreateMonsterStack(itemOrc, 20, peak.ID)
	if err != nil {
		t.Fatal(err)
	}
	if orc.Char.NPCProg != npc.ProgOrc {
		t.Fatalf("orc program = %d, want %d", orc.Char.NPCProg, npc.ProgOrc)
	}
	sc.Engine.QueueNPCOrders(orc.ID)
	if got, want := unitOrders(w, orc.ID), []string{"build stronghold", "think"}; !slices.Equal(got, want) {
		t.Fatalf("orc orders = %q, want %q", got, want)
	}

	// Crowded provinces are no place for a stronghold, but an empty one
	// already standing is taken over.
	vale := sc.AddProvince(10001, model.SubMountain, "Vale")
	sc.Give(vale.ID, sim.ItemPeasant, 500)
	hold := sc.AddSubloc(20000, model.SubOrcStronghold, "Old Hold", vale.ID)
	orc2, err := w.CreateMonsterStack(itemOrc, 20, vale.ID)
	if err != nil {
		t.Fatal(err)
	}
	sc.Engine.QueueNPCOrders(orc2.ID)
	want := []string{"move " + hold.ID.Code(), "border " + hold.ID.Code() + " close", "think"}
	if got := unitOrders(w, orc2.ID); !slices.Equal(got, want) {
		t.Fatalf("orc orders = %q, want %q", got, want)
	}
}

// Orc stacks work as their own builders and finish a stronghold
// (olympia/build.c:daily_build counts an NPC's beasts as workers).
func TestOrcStrongholdGetsBuilt(t *testing.T) {
	sc := simtest.New(t, 7, 8, register)
	w := sc.World
	peak := sc.AddProvince(10000, model.SubMountain, "Peak")
	orc, err := w.CreateMonsterStack(itemOrc, 20, peak.ID)
	if err != nil {
		t.Fatal(err)
	}
	sc.Engine.QueueNPCOrders(orc.ID)
	sc.RunTurn()
	if w.SublocHere(peak.ID, model.SubOrcStronghold) == id.Zero {
		t.Fatalf("no finished orc stronghold in %s; orc events: %v", peak.ID, w.Events)
	}
}

// PROG_subloc_monster: a lair monster closes its lair and earns a little
// gold; one that no longer rules its lair dies (olympia/npc.c:auto_subloc).
func TestSublocMonster(t *testing.T) {
	sc := simtest.New(t, 11, 12, register)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubForest, "Woods")
	cave := sc.AddSubloc(20000, model.SubCave, "Cave", prov.ID)
	// Over twice the orc split size (500), so it does not breed this time.
	m, err := w.CreateMonsterStack(itemOrc, 1002, cave.ID)
	if err != nil {
		t.Fatal(err)
	}
	m.Char.NPCProg = npc.ProgSublocMonster
	sc.Engine.QueueNPCOrders(m.ID)
	got := unitOrders(w, m.ID)
	if len(got) < 3 || got[0] != "border "+cave.ID.Code()+" close" || got[len(got)-1] != "think" {
		t.Fatalf("lair monster orders = %q", got)
	}
	if w.HasItem(m.ID, sim.ItemGold) == 0 && !hasEvent(w, m.ID, "npc_treasure") {
		t.Fatalf("lair monster gathered no treasure: orders %q items %v", got, m.Items)
	}

	// A second monster arriving behind the first no longer rules the lair.
	m2, err := w.CreateMonsterStack(itemOrc, 5, cave.ID)
	if err != nil {
		t.Fatal(err)
	}
	m2.Char.NPCProg = npc.ProgSublocMonster
	sc.Engine.QueueNPCOrders(m2.ID)
	if got, want := unitOrders(w, m2.ID), []string{"die", "think"}; !slices.Equal(got, want) {
		t.Fatalf("displaced lair monster orders = %q, want %q", got, want)
	}
}

// faeryWorld builds a two-province Faery with its NPC player.
func faeryWorld(t *testing.T) (*simtest.Scenario, *model.Entity, *model.Entity) {
	t.Helper()
	sc := simtest.New(t, 21, 22, register)
	w := sc.World
	faery := &model.Entity{ID: 58000, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Faery"}
	if err := w.Add(faery); err != nil {
		t.Fatal(err)
	}
	fp := &model.Entity{ID: 204, Kind: model.KindPlayer, Subkind: model.SubPlayerNPC, Name: "Faery player",
		Player: &model.Player{}}
	if err := w.Add(fp); err != nil {
		t.Fatal(err)
	}
	w.System.FaeryRegion, w.System.FaeryPlayer = faery.ID, fp.ID
	a := sc.AddProvince(10000, model.SubForest, "Glade A")
	b := sc.AddProvince(10001, model.SubForest, "Glade B")
	for _, p := range []*model.Entity{a, b} {
		if err := w.SetWhere(p.ID, faery.ID); err != nil {
			t.Fatal(err)
		}
	}
	sc.LinkProvinces(a.ID, b.ID, model.DirEast)
	return sc, a, b
}

func newHunt(t *testing.T, sc *simtest.Scenario, where id.EntityID) *model.Entity {
	t.Helper()
	w := sc.World
	h, err := w.NewChar(model.SubNI, itemElf, where, 100, w.System.FaeryPlayer, model.LoyNPC, 0, "Faery Hunt")
	if err != nil {
		t.Fatal(err)
	}
	h.Char.NPCProg = npc.ProgElf
	sc.Give(h.ID, itemElf, 40)
	return h
}

// PROG_elf: a Faery Hunt warns an intruder first and attacks him once the
// warning has run out (olympia/npc.c:elf_attack).
//
// The hunt strikes the intruder's stack and then follows up on the warned
// noble: elf_attack queues an attack on him and prepends one on his stack.
func TestFaeryHuntWarnsThenAttacks(t *testing.T) {
	sc, a, _ := faeryWorld(t)
	w := sc.World
	hunt := newHunt(t, sc, a.ID)
	pl := sc.AddPlayer(500, "Intruders", 10)
	intruder := sc.AddNoble(5000, pl.ID, a.ID, "Intruder")

	sc.Engine.QueueNPCOrders(hunt.ID)
	if !hasEvent(w, intruder.ID, "faery_warning") || w.GetEffect(intruder.ID, model.EffectFaeryWarning, 0) == 0 {
		t.Fatal("intruder was not warned")
	}
	if slices.ContainsFunc(unitOrders(w, hunt.ID), func(s string) bool { return s == "attack "+intruder.ID.Code() }) {
		t.Fatal("hunt attacked before the warning ran out")
	}

	w.DeleteEffect(intruder.ID, model.EffectFaeryWarning, 0)
	orders.FlushUnitOrders(w, w.Player(hunt.ID), hunt.ID)
	sc.Engine.QueueNPCOrders(hunt.ID)
	if got, want := unitOrders(w, hunt.ID), []string{"attack " + intruder.ID.Code(), "attack " + intruder.ID.Code(), "think"}; !slices.Equal(got, want) {
		t.Fatalf("hunt orders = %q, want %q", got, want)
	}
	if !w.IsHostile(w.System.FaeryPlayer, intruder.ID) {
		t.Fatal("Faery player is not hostile to the intruder")
	}

	// A warned noble stacked beneath a leader in a sublocation: the hunt
	// attacks the sublocation, then his leader, then him.
	glen := sc.AddSubloc(20000, model.SubCave, "Glen", a.ID)
	leader := sc.AddNoble(5001, pl.ID, glen.ID, "Leader")
	follower := sc.AddNoble(5002, pl.ID, glen.ID, "Follower")
	if err := w.JoinStack(follower.ID, leader.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.SetWhere(intruder.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.TakePrisoner(hunt.ID, intruder.ID); err != nil {
		t.Fatal(err)
	}
	fp, _ := w.Get(w.System.FaeryPlayer)
	fp.Misc.NPCMemory = append(fp.Misc.NPCMemory, follower.ID)
	orders.FlushUnitOrders(w, w.Player(hunt.ID), hunt.ID)
	sc.Engine.QueueNPCOrders(hunt.ID)
	got := unitOrders(w, hunt.ID)
	want := []string{"attack " + glen.ID.Code(), "attack " + leader.ID.Code(), "attack " + follower.ID.Code()}
	if len(got) < 3 || !slices.Equal(got[:3], want) {
		t.Fatalf("hunt orders = %q, want them to start %q", got, want)
	}
}

// PROG_elf: a hunt that does not rule its glade patrols onward, and
// stacked archers wait for their leader (olympia/npc.c:auto_elf).
func TestFaeryHuntPatrols(t *testing.T) {
	sc, a, b := faeryWorld(t)
	w := sc.World
	// An independent beast stack got here first.
	if _, err := w.CreateMonsterStack(itemOrc, 5, a.ID); err != nil {
		t.Fatal(err)
	}
	hunt := newHunt(t, sc, a.ID)
	archers := newHunt(t, sc, a.ID)
	if err := w.JoinStack(archers.ID, hunt.ID); err != nil {
		t.Fatal(err)
	}
	sc.Engine.QueueNPCOrders(hunt.ID)
	if got, want := unitOrders(w, hunt.ID), []string{"move east", "think"}; !slices.Equal(got, want) {
		t.Fatalf("hunt orders = %q, want %q (toward %s)", got, want, b.ID)
	}
	sc.Engine.QueueNPCOrders(archers.ID)
	if got, want := unitOrders(w, archers.ID), []string{"wait time 7", "think"}; !slices.Equal(got, want) {
		t.Fatalf("archer orders = %q, want %q", got, want)
	}
}

// INTENT: olympia/faery.c:create_elven_hunt never starts PROG_elf, and
// queue_npc_orders skips faery_player's units, so hunts never patrol. New
// hunts get their first orders.
func TestNewFaeryHuntsGetOrders(t *testing.T) {
	sc, _, _ := faeryWorld(t)
	w := sc.World
	sim.UpdateFaery(sc.Engine)
	fp, _ := w.Get(w.System.FaeryPlayer)
	if len(fp.Player.Units) == 0 {
		t.Fatal("no Faery Hunts made")
	}
	for _, u := range fp.Player.Units {
		if got := unitOrders(w, u); len(got) == 0 || got[len(got)-1] != "think" {
			t.Fatalf("hunt %s orders = %q, want a closing think", u, got)
		}
	}
}

// buildLife makes a world with an orc, a lair monster, Faery Hunts, and an
// intruder in Faery.
func buildLife(t *testing.T) *simtest.Scenario {
	t.Helper()
	sc, a, _ := faeryWorld(t)
	w := sc.World
	peak := sc.AddProvince(10010, model.SubMountain, "Peak")
	if _, err := w.CreateMonsterStack(itemOrc, 30, peak.ID); err != nil {
		t.Fatal(err)
	}
	cave := sc.AddSubloc(20000, model.SubCave, "Cave", peak.ID)
	lair, err := w.CreateMonsterStack(itemOrc, 8, cave.ID)
	if err != nil {
		t.Fatal(err)
	}
	lair.Char.NPCProg = npc.ProgSublocMonster
	newHunt(t, sc, a.ID)
	pl := sc.AddPlayer(500, "Intruders", 10)
	sc.AddNoble(5000, pl.ID, a.ID, "Intruder")
	return sc
}

func saveBytes(t *testing.T, w *world.World) map[string][]byte {
	t.Helper()
	dir := t.TempDir()
	if err := store.Save(dir, w); err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = b
	}
	return out
}

// NPCs act over several turns with world.Check clean after each, the same
// seed gives the same store, and a save and reload mid-game changes nothing.
func TestNPCTurnsAreDeterministic(t *testing.T) {
	run := func() map[string][]byte {
		sc := buildLife(t)
		for range 3 {
			sc.RunTurn()
		}
		return saveBytes(t, sc.World)
	}
	first, second := run(), run()

	sc := buildLife(t)
	sc.RunTurn()
	dir := t.TempDir()
	if err := store.Save(dir, sc.World); err != nil {
		t.Fatal(err)
	}
	w, err := store.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	reloaded := simtest.FromWorld(t, w, register)
	reloaded.RunTurn().RunTurn()
	third := saveBytes(t, reloaded.World)

	for name, b := range first {
		if !bytes.Equal(b, second[name]) {
			t.Errorf("%s differs between two runs with the same seed", name)
		}
		if !bytes.Equal(b, third[name]) {
			t.Errorf("%s differs after a save and reload", name)
		}
	}
}

// Orcs execute their prisoners but spare unsworn hostages of the
// independent player (olympia/npc.c:auto_orc, execute_prisoners).
//
// INTENT: execute_prisoners compares loyal_rate(pris) with LOY_unsworn;
// its comment says to spare LOY_unsworn independent nobles, which is the
// prisoner's loyalty kind.
func TestOrcExecutesPrisonersButNotHostages(t *testing.T) {
	sc := simtest.New(t, 31, 32, register)
	w := sc.World
	vale := sc.AddProvince(10000, model.SubMountain, "Vale")
	sc.Give(vale.ID, sim.ItemPeasant, 500) // no stronghold building here
	orc, err := w.CreateMonsterStack(itemOrc, 20, vale.ID)
	if err != nil {
		t.Fatal(err)
	}
	hostage, err := w.NewChar(model.SubNone, id.Zero, orc.ID, 100, w.EnsureIndepPlayer(), model.LoyUnsworn, 3, "Princess")
	if err != nil {
		t.Fatal(err)
	}
	hostage.Char.Prisoner = true
	pl := sc.AddPlayer(500, "Knights", 10)
	knight := sc.AddNoble(5000, pl.ID, vale.ID, "Knight")
	if err := w.TakePrisoner(orc.ID, knight.ID); err != nil {
		t.Fatal(err)
	}
	sc.Engine.QueueNPCOrders(orc.ID)
	got := unitOrders(w, orc.ID)
	if !slices.Contains(got, "execute "+knight.ID.Code()) {
		t.Fatalf("orc orders %q do not execute the knight", got)
	}
	if slices.Contains(got, "execute "+hostage.ID.Code()) {
		t.Fatalf("orc orders %q execute the hostage", got)
	}
}

// An orc drops its riding horses but keeps its gold, trade goods, unique
// items, and fighters, and does nothing else that month; a lair monster
// keeps its horses as treasure.
//
// INTENT: olympia/npc.c:auto_drop's "!subkind(e->item) == sub_trade_good"
// is always false, so the C never drops anything; its "Drop useless stuff"
// comment and the owner's ruling on #60 mean to drop these, with lair
// monsters exempt.
func TestNPCDropsUselessItems(t *testing.T) {
	const (
		itemRidingHorse id.EntityID = 52
		itemPepper      id.EntityID = 88
	)
	sc := simtest.New(t, 51, 52, register)
	w := sc.World
	vale := sc.AddProvince(10000, model.SubMountain, "Vale")
	sc.Give(vale.ID, sim.ItemPeasant, 500) // no stronghold building here
	orc, err := w.CreateMonsterStack(itemOrc, 20, vale.ID)
	if err != nil {
		t.Fatal(err)
	}
	sc.Give(orc.ID, sim.ItemGold, 40)
	sc.Give(orc.ID, itemPepper, 3)
	sc.Give(orc.ID, sim.ItemSoldier, 5)
	sc.Give(orc.ID, itemRidingHorse, 7)
	if _, err := w.CreateUniqueItem(orc.ID, model.SubMagicArtifact, "Bone Ring"); err != nil {
		t.Fatal(err)
	}
	sc.Engine.QueueNPCOrders(orc.ID)
	if got, want := unitOrders(w, orc.ID), []string{"drop " + itemRidingHorse.Code() + " 7", "think"}; !slices.Equal(got, want) {
		t.Fatalf("orc orders = %q, want %q", got, want)
	}
	sc.RunTurn()
	if n := w.HasItem(orc.ID, itemRidingHorse); n != 0 {
		t.Fatalf("orc still has %d riding horses", n)
	}

	prov := sc.AddProvince(10001, model.SubForest, "Woods")
	cave := sc.AddSubloc(20000, model.SubCave, "Cave", prov.ID)
	m, err := w.CreateMonsterStack(itemOrc, 1002, cave.ID) // too many to breed
	if err != nil {
		t.Fatal(err)
	}
	m.Char.NPCProg = npc.ProgSublocMonster
	sc.Give(m.ID, itemRidingHorse, 4)
	sc.Engine.QueueNPCOrders(m.ID)
	if got := unitOrders(w, m.ID); slices.ContainsFunc(got, func(o string) bool { return strings.HasPrefix(o, "drop") }) {
		t.Fatalf("lair monster orders %q drop its treasure", got)
	}
}

// A lair monster attacks a weak intruder in its lair.
//
// INTENT: olympia/npc.c:auto_subloc queues "Subloc attack." as an order,
// which is no command; it is a note in the monster's report.
func TestSublocMonsterAttacksIntruder(t *testing.T) {
	sc := simtest.New(t, 41, 42, register)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubForest, "Woods")
	cave := sc.AddSubloc(20000, model.SubCave, "Cave", prov.ID)
	m, err := w.CreateMonsterStack(itemOrc, 30, cave.ID)
	if err != nil {
		t.Fatal(err)
	}
	m.Char.NPCProg = npc.ProgSublocMonster
	pl := sc.AddPlayer(500, "Delvers", 10)
	delver := sc.AddNoble(5000, pl.ID, cave.ID, "Delver")
	// smart_estimate multiplies by the men in a stack, so a lone noble
	// counts for nothing and is never a target.
	sc.Give(delver.ID, sim.ItemSoldier, 5)
	sc.Engine.QueueNPCOrders(m.ID)
	if got, want := unitOrders(w, m.ID), []string{"attack " + delver.ID.Code(), "think"}; !slices.Equal(got, want) {
		t.Fatalf("lair monster orders = %q, want %q", got, want)
	}
	if !hasEvent(w, m.ID, "npc_subloc_attack") {
		t.Fatal("lair monster did not note its attack")
	}
}
