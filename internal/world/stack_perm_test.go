// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"slices"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

func setupStackWorld(t *testing.T) (*World, id.EntityID, id.EntityID, id.EntityID, id.EntityID, id.EntityID) {
	t.Helper()
	w := New(1, 2)

	prov := &model.Entity{ID: 10000, Kind: model.KindLoc, Subkind: model.SubPlain, Name: "Plain", Loc: &model.Location{}}
	nat1 := &model.Entity{ID: 11, Kind: model.KindNation, Name: "Mandoria", Nation: &model.Nation{Name: "Mandoria"}}
	nat2 := &model.Entity{ID: 12, Kind: model.KindNation, Name: "Imperia", Nation: &model.Nation{Name: "Imperia"}}
	p1 := &model.Entity{ID: 20001, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Name: "Player 1", Player: &model.Player{Nation: nat1.ID}}
	p2 := &model.Entity{ID: 20002, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Name: "Player 2", Player: &model.Player{Nation: nat2.ID}}
	for _, e := range []*model.Entity{prov, nat1, nat2, p1, p2} {
		if err := w.Add(e); err != nil {
			t.Fatalf("add %s: %v", e.ID, err)
		}
	}

	c1, err := w.NewChar(model.SubNone, 0, prov.ID, 100, p1.ID, model.LoyOath, 2, "Alice")
	if err != nil {
		t.Fatalf("new char c1: %v", err)
	}
	c2, err := w.NewChar(model.SubNone, 0, prov.ID, 100, p1.ID, model.LoyContract, 250, "Bob")
	if err != nil {
		t.Fatalf("new char c2: %v", err)
	}
	c3, err := w.NewChar(model.SubNone, 0, prov.ID, 100, p2.ID, model.LoyOath, 1, "Carol")
	if err != nil {
		t.Fatalf("new char c3: %v", err)
	}
	return w, prov.ID, p1.ID, c1.ID, c2.ID, c3.ID
}

func TestStackJoinUnstackExtractPromote(t *testing.T) {
	w, prov, _, c1, c2, c3 := setupStackWorld(t)

	if err := w.JoinStack(c2, c1); err != nil {
		t.Fatalf("JoinStack c2->c1: %v", err)
	}
	if err := w.JoinStack(c3, c2); err != nil {
		t.Fatalf("JoinStack c3->c2: %v", err)
	}

	if got := w.StackParent(c2); got != c1 {
		t.Fatalf("StackParent(c2) = %s, want %s", got, c1)
	}
	if got := w.StackLeader(c3); got != c1 {
		t.Fatalf("StackLeader(c3) = %s, want %s", got, c1)
	}
	if !w.StackedBeneath(c1, c3) {
		t.Fatalf("expected c3 stacked beneath c1")
	}
	if got := w.StackMembers(c1); !slices.Equal(got, []id.EntityID{c1, c2, c3}) {
		t.Fatalf("StackMembers(c1) = %v, want [%s %s %s]", got, c1, c2, c3)
	}
	if err := w.JoinStack(c1, c3); err == nil {
		t.Fatalf("expected cycle error stacking c1 beneath c3")
	}

	// Extract middle unit c2: c3 should take c2's place under c1.
	if err := w.ExtractStackedUnit(c2); err != nil {
		t.Fatalf("ExtractStackedUnit(c2): %v", err)
	}
	if got := w.StackParent(c2); got != id.Zero {
		t.Fatalf("c2 should be unstacked, parent=%s", got)
	}
	if got := w.StackParent(c3); got != c1 {
		t.Fatalf("c3 should now be stacked under c1, got %s", got)
	}
	if got := w.Subloc(c2); got != prov {
		t.Fatalf("c2 subloc = %s, want %s", got, prov)
	}

	// Promote c2 ahead of c1 in prov.
	if err := w.PromoteStack(c2, c1); err != nil {
		t.Fatalf("PromoteStack(c2, c1): %v", err)
	}
	if got := w.BuildingOwner(prov); got != c2 {
		t.Fatalf("BuildingOwner(prov) = %s, want %s", got, c2)
	}

	// Non-prisoner joins ahead of prisoner.
	e3, _ := w.Get(c3)
	e3.Char.Prisoner = true
	if err := w.JoinStack(c2, c1); err != nil {
		t.Fatalf("JoinStack c2->c1 with prisoner: %v", err)
	}
	e1, _ := w.Get(c1)
	if len(e1.Here) != 2 || e1.Here[0] != c2 || e1.Here[1] != c3 {
		t.Fatalf("expected non-prisoner c2 ahead of prisoner c3, got %v", e1.Here)
	}
}

