// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// MonsterAttID is the reserved sentinel ID used in Attitude.Hostile to mean
// "hostile to all monsters" (MONSTER_ATT in olympia/oly.h).
const MonsterAttID id.EntityID = 9999

// Lord returns the immediate lord of n (n itself if n is a player, or
// Char.Lord if n is a character) (olympia/swear.c:lord).
func (w *World) Lord(n id.EntityID) id.EntityID {
	e, ok := w.Get(n)
	if !ok {
		return id.Zero
	}
	if e.Kind == model.KindPlayer {
		return n
	}
	if e.Kind == model.KindChar && e.Char != nil {
		return e.Char.Lord
	}
	return id.Zero
}

// Player walks up lord links from n and returns the owning player EntityID, or
// id.Zero if none (olympia/swear.c:player).
func (w *World) Player(n id.EntityID) id.EntityID {
	cur := n
	for steps := 0; cur != id.Zero && steps < 64; steps++ {
		e, ok := w.Get(cur)
		if !ok {
			return id.Zero
		}
		if e.Kind == model.KindPlayer {
			return cur
		}
		cur = w.Lord(cur)
	}
	return id.Zero
}

// IsNPC reports whether who belongs to a non-regular player (system, NPC,
// savage, independent, etc.).
func (w *World) IsNPC(who id.EntityID) bool {
	pl := w.Player(who)
	if pl == id.Zero {
		return true
	}
	pe, ok := w.Get(pl)
	if !ok || pe.Kind != model.KindPlayer {
		return true
	}
	return pe.Subkind != model.SubPlayerRegular
}

// IsRealNPC reports whether who is an NPC faction (not a regular or silent player).
func (w *World) IsRealNPC(who id.EntityID) bool {
	pl := w.Player(who)
	if pl == id.Zero {
		return true
	}
	pe, ok := w.Get(pl)
	if !ok || pe.Kind != model.KindPlayer {
		return true
	}
	return pe.Subkind != model.SubPlayerRegular && pe.Subkind != model.SubPlayerSilent
}

// Nation returns the nation ID of who, respecting EffectConcealNation and
// deserted-noble old-lord fallback (olympia/perm.c:nation).
func (w *World) Nation(who id.EntityID) id.EntityID {
	e, ok := w.Get(who)
	if !ok {
		return id.Zero
	}
	if e.Kind == model.KindNation {
		return who
	}
	if concealed := w.GetEffect(who, model.EffectConcealNation, 0); concealed != 0 {
		nid := id.EntityID(concealed)
		if ne, ok := w.Get(nid); ok && ne.Kind == model.KindNation {
			return nid
		}
		if w.NationDef(nid) != nil {
			return nid
		}
	}
	pl := w.Player(who)
	if w.IsRealNPC(pl) && e.Misc != nil && e.Misc.OldLord != id.Zero {
		oldPl := w.Player(e.Misc.OldLord)
		if pe, ok := w.Get(oldPl); ok && pe.Player != nil {
			return pe.Player.Nation
		}
	}
	if pe, ok := w.Get(pl); ok && pe.Player != nil {
		return pe.Player.Nation
	}
	return id.Zero
}

// FindNation looks up a nation entity by case-insensitive exact or prefix match
// on its name (olympia/perm.c:find_nation).
func (w *World) FindNation(name string) id.EntityID {
	q := strings.ToLower(strings.TrimSpace(name))
	if q == "" {
		return id.Zero
	}
	var prefixMatch id.EntityID
	for _, n := range w.ByKind(model.KindNation) {
		nName := strings.ToLower(n.Name)
		if n.Nation != nil && n.Nation.Name != "" {
			nName = strings.ToLower(n.Nation.Name)
		}
		if nName == q {
			return n.ID
		}
		if prefixMatch == id.Zero && strings.HasPrefix(nName, q) {
			prefixMatch = n.ID
		}
	}
	if prefixMatch != id.Zero {
		return prefixMatch
	}
	if cat := w.catalog(); cat != nil {
		for _, nid := range cat.NationIDs() {
			n := cat.Nation(nid)
			if n == nil {
				continue
			}
			nName := strings.ToLower(n.Name)
			if n.Nation != nil && n.Nation.Name != "" {
				nName = strings.ToLower(n.Nation.Name)
			}
			if nName == q {
				return n.ID
			}
			if prefixMatch == id.Zero && strings.HasPrefix(nName, q) {
				prefixMatch = n.ID
			}
		}
	}
	return prefixMatch
}

