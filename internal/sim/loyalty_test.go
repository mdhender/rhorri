// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

type loyaltyWorld struct {
	sc                                 *Scenario
	alpha, beta                        *model.Entity
	lord, vassal, oathy, rich, fearful *model.Entity
	turncoat, broke, stalwart          *model.Entity
	captor, spy                        *model.Entity
}

// buildLoyaltyScenario puts Alpha (3 NP) and Beta (1 NP), both of one
// nation, in a city. Beta's captor holds three Alpha nobles prisoner.
func buildLoyaltyScenario(t *testing.T) *loyaltyWorld {
	t.Helper()
	// Seed 66 lets no prisoner escape in the weekly 2% check (sim.go
	// weeklyPrisonerEscapeCheck) and draws Turncoat's 99% roll.
	sc := NewScenario(t, 66, 1)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Drassa", prov.ID)
	nat := &model.Entity{ID: 600, Kind: model.KindNation, Name: "Mandor", Nation: &model.Nation{Name: "Mandor"}}
	if err := sc.World.Add(nat); err != nil {
		t.Fatal(err)
	}
	lw := &loyaltyWorld{sc: sc}
	lw.alpha = sc.AddPlayer(500, "Alpha", 3)
	lw.beta = sc.AddPlayer(501, "Beta", 1)
	lw.alpha.Player.Nation, lw.beta.Player.Nation = nat.ID, nat.ID

	noble := func(eid id.EntityID, pl *model.Entity, name string, k model.LoyaltyKind, rate int) *model.Entity {
		n := sc.AddNoble(eid, pl.ID, city.ID, name)
		n.Char.LoyaltyKind, n.Char.LoyaltyRate = k, rate
		return n
	}
	lw.lord = noble(5000, lw.alpha, "Lord", model.LoyOath, 2)
	lw.vassal = noble(5001, lw.alpha, "Vassal", model.LoyContract, 200)
	lw.oathy = noble(5002, lw.alpha, "Oathy", model.LoyOath, 1)
	lw.rich = noble(5003, lw.alpha, "Rich", model.LoyContract, 400)
	lw.fearful = noble(5004, lw.alpha, "Fearful", model.LoyFear, 5)
	lw.turncoat = noble(5005, lw.alpha, "Turncoat", model.LoyContract, 300)
	lw.broke = noble(5006, lw.alpha, "Broke", model.LoyContract, 300)
	lw.stalwart = noble(5007, lw.alpha, "Stalwart", model.LoyOath, 1)
	lw.captor = noble(5100, lw.beta, "Captor", model.LoyOath, 2)
	lw.spy = noble(5101, lw.beta, "Spy", model.LoyOath, 2)
	w := sc.World
	for _, n := range []*model.Entity{lw.vassal, lw.oathy} {
		if err := w.JoinStack(n.ID, lw.lord.ID); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []*model.Entity{lw.turncoat, lw.broke, lw.stalwart} {
		if err := w.TakePrisoner(lw.captor.ID, n.ID); err != nil {
			t.Fatal(err)
		}
	}
	sc.Give(lw.vassal.ID, sim.ItemGold, 100)
	sc.Give(lw.oathy.ID, sim.ItemGold, 100)
	sc.Give(lw.fearful.ID, sim.ItemGold, 130)
	return lw
}

func loyaltyEvent(t *testing.T, w *world.World, who id.EntityID, code string) model.Event {
	t.Helper()
	var found []model.Event
	for _, ev := range w.Events {
		if ev.Actor == who && ev.Code == code {
			found = append(found, ev)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s: %d %q events, want 1", who, len(found), code)
	}
	return found[0]
}

// TestLoyaltyOrders exercises HONOR, HONOUR, OATH, SWEAR and TERRORIZE through
// submitted orders for two factions (olympia/swear.c:v_honor, v_oath,
// v_swear, v_terrorize, d_terrorize, unit_deserts; doc/r.texi "Loyalty
// bonds", "honor", "oath", "terrorize", "Converting Nobles to a New
// Faction"), and a reload after the first turn (Refs #65).
func TestLoyaltyOrders(t *testing.T) {
	run := func(t *testing.T, reload bool) (*loyaltyWorld, *Scenario) {
		lw := buildLoyaltyScenario(t)
		sc := lw.sc
		sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
terrorize %s 3
terrorize %s 2
terrorize %s 1
unit %s
honour 100
unit %s
honor 50
oath 2
unit %s
oath 2
unit %s
terrorize %s 1
honor 130
unit %s
wait time 20
name "Loyalist"
end
`, lw.alpha.ID, lw.lord.ID, lw.vassal.ID, lw.oathy.ID, lw.rich.ID, lw.vassal.ID, lw.oathy.ID, lw.rich.ID,
			lw.fearful.ID, lw.lord.ID, lw.turncoat.ID))
		sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
terrorize %s 99
terrorize %s 99
terrorize %s 50
unit %s
terrorize %s 5
swear %s
end
`, lw.beta.ID, lw.captor.ID, lw.turncoat.ID, lw.broke.ID, lw.stalwart.ID, lw.spy.ID, lw.vassal.ID, lw.captor.ID))
		sc.RunTurn()
		// Alpha's WAIT for Turncoat was loaded but could not start while he
		// was a prisoner. The conversion on day 7 drops it with the rest of
		// Alpha's orders (swear.c:set_lord, order.c:flush_unit_orders), so
		// it never runs under Beta.
		for _, ev := range sc.World.Events {
			if ev.Actor == lw.turncoat.ID && ev.Code == "wait_done" {
				t.Fatalf("Alpha's loaded order ran after the conversion: %+v", ev)
			}
		}
		// Both factions hear of the transfer and its NP cost
		// (swear.c:unit_deserts).
		for _, c := range []struct {
			pl  id.EntityID
			msg string
		}{
			{lw.alpha.ID, "Turncoat [5005] renounces loyalty to us."},
			{lw.alpha.ID, "Receiving 1 noble point for the loss of Turncoat [5005]."},
			{lw.beta.ID, "Paying 1 noble point for Turncoat [5005]."},
		} {
			found := false
			for _, ev := range sc.World.Events {
				if ev.Message == c.msg && slices.Equal(ev.Audience, []id.EntityID{c.pl}) && ev.Day == 7 {
					found = true
				}
			}
			if !found {
				t.Fatalf("no day-7 event %q for %s", c.msg, c.pl)
			}
		}

		if reload {
			dir := filepath.Join(t.TempDir(), "mid")
			if err := store.Save(dir, sc.World); err != nil {
				t.Fatal(err)
			}
			w, err := store.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if diags := world.Check(w); len(diags) > 0 {
				t.Fatalf("world.Check after reload: %v", diags)
			}
			sc = simtest.FromWorld(t, w)
		}

		// Turn 2: Fearful's oath gets Alpha's last NP; Beta has none left.
		// Alpha can no longer order Turncoat; Beta can.
		res, err := orders.EatOrders(sc.World, strings.NewReader(fmt.Sprintf(
			"begin %s\nunit %s\noath 2\nunit %s\nname \"Loyalist\"\nend\n", lw.alpha.ID, lw.fearful.ID, lw.turncoat.ID)))
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Warnings) != 2 || !strings.Contains(res.Warnings[0], "does not belong to player") ||
			!strings.Contains(res.Warnings[1], "no active unit") {
			t.Fatalf("Alpha orders for Turncoat: warnings %v, want the unit and its order refused", res.Warnings)
		}
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\noath 1\nunit %s\nname \"Renegade\"\noath 1\nend\n",
			lw.beta.ID, lw.spy.ID, lw.turncoat.ID))
		sc.RunTurn()
		return lw, sc
	}

	lw, sc := run(t, false)
	w := sc.World
	loy := func(ev model.Event) any { return ev.Data["loyalty"] }

	// HONOUR is HONOR: Vassal pays itself 100 on day 1 (contract-300), then
	// Lord's terror on day 7 converts it to fear-3 and wounds it.
	if ev := loyaltyEvent(t, w, lw.vassal.ID, "honor"); loy(ev) != "contract-300" || ev.Day != 1 {
		t.Fatalf("Vassal honor: %+v", ev)
	}
	if ev := loyaltyEvent(t, w, lw.lord.ID, "terrorize"); loy(ev) != "fear-3" || ev.Target != lw.vassal.ID || ev.Day != 7 {
		t.Fatalf("Lord terrorize: %+v", ev)
	}
	if ev := loyaltyEvent(t, w, lw.vassal.ID, "char_wounded"); ev.Data["health"] != 97 || ev.Day != 7 {
		t.Fatalf("Vassal wound: %+v, want health 97 on day 7", ev)
	}
	if lw.vassal.Char.LoyaltyKind != model.LoyFear || w.HasItem(lw.vassal.ID, sim.ItemGold) != 0 {
		t.Fatalf("Vassal: %s gold %d, want fear, 0", lw.vassal.Char.LoyaltyKind, w.HasItem(lw.vassal.ID, sim.ItemGold))
	}
	// Refusals: an oathbound vassal, a noble not beneath the terrorizer, a
	// fear-bound terrorizer, another faction's noble, and SWEAR itself.
	loyaltyEvent(t, w, lw.lord.ID, "terrorize_oath")
	loyaltyEvent(t, w, lw.lord.ID, "terrorize_not_beneath")
	loyaltyEvent(t, w, lw.fearful.ID, "terrorize_fear")
	loyaltyEvent(t, w, lw.spy.ID, "terrorize_foreign")
	loyaltyEvent(t, w, lw.spy.ID, "swear_removed")
	if lw.oathy.Char.Health != 100 || lw.rich.Char.Health != 100 {
		t.Fatal("refused terror wounded its target")
	}

	// Oathbound nobles decline gold and keep it; fear turns to contract.
	loyaltyEvent(t, w, lw.oathy.ID, "honor_declined")
	if w.HasItem(lw.oathy.ID, sim.ItemGold) != 100 {
		t.Fatal("Oathy spent gold on a declined honor")
	}
	if ev := loyaltyEvent(t, w, lw.fearful.ID, "honor"); loy(ev) != "contract-130" || w.HasItem(lw.fearful.ID, sim.ItemGold) != 0 {
		t.Fatalf("Fearful honor: %+v", ev)
	}

	// OATH: oath-1 rises to oath-2 for one NP; contract to oath-2 costs two;
	// with one NP left, OATH 2 yields oath-1; with none it is refused.
	for _, c := range []struct {
		n    *model.Entity
		np   any
		want string
	}{{lw.oathy, 1, "oath-2"}, {lw.rich, 2, "oath-2"}, {lw.fearful, 1, "oath-1"}} {
		ev := loyaltyEvent(t, w, c.n.ID, "oath")
		if ev.Data["np"] != c.np || loy(ev) != c.want || loyalString(c.n) != c.want {
			t.Fatalf("%s oath: %+v, now %s; want %v NP, %s", c.n.Name, ev, loyalString(c.n), c.np, c.want)
		}
	}
	loyaltyEvent(t, w, lw.fearful.ID, "oath_short_np")
	loyaltyEvent(t, w, lw.spy.ID, "oath_max")
	loyaltyEvent(t, w, lw.turncoat.ID, "oath_no_np")

	// TERRORIZE on prisoners: Turncoat joins Beta at fear-99 and Beta pays
	// its one NP, refunded to Alpha (same nation); Broke stays Alpha's
	// prisoner because Beta then has no NP; oathbound Stalwart never turns.
	if ev := loyaltyEvent(t, w, lw.captor.ID, "terrorize_converted"); ev.Target != lw.turncoat.ID || ev.Day != 7 || loy(ev) != "fear-99" {
		t.Fatalf("Turncoat conversion: %+v", ev)
	}
	if w.Player(lw.turncoat.ID) != lw.beta.ID || w.IsPrisoner(lw.turncoat.ID) || w.StackParent(lw.turncoat.ID) != lw.captor.ID {
		t.Fatalf("Turncoat: player %s prisoner %v parent %s", w.Player(lw.turncoat.ID), w.IsPrisoner(lw.turncoat.ID), w.StackParent(lw.turncoat.ID))
	}
	if lw.turncoat.Name != "Renegade" {
		t.Fatalf("Turncoat name %q: Alpha's queued orders ran or Beta's did not", lw.turncoat.Name)
	}
	if w.Player(lw.broke.ID) != lw.alpha.ID || !w.IsPrisoner(lw.broke.ID) {
		t.Fatalf("Broke: player %s prisoner %v", w.Player(lw.broke.ID), w.IsPrisoner(lw.broke.ID))
	}
	if ev := loyaltyEvent(t, w, lw.broke.ID, "char_wounded"); ev.Data["health"] != 1 || ev.Day != 14 {
		t.Fatalf("Broke wound: %+v, want health 1 on day 14", ev)
	}
	if w.Player(lw.stalwart.ID) != lw.alpha.ID || !w.IsPrisoner(lw.stalwart.ID) {
		t.Fatalf("Stalwart: player %s prisoner %v", w.Player(lw.stalwart.ID), w.IsPrisoner(lw.stalwart.ID))
	}
	if ev := loyaltyEvent(t, w, lw.stalwart.ID, "char_wounded"); ev.Data["health"] != 50 || ev.Day != 21 {
		t.Fatalf("Stalwart wound: %+v, want health 50 on day 21", ev)
	}
	refusals := 0
	for _, ev := range w.Events {
		if ev.Actor == lw.captor.ID && ev.Code == "terrorize_refused" {
			refusals++
		}
	}
	if refusals != 2 {
		t.Fatalf("captor refusals = %d, want 2 (Broke, Stalwart)", refusals)
	}
	// Alpha: 3 - 1 (Oathy) - 2 (Rich) + 1 (Turncoat refund) - 1 (Fearful).
	if lw.alpha.Player.NoblePoints != 0 || lw.beta.Player.NoblePoints != 0 {
		t.Fatalf("NP = %d, %d; want 0, 0", lw.alpha.Player.NoblePoints, lw.beta.Player.NoblePoints)
	}

	_, reloaded := run(t, true)
	dirA, dirB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	if err := store.Save(dirA, w); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(dirB, reloaded.World); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dirA)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		a, _ := os.ReadFile(filepath.Join(dirA, e.Name()))
		b, err := os.ReadFile(filepath.Join(dirB, e.Name()))
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s differs after reload", e.Name())
		}
	}
}

