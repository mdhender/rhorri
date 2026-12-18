// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/mapgen"
	"rhorri/internal/model"
	"rhorri/internal/npc"
	"rhorri/internal/report"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

// phase6Actors names the entities the Phase 6 scenario checks between turns.
// Each feature has its own province, so one feature's effects do not reach
// another's actors.
type phase6Actors struct {
	p1, p2 *model.Entity

	// USE dispatch, bridged Phase 4 commands, and experience.
	wright *model.Entity
	gull   *model.Entity

	// Non-magic skills.
	broker, spy, mark, demagogue, breeder, alchemist, champion *model.Entity
	bazaar                                                     *model.Entity

	// Magic schools.
	mage, gatemage, front, evoker, elite, duelist, warlord *model.Entity
	dest, stormSea                                         *model.Entity
	stormPriest, sailor, seeker                            *model.Entity
	necro                                                  *model.Entity
	flier, elfFriend                                       *model.Entity
	stone, hill                                            id.EntityID

	// Religion and deity prayers.
	devout, resurrector, body, setter, trooper *model.Entity
	temple, peaks                              *model.Entity

	// Artifacts.
	sage, jeweler, smith *model.Entity
	caves                []id.EntityID
}

const wovenBaskets id.EntityID = 94

func phase6Register(e *sim.Engine) {
	combat.Register(e)
	skills.Register(e)
	npc.Register(e)
}

// gridProvince adds the province at row r, column c of the 10x10 map.
func gridProvince(t *testing.T, sc *simtest.Scenario, region id.EntityID, r, c int, sk model.Subkind, name string) *model.Entity {
	t.Helper()
	pid, err := world.RCToProvince(r, c)
	if err != nil {
		t.Fatal(err)
	}
	p := sc.AddProvince(pid, sk, name)
	if err := sc.World.SetWhere(p.ID, region); err != nil {
		t.Fatal(err)
	}
	return p
}

