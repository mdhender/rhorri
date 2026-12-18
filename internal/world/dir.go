// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// RegionRow extracts the row coordinate (0..99) from an overworld province ID
// (olympia/dir.c:region_row).
func RegionRow(eid id.EntityID) int {
	return (int(eid) / 100) % 100
}

// RegionCol extracts the column coordinate (0..99) from an overworld province ID
// (olympia/dir.c:region_col).
func RegionCol(eid id.EntityID) int {
	return int(eid) % 100
}

// RCToProvince converts a (row, col) grid coordinate (each in 0..99) to its
// canonical Olympia province EntityID (olympia/dir.c:rc_to_region).
func RCToProvince(row, col int) (id.EntityID, error) {
	if row < 0 || row >= 100 || col < 0 || col >= 100 {
		return id.Zero, fmt.Errorf("world: province coordinate (%d, %d) out of range [0, 99]", row, col)
	}
	return id.MinProvince + id.EntityID(row*100+col), nil
}

// LOSProvinceDistance computes the Manhattan distance between the provinces of
// a and b on the wrapping world map (olympia/dir.c:los_province_distance).
func (w *World) LOSProvinceDistance(a, b id.EntityID) int {
	pa := w.Province(a)
	pb := w.Province(b)
	if pa == id.Zero || pb == id.Zero {
		return 0
	}

	ra := RegionRow(pa)
	rb := RegionRow(pb)
	ca := RegionCol(pa)
	cb := RegionCol(pb)

	r1, r2 := min(ra, rb), max(ra, rb)
	c1, c2 := min(ca, cb), max(ca, cb)

	d1 := r2 - r1
	if w.System.MapHeight > 0 && d1 > (r1+w.System.MapHeight)-r2 {
		d1 = (r1 + w.System.MapHeight) - r2
	}
	d2 := c2 - c1
	if w.System.MapWidth > 0 && d2 > (c1+w.System.MapWidth)-c2 {
		d2 = (c1 + w.System.MapWidth) - c2
	}
	return d1 + d2
}

// LocationDirection returns the adjacent province ID in direction dir
// (N, E, S, W, Up, Down), or id.Zero if none exists (olympia/dir.c:location_direction).
func (w *World) LocationDirection(where id.EntityID, dir model.Direction) id.EntityID {
	e, ok := w.Get(where)
	if !ok || e.Loc == nil {
		return id.Zero
	}
	if dir == model.DirUp {
		return e.Loc.Up
	}
	if dir == model.DirDown {
		return e.Loc.Down
	}
	idx := cardinalIndex(dir)
	if idx < 0 {
		return id.Zero
	}
	return e.Loc.Exits[idx]
}

// SetExit sets a directional exit (N, E, S, W, Up, Down) on location where.
func (w *World) SetExit(where id.EntityID, dir model.Direction, dest id.EntityID) error {
	e, ok := w.Get(where)
	if !ok {
		return fmt.Errorf("world: set_exit: location %s not found", where)
	}
	if e.Kind != model.KindLoc {
		return fmt.Errorf("world: set_exit: %s has kind %s, want loc", where, e.Kind)
	}
	idx := cardinalIndex(dir)
	if idx < 0 && dir != model.DirUp && dir != model.DirDown {
		return fmt.Errorf("world: set_exit: %s is not a province exit direction", dir)
	}
	if dest != id.Zero {
		d, ok := w.Get(dest)
		if !ok {
			return fmt.Errorf("world: set_exit: destination %s not found", dest)
		}
		if d.Kind != model.KindLoc {
			return fmt.Errorf("world: set_exit: destination %s has kind %s, want loc", dest, d.Kind)
		}
	}
	if e.Loc == nil {
		e.Loc = &model.Location{}
	}
	switch dir {
	case model.DirUp:
		e.Loc.Up = dest
	case model.DirDown:
		e.Loc.Down = dest
	default:
		e.Loc.Exits[idx] = dest
	}
	return nil
}

