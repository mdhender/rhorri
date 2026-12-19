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
	"rhorri/internal/report"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

type formWorld struct {
	sc                         *Scenario
	alpha, beta                *model.Entity
	founder, second, wanderer  *model.Entity
	hermit, pauper, latecomer  *model.Entity
	alphaUnformed, betaUnformd []id.EntityID
}

// buildFormScenario gives Alpha (2 NP) nobles in a city, a province and a
// tower inside the city, and Beta (1 NP) two nobles in the city.
func buildFormScenario(t *testing.T) *formWorld {
	t.Helper()
	sc := NewScenario(t, 64, 8)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Drassa", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Spire", city.ID)
	fw := &formWorld{sc: sc}
	fw.alpha = sc.AddPlayer(500, "Alpha", 2)
	fw.beta = sc.AddPlayer(501, "Beta", 1)
	fw.founder = sc.AddNoble(5000, fw.alpha.ID, city.ID, "Founder")
	fw.founder.Char.Behind = 3
	fw.second = sc.AddNoble(5001, fw.alpha.ID, city.ID, "Second")
	fw.wanderer = sc.AddNoble(5002, fw.alpha.ID, prov.ID, "Wanderer")
	fw.hermit = sc.AddNoble(5003, fw.alpha.ID, tower.ID, "Hermit")
	fw.pauper = sc.AddNoble(5100, fw.beta.ID, city.ID, "Pauper")
	fw.latecomer = sc.AddNoble(5101, fw.beta.ID, city.ID, "Latecomer")
	for _, pl := range []*model.Entity{fw.alpha, fw.beta} {
		if err := sc.World.AddUnformed(pl.ID); err != nil {
			t.Fatal(err)
		}
	}
	fw.alphaUnformed = slices.Clone(fw.alpha.Player.Unformed)
	fw.betaUnformd = slices.Clone(fw.beta.Player.Unformed)
	return fw
}

func formEvents(w *world.World, who id.EntityID, code string) []model.Event {
	var out []model.Event
	for _, ev := range w.Events {
		if ev.Actor == who && ev.Code == code {
			out = append(out, ev)
		}
	}
	return out
}

