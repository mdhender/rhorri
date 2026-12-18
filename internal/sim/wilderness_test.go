// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"fmt"
	"strings"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

// Forty lone nobles walk into the wilderness. Ambushes come only when the
// GM turns them on (olympia/npc.c:wilderness_attack_check, disabled with
// #if 0 in olympia/move.c), and then bandits, wolves, rats, or wild men of
// the independent player come out of hiding.
func TestWildernessAttacksOnlyWhenAllowed(t *testing.T) {
	walk := func(allow bool) (*world.World, []id.EntityID) {
		sc := NewScenario(t, 71, 72)
		w := sc.World
		w.System.AllowWildernessAttacks = allow
		home := sc.AddProvince(10000, model.SubPlain, "Home")
		wild := sc.AddProvince(10001, model.SubPlain, "Wild")
		sc.LinkProvinces(home.ID, wild.ID, model.DirEast)
		pl := sc.AddPlayer(500, "Walkers", 50)
		var block strings.Builder
		fmt.Fprintf(&block, "begin %s\n", pl.ID)
		for i := range 40 {
			n := sc.AddNoble(id.EntityID(5000+i), pl.ID, home.ID, "Walker")
			fmt.Fprintf(&block, "unit %s\nmove east\n", n.ID)
		}
		block.WriteString("end\n")
		sc.SubmitOrders(block.String())
		sc.RunTurn()
		var out []id.EntityID
		for _, ev := range w.Events {
			if ev.Code == "bandits_appear" {
				out = append(out, ev.Actor)
			}
		}
		return w, out
	}
	if _, got := walk(false); len(got) != 0 {
		t.Fatalf("ambushes with the option off: %v", got)
	}
	w, got := walk(true)
	if len(got) == 0 {
		t.Fatal("no ambush among forty lone nobles")
	}
	beasts := map[id.EntityID]bool{32: true, 279: true, 283: true, 289: true}
	for _, b := range got {
		be, ok := w.Get(b)
		if !ok {
			continue // killed in its ambush
		}
		if !beasts[be.Char.UnitItem] || w.Player(b) != w.System.IndepPlayer {
			t.Errorf("ambusher %s is %s of %s", b, be.Char.UnitItem, w.Player(b))
		}
		if n := w.HasItem(b, be.Char.UnitItem) + 1; n < 4 || n > 9 {
			t.Errorf("ambusher %s has %d beasts, want 4-9", b, n)
		}
	}
}
