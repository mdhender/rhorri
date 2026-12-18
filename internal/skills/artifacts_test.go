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

// addArtifact gives holder an artifact with a fixed id.
func addArtifact(t *testing.T, sc *simtest.Scenario, eid, holder id.EntityID, a model.Artifact) *model.Entity {
	t.Helper()
	art := &model.Entity{ID: eid, Kind: model.KindItem, Subkind: model.SubMagicArtifact, Name: "Strange ring",
		Item: &model.Item{Weight: 5, WhoHas: holder, Artifact: &a}}
	if err := sc.World.Add(art); err != nil {
		t.Fatal(err)
	}
	sc.Give(holder, eid, 1)
	return art
}

func artifactWorld(t *testing.T, s1, s2 uint64) (*simtest.Scenario, *model.Entity, *model.Entity, *model.Entity) {
	t.Helper()
	sc := newCombatSkillScenario(t, s1, s2)
	here := sc.AddProvince(10000, model.SubPlain, "Here")
	there := sc.AddProvince(10001, model.SubPlain, "There")
	sc.LinkProvinces(here.ID, there.ID, model.DirEast)
	pl := sc.AddPlayer(500, "Seekers", 5)
	return sc, here, there, pl
}

func gone(sc *simtest.Scenario, eid id.EntityID) bool {
	_, ok := sc.World.Get(eid)
	return !ok
}

// IDENTIFY reads an artifact the noble carries, but not one he lacks, one
// whose id is a multiple of five, or an auraculum
// (olympia/artifacts.c:v_identify).
func TestIdentifyArtifact(t *testing.T) {
	sc, here, _, pl := artifactWorld(t, 61, 62)
	sage := sc.AddNoble(5000, pl.ID, here.ID, "Sage")
	other := sc.AddNoble(5001, pl.ID, here.ID, "Other")
	addArtifact(t, sc, 7001, sage.ID, model.Artifact{Type: model.ArtBargain, Param1: 20})
	addArtifact(t, sc, 7005, sage.ID, model.Artifact{Type: model.ArtBargain, Param1: 20})
	addArtifact(t, sc, 7006, sage.ID, model.Artifact{Type: model.ArtAuraculum})
	addArtifact(t, sc, 7007, other.ID, model.Artifact{Type: model.ArtBargain, Param1: 20})
	for _, item := range []string{"7001", "7005", "7006", "7007"} {
		sc.World.Events = nil
		run(sc, pl.ID, fmt.Sprintf("unit %s\nidentify %s\n", sage.ID, item))
		ok := findEvent(sc, sage.ID, "identify_done")
		if item == "7001" {
			if ok == nil || !strings.Contains(ok.Message, "Improve Bargaining, 20%") {
				t.Fatalf("identify %s: %+v", item, ok)
			}
			continue
		}
		if ok != nil || findEvent(sc, sage.ID, "identify_failed") == nil {
			t.Fatalf("identify %s was not refused", item)
		}
	}
	assertWorldValid(t, sc.World)
}

// Teleport moves the user's stack if it weighs no more than the artifact's
// limit, spending a charge (olympia/artifacts.c:v_art_teleport).
func TestTeleportArtifact(t *testing.T) {
	sc, here, there, pl := artifactWorld(t, 63, 64)
	heavy := sc.AddNoble(5000, pl.ID, here.ID, "Heavy")
	addArtifact(t, sc, 7001, heavy.ID, model.Artifact{Type: model.ArtTeleport, Param1: 1, Uses: 2})
	light := sc.AddNoble(5001, pl.ID, here.ID, "Light")
	addArtifact(t, sc, 7002, light.ID, model.Artifact{Type: model.ArtTeleport, Param1: 100000, Uses: 2})
	lost := sc.AddNoble(5002, pl.ID, here.ID, "Lost")
	addArtifact(t, sc, 7003, lost.ID, model.Artifact{Type: model.ArtTeleport, Param1: 100000, Uses: 1})
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse 7001 %s\n", heavy.ID, there.ID),
		fmt.Sprintf("unit %s\nuse 7002 %s\n", light.ID, there.ID),
		fmt.Sprintf("unit %s\nuse 7003 99999\n", lost.ID))

	if sc.World.Subloc(heavy.ID) != here.ID || findEvent(sc, heavy.ID, "art_hums") == nil {
		t.Fatalf("overweight teleport moved the noble to %s", sc.World.Subloc(heavy.ID))
	}
	if sc.World.ArtifactOf(7001).Uses != 2 {
		t.Fatal("overweight teleport spent a charge")
	}
	if sc.World.Subloc(light.ID) != there.ID || sc.World.ArtifactOf(7002).Uses != 1 {
		t.Fatalf("teleport: at %s, uses %d", sc.World.Subloc(light.ID), sc.World.ArtifactOf(7002).Uses)
	}
	if sc.World.Subloc(lost.ID) != here.ID || findEvent(sc, lost.ID, "art_teleport_no_loc") == nil || gone(sc, 7003) {
		t.Fatal("teleport to nowhere was not refused")
	}
}

