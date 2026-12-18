// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package orders

import (
	"slices"
	"strings"
	"testing"

	"rhorri/internal/model"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

func TestStripCommentPreservesQuotedHash(t *testing.T) {
	// Regression test for INTENT fix in StripComment (olympia/input.c:remove_comment).
	got := StripComment(`name "Unit #1" # trailing comment`)
	want := `name "Unit #1" `
	if got != want {
		t.Fatalf("StripComment = %q, want %q", got, want)
	}

	gotSingle := StripComment(`banner 'A #B C' # strip me`)
	wantSingle := `banner 'A #B C' `
	if gotSingle != wantSingle {
		t.Fatalf("StripComment(single) = %q, want %q", gotSingle, wantSingle)
	}
}

func TestParseLine(t *testing.T) {
	po, ok := ParseLine("  ?move n  # go north if previous succeeded")
	if !ok {
		t.Fatalf("expected ok=true")
	}
	if !po.Conditional || po.Command != "move" || !slices.Equal(po.Args, []string{"n"}) {
		t.Fatalf("unexpected ParsedOrder: %+v", po)
	}

	// Direction shorthand expands to move <dir>.
	po, ok = ParseLine("e")
	if !ok || po.Command != "move" || !slices.Equal(po.Args, []string{"east"}) {
		t.Fatalf("expected shorthand 'e' -> move east, got %+v", po)
	}

	// Quoted argument with spaces and hash.
	po, ok = ParseLine(`banner "Lord #1 of Iron" # note`)
	if !ok || po.Command != "banner" || !slices.Equal(po.Args, []string{"Lord #1 of Iron"}) {
		t.Fatalf("unexpected quoted ParsedOrder: %+v", po)
	}

	if _, ok := ParseLine("   # only comment"); ok {
		t.Fatalf("expected comment-only line to return ok=false")
	}
}

func TestEatOrdersAndQueue(t *testing.T) {
	w := world.New(1, 2)
	prov := &model.Entity{ID: 10000, Kind: model.KindLoc, Subkind: model.SubPlain, Loc: &model.Location{}}
	p1 := &model.Entity{
		ID:      20001,
		Kind:    model.KindPlayer,
		Subkind: model.SubPlayerRegular,
		Player:  &model.Player{Password: "secret"},
	}
	p2 := &model.Entity{
		ID:      20002,
		Kind:    model.KindPlayer,
		Subkind: model.SubPlayerRegular,
		Player:  &model.Player{},
	}
	_ = w.Add(prov)
	_ = w.Add(p1)
	_ = w.Add(p2)

	u1, err := w.NewChar(model.SubNone, 0, prov.ID, 100, p1.ID, model.LoyOath, 2, "Alice")
	if err != nil {
		t.Fatalf("NewChar u1: %v", err)
	}
	u2, err := w.NewChar(model.SubNone, 0, prov.ID, 100, p2.ID, model.LoyOath, 2, "Bob")
	if err != nil {
		t.Fatalf("NewChar u2: %v", err)
	}

	// Wrong password fails.
	bad := "begin " + p1.ID.Code() + " wrong\nunit " + u1.ID.Code() + "\nmove n\nend\n"
	if _, err := EatOrders(w, strings.NewReader(bad)); err == nil {
		t.Fatalf("expected error on wrong password")
	}

	// Valid submission with an invalid foreign unit warning.
	input := strings.Join([]string{
		"Subject: Olympia Orders",
		"begin " + p1.ID.Code() + " secret",
		"unit " + u1.ID.Code(),
		"  study 1000 # combat",
		"  n",
		"unit " + u2.ID.Code(), // belongs to p2
		"  move s",
		"end",
	}, "\n")

	res, err := EatOrders(w, strings.NewReader(input))
	if err != nil {
		t.Fatalf("EatOrders: %v", err)
	}
	if res.PlayerID != p1.ID || res.OrdersQueued != 2 {
		t.Fatalf("unexpected EatResult: %+v", res)
	}
	if len(res.Warnings) == 0 {
		t.Fatalf("expected warning for foreign unit")
	}
	got := UnitOrders(w, p1.ID, u1.ID)
	want := []string{"study 1000", "n"}
	if !slices.Equal(got, want) {
		t.Fatalf("UnitOrders = %v, want %v", got, want)
	}

	// QueueStop prepends stop once.
	if err := QueueStop(w, p1.ID, u1.ID); err != nil {
		t.Fatalf("QueueStop: %v", err)
	}
	if !HasStopOrder(w, p1.ID, u1.ID) {
		t.Fatalf("expected HasStopOrder=true")
	}
	top, ok := PopOrder(w, p1.ID, u1.ID)
	if !ok || top != "stop" {
		t.Fatalf("PopOrder = %q (%v), want stop", top, ok)
	}

	// Verify queued orders survive JSON store save/reload round-trip.
	dir := t.TempDir()
	if err := store.Save(dir, w); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	reloaded, err := store.Load(dir)
	if err != nil {
		t.Fatalf("store.Load: %v", err)
	}
	if gotAfter := UnitOrders(reloaded, p1.ID, u1.ID); !slices.Equal(gotAfter, want) {
		t.Fatalf("reloaded UnitOrders = %v, want %v", gotAfter, want)
	}
}

// TestEatOrdersWarnsBadWait reports a malformed WAIT at submission and still
// queues it, as olympia/eat.c:do_eat_command does with "Bad WAIT: %s"
// (Refs #67).
func TestEatOrdersWarnsBadWait(t *testing.T) {
	w := world.New(1, 2)
	prov := &model.Entity{ID: 10000, Kind: model.KindLoc, Subkind: model.SubPlain, Loc: &model.Location{}}
	pl := &model.Entity{ID: 20001, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Player: &model.Player{}}
	_ = w.Add(prov)
	_ = w.Add(pl)
	u, err := w.NewChar(model.SubNone, 0, prov.ID, 100, pl.ID, model.LoyOath, 2, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	res, err := EatOrders(w, strings.NewReader(strings.Join([]string{
		"begin " + pl.ID.Code(),
		"unit " + u.ID.Code(),
		"wait fog",
		"wait bogus 3",
		"wait unit " + u.ID.Code() + " time",
		"wait time 3 not",
		"wait raining not flag go 0 month 2",
		"end",
	}, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Warnings, []string{
		"line 4: Bad WAIT: Unknown condition 'bogus'.",
		"line 5: Bad WAIT: Argument missing for 'time'.",
		"line 6: Bad WAIT: Must say what condition to wait for.",
	}) {
		t.Fatalf("warnings = %q", res.Warnings)
	}
	if got := UnitOrders(w, pl.ID, u.ID); len(got) != 5 {
		t.Fatalf("queued %q, want all five WAITs", got)
	}
}

// TestEatOrdersTextOfRefusedUnit reads a MESSAGE block as text even when its
// unit is refused, so a UNIT line inside it does not switch units.
// INTENT: olympia/eat.c returns before reading the text for a refused unit;
// #68 says text is never parsed as orders.
func TestEatOrdersTextOfRefusedUnit(t *testing.T) {
	w := world.New(1, 2)
	prov := &model.Entity{ID: 10000, Kind: model.KindLoc, Subkind: model.SubPlain, Loc: &model.Location{}}
	p1 := &model.Entity{ID: 20001, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Player: &model.Player{}}
	p2 := &model.Entity{ID: 20002, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Player: &model.Player{}}
	_ = w.Add(prov)
	_ = w.Add(p1)
	_ = w.Add(p2)
	mine, err := w.NewChar(model.SubNone, 0, prov.ID, 100, p1.ID, model.LoyOath, 2, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := w.NewChar(model.SubNone, 0, prov.ID, 100, p2.ID, model.LoyOath, 2, "Bob")
	if err != nil {
		t.Fatal(err)
	}
	res, err := EatOrders(w, strings.NewReader(strings.Join([]string{
		"begin " + p1.ID.Code(),
		"unit " + theirs.ID.Code(),
		"message 1 " + mine.ID.Code(),
		"unit " + mine.ID.Code(),
		"move n",
		"end",
	}, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if got := UnitOrders(w, p1.ID, mine.ID); len(got) != 0 {
		t.Fatalf("Alice's orders %q: the text line switched units", got)
	}
	// The UNIT line is text, so nothing warns about it; MOVE N has no unit.
	if len(res.Warnings) != 3 || !strings.Contains(res.Warnings[0], "does not belong") ||
		!strings.HasPrefix(res.Warnings[1], "line 3:") || !strings.HasPrefix(res.Warnings[2], "line 5:") {
		t.Fatalf("warnings = %q", res.Warnings)
	}
}
