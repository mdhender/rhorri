// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/report"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

type exploreWorld struct {
	sc                     *Scenario
	alpha, beta            *model.Entity
	plain, forest, city    *model.Entity
	cave, graveyard        *model.Entity
	road                   id.EntityID
	scout, watcher, finder *model.Entity
	digger                 *model.Entity
	ring, body, forSale    id.EntityID
}

// buildExploreScenario puts a hidden cave and a hidden road in Plain, a ring
// lying in Drassa, a body in a graveyard and a ring for sale in the market.
// Alpha explores; Beta stands in the same places.
func buildExploreScenario(t *testing.T, seed uint64) *exploreWorld {
	t.Helper()
	sc := NewScenario(t, seed, 1)
	w := sc.World
	ew := &exploreWorld{sc: sc}
	ew.plain = sc.AddProvince(10000, model.SubPlain, "Plain")
	ew.forest = sc.AddProvince(10001, model.SubForest, "Forest")
	ew.city = sc.AddSubloc(20000, model.SubCity, "Drassa", ew.plain.ID)
	ew.cave = sc.AddSubloc(20001, model.SubCave, "Hollow", ew.plain.ID)
	ew.cave.Loc = &model.Location{Hidden: true}
	ew.graveyard = sc.AddSubloc(20002, model.SubGraveyard, "Barrows", ew.plain.ID)
	r, err := w.CreateRoad(ew.plain.ID, ew.forest.ID, "Old Way", true)
	if err != nil {
		t.Fatal(err)
	}
	ew.road = r.ID
	if _, err := w.CreateRoad(ew.forest.ID, ew.plain.ID, "Old Way", true); err != nil {
		t.Fatal(err)
	}
	ew.alpha = sc.AddPlayer(500, "Alpha", 3)
	ew.beta = sc.AddPlayer(501, "Beta", 3)
	ew.scout = sc.AddNoble(5000, ew.alpha.ID, ew.plain.ID, "Scout")
	ew.finder = sc.AddNoble(5001, ew.alpha.ID, ew.city.ID, "Finder")
	ew.digger = sc.AddNoble(5002, ew.alpha.ID, ew.graveyard.ID, "Digger")
	ew.watcher = sc.AddNoble(5100, ew.beta.ID, ew.plain.ID, "Watcher")

	unique := func(where id.EntityID, sub model.Subkind, name string) id.EntityID {
		it, err := w.CreateUniqueItem(where, sub, name)
		if err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	ew.ring = unique(ew.city.ID, model.SubMagicArtifact, "Ring")
	ew.forSale = unique(ew.city.ID, model.SubMagicArtifact, "Crown")
	ew.city.Trades = []model.Trade{{Kind: model.TradeSell, Item: ew.forSale, Qty: 1, Cost: 500}}
	ew.body = unique(ew.graveyard.ID, model.SubDeadBody, "Body")
	return ew
}

func exploreCodes(w *world.World, who id.EntityID) []string {
	var codes []string
	for _, ev := range w.Events {
		if ev.Actor == who {
			codes = append(codes, fmt.Sprintf("%d:%s", ev.Day, ev.Code))
		}
	}
	return codes
}

// TestExplore runs EXPLORE through submitted orders (olympia/c1.c:v_explore,
// d_explore, find_lost_items; dir.c:find_hidden_exit; doc/r.texi "explore").
// Alpha's scout finds the hidden cave, then the hidden road with an order
// that spans the turn boundary, then nothing more. Only Alpha learns of
// them: Beta's noble in the same province cannot see or use either, before
// or after a reload in the middle of that order (Refs #66).
func TestExplore(t *testing.T) {
	run := func(t *testing.T, reload bool) *exploreWorld {
		ew := buildExploreScenario(t, 2)
		sc := ew.sc
		sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
explore
explore
explore
explore
explore
explore
explore
unit %s
explore
explore
unit %s
explore
end
`, ew.alpha.ID, ew.scout.ID, ew.finder.ID, ew.digger.ID))
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwait time 20\nmove %s\nend\n", ew.beta.ID, ew.watcher.ID, ew.road))
		sc.RunTurn()
		w := sc.World
		if !w.IsKnown(ew.alpha.ID, ew.cave.ID) || w.IsKnown(ew.alpha.ID, ew.road) {
			t.Fatalf("after turn 1 Alpha knows cave %v road %v, want true false", w.IsKnown(ew.alpha.ID, ew.cave.ID), w.IsKnown(ew.alpha.ID, ew.road))
		}
		if reload {
			dir := filepath.Join(t.TempDir(), "mid")
			if err := store.Save(dir, w); err != nil {
				t.Fatal(err)
			}
			lw, err := store.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if diags := world.Check(lw); len(diags) > 0 {
				t.Fatalf("world.Check after reload: %v", diags)
			}
			sc = simtest.FromWorld(t, lw)
			ew.sc = sc
		}
		sc.RunTurn()
		w = sc.World
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nmove %s\nend\n", ew.alpha.ID, ew.scout.ID, ew.road))
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nmove %s\nend\n", ew.beta.ID, ew.watcher.ID, ew.road))
		return ew
	}

	ew := run(t, false)
	w := ew.sc.World
	want := "7:explore_hint 14:explore_hint 21:explore_inner 28:explore_nothing 5:explore_route 12:explore_nothing 19:explore_nothing"
	if got := strings.Join(exploreCodes(w, ew.scout.ID), " "); got != want {
		t.Fatalf("scout events = %s, want %s", got, want)
	}
	for _, ev := range w.Events {
		if strings.HasPrefix(ev.Code, "explore") && (len(ev.Audience) != 1 || ev.Audience[0] != ew.alpha.ID) {
			t.Fatalf("%s seen by %v, want Alpha only", ev.Code, ev.Audience)
		}
	}
	if !w.IsKnown(ew.alpha.ID, ew.cave.ID) || !w.IsKnown(ew.alpha.ID, ew.road) {
		t.Fatal("Alpha does not know the cave and road")
	}
	if w.IsKnown(ew.beta.ID, ew.cave.ID) || w.IsKnown(ew.beta.ID, ew.road) {
		t.Fatal("Beta learned of Alpha's discoveries")
	}
	alphaRep, err := report.RenderPlayerReport(w, ew.alpha.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	betaRep, err := report.RenderPlayerReport(w, ew.beta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"Hollow [" + ew.cave.ID.Code() + "]", "road  -> Forest"} {
		if !strings.Contains(alphaRep, s) {
			t.Fatalf("Alpha report lacks %q:\n%s", s, alphaRep)
		}
		if strings.Contains(betaRep, s) {
			t.Fatalf("Beta report shows %q:\n%s", s, betaRep)
		}
	}

	// The ring lying in the city is found on the first search; the crown for
	// sale and the body in the graveyard stay where they are.
	if w.HasItem(ew.finder.ID, ew.ring) != 1 || w.HasItem(ew.city.ID, ew.ring) != 0 {
		t.Fatal("Finder did not pick up the ring")
	}
	if ring, _ := w.Get(ew.ring); ring.Item.WhoHas != ew.finder.ID {
		t.Fatalf("ring held by %s", ring.Item.WhoHas)
	}
	if got := strings.Join(exploreCodes(w, ew.finder.ID), " "); got != "7:explore_item 14:explore_nothing" {
		t.Fatalf("finder events = %s", got)
	}
	if w.HasItem(ew.city.ID, ew.forSale) != 1 || w.HasItem(ew.graveyard.ID, ew.body) != 1 || w.HasItem(ew.digger.ID, ew.body) != 0 {
		t.Fatal("EXPLORE took an item for sale or a body from a graveyard")
	}

	// Watcher could not take the road on day 21 of turn 1; in turn 3 Scout
	// can and Watcher still cannot.
	ew.sc.RunTurn()
	if w.Province(ew.scout.ID) != ew.forest.ID || w.Province(ew.watcher.ID) != ew.plain.ID {
		t.Fatalf("scout in %s, watcher in %s", w.Province(ew.scout.ID), w.Province(ew.watcher.ID))
	}
	blocked := 0
	for _, ev := range w.Events {
		if ev.Actor == ew.watcher.ID && ev.Code == "move_blocked" {
			blocked++
		}
	}
	if blocked < 1 {
		t.Fatalf("watcher events %v, want move_blocked", exploreCodes(w, ew.watcher.ID))
	}

	reloaded := run(t, true)
	reloaded.sc.RunTurn()
	dirA, dirB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	if err := store.Save(dirA, w); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(dirB, reloaded.sc.World); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dirA)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		a, _ := os.ReadFile(filepath.Join(dirA, e.Name()))
		b, err := os.ReadFile(filepath.Join(dirB, e.Name()))
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s differs after a reload mid-EXPLORE", e.Name())
		}
	}
}

// TestImprovedExplore checks Improved Explore [3488] against doc/r.texi:
// each week of practice adds 1% to the chance of success, to at most +50%.
// INTENT: olympia/c1.c:d_explore never applies it (HERO is defined only in
// combat.c) and, compiled in, would add it to the chance of failure (Refs #66).
func TestImprovedExplore(t *testing.T) {
	explore := func(seed uint64, exp int) string {
		ew := buildExploreScenario(t, seed)
		if exp > 0 {
			ew.sc.Teach(ew.scout.ID, 3488)
			ew.sc.World.GetSkillEntry(ew.scout.ID, 3488).Experience = exp
		}
		ew.sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexplore\nend\n", ew.alpha.ID, ew.scout.ID))
		ew.sc.RunTurn()
		return strings.Join(exploreCodes(ew.sc.World, ew.scout.ID), " ")
	}
	// Seed 2 rolls in the hint band untrained; +50 turns it into a find.
	if got := explore(2, 0); got != "7:explore_hint" {
		t.Fatalf("untrained seed 2: %s", got)
	}
	if got := explore(2, 50); got != "7:explore_route" {
		t.Fatalf("trained seed 2: %s", got)
	}
	// Seed 1 rolls low enough that +50 only lifts it to a hint, and 80
	// weeks of practice give no more than 50.
	for _, exp := range []int{50, 80} {
		if got := explore(1, exp); got != "7:explore_hint" {
			t.Fatalf("seed 1 with %d experience: %s", exp, got)
		}
	}
	// With +50 no roll fails outright; untrained, many do.
	untrainedMisses := 0
	for seed := uint64(1); seed <= 20; seed++ {
		if explore(seed, 50) == "7:explore_nothing" {
			t.Fatalf("seed %d: trained explorer found nothing", seed)
		}
		if explore(seed, 0) == "7:explore_nothing" {
			untrainedMisses++
		}
	}
	if untrainedMisses == 0 {
		t.Fatal("untrained explorer never failed; the test does not tell the cases apart")
	}
}
