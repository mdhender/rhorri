// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"path/filepath"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

const skillArtifactConstruction id.EntityID = 3100

// artMage adds a magician who knows Artifact construction and sks.
func artMage(sc *simtest.Scenario, eid, pl, loc id.EntityID, curAura, maxAura int, sks ...id.EntityID) *model.Entity {
	m := addMage(sc, eid, pl, loc, fmt.Sprintf("Mage%d", eid), curAura, maxAura)
	sc.Teach(eid, skillArtifactConstruction)
	for _, sk := range sks {
		sc.Teach(eid, sk)
	}
	return m
}

// giveArtifact gives who a new artifact of type t.
func giveArtifact(t *testing.T, sc *simtest.Scenario, who id.EntityID, a model.Artifact) id.EntityID {
	t.Helper()
	art, err := sc.World.CreateUniqueItem(who, model.SubMagicArtifact, "Trinket")
	if err != nil {
		t.Fatal(err)
	}
	art.Item.Weight = 1
	art.Item.Artifact = &a
	return art.ID
}

// eventData returns the int field key of who's only event with code.
func eventData(t *testing.T, sc *simtest.Scenario, who id.EntityID, code, key string) int {
	t.Helper()
	evs := events(sc, who, code)
	if len(evs) != 1 {
		t.Fatalf("%s %q events = %d, want 1", who, code, len(evs))
	}
	n, ok := evs[0].Data[key].(int)
	if !ok {
		t.Fatalf("%s %q data %q = %v, want int", who, code, key, evs[0].Data[key])
	}
	return n
}

// heldArtifacts lists the artifacts who carries.
func heldArtifacts(sc *simtest.Scenario, who id.EntityID) []id.EntityID {
	var out []id.EntityID
	ent, _ := sc.World.Get(who)
	for _, it := range ent.Items {
		if it.Qty > 0 && sc.World.ArtifactOf(it.Item) != nil {
			out = append(out, it.Item)
		}
	}
	return out
}

// Forge auraculum [3130] trades maximum aura for an auraculum worth twice
// that, consumes 100 gold and 5 mithril, teaches Advanced sorcery, and works
// once; asking for more aura than the maximum or lacking mithril is refused
// (doc/r.texi "Forge auraculum", olympia/art.c:v_forge_aura, d_forge_aura).
func TestForgeAuraculum(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Smiths", 10)
	smith := artMage(sc, 5000, pl.ID, prov.ID, 20, 10, 3130)
	greedy := artMage(sc, 5001, pl.ID, prov.ID, 20, 10, 3130)
	poor := artMage(sc, 5002, pl.ID, prov.ID, 20, 10, 3130)
	for _, m := range []id.EntityID{smith.ID, greedy.ID, poor.ID} {
		sc.Give(m, sim.ItemGold, 100)
	}
	sc.Give(smith.ID, sim.ItemMithril, 5).Give(greedy.ID, sim.ItemMithril, 5).Give(poor.ID, sim.ItemMithril, 4)

	submitAll(sc, pl.ID,
		unitOrders(smith.ID, `use 3130 5 "Ring of power"`),
		unitOrders(greedy.ID, "use 3130 11"),
		unitOrders(poor.ID, "use 3130 5"))
	sc.RunTurn()

	ac := sc.World.HasAuraculum(smith.ID)
	if ac == id.Zero {
		t.Fatalf("smith has no auraculum")
	}
	ace, _ := sc.World.Get(ac)
	if ace.Name != "Ring of power" || ace.Item.Artifact.Type != model.ArtAuraculum ||
		ace.Item.Artifact.Param1 != int(smith.ID) || ace.Item.Artifact.Param2 != 10 {
		t.Fatalf("auraculum = %q %+v, want Ring of power, creator %s, +10", ace.Name, *ace.Item.Artifact, smith.ID)
	}
	// 10 - 5 invested, + 1 for learning Advanced sorcery, a magic skill
	// (olympia/use.c:learn_skill), + 10 from the auraculum.
	if smith.Char.Magic.MaxAura != 6 || sc.World.MaxEffAura(smith.ID) != 16 {
		t.Fatalf("max aura = %d (eff %d), want 6 (16)", smith.Char.Magic.MaxAura, sc.World.MaxEffAura(smith.ID))
	}
	if sc.World.HasItem(smith.ID, sim.ItemGold) != 0 || sc.World.HasItem(smith.ID, sim.ItemMithril) != 0 {
		t.Fatalf("smith gold/mithril = %d/%d, want 0/0",
			sc.World.HasItem(smith.ID, sim.ItemGold), sc.World.HasItem(smith.ID, sim.ItemMithril))
	}
	if e := sc.World.GetSkillEntry(smith.ID, skills.SkillAdvSorcery); e == nil || e.Know != model.SkillKnown {
		t.Fatalf("smith did not learn Advanced sorcery")
	}
	one(t, sc, greedy.ID, "forge_aura_max")
	one(t, sc, poor.ID, "use_missing_item")
	if sc.World.HasAuraculum(greedy.ID) != id.Zero || sc.World.HasAuraculum(poor.ID) != id.Zero {
		t.Fatalf("a refused mage forged an auraculum")
	}

	sc.Give(smith.ID, sim.ItemGold, 100).Give(smith.ID, sim.ItemMithril, 5)
	submitAll(sc, pl.ID, unitOrders(smith.ID, "use 3130 1"))
	sc.RunTurn()
	one(t, sc, smith.ID, "forge_aura_once")
}

