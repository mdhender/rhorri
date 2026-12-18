// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc

import (
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

// autoUnsworn has an unsworn noble wander half the time, sometimes into a
// city it passes (olympia/npc.c:auto_unsworn).
func autoUnsworn(e *sim.Engine, who id.EntityID) {
	w := e.World
	where := w.Subloc(who)
	if w.LocDepth(where) == model.DepthBuild || rnd(w, 1, 2) != 1 {
		return
	}
	if city := w.CityHere(where); city != id.Zero && rnd(w, 1, 2) == 1 {
		queue(e, who, "move %s", city.Code())
		return
	}
	npcMove(e, who)
}

// autoMob has a peasant mob disperse once it leaves home, or, after five
// turns guarding, with even odds each turn. It waits first so that someone
// may rally it (olympia/npc.c:auto_mob).
//
// SIMPLIFIED: auto_mob disperses with RECLAIM, which olympia/u.c:v_reclaim
// makes a unit vanish; RECLAIM here restores dead bodies, so the mob uses
// DIE, which also returns its cookie to its home.
func autoMob(e *sim.Engine, who id.EntityID) {
	w := e.World
	ent, _ := w.Get(who)
	if ent.Misc == nil {
		return
	}
	if w.Subloc(who) != ent.Misc.NPCHome ||
		(w.System.Clock.Turn-ent.Misc.NPCCreated >= 5 && rnd(w, 1, 2) == 1) {
		queue(e, who, "wait time %d", rnd(w, 10, 20))
		queue(e, who, "die")
	}
}

// autoUndead has a demon lord whose bond ran out turn on its summoner, and
// otherwise wander and pillage (olympia/necro.c:auto_undead).
func autoUndead(e *sim.Engine, who id.EntityID) {
	w := e.World
	ent, _ := w.Get(who)
	where := w.Subloc(who)
	if ent.Misc != nil && ent.Misc.SummonedBy != id.Zero && w.Subloc(ent.Misc.SummonedBy) == where {
		queue(e, who, "attack %s", ent.Misc.SummonedBy.Code())
		ent.Misc.SummonedBy = id.Zero
		return
	}
	if w.LocDepth(where) != model.DepthProvince || rnd(w, 1, 2) == 1 {
		npcMove(e, who)
		return
	}
	queue(e, who, "pillage 1")
}

// autoBandit spends its loot, robs lone travellers it outnumbers, and
// otherwise breeds or moves on (olympia/npc.c:auto_bandit).
func autoBandit(e *sim.Engine, who id.EntityID) {
	w := e.World
	releasePrisoners(e, who, "%s releases %s.")
	if autoDrop(e, who) {
		return
	}
	men := w.HasItem(who, unitItem(w, who))
	if gold := w.HasItem(who, sim.ItemGold); gold > 0 {
		w.SubItem(who, sim.ItemGold, min(rnd(w, men+1, 3*men+3), gold))
		queue(e, who, "wait time 7")
		return
	}
	victim := id.Zero
	loc, _ := w.Get(w.Subloc(who))
	for _, i := range loc.Here {
		ie, ok := w.Get(i)
		if !ok || ie.Kind != model.KindChar || ie.Char == nil || w.IsRealNPC(i) ||
			len(w.StackMembers(i)) != 1 || stackFigures(w, i) > men ||
			ie.Char.Moving > 0 || w.CharReallyHidden(i) {
			continue
		}
		if beastCapturable(w, who) && priestInStack(w, i, skills.SkillDol) {
			continue
		}
		victim = i
		break
	}
	switch {
	case victim != id.Zero && w.HasArtifact(victim, model.ArtSafety, int(unitItem(w, who)), 0, false) == id.Zero:
		queue(e, who, "attack %s", victim.Code())
	case rnd(w, 1, 2) == 1 && breedOkay(w, who):
		queue(e, who, "breed")
	default:
		npcMove(e, who)
	}
}

// stackFigures counts the men in who's stack (olympia/u.c:count_stack_figures).
func stackFigures(w *world.World, who id.EntityID) int {
	n := 0
	for _, m := range w.StackMembers(who) {
		n += w.CountManItems(m)
	}
	return n
}

// dumbEstimate grades a stack by its head count (olympia/npc.c:dumb_estimate).
func dumbEstimate(w *world.World, who id.EntityID) int {
	return w.CountStackAny(who)
}

// autoDumb is a dumb beast: it attacks the weak, breaks weak garrisons,
// pillages, takes lairs and merges, and wanders until it rules a place,
// where it breeds or sits (olympia/npc.c:auto_dumb).
func autoDumb(e *sim.Engine, who id.EntityID) {
	w := e.World
	where := w.Subloc(who)
	if victim := findWeakest(w, who, where, dumbEstimate); victim != id.Zero {
		queue(e, who, "attack %s", victim.Code())
		return
	}
	if findWeakGarrison(e, who, dumbEstimate) {
		return
	}
	if countFighters(w, who, 1) >= 10 && w.HasItem(where, sim.ItemPeasant) > 100 && rnd(w, 1, 100) < 50 {
		queue(e, who, "pillage 1")
		return
	}
	if grabSubloc(e, who) || mergeStacks(e, who) {
		return
	}
	first, leader := w.FirstCharacter(where), w.StackLeader(who)
	if first == leader {
		if breedOkay(w, who) && rnd(w, 1, 100) < 75 {
			queue(e, who, "breed")
		} else {
			queue(e, who, "wait time 7")
		}
		return
	}
	if rnd(w, 1, 10) == 1 && w.IsRealNPC(first) && unitItem(w, first) != unitItem(w, who) &&
		dumbEstimate(w, who) > 2*dumbEstimate(w, first) {
		queue(e, who, "attack %s", first.Code())
		return
	}
	if rnd(w, 1, 10) == 1 {
		executePrisoners(e, who, "%s feasts on the body of %s.")
	} else {
		releasePrisoners(e, who, "%s releases %s.")
	}
	if autoDrop(e, who) {
		return
	}
	npcMove(e, who)
}

// autoBalrog kills its prisoners and attacks any player's unit it finds,
// sparing lone wizards who transcend death in Hades, and otherwise roams
// (olympia/npc.c:auto_balrog).
func autoBalrog(e *sim.Engine, who id.EntityID) {
	attackEveryone(e, who, "%s burns %s and consumes the body.", func(w *world.World, i id.EntityID) bool {
		return inHades(w, who) && w.HasSkill(i, skills.SkillTranscendDeath) == model.SkillKnown && w.CharAlone(i)
	})
}

// autoDaemon is autoBalrog for daemons, which spare lone wizards who
// transcend death anywhere, and in Hades anyone protected from it
// (olympia/npc.c:auto_daemon).
func autoDaemon(e *sim.Engine, who id.EntityID) {
	attackEveryone(e, who, "%s defiles %s and consumes the body.", func(w *world.World, i id.EntityID) bool {
		return (w.HasSkill(i, skills.SkillTranscendDeath) == model.SkillKnown && w.CharAlone(i)) ||
			(inHades(w, who) && w.HasArtifact(i, model.ArtProtHades, 0, 0, false) != id.Zero)
	})
}

// attackEveryone executes who's prisoners, drops its useless items, and
// attacks the first visible player's unit here that spare does not exempt,
// otherwise moving on.
func attackEveryone(e *sim.Engine, who id.EntityID, execution string, spare func(*world.World, id.EntityID) bool) {
	w := e.World
	executePrisoners(e, who, execution)
	if autoDrop(e, who) {
		return
	}
	loc, _ := w.Get(w.Subloc(who))
	for _, i := range loc.Here {
		ie, ok := w.Get(i)
		if !ok || ie.Kind != model.KindChar || ie.Char == nil || w.IsNPC(i) || spare(w, i) ||
			ie.Char.Moving > 0 || w.CharReallyHidden(i) ||
			w.HasArtifact(i, model.ArtSafety, int(unitItem(w, who)), 0, false) != id.Zero {
			continue
		}
		queue(e, who, "attack %s", i.Code())
		return
	}
	npcMove(e, who)
}

// inHades reports whether who is in Hades (olympia/oly.h:in_hades).
func inHades(w *world.World, who id.EntityID) bool {
	return w.System.HadesRegion != id.Zero && w.Region(who) == w.System.HadesRegion
}