func loyalString(n *model.Entity) string {
	return fmt.Sprintf("%s-%d", n.Char.LoyaltyKind, n.Char.LoyaltyRate)
}

// TestHonorRefusesNegativeAmount: HONOR with a negative amount crashes the C
// (olympia/swear.c:v_honor checks only for 0, then u.c:sub_item asserts
// qty >= 0); it is refused like HONOR 0 and leaves gold and loyalty alone.
func TestHonorRefusesNegativeAmount(t *testing.T) {
	run := func(orders string) *loyaltyWorld {
		lw := buildLoyaltyScenario(t)
		if orders != "" {
			lw.sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\n%s\nend\n", lw.alpha.ID, lw.vassal.ID, orders))
		}
		lw.sc.RunTurn()
		if diags := world.Check(lw.sc.World); len(diags) > 0 {
			t.Fatalf("world.Check: %v", diags)
		}
		return lw
	}
	got, idle := run("honor -5"), run("")
	loyaltyEvent(t, got.sc.World, got.vassal.ID, "honor_no_amount")
	if g, w := got.sc.World.HasItem(got.vassal.ID, sim.ItemGold), idle.sc.World.HasItem(idle.vassal.ID, sim.ItemGold); g != w {
		t.Fatalf("Vassal gold = %d, want %d as without the order", g, w)
	}
	if g, w := loyalString(got.vassal), loyalString(idle.vassal); g != w {
		t.Fatalf("Vassal loyalty = %s, want %s as without the order", g, w)
	}
}

