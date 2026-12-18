// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"slices"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

const skillEresID = id.EntityID(2000)

func (e *Engine) registerStormSubsystem() {
	e.OnPreMonth(func(eng *Engine) {
		eng.weatherDays = nil
		if countWeatherProvinces(eng.World) < 32 {
			return
		}
		days := make([]int, MonthDays)
		for i := range days {
			days[i] = i + 1
		}
		for i := len(days) - 1; i > 0; i-- {
			j, err := eng.World.System.RNG.Range(0, i)
			if err != nil {
				break
			}
			days[i], days[j] = days[j], days[i]
		}
		eng.weatherDays = days[:4]
		slices.Sort(eng.weatherDays)
	})
	e.OnDailyEnd(func(eng *Engine) {
		if slices.Contains(eng.weatherDays, eng.World.System.Clock.Day) {
			NaturalWeather(eng)
		}
	})
	e.OnPostMonth(func(eng *Engine) {
		stormDecay(eng)
		stormMove(eng)
		stormOwnerTouchLoc(eng)
	})
}

// AddStructureDamage applies structural damage to a building or ship, capping
// at 100% and triggering SinkShip or BuildingCollapses on destruction
// (olympia/combat.c:add_structure_damage).
func (e *Engine) AddStructureDamage(target id.EntityID, dmg int) {
	if dmg <= 0 {
		return
	}
	w := e.World
	ent, ok := w.Get(target)
	if !ok {
		return
	}
	if ent.Subloc == nil {
		ent.Subloc = &model.Sublocation{}
	}
	ent.Subloc.Damage = min(ent.Subloc.Damage+dmg, 100)
	e.emit(target, model.EventGeneral, "structure_damage",
		fmt.Sprintf("%s is now %d%% damaged.", ent.Name, ent.Subloc.Damage),
		map[string]any{"damage": dmg, "total_damage": ent.Subloc.Damage})
	if ent.Subloc.Damage >= 100 {
		if w.IsShip(target) {
			if e.SinkShip != nil {
				e.SinkShip(target)
			}
		} else if e.BuildingCollapses != nil {
			e.BuildingCollapses(target)
		}
	}
}

// ShipStormCheck checks whether a ship sustains rain-storm damage
// (olympia/shipcraft.c:ship_storm_check).
func ShipStormCheck(e *Engine, shipID id.EntityID) {
	w := e.World
	if !w.IsShip(shipID) {
		return
	}
	ship, ok := w.Get(shipID)
	if !ok {
		return
	}
	where := w.Province(shipID)
	stormStr := w.WeatherHere(where, model.SubRain)
	if stormStr < 1 {
		return
	}
	if stormStr > 50 {
		stormStr = 50
	}

	damageChance := 15
	if NearRockyCoast(w, where) == 3 {
		damageChance = 35
	}
	if ship.Subloc != nil && ship.Subloc.Ship != nil && ship.Subloc.Ship.Keels > 0 && ship.Subloc.Ship.Hulls > 0 {
		s := ship.Subloc.Ship
		damageChance -= int((float64(s.Keels) / float64(s.Hulls)) * 30.0)
	}
	captain := w.BuildingOwner(shipID)
	if HasEresPriestInStack(w, shipID) {
		damageChance -= 5
	}
	if damageChance < 1 {
		return
	}
	roll, err := w.System.RNG.Range(1, 100)
	if err != nil || roll > damageChance {
		return
	}

	if captain != id.Zero {
		if nid := w.Nation(captain); nid != id.Zero {
			var nname string
			if ne, ok := w.Get(nid); ok {
				nname = ne.Name
			} else if nd := w.NationDef(nid); nd != nil {
				nname = nd.Name
			}
			if strings.HasPrefix(nname, "Pen") {
				e.emit(captain, model.EventMove, "ship_storm_pen",
					"You sail cleanly through the heart of the storm.",
					map[string]any{"ship": shipID.Code(), "where": where.Code()})
				return
			}
		}
	}

	e.emit(shipID, model.EventMove, "ship_storm_damage",
		"A storm batters the ship and causes some damage.",
		map[string]any{"ship": shipID.Code(), "where": where.Code()})
	dmg, err := w.System.RNG.Range(1, stormStr)
	if err != nil {
		dmg = 1
	}
	e.AddStructureDamage(shipID, dmg)
}

