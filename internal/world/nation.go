// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// NationMinTurns is the first turn on which a nation may win
// (MIN_TURNS in olympia/win.c).
const NationMinTurns = 12

// NationWinTurns is how many qualifying months in a row a nation needs to
// win (olympia/win.c:check_nation_win).
const NationWinTurns = 2

// Nations returns the live nation entities in ascending ID order
// (olympia/loop.h:loop_nation).
func (w *World) Nations() []*model.Entity {
	var out []*model.Entity
	for _, n := range w.ByKind(model.KindNation) {
		if n.Nation != nil {
			out = append(out, n)
		}
	}
	return out
}

// GarrisonHere returns the garrison character guarding province prov, or
// id.Zero if none (olympia/garr.c:garrison_here).
func (w *World) GarrisonHere(prov id.EntityID) id.EntityID {
	pe, ok := w.Get(prov)
	if !ok {
		return id.Zero
	}
	for _, child := range pe.Here {
		if ce, ok := w.Get(child); ok && ce.Kind == model.KindChar && ce.Subkind == model.SubGarrison {
			return child
		}
	}
	return id.Zero
}

// ProvinceAdmin returns the controlling noble (castle owner) of a location's
// province or of a garrison (olympia/garr.c:province_admin).
func (w *World) ProvinceAdmin(whereOrGarr id.EntityID) id.EntityID {
	ent, ok := w.Get(whereOrGarr)
	if !ok {
		return id.Zero
	}
	var garr id.EntityID
	if ent.Kind == model.KindLoc {
		garr = w.GarrisonHere(w.Province(whereOrGarr))
	} else if ent.Subkind == model.SubGarrison {
		garr = whereOrGarr
	}
	if garr == id.Zero {
		return id.Zero
	}
	ge, ok := w.Get(garr)
	if !ok || ge.Misc == nil || ge.Misc.GarrCastle == id.Zero {
		return id.Zero
	}
	return w.BuildingOwner(ge.Misc.GarrCastle)
}

// ControlsLoc returns the character that rules where: the garrison of a
// province, or of a city's province, otherwise the first character inside
// (olympia/move.c:controls_loc).
func (w *World) ControlsLoc(where id.EntityID) id.EntityID {
	e, ok := w.Get(where)
	if !ok || (e.Kind != model.KindLoc && e.Kind != model.KindShip) {
		return id.Zero
	}
	if e.Kind == model.KindLoc && LocDepthOf(e.Kind, e.Subkind) == model.DepthProvince {
		return w.GarrisonHere(where)
	}
	if e.Subkind == model.SubCity {
		return w.GarrisonHere(w.Province(where))
	}
	return w.FirstCharacter(where)
}

// PlayerControlsLoc returns the player that controls where: the player of
// the province's ruler for a province or city, otherwise the player of the
// first character inside (olympia/move.c:player_controls_loc).
func (w *World) PlayerControlsLoc(where id.EntityID) id.EntityID {
	e, ok := w.Get(where)
	if !ok || (e.Kind != model.KindLoc && e.Kind != model.KindShip) {
		return id.Zero
	}
	if (e.Kind == model.KindLoc && LocDepthOf(e.Kind, e.Subkind) == model.DepthProvince) || e.Subkind == model.SubCity {
		return w.Player(w.ProvinceAdmin(w.Province(where)))
	}
	return w.Player(w.BuildingOwner(where))
}

// OnSpecialPlane reports whether loc lies in Faery, Hades or the Cloudlands.
func (w *World) OnSpecialPlane(loc id.EntityID) bool {
	r := w.Region(loc)
	return r != id.Zero && (r == w.System.FaeryRegion || r == w.System.HadesRegion || r == w.System.CloudRegion)
}

// StartingCity picks where a new noble of nation nat starts
// (olympia/add.c:pick_starting_city): the requested city when the nation
// controls it, else with random a city the nation controls, else the
// nation's capital.
func (w *World) StartingCity(nat, requested id.EntityID, random bool) (id.EntityID, error) {
	// INTENT: add.c:pick_starting_city always has a nation, so it never
	// compares nation 0 with an unheld city's nation 0; a faction added
	// without --nation controls no city. #85 rules out starts in Faery,
	// Hades and the Cloudlands even where a nation holds a city there.
	controlled := func(city id.EntityID) bool {
		e, ok := w.Get(city)
		return ok && e.Subkind == model.SubCity && nat != id.Zero &&
			!w.OnSpecialPlane(city) && w.Nation(w.PlayerControlsLoc(city)) == nat
	}
	if requested != id.Zero && controlled(requested) {
		return requested, nil
	}
	if random {
		choice, sum := id.Zero, 0
		for _, c := range w.BySubkind(model.SubCity) {
			if !controlled(c.ID) {
				continue
			}
			sum++
			if n, err := w.System.RNG.Range(1, sum); err != nil {
				return id.Zero, err
			} else if n == 1 {
				choice = c.ID
			}
		}
		if choice != id.Zero {
			return choice, nil
		}
	}
	if nd := w.NationDef(nat); nd != nil && nd.Capital != id.Zero {
		if _, ok := w.Get(nd.Capital); ok {
			return nd.Capital, nil
		}
	}
	// SIMPLIFIED: add.c:pick_starting_city returns the capital even when it
	// is 0. mapgen.SeedCapitals gives every nation a capital, but a faction
	// without a nation, or a world built without seeding, has none, so
	// start in the lowest-numbered overworld city, never in Faery, Hades or
	// the Cloudlands.
	for _, c := range w.BySubkind(model.SubCity) {
		if !w.OnSpecialPlane(c.ID) {
			return c.ID, nil
		}
	}
	return id.Zero, fmt.Errorf("world: no overworld city to start in")
}

