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
	"rhorri/internal/rng"
	"rhorri/internal/sim"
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

// rngProbe copies the world's RNG at the start of a day, before any order
// runs, so a test can replay the draws an order makes that day.
type rngProbe struct{ g *rng.RNG }

func probeDay(t *testing.T, sc *Scenario, day int) *rngProbe {
	t.Helper()
	p := &rngProbe{}
	sc.Engine.OnDailyStart(func(e *sim.Engine) {
		if e.World.System.Clock.Day != day {
			return
		}
		st, err := e.World.System.RNG.State()
		if err != nil {
			t.Fatal(err)
		}
		if p.g, err = rng.FromState(st); err != nil {
			t.Fatal(err)
		}
	})
	return p
}

// roll replays the next rnd(lo, hi) drawn that day.
func (p *rngProbe) roll(t *testing.T, lo, hi int) int {
	t.Helper()
	if p.g == nil {
		t.Fatal("probe day never started")
	}
	r, err := p.g.Range(lo, hi)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type seaWorld struct {
	sc               *Scenario
	alpha, sea, ship *model.Entity
	isle, sailor     *model.Entity
	pearl            id.EntityID
}

// buildSeaScenario puts Alpha's sailor aboard a ship in an ocean that hides
// an island, with a pearl lying in the ocean itself.
func buildSeaScenario(t *testing.T, seed uint64) *seaWorld {
	t.Helper()
	sc := NewScenario(t, seed, 1)
	sw := &seaWorld{sc: sc}
	sw.sea = sc.AddProvince(10000, model.SubOcean, "Sea")
	sw.isle = sc.AddSubloc(20000, model.SubIsland, "Isle", sw.sea.ID)
	sw.isle.Loc = &model.Location{Hidden: true}
	sw.ship = sc.AddShip(30000, model.SubGalley, "Gull", sw.sea.ID, 0)
	sw.alpha = sc.AddPlayer(500, "Alpha", 3)
	sw.sailor = sc.AddNoble(5000, sw.alpha.ID, sw.ship.ID, "Sailor")
	pearl, err := sc.World.CreateUniqueItem(sw.sea.ID, model.SubMagicArtifact, "Pearl")
	if err != nil {
		t.Fatal(err)
	}
	sw.pearl = pearl.ID
	return sw
}

func exploreMessages(w *world.World, who id.EntityID) []string {
	var out []string
	for _, ev := range w.Events {
		if ev.Actor == who && strings.HasPrefix(ev.Code, "explore") {
			out = append(out, ev.Message)
		}
	}
	return out
}

// TestExploreThenMoveIntoHiddenInnerLocation: once EXPLORE finds a hidden
// inner location for Alpha, Alpha's scout can MOVE into it while Beta's
// noble in the same province is still refused (olympia/dir.c:
// find_hidden_exit sets the destination known for the finder's faction;
// move.c treats an unknown hidden exit as no exit; doc/r.texi "explore").
func TestExploreThenMoveIntoHiddenInnerLocation(t *testing.T) {
	ew := buildExploreScenario(t, 3)
	p := probeDay(t, ew.sc, 7)
	ew.sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexplore\nmove %s\nend\n", ew.alpha.ID, ew.scout.ID, ew.cave.ID))
	ew.sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwait time 8\nmove %s\nend\n", ew.beta.ID, ew.watcher.ID, ew.cave.ID))
	ew.sc.RunTurn()
	w := ew.sc.World
	// Fixture: seed 3 rolls above d_explore's 67 and picks the cave.
	if r := p.roll(t, 1, 100); r <= 67 {
		t.Fatalf("seed 3 rolls %d on day 7, want > 67", r)
	}
	if got := strings.Join(exploreCodes(w, ew.scout.ID), " "); !strings.HasPrefix(got, "7:explore_inner") {
		t.Fatalf("scout events %s, want the cave found on day 7", got)
	}
	if w.Subloc(ew.scout.ID) != ew.cave.ID {
		t.Fatalf("scout in %s, want the cave %s", w.Subloc(ew.scout.ID), ew.cave.ID)
	}
	if w.Subloc(ew.watcher.ID) != ew.plain.ID {
		t.Fatalf("watcher in %s, want still in %s", w.Subloc(ew.watcher.ID), ew.plain.ID)
	}
	var blocked []string
	for _, ev := range w.Events {
		if ev.Actor == ew.watcher.ID && ev.Code == "move_blocked" {
			blocked = append(blocked, fmt.Sprintf("%d: %s", ev.Day, ev.Message))
		}
	}
	want := fmt.Sprintf("9: No visible route from %s to %s.", ew.plain.ID, ew.cave.ID)
	if len(blocked) != 1 || blocked[0] != want {
		t.Fatalf("watcher move_blocked %q, want [%q]", blocked, want)
	}
	if w.IsKnown(ew.beta.ID, ew.cave.ID) {
		t.Fatal("Beta learned of the cave")
	}
}

// TestExploreFromShipAtSea follows olympia/c1.c:d_explore aboard a ship in
// an ocean: it first searches the ship, then the ocean for lost items
// (ignoring whether one was found), then rolls to find the ocean's hidden
// features and names the ocean in its messages (dir.c:find_hidden_exit
// reports the ship's location).
func TestExploreFromShipAtSea(t *testing.T) {
	for _, c := range []struct {
		seed       uint64
		item, find bool
	}{
		// rnd 15 <= 40 finds the pearl and, since d_explore ignores
		// find_lost_items for the ocean, rnd 86 > 67 still finds the isle.
		{3, true, true},
		// rnd 46 > 40 misses the pearl and rnd 39 <= 50 finds nothing.
		{2, false, false},
	} {
		sw := buildSeaScenario(t, c.seed)
		p := probeDay(t, sw.sc, 7)
		sw.sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexplore\nend\n", sw.alpha.ID, sw.sailor.ID))
		sw.sc.RunTurn()
		w := sw.sc.World
		r1, r2 := p.roll(t, 1, 100), p.roll(t, 1, 100)
		if (r1 <= 40) != c.item || (r2 > 67) != c.find || (!c.find && r2 > 50) {
			t.Fatalf("seed %d rolls %d, %d: fixture no longer matches", c.seed, r1, r2)
		}
		var want []string
		if c.item {
			want = append(want, "Sailor found one Pearl.")
		}
		if c.find {
			want = append(want, fmt.Sprintf("A hidden inner location has been found in Sea %s! It leads to Isle %s.",
				sw.sea.ID.Bracketed(), sw.isle.ID.Bracketed()))
		} else {
			want = append(want, fmt.Sprintf("Exploration of %s uncovers no new features.", sw.sea.ID.Code()))
		}
		if got := exploreMessages(w, sw.sailor.ID); strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("seed %d:\n got  %q\n want %q", c.seed, got, want)
		}
		if got := w.HasItem(sw.sailor.ID, sw.pearl); (got == 1) != c.item {
			t.Errorf("seed %d: sailor has %d pearls, want found %v", c.seed, got, c.item)
		}
		if w.IsKnown(sw.alpha.ID, sw.isle.ID) != c.find {
			t.Errorf("seed %d: Alpha knows the isle %v, want %v", c.seed, !c.find, c.find)
		}
	}
}

