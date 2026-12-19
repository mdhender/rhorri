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
	"rhorri/internal/orders"
	"rhorri/internal/report"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

// eventLines lists the messages of who's events with the given codes.
func eventLines(w *world.World, who id.EntityID, codes ...string) []string {
	var out []string
	for _, ev := range w.Events {
		if ev.Actor == who && slices.Contains(codes, ev.Code) {
			out = append(out, ev.Message)
		}
	}
	return out
}

// TestMessageAndPostText sends MESSAGE and POST with counted and
// END-terminated text blocks (olympia/eat.c:do_eat_command,
// c2.c:parse_text_list, v_message, v_post; doc/r.texi "message", "post").
// Text lines are never orders: quotes, '#', UNIT and END inside the text are
// kept, the orders after a block still run, a truncated block or an overlong
// line is refused, a skipped conditional MESSAGE or POST takes its text with
// it, and only the right factions read the text (Refs #68).
func TestMessageAndPostText(t *testing.T) {
	sc := NewScenario(t, 68, 1)
	w := sc.World
	plain := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Drassa", plain.ID)
	alpha := sc.AddPlayer(500, "Alpha", 3)
	beta := sc.AddPlayer(501, "Beta", 3)
	gamma := sc.AddPlayer(502, "Gamma", 3)
	sender := sc.AddNoble(5000, alpha.ID, city.ID, "Sender")
	poster := sc.AddNoble(5001, alpha.ID, city.ID, "Poster")
	short := sc.AddNoble(5002, alpha.ID, city.ID, "Short")
	skipper := sc.AddNoble(5003, alpha.ID, city.ID, "Skipper")
	reader := sc.AddNoble(5100, beta.ID, city.ID, "Reader")
	outsider := sc.AddNoble(5200, gamma.ID, plain.ID, "Outsider")

	long := strings.Repeat("x", orders.MaxTextLine+1)
	// Trailing blanks are not text, so they never make a line too long
	// (olympia/eat.c:eat_line_2 reads text with z.c:getlin_ew).
	trailing := strings.Repeat(" ", orders.MaxTextLine)
	res, err := orders.EatOrders(w, strings.NewReader(fmt.Sprintf(`begin %s
unit %s
message 3 %s
  Meet me at the "old mill" # bring gold
  unit %s
  end
name "Sent"
message 0 %s
  move north%s
END
message 1 %s
  to the city itself
message 1 %s
  %s
unit %s
post 2
  All ye beware!
  #2 is mine
name "Posted"
unit %s
stack 9999
?message 1 %s
  name "Hijacked"
?post 0
  move out
END
end
`, alpha.ID, sender.ID, reader.ID, poster.ID, reader.ID, trailing, city.ID, reader.ID, long, poster.ID, skipper.ID, reader.ID)))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "longer than 60 characters") {
		t.Fatalf("warnings = %q, want one for the long line", res.Warnings)
	}
	// The block's UNIT and END lines are text, so Poster keeps its own orders.
	if got := orders.UnitOrders(w, alpha.ID, poster.ID); len(got) != 4 || got[0] != "post 2" || got[2] != "#2 is mine" {
		t.Fatalf("Poster orders = %q", got)
	}
	// A truncated block is reported at ingestion and refused when it runs.
	res, err = orders.EatOrders(w, strings.NewReader(fmt.Sprintf("begin %s\nunit %s\nmessage 3 %s\n  only one line\n", alpha.ID, short.ID, reader.ID)))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "end of input reached before end of message text") {
		t.Fatalf("warnings = %q, want a truncated block", res.Warnings)
	}
	sc.RunTurn()

	if got := eventLines(w, sender.ID, "message", "message_error"); !slices.Equal(got, []string{
		"Message delivered.",
		"Message delivered.",
		"Message delivered.",
		"Line length of message text exceeds 60 characters. Message rejected.",
	}) {
		t.Fatalf("Sender events = %q", got)
	}
	if sender.Name != "Sent" || poster.Name != "Posted" {
		t.Fatalf("names %q %q: the orders after a block did not run", sender.Name, poster.Name)
	}
	if got := eventLines(w, short.ID, "message", "message_error"); !slices.Equal(got, []string{"Ran out of posting text."}) {
		t.Fatalf("Short events = %q", got)
	}
	// After a failed STACK, the conditional MESSAGE and POST are skipped with
	// their text, so neither "name" nor "move out" inside it runs as an order.
	if got := eventLines(w, skipper.ID, "order_skipped", "message", "post"); !slices.Equal(got, []string{
		"Skipped conditional order: ?message 1 " + reader.ID.Code(),
		"Skipped conditional order: ?post 0",
	}) {
		t.Fatalf("Skipper events = %q, want two skipped orders", got)
	}
	if skipper.Name != "Skipper" || w.Subloc(skipper.ID) != city.ID {
		t.Fatalf("Skipper is %q in %s: skipped text ran as orders", skipper.Name, w.Subloc(skipper.ID))
	}
	from := "Received a message from Sender " + sender.ID.Bracketed() + ":"
	if got := eventLines(w, reader.ID, "message_received", "message_text"); !slices.Equal(got, []string{
		from,
		`   "Meet me at the "old mill" # bring gold`,
		"   unit " + poster.ID.Code(),
		`   end"`,
		"Received a message from Sent " + sender.ID.Bracketed() + ":",
		`   "move north"`,
	}) {
		t.Fatalf("Reader received %q", got)
	}
	for _, ev := range w.Events {
		if (ev.Code == "message_received" || ev.Code == "message_text") && ev.Actor == reader.ID {
			if !slices.Equal(ev.Audience, []id.EntityID{beta.ID}) {
				t.Fatalf("%s seen by %v, want Beta only", ev.Code, ev.Audience)
			}
		}
	}
	if w.Province(reader.ID) != plain.ID || w.Subloc(reader.ID) != city.ID {
		t.Fatal("message text was run as an order")
	}

	// The sign shows in the city's report for everyone there, but not for a
	// faction outside the city, and it is gone after a turn.
	sign := fmt.Sprintf("    Posted by Posted %s:\n      \"All ye beware!\n      #2 is mine\"\n", poster.ID.Bracketed())
	for _, c := range []struct {
		pl   id.EntityID
		want bool
	}{{alpha.ID, true}, {beta.ID, true}, {gamma.ID, false}} {
		rep, err := report.RenderPlayerReport(w, c.pl, 0)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(rep, sign) != c.want {
			t.Fatalf("%s sees the sign: %v, want %v\n%s", c.pl, !c.want, c.want, rep)
		}
	}
	_ = outsider
	sc.RunTurn()
	if n := len(w.ByKind(model.KindPost)); n != 0 {
		t.Fatalf("%d signs left after a turn, want 0", n)
	}
}

