// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package report formats structured simulation events and world state into
// deterministic human-readable Olympia: TAG turn reports (olympia/report.c).
package report

import (
	"fmt"
	"slices"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/world"
)

// RenderPlayerReport produces a deterministic plain-text turn report for
// playerID covering the given turn (or the world's current turn when turn == 0).
func RenderPlayerReport(w *world.World, playerID id.EntityID, turn int) (string, error) {
	if w == nil {
		return "", fmt.Errorf("report: nil world")
	}
	pe, ok := w.Get(playerID)
	if !ok || pe.Kind != model.KindPlayer || pe.Player == nil {
		return "", fmt.Errorf("report: player %s not found", playerID)
	}
	if turn == 0 {
		turn = w.System.Clock.Turn
	}

	var b strings.Builder
	name := pe.Name
	if name == "" {
		name = "Unnamed Faction"
	}
	gt := model.GameTime{Turn: turn}
	fmt.Fprintf(&b, "Olympia: TAG Turn Report — %s %s\n", name, playerID.Bracketed())
	fmt.Fprintf(&b, "Turn %d — %s, Year %d (Game %d)\n", turn, gt.MonthName(), gt.Year(), w.System.GameNumber)
	fmt.Fprintf(&b, "Noble Points: %d\n", pe.Player.NoblePoints)
	if pe.Subkind == model.SubPlayerRegular {
		// c1.c:print_hiring_status
		n := pe.Player.NPTurnsLeft(turn)
		if n == 0 {
			n = model.NumMonths
		}
		fmt.Fprintf(&b, "The next NP will be received at the end of turn %d.\n", turn+n)
	}
	if u := pe.Player.Unformed; len(u) > 0 {
		// c1.c:print_unformed
		codes := make([]string, len(u))
		for i, uid := range u {
			codes[i] = uid.Code()
		}
		fmt.Fprintf(&b, "The next %s nobles formed will be: %s\n", numberWord(len(u)), strings.Join(codes, " "))
	}
	if pe.Player.Nation != id.Zero {
		if nat, ok := w.Get(pe.Player.Nation); ok {
			fmt.Fprintf(&b, "Nation: %s %s\n", nat.Name, nat.ID.Bracketed())
		}
	}

	// Collect events visible to this player for the requested turn.
	var playerEvents []model.Event
	unitEvents := make(map[id.EntityID][]model.Event)
	unitSet := make(map[id.EntityID]bool, len(pe.Player.Units))
	for _, uid := range pe.Player.Units {
		unitSet[uid] = true
	}

	for _, ev := range w.Events {
		if ev.Turn != turn {
			continue
		}
		if !slices.Contains(ev.Audience, playerID) {
			continue
		}
		if unitSet[ev.Actor] {
			unitEvents[ev.Actor] = append(unitEvents[ev.Actor], ev)
		} else if unitSet[ev.Target] {
			unitEvents[ev.Target] = append(unitEvents[ev.Target], ev)
		} else {
			playerEvents = append(playerEvents, ev)
		}
	}

	if len(playerEvents) > 0 {
		b.WriteString("\nFaction Events:\n")
		for _, ev := range playerEvents {
			fmt.Fprintf(&b, "  %2d: %s\n", ev.Day, ev.Message)
		}
	}

	units := slices.Clone(pe.Player.Units)
	id.Sort(units)

	seenLocs := make(map[id.EntityID]bool)
	var locOrder []id.EntityID

	for _, uid := range units {
		u, ok := w.Get(uid)
		if !ok || u.Char == nil {
			continue
		}
		b.WriteString("\n")
		uName := u.Name
		if uName == "" {
			uName = "Unnamed"
		}
		fmt.Fprintf(&b, "%s %s\n", uName, u.ID.Bracketed())
		if u.Misc != nil && u.Misc.Banner != "" {
			fmt.Fprintf(&b, "  Banner: %s\n", u.Misc.Banner)
		}
		locID := w.Subloc(u.ID)
		if locID != id.Zero {
			if le, ok := w.Get(locID); ok {
				fmt.Fprintf(&b, "  Location: %s %s (%s)\n", le.Name, le.ID.Bracketed(), le.Subkind)
			}
			if !seenLocs[locID] {
				seenLocs[locID] = true
				locOrder = append(locOrder, locID)
			}
		}
		fmt.Fprintf(&b, "  Health: %d  Loyalty: %s-%d\n", u.Char.Health, u.Char.LoyaltyKind, u.Char.LoyaltyRate)
		if parent := w.StackParent(u.ID); parent != id.Zero {
			if u.Char.Prisoner {
				fmt.Fprintf(&b, "  Status: Prisoner of %s\n", parent.Bracketed())
			} else {
				fmt.Fprintf(&b, "  Status: Stacked under %s\n", parent.Bracketed())
			}
		}
		if len(u.Items) > 0 {
			b.WriteString("  Inventory:\n")
			for _, it := range u.Items {
				itName := it.Item.Code()
				if ie, ok := w.Get(it.Item); ok && ie.Name != "" {
					itName = ie.Name
				}
				fmt.Fprintf(&b, "    %5d  %s %s\n", it.Qty, itName, it.Item.Bracketed())
			}
		}
		if len(u.Char.Skills) > 0 {
			b.WriteString("  Skills:\n")
			for _, sk := range u.Char.Skills {
				state := sk.Know.String()
				if sk.Know == model.SkillDont && sk.Researched {
					state = "researched"
				}
				fmt.Fprintf(&b, "    %s (%s, %d.%02d days)\n", sk.Skill.Bracketed(), state,
					sk.DaysStudied/model.StudyUnitsPerDay, sk.DaysStudied%model.StudyUnitsPerDay*100/model.StudyUnitsPerDay)
			}
		}
		if evs := unitEvents[uid]; len(evs) > 0 {
			b.WriteString("  Log:\n")
			for _, ev := range evs {
				fmt.Fprintf(&b, "    %2d: %s\n", ev.Day, ev.Message)
			}
		}
		if pending := orders.UnitOrders(w, playerID, uid); len(pending) > 0 {
			b.WriteString("  Pending Orders:\n")
			for _, line := range pending {
				fmt.Fprintf(&b, "    %s\n", line)
			}
		}
	}

	id.Sort(locOrder)
	if len(locOrder) > 0 {
		b.WriteString("\nLocations:\n")
		for _, locID := range locOrder {
			le, ok := w.Get(locID)
			if !ok {
				continue
			}
			fmt.Fprintf(&b, "  %s %s (%s)\n", le.Name, le.ID.Bracketed(), le.Subkind)
			exits := w.ExitsFromLoc(playerID, locID)
			for _, ex := range exits {
				if ex.Hidden {
					continue
				}
				destName := ex.Destination.Code()
				if de, ok := w.Get(ex.Destination); ok && de.Name != "" {
					destName = de.Name
				}
				dirLabel := ex.Direction.String()
				if ex.Road != id.Zero {
					dirLabel = "road"
				}
				fmt.Fprintf(&b, "    %-5s -> %s %s (%d days)\n", dirLabel, destName, ex.Destination.Bracketed(), ex.Distance)
			}
			var sublocs, chars, posts []id.EntityID
			for _, childID := range le.Here {
				ce, ok := w.Get(childID)
				if !ok {
					continue
				}
				switch ce.Kind {
				case model.KindPost:
					posts = append(posts, childID)
				case model.KindLoc, model.KindShip:
					if ce.Loc != nil && ce.Loc.Hidden && !w.IsKnown(playerID, childID) {
						continue
					}
					sublocs = append(sublocs, childID)
				case model.KindChar:
					chars = append(chars, childID)
				}
			}
			id.Sort(sublocs)
			id.Sort(chars)
			if len(sublocs) > 0 {
				b.WriteString("    Sublocations:\n")
				for _, sid := range sublocs {
					se, _ := w.Get(sid)
					fmt.Fprintf(&b, "      %s %s (%s)\n", se.Name, sid.Bracketed(), se.Subkind)
				}
			}
			// Signs posted here (olympia/display.c:show_loc_posts).
			for _, pid := range posts {
				pe, _ := w.Get(pid)
				if pe.Misc == nil {
					continue
				}
				by := pe.Misc.PostedBy.Bracketed()
				if ce, ok := w.Get(pe.Misc.PostedBy); ok && ce.Name != "" {
					by = ce.Name + " " + by
				}
				fmt.Fprintf(&b, "    Posted by %s:\n", by)
				for i, l := range pe.Misc.PostText {
					if i == 0 {
						l = `"` + l
					}
					if i == len(pe.Misc.PostText)-1 {
						l += `"`
					}
					fmt.Fprintf(&b, "      %s\n", l)
				}
			}
			if len(chars) > 0 {
				b.WriteString("    Seen Here:\n")
				for _, cid := range chars {
					ce, _ := w.Get(cid)
					fmt.Fprintf(&b, "      %s %s\n", ce.Name, cid.Bracketed())
				}
			}
		}
	}

	return b.String(), nil
}

// numberWord spells out small counts (olympia/u.c:nice_num).
func numberWord(n int) string {
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return fmt.Sprint(n)
}
