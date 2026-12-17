// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package mapgen implements Olympia: TAG terrain grid generation, overworld map
// construction, special planes (Faery, Hades, Cloudlands), and initial world
// seeding directly into *world.World.
package mapgen

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"rhorri/internal/rng"
)

const (
	// MaxGridDim is the maximum width or height of an Olympia province grid
	// (province IDs are 10000 + row*100 + col for row, col in 0..99).
	MaxGridDim = 100

	distanceCap = 9
)

// Grid holds a 2D ASCII terrain map along with optional region and city name tables.
type Grid struct {
	Width   int
	Height  int
	Cells   [][]byte
	Regions map[string]string
	Cities  []string
}

// IslandOptions configures procedural island placement (island/island.c).
type IslandOptions struct {
	Border     int // ocean border width around map edges (default 2 when < 0)
	Shelf      int // continental shelf width around existing land (default 3 when < 0)
	TargetSize int // explicit island size in provinces; <= 0 draws random size
}

// DefaultIslandOptions returns the default options from island/island.c.
func DefaultIslandOptions() IslandOptions {
	return IslandOptions{
		Border: 2,
		Shelf:  3,
	}
}

// IsOceanGlyph reports whether c is one of the ocean glyphs recognized by both
// island/island.c and mapgen/mapgen.c.
func IsOceanGlyph(c byte) bool {
	switch c {
	case ';', ',', ':', '.', '~', ' ', '"', '\'':
		return true
	default:
		return false
	}
}

// NewOceanGrid creates a width x height grid filled with oceanGlyph (defaults to '.').
func NewOceanGrid(width, height int, oceanGlyph byte) (*Grid, error) {
	if width <= 0 || width > MaxGridDim || height <= 0 || height > MaxGridDim {
		return nil, fmt.Errorf("mapgen: grid dimensions %dx%d out of range [1, %d]", width, height, MaxGridDim)
	}
	if oceanGlyph == 0 {
		oceanGlyph = '.'
	}
	if !IsOceanGlyph(oceanGlyph) {
		return nil, fmt.Errorf("mapgen: %q is not a valid ocean glyph", oceanGlyph)
	}
	cells := make([][]byte, height)
	for y := range height {
		row := make([]byte, width)
		for x := range width {
			row[x] = oceanGlyph
		}
		cells[y] = row
	}
	return &Grid{
		Width:   width,
		Height:  height,
		Cells:   cells,
		Regions: make(map[string]string),
	}, nil
}

// ParseGrid reads a rectangular ASCII terrain map (mapgen/README).
func ParseGrid(r io.Reader) (*Grid, error) {
	sc := bufio.NewScanner(r)
	var rows [][]byte
	width := 0
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimRight(sc.Text(), "\r\n")
		if len(line) == 0 {
			continue
		}
		if width == 0 {
			width = len(line)
			if width > MaxGridDim {
				return nil, fmt.Errorf("mapgen: grid width %d exceeds max %d", width, MaxGridDim)
			}
		} else if len(line) != width {
			return nil, fmt.Errorf("mapgen: line %d has width %d, want %d", lineNo, len(line), width)
		}
		rows = append(rows, []byte(line))
		if len(rows) > MaxGridDim {
			return nil, fmt.Errorf("mapgen: grid height exceeds max %d", MaxGridDim)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("mapgen: read grid: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("mapgen: empty grid")
	}
	return &Grid{
		Width:   width,
		Height:  len(rows),
		Cells:   rows,
		Regions: make(map[string]string),
	}, nil
}

// ParseRegions parses a Regions table mapping two-letter codes to region names
// (mapgen/README).
func ParseRegions(r io.Reader) (map[string]string, error) {
	out := make(map[string]string)
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, "\t", 2)
		if len(fields) < 2 {
			fields = strings.SplitN(line, " ", 2)
		}
		if len(fields) < 2 {
			continue
		}
		code := strings.TrimSpace(fields[0])
		name := strings.TrimSpace(fields[1])
		if len(code) == 2 && name != "" {
			out[code] = name
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("mapgen: read regions: %w", err)
	}
	return out, nil
}

