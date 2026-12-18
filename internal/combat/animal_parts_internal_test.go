// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
)

const (
	itemRat      id.EntityID = 279
	itemRatTail  id.EntityID = 323
	itemWolf     id.EntityID = 289
	itemWolfHide id.EntityID = 333
)

// The victor gathers up to half as many parts as there were slain beasts,
// and nothing from beasts that lived, or when nobody won
// (olympia/combat.c:deduct_dead, generate_animal_parts).
//
// INTENT: doc/r.texi "Monsters" adds parts "when a rat (or other monster)
// is killed"; generate_animal_parts' rnd(0, max(0/2, 1)) gave a wolf hide
// for half of the battles in which no wolf died.
func TestDeductDeadGathersAnimalParts(t *testing.T) {
	sc := simtest.New(t, 61, 62, Register)
	w := sc.World
	prov := sc.AddProvince(10000, model.SubPlain, "Field")
	pl := sc.AddPlayer(500, "Hunters", 0)
	hunter := sc.AddNoble(5000, pl.ID, prov.ID, "Hunter")
	pack, err := w.CreateMonsterStack(itemRat, 41, prov.ID) // the leader and 40 more
	if err != nil {
		t.Fatal(err)
	}
	sc.Give(pack.ID, itemWolf, 5)
	bc := &BattleContext{Engine: sc.Engine, World: w, DefLoc: prov.ID}

	tails := 0
	for range 50 {
		side := []*Fighter{
			{Unit: pack.ID, Item: itemRat, SavNum: 40, Num: 10},
			{Unit: pack.ID, Item: itemWolf, SavNum: 5, Num: 5},
		}
		before := w.HasItem(hunter.ID, itemRatTail)
		bc.deductDead(side, hunter.ID)
		if got := w.HasItem(hunter.ID, itemRatTail) - before; got > 15 {
			t.Fatalf("30 slain rats gave %d tails, want at most 15", got)
		}
		if w.HasItem(pack.ID, itemRat) != 10 {
			t.Fatalf("pack has %d rats, want 10", w.HasItem(pack.ID, itemRat))
		}
		sc.Give(pack.ID, itemRat, 30)
		bc.deductDead([]*Fighter{{Unit: pack.ID, Item: itemRat, SavNum: 40, Num: 10}}, id.Zero)
		sc.Give(pack.ID, itemRat, 30)
		tails = w.HasItem(hunter.ID, itemRatTail)
	}
	if tails == 0 {
		t.Fatal("50 battles of 30 slain rats gave no tails")
	}
	if hides := w.HasItem(hunter.ID, itemWolfHide); hides != 0 {
		t.Fatalf("wolves that lived gave %d hides, want 0", hides)
	}
	if w.HasItem(pack.ID, itemRatTail) != 0 {
		t.Fatalf("the pack gathered parts from its own dead")
	}
}
