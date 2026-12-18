// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// Trap describes a religious trap a priest may set in his holy terrain
// (struct trap_struct, traps[] in olympia/move.c).
type Trap struct {
	Name     string
	Attacks  int
	Chance   int // percent chance each attack kills a man or wounds a noble
	Ignored  string
	Flying   string
	Attack   string
	BeastsOK bool // wild beasts pass by without setting it off
}

// Traps lists the trap each religion's priests may set, by religion school.
//
// INTENT: doc/r.texi "Boulder Trap [2137]", "Snake Trap [2235]", "Create
// Deadfall [2335]", and "Set Quicksand Trap [2534]" say wild beasts avoid
// those traps; olympia/move.c:check_arrival_effects springs them on beasts.
var Traps = map[id.EntityID]Trap{
	2000: {"water elemental", 10, 50,
		"A water elemental eyes you warily as you arrive.",
		"You see an odd spot of water in the ocean below.",
		"A water elemental attacks as you enter the province!", false},
	2200: {"snake", 10, 50,
		"A nest of snakes rattles menacingly as you pass by.",
		"You spot a nest of snakes in the province below.",
		"A nest of snakes attacks as you enter the province!", true},
	2100: {"boulder", 10, 50,
		"A precarious pile of boulders shifts slightly as you pass by.",
		"You spot a strange pile of boulders in the province below.",
		"A boulder trap collapses on you as you enter the province!", true},
	2300: {"deadfall", 10, 50,
		"A dead tree shifts slightly as you pass by.",
		"You spot an odd-looking dead tree in the province below.",
		"A deadfall drops on you as you enter the province!", true},
	2500: {"quicksand", 10, 50,
		"A pool of quicksand gurgles as you pass by.",
		"You spot a patch of odd-colored sand in the province below.",
		"You stumble into a patch of quicksand as you enter the province!", true},
}

// checkArrivalEffects springs religious traps set in where on a stack or
// ship that has just arrived there (olympia/move.c:check_arrival_effects).
// A trap ignores stacks with a priest of its god and flyers; one that
// attacks is used up.
func (e *Engine) checkArrivalEffects(who, where id.EntityID, flying bool) {
	w := e.World
	loc, ok := w.Get(where)
	if !ok {
		return
	}
	members := w.StackMembers(who)
	leader := who
	if w.IsShip(who) {
		members = w.AllCharHere(who)
		leader = w.BuildingOwner(who)
	}
	if leader == id.Zero {
		return
	}
	var sprung []model.Effect
	for _, ef := range loc.Effects {
		if ef.Type != model.EffectReligionTrap {
			continue
		}
		trap, ok := Traps[id.EntityID(ef.Subtype)]
		if !ok {
			continue
		}
		priestHere := false
		for _, m := range members {
			if w.PriestOf(m) == id.EntityID(ef.Subtype) {
				priestHere = true
			}
		}
		if priestHere {
			e.Emit(leader, model.EventReligion, "trap_ignored", trap.Ignored, nil)
			continue
		}
		if flying {
			if roll, err := w.System.RNG.Range(1, 4); err == nil && roll > 2 {
				e.Emit(leader, model.EventReligion, "trap_seen", trap.Flying, nil)
			}
			continue
		}
		if trap.BeastsOK {
			if le, ok := w.Get(leader); ok && le.Subkind == model.SubNI && w.IsNPC(leader) {
				continue
			}
		}
		sprung = append(sprung, ef)
		e.Emit(leader, model.EventReligion, "trap_attack", trap.Attack,
			map[string]any{"trap": trap.Name, "where": where.Code()})
		if e.TrapAttack != nil {
			e.TrapAttack(who, trap.Attacks, trap.Chance)
		}
		if _, ok := w.Get(who); !ok {
			break
		}
	}
	for _, ef := range sprung {
		w.DeleteEffect(where, ef.Type, ef.Subtype)
	}
	if _, ok := w.Get(leader); ok {
		CheckFaeryEncounter(e, leader, where)
	}
}

// reportUrchinSpies tells each priest of Ham whose urchin follows who what
// order who is starting, while both are still where the urchin was hired
// (olympia/input.c:do_urchin_spies).
func (e *Engine) reportUrchinSpies(ent *model.Entity) {
	w := e.World
	here := w.Subloc(ent.ID)
	for _, ef := range ent.Effects {
		priest := id.EntityID(ef.Subtype)
		if ef.Type != model.EffectUrchinSpy || id.EntityID(ef.Data) != here || w.Subloc(priest) != here {
			continue
		}
		if _, ok := w.Get(priest); !ok {
			continue
		}
		e.Emit(priest, model.EventReligion, "urchin_report",
			fmt.Sprintf("An urchin reports that %s does %q.", ent.ID, orderText(ent.Command)),
			map[string]any{"target": ent.ID.Code()})
	}
}

func orderText(cmd *model.Command) string {
	text := cmd.Line
	for _, a := range cmd.Args {
		text += " " + a
	}
	return text
}
