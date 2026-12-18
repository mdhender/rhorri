// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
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

func addEresPriest(t *testing.T, sc *simtest.Scenario, eid, plID, locID id.EntityID, name string, pietyVal int, plantQty int) *model.Entity {
	t.Helper()
	p := sc.AddNoble(eid, plID, locID, name)
	sc.Teach(p.ID, skills.SkillBasicReligion).
		Teach(p.ID, skills.SkillEres).
		Teach(p.ID, skills.SkillFierceWind).
		Teach(p.ID, skills.SkillDissipateStorm).
		Teach(p.ID, skills.SkillRenewStorm).
		Teach(p.ID, skills.SkillLightning).
		Teach(p.ID, skills.SkillSeizeStorm).
		Teach(p.ID, skills.SkillDeathFog).
		Teach(p.ID, skills.SkillSummonRain).
		Teach(p.ID, skills.SkillSummonWind).
		Teach(p.ID, skills.SkillSummonFog).
		Teach(p.ID, skills.SkillDirectStorm)
	p.Char.Religion = &model.CharReligion{Piety: pietyVal}
	giveHolySymbol(t, sc, p.ID, skills.SkillEres)
	if plantQty > 0 {
		// Church of Eres holy plant is 295 (see skills.json).
		sc.Give(p.ID, id.EntityID(295), plantQty)
	}
	return p
}

func giveHolySymbol(t *testing.T, sc *simtest.Scenario, who, religion id.EntityID) {
	t.Helper()
	sym, err := sc.World.CreateUniqueItem(who, model.SubHolySymbol, "Holy symbol")
	if err != nil {
		t.Fatalf("CreateUniqueItem holy symbol: %v", err)
	}
	sym.Item.Magic = &model.ItemMagic{Religion: religion}
}

func setStormOwner(w *world.World, stormID, owner id.EntityID) {
	if st, ok := w.Get(stormID); ok {
		if st.Misc == nil {
			st.Misc = &model.Misc{}
		}
		st.Misc.SummonedBy = owner
	}
}

func assertWorldClean(t *testing.T, w *world.World) {
	t.Helper()
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check failed: %v", diags)
	}
}

