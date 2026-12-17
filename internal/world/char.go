// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// Default noble base weight and carrying capacity (olympia/move.c:determine_unit_weights).
const (
	NobleBaseWeight  = 100
	NobleBaseLandCap = 100
)

// Weights holds the carrying capacity and load of a unit or stack
// (struct weights in olympia/move.c).
type Weights struct {
	TotalWeight int
	LandCap     int
	RideCap     int
	FlyCap      int
	LandWeight  int
	RideWeight  int
	FlyWeight   int
	Animals     int
}

// NewChar allocates and initializes a new character entity, placing it in where
// (or stacking it beneath where if where is a character) and swearing it to pl
// (olympia/u.c:new_char).
func (w *World) NewChar(sk model.Subkind, unitItem, where id.EntityID, health int, pl id.EntityID, loyKind model.LoyaltyKind, loyRate int, name string) (*model.Entity, error) {
	e, err := w.Alloc(model.KindChar, sk, true)
	if err != nil {
		return nil, err
	}
	e.Name = name
	ch := &model.Character{
		UnitItem:    unitItem,
		Health:      health,
		BreakPoint:  50,
		LoyaltyKind: loyKind,
		LoyaltyRate: loyRate,
	}
	if unitItem != id.Zero {
		if ui, ok := w.Get(unitItem); ok && ui.Item != nil && (ui.Item.Attack != 0 || ui.Item.Defense != 0) {
			ch.Attack = ui.Item.Attack
			ch.Defense = ui.Item.Defense
		}
	}
	if ch.Attack == 0 && ch.Defense == 0 && sk != model.SubGarrison {
		ch.Attack = 60
		ch.Defense = 60
	}
	e.Char = ch

	if where != id.Zero {
		if w.IsLocOrShip(where) {
			if err := w.SetWhere(e.ID, where); err != nil {
				_ = w.Remove(e.ID)
				return nil, err
			}
		} else if we, ok := w.Get(where); ok && we.Kind == model.KindChar {
			if err := w.SetWhere(e.ID, w.Subloc(where)); err != nil {
				_ = w.Remove(e.ID)
				return nil, err
			}
			if err := w.JoinStack(e.ID, where); err != nil {
				_ = w.SetWhere(e.ID, id.Zero)
				_ = w.Remove(e.ID)
				return nil, err
			}
		}
	}

	if pl != id.Zero {
		if err := w.SetLord(e.ID, pl); err != nil {
			_ = w.SetWhere(e.ID, id.Zero)
			_ = w.Remove(e.ID)
			return nil, err
		}
	}

	if w.IsNPC(e.ID) {
		ch.BreakPoint = 0
	}
	w.TouchLoc(e.ID)
	return e, nil
}

// TouchLoc marks who's current sublocation and enclosing province as known to
// who's player (olympia/loc.c:touch_loc).
func (w *World) TouchLoc(who id.EntityID) {
	if who == id.Zero {
		return
	}
	sub := w.Subloc(who)
	if sub != id.Zero {
		w.SetKnown(who, sub)
	}
	prov := w.Province(who)
	if prov != id.Zero {
		w.SetKnown(who, prov)
	}
}

// HasSkill returns who's knowledge level for skillID (olympia/use.c:has_skill).
func (w *World) HasSkill(who, skillID id.EntityID) model.SkillKnow {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return model.SkillDont
	}
	for _, sk := range e.Char.Skills {
		if sk.Skill == skillID {
			return sk.Know
		}
	}
	return model.SkillDont
}

// GetSkillEntry returns a pointer to who's SkillEntry for skillID, or nil.
func (w *World) GetSkillEntry(who, skillID id.EntityID) *model.SkillEntry {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return nil
	}
	for i := range e.Char.Skills {
		if e.Char.Skills[i].Skill == skillID {
			return &e.Char.Skills[i]
		}
	}
	return nil
}

// SetSkill sets or updates who's skill entry, keeping Char.Skills sorted by Skill ID.
func (w *World) SetSkill(who, skillID id.EntityID, know model.SkillKnow, daysStudied int) error {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return fmt.Errorf("world: set_skill: %s is not a character", who)
	}
	for i := range e.Char.Skills {
		if e.Char.Skills[i].Skill == skillID {
			if know == model.SkillDont && daysStudied == 0 {
				e.Char.Skills = slices.Delete(e.Char.Skills, i, i+1)
				return nil
			}
			e.Char.Skills[i].Know = know
			e.Char.Skills[i].DaysStudied = daysStudied
			return nil
		}
	}
	if know == model.SkillDont && daysStudied == 0 {
		return nil
	}
	e.Char.Skills = append(e.Char.Skills, model.SkillEntry{
		Skill:       skillID,
		Know:        know,
		DaysStudied: daysStudied,
	})
	slices.SortFunc(e.Char.Skills, func(a, b model.SkillEntry) int {
		if a.Skill < b.Skill {
			return -1
		}
		if a.Skill > b.Skill {
			return 1
		}
		return 0
	})
	return nil
}