// Forging a weapon, armor, or bow [3134-3136] costs the aura given (at
// most 20), 500 gold once, and one mithril or mallorn wood, and makes a
// combat artifact worth five times the aura (doc/r.texi "Forge magical
// weapon"; olympia/art.c:d_forge_art_x).
func TestForgeCombatArtifacts(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Smiths", 10)
	sword := artMage(sc, 5000, pl.ID, prov.ID, 30, 30, 3134)
	armor := artMage(sc, 5001, pl.ID, prov.ID, 30, 30, 3135)
	bow := artMage(sc, 5002, pl.ID, prov.ID, 30, 30, 3136)
	sc.Give(sword.ID, sim.ItemGold, 600).Give(sword.ID, sim.ItemMithril, 2)
	sc.Give(armor.ID, sim.ItemGold, 499).Give(armor.ID, sim.ItemMithril, 1)
	sc.Give(bow.ID, sim.ItemGold, 500)

	submitAll(sc, pl.ID,
		unitOrders(sword.ID, `use 3134 25 "Sword of Death"`),
		unitOrders(armor.ID, "use 3135 5"),
		unitOrders(bow.ID, "use 3136 5"))
	sc.RunTurn()

	arts := heldArtifacts(sc, sword.ID)
	if len(arts) != 1 {
		t.Fatalf("sword mage artifacts = %v, want 1", arts)
	}
	ent, _ := sc.World.Get(arts[0])
	if a := ent.Item.Artifact; ent.Name != "Sword of Death" || a.Type != model.ArtCombat ||
		a.Param1 != 100 || a.Param2 != world.CANMelee || ent.Item.Weight != 10 {
		t.Fatalf("sword = %q %+v weight %d, want Sword of Death, combat +100 melee, weight 10", ent.Name, *a, ent.Item.Weight)
	}
	if eventData(t, sc, sword.ID, "forge_art_done", "bonus") != 100 {
		t.Fatalf("aura above 20 was not capped")
	}
	// INTENT: olympia/art.c:d_forge_art_x charges 500 gold twice; the
	// spell asks for 500, so 100 of the 600 is left.
	if g := sc.World.HasItem(sword.ID, sim.ItemGold); g != 100 {
		t.Fatalf("sword mage gold = %d, want 100", g)
	}
	if m := sc.World.HasItem(sword.ID, sim.ItemMithril); m != 1 {
		t.Fatalf("sword mage mithril = %d, want 1", m)
	}
	one(t, sc, armor.ID, "forge_art_gold")
	// INTENT: olympia/art.c's "!has_item(...) >= 1" test means a missing material.
	one(t, sc, bow.ID, "forge_art_material")
	if len(heldArtifacts(sc, armor.ID))+len(heldArtifacts(sc, bow.ID)) != 0 {
		t.Fatalf("a refused forge made an artifact")
	}
	if sc.World.HasItem(armor.ID, sim.ItemGold) != 499 || sc.World.HasItem(bow.ID, sim.ItemGold) != 500 {
		t.Fatalf("a refused forge took gold")
	}
}

