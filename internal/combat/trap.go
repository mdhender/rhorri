// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat

import (
	"rhorri/internal/id"
	"rhorri/internal/sim"
)

// TrapAttack makes up to attacks attacks on who's stack (or ship), each on
// a target chosen as in melee. A hit man has chance percent to die; a hit
// noble instead takes a 1-100 point wound (olympia/combat.c:do_trap_attack).
//
// INTENT: olympia/combat.c:do_trap_attack hits on rnd(1,100) < chance, one
// percent less than the 50% doc/r.texi gives every trap.
func TrapAttack(e *sim.Engine, who id.EntityID, attacks, chance int) {
	w := e.World
	bc := &BattleContext{Engine: e, World: w, DefLoc: w.Subloc(who)}
	side := bc.constructFightList(who, true)
	if len(side) == 0 {
		return
	}
	bc.readyFightList(side)
	for range attacks {
		n := totalDefenders(side, nil, PhaseMelee)
		if n <= 0 {
			break
		}
		man, err := w.System.RNG.Range(1, n)
		if err != nil {
			break
		}
		g := findDefender(side, man, nil, PhaseMelee)
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= chance && g != nil {
			bc.decrementNum(nil, g)
		}
	}
	bc.resolveDead(side)
	// INTENT: combat.c:deduct_dead(l_a, NULL, 0) hands lead_char(NULL) to
	// generate_animal_parts, whose assert fails when a trap kills men or
	// beasts; nobody collects parts from a trap's victims.
	bc.deductDead(side, id.Zero)
	bc.applyStructureDamage(side)
}