// Summon rain/wind/fog [2036..2038] (including INTENT: fog from subloc),
// Direct storm [2039] (INTENT: proper messages & month-end move), Renew [2032],
// Seize [2034], Dissipate [2031] (INTENT: clearing notice & cookie return),
// and natural monthly decay.
func TestSummonDirectRenewSeizeDissipateStorm(t *testing.T) {
	sc := newScenarioSeed(t, 501)
	reg := addRegion(sc, 50000, "Coast")
	p1 := sc.AddProvince(10000, model.SubForest, "Wet Woods")
	p2 := sc.AddProvince(10001, model.SubPlain, "Windy Plain")
	_ = sc.World.SetWhere(p1.ID, reg.ID)
	_ = sc.World.SetWhere(p2.ID, reg.ID)
	sc.LinkProvinces(p1.ID, p2.ID, model.DirEast)
	tower := sc.AddSubloc(20000, model.SubTower, "Lookout", p1.ID)

	if err := mapgen.SeedWeatherCookies(sc.World); err != nil {
		t.Fatalf("SeedWeatherCookies: %v", err)
	}
	if sc.World.HasItem(p1.ID, skills.ItemRainCookie) != 1 || sc.World.HasItem(p1.ID, skills.ItemFogCookie) != 1 {
		t.Fatalf("forest should get rain and fog cookies")
	}
	if sc.World.HasItem(p2.ID, skills.ItemWindCookie) != 1 {
		t.Fatalf("plain should get wind cookie")
	}

	pl1 := sc.AddPlayer(500, "Eres1", 10)
	pl2 := sc.AddPlayer(501, "Eres2", 10)
	priest1 := addEresPriest(t, sc, 5000, pl1.ID, p1.ID, "Stormcaller", 30, 5)
	priest2 := addEresPriest(t, sc, 5001, pl2.ID, p2.ID, "Rival", 30, 5)
	subPriest := addEresPriest(t, sc, 5002, pl1.ID, tower.ID, "TowerPriest", 30, 5)

	// Turn 1: priest1 summons rain (piety 3 -> str 6), tries summoning a second rain (depleted),
	// subPriest summons fog from inside tower (INTENT: checks province cookie, not subloc!),
	// priest2 summons wind (piety 3 -> str 6).
	submitAll(sc, pl1.ID,
		unitOrders(priest1.ID, `use 2036 3 "Gale"`, "use 2036 3"),
		unitOrders(subPriest.ID, "use 2038 3"),
	)
	submitAll(sc, pl2.ID, unitOrders(priest2.ID, "use 2037 3"))
	sc.RunTurn()
	assertWorldClean(t, sc.World)

	if len(events(sc, priest1.ID, "cookie_depleted")) != 1 {
		t.Fatalf("expected cookie_depleted on second rain summon")
	}
	if sc.World.WeatherHere(p1.ID, model.SubRain) != 5 {
		t.Fatalf("p1 rain after 1 turn decay = %d, want 5 (6-1)", sc.World.WeatherHere(p1.ID, model.SubRain))
	}
	if sc.World.WeatherHere(p1.ID, model.SubFog) != 5 {
		t.Fatalf("p1 fog summoned from tower after 1 turn decay = %d, want 5", sc.World.WeatherHere(p1.ID, model.SubFog))
	}
	if sc.World.WeatherHere(p2.ID, model.SubWind) != 5 {
		t.Fatalf("p2 wind after 1 turn decay = %d, want 5", sc.World.WeatherHere(p2.ID, model.SubWind))
	}

	var rainID, fogID, windID id.EntityID
	for _, st := range sc.World.ByKind(model.KindStorm) {
		switch st.Subkind {
		case model.SubRain:
			rainID = st.ID
		case model.SubFog:
			fogID = st.ID
		case model.SubWind:
			windID = st.ID
		}
	}
	if rainID == id.Zero || fogID == id.Zero || windID == id.Zero {
		t.Fatalf("missing storms: rain=%s fog=%s wind=%s", rainID, fogID, windID)
	}

	// Turn 2: priest1 renews rain (+2 piety -> +4 str -> 9 before decay, 8 after) and directs it east to p2;
	// priest2 dissipates wind (strength 5 -> +2 piety, clears wind, returns wind cookie to p2).
	submitAll(sc, pl1.ID, unitOrders(priest1.ID,
		fmt.Sprintf("use 2032 %s 2", rainID.Code()),
		fmt.Sprintf("use 2039 %s east", rainID.Code()),
	))
	submitAll(sc, pl2.ID, unitOrders(priest2.ID, fmt.Sprintf("use 2031 %s", windID.Code())))
	sc.RunTurn()
	assertWorldClean(t, sc.World)

	if _, ok := sc.World.Get(windID); ok {
		t.Fatalf("wind storm should be deleted after dissipate")
	}
	if sc.World.HasItem(p2.ID, skills.ItemWindCookie) != 1 {
		t.Fatalf("wind cookie should return to p2 after dissipate")
	}
	if len(events(sc, p2.ID, "weather_wind_end")) == 0 {
		t.Fatalf("expected weather_wind_end clearing notice on p2")
	}
	// Rain moved east to p2 at month end and decayed 5+4-1 = 8.
	if sc.World.Subloc(rainID) != p2.ID || sc.World.StormStrength(rainID) != 8 {
		t.Fatalf("rain loc=%s str=%d, want p2 / 8", sc.World.Subloc(rainID), sc.World.StormStrength(rainID))
	}

	// Turn 3: priest2 seizes rainID in p2 (5 piety + holy plant); both priests notified.
	submit(sc, pl2.ID, priest2.ID, fmt.Sprintf("use 2034 %s", rainID.Code()))
	sc.RunTurn()
	assertWorldClean(t, sc.World)

	if sc.World.StormSummoner(rainID) != priest2.ID {
		t.Fatalf("rain owner = %s, want priest2 (%s)", sc.World.StormSummoner(rainID), priest2.ID)
	}
	if len(events(sc, priest1.ID, "storm_seized")) != 1 || len(events(sc, priest2.ID, "storm_seized")) != 1 {
		t.Fatalf("expected storm_seized notification for both priests")
	}
}