// SetLoyalty sets who's loyalty kind and rate (olympia/swear.c:set_loyal).
func (w *World) SetLoyalty(who id.EntityID, kind model.LoyaltyKind, rate int) error {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return fmt.Errorf("world: set_loyalty: %s is not a character", who)
	}
	e.Char.LoyaltyKind = kind
	e.Char.LoyaltyRate = rate
	return nil
}

// SwornBeneath reports whether b is sworn directly or transitively beneath a
// (olympia/swear.c:sworn_beneath).
func (w *World) SwornBeneath(a, b id.EntityID) bool {
	if a == id.Zero || b == id.Zero || a == b {
		return false
	}
	cur := b
	for steps := 0; cur != id.Zero && steps < 64; steps++ {
		e, ok := w.Get(cur)
		if !ok || e.Kind == model.KindPlayer {
			return false
		}
		cur = w.Lord(cur)
		if cur == a {
			return true
		}
	}
	return false
}

// GetAdmit returns the Admit record for targ on player pl, or nil if none.
func (w *World) GetAdmit(pl, targ id.EntityID) *model.Admit {
	pe, ok := w.Get(pl)
	if !ok || pe.Kind != model.KindPlayer || pe.Player == nil {
		return nil
	}
	for i := range pe.Player.Admits {
		if pe.Player.Admits[i].Target == targ {
			return &pe.Player.Admits[i]
		}
	}
	return nil
}

// EnsureAdmit returns the Admit record for targ on player pl, creating it if
// needed and keeping Admits sorted by Target ID.
func (w *World) EnsureAdmit(pl, targ id.EntityID) (*model.Admit, error) {
	pe, ok := w.Get(pl)
	if !ok || pe.Kind != model.KindPlayer || pe.Player == nil {
		return nil, fmt.Errorf("world: ensure_admit: %s is not a player", pl)
	}
	for i := range pe.Player.Admits {
		if pe.Player.Admits[i].Target == targ {
			return &pe.Player.Admits[i], nil
		}
	}
	pe.Player.Admits = append(pe.Player.Admits, model.Admit{Target: targ})
	slices.SortFunc(pe.Player.Admits, func(a, b model.Admit) int {
		if a.Target < b.Target {
			return -1
		}
		if a.Target > b.Target {
			return 1
		}
		return 0
	})
	return w.GetAdmit(pl, targ), nil
}

// WillAdmit reports whether owner (player or character) admits who into targ
// (olympia/perm.c:will_admit).
func (w *World) WillAdmit(owner, who, targ id.EntityID) bool {
	pl := w.Player(owner)
	if pl == id.Zero {
		return false
	}
	whoPl := w.Player(who)
	if whoPl == pl {
		return true
	}
	adm := w.GetAdmit(pl, targ)
	if adm == nil {
		return false
	}
	found := slices.Contains(adm.List, who) ||
		(whoPl != id.Zero && slices.Contains(adm.List, whoPl))
	if !found {
		if nat := w.Nation(who); nat != id.Zero {
			found = slices.Contains(adm.List, nat)
		}
	}
	if adm.Sense {
		return !found
	}
	return found
}

// ClearAllAttitudes clears neutral, hostile, and defend lists on who.
func (w *World) ClearAllAttitudes(who id.EntityID) {
	e, ok := w.Get(who)
	if !ok || e.Attitudes == nil {
		return
	}
	e.Attitudes.Neutral = nil
	e.Attitudes.Hostile = nil
	e.Attitudes.Defend = nil
}

