// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc

import (
	"fmt"
	"slices"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

// Beasts of Hades (olympia/oly.h).
const (
	itemSpirit        id.EntityID = 26
	itemLesserDemon   id.EntityID = 314
	itemGreaterDemon  id.EntityID = 315
	hadesDenizenLimit             = 25
)

// createNewBeasts makes a stack of a random wild beast of subkind sk (any
// when model.SubNone) in where: usually 1-6 of them, rarely many more
// (olympia/npc.c:create_new_beasts). It returns id.Zero when no beast fits.
func createNewBeasts(e *sim.Engine, where id.EntityID, sk model.Subkind) id.EntityID {
	w := e.World
	beast := w.RandomBeast(sk)
	if beast == id.Zero {
		return id.Zero
	}
	total := rnd(w, 1, 6)
	for total < 100 && rnd(w, 1, 6) == 1 {
		total += rnd(w, 1, 6)
	}
	e.Emit(id.Zero, model.EventSystem, "new_beasts",
		fmt.Sprintf("Selected %d %s for new beast stack in %s.", total, name(w, beast), name(w, where)),
		map[string]any{"item": beast.Code(), "qty": total, "where": where.Code()})
	stack, err := w.CreateMonsterStack(beast, total, where)
	if err != nil {
		return id.Zero
	}
	return stack.ID
}

// autoHades keeps Hades stocked with 25 denizens of its king: tortured
// spirits, ghosts, demons, and undead beasts, all of which attack anyone
// (olympia/hades.c:auto_hades, create_hades_nasty).
func autoHades(e *sim.Engine) {
	w := e.World
	pe, ok := w.Get(w.System.HadesPlayer)
	if !ok || pe.Player == nil {
		return
	}
	reg, ok := w.Get(w.System.HadesRegion)
	if !ok || len(reg.Here) == 0 {
		return
	}
	for n := len(pe.Player.Units); n < hadesDenizenLimit; n++ {
		where := reg.Here[rnd(w, 0, len(reg.Here)-1)]
		createHadesNasty(e, where)
	}
}

// createHadesNasty makes one denizen of Hades in where
// (olympia/hades.c:create_hades_nasty).
func createHadesNasty(e *sim.Engine, where id.EntityID) {
	w := e.World
	pl := w.System.HadesPlayer
	newChar := func(item id.EntityID, title string, rating int) *model.Entity {
		c, err := w.NewChar(model.SubNI, item, where, 100, pl, model.LoyNPC, 0, title)
		if err != nil {
			return nil
		}
		c.Char.Attack, c.Char.Defense = rating, rating
		return c
	}
	var c *model.Entity
	switch rnd(w, 1, 5) {
	case 1:
		if c = newChar(itemSpirit, "Tortured spirits", 0); c != nil {
			_ = w.AddItem(c.ID, itemSpirit, rnd(w, 25, 75))
		}
	case 2:
		c = newChar(itemSpirit, "Ghostly presence", 100)
	case 3:
		if c = newChar(itemLesserDemon, "Lesser Demon", 250); c != nil {
			_ = w.AddItem(c.ID, itemSpirit, rnd(w, 50, 150))
		}
	case 4:
		if c = newChar(itemGreaterDemon, "Greater Demon", 500); c != nil {
			_ = w.AddItem(c.ID, itemSpirit, rnd(w, 100, 250))
		}
	default:
		// INTENT: create_hades_nasty makes these undead with
		// create_new_beasts, which gives them to indep_player, so the King
		// of Hades never counts them and keeps making more; they serve him.
		stack := createNewBeasts(e, where, model.SubUndead)
		if se, ok := w.Get(stack); ok {
			_ = w.SetLord(stack, pl)
			_ = skills.GenerateTreasure(e, stack, 1)
			c = se
		}
	}
	if c != nil {
		c.Char.NPCProg = ProgBalrog
	}
}

// adjustMonsters adds wandering beasts to the wilderness and thins out
// crowded monster stacks at the end of the month
// (olympia/day.c:adjust_monsters).
//
// SIMPLIFIED: lose_monsters, by which elves wander off and corpses crumble,
// is not ported yet.
func adjustMonsters(e *sim.Engine) {
	reseedMonsterProvinces(e)
	weakenMonsters(e)
}

// monsterProvince reports whether a wild beast stack may appear in loc: a
// thinly settled land province of the overworld
// (olympia/day.c:reseed_monster_provinces).
func monsterProvince(w *world.World, loc *model.Entity) bool {
	switch loc.Subkind {
	case model.SubOcean, model.SubMineShaft, model.SubMineShaftNotDone:
		return false
	}
	return world.LocDepthOf(loc.Kind, loc.Subkind) == model.DepthProvince &&
		w.HasItem(loc.ID, sim.ItemPeasant) <= 100 && !sim.InSpecialPlane(w, loc.ID)
}

// reseedMonsterProvinces starts new wandering beast stacks, each with a
// 1% chance in every wild province without one, while there are fewer
// independent units than half the wild provinces
// (olympia/day.c:reseed_monster_provinces).
//
// Hand-built worlds that never ran the initial seeding get no beasts they
// did not ask for, as with lair monsters.
func reseedMonsterProvinces(e *sim.Engine) {
	w := e.World
	if !w.System.SeedHasRun {
		return
	}
	ip, ok := w.Get(w.System.IndepPlayer)
	if !ok || ip.Player == nil {
		return
	}
	var provs []*model.Entity
	for _, loc := range w.ByKind(model.KindLoc) {
		if monsterProvince(w, loc) {
			provs = append(provs, loc)
		}
	}
	if len(ip.Player.Units) >= len(provs)/2 {
		return
	}
	for _, loc := range provs {
		if slices.ContainsFunc(loc.Here, func(c id.EntityID) bool { return wildBeastStack(w, c) }) {
			continue
		}
		if rnd(w, 1, 100) != 1 {
			continue
		}
		stack := createNewBeasts(e, loc.ID, model.SubNone)
		if stack == id.Zero {
			continue
		}
		if e.QueueNPCOrders != nil {
			e.QueueNPCOrders(stack)
		}
		_ = skills.GenerateTreasure(e, stack, 1)
		e.Emit(id.Zero, model.EventSystem, "beasts_reseeded",
			fmt.Sprintf("Creating new random beast stack in %s.", name(w, loc.ID)),
			map[string]any{"unit": stack.Code(), "where": loc.ID.Code()})
	}
}

// wildBeastStack reports whether c is an NPC stack of fighting wild beasts
// (beast_wild in olympia/u.c).
func wildBeastStack(w *world.World, c id.EntityID) bool {
	ce, ok := w.Get(c)
	if !ok || ce.Kind != model.KindChar || ce.Subkind != model.SubNI || !w.IsNPC(c) {
		return false
	}
	def := w.ItemDef(unitItem(w, c))
	return def != nil && def.Wild != 0 && def.Attack+def.Defense != 0
}

// weakenMonsters thins out monster stacks crowded behind others of the
// independent player: from third place back a stack loses a beast each
// month, and from sixth place back it dies (olympia/day.c:weaken_monsters).
func weakenMonsters(e *sim.Engine) {
	w := e.World
	ip, ok := w.Get(w.System.IndepPlayer)
	if !ok || ip.Player == nil {
		return
	}
	for _, i := range slices.Clone(ip.Player.Units) {
		item := unitItem(w, i)
		if _, ok := w.Get(i); !ok || item == id.Zero {
			continue
		}
		switch place := placeHere(w, w.Subloc(i), i); {
		case place > 4:
			say(e, i, "npc_excess", "Killed off for excess.")
			combat.KillChar(e, i, id.Zero, combat.DeathNothing)
		case place > 1:
			say(e, i, "npc_weaken", "Weakening.")
			if w.HasItem(i, item) > 0 {
				w.SubItem(i, item, 1)
			} else {
				say(e, i, "npc_crowded", "Overcrowding suicide.")
				combat.KillChar(e, i, id.Zero, combat.DeathNothing)
			}
		}
	}
}
