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

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

// waitLog lists who's WAIT and FLAG events as "day: message".
func waitLog(w *world.World, who id.EntityID) []string {
	var out []string
	for _, ev := range w.Events {
		if ev.Actor == who && (strings.HasPrefix(ev.Code, "wait") || strings.HasPrefix(ev.Code, "flag")) {
			out = append(out, fmt.Sprintf("%d: %s", ev.Day, ev.Message))
		}
	}
	return out
}

// TestWaitConditions runs WAIT and FLAG through submitted orders
// (olympia/c1.c:v_flag, parse_wait_args, check_wait_conditions, v_wait,
// d_wait; doc/r.texi "wait", "flag"). The first condition that holds ends
// a wait, NOT inverts only the next condition, flags reach other units and
// factions, malformed waits are refused, and a wait still running at the end
// of the turn survives a reload or is interrupted by STOP (Refs #67).
func TestWaitConditions(t *testing.T) {
	const (
		alpha, beta                                  id.EntityID = 500, 501
		imm, later, leader, follower, signaler       id.EntityID = 5000, 5001, 5002, 5003, 5004
		listener, foggy, sailor, student, bad        id.EntityID = 5005, 5006, 5007, 5008, 5009
		sleeper, calendar, hermit                    id.EntityID = 5010, 5011, 5012
		foreign, spy, anyone, nosignal, second, item id.EntityID = 5100, 5101, 5102, 5103, 5104, 5105
	)
	run := func(t *testing.T, reload bool) *Scenario {
		sc := simtest.New(t, 67, 1, skills.Register)
		w := sc.World
		plain := sc.AddProvince(10000, model.SubPlain, "Plain")
		hills := sc.AddProvince(10001, model.SubMountain, "Hills")
		city := sc.AddSubloc(20000, model.SubCity, "Drassa", plain.ID)
		city.Subloc.Teaches = []id.EntityID{3401}
		sc.AddSubloc(20001, model.SubCity, "Crag", hills.ID)
		sc.AddShip(30000, model.SubGalley, "Gull", city.ID, 0)
		if _, ok := sim.NewStorm(sc.Engine, id.Zero, model.SubFog, 5, plain.ID); !ok {
			t.Fatal("no fog")
		}
		sc.AddPlayer(alpha, "Alpha", 3)
		sc.AddPlayer(beta, "Beta", 3)
		for _, n := range []struct {
			eid, pl, at id.EntityID
			name        string
		}{
			{imm, alpha, city.ID, "Imm"}, {later, alpha, city.ID, "Later"}, {leader, alpha, city.ID, "Leader"},
			{follower, alpha, city.ID, "Follower"}, {signaler, alpha, city.ID, "Signaler"},
			{listener, alpha, city.ID, "Listener"}, {foggy, alpha, city.ID, "Foggy"}, {sailor, alpha, 30000, "Sailor"},
			{student, alpha, city.ID, "Student"}, {bad, alpha, city.ID, "Bad"}, {sleeper, alpha, city.ID, "Sleeper"},
			{calendar, alpha, city.ID, "Calendar"}, {hermit, alpha, hills.ID, "Hermit"},
			{foreign, beta, city.ID, "Foreign"}, {spy, beta, city.ID, "Spy"}, {anyone, beta, city.ID, "Anyone"},
			{nosignal, beta, city.ID, "NoSignal"}, {second, beta, city.ID, "Second"}, {item, beta, city.ID, "Item"},
		} {
			sc.AddNoble(n.eid, n.pl, n.at, n.name)
		}
		if err := w.JoinStack(follower, leader); err != nil {
			t.Fatal(err)
		}
		sc.Give(signaler, sim.ItemGold, 40)
		sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
wait day 1 time 5
name "ImmDone"
unit %s
wait time 10 day 5
unit %s
wait time 4
unstack %s
unit %s
wait not stack %s
unit %s
wait time 6
flag go
flag GO
give %s 1 40
unit %s
wait flag go
unit %s
wait foggy
wait clear day 3
wait not clear
unit %s
wait shiploc %s
wait ship 30000
unit %s
wait teacher 3401
wait teach 3402 day 2
unit %s
wait
wait frob
wait time
wait not
wait gold x
wait shiploc %s
name "BadDone"
unit %s
wait flag never
unit %s
wait turn 2
name "Calendared"
unit %s
wait owner
wait alone
end
`, alpha, imm, later, leader, follower, follower, leader, signaler, item, listener, foggy,
			sailor, city.ID, student, bad, city.ID, sleeper, calendar, hermit))
		sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
wait flag go day 12
unit %s
wait flag GO %s
unit %s
wait flag go 0
unit %s
wait not flag go
unit %s
wait not gold 0 owner day 2
unit %s
wait item 1 40 not gold 0
end
`, beta, foreign, spy, signaler, anyone, nosignal, second, item))
		sc.RunTurn()
		if reload {
			dir := filepath.Join(t.TempDir(), "mid")
			if err := store.Save(dir, sc.World); err != nil {
				t.Fatal(err)
			}
			lw, err := store.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if diags := world.Check(lw); len(diags) > 0 {
				t.Fatalf("world.Check after reload: %v", diags)
			}
			sc = simtest.FromWorld(t, lw, skills.Register)
		}
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nstop\nname \"Woken\"\nend\n", alpha, sleeper))
		sc.RunTurn()
		return sc
	}

	sc := run(t, false)
	w := sc.World
	want := map[id.EntityID][]string{
		// Immediate satisfaction, and the later of two conditions winning.
		imm:   {"1: Wait finished: today is day 1."},
		later: {"5: Wait finished: today is day 5."},
		// NOT applies to the next condition; UNSTACK by another unit ends it.
		leader:   {"4: Wait finished: 4 days have passed."},
		follower: {"5: Wait finished: Leader [" + leader.Code() + "] is not stacked with us."},
		// A unit may give a signal only once a turn.
		signaler: {"6: Wait finished: 6 days have passed.", "7: Signaler has already given that signal this month."},
		listener: {"7: Wait finished: Signaler [" + signaler.Code() + "] signaled 'go'."},
		// Weather in the province, and aliases.
		foggy: {"1: Wait finished: it is foggy.", "3: Wait finished: today is day 3.", "4: Wait finished: it is not clear."},
		// A ship at the dock counts for both SHIPLOC and SHIP.
		sailor: {"1: Wait finished: at Drassa [" + id.EntityID(20000).Code() + "].",
			"1: Wait finished: " + id.EntityID(30000).Bracketed() + " is here."},
		// Specific instruction only: the city teaches 3401, not 3402.
		student: {"1: Wait finished: instruction for [3401] is available.", "2: Wait finished: today is day 2."},
		// INTENT: a malformed WAIT fails instead of "Wait finished: ..."
		// (olympia/c1.c:v_wait succeeds; eat.c calls it "Bad WAIT").
		bad: {"1: Must say what condition to wait for.", "1: Unknown condition 'frob'.",
			"1: Argument missing for 'time'.", "1: Must say what condition to wait for.",
			"1: Bad number 'x' for 'gold'.", "1: Bad [" + bad.Code() + "] is not on a ship."},
		calendar: {"1: Wait finished: it is turn 2."},
		// INTENT: doc/r.texi "wait" counts only stacks for ALONE; the city in
		// Hills would make olympia/c1.c:check_wait_conditions say no.
		hermit: {"1: Wait finished: we are the first character here.", "1: Wait finished: you are alone."},
		// Flags default to the waiting faction; a source may be a unit or 0.
		foreign:  {"12: Wait finished: today is day 12."},
		spy:      {"7: Wait finished: Signaler [" + signaler.Code() + "] signaled 'go'."},
		anyone:   {"7: Wait finished: Signaler [" + signaler.Code() + "] signaled 'go'."},
		nosignal: {"1: Wait finished: received no signal."},
		second:   {"2: Wait finished: today is day 2."},
		item:     {"7: Wait finished: Item [" + item.Code() + "] has 40 gold."},
	}
	for who, lines := range want {
		if got := waitLog(w, who); !slices.Equal(got, lines) {
			t.Errorf("%s:\n got  %q\n want %q", who, got, lines)
		}
	}
	names := map[id.EntityID]string{imm: "ImmDone", bad: "BadDone", calendar: "Calendared", sleeper: "Woken"}
	for who, name := range names {
		if e, _ := w.Get(who); e.Name != name {
			t.Errorf("%s named %q, want %q", who, e.Name, name)
		}
	}
	if w.StackParent(follower) != id.Zero {
		t.Error("Follower still stacked")
	}

	reloaded := run(t, true)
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
			t.Fatalf("%s differs after a reload mid-WAIT", e.Name())
		}
	}
}

