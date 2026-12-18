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

// ResolveExit finds a matching ExitView from where for arg (direction name,
// destination EntityID, or road EntityID) (olympia/move.c:parse_exit_dir).
func ResolveExit(w *world.World, who, where id.EntityID, arg string, allowWater, allowFly bool) (*world.ExitView, string) {
	return resolveExit(w, who, where, arg, allowWater, allowFly)
}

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

// Smuggling skill IDs used when checking entrance fees (olympia/move.c).
const (
	skillSmuggleGoods id.EntityID = 1830
	skillSmuggleMen   id.EntityID = 1831
)

// canSneak reports whether who can sneak unseen past a province border or fee
// (olympia/move.c:can_sneak).
func canSneak(w *world.World, who, dest id.EntityID) bool {
	return w.CharReallyHidden(who) && w.Province(dest) == dest
}

// PeacefulEnter reports whether who can move from from into where without a
// fight: a hostile ruler or a closed border that does not admit who keeps
// him out unless he can sneak in (olympia/move.c:peaceful_enter).
func PeacefulEnter(w *world.World, who, from, where id.EntityID) bool {
	ruler := w.ControlsLoc(where)
	if ruler != id.Zero && w.IsHostile(ruler, who) && !canSneak(w, who, where) {
		return false
	}
	pl := w.PlayerControlsLoc(where)
	if pl == id.Zero || ruler == id.Zero {
		return true
	}
	de, ok := w.Get(where)
	if !ok {
		return false
	}
	closed := (de.Loc != nil && de.Loc.Control != nil && de.Loc.Control.Closed) ||
		(de.Subloc != nil && de.Subloc.Control != nil && de.Subloc.Control.Closed)
	if !closed || w.SomewhereInside(where, from) {
		return true
	}
	if fe, ok := w.Get(from); ok && (fe.Subkind == model.SubMine || fe.Subkind == model.SubMineNotDone) {
		return true
	}
	return w.WillAdmit(pl, who, ruler) || canSneak(w, who, where)
}

func checkEntryAdmission(w *world.World, who, dest id.EntityID) (bool, string) {
	de, ok := w.Get(dest)
	if !ok {
		return false, "Destination does not exist."
	}
	// Only a priest of a temple's god may enter it; others enter stacked
	// beneath him (olympia/move.c:check_guilds).
	if religion := w.TempleReligion(dest); religion != id.Zero && w.PriestOf(who) != religion {
		return false, fmt.Sprintf("Only a priest of %s may enter %s.", w.SkillName(religion), dest)
	}
	if de.Subloc != nil && de.Subloc.Control != nil && de.Subloc.Control.Closed {
		owner := w.BuildingOwner(dest)
		if owner != id.Zero && !w.WillAdmit(owner, who, dest) {
			return false, fmt.Sprintf("%s is closed to entry.", dest)
		}
	}
	if de.Loc != nil && de.Loc.Control != nil && de.Loc.Control.Closed {
		owner := w.BuildingOwner(dest)
		if owner != id.Zero && !w.WillAdmit(owner, who, dest) && !canSneak(w, who, dest) {
			return false, fmt.Sprintf("%s is closed to entry.", dest)
		}
	}
	return true, ""
}

// entranceFeeController returns the active fee control and fee recipient when
// who enters dest from from, or (nil, id.Zero) if no entrance fee applies
// (olympia/move.c:1335-1400).
func (e *Engine) entranceFeeController(who, from, dest id.EntityID) (*model.LocControl, id.EntityID) {
	w := e.World
	de, ok := w.Get(dest)
	if !ok {
		return nil, id.Zero
	}
	if de.Subloc != nil && de.Subloc.Control != nil &&
		!w.SomewhereInside(dest, from) &&
		(de.Subloc.Control.Weight > 0 || de.Subloc.Control.Men > 0 || de.Subloc.Control.Nobles > 0) {
		ruler := w.BuildingOwner(dest)
		if ruler != id.Zero && !w.WillAdmit(ruler, who, dest) && !canSneak(w, who, dest) {
			return de.Subloc.Control, ruler
		}
		return nil, id.Zero
	}
	if de.Loc != nil && de.Loc.Control != nil &&
		(de.Loc.Control.Weight > 0 || de.Loc.Control.Men > 0 || de.Loc.Control.Nobles > 0) &&
		!w.SomewhereInside(dest, from) &&
		w.LocDepth(from) == model.DepthProvince {
		// Find garrison ruler for province fees.
		var garr id.EntityID
		for _, child := range de.Here {
			if ce, ok := w.Get(child); ok && ce.Subkind == model.SubGarrison {
				garr = child
				break
			}
		}
		if garr == id.Zero {
			return nil, id.Zero
		}
		ruler := garr
		if ge, ok := w.Get(garr); ok && ge.Misc != nil && ge.Misc.GarrCastle != id.Zero {
			if owner := w.BuildingOwner(ge.Misc.GarrCastle); owner != id.Zero {
				ruler = owner
			}
		}
		if !w.WillAdmit(ruler, who, dest) && (e.MayRuleHere == nil || !e.MayRuleHere(who, dest)) && !canSneak(w, who, dest) {
			return de.Loc.Control, ruler
		}
	}
	return nil, id.Zero
}

