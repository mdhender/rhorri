// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
)

// Requirements joined by "or" are satisfied by the first alternative the
// noble has, and the last entry of the group decides whether it is used up
// (olympia/use.c:meets_requirements, consume_requirements).
func TestRequirementAlternatives(t *testing.T) {
	sc := simtest.New(t, 1, 2, Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "P", 0)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "N")
	const sk = id.EntityID(9100)
	if err := sc.World.Add(&model.Entity{ID: sk, Kind: model.KindSkill, Name: "Test", Skill: &model.Skill{
		RequiredSkill: 1100,
		Req: []model.SkillReq{
			{Item: 77, Qty: 2, Consume: model.ReqOr},
			{Item: 78, Qty: 3, Consume: model.ReqYes},
			{Item: 11, Qty: 5, Consume: model.ReqNo},
		},
	}}); err != nil {
		t.Fatal(err)
	}

	sc.Give(n.ID, 78, 3).Give(n.ID, 11, 5)
	if !meetsRequirements(sc.Engine, n.ID, sk) {
		t.Fatalf("stone should satisfy the wood-or-stone requirement")
	}
	consumeRequirements(sc.Engine, n.ID, sk)
	if sc.World.HasItem(n.ID, 78) != 0 || sc.World.HasItem(n.ID, 11) != 5 {
		t.Fatalf("stone should be used up and workers kept")
	}

	sc.Give(n.ID, 77, 5).Give(n.ID, 78, 3)
	consumeRequirements(sc.Engine, n.ID, sk)
	if sc.World.HasItem(n.ID, 77) != 3 || sc.World.HasItem(n.ID, 78) != 3 {
		t.Fatalf("wood comes first among the alternatives: wood=%d stone=%d",
			sc.World.HasItem(n.ID, 77), sc.World.HasItem(n.ID, 78))
	}

	sc.World.SubItem(n.ID, 11, 1)
	if meetsRequirements(sc.Engine, n.ID, sk) {
		t.Fatalf("four workers should not meet a five-worker requirement")
	}
}

