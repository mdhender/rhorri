// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package npc runs the AI of independent monsters and other NPC units: each
// month and whenever a unit finishes its orders, it picks the unit's next
// orders from its NPC program and queues them (olympia/npc.c).
package npc

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

// NPC programs stored in model.Character.NPCProg (PROG_* in olympia/oly.h).
const (
	ProgBandit        = 1
	ProgSublocMonster = world.ProgSublocMonster
	ProgNPCToken      = 3
	ProgBalrog        = world.ProgBalrog
	ProgDumbMonster   = 5
	ProgSmartMonster  = 6
	ProgOrc           = 7
	ProgElf           = 8
	ProgDaemon        = 9
)

// defaultSplit is the stack size an NPC beast splits at when its item names
// none (olympia/oly.h:item_split).
const defaultSplit = 50

// Register adds the NPC order engine to e: the THINK order, NPC breeding,
// the monthly queueing of NPC orders, and e.QueueNPCOrders for code that
// creates monsters.
func Register(e *sim.Engine) {
	e.QueueNPCOrders = func(who id.EntityID) {
		doNPCOrders(e, who, false, false)
	}
	e.Register(sim.CommandSpec{Name: "think", Priority: 0, Start: cmdThink})
	registerBreed(e)
	e.OnPreMonth(queueNPCOrders)
	e.OnPostMonth(adjustMonsters)
}

// programs maps each NPC program to the function that picks its orders
// (olympia/npc.c:do_npc_orders).
var programs = map[int]func(e *sim.Engine, who id.EntityID){
	ProgBandit:        autoBandit,
	ProgSublocMonster: autoSubloc,
	ProgNPCToken:      npcMove,
	ProgBalrog:        autoBalrog,
	ProgDumbMonster:   autoDumb,
	ProgSmartMonster:  autoSmart,
	ProgOrc:           autoOrc,
	ProgElf:           autoElf,
	ProgDaemon:        autoDaemon,
}

// programZero picks the orders of a unit with no NPC program by what it is:
// an unsworn noble, a lost soul, a demon lord, a savage, or a peasant mob
// (olympia/npc.c:do_npc_orders).
func programZero(ent *model.Entity) (func(e *sim.Engine, who id.EntityID), bool) {
	switch ent.Subkind {
	case model.SubNone:
		return autoUnsworn, true
	case model.SubLostSoul:
		return npcMove, true
	case model.SubDemonLord:
		return autoUndead, true
	case model.SubNI:
		switch ent.Char.UnitItem {
		case skills.ItemSavage:
			return autoSavage, true
		case sim.ItemPeasant, skills.ItemAngryPeasant:
			return autoMob, true
		}
	}
	return nil, false
}

// queueNPCOrders gives every idle unit of the independent, Faery, and Hades
// players fresh orders at the start of the month, first filling Hades with
// its denizens (olympia/npc.c:queue_npc_orders). Worlds without those
// players, or without units, are left alone.
//
// INTENT: queue_npc_orders loops only over indep_player's units, so the
// Faery Hunts (faery_player's PROG_elf units) and the Hades denizens
// (hades_player's PROG_balrog units) never think: hunts never patrol and
// denizens never attack, though find_weakest and auto_balrog spare lone
// wizards in Hades. Their units are included.
//
// INTENT: queue_npc_orders calls init_savage_attacks first, and its loop
// over the independent units then flushes the new raiders' orders, so no
// raid ever happens. Savages come to raid after the other units have their
// orders. Worlds without an independent player raise no raiders.
func queueNPCOrders(e *sim.Engine) {
	w := e.World
	autoHades(e)
	for _, pl := range []id.EntityID{w.System.IndepPlayer, w.System.FaeryPlayer, w.System.HadesPlayer} {
		if pl == id.Zero {
			continue
		}
		pe, ok := w.Get(pl)
		if !ok || pe.Player == nil {
			continue
		}
		for _, who := range slices.Clone(pe.Player.Units) {
			doNPCOrders(e, who, true, false)
		}
	}
	if w.System.IndepPlayer != id.Zero {
		initSavageAttacks(e)
	}
}

