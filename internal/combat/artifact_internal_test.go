// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/world"
)

// swings counts how many of n swings land in phase.
func swings(bc *BattleContext, f, g *Fighter, phase Phase, attack, defense, n int) int {
	total := 0
	for range n {
		g.Num, g.TmpNum = 1000, 0
		total += bc.resolveHit([]*Fighter{f}, f, []*Fighter{g}, g, 1, phase, attack, defense)
	}
	return total
}

func arm(t *testing.T, w *world.World, who id.EntityID, a model.Artifact) {
	t.Helper()
	piece, err := w.CreateUniqueItem(who, model.SubMagicArtifact, "Test artifact")
	if err != nil {
		t.Fatal(err)
	}
	piece.Item.Artifact = &a
}

func artifactBattle(t *testing.T) (*simtest.Scenario, *BattleContext, id.EntityID, id.EntityID) {
	t.Helper()
	sc := simtest.New(t, 51, 52, Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	pl := sc.AddPlayer(500, "P", 0)
	a := sc.AddNoble(5000, pl.ID, prov.ID, "Attacker")
	d := sc.AddNoble(5001, pl.ID, prov.ID, "Defender")
	return sc, &BattleContext{Engine: sc.Engine, World: sc.World, DefLoc: prov.ID}, a.ID, d.ID
}

// A combat artifact adds its bonus to the attack of the noble bearing it
// (N parts) or the men he leads (M parts), only in the phase it names
// (olympia/combat.c:1956, doc/r.texi "Combat Artifacts").
func TestCombatArtifactAttack(t *testing.T) {
	sc, bc, att, def := artifactBattle(t)
	noble := &Fighter{Unit: att, IsNoble: true, Num: 1}
	men := &Fighter{Unit: att, Item: ItemSoldier, Num: 10}
	target := func() *Fighter { return &Fighter{Unit: def, Item: ItemSoldier} }

	// Attack 0 never hits without a bonus.
	if got := swings(bc, noble, target(), PhaseMelee, 0, 1, 50); got != 0 {
		t.Fatalf("no artifact: %d hits", got)
	}
	arm(t, sc.World, att, model.Artifact{Type: model.ArtCombat, Param1: 50, Param2: world.CANMelee})
	if got := swings(bc, noble, target(), PhaseMelee, 0, 1, 50); got < 40 {
		t.Fatalf("noble melee artifact: %d of 50 hits, want most", got)
	}
	if got := swings(bc, noble, target(), PhaseMissile, 0, 1, 50); got != 0 {
		t.Fatalf("melee artifact helped a missile attack: %d hits", got)
	}
	if got := swings(bc, men, target(), PhaseMelee, 0, 1, 50); got != 0 {
		t.Fatalf("noble-only artifact helped his men: %d hits", got)
	}
	arm(t, sc.World, att, model.Artifact{Type: model.ArtCombat, Param1: 50, Param2: world.CAMMissile})
	if got := swings(bc, men, target(), PhaseMissile, 0, 1, 50); got < 40 {
		t.Fatalf("men missile artifact: %d of 50 hits, want most", got)
	}
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}

// Improved Attack helps only the soldier kind it names, and never the noble
// himself (olympia/combat.c:1986 passes FK_noble, which matches no item).
func TestImprovedAttackArtifact(t *testing.T) {
	sc, bc, att, def := artifactBattle(t)
	arm(t, sc.World, att, model.Artifact{Type: model.ArtImprvAtt, Param1: 50, Param2: int(ItemPikeman)})
	target := func() *Fighter { return &Fighter{Unit: def, Item: ItemSoldier} }
	if got := swings(bc, &Fighter{Unit: att, Item: ItemPikeman, Num: 10}, target(), PhaseMelee, 0, 1, 50); got < 40 {
		t.Fatalf("pikemen: %d of 50 hits, want most", got)
	}
	if got := swings(bc, &Fighter{Unit: att, Item: ItemSoldier, Num: 10}, target(), PhaseMelee, 0, 1, 50); got != 0 {
		t.Fatalf("soldiers helped by a pikeman artifact: %d hits", got)
	}
	if got := swings(bc, &Fighter{Unit: att, IsNoble: true, Num: 1}, target(), PhaseMelee, 0, 1, 50); got != 0 {
		t.Fatalf("noble helped by a soldier artifact: %d hits", got)
	}
}

// INTENT: doc/r.texi "Combat Artifacts" and "Improved Defense" give defense
// bonuses to the bearer and the men he controls; olympia/combat.c:2070-2100
// reads the attacker's artifacts and soldier kind. Only the defender's
// artifacts count.
func TestCombatArtifactDefenseUsesDefender(t *testing.T) {
	sc, bc, att, def := artifactBattle(t)
	striker := &Fighter{Unit: att, Item: ItemSoldier, Num: 10}
	// Defense 0 against attack 1: every swing lands without a bonus.
	if got := swings(bc, striker, &Fighter{Unit: def, IsNoble: true}, PhaseMelee, 1, 0, 50); got != 50 {
		t.Fatalf("no artifact: %d of 50 hits", got)
	}

	// The attacker carrying defense artifacts must not shield the defender.
	arm(t, sc.World, att, model.Artifact{Type: model.ArtCombat, Param1: 1000, Param2: world.CANMeleeD | world.CAMMeleeD})
	arm(t, sc.World, att, model.Artifact{Type: model.ArtImprvDef, Param1: 1000, Param2: int(ItemSoldier)})
	if got := swings(bc, striker, &Fighter{Unit: def, IsNoble: true}, PhaseMelee, 1, 0, 50); got != 50 {
		t.Fatalf("attacker's artifacts shielded the defender: %d of 50 hits", got)
	}

	// The defender's own artifacts do.
	arm(t, sc.World, def, model.Artifact{Type: model.ArtCombat, Param1: 1000, Param2: world.CANMeleeD})
	if got := swings(bc, striker, &Fighter{Unit: def, IsNoble: true}, PhaseMelee, 1, 0, 50); got > 2 {
		t.Fatalf("defender's noble artifact: %d of 50 hits, want almost none", got)
	}
	if got := swings(bc, striker, &Fighter{Unit: def, IsNoble: true}, PhaseMissile, 1, 0, 50); got != 50 {
		t.Fatalf("melee defense artifact helped against missiles: %d of 50", got)
	}
	if got := swings(bc, striker, &Fighter{Unit: def, Item: ItemPikeman}, PhaseMelee, 1, 0, 50); got != 50 {
		t.Fatalf("noble defense artifact helped his men: %d of 50", got)
	}
	arm(t, sc.World, def, model.Artifact{Type: model.ArtImprvDef, Param1: 1000, Param2: int(ItemPikeman)})
	if got := swings(bc, striker, &Fighter{Unit: def, Item: ItemPikeman}, PhaseMelee, 1, 0, 50); got > 2 {
		t.Fatalf("defender's pikeman artifact: %d of 50 hits, want almost none", got)
	}
}

// Defensive Terrain Enchantment multiplies defense only in its terrain
// (olympia/combat.c:2110).
func TestTerrainArtifact(t *testing.T) {
	sc, bc, att, def := artifactBattle(t)
	striker := &Fighter{Unit: att, Item: ItemSoldier, Num: 10}
	arm(t, sc.World, def, model.Artifact{Type: model.ArtTerrain, Param1: 9900, Param2: int(model.SubForest)})
	if got := swings(bc, striker, &Fighter{Unit: def, IsNoble: true}, PhaseMelee, 1, 1, 200); got < 70 {
		t.Fatalf("forest artifact on a plain: %d of 200 hits, want about half", got)
	}
	arm(t, sc.World, def, model.Artifact{Type: model.ArtTerrain, Param1: 9900, Param2: int(model.SubPlain)})
	if got := swings(bc, striker, &Fighter{Unit: def, IsNoble: true}, PhaseMelee, 1, 1, 200); got > 10 {
		t.Fatalf("plain artifact on a plain: %d of 200 hits, want about 2", got)
	}
}
