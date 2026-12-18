// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
)

const (
	itemOrc    id.EntityID = 287
	itemNazgul id.EntityID = 55 // the strongest beast; its monster mark is MAX_MM (olympia/io.c)
	breedDays              = 7
)

// seasonRejects is the percent chance, by season, that an NPC stack does
// not try to breed at all: most beasts breed in the spring
// (olympia/npc.c:d_npc_breed).
var seasonRejects = [4]int{40, 80, 99, 99}

// registerBreed makes BREED work for NPC monster stacks, which breed more
// of their own beast without the Breed beasts skill
// (olympia/beast.c:v_breed, d_breed, olympia/npc.c:d_npc_breed). Everyone
// else keeps the BREED registered before it.
func registerBreed(e *sim.Engine) {
	spec, ok := e.Command("breed")
	if !ok {
		spec = sim.CommandSpec{Name: "breed", Priority: 3}
	}
	start, finish := spec.Start, spec.Finish
	spec.Start = func(ctx *sim.Context) (int, bool) {
		if ctx.World.IsRealNPC(ctx.Who) {
			return breedDays, true
		}
		if start == nil {
			return 0, false
		}
		return start(ctx)
	}
	spec.Finish = func(ctx *sim.Context) (bool, bool) {
		if ctx.World.IsRealNPC(ctx.Who) {
			return true, npcBreed(ctx.Engine, ctx.Who)
		}
		if finish == nil {
			return true, true
		}
		return finish(ctx)
	}
	e.Register(spec)
}

// npcBreed lets an NPC stack grow: weaker beasts breed more readily, mostly
// in the spring, and orcs breed faster in a stronghold. A stack grown past
// its split size may split in two, sharing its other goods
// (olympia/npc.c:d_npc_breed).
func npcBreed(e *sim.Engine, who id.EntityID) bool {
	w := e.World
	item := unitItem(w, who)
	if item == id.Zero {
		return false
	}
	season := w.System.Clock.Month() / 2
	if item%3 == 0 {
		season = (season + int(item)) % 4
	}
	if rnd(w, 1, 100) <= seasonRejects[season] {
		return true
	}

	maxMM := max(w.MonsterMark(itemNazgul), 1)
	chance := 25*(maxMM-w.MonsterMark(item))/maxMM + 1
	chance = min(max(chance, 1), 25)
	if item == itemOrc {
		if loc, ok := w.Get(w.Subloc(who)); ok && loc.Subkind == model.SubOrcStronghold {
			chance = chance * 3 / 2
		}
	}
	if rnd(w, 1, 100) <= chance {
		num := min(max(w.HasItem(who, item)/rnd(w, 10, 100), 1), 10)
		_ = w.AddItem(who, item, num)
		say(e, who, "npc_bred", fmt.Sprintf("Successfully bred %d.", num))
		if num >= rnd(w, 1, 50) {
			_ = skills.GenerateOneTreasure(e, who)
		}
	}

	if w.HasItem(who, item) > itemSplit(w, item) && rnd(w, 1, 3) == 1 {
		splitStack(e, who, item)
	}
	return true
}

// splitStack moves half of who's beasts, and half of each of its goods that
// do not fight, into a new stack of the same kind beside it.
//
// INTENT: olympia/npc.c:d_npc_breed gives the new stack to indep_player,
// since only independent stacks ran NPC programs in the C. A Faery Hunt
// keeps its half in the Faery player's service.
func splitStack(e *sim.Engine, who, item id.EntityID) {
	w := e.World
	ent, ok := w.Get(who)
	if !ok || ent.Char == nil {
		return
	}
	num := w.HasItem(who, item)
	child, err := w.NewChar(model.SubNI, item, ent.Where, -1, w.Player(who), model.LoyNPC, 0, ent.Name)
	if err != nil {
		return
	}
	child.Char.BreakPoint = ent.Char.BreakPoint
	child.Char.NPCProg = ent.Char.NPCProg
	_ = w.AddItem(child.ID, item, num/2)
	w.SubItem(who, item, num/2)
	for _, it := range slices.Clone(ent.Items) {
		if def := w.ItemDef(it.Item); (def == nil || def.Attack == 0) && it.Qty > 1 {
			w.SubItem(who, it.Item, it.Qty/2)
			_ = w.AddItem(child.ID, it.Item, it.Qty/2)
		}
	}
	e.Emit(id.Zero, model.EventSystem, "npc_split",
		fmt.Sprintf("Splitting into %s and %s.", name(w, who), name(w, child.ID)),
		map[string]any{"unit": who.Code(), "new": child.ID.Code()})
}
