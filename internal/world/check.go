// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// Diagnostic describes a single world integrity violation found by Check.
type Diagnostic struct {
	Entity  id.EntityID
	Code    string
	Message string
}

// String formats a Diagnostic for human or CLI output.
func (d Diagnostic) String() string {
	if d.Entity != id.Zero {
		return fmt.Sprintf("[%s] %s: %s", d.Entity, d.Code, d.Message)
	}
	return fmt.Sprintf("%s: %s", d.Code, d.Message)
}

// Check validates structural invariants across w and returns diagnostics in
// deterministic order.
//
// INTENT: olympia/check.c mutates the database in-place to repair mismatches
// and prints warnings to stderr. Check is read-only and returns structured
// diagnostics so callers (tests, CLI) can inspect or fail on corruption.
func Check(w *World) []Diagnostic {
	if w == nil {
		return []Diagnostic{{Code: "world.nil", Message: "world is nil"}}
	}

	var diags []Diagnostic
	add := func(eid id.EntityID, code, msg string) {
		diags = append(diags, Diagnostic{Entity: eid, Code: code, Message: msg})
	}

	if w.System.RNG == nil {
		add(id.Zero, "system.nil_rng", "system RNG is nil")
	}

	// olympia/check.c:check_item_counts checks both the holder and the
	// total quantity across inventories for items with a nonzero WhoHas.
	uniqueCounts := make(map[id.EntityID]int)
	var uniqueItems []id.EntityID
	for _, eid := range w.IDs() {
		e := w.entities[eid]
		if e == nil {
			add(eid, "entity.nil", "nil entity entry")
			continue
		}
		if e.ID != eid {
			add(eid, "entity.id_mismatch", fmt.Sprintf("map key %s != entity ID %s", eid, e.ID))
		}
		if !e.Kind.IsValid() || e.Kind == model.KindDeleted {
			add(eid, "entity.invalid_kind", fmt.Sprintf("invalid kind %s", e.Kind))
		}
		if !e.Subkind.IsValid() {
			add(eid, "entity.invalid_subkind", fmt.Sprintf("invalid subkind %s", e.Subkind))
		}

		// Containment: Where -> parent.Here (olympia/check.c:check_here).
		if e.Where != id.Zero {
			parent, ok := w.Get(e.Where)
			if !ok {
				add(eid, "containment.dangling_where", fmt.Sprintf("where %s does not exist", e.Where))
			} else if e.Subkind != model.SubRegion && !slices.Contains(parent.Here, eid) {
				add(eid, "containment.missing_here", fmt.Sprintf("where is %s but not in its here list", e.Where))
			}
		} else {
			// Characters and non-region locs/ships should have a location (check.c:check_nowhere).
			switch e.Kind {
			case model.KindChar, model.KindShip, model.KindStorm:
				add(eid, "containment.nowhere", fmt.Sprintf("%s has no location", e.Kind))
			case model.KindLoc:
				if e.Subkind != model.SubRegion {
					add(eid, "containment.nowhere", "non-region location has no parent location")
				}
			}
		}
		if e.Kind == model.KindStorm && e.Where != id.Zero && w.LocDepth(e.Where) != model.DepthProvince {
			add(eid, "storm.non_province", fmt.Sprintf("storm %s is at non-province %s", eid, e.Where))
		}

		// Containment: Here -> child.Where and duplicate check.
		seenHere := make(map[id.EntityID]bool, len(e.Here))
		for _, childID := range e.Here {
			if seenHere[childID] {
				add(eid, "containment.dup_here", fmt.Sprintf("duplicate child %s in here list", childID))
				continue
			}
			seenHere[childID] = true
			child, ok := w.Get(childID)
			if !ok {
				add(eid, "containment.dangling_here", fmt.Sprintf("here child %s does not exist", childID))
				continue
			}
			if child.Where != eid {
				add(eid, "containment.where_mismatch", fmt.Sprintf("here child %s has where=%s", childID, child.Where))
			}
		}

		// Containment cycle check along Where pointers.
		if hasWhereCycle(w, eid) {
			add(eid, "containment.cycle", "where chain contains a cycle")
		}

		// Inventory invariants.
		for _, it := range e.Items {
			if !it.Item.IsValid() {
				add(eid, "inventory.invalid_item", fmt.Sprintf("invalid item id %d", it.Item))
			} else if target, ok := w.Get(it.Item); ok && target.Kind != model.KindItem {
				add(eid, "inventory.not_item", fmt.Sprintf("item ref %s has kind %s", it.Item, target.Kind))
			} else if ok && target.Item != nil && target.Item.WhoHas != id.Zero {
				uniqueCounts[it.Item] += it.Qty
				if target.Item.WhoHas != eid {
					add(eid, "inventory.wrong_holder", fmt.Sprintf("unique item %s records holder %s", it.Item, target.Item.WhoHas))
				}
			}
			if it.Qty < 0 {
				add(eid, "inventory.negative_qty", fmt.Sprintf("item %s has negative qty %d", it.Item, it.Qty))
			}
		}

		// Kind-specific component & referential checks.
		switch e.Kind {
		case model.KindItem:
			if e.Item != nil && e.Item.WhoHas != id.Zero {
				uniqueItems = append(uniqueItems, eid)
			}

		case model.KindPlayer:
			if e.Player == nil {
				add(eid, "player.missing_component", "player entity missing Player component")
			} else {
				for _, unitID := range e.Player.Units {
					u, ok := w.Get(unitID)
					if !ok {
						add(eid, "swear.dangling_unit", fmt.Sprintf("unit %s does not exist", unitID))
					} else if u.Kind != model.KindChar || u.Char == nil || u.Char.Lord != eid {
						add(eid, "swear.unit_mismatch", fmt.Sprintf("unit %s does not swear to player %s", unitID, eid))
					}
				}
				for _, uid := range e.Player.Unformed {
					if u, ok := w.Get(uid); !ok || u.Kind != model.KindUnform {
						add(eid, "player.bad_unformed", fmt.Sprintf("unformed noble %s is not an unformed entity", uid))
					}
				}
			}

		case model.KindChar:
			if e.Char == nil {
				add(eid, "char.missing_component", "char entity missing Char component")
			} else if e.Char.Lord != id.Zero {
				lord, ok := w.Get(e.Char.Lord)
				if !ok {
					add(eid, "swear.dangling_lord", fmt.Sprintf("lord %s does not exist", e.Char.Lord))
				} else if lord.Kind != model.KindPlayer || lord.Player == nil {
					add(eid, "swear.lord_not_player", fmt.Sprintf("lord %s is not a valid player", e.Char.Lord))
				} else if !slices.Contains(lord.Player.Units, eid) {
					add(eid, "swear.missing_unit", fmt.Sprintf("sworn to %s but missing from player units list", e.Char.Lord))
				}
			}

		case model.KindLoc:
			if e.Loc != nil {
				for dirIdx, destID := range e.Loc.Exits {
					if destID == id.Zero {
						continue
					}
					dest, ok := w.Get(destID)
					if !ok {
						add(eid, "loc.dangling_exit", fmt.Sprintf("exit %d points to missing entity %s", dirIdx, destID))
					} else if dest.Kind != model.KindLoc {
						add(eid, "loc.exit_not_loc", fmt.Sprintf("exit %d points to %s of kind %s", dirIdx, destID, dest.Kind))
					}
				}
				for _, pair := range []struct {
					name string
					dest id.EntityID
				}{{"up", e.Loc.Up}, {"down", e.Loc.Down}} {
					if pair.dest == id.Zero {
						continue
					}
					dest, ok := w.Get(pair.dest)
					if !ok {
						add(eid, "loc.dangling_exit", fmt.Sprintf("%s exit points to missing entity %s", pair.name, pair.dest))
					} else if dest.Kind != model.KindLoc {
						add(eid, "loc.exit_not_loc", fmt.Sprintf("%s exit points to %s of kind %s", pair.name, pair.dest, dest.Kind))
					} else if e.Subkind == model.SubCloud || dest.Subkind == model.SubCloud {
						// Cloudlands vertical links must be bidirectional (olympia/cloud.c).
						if pair.name == "up" && (dest.Loc == nil || dest.Loc.Down != eid) {
							add(eid, "loc.asymmetric_vertical", fmt.Sprintf("up exit to %s lacks matching down exit", pair.dest))
						}
						if pair.name == "down" && (dest.Loc == nil || dest.Loc.Up != eid) {
							add(eid, "loc.asymmetric_vertical", fmt.Sprintf("down exit to %s lacks matching up exit", pair.dest))
						}
					}
				}
			}
			if e.Subloc != nil {
				for _, lt := range e.Subloc.LinkTo {
					if lt == id.Zero {
						continue
					}
					dest, ok := w.Get(lt)
					if !ok {
						add(eid, "loc.dangling_link_to", fmt.Sprintf("link_to points to missing entity %s", lt))
					} else if dest.Subloc == nil || !slices.Contains(dest.Subloc.LinkFrom, eid) {
						add(eid, "loc.asymmetric_link", fmt.Sprintf("link_to %s lacks matching link_from", lt))
					}
				}
				for _, lf := range e.Subloc.LinkFrom {
					if lf == id.Zero {
						continue
					}
					src, ok := w.Get(lf)
					if !ok {
						add(eid, "loc.dangling_link_from", fmt.Sprintf("link_from points to missing entity %s", lf))
					} else if src.Subloc == nil || !slices.Contains(src.Subloc.LinkTo, eid) {
						add(eid, "loc.asymmetric_link", fmt.Sprintf("link_from %s lacks matching link_to", lf))
					}
				}
			}

		case model.KindGate, model.KindRoad:
			if e.Gate == nil {
				add(eid, "gate.missing_component", fmt.Sprintf("%s entity missing Gate component", e.Kind))
			} else if e.Gate.ToLoc == id.Zero {
				add(eid, "gate.missing_dest", fmt.Sprintf("%s has zero destination", e.Kind))
			} else if dest, ok := w.Get(e.Gate.ToLoc); !ok {
				add(eid, "gate.dangling_dest", fmt.Sprintf("%s destination %s does not exist", e.Kind, e.Gate.ToLoc))
			} else if dest.Kind != model.KindLoc && dest.Kind != model.KindShip {
				add(eid, "gate.bad_dest_kind", fmt.Sprintf("%s destination %s has kind %s", e.Kind, e.Gate.ToLoc, dest.Kind))
			}
		}
	}

	for _, item := range uniqueItems {
		if n := uniqueCounts[item]; n != 1 {
			add(item, "inventory.unique_count", fmt.Sprintf("unique item has total quantity %d, want 1", n))
		}
	}
	return diags
}

func hasWhereCycle(w *World, start id.EntityID) bool {
	visited := make(map[id.EntityID]bool)
	cur := start
	for cur != id.Zero {
		if visited[cur] {
			return true
		}
		visited[cur] = true
		e, ok := w.Get(cur)
		if !ok {
			return false
		}
		cur = e.Where
	}
	return false
}
