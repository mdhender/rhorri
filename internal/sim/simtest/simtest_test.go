// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package simtest_test

import (
	"fmt"
	"testing"

	"rhorri/internal/game"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
)

func TestExternalSubsystemRegistrationAndEmit(t *testing.T) {
	hookFired := false
	registerExt := func(e *sim.Engine) {
		e.OnAutoAttack(func(eng *sim.Engine) {
			if eng.World.System.Clock.Day == 1 {
				hookFired = true
			}
		})
		e.Register(sim.CommandSpec{
			Name:     "ping",
			Priority: 1,
			Start: func(ctx *sim.Context) (int, bool) {
				if ctx.Engine.ItemDef(sim.ItemGold) == nil {
					t.Errorf("ItemDef(ItemGold) returned nil")
				}
				if ctx.Engine.ItemName(sim.ItemGold) == "" {
					t.Errorf("ItemName(ItemGold) returned empty string")
				}
				if ctx.Engine.SkillDef(id.EntityID(1000)) == nil {
					t.Errorf("SkillDef(1000) returned nil")
				}
				ctx.Engine.Emit(ctx.Who, model.EventCombat, "ext_ping", "External ping!", nil)
				return 0, true
			},
		})
	}

	sc := simtest.New(t, 12, 34, registerExt)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Tester", 10)
	noble := sc.AddNoble(5000, pl.ID, prov.ID, "Hero")

	if !sc.Engine.HasCommand("ping") {
		t.Fatalf("expected ping command to be registered")
	}

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nping\nend\n", pl.ID, noble.ID))
	sc.RunTurn()

	if !hookFired {
		t.Fatalf("expected external OnAutoAttack hook to run")
	}
	found := false
	for _, ev := range sc.World.Events {
		if ev.Code == "ext_ping" && ev.Actor == noble.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected ext_ping event in world.Events")
	}

	// Verify game.NewEngine wiring helper works cleanly too.
	eng2, err := game.NewEngine(sc.World, nil, registerExt)
	if err != nil {
		t.Fatalf("game.NewEngine: %v", err)
	}
	if !eng2.HasCommand("ping") {
		t.Fatalf("expected game.NewEngine to apply options")
	}
}
