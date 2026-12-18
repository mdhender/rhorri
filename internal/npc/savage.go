// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc

import (
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

// savageRaidOdds is the percent chance each month that savages come to
// raid a structure in a province without a garrison: rnd(1,100) < 95
// skips the rest (olympia/savage.c:init_savage_attacks).
const savageRaidOdds = 95

// autoSavage razes a hated structure it holds, takes an empty one, and
// drums up help before attacking an occupied one. Otherwise it lets go of
// anyone stacked with it and leaves for another province, or disperses
// where no sworn nobles remain (olympia/savage.c:auto_savage).
func autoSavage(e *sim.Engine, who id.EntityID) {
	w := e.World
	if w.StackParent(who) != id.Zero {
		return
	}
	where := w.Subloc(who)
	if savageHates(w, where) && w.BuildingOwner(where) == who {
		queue(e, who, "raze")
		return
	}
	if target := savageHateHere(w, where); target != id.Zero {
		if w.BuildingOwner(target) == id.Zero {
			// ENTER is MOVE into a sublocation (olympia/glob.c "enter").
			queue(e, who, "move %s", target.Code())
			queue(e, who, "raze")
			return
		}
		if w.ControlledHumansHere(target) != id.Zero {
			if w.HasItem(who, skills.ItemDrum) < 1 {
				_ = w.AddItem(who, skills.ItemDrum, 1)
			}
			queue(e, who, "use %s %d", skills.ItemDrum.Code(), skills.SavageCallToArms)
			queue(e, who, "wait time %d", rnd(w, 35, 50))
			queue(e, who, "attack %s", target.Code())
			return
		}
	}
	if ent, ok := w.Get(who); ok {
		for _, i := range ent.Here {
			if ie, ok := w.Get(i); ok && ie.Kind == model.KindChar {
				queue(e, who, "unstack %s", i.Code())
			}
		}
	}
	if w.ControlledHumansHere(where) == id.Zero {
		queue(e, who, "die")
		return
	}
	npcMove(e, who)
}

// savageHateHere returns the first structure in where that savages tear
// down (olympia/savage.c:savage_hate_here).
func savageHateHere(w *world.World, where id.EntityID) id.EntityID {
	loc, ok := w.Get(where)
	if !ok {
		return id.Zero
	}
	for _, i := range loc.Here {
		if w.IsLocOrShip(i) && w.LocDepth(i) == model.DepthBuild && savageHates(w, i) {
			return i
		}
	}
	return id.Zero
}

// initSavageAttacks gives each structure standing in a province without a
// garrison a 5% chance each month that savages from a neighboring province
// come to raid it, while the world has room for more savages
// (olympia/savage.c:init_savage_attacks).
//
// INTENT: init_savage_attacks counts the savages once, so one month can
// raise any number past MAX_SAVAGES; the count includes the raiders it
// calls, so the limit holds.
func initSavageAttacks(e *sim.Engine) {
	w := e.World
	count := skills.CountSavages(w)
	for _, fort := range w.ByKind(model.KindLoc) {
		if count >= skills.MaxSavages {
			return
		}
		if w.LocDepth(fort.ID) != model.DepthBuild || w.GarrisonHere(w.Province(fort.ID)) != id.Zero {
			continue
		}
		if rnd(w, 1, 100) < savageRaidOdds {
			continue
		}
		where := w.Subloc(fort.ID)
		if w.LocDepth(where) != model.DepthProvince {
			continue
		}
		for _, ex := range landExits(w, id.Zero, where) {
			if skills.CallSavage(e, ex.Destination, where, fort.ID, skills.SavageRaid) {
				count++
				break
			}
		}
	}
}
