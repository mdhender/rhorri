// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/world"
)

// resolveExit finds a matching ExitView from where for arg (direction name,
// destination EntityID, or road EntityID) (olympia/move.c:parse_exit_dir).
func resolveExit(w *world.World, who, where id.EntityID, arg string, allowWater, allowFly bool) (*world.ExitView, string) {
	exits := w.ExitsFromLoc(who, where)

	// Try direction first.
	if dir, err := model.ParseDirection(strings.ToLower(arg)); err == nil && dir != model.DirNone {
		var best *world.ExitView
		var blocked *world.ExitView
		for i := range exits {
			ex := &exits[i]
			if ex.Direction != dir {
				continue
			}
			if ex.Hidden {
				continue
			}
			if isPassable(ex, allowWater, allowFly) {
				if best == nil {
					best = ex
				}
			} else if blocked == nil {
				blocked = ex
			}
		}
		if best != nil {
			return best, ""
		}
		if blocked != nil {
			return nil, exitBlockedReason(blocked)
		}
		return nil, fmt.Sprintf("No exit %s from %s.", dir, where)
	}

	// Try EntityID (destination location, ship, or road).
	targetID, err := id.ParseBracketed(arg)
	if err != nil {
		return nil, fmt.Sprintf("Unknown destination %q.", arg)
	}
	if targetID == where {
		return nil, fmt.Sprintf("Already in %s.", where)
	}

	var best *world.ExitView
	var blocked *world.ExitView
	for i := range exits {
		ex := &exits[i]
		if ex.Destination != targetID && ex.Road != targetID {
			continue
		}
		if ex.Hidden {
			continue
		}
		if isPassable(ex, allowWater, allowFly) {
			if best == nil {
				best = ex
			}
		} else if blocked == nil {
			blocked = ex
		}
	}
	if best != nil {
		return best, ""
	}
	if blocked != nil {
		return nil, exitBlockedReason(blocked)
	}
	return nil, fmt.Sprintf("No visible route from %s to %s.", where, targetID)
}

func isPassable(ex *world.ExitView, allowWater, allowFly bool) bool {
	if ex.MagicBarrier {
		return false
	}
	if allowFly {
		return true
	}
	if ex.Water {
		return allowWater
	}
	if ex.Impassable {
		return false
	}
	return true
}

func exitBlockedReason(ex *world.ExitView) string {
	if ex.MagicBarrier {
		return fmt.Sprintf("A magical barrier prevents entry into %s.", ex.Destination)
	}
	if ex.Water {
		return fmt.Sprintf("Cannot walk across water to %s.", ex.Destination)
	}
	return fmt.Sprintf("The route to %s is impassable.", ex.Destination)
}

func checkEntryAdmission(w *world.World, who, dest id.EntityID) (bool, string) {
	de, ok := w.Get(dest)
	if !ok {
		return false, "Destination does not exist."
	}
	if de.Subloc != nil && de.Subloc.Control != nil && de.Subloc.Control.Closed {
		owner := w.BuildingOwner(dest)
		if owner != id.Zero && !w.WillAdmit(owner, who, dest) {
			return false, fmt.Sprintf("%s is closed to entry.", dest)
		}
	}
	if de.Loc != nil && de.Loc.Control != nil && de.Loc.Control.Closed {
		owner := w.BuildingOwner(dest)
		if owner != id.Zero && !w.WillAdmit(owner, who, dest) {
			return false, fmt.Sprintf("%s is closed to entry.", dest)
		}
	}
	return true, ""
}

// cmdMoveStart begins a land MOVE order (olympia/move.c:v_move).
func cmdMoveStart(ctx *Context) (int, bool) {
	return startCharMove(ctx, false)
}

// cmdFlyStart begins a FLY order (olympia/move.c:v_fly).
func cmdFlyStart(ctx *Context) (int, bool) {
	return startCharMove(ctx, true)
}

