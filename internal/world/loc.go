// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// LocDepthOf returns the hierarchy depth of an entity from its kind and subkind
// (olympia/u.c:loc_depth).
func LocDepthOf(kind model.Kind, sk model.Subkind) model.LocDepth {
	if kind == model.KindShip {
		return model.DepthBuild
	}
	if kind != model.KindLoc {
		return model.DepthNone
	}
	switch sk {
	case model.SubRegion:
		return model.DepthRegion
	case model.SubOcean, model.SubForest, model.SubPlain, model.SubMountain,
		model.SubDesert, model.SubSwamp, model.SubUnder, model.SubCloud:
		return model.DepthProvince
	case model.SubCastle, model.SubCastleNotDone,
		model.SubTower, model.SubTowerNotDone,
		model.SubTemple, model.SubTempleNotDone,
		model.SubInn, model.SubInnNotDone,
		model.SubMine, model.SubMineNotDone, model.SubMineCollapsed,
		model.SubMineShaft, model.SubMineShaftNotDone,
		model.SubGuild,
		model.SubCityNotDone,
		model.SubOrcStronghold, model.SubOrcStrongholdNotDone,
		model.SubGalley, model.SubGalleyNotDone,
		model.SubRoundship, model.SubRoundshipNotDone,
		model.SubRaft, model.SubRaftNotDone,
		model.SubShip, model.SubShipNotDone,
		model.SubGhostShip:
		return model.DepthBuild
	default:
		return model.DepthSubloc
	}
}

// LocDepth returns the hierarchy depth of entity eid.
func (w *World) LocDepth(eid id.EntityID) model.LocDepth {
	e, ok := w.Get(eid)
	if !ok {
		return model.DepthNone
	}
	return LocDepthOf(e.Kind, e.Subkind)
}

// IsShip reports whether eid is a ship entity (complete or in progress).
func (w *World) IsShip(eid id.EntityID) bool {
	e, ok := w.Get(eid)
	if !ok {
		return false
	}
	if e.Kind == model.KindShip {
		return true
	}
	switch e.Subkind {
	case model.SubGalley, model.SubGalleyNotDone,
		model.SubRoundship, model.SubRoundshipNotDone,
		model.SubRaft, model.SubRaftNotDone,
		model.SubShip, model.SubShipNotDone,
		model.SubGhostShip:
		return true
	default:
		return false
	}
}

// IsLocOrShip reports whether eid is a location or ship entity.
func (w *World) IsLocOrShip(eid id.EntityID) bool {
	e, ok := w.Get(eid)
	if !ok {
		return false
	}
	return e.Kind == model.KindLoc || e.Kind == model.KindShip
}

// Region walks upward from eid and returns its enclosing region, or id.Zero.
// (olympia/loc.c:region)
func (w *World) Region(eid id.EntityID) id.EntityID {
	cur := eid
	for steps := 0; cur != id.Zero && steps < 64; steps++ {
		e, ok := w.Get(cur)
		if !ok {
			return id.Zero
		}
		if e.Kind == model.KindLoc && LocDepthOf(e.Kind, e.Subkind) == model.DepthRegion {
			return cur
		}
		cur = e.Where
	}
	return id.Zero
}

// Province walks upward from eid and returns its enclosing province, or id.Zero.
// (olympia/loc.c:province)
func (w *World) Province(eid id.EntityID) id.EntityID {
	cur := eid
	for steps := 0; cur != id.Zero && steps < 64; steps++ {
		e, ok := w.Get(cur)
		if !ok {
			return id.Zero
		}
		if e.Kind == model.KindLoc && LocDepthOf(e.Kind, e.Subkind) == model.DepthProvince {
			return cur
		}
		cur = e.Where
	}
	return id.Zero
}

// Subloc returns the immediate enclosing location or ship of eid, irrespective
// of stacking (olympia/loc.c:subloc).
func (w *World) Subloc(eid id.EntityID) id.EntityID {
	cur := eid
	for steps := 0; cur != id.Zero && steps < 64; steps++ {
		e, ok := w.Get(cur)
		if !ok {
			return id.Zero
		}
		cur = e.Where
		if cur == id.Zero {
			return id.Zero
		}
		parent, ok := w.Get(cur)
		if !ok {
			return id.Zero
		}
		if parent.Kind == model.KindLoc || parent.Kind == model.KindShip {
			return cur
		}
	}
	return id.Zero
}

