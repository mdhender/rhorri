// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"fmt"
	"os"

	"rhorri/internal/catalog"
	"rhorri/internal/world"
)

// Config configures a complete world generation and bootstrap run.
type Config struct {
	Seed          uint64
	Seed2         uint64 // defaults to Seed^0x9e3779b97f4a7c15 when 0
	Width         int    // procedural grid width (default 24 when <= 0)
	Height        int    // procedural grid height (default 24 when <= 0)
	Islands       int    // procedural island count (default 4 when <= 0)
	IslandSize    int    // target provinces per island (0 = random)
	Border        int    // ocean border width (default 2 when < 0)
	Shelf         int    // continental shelf width (default 2 when < 0)
	MapFile       string // optional authored ASCII map file (overrides procedural grid)
	RegionsFile   string // optional Regions table file
	CitiesFile    string // optional Cities list file
	SkipPlanes    bool   // skip Faery/Hades/Cloudlands if true
	SkipSeed      bool   // skip initial world seeding if true
	AllowResearch bool   // enable the GM-optional RESEARCH command
	// LostArtifactTies says what a destroyed artifact does to a monster
	// only it can defeat (zero value: keep the tie, as in the C).
	LostArtifactTies world.ArtifactTieRule
}

// GenerateWorld runs the complete Phase 2 pipeline:
// grid generation/parsing -> overworld -> special planes -> seeding -> world.Check.
func GenerateWorld(cfg Config) (*world.World, error) {
	seed2 := cfg.Seed2
	if seed2 == 0 {
		seed2 = cfg.Seed ^ 0x9e3779b97f4a7c15
	}
	w := world.New(cfg.Seed, seed2)
	w.System.AllowResearch = cfg.AllowResearch
	w.System.LostArtifactTies = cfg.LostArtifactTies

	var g *Grid
	var err error
	if cfg.MapFile != "" {
		f, err := os.Open(cfg.MapFile)
		if err != nil {
			return nil, fmt.Errorf("mapgen: open map file: %w", err)
		}
		defer f.Close()
		g, err = ParseGrid(f)
		if err != nil {
			return nil, err
		}
	} else {
		width := cfg.Width
		if width <= 0 {
			width = 24
		}
		height := cfg.Height
		if height <= 0 {
			height = 24
		}
		islands := cfg.Islands
		if islands <= 0 {
			islands = 4
		}
		border := cfg.Border
		if border < 0 {
			border = 2
		}
		shelf := cfg.Shelf
		if shelf < 0 {
			shelf = 2
		}
		g, err = GenerateGrid(w.System.RNG, width, height, islands, IslandOptions{
			Border:     border,
			Shelf:      shelf,
			TargetSize: cfg.IslandSize,
		})
		if err != nil {
			return nil, err
		}
	}

	if cfg.RegionsFile != "" {
		f, err := os.Open(cfg.RegionsFile)
		if err != nil {
			return nil, fmt.Errorf("mapgen: open regions file: %w", err)
		}
		defer f.Close()
		regs, err := ParseRegions(f)
		if err != nil {
			return nil, err
		}
		g.Regions = regs
	}
	if cfg.CitiesFile != "" {
		f, err := os.Open(cfg.CitiesFile)
		if err != nil {
			return nil, fmt.Errorf("mapgen: open cities file: %w", err)
		}
		defer f.Close()
		cities, err := ParseCities(f)
		if err != nil {
			return nil, err
		}
		g.Cities = cities
	}

	if err := BuildOverworld(w, g, OverworldOptions{}); err != nil {
		return nil, err
	}
	if !cfg.SkipPlanes {
		if err := CreateSpecialPlanes(w); err != nil {
			return nil, err
		}
	}
	if !cfg.SkipSeed {
		cat, err := catalog.Load()
		if err != nil {
			return nil, err
		}
		if err := SeedWorld(w, cat); err != nil {
			return nil, err
		}
	}

	if diags := world.Check(w); len(diags) > 0 {
		return nil, fmt.Errorf("mapgen: generated world failed integrity check (%d diagnostics, first: %s)", len(diags), diags[0])
	}
	return w, nil
}
