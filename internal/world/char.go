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
		if ui := w.ItemDef(unitItem); ui != nil && (ui.Attack != 0 || ui.Defense != 0) {
			ch.Attack = ui.Attack
			ch.Defense = ui.Defense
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

// matchEffect reports whether ef has type effType and, when subtype is
// non-zero, that subtype (the !st test in olympia/effect.c).
func matchEffect(ef model.Effect, effType model.EffectType, subtype int) bool {
	return ef.Type == effType && (subtype == 0 || ef.Subtype == subtype)
}

// GetEffect returns the Data value of the first matching active effect on who,
// or 0 if not present (olympia/effect.c:get_effect).
func (w *World) GetEffect(who id.EntityID, effType model.EffectType, subtype int) int {
	e, ok := w.Get(who)
	if !ok {
		return 0
	}
	for _, ef := range e.Effects {
		if matchEffect(ef, effType, subtype) {
			return ef.Data
		}
	}
	return 0
}

// GetAllEffects returns the sum of the Data values of every matching active
// effect on who, for effects that stack (olympia/effect.c:get_all_effects).
func (w *World) GetAllEffects(who id.EntityID, effType model.EffectType, subtype int) int {
	e, ok := w.Get(who)
	if !ok {
		return 0
	}
	sum := 0
	for _, ef := range e.Effects {
		if matchEffect(ef, effType, subtype) {
			sum += ef.Data
		}
	}
	return sum
}

// AddEffect appends a timed effect to who. Effects of the same type stack, as
// in olympia/effect.c:add_effect; Days < 0 makes the effect permanent.
func (w *World) AddEffect(who id.EntityID, eff model.Effect) error {
	e, ok := w.Get(who)
	if !ok {
		return fmt.Errorf("world: add_effect: entity %s not found", who)
	}
	e.Effects = append(e.Effects, eff)
	return nil
}

// DeleteEffect removes one matching effect from who, searching from the most
// recently added (olympia/effect.c:delete_effect).
func (w *World) DeleteEffect(who id.EntityID, effType model.EffectType, subtype int) {
	e, ok := w.Get(who)
	if !ok {
		return
	}
	for i := len(e.Effects) - 1; i >= 0; i-- {
		if matchEffect(e.Effects[i], effType, subtype) {
			e.Effects = slices.Delete(e.Effects, i, i+1)
			break
		}
	}
	if len(e.Effects) == 0 {
		e.Effects = nil
	}
}

// DeleteAllEffects removes every matching effect from who
// (olympia/effect.c:delete_all_effects).
func (w *World) DeleteAllEffects(who id.EntityID, effType model.EffectType, subtype int) {
	e, ok := w.Get(who)
	if !ok {
		return
	}
	e.Effects = slices.DeleteFunc(e.Effects, func(ef model.Effect) bool {
		return matchEffect(ef, effType, subtype)
	})
	if len(e.Effects) == 0 {
		e.Effects = nil
	}
}

// EffectTick tells TickEffects what to do with an effect after its type's
// ticker has run.
type EffectTick int

const (
	EffectCountdown EffectTick = iota // apply the generic one-day countdown
	EffectKeep                        // keep the effect as the ticker left it
	EffectExpire                      // remove the effect now
)

// EffectTicker runs once a day for each effect of the type it is registered
// for, before the generic countdown. It may change ef but must not add or
// remove effects on owner.
type EffectTicker func(owner id.EntityID, ef *model.Effect) EffectTick

// TickEffects advances every timed effect in the world by one day
// (olympia/effect.c:update_effects). Entities are visited in ID order and each
// entity's effects newest first, as in C. tickers gives type-specific daily
// behavior; other effects count down, and an effect expires when its Days
// reaches 0. Effects with Days < 0 are permanent.
func (w *World) TickEffects(tickers map[model.EffectType]EffectTicker) {
	for _, eid := range w.IDs() {
		e := w.entities[eid]
		for i := len(e.Effects) - 1; i >= 0; i-- {
			action := EffectCountdown
			if tick := tickers[e.Effects[i].Type]; tick != nil {
				action = tick(eid, &e.Effects[i])
			}
			ef := &e.Effects[i]
			switch action {
			case EffectKeep:
				continue
			case EffectCountdown:
				if ef.Days < 0 {
					continue
				}
				ef.Days--
				if ef.Days > 0 {
					continue
				}
			}
			e.Effects = slices.Delete(e.Effects, i, i+1)
		}
		if len(e.Effects) == 0 {
			e.Effects = nil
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
		if ui := w.ItemDef(e.Char.UnitItem); ui != nil {
			baseWeight = ui.Weight
			baseLand = ui.LandCap
			wt.RideCap += ui.RideCap
			wt.FlyCap += ui.FlyCap
		}
	}
	wt.TotalWeight += baseWeight
	wt.LandCap += baseLand
	wt.RideWeight += baseWeight
	wt.FlyWeight += baseWeight

	for _, entry := range e.Items {
		if entry.Qty <= 0 {
			continue
		}
		it := w.ItemDef(entry.Item)
		if it == nil {
			continue
		}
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

	// INTENT: olympia/u.c:item_weight() subtracts 500 from the noble's own
	// weight, which misses LandWeight because a noble's LandCap is non-zero;
	// doc/r.texi "Make potion of weightlessness [1590]" says total weight
	// (noble plus inventory) is reduced by 500 units so a noble can carry 5
	// stone without being overburdened.
	if w.GetEffect(who, model.EffectWeightlessness, 0) > 0 {
		wt.LandWeight = max(wt.LandWeight-500, 0)
		wt.RideWeight = max(wt.RideWeight-500, 0)
		wt.FlyWeight = max(wt.FlyWeight-500, 0)
		wt.TotalWeight = max(wt.TotalWeight-500, 0)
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
		if it := w.ItemDef(entry.Item); it != nil && it.IsManItem {
			sum += entry.Qty
		}
	}
	return sum
}

// Item IDs ignored by stealth "alone" checks (olympia/u.c:count_any_real).
const (
	itemNinjaID      id.EntityID = 29
	itemAngelID      id.EntityID = 30
	itemDirtGolemID  id.EntityID = 311
	itemFleshGolemID id.EntityID = 312
	itemIronGolemID  id.EntityID = 313
)

// CountAnyReal counts who (1 unless garrison) plus all man and fighter items
// carried by who, optionally ignoring ninjas and angels/golems
// (olympia/u.c:count_any_real).
func (w *World) CountAnyReal(who id.EntityID, ignoreNinjas, ignoreAngels bool) int {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar {
		return 0
	}
	sum := 1
	if e.Subkind == model.SubGarrison {
		sum = 0
	}
	for _, entry := range e.Items {
		if entry.Qty <= 0 {
			continue
		}
		if ignoreNinjas && entry.Item == itemNinjaID {
			continue
		}
		if ignoreAngels && (entry.Item == itemAngelID ||
			entry.Item == itemDirtGolemID ||
			entry.Item == itemFleshGolemID ||
			entry.Item == itemIronGolemID) {
			continue
		}
		it := w.ItemDef(entry.Item)
		if it != nil && (it.IsManItem || it.Attack > 0 || it.Defense > 0 || it.Missile > 0) {
			sum += entry.Qty
		}
	}
	return sum
}

// CountStackAny returns the total CountAnyReal across who and all characters
// stacked beneath who, ignoring ninjas and angels/golems
// (olympia/u.c:count_stack_any).
func (w *World) CountStackAny(who id.EntityID) int {
	sum := 0
	for _, m := range w.StackMembers(who) {
		sum += w.CountAnyReal(m, true, true)
	}
	return sum
}

// CharAloneStealth reports whether who is unstacked and carries no visible men
// or fighters other than ninjas, angels, and golems
// (olympia/oly.h:char_alone_stealth, doc/r.texi "Conceal self [1290]").
func (w *World) CharAloneStealth(who id.EntityID) bool {
	if w.StackParent(who) != id.Zero {
		return false
	}
	return w.CountStackAny(who) == 1
}

// CharReallyAlone reports whether who is completely alone: unstacked, leading
// no one, and carrying no men or fighting beasts (including ninjas, angels,
// and golems) (olympia/oly.h:char_really_alone).
func (w *World) CharReallyAlone(who id.EntityID) bool {
	if w.StackParent(who) != id.Zero {
		return false
	}
	members := w.StackMembers(who)
	if len(members) != 1 {
		return false
	}
	return w.CountAnyReal(who, false, false) == 1
}

// CharReallyHidden reports whether who is currently concealed from view
// (olympia/oly.h:char_really_hidden).
func (w *World) CharReallyHidden(who id.EntityID) bool {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil || e.Char.Magic == nil {
		return false
	}
	return e.Char.Magic.HideSelf && w.CharAloneStealth(who) && !w.IsPrisoner(who)
}

// Contacted reports whether a has contacted b (or b's player) or b has found a
// via SEEK (olympia/u.c:contacted).
func (w *World) Contacted(a, b id.EntityID) bool {
	ae, ok := w.Get(a)
	if !ok || ae.Kind != model.KindChar || ae.Char == nil {
		return false
	}
	if slices.Contains(ae.Char.Contact, b) {
		return true
	}
	if pl := w.Player(b); pl != id.Zero && slices.Contains(ae.Char.Contact, pl) {
		return true
	}
	return false
}

// AddContact records that a has contacted b (or b has spotted a)
// (olympia/stealth.c:add_contact).
func (w *World) AddContact(a, b id.EntityID) {
	ae, ok := w.Get(a)
	if !ok || ae.Kind != model.KindChar || ae.Char == nil || b == id.Zero {
		return
	}
	if !slices.Contains(ae.Char.Contact, b) {
		ae.Char.Contact = append(ae.Char.Contact, b)
		id.Sort(ae.Char.Contact)
	}
}

// ClearContacts clears the contact lists of stack and every character stacked
// beneath stack (olympia/stealth.c:clear_contacts).
func (w *World) ClearContacts(stack id.EntityID) {
	for _, m := range w.StackMembers(stack) {
		if me, ok := w.Get(m); ok && me.Char != nil {
			me.Char.Contact = nil
		}
	}
}

// CharHere reports whether who can see target in the same sublocation
// (olympia/u.c:char_here).
func (w *World) CharHere(who, target id.EntityID) bool {
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar {
		return false
	}
	if w.Subloc(who) != w.Subloc(target) {
		return false
	}
	if w.CharReallyHidden(target) {
		if pl := w.Player(who); pl != id.Zero && pl == w.Player(target) {
			return true
		}
		return w.Contacted(target, who)
	}
	return true
}

// AddSkillExp increments who's experience in sk by one, at most once per turn,
// only when who knows sk directly (olympia/use.c:add_skill_experience).
func (w *World) AddSkillExp(who, sk id.EntityID) {
	entry := w.GetSkillEntry(who, sk)
	if entry == nil || entry.Know != model.SkillKnown || entry.ExpThisMonth {
		return
	}
	entry.Experience++
	entry.ExpThisMonth = true
}

// SkillExp returns who's raw experience count in sk, or 0 if not known
// (skill_exp in olympia/oly.h).
func (w *World) SkillExp(who, sk id.EntityID) int {
	entry := w.GetSkillEntry(who, sk)
	if entry == nil || entry.Know != model.SkillKnown {
		return 0
	}
	return entry.Experience
}