// Destroy artifact [3103] returns the aura invested in a combat artifact or
// auraculum, and refuses items that are not held or not artifacts
// (doc/r.texi "Destroy artifact": never more than invested;
// olympia/art.c:d_destroy_art).
func TestDestroyArtifact(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Breakers", 10)
	m1 := artMage(sc, 5000, pl.ID, prov.ID, 10, 50, 3103)
	m2 := artMage(sc, 5001, pl.ID, prov.ID, 10, 50, 3103)
	m3 := artMage(sc, 5002, pl.ID, prov.ID, 10, 50, 3103)
	m4 := artMage(sc, 5003, pl.ID, prov.ID, 1, 50, 3103)
	other := sc.AddNoble(5004, pl.ID, prov.ID, "Other")
	// A combat artifact whose aura was 3; its Param2 has a combat bit set
	// for an auraculum too, which C would have mixed up.
	sword := giveArtifact(t, sc, m1.ID, model.Artifact{Type: model.ArtCombat, Param1: 15, Param2: world.CANMelee})
	aurac := giveArtifact(t, sc, m2.ID, model.Artifact{Type: model.ArtAuraculum, Param1: int(other.ID), Param2: 14})
	theirs := giveArtifact(t, sc, other.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
	sc.Give(m3.ID, sim.ItemWood, 1)
	cheap := giveArtifact(t, sc, m4.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})

	submitAll(sc, pl.ID,
		unitOrders(m1.ID, "use 3103 "+sword.String()),
		unitOrders(m2.ID, "use 3103 "+aurac.String()),
		unitOrders(m3.ID, "use 3103 "+theirs.String(), "use 3103 "+sim.ItemWood.String()),
		unitOrders(m4.ID, "use 3103 "+cheap.String()))
	sc.RunTurn()

	if got := eventData(t, sc, m1.ID, "destroy_art_done", "aura"); got != 3 {
		t.Fatalf("combat artifact aura = %d, want 3", got)
	}
	if got := eventData(t, sc, m2.ID, "destroy_art_done", "aura"); got != 7 {
		t.Fatalf("auraculum aura = %d, want 7", got)
	}
	for _, art := range []id.EntityID{sword, aurac} {
		if _, ok := sc.World.Get(art); ok {
			t.Fatalf("%s still exists", art)
		}
	}
	one(t, sc, m3.ID, "art_not_held")
	one(t, sc, m3.ID, "art_not_artifact")
	one(t, sc, m4.ID, "use_no_aura")
	if sc.World.HasItem(other.ID, theirs) != 1 || sc.World.HasItem(m4.ID, cheap) != 1 {
		t.Fatalf("a refused destroy removed an artifact")
	}
}

// alive reports whether eid is still a living character.
func alive(sc *simtest.Scenario, eid id.EntityID) bool {
	ent, ok := sc.World.Get(eid)
	return ok && ent.Kind == model.KindChar
}

// Forge auraculum [3130] records the province the auraculum was forged in,
// even from inside a city, so AuraculumBound can be turned on later.
func TestForgeAuraculumRecordsProvince(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(10001, model.SubCity, "Town", prov.ID)
	pl := sc.AddPlayer(500, "Smiths", 10)
	smith := artMage(sc, 5000, pl.ID, city.ID, 20, 10, 3130)
	sc.Give(smith.ID, sim.ItemGold, 100).Give(smith.ID, sim.ItemMithril, 5)

	submitAll(sc, pl.ID, unitOrders(smith.ID, "use 3130 5"))
	sc.RunTurn()

	a := sc.World.ArtifactOf(sc.World.HasAuraculum(smith.ID))
	if a == nil || a.ForgedIn != prov.ID {
		t.Fatalf("auraculum = %+v, want forged in %s", a, prov.ID)
	}
	assertWorldValid(t, sc.World)
}

