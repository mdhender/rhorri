// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Command rhorri runs the Olympia: The Age of Gods (TAG) game engine.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/peterbourgon/ff/v4"
	"github.com/peterbourgon/ff/v4/ffhelp"

	"rhorri"
	"rhorri/internal/game"
	"rhorri/internal/id"
	"rhorri/internal/mapgen"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/report"
	"rhorri/internal/sim"
	"rhorri/internal/store"
	"rhorri/internal/world"
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	rootFlags := ff.NewFlagSet("rhorri")

	versionCmd := &ff.Command{
		Name:      "version",
		Usage:     "rhorri version",
		ShortHelp: "Print the rhorri version",
		Exec: func(_ context.Context, _ []string) error {
			_, err := fmt.Fprintf(stdout, "rhorri %s\n", rhorri.Version())
			return err
		},
	}

	checkFlags := ff.NewFlagSet("check")
	storeDir := checkFlags.StringLong("store", "", "path to the JSON world store directory")
	checkCmd := &ff.Command{
		Name:      "check",
		Usage:     "rhorri check --store <dir>",
		ShortHelp: "Validate structural integrity of a JSON world store",
		Flags:     checkFlags,
		Exec: func(_ context.Context, _ []string) error {
			if *storeDir == "" {
				return fmt.Errorf("missing required flag --store")
			}
			w, err := store.Load(*storeDir)
			if err != nil {
				return err
			}
			diags := world.Check(w)
			if len(diags) > 0 {
				for _, d := range diags {
					_, _ = fmt.Fprintln(stderr, d.String())
				}
				return fmt.Errorf("world check failed with %d diagnostic(s)", len(diags))
			}
			_, err = fmt.Fprintf(stdout, "ok (%d entities)\n", w.Count())
			return err
		},
	}

	mapgenFlags := ff.NewFlagSet("mapgen")
	mgStore := mapgenFlags.StringLong("store", "", "destination JSON world store directory")
	mgSeed := mapgenFlags.Uint64Long("seed", 1, "deterministic PCG seed")
	mgWidth := mapgenFlags.IntLong("width", 24, "procedural map width (1..100)")
	mgHeight := mapgenFlags.IntLong("height", 24, "procedural map height (1..100)")
	mgIslands := mapgenFlags.IntLong("islands", 4, "number of procedural islands")
	mgIslandSize := mapgenFlags.IntLong("island-size", 0, "target provinces per island (0 = random)")
	mgBorder := mapgenFlags.IntLong("border", 2, "ocean border width around map edges")
	mgShelf := mapgenFlags.IntLong("shelf", 2, "continental shelf width between islands")
	mgMapFile := mapgenFlags.StringLong("map", "", "optional ASCII terrain map file")
	mgRegionsFile := mapgenFlags.StringLong("regions", "", "optional Regions table file")
	mgCitiesFile := mapgenFlags.StringLong("cities", "", "optional Cities list file")
	mgAllowResearch := mapgenFlags.BoolLong("allow-research", "enable the GM-optional RESEARCH command")
	mgLostArtifactTies := mapgenFlags.StringEnumLong("lost-artifact-ties",
		"what a destroyed artifact does to a monster only it can defeat: keep (C: never defeatable), release, or transfer (release, but Mutate Artifact moves the tie)",
		"keep", "release", "transfer")
	mapgenCmd := &ff.Command{
		Name:      "mapgen",
		Usage:     "rhorri mapgen --store <dir> [flags]",
		ShortHelp: "Generate and seed a new Olympia: TAG world into a JSON store",
		Flags:     mapgenFlags,
		Exec: func(_ context.Context, _ []string) error {
			if *mgStore == "" {
				return fmt.Errorf("missing required flag --store")
			}
			lostTies, err := world.ParseArtifactTieRule(*mgLostArtifactTies)
			if err != nil {
				return err
			}
			w, err := mapgen.GenerateWorld(mapgen.Config{
				Seed:             *mgSeed,
				Width:            *mgWidth,
				Height:           *mgHeight,
				Islands:          *mgIslands,
				IslandSize:       *mgIslandSize,
				Border:           *mgBorder,
				Shelf:            *mgShelf,
				MapFile:          *mgMapFile,
				RegionsFile:      *mgRegionsFile,
				CitiesFile:       *mgCitiesFile,
				AllowResearch:    *mgAllowResearch,
				LostArtifactTies: lostTies,
			})
			if err != nil {
				return err
			}
			if err := store.Save(*mgStore, w); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "generated world (%d entities, %dx%d) in %s\n",
				w.Count(), w.System.MapWidth, w.System.MapHeight, *mgStore)
			return err
		},
	}

	eatFlags := ff.NewFlagSet("eat-orders")
	eatStore := eatFlags.StringLong("store", "", "path to the JSON world store directory")
	eatOrders := eatFlags.StringLong("orders", "", "path to order submission file (reads stdin if omitted)")
	eatFile := eatFlags.StringLong("file", "", "alias for --orders")
	eatCmd := &ff.Command{
		Name:      "eat-orders",
		Usage:     "rhorri eat-orders --store <dir> [--orders <file>]",
		ShortHelp: "Ingest player orders into a JSON world store",
		Flags:     eatFlags,
		Exec: func(_ context.Context, _ []string) error {
			if *eatStore == "" {
				return fmt.Errorf("missing required flag --store")
			}
			w, err := store.Load(*eatStore)
			if err != nil {
				return err
			}
			orderPath := *eatOrders
			if orderPath == "" {
				orderPath = *eatFile
			}
			var r io.Reader = os.Stdin
			if orderPath != "" {
				f, err := os.Open(orderPath)
				if err != nil {
					return err
				}
				defer f.Close()
				r = f
			}
			res, err := orders.EatOrders(w, r)
			if err != nil {
				return err
			}
			for _, warn := range res.Warnings {
				_, _ = fmt.Fprintf(stderr, "warning: %s\n", warn)
			}
			if diags := world.Check(w); len(diags) > 0 {
				for _, d := range diags {
					_, _ = fmt.Fprintln(stderr, d.String())
				}
				return fmt.Errorf("world check failed after eat-orders with %d diagnostic(s)", len(diags))
			}
			if err := store.Save(*eatStore, w); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "queued %d order(s) for player %s (%d unit(s))\n",
				res.OrdersQueued, res.PlayerID, len(res.UnitsUpdated))
			return err
		},
	}

	turnFlags := ff.NewFlagSet("run-turn")
	turnStore := turnFlags.StringLong("store", "", "path to the JSON world store directory")
	turnCount := turnFlags.IntLong("turns", 1, "number of 30-day turns to simulate")
	turnCmd := &ff.Command{
		Name:      "run-turn",
		Usage:     "rhorri run-turn --store <dir> [--turns <n>]",
		ShortHelp: "Simulate one or more 30-day Olympia turns",
		Flags:     turnFlags,
		Exec: func(_ context.Context, _ []string) error {
			if *turnStore == "" {
				return fmt.Errorf("missing required flag --store")
			}
			if *turnCount < 1 {
				return fmt.Errorf("--turns must be >= 1")
			}
			w, err := store.Load(*turnStore)
			if err != nil {
				return err
			}
			eng, err := game.NewEngine(w, nil)
			if err != nil {
				return err
			}
			for range *turnCount {
				if err := eng.RunTurn(); err != nil {
					return err
				}
			}
			if diags := world.Check(w); len(diags) > 0 {
				for _, d := range diags {
					_, _ = fmt.Fprintln(stderr, d.String())
				}
				return fmt.Errorf("world check failed after turn %d with %d diagnostic(s)", w.System.Clock.Turn, len(diags))
			}
			if err := store.Save(*turnStore, w); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "completed turn %d (%d events)\n", w.System.Clock.Turn, len(w.Events))
			return err
		},
	}

	reportFlags := ff.NewFlagSet("report")
	repStore := reportFlags.StringLong("store", "", "path to the JSON world store directory")
	repPlayer := reportFlags.StringLong("player", "", "player entity ID to render report for")
	repTurn := reportFlags.IntLong("turn", 0, "turn number (0 = current turn)")
	repOut := reportFlags.StringLong("out", "", "optional output file path (writes to stdout if omitted)")
	reportCmd := &ff.Command{
		Name:      "report",
		Usage:     "rhorri report --store <dir> --player <id> [--turn <n>] [--out <file>]",
		ShortHelp: "Render a player turn report from a JSON world store",
		Flags:     reportFlags,
		Exec: func(_ context.Context, _ []string) error {
			if *repStore == "" {
				return fmt.Errorf("missing required flag --store")
			}
			if *repPlayer == "" {
				return fmt.Errorf("missing required flag --player")
			}
			pid, err := id.ParseBracketed(*repPlayer)
			if err != nil {
				return fmt.Errorf("invalid --player %q: %w", *repPlayer, err)
			}
			w, err := store.Load(*repStore)
			if err != nil {
				return err
			}
			text, err := report.RenderPlayerReport(w, pid, *repTurn)
			if err != nil {
				return err
			}
			if *repOut != "" {
				return os.WriteFile(*repOut, []byte(text), 0o644)
			}
			_, err = io.WriteString(stdout, text)
			return err
		},
	}

	addPlayerFlags := ff.NewFlagSet("add-player")
	apStore := addPlayerFlags.StringLong("store", "", "path to the JSON world store directory")
	apName := addPlayerFlags.StringLong("name", "", "player and starting noble name")
	apNation := addPlayerFlags.StringLong("nation", "", "optional nation name or entity ID")
	apLoc := addPlayerFlags.StringLong("loc", "", "optional starting location entity ID")
	addPlayerCmd := &ff.Command{
		Name:      "add-player",
		Usage:     "rhorri add-player --store <dir> --name <name> [--nation <name>] [--loc <id>]",
		ShortHelp: "Add a playable faction with a starting noble and gold",
		Flags:     addPlayerFlags,
		Exec: func(_ context.Context, _ []string) error {
			if *apStore == "" {
				return fmt.Errorf("missing required flag --store")
			}
			if *apName == "" {
				return fmt.Errorf("missing required flag --name")
			}
			w, err := store.Load(*apStore)
			if err != nil {
				return err
			}
			var nationID id.EntityID
			startNPs := 10
			startGold := 500
			jumpStart := 14
			if *apNation != "" {
				nationID = w.FindNation(*apNation)
				if nationID == id.Zero {
					if nid, err := id.ParseBracketed(*apNation); err == nil {
						if w.NationDef(nid) != nil {
							nationID = nid
						}
					}
				}
				if nationID == id.Zero {
					return fmt.Errorf("unknown nation %q", *apNation)
				}
				if nd := w.NationDef(nationID); nd != nil {
					if nd.NPs > 0 {
						startNPs = nd.NPs
					}
					if nd.Gold > 0 {
						startGold = nd.Gold
					}
					if nd.JumpStart > 0 {
						jumpStart = nd.JumpStart
					}
				}
			}

			var startLoc id.EntityID
			if *apLoc != "" {
				lid, err := id.ParseBracketed(*apLoc)
				if err != nil {
					return fmt.Errorf("invalid --loc %q: %w", *apLoc, err)
				}
				if le, ok := w.Get(lid); !ok || le.Kind != model.KindLoc {
					return fmt.Errorf("location %s does not exist", lid)
				}
				startLoc = lid
			} else {
				if nationID != id.Zero {
					if nd := w.NationDef(nationID); nd != nil && nd.Capital != id.Zero {
						if le, ok := w.Get(nd.Capital); ok && le.Kind == model.KindLoc {
							startLoc = nd.Capital
						}
					}
				}
				if startLoc == id.Zero {
					if cities := w.BySubkind(model.SubCity); len(cities) > 0 {
						startLoc = cities[0].ID
					}
				}
				if startLoc == id.Zero {
					for _, loc := range w.ByKind(model.KindLoc) {
						if loc.Subkind.IsProvinceTerrain() && loc.Subkind != model.SubOcean {
							startLoc = loc.ID
							break
						}
					}
				}
				if startLoc == id.Zero {
					return fmt.Errorf("no valid starting location found in world")
				}
			}

			pl, err := w.Alloc(model.KindPlayer, model.SubPlayerRegular, false)
			if err != nil {
				return err
			}
			pl.Name = *apName
			pl.Player = &model.Player{
				FullName:    *apName,
				FirstTurn:   w.System.Clock.Turn + 1, // add.c: the next turn run is its first
				Nation:      nationID,
				NoblePoints: startNPs,
				JumpStart:   jumpStart,
			}

			if err := w.AddUnformed(pl.ID); err != nil { // add.c:add_unformed_sup
				return err
			}
			noble, err := w.NewChar(model.SubNone, id.Zero, startLoc, 100, pl.ID, model.LoyOath, 2, *apName)
			if err != nil {
				return err
			}
			if err := w.AddItem(noble.ID, sim.ItemGold, startGold); err != nil {
				return err
			}

			if diags := world.Check(w); len(diags) > 0 {
				for _, d := range diags {
					_, _ = fmt.Fprintln(stderr, d.String())
				}
				return fmt.Errorf("world check failed after add-player with %d diagnostic(s)", len(diags))
			}
			if err := store.Save(*apStore, w); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "added player %s (noble %s at %s, %d gold)\n",
				pl.ID, noble.ID, startLoc, startGold)
			return err
		},
	}

	rootCmd := &ff.Command{
		Name:        "rhorri",
		Usage:       "rhorri <subcommand> [flags]",
		ShortHelp:   "Olympia: The Age of Gods (TAG) engine",
		Flags:       rootFlags,
		Subcommands: []*ff.Command{versionCmd, checkCmd, mapgenCmd, addPlayerCmd, eatCmd, turnCmd, reportCmd},
	}

	err := rootCmd.ParseAndRun(ctx, args)
	if err == nil {
		return 0
	}
	if errors.Is(err, ff.ErrHelp) {
		_, _ = fmt.Fprintf(stdout, "%s\n", ffhelp.Command(rootCmd))
		return 0
	}
	if errors.Is(err, ff.ErrNoExec) {
		_, _ = fmt.Fprintf(stderr, "%s\n", ffhelp.Command(rootCmd))
		return 2
	}
	_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
	return 1
}
