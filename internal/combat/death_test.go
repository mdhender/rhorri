// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat_test

import (
	"fmt"
	"slices"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

func TestNobleDeathDeadBodyRotAndPriestFollowerRegression(t *testing.T) {
	// Regression test for INTENT fix: olympia/kill.c:remove_follower() zeroes
	// religion.priest before removing the dead follower from the priest's list.
	sc := simtest.New(t, 901, 902, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Gravefield")
	p1 := sc.AddPlayer(500, "Faithful", 5)

	priest := sc.AddNoble(5000, p1.ID, prov.ID, "High Priest")
	priest.Char.Religion = &model.CharReligion{Followers: []id.EntityID{id.EntityID(5001)}}
	acolyte := sc.AddNoble(5001, p1.ID, prov.ID, "Acolyte")
	acolyte.Char.Religion = &model.CharReligion{Priest: priest.ID}
	sc.Give(acolyte.ID, sim.ItemGold, 100)

	// Kill acolyte via `die` command -> becomes SubDeadBody at prov with DeathTime.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\ndie\nend\n", p1.ID, acolyte.ID))
	sc.RunTurn()

	body, ok := sc.World.Get(acolyte.ID)
	if !ok || body.Kind != model.KindItem || body.Subkind != model.SubDeadBody {
		t.Fatalf("expected acolyte to become KindItem/SubDeadBody, got %+v", body)
	}
	if body.Char == nil || body.Char.DeathTime == nil || body.Char.DeathTime.Turn != 1 {
		t.Fatalf("expected DeathTime.Turn=1, got %+v", body.Char)
	}
	if sc.World.HasItem(prov.ID, acolyte.ID) != 1 {
		t.Fatalf("expected dead body item to be dropped in province")
	}
	if sc.World.HasItem(prov.ID, sim.ItemGold) < 100 {
		t.Fatalf("expected dead noble's gold to drop in province")
	}
	if slices.Contains(p1.Player.Units, acolyte.ID) {
		t.Fatalf("dead noble should be removed from player units list")
	}

	// Advance past 12 turns -> dead body rots, returns 1 NP, and removes follower link.
	npsBefore := p1.Player.NoblePoints
	sc.World.System.Clock.Turn = 14
	combat.DeadBodyRot(sc.Engine)

	if _, exists := sc.World.Get(acolyte.ID); exists {
		t.Fatalf("expected dead body to decompose after >12 turns")
	}
	if p1.Player.NoblePoints != npsBefore+1 {
		t.Fatalf("expected +1 NP on body decomposition: before=%d, after=%d", npsBefore, p1.Player.NoblePoints)
	}
	if slices.Contains(priest.Char.Religion.Followers, acolyte.ID) {
		t.Fatalf("expected decomposed follower to be removed from priest's Followers list")
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after body rot: %v", diags)
	}
}

func TestHadesLostSoulAndReclaim(t *testing.T) {
	sc := simtest.New(t, 903, 904, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Overworld")
	hadesReg := &model.Entity{
		ID:      id.EntityID(1001),
		Kind:    model.KindLoc,
		Subkind: model.SubRegion,
		Name:    "Hades",
	}
	_ = sc.World.Add(hadesReg)
	hadesPit := &model.Entity{
		ID:      id.EntityID(10001),
		Kind:    model.KindLoc,
		Subkind: model.SubUnder,
		Name:    "Pit of Hades",
		Loc:     &model.Location{},
	}
	_ = sc.World.Add(hadesPit)
	_ = sc.World.SetWhere(hadesPit.ID, hadesReg.ID)
	sc.World.System.HadesRegion = hadesReg.ID
	sc.World.System.HadesPit = hadesPit.ID

	p1 := sc.AddPlayer(500, "NecroPlayer", 5)
	hero := sc.AddNoble(5000, p1.ID, prov.ID, "Fallen Hero")
	rescuer := sc.AddNoble(5001, p1.ID, hadesPit.ID, "Rescuer")

	combat.KillChar(sc.Engine, hero.ID, id.Zero, combat.DeathSoul)

	soul, ok := sc.World.Get(hero.ID)
	if !ok || soul.Kind != model.KindChar || soul.Subkind != model.SubLostSoul {
		t.Fatalf("expected SubLostSoul in Hades, got %+v", soul)
	}
	if sc.World.Subloc(hero.ID) != hadesPit.ID {
		t.Fatalf("lost soul location = %s, want HadesPit %s", sc.World.Subloc(hero.ID), hadesPit.ID)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after DeathSoul: %v", diags)
	}

	// Rescuer reclaims the lost soul in Hades.
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nreclaim %s\nend\n", p1.ID, rescuer.ID, hero.ID))
	sc.RunTurn()

	reformed, ok := sc.World.Get(hero.ID)
	if !ok || reformed.Kind != model.KindChar || reformed.Subkind != model.SubNone {
		t.Fatalf("expected reclaimed noble to be normal KindChar, got %+v", reformed)
	}
	if reformed.Char.Health != 100 || reformed.Char.Lord != p1.ID {
		t.Fatalf("expected reformed noble health=100 and lord=%s, got health=%d lord=%s",
			p1.ID, reformed.Char.Health, reformed.Char.Lord)
	}
}

func TestMineCollapseKillsLowHealthNoble(t *testing.T) {
	sc := simtest.New(t, 905, 906, combat.Register)
	prov := sc.AddProvince(10000, model.SubMountain, "Iron Peak")
	shaft := &model.Entity{
		ID:      id.EntityID(20000),
		Kind:    model.KindLoc,
		Subkind: model.SubMineShaft,
		Name:    "Deep Shaft",
		Loc:     &model.Location{Up: prov.ID},
		Subloc:  &model.Sublocation{HP: 100},
	}
	_ = sc.World.Add(shaft)
	_ = sc.World.SetWhere(shaft.ID, prov.ID)
	prov.Loc.Down = shaft.ID

	p1 := sc.AddPlayer(500, "MinerPlayer", 5)
	miner := sc.AddNoble(5000, p1.ID, shaft.ID, "Doomed Miner")
	miner.Char.Health = 1 // guaranteed fatal on any collapse damage (1..20)

	sc.Engine.CollapseMine(shaft.ID)

	body, ok := sc.World.Get(miner.ID)
	if !ok || body.Kind != model.KindItem || body.Subkind != model.SubDeadBody {
		t.Fatalf("expected miner to die and become SubDeadBody on mine collapse, got %+v", body)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after fatal mine collapse: %v", diags)
	}
}

func TestShipSinkingAtSeaAndBuildingCollapse(t *testing.T) {
	sc := simtest.New(t, 907, 908, combat.Register)
	land := sc.AddProvince(10000, model.SubPlain, "Coast")
	ocean := sc.AddProvince(10001, model.SubOcean, "Deep Sea")
	sc.LinkProvinces(land.ID, ocean.ID, model.DirEast)

	ship := sc.AddShip(20000, model.SubShip, "Doomed Brig", ocean.ID, 5)
	tower := sc.AddSubloc(20001, model.SubTower, "Crumbling Tower", land.ID)
	tower.Subloc.HP = 100
	tower.Subloc.Damage = 95

	p1 := sc.AddPlayer(500, "CaptainPlayer", 5)
	sailor := sc.AddNoble(5000, p1.ID, ship.ID, "Captain")
	guard := sc.AddNoble(5001, p1.ID, tower.ID, "TowerGuard")
	guard.Char.Health = 100

	// Sink ship at sea -> captain drowns, body washes to nearest land, ship removed.
	combat.SinkShip(sc.Engine, ship.ID)
	if _, exists := sc.World.Get(ship.ID); exists {
		t.Fatalf("expected sunk ship to be removed")
	}
	body, ok := sc.World.Get(sailor.ID)
	if !ok || body.Kind != model.KindItem || body.Subkind != model.SubDeadBody {
		t.Fatalf("expected captain to drown and become SubDeadBody, got %+v", body)
	}
	if sc.World.HasItem(land.ID, sailor.ID) != 1 {
		t.Fatalf("expected drowned body to wash ashore on nearest land %s", land.ID)
	}

	// Collapse tower -> guard injured or killed, tower removed.
	combat.BuildingCollapses(sc.Engine, tower.ID)
	if _, exists := sc.World.Get(tower.ID); exists {
		t.Fatalf("expected collapsed tower to be removed")
	}
	if ge, ok := sc.World.Get(guard.ID); ok && ge.Kind == model.KindChar {
		if ge.Char.Health >= 100 {
			t.Fatalf("expected surviving tower occupant to take collapse damage, health=%d", ge.Char.Health)
		}
		if sc.World.Subloc(guard.ID) != land.ID {
			t.Fatalf("expected surviving occupant to be evacuated to %s, got %s", land.ID, sc.World.Subloc(guard.ID))
		}
	}

	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after ship sink & building collapse: %v", diags)
	}
}