// HasEresPriestInStack reports whether any character inside target (when a
// location/ship) or in target's stack (when a character) is a priest of Eres.
func HasEresPriestInStack(w *world.World, target id.EntityID) bool {
	if target == id.Zero {
		return false
	}
	ent, ok := w.Get(target)
	if !ok {
		return false
	}
	if ent.Kind == model.KindChar {
		for _, m := range w.StackMembers(w.StackLeader(target)) {
			if w.HasSkill(m, skillEresID) == model.SkillKnown {
				return true
			}
		}
		return false
	}
	for _, ch := range w.AllCharHere(target) {
		if w.HasSkill(ch, skillEresID) == model.SkillKnown {
			return true
		}
	}
	return false
}

func weatherStartMsg(sk model.Subkind, created bool) (string, string) {
	switch sk {
	case model.SubRain:
		return "weather_rain_start", "It has begun to rain."
	case model.SubWind:
		return "weather_wind_start", "It has become quite windy."
	case model.SubFog:
		return "weather_fog_start", "It has become quite foggy."
	case model.SubMist:
		if created {
			return "weather_mist_start", "The province is shrouded in a dank mist."
		}
		return "weather_mist_start", "A dank mist has risen from the ground."
	default:
		return "weather_start", "The weather changes."
	}
}

func weatherEndMsg(sk model.Subkind) (string, string) {
	switch sk {
	case model.SubRain:
		return "weather_rain_end", "It has stopped raining."
	case model.SubWind:
		return "weather_wind_end", "It is no longer windy."
	case model.SubFog:
		return "weather_fog_end", "The fog has cleared."
	case model.SubMist:
		return "weather_mist_end", "The mist has dissipated."
	default:
		return "weather_end", "The weather clears."
	}
}

func defaultStormName(sk model.Subkind) string {
	switch sk {
	case model.SubRain:
		return "Rain"
	case model.SubWind:
		return "Wind"
	case model.SubFog:
		return "Fog"
	case model.SubMist:
		return "Mist"
	default:
		return "Storm"
	}
}

// NewStorm initializes (or allocates when stormID == id.Zero) a KindStorm
// entity of subkind sk with the given strength in province where
// (olympia/storm.c:new_storm).
func NewStorm(e *Engine, stormID id.EntityID, sk model.Subkind, strength int, where id.EntityID) (id.EntityID, bool) {
	w := e.World
	if w.LocDepth(where) != model.DepthProvince {
		return id.Zero, false
	}
	before := w.WeatherHere(where, sk)

	var storm *model.Entity
	if stormID == id.Zero {
		var err error
		storm, err = w.Alloc(model.KindStorm, sk, true)
		if err != nil {
			return id.Zero, false
		}
		storm.Name = defaultStormName(sk)
	} else {
		var ok bool
		storm, ok = w.Get(stormID)
		if !ok {
			return id.Zero, false
		}
		storm.Subkind = sk
		if storm.Name == "" {
			storm.Name = defaultStormName(sk)
		}
	}
	if storm.Misc == nil {
		storm.Misc = &model.Misc{}
	}
	storm.Misc.StormStrength = strength
	if err := w.SetWhere(storm.ID, where); err != nil {
		return id.Zero, false
	}

	if before == 0 {
		code, msg := weatherStartMsg(sk, true)
		e.emit(where, model.EventGeneral, code, msg,
			map[string]any{"storm": storm.ID.Code(), "where": where.Code()})
	}

	// INTENT: olympia/storm.c:new_storm checks `if (before != sub_rain)`
	// (comparing storm strength to enum 59) instead of checking that a rain
	// storm arrived where none existed, contradicting the comment right above
	// it. Only trigger ship storm damage when a rain storm begins here.
	if sk == model.SubRain && before == 0 {
		if pe, ok := w.Get(where); ok {
			for _, child := range slices.Clone(pe.Here) {
				if w.IsShip(child) {
					ShipStormCheck(e, child)
				}
			}
		}
	}
	return storm.ID, true
}

