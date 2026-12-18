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
	"rhorri/internal/world"
)

func TestAutoAttackViaHostileAttitude(t *testing.T) {
	sc := simtest.New(t, 111, 222, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Borderland")
	p1 := sc.AddPlayer(500, "Aggressor", 10)
	p2 := sc.AddPlayer(501, "Target", 10)

	att := sc.AddNoble(5000, p1.ID, prov.ID, "Raider")
	def := sc.AddNoble(5001, p2.ID, prov.ID, "Merchant")
	sc.Give(att.ID, sim.ItemGold, 500)
	sc.Give(att.ID, combat.ItemKnight, 10)
	sc.Give(def.ID, sim.ItemGold, 200)
	sc.Give(def.ID, combat.ItemSoldier, 3)

	// No explicit attack order — only a hostile attitude!
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nhostile %s\nend\n", p1.ID, att.ID, def.ID))
	sc.RunTurn()

	sawAuto := false
	for _, ev := range sc.World.Events {
		if ev.Code == "auto_attack" && ev.Actor == att.ID && ev.Target == def.ID {
			sawAuto = true
			break
		}
	}
	if !sawAuto {
		t.Fatalf("expected auto_attack event triggered by hostile attitude")
	}
}

func TestPrisonerCaptureLootingAndExecute(t *testing.T) {
	// Overwhelming force captures defeated noble and loots gold/items.
	// Try a few deterministic seeds or run a naval capture (100% capture chance on ocean).
	sc := simtest.New(t, 333, 444, combat.Register)
	ocean := sc.AddProvince(10000, model.SubOcean, "High Seas")
	shipA := sc.AddShip(20000, model.SubShip, "Corsair", ocean.ID, 10)
	shipB := sc.AddShip(20001, model.SubShip, "Trader", ocean.ID, 5)

	p1 := sc.AddPlayer(500, "Pirate", 10)
	p2 := sc.AddPlayer(501, "Victim", 10)

	att := sc.AddNoble(5000, p1.ID, shipA.ID, "Captain")
	def := sc.AddNoble(5001, p2.ID, shipB.ID, "Merchant")
	sc.Give(att.ID, sim.ItemGold, 500)
	sc.Give(att.ID, combat.ItemPirate, 10)
	sc.Give(def.ID, sim.ItemGold, 300)
	sc.Give(def.ID, sim.ItemWood, 5)
	sc.Give(def.ID, combat.ItemPeasant, 2)
	def.Char.BreakPoint = 80 // routs cleanly while alive

	outcome := combat.RegularCombat(sc.Engine, shipA.ID, shipB.ID, true, att.ID)
	if outcome != combat.OutcomeAttackerWon {
		t.Fatalf("outcome = %v, want OutcomeAttackerWon", outcome)
	}
	if !sc.World.HasPrisoner(att.ID, def.ID) {
		t.Fatalf("expected %s to hold %s prisoner after ocean ship victory", att.ID, def.ID)
	}
	if sc.World.HasItem(att.ID, sim.ItemGold) < 800 {
		t.Fatalf("expected attacker to loot defender gold, got %d", sc.World.HasItem(att.ID, sim.ItemGold))
	}
	if sc.World.HasItem(att.ID, sim.ItemWood) != 5 {
		t.Fatalf("expected attacker to loot defender wood, got %d", sc.World.HasItem(att.ID, sim.ItemWood))
	}

	// Execute the prisoner via order.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexecute %s\nend\n", p1.ID, att.ID, def.ID))
	sc.RunTurn()
	if sc.World.HasPrisoner(att.ID, def.ID) {
		t.Fatalf("expected prisoner to no longer be held after execute")
	}
	if def.Char.Health != 0 {
		t.Fatalf("expected executed prisoner health=0, got %d", def.Char.Health)
	}
}

func TestPillageLootAndGuardDefense(t *testing.T) {
	sc := simtest.New(t, 555, 666, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Richland")
	sc.Give(prov.ID, combat.ItemPeasant, 500)
	sc.Give(prov.ID, sim.ItemGold, 500)

	p1 := sc.AddPlayer(500, "Pillager", 10)
	p2 := sc.AddPlayer(501, "GuardPlayer", 10)

	raider := sc.AddNoble(5000, p1.ID, prov.ID, "Raider")
	guard := sc.AddNoble(5001, p2.ID, prov.ID, "Warden")

	sc.Give(raider.ID, sim.ItemGold, 500)
	sc.Give(raider.ID, combat.ItemKnight, 20)
	sc.Give(guard.ID, sim.ItemGold, 500)
	sc.Give(guard.ID, combat.ItemSoldier, 2)
	guard.Char.Guard = true

	// First try `pillage` without flag -> blocked by guard.
	// Then `pillage 1` -> defeats guard and pillages province for 7 days.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\npillage\npillage 1\nend\n", p1.ID, raider.ID))
	sc.RunTurn()

	sawGuarded := false
	sawPillageDone := false
	for _, ev := range sc.World.Events {
		if ev.Code == "pillage_guarded" {
			sawGuarded = true
		}
		if ev.Code == "pillage_complete" {
			sawPillageDone = true
		}
	}
	if !sawGuarded {
		t.Fatalf("expected pillage_guarded event when province is guarded")
	}
	if !sawPillageDone {
		t.Fatalf("expected pillage_complete event after defeating guard with pillage 1")
	}
	if prov.Subloc == nil || prov.Subloc.Loot <= 0 {
		t.Fatalf("expected province Subloc.Loot > 0 after pillage")
	}
	if sc.World.HasItem(prov.ID, combat.ItemPeasant) >= 500 {
		t.Fatalf("expected province peasants to decrease after pillage")
	}
	if sc.World.HasItem(prov.ID, sim.ItemGold) >= 500 {
		t.Fatalf("expected province gold to decrease after pillage")
	}
}

func TestContestedRaze(t *testing.T) {
	// Regression test for INTENT fix in demoteUnits (olympia/combat.c:3222):
	// defeating an occupied tower's defenders from outside via `raze` drives
	// them out (or captures them) and allows razing the tower to the ground.
	sc := simtest.New(t, 777, 999, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Siegefield")
	tower := sc.AddSubloc(20000, model.SubTower, "Watchtower", prov.ID)
	tower.Subloc.Defense = 10
	tower.Subloc.HP = 100

	p1 := sc.AddPlayer(500, "Razer", 10)
	p2 := sc.AddPlayer(501, "Owner", 10)

	att := sc.AddNoble(5000, p1.ID, prov.ID, "Demolisher")
	def := sc.AddNoble(5001, p2.ID, tower.ID, "Watchman")

	sc.Give(att.ID, sim.ItemGold, 1000)
	sc.Give(att.ID, combat.ItemKnight, 10)
	sc.Give(att.ID, combat.ItemWorker, 20)
	sc.Give(def.ID, sim.ItemGold, 100)
	sc.Give(def.ID, combat.ItemPeasant, 2)
	def.Char.BreakPoint = 80

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nraze %s\nend\n", p1.ID, att.ID, tower.ID))
	sc.RunTurn()

	if _, exists := sc.World.Get(tower.ID); exists {
		t.Fatalf("expected tower %s to be destroyed after winning contested raze", tower.ID)
	}
}

// tiedLair sets up a noble and a lair monster tied to an artifact that a
// second monster holds (olympia/quest.c:seed_subloc_with_monster, #51).
// When armed, the noble holds the artifact instead.
func tiedLair(t *testing.T, seed uint64, armed bool) (*simtest.Scenario, *model.Entity, *model.Entity, id.EntityID) {
	t.Helper()
	sc := simtest.New(t, seed, seed+1, combat.Register)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubForest, "Wood")
	cave := sc.AddSubloc(20000, model.SubCave, "Cave", prov.ID)
	pl := sc.AddPlayer(500, "Hero", 10)
	noble := sc.AddNoble(5000, pl.ID, cave.ID, "Hero")
	sc.Give(noble.ID, sim.ItemGold, 500)
	sc.Give(noble.ID, combat.ItemKnight, 20)
	monster, err := w.CreateMonsterStack(287, 2, cave.ID) // two orcs
	if err != nil {
		t.Fatal(err)
	}
	monster.Char.NPCProg = world.ProgSublocMonster
	holder := id.EntityID(0)
	if armed {
		holder = noble.ID
	} else {
		other, err := w.CreateMonsterStack(287, 2, prov.ID)
		if err != nil {
			t.Fatal(err)
		}
		holder = other.ID
	}
	art, err := w.CreateSpecificArtifact(holder, model.ArtCombat, nil)
	if err != nil {
		t.Fatal(err)
	}
	monster.Misc = &model.Misc{OnlyVulnerable: art.ID}
	return sc, noble, monster, art.ID
}

func sawEvent(w *world.World, code string, actor, target id.EntityID) bool {
	for _, ev := range w.Events {
		if ev.Code == code && ev.Actor == actor && (target == id.Zero || ev.Target == target) {
			return true
		}
	}
	return false
}

// A lair monster tied to an artifact turns away an attacker who does not
// hold it, as a tie with no battle, and wins no prisoners
// (olympia/combat.c:fail_defeat_check, cannot_take_prisoners).
func TestAttackArtifactTiedMonster(t *testing.T) {
	sc, noble, monster, _ := tiedLair(t, 901, false)
	w := sc.World
	orcs := w.HasItem(monster.ID, 287)
	if got := combat.RegularCombat(sc.Engine, noble.ID, monster.ID, true, noble.ID); got != combat.OutcomeTie {
		t.Fatalf("unarmed attack outcome = %v, want tie", got)
	}
	if !sawEvent(w, "combat_need_artifact", noble.ID, id.Zero) || sawEvent(w, "combat_start", noble.ID, id.Zero) {
		t.Fatalf("unarmed attack: want combat_need_artifact and no battle")
	}
	if w.HasItem(monster.ID, 287) != orcs || w.HasItem(noble.ID, combat.ItemKnight) != 20 {
		t.Fatalf("unarmed attack changed the stacks")
	}

	sc, noble, monster, _ = tiedLair(t, 901, true)
	w = sc.World
	if got := combat.RegularCombat(sc.Engine, noble.ID, monster.ID, true, noble.ID); got != combat.OutcomeAttackerWon {
		t.Fatalf("armed attack outcome = %v, want attacker won", got)
	}
	if sawEvent(w, "combat_need_artifact", noble.ID, id.Zero) {
		t.Fatalf("armed attack was turned away")
	}
}

// A hostile noble does not auto-attack a monster tied to an artifact he
// lacks, and does once he holds it (olympia/combat.c:check_auto_attack_sup).
func TestAutoAttackSkipsArtifactTiedMonster(t *testing.T) {
	for _, armed := range []bool{false, true} {
		sc, noble, monster, _ := tiedLair(t, 903, armed)
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nhostile %s\nend\n", sc.World.Player(noble.ID), noble.ID, monster.ID))
		sc.RunTurn()
		if got := sawEvent(sc.World, "auto_attack", noble.ID, monster.ID); got != armed {
			t.Fatalf("armed=%v: auto_attack = %v", armed, got)
		}
	}
}

// A monster tied to an artifact kills the nobles it beats instead of taking
// them prisoner; an untied one takes some prisoner
// (olympia/combat.c:cannot_take_prisoners).
func TestArtifactTiedMonsterTakesNoPrisoners(t *testing.T) {
	taken := map[bool]int{}
	for _, tied := range []bool{false, true} {
		for seed := uint64(910); seed < 930; seed++ {
			sc, noble, monster, _ := tiedLair(t, seed, false)
			w := sc.World
			if !tied {
				monster.Misc = nil
			}
			sc.Give(monster.ID, 287, 200)
			_ = w.SubItem(noble.ID, combat.ItemKnight, 20)
			if got := combat.RegularCombat(sc.Engine, monster.ID, noble.ID, true, monster.ID); got != combat.OutcomeAttackerWon {
				t.Fatalf("seed %d tied=%v: outcome %v", seed, tied, got)
			}
			if w.HasPrisoner(monster.ID, noble.ID) {
				taken[tied]++
			}
		}
	}
	if taken[true] != 0 || taken[false] == 0 {
		t.Fatalf("prisoners taken: tied %d, untied %d", taken[true], taken[false])
	}
}

// A pillage that ends raises a guarding mob of 12-36 angry peasants one
// time in three, from the province's one mob cookie
// (olympia/combat.c:end_pillage, npc.c:create_peasant_mob).
func TestPillageRaisesPeasantMob(t *testing.T) {
	formed, guarding := 0, 0
	for seed := uint64(1); seed <= 12; seed++ {
		sc := simtest.New(t, seed, seed+100, combat.Register)
		w := sc.World
		prov := sc.AddProvince(10000, model.SubPlain, "Richland")
		sc.Give(prov.ID, combat.ItemPeasant, 2000)
		sc.Give(prov.ID, sim.ItemGold, 2000)
		sc.Give(prov.ID, sim.ItemMobCookie, 1)
		pl := sc.AddPlayer(500, "Pillager", 10)
		raider := sc.AddNoble(5000, pl.ID, prov.ID, "Raider")
		sc.Give(raider.ID, sim.ItemGold, 500)
		sc.Give(raider.ID, combat.ItemKnight, 20)
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\npillage\nend\n", pl.ID, raider.ID))
		sc.RunTurn()

		var mobs []*model.Entity
		for _, c := range w.ByKind(model.KindChar) {
			if c.Char.UnitItem == sim.ItemAngryPeasant {
				mobs = append(mobs, c)
			}
		}
		if len(mobs) == 0 {
			if w.HasItem(prov.ID, sim.ItemMobCookie) != 1 {
				t.Fatalf("seed %d: no mob, but the mob cookie is gone", seed)
			}
			continue
		}
		formed++
		mob := mobs[0]
		if len(mobs) != 1 || w.HasItem(prov.ID, sim.ItemMobCookie) != 0 {
			t.Fatalf("seed %d: %d mobs, %d cookies left; want 1 and 0", seed, len(mobs), w.HasItem(prov.ID, sim.ItemMobCookie))
		}
		if mob.Misc.NPCHome != prov.ID || w.Player(mob.ID) != w.System.IndepPlayer {
			t.Fatalf("seed %d: mob home=%s player=%s", seed, mob.Misc.NPCHome, w.Player(mob.ID))
		}
		// A mob that attacks the pillager and loses stops guarding and
		// loses its men.
		if !mob.Char.Guard {
			continue
		}
		guarding++
		if n := w.HasItem(mob.ID, sim.ItemAngryPeasant); n < 12 || n > 36 {
			t.Fatalf("seed %d: mob has %d angry peasants, want 12-36", seed, n)
		}
	}
	if formed == 0 || formed == 12 || guarding == 0 {
		t.Fatalf("mobs formed after %d of 12 pillages (%d guarding), want about a third", formed, guarding)
	}
}