// A Power Jewel adds aura to a magician or health to a wounded noble and is
// wasted on anyone else; a spent artifact vanishes
// (olympia/artifacts.c:v_power_jewel).
func TestPowerJewel(t *testing.T) {
	sc, here, _, pl := artifactWorld(t, 65, 66)
	mage := sc.AddNoble(5000, pl.ID, here.ID, "Mage")
	mage.Char.Magic = &model.CharMagic{Magician: true, CurAura: 1, MaxAura: 30}
	addArtifact(t, sc, 7001, mage.ID, model.Artifact{Type: model.ArtPower, Param1: 10, Uses: 2})
	hurt := sc.AddNoble(5001, pl.ID, here.ID, "Hurt")
	hurt.Char.Health = 50
	addArtifact(t, sc, 7002, hurt.ID, model.Artifact{Type: model.ArtPower, Param1: 10, Uses: 1})
	hale := sc.AddNoble(5002, pl.ID, here.ID, "Hale")
	addArtifact(t, sc, 7003, hale.ID, model.Artifact{Type: model.ArtPower, Param1: 10, Uses: 1})
	spent := sc.AddNoble(5003, pl.ID, here.ID, "Spent")
	addArtifact(t, sc, 7004, spent.ID, model.Artifact{Type: model.ArtPower, Param1: 10, Uses: 0})
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse 7001\n", mage.ID),
		fmt.Sprintf("unit %s\nuse 7002\n", hurt.ID),
		fmt.Sprintf("unit %s\nuse 7003\n", hale.ID),
		fmt.Sprintf("unit %s\nuse 7004\n", spent.ID))
	if findEvent(sc, mage.ID, "power_jewel_aura") == nil || sc.World.ArtifactOf(7001).Uses != 1 {
		t.Fatal("magician got no aura from the jewel")
	}
	if findEvent(sc, hurt.ID, "power_jewel_health") == nil || !gone(sc, 7002) {
		t.Fatal("wounded noble was not healed, or the last charge left the jewel")
	}
	if findEvent(sc, hale.ID, "power_jewel_wasted") == nil {
		t.Fatal("healthy noble did not waste the jewel")
	}
	if findEvent(sc, spent.ID, "artifact_vanishes") == nil || !gone(sc, 7004) || findEvent(sc, spent.ID, "power_jewel_wasted") != nil {
		t.Fatal("a jewel with no charges worked or stayed")
	}
}

// Summon Aid adds its troops to the user (olympia/artifacts.c:v_summon_aid).
func TestSummonAidArtifact(t *testing.T) {
	sc, here, _, pl := artifactWorld(t, 67, 68)
	lord := sc.AddNoble(5000, pl.ID, here.ID, "Lord")
	sc.Give(lord.ID, sim.ItemGold, 1000)
	addArtifact(t, sc, 7001, lord.ID, model.Artifact{Type: model.ArtSummonAid, Param1: int(sim.ItemSoldier), Param2: 12, Uses: 1})
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 7001\n", lord.ID))
	if findEvent(sc, lord.ID, "summon_aid") == nil || !gone(sc, 7001) {
		t.Fatal("summon aid did not fire or the artifact stayed")
	}
	if got := sc.World.HasItem(lord.ID, sim.ItemSoldier); got != 12 {
		t.Fatalf("summoned %d soldiers, want 12", got)
	}
}