func buildPhase6Scenario(t *testing.T) (*simtest.Scenario, phase6Actors) {
	t.Helper()
	sc := simtest.New(t, 2026, 6006, phase6Register)
	w := sc.World
	w.System.MapWidth, w.System.MapHeight = 10, 10
	w.System.PietyLimit, w.System.HeadPriestPietyLimit = 3, 5
	w.System.NumBooks = 3
	w.System.SeedHasRun = true // seed lairs on the first turn
	// The first turn is the earliest month a nation can qualify to win.
	w.System.Clock.Turn = world.NationMinTurns - 1

	for _, nid := range []id.EntityID{900, 901} {
		src := w.Catalog.Nation(nid)
		nat := *src.Nation
		if err := w.Add(&model.Entity{ID: nid, Kind: model.KindNation, Name: src.Name, Nation: &nat}); err != nil {
			t.Fatal(err)
		}
	}

	// Fill the map so the Cloudlands can drift over it. Named provinces
	// below replace the filler at their coordinates.
	mainland := addRegion(sc, 50000, "Mainland")
	named := map[[2]int]bool{}
	for _, rc := range [][2]int{
		{0, 0}, {0, 2}, {0, 4}, {0, 6}, {0, 8}, {1, 0}, {1, 2}, {1, 4}, {1, 6}, {1, 8},
		{2, 0}, {2, 2}, {2, 4}, {2, 5}, {2, 8}, {3, 3}, {3, 6}, {4, 0}, {4, 2}, {4, 3},
		{5, 0}, {6, 0},
	} {
		named[rc] = true
	}
	for r := range 10 {
		for c := range 10 {
			if named[[2]int{r, c}] {
				continue
			}
			sk, name := model.SubPlain, fmt.Sprintf("Plain %d,%d", r, c)
			if (r+c)%4 == 0 {
				sk, name = model.SubMountain, fmt.Sprintf("Peak %d,%d", r, c)
			}
			gridProvince(t, sc, mainland.ID, r, c, sk, name)
		}
	}

	var a phase6Actors
	a.p1 = sc.AddPlayer(500, "House Aurelia", 10)
	a.p1.Player.Nation = 900
	a.p2 = sc.AddPlayer(501, "Iron Brotherhood", 10)
	a.p2.Player.Nation = 901
	p1, p2 := a.p1.ID, a.p2.ID

	// USE 1005 runs the Phase 4 ADD-SAILS command.
	harbor := gridProvince(t, sc, mainland.ID, 0, 0, model.SubPlain, "Harbor")
	a.gull = sc.AddShip(20000, model.SubShip, "Gull", harbor.ID, 0)
	a.gull.Subloc.Ship.Hulls, a.gull.Subloc.Ship.Sails = 4, 0
	a.wright = sc.AddNoble(5000, p1, a.gull.ID, "Shipwright")
	sc.Teach(a.wright.ID, skills.SkillShipcraft).Teach(a.wright.ID, sim.SkillAddSails)
	sc.Give(a.wright.ID, sim.ItemWorker, 10).Give(a.wright.ID, sim.ItemWood, 20).Give(a.wright.ID, sim.ItemGold, 1000)

	// Trade guild: market demand and supply; the city also sells books.
	market := gridProvince(t, sc, mainland.ID, 0, 2, model.SubPlain, "Market")
	a.bazaar = sc.AddSubloc(20001, model.SubCity, "Bazaar", market.ID)
	a.bazaar.Trades = []model.Trade{
		{Kind: model.TradeProduce, Item: wovenBaskets, Qty: 160, Cost: 100},
		{Kind: model.TradeSell, Item: wovenBaskets, Qty: 40, Cost: 100},
	}
	if err := w.Add(&model.Entity{ID: wovenBaskets, Kind: model.KindItem, Name: "woven baskets",
		Item: &model.Item{BasePrice: 100, TradeGood: 160, Weight: 1}}); err != nil {
		t.Fatal(err)
	}
	a.broker = sc.AddNoble(5001, p1, a.bazaar.ID, "Broker")
	sc.Teach(a.broker.ID, skills.SkillTrading).
		Teach(a.broker.ID, skills.SkillIncreaseDemand).
		Teach(a.broker.ID, skills.SkillIncreaseSupply)

	// Stealth: spy on a rival's inventory.
	vale := gridProvince(t, sc, mainland.ID, 0, 4, model.SubPlain, "Vale")
	a.spy = sc.AddNoble(5002, p1, vale.ID, "Spy")
	sc.Teach(a.spy.ID, skills.SkillStealth).Teach(a.spy.ID, skills.SkillSpyInv)
	a.mark = sc.AddNoble(5100, p2, vale.ID, "Mark")
	sc.Give(a.mark.ID, sim.ItemGold, 350)

	// Persuasion: raise a mob, then rally it.
	shire := gridProvince(t, sc, mainland.ID, 0, 6, model.SubPlain, "Shire")
	sc.Give(shire.ID, sim.ItemPeasant, 200).Give(shire.ID, skills.ItemMobCookie, 1)
	sc.AddSubloc(20002, model.SubInn, "Pub", shire.ID)
	a.demagogue = sc.AddNoble(5003, p1, shire.ID, "Demagogue")
	sc.Teach(a.demagogue.ID, skills.SkillPersuasion).
		Teach(a.demagogue.ID, skills.SkillRaiseMob).
		Teach(a.demagogue.ID, skills.SkillRallyMob)

	// Beastmastery: breed oxen.
	pasture := gridProvince(t, sc, mainland.ID, 0, 8, model.SubPlain, "Pasture")
	a.breeder = sc.AddNoble(5004, p1, pasture.ID, "Herder")
	sc.Teach(a.breeder.ID, skills.SkillDol).Teach(a.breeder.ID, skills.SkillBreedBeasts)
	a.breeder.Char.Religion = &model.CharReligion{}
	sc.Give(a.breeder.ID, skills.ItemOx, 2)

	// Alchemy: brew a healing potion, then a death potion.
	alembic := gridProvince(t, sc, mainland.ID, 1, 0, model.SubPlain, "Alembic")
	a.alchemist = sc.AddNoble(5005, p1, alembic.ID, "Brewmaster")
	sc.Teach(a.alchemist.ID, skills.SkillAlchemy).
		Teach(a.alchemist.ID, skills.SkillBrewHeal).
		Teach(a.alchemist.ID, skills.SkillBrewDeath)
	sc.Give(a.alchemist.ID, 65, 1).Give(a.alchemist.ID, 64, 1) // avinia leaf, lana bark

	// Hero and combat training.
	yard := gridProvince(t, sc, mainland.ID, 1, 2, model.SubPlain, "Training Ground")
	a.champion = sc.AddNoble(5006, p1, yard.ID, "Champion")
	sc.Teach(a.champion.ID, skills.SkillCombat).
		Teach(a.champion.ID, skills.SkillFightToDeath).
		Teach(a.champion.ID, skills.SkillHeroism).
		Teach(a.champion.ID, skills.SkillSwordplay2).
		Teach(a.champion.ID, skills.SkillDefense2).
		Teach(a.champion.ID, skills.SkillAttackTactics).
		Teach(a.champion.ID, skills.SkillDefenseTactics)
	a.champion.Char.Attack, a.champion.Char.Defense = 80, 80

	// Meditation alone in a tower.
	still := gridProvince(t, sc, mainland.ID, 1, 4, model.SubPlain, "Stillwater")
	tower := sc.AddSubloc(20003, model.SubTower, "Mage Tower", still.ID)
	a.mage = addMage(sc, 5007, p1, tower.ID, "Meditator", 1, 20)
	sc.Teach(a.mage.ID, skills.SkillMeditate)

	// Gatecraft and scrying.
	origin := gridProvince(t, sc, mainland.ID, 1, 6, model.SubPlain, "Origin")
	a.dest = gridProvince(t, sc, mainland.ID, 1, 8, model.SubPlain, "Dest")
	circle := sc.AddSubloc(20004, model.SubStoneCir, "Stone Circle", origin.ID)
	if _, err := w.CreateGate(circle.ID, a.dest.ID, 0); err != nil {
		t.Fatal(err)
	}
	a.gatemage = addScryGateMage(sc, 5008, p1, origin.ID, "Keeper", 40)

	// A PhaseSpecial combat spell: a lightning bolt cast from the rear.
	field := gridProvince(t, sc, mainland.ID, 2, 0, model.SubPlain, "Battlefield")
	a.front = sc.AddNoble(5009, p1, field.ID, "Shield")
	sc.Give(a.front.ID, combat.ItemSoldier, 15)
	a.evoker = addMage(sc, 5010, p1, field.ID, "Evoker", 30, 30)
	sc.Teach(a.evoker.ID, skills.SkillLightningBolt)
	a.elite = sc.AddNoble(5101, p2, field.ID, "Elite Lead")
	sc.Give(a.elite.ID, combat.ItemEliteGuard, 20)

	// SurviveFatal: a noble who knows it lives through a lethal battle.
	duel := gridProvince(t, sc, mainland.ID, 2, 2, model.SubPlain, "Dueling Field")
	a.duelist = sc.AddNoble(5011, p1, duel.ID, "Duelist")
	sc.Teach(a.duelist.ID, combat.SkillSurviveFatal)
	a.duelist.Char.Health = 1
	a.warlord = sc.AddNoble(5102, p2, duel.ID, "Warlord")
	sc.Give(a.warlord.ID, combat.ItemSoldier, 40)

	// Weather: an Eres priest summons rain at sea; a ship sails into it.
	narrow := gridProvince(t, sc, mainland.ID, 2, 4, model.SubOcean, "Narrow Sea")
	a.stormSea = gridProvince(t, sc, mainland.ID, 2, 5, model.SubOcean, "Storm Sea")
	sc.LinkProvinces(narrow.ID, a.stormSea.ID, model.DirEast)
	tempest := sc.AddShip(20005, model.SubShip, "Tempest", a.stormSea.ID, 10)
	a.stormPriest = addEresPriest(t, sc, 5012, p1, tempest.ID, "Stormcaller", 30, 5)
	a.seeker = sc.AddShip(20006, model.SubShip, "Seeker", narrow.ID, 10)
	a.sailor = sc.AddNoble(5013, p1, a.seeker.ID, "Captain")
	sc.Give(a.sailor.ID, sim.ItemSailor, 10)

	// Artifacts: identify, a power jewel, and forging a combat artifact.
	sanctum := gridProvince(t, sc, mainland.ID, 2, 8, model.SubPlain, "Sanctum")
	a.sage = sc.AddNoble(5014, p1, sanctum.ID, "Sage")
	addArtifact(t, sc, 7001, a.sage.ID, model.Artifact{Type: model.ArtBargain, Param1: 20})
	a.jeweler = sc.AddNoble(5015, p1, sanctum.ID, "Jeweler")
	a.jeweler.Char.Magic = &model.CharMagic{Magician: true, CurAura: 1, MaxAura: 30}
	addArtifact(t, sc, 7002, a.jeweler.ID, model.Artifact{Type: model.ArtPower, Param1: 10, Uses: 2})
	a.smith = artMage(sc, 5016, p1, sanctum.ID, 30, 30, 3134)
	sc.Give(a.smith.ID, sim.ItemGold, 600).Give(a.smith.ID, sim.ItemMithril, 2)

	// Cloudlands: fly up from Mt. Olympus.
	olympus := gridProvince(t, sc, mainland.ID, 3, 3, model.SubMountain, "Mt. Olympus")
	a.flier = sc.AddNoble(5017, p1, olympus.ID, "Flier")
	sc.Give(a.flier.ID, 54, 1) // winged horse

	// Faery: an Elfstone summons a hill in the wilderness.
	wildwood := gridProvince(t, sc, mainland.ID, 3, 6, model.SubForest, "Wildwood")
	a.elfFriend = sc.AddNoble(5018, p1, wildwood.ID, "Elf Friend")
	a.stone = giveArtifact(t, sc, a.elfFriend.ID, model.Artifact{Type: model.ArtProtFaery, Uses: 4})

	// Religion: prayer, holy symbol, temple income, and resurrection.
	holy := gridProvince(t, sc, mainland.ID, 4, 0, model.SubPlain, "Holy Plain")
	sc.Give(holy.ID, sim.ItemPeasant, 1000)
	a.temple = sc.AddSubloc(20007, model.SubTemple, "Shrine", holy.ID)
	a.temple.Subloc.Guild = churchOfDol
	a.devout = addPriest(sc, 5019, p1, a.temple.ID, 5, skills.SkillPrayB, skills.SkillCreateHolyB)
	sc.Give(a.devout.ID, sim.ItemGold, 150)
	a.resurrector = addPriest(sc, 5020, p1, a.temple.ID, 12, skills.SkillResurrectB)
	addHolySymbol(sc, 7000, a.resurrector.ID)
	sc.Give(a.resurrector.ID, beastnip, 1)
	a.body = addDeadBody(sc, 6000, a.resurrector.ID, p1, "Lost Follower")
	a.body.Char.Religion = &model.CharReligion{Priest: a.resurrector.ID}
	a.resurrector.Char.Religion.Followers = []id.EntityID{a.body.ID}

	// Deity trap: a boulder trap in Anteus's mountains.
	lowland := gridProvince(t, sc, mainland.ID, 4, 2, model.SubPlain, "Lowland")
	a.peaks = gridProvince(t, sc, mainland.ID, 4, 3, model.SubMountain, "Peaks")
	sc.LinkProvinces(lowland.ID, a.peaks.ID, model.DirEast)
	a.setter = deityPriest(t, sc, 5021, p1, a.peaks.ID, churchAnteus, 2137)
	a.trooper = sc.AddNoble(5022, p1, lowland.ID, "Trooper")
	sc.Give(a.trooper.ID, sim.ItemSoldier, 20).Give(a.trooper.ID, sim.ItemGold, 500)

	// Necromancy: summon a demon lord in a graveyard and renew its bond.
	waste := gridProvince(t, sc, mainland.ID, 5, 0, model.SubPlain, "Wasteland")
	grave := sc.AddSubloc(20008, model.SubGraveyard, "Crypt", waste.ID)
	sc.Give(grave.ID, skills.ItemUndeadCookie, 1)
	a.necro = addNecro(sc, 5023, p1, grave.ID, "Summoner", 25, 25)
	sc.Teach(a.necro.ID, skills.SkillUndeadLord).Teach(a.necro.ID, skills.SkillRenewUndead)

	// Unguarded caves become lairs with treasure on the first turn.
	hills := gridProvince(t, sc, mainland.ID, 6, 0, model.SubPlain, "Wild Hills")
	for i := range 6 {
		a.caves = append(a.caves, sc.AddSubloc(id.EntityID(20009+i), model.SubCave, "Cave", hills.ID).ID)
	}

	if err := mapgen.SeedWeatherCookies(w); err != nil {
		t.Fatal(err)
	}
	if err := mapgen.CreateFaery(w); err != nil {
		t.Fatal(err)
	}
	if err := mapgen.CreateCloudlands(w); err != nil {
		t.Fatal(err)
	}
	// Close every Faery hill so the Elfstone summons the first of them.
	faeryHills := w.BySubkind(model.SubFaeryHill)
	if len(faeryHills) == 0 {
		t.Fatal("CreateFaery made no Faery hill")
	}
	for _, h := range faeryHills {
		sim.CloseFaeryHill(sc.Engine, h.ID)
	}
	a.hill = faeryHills[0].ID

	assertWorldClean(t, w)
	return sc, a
}