// Offensive weather spells: Storm Fury [2033], Fierce Wind [2030] (INTENT: wind
// storm, partial strength clamp, holy symbol only), Fog of Death [2035]
// (INTENT: omitted strength uses full storm, budget decremented across unit
// types), and Banish Corpses [2939] (INTENT: locality check).
func TestOffensiveWeatherSpells(t *testing.T) {
	sc := simtest.New(t, 601, 1601, func(e *sim.Engine) {
		combat.Register(e)
		skills.Register(e)
	})
	reg := addRegion(sc, 50000, "Mainland")
	p1 := sc.AddProvince(10000, model.SubPlain, "Battlefield")
	p2 := sc.AddProvince(10001, model.SubPlain, "FarAway")
	_ = sc.World.SetWhere(p1.ID, reg.ID)
	_ = sc.World.SetWhere(p2.ID, reg.ID)
	tower := sc.AddSubloc(20000, model.SubTower, "Enemy Tower", p1.ID)
	eresTower := sc.AddSubloc(20001, model.SubTower, "Eres Tower", p1.ID)

	pl1 := sc.AddPlayer(500, "Attackers", 10)
	pl2 := sc.AddPlayer(501, "Defenders", 10)

	// Give caster NO holy plants initially to test Fierce Wind [2030] needs only holy symbol!
	windCaster := addEresPriest(t, sc, 5000, pl1.ID, p1.ID, "WindCaster", 20, 0)
	stormCaster := addEresPriest(t, sc, 5001, pl1.ID, p1.ID, "StormCaster", 20, 5)
	mage := addScryGateMage(sc, 5002, pl1.ID, p1.ID, "Banisher", 20)
	sc.Teach(mage.ID, skills.SkillBanishCorpses)

	victim := sc.AddNoble(5003, pl2.ID, p1.ID, "Victim")
	sc.Give(victim.ID, skills.ItemGold, 500) // pay soldier/knight maintenance
	sc.Give(victim.ID, sim.ItemPeasant, 4)   // atk 1, def 1, mis 0 -> sum 2 (< 25, vulnerable)
	sc.Give(victim.ID, sim.ItemSoldier, 4)   // atk 5, def 5, mis 0 -> sum 10 (< 25, vulnerable)
	sc.Give(victim.ID, id.EntityID(14), 2)   // Knight: atk 45, def 45 -> >= 25 (immune!)
	sc.Give(victim.ID, skills.ItemCorpse, 6)
	farVictim := sc.AddNoble(5004, pl2.ID, p2.ID, "FarVictim")
	sc.Give(farVictim.ID, skills.ItemCorpse, 5)

	eresGuard := addEresPriest(t, sc, 5005, pl2.ID, eresTower.ID, "EresGuard", 10, 0)
	_ = eresGuard
	_ = sc.AddNoble(5006, pl2.ID, tower.ID, "TowerGuard") // occupy tower so unoccupied decay doesn't add +5

	// Create owned storms: wind (str 10) for windCaster, rain (str 10) and fog (str 6) for stormCaster.
	windID, _ := sim.NewStorm(sc.Engine, id.Zero, model.SubWind, 10, p1.ID)
	setStormOwner(sc.World, windID, windCaster.ID)
	rainID, _ := sim.NewStorm(sc.Engine, id.Zero, model.SubRain, 10, p1.ID)
	setStormOwner(sc.World, rainID, stormCaster.ID)
	fogID, _ := sim.NewStorm(sc.Engine, id.Zero, model.SubFog, 6, p1.ID)
	setStormOwner(sc.World, fogID, stormCaster.ID)

	submitAll(sc, pl1.ID,
		// Fierce Wind [2030] with partial strength 4 on tower, then 2 on eresTower (protected), NO holy plants!
		unitOrders(windCaster.ID,
			fmt.Sprintf("use 2030 %s %s 4", windID.Code(), tower.ID.Code()),
			fmt.Sprintf("use 2030 %s %s 2", windID.Code(), eresTower.ID.Code()),
		),
		// Storm Fury [2033] 10 strength on victim (dissipates rain), then Fog of Death [2035] omitted strength (all 6!) on victim.
		unitOrders(stormCaster.ID,
			fmt.Sprintf("use 2033 %s %s 10", rainID.Code(), victim.ID.Code()),
			fmt.Sprintf("use 2035 %s %s", fogID.Code(), victim.ID.Code()),
		),
		// Banish Corpses [2939]: refuses farVictim (INTENT locality), banishes max 4 of victim's 6 corpses.
		unitOrders(mage.ID,
			fmt.Sprintf("use 2939 %s 5", farVictim.ID.Code()),
			fmt.Sprintf("use 2939 %s 4", victim.ID.Code()),
		),
	)
	sc.RunTurn()
	assertWorldClean(t, sc.World)

	// Tower took 4 damage from Fierce Wind; eresTower took 0 (protected); wind storm still alive with 10-4-2-1(decay)=3!
	if tower.Subloc.Damage != 4 {
		t.Fatalf("tower damage = %d, want 4", tower.Subloc.Damage)
	}
	if eresTower.Subloc.Damage != 0 || len(events(sc, windCaster.ID, "fierce_wind_eres_protected")) != 1 {
		t.Fatalf("eresTower should be protected from fierce wind (damage=%d)", eresTower.Subloc.Damage)
	}
	if sc.World.StormStrength(windID) != 3 {
		t.Fatalf("wind storm remaining strength = %d, want 3 (10-4-2-1 decay)", sc.World.StormStrength(windID))
	}

	// Rain storm spent all 10 strength -> dissipated; lightning hit victim.
	if _, ok := sc.World.Get(rainID); ok {
		t.Fatalf("rain storm should dissipate after spending all 10 strength")
	}
	if len(events(sc, victim.ID, "lightning_hit")) != 1 {
		t.Fatalf("expected lightning_hit on victim")
	}

	// Fog of Death [2035] omitted strength -> used all 6 across peasants+soldiers (6 total killed, NOT 6 of each!), knights untouched!
	totalVulnLeft := sc.World.HasItem(victim.ID, sim.ItemPeasant) + sc.World.HasItem(victim.ID, sim.ItemSoldier)
	if totalVulnLeft != 2 {
		t.Fatalf("victim vulnerable men left = %d, want 2 (8 - 6 killed)", totalVulnLeft)
	}
	if sc.World.HasItem(victim.ID, id.EntityID(14)) != 2 {
		t.Fatalf("knights (atk+def >= 25) should not be killed by fog of death")
	}
	if _, ok := sc.World.Get(fogID); ok {
		t.Fatalf("fog storm should dissipate after spending all 6 strength")
	}

	// Banish Corpses: farVictim untouched (refused), victim lost 4 of 6 corpses.
	if sc.World.HasItem(farVictim.ID, skills.ItemCorpse) != 5 {
		t.Fatalf("farVictim corpses = %d, want 5 (refused remotely)", sc.World.HasItem(farVictim.ID, skills.ItemCorpse))
	}
	if sc.World.HasItem(victim.ID, skills.ItemCorpse) != 2 {
		t.Fatalf("victim corpses = %d, want 2 (6 - 4 banished)", sc.World.HasItem(victim.ID, skills.ItemCorpse))
	}
}