// MoveStorm moves stormID to province dest, announcing clearing/onset and
// checking ships for rain-storm damage (olympia/storm.c:move_storm).
func MoveStorm(e *Engine, stormID, dest id.EntityID) {
	w := e.World
	storm, ok := w.Get(stormID)
	if !ok || storm.Kind != model.KindStorm || w.LocDepth(dest) != model.DepthProvince {
		return
	}
	orig := w.Subloc(stormID)
	sk := storm.Subkind
	before := w.WeatherHere(dest, sk)

	if err := w.SetWhere(stormID, dest); err != nil {
		return
	}
	if owner := w.StormSummoner(stormID); owner != id.Zero {
		w.SetKnown(owner, dest)
	}

	if orig != id.Zero && w.WeatherHere(orig, sk) == 0 {
		code, msg := weatherEndMsg(sk)
		e.emit(orig, model.EventGeneral, code, msg, map[string]any{"where": orig.Code()})
	}
	if before == 0 {
		code, msg := weatherStartMsg(sk, false)
		e.emit(dest, model.EventGeneral, code, msg,
			map[string]any{"storm": stormID.Code(), "where": dest.Code()})
	}

	// INTENT: olympia/storm.c:move_storm writes `if (before != sub_rain)`
	// (comparing storm strength to enum 59) instead of `sk == sub_rain &&
	// before == 0` as the comment above it states.
	if sk == model.SubRain && before == 0 {
		if pe, ok := w.Get(dest); ok {
			for _, child := range slices.Clone(pe.Here) {
				if w.IsShip(child) {
					ShipStormCheck(e, child)
				}
			}
		}
	}
}

// MoveBoundStorms moves all storms bound to shipID into province dest
// (olympia/storm.c:move_bound_storms, enabled via World.System.AllowBindStorm).
func MoveBoundStorms(e *Engine, shipID, dest id.EntityID) {
	w := e.World
	if !w.System.AllowBindStorm {
		return
	}
	destProv := w.Province(dest)
	if destProv == id.Zero {
		return
	}
	for _, st := range w.ByKind(model.KindStorm) {
		if st.Misc != nil && st.Misc.BindStorm == shipID {
			if w.Subloc(st.ID) != destProv {
				MoveStorm(e, st.ID, destProv)
			}
		}
	}
}

// DissipateStorm removes stormID from the world, notifies its summoner,
// announces clearing if it was the last storm of its kind in the province,
// and returns its summoning cookie to its home province
// (olympia/storm.c:dissipate_storm).
func DissipateStorm(e *Engine, stormID id.EntityID, show bool) {
	w := e.World
	storm, ok := w.Get(stormID)
	if !ok || storm.Kind != model.KindStorm {
		return
	}
	where := w.Subloc(stormID)
	sk := storm.Subkind
	owner := w.StormSummoner(stormID)

	if owner != id.Zero {
		if oe, ok := w.Get(owner); ok && oe.Kind == model.KindChar && w.Region(owner) == w.Region(stormID) {
			e.emit(owner, model.EventGeneral, "storm_dissipated",
				fmt.Sprintf("%s has dissipated.", storm.Name),
				map[string]any{"storm": stormID.Code(), "where": where.Code()})
		}
	}

	// INTENT: olympia/storm.c:dissipate_storm checks weather_here(where, sk)
	// before set_where(storm, 0), so a storm dissipated with non-zero strength
	// still counted itself and suppressed the clearing message. Remove the
	// storm from where first so WeatherHere reflects remaining storms.
	_ = w.SetWhere(stormID, id.Zero)
	if show && where != id.Zero && w.WeatherHere(where, sk) == 0 {
		code, msg := weatherEndMsg(sk)
		e.emit(where, model.EventGeneral, code, msg, map[string]any{"where": where.Code()})
	}

	if storm.Misc != nil {
		if storm.Misc.NPCHome != id.Zero && storm.Misc.NPCCookie != id.Zero {
			if _, ok := w.Get(storm.Misc.NPCHome); ok {
				_ = w.AddItem(storm.Misc.NPCHome, storm.Misc.NPCCookie, 1)
			}
		}
		storm.Misc.BindStorm = id.Zero
	}
	_ = w.Remove(stormID)
}

