// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rhorri"
	"rhorri/internal/game"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

func TestCLIVersion(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run(context.Background(), []string{"version"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %q", code, errBuf.String())
	}
	want := "rhorri " + rhorri.Version().String()
	if !strings.Contains(out.String(), want) {
		t.Fatalf("stdout = %q, want substring %q", out.String(), want)
	}
}

func TestCLIAddPlayerAndPlaythrough(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "world")
	var out, errBuf bytes.Buffer

	if code := run(context.Background(), []string{
		"mapgen", "--store", dir, "--seed", "77",
		"--width", "14", "--height", "14", "--islands", "3", "--island-size", "15", "--border", "1", "--shelf", "1",
	}, &out, &errBuf); code != 0 {
		t.Fatalf("mapgen failed (%d): %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{
		"add-player", "--store", dir, "--name", "House Atreides", "--nation", "Imperial Empire",
	}, &out, &errBuf); code != 0 {
		t.Fatalf("add-player failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "added player ") {
		t.Fatalf("unexpected add-player output: %q", out.String())
	}

	// Verify rhorri check passes.
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"check", "--store", dir}, &out, &errBuf); code != 0 {
		t.Fatalf("check failed (%d): %s", code, errBuf.String())
	}

	// Load store to get the newly added regular player and noble IDs.
	w, err := store.Load(dir)
	if err != nil {
		t.Fatalf("store.Load: %v", err)
	}
	// Verify --allow-research sets World.System.AllowResearch when requested and defaults to false.
	if w.System.AllowResearch {
		t.Fatalf("expected AllowResearch default false")
	}
	resDir := filepath.Join(t.TempDir(), "world-research")
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{
		"mapgen", "--store", resDir, "--seed", "77",
		"--width", "14", "--height", "14", "--islands", "3", "--island-size", "15", "--border", "1", "--shelf", "1",
		"--allow-research", "--lost-artifact-ties", "transfer",
	}, &out, &errBuf); code != 0 {
		t.Fatalf("mapgen --allow-research failed (%d): %s", code, errBuf.String())
	}
	rw, err := store.Load(resDir)
	if err != nil {
		t.Fatalf("store.Load(resDir): %v", err)
	}
	if !rw.System.AllowResearch {
		t.Fatalf("expected AllowResearch true with --allow-research")
	}
	// --lost-artifact-ties defaults to keep (the C behavior) and accepts only keep, release or transfer.
	if w.System.LostArtifactTies != world.ArtifactTieKeep {
		t.Fatalf("LostArtifactTies default = %q, want keep", w.System.LostArtifactTies)
	}
	if rw.System.LostArtifactTies != world.ArtifactTieTransfer {
		t.Fatalf("LostArtifactTies = %q with --lost-artifact-ties transfer", rw.System.LostArtifactTies)
	}
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{
		"mapgen", "--store", filepath.Join(t.TempDir(), "bad"), "--lost-artifact-ties", "drop",
	}, &out, &errBuf); code == 0 {
		t.Fatalf("mapgen accepted --lost-artifact-ties drop")
	}

	var playerID, nobleID id.EntityID
	for _, pl := range w.ByKind(model.KindPlayer) {
		if pl.Subkind == model.SubPlayerRegular && pl.Name == "House Atreides" {
			playerID = pl.ID
			if pl.Player != nil && len(pl.Player.Units) > 0 {
				nobleID = pl.Player.Units[0]
			}
		}
	}
	if playerID == id.Zero || nobleID == id.Zero {
		t.Fatalf("expected created player and noble, got player=%s noble=%s", playerID, nobleID)
	}

	// Submit orders, run a turn, and render the report.
	orderPath := filepath.Join(t.TempDir(), "orders.txt")
	orderText := "begin " + playerID.Code() + "\nunit " + nobleID.Code() + "\nrecruit 2\nend\n"
	if err := os.WriteFile(orderPath, []byte(orderText), 0o644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"eat-orders", "--store", dir, "--orders", orderPath}, &out, &errBuf); code != 0 {
		t.Fatalf("eat-orders failed (%d): %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"run-turn", "--store", dir}, &out, &errBuf); code != 0 {
		t.Fatalf("run-turn failed (%d): %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"report", "--store", dir, "--player", playerID.Code()}, &out, &errBuf); code != 0 {
		t.Fatalf("report failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "House Atreides") {
		t.Fatalf("report missing faction name:\n%s", out.String())
	}
}

func TestCLICheckValidAndInvalid(t *testing.T) {
	dir := t.TempDir()
	w := world.New(1, 2)
	if err := w.Add(&model.Entity{
		ID:      id.EntityID(500),
		Kind:    model.KindLoc,
		Subkind: model.SubRegion,
		Name:    "Provinia",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(dir, w); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	code := run(context.Background(), []string{"check", "--store", dir}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("valid check exit code = %d, stderr = %q", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "ok (1 entities)") {
		t.Fatalf("stdout = %q, want ok (1 entities)", out.String())
	}

	// Add a character with no location so check fails.
	if err := w.Add(&model.Entity{
		ID:   id.MinLuckyChar,
		Kind: model.KindChar,
		Name: "Lost Noble",
		Char: &model.Character{},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(dir, w); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errBuf.Reset()
	code = run(context.Background(), []string{"check", "--store", dir}, &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected non-zero exit code on invalid world")
	}
	if !strings.Contains(errBuf.String(), "containment.nowhere") {
		t.Fatalf("stderr = %q, want containment.nowhere", errBuf.String())
	}
}

func TestCLICheckMissingFlagAndNoSubcommand(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run(context.Background(), []string{"check"}, &out, &errBuf); code == 0 {
		t.Fatal("expected non-zero exit when --store is omitted")
	}

	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), nil, &out, &errBuf); code == 0 {
		t.Fatal("expected non-zero exit when no subcommand is provided")
	}
}

// TestCLIMapgenDefaults generates the default world (seed 1, 24x24, four
// islands) twice with identical stores and rejects a map too small for its
// islands without writing a store (Refs #62).
func TestCLIMapgenDefaults(t *testing.T) {
	dir1 := filepath.Join(t.TempDir(), "world1")
	dir2 := filepath.Join(t.TempDir(), "world2")
	for _, dir := range []string{dir1, dir2} {
		var out, errBuf bytes.Buffer
		if code := run(context.Background(), []string{"mapgen", "--store", dir}, &out, &errBuf); code != 0 {
			t.Fatalf("mapgen --store %s exit %d: %s", dir, code, errBuf.String())
		}
		out.Reset()
		if code := run(context.Background(), []string{"check", "--store", dir}, &out, &errBuf); code != 0 {
			t.Fatalf("check exit %d: %s", code, errBuf.String())
		}
	}
	assertDirsByteIdentical(t, dir1, dir2)

	bad := filepath.Join(t.TempDir(), "bad")
	var out, errBuf bytes.Buffer
	if code := run(context.Background(), []string{"mapgen", "--store", bad, "--width", "7", "--height", "7"}, &out, &errBuf); code == 0 {
		t.Fatal("mapgen accepted four islands on a 7x7 map")
	}
	if !strings.Contains(errBuf.String(), "could not fit 4 islands on a 7x7 map with border 2 and shelf 2 (found room for 2)") {
		t.Fatalf("stderr = %q, want the room error", errBuf.String())
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatalf("rejected mapgen wrote %s (stat err %v)", bad, err)
	}
}

// TestCLINoblePointsYearly checks that a regular faction gains one Noble
// Point at the end of its seventh turn and every eight turns after
// (olympia/day.c:add_noble_points, c1.c:next_np_turn), counted from the first
// turn it plays (add.c: first_turn = turn + 1), and that NPC factions gain
// none. Each CLI run-turn saves and reloads, including on award turns; the
// result must match an uninterrupted in-memory run (Refs #63).
func TestCLINoblePointsYearly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "world")
	cli := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		if code := run(context.Background(), args, &out, &errBuf); code != 0 {
			t.Fatalf("%v exit %d: %s", args, code, errBuf.String())
		}
		return out.String()
	}
	load := func() *world.World {
		t.Helper()
		w, err := store.Load(dir)
		if err != nil {
			t.Fatalf("store.Load: %v", err)
		}
		return w
	}
	playerNamed := func(w *world.World, name string) *model.Entity {
		t.Helper()
		for _, pl := range w.ByKind(model.KindPlayer) {
			if pl.Name == name {
				return pl
			}
		}
		t.Fatalf("no player %q", name)
		return nil
	}

	cli("mapgen", "--store", dir, "--seed", "77",
		"--width", "14", "--height", "14", "--islands", "3", "--island-size", "15", "--border", "1", "--shelf", "1")
	cli("add-player", "--store", dir, "--name", "Early", "--nation", "Imperial Empire")
	earlyNP := playerNamed(load(), "Early").Player.NoblePoints
	cli("run-turn", "--store", dir, "--turns", "3")
	cli("add-player", "--store", dir, "--name", "Late", "--nation", "Imperial Empire")

	w0 := load()
	early, late := playerNamed(w0, "Early"), playerNamed(w0, "Late")
	if early.Player.FirstTurn != 1 || late.Player.FirstTurn != 4 {
		t.Fatalf("first turns = %d, %d; want 1, 4", early.Player.FirstTurn, late.Player.FirstTurn)
	}
	if early.Player.NoblePoints != earlyNP {
		t.Fatalf("Early NP after turns 1-3 = %d, want %d", early.Player.NoblePoints, earlyNP)
	}
	lateNP := late.Player.NoblePoints
	npcNP := map[id.EntityID]int{}
	for _, pl := range w0.ByKind(model.KindPlayer) {
		if pl.Subkind != model.SubPlayerRegular && pl.Player != nil {
			npcNP[pl.ID] = pl.Player.NoblePoints
		}
	}
	if len(npcNP) == 0 {
		t.Fatal("generated world has no NPC factions")
	}

	// Early (first turn 1) gains at turns 7 and 15; Late (first turn 4) at 10.
	gains := func(turn, first int) int {
		n := 0
		for at := first + 6; at <= turn; at += 8 {
			n++
		}
		return n
	}
	for turn := 4; turn <= 16; turn++ {
		cli("run-turn", "--store", dir)
		w := load()
		if got, want := playerNamed(w, "Early").Player.NoblePoints, earlyNP+gains(turn, 1); got != want {
			t.Fatalf("turn %d: Early NP = %d, want %d", turn, got, want)
		}
		if got, want := playerNamed(w, "Late").Player.NoblePoints, lateNP+gains(turn, 4); got != want {
			t.Fatalf("turn %d: Late NP = %d, want %d", turn, got, want)
		}
		for pid, np := range npcNP {
			if pe, _ := w.Get(pid); pe.Player.NoblePoints != np {
				t.Fatalf("turn %d: NPC faction %s NP = %d, want %d", turn, pid, pe.Player.NoblePoints, np)
			}
		}
		// On an award turn the next award is a full year away, not this
		// turn (c1.c:print_hiring_status adds NUM_MONTHS when
		// next_np_turn is 0).
		if turn == 15 && !strings.Contains(cli("report", "--store", dir, "--player", early.ID.Code()),
			"The next NP will be received at the end of turn 23.") {
			t.Fatal("Early's turn-15 report does not name turn 23 for its next NP")
		}
	}
	if !strings.Contains(cli("report", "--store", dir, "--player", early.ID.Code()),
		"The next NP will be received at the end of turn 23.") {
		t.Fatal("Early's turn-16 report does not name turn 23 for its next NP")
	}
	if !strings.Contains(cli("report", "--store", dir, "--player", late.ID.Code()),
		"The next NP will be received at the end of turn 18.") {
		t.Fatal("Late's turn-16 report does not name turn 18 for its next NP")
	}

	eng, err := game.NewEngine(w0, nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 13 {
		if err := eng.RunTurn(); err != nil {
			t.Fatal(err)
		}
		if diags := world.Check(w0); len(diags) > 0 {
			t.Fatalf("turn %d: world.Check: %v", w0.System.Clock.Turn, diags)
		}
	}
	memDir := filepath.Join(t.TempDir(), "memory")
	if err := store.Save(memDir, w0); err != nil {
		t.Fatal(err)
	}
	assertDirsByteIdentical(t, dir, memDir)
}

func TestCLIMapgenDeterminismAndCheck(t *testing.T) {
	dir1 := filepath.Join(t.TempDir(), "world1")
	dir2 := filepath.Join(t.TempDir(), "world2")
	dir3 := filepath.Join(t.TempDir(), "world3")

	args := func(dir string) []string {
		return []string{
			"mapgen",
			"--store", dir,
			"--seed", "12345",
			"--width", "16",
			"--height", "16",
			"--islands", "3",
			"--island-size", "20",
			"--border", "1",
			"--shelf", "1",
		}
	}

	var out, errBuf bytes.Buffer
	if code := run(context.Background(), args(dir1), &out, &errBuf); code != 0 {
		t.Fatalf("mapgen dir1 exit %d: %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "generated world") {
		t.Fatalf("unexpected stdout: %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), args(dir2), &out, &errBuf); code != 0 {
		t.Fatalf("mapgen dir2 exit %d: %s", code, errBuf.String())
	}

	// Verify rhorri check passes on the generated store.
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"check", "--store", dir1}, &out, &errBuf); code != 0 {
		t.Fatalf("check dir1 exit %d: %s", code, errBuf.String())
	}
	if !strings.HasPrefix(out.String(), "ok (") {
		t.Fatalf("unexpected check stdout: %q", out.String())
	}

	// Verify two runs with the same seed produce byte-identical store directories.
	assertDirsByteIdentical(t, dir1, dir2)

	// Verify save -> reload -> save produces byte-identical files and preserves PCG stream.
	w1, err := store.Load(dir1)
	if err != nil {
		t.Fatalf("store.Load(dir1): %v", err)
	}
	if err := store.Save(dir3, w1); err != nil {
		t.Fatalf("store.Save(dir3): %v", err)
	}
	assertDirsByteIdentical(t, dir1, dir3)

	w2, err := store.Load(dir3)
	if err != nil {
		t.Fatalf("store.Load(dir3): %v", err)
	}
	for i := range 5 {
		if a, b := w1.System.RNG.Uint64(), w2.System.RNG.Uint64(); a != b {
			t.Fatalf("RNG draw %d diverged after reload: %d vs %d", i, a, b)
		}
	}
}

func assertDirsByteIdentical(t *testing.T, dirA, dirB string) {
	t.Helper()
	entriesA, err := os.ReadDir(dirA)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dirA, err)
	}
	entriesB, err := os.ReadDir(dirB)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dirB, err)
	}
	var namesA, namesB []string
	for _, e := range entriesA {
		namesA = append(namesA, e.Name())
	}
	for _, e := range entriesB {
		namesB = append(namesB, e.Name())
	}
	if !slices.Equal(namesA, namesB) {
		t.Fatalf("file lists differ: %v vs %v", namesA, namesB)
	}
	for _, name := range namesA {
		a, err := os.ReadFile(filepath.Join(dirA, name))
		if err != nil {
			t.Fatalf("read %s/%s: %v", dirA, name, err)
		}
		b, err := os.ReadFile(filepath.Join(dirB, name))
		if err != nil {
			t.Fatalf("read %s/%s: %v", dirB, name, err)
		}
		if !bytes.Equal(a, b) {
			t.Fatalf("file %s differs between %s and %s", name, dirA, dirB)
		}
	}
}

