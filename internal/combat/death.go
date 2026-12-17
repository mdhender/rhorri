// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// DeathStatus specifies the afterlife transition for a killed character
// (S_body, S_soul, S_nothing in olympia/kill.c).
type DeathStatus int

const (
	DeathBody DeathStatus = iota + 1
	DeathSoul
	DeathNothing
)

// Death-survival skill IDs (olympia/oly.h).
const (
	SkillTranscendDeath id.EntityID = 3238
	SkillSurviveFatal   id.EntityID = 3483
)

func registerDeathSubsystem(e *sim.Engine) {
	e.Register(sim.CommandSpec{Name: "die", Priority: 0, Start: cmdDie})
	e.Register(sim.CommandSpec{Name: "reclaim", Priority: 0, Start: cmdReclaim})

	e.KillChar = func(who, killer id.EntityID) {
		KillChar(e, who, killer, DeathBody)
	}
	e.RestoreDeadBody = func(owner, body id.EntityID) bool {
		return RestoreDeadBody(e, owner, body)
	}
	e.TrapAttack = func(who id.EntityID, attacks, chance int) {
		TrapAttack(e, who, attacks, chance)
	}
	e.SinkShip = func(shipID id.EntityID) {
		SinkShip(e, shipID)
	}
	e.BuildingCollapses = func(bldgID id.EntityID) {
		BuildingCollapses(e, bldgID)
	}
	e.OnPostMonth(DeadBodyRot)
}

func ensureIndepPlayer(w *world.World) id.EntityID {
	ip := w.System.IndepPlayer
	if ip == id.Zero {
		ip = id.EntityID(100)
		w.System.IndepPlayer = ip
	}
	if _, ok := w.Get(ip); !ok {
		_ = w.Add(&model.Entity{
			ID:      ip,
			Kind:    model.KindPlayer,
			Subkind: model.SubPlayerNPC,
			Name:    "Independent",
			Player:  &model.Player{FullName: "Independent"},
		})
	}
	return ip
}

