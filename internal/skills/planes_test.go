// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"slices"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/mapgen"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

func buildOverworldWithFaery(t *testing.T, seed uint64) (*simtest.Scenario, *model.Entity, *model.Entity, *model.Entity) {
	t.Helper()
	sc := simtest.New(t, seed, seed+1000, func(e *sim.Engine) {
		combat.Register(e)
		skills.Register(e)
	})
	sc.World.System.MapWidth = 8
	sc.World.System.MapHeight = 8
	reg := addRegion(sc, 50000, "Overworld")
	wild1 := sc.AddProvince(10000, model.SubForest, "Wild Woods")
	wild2 := sc.AddProvince(10001, model.SubPlain, "Open Plain")
	civil := sc.AddProvince(10002, model.SubPlain, "Settled Plain")
	_ = sc.World.SetWhere(wild1.ID, reg.ID)
	_ = sc.World.SetWhere(wild2.ID, reg.ID)
	_ = sc.World.SetWhere(civil.ID, reg.ID)
	sc.LinkProvinces(wild1.ID, wild2.ID, model.DirEast)
	sc.LinkProvinces(wild2.ID, civil.ID, model.DirEast)
	sc.AddSubloc(20000, model.SubCity, "Town", civil.ID)

	if err := mapgen.CreateFaery(sc.World); err != nil {
		t.Fatalf("CreateFaery: %v", err)
	}
	assertWorldClean(t, sc.World)
	return sc, wild1, wild2, civil
}

// Faery hill closing/opening, Elfstone (ArtProtFaery) summoning/reopening/vanishing,
// portal traversal into Faery and back, and GM-optional legacy UseKeyFaeryStone.
func TestFaeryHillPortalAndElfstone(t *testing.T) {
	sc, wild1, wild2, civil := buildOverworldWithFaery(t, 701)

	hills := sc.World.BySubkind(model.SubFaeryHill)
	if len(hills) == 0 {
		t.Fatalf("expected at least one Faery hill from CreateFaery")
	}
	hill := hills[0]

	// Close all Faery hills cleanly and verify world.Check.
	for _, h := range hills {
		sim.CloseFaeryHill(sc.Engine, h.ID)
		if sim.IsFaeryHillOpen(sc.World, h.ID) {
			t.Fatalf("hill %s should be closed after CloseFaeryHill", h.ID)
		}
	}
	assertWorldClean(t, sc.World)

	pl := sc.AddPlayer(500, "Seekers", 10)
	elfFriend := sc.AddNoble(5000, pl.ID, civil.ID, "ElfFriend")
	stone := giveArtifact(t, sc, elfFriend.ID, model.Artifact{Type: model.ArtProtFaery, Uses: 4})

	// Turn 1: using Elfstone in civilized province (has city) fades away;
	// move west to wild2, use Elfstone -> summons hill to wild2, enter hill, exit into Faery!
	// Wait: test LinkOpener directly first or in orders so ChangeFaeryHills at month-end doesn't race.
	submit(sc, pl.ID, elfFriend.ID,
		fmt.Sprintf("use %s", stone.Code()), // civilized -> faery_hill_fades (uses 4 -> 3)
		"move west",                         // -> wild2
		fmt.Sprintf("use %s", stone.Code()), // wilderness -> summons closed hill (uses 3 -> 2)
		fmt.Sprintf("move %s", hill.ID.Code()),
		"move out", // exits hill into Faery province!
	)
	sc.RunTurn()
	assertWorldClean(t, sc.World)

	if len(events(sc, elfFriend.ID, "faery_hill_fades")) != 1 {
		t.Fatalf("expected faery_hill_fades in civilized province")
	}
	if len(events(sc, elfFriend.ID, "faery_hill_summoned")) != 1 {
		t.Fatalf("expected faery_hill_summoned in wilderness province")
	}
	if sc.World.Region(elfFriend.ID) != sc.World.System.FaeryRegion {
		t.Fatalf("expected elfFriend in FaeryRegion after moving through summoned hill, got region %s", sc.World.Region(elfFriend.ID))
	}

	// Reopening a closed hill from inside using Elfstone, then exhausting last charge -> vanishes.
	sim.CloseFaeryHill(sc.Engine, hill.ID)
	_ = sc.World.SetWhere(elfFriend.ID, hill.ID)
	sc.World.ArtifactOf(stone).Uses = 1
	submit(sc, pl.ID, elfFriend.ID,
		fmt.Sprintf("use %s", stone.Code()), // reopens hill (uses 1 -> 0)
		fmt.Sprintf("use %s", stone.Code()), // 0 uses -> blinding glow & vanishes!
	)
	sc.RunTurn()
	assertWorldClean(t, sc.World)
	if len(events(sc, elfFriend.ID, "faery_hill_reopened")) != 1 {
		t.Fatalf("expected faery_hill_reopened when using Elfstone inside closed hill")
	}
	if len(events(sc, elfFriend.ID, "faery_stone_vanished")) != 1 {
		t.Fatalf("expected faery_stone_vanished when using 0-charge Elfstone")
	}
	if _, ok := sc.World.Get(stone); ok {
		t.Fatalf("spent Elfstone should be destroyed")
	}

	// Test legacy UseKeyFaeryStone (AllowFaeryStone false vs true).
	legacyNoble := sc.AddNoble(5001, pl.ID, wild1.ID, "LegacySeeker")
	lstone, err := sc.World.CreateUniqueItem(legacyNoble.ID, model.SubNPCToken, "Old Elfstone")
	if err != nil {
		t.Fatalf("CreateUniqueItem: %v", err)
	}
	lstone.Item.Magic = &model.ItemMagic{UseKey: skills.UseKeyFaeryStone, OrbUseCount: 2}
	sim.CloseFaeryHill(sc.Engine, hill.ID)

	// Disabled by default -> use_item_nothing, count stays 2.
	submit(sc, pl.ID, legacyNoble.ID, fmt.Sprintf("use %s", lstone.ID.Code()))
	sc.RunTurn()
	if len(events(sc, legacyNoble.ID, "use_item_nothing")) != 1 || lstone.Item.Magic.OrbUseCount != 2 {
		t.Fatalf("expected use_item_nothing when AllowFaeryStone=false")
	}
	// Enabled -> summons hill & decrements count.
	sim.CloseFaeryHill(sc.Engine, hill.ID)
	sc.World.System.AllowFaeryStone = true
	submit(sc, pl.ID, legacyNoble.ID, fmt.Sprintf("use %s", lstone.ID.Code()))
	sc.RunTurn()
	assertWorldClean(t, sc.World)
	if len(events(sc, legacyNoble.ID, "faery_hill_summoned")) != 1 || lstone.Item.Magic.OrbUseCount != 1 {
		t.Fatalf("expected faery_hill_summoned and OrbUseCount=1 when AllowFaeryStone=true")
	}
	_ = wild2
}

