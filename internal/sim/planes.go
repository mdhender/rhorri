// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

const (
	skillTimeidID   = id.EntityID(2300)
	itemElfID       = id.EntityID(25)
	progElf         = 8 // PROG_elf in olympia/oly.h
	useKeyFaery     = 8 // use_faery_stone in olympia/oly.h
	cloudGridSize   = 4 // SZ in olympia/cloud.c (5x5 grid: 0..4)
	cloudFloatTries = 100
	faeryHuntTarget = 15
)

func (e *Engine) registerPlanesSubsystem() {
	e.OnPostMonth(func(eng *Engine) {
		FloatCloudlands(eng)
		ChangeFaeryHills(eng)
		UpdateFaery(eng)
	})
}

func isWildLandTerrain(sk model.Subkind) bool {
	return sk >= model.SubForest && sk <= model.SubSwamp
}

// InSpecialPlane reports whether loc is in Faery, Hades, or the Cloudlands
// (in_faery, in_hades, in_clouds in olympia/oly.h).
func InSpecialPlane(w *world.World, loc id.EntityID) bool {
	reg := w.Region(loc)
	if reg == id.Zero {
		return false
	}
	return reg == w.System.FaeryRegion || reg == w.System.HadesRegion || reg == w.System.CloudRegion
}

func provinceHasSubkind(w *world.World, prov id.EntityID, sk model.Subkind) bool {
	pe, ok := w.Get(prov)
	if !ok {
		return false
	}
	for _, cid := range pe.Here {
		if ce, ok := w.Get(cid); ok && ce.Kind == model.KindLoc && ce.Subkind == sk {
			return true
		}
	}
	if pe.Subloc != nil {
		for _, lf := range pe.Subloc.LinkFrom {
			if le, ok := w.Get(lf); ok && le.Subkind == sk {
				return true
			}
		}
	}
	return false
}

// IsFaeryHillOpen reports whether a Faery hill currently has exits (placed in
// a Faery province or linked to an overworld province).
func IsFaeryHillOpen(w *world.World, hillID id.EntityID) bool {
	return len(w.ExitsFromLoc(id.Zero, hillID)) > 0
}

// CloseFaeryHill disconnects a Faery hill from the overworld and parks it
// floating inside FaeryRegion (olympia/day.c:close_faery_hill).
func CloseFaeryHill(e *Engine, hillID id.EntityID) {
	w := e.World
	hill, ok := w.Get(hillID)
	if !ok || hill.Subkind != model.SubFaeryHill {
		return
	}
	if w.System.FaeryRegion != id.Zero {
		_ = w.SetWhere(hillID, w.System.FaeryRegion)
	}
	if hill.Subloc == nil {
		return
	}
	for _, dest := range slices.Clone(hill.Subloc.LinkTo) {
		if de, ok := w.Get(dest); ok && de.Subloc != nil {
			de.Subloc.LinkFrom = slices.DeleteFunc(de.Subloc.LinkFrom, func(x id.EntityID) bool {
				return x == hillID
			})
			e.emit(dest, model.EventGeneral, "faery_hill_disappears",
				fmt.Sprintf("%s disappears.", hill.Name),
				map[string]any{"hill": hillID.Code(), "where": dest.Code()})
		}
	}
	hill.Subloc.LinkTo = nil
}

func pickFaeryHillDest(w *world.World) id.EntityID {
	if w.System.FaeryRegion == id.Zero {
		return id.Zero
	}
	var dest id.EntityID
	sum := 0
	for _, loc := range w.ByKind(model.KindLoc) {
		if world.LocDepthOf(loc.Kind, loc.Subkind) != model.DepthProvince {
			continue
		}
		if w.Region(loc.ID) != w.System.FaeryRegion {
			continue
		}
		if !isWildLandTerrain(loc.Subkind) {
			continue
		}
		if provinceHasSubkind(w, loc.ID, model.SubFaeryHill) || provinceHasSubkind(w, loc.ID, model.SubCity) {
			continue
		}
		sum++
		if roll, err := w.System.RNG.Range(1, sum); err == nil && roll == 1 {
			dest = loc.ID
		}
	}
	return dest
}