// TestMessageTargets sends MESSAGE to a player, to locations and to entities
// nobody reads. doc/r.texi "message": "The target may be any valid entity,
// such as a noble, a player, or a location (including provinces, cities,
// ships, buildings, or other sublocations)"; olympia/c2.c:v_message accepts
// only characters. Per the owner's rulings on #86, a player's faction reads
// a message to it, and a message to a location reaches only the factions
// whose report shows that location.
func TestMessageTargets(t *testing.T) {
	sc := NewScenario(t, 86, 1)
	w := sc.World
	plain := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Drassa", plain.ID)
	alpha := sc.AddPlayer(500, "Alpha", 3)
	beta := sc.AddPlayer(501, "Beta", 3)
	gamma := sc.AddPlayer(502, "Gamma", 3)
	delta := sc.AddPlayer(503, "Delta", 3)
	sender := sc.AddNoble(5000, alpha.ID, city.ID, "Sender")
	sc.AddNoble(5100, beta.ID, city.ID, "Reader")
	sc.AddNoble(5200, gamma.ID, plain.ID, "Outsider")
	if err := w.Add(&model.Entity{ID: sim.ItemGold, Kind: model.KindItem, Name: "gold"}); err != nil {
		t.Fatal(err)
	}
	sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
message 1 %s
  to delta
message 1 %s
  to the city
message 1 %s
  to the plain
message 1 %s
  to the gold
message 1 zz99
  to nobody
end
`, alpha.ID, sender.ID, delta.ID, city.ID, plain.ID, sim.ItemGold))
	// #86: readers are determined by the location report, even if they
	// arrive or leave after the message was sent (doc/r.texi "message").
	sc.SubmitOrders("begin 501\nunit 5100\nwait time 2\nexit\nend\n")
	sc.SubmitOrders("begin 502\nunit 5200\nwait time 2\nenter 20000\nend\n")
	sc.RunTurn()
	if w.Subloc(5100) != plain.ID || w.Subloc(5200) != city.ID {
		t.Fatal("readers did not exchange locations")
	}

	if got := eventLines(w, sender.ID, "message", "message_error"); !slices.Equal(got, []string{
		"Message delivered.",
		"Message delivered.",
		"Message delivered.",
		"May not send a message to " + sim.ItemGold.Bracketed() + ".",
		"zz99 is not a valid entity.",
	}) {
		t.Fatalf("Sender events = %q", got)
	}
	for _, c := range []struct {
		target id.EntityID
		head   string
		aud    []id.EntityID
	}{
		{delta.ID, "Received a message from Sender " + sender.ID.Bracketed() + ":", []id.EntityID{delta.ID}},
		{city.ID, "Received a message at Drassa " + city.ID.Bracketed() + " from Sender " + sender.ID.Bracketed() + ":", []id.EntityID{alpha.ID, gamma.ID}},
		{plain.ID, "Received a message at Plain " + plain.ID.Bracketed() + " from Sender " + sender.ID.Bracketed() + ":", []id.EntityID{beta.ID}},
	} {
		var got []model.Event
		for _, ev := range w.Events {
			if ev.Actor == c.target && (ev.Code == "message_received" || ev.Code == "message_text") {
				got = append(got, ev)
			}
		}
		if len(got) != 2 || got[0].Message != c.head || !slices.Equal(got[0].Audience, c.aud) || !slices.Equal(got[1].Audience, c.aud) {
			t.Fatalf("message to %s: %+v; want %q seen by %v", c.target, got, c.head, c.aud)
		}
	}
	// Each faction's report shows exactly the messages it may read.
	for _, c := range []struct {
		pl   id.EntityID
		want []string
	}{
		{alpha.ID, []string{"to the city"}},
		{beta.ID, []string{"to the plain"}},
		{gamma.ID, []string{"to the city"}},
		{delta.ID, []string{"to delta"}},
	} {
		rep, err := report.RenderPlayerReport(w, c.pl, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{"to delta", "to the city", "to the plain", "to the gold", "to nobody"} {
			if strings.Contains(rep, `"`+text+`"`) != slices.Contains(c.want, text) {
				t.Fatalf("%s report shows %q: %v, want %v\n%s", c.pl, text, !slices.Contains(c.want, text), slices.Contains(c.want, text), rep)
			}
		}
	}
}

// TestMessageTextAcrossTurns keeps MESSAGE and POST text out of the order
// stream when the order does not run in the turn it loads (Refs #68):
//   - a MESSAGE still loaded at the end of a turn is dropped with the orders a
//     resubmission replaces (olympia/order.c:flush_unit_orders), so its text
//     never takes the new orders;
//   - without a resubmission it runs next turn with its own text, so a text
//     line reading "stop" is not a STOP and the order after it still runs;
//   - a POST refused for a player entity takes its text with it.
//
// A save and reload between the turns must give the same store.
func TestMessageTextAcrossTurns(t *testing.T) {
	build := func() (*Scenario, [4]*model.Entity) {
		sc := NewScenario(t, 68, 2)
		plain := sc.AddProvince(10000, model.SubPlain, "Plain")
		alpha := sc.AddPlayer(500, "Alpha", 3)
		beta := sc.AddPlayer(501, "Beta", 3)
		replaced := sc.AddNoble(5000, alpha.ID, plain.ID, "Replaced")
		kept := sc.AddNoble(5001, alpha.ID, plain.ID, "Kept")
		reader := sc.AddNoble(5100, beta.ID, plain.ID, "Reader")
		sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
wait day 30
message 2 %s
  old text one
  old text two
unit %s
wait day 30
message 1 %s
  stop
name "Next"
unit %s
post 1
  message 1 %s
hello there
end
`, alpha.ID, replaced.ID, reader.ID, kept.ID, reader.ID, alpha.ID, reader.ID))
		sc.RunTurn()
		return sc, [4]*model.Entity{alpha, replaced, kept, reader}
	}
	second := func(sc *Scenario, alpha, replaced *model.Entity) {
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nname \"Secret plan\"\nend\n", alpha.ID, replaced.ID))
		sc.RunTurn()
	}

	sc, ents := build()
	alpha, replaced, kept, reader := ents[0], ents[1], ents[2], ents[3]
	w := sc.World
	if got := eventLines(w, reader.ID, "message_received"); len(got) != 0 {
		t.Fatalf("turn 1: Reader received %q; the player's POST text ran as a MESSAGE", got)
	}
	if got := eventLines(w, alpha.ID, "order_invalid_player"); len(got) != 1 {
		t.Fatalf("turn 1: Alpha events %q, want the refused POST only", got)
	}
	if replaced.Command == nil || replaced.Command.Line != "message" || kept.Command == nil || kept.Command.Line != "message" {
		t.Fatalf("setup: MESSAGE not loaded at turn end: %+v %+v", replaced.Command, kept.Command)
	}
	dir := filepath.Join(t.TempDir(), "mid")
	if err := store.Save(dir, w); err != nil {
		t.Fatal(err)
	}
	second(sc, alpha, replaced)

	if replaced.Name != "Secret plan" {
		t.Fatalf("Replaced is named %q: the new orders did not run", replaced.Name)
	}
	if kept.Name != "Next" {
		t.Fatalf("Kept is named %q: the order after the text did not run", kept.Name)
	}
	if got := eventLines(w, kept.ID, "order_stop", "order_stop_idle"); len(got) != 0 {
		t.Fatalf("Kept events %q: message text ran as STOP", got)
	}
	if got := eventLines(w, reader.ID, "message_received", "message_text"); !slices.Equal(got, []string{
		"Received a message from Kept " + kept.ID.Bracketed() + ":",
		`   "stop"`,
	}) {
		t.Fatalf("Reader received %q, want only Kept's text", got)
	}

	reloaded, err := store.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if diags := world.Check(reloaded); len(diags) > 0 {
		t.Fatalf("world.Check after reload: %v", diags)
	}
	rs := simtest.FromWorld(t, reloaded)
	re, _ := reloaded.Get(replaced.ID)
	second(rs, alpha, re)
	if diags := world.Check(reloaded); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	if err := store.Save(a, w); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(b, reloaded); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		x, _ := os.ReadFile(filepath.Join(a, e.Name()))
		y, err := os.ReadFile(filepath.Join(b, e.Name()))
		if err != nil || !bytes.Equal(x, y) {
			t.Fatalf("%s differs after a reload between turns", e.Name())
		}
	}
}