// ClearAttitude clears one attitude list on who (olympia/perm.c:clear_att).
func (w *World) ClearAttitude(who id.EntityID, att model.Attitude) {
	e, ok := w.Get(who)
	if !ok || e.Attitudes == nil {
		return
	}
	switch att {
	case model.AttNeutral:
		e.Attitudes.Neutral = nil
	case model.AttHostile:
		e.Attitudes.Hostile = nil
	case model.AttDefend:
		e.Attitudes.Defend = nil
	}
}

// SetAttitude sets who's attitude toward targ (olympia/perm.c:set_att).
func (w *World) SetAttitude(who, targ id.EntityID, att model.Attitude) error {
	e, ok := w.Get(who)
	if !ok {
		return fmt.Errorf("world: set_attitude: %s not found", who)
	}
	if e.Attitudes == nil {
		e.Attitudes = &model.Attitudes{}
	}
	e.Attitudes.Neutral = removeID(e.Attitudes.Neutral, targ)
	e.Attitudes.Hostile = removeID(e.Attitudes.Hostile, targ)
	e.Attitudes.Defend = removeID(e.Attitudes.Defend, targ)

	switch att {
	case model.AttNeutral:
		e.Attitudes.Neutral = append(e.Attitudes.Neutral, targ)
		id.Sort(e.Attitudes.Neutral)
	case model.AttHostile:
		e.Attitudes.Hostile = append(e.Attitudes.Hostile, targ)
		id.Sort(e.Attitudes.Hostile)
	case model.AttDefend:
		e.Attitudes.Defend = append(e.Attitudes.Defend, targ)
		id.Sort(e.Attitudes.Defend)
	case model.AttNone:
		// cleared above
	default:
		return fmt.Errorf("world: set_attitude: invalid attitude %v", att)
	}
	return nil
}

// IsHostile reports whether who is hostile to targ (olympia/perm.c:is_hostile).
func (w *World) IsHostile(who, targ id.EntityID) bool {
	whoPl := w.Player(who)
	targPl := w.Player(targ)
	if whoPl != id.Zero && whoPl == targPl {
		return false
	}
	targNat := w.Nation(targ)
	targIsMonster := !w.IsRealNPC(who) && w.IsRealNPC(targ)
	if te, ok := w.Get(targ); ok {
		targIsMonster = targIsMonster && te.Kind == model.KindChar && te.Subkind == model.SubNI
	} else {
		targIsMonster = false
	}

	check := func(att *model.Attitudes) bool {
		if att == nil {
			return false
		}
		if slices.Contains(att.Hostile, targ) || (targPl != id.Zero && slices.Contains(att.Hostile, targPl)) {
			return true
		}
		if targNat != id.Zero && slices.Contains(att.Hostile, targNat) {
			return true
		}
		if targIsMonster && slices.Contains(att.Hostile, MonsterAttID) {
			return true
		}
		return false
	}

	if we, ok := w.Get(who); ok && check(we.Attitudes) {
		return true
	}
	if whoPl != id.Zero && whoPl != who {
		if pe, ok := w.Get(whoPl); ok && check(pe.Attitudes) {
			return true
		}
	}
	return false
}