// ShipStormCheck (open ocean storm damage & SinkShip at 100%, full keel coastal
// immunity, Pen immunity), favorable wind sail speedup, and Mists [2732] / fog
// hiding sublocations & suppressing auto-hostile attacks.
func TestShipStormHazardsWindBonusAndMists(t *testing.T) {
	// 1. Open ocean storm damages & sinks an unkeeled ship across seeds.
	var sawDamaged, sawSunk bool
	for seed := uint64(1); seed <= 30 && !(sawDamaged && sawSunk); seed++ {
		sc := simtest.New(t, seed, seed+1000, func(e *sim.Engine) {
			combat.Register(e)
			skills.Register(e)
		})
		o1 := sc.AddProvince(10000, model.SubOcean, "Sea1")
		o2 := sc.AddProvince(10001, model.SubOcean, "OpenSea")
		sc.LinkProvinces(o1.ID, o2.ID, model.DirEast)
		// Put heavy rain (strength 50) in o2 and favorable wind in o1.
		_, _ = sim.NewStorm(sc.Engine, id.Zero, model.SubRain, 50, o2.ID)
		_, _ = sim.NewStorm(sc.Engine, id.Zero, model.SubWind, 5, o1.ID)

		pl := sc.AddPlayer(500, "Sailors", 10)
		ship := sc.AddShip(30000, model.SubShip, "Fragile", o1.ID, 10)
		ship.Subloc.Ship = &model.Ship{Hulls: 2, Sails: 2, Keels: 0}
		ship.Subloc.Damage = 75
		cap := sc.AddNoble(5000, pl.ID, ship.ID, "Captain")
		sc.Give(cap.ID, sim.ItemSailor, 10)

		submit(sc, pl.ID, cap.ID, "sail east")
		sc.RunTurn()
		assertWorldClean(t, sc.World)
		if len(events(sc, cap.ID, "sail_wind_bonus")) != 1 {
			t.Fatalf("expected sail_wind_bonus from SubWind in o1")
		}
		if len(events(sc, ship.ID, "ship_storm_damage")) > 0 {
			sawDamaged = true
		}
		if _, ok := sc.World.Get(ship.ID); !ok {
			sawSunk = true
		}
	}
	if !sawDamaged || !sawSunk {
		t.Fatalf("expected open-ocean storm damage & sinking across seeds: damaged=%v sunk=%v", sawDamaged, sawSunk)
	}

	// 2. Fully keeled ship in coastal rain takes 0 damage; Pen ship sails cleanly through open ocean storm.
	sc := simtest.New(t, 7, 1007, func(e *sim.Engine) {
		combat.Register(e)
		skills.Register(e)
	})
	land := sc.AddProvince(10000, model.SubPlain, "Coast")
	coastSea := sc.AddProvince(10001, model.SubOcean, "CoastalSea")
	openSea := sc.AddProvince(10002, model.SubOcean, "OpenSea")
	sc.LinkProvinces(land.ID, coastSea.ID, model.DirEast)
	sc.LinkProvinces(coastSea.ID, openSea.ID, model.DirEast)

	penNat := &model.Entity{ID: id.EntityID(50), Kind: model.KindNation, Name: "Pen"}
	sc.World.Add(penNat)
	plPen := sc.AddPlayer(500, "PenSailor", 10)
	plPen.Player.Nation = penNat.ID

	keeled := sc.AddShip(30000, model.SubShip, "IronKeel", coastSea.ID, 10)
	keeled.Subloc.Ship = &model.Ship{Hulls: 2, Keels: 2} // 15 - 30 <= 0% coastal chance
	sc.AddNoble(5000, plPen.ID, keeled.ID, "KeelCap")

	penShip := sc.AddShip(30001, model.SubShip, "SeaGnome", openSea.ID, 10)
	penShip.Subloc.Ship = &model.Ship{Hulls: 2, Keels: 0}
	penCap := sc.AddNoble(5001, plPen.ID, penShip.ID, "PenCap")

	_, _ = sim.NewStorm(sc.Engine, id.Zero, model.SubRain, 40, coastSea.ID)
	_, _ = sim.NewStorm(sc.Engine, id.Zero, model.SubRain, 40, openSea.ID)
	for range 20 {
		sim.ShipStormCheck(sc.Engine, keeled.ID)
		sim.ShipStormCheck(sc.Engine, penShip.ID)
	}
	if keeled.Subloc.Damage != 0 {
		t.Fatalf("fully keeled coastal ship damage = %d, want 0", keeled.Subloc.Damage)
	}
	if penShip.Subloc.Damage != 0 || len(events(sc, penCap.ID, "ship_storm_pen")) == 0 {
		t.Fatalf("Pen ship should sail cleanly without storm damage (dmg=%d)", penShip.Subloc.Damage)
	}

	// 3. Domingo Mists of Concealment [2732] creates SubMist, hides unknown sublocs,
	// and suppresses province-level auto-HOSTILE attacks!
	scM := simtest.New(t, 808, 1808, func(e *sim.Engine) {
		combat.Register(e)
		skills.Register(e)
	})
	prov := scM.AddProvince(10000, model.SubPlain, "Misty")
	ruins := scM.AddSubloc(20000, model.SubRuins, "Hidden Ruins", prov.ID)
	plA := scM.AddPlayer(500, "Domingo", 10)
	plB := scM.AddPlayer(501, "Hostile", 10)
	domPriest := scM.AddNoble(5000, plA.ID, prov.ID, "MistPriest")
	scM.Teach(domPriest.ID, skills.SkillBasicReligion).Teach(domPriest.ID, id.EntityID(2700)).Teach(domPriest.ID, id.EntityID(2732))
	domPriest.Char.Religion = &model.CharReligion{Piety: 10}
	giveHolySymbol(t, scM, domPriest.ID, id.EntityID(2700))
	scM.Give(domPriest.ID, id.EntityID(301), 2) // Domingo holy plant

	// Cast Mists [2732] (creates SubMist strength 2 -> 1 after month-end decay).
	submit(scM, plA.ID, domPriest.ID, "use 2732")
	scM.RunTurn()
	assertWorldClean(t, scM.World)
	if len(events(scM, domPriest.ID, "mists_risen")) != 1 {
		t.Fatalf("expected mists_risen from Domingo Mists [2732]")
	}
	if scM.World.WeatherHere(prov.ID, model.SubMist) != 1 {
		t.Fatalf("mist strength after 1 turn = %d, want 1", scM.World.WeatherHere(prov.ID, model.SubMist))
	}
	// Stranger in misty province sees ruins as hidden, and HOSTILE attack is suppressed!
	stranger := scM.AddNoble(5001, plB.ID, prov.ID, "Stranger")
	for _, ex := range scM.World.ExitsFromLoc(stranger.ID, prov.ID) {
		if ex.Destination == ruins.ID && !ex.Hidden {
			t.Fatalf("unknown subloc %s should be hidden by mist", ruins.ID)
		}
	}
	submit(scM, plB.ID, stranger.ID, fmt.Sprintf("hostile %s", domPriest.ID.Code()))
	scM.RunTurn()
	assertWorldClean(t, scM.World)
	if len(events(scM, stranger.ID, "combat_start")) != 0 {
		t.Fatalf("auto-HOSTILE attack should be suppressed while mist covers province")
	}
}