// Wild Hunt (DoWildHunt) respects Priest of Timeid & stacked Elfstone
// protection (INTENT), strips companions above/below & men (INTENT), and
// actually transports the victim to an empty Faery province (INTENT).
func TestWildHuntProtectionsAndAbduction(t *testing.T) {
	sc, wild1, _, _ := buildOverworldWithFaery(t, 702)
	pl := sc.AddPlayer(500, "Travelers", 10)

	// Stack 1: Priest of Timeid leading a noble who carries a charged Elfstone.
	// Neither may be abducted!
	timeid := sc.AddNoble(5000, pl.ID, wild1.ID, "TimeidPriest")
	sc.Teach(timeid.ID, skills.SkillBasicReligion).Teach(timeid.ID, id.EntityID(2300))
	elfBearer := sc.AddNoble(5001, pl.ID, wild1.ID, "ElfBearer")
	_ = giveArtifact(t, sc, elfBearer.ID, model.Artifact{Type: model.ArtProtFaery, Uses: 2})
	_ = sc.World.JoinStack(elfBearer.ID, timeid.ID)

	if dest := sim.DoWildHunt(sc.Engine, wild1.ID); dest != id.Zero {
		t.Fatalf("protected stack should not be abducted by Wild Hunt, got dest=%s", dest)
	}

	// Add an unprotected leader + companion stacked underneath + peasants & soldiers.
	victim := sc.AddNoble(5002, pl.ID, wild1.ID, "Victim")
	companion := sc.AddNoble(5003, pl.ID, wild1.ID, "Companion")
	_ = giveArtifact(t, sc, companion.ID, model.Artifact{Type: model.ArtProtFaery, Uses: 2})
	_ = sc.World.JoinStack(companion.ID, victim.ID)
	sc.Give(victim.ID, sim.ItemPeasant, 5)
	sc.Give(victim.ID, sim.ItemSoldier, 3)

	dest := sim.DoWildHunt(sc.Engine, wild1.ID)
	assertWorldClean(t, sc.World)
	if dest == id.Zero || sc.World.Region(dest) != sc.World.System.FaeryRegion {
		t.Fatalf("expected victim abducted into FaeryRegion, got dest=%s", dest)
	}
	if sc.World.Subloc(victim.ID) != dest {
		t.Fatalf("victim loc = %s, want %s", sc.World.Subloc(victim.ID), dest)
	}
	// Companion stays behind in wild1, unstacked from victim!
	if sc.World.Subloc(companion.ID) != wild1.ID || sc.World.StackParent(companion.ID) != id.Zero {
		t.Fatalf("companion should remain unstacked in wild1, got loc=%s parent=%s",
			sc.World.Subloc(companion.ID), sc.World.StackParent(companion.ID))
	}
	// Men stripped from victim (peasants dropped in wild1, soldiers dispersed).
	if sc.World.CountManItems(victim.ID) != 0 {
		t.Fatalf("victim man items after abduction = %d, want 0", sc.World.CountManItems(victim.ID))
	}
	if sc.World.HasItem(wild1.ID, sim.ItemPeasant) != 5 {
		t.Fatalf("peasants dropped in wild1 = %d, want 5", sc.World.HasItem(wild1.ID, sim.ItemPeasant))
	}
}