func pickOverworldWilderness(w *world.World) id.EntityID {
	var dest id.EntityID
	sum := 0
	for _, loc := range w.ByKind(model.KindLoc) {
		if world.LocDepthOf(loc.Kind, loc.Subkind) != model.DepthProvince {
			continue
		}
		if InSpecialPlane(w, loc.ID) {
			continue
		}
		if !isWildLandTerrain(loc.Subkind) {
			continue
		}
		if provinceHasSubkind(w, loc.ID, model.SubFaeryHill) || provinceHasSubkind(w, loc.ID, model.SubCity) {
			continue
		}
		if w.HasItem(loc.ID, ItemPeasant) > 100 {
			continue
		}
		sum++
		if roll, err := w.System.RNG.Range(1, sum); err == nil && roll == 1 {
			dest = loc.ID
		}
	}
	return dest
}

func linkFaeryHill(e *Engine, hillID, faeryProv, overworldProv id.EntityID) bool {
	w := e.World
	hill, ok1 := w.Get(hillID)
	ov, ok2 := w.Get(overworldProv)
	if !ok1 || !ok2 {
		return false
	}
	if err := w.SetWhere(hillID, faeryProv); err != nil {
		return false
	}
	if hill.Subloc == nil {
		hill.Subloc = &model.Sublocation{}
	}
	if ov.Subloc == nil {
		ov.Subloc = &model.Sublocation{}
	}
	if !slices.Contains(hill.Subloc.LinkTo, overworldProv) {
		hill.Subloc.LinkTo = append(hill.Subloc.LinkTo, overworldProv)
	}
	if !slices.Contains(ov.Subloc.LinkFrom, hillID) {
		ov.Subloc.LinkFrom = append(ov.Subloc.LinkFrom, hillID)
	}
	return true
}

// OpenFaeryHill places hillID in a free Faery province and links it to a
// random wilderness province in the overworld (olympia/day.c:open_faery_hill).
func OpenFaeryHill(e *Engine, hillID id.EntityID) bool {
	w := e.World
	hill, ok := w.Get(hillID)
	if !ok || hill.Subkind != model.SubFaeryHill {
		return false
	}
	faeryDest := pickFaeryHillDest(w)
	if faeryDest == id.Zero {
		return false
	}
	overworldDest := pickOverworldWilderness(w)
	if overworldDest == id.Zero {
		return false
	}
	if !linkFaeryHill(e, hillID, faeryDest, overworldDest) {
		return false
	}
	e.emit(overworldDest, model.EventGeneral, "faery_hill_appears",
		fmt.Sprintf("%s appears here.", hill.Name),
		map[string]any{"hill": hillID.Code(), "where": overworldDest.Code()})

	// INTENT: olympia/day.c:2792 passes `where` (the empty Faery hill) to
	// do_wild_hunt instead of `dest2` (the overworld province where the hill
	// appeared), contradicting olympia/faery.c:491 which rides through the
	// overworld province. Ride through overworldDest.
	if roll, err := w.System.RNG.Range(1, 20); err == nil && roll == 20 {
		e.emit(overworldDest, model.EventGeneral, "wild_hunt_music",
			"Hollow laughter and enchanting music fill the air!",
			map[string]any{"where": overworldDest.Code()})
		DoWildHunt(e, overworldDest)
	}
	return true
}