// With World.System.AuraculumBound off (the default), Destroy artifact
// [3103] destroys an auraculum anywhere, refunds the aura invested, and its
// maker lives, even when he destroys it himself (olympia/art.c:d_destroy_art).
func TestDestroyAuraculumUnbound(t *testing.T) {
	sc := newCombatSkillScenario(t, 51, 52)
	home := sc.AddProvince(10000, model.SubPlain, "Home")
	away := sc.AddProvince(10001, model.SubForest, "Away")
	pl := sc.AddPlayer(500, "Breakers", 10)
	breaker := artMage(sc, 5000, pl.ID, away.ID, 10, 50, 3103)
	maker := sc.AddNoble(5001, pl.ID, home.ID, "Maker")
	self := artMage(sc, 5002, pl.ID, away.ID, 10, 50, 3103)
	theirs := giveArtifact(t, sc, breaker.ID,
		model.Artifact{Type: model.ArtAuraculum, Param1: int(maker.ID), Param2: 14, ForgedIn: home.ID})
	own := giveArtifact(t, sc, self.ID,
		model.Artifact{Type: model.ArtAuraculum, Param1: int(self.ID), Param2: 8, ForgedIn: home.ID})
	self.Char.Magic.Auraculum = own

	submitAll(sc, pl.ID,
		unitOrders(breaker.ID, "use 3103 "+theirs.String()),
		unitOrders(self.ID, "use 3103 "+own.String()))
	sc.RunTurn()

	if got := eventData(t, sc, breaker.ID, "destroy_art_done", "aura"); got != 7 {
		t.Fatalf("breaker aura gained = %d, want 7", got)
	}
	if got := eventData(t, sc, self.ID, "destroy_art_done", "aura"); got != 4 {
		t.Fatalf("self aura gained = %d, want 4", got)
	}
	for _, art := range []id.EntityID{theirs, own} {
		if _, ok := sc.World.Get(art); ok {
			t.Fatalf("%s still exists", art)
		}
	}
	if !alive(sc, maker.ID) || !alive(sc, self.ID) {
		t.Fatalf("a maker died with AuraculumBound off")
	}
	if n := len(events(sc, maker.ID, "auraculum_destroyed")) + len(events(sc, self.ID, "auraculum_destroyed")); n != 0 {
		t.Fatalf("auraculum_destroyed events = %d, want 0", n)
	}
	assertWorldValid(t, sc.World)
}