func phase6Turn1Orders(sc *simtest.Scenario, a phase6Actors) {
	submitAll(sc, a.p1.ID,
		unitOrders(a.wright.ID, "use 1005", "use 1005"),
		unitOrders(a.broker.ID, fmt.Sprintf("use 1802 %d", wovenBaskets)),
		unitOrders(a.spy.ID, fmt.Sprintf("use 1202 %s", a.mark.ID)),
		unitOrders(a.demagogue.ID, "raise"),
		unitOrders(a.breeder.ID, "use 2233 76 76"),
		unitOrders(a.alchemist.ID, "use 1501"),
		unitOrders(a.champion.ID, "use 1102 25", "use 3401", "use 1131"),
		unitOrders(a.mage.ID, "use 2801"),
		unitOrders(a.gatemage.ID, "use 3001"),
		unitOrders(a.evoker.ID, "behind 2", "use 2840 2", fmt.Sprintf("stack %s", a.front.ID)),
		unitOrders(a.front.ID, "wait time 1", fmt.Sprintf("attack %s", a.elite.ID)),
		unitOrders(a.stormPriest.ID, "use 2036 3"),
		unitOrders(a.sage.ID, "identify 7001"),
		unitOrders(a.jeweler.ID, "use 7002"),
		unitOrders(a.smith.ID, `use 3134 25 "Sword of Dawn"`),
		unitOrders(a.flier.ID, "fly up"),
		unitOrders(a.elfFriend.ID, fmt.Sprintf("use %s", a.stone.Code()),
			fmt.Sprintf("move %s", a.hill.Code()), "move out"),
		unitOrders(a.devout.ID, "use 3505"),
		unitOrders(a.resurrector.ID, fmt.Sprintf("use 3530 %s", a.body.ID)),
		unitOrders(a.setter.ID, "use 2137"),
		unitOrders(a.necro.ID, "use 3231 6"),
	)
	submitAll(sc, a.p2.ID, unitOrders(a.warlord.ID, fmt.Sprintf("attack %s", a.duelist.ID)))
}