// IsDefend reports whether who will defend targ (olympia/perm.c:is_defend).
func (w *World) IsDefend(who, targ id.EntityID) bool {
	if w.IsHostile(who, targ) {
		return false
	}
	targPl := w.Player(targ)
	targNat := w.Nation(targ)

	check := func(att *model.Attitudes) (decided, result bool) {
		if att == nil {
			return false, false
		}
		if slices.Contains(att.Defend, targ) {
			return true, true
		}
		if slices.Contains(att.Neutral, targ) {
			return true, false
		}
		if targPl != id.Zero {
			if slices.Contains(att.Defend, targPl) {
				return true, true
			}
			if slices.Contains(att.Neutral, targPl) {
				return true, false
			}
		}
		if targNat != id.Zero {
			if slices.Contains(att.Defend, targNat) {
				return true, true
			}
			if slices.Contains(att.Neutral, targNat) {
				return true, false
			}
		}
		return false, false
	}

	if we, ok := w.Get(who); ok {
		if decided, res := check(we.Attitudes); decided {
			return res
		}
	}
	whoPl := w.Player(who)
	if whoPl != id.Zero && whoPl != who {
		if pe, ok := w.Get(whoPl); ok {
			if decided, res := check(pe.Attitudes); decided {
				return res
			}
		}
	}
	if whoPl != id.Zero && whoPl == targPl && whoPl != w.System.IndepPlayer {
		// Conceal faction [1205] prevents automatic same-faction defense
		// (olympia/perm.c:599, doc/r.texi "Conceal faction [1205]").
		if w.HasSkill(who, id.EntityID(1205)) == model.SkillKnown {
			return false
		}
		return true
	}
	return false
}

// ErrNPCost is returned by UnitDeserts when the receiving faction cannot
// pay the Noble Points invested in the noble (doc/r.texi "Converting Nobles
// to a New Faction").
var ErrNPCost = errors.New("world: receiving faction lacks the noble's NP cost")

// UnitDeserts transfers character who to a new player (or System.DesertedPlayer
// if toPlayer == id.Zero), charging the receiving faction the noble's NP
// cost where the rules require it, dropping skills its nation proscribes,
// recording Misc.OldLord, clearing attitudes, handling stack/prisoner
// status, and setting the new loyalty kind and rate
// (olympia/swear.c:unit_deserts). It returns ErrNPCost, changing nothing,
// when the receiver cannot pay.
func (w *World) UnitDeserts(who, toPlayer id.EntityID, loyKind model.LoyaltyKind, loyRate int) error {
	e, ok := w.Get(who)
	if !ok || e.Kind != model.KindChar || e.Char == nil {
		return fmt.Errorf("world: unit_deserts: %s is not a character", who)
	}
	oldPl := w.Player(who)
	if toPlayer != id.Zero {
		if err := w.payNPCost(who, toPlayer); err != nil {
			return err
		}
		if nd := w.NationDef(w.Nation(toPlayer)); nd != nil && !w.IsRealNPC(toPlayer) && len(nd.ProscribedSkills) > 0 {
			e.Char.Skills = slices.DeleteFunc(e.Char.Skills, func(s model.SkillEntry) bool {
				return slices.Contains(nd.ProscribedSkills, s.Skill) || slices.Contains(nd.ProscribedSkills, w.SkillSchool(s.Skill))
			})
		}
	}
	if m := e.Char.Magic; m != nil && m.CurAura > m.MaxAura {
		m.CurAura = m.MaxAura
	}
	if r := e.Char.Religion; r != nil && r.Piety != 0 && !w.IsPriest(who) {
		r.Piety = 0
	}
	// The losing faction hears of it unless the noble just deserts
	// (swear.c:unit_deserts: "renounces loyalty to us").
	if toPlayer != id.Zero && oldPl != id.Zero && oldPl != toPlayer {
		w.emitPlayer(oldPl, who, "renounces_loyalty", fmt.Sprintf("%s renounces loyalty to us.", w.boxName(who)))
	}
	if toPlayer == id.Zero {
		toPlayer = w.System.DesertedPlayer
	}
	if e.Misc == nil {
		e.Misc = &model.Misc{}
	}
	if oldPl != id.Zero && oldPl != toPlayer {
		e.Misc.OldLord = oldPl
		w.ClearAllAttitudes(who)
	}
	// If a prisoner deserts to their captor's faction, clear the prisoner bit
	// in place; otherwise extract non-prisoners from their current stack.
	if toPlayer != id.Zero && w.IsPrisoner(who) && w.Player(w.StackParent(who)) == w.Player(toPlayer) {
		e.Char.Prisoner = false
	} else if !w.IsPrisoner(who) && w.StackParent(who) != id.Zero {
		_ = w.ExtractStackedUnit(who)
	}
	if err := w.SetLord(who, toPlayer); err != nil {
		return err
	}
	e.Char.LoyaltyKind = loyKind
	e.Char.LoyaltyRate = loyRate
	e.Char.NewLord = true
	w.TouchLoc(who)
	return nil
}