// TestOrderShortcuts runs GO, ENTER, EXIT, TAKE, STONE, MALLORN, OPIUM and
// YEW beside the canonical orders they stand for and requires identical
// stores (olympia/glob.c; move.c:v_enter, v_exit; produce.c:v_quarry,
// v_mallorn, v_opium, v_yew) (Refs #68).
func TestOrderShortcuts(t *testing.T) {
	run := func(t *testing.T, lines [][]string) *world.World {
		sc := NewScenario(t, 68, 2)
		plain := sc.AddProvince(10000, model.SubPlain, "Plain")
		forest := sc.AddProvince(10001, model.SubForest, "Forest")
		sc.LinkProvinces(plain.ID, forest.ID, model.DirEast)
		city := sc.AddSubloc(20000, model.SubCity, "Drassa", plain.ID)
		pl := sc.AddPlayer(500, "Alpha", 3)
		units := []id.EntityID{5000, 5001, 5002, 5003}
		for i, u := range units {
			sc.AddNoble(u, pl.ID, plain.ID, fmt.Sprintf("U%d", i))
		}
		sc.Give(5003, sim.ItemGold, 30)
		var b strings.Builder
		fmt.Fprintf(&b, "begin %s\n", pl.ID)
		for i, u := range units {
			fmt.Fprintf(&b, "unit %s\n%s\n", u, strings.ReplaceAll(strings.Join(lines[i], "\n"), "CITY", city.ID.Code()))
		}
		b.WriteString("end\n")
		sc.SubmitOrders(b.String())
		sc.RunTurn()
		return sc.World
	}
	short := run(t, [][]string{
		{"go east", "go west"},
		{"enter CITY", "exit", "enter", "exit"},
		{"take 5003 1 10", "take 5003 1 0 5"},
		{"stone 5", "mallorn", "opium 2", "yew 1 3"},
	})
	canon := run(t, [][]string{
		{"move east", "move west"},
		{"move CITY", "move out", "move in", "move out"},
		{"get 5003 1 10", "get 5003 1 0 5"},
		{"collect stone 5", "collect mallorn", "collect opium 2", "collect yew 1 3"},
	})
	// Each shortcut reached its handler: the taker took 25 of U3's 30 gold and
	// each harvest asked for its own resource's skill.
	if got := eventLines(short, 5003, "harvest_missing_skill"); !slices.Equal(got, []string{
		"Requires Stone quarrying (1402).", "Requires Harvest mallorn wood (1630).",
		"Requires Harvest opium (1605).", "Requires Harvest yew (1603).",
	}) {
		t.Fatalf("harvest events %q", got)
	}
	if short.HasItem(5002, sim.ItemGold) != 25 || short.HasItem(5003, sim.ItemGold) != 5 {
		t.Fatalf("taker has %d gold and U3 %d, want 25 and 5", short.HasItem(5002, sim.ItemGold), short.HasItem(5003, sim.ItemGold))
	}
	dirA, dirB := filepath.Join(t.TempDir(), "short"), filepath.Join(t.TempDir(), "canon")
	if err := store.Save(dirA, short); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(dirB, canon); err != nil {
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
			t.Fatalf("%s differs between shortcut and canonical orders", e.Name())
		}
	}
}