// Magic may not be used in a safe haven, at any depth inside one
// (olympia/use.c:v_use, olympia/loc.c:in_safe_now).
func TestUseMagicInSafeHaven(t *testing.T) {
	const spell = id.EntityID(2801)
	prev, had := useTable[spell]
	useTable[spell] = useEntry{start: func(ctx *sim.Context) (int, bool) { return 0, true }}
	t.Cleanup(func() {
		if had {
			useTable[spell] = prev
		} else {
			delete(useTable, spell)
		}
	})

	sc := simtest.New(t, 1, 2, Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	haven := sc.AddSubloc(20000, model.SubCity, "Haven", prov.ID)
	haven.Subloc.Safe = true
	inn := sc.AddSubloc(20001, model.SubInn, "Inn", haven.ID)
	pl := sc.AddPlayer(500, "P", 0)
	inside := sc.AddNoble(5000, pl.ID, inn.ID, "Inside")
	outside := sc.AddNoble(5001, pl.ID, prov.ID, "Outside")
	for _, n := range []id.EntityID{inside.ID, outside.ID} {
		sc.Teach(n, 2800).Teach(n, spell)
	}
	sc.SubmitOrders("begin " + pl.ID.String() + "\nunit " + inside.ID.String() + "\nuse 2801\nunit " +
		outside.ID.String() + "\nuse 2801\nend\n")
	sc.RunTurn()

	refused := map[id.EntityID]bool{}
	for _, ev := range sc.World.Events {
		if ev.Code == "use_safe_haven" {
			refused[ev.Actor] = true
		}
	}
	if !refused[inside.ID] || refused[outside.ID] {
		t.Fatalf("safe haven refusals = %v, want only %s", refused, inside.ID)
	}
	if outside.Char.Skills[1].Experience != 1 {
		t.Fatalf("the spell cast outside should earn experience")
	}
}

// A follower uses skills of his god's strength school a day faster and of
// its weakness school two days slower (olympia/use.c:religion_use_speedup).
//
// INTENT: religion_use_speedup adds the weakness penalty to uses of length
// -1 (until done) or 0 (instant); those are left alone.
func TestUseSpeedupsForFollowers(t *testing.T) {
	sc := simtest.New(t, 1, 2, Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "P", 0)
	priest := sc.AddNoble(5000, pl.ID, prov.ID, "Priest of Eres")
	sc.Teach(priest.ID, 2000) // Eres: strength Shipcraft, weakness Mining
	follower := sc.AddNoble(5001, pl.ID, prov.ID, "Follower")
	follower.Char.Religion = &model.CharReligion{Priest: priest.ID}
	ctx := &sim.Context{Engine: sc.Engine, World: sc.World, Who: follower.ID}

	for _, tc := range []struct {
		sk         id.EntityID
		wait, want int
	}{
		{1005, 7, 6},   // shipcraft: strength
		{1005, 3, 3},   // too short to speed up
		{1701, 7, 9},   // mining: weakness
		{1701, -1, -1}, // until done
		{1701, 0, 0},   // instant
		{1105, 7, 7},   // combat: neither
	} {
		if got := useSpeedups(ctx, tc.sk, tc.wait, ExpNovice); got != tc.want {
			t.Errorf("useSpeedups(%s, %d) = %d, want %d", tc.sk, tc.wait, got, tc.want)
		}
	}
	// Experience: an adept (level 3) saves two days on a 14-day use, one on a
	// 10-day use, and one on a 7-day use.
	nonFollower := &sim.Context{Engine: sc.Engine, World: sc.World, Who: priest.ID}
	for wait, want := range map[int]int{14: 12, 10: 9, 7: 6, 6: 6} {
		if got := useSpeedups(nonFollower, 1105, wait, ExpTeacher); got != want {
			t.Errorf("adept speedup of %d days = %d, want %d", wait, got, want)
		}
	}
}

// A noble who learns his first religion skill becomes a priest: he leaves
// his god, forgets magic and his god's weakness skill, and learns its
// strength skill and Basic Religion (olympia/use.c:learn_skill).
func TestLearnFirstReligionSkill(t *testing.T) {
	sc := simtest.New(t, 1, 2, Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "P", 0)
	old := sc.AddNoble(5000, pl.ID, prov.ID, "Old priest")
	sc.Teach(old.ID, 2100)
	n := sc.AddNoble(5001, pl.ID, prov.ID, "Convert")
	sc.Teach(n.ID, 2800).Teach(n.ID, 2801).Teach(n.ID, 1700).Teach(n.ID, 1701)
	n.Char.Magic = &model.CharMagic{MaxAura: 4, CurAura: 3, Magician: true}
	n.Char.Religion = &model.CharReligion{Priest: old.ID}
	old.Char.Religion = &model.CharReligion{Followers: []id.EntityID{n.ID}}

	if !learnSkill(sc.Engine, n.ID, 2000) {
		t.Fatalf("learnSkill failed")
	}
	for sk, want := range map[id.EntityID]model.SkillKnow{
		2000: model.SkillKnown, 1000: model.SkillKnown, 3500: model.SkillKnown,
		2800: model.SkillDont, 2801: model.SkillDont, 1700: model.SkillDont, 1701: model.SkillDont,
	} {
		if got := sc.World.HasSkill(n.ID, sk); got != want {
			t.Errorf("skill %s = %s, want %s", sk, got, want)
		}
	}
	if n.Char.Magic.MaxAura != 0 || n.Char.Magic.CurAura != 0 {
		t.Errorf("aura = %d/%d, want 0/0", n.Char.Magic.CurAura, n.Char.Magic.MaxAura)
	}
	if n.Char.Religion.Priest != id.Zero || len(old.Char.Religion.Followers) != 0 {
		t.Errorf("convert should have left his old priest")
	}
	if priestOf(sc.Engine, n.ID) != 2000 {
		t.Errorf("priestOf = %s, want 2000", priestOf(sc.Engine, n.ID))
	}
	// A new priest receives enough piety to dedicate a temple
	// (olympia/use.c:learn_skill, doc/r.texi "Piety").
	if n.Char.Religion.Piety != 5 {
		t.Errorf("new priest piety = %d, want 5", n.Char.Religion.Piety)
	}
}
