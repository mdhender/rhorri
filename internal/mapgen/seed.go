// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"fmt"
	"slices"

	"rhorri/internal/catalog"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

const (
	itemPeasantID      = id.EntityID(10)
	itemRidingHorseID  = id.EntityID(52)
	itemPegasusID      = id.EntityID(54)
	itemLanaBarkID     = id.EntityID(64)
	itemAviniaLeafID   = id.EntityID(65)
	itemYewID          = id.EntityID(68)
	itemMallornWoodID  = id.EntityID(70)
	itemOxID           = id.EntityID(76)
	itemLumberID       = id.EntityID(77)
	itemIronID         = id.EntityID(79)
	itemLeatherID      = id.EntityID(80)
	itemMithrilID      = id.EntityID(82)
	itemGateCrystalID  = id.EntityID(83)
	itemFishID         = id.EntityID(87)
	itemJewelID        = id.EntityID(92)
	itemBasketID       = id.EntityID(94)
	itemPotID          = id.EntityID(95)
	itemFishOilID      = id.EntityID(97)
	itemLeadID         = id.EntityID(102)
	itemDriedFishID    = id.EntityID(255)
	itemGlueID         = id.EntityID(261)
	itemMobCookieID    = id.EntityID(101)
	itemUndeadCookieID = id.EntityID(273)
	itemFogCookieID    = id.EntityID(274)
	itemWindCookieID   = id.EntityID(275)
	itemRainCookieID   = id.EntityID(276)
	itemMageMenialID   = id.EntityID(277)
	itemOrcID          = id.EntityID(287)
	itemPettyThiefID   = id.EntityID(294)

	skillAlchemyID  = id.EntityID(1500)
	skillTradingID  = id.EntityID(1800)
	skillWeatherID  = id.EntityID(2000)
	skillScryID     = id.EntityID(2900)
	skillArtifactID = id.EntityID(3100)

	progOrc        = 11 // PROG_orc in olympia/oly.h
	towerDefaultHP = 100
	towerDefense   = 25
)

// SeedWorld runs the complete initial world bootstrap and seeding sequence on w
// (olympia/seed.c:seed_initial_locations, seed_population, seed_taxes,
// seed_city_near_lists, compute_dist, seed_orcs).
func SeedWorld(w *world.World, cat *catalog.Catalog) error {
	if w == nil || w.System.RNG == nil {
		return fmt.Errorf("mapgen: seed_world: nil world or RNG")
	}
	if err := BootstrapSystemPlayers(w); err != nil {
		return err
	}
	if err := SeedNations(w, cat); err != nil {
		return err
	}
	ComputeDistances(w)
	if err := SeedCityNearLists(w); err != nil {
		return err
	}
	if err := SeedCities(w, cat); err != nil {
		return err
	}
	if err := SeedPopulation(w); err != nil {
		return err
	}
	if err := SeedCapitals(w); err != nil {
		return err
	}
	if err := SeedTaxes(w); err != nil {
		return err
	}
	if err := SeedNPCCookies(w); err != nil {
		return err
	}
	if err := SeedWeatherCookies(w); err != nil {
		return err
	}
	if err := SeedOrcs(w); err != nil {
		return err
	}
	w.System.SeedHasRun = true
	return nil
}

// SeedNations adds each catalog nation to w as a live nation entity, so its
// noble points, gold, and win count can change during play
// (nation entries in tag/new/nation, read by olympia/io.c).
func SeedNations(w *world.World, cat *catalog.Catalog) error {
	if cat == nil {
		return fmt.Errorf("mapgen: seed_nations: nil catalog")
	}
	for _, nid := range cat.NationIDs() {
		if _, exists := w.Get(nid); exists {
			continue
		}
		src := cat.Nation(nid)
		nat := *src.Nation
		nat.ProscribedSkills = slices.Clone(src.Nation.ProscribedSkills)
		if err := w.Add(&model.Entity{ID: nid, Kind: model.KindNation, Name: src.Name, Nation: &nat}); err != nil {
			return err
		}
	}
	return nil
}