// LinkOpener summons a closed Faery hill to overworld wilderness province
// where (olympia/faery.c:link_opener).
func LinkOpener(e *Engine, who, where id.EntityID) bool {
	w := e.World
	we, ok := w.Get(where)
	if !ok ||
		world.LocDepthOf(we.Kind, we.Subkind) != model.DepthProvince ||
		!isWildLandTerrain(we.Subkind) ||
		InSpecialPlane(w, where) ||
		provinceHasSubkind(w, where, model.SubFaeryHill) ||
		provinceHasSubkind(w, where, model.SubCity) ||
		w.HasItem(where, ItemPeasant) > 100 {
		msg := "A hill briefly appears but then fades away."
		e.emit(where, model.EventGeneral, "faery_hill_fades", msg, map[string]any{"where": where.Code()})
		e.emit(who, model.EventGeneral, "faery_hill_fades", msg, map[string]any{"where": where.Code()})
		return false
	}

	var hillID id.EntityID
	for _, h := range w.BySubkind(model.SubFaeryHill) {
		if !IsFaeryHillOpen(w, h.ID) {
			hillID = h.ID
			break
		}
	}
	if hillID == id.Zero {
		e.emit(who, model.EventGeneral, "faery_stone_fizzles",
			"The stone glows and fizzles but nothing happens.", nil)
		return false
	}

	faeryDest := pickFaeryHillDest(w)
	if faeryDest == id.Zero {
		e.emit(who, model.EventGeneral, "faery_stone_fizzles",
			"The stone glows and fizzles but nothing happens.", nil)
		return false
	}
	if !linkFaeryHill(e, hillID, faeryDest, where) {
		return false
	}
	hill, _ := w.Get(hillID)
	e.emit(who, model.EventGeneral, "faery_hill_summoned",
		fmt.Sprintf("The stone glows brightly and %s appears here!", hill.Name),
		map[string]any{"hill": hillID.Code(), "where": where.Code()})
	e.emit(where, model.EventGeneral, "faery_hill_appears",
		fmt.Sprintf("%s appears here.", hill.Name),
		map[string]any{"hill": hillID.Code(), "where": where.Code()})

	if roll, err := w.System.RNG.Range(1, 20); err == nil && roll == 20 {
		e.emit(where, model.EventGeneral, "wild_hunt_music",
			"Hollow laughter and enchanting music fill the air!",
			map[string]any{"where": where.Code()})
		DoWildHunt(e, where)
	}
	return true
}

// ChangeFaeryHills randomly closes open Faery hills and re-opens closed ones
// at month end (olympia/day.c:change_faery_hills).
func ChangeFaeryHills(e *Engine) {
	w := e.World
	if w.System.FaeryRegion == id.Zero {
		return
	}
	hills := w.BySubkind(model.SubFaeryHill)
	if len(hills) == 0 {
		return
	}
	for _, h := range hills {
		if IsFaeryHillOpen(w, h.ID) {
			if roll, err := w.System.RNG.Range(1, 2); err == nil && roll == 1 {
				CloseFaeryHill(e, h.ID)
			}
		}
		if !IsFaeryHillOpen(w, h.ID) {
			if roll, err := w.System.RNG.Range(1, 2); err == nil && roll == 1 {
				OpenFaeryHill(e, h.ID)
			}
		}
	}
}

func hasChargedFaeryStone(w *world.World, who id.EntityID) bool {
	ent, ok := w.Get(who)
	if !ok {
		return false
	}
	for _, it := range ent.Items {
		if it.Qty < 1 {
			continue
		}
		if ie, ok := w.Get(it.Item); ok && ie.Item != nil && ie.Item.Magic != nil &&
			ie.Item.Magic.UseKey == useKeyFaery && ie.Item.Magic.OrbUseCount > 0 {
			return true
		}
	}
	return false
}

// IsProtectedInFaery reports whether who has personal protection from Faery
// Hunts and the Wild Hunt: Priest of Timeid, a charged Elfstone
// (ArtProtFaery), or a charged legacy faery stone (olympia/faery.c, npc.c).
func IsProtectedInFaery(w *world.World, who id.EntityID) bool {
	if w.HasSkill(who, skillTimeidID) == model.SkillKnown {
		return true
	}
	if w.HasArtifact(who, model.ArtProtFaery, 0, 0, true) != id.Zero {
		return true
	}
	return hasChargedFaeryStone(w, who)
}