func cardinalIndex(dir model.Direction) int {
	switch dir {
	case model.DirNorth:
		return 0
	case model.DirEast:
		return 1
	case model.DirSouth:
		return 2
	case model.DirWest:
		return 3
	default:
		return -1
	}
}

// ExitDistance returns the base travel time in days between two adjacent
// locations (olympia/dir.c:exit_distance).
func (w *World) ExitDistance(loc1, loc2 id.EntityID) int {
	e1, ok1 := w.Get(loc1)
	e2, ok2 := w.Get(loc2)
	if !ok1 || !ok2 {
		return 0
	}

	if e1.Subkind == model.SubHadesPit || e2.Subkind == model.SubHadesPit {
		return 28
	}
	if e1.Subkind == model.SubMineShaft || e1.Subkind == model.SubMineShaftNotDone ||
		e2.Subkind == model.SubMineShaft || e2.Subkind == model.SubMineShaftNotDone {
		return 0
	}

	if LocDepthOf(e1.Kind, e1.Subkind) > LocDepthOf(e2.Kind, e2.Subkind) {
		loc1, loc2 = loc2, loc1
		e1, e2 = e2, e1
	}

	d2 := LocDepthOf(e2.Kind, e2.Subkind)
	if d2 == model.DepthBuild {
		return 0
	}
	if d2 == model.DepthSubloc {
		return 1
	}

	if (e1.Subkind == model.SubOcean && e2.Subkind != model.SubOcean) ||
		(e1.Subkind != model.SubOcean && e2.Subkind == model.SubOcean) {
		return 2
	}

	p1 := w.Province(loc1)
	p2 := w.Province(loc2)
	if p1 != id.Zero && p2 != id.Zero && p1 != p2 {
		e1, _ = w.Get(p1)
		e2, _ = w.Get(p2)
	}

	switch e2.Subkind {
	case model.SubOcean:
		if e1.Loc != nil && e1.Loc.SeaLane && e2.Loc != nil && e2.Loc.SeaLane {
			return 5
		}
		return 6
	case model.SubMountain:
		return 10
	case model.SubForest:
		return 8
	case model.SubSwamp:
		return 14
	case model.SubDesert:
		return 8
	case model.SubPlain, model.SubUnder, model.SubCloud:
		return 7
	default:
		return 1
	}
}

// IsPortCity reports whether where is a city in a non-mountain coastal province
// (olympia/dir.c:is_port_city).
func (w *World) IsPortCity(where id.EntityID) bool {
	e, ok := w.Get(where)
	if !ok || e.Subkind != model.SubCity {
		return false
	}
	provID := w.Province(where)
	prov, ok := w.Get(provID)
	if !ok || prov.Subkind == model.SubMountain {
		return false
	}
	for _, dir := range []model.Direction{model.DirNorth, model.DirEast, model.DirSouth, model.DirWest} {
		if adj := w.LocationDirection(provID, dir); adj != id.Zero {
			if ae, ok := w.Get(adj); ok && ae.Subkind == model.SubOcean {
				return true
			}
		}
	}
	return false
}

// ProvinceHasPortCity returns the port city inside province where, or id.Zero.
func (w *World) ProvinceHasPortCity(where id.EntityID) id.EntityID {
	e, ok := w.Get(where)
	if !ok || LocDepthOf(e.Kind, e.Subkind) != model.DepthProvince {
		return id.Zero
	}
	for _, childID := range e.Here {
		if c, ok := w.Get(childID); ok && c.Subkind == model.SubCity && w.IsPortCity(childID) {
			return childID
		}
	}
	return id.Zero
}

// ExitView describes a single navigable or blocked exit from a location
// (struct exit_view in olympia/dir.h).
type ExitView struct {
	Orig         id.EntityID
	Destination  id.EntityID
	Direction    model.Direction
	Distance     int
	Road         id.EntityID
	Inside       id.EntityID // destination region when crossing region boundaries
	Water        bool
	Impassable   bool
	Hidden       bool
	OrigHidden   bool
	DestHidden   bool
	MagicBarrier bool
	InTransit    bool
	HadesCost    int
}