func TestCLIEndToEndTurnLoopAndSaveReloadDeterminism(t *testing.T) {
	buildStore := func(dir string) (id.EntityID, id.EntityID) {
		t.Helper()
		w := world.New(2026, 314159)
		reg := &model.Entity{ID: 50000, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Provinia"}
		p0 := &model.Entity{ID: 10000, Kind: model.KindLoc, Subkind: model.SubPlain, Name: "Greenfield", Loc: &model.Location{}}
		p1 := &model.Entity{ID: 10001, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Timberwood", Loc: &model.Location{}}
		gold := &model.Entity{ID: 1, Kind: model.KindItem, Name: "gold", Item: &model.Item{PluralName: "gold"}}
		peasant := &model.Entity{ID: 10, Kind: model.KindItem, Name: "peasant", Item: &model.Item{PluralName: "peasants", Weight: 100, LandCap: 100, IsManItem: true, Maintenance: 1}}
		pl := &model.Entity{ID: 20001, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Name: "House Stark", Player: &model.Player{NoblePoints: 5}}
		for _, e := range []*model.Entity{reg, p0, p1, gold, peasant, pl} {
			if err := w.Add(e); err != nil {
				t.Fatalf("add %s: %v", e.ID, err)
			}
		}
		_ = w.SetWhere(p0.ID, reg.ID)
		_ = w.SetWhere(p1.ID, reg.ID)
		_ = w.SetExit(p0.ID, model.DirEast, p1.ID)
		_ = w.SetExit(p1.ID, model.DirWest, p0.ID)

		u1, err := w.NewChar(model.SubNone, 0, p0.ID, 100, pl.ID, model.LoyOath, 2, "Eddard")
		if err != nil {
			t.Fatalf("NewChar: %v", err)
		}
		_ = w.AddItem(u1.ID, 1, 200)
		if err := store.Save(dir, w); err != nil {
			t.Fatalf("store.Save: %v", err)
		}
		return pl.ID, u1.ID
	}

	dirInMem := filepath.Join(t.TempDir(), "two-turns-at-once")
	dirReload := filepath.Join(t.TempDir(), "one-plus-one")
	plID, u1ID := buildStore(dirInMem)
	buildStore(dirReload)

	orderFile := filepath.Join(t.TempDir(), "orders.txt")
	orderText := strings.Join([]string{
		"begin " + plID.Code(),
		"unit " + u1ID.Code(),
		"  recruit 4",
		"  move e",
		"  study 1000 7",
		"  move w",
		"end",
	}, "\n")
	if err := os.WriteFile(orderFile, []byte(orderText), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	// Path A: eat-orders then run-turn --turns 2 in one process.
	if code := run(context.Background(), []string{"eat-orders", "--store", dirInMem, "--file", orderFile}, &out, &errBuf); code != 0 {
		t.Fatalf("eat-orders A exit %d: %s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"run-turn", "--store", dirInMem, "--turns", "2"}, &out, &errBuf); code != 0 {
		t.Fatalf("run-turn A exit %d: %s", code, errBuf.String())
	}

	// Path B: eat-orders -> run-turn 1 -> reload -> run-turn 1.
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"eat-orders", "--store", dirReload, "--file", orderFile}, &out, &errBuf); code != 0 {
		t.Fatalf("eat-orders B exit %d: %s", code, errBuf.String())
	}
	for turn := 1; turn <= 2; turn++ {
		out.Reset()
		errBuf.Reset()
		if code := run(context.Background(), []string{"run-turn", "--store", dirReload}, &out, &errBuf); code != 0 {
			t.Fatalf("run-turn B turn %d exit %d: %s", turn, code, errBuf.String())
		}
	}

	// Both store directories must be byte-identical!
	assertDirsByteIdentical(t, dirInMem, dirReload)

	// Reports for both stores must be identical and contain expected turn 2 state.
	var repA, repB bytes.Buffer
	errBuf.Reset()
	if code := run(context.Background(), []string{"report", "--store", dirInMem, "--player", plID.Code()}, &repA, &errBuf); code != 0 {
		t.Fatalf("report A exit %d: %s", code, errBuf.String())
	}
	errBuf.Reset()
	if code := run(context.Background(), []string{"report", "--store", dirReload, "--player", plID.Code()}, &repB, &errBuf); code != 0 {
		t.Fatalf("report B exit %d: %s", code, errBuf.String())
	}
	if repA.String() != repB.String() {
		t.Fatalf("reports differ between 2-turn in-memory and save/reload")
	}
	if !strings.Contains(repA.String(), "Turn 2") || !strings.Contains(repA.String(), "Greenfield") {
		t.Fatalf("unexpected turn 2 report:\n%s", repA.String())
	}
}

func TestPhase3MultiTurnScenarioGolden(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "scenario")
	w := world.New(1001, 2002)

	reg := &model.Entity{ID: 50000, Kind: model.KindLoc, Subkind: model.SubRegion, Name: "Provinia"}
	p0 := &model.Entity{ID: 10000, Kind: model.KindLoc, Subkind: model.SubPlain, Name: "Greenfield", Loc: &model.Location{}}
	p1 := &model.Entity{ID: 10001, Kind: model.KindLoc, Subkind: model.SubForest, Name: "Timberwood", Loc: &model.Location{}}
	city := &model.Entity{ID: 33520, Kind: model.KindLoc, Subkind: model.SubCity, Name: "Oakholm", Subloc: &model.Sublocation{}}
	gold := &model.Entity{ID: 1, Kind: model.KindItem, Name: "gold", Item: &model.Item{PluralName: "gold"}}
	peasant := &model.Entity{ID: 10, Kind: model.KindItem, Name: "peasant", Item: &model.Item{PluralName: "peasants", Weight: 100, LandCap: 100, IsManItem: true, Maintenance: 1}}
	worker := &model.Entity{ID: 11, Kind: model.KindItem, Name: "worker", Item: &model.Item{PluralName: "workers", Weight: 100, LandCap: 100, IsManItem: true, Maintenance: 1}}
	pl := &model.Entity{ID: 20001, Kind: model.KindPlayer, Subkind: model.SubPlayerRegular, Name: "House Valen", Player: &model.Player{NoblePoints: 5}}
	for _, e := range []*model.Entity{reg, p0, p1, city, gold, peasant, worker, pl} {
		if err := w.Add(e); err != nil {
			t.Fatalf("add %s: %v", e.ID, err)
		}
	}
	_ = w.SetWhere(p0.ID, reg.ID)
	_ = w.SetWhere(p1.ID, reg.ID)
	_ = w.SetWhere(city.ID, p1.ID)
	_ = w.SetExit(p0.ID, model.DirEast, p1.ID)
	_ = w.SetExit(p1.ID, model.DirWest, p0.ID)

	u1, err := w.NewChar(model.SubNone, 0, p0.ID, 100, pl.ID, model.LoyOath, 2, "Arin")
	if err != nil {
		t.Fatalf("NewChar u1: %v", err)
	}
	u2, err := w.NewChar(model.SubNone, 0, p0.ID, 100, pl.ID, model.LoyOath, 1, "Bram")
	if err != nil {
		t.Fatalf("NewChar u2: %v", err)
	}
	_ = w.AddItem(u1.ID, 1, 300)
	if err := store.Save(dir, w); err != nil {
		t.Fatalf("store.Save: %v", err)
	}

	// Turn 1 orders: give, drop, get, stack, recruit, train, move e, study.
	t1Orders := filepath.Join(t.TempDir(), "t1.orders")
	t1Text := strings.Join([]string{
		"begin " + pl.ID.Code(),
		"unit " + u1.ID.Code(),
		"  give " + u2.ID.Code() + " 1 100",
		"  drop 1 50",
		"  recruit 5",
		"  train 11 2",
		"  move e",
		"  study 1000 7",
		"unit " + u2.ID.Code(),
		"  wait gold 100",
		"  get " + u1.ID.Code() + " 1 50",
		"  stack " + u1.ID.Code(),
		"end",
	}, "\n")
	if err := os.WriteFile(t1Orders, []byte(t1Text), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if code := run(context.Background(), []string{"eat-orders", "--store", dir, "--orders", t1Orders}, &out, &errBuf); code != 0 {
		t.Fatalf("eat-orders t1 exit %d: %s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"run-turn", "--store", dir}, &out, &errBuf); code != 0 {
		t.Fatalf("run-turn t1 exit %d: %s", code, errBuf.String())
	}

	rep1Path := filepath.Join(t.TempDir(), "turn1.txt")
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"report", "--store", dir, "--player", pl.ID.Code(), "--out", rep1Path}, &out, &errBuf); code != 0 {
		t.Fatalf("report t1 exit %d: %s", code, errBuf.String())
	}
	rep1, err := os.ReadFile(rep1Path)
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, filepath.Join("..", "..", "testdata", "phase3_scenario_turn1.golden"), rep1)

	// Turn 2 orders: enter city, unstack u2, u1 returns west.
	t2Orders := filepath.Join(t.TempDir(), "t2.orders")
	t2Text := strings.Join([]string{
		"begin " + pl.ID.Code(),
		"unit " + u1.ID.Code(),
		"  move " + city.ID.Code(),
		"  unstack " + u2.ID.Code(),
		"  out",
		"  move w",
		"end",
	}, "\n")
	if err := os.WriteFile(t2Orders, []byte(t2Text), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"eat-orders", "--store", dir, "--orders", t2Orders}, &out, &errBuf); code != 0 {
		t.Fatalf("eat-orders t2 exit %d: %s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"run-turn", "--store", dir}, &out, &errBuf); code != 0 {
		t.Fatalf("run-turn t2 exit %d: %s", code, errBuf.String())
	}

	rep2Path := filepath.Join(t.TempDir(), "turn2.txt")
	out.Reset()
	errBuf.Reset()
	if code := run(context.Background(), []string{"report", "--store", dir, "--player", pl.ID.Code(), "--out", rep2Path}, &out, &errBuf); code != 0 {
		t.Fatalf("report t2 exit %d: %s", code, errBuf.String())
	}
	rep2, err := os.ReadFile(rep2Path)
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, filepath.Join("..", "..", "testdata", "phase3_scenario_turn2.golden"), rep2)
}

func checkGolden(t *testing.T, path string, got []byte) {
	t.Helper()
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", path, err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("write golden %s: %v", path, err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("golden mismatch for %s:\n--- got ---\n%s\n--- want ---\n%s", path, string(got), string(want))
	}
}
