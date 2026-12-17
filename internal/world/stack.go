// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// HerePos returns the 0-based index of who in its parent's Here slice, or -1
// if who is not in any parent's Here list (olympia/stack.c:here_pos).
func (w *World) HerePos(who id.EntityID) int {
	e, ok := w.Get(who)
	if !ok || e.Where == id.Zero {
		return -1
	}
	parent, ok := w.Get(e.Where)
	if !ok {
		return -1
	}
	return slices.Index(parent.Here, who)
}

// StackParent returns the character who is directly stacked beneath, or id.Zero
// if who is not stacked under another character (olympia/stack.c:stack_parent).
func (w *World) StackParent(who id.EntityID) id.EntityID {
	e, ok := w.Get(who)
	if !ok || e.Where == id.Zero {
		return id.Zero
	}
	if parent, ok := w.Get(e.Where); ok && parent.Kind == model.KindChar {
		return parent.ID
	}
	return id.Zero
}

// StackLeader walks up character stacking links and returns the top-most
// character in who's stack (olympia/stack.c:stack_leader).
func (w *World) StackLeader(who id.EntityID) id.EntityID {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar {
		return id.Zero
	}
	cur := who
	for steps := 0; steps < 1000; steps++ {
		p := w.StackParent(cur)
		if p == id.Zero {
			return cur
		}
		cur = p
	}
	return cur
}

// StackedBeneath reports whether b is stacked directly or transitively beneath a
// (olympia/stack.c:stacked_beneath).
func (w *World) StackedBeneath(a, b id.EntityID) bool {
	if a == id.Zero || b == id.Zero || a == b {
		return false
	}
	cur := b
	for steps := 0; steps < 1000; steps++ {
		cur = w.StackParent(cur)
		if cur == id.Zero {
			return false
		}
		if cur == a {
			return true
		}
	}
	return false
}

// StackMembers returns who followed by all characters stacked directly or
// transitively beneath who in pre-order (olympia/oly.h:loop_stack).
func (w *World) StackMembers(who id.EntityID) []id.EntityID {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar {
		return nil
	}
	out := []id.EntityID{who}
	out = append(out, w.AllCharHere(who)...)
	return out
}

// IsPrisoner reports whether who is a character currently held prisoner.
func (w *World) IsPrisoner(who id.EntityID) bool {
	e, ok := w.Get(who)
	return ok && e.Kind == model.KindChar && e.Char != nil && e.Char.Prisoner
}

// HasPrisoner reports whether pris is held directly as a prisoner by who
// (olympia/stack.c:has_prisoner).
func (w *World) HasPrisoner(who, pris id.EntityID) bool {
	e, ok := w.Get(who)
	if !ok {
		return false
	}
	for _, child := range e.Here {
		if child == pris && w.IsPrisoner(child) {
			return true
		}
	}
	return false
}

// FirstPrisonerPos returns the index of the first prisoner in where's Here
// slice, or -1 if none (olympia/stack.c:first_prisoner_pos).
func (w *World) FirstPrisonerPos(where id.EntityID) int {
	e, ok := w.Get(where)
	if !ok {
		return -1
	}
	for i, child := range e.Here {
		if w.IsPrisoner(child) {
			return i
		}
	}
	return -1
}

// PromotePos moves who earlier in its parent's Here slice to index newPos
// (olympia/stack.c:promote).
func (w *World) PromotePos(who id.EntityID, newPos int) error {
	e, ok := w.Get(who)
	if !ok || e.Where == id.Zero {
		return fmt.Errorf("world: promote: %s has no parent", who)
	}
	parent, ok := w.Get(e.Where)
	if !ok {
		return fmt.Errorf("world: promote: parent %s not found", e.Where)
	}
	whoPos := slices.Index(parent.Here, who)
	if whoPos < 0 {
		return fmt.Errorf("world: promote: %s not in %s.Here", who, parent.ID)
	}
	if newPos < 0 || newPos > whoPos {
		return fmt.Errorf("world: promote: invalid target position %d (current %d)", newPos, whoPos)
	}
	for i := whoPos; i > newPos; i-- {
		parent.Here[i] = parent.Here[i-1]
	}
	parent.Here[newPos] = who
	return nil
}

// Unstack removes who from its current stack and places it in the stack
// leader's immediate sublocation just after the leader (olympia/stack.c:unstack).
func (w *World) Unstack(who id.EntityID) error {
	leader := w.StackLeader(who)
	if leader == id.Zero || leader == who {
		return nil
	}
	e, ok := w.Get(who)
	if !ok || e.Char == nil {
		return fmt.Errorf("world: unstack: %s is not a character", who)
	}
	if e.Char.Magic != nil && e.Char.Magic.SwearOnRelease {
		e.Char.Magic.SwearOnRelease = false
	}

	dest := w.Subloc(leader)
	if err := w.SetWhere(who, dest); err != nil {
		return err
	}
	leaderPos := w.HerePos(leader)
	if leaderPos >= 0 && w.HerePos(who) > leaderPos+1 {
		_ = w.PromotePos(who, leaderPos+1)
	}

	e.Char.Moving = 0
	if e.Char.LoyaltyKind == model.LoySummon {
		e.Char.LoyaltyKind = model.LoyNPC
		e.Char.LoyaltyRate = 0
	}
	return nil
}