// With World.System.AuraculumBound on, an auraculum may be destroyed only in
// the province it was forged in (a city inside it counts), and destroying it
// kills its maker while the caster still gains the aura invested. Other
// artifacts, auraculums whose forge province is unknown, and auraculums whose
// maker is gone are unaffected by the province rule or the death.
// INTENT: doc/r.texi "Forge auraculum" ("its destruction would deal him an
// instant, fatal blow"; "may only be destroyed in the province in which it
// was created") over olympia/art.c:d_destroy_art (#50).
func TestDestroyAuraculumBound(t *testing.T) {
	sc := newCombatSkillScenario(t, 53, 54)
	sc.World.System.AuraculumBound = true
	home := sc.AddProvince(10000, model.SubPlain, "Home")
	city := sc.AddSubloc(10002, model.SubCity, "Town", home.ID)
	away := sc.AddProvince(10001, model.SubForest, "Away")
	pl := sc.AddPlayer(500, "Breakers", 10)

	// Destroys another mage's auraculum in a city of its forge province.
	breaker := artMage(sc, 5000, pl.ID, city.ID, 10, 50, 3103)
	victim := artMage(sc, 5001, pl.ID, away.ID, 10, 50)
	theirs := giveArtifact(t, sc, breaker.ID,
		model.Artifact{Type: model.ArtAuraculum, Param1: int(victim.ID), Param2: 14, ForgedIn: home.ID})
	victim.Char.Magic.Auraculum = theirs

	// Tries outside the forge province: refused, nothing changes.
	wrong := artMage(sc, 5002, pl.ID, away.ID, 10, 50, 3103)
	keeper := sc.AddNoble(5003, pl.ID, home.ID, "Keeper")
	kept := giveArtifact(t, sc, wrong.ID,
		model.Artifact{Type: model.ArtAuraculum, Param1: int(keeper.ID), Param2: 6, ForgedIn: home.ID})
	// The rule is only for auraculums: a combat artifact goes anywhere.
	sword := giveArtifact(t, sc, wrong.ID,
		model.Artifact{Type: model.ArtCombat, Param1: 15, Param2: world.CANMelee})

	// Destroys his own auraculum at home and dies of it.
	self := artMage(sc, 5004, pl.ID, home.ID, 10, 50, 3103)
	own := giveArtifact(t, sc, self.ID,
		model.Artifact{Type: model.ArtAuraculum, Param1: int(self.ID), Param2: 8, ForgedIn: home.ID})
	self.Char.Magic.Auraculum = own

	// Unknown forge province: destroyable anywhere, still fatal.
	legacy := artMage(sc, 5005, pl.ID, away.ID, 10, 50, 3103)
	old := sc.AddNoble(5006, pl.ID, home.ID, "Old")
	unknown := giveArtifact(t, sc, legacy.ID,
		model.Artifact{Type: model.ArtAuraculum, Param1: int(old.ID), Param2: 4})

	// Maker no longer exists: destroyed, nobody dies.
	orphanBreaker := artMage(sc, 5007, pl.ID, home.ID, 10, 50, 3103)
	orphan := giveArtifact(t, sc, orphanBreaker.ID,
		model.Artifact{Type: model.ArtAuraculum, Param1: 5999, Param2: 2, ForgedIn: home.ID})

	submitAll(sc, pl.ID,
		unitOrders(breaker.ID, "use 3103 "+theirs.String()),
		unitOrders(wrong.ID, "use 3103 "+kept.String(), "use 3103 "+sword.String()),
		unitOrders(self.ID, "use 3103 "+own.String()),
		unitOrders(legacy.ID, "use 3103 "+unknown.String()),
		unitOrders(orphanBreaker.ID, "use 3103 "+orphan.String()))
	sc.RunTurn()

	if got := eventData(t, sc, breaker.ID, "destroy_art_done", "aura"); got != 7 {
		t.Fatalf("breaker aura gained = %d, want 7", got)
	}
	if alive(sc, victim.ID) {
		t.Fatalf("victim survived the destruction of his auraculum")
	}
	one(t, sc, victim.ID, "auraculum_destroyed")
	if !alive(sc, breaker.ID) {
		t.Fatalf("breaker died destroying someone else's auraculum")
	}

	one(t, sc, wrong.ID, "destroy_art_auraculum_province")
	if sc.World.HasItem(wrong.ID, kept) != 1 || !alive(sc, keeper.ID) {
		t.Fatalf("a refused destroy removed the auraculum or killed its maker")
	}
	if got := eventData(t, sc, wrong.ID, "destroy_art_done", "aura"); got != 3 {
		t.Fatalf("sword aura gained = %d, want 3 (only the sword is destroyed)", got)
	}
	if _, ok := sc.World.Get(sword); ok {
		t.Fatalf("sword still exists")
	}

	if alive(sc, self.ID) {
		t.Fatalf("self survived destroying his own auraculum")
	}
	one(t, sc, self.ID, "auraculum_destroyed")

	if alive(sc, old.ID) {
		t.Fatalf("maker of an auraculum with no forge province survived")
	}
	if !alive(sc, legacy.ID) {
		t.Fatalf("legacy breaker died")
	}

	if _, ok := sc.World.Get(orphan); ok || !alive(sc, orphanBreaker.ID) {
		t.Fatalf("orphan auraculum kept (%v) or its breaker died", ok)
	}
	for _, art := range []id.EntityID{theirs, own, unknown} {
		if _, ok := sc.World.Get(art); ok {
			t.Fatalf("%s still exists", art)
		}
	}
	assertWorldValid(t, sc.World)
}