// KillChar handles character death, inventory inheritance/drop, unstacking,
// prisoner release, order/trade cleanup, and conversion to dead body, lost
// soul in Hades, or permanent removal (olympia/kill.c:kill_char).
func KillChar(e *sim.Engine, who, inherit id.EntityID, status DeathStatus) {
	w := e.World
	ent, ok := w.Get(who)
	if !ok {
		return
	}
	if ent.Kind != model.KindChar && !(ent.Kind == model.KindItem && ent.Subkind == model.SubDeadBody) {
		return
	}

	// Survive fatal wound [3483] saves a living noble once by forgetting the
	// skill and restoring health to 100 (olympia/kill.c:372, u.c:survive_fatal).
	if ent.Kind == model.KindChar && ent.Subkind == model.SubNone && status != DeathNothing &&
		w.HasSkill(who, SkillSurviveFatal) == model.SkillKnown {
		_ = w.SetSkill(who, SkillSurviveFatal, model.SkillDont, 0)
		if ent.Char != nil {
			ent.Char.Health = 100
			ent.Char.Sick = false
		}
		e.Emit(who, model.EventCombat, "survive_fatal",
			fmt.Sprintf("%s would have died, but survived a fatal wound! Forgot %s. Health is now 100.",
				entityName(w, who), SkillSurviveFatal),
			map[string]any{"skill": SkillSurviveFatal.Code(), "health": 100})
		return
	}

	willTranscend := ent.Kind == model.KindChar && ent.Subkind == model.SubNone &&
		status != DeathNothing && w.HasSkill(who, SkillTranscendDeath) == model.SkillKnown

	// Restore Life resurrects a noble who carries it (olympia/kill.c:505).
	// INTENT: doc/r.texi "Restore Life" says the artifact "restores a noble to
	// life after his death"; kill.c:kill_char tests has_artifact only after
	// take_unit_items has already given the artifact away, so it almost never
	// fires. We find it before the inventory drops and the noble keeps it.
	restoreArt := id.Zero
	if ent.Kind == model.KindChar && ent.Subkind == model.SubNone && status != DeathNothing &&
		!willTranscend {
		restoreArt = w.HasArtifact(who, model.ArtRestore, 0, 0, true)
	}

	// Non-standard characters (garrisons, NPCs with subkinds, dead bodies)
	// transition directly to nothing unless explicitly converted to a soul.
	if ent.Kind == model.KindChar && ent.Subkind != model.SubNone && status == DeathBody {
		status = DeathNothing
	}
	if ent.Kind == model.KindItem && status == DeathBody {
		status = DeathNothing
	}

	where := w.Subloc(who)
	prov := w.Province(who)
	oldPl := w.Player(who)
	if oldPl == id.Zero && ent.Misc != nil {
		oldPl = ent.Misc.OldLord
	}

	if ent.Kind == model.KindChar {
		// Release any prisoners held by the dying character.
		for _, child := range slices.Clone(ent.Here) {
			if w.IsPrisoner(child) {
				if ce, ok := w.Get(child); ok && ce.Char != nil {
					ce.Char.Prisoner = false
				}
				_ = w.Unstack(child)
				w.TouchLoc(child)
			}
		}

		// Transfer or drop giveable inventory. When transcending death, the
		// mage's auraculum travels with them to Hades (doc/r.texi "Transcend
		// death [3238]").
		keepAuraculum := id.Zero
		if willTranscend {
			keepAuraculum = w.HasAuraculum(who)
		}
		dropDest := inherit
		if dropDest != id.Zero {
			if ie, ok := w.Get(dropDest); !ok || ie.Kind != model.KindChar || dropDest == who {
				dropDest = id.Zero
			}
		}
		if dropDest == id.Zero && prov != id.Zero && subkindOf(w, prov) != model.SubOcean {
			dropDest = prov
		}
		for _, entry := range slices.Clone(ent.Items) {
			if entry.Qty <= 0 {
				continue
			}
			if keepAuraculum != id.Zero && entry.Item == keepAuraculum {
				continue
			}
			if restoreArt != id.Zero && entry.Item == restoreArt {
				continue
			}
			it := e.ItemDef(entry.Item)
			if it != nil && it.Ungiveable {
				w.SubItem(who, entry.Item, entry.Qty)
				continue
			}
			taken := w.SubItem(who, entry.Item, entry.Qty)
			if dropDest != id.Zero && taken > 0 {
				_ = w.AddItem(dropDest, entry.Item, taken)
				if ie, ok := w.Get(entry.Item); ok && ie.Item != nil && ie.Item.WhoHas == who {
					ie.Item.WhoHas = dropDest
				}
			}
		}

		// Unstack dependents and extract from stack.
		e.InterruptOrder(who)
		_ = w.ExtractStackedUnit(who)

		// Flush pending orders and trades.
		flushOrdersForUnit(w, oldPl, who)
		ent.Trades = nil
		ent.Command = nil

		if ent.Char != nil {
			ent.Char.Prisoner = false
			ent.Char.Health = 0
			if ent.Char.Magic != nil {
				ent.Char.Magic.CurAura = 0
			}
		}

		// Transcend death [3238] recreates the living necromancer in Hades
		// (olympia/kill.c:488, doc/r.texi "Transcend death [3238]").
		if willTranscend {
			if ent.Char != nil {
				ent.Char.Prisoner = false
				ent.Char.Sick = false
				ent.Char.Health = 100
			}
			dest := pickHadesDest(w)
			if dest != id.Zero {
				_ = w.SetWhere(who, dest)
			}
			w.TouchLoc(who)
			e.Emit(who, model.EventCombat, "transcend_death",
				fmt.Sprintf("%s transcends death and appears at %s.", entityName(w, who), entityName(w, dest)),
				map[string]any{"unit": who.Code(), "dest": dest.Code()})
			return
		}

		if restoreArt != id.Zero {
			if ent.Char != nil {
				ent.Char.Sick = false
				ent.Char.Health = 100
			}
			dest := pickRestoreCity(w, who)
			if dest != id.Zero {
				_ = w.SetWhere(who, dest)
			}
			w.TouchLoc(who)
			e.Emit(who, model.EventCombat, "restore_life",
				fmt.Sprintf("%s uses %s and appears at %s.", entityName(w, who), entityName(w, restoreArt), entityName(w, dest)),
				map[string]any{"unit": who.Code(), "artifact": restoreArt.Code(), "dest": dest.Code()})
			if w.UseArtifactCharge(who, restoreArt) {
				e.Emit(who, model.EventCombat, "artifact_vanishes",
					fmt.Sprintf("%s vanishes.", entityName(w, restoreArt)),
					map[string]any{"artifact": restoreArt.Code()})
			}
			return
		}

		e.EmitLocation(w.ViewLoc(where), who, model.EventCombat, "char_died",
			fmt.Sprintf("%s has died.", entityName(w, who)),
			map[string]any{"unit": who.Code(), "status": int(status)},
			oldPl)
	}

	// Return any NPC spawning cookie to its home location (olympia/kill.c:572).
	if ent.Misc != nil && ent.Misc.NPCHome != id.Zero && ent.Misc.NPCCookie != id.Zero {
		if _, ok := w.Get(ent.Misc.NPCHome); ok {
			_ = w.AddItem(ent.Misc.NPCHome, ent.Misc.NPCCookie, 1)
		}
		ent.Misc.NPCHome = id.Zero
		ent.Misc.NPCCookie = id.Zero
	}

	switch status {
	case DeathBody:
		convertToBody(w, oldPl, who, prov)
	case DeathSoul:
		convertToSoul(w, oldPl, who)
	default:
		convertToNothing(e, oldPl, who)
	}
}