// JoinStack unstacks who if needed and stacks it directly beneath target
// (olympia/stack.c:join_stack + stack). Non-prisoners are promoted ahead of
// any prisoners held by target.
func (w *World) JoinStack(who, target id.EntityID) error {
	if who == target {
		return fmt.Errorf("world: join_stack: cannot stack %s beneath itself", who)
	}
	we, ok := w.Get(who)
	if !ok || we.Kind != model.KindChar || we.Char == nil {
		return fmt.Errorf("world: join_stack: %s is not a character", who)
	}
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar || te.Char == nil {
		return fmt.Errorf("world: join_stack: %s is not a character", target)
	}
	if w.StackedBeneath(who, target) {
		return fmt.Errorf("world: join_stack: %s is already stacked beneath %s", target, who)
	}
	if te.Char.Prisoner {
		return fmt.Errorf("world: join_stack: cannot stack beneath prisoner %s", target)
	}
	if w.Subloc(who) != w.Subloc(target) {
		return fmt.Errorf("world: join_stack: %s and %s are in different locations", who, target)
	}

	if w.StackParent(who) != id.Zero {
		if err := w.Unstack(who); err != nil {
			return err
		}
	}
	if err := w.SetWhere(who, target); err != nil {
		return err
	}
	we.Char.Moving = te.Char.Moving

	if !we.Char.Prisoner {
		if pos := w.FirstPrisonerPos(target); pos >= 0 && w.HerePos(who) > pos {
			_ = w.PromotePos(who, pos)
		}
	}
	return nil
}

// ExtractStackedUnit removes who from the middle of a stack, promoting the
// first non-prisoner child to take who's place and re-parenting remaining
// children under that promoted child (olympia/stack.c:extract_stacked_unit).
func (w *World) ExtractStackedUnit(who id.EntityID) error {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar {
		return fmt.Errorf("world: extract_stacked_unit: %s is not a character", who)
	}

	var first id.EntityID
	for _, child := range e.Here {
		if ce, ok := w.Get(child); ok && ce.Kind == model.KindChar && !w.IsPrisoner(child) {
			first = child
			break
		}
	}

	if first != id.Zero {
		children := slices.Clone(e.Here)
		for _, child := range children {
			if child == first {
				continue
			}
			if ce, ok := w.Get(child); ok && ce.Kind == model.KindChar {
				if err := w.SetWhere(child, first); err != nil {
					return err
				}
			}
		}
		parent := e.Where
		whoPos := w.HerePos(who)
		if err := w.SetWhere(first, parent); err != nil {
			return err
		}
		if whoPos >= 0 && w.HerePos(first) > whoPos+1 {
			_ = w.PromotePos(first, whoPos+1)
		}
	}

	// Free any remaining prisoners directly held by who.
	remaining := slices.Clone(e.Here)
	for _, child := range remaining {
		if w.IsPrisoner(child) {
			if ce, ok := w.Get(child); ok && ce.Char != nil {
				ce.Char.Prisoner = false
			}
			_ = w.Unstack(child)
		}
	}

	return w.Unstack(who)
}

// PromoteStack places lower immediately before higher in higher's parent Here
// list (olympia/stack.c:promote_stack).
func (w *World) PromoteStack(lower, higher id.EntityID) error {
	if w.StackedBeneath(lower, higher) {
		return fmt.Errorf("world: promote_stack: %s is stacked beneath %s", higher, lower)
	}
	he, ok := w.Get(higher)
	if !ok {
		return fmt.Errorf("world: promote_stack: %s not found", higher)
	}
	if err := w.SetWhere(lower, he.Where); err != nil {
		return err
	}
	pos := w.HerePos(higher)
	if pos < 0 {
		return fmt.Errorf("world: promote_stack: %s not in parent's Here list", higher)
	}
	return w.PromotePos(lower, pos)
}

// BuildingOwner returns the first non-prisoner character directly inside where,
// or id.Zero if empty (olympia/u.c:building_owner).
func (w *World) BuildingOwner(where id.EntityID) id.EntityID {
	e, ok := w.Get(where)
	if !ok {
		return id.Zero
	}
	for _, child := range e.Here {
		if ce, ok := w.Get(child); ok && ce.Kind == model.KindChar && !w.IsPrisoner(child) {
			return child
		}
	}
	return id.Zero
}

// IsMagician reports whether who is a magician (olympia/u.c:is_magician).
func (w *World) IsMagician(who id.EntityID) bool {
	e, ok := w.Get(who)
	return ok && e.Kind == model.KindChar && e.Char != nil && e.Char.Magic != nil && e.Char.Magic.Magician
}

// IsPriest reports whether who is a priest (is_priest in olympia/oly.h).
// Religion.Priest names the priest a follower is dedicated to, so it says
// nothing about whether who is a priest himself.
func (w *World) IsPriest(who id.EntityID) bool {
	e, ok := w.Get(who)
	return ok && e.Kind == model.KindChar && w.PriestOf(who) != id.Zero
}