// TestFormNobles exercises FORM through submitted orders (olympia/c1.c:v_form,
// d_form, form_new_noble; r.texi "form"): a seven-day formation with a chosen
// unformed ID and same-turn orders for the new noble, a duplicate ID, a
// foreign ID, refusals outside a city and without Noble Points, and a FORM
// interrupted across a turn boundary, with a reload at that boundary giving
// the same store as an uninterrupted run (Refs #64).
func TestFormNobles(t *testing.T) {
	run := func(t *testing.T, reload bool) (*formWorld, *Scenario) {
		fw := buildFormScenario(t)
		sc := fw.sc
		u0, u1 := fw.alphaUnformed[0], fw.alphaUnformed[1]
		sc.SubmitOrders(fmt.Sprintf(
			"begin %s\nunit %s\nform %s \"Feasel the Wicked\"\nunit %s\nform %s \"Copycat\"\nunit %s\nform 0\nunit %s\nform 0\nunit %s\nrecruit 2\nend\n",
			fw.alpha.ID, fw.founder.ID, u0, fw.second.ID, u0, fw.wanderer.ID, fw.hermit.ID, u0))
		sc.SubmitOrders(fmt.Sprintf(
			"begin %s\nunit %s\nform %s Thief the Bold\nunit %s\nform 0\nend\n",
			fw.beta.ID, fw.pauper.ID, u1, fw.latecomer.ID))
		sc.RunTurn()

		// Turn 2: Second starts FORM on day 26 and is still forming at the
		// month's end; Beta has no NP left.
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwait time 25\nform 0 \"Late\"\nend\n", fw.alpha.ID, fw.second.ID))
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nform 0\nend\n", fw.beta.ID, fw.pauper.ID))
		sc.RunTurn()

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
		sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nstop\nend\n", fw.alpha.ID, fw.second.ID))
		sc.RunTurn()
		return fw, sc
	}

	fw, sc := run(t, false)
	w := sc.World
	u0, u1 := fw.alphaUnformed[0], fw.alphaUnformed[1]

	// Founder formed the chosen ID on day 7: an Alpha noble stacked beneath
	// it, contract-500, which ran its own orders the same turn.
	noble, ok := w.Get(u0)
	if !ok || noble.Kind != model.KindChar || noble.Name != "Feasel the Wicked" {
		t.Fatalf("u0 = %+v, want a char named Feasel the Wicked", noble)
	}
	if noble.Char.Behind != 3 {
		t.Fatalf("u0 behind = %d, want Founder's 3 (form_new_noble copies it)", noble.Char.Behind)
	}
	if w.Player(u0) != fw.alpha.ID || !slices.Contains(fw.alpha.Player.Units, u0) {
		t.Fatalf("u0 belongs to %s, want Alpha", w.Player(u0))
	}
	if w.StackParent(u0) != fw.founder.ID || w.Subloc(u0) != fw.founder.Where {
		t.Fatalf("u0 stack parent %s in %s, want beneath Founder", w.StackParent(u0), w.Subloc(u0))
	}
	// Contract-500, spared decay as a fresh hire in turn 1, less 100 in each
	// of turns 2 and 3 (day.c:loyalty_decay).
	if noble.Char.LoyaltyKind != model.LoyContract || noble.Char.LoyaltyRate != 300 || noble.Char.Health != 100 {
		t.Fatalf("u0 loyalty %s-%d health %d, want contract-300 health 100",
			noble.Char.LoyaltyKind, noble.Char.LoyaltyRate, noble.Char.Health)
	}
	if evs := formEvents(w, fw.founder.ID, "form"); len(evs) != 1 || evs[0].Turn != 1 || evs[0].Day != 7 {
		t.Fatalf("Founder form events = %+v, want one on turn 1 day 7", evs)
	}
	// r.texi "form": orders for the new unit run as soon as it exists.
	if evs := formEvents(w, u0, "recruit"); len(evs) != 1 || evs[0].Turn != 1 {
		t.Fatalf("new noble recruit events = %+v, want one in turn 1", evs)
	}

	// Second named the same ID after Founder took it.
	if len(formEvents(w, fw.second.ID, "form_already")) != 1 || len(formEvents(w, fw.second.ID, "form")) != 0 {
		t.Fatal("Second should be refused the ID Founder already formed")
	}
	// Outside a city, including a tower inside one, FORM is refused.
	for _, who := range []*model.Entity{fw.wanderer, fw.hermit} {
		if len(formEvents(w, who.ID, "form_not_city")) != 1 {
			t.Fatalf("%s: want form_not_city", who.Name)
		}
	}

	// Pauper named Alpha's ID: Beta's own first ID is used instead, and
	// Alpha's stays unformed and reserved for Alpha.
	if len(formEvents(w, fw.pauper.ID, "form_invalid_id")) != 1 {
		t.Fatal("Pauper should be told Alpha's ID is not valid")
	}
	// An unquoted name keeps only its first word: doc/r.texi "name" says a
	// name "must be enclosed in quotes or it will not be recognized", and
	// c1.c:v_form names the noble from parse[2] alone.
	if thief, ok := w.Get(fw.betaUnformd[0]); !ok || thief.Kind != model.KindChar || w.Player(thief.ID) != fw.beta.ID || thief.Name != "Thief" {
		t.Fatalf("Beta's first unformed ID = %+v, want Beta's noble Thief", thief)
	}
	if e, ok := w.Get(u1); !ok || e.Kind != model.KindUnform || !slices.Contains(fw.alpha.Player.Unformed, u1) {
		t.Fatalf("Alpha's %s was taken by Beta", u1)
	}
	// Latecomer finished second with Beta's only NP already spent; in turn 2
	// Pauper is refused at the start.
	if evs := formEvents(w, fw.latecomer.ID, "form_needs_np"); len(evs) != 1 || evs[0].Day != 7 {
		t.Fatalf("Latecomer needs-NP events = %+v, want one on day 7", evs)
	}
	if evs := formEvents(w, fw.pauper.ID, "form_needs_np"); len(evs) != 1 || evs[0].Turn != 2 || evs[0].Day != 1 {
		t.Fatalf("Pauper needs-NP events = %+v, want one on turn 2 day 1", evs)
	}

	// The interrupted FORM spent nothing and formed nobody.
	if len(formEvents(w, fw.second.ID, "order_stop")) != 1 || len(formEvents(w, fw.second.ID, "form")) != 0 {
		t.Fatal("Second's turn-2 FORM should be interrupted in turn 3")
	}
	if fw.alpha.Player.NoblePoints != 1 || fw.beta.Player.NoblePoints != 0 {
		t.Fatalf("NP = %d, %d; want 1, 0", fw.alpha.Player.NoblePoints, fw.beta.Player.NoblePoints)
	}
	if len(fw.alpha.Player.Units) != 5 || len(fw.beta.Player.Units) != 3 {
		t.Fatalf("units = %d, %d; want 5, 3", len(fw.alpha.Player.Units), len(fw.beta.Player.Units))
	}

	// Month-end keeps five reserved IDs; used ones are gone, the rest kept in order.
	for _, pl := range []*model.Entity{fw.alpha, fw.beta} {
		if len(pl.Player.Unformed) != world.MaxUnformed {
			t.Fatalf("%s unformed = %v, want %d", pl.Name, pl.Player.Unformed, world.MaxUnformed)
		}
	}
	if !slices.Equal(fw.alpha.Player.Unformed[:4], fw.alphaUnformed[1:]) {
		t.Fatalf("Alpha unformed = %v, want %v first", fw.alpha.Player.Unformed, fw.alphaUnformed[1:])
	}
	rep, err := report.RenderPlayerReport(w, fw.alpha.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	codes := make([]string, len(fw.alpha.Player.Unformed))
	for i, u := range fw.alpha.Player.Unformed {
		codes[i] = u.Code()
	}
	if want := "The next five nobles formed will be: " + strings.Join(codes, " "); !strings.Contains(rep, want) {
		t.Fatalf("report lacks %q:\n%s", want, rep)
	}

	// Save and reload while Second's FORM is running gives the same store.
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
			t.Fatalf("%s differs after reload mid-FORM", e.Name())
		}
	}
}

