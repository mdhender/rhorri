// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
)

// Lair monsters (olympia/quest.c). They live here rather than in mapgen
// because their treasure can include Speed Use artifacts, which need the
// USE table.

// seedLairs puts a monster in every wild sublocation the first time a
// seeded world runs a turn (olympia/io.c, which calls seed_monster_sublocs
// on load until its "ms" flag is set).
//
// Hand-built worlds that never ran the initial seeding (SeedHasRun is false)
// are left alone, so test scenarios and GM-built maps get no monsters they
// did not ask for.
func seedLairs(e *sim.Engine) {
	w := e.World
	if !w.System.SeedHasRun || w.System.MonsterSublocInit {
		return
	}
	made, err := w.SeedMonsterSublocs(usableSkill)
	w.System.MonsterSublocInit = true
	queueLairOrders(e, made)
	reportLairs(e, "lairs_seeded", made, err)
}

// reseedLairs keeps about a third of the wild sublocations guarded, at the
// end of each month (olympia/day.c:adjust_monsters, reseed_monster_sublocs).
func reseedLairs(e *sim.Engine) {
	w := e.World
	if !w.System.MonsterSublocInit {
		return
	}
	made, err := w.ReseedMonsterSublocs(usableSkill)
	queueLairOrders(e, made)
	reportLairs(e, "lairs_reseeded", made, err)
}

// queueLairOrders starts each new lair monster on its NPC program.
//
// INTENT: olympia/npc.c:create_monster_stack queues the stack's orders from
// its beast's own program before olympia/quest.c:new_monster switches it to
// PROG_subloc_monster, so a new lair monster's first orders could lead it
// out of its lair. The orders are queued once it guards the lair.
func queueLairOrders(e *sim.Engine, made []id.EntityID) {
	if e.QueueNPCOrders == nil {
		return
	}
	for _, m := range made {
		e.QueueNPCOrders(m)
	}
}

// reportLairs tells the GM how many lair monsters were made, as
// seed_monster_sublocs and add_lair_monster do.
func reportLairs(e *sim.Engine, code string, made []id.EntityID, err error) {
	if err != nil {
		e.Emit(id.Zero, model.EventSystem, "lairs_error", fmt.Sprintf("Lair seeding failed: %v.", err), nil)
	}
	if len(made) == 0 {
		return
	}
	codes := make([]string, len(made))
	for i, m := range made {
		codes[i] = m.Code()
	}
	e.Emit(id.Zero, model.EventSystem, code,
		fmt.Sprintf("Seeded %d sublocation(s) with a monster.", len(made)),
		map[string]any{"monsters": codes})
}