// Destroy Monster removes every beast of its kind in the province and
// nothing else (olympia/artifacts.c:v_art_destroy).
func TestDestroyMonsterArtifact(t *testing.T) {
	sc, here, there, pl := artifactWorld(t, 69, 70)
	hunter := sc.AddNoble(5000, pl.ID, here.ID, "Hunter")
	addArtifact(t, sc, 7001, hunter.ID, model.Artifact{Type: model.ArtDestroy, Param1: int(sim.ItemRatspider), Uses: 2})
	keeper := sc.AddNoble(5001, pl.ID, here.ID, "Keeper")
	sc.Give(keeper.ID, sim.ItemRatspider, 4).Give(keeper.ID, sim.ItemWood, 3)
	far := sc.AddNoble(5002, pl.ID, there.ID, "Far")
	sc.Give(far.ID, sim.ItemRatspider, 2)
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 7001\n", hunter.ID))
	if sc.World.HasItem(keeper.ID, sim.ItemRatspider) != 0 || sc.World.HasItem(keeper.ID, sim.ItemWood) != 3 {
		t.Fatal("destroy monster missed the beasts or took other goods")
	}
	if sc.World.HasItem(far.ID, sim.ItemRatspider) != 2 {
		t.Fatal("destroy monster reached the next province")
	}
	if ev := findEvent(sc, hunter.ID, "art_destroy_done"); ev == nil || sc.World.ArtifactOf(7001).Uses != 1 {
		t.Fatal("destroy monster did not report or spend a charge")
	}
}

// The Orb of Scrying and the Pen Crown show where a target is; an unknown target is refused
// without spending a charge (olympia/artifacts.c:v_art_orb).
func TestOrbOfScrying(t *testing.T) {
	sc, here, there, pl := artifactWorld(t, 71, 72)
	seer := sc.AddNoble(5000, pl.ID, here.ID, "Seer")
	addArtifact(t, sc, 7001, seer.ID, model.Artifact{Type: model.ArtOrb, Uses: 3})
	blind := sc.AddNoble(5001, pl.ID, here.ID, "Blind")
	addArtifact(t, sc, 7002, blind.ID, model.Artifact{Type: model.ArtOrb, Uses: 3})
	quarry := sc.AddNoble(5002, pl.ID, there.ID, "Quarry")
	// The Pen Crown scries like an orb (olympia/use.c:1297).
	pen := sc.AddNoble(5003, pl.ID, here.ID, "Penholder")
	addArtifact(t, sc, 7003, pen.ID, model.Artifact{Type: model.ArtPen, Param1: 10, Param2: 10, Uses: 1})
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse 7001 %s\n", seer.ID, quarry.ID),
		fmt.Sprintf("unit %s\nuse 7002 99999\n", blind.ID),
		fmt.Sprintf("unit %s\nuse 7003 %s\n", pen.ID, quarry.ID))
	if findEvent(sc, pen.ID, "art_orb_vision") == nil || !gone(sc, 7003) {
		t.Fatal("pen crown did not scry, or kept its last charge")
	}
	if findEvent(sc, seer.ID, "art_orb_vision") == nil || sc.World.ArtifactOf(7001).Uses != 2 {
		t.Fatal("orb showed nothing or kept its charge")
	}
	if findEvent(sc, blind.ID, "art_hums") == nil || sc.World.ArtifactOf(7002).Uses != 3 {
		t.Fatal("orb on an unknown target was not refused for free")
	}
}