func phase6Turn2Orders(sc *simtest.Scenario, a phase6Actors, mob, demonLord id.EntityID) {
	submitAll(sc, a.p1.ID,
		unitOrders(a.wright.ID, "use 1005"),
		unitOrders(a.broker.ID, fmt.Sprintf("use 1804 %d", wovenBaskets)),
		unitOrders(a.demagogue.ID, fmt.Sprintf("rally %s", mob)),
		unitOrders(a.alchemist.ID, "use 1502"),
		unitOrders(a.champion.ID, "use 3402", "use 1132"),
		unitOrders(a.mage.ID, "use 2801"),
		unitOrders(a.gatemage.ID, fmt.Sprintf("use 2901 %s 1", a.dest.ID.Code())),
		unitOrders(a.sailor.ID, "sail east"),
		unitOrders(a.devout.ID, "use 3503"),
		unitOrders(a.trooper.ID, "move east"),
		unitOrders(a.necro.ID, fmt.Sprintf("use 3232 %s", demonLord)),
	)
}

// phase6Summons finds the mob and demon lord raised on turn 1.
func phase6Summons(t *testing.T, w *world.World) (mob, demonLord id.EntityID) {
	t.Helper()
	for _, ch := range w.ByKind(model.KindChar) {
		switch {
		case ch.Subkind == model.SubDemonLord:
			demonLord = ch.ID
		case w.HasItem(ch.ID, skills.ItemAngryPeasant) > 0:
			mob = ch.ID
		}
	}
	if mob == id.Zero || demonLord == id.Zero {
		t.Fatalf("turn 1 summons: mob=%s demon lord=%s", mob, demonLord)
	}
	return mob, demonLord
}

