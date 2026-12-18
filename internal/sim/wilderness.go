// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
)

// Beasts that ambush travellers in the wilderness (olympia/oly.h).
const (
	itemSavage id.EntityID = 32
	itemRat    id.EntityID = 279
	itemBandit id.EntityID = 283
	itemWolf   id.EntityID = 289
	skillDol   id.EntityID = 2200
)

// wildernessAttackCheck gives a small party that has just entered thinly
// settled wilderness a 1 in 16 chance of meeting bandits, wolves, rats, or
// wild men, who attack half the time. Priests of Dol are left alone, as is
// anyone when World.System.AllowWildernessAttacks is off
// (olympia/npc.c:wilderness_attack_check, called from move.c under #if 0).
func (e *Engine) wildernessAttackCheck(who, where id.EntityID) {
	w := e.World
	if !w.System.AllowWildernessAttacks {
		return
	}
	loc, ok := w.Get(where)
	if !ok || w.LocDepth(where) != model.DepthProvince || loc.Subkind == model.SubOcean ||
		w.HasItem(where, ItemPeasant) >= 100 || InSpecialPlane(w, where) {
		return
	}
	if n, err := w.System.RNG.Range(1, 16); err != nil || n > 1 {
		return
	}
	ent, ok := w.Get(who)
	if !ok || ent.Kind != model.KindChar || ent.Char == nil || w.IsNPC(who) ||
		w.CharReallyHidden(who) || ent.Char.Moving > 0 {
		return
	}
	members := w.StackMembers(who)
	figures := 0
	for _, m := range members {
		figures += w.CountManItems(m)
		if w.PriestOf(m) == skillDol {
			return
		}
	}
	if len(members) > 1 || figures > 10 {
		return
	}
	stack, item := e.createBandit(where)
	if stack == id.Zero {
		return
	}
	pl := w.Player(stack)
	_ = orders.QueueOrder(w, pl, stack, "wait time 0")
	if w.HasArtifact(who, model.ArtSafety, int(item), 0, false) == id.Zero {
		if n, err := w.System.RNG.Range(1, 2); err == nil && n == 1 {
			_ = orders.QueueOrder(w, pl, stack, "attack "+who.Code())
		}
	}
}

// createBandit brings a small band of thieves, wolves, rats, or wild men
// with a little gold out of hiding in where, returning the stack and its
// beast (olympia/npc.c:create_bandit).
func (e *Engine) createBandit(where id.EntityID) (id.EntityID, id.EntityID) {
	w := e.World
	kinds := [...]struct {
		item id.EntityID
		verb string
	}{
		{itemBandit, "come"},
		{itemWolf, "come"},
		{itemRat, "comes"},
		{itemSavage, "come"},
	}
	pick, err := w.System.RNG.Range(0, len(kinds)-1)
	if err != nil {
		return id.Zero, id.Zero
	}
	k := kinds[pick]
	total, err := w.System.RNG.Range(4, 9)
	if err != nil {
		return id.Zero, id.Zero
	}
	stack, err := w.CreateMonsterStack(k.item, total, where)
	if err != nil {
		return id.Zero, id.Zero
	}
	e.EmitLocation(where, stack.ID, model.EventGeneral, "bandits_appear",
		fmt.Sprintf("%s [%s] %s out of hiding.", stack.Name, stack.ID.Code(), k.verb),
		map[string]any{"unit": stack.ID.Code()})
	if gold, err := w.System.RNG.Range(25, 250); err == nil {
		_ = w.AddItem(stack.ID, ItemGold, gold)
	}
	return stack.ID, k.item
}