// payNPCost charges toPlayer the Noble Points invested in who when the rules
// require it, refunding them to the losing faction of the same nation
// (olympia/swear.c:unit_deserts).
//
// INTENT: unit_deserts waives the cost whenever both factions share a
// nation, though its own comment says the only other free case is
// "reclaiming our own" and doc/r.texi "When a Noble Deserts" says a noble
// that "belonged to another player in your nation" costs "the normal NP
// cost"; only a faction reclaiming its own noble goes free.
//
// SIMPLIFIED: unit_deserts refunds the losing faction in every paid
// transfer, but its comment says only when the noble goes to "someone from
// his nation"; across a neutral nation's border the loser gets nothing back
// until #84 is decided.
func (w *World) payNPCost(who, toPlayer id.EntityID) error {
	if w.IsRealNPC(toPlayer) {
		return nil
	}
	sp := w.Player(who)
	if e, _ := w.Get(who); w.IsRealNPC(sp) && e.Misc != nil && e.Misc.OldLord != id.Zero {
		sp = e.Misc.OldLord // a deserted noble's real faction
	}
	if sp == toPlayer || sp == id.Zero || w.IsRealNPC(sp) && w.Nation(sp) == id.Zero {
		return nil
	}
	nsp, nto := w.Nation(sp), w.Nation(toPlayer)
	// INTENT: owner ruling for #65: unlike swear.c:unit_deserts, charge
	// and refund no NP if either regular faction has no nation.
	if nsp == id.Zero || nto == id.Zero {
		return nil
	}
	neutral := func(n id.EntityID) bool { nd := w.NationDef(n); return nd != nil && nd.Neutral }
	if nsp != nto && !neutral(nsp) && !neutral(nto) {
		return nil // nobles captured in war cost nothing
	}
	num := w.NPsInvested(who)
	to, ok := w.Get(toPlayer)
	if !ok || to.Player == nil || to.Player.NoblePoints < num {
		return ErrNPCost
	}
	to.Player.NoblePoints -= num
	if num > 0 {
		w.emitPlayer(toPlayer, who, "np_paid", fmt.Sprintf("Paying %s for %s.", npText(num), w.boxName(who)))
	}
	if lose, ok := w.Get(sp); ok && lose.Player != nil && nsp == nto {
		lose.Player.NoblePoints += num
		if num > 0 {
			w.emitPlayer(sp, who, "np_refund", fmt.Sprintf("Receiving %s for the loss of %s.", npText(num), w.boxName(who)))
		}
	}
	return nil
}

// npText writes a Noble Point amount: "1 noble point", "3 noble points".
func npText(n int) string {
	if n == 1 {
		return "1 noble point"
	}
	return fmt.Sprintf("%d noble points", n)
}

// boxName writes an entity as "Name [code]" (olympia/display.c:box_name).
func (w *World) boxName(eid id.EntityID) string {
	if e, ok := w.Get(eid); ok && e.Name != "" {
		return e.Name + " " + eid.Bracketed()
	}
	return eid.Bracketed()
}

// emitPlayer records an event about unit that only player pl sees.
func (w *World) emitPlayer(pl, unit id.EntityID, code, msg string) {
	w.Emit(model.Event{Category: model.EventGeneral, Code: code, Actor: pl, Target: unit, Audience: []id.EntityID{pl}, Message: msg})
}