// ExitsFromLocNSEW returns cardinal (N, E, S, W) exits from province where
// (olympia/dir.c:exits_from_loc_nsew).
func (w *World) ExitsFromLocNSEW(who, where id.EntityID) []ExitView {
	if w.LocDepth(where) != model.DepthProvince {
		return nil
	}
	var out []ExitView
	for _, dir := range []model.Direction{model.DirNorth, model.DirEast, model.DirSouth, model.DirWest} {
		if dest := w.LocationDirection(where, dir); dest != id.Zero {
			w.appendProvinceExit(who, where, dest, dir, &out)
		}
	}
	return out
}

// ExitsFromLoc returns all exits from where (cardinal, in/out, links, ships,
// and roads) in deterministic order (olympia/dir.c:exits_from_loc).
func (w *World) ExitsFromLoc(who, where id.EntityID) []ExitView {
	e, ok := w.Get(where)
	if !ok {
		return nil
	}
	var out []ExitView
	switch LocDepthOf(e.Kind, e.Subkind) {
	case model.DepthProvince:
		for _, dir := range []model.Direction{model.DirNorth, model.DirEast, model.DirSouth, model.DirWest, model.DirUp, model.DirDown} {
			if dest := w.LocationDirection(where, dir); dest != id.Zero {
				w.appendProvinceExit(who, where, dest, dir, &out)
			}
		}
		for _, childID := range e.Here {
			if w.IsLocOrShip(childID) {
				w.appendProvinceExit(who, where, childID, model.DirIn, &out)
			}
		}
		if e.Subloc != nil {
			for _, lf := range e.Subloc.LinkFrom {
				if lf != id.Zero {
					w.appendProvinceExit(who, where, lf, model.DirIn, &out)
				}
			}
		}

	case model.DepthSubloc:
		if w.IsPortCity(where) {
			provID := w.Province(where)
			for _, dir := range []model.Direction{model.DirNorth, model.DirEast, model.DirSouth, model.DirWest} {
				if dest := w.LocationDirection(provID, dir); dest != id.Zero {
					if de, ok := w.Get(dest); ok && de.Subkind == model.SubOcean {
						w.appendProvinceExit(who, where, dest, dir, &out)
					}
				}
			}
		}
		for _, childID := range e.Here {
			if w.IsLocOrShip(childID) {
				w.appendProvinceExit(who, where, childID, model.DirIn, &out)
			}
		}
		if e.Where != id.Zero {
			if parent, ok := w.Get(e.Where); ok && parent.Subkind != model.SubRegion {
				w.appendProvinceExit(who, where, e.Where, model.DirOut, &out)
			}
		}
		if e.Subloc != nil {
			for _, lt := range e.Subloc.LinkTo {
				if lt != id.Zero {
					w.appendProvinceExit(who, where, lt, model.DirNone, &out)
				}
			}
		}

	case model.DepthBuild:
		if e.Where != id.Zero {
			w.appendProvinceExit(who, where, e.Where, model.DirOut, &out)
		}
		if w.IsShip(where) && e.Where != id.Zero {
			if outer, ok := w.Get(e.Where); ok {
				for _, sib := range outer.Here {
					if sib != where && w.IsShip(sib) {
						w.appendProvinceExit(who, where, sib, model.DirNone, &out)
					}
				}
			}
		}
	}

	w.appendRoadExits(who, where, &out)
	return out
}

