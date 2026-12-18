// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package mapgen

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

const (
	faerySize      = 10 // 11x11 grid (0..10), olympia/faery.c
	faeryNumCities = 10
	faeryPlayerID  = id.EntityID(204)

	hadesSize     = 6 // 7x7 grid (0..6), olympia/hades.c
	hadesPlayerID = id.EntityID(205)

	cloudSize = 4 // 5x5 grid (0..4), olympia/cloud.c

	skillNecromancyID = id.EntityID(3200)
	itemElvishArrowID = id.EntityID(39)
)

// CreateSpecialPlanes constructs Faery, Hades, and Cloudlands inside w.
func CreateSpecialPlanes(w *world.World) error {
	if err := CreateFaery(w); err != nil {
		return err
	}
	if err := CreateHades(w); err != nil {
		return err
	}
	return CreateCloudlands(w)
}

// CreateFaery builds the Faery plane, its cities, Faery hills linked to
// overworld regions, stone-circle gate, and the Faery NPC player
// (olympia/faery.c:create_faery).
func CreateFaery(w *world.World) error {
	if w == nil || w.System.RNG == nil {
		return fmt.Errorf("mapgen: create_faery: nil world or RNG")
	}
	if w.System.FaeryRegion != id.Zero {
		return fmt.Errorf("mapgen: create_faery: faery already exists (%s)", w.System.FaeryRegion)
	}
	r := w.System.RNG

	// Collect existing overworld regions and stone circles before adding Faery.
	existingRegions := w.BySubkind(model.SubRegion)
	existingCircles := w.BySubkind(model.SubStoneCir)

	reg, err := w.Alloc(model.KindLoc, model.SubRegion, false)
	if err != nil {
		return err
	}
	reg.Name = "Faery"
	w.System.FaeryRegion = reg.ID

	var grid [faerySize + 1][faerySize + 1]id.EntityID
	for row := 0; row <= faerySize; row++ {
		for col := 0; col <= faerySize; col++ {
			sk := model.SubForest
			name := "Forest"
			if row == 0 || row == faerySize || col == 0 || col == faerySize {
				sk = model.SubOcean
				name = "Ocean"
			}
			loc, err := w.Alloc(model.KindLoc, sk, false)
			if err != nil {
				return err
			}
			loc.Name = name
			loc.Loc = &model.Location{}
			if err := w.SetWhere(loc.ID, reg.ID); err != nil {
				return err
			}
			grid[row][col] = loc.ID
		}
	}

	// Wrapping NSEW exits (olympia/faery.c:61-84).
	for row := 0; row <= faerySize; row++ {
		for col := 0; col <= faerySize; col++ {
			north := grid[(row+faerySize)%(faerySize+1)][col]
			south := grid[(row+1)%(faerySize+1)][col]
			east := grid[row][(col+1)%(faerySize+1)]
			west := grid[row][(col+faerySize)%(faerySize+1)]
			cur := grid[row][col]
			if err := w.SetExit(cur, model.DirNorth, north); err != nil {
				return err
			}
			if err := w.SetExit(cur, model.DirEast, east); err != nil {
				return err
			}
			if err := w.SetExit(cur, model.DirSouth, south); err != nil {
				return err
			}
			if err := w.SetExit(cur, model.DirWest, west); err != nil {
				return err
			}
		}
	}

	// Stone circle in Faery linked by sealed gate to an overworld stone circle.
	if len(existingCircles) > 0 && len(reg.Here) > 0 {
		otherIdx, _ := r.Range(0, len(existingCircles)-1)
		locIdx, _ := r.Range(0, len(reg.Here)-1)
		ring, err := w.Alloc(model.KindLoc, model.SubStoneCir, false)
		if err != nil {
			return err
		}
		ring.Name = "Ring of stones"
		ring.Loc = &model.Location{}
		ring.Subloc = &model.Sublocation{}
		if err := w.SetWhere(ring.ID, reg.Here[locIdx]); err != nil {
			return err
		}
		key, _ := r.Range(111, 999)
		if _, err := w.CreateGate(ring.ID, existingCircles[otherIdx].ID, key); err != nil {
			return err
		}
	}

	// Faery hill for each existing land region (olympia/faery.c:141-181).
	used := make(map[id.EntityID]bool)
	for _, otherReg := range existingRegions {
		if otherReg.ID == reg.ID || otherReg.ID == w.System.HadesRegion || otherReg.ID == w.System.CloudRegion {
			continue
		}
		if len(otherReg.Here) == 0 {
			continue
		}
		pickIdx, _ := r.Range(0, len(otherReg.Here)-1)
		targetID := otherReg.Here[pickIdx]
		target, ok := w.Get(targetID)
		if !ok || target.Subkind == model.SubOcean {
			continue
		}

		fr, _ := r.Range(1, faerySize-1)
		fc, _ := r.Range(1, faerySize-1)
		faeryLocID := grid[fr][fc]

		hill, err := w.Alloc(model.KindLoc, model.SubFaeryHill, false)
		if err != nil {
			return err
		}
		hill.Name = "Faery hill"
		hill.Loc = &model.Location{}
		hill.Subloc = &model.Sublocation{
			LinkTo: []id.EntityID{targetID},
		}
		if err := w.SetWhere(hill.ID, faeryLocID); err != nil {
			return err
		}
		if target.Subloc == nil {
			target.Subloc = &model.Sublocation{}
		}
		target.Subloc.LinkFrom = append(target.Subloc.LinkFrom, hill.ID)
		used[faeryLocID] = true
	}

	// Faery cities on unused interior forest squares (olympia/faery.c:193-227).
	var avail []id.EntityID
	for row := 1; row < faerySize; row++ {
		for col := 1; col < faerySize; col++ {
			if !used[grid[row][col]] {
				avail = append(avail, grid[row][col])
			}
		}
	}
	shuffleEntityIDs(r, avail)
	for i := 0; i < len(avail) && i < faeryNumCities; i++ {
		city, err := w.Alloc(model.KindLoc, model.SubCity, true)
		if err != nil {
			return err
		}
		city.Name = "Faery city"
		city.Loc = &model.Location{}
		city.Subloc = &model.Sublocation{}
		if err := w.SetWhere(city.ID, avail[i]); err != nil {
			return err
		}
		step, _ := r.Range(0, 12)
		city.Trades = append(city.Trades, model.Trade{
			Kind: model.TradeProduce,
			Item: itemElvishArrowID,
			Qty:  10,
			Cost: 20 + step*5,
		})
	}

	// Faery NPC player (ID 204, olympia/faery.c:235).
	if err := ensureNPCPlayer(w, faeryPlayerID, "Faery player"); err != nil {
		return err
	}
	w.System.FaeryPlayer = faeryPlayerID
	return nil
}

