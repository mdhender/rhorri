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

func usableAll(id.EntityID) bool { return true }

func lairCheck(t *testing.T, w *world.World) {
	t.Helper()
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}

// stackSize counts a stack's leader and the beasts it carries of its kind.
func stackSize(w *world.World, m id.EntityID) (id.EntityID, int) {
	e, _ := w.Get(m)
	return e.Char.UnitItem, 1 + w.HasItem(m, e.Char.UnitItem)
}

// A dragon always carries 1-6 power jewels; the C loop
// "for (i=1; i<rnd(1,6); i++)" gives none when its first roll is 1, though
// its comment says "Dragons always have 1-6 power jewels"
// (INTENT: olympia/quest.c:generate_treasure). A balrog carries a combat
// artifact.
func TestGenerateTreasureDragonsAndBalrogs(t *testing.T) {
	sc := simtest.New(t, 41, 42)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubMountain, "Peak")
	for i := range 30 {
		dragon, err := w.CreateMonsterStack(286, 1, prov.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.GenerateTreasure(dragon.ID, 1, usableAll); err != nil {
			t.Fatal(err)
		}
		jewels := 0
		for _, it := range dragon.Items {
			if a := w.ArtifactOf(it.Item); a != nil && a.Type == model.ArtPower {
				jewels++
			}
		}
		if jewels < 1 || jewels > 6 {
			t.Fatalf("dragon %d has %d power jewels, want 1-6", i, jewels)
		}
	}
	balrog, err := w.CreateMonsterStack(310, 3, prov.ID)
	if err != nil {
		t.Fatal(err)
	}
	if name := balrog.Name; name != "Stack of balrogs" {
		t.Fatalf("balrog stack name = %q", name)
	}
	if _, err := w.GenerateTreasure(balrog.ID, 1, usableAll); err != nil {
		t.Fatal(err)
	}
	if w.HasArtifact(balrog.ID, model.ArtCombat, 0, 0, false) == id.Zero {
		t.Fatalf("balrog has no combat artifact")
	}
	lairCheck(t, w)
}

// Treasure comes as gold, artifacts, trade goods, horses, prisoners, and
// books (doc/r.texi "Guard monsters"; olympia/quest.c:generate_one_treasure),
// and even a weak stack is graded as 80% of one treasure's worth.
func TestGenerateTreasureKinds(t *testing.T) {
	sc := simtest.New(t, 43, 44)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	seen := map[string]int{}
	total := 0
	for range 200 {
		m, err := w.CreateMonsterStack(287, 1, prov.ID) // one orc, far below 25
		if err != nil {
			t.Fatal(err)
		}
		n, err := w.GenerateTreasure(m.ID, 1, usableAll)
		if err != nil {
			t.Fatal(err)
		}
		total += n
		for _, it := range m.Items {
			switch def := w.ItemDef(it.Item); {
			case it.Item == 1:
				seen["gold"]++
			case w.ArtifactOf(it.Item) != nil:
				seen["artifact"]++
			case it.Item >= 51 && it.Item <= 54:
				seen["horses"]++
			case def != nil && def.Magic != nil && len(def.Magic.MayStudy) > 0:
				seen["book"]++
			default:
				if ie, ok := w.Get(it.Item); ok && ie.Subkind == model.SubTradeGood {
					seen["trade"]++
				} else if cat := w.Catalog.Item(it.Item); cat != nil && cat.Subkind == model.SubTradeGood {
					seen["trade"]++
				}
			}
		}
		for _, h := range m.Here {
			if c, ok := w.Get(h); ok && c.Char != nil && c.Char.Prisoner {
				if c.Char.Magic == nil || !c.Char.Magic.SwearOnRelease {
					t.Fatalf("prisoner %s will not swear on release", h)
				}
				seen["prisoner"]++
			}
		}
	}
	if total == 0 {
		t.Fatalf("200 weak stacks got no treasure")
	}
	for _, k := range []string{"gold", "artifact", "trade", "horses", "prisoner", "book"} {
		if seen[k] == 0 {
			t.Fatalf("no %s treasure in 200 stacks: %v", k, seen)
		}
	}
	lairCheck(t, w)
}