// doNPCOrders queues who's next orders from its NPC program, then a THINK
// order that picks more once those are done (olympia/npc.c:do_npc_orders).
// With flush, who's leftover orders are dropped first. Unless queueOrders is
// set, a unit still running an order is left alone.
func doNPCOrders(e *sim.Engine, who id.EntityID, flush, queueOrders bool) {
	w := e.World
	ent, ok := w.Get(who)
	if !ok || ent.Kind != model.KindChar || ent.Char == nil {
		return
	}
	if ent.Char.LoyaltyKind == model.LoySummon || w.IsPrisoner(who) {
		return
	}
	if !queueOrders && ent.Command != nil && ent.Command.State != "" && ent.Command.State != sim.StateDone {
		return
	}
	program, ok := programs[ent.Char.NPCProg]
	if ent.Char.NPCProg == 0 {
		program, ok = programZero(ent)
	}
	if !ok {
		return
	}
	pl := w.Player(who)
	if _, ok := orders.TopOrder(w, pl, who); ok && flush {
		orders.FlushUnitOrders(w, pl, who)
	}
	program(e, who)
	if _, ok := w.Get(who); ok {
		queue(e, who, "think")
	}
}

// cmdThink implements THINK, the order an NPC queues after its others so it
// picks new ones when they are done. A stack grown past twice its split size
// first loses the excess (olympia/npc.c:v_think).
func cmdThink(ctx *sim.Context) (int, bool) {
	w, who := ctx.World, ctx.Who
	if !w.IsRealNPC(who) {
		return 0, false
	}
	if item := unitItem(w, who); item != id.Zero {
		split := itemSplit(w, item)
		if have := w.HasItem(who, item); have > split*2 {
			ctx.Engine.Emit(id.Zero, model.EventSystem, "npc_overstuffed",
				fmt.Sprintf("Overstuffed stack %s dropping %d.", who, have-split),
				map[string]any{"unit": who.Code(), "qty": have - split})
			w.SubItem(who, item, have-split)
		}
	}
	doNPCOrders(ctx.Engine, who, false, true)
	return 1, true
}

// queue appends an order line to who's order queue.
func queue(e *sim.Engine, who id.EntityID, format string, args ...any) {
	w := e.World
	_ = orders.QueueOrder(w, w.Player(who), who, fmt.Sprintf(format, args...))
}

// say reports what an NPC is doing to its own player (wout(who, ...)).
func say(e *sim.Engine, who id.EntityID, code, msg string) {
	e.Emit(who, model.EventGeneral, code, msg, nil)
}

// rnd returns a random number in [lo, hi] from the world's generator.
func rnd(w *world.World, lo, hi int) int {
	n, err := w.System.RNG.Range(lo, hi)
	if err != nil {
		return lo
	}
	return n
}

// unitItem returns the beast a monster stack is made of (noble_item).
func unitItem(w *world.World, who id.EntityID) id.EntityID {
	if e, ok := w.Get(who); ok && e.Char != nil {
		return e.Char.UnitItem
	}
	return id.Zero
}

// itemSplit returns the stack size at which NPC beasts of kind item split
// (olympia/oly.h:item_split).
func itemSplit(w *world.World, item id.EntityID) int {
	if def := w.ItemDef(item); def != nil && def.NPCSplit > 0 {
		return def.NPCSplit
	}
	return defaultSplit
}

// name returns an entity's display name.
func name(w *world.World, eid id.EntityID) string {
	if e, ok := w.Get(eid); ok && e.Name != "" {
		return fmt.Sprintf("%s [%s]", e.Name, eid.Code())
	}
	return "[" + eid.Code() + "]"
}