// UpdateFaery spawns/maintains Faery Hunt patrols, CheckFaeryEncounter greets
// Elfstone bearers & Timeid priests, warns trespassers with 30-day
// EffectFaeryWarning grace (INTENT), and sets FaeryPlayer hostile once grace
// expires.
func TestUpdateFaeryAndFaeryWarningGrace(t *testing.T) {
	sc, _, _, _ := buildOverworldWithFaery(t, 703)
	pl := sc.AddPlayer(500, "Intruders", 10)

	// Trigger UpdateFaery to populate 15 Faery Hunt patrols.
	sim.UpdateFaery(sc.Engine)
	assertWorldClean(t, sc.World)
	fp, _ := sc.World.Get(sc.World.System.FaeryPlayer)
	if len(fp.Player.Units) < 15 {
		t.Fatalf("FaeryPlayer units = %d, want >= 15", len(fp.Player.Units))
	}

	// Pick a Faery province that has a Faery Hunt and an adjacent Faery province.
	huntProv := sc.World.Subloc(fp.Player.Units[0])
	adjProv := sc.World.LocationDirection(huntProv, model.DirEast)

	// Place three regular-player nobles in adjProv and move them into huntProv:
	// 1. Elfstone bearer -> greeted, no warning.
	// 2. Timeid priest -> greeted, no warning.
	// 3. Unprotected trespasser -> warned + 30-day EffectFaeryWarning!
	friend := sc.AddNoble(5000, pl.ID, adjProv, "Friend")
	_ = giveArtifact(t, sc, friend.ID, model.Artifact{Type: model.ArtProtFaery, Uses: 3})
	priest := sc.AddNoble(5001, pl.ID, adjProv, "Priest")
	sc.Teach(priest.ID, skills.SkillBasicReligion).Teach(priest.ID, id.EntityID(2300))
	trespasser := sc.AddNoble(5002, pl.ID, adjProv, "Trespasser")

	// Move on day 15 so EffectFaeryWarning still has days left at turn 1 month-end!
	submitAll(sc, pl.ID,
		unitOrders(friend.ID, "wait day 15", "move west"),
		unitOrders(priest.ID, "wait day 15", "move west"),
		unitOrders(trespasser.ID, "wait day 15", "move west"),
	)
	sc.RunTurn()
	assertWorldClean(t, sc.World)

	if len(events(sc, friend.ID, "faery_greeting")) == 0 || sc.World.GetEffect(friend.ID, model.EffectFaeryWarning, 0) != 0 {
		t.Fatalf("Elfstone bearer should be greeted without warning")
	}
	if len(events(sc, priest.ID, "faery_greeting")) == 0 || sc.World.GetEffect(priest.ID, model.EffectFaeryWarning, 0) != 0 {
		t.Fatalf("Priest of Timeid should be greeted without warning")
	}
	if len(events(sc, trespasser.ID, "faery_warning")) == 0 {
		t.Fatalf("unprotected trespasser should receive faery_warning")
	}
	if !slices.Contains(fp.Misc.NPCMemory, trespasser.ID) {
		t.Fatalf("trespasser should be recorded in FaeryPlayer NPCMemory")
	}
	// INTENT: Warning grace (30 days) still active at turn 1 end -> NOT hostile yet!
	if sc.World.GetEffect(trespasser.ID, model.EffectFaeryWarning, 0) == 0 {
		t.Fatalf("EffectFaeryWarning should still be active after day-15 arrival")
	}
	if sc.World.IsHostile(sc.World.System.FaeryPlayer, trespasser.ID) {
		t.Fatalf("FaeryPlayer should not be hostile while EffectFaeryWarning grace is active")
	}

	// Turn 2: grace period expires during month -> UpdateFaery sets FaeryPlayer HOSTILE!
	sc.RunTurn()
	assertWorldClean(t, sc.World)
	if sc.World.GetEffect(trespasser.ID, model.EffectFaeryWarning, 0) != 0 {
		t.Fatalf("EffectFaeryWarning should have expired by end of turn 2")
	}
	if !sc.World.IsHostile(sc.World.System.FaeryPlayer, trespasser.ID) {
		t.Fatalf("FaeryPlayer should declare HOSTILE once EffectFaeryWarning expires")
	}
}

