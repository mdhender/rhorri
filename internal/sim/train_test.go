// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
)

// trainRecipe is one troop row of make_tbl in olympia/make.c, which agrees
// with the man-training table under "Men" in doc/r.texi. Angry peasants come
// from "Train angry peasants [1304]" in doc/r.texi and make.c.
type trainRecipe struct {
	name  string
	out   id.EntityID
	skill id.EntityID // zero for none
	man   id.EntityID
	items []id.EntityID
	ship  bool          // must be on a ship (WHERE_SHIP)
	where model.Subkind // must be in this sublocation
}

var trainRecipes = []trainRecipe{
	{"worker", sim.ItemWorker, 0, sim.ItemPeasant, nil, false, 0},
	{"skirmisher", sim.ItemSkirmisher, sim.SkillCombat, sim.ItemPeasant, nil, false, 0},
	{"soldier", sim.ItemSoldier, sim.SkillCombatDiscipline, sim.ItemSkirmisher, nil, false, 0},
	{"sailor", sim.ItemSailor, sim.SkillSailing, sim.ItemPeasant, nil, false, 0},
	{"archer", sim.ItemArcher, sim.SkillArchery, sim.ItemSoldier, []id.EntityID{sim.ItemLongbow}, false, 0},
	{"elite archer", sim.ItemEliteArcher, sim.SkillArchery, sim.ItemArcher, []id.EntityID{sim.ItemElvishArrow}, false, 0},
	{"horse archer", sim.ItemHorseArcher, sim.SkillTrainMounted, sim.ItemArcher, []id.EntityID{sim.ItemRidingHorse}, false, 0},
	{"pikeman", sim.ItemPikeman, sim.SkillCombat, sim.ItemSoldier, []id.EntityID{sim.ItemPike}, false, 0},
	{"lt. xbowman", sim.ItemCrossbowman, sim.SkillCombat, sim.ItemSoldier, []id.EntityID{sim.ItemCrossbow}, false, 0},
	{"hvy. xbowman", sim.ItemHvyXbowman, sim.SkillCombat, sim.ItemSoldier, []id.EntityID{sim.ItemHvyCrossbow}, false, 0},
	{"lt. foot", sim.ItemSwordsman, sim.SkillTrainSwordsmen, sim.ItemSoldier, []id.EntityID{sim.ItemLongsword}, false, 0},
	{"pirate", sim.ItemPirate, sim.SkillTrainSwordsmen, sim.ItemSailor, []id.EntityID{sim.ItemLongsword}, true, 0},
	{"hvy. foot", sim.ItemHvyFoot, sim.SkillTrainArmored, sim.ItemSwordsman, []id.EntityID{sim.ItemPlateArmor}, false, 0},
	{"knight", sim.ItemKnight, sim.SkillTrainMounted, sim.ItemHvyFoot, []id.EntityID{sim.ItemWarmount}, false, 0},
	{"paladin", sim.ItemEliteGuard, sim.SkillTrainPaladin, sim.ItemKnight, nil, false, model.SubGuild},
	{"cavalier", sim.ItemCavalier, sim.SkillTrainMounted, sim.ItemSoldier, []id.EntityID{sim.ItemMithril, sim.ItemWarmount}, false, 0},
	{"angry peasant", sim.ItemAngryPeasant, sim.SkillTrainAngry, sim.ItemPeasant, nil, false, 0},
	{"calmed peasant", sim.ItemPeasant, sim.SkillTrainAngry, sim.ItemAngryPeasant, nil, false, 0},
}

// trainSetup is how a test noble is equipped before it trains.
type trainSetup struct {
	skill    bool
	men      int
	items    int
	misplace bool // stand outside the ship or guild the recipe needs
}

// runTrain gives one noble a recipe's inputs, orders "train <out>" with no
// quantity, runs a turn (RunTurn runs world.Check), and returns the noble.
func runTrain(t *testing.T, r trainRecipe, s trainSetup) (*Scenario, id.EntityID) {
	t.Helper()
	sc := NewScenario(t, 91, 92)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Drillers", 10)
	loc := prov.ID
	if r.ship && !s.misplace {
		loc = sc.AddShip(20000, model.SubGalley, "Galley", prov.ID, 0).ID
	}
	if r.where != model.SubNone && !s.misplace {
		loc = sc.AddSubloc(20001, r.where, "Hall", prov.ID).ID
	}
	n := sc.AddNoble(5000, pl.ID, loc, "Drillmaster").ID
	sc.Give(n, sim.ItemGold, 5000)
	if s.skill && r.skill != id.Zero {
		sc.Teach(n, r.skill)
	}
	if s.men > 0 {
		sc.Give(n, r.man, s.men)
	}
	for _, it := range r.items {
		if s.items > 0 {
			sc.Give(n, it, s.items)
		}
	}
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ntrain %d\nend\n", pl.ID, n, r.out))
	sc.RunTurn()
	return sc, n
}

