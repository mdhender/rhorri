// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// EnsureMagic returns who's CharMagic struct, allocating it if absent
// (olympia/u.c:p_magic). Returns nil if who is not a character.
func (w *World) EnsureMagic(who id.EntityID) *model.CharMagic {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return nil
	}
	if e.Char.Magic == nil {
		e.Char.Magic = &model.CharMagic{}
	}
	return e.Char.Magic
}

// CurAura returns who's current aura (olympia/oly.h:char_cur_aura).
func (w *World) CurAura(who id.EntityID) int {
	if e, ok := w.Get(who); ok && e.Kind == model.KindChar && e.Char != nil && e.Char.Magic != nil {
		return e.Char.Magic.CurAura
	}
	return 0
}

// MaxAura returns who's innate maximum aura (olympia/oly.h:char_max_aura).
func (w *World) MaxAura(who id.EntityID) int {
	if e, ok := w.Get(who); ok && e.Kind == model.KindChar && e.Char != nil && e.Char.Magic != nil {
		return e.Char.Magic.MaxAura
	}
	return 0
}

// HasAuraculum returns who's auraculum item ID if who is currently carrying it,
// or id.Zero otherwise (olympia/art.c:has_auraculum).
func (w *World) HasAuraculum(who id.EntityID) id.EntityID {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil || e.Char.Magic == nil {
		return id.Zero
	}
	ac := e.Char.Magic.Auraculum
	if ac != id.Zero && w.HasItem(who, ac) > 0 {
		return ac
	}
	return id.Zero
}

// ItemAuraBonus returns an item's aura bonus from either world entity or
// catalog (olympia/oly.h:item_aura_bonus).
func (w *World) ItemAuraBonus(itemID id.EntityID) int {
	if it := w.ItemDef(itemID); it != nil && it.Magic != nil {
		return it.Magic.AuraBonus
	}
	return 0
}

// MaxEffAura returns who's effective maximum aura: innate maximum aura plus
// auraculum bonus plus carried item aura bonuses (olympia/art.c:max_eff_aura).
func (w *World) MaxEffAura(who id.EntityID) int {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return 0
	}
	a := w.MaxAura(who)
	if ac := w.HasAuraculum(who); ac != id.Zero {
		if ae, ok := w.Get(ac); ok && ae.Item != nil && ae.Item.Artifact != nil {
			a += ae.Item.Artifact.Param2
		}
	}
	for _, entry := range e.Items {
		if entry.Qty <= 0 {
			continue
		}
		if bonus := w.ItemAuraBonus(entry.Item); bonus != 0 {
			a += bonus
		}
	}
	return a
}

// AddAura adds aura to who's current aura, capped at 5 * MaxEffAura when who
// has a positive innate MaxAura (olympia/basic.c:add_aura, doc/r.texi "Aura").
func (w *World) AddAura(who id.EntityID, aura int) {
	m := w.EnsureMagic(who)
	if m == nil {
		return
	}
	m.CurAura += aura
	if m.MaxAura > 0 {
		if capAura := 5 * w.MaxEffAura(who); m.CurAura > capAura {
			m.CurAura = capAura
		}
	}
}

// DeductAura subtracts amount from who's current aura if who has enough
// (olympia/u.c:deduct_aura).
func (w *World) DeductAura(who id.EntityID, amount int) bool {
	if amount <= 0 {
		return true
	}
	m := w.EnsureMagic(who)
	if m == nil || m.CurAura < amount {
		return false
	}
	m.CurAura -= amount
	return true
}

// CharAlone reports whether who is unstacked and carries no men or fighters
// other than ninjas, angels, and golems (olympia/oly.h:char_alone).
func (w *World) CharAlone(who id.EntityID) bool {
	return w.CharAloneStealth(who)
}

// AloneHere reports whether who is the sole character in its sublocation (even
// across stacks) and satisfies CharAlone (olympia/use.c:alone_here).
func (w *World) AloneHere(who id.EntityID) bool {
	where := w.Subloc(who)
	if where == id.Zero {
		return false
	}
	if len(w.AllCharsIn(where)) != 1 {
		return false
	}
	return w.CharAlone(who)
}

// AllCharsIn returns every character located directly or via stacking inside
// loc, in deterministic order (olympia/loc.c:all_char_here).
func (w *World) AllCharsIn(loc id.EntityID) []id.EntityID {
	e, ok := w.Get(loc)
	if !ok {
		return nil
	}
	var out []id.EntityID
	var walk func(parent *model.Entity)
	walk = func(parent *model.Entity) {
		for _, child := range parent.Here {
			ce, ok := w.Get(child)
			if !ok || ce.Kind != model.KindChar {
				continue
			}
			out = append(out, child)
			walk(ce)
		}
	}
	walk(e)
	return out
}