// FloatCloudlands monthly drift disconnects old vertical links, shifts
// CloudAnchor, creates bidirectional UP/DOWN links wherever a cloud floats
// over a mountain, emits cloudlands_overhead over non-mountains, and passes
// world.Check(w) bidirectional link invariants every turn.
func TestFloatCloudlandsDriftAndFlight(t *testing.T) {
	sc := simtest.New(t, 704, 1704, func(e *sim.Engine) {
		combat.Register(e)
		skills.Register(e)
	})
	const gridN = 10
	sc.World.System.MapWidth = gridN
	sc.World.System.MapHeight = gridN
	reg := addRegion(sc, 50000, "Highlands")

	// Build a 10x10 overworld with mountains scattered across the grid (including Mt. Olympus at (3,3)).
	var olympus *model.Entity
	for r := range gridN {
		for c := range gridN {
			pid, err := world.RCToProvince(r, c)
			if err != nil {
				t.Fatalf("RCToProvince(%d,%d): %v", r, c, err)
			}
			sk := model.SubPlain
			name := fmt.Sprintf("Plain %d,%d", r, c)
			if (r+c)%3 == 0 {
				sk = model.SubMountain
				name = fmt.Sprintf("Peak %d,%d", r, c)
			}
			if r == 3 && c == 3 {
				sk = model.SubMountain
				name = "Mt. Olympus"
			}
			p := sc.AddProvince(pid, sk, name)
			_ = sc.World.SetWhere(p.ID, reg.ID)
			if r == 3 && c == 3 {
				olympus = p
			}
		}
	}

	if err := mapgen.CreateCloudlands(sc.World); err != nil {
		t.Fatalf("CreateCloudlands: %v", err)
	}
	assertWorldClean(t, sc.World)
	if sc.World.LocationDirection(olympus.ID, model.DirUp) == id.Zero {
		t.Fatalf("expected initial UP link from Mt. Olympus to Cloudlands")
	}

	// Test walking vs flying up from Mt. Olympus to Cloudlands.
	pl := sc.AddPlayer(500, "Skyfarers", 10)
	walker := sc.AddNoble(5000, pl.ID, olympus.ID, "Walker")
	flier := sc.AddNoble(5001, pl.ID, olympus.ID, "Flier")
	sc.Give(flier.ID, id.EntityID(54), 1) // winged horse (fly cap 150)

	initialAnchor := sc.World.System.CloudAnchor
	submitAll(sc, pl.ID,
		unitOrders(walker.ID, "move up"),
		unitOrders(flier.ID, "fly up"),
	)
	sc.RunTurn()
	assertWorldClean(t, sc.World)

	if len(events(sc, walker.ID, "move_blocked")) != 1 {
		t.Fatalf("walking up to Cloudlands should be blocked")
	}
	if sc.World.Region(flier.ID) != sc.World.System.CloudRegion {
		t.Fatalf("flier should have reached CloudRegion, got %s", sc.World.Region(flier.ID))
	}

	// Run 3 more turns and confirm Cloudlands floats, updates bidirectional
	// links cleanly, emits cloudlands_overhead, and passes world.Check every turn!
	movedAnchor := sc.World.System.CloudAnchor != initialAnchor
	for turn := range 3 {
		sc.RunTurn()
		assertWorldClean(t, sc.World)
		if sc.World.System.CloudAnchor != initialAnchor {
			movedAnchor = true
		}
		_ = turn
	}
	if !movedAnchor {
		t.Fatalf("expected Cloudlands anchor to drift across turns (stayed at %s)", initialAnchor)
	}
	// Verify at least one cloudlands_overhead event was emitted on non-mountain provinces.
	overhead := 0
	for _, ev := range sc.World.Events {
		if ev.Code == "cloudlands_overhead" {
			overhead++
		}
	}
	if overhead == 0 {
		t.Fatalf("expected cloudlands_overhead events on non-mountain provinces under Cloudlands")
	}
}
