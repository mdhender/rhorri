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
	// Reserve is the number of islands still to be placed after this one.
	// AddIsland keeps room for them: it never takes the last open water
	// they need, and it caps a random size at a fair share of the open water.
	Reserve int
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

	// INTENT: island/island.c draws a random size with mean 200 whatever the
	// map holds, so on the default 24x24 map the first island could fill the
	// open water and leave none for the islands its header says to pipe in
	// after it. A random size is capped at this island's share of the open
	// water left for it and the Reserve islands after it.
	eligible := 0
	for y := range g.Height {
		for x := range g.Width {
			if dist[y][x] > 0 {
				eligible++
			}
		}
	}
	if opts.TargetSize < 1 && opts.Reserve > 0 {
		targetSize = min(targetSize, max(1, eligible/(opts.Reserve+1)))
	}

	// Seed the island on the open water farthest from land (island.c). With
	// islands still to come, only cells that leave room for them qualify,
	// falling back to nearer water when no farthest cell does.
	var seeds []point
	for d := distanceCap; d > 0 && len(seeds) == 0; d-- {
		for y := range g.Height {
			for x := range g.Width {
				pt := point{x: x, y: y}
				if dist[y][x] == d && (opts.Reserve < 1 || g.islandRoom(opts.Reserve, border, shelf, &pt) >= opts.Reserve) {
					seeds = append(seeds, pt)
				}
			}
		}
	}
	if len(seeds) == 0 {
		if eligible == 0 {
			return 0, fmt.Errorf("mapgen: no eligible open-water cell for new island")
		}
		return 0, fmt.Errorf("mapgen: no open-water cell leaves room for %d more island(s)", opts.Reserve)
	}

	pick, err := r.Range(1, len(seeds))
	if err != nil {
		return 0, err
	}
	seed := seeds[pick-1]
	island := make([]point, 0, targetSize)
	island = append(island, seed)
	working[seed.y][seed.x] = 'o'
	g.Cells[seed.y][seed.x] = 'o'
	ids[seed.y][seed.x] = 0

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
		if opts.Reserve > 0 && g.islandRoom(opts.Reserve, border, shelf, &next) < opts.Reserve {
			// Keep this water for the islands still to come.
			working[next.y][next.x] = '_'
			continue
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

// GenerateGrid creates an ocean grid of size width x height and places
// islandCount procedural islands on it, keeping each island at least
// opts.Shelf cells of open water away from the others and opts.Border cells
// from the edges. It returns an error when the grid cannot hold that many
// islands with that spacing.
func GenerateGrid(r *rng.RNG, width, height, islandCount int, opts IslandOptions) (*Grid, error) {
	g, err := NewOceanGrid(width, height, '.')
	if err != nil {
		return nil, err
	}
	border, shelf := max(opts.Border, 0), max(opts.Shelf, 0)
	// INTENT: island/island.c lets shelf be 0, which lets islands touch and
	// merge into one landmass, and measures the shelf without the wrap that
	// BuildOverworld gives the map's edges, so with a border narrower than
	// half the shelf, islands come closer than the shelf (or touch) across
	// an edge. The shelf exists to keep islands apart, as this function
	// promises, so refuse both when there is more than one island.
	if islandCount > 1 && shelf < 1 {
		return nil, fmt.Errorf("mapgen: shelf %d lets islands touch; use a shelf of at least 1 for %d islands", shelf, islandCount)
	}
	if islandCount > 1 && 2*border+1 <= shelf {
		return nil, fmt.Errorf("mapgen: border %d is too narrow for shelf %d, because the map wraps at its edges; use a border of at least %d",
			border, shelf, (shelf+1)/2)
	}
	// islandRoom packs greedily, so its count is a lower bound: report it
	// as what placement found, not as the map's capacity.
	if room := g.islandRoom(islandCount, border, shelf, nil); room < islandCount {
		return nil, fmt.Errorf("mapgen: could not fit %d islands on a %dx%d map with border %d and shelf %d (found room for %d)",
			islandCount, width, height, border, shelf, room)
	}
	for i := range islandCount {
		opts.Reserve = islandCount - i - 1
		if _, err := g.AddIsland(r, opts); err != nil {
			return nil, err
		}
	}
	return g, nil
}

// islandRoom counts, up to limit, the one-province islands that still fit on
// g, more than shelf cells from all land and outside the border, if the cell
// at extra (when not nil) were land too. It places them greedily in row-major
// order, so a count of limit proves there is room for limit more islands.
func (g *Grid) islandRoom(limit, border, shelf int, extra *point) int {
	if limit < 1 {
		return 0
	}
	blocked := make([][]bool, g.Height)
	for y := range g.Height {
		blocked[y] = make([]bool, g.Width)
		for x := range g.Width {
			blocked[y][x] = x < border || y < border || x >= g.Width-border || y >= g.Height-border
		}
	}
	block := func(y, x int) {
		for dy := -shelf; dy <= shelf; dy++ {
			for dx := -shelf + abs(dy); dx <= shelf-abs(dy); dx++ {
				if ny, nx := y+dy, x+dx; ny >= 0 && ny < g.Height && nx >= 0 && nx < g.Width {
					blocked[ny][nx] = true
				}
			}
		}
	}
	for y := range g.Height {
		for x := range g.Width {
			if !IsOceanGlyph(g.Cells[y][x]) {
				block(y, x)
			}
		}
	}
	if extra != nil {
		block(extra.y, extra.x)
	}
	count := 0
	for y := range g.Height {
		for x := range g.Width {
			if !blocked[y][x] {
				count++
				if count >= limit {
					return count
				}
				block(y, x)
			}
		}
	}
	return count
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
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