// BootstrapSystemPlayers ensures all standard TAG system and NPC player
// entities exist in w (olympia/glob.c).
func BootstrapSystemPlayers(w *world.World) error {
	sysPlayers := []struct {
		id      id.EntityID
		subkind model.Subkind
		name    string
	}{
		{w.System.IndepPlayer, model.SubPlayerNPC, "Independent"},
		{w.System.GMPlayer, model.SubPlayerSystem, "The Fates"},
		{w.System.DesertedPlayer, model.SubPlayerSystem, "Deserted nobles"},
		{w.System.SkillPlayer, model.SubPlayerSystem, "Skill listing"},
		{w.System.NPCPlayer, model.SubPlayerNPC, "Subloc monsters"},
		{w.System.GarrisonPlayer, model.SubPlayerNPC, "Garrison"},
	}
	for _, sp := range sysPlayers {
		if sp.id == id.Zero {
			continue
		}
		if _, exists := w.Get(sp.id); exists {
			continue
		}
		if err := w.Add(&model.Entity{
			ID:      sp.id,
			Kind:    model.KindPlayer,
			Subkind: sp.subkind,
			Name:    sp.name,
			Player: &model.Player{
				Password: "noyoudont",
			},
		}); err != nil {
			return err
		}
	}
	return nil
}