// StackContainsPriest reports whether any non-prisoner in who's stack is a priest.
func (w *World) StackContainsPriest(who id.EntityID) bool {
	for _, m := range w.StackMembers(who) {
		if w.IsPriest(m) && !w.IsPrisoner(m) {
			return true
		}
	}
	return false
}

// StackContainsMUUndead reports whether any non-prisoner in who's stack is an
// unhidden magician or carries undead/demon lords (olympia/stack.c:stack_contains_mu_undead).
func (w *World) StackContainsMUUndead(who id.EntityID) bool {
	for _, m := range w.StackMembers(who) {
		if w.IsPrisoner(m) {
			continue
		}
		if w.ContainsMUUndead(m) {
			return true
		}
	}
	return false
}

// ContainsMUUndead reports whether who is an unhidden magician, is undead
// or a demon lord, or carries undead or demon lords
// (olympia/stack.c:contains_mu_undead).
func (w *World) ContainsMUUndead(who id.EntityID) bool {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return false
	}
	if e.Char.Magic != nil && e.Char.Magic.Magician && e.Char.Magic.HideMage == 0 {
		return true
	}
	if e.Char.UnitItem != id.Zero {
		if ui, ok := w.Get(e.Char.UnitItem); ok && (ui.Subkind == model.SubUndead || ui.Subkind == model.SubDemonLord) {
			return true
		}
	}
	for _, it := range e.Items {
		if ie, ok := w.Get(it.Item); ok && (ie.Subkind == model.SubUndead || ie.Subkind == model.SubDemonLord) {
			return true
		}
	}
	return false
}

// TakePrisoner captures target under who: extracts target from its current
// stack, transfers target's carried items to who, marks target as a prisoner,
// and stacks target beneath who (olympia/stack.c:take_prisoner).
func (w *World) TakePrisoner(who, target id.EntityID) error {
	if who == target {
		return fmt.Errorf("world: take_prisoner: %s cannot capture itself", who)
	}
	we, ok := w.Get(who)
	if !ok || we.Kind != model.KindChar || we.Char == nil {
		return fmt.Errorf("world: take_prisoner: %s is not a character", who)
	}
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar || te.Char == nil {
		return fmt.Errorf("world: take_prisoner: %s is not a character", target)
	}
	if w.Subloc(who) != w.Subloc(target) {
		return fmt.Errorf("world: take_prisoner: %s and %s are in different locations", who, target)
	}

	// Transfer all giveable items from target to captor.
	items := slices.Clone(te.Items)
	for _, entry := range items {
		if entry.Qty <= 0 {
			continue
		}
		if ie, ok := w.Get(entry.Item); ok && ie.Item != nil && ie.Item.Ungiveable {
			continue
		}
		taken := w.SubItem(target, entry.Item, entry.Qty)
		_ = w.AddItem(who, entry.Item, taken)
	}

	if err := w.ExtractStackedUnit(target); err != nil {
		return err
	}
	te.Char.Prisoner = true
	if err := w.JoinStack(target, who); err != nil {
		te.Char.Prisoner = false
		return err
	}
	return nil
}

// MovePrisoner transfers prisoner pris from its current captor to target,
// preserving prisoner status and SwearOnRelease (olympia/stack.c:move_prisoner).
func (w *World) MovePrisoner(who, target, pris id.EntityID) error {
	if !w.HasPrisoner(who, pris) {
		return fmt.Errorf("world: move_prisoner: %s does not hold prisoner %s", who, pris)
	}
	if w.Subloc(who) != w.Subloc(target) {
		return fmt.Errorf("world: move_prisoner: %s and %s are in different locations", who, target)
	}
	pe, ok := w.Get(pris)
	if !ok || pe.Char == nil {
		return fmt.Errorf("world: move_prisoner: prisoner %s not found", pris)
	}
	swearOnRelease := pe.Char.Magic != nil && pe.Char.Magic.SwearOnRelease
	if err := w.Unstack(pris); err != nil {
		return err
	}
	if err := w.JoinStack(pris, target); err != nil {
		return err
	}
	if swearOnRelease {
		if pe.Char.Magic == nil {
			pe.Char.Magic = &model.CharMagic{}
		}
		pe.Char.Magic.SwearOnRelease = true
	}
	return nil
}

// GivePrisoner transfers prisoner pris from who to target with the standard 2%
// escape check (olympia/stack.c:give_prisoner). Returns escaped=true if the
// prisoner broke free during transfer.
func (w *World) GivePrisoner(who, target, pris id.EntityID) (escaped bool, err error) {
	if !w.HasPrisoner(who, pris) {
		return false, fmt.Errorf("world: give_prisoner: %s does not hold prisoner %s", who, pris)
	}
	roll, rerr := w.System.RNG.Range(1, 100)
	if rerr == nil && roll <= 2 {
		if pe, ok := w.Get(pris); ok && pe.Char != nil {
			pe.Char.Prisoner = false
		}
		_ = w.Unstack(pris)
		w.TouchLoc(pris)
		return true, nil
	}
	if err := w.MovePrisoner(who, target, pris); err != nil {
		return false, err
	}
	return false, nil
}
