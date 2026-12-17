// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

func newScenarioSeed(t *testing.T, seed uint64) *simtest.Scenario {
	t.Helper()
	return simtest.New(t, seed, seed+1, skills.Register)
}

func setupDolPriest(t *testing.T, sc *simtest.Scenario, plID, locID id.EntityID, piety int) *model.Entity {
	t.Helper()
	p := sc.AddNoble(5000, plID, locID, "DolPriest")
	sc.Teach(p.ID, skills.SkillBasicReligion).
		Teach(p.ID, skills.SkillDol).
		Teach(p.ID, skills.SkillBirdSpy).
		Teach(p.ID, skills.SkillCaptureBeasts).
		Teach(p.ID, skills.SkillBreedBeasts)
	p.Char.Religion = &model.CharReligion{Piety: piety}
	// Give a Dol holy symbol.
	sym, err := sc.World.CreateUniqueItem(p.ID, model.SubHolySymbol, "holy symbol")
	if err != nil {
		t.Fatalf("create holy symbol: %v", err)
	}
	sym.Item.Magic = &model.ItemMagic{Religion: skills.SkillDol}
	// Give Dol's holy plant (from catalog).
	if def := sc.Engine.SkillDef(skills.SkillDol); def != nil && def.Religion != nil && def.Religion.Plant != id.Zero {
		sc.Give(p.ID, def.Religion.Plant, 5)
	}
	return p
}

// Bird spy [2231] spies on a sublocation in the same province or a neighboring
// location, charging 1 piety (not 2: INTENT olympia/beast.c:d_bird_spy vs
// doc/r.texi "Bird spy [2231]"), and refuses out-of-range targets or safe havens.
func TestBirdSpy(t *testing.T) {
	sc := newScenario(t)
	p1 := sc.AddProvince(10000, model.SubPlain, "Plains")
	p2 := sc.AddProvince(10001, model.SubForest, "East Forest")
	p3 := sc.AddProvince(10002, model.SubPlain, "Far Plain")
	sc.LinkProvinces(p1.ID, p2.ID, model.DirEast)
	sc.LinkProvinces(p2.ID, p3.ID, model.DirEast)

	sub := sc.AddSubloc(20000, model.SubCave, "Cave", p1.ID)
	pl := sc.AddPlayer(500, "Dol", 10)
	pl2 := sc.AddPlayer(501, "Others", 10)

	priest := setupDolPriest(t, sc, pl.ID, p1.ID, 5)
	visible := sc.AddNoble(5010, pl2.ID, p2.ID, "Scout")
	hidden := sc.AddNoble(5011, pl2.ID, p2.ID, "Sneak")
	hidden.Char.Magic = &model.CharMagic{HideSelf: true}
	_ = sc.AddNoble(5012, pl2.ID, sub.ID, "Caver")

	// Spy east by direction, spy cave in same province by ID, fail on distant p3.
	submit(sc, pl.ID, priest.ID,
		"use 2231 east",
		fmt.Sprintf("use 2231 %s", sub.ID.Code()),
		fmt.Sprintf("use 2231 %s", p3.ID.Code()),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}

	reports := events(sc, priest.ID, "bird_spy_report")
	if len(reports) != 2 {
		t.Fatalf("expected 2 bird_spy_report events, got %d", len(reports))
	}
	// First report (p2) should include visible noble and omit really-hidden noble.
	chars, _ := reports[0].Data["chars"].([]string)
	if len(chars) != 1 || chars[0] != visible.ID.Code() {
		t.Fatalf("p2 report chars = %v, want [%s]", chars, visible.ID.Code())
	}
	if len(events(sc, priest.ID, "bird_spy_range")) != 1 {
		t.Fatalf("expected bird_spy_range refusal for distant province")
	}
	// INTENT: 2 uses cost 2 piety total (1 each), not 4; monthlyPiety grants
	// the sole priest (High Priest) +12 at month end -> 5 - 2 + 12 = 15.
	if priest.Char.Religion.Piety != 15 {
		t.Fatalf("piety = %d, want 15 (5 - 2 spent + 12 monthly High Priest)", priest.Char.Religion.Piety)
	}
	if got := len(events(sc, priest.ID, "prayer_used_piety")); got != 2 {
		t.Fatalf("prayer_used_piety count = %d, want 2", got)
	}

	// Refusal in safe haven.
	haven := sc.AddSubloc(20001, model.SubCity, "Safe City", p1.ID)
	haven.Subloc.Safe = true
	_ = sc.World.SetWhere(priest.ID, haven.ID)
	submit(sc, pl.ID, priest.ID, "use 2231 east")
	sc.RunTurn()
	if len(events(sc, priest.ID, "prayer_safe_haven")) != 1 {
		t.Fatalf("expected prayer_safe_haven in safe city")
	}
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
}