// CrossesOcean reports whether a and b are in different regions
// (olympia/u.c:crosses_ocean).
func (w *World) CrossesOcean(a, b id.EntityID) bool {
	return w.Region(a) != w.Region(b)
}

// CastWhere returns the location where who's next spell is cast: ProjectCast
// if set to a location or ship, else who's current sublocation
// (olympia/scry.c:cast_where).
func (w *World) CastWhere(who id.EntityID) id.EntityID {
	if e, ok := w.Get(who); ok && e.Char != nil && e.Char.Magic != nil {
		if pc := e.Char.Magic.ProjectCast; pc != id.Zero && w.IsLocOrShip(pc) {
			return pc
		}
	}
	return w.Subloc(who)
}

// ResetCastWhere returns CastWhere(who) and clears ProjectCast if it was used
// (olympia/scry.c:reset_cast_where).
func (w *World) ResetCastWhere(who id.EntityID) id.EntityID {
	if e, ok := w.Get(who); ok && e.Char != nil && e.Char.Magic != nil {
		if pc := e.Char.Magic.ProjectCast; pc != id.Zero && w.IsLocOrShip(pc) {
			e.Char.Magic.ProjectCast = id.Zero
			return pc
		}
	}
	return w.Subloc(who)
}

// CastCheckCharHere checks whether target is a character visible to who in the
// cast location (respecting ProjectCast, ocean blocking, and stealth hiding),
// clearing ProjectCast as in olympia/scry.c:cast_check_char_here.
// When blocked is true, an ocean boundary blocked the cast.
func (w *World) CastCheckCharHere(who, target id.EntityID) (ok bool, blocked bool) {
	where := w.CastWhere(who)
	if e, exists := w.Get(who); exists && e.Char != nil && e.Char.Magic != nil {
		e.Char.Magic.ProjectCast = id.Zero
	}
	if w.CrossesOcean(where, who) {
		return false, true
	}
	te, exists := w.Get(target)
	if !exists || te.Kind != model.KindChar || w.Subloc(target) != where {
		return false, false
	}
	if w.CharReallyHidden(target) {
		if pl := w.Player(who); pl != id.Zero && pl == w.Player(target) {
			return true, false
		}
		return w.Contacted(target, who), false
	}
	return true, false
}

// CreateUniqueItem allocates a new unique item entity, attaches it to who's
// inventory (if who != id.Zero), and sets Item.WhoHas
// (olympia/u.c:create_unique_item).
func (w *World) CreateUniqueItem(who id.EntityID, sub model.Subkind, name string) (*model.Entity, error) {
	ent, err := w.Alloc(model.KindItem, sub, false)
	if err != nil {
		return nil, fmt.Errorf("world: create_unique_item: %w", err)
	}
	ent.Name = name
	ent.Item = &model.Item{}
	if who != id.Zero {
		ent.Item.WhoHas = who
		if err := w.AddItem(who, ent.ID, 1); err != nil {
			_ = w.Remove(ent.ID)
			return nil, fmt.Errorf("world: create_unique_item: %w", err)
		}
	}
	return ent, nil
}

// DestroyUniqueItem removes a unique item from who's inventory and deletes its
// entity from the world (olympia/u.c:destroy_unique_item). Unless
// System.LostArtifactTies keeps them, monsters tied to item are freed.
func (w *World) DestroyUniqueItem(who, item id.EntityID) {
	if w.System.LostArtifactTies != ArtifactTieKeep {
		w.RetieArtifact(item, id.Zero)
	}
	if who != id.Zero {
		w.SubItem(who, item, 1)
	}
	if ent, ok := w.Get(item); ok && ent.Item != nil {
		ent.Item.WhoHas = id.Zero
	}
	_ = w.Remove(item)
}

// HasCombatSpellRound reports whether who has scheduled combat spell sk for
// battle round r (rounds >= 10 match 10, as in olympia/combat.c:1587).
func (w *World) HasCombatSpellRound(who, sk id.EntityID, round int) bool {
	e, ok := w.Get(who)
	if !ok {
		return false
	}
	want := min(round, 10)
	for _, ef := range e.Effects {
		if ef.Type == model.EffectCombatSpell && ef.Subtype == int(sk) && ef.Data == want {
			return true
		}
	}
	return false
}