// TestTerrorizeKillsPrisoner: when TERRORIZE damage kills a prisoner,
// olympia/swear.c:terrorize_prisoner returns at once after add_char_damage
// (`if (!alive(target)) return FALSE;`): no health report, no conversion,
// no refusal, and no rnd(1,100) for the conversion. The RNG must end day 7
// where it does when the same wound is dealt without TERRORIZE. Without
// combat registered the engine has no KillChar, so the dead prisoner stays
// a character with health 0 and only the health check stops the roll.
func TestTerrorizeKillsPrisoner(t *testing.T) {
	const (
		alpha, beta     id.EntityID = 500, 501
		captor, victim  id.EntityID = 5100, 5000
		plain, cityLoc  id.EntityID = 10000, 20000
		severity, today             = 100, 7
	)
	run := func(withCombat, terrorize bool) (*Scenario, string) {
		var opts []simtest.Option
		if withCombat {
			opts = append(opts, combat.Register)
		}
		sc := simtest.New(t, 66, 1, opts...)
		sc.AddProvince(plain, model.SubPlain, "Plain")
		sc.AddSubloc(cityLoc, model.SubCity, "Drassa", plain)
		sc.AddPlayer(alpha, "Alpha", 3)
		sc.AddPlayer(beta, "Beta", 3)
		sc.AddNoble(captor, beta, cityLoc, "Captor")
		v := sc.AddNoble(victim, alpha, cityLoc, "Victim")
		// Contract loyalty: an oathbound prisoner would skip the roll anyway.
		v.Char.LoyaltyKind, v.Char.LoyaltyRate = model.LoyContract, 100
		if err := sc.World.TakePrisoner(captor, victim); err != nil {
			t.Fatal(err)
		}
		if terrorize {
			sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nterrorize %s %d\nend\n", beta, captor, victim, severity))
		} else {
			// The same lethal wound from the same captor on the same day.
			sc.Engine.OnDailyStart(func(e *sim.Engine) {
				if e.World.System.Clock.Day == today {
					e.AddCharDamage(victim, severity, captor)
				}
			})
		}
		var state string
		sc.Engine.OnDailyEnd(func(e *sim.Engine) {
			if e.World.System.Clock.Day == today {
				state, _ = e.World.System.RNG.State()
			}
		})
		sc.RunTurn()
		return sc, state
	}
	for _, withCombat := range []bool{true, false} {
		sc, got := run(withCombat, true)
		w := sc.World
		_, want := run(withCombat, false)

		died := false
		for _, ev := range w.Events {
			if ev.Actor == victim && ev.Code == "char_died" && ev.Day == today {
				died = true
			}
			if ev.Actor == captor && strings.HasPrefix(ev.Code, "terrorize") {
				t.Errorf("combat %v: captor event %s on day %d: %q; terrorize_prisoner says nothing after a death",
					withCombat, ev.Code, ev.Day, ev.Message)
			}
		}
		ve, _ := w.Get(victim)
		if withCombat {
			if !died || ve.Kind == model.KindChar {
				t.Fatalf("Victim did not die of the terror: died %v, kind %s", died, ve.Kind)
			}
		} else if ve.Char == nil || ve.Char.Health != 0 {
			t.Fatal("Victim's health did not reach 0")
		}
		if w.Player(victim) == beta {
			t.Fatalf("combat %v: dead Victim joined Beta", withCombat)
		}
		if be, _ := w.Get(beta); be.Player.NoblePoints != 3 {
			t.Fatalf("combat %v: Beta has %d NP, want 3: it paid for a dead noble", withCombat, be.Player.NoblePoints)
		}
		if got != want {
			t.Fatalf("combat %v: RNG after day %d = %s, want %s: a roll was drawn after the death", withCombat, today, got, want)
		}
	}
}