// Breed beasts [2233] / BREED supports free guaranteed normal livestock unions
// and Dol-blessed cross-breeding / exotic breeding with piety cost, 75% success,
// and accident rolls.
func TestBreedBeasts(t *testing.T) {
	// 1. Normal livestock unions work without holy symbol or piety, via BREED and USE 2233.
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plains")
	pl := sc.AddPlayer(500, "Breeder", 10)
	b := sc.AddNoble(5000, pl.ID, prov.ID, "Herder")
	sc.Teach(b.ID, skills.SkillDol).Teach(b.ID, skills.SkillBreedBeasts)
	b.Char.Religion = &model.CharReligion{Piety: 0}
	sc.Give(b.ID, skills.ItemRidingHorse, 2)
	sc.Give(b.ID, skills.ItemOx, 2)

	submit(sc, pl.ID, b.ID, "breed 52 52", "use 2233 76 76")
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	// Riding horses translate to wild horse [51]; oxen breed ox [76].
	if got := sc.World.HasItem(b.ID, skills.ItemWildHorse); got != 1 {
		t.Fatalf("wild horses = %d, want 1", got)
	}
	if got := sc.World.HasItem(b.ID, skills.ItemOx); got != 3 {
		t.Fatalf("oxen = %d, want 3", got)
	}

	// 2. Non-normal union refuses without holy symbol or sufficient piety.
	sc.Give(b.ID, skills.ItemPeasant, 2)
	submit(sc, pl.ID, b.ID, "breed 10 76")
	sc.RunTurn()
	if len(events(sc, b.ID, "prayer_no_symbol")) != 1 {
		t.Fatalf("expected prayer_no_symbol for cross-breed without holy symbol")
	}

	// Give holy symbol but only 2 piety -> refused up front (INTENT: 3 piety check in v_breed).
	sym, _ := sc.World.CreateUniqueItem(b.ID, model.SubHolySymbol, "holy symbol")
	sym.Item.Magic = &model.ItemMagic{Religion: skills.SkillDol}
	b.Char.Religion.Piety = 2
	submit(sc, pl.ID, b.ID, "breed 10 76")
	sc.RunTurn()
	if len(events(sc, b.ID, "prayer_no_piety")) != 1 {
		t.Fatalf("expected prayer_no_piety with only 2 piety")
	}

	// 3. Cross-breeding and exotic breeding with fixed seeds cover success,
	// failure roll (1-in-4), accident, and infertile pair.
	var sawSuccess, sawFail, sawAccident bool
	for seed := uint64(1); seed <= 60 && !(sawSuccess && sawFail && sawAccident); seed++ {
		sc2 := newScenarioSeed(t, seed)
		p := sc2.AddProvince(10000, model.SubPlain, "Plains")
		pl2 := sc2.AddPlayer(500, "Dol", 10)
		pr := setupDolPriest(t, sc2, pl2.ID, p.ID, 10)
		sc2.Give(pr.ID, skills.ItemLizard, 2)
		sc2.Give(pr.ID, skills.ItemBird, 2)
		submit(sc2, pl2.ID, pr.ID, "breed 282 281")
		sc2.RunTurn()
		if err := world.Check(sc2.World); err != nil {
			t.Fatalf("seed %d world.Check: %v", seed, err)
		}
		// 10 - 3 spent + 12 monthly High Priest = 19.
		if pr.Char.Religion.Piety != 19 {
			t.Fatalf("seed %d piety = %d, want 19", seed, pr.Char.Religion.Piety)
		}
		if sc2.World.HasItem(pr.ID, skills.ItemDragon) > 0 {
			sawSuccess = true
		}
		if len(events(sc2, pr.ID, "breed_failed")) > 0 {
			sawFail = true
		}
		if len(events(sc2, pr.ID, "breed_accident")) > 0 {
			sawAccident = true
		}
	}
	if !sawSuccess || !sawFail || !sawAccident {
		t.Fatalf("expected all dragon breeding outcomes: success=%v fail=%v accident=%v",
			sawSuccess, sawFail, sawAccident)
	}

	// Infertile pair (rat + lion) produces no offspring and still spends 3 piety.
	sc3 := newScenarioSeed(t, 42)
	p := sc3.AddProvince(10000, model.SubPlain, "Plains")
	pl3 := sc3.AddPlayer(500, "Dol", 10)
	pr := setupDolPriest(t, sc3, pl3.ID, p.ID, 5)
	sc3.Give(pr.ID, skills.ItemRat, 1)
	sc3.Give(pr.ID, skills.ItemLion, 1)
	submit(sc3, pl3.ID, pr.ID, "breed 279 280")
	sc3.RunTurn()
	if len(events(sc3, pr.ID, "breed_failed")) != 1 {
		t.Fatalf("expected breed_failed for infertile pair")
	}
	// 5 - 3 spent + 12 monthly High Priest = 14.
	if pr.Char.Religion.Piety != 14 {
		t.Fatalf("piety = %d, want 14 after infertile attempt", pr.Char.Religion.Piety)
	}
	if err := world.Check(sc3.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
}

// Capture beasts [2232] captures beasts from another noble's inventory and
// disbands wild SubNI beast units, checking variable piety cost and refusals.
func TestCaptureBeasts(t *testing.T) {
	sc := newScenarioSeed(t, 7)
	prov := sc.AddProvince(10000, model.SubPlain, "Plains")
	pl1 := sc.AddPlayer(500, "Dol", 10)
	pl2 := sc.AddPlayer(501, "Rival", 10)

	priest := setupDolPriest(t, sc, pl1.ID, prov.ID, 10)
	rival := sc.AddNoble(5010, pl2.ID, prov.ID, "Tamer")
	// Centaur [271]: attack 30, defense 30 -> piety = int(60/50.0 + 1.5) = 2.
	sc.Give(rival.ID, skills.ItemCentaur, 1)

	// Refusal against self and against noble without beasts.
	empty := sc.AddNoble(5011, pl2.ID, prov.ID, "Empty")
	submit(sc, pl1.ID, priest.ID,
		fmt.Sprintf("use 2232 %s", priest.ID.Code()),
		fmt.Sprintf("use 2232 %s", empty.ID.Code()),
		fmt.Sprintf("use 2232 %s", rival.ID.Code()),
	)
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	if len(events(sc, priest.ID, "capture_self")) != 1 {
		t.Fatalf("expected capture_self refusal")
	}
	if len(events(sc, priest.ID, "capture_none")) != 1 {
		t.Fatalf("expected capture_none when target has no beasts")
	}
	if sc.World.HasItem(priest.ID, skills.ItemCentaur) != 1 || sc.World.HasItem(rival.ID, skills.ItemCentaur) != 0 {
		t.Fatalf("centaur not transferred: priest=%d rival=%d",
			sc.World.HasItem(priest.ID, skills.ItemCentaur), sc.World.HasItem(rival.ID, skills.ItemCentaur))
	}
	// 10 - 2 spent + 12 monthly High Priest = 20.
	if priest.Char.Religion.Piety != 20 {
		t.Fatalf("piety = %d, want 20 (10 - 2 + 12 monthly)", priest.Char.Religion.Piety)
	}

	// Capturing a SubNI wild lion unit [280] (att 100 + def 100 -> piety = int(200/50 + 1.5) = 5).
	wildPl := sc.AddPlayer(502, "Wild", 0)
	wildPl.Subkind = model.SubPlayerNPC
	lionUnit := &model.Entity{
		ID:      5020,
		Kind:    model.KindChar,
		Subkind: model.SubNI,
		Name:    "Wild Lion",
		Char:    &model.Character{Health: 100, UnitItem: skills.ItemLion},
		Misc:    &model.Misc{},
	}
	if err := sc.World.Add(lionUnit); err != nil {
		t.Fatalf("add wild lion: %v", err)
	}
	_ = sc.World.SetLord(lionUnit.ID, wildPl.ID)
	_ = sc.World.SetWhere(lionUnit.ID, prov.ID)
	sc.Give(lionUnit.ID, skills.ItemGold, 25)

	// First try with insufficient piety (4 < 5) -> fails without capturing.
	priest.Char.Religion.Piety = 4
	submit(sc, pl1.ID, priest.ID, fmt.Sprintf("use 2232 %s", lionUnit.ID.Code()))
	sc.RunTurn()
	if len(events(sc, priest.ID, "capture_no_piety")) != 1 {
		t.Fatalf("expected capture_no_piety with 4 piety vs lion cost 5")
	}
	if lionUnit.Kind != model.KindChar {
		t.Fatalf("lion unit should still be alive after failed capture")
	}

	// Now with 6 piety -> captures lion, disbands unit, transfers gold.
	priest.Char.Religion.Piety = 6
	submit(sc, pl1.ID, priest.ID, fmt.Sprintf("use 2232 %s", lionUnit.ID.Code()))
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check after SubNI capture: %v", err)
	}
	if sc.World.HasItem(priest.ID, skills.ItemLion) != 1 {
		t.Fatalf("priest lions = %d, want 1", sc.World.HasItem(priest.ID, skills.ItemLion))
	}
	if sc.World.HasItem(priest.ID, skills.ItemGold) != 25 {
		t.Fatalf("priest gold = %d, want 25 from lion loot", sc.World.HasItem(priest.ID, skills.ItemGold))
	}
	if lionUnit.Kind != model.KindDeadChar {
		t.Fatalf("lionUnit.Kind = %v, want KindDeadChar", lionUnit.Kind)
	}
	// 6 - 5 spent + 12 monthly High Priest = 13.
	if priest.Char.Religion.Piety != 13 {
		t.Fatalf("piety = %d, want 13 (6 - 5 + 12 monthly)", priest.Char.Religion.Piety)
	}
}