// NPsInvested returns the noble points a character represents: one for the
// noble, the cost of each known skill, his oath loyalty, and one for each
// skill school past the third (olympia/add.c:nps_invested).
func (w *World) NPsInvested(who id.EntityID) int {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return 0
	}
	total, categories := 1, 0
	for _, s := range e.Char.Skills {
		if s.Know == model.SkillKnown {
			if def := w.SkillDef(s.Skill); def != nil {
				total += def.NPReq
			}
		}
		if w.SkillSchool(s.Skill) == s.Skill {
			categories++
		}
	}
	if e.Char.LoyaltyKind == model.LoyOath {
		total += e.Char.LoyaltyRate
	}
	if categories > 3 {
		total += categories - 3
	}
	return total
}

// CalculateNationNPs recounts each nation's players, nobles, noble points,
// and gold from its players and their units
// (olympia/add.c:calculate_nation_nps).
func (w *World) CalculateNationNPs() {
	const gold = id.EntityID(1)
	byID := map[id.EntityID]*model.Nation{}
	for _, n := range w.Nations() {
		n.Nation.NPs, n.Nation.Gold, n.Nation.Players, n.Nation.Nobles = 0, 0, 0, 0
		byID[n.ID] = n.Nation
	}
	for _, pl := range w.ByKind(model.KindPlayer) {
		if pl.Player == nil {
			continue
		}
		nat := byID[pl.Player.Nation]
		if nat == nil {
			continue
		}
		nat.Players++
		nat.Gold += w.HasItem(pl.ID, gold)
		for _, u := range pl.Player.Units {
			nat.Nobles++
			nat.NPs += w.NPsInvested(u)
			nat.Gold += w.HasItem(u, gold)
		}
	}
}

// CheckNationWin recounts nation strength and advances each non-neutral
// nation's run of winning months, returning the nation that has just met
// the win conditions for NationWinTurns months in a row, or id.Zero
// (olympia/win.c:check_nation_win).
//
// A nation qualifies in a month when no other non-neutral nation controls a
// city or castle and it has more than twice the noble points of all other
// non-neutral nations combined.
func (w *World) CheckNationWin() id.EntityID {
	w.CalculateNationNPs()
	if w.System.Clock.Turn < NationMinTurns {
		return id.Zero
	}
	nations := w.Nations()
	var controlled []id.EntityID // nation of the ruler of each city and castle
	for _, sk := range []model.Subkind{model.SubCity, model.SubCastle} {
		for _, loc := range w.BySubkind(sk) {
			if ruler := w.PlayerControlsLoc(loc.ID); ruler != id.Zero {
				if nat := w.Nation(ruler); nat != id.Zero {
					controlled = append(controlled, nat)
				}
			}
		}
	}
	winner := id.Zero
	for _, k := range nations {
		if k.Nation.Neutral {
			continue
		}
		// INTENT: doc/r.texi "Winning the Game" says no other *non-neutral*
		// nation may control a province or city, and "The Pen" says the Pen
		// are not counted in the win conditions; olympia/win.c blocks a win
		// when a ruler of any other nation, neutral or not, holds a city or
		// castle.
		blocked := slices.ContainsFunc(controlled, func(nat id.EntityID) bool {
			if nat == k.ID {
				return false
			}
			def := w.NationDef(nat)
			return def == nil || !def.Neutral
		})
		total := 0
		for _, j := range nations {
			if j.ID != k.ID && !j.Nation.Neutral {
				total += j.Nation.NPs
			}
		}
		// INTENT: doc/r.texi "Winning the Game" requires the conditions for
		// two months in a row; olympia/win.c:check_nation_win skips a nation
		// that fails the control test without zeroing its count, so two
		// qualifying months apart would win. Any failure resets the count.
		if blocked || total*2 >= k.Nation.NPs {
			k.Nation.Win = 0
			continue
		}
		k.Nation.Win++
		if k.Nation.Win == NationWinTurns && winner == id.Zero {
			winner = k.ID
		}
	}
	return winner
}
