// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat_test

import (
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

// A noble who beats a stack of rats collects rat tails to sell to a
// city's bounty (doc/r.texi "Monsters", olympia/combat.c:deduct_dead).
func TestWinnerGathersAnimalParts(t *testing.T) {
	const itemRat, itemRatTail id.EntityID = 279, 323
	sc := simtest.New(t, 71, 72, combat.Register)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	pl := sc.AddPlayer(500, "Hunters", 0)
	hunter := sc.AddNoble(5000, pl.ID, prov.ID, "Hunter")
	sc.Give(hunter.ID, sim.ItemGold, 500)
	sc.Give(hunter.ID, combat.ItemKnight, 30)
	hunter.Char.BreakPoint = 0
	rats, err := w.CreateMonsterStack(itemRat, 21, prov.ID) // the leader and 20 more
	if err != nil {
		t.Fatal(err)
	}
	if got := combat.RegularCombat(sc.Engine, hunter.ID, rats.ID, true, id.Zero); got != combat.OutcomeAttackerWon {
		t.Fatalf("outcome = %v, want attacker won", got)
	}
	slain := 20 - w.HasItem(rats.ID, itemRat)
	if tails := w.HasItem(hunter.ID, itemRatTail); tails < 1 || tails > max(slain/2, 1) {
		t.Fatalf("hunter gathered %d tails from %d slain rats, want 1 to %d", tails, slain, max(slain/2, 1))
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}