func (e *Engine) checkSmuggling(who id.EntityID, sk id.EntityID) bool {
	w := e.World
	if w.HasSkill(who, sk) != model.SkillKnown {
		return false
	}
	chance := 50 + w.SkillExp(who, sk)
	roll, err := w.System.RNG.Range(1, 100)
	return err == nil && roll < chance
}

func (e *Engine) smuggleSavings(who id.EntityID, cost int, sk id.EntityID) int {
	w := e.World
	pct, err := w.System.RNG.Range(50, 100)
	if err != nil {
		return 0
	}
	reduce := (cost * pct) / 100
	if reduce < 1 {
		reduce = 1
	}
	if reduce > cost {
		reduce = cost
	}
	w.AddSkillExp(who, sk)
	return reduce
}

func (e *Engine) smuggleFine(cost int) int {
	mult, err := e.World.System.RNG.Range(5, 13)
	if err != nil {
		return max(cost, 1)
	}
	fine := (cost * mult) / 8
	if fine < 1 {
		fine = 1
	}
	return fine
}

func (e *Engine) stackAllGold(who id.EntityID) int {
	total := 0
	for _, m := range e.World.StackMembers(who) {
		total += e.World.HasItem(m, ItemGold)
	}
	return total
}

func (e *Engine) chargeStackGold(who id.EntityID, amount int) bool {
	if amount <= 0 {
		return true
	}
	if e.stackAllGold(who) < amount {
		return false
	}
	rem := amount
	for _, m := range e.World.StackMembers(who) {
		if rem <= 0 {
			break
		}
		have := e.World.HasItem(m, ItemGold)
		if have > 0 {
			take := min(have, rem)
			e.World.SubItem(m, ItemGold, take)
			rem -= take
		}
	}
	return true
}

func (e *Engine) paySmuggleFine(ctx *Context, fine int, ruler id.EntityID) bool {
	w := e.World
	total := e.stackAllGold(ctx.Who)
	if total < fine {
		if total > 0 {
			_ = e.chargeStackGold(ctx.Who, total)
			_ = w.AddItem(ruler, ItemGold, total)
		}
		e.emit(ctx.Who, model.EventMove, "smuggle_caught_unpaid",
			fmt.Sprintf("Caught smuggling and fined %d gold; could not pay full fine and turned away.", fine),
			map[string]any{"fine": fine, "paid": total})
		return false
	}
	_ = e.chargeStackGold(ctx.Who, fine)
	_ = w.AddItem(ruler, ItemGold, fine)
	e.emit(ctx.Who, model.EventMove, "smuggle_caught_fined",
		fmt.Sprintf("Caught smuggling, fined %d gold, and detained for questioning for 3 days.", fine),
		map[string]any{"fine": fine})
	if pl := w.Player(ctx.Who); pl != id.Zero {
		_ = orders.PrependOrder(w, pl, ctx.Who, "wait time 3")
	}
	return true
}

