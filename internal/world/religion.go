// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"rhorri/internal/id"
	"rhorri/internal/model"
)

// Clergy records the High Priest and two Bishops a religion named at the
// last monthly piety award (high_priest and bishops in struct
// entity_religion_skill, olympia/oly.h). The skill catalog is read-only, so
// the ranking lives in SystemConfig.
type Clergy struct {
	Religion   id.EntityID    `json:"religion"`
	HighPriest id.EntityID    `json:"high_priest,omitempty"`
	Bishops    [2]id.EntityID `json:"bishops,omitempty"`
}

// ClergyOf returns the ranking record for religion, or nil.
func (w *World) ClergyOf(religion id.EntityID) *Clergy {
	for i := range w.System.Clergy {
		if w.System.Clergy[i].Religion == religion {
			return &w.System.Clergy[i]
		}
	}
	return nil
}

// skillEntity returns the definition entity of skill sk from the world or
// the static catalog, or nil.
func (w *World) skillEntity(sk id.EntityID) *model.Entity {
	if e, ok := w.Get(sk); ok {
		return e
	}
	if cat := w.catalog(); cat != nil {
		return cat.Skill(sk)
	}
	return nil
}

// skillSchool returns the category skill at the root of sk's required-skill
// chain (olympia/use.c:skill_school).
func (w *World) skillSchool(sk id.EntityID) id.EntityID {
	for range 64 {
		def := w.SkillDef(sk)
		if def == nil {
			return id.Zero
		}
		if def.RequiredSkill == id.Zero {
			return sk
		}
		sk = def.RequiredSkill
	}
	return id.Zero
}

// PriestOf returns the religion school who is a priest of, or id.Zero. A
// noble is a priest when he knows a religion school skill or carries an
// artifact granting one (is_priest in olympia/oly.h, use.c:has_subskill).
// Dead bodies keep their skills, so they answer too.
func (w *World) PriestOf(who id.EntityID) id.EntityID {
	e, ok := w.Get(who)
	if !ok || e.Char == nil {
		return id.Zero
	}
	for _, s := range e.Char.Skills {
		if s.Know != model.SkillKnown {
			continue
		}
		if se := w.skillEntity(s.Skill); se != nil && se.Subkind == model.SubReligion {
			return w.skillSchool(s.Skill)
		}
	}
	for _, it := range e.Items {
		def := w.ItemDef(it.Item)
		if def == nil || def.Artifact == nil || def.Artifact.Type != model.ArtSkill {
			continue
		}
		sk := id.EntityID(def.Artifact.Param1)
		if se := w.skillEntity(sk); se != nil && se.Subkind == model.SubReligion {
			return w.skillSchool(sk)
		}
	}
	return id.Zero
}

// IsMember reports whether who is a priest of religion or follows one
// (olympia/relig.c:is_member).
func (w *World) IsMember(who, religion id.EntityID) bool {
	e, ok := w.Get(who)
	if !ok || e.Char == nil || religion == id.Zero {
		return false
	}
	if w.PriestOf(who) == religion {
		return true
	}
	return e.Char.Religion != nil && e.Char.Religion.Priest != id.Zero &&
		w.PriestOf(e.Char.Religion.Priest) == religion
}

// TempleReligion returns the religion a dedicated temple belongs to, or
// id.Zero when where is not a dedicated temple (is_temple in olympia/oly.h).
func (w *World) TempleReligion(where id.EntityID) id.EntityID {
	if e, ok := w.Get(where); ok && e.Subkind == model.SubTemple && e.Subloc != nil {
		return e.Subloc.Guild
	}
	return id.Zero
}
