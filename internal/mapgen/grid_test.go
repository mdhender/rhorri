// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"strings"
	"testing"

	"rhorri/internal/rng"
)

func TestGenerateGridDeterministic(t *testing.T) {
	opts := IslandOptions{Border: 2, Shelf: 2, TargetSize: 25}
	g1, err := GenerateGrid(rng.New(11, 22), 20, 20, 3, opts)
	if err != nil {
		t.Fatalf("GenerateGrid 1: %v", err)
	}
	g2, err := GenerateGrid(rng.New(11, 22), 20, 20, 3, opts)
	if err != nil {
		t.Fatalf("GenerateGrid 2: %v", err)
	}
	if g1.String() != g2.String() {
		t.Fatalf("grids with same seed differ")
	}

	// Verify border stays ocean.
	for y := range g1.Height {
		for x := range g1.Width {
			if y < 2 || y >= g1.Height-2 || x < 2 || x >= g1.Width-2 {
				if !IsOceanGlyph(g1.Cells[y][x]) {
					t.Errorf("border cell (%d,%d) = %q, want ocean", x, y, g1.Cells[y][x])
				}
			}
		}
	}

	// Verify land cells were placed and only valid terrain glyphs appear.
	land := 0
	for y := range g1.Height {
		for x := range g1.Width {
			c := g1.Cells[y][x]
			if !IsOceanGlyph(c) {
				land++
				switch c {
				case 'p', 'f', 'm', 'd', 's':
				default:
					t.Errorf("unexpected land glyph %q at (%d,%d)", c, x, y)
				}
			}
		}
	}
	if land == 0 {
		t.Fatalf("expected non-zero land cells")
	}
}

func TestAddIslandNoRoomReturnsError(t *testing.T) {
	// INTENT: island/island.c overwrites border/land when no open water remains;
	// AddIsland returns an explicit error instead.
	g, err := NewOceanGrid(4, 4, '.')
	if err != nil {
		t.Fatalf("NewOceanGrid: %v", err)
	}
	if _, err := g.AddIsland(rng.New(1, 2), IslandOptions{Border: 2, Shelf: 1, TargetSize: 5}); err == nil {
		t.Fatalf("expected error when border consumes entire grid")
	}
}

func TestParseGridRegionsCities(t *testing.T) {
	rawMap := strings.Join([]string{
		"........",
		"..ppff..",
		"..p*mf..",
		"..AAd...",
		"........",
	}, "\n")
	g, err := ParseGrid(strings.NewReader(rawMap))
	if err != nil {
		t.Fatalf("ParseGrid: %v", err)
	}
	if g.Width != 8 || g.Height != 5 {
		t.Fatalf("got %dx%d, want 8x5", g.Width, g.Height)
	}
	if g.Cells[2][3] != '*' {
		t.Errorf("expected city marker '*' at (3,2), got %q", g.Cells[2][3])
	}

	regs, err := ParseRegions(strings.NewReader("AA\tProvinia\n# comment\nsa Sea of Athens\n"))
	if err != nil {
		t.Fatalf("ParseRegions: %v", err)
	}
	if regs["AA"] != "Provinia" || regs["sa"] != "Sea of Athens" {
		t.Errorf("unexpected regions: %v", regs)
	}

	cities, err := ParseCities(strings.NewReader("Drassa\n\nHarn\n"))
	if err != nil {
		t.Fatalf("ParseCities: %v", err)
	}
	if len(cities) != 2 || cities[0] != "Drassa" || cities[1] != "Harn" {
		t.Errorf("unexpected cities: %v", cities)
	}
}