// DoWildHunt rides through province where and snatches one unprotected noble
// at random, stripping companions and men and depositing the noble in an
// unoccupied Faery land province (olympia/faery.c:do_wild_hunt).
func DoWildHunt(e *Engine, where id.EntityID) id.EntityID {
	w := e.World
	if w.System.FaeryRegion == id.Zero {
		return id.Zero
	}
	pe, ok := w.Get(where)
	if !ok {
		return id.Zero
	}

	// INTENT: olympia/faery.c:337 checks has_artifact(i, ART_PROT_FAERY, ...)
	// on the stack leader `i` instead of the stacked noble `j`, leaving
	// stacked nobles with Elfstones unprotected. Check each noble j directly.
	var target id.EntityID
	count := 0
	for _, child := range pe.Here {
		ce, ok := w.Get(child)
		if !ok || ce.Kind != model.KindChar {
			continue
		}
		for _, member := range w.StackMembers(child) {
			if IsProtectedInFaery(w, member) {
				continue
			}
			count++
			if roll, err := w.System.RNG.Range(1, count); err == nil && roll == 1 {
				target = member
			}
		}
	}
	if target == id.Zero {
		return id.Zero
	}

	te, _ := w.Get(target)
	e.emit(target, model.EventGeneral, "wild_hunt_snatch",
		"The Wild Hunt rides through the province and snatches you up!",
		map[string]any{"where": where.Code()})
	e.emit(where, model.EventGeneral, "wild_hunt_snatch",
		fmt.Sprintf("The Wild Hunt rides through the province! The leader snatches up %s!", te.Name),
		map[string]any{"who": target.Code(), "where": where.Code()})

	// Collect candidate empty non-ocean Faery provinces.
	// INTENT: olympia/faery.c:364-376 checks subkind(where) instead of
	// subkind(dest), scans loop_here(i, j) with loop counter i instead of
	// dest, and omits `break` on success — so i always reaches 1000 and the
	// Wild Hunt never takes anyone to Faery. Pick a valid empty Faery land
	// province cleanly.
	var faeryProvs []id.EntityID
	if reg, ok := w.Get(w.System.FaeryRegion); ok {
		for _, locID := range reg.Here {
			le, ok := w.Get(locID)
			if !ok || world.LocDepthOf(le.Kind, le.Subkind) != model.DepthProvince {
				continue
			}
			if !isWildLandTerrain(le.Subkind) {
				continue
			}
			hasChar := false
			for _, c := range le.Here {
				if ce, ok := w.Get(c); ok && ce.Kind == model.KindChar {
					hasChar = true
					break
				}
			}
			if !hasChar {
				faeryProvs = append(faeryProvs, locID)
			}
		}
	}

	if len(faeryProvs) == 0 {
		e.emit(target, model.EventGeneral, "wild_hunt_returned",
			fmt.Sprintf("After a dizzying ride past many marvels, the Wild Hunt dumps you back in %s!", pe.Name),
			map[string]any{"where": where.Code()})
		e.emit(where, model.EventGeneral, "wild_hunt_returned",
			fmt.Sprintf("The Wild Hunt reappears and dumps %s unceremoniously to the ground.", te.Name),
			map[string]any{"who": target.Code(), "where": where.Code()})
		return id.Zero
	}

	idx, err := w.System.RNG.Range(0, len(faeryProvs)-1)
	if err != nil {
		idx = 0
	}
	dest := faeryProvs[idx]

	// INTENT: olympia/faery.c:395 only calls leave_stack(who), leaving any
	// followers stacked under who dragged along into Faery despite the comment
	// "strip him of all companions" and doc/r.texi "spiriting him away from
	// all his companions". Unstack both above and below target.
	_ = w.Unstack(target)
	for _, child := range slices.Clone(te.Here) {
		if ce, ok := w.Get(child); ok && ce.Kind == model.KindChar {
			_ = w.Unstack(child)
		}
	}
	for _, it := range slices.Clone(te.Items) {
		if def := e.ItemDef(it.Item); def != nil && def.IsManItem && it.Qty > 0 {
			w.SubItem(target, it.Item, it.Qty)
			if it.Item == ItemPeasant {
				_ = w.AddItem(where, ItemPeasant, it.Qty)
			}
		}
	}

	_ = w.SetWhere(target, dest)
	w.TouchLoc(target)
	de, _ := w.Get(dest)
	e.emit(target, model.EventGeneral, "wild_hunt_abducted",
		fmt.Sprintf("After a dizzying ride past many marvels, the Wild Hunt dumps you in %s!", de.Name),
		map[string]any{"from": where.Code(), "to": dest.Code()})
	return dest
}

