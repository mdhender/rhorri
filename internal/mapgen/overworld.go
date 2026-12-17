// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/rng"
	"rhorri/internal/world"
)

// OverworldOptions controls overworld map generation (mapgen/mapgen.c).
type OverworldOptions struct {
	DisableRoads        bool
	DisableGates        bool
	LandGateRings       int // default 2 when <= 0
	IslandGateRings     int // default 2 when <= 0
	RandomProvinceGates int // default max(1, landCount/20) when <= 0
}

type tile struct {
	row       int
	col       int
	id        id.EntityID
	raw       byte
	terrain   model.Subkind
	color     int
	seaLane   bool
	hidden    bool
	cityMark  bool
	regionTag string
	regionID  id.EntityID
	regionIdx int
	mark      bool
}

type regionGroup struct {
	id      id.EntityID
	name    string
	isOcean bool
	tiles   []*tile
}

type sublocSpec struct {
	terr    model.Subkind
	subkind model.Subkind
	weight  int
	hidden  int // 0=visible, 1=hidden, 2=random(0,1)
}

// locTable mirrors mapgen/mapgen.c:loc_table[].
var locTable = []sublocSpec{
	{model.SubDesert, model.SubCave, 10, 1},
	{model.SubDesert, model.SubOasis, 10, 2},
	{model.SubDesert, model.SubSandPit, 10, 2},

	{model.SubMountain, model.SubRuins, 10, 1},
	{model.SubMountain, model.SubCave, 10, 1},
	{model.SubMountain, model.SubYewGrove, 8, 2},
	{model.SubMountain, model.SubTreeCircle, 5, 1},
	{model.SubMountain, model.SubPits, 5, 1},
	{model.SubMountain, model.SubLair, 10, 2},
	{model.SubMountain, model.SubBattlefield, 6, 2},

	{model.SubSwamp, model.SubBog, 10, 2},
	{model.SubSwamp, model.SubPits, 10, 2},
	{model.SubSwamp, model.SubBattlefield, 6, 2},
	{model.SubSwamp, model.SubLair, 5, 2},

	{model.SubForest, model.SubRuins, 10, 1},
	{model.SubForest, model.SubRockyHill, 10, 0},
	{model.SubForest, model.SubTreeCircle, 10, 1},
	{model.SubForest, model.SubEnchForest, 8, 1},
	{model.SubForest, model.SubPasture, 5, 0},
	{model.SubForest, model.SubYewGrove, 10, 2},
	{model.SubForest, model.SubCave, 10, 1},
	{model.SubForest, model.SubMallornGrove, 9, 1},
	{model.SubForest, model.SubBattlefield, 6, 2},
	{model.SubForest, model.SubLair, 3, 1},

	{model.SubPlain, model.SubRuins, 10, 1},
	{model.SubPlain, model.SubPasture, 10, 0},
	{model.SubPlain, model.SubRockyHill, 10, 0},
	{model.SubPlain, model.SubSacredGrove, 6, 2},
	{model.SubPlain, model.SubTreeCircle, 6, 1},
	{model.SubPlain, model.SubPoppyField, 10, 0},
	{model.SubPlain, model.SubCave, 10, 1},
	{model.SubPlain, model.SubBattlefield, 6, 2},
}