// ViewLoc steps outward from eid to the viewing location level: province,
// guild, city, graveyard, or faery hill (olympia/loc.c:viewloc).
func (w *World) ViewLoc(eid id.EntityID) id.EntityID {
	cur := eid
	for steps := 0; cur != id.Zero && steps < 64; steps++ {
		e, ok := w.Get(cur)
		if !ok {
			return id.Zero
		}
		if LocDepthOf(e.Kind, e.Subkind) == model.DepthProvince ||
			e.Subkind == model.SubGuild ||
			e.Subkind == model.SubCity ||
			e.Subkind == model.SubGraveyard ||
			e.Subkind == model.SubFaeryHill {
			return cur
		}
		cur = e.Where
	}
	return id.Zero
}

// SomewhereInside reports whether inner is strictly contained (directly or
// transitively) inside outer (olympia/loc.c:somewhere_inside).
func (w *World) SomewhereInside(outer, inner id.EntityID) bool {
	if outer == id.Zero || inner == id.Zero || outer == inner {
		return false
	}
	cur := inner
	for steps := 0; cur != id.Zero && steps < 64; steps++ {
		e, ok := w.Get(cur)
		if !ok {
			return false
		}
		cur = e.Where
		if cur == outer {
			return true
		}
	}
	return false
}

// InHereList reports whether child is directly present in locID's Here slice.
func (w *World) InHereList(locID, child id.EntityID) bool {
	e, ok := w.Get(locID)
	if !ok {
		return false
	}
	return slices.Contains(e.Here, child)
}

// AllHere returns all entities contained directly or transitively inside who,
// in deterministic pre-order traversal (olympia/loc.c:all_here).
func (w *World) AllHere(who id.EntityID) []id.EntityID {
	e, ok := w.Get(who)
	if !ok {
		return nil
	}
	var out []id.EntityID
	var visit func(id.EntityID)
	visit = func(cur id.EntityID) {
		out = append(out, cur)
		ce, ok := w.Get(cur)
		if !ok {
			return
		}
		for _, child := range ce.Here {
			visit(child)
		}
	}
	for _, child := range e.Here {
		visit(child)
	}
	return out
}

// AllCharHere returns all character entities contained directly or transitively
// inside who (olympia/loc.c:all_char_here).
func (w *World) AllCharHere(who id.EntityID) []id.EntityID {
	e, ok := w.Get(who)
	if !ok {
		return nil
	}
	var out []id.EntityID
	var visit func(id.EntityID)
	visit = func(cur id.EntityID) {
		ce, ok := w.Get(cur)
		if !ok || ce.Kind != model.KindChar {
			return
		}
		out = append(out, cur)
		for _, child := range ce.Here {
			visit(child)
		}
	}
	for _, child := range e.Here {
		visit(child)
	}
	return out
}

// SublocHere returns the first direct child location of where with subkind sk,
// or id.Zero if none exists (olympia/loc.c:subloc_here).
func (w *World) SublocHere(where id.EntityID, sk model.Subkind) id.EntityID {
	e, ok := w.Get(where)
	if !ok {
		return id.Zero
	}
	for _, childID := range e.Here {
		if c, ok := w.Get(childID); ok && c.Kind == model.KindLoc && c.Subkind == sk {
			return childID
		}
	}
	return id.Zero
}

// CityHere returns the city directly inside where, or id.Zero (olympia/loc.h:city_here).
func (w *World) CityHere(where id.EntityID) id.EntityID {
	return w.SublocHere(where, model.SubCity)
}

// CountLocStructures counts direct child locations of where having subkind a or b
// (olympia/loc.c:count_loc_structures).
func (w *World) CountLocStructures(where id.EntityID, a, b model.Subkind) int {
	e, ok := w.Get(where)
	if !ok {
		return 0
	}
	sum := 0
	for _, childID := range e.Here {
		if c, ok := w.Get(childID); ok && c.Kind == model.KindLoc && (c.Subkind == a || c.Subkind == b) {
			sum++
		}
	}
	return sum
}