// TestExploreLostItemInProvince checks olympia/c1.c:find_lost_items: a lost
// item lying in a province is found when rnd(1,100) <= 40. When it is not
// found, d_explore goes on to search for hidden features.
func TestExploreLostItemInProvince(t *testing.T) {
	for _, c := range []struct {
		seed  uint64
		roll  int
		codes string
	}{
		{2, 40, "7:explore_item"},
		{136, 41, "7:explore_inner"},
	} {
		ew := buildExploreScenario(t, c.seed)
		amulet, err := ew.sc.World.CreateUniqueItem(ew.plain.ID, model.SubMagicArtifact, "Amulet")
		if err != nil {
			t.Fatal(err)
		}
		p := probeDay(t, ew.sc, 7)
		ew.sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexplore\nend\n", ew.alpha.ID, ew.scout.ID))
		ew.sc.RunTurn()
		w := ew.sc.World
		if r := p.roll(t, 1, 100); r != c.roll {
			t.Fatalf("seed %d rolls %d on day 7, fixture wants %d", c.seed, r, c.roll)
		}
		if got := strings.Join(exploreCodes(w, ew.scout.ID), " "); got != c.codes {
			t.Errorf("seed %d (rnd %d): scout events %s, want %s", c.seed, c.roll, got, c.codes)
		}
		found := c.roll <= 40
		if got := w.HasItem(ew.scout.ID, amulet.ID); (got == 1) != found {
			t.Errorf("seed %d (rnd %d): scout has %d amulets, want found %v", c.seed, c.roll, got, found)
		}
		if got := w.HasItem(ew.plain.ID, amulet.ID); (got == 0) != found {
			t.Errorf("seed %d (rnd %d): %d amulets left in the province", c.seed, c.roll, got)
		}
		if found && amulet.Item.WhoHas != ew.scout.ID {
			t.Errorf("seed %d: amulet held by %s", c.seed, amulet.Item.WhoHas)
		}
	}
}

// TestExploreDomingoThresholds checks the bands in olympia/c1.c:d_explore:
// rnd(1,100) <= 50 fails, <= 67 only hints, else finds; a priest of Domingo
// [2700] fails at <= 30 and hints at <= 50 (Scott Turner's comment above
// d_explore). The seeds roll each boundary.
func TestExploreDomingoThresholds(t *testing.T) {
	for _, c := range []struct {
		seed          uint64
		roll          int
		plain, priest string
	}{
		{86, 30, "nothing", "nothing"},
		{9, 31, "nothing", "hint"},
		{70, 50, "nothing", "hint"},
		{2, 51, "hint", "find"},
		{24, 67, "hint", "find"},
		{56, 68, "find", "find"},
	} {
		for _, priest := range []bool{false, true} {
			ew := buildExploreScenario(t, c.seed)
			if priest {
				ew.sc.Teach(ew.scout.ID, 2700)
			}
			p := probeDay(t, ew.sc, 7)
			ew.sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexplore\nend\n", ew.alpha.ID, ew.scout.ID))
			ew.sc.RunTurn()
			if r := p.roll(t, 1, 100); r != c.roll {
				t.Fatalf("seed %d rolls %d on day 7, fixture wants %d", c.seed, r, c.roll)
			}
			got := strings.Join(exploreCodes(ew.sc.World, ew.scout.ID), " ")
			got = strings.NewReplacer("7:explore_", "", "route", "find", "inner", "find").Replace(got)
			want := c.plain
			if priest {
				want = c.priest
			}
			if got != want {
				t.Errorf("rnd %d, Domingo %v: %s, want %s", c.roll, priest, got, want)
			}
		}
	}
}