func hasBookForSale(w *world.World, city *model.Entity) bool {
	for _, tr := range city.Trades {
		if def := w.ItemDef(tr.Item); tr.Kind == model.TradeSell && def != nil && def.Magic != nil && len(def.Magic.MayStudy) > 0 {
			return true
		}
	}
	return false
}

// checkPhase6Turn1 verifies that every feature acted on turn 1.
func checkPhase6Turn1(t *testing.T, sc *simtest.Scenario, a phase6Actors) {
	t.Helper()
	w := sc.World
	if got := a.gull.Subloc.Ship.Sails; got != 2 {
		t.Errorf("sails = %d, want 2 after two USE 1005", got)
	}
	if got := experience(sc, a.wright.ID, sim.SkillAddSails); got != 1 {
		t.Errorf("add sails experience = %d, want 1", got)
	}
	if len(events(sc, a.broker.ID, "demand_increased")) != 1 {
		t.Errorf("broker did not raise demand")
	}
	if len(events(sc, a.spy.ID, "spy_inv")) != 1 {
		t.Errorf("spy learned nothing: %v", eventCodes(sc, a.spy.ID))
	}
	if len(events(sc, a.demagogue.ID, "raise_mob")) != 1 {
		t.Errorf("no mob raised")
	}
	if got := w.HasItem(a.breeder.ID, skills.ItemOx); got != 3 {
		t.Errorf("oxen = %d, want 3", got)
	}
	if findBrewedPotion(w, a.alchemist.ID, skills.UseKeyHealPotion) == id.Zero {
		t.Errorf("no healing potion brewed")
	}
	if a.champion.Char.BreakPoint != 25 || a.champion.Char.Attack != 81 {
		t.Errorf("champion break=%d attack=%d, want 25 and 81", a.champion.Char.BreakPoint, a.champion.Char.Attack)
	}
	if got := experience(sc, a.champion.ID, skills.SkillAttackTactics); got != 1 {
		t.Errorf("attack tactics experience = %d, want 1", got)
	}
	if len(events(sc, a.mage.ID, "meditate_done")) != 1 {
		t.Errorf("mage did not meditate: %v", eventCodes(sc, a.mage.ID))
	}
	if len(events(sc, a.gatemage.ID, "detect_gates_province")) != 1 {
		t.Errorf("gate not detected: %v", eventCodes(sc, a.gatemage.ID))
	}
	if n := countCombatSpells(w, skills.SkillLightningBolt); n == 0 {
		t.Errorf("no lightning bolt cast in battle")
	}
	if a.duelist.Kind != model.KindChar || w.HasSkill(a.duelist.ID, combat.SkillSurviveFatal) == model.SkillKnown {
		t.Errorf("duelist kind=%s: SurviveFatal did not save him once", a.duelist.Kind)
	}
	if w.WeatherHere(a.stormSea.ID, model.SubRain) == 0 {
		t.Errorf("no rain over the Storm Sea")
	}
	if findEvent(sc, a.sage.ID, "identify_done") == nil {
		t.Errorf("artifact not identified")
	}
	if findEvent(sc, a.jeweler.ID, "power_jewel_aura") == nil {
		t.Errorf("power jewel gave no aura")
	}
	if len(heldArtifacts(sc, a.smith.ID)) != 1 {
		t.Errorf("smith artifacts = %v, want the forged sword", heldArtifacts(sc, a.smith.ID))
	}
	if w.Region(a.flier.ID) != w.System.CloudRegion {
		t.Errorf("flier region = %s, want the Cloudlands", w.Region(a.flier.ID))
	}
	if len(events(sc, a.elfFriend.ID, "faery_hill_summoned")) != 1 || w.Region(a.elfFriend.ID) != w.System.FaeryRegion {
		t.Errorf("elf friend did not reach Faery: region %s, events %v", w.Region(a.elfFriend.ID), eventCodes(sc, a.elfFriend.ID))
	}
	if a.devout.Char.Religion.Piety < 7 {
		t.Errorf("devout piety = %d, want at least 7", a.devout.Char.Religion.Piety)
	}
	if len(events(sc, a.devout.ID, "temple_income")) != 1 {
		t.Errorf("no temple income: %v", eventCodes(sc, a.devout.ID))
	}
	if a.body.Kind != model.KindChar || w.StackParent(a.body.ID) != a.resurrector.ID {
		t.Errorf("follower not resurrected: kind %s", a.body.Kind)
	}
	if w.GetEffect(a.peaks.ID, model.EffectReligionTrap, int(churchAnteus)) == 0 {
		t.Errorf("boulder trap not set")
	}
	// Treasure is anything a lair monster carries beyond its own beasts.
	monsters := lairMonsters(w, a.caves)
	if len(monsters) != len(a.caves) {
		t.Errorf("lair monsters = %v, want one per cave", monsters)
	}
	treasure := 0
	for _, m := range monsters {
		e, _ := w.Get(m)
		for _, it := range e.Items {
			if it.Item != e.Char.UnitItem {
				treasure++
			}
		}
		treasure += len(e.Here)
	}
	if treasure == 0 {
		t.Errorf("no lair monster carries treasure")
	}
	if nat := w.NationDef(900); nat.Win != 1 {
		t.Errorf("Imperial win count = %d, want 1", nat.Win)
	}
}

