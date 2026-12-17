// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"strings"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
)

func newScenario(t *testing.T) *simtest.Scenario {
	t.Helper()
	return simtest.New(t, 11, 22, skills.Register)
}

// submit queues order lines for unit, owned by player. A player's orders
// replace earlier ones, so use unitOrders and submitAll for several units.
func submit(sc *simtest.Scenario, player, unit id.EntityID, lines ...string) {
	submitAll(sc, player, unitOrders(unit, lines...))
}

func unitOrders(unit id.EntityID, lines ...string) string {
	return fmt.Sprintf("unit %s\n%s\n", unit, strings.Join(lines, "\n"))
}

func submitAll(sc *simtest.Scenario, player id.EntityID, units ...string) {
	sc.SubmitOrders(fmt.Sprintf("begin %s\n%send\n", player, strings.Join(units, "")))
}

// events returns the events with code for actor in the current turn.
func events(sc *simtest.Scenario, actor id.EntityID, code string) []model.Event {
	var out []model.Event
	for _, ev := range sc.World.Events {
		if ev.Turn == sc.World.System.Clock.Turn && ev.Actor == actor && ev.Code == code {
			out = append(out, ev)
		}
	}
	return out
}

func experience(sc *simtest.Scenario, who, sk id.EntityID) int {
	if entry := sc.World.GetSkillEntry(who, sk); entry != nil {
		return entry.Experience
	}
	return -1
}

// USE runs the skill-backed Phase 4 commands: USE 1005 adds sails like
// ADD-SAILS, and USE 1931 trains riding horses through MAKE with the item id
// supplied by the bridge.
func TestUseBridgesPhase4Commands(t *testing.T) {
	sc := newScenario(t)
	coast := sc.AddProvince(10000, model.SubPlain, "Coast")
	pl := sc.AddPlayer(500, "Wrights", 10)
	ship := sc.AddShip(20000, model.SubShip, "Gull", coast.ID, 0)
	ship.Subloc.Ship.Sails = 0
	cap := sc.AddNoble(5000, pl.ID, ship.ID, "Captain")
	sc.Teach(cap.ID, skills.SkillShipcraft).Teach(cap.ID, sim.SkillAddSails)
	sc.Give(cap.ID, sim.ItemWorker, 10).Give(cap.ID, sim.ItemWood, 10).Give(cap.ID, sim.ItemGold, 1000)

	groom := sc.AddNoble(5001, pl.ID, coast.ID, "Groom")
	sc.Teach(groom.ID, skills.SkillRanger).Teach(groom.ID, 1931)
	sc.Give(groom.ID, sim.ItemWildHorse, 2).Give(groom.ID, sim.ItemGold, 100)

	submitAll(sc, pl.ID, unitOrders(cap.ID, "use 1005", "use 1005"), unitOrders(groom.ID, "use 1931"))
	sc.RunTurn()

	if got := ship.Subloc.Ship.Sails; got != 2 {
		t.Fatalf("sails = %d, want 2 after two USE 1005", got)
	}
	if got := sc.World.HasItem(cap.ID, sim.ItemWood); got != 6 {
		t.Fatalf("wood = %d, want 6 (ADD-SAILS takes 2 wood each, USE must not also take the catalog's 1)", got)
	}
	if got := sc.World.HasItem(groom.ID, sim.ItemRidingHorse); got != 2 {
		t.Fatalf("riding horses = %d, want 2", got)
	}
	// Two successful uses in one turn earn one point of experience.
	if got := experience(sc, cap.ID, sim.SkillAddSails); got != 1 {
		t.Fatalf("add sails experience = %d, want 1", got)
	}
	if got := experience(sc, groom.ID, 1931); got != 1 {
		t.Fatalf("train riding experience = %d, want 1", got)
	}
}

// A production skill with no use function of its own (Construct catapult
// [1194]) consumes its consumable requirements, keeps the rest, produces one
// item, and earns experience at most once a turn. Experience then shortens
// long uses (olympia/use.c:experience_use_speedup).
func TestUseProductionSkillExperience(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Siegeworks", 10)
	smith := sc.AddNoble(5000, pl.ID, prov.ID, "Smith")
	sc.Teach(smith.ID, skills.SkillCombat).Teach(smith.ID, 1194)
	sc.Give(smith.ID, sim.ItemWood, 90).Give(smith.ID, 80, 9).Give(smith.ID, sim.ItemWorker, 30)
	sc.Give(smith.ID, sim.ItemGold, 1000)

	submit(sc, pl.ID, smith.ID, "use 1194", "use 1194")
	sc.RunTurn()
	if got := sc.World.HasItem(smith.ID, 61); got != 2 {
		t.Fatalf("catapults = %d, want 2", got)
	}
	if got := sc.World.HasItem(smith.ID, sim.ItemWood); got != 30 {
		t.Fatalf("wood = %d, want 30", got)
	}
	if got := sc.World.HasItem(smith.ID, sim.ItemWorker); got != 30 {
		t.Fatalf("workers = %d, want 30 (needed, not consumed)", got)
	}
	if got := experience(sc, smith.ID, 1194); got != 1 {
		t.Fatalf("experience after turn 1 = %d, want 1", got)
	}

	// Turn 2: an adept (experience 4, two levels above apprentice) takes
	// 14 - 2 = 12 days for a 14-day use.
	sc.World.GetSkillEntry(smith.ID, 1194).Experience = 4
	submit(sc, pl.ID, smith.ID, "use 1194")
	sc.RunTurn()
	produced := events(sc, smith.ID, "use_produced")
	if len(produced) != 1 || produced[0].Day != 12 {
		t.Fatalf("produced events = %+v, want one on day 12", produced)
	}
	if got := experience(sc, smith.ID, 1194); got != 5 {
		t.Fatalf("experience after turn 2 = %d, want 5", got)
	}

	// Without the materials the use fails at once and earns nothing.
	submit(sc, pl.ID, smith.ID, "use 1194")
	sc.RunTurn()
	if len(events(sc, smith.ID, "use_missing_item")) != 1 {
		t.Fatalf("expected a missing-item report")
	}
	if got := experience(sc, smith.ID, 1194); got != 5 {
		t.Fatalf("experience after failed use = %d, want 5", got)
	}
}