// ComputeDistances computes BFS province distances from sea, swamp, gates, and
// nearest graveyards (olympia/seed.c:compute_dist).
func ComputeDistances(w *world.World) {
	provinces := collectProvinces(w)

	seaDist := bfsProvinceDist(w, provinces, func(e *model.Entity) bool {
		return e.Subkind == model.SubOcean
	})
	swampDist := bfsProvinceDist(w, provinces, func(e *model.Entity) bool {
		return e.Subkind == model.SubSwamp
	})
	gateDist := bfsProvinceDist(w, provinces, func(e *model.Entity) bool {
		return w.ProvinceGateHere(e.ID) != id.Zero
	})

	for _, p := range provinces {
		if p.Loc == nil {
			p.Loc = &model.Location{}
		}
		p.Loc.DistFromSea = seaDist[p.ID]
		p.Loc.DistFromSwamp = swampDist[p.ID]
		p.Loc.DistFromGate = gateDist[p.ID]
	}

	// Nearest graveyard BFS (olympia/seed.c:compute_nearby_graves).
	nearGrave := make(map[id.EntityID]id.EntityID)
	var queue []id.EntityID
	for _, p := range provinces {
		if gID := w.SublocHere(p.ID, model.SubGraveyard); gID != id.Zero {
			nearGrave[p.ID] = gID
			queue = append(queue, p.ID)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		gID := nearGrave[cur]
		for _, ex := range w.ExitsFromLocNSEW(id.Zero, cur) {
			dest := w.Province(ex.Destination)
			if dest == id.Zero {
				continue
			}
			if _, seen := nearGrave[dest]; !seen {
				nearGrave[dest] = gID
				queue = append(queue, dest)
			}
		}
	}
	for _, p := range provinces {
		if gID, ok := nearGrave[p.ID]; ok {
			p.Loc.NearGrave = gID
		}
	}
}

func collectProvinces(w *world.World) []*model.Entity {
	var out []*model.Entity
	for _, e := range w.ByKind(model.KindLoc) {
		if world.LocDepthOf(e.Kind, e.Subkind) == model.DepthProvince {
			out = append(out, e)
		}
	}
	return out
}

func bfsProvinceDist(w *world.World, provinces []*model.Entity, isSource func(*model.Entity) bool) map[id.EntityID]int {
	dist := make(map[id.EntityID]int, len(provinces))
	var queue []id.EntityID
	for _, p := range provinces {
		if isSource(p) {
			dist[p.ID] = 0
			queue = append(queue, p.ID)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		d := dist[cur]
		for _, ex := range w.ExitsFromLocNSEW(id.Zero, cur) {
			dest := w.Province(ex.Destination)
			if dest == id.Zero {
				continue
			}
			if _, seen := dist[dest]; !seen {
				dist[dest] = d + 1
				queue = append(queue, dest)
			}
		}
	}
	return dist
}

// SeedCityNearLists assigns city prominence and populates each city's
// NearCities list via BFS (olympia/seed.c:seed_city_near_lists).
func SeedCityNearLists(w *world.World) error {
	r := w.System.RNG
	cities := w.BySubkind(model.SubCity)
	for _, city := range cities {
		if city.Subloc == nil {
			city.Subloc = &model.Sublocation{}
		}
		city.Subloc.NearCities = nil
	}

	for _, city := range cities {
		provID := w.Province(city.ID)
		if provID == id.Zero {
			continue
		}
		prov, _ := w.Get(provID)

		prom := 0
		if city.Subloc.Safe || city.Subloc.Major {
			prom = 3
		} else if (city.Loc != nil && city.Loc.Hidden) || (prov != nil && prov.Loc != nil && prov.Loc.Hidden) {
			prom = 0
		} else {
			n, err := r.Range(1, 100)
			if err != nil {
				return err
			}
			switch {
			case n <= 10:
				prom = 0
			case n <= 50:
				prom = 1
			case n <= 90:
				prom = 2
			default:
				prom = 3
			}
		}
		city.Subloc.Prominence = prom

		maxDepth := prom * 3
		if maxDepth <= 1 {
			continue
		}
		visited := map[id.EntityID]int{provID: 1}
		queue := []id.EntityID{provID}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			depth := visited[cur]
			if depth >= maxDepth {
				continue
			}
			for _, ex := range w.ExitsFromLocNSEW(id.Zero, cur) {
				dest := ex.Destination
				if w.LocDepth(dest) != model.DepthProvince {
					continue
				}
				if visited[dest] != 0 {
					continue
				}
				visited[dest] = depth + 1
				queue = append(queue, dest)
				if otherCityID := w.CityHere(dest); otherCityID != id.Zero && otherCityID != city.ID {
					if oc, ok := w.Get(otherCityID); ok && oc.Subloc != nil {
						if !slices.Contains(oc.Subloc.NearCities, city.ID) {
							oc.Subloc.NearCities = append(oc.Subloc.NearCities, city.ID)
						}
					}
				}
			}
		}
	}
	return nil
}

// SeedCities seeds skills, trades, public towers, Trader's Guilds, and initial
// monthly market turnover for every city in w (olympia/seed.c:seed_city,
// seed_initial_locations).
func SeedCities(w *world.World, cat *catalog.Catalog) error {
	if w.Catalog == nil && cat != nil {
		w.Catalog = cat
	}
	r := w.System.RNG
	cities := w.BySubkind(model.SubCity)

	for _, city := range cities {
		if city.Subloc == nil {
			city.Subloc = &model.Sublocation{}
		}
		// Rare city-taught skills (1 in 20, olympia/seed.c:1173).
		if roll, _ := r.Range(1, 20); roll == 10 {
			if err := seedCitySkill(w, cat, city); err != nil {
				return err
			}
		}

		if err := seedCityTrade(w, city); err != nil {
			return err
		}

		// Build 1..4 towers; convert the first into a Trader's Guild (olympia/seed.c:1182-1197).
		numTowers, err := r.Range(1, 4)
		if err != nil {
			return err
		}
		for i := range numTowers {
			tower, err := w.Alloc(model.KindLoc, model.SubTower, true)
			if err != nil {
				return err
			}
			tower.Name = "Public tower"
			tower.Loc = &model.Location{}
			tower.Subloc = &model.Sublocation{
				HP:      towerDefaultHP,
				Defense: towerDefense,
			}
			if i == 0 {
				tower.Name = fmt.Sprintf("%s Trader's Guild", city.Name)
				skills.MakeGuildHall(tower, skillTradingID)
			}
			if err := w.SetWhere(tower.ID, city.ID); err != nil {
				return err
			}
		}
		sim.DoProduction(w, city.ID, true)
	}
	sim.UpdateMarkets(w)
	return nil
}

func seedCitySkill(w *world.World, cat *catalog.Catalog, city *model.Entity) error {
	regID := w.Region(city.ID)
	switch {
	case regID != id.Zero && regID == w.System.FaeryRegion:
		city.Subloc.Teaches = []id.EntityID{skillScryID, skillArtifactID}
		return nil
	case regID != id.Zero && regID == w.System.CloudRegion:
		city.Subloc.Teaches = []id.EntityID{skillWeatherID, skillArtifactID}
		return nil
	case regID != id.Zero && regID == w.System.HadesRegion:
		city.Subloc.Teaches = []id.EntityID{skillNecromancyID, skillArtifactID}
		return nil
	}

	if cat == nil {
		return nil
	}
	var eligible []id.EntityID
	for _, sid := range cat.SkillIDs() {
		sk := cat.Skill(sid)
		if sk == nil || sk.Skill == nil {
			continue
		}
		if sk.Skill.RequiredSkill != id.Zero {
			continue // base schools only
		}
		if sk.Subkind == model.SubMagic || sk.Subkind == model.SubReligion {
			continue
		}
		if sk.Skill.TimeToLearn > 0 && sk.Skill.TimeToLearn < 14 {
			eligible = append(eligible, sid)
		}
	}
	if len(eligible) == 0 {
		return nil
	}

	r := w.System.RNG
	num, err := r.Range(1, 3)
	if err != nil {
		return err
	}
	var teaches []id.EntityID
	for range num {
		idx, err := r.Range(0, len(eligible)-1)
		if err != nil {
			return err
		}
		sid := eligible[idx]
		if !slices.Contains(teaches, sid) {
			teaches = append(teaches, sid)
		}
	}
	id.Sort(teaches)
	city.Subloc.Teaches = teaches
	return nil
}

func seedCityTrade(w *world.World, city *model.Entity) error {
	r := w.System.RNG
	regID := w.Region(city.ID)

	if regID != id.Zero && (regID == w.System.HadesRegion || regID == w.System.CloudRegion) {
		return nil
	}

	addTrade := func(kind model.TradeKind, item id.EntityID, qty, cost int) {
		city.Trades = append(city.Trades, model.Trade{
			Kind: kind,
			Item: item,
			Qty:  qty,
			Cost: cost,
		})
	}

	if regID != id.Zero && regID == w.System.FaeryRegion {
		addTrade(model.TradeProduce, itemPegasusID, 1, 1000)
		if v, _ := r.Range(1, 2); v == 1 {
			addTrade(model.TradeProduce, itemLanaBarkID, 3, 50)
		} else {
			addTrade(model.TradeProduce, itemAviniaLeafID, 10, 35)
		}
		if v, _ := r.Range(1, 2); v == 1 {
			addTrade(model.TradeProduce, itemYewID, 5, 100)
		} else {
			addTrade(model.TradeProduce, itemMallornWoodID, 5, 200)
		}
		addTrade(model.TradeConsume, itemMithrilID, 10, 500)
		if v, _ := r.Range(1, 2); v == 1 {
			addTrade(model.TradeConsume, itemGateCrystalID, 2, 1000)
		} else {
			addTrade(model.TradeConsume, itemJewelID, 5, 100)
		}
		return nil
	}

	provID := w.Province(city.ID)
	prov, ok := w.Get(provID)
	if !ok {
		return nil
	}
	seaDist := 0
	if prov.Loc != nil {
		seaDist = prov.Loc.DistFromSea
	}

	if w.IsPortCity(city.ID) {
		addTrade(model.TradeConsume, itemFishID, 100, 2)
		if v, _ := r.Range(1, 2); v == 1 {
			addTrade(model.TradeProduce, itemFishOilID, 25, 5)
		} else {
			addTrade(model.TradeProduce, itemDriedFishID, 20, 6)
		}
		addTrade(model.TradeProduce, itemGlueID, 10, 50)
	} else if v, _ := r.Range(1, 3); v == 1 {
		if v2, _ := r.Range(1, 2); v2 == 1 {
			addTrade(model.TradeConsume, itemFishOilID, 15, 9+min(7, seaDist)*2)
		} else {
			addTrade(model.TradeConsume, itemDriedFishID, 12, 10+min(7, seaDist)*2)
		}
	}

	if v, _ := r.Range(1, 2); v == 1 {
		addTrade(model.TradeConsume, itemPotID, 9, 7)
	} else {
		addTrade(model.TradeConsume, itemBasketID, 15, 4)
	}

	switch prov.Subkind {
	case model.SubPlain:
		addTrade(model.TradeProduce, itemOxID, 5, 100)
		q, _ := r.Range(2, 3)
		p, _ := r.Range(20, 30)
		addTrade(model.TradeProduce, itemRidingHorseID, q, p*5)
	default:
		if v, _ := r.Range(1, 3); v == 1 {
			q, _ := r.Range(3, 6)
			p, _ := r.Range(125, 135)
			addTrade(model.TradeConsume, itemLeatherID, q, p)
		}
	}

	if prov.Subkind == model.SubMountain {
		q, _ := r.Range(1, 2)
		p, _ := r.Range(75, 200)
		addTrade(model.TradeProduce, itemIronID, q, p)
	}
	if prov.Subkind == model.SubForest {
		p, _ := r.Range(11, 15)
		addTrade(model.TradeProduce, itemLumberID, 25, p)
	}
	if slices.Contains(city.Subloc.Teaches, skillAlchemyID) {
		addTrade(model.TradeProduce, itemLeadID, 50, 10)
	}

	return nil
}

// SeedPopulation populates overworld forest/plain provinces with 0..20 peasants
// and city provinces with an additional 800..1200 peasants
// (olympia/seed.c:seed_population).
func SeedPopulation(w *world.World) error {
	r := w.System.RNG
	for _, p := range collectProvinces(w) {
		if IsSpecialPlane(w, w.Region(p.ID)) {
			continue
		}
		if p.Subkind != model.SubForest && p.Subkind != model.SubPlain {
			continue
		}
		w.SubItem(p.ID, itemPeasantID, w.HasItem(p.ID, itemPeasantID))
		qty, err := r.Range(0, 20)
		if err != nil {
			return err
		}
		if err := w.AddItem(p.ID, itemPeasantID, qty); err != nil {
			return err
		}
	}
	for _, city := range w.BySubkind(model.SubCity) {
		provID := w.Province(city.ID)
		if provID == id.Zero {
			continue
		}
		qty, err := r.Range(800, 1200)
		if err != nil {
			return err
		}
		if err := w.AddItem(provID, itemPeasantID, qty); err != nil {
			return err
		}
	}
	return nil
}

// SeedCapitals gives each nation without one a capital: a distinct
// overworld city (the tag/new/nation template leaves "cp" for the GM to fill
// in). Nations choose in ascending ID order. The first takes the largest
// city, measured by the peasants in its province; each later nation takes
// the city farthest, in provinces, from the capitals already chosen. Ties
// go to the larger city, then the lower ID. Faery, Hades and the Cloudlands
// are never chosen. (Owner ruling on #85.)
func SeedCapitals(w *world.World) error {
	var cities []*model.Entity
	for _, c := range w.BySubkind(model.SubCity) {
		if !w.OnSpecialPlane(c.ID) && w.Province(c.ID) != id.Zero {
			cities = append(cities, c)
		}
	}
	var pending []*model.Entity
	taken := map[id.EntityID]bool{}
	for _, n := range w.Nations() {
		if n.Nation.Capital == id.Zero {
			pending = append(pending, n)
		} else {
			taken[n.Nation.Capital] = true
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if len(cities)-len(taken) < len(pending) {
		return fmt.Errorf("mapgen: seed_capitals: %d overworld cities for %d nations without a capital",
			len(cities)-len(taken), len(pending))
	}
	size := func(c *model.Entity) int { return w.HasItem(w.Province(c.ID), itemPeasantID) }
	provinces := collectProvinces(w)
	for _, n := range pending {
		var dist map[id.EntityID]int
		if len(taken) > 0 {
			dist = bfsProvinceDist(w, provinces, func(p *model.Entity) bool {
				for c := range taken {
					if w.Province(c) == p.ID {
						return true
					}
				}
				return false
			})
		}
		far := func(c *model.Entity) int {
			if dist == nil {
				return 0
			}
			if d, ok := dist[w.Province(c.ID)]; ok {
				return d
			}
			return len(provinces) // unreachable: farther than anything reachable
		}
		var best *model.Entity
		for _, c := range cities { // ascending ID, so ties keep the lower ID
			if taken[c.ID] {
				continue
			}
			if best == nil || far(c) > far(best) || (far(c) == far(best) && size(c) > size(best)) {
				best = c
			}
		}
		n.Nation.Capital = best.ID
		taken[best.ID] = true
	}
	return nil
}

// SeedTaxes seeds petty-thief cookies in cities and mage menial-labor cookies
// in non-ocean provinces and cities (olympia/seed.c:seed_taxes).
func SeedTaxes(w *world.World) error {
	for _, e := range w.ByKind(model.KindLoc) {
		depth := world.LocDepthOf(e.Kind, e.Subkind)
		if depth != model.DepthProvince && e.Subkind != model.SubCity {
			continue
		}
		if e.Subkind == model.SubOcean {
			continue
		}
		if e.Subkind == model.SubCity {
			w.SubItem(e.ID, itemPettyThiefID, w.HasItem(e.ID, itemPettyThiefID))
			if err := w.AddItem(e.ID, itemPettyThiefID, 1); err != nil {
				return err
			}
		}
		w.SubItem(e.ID, itemMageMenialID, w.HasItem(e.ID, itemMageMenialID))
		if err := w.AddItem(e.ID, itemMageMenialID, 1); err != nil {
			return err
		}
	}
	return nil
}

// SeedNPCCookies lets every land province and city raise one peasant mob
// and every graveyard summon one demon lord
// (olympia/seed.c:seed_mob_cookies, seed_undead_cookies).
func SeedNPCCookies(w *world.World) error {
	for _, e := range w.ByKind(model.KindLoc) {
		if (e.Subkind == model.SubCity || world.LocDepthOf(e.Kind, e.Subkind) == model.DepthProvince) &&
			e.Subkind != model.SubOcean && w.HasItem(e.ID, itemMobCookieID) == 0 {
			if err := w.AddItem(e.ID, itemMobCookieID, 1); err != nil {
				return err
			}
		}
		if e.Subkind == model.SubGraveyard && w.HasItem(e.ID, itemUndeadCookieID) == 0 {
			if err := w.AddItem(e.ID, itemUndeadCookieID, 1); err != nil {
				return err
			}
		}
	}
	return nil
}

// SeedWeatherCookies seeds rain, wind, and fog summoning cookies on provinces
// according to terrain (olympia/seed.c:seed_weather_cookies).
func SeedWeatherCookies(w *world.World) error {
	put := func(loc, cookie id.EntityID) error {
		if w.HasItem(loc, cookie) == 0 {
			return w.AddItem(loc, cookie, 1)
		}
		return nil
	}
	for _, e := range w.ByKind(model.KindLoc) {
		if world.LocDepthOf(e.Kind, e.Subkind) != model.DepthProvince {
			continue
		}
		switch e.Subkind {
		case model.SubForest:
			if err := put(e.ID, itemRainCookieID); err != nil {
				return err
			}
			if err := put(e.ID, itemFogCookieID); err != nil {
				return err
			}
		case model.SubPlain, model.SubDesert, model.SubMountain:
			if err := put(e.ID, itemWindCookieID); err != nil {
				return err
			}
		case model.SubSwamp:
			if err := put(e.ID, itemFogCookieID); err != nil {
				return err
			}
		case model.SubOcean:
			if err := put(e.ID, itemFogCookieID); err != nil {
				return err
			}
			if err := put(e.ID, itemWindCookieID); err != nil {
				return err
			}
			if err := put(e.ID, itemRainCookieID); err != nil {
				return err
			}
		}
	}
	return nil
}

// SeedOrcs places initial NPC orc stacks in ~15% of mountain provinces
// (olympia/seed.c:seed_orcs).
//
// olympia/seed.c:seed_orcs also queues each stack's first orders
// (do_npc_orders). Seeding runs before any engine exists, and the first
// turn's queue_npc_orders (internal/npc) flushes and requeues the orders of
// every idle independent unit before any order runs, so the orcs get the
// same start without it.
func SeedOrcs(w *world.World) error {
	r := w.System.RNG
	for _, p := range collectProvinces(w) {
		if p.Subkind != model.SubMountain {
			continue
		}
		found := false
		for _, childID := range p.Here {
			if c, ok := w.Get(childID); ok && c.Kind == model.KindChar && c.Char != nil && c.Char.UnitItem == itemOrcID {
				found = true
				break
			}
		}
		if found {
			continue
		}
		roll, err := r.Range(1, 100)
		if err != nil {
			return err
		}
		if roll >= 15 {
			continue
		}
		total, _ := r.Range(10, 20)
		for total < 100 {
			more, _ := r.Range(1, 6)
			if more != 1 {
				break
			}
			extra, _ := r.Range(10, 20)
			total += extra
		}

		orc, err := w.Alloc(model.KindChar, model.SubNI, false)
		if err != nil {
			return err
		}
		orc.Name = "Stack of orcs"
		orc.Char = &model.Character{
			UnitItem:    itemOrcID,
			Health:      -1,
			LoyaltyKind: model.LoyNPC,
			BreakPoint:  0,
			NPCProg:     progOrc,
		}
		if err := w.SetWhere(orc.ID, p.ID); err != nil {
			return err
		}
		if err := w.SetLord(orc.ID, w.System.IndepPlayer); err != nil {
			return err
		}
		if err := w.AddItem(orc.ID, itemOrcID, total); err != nil {
			return err
		}
	}
	return nil
}