func startCharMove(ctx *Context, flying bool) (int, bool) {
	w := ctx.World
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventMove, "move_error", "MOVE requires a direction or destination.", nil)
		return 0, false
	}
	if w.StackParent(ctx.Who) != id.Zero {
		ctx.Engine.emit(ctx.Who, model.EventMove, "move_error", "Must unstack before moving independently.", nil)
		return 0, false
	}

	if flying {
		if !w.CanFly(ctx.Who) {
			ctx.Engine.emit(ctx.Who, model.EventMove, "fly_overloaded", "Stack does not have enough flying capacity.", nil)
			return 0, false
		}
	} else {
		if !w.CanWalk(ctx.Who) {
			ctx.Engine.emit(ctx.Who, model.EventMove, "move_overloaded", "Stack is too heavy to move.", nil)
			return 0, false
		}
	}

	where := w.Subloc(ctx.Who)
	ex, reason := resolveExit(w, ctx.Who, where, ctx.Args[0], false, flying)
	if ex == nil {
		ctx.Engine.emit(ctx.Who, model.EventMove, "move_blocked", reason, nil)
		return 0, false
	}
	if ok, msg := checkEntryAdmission(w, ctx.Who, ex.Destination); !ok {
		ctx.Engine.emit(ctx.Who, model.EventMove, "move_refused", msg, nil)
		return 0, false
	}

	days := travelDays(w, ctx.Who, ex, flying)
	ctx.Cmd.Target = ex.Destination

	// Store road ID if moving via road so arrival can mark both ends known.
	if ex.Road != id.Zero {
		discoverRoad(w, ctx.Who, where, ex)
	}

	// Zero-day move (e.g. entering a building or ship) completes immediately.
	if days == 0 {
		completeCharMove(ctx, where, ex.Destination, flying)
		queueRemainingHops(ctx, flying)
		return 0, true
	}

	for _, m := range w.StackMembers(ctx.Who) {
		if me, ok := w.Get(m); ok && me.Char != nil {
			me.Char.Moving = days
		}
	}

	mode := "walk"
	if flying {
		mode = "fly"
	} else if w.CanRide(ctx.Who) {
		mode = "ride"
	}
	ctx.Engine.emit(ctx.Who, model.EventMove, "move_depart",
		fmt.Sprintf("Departing %s for %s (%s, %d days).", where, ex.Destination, mode, days),
		map[string]any{"from": where.Code(), "to": ex.Destination.Code(), "days": days, "mode": mode})
	return days, true
}

func travelDays(w *world.World, who id.EntityID, ex *world.ExitView, flying bool) int {
	days := ex.Distance
	if days <= 0 {
		return 0
	}
	if flying {
		if w.LocDepth(ex.Destination) == model.DepthProvince {
			days = 3
		} else if days > 1 {
			days = 1
		}
	} else if w.CanRide(who) && days > 1 {
		days = (days + 1) / 2
	}
	if w.GetEffect(who, model.EffectFastMove, 0) > 0 && days > 1 {
		days--
	}
	if w.GetEffect(who, model.EffectSlowMove, 0) > 0 {
		days++
	}
	return days
}

func cmdMoveFinish(ctx *Context) (bool, bool) {
	where := ctx.World.Subloc(ctx.Who)
	dest := ctx.Cmd.Target
	flying := ctx.Cmd.Line == "fly"
	completeCharMove(ctx, where, dest, flying)
	queueRemainingHops(ctx, flying)
	return true, true
}

func cmdMoveInterrupt(ctx *Context) {
	for _, m := range ctx.World.StackMembers(ctx.Who) {
		if me, ok := ctx.World.Get(m); ok && me.Char != nil {
			me.Char.Moving = 0
		}
	}
}

func completeCharMove(ctx *Context, from, dest id.EntityID, flying bool) {
	w := ctx.World
	if err := w.SetWhere(ctx.Who, dest); err != nil {
		ctx.Engine.emit(ctx.Who, model.EventMove, "move_error", err.Error(), nil)
		return
	}
	for _, m := range w.StackMembers(ctx.Who) {
		if me, ok := w.Get(m); ok && me.Char != nil {
			me.Char.Moving = 0
			if flying {
				me.Char.TimeFlying += ctx.Cmd.DaysExecuting
			} else {
				me.Char.TimeFlying = 0
			}
		}
		w.TouchLoc(m)
	}
	ctx.Engine.emit(ctx.Who, model.EventMove, "move_arrive",
		fmt.Sprintf("Arrived at %s.", dest),
		map[string]any{"from": from.Code(), "to": dest.Code()})
}

func queueRemainingHops(ctx *Context, flying bool) {
	if len(ctx.Args) <= 1 {
		return
	}
	pl := ctx.World.Player(ctx.Who)
	if pl == id.Zero {
		return
	}
	verb := "move"
	if flying {
		verb = "fly"
	}
	nextLine := verb + " " + strings.Join(ctx.Args[1:], " ")
	_ = orders.PrependOrder(ctx.World, pl, ctx.Who, nextLine)
}

// discoverRoad marks both directions of a hidden road as known by who and all
// stack members (olympia/move.c:discover_road).
func discoverRoad(w *world.World, who, where id.EntityID, ex *world.ExitView) {
	if ex.Road == id.Zero {
		return
	}
	members := w.StackMembers(who)
	for _, m := range members {
		w.SetKnown(m, ex.Road)
	}
	for _, rev := range w.ExitsFromLoc(who, ex.Destination) {
		if rev.Road != id.Zero && rev.Destination == where {
			for _, m := range members {
				w.SetKnown(m, rev.Road)
			}
		}
	}
}