// INTENT: doc/r.texi "form" requires the noble to be directly in a city
// at completion too (#87), unlike olympia/c1.c:d_form.
func TestFormCarriedOutOfCity(t *testing.T) {
	fw := buildFormScenario(t)
	w := fw.sc.World
	if err := w.JoinStack(fw.second.ID, fw.founder.ID); err != nil {
		t.Fatal(err)
	}
	fw.sc.SubmitOrders(`begin 500
unit 5000
wait time 2
move out
unit 5001
form 0 "Heir"
end
`).RunTurn()
	if got := w.Subloc(fw.second.ID); got != 10000 {
		t.Fatalf("former in %s, want the plain", got)
	}
	if ev := formEvents(w, fw.second.ID, "form_not_city"); len(ev) != 1 || ev[0].Day != 7 {
		t.Fatalf("want day-7 refusal, got %v", ev)
	}
	if p := fw.alpha.Player; p.NoblePoints != 2 || !slices.Equal(p.Unformed, fw.alphaUnformed) {
		t.Fatalf("refused FORM changed NP or reserve: %d, %v", p.NoblePoints, p.Unformed)
	}
}

// TestFormSixthNobleRefused forms six nobles in one turn with NP for all of
// them: only the five reserved IDs can be used, so the sixth FORM is refused
// without spending a Noble Point, and the reserve is refilled to five at the
// month's end (doc/r.texi "form": "More than five units may not be formed in
// a turn"; olympia/day.c:add_unformed_sup).
func TestFormSixthNobleRefused(t *testing.T) {
	sc := NewScenario(t, 64, 9)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Drassa", prov.ID)
	pl := sc.AddPlayer(500, "Alpha", 6)
	if err := sc.World.AddUnformed(pl.ID); err != nil {
		t.Fatal(err)
	}
	reserved := slices.Clone(pl.Player.Unformed)
	var b strings.Builder
	fmt.Fprintf(&b, "begin %s\n", pl.ID)
	var formers []id.EntityID
	for i := range 6 {
		n := sc.AddNoble(id.EntityID(5000+i), pl.ID, city.ID, fmt.Sprintf("F%d", i))
		formers = append(formers, n.ID)
		fmt.Fprintf(&b, "unit %s\nform 0\n", n.ID)
	}
	b.WriteString("end\n")
	sc.SubmitOrders(b.String())
	sc.RunTurn()
	w := sc.World

	for _, u := range reserved {
		if e, ok := w.Get(u); !ok || e.Kind != model.KindChar || w.Player(u) != pl.ID {
			t.Fatalf("reserved %s not formed for Alpha", u)
		}
	}
	if got := formEvents(w, formers[5], "form_none"); len(got) != 1 {
		t.Fatalf("sixth former events %+v, want one form_none", got)
	}
	if pl.Player.NoblePoints != 1 {
		t.Fatalf("NP = %d, want 6 - 5 = 1", pl.Player.NoblePoints)
	}
	if len(pl.Player.Unformed) != world.MaxUnformed || slices.ContainsFunc(pl.Player.Unformed, func(u id.EntityID) bool { return slices.Contains(reserved, u) }) {
		t.Fatalf("reserve after the month = %v, want %d fresh IDs", pl.Player.Unformed, world.MaxUnformed)
	}
	if diags := world.Check(w); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
}