func TestAdmitAndAttitudes(t *testing.T) {
	w, _, p1, c1, _, c3 := setupStackWorld(t)

	// Same player always admitted.
	if !w.WillAdmit(c1, c1, c1) {
		t.Fatalf("expected self admission")
	}
	// Other player denied by default.
	if w.WillAdmit(c1, c3, c1) {
		t.Fatalf("expected default deny for c3")
	}

	// Admit c3's nation.
	adm, err := w.EnsureAdmit(p1, c1)
	if err != nil {
		t.Fatalf("EnsureAdmit: %v", err)
	}
	nat := w.FindNation("imp")
	if nat != 12 {
		t.Fatalf("FindNation(imp) = %s, want 12", nat)
	}
	adm.List = append(adm.List, nat)
	if !w.WillAdmit(c1, c3, c1) {
		t.Fatalf("expected nation admission for c3")
	}

	// Sense=true flips to allow-all-except-list.
	adm.Sense = true
	if w.WillAdmit(c1, c3, c1) {
		t.Fatalf("expected sense=true exclusion for c3's nation")
	}

	// Attitudes: hostile overrides defend, neutral suppresses default same-player defend.
	if err := w.SetAttitude(c1, nat, model.AttHostile); err != nil {
		t.Fatalf("SetAttitude hostile: %v", err)
	}
	if !w.IsHostile(c1, c3) {
		t.Fatalf("expected c1 hostile to c3 via nation")
	}
	if w.IsDefend(c1, c3) {
		t.Fatalf("hostile target should not be defended")
	}

	if err := w.SetAttitude(c1, nat, model.AttDefend); err != nil {
		t.Fatalf("SetAttitude defend: %v", err)
	}
	if !w.IsDefend(c1, c3) {
		t.Fatalf("expected c1 defend c3 via nation")
	}
	w.ClearAttitude(c1, model.AttDefend)
	if w.IsDefend(c1, c3) {
		t.Fatalf("expected defend cleared")
	}
}

func TestWeightsSkillsEffects(t *testing.T) {
	w, _, _, c1, _, _ := setupStackWorld(t)

	// Add riding horse item (weight 1000, land_cap 1000, ride_cap 1000) and gold (weight 0) and stone (weight 50).
	horse := &model.Entity{ID: 52, Kind: model.KindItem, Name: "riding horse", Item: &model.Item{Weight: 1000, LandCap: 1000, RideCap: 1000, Animal: true}}
	stone := &model.Entity{ID: 78, Kind: model.KindItem, Name: "stone", Item: &model.Item{Weight: 50}}
	_ = w.Add(horse)
	_ = w.Add(stone)

	// Noble alone: base weight 100, land cap 100, land weight 0 -> can walk, cannot ride.
	if !w.CanWalk(c1) || w.CanRide(c1) {
		t.Fatalf("noble alone: CanWalk=%v CanRide=%v", w.CanWalk(c1), w.CanRide(c1))
	}
	// Add 3 stone (150 weight > 100 land cap) -> overloaded.
	_ = w.AddItem(c1, stone.ID, 3)
	if w.CanWalk(c1) {
		t.Fatalf("expected overloaded with 3 stone")
	}
	// Add 1 riding horse -> land_cap 1100, ride_cap 1000, ride_weight 250 -> can walk and ride.
	_ = w.AddItem(c1, horse.ID, 1)
	if !w.CanWalk(c1) || !w.CanRide(c1) {
		t.Fatalf("with horse: CanWalk=%v CanRide=%v", w.CanWalk(c1), w.CanRide(c1))
	}

	// Skills & effects.
	if err := w.SetSkill(c1, 1000, model.SkillLearning, 7); err != nil {
		t.Fatalf("SetSkill: %v", err)
	}
	if got := w.HasSkill(c1, 1000); got != model.SkillLearning {
		t.Fatalf("HasSkill = %v, want learning", got)
	}
	_ = w.AddEffect(c1, model.Effect{Type: model.EffectFastMove, Days: 2, Data: 1})
	if w.GetEffect(c1, model.EffectFastMove, 0) != 1 {
		t.Fatalf("expected active fast move effect")
	}
	w.TickEffects(nil)
	if w.GetEffect(c1, model.EffectFastMove, 0) != 1 {
		t.Fatalf("effect should still be active after 1 tick")
	}
	w.TickEffects(nil)
	if w.GetEffect(c1, model.EffectFastMove, 0) != 0 {
		t.Fatalf("effect should expire after 2 ticks")
	}
}