// AuraculumBound survives a save and reload, on or off.
func TestAuraculumBoundStored(t *testing.T) {
	for _, on := range []bool{false, true} {
		sc := newScenario(t)
		sc.World.System.AuraculumBound = on
		dir := filepath.Join(t.TempDir(), "store")
		if err := store.Save(dir, sc.World); err != nil {
			t.Fatalf("store.Save: %v", err)
		}
		loaded, err := store.Load(dir)
		if err != nil {
			t.Fatalf("store.Load: %v", err)
		}
		if loaded.System.AuraculumBound != on {
			t.Fatalf("AuraculumBound = %v after reload, want %v", loaded.System.AuraculumBound, on)
		}
	}
}

// Mutate Artifact [3131] turns a held artifact into a new random one, but
// not a combat artifact, auraculum, or orb (doc/r.texi "Mutate Artifact";
// olympia/art.c:v_mutate_art).
func TestMutateArtifact(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Changers", 10)
	m1 := artMage(sc, 5000, pl.ID, prov.ID, 20, 20, 3131)
	m2 := artMage(sc, 5001, pl.ID, prov.ID, 20, 20, 3131)
	ring := giveArtifact(t, sc, m1.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
	orb := giveArtifact(t, sc, m2.ID, model.Artifact{Type: model.ArtOrb, Uses: 3})
	blade := giveArtifact(t, sc, m2.ID, model.Artifact{Type: model.ArtCombat, Param1: 10, Param2: world.CANMelee})

	submitAll(sc, pl.ID,
		unitOrders(m1.ID, "use 3131 "+ring.String()),
		unitOrders(m2.ID, "use 3131 "+orb.String(), "use 3131 "+blade.String()))
	sc.RunTurn()

	one(t, sc, m1.ID, "mutate_art_done")
	arts := heldArtifacts(sc, m1.ID)
	if len(arts) != 1 || arts[0] == ring {
		t.Fatalf("m1 artifacts = %v, want one new artifact in place of %s", arts, ring)
	}
	if _, ok := sc.World.Get(ring); ok {
		t.Fatalf("mutated artifact %s still exists", ring)
	}
	if n := len(events(sc, m2.ID, "mutate_immutable")); n != 2 {
		t.Fatalf("mutate_immutable events = %d, want 2", n)
	}
	if sc.World.HasItem(m2.ID, orb) != 1 || sc.World.HasItem(m2.ID, blade) != 1 {
		t.Fatalf("an immutable artifact was changed")
	}
}

// Mutate Artifact [3131] on an artifact a monster is tied to: transfer
// moves the tie to the new artifact, as olympia/artifacts.c:fix_quests does
// when it replaces one; release frees the monster; keep leaves it tied to
// the vanished artifact, as in the C (INTENT: owner's ruling on #53).
func TestMutateArtifactTie(t *testing.T) {
	for _, rule := range []world.ArtifactTieRule{world.ArtifactTieKeep, world.ArtifactTieRelease, world.ArtifactTieTransfer} {
		t.Run(string(rule), func(t *testing.T) {
			sc := newScenario(t)
			sc.World.System.LostArtifactTies = rule
			prov := sc.AddProvince(10000, model.SubPlain, "Plain")
			pl := sc.AddPlayer(500, "Changers", 10)
			m := artMage(sc, 5000, pl.ID, prov.ID, 20, 20, 3131)
			ring := giveArtifact(t, sc, m.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
			beast := sc.AddNoble(5001, sc.AddPlayer(501, "Beasts", 0).ID, prov.ID, "Beast")
			beast.Misc = &model.Misc{OnlyVulnerable: ring}

			submitAll(sc, pl.ID, unitOrders(m.ID, "use 3131 "+ring.String()))
			sc.RunTurn()

			one(t, sc, m.ID, "mutate_art_done")
			arts := heldArtifacts(sc, m.ID)
			if len(arts) != 1 || arts[0] == ring {
				t.Fatalf("mage artifacts = %v, want one new artifact", arts)
			}
			want := map[world.ArtifactTieRule]id.EntityID{
				world.ArtifactTieKeep:     ring,
				world.ArtifactTieRelease:  id.Zero,
				world.ArtifactTieTransfer: arts[0],
			}[rule]
			if got := sc.World.OnlyDefeatable(beast.ID); got != want {
				t.Fatalf("tie after mutate = %s, want %s", got, want)
			}
		})
	}
}

// Obscure Artifact [3133] stops IDENTIFY and Deep Identify [3104] until
// Remove Obscurity [3137] lifts it; Deep Identify reads an auraculum that
// IDENTIFY cannot (doc/r.texi "Deep Identify", "Obscure Artifact").
func TestObscureAndDeepIdentify(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Seers", 10)
	m := artMage(sc, 5000, pl.ID, prov.ID, 40, 40, 3104, 3133, 3137)
	other := sc.AddNoble(5001, pl.ID, prov.ID, "Other")
	aurac := giveArtifact(t, sc, m.ID, model.Artifact{Type: model.ArtAuraculum, Param1: int(other.ID), Param2: 8})
	// An id not divisible by 5, which IDENTIFY could otherwise read.
	charm := giveArtifact(t, sc, m.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
	if charm%5 == 0 {
		charm = giveArtifact(t, sc, m.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
	}

	submitAll(sc, pl.ID, unitOrders(m.ID,
		"identify "+aurac.String(),
		"use 3104 "+aurac.String(),
		"use 3133 "+charm.String(),
		"use 3104 "+charm.String()))
	sc.RunTurn()

	ids := events(sc, m.ID, "identify_done")
	if len(ids) != 1 || ids[0].Data["item"] != aurac.Code() {
		t.Fatalf("identify_done = %v, want only the deep-identified auraculum", ids)
	}
	if n := len(events(sc, m.ID, "identify_failed")); n != 2 {
		t.Fatalf("identify_failed = %d, want 2 (IDENTIFY on auraculum, deep identify on obscured)", n)
	}
	if sc.World.GetEffect(charm, model.EffectObscureArtifact, 0) == 0 {
		t.Fatalf("charm is not obscured")
	}

	submitAll(sc, pl.ID, unitOrders(m.ID,
		"use 3137 "+charm.String(),
		"use 3104 "+charm.String(),
		"use 3133 "+sim.ItemGold.String()))
	sc.RunTurn()
	one(t, sc, m.ID, "unobscure_art_done")
	one(t, sc, m.ID, "identify_done")
	one(t, sc, m.ID, "obscure_not_held")
	if sc.World.GetEffect(charm, model.EffectObscureArtifact, 0) != 0 {
		t.Fatalf("charm is still obscured")
	}
}

// Detect Artifact [3101] reports the distance to the nearest artifact whose
// holder has not concealed it and does not work in Faery; Reveal Artifacts
// [3102] lists a target's artifacts unless Conceal Artifacts [3132] hides
// them (doc/r.texi; olympia/art.c).
func TestDetectRevealConcealArtifacts(t *testing.T) {
	sc := newScenario(t)
	home := sc.AddProvince(10000, model.SubPlain, "Home")
	near := sc.AddProvince(10002, model.SubPlain, "Near")
	far := sc.AddProvince(10005, model.SubPlain, "Far")
	faery := &model.Entity{ID: 1001, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Faery", Loc: &model.Location{}}
	_ = sc.World.Add(faery)
	sc.World.System.FaeryRegion = faery.ID
	fprov := &model.Entity{ID: 10100, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Glade", Loc: &model.Location{}}
	_ = sc.World.Add(fprov)
	_ = sc.World.SetWhere(fprov.ID, faery.ID)

	pl := sc.AddPlayer(500, "Seekers", 10)
	seeker := artMage(sc, 5000, pl.ID, home.ID, 20, 20, 3101, 3102, 3132)
	elf := artMage(sc, 5001, pl.ID, fprov.ID, 20, 20, 3101)
	hider := sc.AddNoble(5002, pl.ID, near.ID, "Hider")
	farOne := sc.AddNoble(5003, pl.ID, far.ID, "Far")
	local := sc.AddNoble(5004, pl.ID, home.ID, "Local")
	giveArtifact(t, sc, hider.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
	giveArtifact(t, sc, farOne.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
	localArt := giveArtifact(t, sc, local.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
	giveArtifact(t, sc, elf.ID, model.Artifact{Type: model.ArtCtlMen, Param1: 10})
	if err := sc.World.AddEffect(hider.ID, model.Effect{Type: model.EffectConcealArtifacts, Days: 60, Data: 1}); err != nil {
		t.Fatal(err)
	}

	// The local noble's artifact is 0 away; reveal it before concealing.
	submitAll(sc, pl.ID,
		unitOrders(seeker.ID,
			"use 3102 "+local.ID.String(),
			"use 3132 "+local.ID.String(),
			"use 3101",
			"use 3102 "+local.ID.String()),
		unitOrders(elf.ID, "use 3101"))
	sc.RunTurn()

	found := events(sc, seeker.ID, "reveal_arts_found")
	if len(found) != 1 || found[0].Data["item"] != localArt.Code() {
		t.Fatalf("reveal_arts_found = %v, want %s", found, localArt)
	}
	one(t, sc, seeker.ID, "conceal_arts_done")
	one(t, sc, seeker.ID, "reveal_arts_none")
	// With the local and near holders concealed, Far (5 away) is nearest;
	// the elf's artifact in Faery is not counted.
	if d := eventData(t, sc, seeker.ID, "detect_arts_done", "distance"); d != 5 {
		t.Fatalf("detect distance = %d, want 5", d)
	}
	one(t, sc, elf.ID, "detect_arts_region")
	if sc.World.GetEffect(local.ID, model.EffectConcealArtifacts, 0) == 0 {
		t.Fatalf("local's artifacts are not concealed")
	}
}

// Forge palantir [3139] needs 8 aura, a mithril, and a gate crystal, and
// makes an Orb of Scrying with 3-9 uses that USE can look through
// (doc/r.texi "Forge palantir"; olympia/art.c:d_forge_palantir).
func TestForgePalantir(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	other := sc.AddProvince(10003, model.SubPlain, "Yonder")
	pl := sc.AddPlayer(500, "Seers", 10)
	m := artMage(sc, 5000, pl.ID, prov.ID, 20, 20, 3139)
	weak := artMage(sc, 5001, pl.ID, prov.ID, 7, 20, 3139)
	noCrystal := artMage(sc, 5002, pl.ID, prov.ID, 20, 20, 3139)
	sc.Give(m.ID, sim.ItemMithril, 1).Give(m.ID, sim.ItemGateCrystal, 1)
	sc.Give(weak.ID, sim.ItemMithril, 1).Give(weak.ID, sim.ItemGateCrystal, 1)
	sc.Give(noCrystal.ID, sim.ItemMithril, 1)

	submitAll(sc, pl.ID,
		unitOrders(m.ID, "use 3139"),
		unitOrders(weak.ID, "use 3139"),
		unitOrders(noCrystal.ID, "use 3139"))
	sc.RunTurn()

	arts := heldArtifacts(sc, m.ID)
	if len(arts) != 1 {
		t.Fatalf("palantir mage artifacts = %v, want 1", arts)
	}
	pal, _ := sc.World.Get(arts[0])
	if a := pal.Item.Artifact; pal.Name != "Palantir" || a.Type != model.ArtOrb || a.Uses < 3 || a.Uses > 9 {
		t.Fatalf("palantir = %q %+v, want Palantir orb with 3-9 uses", pal.Name, *a)
	}
	if sc.World.HasItem(m.ID, sim.ItemMithril) != 0 || sc.World.HasItem(m.ID, sim.ItemGateCrystal) != 0 {
		t.Fatalf("palantir materials not consumed")
	}
	one(t, sc, weak.ID, "use_no_aura")
	one(t, sc, noCrystal.ID, "use_missing_item")
	if len(heldArtifacts(sc, weak.ID))+len(heldArtifacts(sc, noCrystal.ID)) != 0 {
		t.Fatalf("a refused forge made a palantir")
	}

	uses := pal.Item.Artifact.Uses
	submitAll(sc, pl.ID, unitOrders(m.ID, fmt.Sprintf("use %s %s", pal.ID, other.ID)))
	sc.RunTurn()
	one(t, sc, m.ID, "art_orb_vision")
	if pal.Item.Artifact.Uses != uses-1 {
		t.Fatalf("palantir uses = %d, want %d", pal.Item.Artifact.Uses, uses-1)
	}
}