// cmdSailStart begins a SAIL order for a ship captain (olympia/move.c:v_sail).
func cmdSailStart(ctx *Context) (int, bool) {
	w := ctx.World
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_error", "SAIL requires a direction or destination.", nil)
		return 0, false
	}

	shipID := w.Subloc(ctx.Who)
	ship, ok := w.Get(shipID)
	if !ok || !w.IsShip(shipID) {
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_error", "Must be aboard a ship to sail.", nil)
		return 0, false
	}
	if !ship.Subkind.IsCompletedShip() {
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_error", "Ship is not yet completed.", nil)
		return 0, false
	}
	if w.BuildingOwner(shipID) != ctx.Who {
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_error", "Only the ship's captain may sail it.", nil)
		return 0, false
	}

	reqCrew := shipRequiredCrew(ship)
	haveCrew := countShipSailors(w, shipID)
	if haveCrew < reqCrew {
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_undercrewed",
			fmt.Sprintf("Ship requires %d sailors to sail (have %d).", reqCrew, haveCrew),
			map[string]any{"required": reqCrew, "have": haveCrew})
		return 0, false
	}
	if capLimit := ShipCapacity(ship); capLimit > 0 {
		if load := ShipWeight(w, shipID); load > capLimit {
			ctx.Engine.emit(ctx.Who, model.EventMove, "sail_overloaded",
				fmt.Sprintf("Ship is overloaded (%d/%d weight).", load, capLimit),
				map[string]any{"weight": load, "capacity": capLimit})
			return 0, false
		}
	}

	shipWhere := w.Subloc(shipID)
	ex, reason := resolveExit(w, ctx.Who, shipWhere, ctx.Args[0], true, false)
	if ex == nil {
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_blocked", reason, nil)
		return 0, false
	}
	destEnt, ok := w.Get(ex.Destination)
	if !ok {
		return 0, false
	}
	if !ex.Water && destEnt.Subkind != model.SubOcean && !w.IsPortCity(ex.Destination) {
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_blocked",
			fmt.Sprintf("Cannot sail into inland location %s.", ex.Destination), nil)
		return 0, false
	}

	days := ex.Distance
	if days < 1 {
		days = 1
	}
	if ship.Subloc != nil && ship.Subloc.Ship != nil && ship.Subloc.Ship.Hulls > 0 && days > 2 {
		s := ship.Subloc.Ship
		// Bonus speed from sails and rowing ports relative to hull count (capped at -2 days, min 2).
		propulsion := (s.Sails + s.Ports) / s.Hulls
		if propulsion > 2 {
			propulsion = 2
		}
		days -= propulsion
		if days < 2 {
			days = 2
		}
	}

	ctx.Cmd.Target = ex.Destination
	if ship.Subloc == nil {
		ship.Subloc = &model.Sublocation{}
	}
	ship.Subloc.Moving = days
	for _, m := range w.StackMembers(ctx.Who) {
		if me, ok := w.Get(m); ok && me.Char != nil {
			me.Char.Moving = days
		}
	}

	ctx.Engine.emit(ctx.Who, model.EventMove, "sail_depart",
		fmt.Sprintf("Sailing %s from %s to %s (%d days).", shipID, shipWhere, ex.Destination, days),
		map[string]any{"ship": shipID.Code(), "from": shipWhere.Code(), "to": ex.Destination.Code(), "days": days})
	return days, true
}

func cmdSailFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	shipID := w.Subloc(ctx.Who)
	ship, ok := w.Get(shipID)
	if !ok || !w.IsShip(shipID) {
		return true, false
	}
	from := w.Subloc(shipID)
	dest := ctx.Cmd.Target
	if err := w.SetWhere(shipID, dest); err != nil {
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_error", err.Error(), nil)
		return true, false
	}
	if ship.Subloc != nil {
		ship.Subloc.Moving = 0
	}
	for _, passenger := range w.AllCharHere(shipID) {
		if pe, ok := w.Get(passenger); ok && pe.Char != nil {
			pe.Char.Moving = 0
		}
		w.TouchLoc(passenger)
	}
	ctx.Engine.emit(ctx.Who, model.EventMove, "sail_arrive",
		fmt.Sprintf("%s arrived at %s.", shipID, dest),
		map[string]any{"ship": shipID.Code(), "from": from.Code(), "to": dest.Code()})

	if len(ctx.Args) > 1 {
		if pl := w.Player(ctx.Who); pl != id.Zero {
			_ = orders.PrependOrder(w, pl, ctx.Who, "sail "+strings.Join(ctx.Args[1:], " "))
		}
	}
	return true, true
}

func shipRequiredCrew(ship *model.Entity) int {
	switch ship.Subkind {
	case model.SubRaft, model.SubGhostShip:
		return 0
	case model.SubGalley:
		return 14
	case model.SubRoundship:
		return 8
	case model.SubShip:
		if ship.Subloc != nil && ship.Subloc.Ship != nil && ship.Subloc.Ship.Hulls > 0 {
			s := ship.Subloc.Ship
			return max(1, s.Hulls+s.Sails+s.Ports)
		}
		return 1
	default:
		return 1
	}
}

func countShipSailors(w *world.World, shipID id.EntityID) int {
	total := 0
	for _, ch := range w.AllCharHere(shipID) {
		total += w.HasItem(ch, ItemSailor)
	}
	return total
}
