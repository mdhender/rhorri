// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package npc_test

import (
	"bytes"
	"fmt"
	"slices"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/game"
	"rhorri/internal/id"
	"rhorri/internal/mapgen"
	"rhorri/internal/model"
	"rhorri/internal/report"
	"rhorri/internal/rng"
	"rhorri/internal/sim"
	"rhorri/internal/store"
)

func TestPhase7MultiTurnScenario(t *testing.T) {
	sc := buildLife(t)
	w := sc.World
	lair := w.FirstCharacter(20000)
	var err error
	sc.Engine, err = game.NewEngine(w, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := mapgen.CreateHades(w); err != nil {
		t.Fatal(err)
	}
	crag := sc.AddProvince(10011, model.SubMountain, "Crag")
	mine := sc.AddSubloc(20001, model.SubMine, "Mine", crag.ID)
	bottom := sc.AddMineShafts(mine, 30000, 17)

	field := sc.AddProvince(10012, model.SubPlain, "Richland")
	sc.Give(field.ID, sim.ItemPeasant, 2000).Give(field.ID, sim.ItemGold, 2000).Give(field.ID, sim.ItemMobCookie, 1)
	pl := sc.AddPlayer(501, "Raiders", 10)
	raider := sc.AddNoble(5001, pl.ID, field.ID, "Raider")
	sc.Give(raider.ID, sim.ItemGold, 500).Give(raider.ID, combat.ItemKnight, 20)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\npillage\nend\n", pl.ID, raider.ID))

	vale := sc.AddProvince(10013, model.SubPlain, "Vale")
	city := sc.AddSubloc(20002, model.SubCity, "Market", vale.ID)
	hunter := sc.AddNoble(5002, pl.ID, city.ID, "Hunter")
	tower := sc.AddSubloc(20003, model.SubTower, "Watch", vale.ID)
	sc.AddNoble(5003, pl.ID, tower.ID, "Keeper")
	savage := newSavage(t, w, vale.ID)
	wood := sc.AddProvince(10014, model.SubForest, "Wood")
	sc.LinkProvinces(vale.ID, wood.ID, model.DirEast)

	// The pack leaves a forest already ruled by orcs (npc.c:auto_dumb).
	den := sc.AddProvince(10015, model.SubForest, "Den")
	glade := sc.AddProvince(10016, model.SubForest, "Glade")
	sc.LinkProvinces(den.ID, glade.ID, model.DirEast)
	if _, err := w.CreateMonsterStack(itemOrc, 20, den.ID); err != nil {
		t.Fatal(err)
	}
	wolves, err := w.CreateMonsterStack(itemWolf, 5, den.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Keep the calamity and pillage rolls independent of map generation.
	// This stream uncovers Balrogs and raises a mob (day.c:check_mine_calamity,
	// combat.c:end_pillage). Only the calamity check is triggered directly.
	w.System.RNG = rng.New(20, 21)
	sc.Engine.CheckMineCalamity(bottom)
	balrog := w.FirstCharacter(bottom)
	if !hasEvent(w, balrog, "balrogs_uncovered") {
		t.Fatal("no Balrogs uncovered at depth 17")
	}
	sc.RunTurn()
	for _, want := range []struct {
		actor id.EntityID
		code  string
	}{
		{5000, "faery_warning"},
		{raider.ID, "pillage_mob"},
		{savage.ID, "drum_answered"},
		{wolves.ID, "move_arrive"},
		{balrog, "move_arrive"},
	} {
		if !hasEvent(w, want.actor, want.code) {
			t.Errorf("turn 1: missing %s for %s", want.code, want.actor)
		}
	}
	king, _ := w.Get(w.System.HadesPlayer)
	if !slices.ContainsFunc(king.Player.Units, func(u id.EntityID) bool { return hasEvent(w, u, "move_arrive") }) {
		t.Error("no Hades denizen moved")
	}
	if w.SublocHere(10010, model.SubOrcStronghold) == id.Zero {
		t.Error("orcs did not build their stronghold")
	}
	if w.HasItem(lair, sim.ItemGold) == 0 && !hasEvent(w, lair, "npc_treasure") {
		t.Error("lair guard did not gather treasure")
	}

	// A bounty posted on turn one is filled on turn two, after the restart.
	i := slices.IndexFunc(city.Trades, func(tr model.Trade) bool {
		return tr.Kind == model.TradeBuy && w.ItemSubkind(tr.Item) == model.SubAnimalPart
	})
	if i < 0 {
		t.Fatal("no monster bounty posted")
	}
	bounty := city.Trades[i]
	sc.Give(hunter.ID, bounty.Item, 1)
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nsell %s 1 %d\nend\n", pl.ID, hunter.ID, bounty.Item, bounty.Cost))
	dir := t.TempDir()
	if err := store.Save(dir, w); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	restart, err := game.NewEngine(loaded, nil)
	if err != nil {
		t.Fatal(err)
	}
	sc.RunTurn()
	if err := restart.RunTurn(); err != nil {
		t.Fatal(err)
	}
	checkWorld(t, loaded)
	// auto_savage waits 35–50 days after drumming before attacking.
	if !slices.ContainsFunc(w.Events, func(ev model.Event) bool {
		return ev.Turn == 2 && ev.Actor == savage.ID && ev.Code == "combat_start"
	}) {
		t.Error("the savage did not resume its raid on turn two")
	}
	if gold := w.HasItem(hunter.ID, sim.ItemGold); gold != bounty.Cost || w.HasItem(hunter.ID, bounty.Item) != 0 {
		t.Errorf("hunter has %d gold, want %d and no remaining part", gold, bounty.Cost)
	}
	for _, p := range w.BySubkind(model.SubPlayerRegular) {
		a, err := report.RenderPlayerReport(w, p.ID, 2)
		if err != nil {
			t.Fatal(err)
		}
		b, err := report.RenderPlayerReport(loaded, p.ID, 2)
		if err != nil {
			t.Fatal(err)
		}
		if a != b {
			t.Errorf("report for %s differs after restart", p.ID)
		}
	}
	a, b := saveBytes(t, w), saveBytes(t, loaded)
	if len(a) != len(b) {
		t.Fatalf("store file counts differ: %d and %d", len(a), len(b))
	}
	for name, data := range a {
		if !bytes.Equal(data, b[name]) {
			t.Errorf("%s differs after restart", name)
		}
	}
}