func flushOrdersForUnit(w *world.World, plID, unitID id.EntityID) {
	if plID == id.Zero {
		return
	}
	pe, ok := w.Get(plID)
	if !ok || pe.Player == nil {
		return
	}
	pe.Player.Orders = slices.DeleteFunc(pe.Player.Orders, func(ol model.OrderList) bool {
		return ol.Unit == unitID
	})
}

func findNearestLand(w *world.World, start id.EntityID) id.EntityID {
	if start != id.Zero && subkindOf(w, start) != model.SubOcean {
		return start
	}
	// Check immediate NSEW exits first, then fall back to first non-ocean province.
	if start != id.Zero {
		for _, ex := range w.ExitsFromLocNSEW(id.Zero, start) {
			if dest, ok := w.Get(ex.Destination); ok && dest.Subkind != model.SubOcean {
				return dest.ID
			}
		}
	}
	for _, loc := range w.ByKind(model.KindLoc) {
		if world.LocDepthOf(loc.Kind, loc.Subkind) == model.DepthProvince && loc.Subkind != model.SubOcean {
			return loc.ID
		}
	}
	return start
}

func convertToBody(w *world.World, oldPl, who, prov id.EntityID) {
	ent, ok := w.Get(who)
	if !ok {
		return
	}
	dropLoc := findNearestLand(w, prov)
	if ent.Misc == nil {
		ent.Misc = &model.Misc{}
	}
	ent.Misc.OldLord = oldPl
	if ent.Misc.SaveName == "" {
		ent.Misc.SaveName = ent.Name
	}
	if ent.Char != nil {
		dt := w.System.Clock
		ent.Char.DeathTime = &dt
	}

	_ = w.SetLord(who, id.Zero)
	_ = w.SetWhere(who, id.Zero)

	ent.Kind = model.KindItem
	ent.Subkind = model.SubDeadBody
	ent.Name = "dead body"
	ent.Item = &model.Item{
		PluralName: "dead bodies",
		Weight:     100,
		WhoHas:     dropLoc,
	}

	if dropLoc != id.Zero {
		_ = w.AddItem(dropLoc, who, 1)
	}
}