// BuildOverworld converts g into regions, provinces, wrapping exits,
// sublocations, cities, roads, and gate networks directly inside w
// (mapgen/mapgen.c).
func BuildOverworld(w *world.World, g *Grid, opts OverworldOptions) error {
	if w == nil || w.System.RNG == nil {
		return fmt.Errorf("mapgen: world or RNG is nil")
	}
	if g == nil || g.Width == 0 || g.Height == 0 {
		return fmt.Errorf("mapgen: empty grid")
	}
	if g.Width > MaxGridDim || g.Height > MaxGridDim {
		return fmt.Errorf("mapgen: grid %dx%d exceeds max %d", g.Width, g.Height, MaxGridDim)
	}

	w.System.MapWidth = g.Width
	w.System.MapHeight = g.Height

	b := &overworldBuilder{
		w:        w,
		r:        w.System.RNG,
		g:        g,
		opts:     opts,
		tiles:    make([][]*tile, g.Height),
		cityPool: slices.Clone(g.Cities),
	}

	if err := b.buildTiles(); err != nil {
		return err
	}
	b.inferUnknownTerrain()
	if err := b.createProvincesAndExits(); err != nil {
		return err
	}
	if err := b.assignRegions(); err != nil {
		return err
	}
	if err := b.placeSublocations(); err != nil {
		return err
	}
	if err := b.makeIslands(); err != nil {
		return err
	}
	if err := b.makeGraveyards(); err != nil {
		return err
	}
	if !opts.DisableRoads {
		if err := b.makeRoads(); err != nil {
			return err
		}
	}
	if !opts.DisableGates {
		if err := b.makeGates(); err != nil {
			return err
		}
	}
	return nil
}

type overworldBuilder struct {
	w           *world.World
	r           *rng.RNG
	g           *Grid
	opts        OverworldOptions
	tiles       [][]*tile
	landTiles   []*tile
	oceanTiles  []*tile
	regions     []*regionGroup
	islands     []id.EntityID
	cityPool    []string
	cityCounter int
	roadNameCnt int
}

func (b *overworldBuilder) buildTiles() error {
	for row := range b.g.Height {
		b.tiles[row] = make([]*tile, b.g.Width)
		for col := 0; col < b.g.Width; col++ {
			c := b.g.Cells[row][col]
			if c == '#' {
				continue // impassable map hole
			}
			provID, err := world.RCToProvince(row, col)
			if err != nil {
				return err
			}
			t := &tile{
				row:       row,
				col:       col,
				id:        provID,
				raw:       c,
				regionIdx: -1,
			}

			// Detect two-letter region code present in g.Regions (mapgen/README).
			if col+1 < b.g.Width && len(b.g.Regions) > 0 {
				code := string([]byte{c, b.g.Cells[row][col+1]})
				if _, ok := b.g.Regions[code]; ok {
					t.regionTag = code
					t.terrain = model.SubNone // infer from neighbors
					b.tiles[row][col] = t
					// Second character of the two-letter code also infers terrain.
					col++
					nextID, err := world.RCToProvince(row, col)
					if err != nil {
						return err
					}
					b.tiles[row][col] = &tile{
						row:       row,
						col:       col,
						id:        nextID,
						raw:       b.g.Cells[row][col],
						terrain:   model.SubNone,
						regionIdx: -1,
					}
					continue
				}
			}

			switch c {
			case ';':
				t.seaLane = true
				t.terrain = model.SubOcean
				t.color = 1
			case ',':
				t.terrain = model.SubOcean
				t.color = 1
			case ':':
				t.seaLane = true
				t.terrain = model.SubOcean
				t.color = 2
			case '.':
				t.terrain = model.SubOcean
				t.color = 2
			case '~':
				t.seaLane = true
				t.terrain = model.SubOcean
				t.color = 3
			case ' ':
				t.terrain = model.SubOcean
				t.color = 3
			case '"':
				t.seaLane = true
				t.terrain = model.SubOcean
				t.color = 4
			case '\'':
				t.terrain = model.SubOcean
				t.color = 4
			case 'p':
				t.terrain = model.SubPlain
				t.color = 5
			case 'P':
				t.terrain = model.SubPlain
				t.color = 6
			case 'd':
				t.terrain = model.SubDesert
				t.color = 7
			case 'D':
				t.terrain = model.SubDesert
				t.color = 8
			case 'm', '^', 'v', '{', '}':
				t.terrain = model.SubMountain
				t.color = 9
			case 'M':
				t.terrain = model.SubMountain
				t.color = 10
			case 's', ']', '[':
				t.terrain = model.SubSwamp
				t.color = 11
			case 'S':
				t.terrain = model.SubSwamp
				t.color = 12
			case 'f':
				t.terrain = model.SubForest
				t.color = 13
			case 'F':
				t.terrain = model.SubForest
				t.color = 14
			case 'o':
				v, err := b.r.Range(1, 10)
				if err != nil {
					return err
				}
				switch {
				case v <= 3:
					t.terrain = model.SubForest
				case v <= 6:
					t.terrain = model.SubPlain
				case v <= 8:
					t.terrain = model.SubMountain
				case v == 9:
					t.terrain = model.SubSwamp
				default:
					t.terrain = model.SubDesert
				}
			case '*':
				t.cityMark = true
				t.terrain = model.SubNone
			case '?':
				t.hidden = true
				t.terrain = model.SubNone
			default:
				t.terrain = model.SubPlain
			}

			b.tiles[row][col] = t
		}
	}
	return nil
}

