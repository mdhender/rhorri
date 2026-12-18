// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"strings"
	"testing"

	"rhorri/internal/rng"
	"rhorri/internal/world"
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

// TestGenerateWorldDefaultsSeeds1To100 places all four default islands for
// seeds 1-100 (seed 1 is the CLI default), keeps them inside the border and
// shelf apart, and builds a world that passes world.Check (Refs #62).
// INTENT: island/island.c draws sizes with mean 200 whatever the map holds,
// and its header pipes one run per wanted island; sizes are capped so every
// island fits.
func TestGenerateWorldDefaultsSeeds1To100(t *testing.T) {
	const width, height, islands, border, shelf = 24, 24, 4, 2, 2
	for seed := uint64(1); seed <= 100; seed++ {
		// GenerateWorld draws the grid first from world.New's RNG.
		w := world.New(seed, seed^0x9e3779b97f4a7c15)
		g, err := GenerateGrid(w.System.RNG, width, height, islands, IslandOptions{Border: border, Shelf: shelf})
		if err != nil {
			t.Fatalf("seed %d: GenerateGrid: %v", seed, err)
		}
		comp := landComponents(g)
		if n := countComponents(comp); n != islands {
			t.Fatalf("seed %d: %d islands, want %d\n%s", seed, n, islands, g)
		}
		for y := range g.Height {
			for x := range g.Width {
				if comp[y][x] < 0 {
					continue
				}
				if x < border || y < border || x >= width-border || y >= height-border {
					t.Fatalf("seed %d: land at (%d,%d) inside the border\n%s", seed, x, y, g)
				}
				// Land of another island must be more than shelf cells away.
				for dy := -shelf; dy <= shelf; dy++ {
					for dx := -shelf; dx <= shelf; dx++ {
						ny, nx := y+dy, x+dx
						if abs(dy)+abs(dx) > shelf || ny < 0 || nx < 0 || ny >= height || nx >= width {
							continue
						}
						if c := comp[ny][nx]; c >= 0 && c != comp[y][x] {
							t.Fatalf("seed %d: islands touch within shelf at (%d,%d)-(%d,%d)\n%s", seed, x, y, nx, ny, g)
						}
					}
				}
			}
		}
		// Config leaves a zero border and shelf at zero, so pass the CLI
		// defaults to build the same world as rhorri mapgen.
		if _, err := GenerateWorld(Config{Seed: seed, Border: border, Shelf: shelf}); err != nil {
			t.Fatalf("seed %d: GenerateWorld: %v", seed, err)
		}
	}
}

func TestGenerateGridRejectsImpossibleGeometry(t *testing.T) {
	// A 7x7 map with border 2 leaves a 3x3 interior. With shelf 2, islands
	// need three cells between them, so only two opposite corners fit.
	if _, err := GenerateGrid(rng.New(1, 2), 7, 7, 3, IslandOptions{Border: 2, Shelf: 2}); err == nil ||
		!strings.Contains(err.Error(), "could not fit 3 islands on a 7x7 map with border 2 and shelf 2 (found room for 2)") {
		t.Fatalf("GenerateGrid 7x7x3 err = %v, want room for 2 of 3", err)
	}
	// The room count is a greedy lower bound, so the message never claims
	// more: three islands fit on 9x6 at (2,2), (4,3) and (6,2), but the
	// greedy search finds two.
	if _, err := GenerateGrid(rng.New(1, 2), 9, 6, 3, IslandOptions{Border: 2, Shelf: 2}); err == nil ||
		strings.Contains(err.Error(), "has room for") || !strings.Contains(err.Error(), "found room for 2") {
		t.Fatalf("GenerateGrid 9x6x3 err = %v", err)
	}
	// Islands closer than the shelf merge or crowd each other: with no
	// shelf they can touch, and the map wraps at its edges, so a border
	// narrower than half the shelf brings islands within it across the edge.
	for _, c := range []struct {
		border, shelf int
		want          string
	}{
		{2, 0, "shelf 0 lets islands touch"},
		{0, 2, "border 0 is too narrow for shelf 2"},
		{1, 3, "border 1 is too narrow for shelf 3"},
	} {
		if _, err := GenerateGrid(rng.New(1, 2), 24, 24, 4, IslandOptions{Border: c.border, Shelf: c.shelf}); err == nil ||
			!strings.Contains(err.Error(), c.want) {
			t.Fatalf("border %d shelf %d: err = %v, want %q", c.border, c.shelf, err, c.want)
		}
	}
	// One island has nothing to keep apart from.
	if _, err := GenerateGrid(rng.New(1, 2), 24, 24, 1, IslandOptions{Border: 0, Shelf: 0}); err != nil {
		t.Fatalf("one island, border 0, shelf 0: %v", err)
	}
	g, err := GenerateGrid(rng.New(1, 2), 7, 7, 2, IslandOptions{Border: 2, Shelf: 2})
	if err != nil {
		t.Fatalf("GenerateGrid 7x7x2: %v", err)
	}
	if n := countComponents(landComponents(g)); n != 2 {
		t.Fatalf("7x7x2: %d islands, want 2\n%s", n, g)
	}
}

// landComponents labels each land cell with its island (4-connected); ocean is -1.
func landComponents(g *Grid) [][]int {
	comp := make([][]int, g.Height)
	for y := range g.Height {
		comp[y] = make([]int, g.Width)
		for x := range g.Width {
			comp[y][x] = -1
		}
	}
	n := 0
	for y := range g.Height {
		for x := range g.Width {
			if IsOceanGlyph(g.Cells[y][x]) || comp[y][x] >= 0 {
				continue
			}
			stack := []point{{x: x, y: y}}
			comp[y][x] = n
			for len(stack) > 0 {
				p := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				for _, d := range []point{{0, 1}, {0, -1}, {1, 0}, {-1, 0}} {
					nx, ny := p.x+d.x, p.y+d.y
					if nx >= 0 && ny >= 0 && nx < g.Width && ny < g.Height && comp[ny][nx] < 0 && !IsOceanGlyph(g.Cells[ny][nx]) {
						comp[ny][nx] = n
						stack = append(stack, point{x: nx, y: ny})
					}
				}
			}
			n++
		}
	}
	return comp
}

func countComponents(comp [][]int) int {
	n := 0
	for _, row := range comp {
		for _, c := range row {
			n = max(n, c+1)
		}
	}
	return n
}