// ParseCities reads city names (one per non-empty line) for mapgen placement.
func ParseCities(r io.Reader) ([]string, error) {
	var out []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("mapgen: read cities: %w", err)
	}
	return out, nil
}

// String renders the grid as newline-terminated ASCII rows.
func (g *Grid) String() string {
	var b strings.Builder
	for _, row := range g.Cells {
		b.Write(row)
		b.WriteByte('\n')
	}
	return b.String()
}

type point struct {
	x, y int
}

type islandTerrainSpec struct {
	symbol     byte
	minSize    int
	maxSize    int
	targetProb int
	prob       int
}

// AddIsland places a single procedurally generated island onto g using r
// (island/island.c), returning the number of land provinces added.
//
// INTENT: island/island.c selects a seed cell even when max distance is 0
// (no open water remaining outside border/shelf), overwriting existing land or
// border cells. AddIsland returns an error when no eligible open-water cell exists.
func (g *Grid) AddIsland(r *rng.RNG, opts IslandOptions) (int, error) {
	if g == nil || g.Width == 0 || g.Height == 0 {
		return 0, fmt.Errorf("mapgen: empty grid")
	}
	if r == nil {
		return 0, fmt.Errorf("mapgen: nil RNG")
	}
	border := opts.Border
	if border < 0 {
		border = 0
	}
	shelf := opts.Shelf
	if shelf < 0 {
		shelf = 0
	}

	// Scratch classification grid: '~' open water, 'p' existing land, '_' excluded.
	working := make([][]byte, g.Height)
	ids := make([][]int, g.Height)
	for y := range g.Height {
		working[y] = make([]byte, g.Width)
		ids[y] = make([]int, g.Width)
		for x := range g.Width {
			if IsOceanGlyph(g.Cells[y][x]) {
				working[y][x] = '~'
			} else {
				working[y][x] = 'p'
			}
		}
	}

	// Exclude continental shelf around existing land.
	for y := range g.Height {
		for x := range g.Width {
			if working[y][x] == 'p' {
				markShelf(working, y, x, g.Height, g.Width, shelf)
			}
		}
	}

	// Exclude border strips along all four edges.
	for y := range g.Height {
		for x := 0; x < border && x < g.Width; x++ {
			if working[y][x] == '~' {
				working[y][x] = '_'
			}
			rx := g.Width - x - 1
			if working[y][rx] == '~' {
				working[y][rx] = '_'
			}
		}
	}
	for x := range g.Width {
		for y := 0; y < border && y < g.Height; y++ {
			if working[y][x] == '~' {
				working[y][x] = '_'
			}
			ry := g.Height - y - 1
			if working[ry][x] == '~' {
				working[ry][x] = '_'
			}
		}
	}

	// Compute Manhattan distance from non-open-water cells (capped at distanceCap).
	dist := computeWaterDistance(working, g.Height, g.Width)

	targetSize := opts.TargetSize
	if targetSize < 1 {
		for range 2 {
			for {
				v, err := r.Range(0, 99)
				if err != nil {
					return 0, err
				}
				if v == 0 {
					break
				}
				targetSize++
			}
		}
		if targetSize < 1 {
			targetSize = 1
		}
	}

	maxDist := 0
	count := 0
	for y := range g.Height {
		for x := range g.Width {
			if dist[y][x] > maxDist {
				maxDist = dist[y][x]
				count = 1
			} else if dist[y][x] == maxDist {
				count++
			}
		}
	}
	if maxDist == 0 || count == 0 {
		return 0, fmt.Errorf("mapgen: no eligible open-water cell for new island")
	}

	pick, err := r.Range(1, count)
	if err != nil {
		return 0, err
	}

	island := make([]point, 0, targetSize)
	for y := 0; y < g.Height && pick > 0; y++ {
		for x := 0; x < g.Width && pick > 0; x++ {
			if dist[y][x] == maxDist {
				pick--
				if pick == 0 {
					island = append(island, point{x: x, y: y})
					working[y][x] = 'o'
					g.Cells[y][x] = 'o'
					ids[y][x] = 0
				}
			}
		}
	}

	// Expand island outward into adjacent '~' cells.
	for len(island) < targetSize {
		expCount := 0
		for _, pt := range island {
			if pt.x > 0 && working[pt.y][pt.x-1] == '~' {
				expCount++
			}
			if pt.x < g.Width-1 && working[pt.y][pt.x+1] == '~' {
				expCount++
			}
			if pt.y > 0 && working[pt.y-1][pt.x] == '~' {
				expCount++
			}
			if pt.y < g.Height-1 && working[pt.y+1][pt.x] == '~' {
				expCount++
			}
		}
		if expCount == 0 {
			break
		}
		d, err := r.Range(0, expCount-1)
		if err != nil {
			return 0, err
		}
		var next point
		found := false
		for _, pt := range island {
			if pt.x > 0 && working[pt.y][pt.x-1] == '~' {
				if d == 0 {
					next = point{x: pt.x - 1, y: pt.y}
					found = true
					break
				}
				d--
			}
			if pt.x < g.Width-1 && working[pt.y][pt.x+1] == '~' {
				if d == 0 {
					next = point{x: pt.x + 1, y: pt.y}
					found = true
					break
				}
				d--
			}
			if pt.y > 0 && working[pt.y-1][pt.x] == '~' {
				if d == 0 {
					next = point{x: pt.x, y: pt.y - 1}
					found = true
					break
				}
				d--
			}
			if pt.y < g.Height-1 && working[pt.y+1][pt.x] == '~' {
				if d == 0 {
					next = point{x: pt.x, y: pt.y + 1}
					found = true
					break
				}
				d--
			}
		}
		if !found {
			break
		}
		idx := len(island)
		island = append(island, next)
		working[next.y][next.x] = 'o'
		g.Cells[next.y][next.x] = 'o'
		ids[next.y][next.x] = idx
	}

	// Paint terrain clusters across the island (island/island.c:377-482).
	terrains := []islandTerrainSpec{
		{symbol: 'p', minSize: 12, maxSize: 30, targetProb: 30},
		{symbol: 'f', minSize: 6, maxSize: 14, targetProb: 30},
		{symbol: 'm', minSize: 6, maxSize: 10, targetProb: 20},
		{symbol: 'd', minSize: 15, maxSize: 30, targetProb: 10},
		{symbol: 's', minSize: 1, maxSize: 3, targetProb: 10},
	}
	for i := range terrains {
		terrains[i].prob = terrains[i].minSize + terrains[i].maxSize
		div := gcd(terrains[i].targetProb, terrains[i].prob)
		terrains[i].targetProb /= div
		terrains[i].prob /= div
	}
	mult := 1
	for i := range terrains {
		mult = lcm(mult, terrains[i].prob)
	}
	totalWeight := 0
	for i := range terrains {
		terrains[i].targetProb *= mult / terrains[i].prob
		totalWeight += terrains[i].targetProb
	}

	o := len(island)
	size := 0
	terr := 0
	for o > 0 {
		clusterEnd := o
		o--
		d, err := r.Range(0, o)
		if err != nil {
			return 0, err
		}
		island[d], island[o] = island[o], island[d]
		ids[island[o].y][island[o].x] = o
		ids[island[d].y][island[d].x] = d

		if size < 1 {
			w, err := r.Range(1, totalWeight)
			if err != nil {
				return 0, err
			}
			for terr = 0; w > terrains[terr].targetProb; terr++ {
				w -= terrains[terr].targetProb
			}
			size, err = r.Range(terrains[terr].minSize, terrains[terr].maxSize)
			if err != nil {
				return 0, err
			}
		}

		sym := terrains[terr].symbol
		g.Cells[island[o].y][island[o].x] = sym
		working[island[o].y][island[o].x] = sym
		size--
		if size > o {
			size = o
		}

		for size > 0 {
			opt := 0
			for i := o; i < clusterEnd; i++ {
				pt := island[i]
				if pt.y > 0 && working[pt.y-1][pt.x] == 'o' {
					opt++
				}
				if pt.y < g.Height-1 && working[pt.y+1][pt.x] == 'o' {
					opt++
				}
				if pt.x > 0 && working[pt.y][pt.x-1] == 'o' {
					opt++
				}
				if pt.x < g.Width-1 && working[pt.y][pt.x+1] == 'o' {
					opt++
				}
			}
			if opt < 1 {
				break
			}
			d, err := r.Range(0, opt-1)
			if err != nil {
				return 0, err
			}
			chosen := -1
			for i := o; i < clusterEnd && chosen < 0; i++ {
				pt := island[i]
				if pt.y > 0 && working[pt.y-1][pt.x] == 'o' {
					if d == 0 {
						chosen = ids[pt.y-1][pt.x]
						break
					}
					d--
				}
				if pt.y < g.Height-1 && working[pt.y+1][pt.x] == 'o' {
					if d == 0 {
						chosen = ids[pt.y+1][pt.x]
						break
					}
					d--
				}
				if pt.x > 0 && working[pt.y][pt.x-1] == 'o' {
					if d == 0 {
						chosen = ids[pt.y][pt.x-1]
						break
					}
					d--
				}
				if pt.x < g.Width-1 && working[pt.y][pt.x+1] == 'o' {
					if d == 0 {
						chosen = ids[pt.y][pt.x+1]
						break
					}
					d--
				}
			}
			if chosen < 0 {
				break
			}
			o--
			size--
			island[chosen], island[o] = island[o], island[chosen]
			g.Cells[island[o].y][island[o].x] = sym
			working[island[o].y][island[o].x] = sym
			ids[island[o].y][island[o].x] = o
			ids[island[chosen].y][island[chosen].x] = chosen
		}
	}

	return len(island), nil
}