func convertToSoul(w *world.World, oldPl, who id.EntityID) {
	ent, ok := w.Get(who)
	if !ok {
		return
	}
	if ent.Kind == model.KindItem && ent.Item != nil && ent.Item.WhoHas != id.Zero {
		w.SubItem(ent.Item.WhoHas, who, 1)
		ent.Item.WhoHas = id.Zero
	} else if ent.Kind == model.KindChar {
		_ = w.SetWhere(who, id.Zero)
		_ = w.SetLord(who, id.Zero)
	}

	if ent.Misc == nil {
		ent.Misc = &model.Misc{}
	}
	if ent.Misc.OldLord == id.Zero && oldPl != id.Zero {
		ent.Misc.OldLord = oldPl
	}
	if ent.Misc.SaveName == "" {
		ent.Misc.SaveName = ent.Name
	}

	ent.Kind = model.KindChar
	ent.Subkind = model.SubLostSoul
	ent.Name = fmt.Sprintf("Lost soul of %s", ent.Misc.SaveName)
	ent.Item = nil
	if ent.Char == nil {
		ent.Char = &model.Character{}
	}
	ent.Char.Health = -1
	ent.Char.BreakPoint = 100
	ent.Char.Prisoner = false

	dest := pickHadesDest(w)
	ip := ensureIndepPlayer(w)
	_ = w.SetLord(who, ip)
	if dest != id.Zero {
		_ = w.SetWhere(who, dest)
	}
}

// pickRestoreCity returns where Restore Life brings a noble back: his
// nation's capital (olympia/add.c:pick_starting_city).
// SIMPLIFIED: the TAG nation data names no capitals and nothing seeds one,
// so a noble whose nation has no capital returns to the first safe-haven
// city, or stays where he died; olympia/kill.c:506 would move him nowhere.
func pickRestoreCity(w *world.World, who id.EntityID) id.EntityID {
	if nat := w.NationDef(w.Nation(who)); nat != nil && nat.Capital != id.Zero {
		if _, ok := w.Get(nat.Capital); ok {
			return nat.Capital
		}
	}
	for _, loc := range w.ByKind(model.KindLoc) {
		if loc.Subkind == model.SubCity && loc.Subloc != nil && loc.Subloc.Safe {
			return loc.ID
		}
	}
	return id.Zero
}

func pickHadesDest(w *world.World) id.EntityID {
	if w.System.HadesPit != id.Zero {
		if _, ok := w.Get(w.System.HadesPit); ok {
			return w.System.HadesPit
		}
	}
	if w.System.HadesRegion != id.Zero {
		var cands []id.EntityID
		for _, loc := range w.ByKind(model.KindLoc) {
			if world.LocDepthOf(loc.Kind, loc.Subkind) == model.DepthProvince &&
				w.Region(loc.ID) == w.System.HadesRegion &&
				w.CityHere(loc.ID) == id.Zero {
				cands = append(cands, loc.ID)
			}
		}
		if len(cands) > 0 {
			idx, err := w.System.RNG.Range(0, len(cands)-1)
			if err != nil {
				idx = 0
			}
			return cands[idx]
		}
	}
	return id.Zero
}

func removeFollowerLinks(w *world.World, who id.EntityID) {
	ent, ok := w.Get(who)
	if !ok || ent.Char == nil || ent.Char.Religion == nil {
		return
	}
	// INTENT: olympia/kill.c:remove_follower() lines 61-73 zeroes
	// religion.priest before checking valid_box(religion.priest), so dead
	// followers were never removed from their priest's followers list in C.
	// We capture priestID before clearing it.
	if priestID := ent.Char.Religion.Priest; priestID != id.Zero {
		ent.Char.Religion.Priest = id.Zero
		if pe, ok := w.Get(priestID); ok && pe.Char != nil && pe.Char.Religion != nil {
			pe.Char.Religion.Followers = slices.DeleteFunc(pe.Char.Religion.Followers, func(fid id.EntityID) bool {
				return fid == who
			})
		}
	}
	for _, fid := range slices.Clone(ent.Char.Religion.Followers) {
		if fe, ok := w.Get(fid); ok && fe.Char != nil && fe.Char.Religion != nil && fe.Char.Religion.Priest == who {
			fe.Char.Religion.Priest = id.Zero
		}
	}
	ent.Char.Religion.Followers = nil
}