// CreateHades builds the Hades underworld plane, the City of the Dead
// (teaching Necromancy), the Pit of Hades, graveyard links, and the King of
// Hades NPC player (olympia/hades.c:create_hades).
func CreateHades(w *world.World) error {
	if w == nil || w.System.RNG == nil {
		return fmt.Errorf("mapgen: create_hades: nil world or RNG")
	}
	if w.System.HadesRegion != id.Zero {
		return fmt.Errorf("mapgen: create_hades: hades already exists (%s)", w.System.HadesRegion)
	}
	r := w.System.RNG

	reg, err := w.Alloc(model.KindLoc, model.SubRegion, false)
	if err != nil {
		return err
	}
	reg.Name = "Hades"
	w.System.HadesRegion = reg.ID

	if err := ensureNPCPlayer(w, hadesPlayerID, "King of Hades"); err != nil {
		return err
	}
	w.System.HadesPlayer = hadesPlayerID

	var grid [hadesSize + 1][hadesSize + 1]id.EntityID
	for row := 0; row <= hadesSize; row++ {
		for col := 0; col <= hadesSize; col++ {
			loc, err := w.Alloc(model.KindLoc, model.SubUnder, false)
			if err != nil {
				return err
			}
			loc.Name = "Hades"
			loc.Loc = &model.Location{Hidden: true}
			if err := w.SetWhere(loc.ID, reg.ID); err != nil {
				return err
			}
			w.SetKnown(hadesPlayerID, loc.ID)
			grid[row][col] = loc.ID
		}
	}

	// Non-wrapping NSEW exits (olympia/hades.c:68-99).
	for row := 0; row <= hadesSize; row++ {
		for col := 0; col <= hadesSize; col++ {
			cur := grid[row][col]
			if row > 0 {
				if err := w.SetExit(cur, model.DirNorth, grid[row-1][col]); err != nil {
					return err
				}
			}
			if col < hadesSize {
				if err := w.SetExit(cur, model.DirEast, grid[row][col+1]); err != nil {
					return err
				}
			}
			if row < hadesSize {
				if err := w.SetExit(cur, model.DirSouth, grid[row+1][col]); err != nil {
					return err
				}
			}
			if col > 0 {
				if err := w.SetExit(cur, model.DirWest, grid[row][col-1]); err != nil {
					return err
				}
			}
		}
	}

	// Center city + Pit of Hades (olympia/hades.c:106-125).
	center := grid[hadesSize/2][hadesSize/2]
	city, err := w.Alloc(model.KindLoc, model.SubCity, true)
	if err != nil {
		return err
	}
	city.Name = "City of the Dead"
	city.Loc = &model.Location{}
	city.Subloc = &model.Sublocation{
		Teaches: []id.EntityID{skillNecromancyID},
	}
	if err := w.SetWhere(city.ID, center); err != nil {
		return err
	}
	w.SetKnown(hadesPlayerID, city.ID)

	pit, err := w.Alloc(model.KindLoc, model.SubHadesPit, false)
	if err != nil {
		return err
	}
	pit.Name = "Pit of Hades"
	pit.Loc = &model.Location{}
	pit.Subloc = &model.Sublocation{}
	if err := w.SetWhere(pit.ID, city.ID); err != nil {
		return err
	}
	w.SetKnown(hadesPlayerID, pit.ID)
	w.System.HadesPit = pit.ID

	// Dual-link every graveyard into Hades locations (excluding center).
	graves := w.BySubkind(model.SubGraveyard)
	graveIDs := make([]id.EntityID, 0, len(graves))
	for _, g := range graves {
		graveIDs = append(graveIDs, g.ID)
		w.SetKnown(hadesPlayerID, g.ID)
	}
	shuffleEntityIDs(r, graveIDs)

	idx := 0
	for idx < len(graveIDs) {
		for row := 0; row <= hadesSize && idx < len(graveIDs); row++ {
			for col := 0; col <= hadesSize && idx < len(graveIDs); col++ {
				if row == hadesSize/2 && col == hadesSize/2 {
					continue
				}
				gID := graveIDs[idx]
				hID := grid[row][col]
				ge, _ := w.Get(gID)
				he, _ := w.Get(hID)
				if ge.Subloc == nil {
					ge.Subloc = &model.Sublocation{}
				}
				ge.Subloc.LinkTo = append(ge.Subloc.LinkTo, hID)
				if he.Subloc == nil {
					he.Subloc = &model.Sublocation{}
				}
				he.Subloc.LinkFrom = append(he.Subloc.LinkFrom, gID)
				idx++
			}
		}
	}
	return nil
}

