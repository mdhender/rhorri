// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"rhorri/internal/id"
	"rhorri/internal/model"
)

// Cookies: items a location holds that limit how many mobs, demon lords,
// and storms can be raised there (olympia/oly.h).
const (
	ItemMobCookie    id.EntityID = 101
	ItemUndeadCookie id.EntityID = 273
	ItemFogCookie    id.EntityID = 274
	ItemWindCookie   id.EntityID = 275
	ItemRainCookie   id.EntityID = 276
)

// cookieSpec is a row of olympia/npc.c:cookie_monster.
type cookieSpec struct {
	kind       model.Kind
	subkind    model.Subkind
	unitItem   id.EntityID
	terrain    model.Subkind // SubNone = any; provOrCity checked separately
	provOrCity bool
	manKind    id.EntityID
	low, high  int
	name       string
	notHere    string
	noCookies  string
}

var cookieTable = map[id.EntityID]cookieSpec{
	ItemMobCookie: {
		kind:       model.KindChar,
		subkind:    model.SubNI,
		unitItem:   ItemAngryPeasant,
		provOrCity: true,
		manKind:    ItemAngryPeasant,
		low:        12,
		high:       36,
		name:       "Peasant mob",
		notHere:    "Mobs can only be raised in provinces and cities.",
		noCookies:  "A mob has already been raised from this place.",
	},
	ItemUndeadCookie: {
		kind:      model.KindChar,
		subkind:   model.SubDemonLord,
		terrain:   model.SubGraveyard,
		manKind:   ItemCorpse,
		low:       15,
		high:      25,
		name:      "Demon lord",
		notHere:   "Demon lords may only be summoned in graveyards.",
		noCookies: "A demon lord may not be summoned here.",
	},
	ItemRainCookie: {
		kind:      model.KindStorm,
		subkind:   model.SubRain,
		name:      "Rain",
		notHere:   "Rain may not be summoned here.",
		noCookies: "There is no storm to be summoned from this province.",
	},
	ItemWindCookie: {
		kind:      model.KindStorm,
		subkind:   model.SubWind,
		name:      "Wind",
		notHere:   "Wind may not be summoned here.",
		noCookies: "There is no storm to be summoned from this province.",
	},
	ItemFogCookie: {
		kind:      model.KindStorm,
		subkind:   model.SubFog,
		name:      "Fog",
		notHere:   "Fog may not be summoned here.",
		noCookies: "There is no storm to be summoned from this province.",
	},
}

// MayCookieNPC reports whether where can still raise the NPC or storm that
// cookie stands for, telling who why not; who may be id.Zero
// (olympia/npc.c:may_cookie_npc).
func MayCookieNPC(e *Engine, who, where, cookie id.EntityID) bool {
	spec, ok := cookieTable[cookie]
	if !ok {
		return false
	}
	w := e.World
	we, exists := w.Get(where)
	if !exists {
		return false
	}
	badPlace := false
	if spec.terrain != model.SubNone && we.Subkind != spec.terrain {
		badPlace = true
	}
	if spec.provOrCity && we.Subkind != model.SubCity && w.LocDepth(where) != model.DepthProvince {
		badPlace = true
	}
	if badPlace {
		if who != id.Zero {
			e.Emit(who, model.EventSkill, "cookie_wrong_loc", spec.notHere, nil)
		}
		return false
	}
	if w.HasItem(where, cookie) < 1 {
		if who != id.Zero {
			e.Emit(who, model.EventSkill, "cookie_depleted", spec.noCookies, nil)
		}
		return false
	}
	return true
}

// DoCookieNPC uses up one of where's cookies to make its NPC or storm at
// place, summoned by who (id.Zero for none), and returns it, or id.Zero
// when where has none left (olympia/npc.c:do_cookie_npc).
func DoCookieNPC(e *Engine, who, where, cookie, place id.EntityID) id.EntityID {
	if !MayCookieNPC(e, who, where, cookie) {
		return id.Zero
	}
	spec := cookieTable[cookie]
	w := e.World
	indep := w.EnsureIndepPlayer()

	var spawned *model.Entity
	var err error
	if spec.kind == model.KindChar {
		health := 100
		if spec.subkind == model.SubNI {
			health = -1
		}
		spawned, err = w.NewChar(spec.subkind, spec.unitItem, place, health, indep, model.LoyNPC, 0, spec.name)
	} else {
		spawned, err = w.Alloc(spec.kind, spec.subkind, true)
		if err == nil {
			spawned.Name = spec.name
			err = w.SetWhere(spawned.ID, place)
		}
	}
	if err != nil || spawned == nil {
		return id.Zero
	}
	if spawned.Misc == nil {
		spawned.Misc = &model.Misc{}
	}
	spawned.Misc.NPCHome = where
	spawned.Misc.NPCCookie = cookie
	spawned.Misc.SummonedBy = who
	spawned.Misc.NPCCreated = w.System.Clock.Turn

	if spec.manKind != id.Zero && spec.high >= spec.low {
		if qty, err := w.System.RNG.Range(spec.low, spec.high); err == nil && qty > 0 {
			_ = w.AddItem(spawned.ID, spec.manKind, qty)
		}
	}
	w.SubItem(where, cookie, 1)
	return spawned.ID
}

// CreatePeasantMob raises a guarding mob of angry peasants in where from
// its mob cookie, or returns id.Zero when where has raised one already
// (olympia/npc.c:create_peasant_mob).
func CreatePeasantMob(e *Engine, where id.EntityID) id.EntityID {
	mob := DoCookieNPC(e, id.Zero, where, ItemMobCookie, where)
	if mob == id.Zero {
		return id.Zero
	}
	me, _ := e.World.Get(mob)
	me.Name = "Crowd"
	if n, err := e.World.System.RNG.Range(1, 2); err == nil && n == 1 {
		me.Name = "Mob"
	}
	// GUARD 1 takes no time, so the mob guards from the moment it forms.
	me.Char.Guard = true
	return mob
}
