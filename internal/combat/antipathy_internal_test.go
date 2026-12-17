// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
)

// hits counts how many of n swings land.
func hits(bc *BattleContext, f, g *Fighter, attack, defense, n int) int {
	total := 0
	for range n {
		g.Num, g.TmpNum = 1000, 0
		total += bc.resolveHit([]*Fighter{f}, f, []*Fighter{g}, g, 1, PhaseMelee, attack, defense)
	}
	return total
}

// A priest's stack gets +10 attack against a magician only with antipathy
// on (olympia/combat.c:1924); with antipathy on, a blessing does not protect
// a magician (olympia/combat.c:2059).
func TestAntipathyCombatBonuses(t *testing.T) {
	sc := simtest.New(t, 41, 42, Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	pl := sc.AddPlayer(500, "P", 0)
	priest := sc.AddNoble(5000, pl.ID, prov.ID, "Priest")
	sc.Teach(priest.ID, id.EntityID(2200))
	mage := sc.AddNoble(5001, pl.ID, prov.ID, "Mage")
	mage.Char.Magic = &model.CharMagic{Magician: true}
	layman := sc.AddNoble(5002, pl.ID, prov.ID, "Layman")
	bc := &BattleContext{Engine: sc.Engine, World: sc.World, DefLoc: prov.ID}

	f := &Fighter{Unit: priest.ID, IsNoble: true, Num: 1}
	g := &Fighter{Unit: mage.ID, IsNoble: true}
	// Attack 0 never hits without a bonus.
	if got := hits(bc, f, g, 0, 1, 50); got != 0 {
		t.Fatalf("antipathy off: %d hits, want 0", got)
	}
	sc.World.System.MPAntipathy = true
	if got := hits(bc, f, g, 0, 1, 50); got < 30 {
		t.Fatalf("antipathy on: %d hits of 50, want most", got)
	}
	// A plain defender is no target for the bonus.
	if got := hits(bc, f, &Fighter{Unit: layman.ID, Item: ItemSoldier}, 0, 1, 50); got != 0 {
		t.Fatalf("against a layman: %d hits, want 0", got)
	}

	// A huge blessing makes a hit nearly impossible, unless antipathy voids it.
	attacker := &Fighter{Unit: layman.ID, IsNoble: true, Num: 1}
	g = &Fighter{Unit: mage.ID, Item: ItemSoldier}
	if err := sc.World.AddEffect(mage.ID, model.Effect{Type: model.EffectDefense, Days: 30, Data: 100000}); err != nil {
		t.Fatal(err)
	}
	if got := hits(bc, attacker, g, 10, 10, 50); got < 10 {
		t.Fatalf("antipathy on: blessed magician took %d hits, want many", got)
	}
	sc.World.System.MPAntipathy = false
	if got := hits(bc, attacker, g, 10, 10, 50); got != 0 {
		t.Fatalf("antipathy off: blessed magician took %d hits, want 0", got)
	}
}