// Use beasts in battle [1195] delegates to PRACTICE 1195, charging 10 gold and
// incrementing experience by exactly 1 (no double experience from USE).
func TestUseBeastsPractice(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plains")
	pl := sc.AddPlayer(500, "Beastmaster", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Handler")
	sc.Teach(n.ID, skills.SkillCombat).Teach(n.ID, skills.SkillUseBeasts)

	// Refusal without 10 gold.
	submit(sc, pl.ID, n.ID, "use 1195")
	sc.RunTurn()
	if len(events(sc, n.ID, "practice_no_gold")) != 1 {
		t.Fatalf("expected practice_no_gold without 10 gold")
	}

	sc.Give(n.ID, skills.ItemGold, 20)
	submit(sc, pl.ID, n.ID, "use 1195", "use 1195")
	sc.RunTurn()
	if err := world.Check(sc.World); err != nil {
		t.Fatalf("world.Check: %v", err)
	}
	se := sc.World.GetSkillEntry(n.ID, skills.SkillUseBeasts)
	if se == nil || se.Experience != 2 {
		t.Fatalf("experience = %v, want 2 after two USE 1195 calls", se)
	}
	if sc.World.HasItem(n.ID, skills.ItemGold) != 0 {
		t.Fatalf("gold = %d, want 0", sc.World.HasItem(n.ID, skills.ItemGold))
	}
}