// SetWhere moves who into newLoc (or removes it from its current parent when
// newLoc == id.Zero), maintaining bidirectional Here lists and rejecting cycles.
//
// INTENT: olympia/loc.c:set_where only asserts who != new_loc and notes in a
// comment that a full ancestry cycle check should be added. SetWhere enforces
// the full cycle check and returns an error instead of aborting.
func (w *World) SetWhere(who, newLoc id.EntityID) error {
	e, ok := w.Get(who)
	if !ok {
		return fmt.Errorf("world: set_where: entity %s not found", who)
	}
	if who == newLoc {
		return fmt.Errorf("world: set_where: cannot place %s inside itself", who)
	}
	if newLoc != id.Zero {
		if _, ok := w.Get(newLoc); !ok {
			return fmt.Errorf("world: set_where: destination %s not found", newLoc)
		}
		if w.SomewhereInside(who, newLoc) {
			return fmt.Errorf("world: set_where: placing %s inside %s would create a containment cycle", who, newLoc)
		}
	}

	oldLoc := e.Where
	if oldLoc == newLoc {
		if newLoc != id.Zero {
			parent, _ := w.Get(newLoc)
			if !slices.Contains(parent.Here, who) {
				parent.Here = append(parent.Here, who)
			}
		}
		return nil
	}

	if oldLoc != id.Zero {
		if oldParent, ok := w.Get(oldLoc); ok {
			oldParent.Here = removeID(oldParent.Here, who)
			// Reset subloc entry fees when the last entity leaves (olympia/loc.c:254-263).
			if len(oldParent.Here) == 0 && oldParent.Subloc != nil && oldParent.Subloc.Control != nil {
				oldParent.Subloc.Control.Weight = 0
				oldParent.Subloc.Control.Nobles = 0
				oldParent.Subloc.Control.Men = 0
			}
		}
	}

	if newLoc != id.Zero {
		newParent, _ := w.Get(newLoc)
		if !slices.Contains(newParent.Here, who) {
			newParent.Here = append(newParent.Here, who)
		}
	}

	e.Where = newLoc
	return nil
}

// SetLord sets unitID's owning player to lordID, maintaining bidirectional
// Char.Lord <-> Player.Units links.
func (w *World) SetLord(unitID, lordID id.EntityID) error {
	u, ok := w.Get(unitID)
	if !ok {
		return fmt.Errorf("world: set_lord: unit %s not found", unitID)
	}
	if u.Kind != model.KindChar || u.Char == nil {
		return fmt.Errorf("world: set_lord: %s is not a character", unitID)
	}
	if lordID != id.Zero {
		lord, ok := w.Get(lordID)
		if !ok {
			return fmt.Errorf("world: set_lord: lord %s not found", lordID)
		}
		if lord.Kind != model.KindPlayer || lord.Player == nil {
			return fmt.Errorf("world: set_lord: %s is not a player", lordID)
		}
	}

	oldLord := u.Char.Lord
	if oldLord != id.Zero && oldLord != lordID {
		if p, ok := w.Get(oldLord); ok && p.Player != nil {
			p.Player.Units = removeID(p.Player.Units, unitID)
		}
	}
	if lordID != id.Zero {
		lord, _ := w.Get(lordID)
		if !slices.Contains(lord.Player.Units, unitID) {
			lord.Player.Units = append(lord.Player.Units, unitID)
		}
	}
	u.Char.Lord = lordID
	return nil
}

// HasItem returns the quantity of itemID held by eid.
func (w *World) HasItem(eid, itemID id.EntityID) int {
	e, ok := w.Get(eid)
	if !ok {
		return 0
	}
	for _, it := range e.Items {
		if it.Item == itemID {
			return it.Qty
		}
	}
	return 0
}