func stormDecay(e *Engine) {
	w := e.World
	storms := slices.Clone(w.ByKind(model.KindStorm))
	for _, st := range storms {
		if st.Misc == nil {
			st.Misc = &model.Misc{}
		}
		st.Misc.StormStrength--
		if st.Misc.StormStrength > 0 {
			continue
		}
		st.Misc.StormStrength = 0
		DissipateStorm(e, st.ID, true)
	}
}

// stormMove executes pending Direct Storm [2039] orders at month end
// (olympia/day.c:storm_move).
//
// INTENT: olympia/day.c:storm_move hardcodes "It has stopped/begun to rain."
// for every storm kind and skips ship storm checks; MoveStorm emits the right
// message for rain/wind/fog/mist and runs ShipStormCheck when rain arrives.
func stormMove(e *Engine) {
	w := e.World
	for _, st := range slices.Clone(w.ByKind(model.KindStorm)) {
		if st.Misc == nil || st.Misc.StormMove == id.Zero {
			continue
		}
		dest := st.Misc.StormMove
		st.Misc.StormMove = id.Zero
		st.Misc.NPCDir = 0
		if w.LocDepth(dest) != model.DepthProvince {
			continue
		}
		MoveStorm(e, st.ID, dest)
	}
}

func stormOwnerTouchLoc(e *Engine) {
	w := e.World
	for _, st := range w.ByKind(model.KindStorm) {
		owner := w.StormSummoner(st.ID)
		where := w.Subloc(st.ID)
		if owner != id.Zero && where != id.Zero {
			w.SetKnown(owner, where)
		}
	}
}

func isNaturalWeatherProvince(w *world.World, loc *model.Entity) bool {
	if world.LocDepthOf(loc.Kind, loc.Subkind) != model.DepthProvince {
		return false
	}
	if loc.Subkind == model.SubMineShaft || loc.Subkind == model.SubCloud {
		return false
	}
	reg := w.Region(loc.ID)
	if reg != id.Zero && (reg == w.System.FaeryRegion || reg == w.System.HadesRegion || reg == w.System.CloudRegion) {
		return false
	}
	return true
}

func countWeatherProvinces(w *world.World) int {
	n := 0
	for _, loc := range w.ByKind(model.KindLoc) {
		if isNaturalWeatherProvince(w, loc) {
			n++
		}
	}
	return n
}

func createSomeStorms(e *Engine, num int, sk model.Subkind) {
	if num <= 0 {
		return
	}
	w := e.World
	var cands []id.EntityID
	for _, loc := range w.ByKind(model.KindLoc) {
		if !isNaturalWeatherProvince(w, loc) {
			continue
		}
		if w.WeatherHere(loc.ID, sk) > 0 {
			continue
		}
		cands = append(cands, loc.ID)
	}
	for i := len(cands) - 1; i > 0; i-- {
		j, err := w.System.RNG.Range(0, i)
		if err != nil {
			break
		}
		cands[i], cands[j] = cands[j], cands[i]
	}
	for i := 0; i < len(cands) && i < num; i++ {
		str, err := w.System.RNG.Range(2, 3)
		if err != nil {
			str = 2
		}
		NewStorm(e, id.Zero, sk, str, cands[i])
	}
}

// NaturalWeather generates seasonal natural storms across the world
// (olympia/storm.c:natural_weather).
func NaturalWeather(e *Engine) {
	n := countWeatherProvinces(e.World) / 32 // nprov / 4 / 2 / 4
	if n <= 0 {
		return
	}
	switch e.World.System.Clock.Month() {
	case 0: // Fierce winds
		createSomeStorms(e, n, model.SubFog)
		createSomeStorms(e, n, model.SubWind)
	case 1: // Snowmelt
		createSomeStorms(e, n, model.SubFog)
		createSomeStorms(e, n, model.SubRain)
	case 2: // Blossom bloom
	case 3: // Sunsear
		createSomeStorms(e, n, model.SubRain)
	case 4: // Thunder and rain
		createSomeStorms(e, n*2, model.SubRain)
	case 5: // Harvest
	case 6: // Waning days
		createSomeStorms(e, n, model.SubRain)
		createSomeStorms(e, n, model.SubFog)
		createSomeStorms(e, n, model.SubRain)
	case 7: // Dark night
		createSomeStorms(e, n, model.SubWind)
	}
}