// GET and TAKE move the unique item's recorded holder along with the
// inventory entry (olympia/c1.c:v_get, u.c:move_item).
func TestGetUniqueItem(t *testing.T) {
	for _, tc := range []struct {
		order         string
		actor, holder id.EntityID
	}{
		{"get 5001", 5000, 5000},
		{"take 5001", 5000, 5000},
		{"give 5000", 5001, 5000},
		{"drop", 5001, 10000},
	} {
		t.Run(tc.order, func(t *testing.T) {
			sc := NewScenario(t, 68, 1)
			sc.AddProvince(10000, model.SubPlain, "Plain")
			sc.AddPlayer(500, "Alpha", 3)
			sc.AddNoble(5000, 500, 10000, "Taker")
			sc.AddNoble(5001, 500, 10000, "Holder")
			ring, err := sc.World.CreateUniqueItem(5001, model.SubNone, "Ring")
			if err != nil {
				t.Fatal(err)
			}
			sc.SubmitOrders(fmt.Sprintf("begin 500\nunit %s\n%s %s\nend\n", tc.actor, tc.order, ring.ID)).RunTurn()
			dir := t.TempDir()
			if err := store.Save(dir, sc.World); err != nil {
				t.Fatal(err)
			}
			w, err := store.Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if diags := world.Check(w); len(diags) != 0 {
				t.Fatal(diags)
			}
			item, _ := w.Get(ring.ID)
			if item.Item.WhoHas != tc.holder || w.HasItem(tc.holder, ring.ID) != 1 || w.HasItem(5001, ring.ID) != 0 {
				t.Fatalf("ring %s: holder %s, want one copy held by %s", ring.ID, item.Item.WhoHas, tc.holder)
			}
		})
	}
}