// Effects stack and are removed the way olympia/effect.c does it: add_effect
// appends, get_all_effects sums, delete_effect removes the newest match, and
// update_effects runs type-specific tickers before the countdown.
func TestEffectsStackDeleteAndTick(t *testing.T) {
	w, _, _, c1, _, _ := setupStackWorld(t)
	add := func(ef model.Effect) {
		t.Helper()
		if err := w.AddEffect(c1, ef); err != nil {
			t.Fatalf("AddEffect: %v", err)
		}
	}
	add(model.Effect{Type: model.EffectFastMove, Days: 3, Data: 1})
	add(model.Effect{Type: model.EffectFastMove, Days: 1, Data: 2})
	add(model.Effect{Type: model.EffectImproveProduction, Subtype: 77, Days: -1, Data: 5})
	add(model.Effect{Type: model.EffectImproveProduction, Subtype: 78, Days: 10, Data: 7})

	if got := w.GetEffect(c1, model.EffectFastMove, 0); got != 1 {
		t.Fatalf("GetEffect = %d, want 1 (first added)", got)
	}
	if got := w.GetAllEffects(c1, model.EffectFastMove, 0); got != 3 {
		t.Fatalf("GetAllEffects = %d, want 3", got)
	}
	if got := w.GetAllEffects(c1, model.EffectImproveProduction, 78); got != 7 {
		t.Fatalf("GetAllEffects subtype 78 = %d, want 7", got)
	}

	// The 1-day fast move expires on the first tick; the permanent one stays.
	ticked := 0
	w.TickEffects(map[model.EffectType]EffectTicker{
		model.EffectImproveProduction: func(owner id.EntityID, ef *model.Effect) EffectTick {
			ticked++
			if ef.Subtype == 78 {
				return EffectExpire
			}
			return EffectCountdown
		},
	})
	if ticked != 2 {
		t.Fatalf("ticker ran %d times, want 2", ticked)
	}
	if got := w.GetAllEffects(c1, model.EffectFastMove, 0); got != 1 {
		t.Fatalf("after tick GetAllEffects = %d, want 1", got)
	}
	if got := w.GetEffect(c1, model.EffectImproveProduction, 78); got != 0 {
		t.Fatalf("expired ticker effect still present: %d", got)
	}
	if got := w.GetEffect(c1, model.EffectImproveProduction, 77); got != 5 {
		t.Fatalf("permanent effect = %d, want 5", got)
	}

	add(model.Effect{Type: model.EffectFastMove, Days: 5, Data: 4})
	w.DeleteEffect(c1, model.EffectFastMove, 0)
	if got := w.GetAllEffects(c1, model.EffectFastMove, 0); got != 1 {
		t.Fatalf("DeleteEffect should remove the newest match, sum = %d, want 1", got)
	}
	w.DeleteAllEffects(c1, model.EffectFastMove, 0)
	w.DeleteAllEffects(c1, model.EffectImproveProduction, 0)
	if e, _ := w.Get(c1); e.Effects != nil {
		t.Fatalf("effects left after DeleteAllEffects: %+v", e.Effects)
	}
}

func TestPrisonersDesertionAndCheckInvariants(t *testing.T) {
	w, prov, p1, c1, c2, c3 := setupStackWorld(t)

	// Add DesertedPlayer and a region so Check(w) validates the entire world.
	reg := &model.Entity{ID: 50000, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Testland"}
	dp := &model.Entity{ID: w.System.DesertedPlayer, Kind: model.KindPlayer, Subkind: model.SubPlayerNPC, Name: "Deserted", Player: &model.Player{}}
	gold := &model.Entity{ID: 1, Kind: model.KindItem, Name: "gold", Item: &model.Item{}}
	_ = w.Add(reg)
	_ = w.Add(dp)
	_ = w.Add(gold)
	_ = w.SetWhere(prov, reg.ID)
	_ = w.AddItem(c3, gold.ID, 75)

	// c1 captures c3: takes gold, marks prisoner, stacks beneath c1.
	if err := w.TakePrisoner(c1, c3); err != nil {
		t.Fatalf("TakePrisoner: %v", err)
	}
	if !w.HasPrisoner(c1, c3) {
		t.Fatalf("expected c1 to hold prisoner c3")
	}
	if w.HasItem(c1, gold.ID) != 75 || w.HasItem(c3, gold.ID) != 0 {
		t.Fatalf("expected gold transferred to captor: c1=%d c3=%d", w.HasItem(c1, gold.ID), w.HasItem(c3, gold.ID))
	}

	// MovePrisoner from c1 to c2.
	if err := w.MovePrisoner(c1, c2, c3); err != nil {
		t.Fatalf("MovePrisoner: %v", err)
	}
	if !w.HasPrisoner(c2, c3) || w.HasPrisoner(c1, c3) {
		t.Fatalf("expected c3 transferred to c2")
	}

	// GivePrisoner back to c1 (deterministic seed does not escape).
	escaped, err := w.GivePrisoner(c2, c1, c3)
	if err != nil {
		t.Fatalf("GivePrisoner: %v", err)
	}
	if !escaped && !w.HasPrisoner(c1, c3) {
		t.Fatalf("expected c3 held by c1 when not escaped")
	}

	// UnitDeserts moves c2 to DesertedPlayer and preserves OldLord.
	if err := w.UnitDeserts(c2, id.Zero, model.LoyUnsworn, 0); err != nil {
		t.Fatalf("UnitDeserts: %v", err)
	}
	if got := w.Player(c2); got != w.System.DesertedPlayer {
		t.Fatalf("c2 player = %s, want %s", got, w.System.DesertedPlayer)
	}
	e2, _ := w.Get(c2)
	if e2.Misc == nil || e2.Misc.OldLord != p1 {
		t.Fatalf("expected OldLord = %s, got %+v", p1, e2.Misc)
	}

	if diags := Check(w); len(diags) > 0 {
		t.Fatalf("world.Check failed with %d diagnostics: %v", len(diags), diags)
	}
}