// checkEntranceFees evaluates entrance tariffs and smuggling attempts
// (olympia/move.c:calc_entrance_fee, charge_entrance_fees).
func (e *Engine) checkEntranceFees(ctx *Context, from, dest id.EntityID) bool {
	ctrl, ruler := e.entranceFeeController(ctx.Who, from, dest)
	if ctrl == nil || ruler == id.Zero {
		return true
	}
	w := e.World
	we, ok := w.Get(ctx.Who)
	if !ok || we.Char == nil {
		return true
	}
	if we.Char.Pay <= 0 {
		e.emit(ctx.Who, model.EventMove, "move_fee_refused",
			fmt.Sprintf("%s is charging for entrance and you are not willing to pay.", dest),
			map[string]any{"dest": dest.Code()})
		return false
	}

	applySmuggle := func(cost int, ef model.EffectType, sk id.EntityID, label string) (int, bool) {
		if cost <= 0 || w.GetEffect(ctx.Who, ef, 0) == 0 {
			return cost, true
		}
		if e.checkSmuggling(ctx.Who, sk) {
			reduce := e.smuggleSavings(ctx.Who, cost, sk)
			if reduce > 0 {
				e.emit(ctx.Who, model.EventMove, "smuggle_success",
					fmt.Sprintf("Smuggled %d gold worth of %s unseen through the gates.", reduce, label),
					map[string]any{"saved": reduce, "kind": label})
			}
			return cost - reduce, true
		}
		if roll, err := w.System.RNG.Range(1, 4); err == nil && roll == 1 {
			// INTENT: olympia/move.c:815,851 pass w_cost instead of m_cost /
			// n_cost to smuggle_fine when caught smuggling men or nobles; each
			// category's fine is based on its own tariff cost (r.texi
			// "Smuggle Men [1831]").
			fine := e.smuggleFine(cost)
			if !e.paySmuggleFine(ctx, fine, ruler) {
				return -1, false
			}
		}
		return cost, true
	}

	wCost, mCost, nCost := 0, 0, 0
	if ctrl.Weight > 0 {
		wt := w.StackWeights(ctx.Who)
		wCost = (ctrl.Weight * wt.LandWeight) / 1000
		var ok bool
		if wCost, ok = applySmuggle(wCost, model.EffectSmuggleGoods, skillSmuggleGoods, "goods"); !ok {
			return false
		}
	}
	if ctrl.Men > 0 {
		mCost = (ctrl.Men * w.CountStackAny(ctx.Who)) / 100
		var ok bool
		if mCost, ok = applySmuggle(mCost, model.EffectSmuggleMen, skillSmuggleMen, "men"); !ok {
			return false
		}
	}
	if ctrl.Nobles > 0 {
		nCost = ctrl.Nobles * len(w.StackMembers(ctx.Who))
		var ok bool
		if nCost, ok = applySmuggle(nCost, model.EffectSmuggleMen, skillSmuggleMen, "nobles"); !ok {
			return false
		}
	}

	total := wCost + mCost + nCost
	if total <= 0 {
		return true
	}
	if we.Char.Pay < total {
		e.emit(ctx.Who, model.EventMove, "move_fee_refused",
			fmt.Sprintf("Refused to pay %d gold to enter %s, so you are turned away.", total, dest),
			map[string]any{"dest": dest.Code(), "cost": total})
		return false
	}
	if !e.chargeStackGold(ctx.Who, total) {
		e.emit(ctx.Who, model.EventMove, "move_fee_unaffordable",
			fmt.Sprintf("Can't afford %d gold in fees to enter %s, so you are turned away.", total, dest),
			map[string]any{"dest": dest.Code(), "cost": total})
		return false
	}
	_ = w.AddItem(ruler, ItemGold, total)
	e.emitTarget(ctx.Who, ruler, model.EventMove, "move_fee_paid",
		fmt.Sprintf("Paid %d gold in entrance fees to enter %s.", total, dest),
		map[string]any{"dest": dest.Code(), "cost": total})
	return true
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
	if !ctx.Engine.checkEntranceFees(ctx, where, ex.Destination) {
		return 0, false
	}

	days, forcedMode := travelDays(w, ctx.Who, ex, flying)
	ctx.Cmd.Target = ex.Destination
	if forcedMode != 0 {
		if ctx.Cmd.Data == nil {
			ctx.Cmd.Data = make(map[string]int)
		}
		ctx.Cmd.Data["forced_mode"] = forcedMode
		ctx.Cmd.Data["forced_days"] = days
	}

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
	} else if forcedMode == forcedRide {
		mode = "forced_ride"
	} else if forcedMode == forcedMarch {
		mode = "forced_march"
	} else if w.CanRide(ctx.Who) {
		mode = "ride"
	}
	ctx.Engine.emit(ctx.Who, model.EventMove, "move_depart",
		fmt.Sprintf("Departing %s for %s (%s, %d days).", where, ex.Destination, mode, days),
		map[string]any{"from": where.Code(), "to": ex.Destination.Code(), "days": days, "mode": mode})
	return days, true
}

const (
	forcedMarch = 1
	forcedRide  = 2
)