// A graveyard is guarded by corpses, skeletons, or spirits; the stack is
// 2 to half the beast's split size (INTENT: olympia/quest.c:new_monster
// swaps its branches and makes every stack 2-10), carries the subloc
// monster program, and closes the border.
func TestSeedSublocWithMonster(t *testing.T) {
	sc := simtest.New(t, 45, 46)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	big := 0
	for i := range 40 {
		grave := sc.AddSubloc(id.EntityID(20000+i), model.SubGraveyard, "Graves", prov.ID)
		m, err := w.SeedSublocWithMonster(grave.ID, true, usableAll)
		if err != nil {
			t.Fatal(err)
		}
		kind, n := stackSize(w, m.ID)
		if !slices.Contains([]id.EntityID{26, 31, 33}, kind) {
			t.Fatalf("graveyard monster kind %s", kind)
		}
		if n < 2 || n > 25 {
			t.Fatalf("graveyard stack of %d, want 2-25", n)
		}
		if n > 10 {
			big++
		}
		if m.Char.NPCProg != world.ProgSublocMonster || w.Subloc(m.ID) != grave.ID {
			t.Fatalf("monster prog %d in %s", m.Char.NPCProg, w.Subloc(m.ID))
		}
		if grave.Subloc.Control == nil || !grave.Subloc.Control.Closed {
			t.Fatalf("graveyard border not closed")
		}
		if es := grave.Subloc.EntranceSize; es != 0 && (es < 2 || es > 8) {
			t.Fatalf("entrance size %d", es)
		}
	}
	if big == 0 {
		t.Fatalf("no graveyard stack above 10")
	}
	lairCheck(t, w)
}