// CheckFaeryEncounter handles Faery Hunt warnings, greetings, and hostility
// when a regular-player stack meets a Faery Hunt in Faery
// (olympia/npc.c:1235-1275).
func CheckFaeryEncounter(e *Engine, who, where id.EntityID) {
	w := e.World
	if w.System.FaeryRegion == id.Zero || w.System.FaeryPlayer == id.Zero {
		return
	}
	if w.Region(where) != w.System.FaeryRegion {
		return
	}
	// Verify there is an active Faery Hunt in where.
	var huntID id.EntityID
	if loc, ok := w.Get(where); ok {
		for _, cid := range loc.Here {
			if ce, ok := w.Get(cid); ok && ce.Kind == model.KindChar && ce.Char != nil && ce.Char.Lord == w.System.FaeryPlayer {
				huntID = cid
				break
			}
		}
	}
	if huntID == id.Zero {
		return
	}
	if target := FaeryHuntEncounter(e, huntID, who, where); target != id.Zero {
		_ = w.SetAttitude(w.System.FaeryPlayer, target, model.AttHostile)
		if e.AttackTarget != nil {
			e.AttackTarget(huntID, target, false)
		}
	}
}

// FaeryHuntEncounter runs a Faery Hunt's meeting with who's stack in where:
// it greets elf friends and priests of Timeid, warns members the Faery
// player has not seen before, and returns the first warned member whose
// warning has run out, for the hunt to attack (olympia/npc.c:elf_attack).
// It returns id.Zero when nobody should be attacked or who does not belong
// to a regular player.
func FaeryHuntEncounter(e *Engine, hunt, who, where id.EntityID) id.EntityID {
	w := e.World
	ple, ok := w.Get(w.Player(who))
	if !ok || ple.Subkind != model.SubPlayerRegular {
		return id.Zero
	}
	fp, ok := w.Get(w.System.FaeryPlayer)
	if !ok {
		return id.Zero
	}
	if fp.Misc == nil {
		fp.Misc = &model.Misc{}
	}

	for _, member := range w.StackMembers(who) {
		if w.HasArtifact(member, model.ArtProtFaery, 0, 0, true) != id.Zero || hasChargedFaeryStone(w, member) {
			e.emit(member, model.EventGeneral, "faery_greeting", "Well met, elf friend.",
				map[string]any{"hunt": hunt.Code(), "where": where.Code()})
			continue
		}
		if w.HasSkill(member, skillTimeidID) == model.SkillKnown {
			e.emit(member, model.EventGeneral, "faery_greeting", "The peace of the Lady to you, priest.",
				map[string]any{"hunt": hunt.Code(), "where": where.Code()})
			continue
		}
		if !slices.Contains(fp.Misc.NPCMemory, member) {
			e.emit(member, model.EventGeneral, "faery_warning",
				"You are not welcome in Faery. Leave or die.",
				map[string]any{"hunt": hunt.Code(), "where": where.Code()})
			fp.Misc.NPCMemory = append(fp.Misc.NPCMemory, member)
			_ = w.AddEffect(member, model.Effect{
				Type: model.EffectFaeryWarning,
				Days: MonthDays,
				Data: 1,
			})
		} else if w.GetEffect(member, model.EffectFaeryWarning, 0) == 0 {
			return member
		}
	}
	return id.Zero
}