func convertToNothing(e *sim.Engine, oldPl, who id.EntityID) {
	w := e.World
	ent, ok := w.Get(who)
	if !ok {
		return
	}
	saveName := ent.Name
	if ent.Misc != nil && ent.Misc.SaveName != "" {
		saveName = ent.Misc.SaveName
	}

	removeFollowerLinks(w, who)

	if oldPl != id.Zero {
		if pe, ok := w.Get(oldPl); ok && pe.Kind == model.KindPlayer && pe.Subkind == model.SubPlayerRegular && pe.Player != nil {
			pe.Player.NoblePoints++
			e.Emit(oldPl, model.EventGeneral, "noble_passed_on",
				fmt.Sprintf("%s [%s] has passed on. Gained 1 NP.", saveName, who.Code()),
				map[string]any{"unit": who.Code(), "np_gained": 1})
		}
	}

	if ent.Kind == model.KindItem && ent.Item != nil && ent.Item.WhoHas != id.Zero {
		w.SubItem(ent.Item.WhoHas, who, 1)
		ent.Item.WhoHas = id.Zero
	}
	if ent.Kind == model.KindChar {
		_ = w.SetLord(who, id.Zero)
		_ = w.SetWhere(who, id.Zero)
	}
	_ = w.Remove(who)
}

// RestoreDeadBody revives a SubDeadBody item or SubLostSoul back into a living
// character stacked beneath owner (olympia/kill.c:restore_dead_body).
func RestoreDeadBody(e *sim.Engine, owner, bodyID id.EntityID) bool {
	w := e.World
	ent, ok := w.Get(bodyID)
	if !ok {
		return false
	}
	isBody := ent.Kind == model.KindItem && ent.Subkind == model.SubDeadBody
	isSoul := ent.Kind == model.KindChar && ent.Subkind == model.SubLostSoul
	if !isBody && !isSoul {
		return false
	}

	if isBody && ent.Item != nil && ent.Item.WhoHas != id.Zero {
		w.SubItem(ent.Item.WhoHas, bodyID, 1)
		ent.Item.WhoHas = id.Zero
	}
	if isSoul {
		_ = w.SetWhere(bodyID, id.Zero)
		_ = w.SetLord(bodyID, id.Zero)
	}

	ent.Kind = model.KindChar
	ent.Subkind = model.SubNone
	ent.Item = nil
	if ent.Misc != nil && ent.Misc.SaveName != "" {
		ent.Name = ent.Misc.SaveName
		ent.Misc.SaveName = ""
	}
	if ent.Char == nil {
		ent.Char = &model.Character{}
	}
	ent.Char.Health = 100
	ent.Char.Sick = false
	ent.Char.BreakPoint = 50
	ent.Char.Prisoner = false
	ent.Char.DeathTime = nil

	var lord id.EntityID
	if ent.Misc != nil && ent.Misc.OldLord != id.Zero {
		if pe, ok := w.Get(ent.Misc.OldLord); ok && pe.Kind == model.KindPlayer {
			lord = ent.Misc.OldLord
		}
		ent.Misc.OldLord = id.Zero
	}
	if lord == id.Zero {
		lord = w.Player(owner)
	}
	if lord == id.Zero {
		lord = ensureIndepPlayer(w)
	}
	_ = w.SetLord(bodyID, lord)
	_ = w.SetWhere(bodyID, w.Subloc(owner))
	_ = w.JoinStack(bodyID, owner)
	w.TouchLoc(bodyID)

	e.EmitTarget(owner, bodyID, model.EventGeneral, "noble_reformed",
		fmt.Sprintf("%s has been brought back to life!", entityName(w, bodyID)),
		map[string]any{"unit": bodyID.Code(), "restorer": owner.Code()})
	return true
}

// DeadBodyRot decomposes dead bodies older than 12 turns at month-end
// (olympia/day.c:dead_body_rot).
func DeadBodyRot(e *sim.Engine) {
	w := e.World
	for _, body := range w.BySubkind(model.SubDeadBody) {
		if body.Kind != model.KindItem || body.Char == nil || body.Char.DeathTime == nil {
			continue
		}
		if w.System.Clock.Turn-body.Char.DeathTime.Turn > 12 {
			KillChar(e, body.ID, id.Zero, DeathNothing)
		}
	}
}