// TestGetFromOwnUnits runs the doc/r.texi "get" examples and refusals:
// GET (and TAKE) take items or prisoners from another unit of the same
// faction, or from one's own prisoner, never from another faction's unit or
// one elsewhere (olympia/c1.c:v_get, may_take, how_many).
func TestGetFromOwnUnits(t *testing.T) {
	sc := NewScenario(t, 68, 3)
	w := sc.World
	plain := sc.AddProvince(10000, model.SubPlain, "Plain")
	forest := sc.AddProvince(10001, model.SubForest, "Forest")
	alpha := sc.AddPlayer(500, "Alpha", 3)
	beta := sc.AddPlayer(501, "Beta", 3)
	taker := sc.AddNoble(5000, alpha.ID, plain.ID, "Taker")
	jailer := sc.AddNoble(5001, alpha.ID, plain.ID, "Jailer")
	away := sc.AddNoble(5002, alpha.ID, forest.ID, "Away")
	feasel := sc.AddNoble(5499, alpha.ID, plain.ID, "Feasel")
	rival := sc.AddNoble(5100, beta.ID, plain.ID, "Rival")
	captive := sc.AddNoble(5101, beta.ID, plain.ID, "Captive")
	if err := w.TakePrisoner(jailer.ID, captive.ID); err != nil {
		t.Fatal(err)
	}
	sc.Give(feasel.ID, sim.ItemGold, 100)
	sc.Give(rival.ID, sim.ItemGold, 100)
	sc.Give(away.ID, sim.ItemGold, 100)
	sc.SubmitOrders(fmt.Sprintf(`begin %s
unit %s
get %s 1 50
get %s 1 0 25
get %s 1 100 25
take %s 1 0
get %s 1
get %s 1 10
get %s 1 10
get %s %s
end
`, alpha.ID, taker.ID, feasel.ID, feasel.ID, feasel.ID, feasel.ID, feasel.ID, rival.ID, away.ID, jailer.ID, captive.ID))
	sc.RunTurn()

	if got := eventLines(w, taker.ID, "get", "get_error", "get_none"); !slices.Equal(got, []string{
		"Took 50 gold from Feasel [5499].",
		"Took 25 gold from Feasel [5499].",
		"Feasel has only 25 gold.",
		"Took 25 gold from Feasel [5499].",
		"Feasel [5499] does not have any [1].",
		"May only take items from other units in your faction.",
		"[5002] is not here.",
		"Took prisoner Captive [5101] from Jailer [5001].",
	}) {
		t.Fatalf("Taker events = %q", got)
	}
	if taker.Items == nil || w.HasItem(taker.ID, sim.ItemGold) != 100 || w.HasItem(feasel.ID, sim.ItemGold) != 0 ||
		w.HasItem(rival.ID, sim.ItemGold) != 100 || w.HasItem(away.ID, sim.ItemGold) != 100 {
		t.Fatalf("gold: taker %d Feasel %d Rival %d Away %d; want 100 0 100 100", w.HasItem(taker.ID, sim.ItemGold),
			w.HasItem(feasel.ID, sim.ItemGold), w.HasItem(rival.ID, sim.ItemGold), w.HasItem(away.ID, sim.ItemGold))
	}
	if !w.HasPrisoner(taker.ID, captive.ID) || w.Player(captive.ID) != beta.ID {
		t.Fatalf("Captive: under %s, player %s; want Taker's prisoner of Beta", w.StackParent(captive.ID), w.Player(captive.ID))
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}