// Initial seeding guards every wild sublocation but not cities, Faery, or
// places where a sworn noble stands (olympia/quest.c:seed_monster_sublocs).
func TestSeedMonsterSublocs(t *testing.T) {
	sc := simtest.New(t, 47, 48)
	w := sc.World
	wild := sc.AddProvince(10000, model.SubForest, "Wood")
	settled := sc.AddProvince(10001, model.SubPlain, "Farms")
	cave := sc.AddSubloc(20000, model.SubCave, "Cave", wild.ID)
	lair := sc.AddSubloc(20001, model.SubLair, "Lair", wild.ID)
	city := sc.AddSubloc(20002, model.SubCity, "Town", wild.ID)
	farmCave := sc.AddSubloc(20003, model.SubCave, "Cellar", settled.ID)
	pl := sc.AddPlayer(500, "P", 0)
	sc.AddNoble(5000, pl.ID, settled.ID, "Farmer")
	faery := &model.Entity{ID: 1001, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Faery", Loc: &model.Location{}}
	_ = w.Add(faery)
	w.System.FaeryRegion = faery.ID
	glade := &model.Entity{ID: 10100, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Glade", Loc: &model.Location{}}
	_ = w.Add(glade)
	_ = w.SetWhere(glade.ID, faery.ID)
	ring := sc.AddSubloc(20004, model.SubEnchForest, "Ring", glade.ID)

	made, err := w.SeedMonsterSublocs(usableAll)
	if err != nil {
		t.Fatal(err)
	}
	var where []id.EntityID
	for _, m := range made {
		where = append(where, w.Subloc(m))
	}
	slices.Sort(where)
	if want := []id.EntityID{cave.ID, lair.ID}; !slices.Equal(where, want) {
		t.Fatalf("seeded %v, want %v (not %s, %s, %s)", where, want, city.ID, farmCave.ID, ring.ID)
	}
	lairCheck(t, w)
}

// Reseeding guards a third of the wild sublocations, counting those already
// held, skips provinces with over 100 peasants, and makes nothing once the
// third is reached (olympia/quest.c:reseed_monster_sublocs, add_lair_monster).
func TestReseedMonsterSublocs(t *testing.T) {
	sc := simtest.New(t, 49, 50)
	w := sc.World
	wild := sc.AddProvince(10000, model.SubForest, "Wood")
	busy := sc.AddProvince(10001, model.SubPlain, "Busy")
	sc.Give(busy.ID, 10, 101)
	for i := range 9 {
		sc.AddSubloc(id.EntityID(20000+i), model.SubCave, "Cave", wild.ID)
	}
	busyCave := sc.AddSubloc(20100, model.SubCave, "Busy cave", busy.ID)

	made, err := w.ReseedMonsterSublocs(usableAll)
	if err != nil {
		t.Fatal(err)
	}
	if len(made) != 2 { // 9 * 33 / 100
		t.Fatalf("reseeded %d, want 2", len(made))
	}
	for _, m := range made {
		if w.Province(m) != wild.ID {
			t.Fatalf("monster %s seeded in %s", m, w.Subloc(m))
		}
	}
	if again, _ := w.ReseedMonsterSublocs(usableAll); len(again) != 0 {
		t.Fatalf("second reseed made %d, want 0", len(again))
	}
	if e, _ := w.Get(busyCave.ID); len(e.Here) != 0 {
		t.Fatalf("busy cave was seeded")
	}

	// AddLairMonster finds no site when every one has an NPC.
	sc2 := simtest.New(t, 51, 52)
	w2 := sc2.World
	p2 := sc2.AddProvince(10000, model.SubForest, "Wood")
	c2 := sc2.AddSubloc(20000, model.SubCave, "Cave", p2.ID)
	if _, err := w2.CreateMonsterStack(287, 3, c2.ID); err != nil {
		t.Fatal(err)
	}
	if m, err := w2.AddLairMonster(usableAll); err != nil || m != nil {
		t.Fatalf("AddLairMonster = %v, %v; want nil", m, err)
	}
	lairCheck(t, w)
	lairCheck(t, w2)
}

// lairWithArtifact makes a lair monster in where holding a combat artifact.
func lairWithArtifact(t *testing.T, w *world.World, where id.EntityID) (*model.Entity, id.EntityID) {
	t.Helper()
	m, err := w.CreateMonsterStack(287, 2, where)
	if err != nil {
		t.Fatal(err)
	}
	m.Char.NPCProg = world.ProgSublocMonster
	art, err := w.CreateSpecificArtifact(m.ID, model.ArtCombat, usableAll)
	if err != nil {
		t.Fatal(err)
	}
	return m, art.ID
}

// With System.LairArtifactQuests off, no lair monster is tied to an
// artifact, as in TAG, where olympia/quest.c:free_artifact looks only for
// sub_artifact items and never finds one.
func TestSeedSublocArtifactQuestsOff(t *testing.T) {
	sc := simtest.New(t, 61, 62)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubForest, "Wood")
	lairWithArtifact(t, w, prov.ID)
	for i := range 60 {
		cave := sc.AddSubloc(id.EntityID(20000+i), model.SubCave, "Cave", prov.ID)
		m, err := w.SeedSublocWithMonster(cave.ID, true, usableAll)
		if err != nil {
			t.Fatal(err)
		}
		if got := w.OnlyDefeatable(m.ID); got != id.Zero {
			t.Fatalf("monster %s tied to %s with the option off", m.ID, got)
		}
	}
	lairCheck(t, w)
}

// With System.LairArtifactQuests on, about one new lair monster in six is
// tied to a magic artifact that another, untied lair monster in its region
// holds (INTENT: olympia/quest.c:free_artifact searches sub_artifact, but
// olympia/artifacts.c:artifact_fixer and fix_quests move the ties to
// new-style artifacts; owner's ruling on #51). The rest fail the roll.
func TestSeedSublocArtifactQuestsOn(t *testing.T) {
	sc := simtest.New(t, 63, 64)
	w := sc.World
	w.System.LairArtifactQuests = true
	prov := sc.AddProvince(10000, model.SubForest, "Wood")
	lairWithArtifact(t, w, prov.ID)
	tied := 0
	const n = 120
	for i := range n {
		cave := sc.AddSubloc(id.EntityID(20000+i), model.SubCave, "Cave", prov.ID)
		m, err := w.SeedSublocWithMonster(cave.ID, true, usableAll)
		if err != nil {
			t.Fatal(err)
		}
		art := w.OnlyDefeatable(m.ID)
		if art == id.Zero {
			continue
		}
		tied++
		ae, ok := w.Get(art)
		if !ok || ae.Subkind != model.SubMagicArtifact {
			t.Fatalf("monster %s tied to %s, not a magic artifact", m.ID, art)
		}
		holder, _ := w.Get(ae.Item.WhoHas)
		if holder.ID == m.ID || holder.Char.NPCProg != world.ProgSublocMonster ||
			w.Region(holder.ID) != w.Region(m.ID) || w.OnlyDefeatable(holder.ID) != id.Zero {
			t.Fatalf("monster %s tied to %s held by %s, not another untied lair monster in its region",
				m.ID, art, holder.ID)
		}
	}
	if tied < n/12 || tied > n/3 {
		t.Fatalf("%d of %d monsters tied, want about one in six", tied, n)
	}
	lairCheck(t, w)
}

// A new lair monster is never tied to its own artifacts, nor to one held by
// a lair monster in another region, a lair monster already tied, a wild
// (non-lair) monster, or a noble; once an untied lair monster in the region
// holds one, ties to it appear (olympia/quest.c:free_artifact).
func TestSeedSublocArtifactQuestsNoEligibleArtifact(t *testing.T) {
	sc := simtest.New(t, 65, 66)
	w := sc.World
	w.System.LairArtifactQuests = true
	prov := sc.AddProvince(10000, model.SubForest, "Wood")

	far := &model.Entity{ID: 1002, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Far", Loc: &model.Location{}}
	_ = w.Add(far)
	farProv := &model.Entity{ID: 10100, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Far wood", Loc: &model.Location{}}
	_ = w.Add(farProv)
	_ = w.SetWhere(farProv.ID, far.ID)
	lairWithArtifact(t, w, farProv.ID)

	tiedLair, _ := lairWithArtifact(t, w, prov.ID)
	_, farArt := lairWithArtifact(t, w, farProv.ID)
	tiedLair.Misc = &model.Misc{OnlyVulnerable: farArt}

	wild, err := w.CreateMonsterStack(287, 2, prov.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.CreateSpecificArtifact(wild.ID, model.ArtCombat, usableAll); err != nil {
		t.Fatal(err)
	}
	pl := sc.AddPlayer(500, "P", 0)
	noble := sc.AddNoble(5000, pl.ID, prov.ID, "Holder")
	if _, err := w.CreateSpecificArtifact(noble.ID, model.ArtCombat, usableAll); err != nil {
		t.Fatal(err)
	}

	// seed adds a lair and removes the artifacts it was given, so they
	// never become eligible for the next one.
	next := id.EntityID(20000)
	seed := func() id.EntityID {
		t.Helper()
		cave := sc.AddSubloc(next, model.SubCave, "Cave", prov.ID)
		next++
		m, err := w.SeedSublocWithMonster(cave.ID, false, usableAll)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range slices.Clone(m.Items) {
			if ie, ok := w.Get(it.Item); ok && ie.Subkind == model.SubMagicArtifact {
				w.DestroyUniqueItem(m.ID, it.Item)
			}
		}
		return w.OnlyDefeatable(m.ID)
	}
	for range 60 {
		if art := seed(); art != id.Zero {
			t.Fatalf("monster tied to ineligible artifact %s", art)
		}
	}

	_, want := lairWithArtifact(t, w, prov.ID)
	tied := 0
	for range 60 {
		switch art := seed(); art {
		case id.Zero:
		case want:
			tied++
		default:
			t.Fatalf("monster tied to %s, want %s", art, want)
		}
	}
	if tied == 0 {
		t.Fatalf("no monster tied once an eligible artifact was in the region")
	}
	lairCheck(t, w)
}

// When a tied monster's artifact is destroyed, System.LostArtifactTies
// decides its fate: keep leaves it tied to the vanished artifact, so it can
// never be defeated, as olympia/u.c:destroy_unique_item does; release and
// transfer free it (INTENT: owner's ruling on #53). A monster tied to a
// different artifact keeps its tie.
func TestLostArtifactTiesOnDestroy(t *testing.T) {
	for _, tc := range []struct {
		flag     string
		wantFree bool
	}{
		{"keep", false},
		{"release", true},
		{"transfer", true},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			sc := simtest.New(t, 67, 68)
			w := sc.World
			rule, err := world.ParseArtifactTieRule(tc.flag)
			if err != nil {
				t.Fatal(err)
			}
			w.System.LostArtifactTies = rule
			prov := sc.AddProvince(10000, model.SubForest, "Wood")
			holder, art := lairWithArtifact(t, w, prov.ID)
			_, other := lairWithArtifact(t, w, prov.ID)
			tied, _ := lairWithArtifact(t, w, prov.ID)
			tied.Misc = &model.Misc{OnlyVulnerable: art}
			bystander, _ := lairWithArtifact(t, w, prov.ID)
			bystander.Misc = &model.Misc{OnlyVulnerable: other}

			w.DestroyUniqueItem(holder.ID, art)

			want := art
			if tc.wantFree {
				want = id.Zero
			}
			if got := w.OnlyDefeatable(tied.ID); got != want {
				t.Fatalf("tie after destroy = %s, want %s", got, want)
			}
			if got := w.OnlyDefeatable(bystander.ID); got != other {
				t.Fatalf("monster tied to another artifact now tied to %s, want %s", got, other)
			}
		})
	}
}

func TestParseArtifactTieRule(t *testing.T) {
	for s, want := range map[string]world.ArtifactTieRule{
		"keep":     world.ArtifactTieKeep,
		"release":  world.ArtifactTieRelease,
		"transfer": world.ArtifactTieTransfer,
	} {
		if got, err := world.ParseArtifactTieRule(s); err != nil || got != want {
			t.Errorf("ParseArtifactTieRule(%q) = %q, %v; want %q", s, got, err, want)
		}
	}
	for _, s := range []string{"", "Keep", "drop"} {
		if _, err := world.ParseArtifactTieRule(s); err == nil {
			t.Errorf("ParseArtifactTieRule(%q) accepted", s)
		}
	}
}