// checkPhase6Turn2 verifies the turn 2 follow-ups.
func checkPhase6Turn2(t *testing.T, sc *simtest.Scenario, a phase6Actors, mob, demonLord id.EntityID) {
	t.Helper()
	w := sc.World
	if got := experience(sc, a.wright.ID, sim.SkillAddSails); got != 2 {
		t.Errorf("add sails experience = %d, want 2", got)
	}
	if len(events(sc, a.broker.ID, "supply_increased")) != 1 {
		t.Errorf("broker did not raise supply")
	}
	if w.StackParent(mob) != a.demagogue.ID {
		t.Errorf("mob not rallied")
	}
	if len(events(sc, a.mage.ID, "meditate_done")) != 1 {
		t.Errorf("mage did not meditate again: %v", eventCodes(sc, a.mage.ID))
	}
	if findBrewedPotion(w, a.alchemist.ID, skills.UseKeyDeathPotion) == id.Zero {
		t.Errorf("no death potion brewed")
	}
	if a.champion.Char.Defense != 81 {
		t.Errorf("champion defense = %d, want 81", a.champion.Char.Defense)
	}
	if len(events(sc, a.gatemage.ID, "scry_region")) != 1 {
		t.Errorf("scry failed: %v", eventCodes(sc, a.gatemage.ID))
	}
	if w.Subloc(a.seeker.ID) != a.stormSea.ID {
		t.Errorf("Seeker at %s, want the Storm Sea", w.Subloc(a.seeker.ID))
	}
	if len(events(sc, a.devout.ID, "holy_symbol_created")) != 1 {
		t.Errorf("no holy symbol created: %v", eventCodes(sc, a.devout.ID))
	}
	if len(events(sc, a.trooper.ID, "trap_attack")) != 1 {
		t.Errorf("boulder trap did not spring: %v", eventCodes(sc, a.trooper.ID))
	}
	if len(events(sc, a.necro.ID, "renew_undead_done")) != 1 {
		t.Errorf("demon lord %s bond not renewed: %v", demonLord, eventCodes(sc, a.necro.ID))
	}
	if !hasBookForSale(w, a.bazaar) {
		t.Errorf("no book of instruction offered in the market")
	}
	var wins int
	for _, ev := range w.Events {
		if ev.Code == "nation_win" && ev.Actor == 900 {
			wins++
		}
	}
	if wins != 1 {
		t.Errorf("nation_win events for the Imperial Empire = %d, want 1", wins)
	}
	// The guards train or breed in their caves (npc.c:auto_subloc).
	if !slices.ContainsFunc(lairMonsters(w, a.caves), func(m id.EntityID) bool {
		return len(events(sc, m, "skill_learned")) > 0 || len(events(sc, m, "npc_bred")) > 0
	}) {
		t.Error("no lair guard learned a skill or bred on the second turn")
	}
	// The Hunts created at month end train their leaders while the archers
	// wait in the stack (npc.c:auto_elf).
	fp, ok := w.Get(w.System.FaeryPlayer)
	if !ok || !slices.ContainsFunc(fp.Player.Units, func(archer id.EntityID) bool {
		leader := w.StackParent(archer)
		return leader != id.Zero && len(events(sc, leader, "study_progress")) > 0 && len(events(sc, archer, "wait_done")) > 0
	}) {
		t.Error("Faery Hunts did not train and wait on the second turn")
	}
}