// SinkShip sinks a ship that reached 100% damage: if on the ocean, all
// occupants drown; otherwise occupants evacuate to the enclosing location.
// The ship entity is removed cleanly (olympia/day.c:sink_ship).
func SinkShip(e *sim.Engine, shipID id.EntityID) {
	w := e.World
	ship, ok := w.Get(shipID)
	if !ok || !w.IsShip(shipID) {
		return
	}
	parent := ship.Where
	atSea := parent != id.Zero && subkindOf(w, parent) == model.SubOcean

	e.EmitLocation(w.ViewLoc(shipID), shipID, model.EventCombat, "ship_sunk",
		fmt.Sprintf("%s has sunk!", entityName(w, shipID)),
		map[string]any{"ship": shipID.Code(), "at_sea": atSea})

	if atSea {
		for _, occ := range slices.Clone(w.AllCharHere(shipID)) {
			KillChar(e, occ, id.Zero, DeathBody)
		}
	}
	e.DestroyStructure(shipID)
}

// BuildingCollapses collapses a building that reached 100% damage, injuring
// or killing occupants and removing the structure cleanly
// (olympia/build.c:building_collapses).
func BuildingCollapses(e *sim.Engine, bldgID id.EntityID) {
	w := e.World
	if _, ok := w.Get(bldgID); !ok || w.IsShip(bldgID) {
		return
	}

	e.EmitLocation(w.ViewLoc(bldgID), bldgID, model.EventCombat, "building_collapsed",
		fmt.Sprintf("%s collapses in ruins!", entityName(w, bldgID)),
		map[string]any{"building": bldgID.Code()})

	for _, occ := range slices.Clone(w.AllCharHere(bldgID)) {
		oe, ok := w.Get(occ)
		if !ok || oe.Kind != model.KindChar || oe.Char == nil {
			continue
		}
		dmg, err := w.System.RNG.Range(25, 100)
		if err != nil {
			dmg = 50
		}
		oe.Char.Health -= dmg
		if oe.Char.Health <= 0 {
			oe.Char.Health = 0
			KillChar(e, occ, id.Zero, DeathBody)
		} else {
			e.Emit(occ, model.EventCombat, "collapse_injured",
				fmt.Sprintf("%s was injured in the collapse of %s (health %d).",
					entityName(w, occ), entityName(w, bldgID), oe.Char.Health),
				map[string]any{"damage": dmg, "health": oe.Char.Health})
		}
	}
	e.DestroyStructure(bldgID)
}

// cmdDie implements DIE (olympia/kill.c:v_die).
func cmdDie(ctx *sim.Context) (int, bool) {
	KillChar(ctx.Engine, ctx.Who, id.Zero, DeathBody)
	return 0, true
}

// cmdReclaim implements RECLAIM <body|soul> to restore a co-located dead body
// or lost soul belonging to the same faction (olympia/hades.c:v_reclaim).
func cmdReclaim(ctx *sim.Context) (int, bool) {
	w := ctx.World
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "reclaim_error", "RECLAIM requires a dead body or lost soul ID.", nil)
		return 0, false
	}
	targID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "reclaim_error", fmt.Sprintf("Invalid target %q.", ctx.Args[0]), nil)
		return 0, false
	}
	te, ok := w.Get(targID)
	if !ok {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "reclaim_error", fmt.Sprintf("%s does not exist.", targID), nil)
		return 0, false
	}
	isBody := te.Kind == model.KindItem && te.Subkind == model.SubDeadBody
	isSoul := te.Kind == model.KindChar && te.Subkind == model.SubLostSoul
	if !isBody && !isSoul {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "reclaim_error", fmt.Sprintf("%s is not a dead body or lost soul.", targID), nil)
		return 0, false
	}
	if te.Misc == nil || te.Misc.OldLord != w.Player(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "reclaim_error", fmt.Sprintf("%s does not belong to your faction.", targID), nil)
		return 0, false
	}
	if isBody {
		holder := id.Zero
		if te.Item != nil {
			holder = te.Item.WhoHas
		}
		if holder != ctx.Who && holder != w.Subloc(ctx.Who) && holder != w.Province(ctx.Who) {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "reclaim_error", fmt.Sprintf("%s is not here.", targID), nil)
			return 0, false
		}
	} else if w.Subloc(targID) != w.Subloc(ctx.Who) {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "reclaim_error", fmt.Sprintf("%s is not here.", targID), nil)
		return 0, false
	}

	if !RestoreDeadBody(ctx.Engine, ctx.Who, targID) {
		return 0, false
	}
	return 0, true
}