// GetEffect returns the Data value of the first matching active effect on who,
// or 0 if not present (olympia/effect.c:get_effect).
func (w *World) GetEffect(who id.EntityID, effType model.EffectType, subtype int) int {
	e, ok := w.Get(who)
	if !ok {
		return 0
	}
	for _, ef := range e.Effects {
		if ef.Type == effType && (subtype == 0 || ef.Subtype == subtype) {
			return ef.Data
		}
	}
	return 0
}

// AddEffect attaches or refreshes a timed effect on who.
func (w *World) AddEffect(who id.EntityID, eff model.Effect) error {
	e, ok := w.Get(who)
	if !ok {
		return fmt.Errorf("world: add_effect: entity %s not found", who)
	}
	for i := range e.Effects {
		if e.Effects[i].Type == eff.Type && e.Effects[i].Subtype == eff.Subtype {
			e.Effects[i].Days = eff.Days
			e.Effects[i].Data = eff.Data
			return nil
		}
	}
	e.Effects = append(e.Effects, eff)
	return nil
}

// TickEffects decrements all timed effects across the world by 1 day and
// removes expired effects (Days <= 0, ignoring permanent effects with Days < 0).
func (w *World) TickEffects() {
	for _, eid := range w.IDs() {
		e := w.entities[eid]
		if len(e.Effects) == 0 {
			continue
		}
		kept := e.Effects[:0]
		for _, ef := range e.Effects {
			if ef.Days < 0 {
				kept = append(kept, ef)
				continue
			}
			ef.Days--
			if ef.Days > 0 {
				kept = append(kept, ef)
			}
		}
		if len(kept) == 0 {
			e.Effects = nil
		} else {
			e.Effects = kept
		}
	}
}

// UnitWeights calculates carrying weights and capacities for a single character
// (olympia/move.c:determine_unit_weights).
func (w *World) UnitWeights(who id.EntityID) Weights {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar {
		return Weights{}
	}

	var wt Weights
	baseWeight := NobleBaseWeight
	baseLand := NobleBaseLandCap
	if e.Char != nil && e.Char.UnitItem != id.Zero {
		if ui, ok := w.Get(e.Char.UnitItem); ok && ui.Item != nil {
			baseWeight = ui.Item.Weight
			baseLand = ui.Item.LandCap
			wt.RideCap += ui.Item.RideCap
			wt.FlyCap += ui.Item.FlyCap
		}
	}
	wt.TotalWeight += baseWeight
	wt.LandCap += baseLand
	wt.RideWeight += baseWeight
	wt.FlyWeight += baseWeight

	for _, entry := range e.Items {
		ie, ok := w.Get(entry.Item)
		if !ok || ie.Item == nil || entry.Qty <= 0 {
			continue
		}
		it := ie.Item
		itemWeight := it.Weight * entry.Qty
		wt.TotalWeight += itemWeight
		wt.LandCap += it.LandCap * entry.Qty
		wt.RideCap += it.RideCap * entry.Qty
		wt.FlyCap += it.FlyCap * entry.Qty

		if it.Animal {
			wt.Animals += entry.Qty
		}
		if it.LandCap == 0 {
			wt.LandWeight += itemWeight
		}
		if it.RideCap == 0 {
			wt.RideWeight += itemWeight
		}
		if it.FlyCap == 0 {
			wt.FlyWeight += itemWeight
		}
	}

	if w.GetEffect(who, model.EffectWeightlessness, 0) > 0 {
		wt.LandWeight = 0
		wt.RideWeight = 0
		wt.FlyWeight = 0
		wt.TotalWeight = 0
	}
	return wt
}

// StackWeights sums UnitWeights across who and every character stacked beneath
// who (olympia/move.c:determine_stack_weights).
func (w *World) StackWeights(who id.EntityID) Weights {
	var total Weights
	for _, m := range w.StackMembers(who) {
		u := w.UnitWeights(m)
		total.TotalWeight += u.TotalWeight
		total.LandCap += u.LandCap
		total.RideCap += u.RideCap
		total.FlyCap += u.FlyCap
		total.LandWeight += u.LandWeight
		total.RideWeight += u.RideWeight
		total.FlyWeight += u.FlyWeight
		total.Animals += u.Animals
	}
	return total
}

// CanWalk reports whether the stack rooted at who is not overloaded for land travel.
func (w *World) CanWalk(who id.EntityID) bool {
	wt := w.StackWeights(who)
	return wt.LandWeight <= wt.LandCap
}

// CanRide reports whether the stack rooted at who has enough riding capacity
// for mounted travel.
func (w *World) CanRide(who id.EntityID) bool {
	wt := w.StackWeights(who)
	return wt.RideCap > 0 && wt.RideWeight <= wt.RideCap
}

// CanFly reports whether the stack rooted at who has enough flying capacity
// for aerial travel.
func (w *World) CanFly(who id.EntityID) bool {
	wt := w.StackWeights(who)
	return wt.FlyCap > 0 && wt.FlyWeight <= wt.FlyCap
}

// CountManItems returns the number of man-type items carried by who
// (olympia/u.c:count_man_items).
func (w *World) CountManItems(who id.EntityID) int {
	e, ok := w.Get(who)
	if !ok {
		return 0
	}
	sum := 0
	for _, entry := range e.Items {
		if ie, ok := w.Get(entry.Item); ok && ie.Item != nil && ie.Item.IsManItem {
			sum += entry.Qty
		}
	}
	return sum
}