// NaturalWeather seasonal spawning and GM-optional LIST-STORMS / BIND commands.
func TestNaturalWeatherAndGMStormOptions(t *testing.T) {
	sc := newScenarioSeed(t, 909)
	reg := addRegion(sc, 50000, "BigWorld")
	var p0, p1 *model.Entity
	for i := range 36 {
		p := sc.AddProvince(id.EntityID(10000+i), model.SubOcean, fmt.Sprintf("Sea%d", i))
		_ = sc.World.SetWhere(p.ID, reg.ID)
		if i == 0 {
			p0 = p
		} else if i == 1 {
			p1 = p
		}
	}
	sc.LinkProvinces(p0.ID, p1.ID, model.DirEast)

	// Month 4 = Thunder and rain -> spawns 2*1 = 2 rain storms.
	sc.World.System.Clock.Turn = 5 // (5-1)%8 == 4
	sim.NaturalWeather(sc.Engine)
	if got := len(sc.World.ByKind(model.KindStorm)); got != 2 {
		t.Fatalf("Thunder and rain storms = %d, want 2", got)
	}
	assertWorldClean(t, sc.World)

	// Test GM-optional LIST-STORMS and BIND (disabled by default, working when enabled).
	pl := sc.AddPlayer(500, "GMTest", 10)
	ship := sc.AddShip(30000, model.SubShip, "WindRunner", p0.ID, 10)
	ship.Subloc.Ship = &model.Ship{Hulls: 2, Sails: 2}
	priest := addEresPriest(t, sc, 5000, pl.ID, ship.ID, "Binder", 20, 2)
	sc.Give(priest.ID, sim.ItemSailor, 10)

	stormID, _ := sim.NewStorm(sc.Engine, id.Zero, model.SubWind, 6, p0.ID)
	setStormOwner(sc.World, stormID, priest.ID)

	// Disabled by default:
	submit(sc, pl.ID, priest.ID, "list-storms", fmt.Sprintf("bind %s", stormID.Code()))
	sc.RunTurn()
	if len(events(sc, priest.ID, "list_storms_disabled")) != 1 || len(events(sc, priest.ID, "bind_storm_disabled")) != 1 {
		t.Fatalf("expected disabled refusals when AllowListStorms/AllowBindStorm are false")
	}

	// Enabled: list-storms reports storm, bind attaches storm to ship (INTENT: BindStorm=shipID),
	// and sailing east moves the bound storm to p1!
	sc.World.System.AllowListStorms = true
	sc.World.System.AllowBindStorm = true
	submit(sc, pl.ID, priest.ID,
		"list-storms",
		fmt.Sprintf("bind %s", stormID.Code()),
		"sail east",
	)
	sc.RunTurn()
	assertWorldClean(t, sc.World)

	if len(events(sc, priest.ID, "list_storms")) != 1 {
		t.Fatalf("expected list_storms event when enabled")
	}
	if sc.World.StormBind(stormID) != ship.ID {
		t.Fatalf("StormBind = %s, want ship %s", sc.World.StormBind(stormID), ship.ID)
	}
	if sc.World.Subloc(stormID) != p1.ID {
		t.Fatalf("bound storm loc = %s, want p1 (%s) after sailing east", sc.World.Subloc(stormID), p1.ID)
	}
}