func (b *overworldBuilder) inferUnknownTerrain() {
	for row := range b.g.Height {
		for col := range b.g.Width {
			t := b.tiles[row][col]
			if t == nil || t.terrain != model.SubNone {
				continue
			}
			inferred := model.SubPlain
			inferredColor := 5
			// Prefer adjacent land tile if this is a city or hidden land marker;
			// otherwise take any adjacent resolved tile.
			for _, dir := range [][2]int{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
				nt := b.neighborNoWrap(row+dir[0], col+dir[1])
				if nt == nil || nt.terrain == model.SubNone {
					continue
				}
				if t.cityMark && nt.terrain == model.SubOcean {
					continue
				}
				inferred = nt.terrain
				inferredColor = nt.color
				break
			}
			t.terrain = inferred
			t.color = inferredColor
		}
	}
}

func (b *overworldBuilder) createProvincesAndExits() error {
	for row := range b.g.Height {
		for col := range b.g.Width {
			t := b.tiles[row][col]
			if t == nil {
				continue
			}
			e := &model.Entity{
				ID:      t.id,
				Kind:    model.KindLoc,
				Subkind: t.terrain,
				Name:    terrainDisplayName(t.terrain),
				Loc: &model.Location{
					Hidden:  t.hidden,
					SeaLane: t.seaLane,
				},
			}
			if err := b.w.Add(e); err != nil {
				return err
			}
			if t.terrain == model.SubOcean {
				b.oceanTiles = append(b.oceanTiles, t)
			} else {
				b.landTiles = append(b.landTiles, t)
			}
		}
	}

	// Wire wrapping NSEW exits (skipping '#' map holes).
	for row := range b.g.Height {
		for col := range b.g.Width {
			t := b.tiles[row][col]
			if t == nil {
				continue
			}
			n := b.neighborWrap(row-1, col)
			e := b.neighborWrap(row, col+1)
			s := b.neighborWrap(row+1, col)
			w := b.neighborWrap(row, col-1)

			if n != nil && n != t {
				if err := b.w.SetExit(t.id, model.DirNorth, n.id); err != nil {
					return err
				}
			}
			if e != nil && e != t {
				if err := b.w.SetExit(t.id, model.DirEast, e.id); err != nil {
					return err
				}
			}
			if s != nil && s != t {
				if err := b.w.SetExit(t.id, model.DirSouth, s.id); err != nil {
					return err
				}
			}
			if w != nil && w != t {
				if err := b.w.SetExit(t.id, model.DirWest, w.id); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (b *overworldBuilder) assignRegions() error {
	continentNum := 0
	seaNum := 0

	for row := range b.g.Height {
		for col := range b.g.Width {
			start := b.tiles[row][col]
			if start == nil || start.regionIdx >= 0 {
				continue
			}
			isOcean := start.terrain == model.SubOcean
			idx := len(b.regions)
			group := &regionGroup{isOcean: isOcean}

			// Flood-fill stopping at map edges (mapgen/README rule 7).
			queue := []*tile{start}
			start.regionIdx = idx
			var foundTag string
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				group.tiles = append(group.tiles, cur)
				if foundTag == "" && cur.regionTag != "" {
					foundTag = cur.regionTag
				}
				for _, delta := range [][2]int{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
					nt := b.neighborNoWrap(cur.row+delta[0], cur.col+delta[1])
					if nt == nil || nt.regionIdx >= 0 {
						continue
					}
					if isOcean {
						if nt.terrain != model.SubOcean || nt.color != start.color {
							continue
						}
					} else {
						if nt.terrain == model.SubOcean {
							continue
						}
					}
					nt.regionIdx = idx
					queue = append(queue, nt)
				}
			}

			if foundTag != "" {
				group.name = b.g.Regions[foundTag]
			} else if isOcean {
				seaNum++
				group.name = fmt.Sprintf("Sea %d", seaNum)
			} else {
				continentNum++
				group.name = fmt.Sprintf("Continent %d", continentNum)
			}

			regEnt, err := b.w.Alloc(model.KindLoc, model.SubRegion, false)
			if err != nil {
				return err
			}
			regEnt.Name = group.name
			group.id = regEnt.ID

			for _, t := range group.tiles {
				t.regionID = group.id
				if err := b.w.SetWhere(t.id, group.id); err != nil {
					return err
				}
			}
			b.regions = append(b.regions, group)
		}
	}
	return nil
}

func (b *overworldBuilder) placeSublocations() error {
	shuffled := slices.Clone(b.landTiles)
	b.shuffleTiles(shuffled)

	for _, t := range shuffled {
		// Place a city at '*' markers or ~1 in 15 land provinces.
		placeCity := t.cityMark
		if !placeCity {
			roll, err := b.r.Range(1, 15)
			if err != nil {
				return err
			}
			placeCity = roll == 1
		}
		if placeCity && b.w.CityHere(t.id) == id.Zero {
			if _, err := b.createCity(t, "", false); err != nil {
				return err
			}
		}

		// Up to 3 rolls at 35% for terrain-appropriate sublocations (mapgen.c:3178-3183).
		for range 3 {
			if b.r.Chance(35) {
				if err := b.makeAppropriateSubloc(t); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (b *overworldBuilder) createCity(t *tile, name string, major bool) (*model.Entity, error) {
	if name == "" {
		if len(b.cityPool) > 0 {
			name = b.cityPool[0]
			b.cityPool = b.cityPool[1:]
		} else {
			b.cityCounter++
			name = fmt.Sprintf("City %d", b.cityCounter)
		}
	}
	c, err := b.w.Alloc(model.KindLoc, model.SubCity, true)
	if err != nil {
		return nil, err
	}
	c.Name = name
	c.Loc = &model.Location{}
	c.Subloc = &model.Sublocation{Major: major}
	if err := b.w.SetWhere(c.ID, t.id); err != nil {
		return nil, err
	}
	return c, nil
}

func (b *overworldBuilder) createSubloc(t *tile, sk model.Subkind, hidden bool, name string) (*model.Entity, error) {
	sl, err := b.w.Alloc(model.KindLoc, sk, false)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = sublocDisplayName(sk)
	}
	sl.Name = name
	sl.Loc = &model.Location{Hidden: hidden}
	sl.Subloc = &model.Sublocation{}
	if err := b.w.SetWhere(sl.ID, t.id); err != nil {
		return nil, err
	}
	return sl, nil
}

func (b *overworldBuilder) makeAppropriateSubloc(t *tile) error {
	total := 0
	for _, spec := range locTable {
		if spec.terr == t.terrain {
			total += spec.weight
		}
	}
	if total <= 0 {
		return nil
	}
	roll, err := b.r.Range(1, total)
	if err != nil {
		return err
	}
	for _, spec := range locTable {
		if spec.terr != t.terrain {
			continue
		}
		roll -= spec.weight
		if roll <= 0 {
			hid := spec.hidden == 1
			if spec.hidden == 2 {
				v, err := b.r.Range(0, 1)
				if err != nil {
					return err
				}
				hid = v == 1
			}
			_, err := b.createSubloc(t, spec.subkind, hid, "")
			return err
		}
	}
	return nil
}

func (b *overworldBuilder) makeIslands() error {
	for _, t := range b.oceanTiles {
		if !b.r.Chance(15) {
			continue
		}
		v, err := b.r.Range(0, 1)
		if err != nil {
			return err
		}
		isl, err := b.createSubloc(t, model.SubIsland, v == 1, "Island")
		if err != nil {
			return err
		}
		b.islands = append(b.islands, isl.ID)
	}
	return nil
}

func (b *overworldBuilder) makeGraveyards() error {
	placed := 0
	for _, rg := range b.regions {
		if rg.isOcean || len(rg.tiles) < 10 {
			continue
		}
		cand := slices.Clone(rg.tiles)
		b.shuffleTiles(cand)
		n := len(cand) / 10
		for i := range n {
			v, err := b.r.Range(0, 1)
			if err != nil {
				return err
			}
			if _, err := b.createSubloc(cand[i], model.SubGraveyard, v == 1, "Graveyard"); err != nil {
				return err
			}
			placed++
		}
	}
	// Ensure at least one graveyard on small maps with land so Hades links work.
	if placed == 0 && len(b.landTiles) > 0 {
		idx, err := b.r.Range(0, len(b.landTiles)-1)
		if err != nil {
			return err
		}
		if _, err := b.createSubloc(b.landTiles[idx], model.SubGraveyard, false, "Graveyard"); err != nil {
			return err
		}
	}
	return nil
}

func (b *overworldBuilder) makeRoads() error {
	b.clearMarks()

	// 1. Bridge map holes ('#' cells) between opposing land neighbors.
	for row := range b.g.Height {
		for col := range b.g.Width {
			if b.tiles[row][col] != nil {
				continue
			}
			n := b.neighborNoWrap(row-1, col)
			s := b.neighborNoWrap(row+1, col)
			e := b.neighborNoWrap(row, col+1)
			w := b.neighborNoWrap(row, col-1)
			if n != nil && s != nil && n.terrain != model.SubOcean && s.terrain != model.SubOcean {
				if _, _, err := b.w.LinkRoads(n.id, s.id, b.nextRoadName(), true); err != nil {
					return err
				}
			} else if e != nil && w != nil && e.terrain != model.SubOcean && w.terrain != model.SubOcean {
				if _, _, err := b.w.LinkRoads(e.id, w.id, b.nextRoadName(), true); err != nil {
					return err
				}
			}
		}
	}

	// 2. Bridge diagonal land corners (~1 in 35 land provinces, mapgen.c:bridge_caddy_corners).
	for _, t := range b.landTiles {
		roll, err := b.r.Range(1, 35)
		if err != nil {
			return err
		}
		if roll != 35 || t.mark {
			continue
		}
		var diags []*tile
		for _, delta := range [][2]int{{-1, -1}, {-1, 1}, {1, 1}, {1, -1}} {
			nt := b.neighborNoWrap(t.row+delta[0], t.col+delta[1])
			if nt != nil && nt.terrain != model.SubOcean && !nt.mark {
				diags = append(diags, nt)
			}
		}
		if len(diags) == 0 {
			continue
		}
		pick, err := b.r.Range(0, len(diags)-1)
		if err != nil {
			return err
		}
		target := diags[pick]
		if _, _, err := b.w.LinkRoads(t.id, target.id, b.nextRoadName(), true); err != nil {
			return err
		}
		t.mark = true
		target.mark = true
	}

	// 3. Bridge coastal mountains (~1 in 7, mapgen.c:bridge_mountain_ports).
	for _, t := range b.landTiles {
		if t.terrain != model.SubMountain {
			continue
		}
		var waterAdj []*tile
		for _, delta := range [][2]int{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
			nt := b.neighborWrap(t.row+delta[0], t.col+delta[1])
			if nt != nil && nt.terrain == model.SubOcean {
				waterAdj = append(waterAdj, nt)
			}
		}
		if len(waterAdj) == 0 {
			continue
		}
		roll, err := b.r.Range(1, 7)
		if err != nil {
			return err
		}
		if roll != 7 {
			continue
		}
		pick, err := b.r.Range(0, len(waterAdj)-1)
		if err != nil {
			return err
		}
		seaNameRoll, err := b.r.Range(1, 3)
		if err != nil {
			return err
		}
		seaName := "Narrow channel"
		switch seaNameRoll {
		case 2:
			seaName = "Rocky channel"
		case 3:
			seaName = "Secret sea route"
		}
		if _, _, err := b.w.LinkRoads(t.id, waterAdj[pick].id, seaName, true); err != nil {
			return err
		}
	}

	return nil
}

func (b *overworldBuilder) makeGates() error {
	if len(b.landTiles) == 0 {
		return nil
	}

	// 1. Stone circles: one hidden Ring of Stones per land region (mapgen.c:gate_stone_circles).
	var circles []id.EntityID
	for _, rg := range b.regions {
		if rg.isOcean || len(rg.tiles) == 0 {
			continue
		}
		idx, err := b.r.Range(0, len(rg.tiles)-1)
		if err != nil {
			return err
		}
		sc, err := b.createSubloc(rg.tiles[idx], model.SubStoneCir, true, "Ring of stones")
		if err != nil {
			return err
		}
		circles = append(circles, sc.ID)
	}

	// Cross-link stone circles when >= 3 exist (guarding against < 3 infinite loop).
	if len(circles) >= 3 {
		for i, cID := range circles {
			first := b.pickOtherID(circles, i, -1)
			second := b.pickOtherID(circles, i, first)
			k1, _ := b.r.Range(111, 333)
			k2, _ := b.r.Range(111, 333)
			if _, err := b.w.CreateGate(cID, circles[first], k1); err != nil {
				return err
			}
			if _, err := b.w.CreateGate(cID, circles[second], k2); err != nil {
				return err
			}
		}
	}

	// Each stone circle gets up to 5 gates to random land provinces.
	perCircle := min(5, len(b.landTiles))
	for _, cID := range circles {
		for range perCircle {
			destIdx, err := b.r.Range(0, len(b.landTiles)-1)
			if err != nil {
				return err
			}
			key := 0
			if sealed, _ := b.r.Range(0, 1); sealed == 1 {
				key, _ = b.r.Range(111, 333)
			}
			if _, err := b.w.CreateGate(cID, b.landTiles[destIdx].id, key); err != nil {
				return err
			}
		}
	}

	// 2. Continental tour ring (mapgen.c:gate_continental_tour).
	var tour []*tile
	for _, rg := range b.regions {
		if rg.isOcean || len(rg.tiles) == 0 {
			continue
		}
		idx, err := b.r.Range(0, len(rg.tiles)-1)
		if err != nil {
			return err
		}
		tour = append(tour, rg.tiles[idx])
	}
	b.shuffleTiles(tour)
	if len(tour) >= 2 {
		for i := 0; i < len(tour)-1; i++ {
			if _, err := b.w.CreateGate(tour[i].id, tour[i+1].id, 0); err != nil {
				return err
			}
		}
		key, _ := b.r.Range(111, 333)
		if _, err := b.w.CreateGate(tour[len(tour)-1].id, tour[0].id, key); err != nil {
			return err
		}
	}

	// 3. Land gate rings (mapgen.c:gate_land_ring).
	landRings := b.opts.LandGateRings
	if landRings <= 0 {
		landRings = 2
	}
	if len(b.landTiles) >= 2 {
		for range landRings {
			ringLen, _ := b.r.Range(5, 10)
			if ringLen > len(b.landTiles) {
				ringLen = len(b.landTiles)
			}
			pool := slices.Clone(b.landTiles)
			b.shuffleTiles(pool)
			for i := range ringLen {
				next := (i + 1) % ringLen
				if _, err := b.w.CreateGate(pool[i].id, pool[next].id, 0); err != nil {
					return err
				}
			}
		}
	}

	// 4. Island gate rings (mapgen.c:gate_link_islands).
	islRings := b.opts.IslandGateRings
	if islRings <= 0 {
		islRings = 2
	}
	if len(b.islands) >= 2 {
		for range islRings {
			ringLen, _ := b.r.Range(5, 10)
			if ringLen > len(b.islands) {
				ringLen = len(b.islands)
			}
			pool := slices.Clone(b.islands)
			b.shuffleIDs(pool)
			for i := range ringLen {
				next := (i + 1) % ringLen
				if _, err := b.w.CreateGate(pool[i], pool[next], 0); err != nil {
					return err
				}
			}
		}
	}

	// 5. Random province-to-province gates (mapgen.c:random_province_gates).
	randGates := b.opts.RandomProvinceGates
	if randGates <= 0 {
		randGates = max(1, len(b.landTiles)/20)
	}
	if len(b.landTiles) >= 2 {
		for range randGates {
			a, _ := b.r.Range(0, len(b.landTiles)-1)
			c, _ := b.r.Range(0, len(b.landTiles)-1)
			if a == c {
				c = (c + 1) % len(b.landTiles)
			}
			if _, err := b.w.CreateGate(b.landTiles[a].id, b.landTiles[c].id, 0); err != nil {
				return err
			}
		}
	}

	return nil
}

func (b *overworldBuilder) pickOtherID(list []id.EntityID, avoid1, avoid2 int) int {
	for {
		idx, _ := b.r.Range(0, len(list)-1)
		if idx != avoid1 && idx != avoid2 {
			return idx
		}
	}
}

func (b *overworldBuilder) nextRoadName() string {
	names := [...]string{"Secret pass", "Secret route", "Old road"}
	name := names[b.roadNameCnt%len(names)]
	b.roadNameCnt++
	return name
}

func (b *overworldBuilder) clearMarks() {
	for row := range b.g.Height {
		for col := range b.g.Width {
			if b.tiles[row][col] != nil {
				b.tiles[row][col].mark = false
			}
		}
	}
}

func (b *overworldBuilder) neighborNoWrap(row, col int) *tile {
	if row < 0 || row >= b.g.Height || col < 0 || col >= b.g.Width {
		return nil
	}
	return b.tiles[row][col]
}

func (b *overworldBuilder) neighborWrap(row, col int) *tile {
	r := (row + b.g.Height) % b.g.Height
	c := (col + b.g.Width) % b.g.Width
	return b.tiles[r][c]
}

func (b *overworldBuilder) shuffleTiles(list []*tile) {
	for i := len(list) - 1; i > 0; i-- {
		j, _ := b.r.Range(0, i)
		list[i], list[j] = list[j], list[i]
	}
}

func (b *overworldBuilder) shuffleIDs(list []id.EntityID) {
	for i := len(list) - 1; i > 0; i-- {
		j, _ := b.r.Range(0, i)
		list[i], list[j] = list[j], list[i]
	}
}

func terrainDisplayName(sk model.Subkind) string {
	switch sk {
	case model.SubOcean:
		return "Ocean"
	case model.SubForest:
		return "Forest"
	case model.SubPlain:
		return "Plain"
	case model.SubMountain:
		return "Mountain"
	case model.SubDesert:
		return "Desert"
	case model.SubSwamp:
		return "Swamp"
	default:
		return sk.String()
	}
}

func sublocDisplayName(sk model.Subkind) string {
	switch sk {
	case model.SubIsland:
		return "Island"
	case model.SubStoneCir:
		return "Ring of stones"
	case model.SubMallornGrove:
		return "Mallorn grove"
	case model.SubBog:
		return "Bog"
	case model.SubCave:
		return "Cave"
	case model.SubCity:
		return "City"
	case model.SubLair:
		return "Lair"
	case model.SubGraveyard:
		return "Graveyard"
	case model.SubRuins:
		return "Ruins"
	case model.SubBattlefield:
		return "Battlefield"
	case model.SubEnchForest:
		return "Enchanted forest"
	case model.SubRockyHill:
		return "Rocky hill"
	case model.SubTreeCircle:
		return "Circle of trees"
	case model.SubPits:
		return "Pits"
	case model.SubPasture:
		return "Pasture"
	case model.SubOasis:
		return "Oasis"
	case model.SubYewGrove:
		return "Yew grove"
	case model.SubSandPit:
		return "Sand pit"
	case model.SubSacredGrove:
		return "Sacred grove"
	case model.SubPoppyField:
		return "Poppy field"
	default:
		return sk.String()
	}
}