// TestWaitWeatherPlaceAndFlagSources covers the WAIT conditions
// TestWaitConditions leaves out: RAIN, WIND and MIST and their aliases
// RAINING, WINDY and MISTY, MONTH (an alias of TURN), LOC, UNIT, GOLD, TOP,
// and FLAG with a faction as its source (olympia/c1.c:wait_tags,
// parse_wait_args, check_wait_conditions, flag_raised; doc/r.texi "wait").
// Each province has one kind of weather, so a condition mapped to the wrong
// weather subkind ends a wait on the wrong day or not at all.
func TestWaitWeatherPlaceAndFlagSources(t *testing.T) {
	const (
		alpha, beta                       id.EntityID = 500, 501
		rainy, gusty, hazy, dry, calendar id.EntityID = 5000, 5001, 5002, 5003, 5004
		leader, follower, watcher, townie id.EntityID = 5005, 5006, 5007, 5008
		dweller, purse, herald, fromAlpha id.EntityID = 5009, 5010, 5011, 5012
		crier, fromBeta                   id.EntityID = 5100, 5101
		wet, gustyProv, hazyProv, dryProv id.EntityID = 10000, 10001, 10002, 10003
		port                              id.EntityID = 20000
	)
	sc := simtest.New(t, 67, 1, skills.Register)
	w := sc.World
	for _, p := range []struct {
		eid  id.EntityID
		name string
		sk   model.Subkind
	}{{wet, "Wet", model.SubRain}, {gustyProv, "Gusty", model.SubWind}, {hazyProv, "Hazy", model.SubMist}, {dryProv, "Dry", 0}} {
		sc.AddProvince(p.eid, model.SubPlain, p.name)
		if p.sk == 0 {
			continue
		}
		if _, ok := sim.NewStorm(sc.Engine, id.Zero, p.sk, 5, p.eid); !ok {
			t.Fatalf("no %s storm in %s", p.sk, p.name)
		}
	}
	sc.AddSubloc(port, model.SubCity, "Port", dryProv)
	sc.AddPlayer(alpha, "Alpha", 3)
	sc.AddPlayer(beta, "Beta", 3)
	for _, n := range []struct {
		eid, pl, at id.EntityID
		name        string
	}{
		{rainy, alpha, wet, "Rainy"}, {gusty, alpha, gustyProv, "Gusty"}, {hazy, alpha, hazyProv, "Hazy"},
		{dry, alpha, dryProv, "Dry"}, {calendar, alpha, dryProv, "Calendar"}, {leader, alpha, dryProv, "Leader"},
		{follower, alpha, dryProv, "Follower"}, {watcher, alpha, dryProv, "Watcher"}, {townie, alpha, port, "Townie"},
		{dweller, alpha, port, "Dweller"}, {purse, alpha, dryProv, "Purse"}, {herald, alpha, dryProv, "Herald"},
		{fromAlpha, alpha, dryProv, "FromAlpha"},
		{crier, beta, dryProv, "Crier"}, {fromBeta, beta, dryProv, "FromBeta"},
	} {
		sc.AddNoble(n.eid, n.pl, n.at, n.name)
	}
	if err := w.JoinStack(follower, leader); err != nil {
		t.Fatal(err)
	}
	sc.Give(purse, sim.ItemGold, 50)
	sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
wait wind mist fog day 2
wait raining
wait clear day 3
unit %s
wait rain mist fog day 2
wait windy
wait clear day 3
unit %s
wait rain wind fog day 2
wait misty
wait clear
unit %s
wait not raining
wait not windy
wait not mist
wait not misty
unit %s
wait month 3 day 2
wait month 1
wait not month 2
unit %s
wait top
unit %s
wait top day 2
wait not top
unit %s
wait unit %s day 2
wait unit %s
wait not unit %s
unit %s
wait loc %s day 2
wait loc %s
wait not loc %s
unit %s
wait gold 51 day 2
wait gold 50
wait not gold 51
unit %s
wait day 3
flag go
unit %s
wait flag go %s
end
`, alpha, rainy, gusty, hazy, dry, calendar, leader, follower, watcher, townie, leader, townie,
		dweller, dryProv, port, dryProv, purse, herald, fromAlpha, beta))
	sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
flag go
unit %s
wait flag go %s
end
`, beta, crier, fromBeta, alpha))
	sc.RunTurn()

	want := map[id.EntityID][]string{
		// Rain alone is not wind, mist or fog; it is not clear.
		// A wait that ends while polling lets the next order start the
		// next day; one that holds at once lets it start the same day.
		rainy: {"2: Wait finished: today is day 2.", "3: Wait finished: it is raining.", "3: Wait finished: today is day 3."},
		gusty: {"2: Wait finished: today is day 2.", "3: Wait finished: it is windy.", "3: Wait finished: today is day 3."},
		// CLEAR tests fog, rain and wind only, so mist is clear
		// (olympia/c1.c:check_wait_conditions case 19).
		hazy: {"2: Wait finished: today is day 2.", "3: Wait finished: it is misty.", "3: Wait finished: it is clear."},
		dry: {"1: Wait finished: it is not raining.", "1: Wait finished: it is not windy.",
			"1: Wait finished: it is not misty.", "1: Wait finished: it is not misty."},
		// MONTH is TURN; this is turn 1.
		calendar: {"2: Wait finished: today is day 2.", "3: Wait finished: it is turn 1.", "3: Wait finished: it is not turn 2."},
		leader:   {"1: Wait finished: we are the stack leader."},
		follower: {"2: Wait finished: today is day 2.", "3: Wait finished: we are not the stack leader."},
		// UNIT compares sublocations: a noble in the city is not here.
		watcher: {"2: Wait finished: today is day 2.", "3: Wait finished: " + leader.Bracketed() + " is here.",
			"3: Wait finished: " + townie.Bracketed() + " is not here."},
		// LOC is where the noble is, not the province around it.
		dweller: {"2: Wait finished: today is day 2.", "3: Wait finished: at Port " + port.Bracketed() + ".",
			"3: Wait finished: not at Dry " + dryProv.Bracketed() + "."},
		purse: {"2: Wait finished: today is day 2.", "3: Wait finished: Purse " + purse.Bracketed() + " has 50 gold.",
			"3: Wait finished: Purse " + purse.Bracketed() + " doesn't have 51 gold."},
		herald: {"3: Wait finished: today is day 3."},
		// A faction source hears a signal from any of its units and none from
		// another faction's: Crier's day-1 flag ends FromAlpha's wait for
		// Beta but not FromBeta's wait for Alpha, which Herald ends on day 3
		// (olympia/c1.c:flag_raised compares player(flags[i]->who)).
		fromAlpha: {"1: Wait finished: Crier " + crier.Bracketed() + " signaled 'go'."},
		fromBeta:  {"3: Wait finished: Herald " + herald.Bracketed() + " signaled 'go'."},
	}
	for who, lines := range want {
		if got := waitLog(w, who); !slices.Equal(got, lines) {
			t.Errorf("%s:\n got  %q\n want %q", who, got, lines)
		}
	}
}
