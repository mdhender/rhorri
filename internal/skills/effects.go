// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// registerEffectTickers attaches the type-specific daily behavior of
// olympia/effect.c:update_effects.
func registerEffectTickers(e *sim.Engine) {
	e.OnEffectTick(model.EffectHideItem, tickHidden)
	e.OnEffectTick(model.EffectHideMoney, tickHidden)
	e.OnEffectTick(model.EffectKillDirtGolem, tickGolem(ItemDirtGolem, "dirt golem"))
	e.OnEffectTick(model.EffectKillFleshGolem, tickGolem(ItemFleshGolem, "flesh golem"))
	e.OnEffectTick(model.EffectTapWound, tickTapWound)
	e.OnEffectTick(model.EffectMagicBarrier, tickMagicBarrier)
}

// tickMagicBarrier emits dissipation when a magical barrier expires and adds
// the four-month barrier inhibition effect (120 days).
//
// INTENT: olympia/effect.c:update_effects silently expires ef_magic_barrier
// without adding ef_inhibit_barrier; doc/r.texi "Create magical barrier [2933]"
// states that when a magical barrier dissipates, lingering effects prevent
// another barrier on the same location for four months.
func tickMagicBarrier(e *sim.Engine, owner id.EntityID, ef *model.Effect) world.EffectTick {
	if ef.Days <= 1 {
		w := e.World
		for _, cid := range w.AllCharsIn(owner) {
			e.Emit(cid, model.EventSkill, "barrier_dissipated",
				"The barrier over "+entityName(w, owner)+" has dissipated.",
				map[string]any{"where": owner.Code()})
		}
		_ = w.AddEffect(owner, model.Effect{Type: model.EffectInhibitBarrier, Days: inhibitBarrierDays, Data: 1})
	}
	return world.EffectCountdown
}

// tickTapWound inflicts the delayed wound from Tap health for aura [2832] on
// the effect's last day (olympia/effect.c:232).
func tickTapWound(e *sim.Engine, owner id.EntityID, ef *model.Effect) world.EffectTick {
	if ef.Days <= 1 {
		e.Emit(owner, model.EventSkill, "tap_wound",
			"You feel an aura-rending blast hit your body!",
			map[string]any{"damage": ef.Data})
		e.AddCharDamage(owner, ef.Data, id.Zero)
	}
	return world.EffectCountdown
}

// tickHidden ages a hidden cache: its Days count up, and on every 30th day
// there is a (Days/30)% chance its owner forgets where it is.
//
// INTENT: olympia/effect.c:update_effects deletes the forgotten effect and then
// increments e[i]->days, which by then is the next effect in the list; the
// forgotten cache is simply removed here.
func tickHidden(e *sim.Engine, owner id.EntityID, ef *model.Effect) world.EffectTick {
	if ef.Days%30 == 0 {
		if roll, err := e.World.System.RNG.Range(1, 100); err == nil && roll < ef.Days/30 {
			e.Emit(owner, model.EventSkill, "hidden_forgotten",
				"You have a nagging feeling you've forgotten something.", nil)
			return world.EffectExpire
		}
	}
	ef.Days++
	return world.EffectKeep
}

// tickGolem makes a summoned golem crumble on the effect's last day.
func tickGolem(item id.EntityID, name string) sim.EffectTickFunc {
	return func(e *sim.Engine, owner id.EntityID, ef *model.Effect) world.EffectTick {
		if ef.Days < 2 && e.World.SubItem(owner, item, 1) == 1 {
			e.Emit(owner, model.EventSkill, "golem_crumbles",
				"A "+name+" suddenly crumbles to dust!", map[string]any{"item": item.Code()})
		}
		return world.EffectCountdown
	}
}
