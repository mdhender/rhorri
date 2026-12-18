// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package orders

import (
	"bufio"
	"fmt"
	"io"
	"slices"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

// MaxTextLine is the longest line of MESSAGE or POST text accepted
// (olympia/oly.h:MAX_POST).
const MaxTextLine = 60

// EatResult summarizes an order submission processed by EatOrders.
type EatResult struct {
	PlayerID     id.EntityID
	UnitsUpdated []id.EntityID
	OrdersQueued int
	Warnings     []string
}

// EatOrders reads a plain-text Olympia order submission (begin / unit / end)
// and queues the orders into w (olympia/eat.c).
//
// Format:
//
//	begin <player-id> [password]
//	unit <unit-id>
//	  <order line>
//	  ...
//	end
//
// Re-submitting orders for a unit flushes its previously queued orders before
// queueing the new ones, matching Olympia's eat.c replacement behavior.
func EatOrders(w *world.World, r io.Reader) (*EatResult, error) {
	if w == nil {
		return nil, fmt.Errorf("orders: nil world")
	}

	res := &EatResult{}
	scanner := bufio.NewScanner(r)
	var activePlayer id.EntityID
	var activeUnit id.EntityID
	seenUnits := make(map[id.EntityID]bool)
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		raw := scanner.Text()
		po, ok := ParseLine(raw)
		if !ok {
			continue
		}

		switch po.Command {
		case "begin":
			if len(po.Args) < 1 {
				return nil, fmt.Errorf("orders: line %d: begin requires player id", lineNum)
			}
			pid, err := id.ParseBracketed(po.Args[0])
			if err != nil {
				return nil, fmt.Errorf("orders: line %d: invalid player id %q: %w", lineNum, po.Args[0], err)
			}
			pe, ok := w.Get(pid)
			if !ok || pe.Kind != model.KindPlayer || pe.Player == nil {
				return nil, fmt.Errorf("orders: line %d: player %s not found", lineNum, pid)
			}
			if pe.Player.Password != "" {
				var pw string
				if len(po.Args) >= 2 {
					pw = po.Args[1]
				}
				if pw != pe.Player.Password {
					return nil, fmt.Errorf("orders: line %d: invalid password for player %s", lineNum, pid)
				}
			}
			activePlayer = pid
			activeUnit = id.Zero
			res.PlayerID = pid
			pe.Player.SentOrders = true
			pe.Player.LastOrderTurn = w.System.Clock.Turn

		case "end":
			if activePlayer != id.Zero {
				return res, nil
			}

		case "unit":
			if activePlayer == id.Zero {
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: unit outside begin/end block", lineNum))
				continue
			}
			if len(po.Args) < 1 {
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: unit requires entity id", lineNum))
				continue
			}
			uid, err := id.ParseBracketed(po.Args[0])
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: invalid unit id %q", lineNum, po.Args[0]))
				activeUnit = id.Zero
				continue
			}
			// Allow player-level orders (unit <player-id>), units owned by
			// activePlayer, and its unformed nobles, whose orders run once FORM
			// creates them (olympia/eat.c).
			if uid != activePlayer && w.Player(uid) != activePlayer {
				pe, _ := w.Get(activePlayer)
				if !slices.Contains(pe.Player.Unformed, uid) {
					res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: unit %s does not belong to player %s", lineNum, uid, activePlayer))
					activeUnit = id.Zero
					continue
				}
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: note: %s is currently an unformed unit", lineNum, uid))
			}
			activeUnit = uid
			if !seenUnits[uid] {
				FlushUnitOrders(w, activePlayer, uid)
				seenUnits[uid] = true
				res.UnitsUpdated = append(res.UnitsUpdated, uid)
			}

		default:
			if activePlayer == id.Zero {
				// Ignore preamble lines before "begin" (e.g., mail headers).
				continue
			}
			if activeUnit == id.Zero {
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: order %q with no active unit", lineNum, strings.TrimSpace(raw)))
			} else {
				trimmed := strings.TrimSpace(StripComment(SanitizeControl(raw)))
				if err := QueueOrder(w, activePlayer, activeUnit, trimmed); err != nil {
					return nil, err
				}
				res.OrdersQueued++
				if po.Command == "wait" {
					if _, err := ParseWait(po.Args); err != nil {
						res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: Bad WAIT: %s", lineNum, err))
					}
				}
			}
			// MESSAGE and POST text follows the order (olympia/eat.c:
			// do_eat_command).
			// INTENT: eat.c returns before reading the text when the unit is
			// refused, so the text is then read as orders; #68 says text is
			// never parsed as orders, so it is read as text even then, and a
			// line such as END or UNIT inside it never acts.
			n, ok := TextBlockLines(po)
			if !ok {
				continue
			}
			start, done, tooLong := lineNum, false, false
			for !done && scanner.Scan() {
				lineNum++
				text := TextLine(scanner.Text())
				if len(text) > MaxTextLine {
					tooLong = true
				}
				if activeUnit != id.Zero {
					if err := QueueOrder(w, activePlayer, activeUnit, text); err != nil {
						return nil, err
					}
				}
				if n == 0 {
					done = strings.EqualFold(strings.TrimSpace(text), "end")
				} else {
					n--
					done = n == 0
				}
			}
			if !done {
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: end of input reached before end of %s text", start, po.Command))
			}
			if tooLong {
				res.Warnings = append(res.Warnings, fmt.Sprintf("line %d: %s text has a line longer than %d characters and will be rejected", start, po.Command, MaxTextLine))
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("orders: read input: %w", err)
	}
	if activePlayer == id.Zero {
		return nil, fmt.Errorf("orders: no begin block found")
	}
	return res, nil
}