func createElvenHunt(e *Engine) bool {
	w := e.World
	if w.System.FaeryRegion == id.Zero || w.System.FaeryPlayer == id.Zero {
		return false
	}
	reg, ok := w.Get(w.System.FaeryRegion)
	if !ok {
		return false
	}
	var landProvs []id.EntityID
	for _, locID := range reg.Here {
		if le, ok := w.Get(locID); ok && world.LocDepthOf(le.Kind, le.Subkind) == model.DepthProvince && le.Subkind != model.SubOcean {
			landProvs = append(landProvs, locID)
		}
	}
	if len(landProvs) == 0 {
		return false
	}
	idx, err := w.System.RNG.Range(0, len(landProvs)-1)
	if err != nil {
		idx = 0
	}
	where := landProvs[idx]

	u1, err := w.NewChar(model.SubNI, itemElfID, where, 100, w.System.FaeryPlayer, model.LoyNPC, 0, "Faery Hunt")
	if err != nil {
		return false
	}
	u2, err := w.NewChar(model.SubNI, itemElfID, where, 100, w.System.FaeryPlayer, model.LoyNPC, 0, "Faery Hunt")
	if err != nil {
		return false
	}
	_ = w.JoinStack(u2.ID, u1.ID)

	r1, _ := w.System.RNG.Range(12, 50)
	r2, _ := w.System.RNG.Range(12, 50)
	num := r1 + r2
	_ = w.AddItem(u1.ID, itemElfID, num)
	_ = w.AddItem(u2.ID, itemElfID, num)
	u1.Char.NPCProg = progElf
	u2.Char.NPCProg = progElf
	u2.Char.Behind = 9
	// INTENT: olympia/faery.c:create_elven_hunt sets PROG_elf but queues
	// only "wait time 0", and queue_npc_orders thinks only for indep_player
	// units, so auto_elf never runs for a Faery Hunt. The hunts patrol and
	// warn intruders as PROG_elf describes (olympia/npc.c:auto_elf).
	if e.QueueNPCOrders != nil {
		e.QueueNPCOrders(u1.ID)
		e.QueueNPCOrders(u2.ID)
	}
	return true
}

// UpdateFaery maintains Faery Hunt patrols and updates FaeryPlayer hostility
// against warned nobles at month end (olympia/faery.c:update_faery).
func UpdateFaery(e *Engine) {
	w := e.World
	if w.System.FaeryRegion == id.Zero || w.System.FaeryPlayer == id.Zero {
		return
	}
	fp, ok := w.Get(w.System.FaeryPlayer)
	if !ok || fp.Player == nil {
		return
	}

	nFaery := 0
	for _, uid := range slices.Clone(fp.Player.Units) {
		if w.HasItem(uid, itemElfID) < 3 {
			if e.KillChar != nil {
				e.KillChar(uid, id.Zero)
			} else {
				_ = w.SetWhere(uid, id.Zero)
				_ = w.SetLord(uid, id.Zero)
				_ = w.Remove(uid)
			}
		} else {
			nFaery++
		}
	}

	for nFaery < faeryHuntTarget {
		if !createElvenHunt(e) {
			break
		}
		nFaery++
	}

	if fp.Misc == nil {
		fp.Misc = &model.Misc{}
	}
	w.ClearAttitude(w.System.FaeryPlayer, model.AttHostile)
	w.ClearAttitude(w.System.FaeryPlayer, model.AttDefend)
	w.ClearAttitude(w.System.FaeryPlayer, model.AttNeutral)

	kept := fp.Misc.NPCMemory[:0]
	for _, cid := range fp.Misc.NPCMemory {
		ce, ok := w.Get(cid)
		if !ok || ce.Kind != model.KindChar {
			continue
		}
		kept = append(kept, cid)
		// INTENT: olympia/faery.c:681 declares FaeryPlayer hostile to every
		// warned noble at month end even if their 30-day EffectFaeryWarning
		// grace period has not expired yet; check EffectFaeryWarning == 0
		// matching olympia/npc.c:1263 and ef_faery_warning's 30-day grace.
		if w.GetEffect(cid, model.EffectFaeryWarning, 0) == 0 && !w.IsHostile(w.System.FaeryPlayer, cid) {
			_ = w.SetAttitude(w.System.FaeryPlayer, cid, model.AttHostile)
		}
	}
	fp.Misc.NPCMemory = kept
}