// AddItem adds qty (> 0) of itemID to eid's inventory, keeping Items sorted by Item ID.
func (w *World) AddItem(eid, itemID id.EntityID, qty int) error {
	if qty < 0 {
		return fmt.Errorf("world: add_item: negative qty %d", qty)
	}
	if qty == 0 {
		return nil
	}
	e, ok := w.Get(eid)
	if !ok {
		return fmt.Errorf("world: add_item: entity %s not found", eid)
	}
	if !itemID.IsValid() {
		return fmt.Errorf("world: add_item: invalid item id %d", itemID)
	}
	for i := range e.Items {
		if e.Items[i].Item == itemID {
			e.Items[i].Qty += qty
			return nil
		}
	}
	e.Items = append(e.Items, model.ItemEntry{Item: itemID, Qty: qty})
	slices.SortFunc(e.Items, func(a, b model.ItemEntry) int {
		if a.Item < b.Item {
			return -1
		}
		if a.Item > b.Item {
			return 1
		}
		return 0
	})
	return nil
}

// SubItem removes up to qty of itemID from eid's inventory, returning the
// amount actually removed.
func (w *World) SubItem(eid, itemID id.EntityID, qty int) int {
	if qty <= 0 {
		return 0
	}
	e, ok := w.Get(eid)
	if !ok {
		return 0
	}
	for i := range e.Items {
		if e.Items[i].Item == itemID {
			taken := min(qty, e.Items[i].Qty)
			e.Items[i].Qty -= taken
			if e.Items[i].Qty == 0 {
				e.Items = slices.Delete(e.Items, i, i+1)
			}
			return taken
		}
	}
	return 0
}

// SetKnown marks targetID as known by playerID (or character's owning player).
func (w *World) SetKnown(who, targetID id.EntityID) {
	if who == id.Zero || targetID == id.Zero {
		return
	}
	p := w.resolvePlayer(who)
	if p == nil || p.Player == nil {
		return
	}
	if slices.Contains(p.Player.Known, targetID) {
		return
	}
	p.Player.Known = append(p.Player.Known, targetID)
	id.Sort(p.Player.Known)
}

// IsKnown reports whether targetID is known by who (a player or character).
func (w *World) IsKnown(who, targetID id.EntityID) bool {
	if who == id.Zero || targetID == id.Zero {
		return false
	}
	p := w.resolvePlayer(who)
	if p == nil || p.Player == nil {
		return false
	}
	return slices.Contains(p.Player.Known, targetID)
}

func (w *World) resolvePlayer(who id.EntityID) *model.Entity {
	e, ok := w.Get(who)
	if !ok {
		return nil
	}
	if e.Kind == model.KindPlayer {
		return e
	}
	if e.Kind == model.KindChar && e.Char != nil && e.Char.Lord != id.Zero {
		p, ok := w.Get(e.Char.Lord)
		if ok && p.Kind == model.KindPlayer {
			return p
		}
	}
	return nil
}

func removeID(list []id.EntityID, target id.EntityID) []id.EntityID {
	for i, v := range list {
		if v == target {
			return slices.Delete(list, i, i+1)
		}
	}
	return list
}

// ReportLocations lists, in ID order, the locations pl's turn report
// describes: the one each of its nobles is directly in.
func (w *World) ReportLocations(pl id.EntityID) []id.EntityID {
	pe, ok := w.Get(pl)
	if !ok || pe.Player == nil {
		return nil
	}
	var locs []id.EntityID
	for _, uid := range pe.Player.Units {
		if u, ok := w.Get(uid); !ok || u.Char == nil {
			continue
		}
		if loc := w.Subloc(uid); loc != id.Zero && !slices.Contains(locs, loc) {
			locs = append(locs, loc)
		}
	}
	id.Sort(locs)
	return locs
}

// LocationReaders lists, in ID order, the players whose turn report
// describes loc (ReportLocations).
func (w *World) LocationReaders(loc id.EntityID) []id.EntityID {
	var out []id.EntityID
	for _, pl := range w.ByKind(model.KindPlayer) {
		if slices.Contains(w.ReportLocations(pl.ID), loc) {
			out = append(out, pl.ID)
		}
	}
	id.Sort(out)
	return out
}