// CreateCloudlands builds the Cloudlands sky plane, its three cities (Nimbus,
// Aerovia, Stratos), corner stone-circle gates, and the Mt. Olympus UP/DOWN
// link (olympia/cloud.c:create_cloudlands).
func CreateCloudlands(w *world.World) error {
	if w == nil || w.System.RNG == nil {
		return fmt.Errorf("mapgen: create_cloudlands: nil world or RNG")
	}
	if w.System.CloudRegion != id.Zero {
		return fmt.Errorf("mapgen: create_cloudlands: cloudlands already exists (%s)", w.System.CloudRegion)
	}
	r := w.System.RNG

	reg, err := w.Alloc(model.KindLoc, model.SubRegion, false)
	if err != nil {
		return err
	}
	reg.Name = "Cloudlands"
	w.System.CloudRegion = reg.ID

	var grid [cloudSize + 1][cloudSize + 1]id.EntityID
	for row := 0; row <= cloudSize; row++ {
		for col := 0; col <= cloudSize; col++ {
			loc, err := w.Alloc(model.KindLoc, model.SubCloud, false)
			if err != nil {
				return err
			}
			loc.Name = "Cloud"
			loc.Loc = &model.Location{}
			if err := w.SetWhere(loc.ID, reg.ID); err != nil {
				return err
			}
			grid[row][col] = loc.ID
		}
	}

	// Non-wrapping NSEW exits (olympia/cloud.c:65-96).
	for row := 0; row <= cloudSize; row++ {
		for col := 0; col <= cloudSize; col++ {
			cur := grid[row][col]
			if row > 0 {
				if err := w.SetExit(cur, model.DirNorth, grid[row-1][col]); err != nil {
					return err
				}
			}
			if col < cloudSize {
				if err := w.SetExit(cur, model.DirEast, grid[row][col+1]); err != nil {
					return err
				}
			}
			if row < cloudSize {
				if err := w.SetExit(cur, model.DirSouth, grid[row+1][col]); err != nil {
					return err
				}
			}
			if col > 0 {
				if err := w.SetExit(cur, model.DirWest, grid[row][col-1]); err != nil {
					return err
				}
			}
		}
	}

	// Place Nimbus (1,1), Aerovia (2,3), and Stratos (3,0) (olympia/cloud.c:98-115).
	cloudCities := []struct {
		name     string
		row, col int
	}{
		{"Nimbus", 1, 1},
		{"Aerovia", 2, 3},
		{"Stratos", 3, 0},
	}
	for _, cc := range cloudCities {
		city, err := w.Alloc(model.KindLoc, model.SubCity, true)
		if err != nil {
			return err
		}
		city.Name = cc.name
		city.Loc = &model.Location{}
		city.Subloc = &model.Sublocation{}
		if err := w.SetWhere(city.ID, grid[cc.row][cc.col]); err != nil {
			return err
		}
	}

	// Corner gates to 4 stone circles if >= 4 exist (olympia/cloud.c:126-163).
	circles := w.BySubkind(model.SubStoneCir)
	if len(circles) >= 4 {
		circleIDs := make([]id.EntityID, len(circles))
		for i, c := range circles {
			circleIDs[i] = c.ID
		}
		shuffleEntityIDs(r, circleIDs)
		corners := [4]id.EntityID{
			grid[0][0],
			grid[cloudSize][0],
			grid[0][cloudSize],
			grid[cloudSize][cloudSize],
		}
		for i, corner := range corners {
			key, _ := r.Range(111, 999)
			if _, err := w.CreateGate(corner, circleIDs[i], key); err != nil {
				return err
			}
		}
	}

	// Link cloud (2,1) DOWN <-> Mt. Olympus UP (olympia/cloud.c:171-202).
	var olympus id.EntityID
	for _, m := range w.BySubkind(model.SubMountain) {
		if m.Name == "Mt. Olympus" {
			olympus = m.ID
			break
		}
		if olympus == id.Zero {
			olympus = m.ID
		}
	}
	if olympus != id.Zero {
		if err := w.SetExit(grid[2][1], model.DirDown, olympus); err != nil {
			return err
		}
		if err := w.SetExit(olympus, model.DirUp, grid[2][1]); err != nil {
			return err
		}
		// Anchor Cloudlands grid[0][0] above (row(olympus)-2, col(olympus)-1)
		// so float_cloudlands drifts from the initial Mt. Olympus position.
		mw, mh := w.System.MapWidth, w.System.MapHeight
		if mw <= 0 {
			mw = 100
		}
		if mh <= 0 {
			mh = 100
		}
		ar := ((world.RegionRow(olympus)-2)%mh + mh) % mh
		ac := ((world.RegionCol(olympus)-1)%mw + mw) % mw
		if anchor, err := world.RCToProvince(ar, ac); err == nil {
			if _, ok := w.Get(anchor); ok {
				w.System.CloudAnchor = anchor
			}
		}
		if w.System.CloudAnchor == id.Zero {
			w.System.CloudAnchor = olympus
		}
	}

	return nil
}

func ensureNPCPlayer(w *world.World, pid id.EntityID, name string) error {
	if _, exists := w.Get(pid); exists {
		return nil
	}
	return w.Add(&model.Entity{
		ID:      pid,
		Kind:    model.KindPlayer,
		Subkind: model.SubPlayerNPC,
		Name:    name,
		Player: &model.Player{
			Password: "noyoudont",
		},
	})
}

func shuffleEntityIDs(r interface{ Range(int, int) (int, error) }, list []id.EntityID) {
	for i := len(list) - 1; i > 0; i-- {
		j, _ := r.Range(0, i)
		list[i], list[j] = list[j], list[i]
	}
}

// IsSpecialPlane reports whether regID is Faery, Hades, or Cloudlands.
func IsSpecialPlane(w *world.World, regID id.EntityID) bool {
	if regID == id.Zero {
		return false
	}
	return slices.Contains([]id.EntityID{
		w.System.FaeryRegion,
		w.System.HadesRegion,
		w.System.CloudRegion,
	}, regID)
}