// The Crown of Control takes a beast of its kind in the same place; a beast
// elsewhere is refused for free, and one of the wrong kind costs a charge
// (olympia/artifacts.c:v_art_crown).
func TestCrownOfControl(t *testing.T) {
	sc, here, there, pl := artifactWorld(t, 73, 74)
	wild := sc.AddPlayer(501, "Wild", 0)
	king := sc.AddNoble(5000, pl.ID, here.ID, "King")
	addArtifact(t, sc, 7001, king.ID, model.Artifact{Type: model.ArtCrown, Param1: int(sim.ItemRatspider), Uses: 3})
	beast := func(eid, loc, kind id.EntityID) *model.Entity {
		b := &model.Entity{ID: eid, Kind: model.KindChar, Subkind: model.SubNI, Name: "Beasts",
			Char: &model.Character{UnitItem: kind, Health: -1, LoyaltyKind: model.LoyNPC, BreakPoint: 50}}
		if err := sc.World.Add(b); err != nil {
			t.Fatal(err)
		}
		if err := sc.World.SetWhere(eid, loc); err != nil {
			t.Fatal(err)
		}
		if err := sc.World.SetLord(eid, wild.ID); err != nil {
			t.Fatal(err)
		}
		sc.Give(eid, kind, 3)
		return b
	}
	far := beast(6000, there.ID, sim.ItemRatspider)
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 7001 %s\n", king.ID, far.ID))
	if sc.World.Player(far.ID) != wild.ID || sc.World.ArtifactOf(7001).Uses != 3 {
		t.Fatal("crown worked on a distant beast or spent a charge")
	}

	wrong := beast(6001, here.ID, sim.ItemWood)
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 7001 %s\n", king.ID, wrong.ID))
	if sc.World.Player(wrong.ID) != wild.ID || sc.World.ArtifactOf(7001).Uses != 2 {
		t.Fatal("crown took a beast of the wrong kind, or kept its charge")
	}

	near := beast(6002, here.ID, sim.ItemRatspider)
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 7001 %s\n", king.ID, near.ID))
	if sc.World.Player(near.ID) != pl.ID || near.Char.BreakPoint != 0 {
		t.Fatalf("crown did not take the beast: lord %s", sc.World.Player(near.ID))
	}
	if sc.World.ArtifactOf(7001).Uses != 1 {
		t.Fatal("crown did not spend a charge")
	}
}

// A piece of the Staff of the Sun lets a magician sense the other pieces in
// his region; a noble without aura or piety senses nothing
// (olympia/use.c:v_use_special_staff).
func TestSpecialStaff(t *testing.T) {
	sc, here, there, pl := artifactWorld(t, 75, 76)
	mage := sc.AddNoble(5000, pl.ID, here.ID, "Mage")
	mage.Char.Magic = &model.CharMagic{Magician: true, CurAura: 5, MaxAura: 10}
	plain := sc.AddNoble(5001, pl.ID, here.ID, "Plain")
	holder := sc.AddNoble(5002, pl.ID, there.ID, "Holder")
	piece := func(owner id.EntityID) id.EntityID {
		p, err := sc.World.CreateUniqueItem(owner, model.SubSpecialStaff, "Staff piece")
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	mp, pp := piece(mage.ID), piece(plain.ID)
	piece(holder.ID)
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse %s\n", mage.ID, mp),
		fmt.Sprintf("unit %s\nuse %s\n", plain.ID, pp))
	ev := findEvent(sc, mage.ID, "staff_sensed")
	if ev == nil {
		t.Fatal("magician sensed no other piece")
	}
	if findEvent(sc, plain.ID, "staff_sensed") != nil || findEvent(sc, plain.ID, "use_item_nothing") == nil {
		t.Fatal("noble without aura sensed the staff")
	}
}

// Using an Elfstone (ArtProtFaery) spends a charge and attempts to summon a
// closed Faery hill; when no closed hill exists, it fizzles and burns 1 charge.
func TestElfstoneUseSpendsCharge(t *testing.T) {
	sc, here, _, pl := artifactWorld(t, 77, 78)
	elf := sc.AddNoble(5000, pl.ID, here.ID, "Elf friend")
	addArtifact(t, sc, 7001, elf.ID, model.Artifact{Type: model.ArtProtFaery, Uses: 3})
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 7001\n", elf.ID))
	if findEvent(sc, elf.ID, "faery_stone_fizzles") == nil || sc.World.ArtifactOf(7001).Uses != 2 {
		t.Fatalf("expected faery_stone_fizzles and uses=2, got uses=%d", sc.World.ArtifactOf(7001).Uses)
	}
}

// Random artifacts made through the skills package are deterministic for
// a seed.
func TestCreateRandomArtifactDeterministic(t *testing.T) {
	draw := func() []model.Artifact {
		sc, here, _, pl := artifactWorld(t, 79, 80)
		n := sc.AddNoble(5000, pl.ID, here.ID, "Finder")
		var out []model.Artifact
		for range 100 {
			a, err := skills.CreateRandomArtifact(sc.Engine, n.ID)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, *a.Item.Artifact)
		}
		assertWorldValid(t, sc.World)
		return out
	}
	a, b := draw(), draw()
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("draw %d differs: %+v vs %+v", i, a[i], b[i])
		}
	}
}