func hasEvent(sc *Scenario, who id.EntityID, code string) bool {
	for _, ev := range sc.World.Events {
		if ev.Actor == who && ev.Code == code {
			return true
		}
	}
	return false
}

// Each recipe turns one input man and one of each input item into one man,
// and stops when the scarcest input runs out.
func TestTrainRecipesLimitedByInputs(t *testing.T) {
	for _, r := range trainRecipes {
		t.Run(r.name, func(t *testing.T) {
			// Five men but only three of each item: the items run out first.
			// Without items, the five men limit it.
			want, menLeft := 5, 0
			if len(r.items) > 0 {
				want, menLeft = 3, 2
			}
			sc, n := runTrain(t, r, trainSetup{skill: true, men: 5, items: 3})
			if got := sc.World.HasItem(n, r.out); got != want {
				t.Fatalf("trained %d, want %d", got, want)
			}
			if got := sc.World.HasItem(n, r.man); got != menLeft {
				t.Fatalf("input men left %d, want %d", got, menLeft)
			}
			for _, it := range r.items {
				if got := sc.World.HasItem(n, it); got != 0 {
					t.Fatalf("item %s left %d, want 0", it, got)
				}
			}
		})
	}
}

// TRAIN refuses without the recipe's skill, input man, or input items, and
// pirates and paladins need a ship and a guild (olympia/make.c:v_generic_make).
func TestTrainRecipesRefused(t *testing.T) {
	for _, r := range trainRecipes {
		cases := []struct {
			name  string
			setup trainSetup
			code  string
		}{
			{"no man", trainSetup{skill: true, items: 3}, "make_missing_input"},
		}
		if r.skill != id.Zero {
			cases = append(cases, struct {
				name  string
				setup trainSetup
				code  string
			}{"no skill", trainSetup{men: 5, items: 3}, "make_missing_skill"})
		}
		if len(r.items) > 0 {
			cases = append(cases, struct {
				name  string
				setup trainSetup
				code  string
			}{"no item", trainSetup{skill: true, men: 5}, "make_missing_input"})
		}
		if r.ship || r.where != model.SubNone {
			cases = append(cases, struct {
				name  string
				setup trainSetup
				code  string
			}{"wrong place", trainSetup{skill: true, men: 5, items: 3, misplace: true}, "make_wrong_place"})
		}
		for _, c := range cases {
			t.Run(r.name+"/"+c.name, func(t *testing.T) {
				sc, n := runTrain(t, r, c.setup)
				if !hasEvent(sc, n, c.code) {
					t.Fatalf("no %s event", c.code)
				}
				// The calmed-peasant recipe outputs peasants, its own input
				// for the angry one; only count output it could not have had.
				if got := sc.World.HasItem(n, r.out); got != 0 && r.out != r.man {
					t.Fatalf("trained %d, want 0", got)
				}
				if got := sc.World.HasItem(n, r.man); got != c.setup.men {
					t.Fatalf("input men %d, want %d untouched", got, c.setup.men)
				}
			})
		}
	}
}

// A quantity caps training below what the inputs allow.
func TestTrainQuantity(t *testing.T) {
	sc := NewScenario(t, 93, 94)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Drillers", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Drillmaster").ID
	sc.Give(n, sim.ItemGold, 5000).Give(n, sim.ItemSoldier, 10).Give(n, sim.ItemPike, 10)
	sc.Teach(n, sim.SkillCombat)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ntrain %d 4\nend\n", pl.ID, n, sim.ItemPikeman))
	sc.RunTurn()
	if got := sc.World.HasItem(n, sim.ItemPikeman); got != 4 {
		t.Fatalf("pikemen %d, want 4", got)
	}
	if got := sc.World.HasItem(n, sim.ItemSoldier); got != 6 {
		t.Fatalf("soldiers %d, want 6", got)
	}
	if got := sc.World.HasItem(n, sim.ItemPike); got != 6 {
		t.Fatalf("pikes %d, want 6", got)
	}
}