// GenerateGrid creates an ocean grid of size width x height and places up to
// islandCount procedural islands on it.
func GenerateGrid(r *rng.RNG, width, height, islandCount int, opts IslandOptions) (*Grid, error) {
	g, err := NewOceanGrid(width, height, '.')
	if err != nil {
		return nil, err
	}
	for range islandCount {
		if _, err := g.AddIsland(r, opts); err != nil {
			return nil, err
		}
	}
	return g, nil
}

func markShelf(working [][]byte, y, x, height, width, shelf int) {
	if shelf < 1 {
		return
	}
	queue := []struct {
		x, y, rem int
	}{{x: x, y: y, rem: shelf}}
	visited := make([][]int, height)
	for i := range height {
		visited[i] = make([]int, width)
		for j := range width {
			visited[i][j] = -1
		}
	}
	visited[y][x] = shelf
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if working[cur.y][cur.x] == '~' {
			working[cur.y][cur.x] = '_'
		}
		if cur.rem <= 0 {
			continue
		}
		for _, delta := range [][2]int{{0, -1}, {0, 1}, {-1, 0}, {1, 0}} {
			nx, ny := cur.x+delta[0], cur.y+delta[1]
			if nx >= 0 && nx < width && ny >= 0 && ny < height && visited[ny][nx] < cur.rem-1 {
				visited[ny][nx] = cur.rem - 1
				queue = append(queue, struct{ x, y, rem int }{x: nx, y: ny, rem: cur.rem - 1})
			}
		}
	}
}

func computeWaterDistance(working [][]byte, height, width int) [][]int {
	dist := make([][]int, height)
	var queue []point
	for y := range height {
		dist[y] = make([]int, width)
		for x := range width {
			if working[y][x] == '~' {
				dist[y][x] = distanceCap
			} else {
				dist[y][x] = 0
				queue = append(queue, point{x: x, y: y})
			}
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		nd := dist[cur.y][cur.x] + 1
		if nd >= distanceCap {
			continue
		}
		for _, delta := range [][2]int{{0, -1}, {0, 1}, {-1, 0}, {1, 0}} {
			nx, ny := cur.x+delta[0], cur.y+delta[1]
			if nx >= 0 && nx < width && ny >= 0 && ny < height && dist[ny][nx] > nd {
				dist[ny][nx] = nd
				queue = append(queue, point{x: nx, y: ny})
			}
		}
	}
	return dist
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func lcm(a, b int) int {
	return a / gcd(a, b) * b
}
