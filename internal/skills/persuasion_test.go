// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/skills"
)

func TestBribeNobleOutcomesAndRegressions(t *testing.T) {
	sc := newCombatSkillScenario(t, 10, 20)
	prov := sc.AddProvince(10000, model.SubPlain, "Court")
	p1 := sc.AddPlayer(500, "Bribers", 10)
	p2 := sc.AddPlayer(501, "Rivals", 10)
	p3 := sc.AddPlayer(502, "Third", 10)

	briber := sc.AddNoble(5000, p1.ID, prov.ID, "SilverTongue")
	sc.Teach(briber.ID, skills.SkillPersuasion).Teach(briber.ID, skills.SkillBribeNoble)
	sc.Give(briber.ID, sim.ItemGold, 5000)

	briber2 := sc.AddNoble(5010, p3.ID, prov.ID, "SecondBriber")
	sc.Teach(briber2.ID, skills.SkillPersuasion).Teach(briber2.ID, skills.SkillBribeNoble)
	sc.Give(briber2.ID, sim.ItemGold, 5000)

	// 1. Contract noble (loyalty 500) bribed with 1100 gold -> switches with
	// loyalty (1100-500)/2 = 300, FreshHire skips turn-end decay, and stacks (flag=1).
	mark := sc.AddNoble(5001, p2.ID, prov.ID, "Mercenary")
	mark.Char.LoyaltyKind = model.LoyContract
	mark.Char.LoyaltyRate = 500

	// 2. Exact threshold bribe (250 on contract-250) -> deserts to DesertedPlayer.
	wavering := sc.AddNoble(5002, p2.ID, prov.ID, "Wavering")
	wavering.Char.LoyaltyKind = model.LoyContract
	wavering.Char.LoyaltyRate = 250

	// 3. Guarded noble always reports bribe and receives the gold
	// (INTENT: olympia/swear.c:575 refunded briber instead of giving to target).
	loyal := sc.AddNoble(5003, p2.ID, prov.ID, "Loyal")
	loyal.Char.LoyaltyKind = model.LoyContract
	loyal.Char.LoyaltyRate = 300
	_ = sc.World.AddEffect(loyal.ID, model.Effect{Type: model.EffectGuardLoyalty, Days: 30, Data: 1})

	// Rivals' orders for Mercenary go with him: the WAIT is interrupted and
	// the NAME after it never runs (swear.c:set_lord).
	submit(sc, p2.ID, mark.ID, "wait time 20", `name "Loyalist"`)
	submit(sc, p1.ID, briber.ID,
		fmt.Sprintf("bribe %s 1100 1", mark.ID),
		fmt.Sprintf("bribe %s 250", wavering.ID),
		fmt.Sprintf("bribe %s 400", loyal.ID),
	)
	// Second briber tries to bribe mark on day 8 (wait 7 + bribe) -> blocked by
	// mark.Char.NewLord (INTENT: olympia/swear.c:469 checked c->who instead of target).
	submit(sc, p3.ID, briber2.ID,
		"wait time 7",
		fmt.Sprintf("bribe %s 1500", mark.ID),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if sc.World.Player(mark.ID) != p1.ID {
		t.Fatalf("mark player = %s, want %s", sc.World.Player(mark.ID), p1.ID)
	}
	if mark.Char.LoyaltyKind != model.LoyContract || mark.Char.LoyaltyRate != 300 {
		t.Fatalf("mark loyalty = (%s, %d), want (contract, 300) without decay on FreshHire", mark.Char.LoyaltyKind, mark.Char.LoyaltyRate)
	}
	if sc.World.StackParent(mark.ID) != briber.ID {
		t.Fatalf("mark stack parent = %s, want %s", sc.World.StackParent(mark.ID), briber.ID)
	}
	if mark.Name != "Mercenary" || len(orders.UnitOrders(sc.World, p2.ID, mark.ID)) != 0 {
		t.Fatalf("mark named %q with Rivals' queue %q: the old faction's orders survived the bribe",
			mark.Name, orders.UnitOrders(sc.World, p2.ID, mark.ID))
	}
	if len(events(sc, briber2.ID, "bribe_new_lord")) != 1 {
		t.Fatal("expected second bribe on mark in same month to fail with bribe_new_lord")
	}

	if sc.World.Player(wavering.ID) == p2.ID || sc.World.Player(wavering.ID) == p1.ID {
		t.Fatalf("wavering player = %s, expected DesertedPlayer", sc.World.Player(wavering.ID))
	}
	if sc.World.HasItem(loyal.ID, sim.ItemGold) != 400 {
		t.Fatalf("reported bribe gold on target = %d, want 400", sc.World.HasItem(loyal.ID, sim.ItemGold))
	}
	if len(events(sc, loyal.ID, "bribe_reported")) != 1 {
		t.Fatal("expected bribe_reported event on loyal target")
	}
}

func TestPersuadeOath(t *testing.T) {
	// Verify refusal on non-oath and oath-2, and deterministic success on oath-1
	// (SIMPLIFIED #49: 2% per attempt matching olympia/swear.c:1173).
	var converted bool
	for seed := uint64(1); seed <= 200; seed++ {
		sc := newCombatSkillScenario(t, seed, seed*17+3)
		prov := sc.AddProvince(10000, model.SubPlain, "Hall")
		p1 := sc.AddPlayer(500, "Orators", 10)
		p2 := sc.AddPlayer(501, "Loyalists", 10)

		orator := sc.AddNoble(5000, p1.ID, prov.ID, "Orator")
		sc.Teach(orator.ID, skills.SkillPersuasion).Teach(orator.ID, skills.SkillPersuadeOath)
		sc.Give(orator.ID, sim.ItemGold, 200)

		oath1 := sc.AddNoble(5001, p2.ID, prov.ID, "Vassal")
		oath1.Char.LoyaltyKind = model.LoyOath
		oath1.Char.LoyaltyRate = 1

		submit(sc, p1.ID, orator.ID, fmt.Sprintf("use 1330 %s 1", oath1.ID))
		sc.RunTurn()
		assertWorldValid(t, sc.World)

		if sc.World.Player(oath1.ID) == p1.ID {
			if oath1.Char.LoyaltyKind != model.LoyContract || oath1.Char.LoyaltyRate != 250 {
				t.Fatalf("converted oath1 loyalty = (%s, %d), want (contract, 250)", oath1.Char.LoyaltyKind, oath1.Char.LoyaltyRate)
			}
			if sc.World.StackParent(oath1.ID) != orator.ID {
				t.Fatalf("converted oath1 should stack with orator when flag=1")
			}
			converted = true
			break
		}
	}
	if !converted {
		t.Fatal("expected at least one seed to convert oath-1 noble via USE 1330")
	}

	// Oath-2 never converts, and non-oath fails with persuade_not_oath.
	sc := newCombatSkillScenario(t, 1, 2)
	prov := sc.AddProvince(10000, model.SubPlain, "Hall")
	p1 := sc.AddPlayer(500, "Orators", 10)
	p2 := sc.AddPlayer(501, "Loyalists", 10)
	orator := sc.AddNoble(5000, p1.ID, prov.ID, "Orator")
	sc.Teach(orator.ID, skills.SkillPersuasion).Teach(orator.ID, skills.SkillPersuadeOath)
	sc.Give(orator.ID, sim.ItemGold, 200)

	oath2 := sc.AddNoble(5001, p2.ID, prov.ID, "Sworn")
	oath2.Char.LoyaltyKind = model.LoyOath
	oath2.Char.LoyaltyRate = 2

	contract := sc.AddNoble(5002, p2.ID, prov.ID, "Hireling")
	contract.Char.LoyaltyKind = model.LoyContract
	contract.Char.LoyaltyRate = 500

	submit(sc, p1.ID, orator.ID,
		fmt.Sprintf("use 1330 %s", oath2.ID),
		fmt.Sprintf("use 1330 %s", contract.ID),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if sc.World.Player(oath2.ID) != p2.ID {
		t.Fatal("oath-2 noble must never be persuaded")
	}
	if len(events(sc, orator.ID, "persuade_not_oath")) != 1 {
		t.Fatal("expected persuade_not_oath for contract target")
	}
}

func TestRaiseRallyInciteMobAndCookieReturn(t *testing.T) {
	sc := newCombatSkillScenario(t, 15, 29)
	prov := sc.AddProvince(10000, model.SubPlain, "Shire")
	sc.Give(prov.ID, sim.ItemPeasant, 200).Give(prov.ID, skills.ItemMobCookie, 1)
	_ = sc.AddSubloc(20000, model.SubInn, "Pub", prov.ID)

	p1 := sc.AddPlayer(500, "Agitators", 10)
	p2 := sc.AddPlayer(501, "Victims", 10)

	leader := sc.AddNoble(5000, p1.ID, prov.ID, "Demagogue")
	sc.Teach(leader.ID, skills.SkillPersuasion).
		Teach(leader.ID, skills.SkillRaiseMob).
		Teach(leader.ID, skills.SkillRallyMob).
		Teach(leader.ID, skills.SkillInciteMob)

	victim := sc.AddNoble(5001, p2.ID, prov.ID, "Taxman")

	// Raise a mob, then try raising a second (blocked by depleted cookie).
	submit(sc, p1.ID, leader.ID, "raise", "raise")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	evs := events(sc, leader.ID, "raise_mob")
	if len(evs) != 1 {
		t.Fatalf("raise_mob events = %d, want 1", len(evs))
	}
	if len(events(sc, leader.ID, "cookie_depleted")) != 1 {
		t.Fatal("expected cookie_depleted on second RAISE")
	}
	mobID, err := id.Parse(evs[0].Data["mob"].(string))
	if err != nil {
		t.Fatalf("parse mob ID: %v", err)
	}
	mob, ok := sc.World.Get(mobID)
	if !ok || mob.Kind != model.KindChar || !mob.Char.Guard {
		t.Fatalf("raised mob invalid or not guarding: %+v", mob)
	}
	angry := sc.World.HasItem(mobID, skills.ItemAngryPeasant)
	if angry < 12 || angry > 36 {
		t.Fatalf("mob angry peasants = %d, want 12..36", angry)
	}
	// INTENT regression: province grew +1% (200 -> 202) during preMonth, then
	// lost angry+1 peasants when raising the mob (not just 1 as in C).
	if rem := sc.World.HasItem(prov.ID, sim.ItemPeasant); rem != 202-(angry+1) {
		t.Fatalf("remaining province peasants = %d, want %d", rem, 202-(angry+1))
	}

	// Rally the mob and renew it; renewing caps loyalty at 5 months.
	submit(sc, p1.ID, leader.ID,
		fmt.Sprintf("rally %s", mobID),
		fmt.Sprintf("rally %s", mobID),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if sc.World.StackParent(mobID) != leader.ID {
		t.Fatalf("mob stack parent = %s, want %s", sc.World.StackParent(mobID), leader.ID)
	}
	// Renewed to the 5-month cap, then a month passes at the end of the
	// turn (olympia/day.c:loyalty_decay, LOY_summon).
	if mob.Char.LoyaltyKind != model.LoySummon || mob.Char.LoyaltyRate != 4 {
		t.Fatalf("mob loyalty = (%s, %d), want (summon, 4)", mob.Char.LoyaltyKind, mob.Char.LoyaltyRate)
	}

	// Inciting a stacked mob is refused; unstacking lets INCITE succeed.
	submit(sc, p1.ID, leader.ID, fmt.Sprintf("incite %s %s", mobID, victim.ID))
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	if len(events(sc, leader.ID, "incite_stacked")) != 1 {
		t.Fatal("expected incite_stacked for rallied mob")
	}

	// Unstack mob and test INCITE (run multiple attempts to guarantee a 50% roll succeeds).
	_ = sc.World.Unstack(mobID)
	submit(sc, p1.ID, leader.ID,
		fmt.Sprintf("incite %s %s", mobID, victim.ID),
		fmt.Sprintf("incite %s %s", mobID, victim.ID),
		fmt.Sprintf("incite %s %s", mobID, victim.ID),
	)
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	if len(events(sc, leader.ID, "incite_success")) == 0 {
		t.Fatal("expected incite_success on unstacked mob")
	}

	// Killing the mob returns ItemMobCookie to the province.
	if sc.World.HasItem(prov.ID, skills.ItemMobCookie) != 0 {
		t.Fatal("cookie should still be absent while mob lives")
	}
	if _, ok := sc.World.Get(mobID); ok {
		sc.Engine.KillChar(mobID, id.Zero)
	}
	assertWorldValid(t, sc.World)
	if sc.World.HasItem(prov.ID, skills.ItemMobCookie) != 1 {
		t.Fatalf("province mob cookie after mob death = %d, want 1", sc.World.HasItem(prov.ID, skills.ItemMobCookie))
	}
}

func TestImproveOpium(t *testing.T) {
	sc := newCombatSkillScenario(t, 31, 41)
	prov := sc.AddProvince(10000, model.SubPlain, "Fields")
	poppy := sc.AddSubloc(20000, model.SubPoppyField, "PoppyField", prov.ID)
	p1 := sc.AddPlayer(500, "Planters", 10)

	farmer := sc.AddNoble(5000, p1.ID, prov.ID, "Planter")
	sc.Teach(farmer.ID, skills.SkillForestry).
		Teach(farmer.ID, sim.SkillHarvestOpium).
		Teach(farmer.ID, skills.SkillImproveOpium)

	// Refused outside poppy field, succeeds inside.
	submit(sc, p1.ID, farmer.ID, "use 1631", fmt.Sprintf("move %s", poppy.ID), "use 1631")
	sc.RunTurn()
	assertWorldValid(t, sc.World)

	if len(events(sc, farmer.ID, "opium_wrong_loc")) != 1 {
		t.Fatal("expected opium_wrong_loc outside poppy field")
	}
	if poppy.Misc == nil || !poppy.Misc.OpiumDouble {
		t.Fatal("expected OpiumDouble flag set on poppy field")
	}

	// Next turn preMonth production doubles poppy field opium from 25 to 50.
	sc.RunTurn()
	assertWorldValid(t, sc.World)
	if got := sc.World.HasItem(poppy.ID, sim.ItemOpium); got != 50 {
		t.Fatalf("poppy field opium after improved turn = %d, want 50", got)
	}
	if poppy.Misc.OpiumDouble {
		t.Fatal("OpiumDouble should reset after production")
	}
}