func eventCodes(sc *simtest.Scenario, who id.EntityID) []string {
	var out []string
	for _, ev := range sc.World.Events {
		if ev.Turn == sc.World.System.Clock.Turn && ev.Actor == who {
			out = append(out, ev.Code)
		}
	}
	return out
}

func countCombatSpells(w *world.World, sk id.EntityID) int {
	n := 0
	for _, ev := range w.Events {
		if ev.Category == model.EventCombat && ev.Code == "combat_spell" && ev.Data["skill"] == sk.Code() {
			n++
		}
	}
	return n
}

// The Phase 6 subsystems work together over two turns, and saving and
// reloading between the turns changes nothing: the store and every player's
// report match a run that never left memory. world.Check passes after every
// turn (simtest.RunTurn checks it).
func TestPhase6MultiTurnScenarioAndSaveReloadDeterminism(t *testing.T) {
	// Run A: two turns in memory.
	scA, actA := buildPhase6Scenario(t)
	phase6Turn1Orders(scA, actA)
	scA.RunTurn()
	checkPhase6Turn1(t, scA, actA)
	mobA, dlA := phase6Summons(t, scA.World)
	phase6Turn2Orders(scA, actA, mobA, dlA)
	scA.RunTurn()
	checkPhase6Turn2(t, scA, actA, mobA, dlA)

	// Run B: turn 1, save, reload, turn 2.
	scB, actB := buildPhase6Scenario(t)
	phase6Turn1Orders(scB, actB)
	scB.RunTurn()
	mid := filepath.Join(t.TempDir(), "mid")
	if err := store.Save(mid, scB.World); err != nil {
		t.Fatalf("save mid: %v", err)
	}
	reloaded, err := store.Load(mid)
	if err != nil {
		t.Fatalf("load mid: %v", err)
	}
	scB2 := simtest.FromWorld(t, reloaded, phase6Register)
	mobB, dlB := phase6Summons(t, reloaded)
	phase6Turn2Orders(scB2, actB, mobB, dlB)
	scB2.RunTurn()

	turn := scA.World.System.Clock.Turn
	for _, pl := range []id.EntityID{actA.p1.ID, actA.p2.ID} {
		repA, err := report.RenderPlayerReport(scA.World, pl, turn)
		if err != nil {
			t.Fatalf("report A %s: %v", pl, err)
		}
		repB, err := report.RenderPlayerReport(reloaded, pl, turn)
		if err != nil {
			t.Fatalf("report B %s: %v", pl, err)
		}
		if repA != repB {
			t.Errorf("player %s turn %d report differs after save/reload", pl, turn)
		}
	}

	dirA := filepath.Join(t.TempDir(), "continuous")
	dirB := filepath.Join(t.TempDir(), "reloaded")
	if err := store.Save(dirA, scA.World); err != nil {
		t.Fatalf("save A: %v", err)
	}
	if err := store.Save(dirB, reloaded); err != nil {
		t.Fatalf("save B: %v", err)
	}
	compareStoreDirs(t, dirA, dirB)
}

func compareStoreDirs(t *testing.T, dirA, dirB string) {
	t.Helper()
	entriesA, err := os.ReadDir(dirA)
	if err != nil {
		t.Fatal(err)
	}
	entriesB, err := os.ReadDir(dirB)
	if err != nil {
		t.Fatal(err)
	}
	if len(entriesA) != len(entriesB) {
		t.Fatalf("store file count: %d vs %d", len(entriesA), len(entriesB))
	}
	for i := range entriesA {
		name := entriesA[i].Name()
		if entriesB[i].Name() != name {
			t.Fatalf("store file name: %s vs %s", name, entriesB[i].Name())
		}
		bA, err := os.ReadFile(filepath.Join(dirA, name))
		if err != nil {
			t.Fatal(err)
		}
		bB, err := os.ReadFile(filepath.Join(dirB, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bA, bB) {
			t.Errorf("store file %s differs between continuous and save/reload runs", name)
		}
	}
}