// may_use_skill prefers a skill the noble knows, then an item that grants
// it, then a scroll or book, so one-shot scrolls are kept. Using a scroll
// spends it.
//
// INTENT: olympia/use.c:d_use never spends a scroll (consume_scroll gets
// c->wait, already 0); may_use_skill's comment calls scrolls one-shot.
func TestUseScrollAndArtifactPrecedence(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Readers", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Reader")
	sc.Teach(n.ID, skills.SkillCombat)
	sc.Give(n.ID, sim.ItemWood, 90).Give(n.ID, 80, 9).Give(n.ID, sim.ItemWorker, 30).Give(n.ID, sim.ItemGold, 1000)

	addItem := func(eid id.EntityID, sk model.Subkind, name string) {
		t.Helper()
		it := &model.Entity{ID: eid, Kind: model.KindItem, Subkind: sk, Name: name, Item: &model.Item{
			WhoHas: n.ID,
			Magic:  &model.ItemMagic{MayUse: []id.EntityID{1194}, OrbUseCount: 1},
		}}
		if err := sc.World.Add(it); err != nil {
			t.Fatalf("add %s: %v", name, err)
		}
		sc.Give(n.ID, eid, 1)
	}
	addItem(60001, model.SubScroll, "Scroll")
	addItem(60002, model.SubMagicArtifact, "Siege charm")

	submit(sc, pl.ID, n.ID, "use 1194")
	sc.RunTurn()
	if got := sc.World.HasItem(n.ID, 61); got != 1 {
		t.Fatalf("catapults = %d, want 1 (charm grants the skill)", got)
	}
	if got := sc.World.HasItem(n.ID, 60001); got != 1 {
		t.Fatalf("scroll spent although the charm took precedence")
	}

	// Without the charm the scroll is used, and crumbles.
	sc.World.SubItem(n.ID, 60002, 1)
	if err := sc.World.Remove(60002); err != nil {
		t.Fatal(err)
	}
	submit(sc, pl.ID, n.ID, "use 1194")
	sc.RunTurn()
	if got := sc.World.HasItem(n.ID, 61); got != 2 {
		t.Fatalf("catapults = %d, want 2 (scroll grants the skill)", got)
	}
	if _, ok := sc.World.Get(60001); ok || sc.World.HasItem(n.ID, 60001) != 0 {
		t.Fatalf("scroll should crumble after use")
	}
	if sc.World.GetSkillEntry(n.ID, 1194) != nil {
		t.Fatalf("using a skill from items must not teach it or record experience")
	}

	// With neither, the noble does not know the skill.
	submit(sc, pl.ID, n.ID, "use 1194")
	sc.RunTurn()
	if len(events(sc, n.ID, "use_unknown")) != 1 {
		t.Fatalf("expected 'does not know' after the scroll is gone")
	}
}

// An artifact of type skill lets its holder use the skill as an adept
// (olympia/use.c:has_skill).
func TestSkillArtifactGrantsAdeptLevel(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Holders", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Holder")
	art := &model.Entity{ID: 60003, Kind: model.KindItem, Subkind: model.SubMagicArtifact, Name: "Ring", Item: &model.Item{
		WhoHas: n.ID, Artifact: &model.Artifact{Type: model.ArtSkill, Param1: int(skills.SkillCombat)},
	}}
	if err := sc.World.Add(art); err != nil {
		t.Fatal(err)
	}
	sc.Give(n.ID, art.ID, 1)
	if got := skills.SkillLevel(sc.Engine, n.ID, skills.SkillCombat); got != skills.ExpTeacher {
		t.Fatalf("SkillLevel via artifact = %d, want %d", got, skills.ExpTeacher)
	}
	sc.Teach(n.ID, 1105)
	sc.World.GetSkillEntry(n.ID, 1105).Experience = 9
	if got := skills.SkillLevel(sc.Engine, n.ID, 1105); got != skills.ExpGrand {
		t.Fatalf("SkillLevel at experience 9 = %d, want %d", got, skills.ExpGrand)
	}
}

// USE refuses schools, unknown skills, skills without a use, and items the
// noble does not have.
func TestUseRefusals(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Testers", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Tester")
	sc.Teach(n.ID, skills.SkillCombat).Teach(n.ID, 1105)

	submit(sc, pl.ID, n.ID, "use 1100", "use 1194", "use 1105", "use 1")
	sc.RunTurn()
	for _, code := range []string{"use_school", "use_unknown", "use_none", "use_item_missing"} {
		if len(events(sc, n.ID, code)) != 1 {
			t.Errorf("missing %s event", code)
		}
	}
}
