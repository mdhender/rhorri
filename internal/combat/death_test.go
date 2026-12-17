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

func addHadesPlane(sc *simtest.Scenario) *model.Entity {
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
	return hadesPit
}

func TestSurviveFatalHook(t *testing.T) {
	sc := simtest.New(t, 911, 912, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Battlefield")
	p1 := sc.AddPlayer(500, "Heroes", 5)
	p2 := sc.AddPlayer(501, "Rivals", 5)

	hero := sc.AddNoble(5000, p1.ID, prov.ID, "Stalwart")
	sc.Teach(hero.ID, combat.SkillSurviveFatal)
	sc.Give(hero.ID, sim.ItemGold, 250)
	hero.Char.Health = 10
	hero.Char.Sick = true

	// First fatal blow triggers SurviveFatal: forgets 3483, heals to 100, keeps items.
	combat.KillChar(sc.Engine, hero.ID, id.Zero, combat.DeathBody)
	if hero.Kind != model.KindChar || hero.Subkind != model.SubNone {
		t.Fatalf("expected hero to survive as living noble, got kind=%v subkind=%v", hero.Kind, hero.Subkind)
	}
	if hero.Char.Health != 100 || hero.Char.Sick {
		t.Fatalf("expected health=100 sick=false after SurviveFatal, got health=%d sick=%v", hero.Char.Health, hero.Char.Sick)
	}
	if sc.World.HasSkill(hero.ID, combat.SkillSurviveFatal) == model.SkillKnown {
		t.Fatalf("expected SkillSurviveFatal to be forgotten after triggering")
	}
	if sc.World.HasItem(hero.ID, sim.ItemGold) != 250 {
		t.Fatalf("expected surviving hero to keep gold, got %d", sc.World.HasItem(hero.ID, sim.ItemGold))
	}

	// Second fatal blow now kills hero normally.
	combat.KillChar(sc.Engine, hero.ID, id.Zero, combat.DeathBody)
	if hero.Kind != model.KindItem || hero.Subkind != model.SubDeadBody {
		t.Fatalf("expected second fatal blow to kill hero, got kind=%v subkind=%v", hero.Kind, hero.Subkind)
	}

	// DeathNothing bypasses SurviveFatal.
	melted := sc.AddNoble(5001, p1.ID, prov.ID, "Melted")
	sc.Teach(melted.ID, combat.SkillSurviveFatal)
	combat.KillChar(sc.Engine, melted.ID, id.Zero, combat.DeathNothing)
	if _, exists := sc.World.Get(melted.ID); exists {
		t.Fatalf("expected DeathNothing to bypass SurviveFatal and remove entity")
	}

	// Executing a prisoner who knows SurviveFatal lets them survive and escape.
	captor := sc.AddNoble(5002, p2.ID, prov.ID, "Jailer")
	pris := sc.AddNoble(5003, p1.ID, prov.ID, "Escapee")
	sc.Teach(pris.ID, combat.SkillSurviveFatal)
	_ = sc.World.JoinStack(pris.ID, captor.ID)
	pris.Char.Prisoner = true

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nexecute %s\nend\n", p2.ID, captor.ID, pris.ID))
	sc.RunTurn()

	if pris.Kind != model.KindChar || pris.Char.Health != 100 {
		t.Fatalf("expected executed prisoner with SurviveFatal to survive at 100 health, got kind=%v health=%d", pris.Kind, pris.Char.Health)
	}
	if pris.Char.Prisoner || pris.Where != prov.ID {
		t.Fatalf("expected surviving prisoner to escape captivity to %s, got prisoner=%v where=%s", prov.ID, pris.Char.Prisoner, pris.Where)
	}
	if sc.World.HasSkill(pris.ID, combat.SkillSurviveFatal) == model.SkillKnown {
		t.Fatalf("expected prisoner to forget SurviveFatal after surviving execution")
	}

	// Battle lethality also triggers SurviveFatal.
	killer := sc.AddNoble(5004, p2.ID, prov.ID, "Warlord")
	sc.Give(killer.ID, sim.ItemSoldier, 40)
	duelist := sc.AddNoble(5005, p1.ID, prov.ID, "Duelist")
	sc.Teach(duelist.ID, combat.SkillSurviveFatal)
	duelist.Char.Health = 5

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nattack %s\nend\n", p2.ID, killer.ID, duelist.ID))
	sc.RunTurn()

	if duelist.Kind != model.KindChar {
		t.Fatalf("expected duelist with SurviveFatal to survive lethal battle, got kind=%v", duelist.Kind)
	}
	if sc.World.HasSkill(duelist.ID, combat.SkillSurviveFatal) == model.SkillKnown {
		t.Fatalf("expected duelist to forget SurviveFatal after surviving lethal battle")
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after SurviveFatal tests: %v", diags)
	}
}

func TestTranscendDeathHook(t *testing.T) {
	sc := simtest.New(t, 913, 914, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Mortal Plains")
	hadesPit := addHadesPlane(sc)
	p1 := sc.AddPlayer(500, "Necromancers", 5)

	necro := sc.AddNoble(5000, p1.ID, prov.ID, "Lich")
	necro.Char.Magic = &model.CharMagic{Magician: true, CurAura: 12, MaxAura: 15}
	sc.Teach(necro.ID, combat.SkillTranscendDeath)
	sc.Give(necro.ID, sim.ItemGold, 300)
	auraculum, err := sc.World.CreateUniqueItem(necro.ID, model.SubNone, "Black Staff")
	if err != nil {
		t.Fatal(err)
	}
	necro.Char.Magic.Auraculum = auraculum.ID

	// Dying with TranscendDeath recreates the living necromancer in Hades,
	// dropping gold at the death province while retaining the auraculum.
	combat.KillChar(sc.Engine, necro.ID, id.Zero, combat.DeathBody)

	if necro.Kind != model.KindChar || necro.Subkind != model.SubNone {
		t.Fatalf("expected transcending mage to remain KindChar/SubNone, got %v/%v", necro.Kind, necro.Subkind)
	}
	if necro.Char.Health != 100 || necro.Char.Sick {
		t.Fatalf("expected health=100 sick=false in Hades, got health=%d sick=%v", necro.Char.Health, necro.Char.Sick)
	}
	if necro.Char.Magic.CurAura != 0 {
		t.Fatalf("expected CurAura zeroed on transcend death, got %d", necro.Char.Magic.CurAura)
	}
	if sc.World.Subloc(necro.ID) != hadesPit.ID {
		t.Fatalf("expected transcending mage in HadesPit %s, got %s", hadesPit.ID, sc.World.Subloc(necro.ID))
	}
	if sc.World.HasItem(necro.ID, sim.ItemGold) != 0 || sc.World.HasItem(prov.ID, sim.ItemGold) != 300 {
		t.Fatalf("expected gold dropped in %s, mage=%d prov=%d", prov.ID, sc.World.HasItem(necro.ID, sim.ItemGold), sc.World.HasItem(prov.ID, sim.ItemGold))
	}
	if sc.World.HasItem(necro.ID, auraculum.ID) != 1 || auraculum.Item.WhoHas != necro.ID {
		t.Fatalf("expected auraculum to travel with mage to Hades")
	}

	// SurviveFatal takes precedence over TranscendDeath when both are known.
	both := sc.AddNoble(5001, p1.ID, prov.ID, "Undying")
	sc.Teach(both.ID, combat.SkillSurviveFatal)
	sc.Teach(both.ID, combat.SkillTranscendDeath)
	combat.KillChar(sc.Engine, both.ID, id.Zero, combat.DeathBody)
	if sc.World.Subloc(both.ID) != prov.ID {
		t.Fatalf("expected SurviveFatal to keep noble at %s before TranscendDeath, got %s", prov.ID, sc.World.Subloc(both.ID))
	}
	if sc.World.HasSkill(both.ID, combat.SkillSurviveFatal) == model.SkillKnown {
		t.Fatalf("expected SurviveFatal to be consumed first")
	}

	// DeathNothing bypasses TranscendDeath and returns 1 NP.
	npsBefore := p1.Player.NoblePoints
	combat.KillChar(sc.Engine, both.ID, id.Zero, combat.DeathNothing)
	if _, exists := sc.World.Get(both.ID); exists {
		t.Fatalf("expected DeathNothing to bypass TranscendDeath")
	}
	if p1.Player.NoblePoints != npsBefore+1 {
		t.Fatalf("expected +1 NP on DeathNothing, got before=%d after=%d", npsBefore, p1.Player.NoblePoints)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check failed after TranscendDeath tests: %v", diags)
	}
}

// INTENT: doc/r.texi "Restore Life" brings the noble back to life in a
// starting city with no possessions, spending a charge; kill.c:kill_char
// looks for the artifact only after take_unit_items gave it away, so the
// artifact is found first and stays with the noble.
func TestRestoreLifeArtifact(t *testing.T) {
	sc := simtest.New(t, 921, 922, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Battlefield")
	home := sc.AddProvince(10001, model.SubPlain, "Home")
	city := sc.AddSubloc(56000, model.SubCity, "Haven", home.ID)
	city.Subloc.Safe = true
	p1 := sc.AddPlayer(500, "Lucky", 5)
	hero := sc.AddNoble(5000, p1.ID, prov.ID, "Hero")
	sc.Give(hero.ID, sim.ItemGold, 300)
	art, err := sc.World.CreateUniqueItem(hero.ID, model.SubMagicArtifact, "Amulet")
	if err != nil {
		t.Fatal(err)
	}
	art.Item.Artifact = &model.Artifact{Type: model.ArtRestore, Uses: 2}
	hero.Char.Sick = true
	hero.Char.Health = 5

	combat.KillChar(sc.Engine, hero.ID, id.Zero, combat.DeathBody)
	if hero.Kind != model.KindChar || hero.Char.Health != 100 || hero.Char.Sick {
		t.Fatalf("restored hero: kind %v health %d sick %v", hero.Kind, hero.Char.Health, hero.Char.Sick)
	}
	if got := sc.World.Subloc(hero.ID); got != city.ID {
		t.Fatalf("restored hero at %s, want safe haven %s", got, city.ID)
	}
	if sc.World.HasItem(hero.ID, sim.ItemGold) != 0 || sc.World.HasItem(prov.ID, sim.ItemGold) != 300 {
		t.Fatalf("restored hero kept his gold: hero=%d prov=%d", sc.World.HasItem(hero.ID, sim.ItemGold), sc.World.HasItem(prov.ID, sim.ItemGold))
	}
	if sc.World.HasItem(hero.ID, art.ID) != 1 || art.Item.Artifact.Uses != 1 {
		t.Fatalf("artifact after one use: held=%d uses=%d", sc.World.HasItem(hero.ID, art.ID), art.Item.Artifact.Uses)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}

	// The last charge saves him once more, and the artifact vanishes.
	combat.KillChar(sc.Engine, hero.ID, id.Zero, combat.DeathBody)
	if hero.Kind != model.KindChar || sc.World.Subloc(hero.ID) != city.ID {
		t.Fatalf("second restore failed: kind %v at %s", hero.Kind, sc.World.Subloc(hero.ID))
	}
	if _, ok := sc.World.Get(art.ID); ok {
		t.Fatal("artifact survived its last charge")
	}
	sc.RunTurn()

	// Without the artifact he dies.
	combat.KillChar(sc.Engine, hero.ID, id.Zero, combat.DeathBody)
	if hero.Kind == model.KindChar && hero.Subkind == model.SubNone {
		t.Fatal("hero without an artifact did not die")
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}

// A spent Restore Life artifact does nothing, and DeathNothing (removal from
// play) is never undone.
func TestRestoreLifeRefusals(t *testing.T) {
	sc := simtest.New(t, 923, 924, combat.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Battlefield")
	p1 := sc.AddPlayer(500, "Unlucky", 5)
	for i, tc := range []struct {
		uses   int
		status combat.DeathStatus
	}{{0, combat.DeathBody}, {1, combat.DeathNothing}} {
		n := sc.AddNoble(id.EntityID(5000+i), p1.ID, prov.ID, "Doomed")
		art, err := sc.World.CreateUniqueItem(n.ID, model.SubMagicArtifact, "Amulet")
		if err != nil {
			t.Fatal(err)
		}
		art.Item.Artifact = &model.Artifact{Type: model.ArtRestore, Uses: tc.uses}
		combat.KillChar(sc.Engine, n.ID, id.Zero, tc.status)
		if e, ok := sc.World.Get(n.ID); ok && e.Kind == model.KindChar && e.Subkind == model.SubNone {
			t.Fatalf("case %d: noble survived", i)
		}
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}