// FloatCloudlands drifts the 5x5 Cloudlands sky plane across the overworld at
// month end, disconnecting old vertical links and creating bidirectional
// UP/DOWN links wherever a cloud floats over a mountain province
// (olympia/cloud.c:float_cloudlands).
func FloatCloudlands(e *Engine) {
	w := e.World
	if w.System.CloudRegion == id.Zero {
		return
	}
	reg, ok := w.Get(w.System.CloudRegion)
	if !ok {
		return
	}

	// Collect the 5x5 SubCloud grid in creation order.
	var grid [cloudGridSize + 1][cloudGridSize + 1]id.EntityID
	row, col := 0, 0
	for _, cid := range reg.Here {
		ce, ok := w.Get(cid)
		if !ok || ce.Subkind != model.SubCloud {
			continue
		}
		if row > cloudGridSize {
			break
		}
		grid[row][col] = cid
		col++
		if col > cloudGridSize {
			col = 0
			row++
		}
	}
	if row <= cloudGridSize && (row != cloudGridSize+1 || col != 0) {
		return
	}

	mw, mh := w.System.MapWidth, w.System.MapHeight
	if mw <= 0 {
		mw = 100
	}
	if mh <= 0 {
		mh = 100
	}

	// If CloudAnchor wasn't set yet, derive it from any existing Down link
	// before disconnecting.
	if w.System.CloudAnchor == id.Zero {
	findAnchor:
		for r := 0; r <= cloudGridSize; r++ {
			for c := 0; c <= cloudGridSize; c++ {
				if down := w.LocationDirection(grid[r][c], model.DirDown); down != id.Zero {
					ar := ((world.RegionRow(down)-r)%mh + mh) % mh
					ac := ((world.RegionCol(down)-c)%mw + mw) % mw
					if anchor, err := world.RCToProvince(ar, ac); err == nil {
						w.System.CloudAnchor = anchor
					} else {
						w.System.CloudAnchor = down
					}
					break findAnchor
				}
			}
		}
	}

	// Break all connections between Cloudlands and non-Cloudlands provinces.
	allDirs := []model.Direction{
		model.DirNorth, model.DirEast, model.DirSouth, model.DirWest,
		model.DirUp, model.DirDown,
	}
	for r := 0; r <= cloudGridSize; r++ {
		for c := 0; c <= cloudGridSize; c++ {
			cloudID := grid[r][c]
			for _, dir := range allDirs {
				dest := w.LocationDirection(cloudID, dir)
				if dest == id.Zero || w.Region(dest) == w.System.CloudRegion {
					continue
				}
				_ = w.SetExit(cloudID, dir, id.Zero)
				_ = w.SetExit(dest, dir.Opposite(), id.Zero)
			}
		}
	}

	baseRow := 0
	baseCol := 0
	if w.System.CloudAnchor != id.Zero {
		baseRow = world.RegionRow(w.System.CloudAnchor)
		baseCol = world.RegionCol(w.System.CloudAnchor)
	}

	newRow, newCol := baseRow, baseCol
	found := false
	for range cloudFloatTries {
		rOff, err1 := w.System.RNG.Range(1, 7)
		cOff, err2 := w.System.RNG.Range(1, 7)
		if err1 != nil || err2 != nil {
			break
		}
		candRow := ((baseRow+(rOff-3))%mh + mh) % mh
		candCol := ((baseCol+(cOff-3))%mw + mw) % mw
		anchorID, err := world.RCToProvince(candRow, candCol)
		if err != nil {
			continue
		}
		if _, ok := w.Get(anchorID); ok {
			newRow, newCol = candRow, candCol
			w.System.CloudAnchor = anchorID
			found = true
			break
		}
	}
	if !found {
		if anchorID, err := world.RCToProvince(baseRow, baseCol); err == nil {
			w.System.CloudAnchor = anchorID
		}
	}

	// Reconnect any Cloudlands province floating over a mountain, and announce
	// clouds overhead elsewhere.
	for r := 0; r <= cloudGridSize; r++ {
		for c := 0; c <= cloudGridSize; c++ {
			ny := (newRow + r) % mh
			nx := (newCol + c) % mw
			where, err := world.RCToProvince(ny, nx)
			if err != nil {
				continue
			}
			we, ok := w.Get(where)
			if !ok {
				continue
			}
			if we.Subkind == model.SubMountain {
				_ = w.SetExit(grid[r][c], model.DirDown, where)
				_ = w.SetExit(where, model.DirUp, grid[r][c])
			} else {
				e.emit(where, model.EventGeneral, "cloudlands_overhead",
					"Strangely solid clouds cover the sky.",
					map[string]any{"cloud": grid[r][c].Code(), "where": where.Code()})
			}
		}
	}
}