func travelDays(w *world.World, who id.EntityID, ex *world.ExitView, flying bool) (int, int) {
	days := ex.Distance
	if days <= 0 {
		return 0, 0
	}
	forcedMode := 0
	riding := false
	if flying {
		if w.LocDepth(ex.Destination) == model.DepthProvince {
			days = 3
		} else if days > 1 {
			days = 1
		}
	} else if w.CanRide(who) && days > 1 {
		days = (days + 1) / 2
		riding = true
	}
	if flying {
		return days, 0
	}
	// Forced March [3484] halves land travel time (riding or walking) when the
	// hero is completely alone (olympia/move.c:move_exit_land).
	if w.GetEffect(who, model.EffectForcedMarch, 0) > 0 && w.CharReallyAlone(who) {
		days -= days / 2
		if riding {
			forcedMode = forcedRide
		} else {
			forcedMode = forcedMarch
		}
	}
	// Find Mountain/Forest Trail halves the trip into the priest's holy
	// terrain and is used up; Obscure Mountain/Forest Trails doubles the trip
	// into the province, except for priests of its god
	// (olympia/move.c:move_exit_land).
	if w.GetEffect(who, model.EffectFastMove, 0) > 0 && w.IsHolyTerrain(who, ex.Destination) {
		days -= days / 2
		w.DeleteAllEffects(who, model.EffectFastMove, 0)
	}
	if w.GetEffect(ex.Destination, model.EffectSlowMove, 0) > 0 && !w.IsHolyTerrain(who, ex.Destination) {
		days += days
	}
	return days, forcedMode
}

func cmdMoveFinish(ctx *Context) (bool, bool) {
	where := ctx.World.Subloc(ctx.Who)
	dest := ctx.Cmd.Target
	flying := ctx.Cmd.Line == "fly"
	completeCharMove(ctx, where, dest, flying)
	if !flying && ctx.Cmd.DaysExecuting > 0 {
		applyForcedMarchCost(ctx)
	}
	queueRemainingHops(ctx, flying)
	return true, true
}

// applyForcedMarchCost applies health or mount loss after a forced march or
// forced ride and clears EffectForcedMarch after any non-zero-day land move
// (olympia/move.c:3120-3135, doc/r.texi "Forced March [3484]").
func applyForcedMarchCost(ctx *Context) {
	w := ctx.World
	mode := ctx.Cmd.Data["forced_mode"]
	days := ctx.Cmd.Data["forced_days"]
	if days <= 0 {
		days = ctx.Cmd.DaysExecuting
	}
	w.DeleteAllEffects(ctx.Who, model.EffectForcedMarch, 0)
	switch mode {
	case forcedMarch:
		ctx.Engine.emit(ctx.Who, model.EventMove, "forced_march_cost",
			fmt.Sprintf("Forced march costs %d health point(s).", days),
			map[string]any{"damage": days})
		ctx.Engine.AddCharDamage(ctx.Who, days, id.Zero)
	case forcedRide:
		// INTENT: olympia/move.c:3126 kills a mount on rnd(1,100) < c->f*20;
		// doc/r.texi "Forced March [3484]" gives a 20% chance per day (<=).
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll <= days*20 {
			killRandomMount(ctx)
		}
	}
}

func killRandomMount(ctx *Context) {
	w := ctx.World
	ent, ok := w.Get(ctx.Who)
	if !ok {
		return
	}
	for _, entry := range ent.Items {
		if entry.Qty <= 0 {
			continue
		}
		if it := ctx.Engine.itemDef(entry.Item); it != nil && it.RideCap >= 100 {
			w.SubItem(ctx.Who, entry.Item, 1)
			ctx.Engine.emit(ctx.Who, model.EventMove, "forced_ride_mount_died",
				fmt.Sprintf("The forced ride kills one %s.", ctx.Engine.ItemName(entry.Item)),
				map[string]any{"item": entry.Item.Code()})
			return
		}
	}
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
	w.ClearContacts(ctx.Who)
	ctx.Engine.emit(ctx.Who, model.EventMove, "move_arrive",
		fmt.Sprintf("Arrived at %s.", dest),
		map[string]any{"from": from.Code(), "to": dest.Code()})
	ctx.Engine.checkArrivalEffects(ctx.Who, dest, flying)
	ctx.Engine.wildernessAttackCheck(ctx.Who, dest)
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
	// Favorable wind bonus (olympia/move.c:2219, 2333).
	if w.WeatherHere(shipWhere, model.SubWind) > 0 && days > 1 {
		days--
		ctx.Engine.emit(ctx.Who, model.EventMove, "sail_wind_bonus",
			"Favorable winds speed our progress.", nil)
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
	MoveBoundStorms(ctx.Engine, shipID, dest)
	ctx.Engine.checkArrivalEffects(shipID, dest, false)
	ShipStormCheck(ctx.Engine, shipID)
	if !w.IsShip(shipID) || w.Subloc(ctx.Who) != shipID {
		return true, true
	}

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