func (w *World) appendProvinceExit(who, where, dest id.EntityID, dir model.Direction, out *[]ExitView) {
	we, ok1 := w.Get(where)
	de, ok2 := w.Get(dest)
	if !ok1 || !ok2 {
		return
	}

	v := ExitView{
		Orig:        where,
		Destination: dest,
		Direction:   dir,
		Distance:    w.ExitDistance(where, dest),
	}

	if w.IsShip(where) && de.Subkind == model.SubOcean {
		v.Impassable = true
	}
	if (we.Subkind == model.SubOcean && !w.IsShip(dest)) || de.Subkind == model.SubOcean {
		v.Water = true
	}
	if LocDepthOf(we.Kind, we.Subkind) == model.DepthProvince &&
		de.Subkind == model.SubOcean &&
		w.ProvinceHasPortCity(where) != id.Zero {
		v.Impassable = true
	}
	if de.Subkind == model.SubMineCollapsed {
		v.Impassable = true
	}

	// Water -> land with a port city adds an exit directly into the port city.
	if we.Subkind == model.SubOcean &&
		de.Subkind != model.SubOcean &&
		de.Subkind != model.SubMountain &&
		LocDepthOf(de.Kind, de.Subkind) == model.DepthProvince {
		if port := w.ProvinceHasPortCity(dest); port != id.Zero {
			v.Impassable = true
			w.appendProvinceExit(who, where, port, dir, out)
		}
	}

	if (we.Subkind == model.SubMountain && de.Subkind == model.SubOcean) ||
		(we.Subkind == model.SubOcean && de.Subkind == model.SubMountain) {
		v.Impassable = true
	}
	if (dir == model.DirUp || dir == model.DirDown) &&
		(we.Subkind == model.SubCloud || de.Subkind == model.SubCloud) {
		v.Impassable = true
	}

	if we.Loc != nil && we.Loc.Hidden {
		v.OrigHidden = true
	}
	if de.Loc != nil && de.Loc.Hidden {
		v.DestHidden = true
		if dir != model.DirOut && !w.IsKnown(who, dest) {
			v.Hidden = true
		}
	}
	if dir == model.DirIn &&
		LocDepthOf(we.Kind, we.Subkind) == model.DepthProvince &&
		(w.WeatherHere(where, model.SubFog) > 0 || w.WeatherHere(where, model.SubMist) > 0) &&
		!w.IsKnown(who, dest) {
		v.Hidden = true
	}

	rFrom := w.Region(where)
	rTo := w.Region(dest)
	if rFrom != rTo {
		v.Inside = rTo
		if w.System.HadesRegion != id.Zero && rFrom != w.System.HadesRegion && rTo == w.System.HadesRegion {
			v.HadesCost = 100
		}
	}

	if w.HasLocBarrier(dest) && dir != model.DirOut {
		v.Impassable = true
		v.MagicBarrier = true
	}

	*out = append(*out, v)
}

// HasLocBarrier reports whether loc currently has an active magical barrier
// (either legacy Loc.Barrier or EffectMagicBarrier) (olympia/oly.h:loc_barrier).
func (w *World) HasLocBarrier(loc id.EntityID) bool {
	if de, ok := w.Get(loc); ok && de.Loc != nil && de.Loc.Barrier > 0 {
		return true
	}
	return w.GetEffect(loc, model.EffectMagicBarrier, 0) > 0
}

func (w *World) appendRoadExits(who, where id.EntityID, out *[]ExitView) {
	we, ok := w.Get(where)
	if !ok {
		return
	}
	for _, childID := range we.Here {
		road, ok := w.Get(childID)
		if !ok || road.Kind != model.KindRoad || road.Gate == nil {
			continue
		}
		dest := road.Gate.ToLoc
		de, ok := w.Get(dest)
		if !ok {
			continue
		}
		v := ExitView{
			Orig:        where,
			Destination: dest,
			Distance:    w.ExitDistance(where, dest),
			Road:        childID,
		}
		if (we.Subkind == model.SubMountain && de.Subkind == model.SubCloud) ||
			(we.Subkind == model.SubCloud && de.Subkind == model.SubMountain) {
			v.Impassable = true
		}
		if road.Gate.RoadHidden {
			v.OrigHidden = true
			v.DestHidden = true
			if !w.IsKnown(who, childID) {
				v.Hidden = true
			}
		}
		if rFrom, rTo := w.Region(where), w.Region(dest); rFrom != rTo {
			v.Inside = rTo
		}
		if we.Subkind == model.SubOcean || de.Subkind == model.SubOcean {
			v.Water = true
		}
		if w.HasLocBarrier(dest) {
			v.Impassable = true
			v.MagicBarrier = true
		}
		*out = append(*out, v)
	}
}

// CreateGate allocates a gate placed at from pointing to to with an optional
// seal key (mapgen/mapgen.c:new_gate, olympia/gate.c).
func (w *World) CreateGate(from, to id.EntityID, sealKey int) (*model.Entity, error) {
	if _, ok := w.Get(from); !ok {
		return nil, fmt.Errorf("world: create_gate: origin %s not found", from)
	}
	dest, ok := w.Get(to)
	if !ok {
		return nil, fmt.Errorf("world: create_gate: destination %s not found", to)
	}
	if dest.Kind != model.KindLoc && dest.Kind != model.KindShip {
		return nil, fmt.Errorf("world: create_gate: destination %s has kind %s", to, dest.Kind)
	}
	g, err := w.Alloc(model.KindGate, model.SubNone, false)
	if err != nil {
		return nil, err
	}
	g.Gate = &model.Gate{
		ToLoc:   to,
		SealKey: sealKey,
	}
	if err := w.SetWhere(g.ID, from); err != nil {
		_ = w.Remove(g.ID)
		return nil, err
	}
	return g, nil
}

// GatesHere returns all gate entities directly located at where.
func (w *World) GatesHere(where id.EntityID) []*model.Entity {
	e, ok := w.Get(where)
	if !ok {
		return nil
	}
	var out []*model.Entity
	for _, childID := range e.Here {
		if c, ok := w.Get(childID); ok && c.Kind == model.KindGate {
			out = append(out, c)
		}
	}
	return out
}

// ProvinceGateHere returns the first gate anywhere inside where (including
// sublocations), or id.Zero (olympia/gate.c:province_gate_here).
func (w *World) ProvinceGateHere(where id.EntityID) id.EntityID {
	for _, eid := range w.AllHere(where) {
		if c, ok := w.Get(eid); ok && c.Kind == model.KindGate {
			return eid
		}
	}
	return id.Zero
}

// CreateRoad allocates a one-way road entity placed at from pointing to to
// (mapgen/mapgen.c:add_road).
func (w *World) CreateRoad(from, to id.EntityID, name string, hidden bool) (*model.Entity, error) {
	if _, ok := w.Get(from); !ok {
		return nil, fmt.Errorf("world: create_road: origin %s not found", from)
	}
	dest, ok := w.Get(to)
	if !ok {
		return nil, fmt.Errorf("world: create_road: destination %s not found", to)
	}
	if dest.Kind != model.KindLoc && dest.Kind != model.KindShip {
		return nil, fmt.Errorf("world: create_road: destination %s has kind %s", to, dest.Kind)
	}
	r, err := w.Alloc(model.KindRoad, model.SubNone, false)
	if err != nil {
		return nil, err
	}
	r.Name = name
	r.Gate = &model.Gate{
		ToLoc:      to,
		RoadHidden: hidden,
	}
	if err := w.SetWhere(r.ID, from); err != nil {
		_ = w.Remove(r.ID)
		return nil, err
	}
	return r, nil
}

// LinkRoads creates a pair of matching roads between a and b
// (mapgen/mapgen.c:link_roads).
func (w *World) LinkRoads(a, b id.EntityID, name string, hidden bool) (*model.Entity, *model.Entity, error) {
	r1, err := w.CreateRoad(a, b, name, hidden)
	if err != nil {
		return nil, nil, err
	}
	r2, err := w.CreateRoad(b, a, name, hidden)
	if err != nil {
		_ = w.SetWhere(r1.ID, id.Zero)
		_ = w.Remove(r1.ID)
		return nil, nil, err
	}
	return r1, r2, nil
}
