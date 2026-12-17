// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"math"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

const (
	dataGateID  = "gate_id"
	dataGateKey = "gate_key"
)

// jumpAuraCost returns the aura needed to move a stack of totalWeight units
// (one aura per 250 weight, rounded up; olympia/gate.c:v_jump_gate).
func jumpAuraCost(totalWeight int) int {
	if totalWeight <= 0 {
		return 0
	}
	return int(math.Ceil(float64(totalWeight) / 250.0))
}

// doJump teleports who (and any units stacked beneath who) to dest, optionally
// notifying a gate's jump watcher (olympia/gate.c:do_jump).
func doJump(ctx *sim.Context, dest, gate id.EntityID, backwards bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	_ = w.Unstack(who)
	_ = w.SetWhere(who, dest)
	for _, m := range w.StackMembers(who) {
		if me, ok := w.Get(m); ok && me.Char != nil {
			me.Char.Guard = false
		}
		w.TouchLoc(m)
	}
	w.ClearContacts(who)
	e.Emit(who, model.EventSkill, "gate_jump",
		fmt.Sprintf("Successful jump to %s.", entityName(w, dest)),
		map[string]any{"dest": dest.Code(), "gate": gate.Code(), "backwards": backwards})

	if gate != id.Zero {
		if ge, ok := w.Get(gate); ok && ge.Kind == model.KindGate && ge.Gate != nil {
			watcher := ge.Gate.NotifyJumps
			if we, ok := w.Get(watcher); ok && we.Kind == model.KindChar {
				dir := ""
				if backwards {
					dir = " backwards"
				}
				e.Emit(watcher, model.EventSkill, "gate_jump_notify",
					fmt.Sprintf("%s has jumped%s through %s.", entityName(w, who), dir, entityName(w, gate)),
					map[string]any{"who": who.Code(), "gate": gate.Code(), "backwards": backwards})
			}
		}
	}
}

func nearestGateDist(w *world.World, prov id.EntityID) int {
	if pe, ok := w.Get(prov); ok && pe.Loc != nil && pe.Loc.DistFromGate > 0 {
		return pe.Loc.DistFromGate
	}
	reg := w.Region(prov)
	best := 0
	for _, g := range w.ByKind(model.KindGate) {
		gp := w.Province(g.ID)
		if gp == id.Zero || w.Region(gp) != reg {
			continue
		}
		d := w.LOSProvinceDistance(prov, gp)
		if d > 0 && (best == 0 || d < best) {
			best = d
		}
	}
	return best
}

// --- Detect gates [3001] (olympia/gate.c:v_detect_gates, d_detect_gates) ---

func startDetectGates(ctx *sim.Context) (int, bool) {
	if !checkAura(ctx.Engine, ctx.Who, 1) {
		return 0, false
	}
	return ctx.Cmd.Wait, true
}

func finishDetectGates(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !chargeAura(ctx.Engine, ctx.Who, 1) {
		return true, false
	}
	where := w.ResetCastWhere(who)
	gates := w.GatesHere(where)
	if len(gates) > 0 {
		var list []map[string]any
		for _, g := range gates {
			w.SetKnown(who, g.ID)
			entry := map[string]any{
				"gate":   g.ID.Code(),
				"sealed": g.Gate != nil && g.Gate.SealKey != 0,
			}
			if g.Gate != nil && g.Gate.ToLoc != id.Zero {
				entry["dest"] = g.Gate.ToLoc.Code()
			}
			list = append(list, entry)
		}
		e.Emit(who, model.EventSkill, "detect_gates_here",
			fmt.Sprintf("Detected %d gate(s) at %s.", len(gates), entityName(w, where)),
			map[string]any{"where": where.Code(), "gates": list})
		return true, true
	}

	prov := w.Province(where)
	if w.ProvinceGateHere(prov) != id.Zero {
		e.Emit(who, model.EventSkill, "detect_gates_province",
			"A gate exists somewhere in this province.",
			map[string]any{"province": prov.Code()})
		return true, true
	}

	dist := nearestGateDist(w, prov)
	if dist == 0 {
		e.Emit(who, model.EventSkill, "detect_gates_none",
			"There are no nearby gates.", map[string]any{"province": prov.Code(), "distance": 0})
	} else {
		e.Emit(who, model.EventSkill, "detect_gates_nearby",
			fmt.Sprintf("The nearest gate is %d province(s) away.", dist),
			map[string]any{"province": prov.Code(), "distance": dist})
	}
	return true, true
}

// --- Jump through gate [3002] (olympia/gate.c:v_jump_gate) ---

func startJumpGate(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	gateID, ok := parseEntityArg(ctx.Args, 0)
	if !ok {
		e.Emit(who, model.EventSkill, "gate_error", "Must specify a gate.", nil)
		return 0, false
	}
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil || w.Subloc(gateID) != w.Subloc(who) {
		e.Emit(who, model.EventSkill, "gate_missing", fmt.Sprintf("There is no gate %s here.", gateID), nil)
		return 0, false
	}
	w.SetKnown(who, gateID)

	key := parseIntArg(ctx.Args, 1, 0)
	if ge.Gate.SealKey > 0 && key == 0 {
		e.Emit(who, model.EventSkill, "gate_sealed", "The gate is sealed.", map[string]any{"gate": gateID.Code()})
		return 0, false
	}
	if ge.Gate.SealKey > 0 && key != ge.Gate.SealKey {
		e.Emit(who, model.EventSkill, "gate_bad_key", "Incorrect gate key. Jump fails.", map[string]any{"gate": gateID.Code()})
		return ctx.Cmd.Wait, true
	}

	wt := w.StackWeights(who)
	cost := jumpAuraCost(wt.TotalWeight)
	if !chargeAura(ctx.Engine, ctx.Who, cost) {
		return 0, false
	}
	dest := ge.Gate.ToLoc
	if !isLocOrShip(w, dest) {
		e.Emit(who, model.EventSkill, "gate_error", fmt.Sprintf("Invalid gate destination %s.", dest), nil)
		return 0, false
	}
	doJump(ctx, dest, gateID, false)
	e.Emit(who, model.EventSkill, "gate_jump_cost",
		fmt.Sprintf("Cost %d aura to jump %d weight.", cost, wt.TotalWeight),
		map[string]any{"aura": cost, "weight": wt.TotalWeight})
	return ctx.Cmd.Wait, true
}

// --- Reverse jump through gate [3038] (olympia/gate.c:v_reverse_jump) ---

func startReverseJump(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	gateID, ok := parseEntityArg(ctx.Args, 0)
	if !ok {
		e.Emit(who, model.EventSkill, "gate_error", "Must specify a gate.", nil)
		return 0, false
	}
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil || ge.Gate.ToLoc != w.Subloc(who) {
		e.Emit(who, model.EventSkill, "gate_missing", fmt.Sprintf("No gate %s leads here.", gateID), nil)
		return 0, false
	}

	key := parseIntArg(ctx.Args, 1, 0)
	if ge.Gate.SealKey > 0 && key == 0 {
		e.Emit(who, model.EventSkill, "gate_sealed", "The gate is sealed.", map[string]any{"gate": gateID.Code()})
		return 0, false
	}
	if ge.Gate.SealKey > 0 && key != ge.Gate.SealKey {
		e.Emit(who, model.EventSkill, "gate_bad_key", "Incorrect gate key. Jump fails.", map[string]any{"gate": gateID.Code()})
		return ctx.Cmd.Wait, true
	}

	wt := w.StackWeights(who)
	cost := 2 * jumpAuraCost(wt.TotalWeight)
	if !chargeAura(ctx.Engine, ctx.Who, cost) {
		return 0, false
	}
	dest := w.Subloc(gateID)
	if !isLocOrShip(w, dest) {
		e.Emit(who, model.EventSkill, "gate_error", fmt.Sprintf("Invalid gate origin %s.", dest), nil)
		return 0, false
	}
	doJump(ctx, dest, gateID, true)
	e.Emit(who, model.EventSkill, "gate_jump_cost",
		fmt.Sprintf("Cost %d aura to jump %d weight.", cost, wt.TotalWeight),
		map[string]any{"aura": cost, "weight": wt.TotalWeight})
	return ctx.Cmd.Wait, true
}

// --- Teleport [3030] (olympia/gate.c:v_teleport) ---

func startTeleport(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	dest, ok := parseEntityArg(ctx.Args, 0)
	if !ok || !isLocOrShip(w, dest) {
		e.Emit(who, model.EventSkill, "teleport_bad_dest", "There is no such location.", nil)
		return 0, false
	}
	if w.HasItem(who, sim.ItemGateCrystal) < 1 {
		e.Emit(who, model.EventSkill, "teleport_no_crystal",
			fmt.Sprintf("Teleportation requires one %s.", e.ItemName(sim.ItemGateCrystal)), nil)
		return 0, false
	}
	wt := w.StackWeights(who)
	// INTENT: olympia/gate.c:v_teleport computes w.total_weight / 250 (0 aura
	// for a solo noble of weight 100), unlike v_jump_gate which uses ceil();
	// doc/r.texi "Teleport [3030]" uses the same "one point of aura for each
	// 250 units of weight" rule as "Jump through gate [3002]", so use ceil.
	cost := jumpAuraCost(wt.TotalWeight)
	if !chargeAura(ctx.Engine, ctx.Who, cost) {
		return 0, false
	}
	w.SubItem(who, sim.ItemGateCrystal, 1)
	doJump(ctx, dest, id.Zero, false)
	e.Emit(who, model.EventSkill, "teleport_cost",
		fmt.Sprintf("Cost %d aura to teleport %d weight.", cost, wt.TotalWeight),
		map[string]any{"aura": cost, "weight": wt.TotalWeight})
	return ctx.Cmd.Wait, true
}

// --- Seal / Unseal / Force-Unseal / Reveal Key / Notify spells ---

func unsealGate(e *sim.Engine, who, gateID id.EntityID) {
	w := e.World
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil {
		return
	}
	ge.Gate.SealKey = 0
	watcher := ge.Gate.NotifyUnseal
	ge.Gate.NotifyUnseal = id.Zero
	if we, ok := w.Get(watcher); ok && we.Kind == model.KindChar {
		e.Emit(watcher, model.EventSkill, "gate_unseal_notify",
			fmt.Sprintf("%s has been unsealed by %s.", entityName(w, gateID), entityName(w, who)),
			map[string]any{"gate": gateID.Code(), "who": who.Code()})
	}
}

func storeGateArgs(ctx *sim.Context, gateID id.EntityID, key int) {
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataGateID] = int(gateID)
	ctx.Cmd.Data[dataGateKey] = key
}

// Seal gate [3031] (olympia/gate.c:v_seal_gate, d_seal_gate).
func startSealGate(ctx *sim.Context) (int, bool) {
	if !checkAura(ctx.Engine, ctx.Who, 6) {
		return 0, false
	}
	gateID, _ := parseEntityArg(ctx.Args, 0)
	key := parseIntArg(ctx.Args, 1, 0)
	if key == 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "gate_key_error", "Must specify a key to seal the gate with.", nil)
		return 0, false
	}
	if key < 1 || key > 999 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "gate_key_error", "The key must be between 1 and 999.", nil)
		return 0, false
	}
	storeGateArgs(ctx, gateID, key)
	return ctx.Cmd.Wait, true
}

func finishSealGate(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	gateID := id.EntityID(ctx.Cmd.Data[dataGateID])
	key := ctx.Cmd.Data[dataGateKey]
	if !chargeAura(ctx.Engine, ctx.Who, 6) {
		return true, false
	}
	where := w.ResetCastWhere(who)
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil || w.Subloc(gateID) != where {
		e.Emit(who, model.EventSkill, "gate_missing",
			fmt.Sprintf("There is no gate %s at %s.", gateID, where), nil)
		return true, false
	}
	if ge.Gate.SealKey != 0 {
		e.Emit(who, model.EventSkill, "gate_already_sealed",
			fmt.Sprintf("%s has been sealed by someone else.", entityName(w, gateID)), nil)
		return true, false
	}
	ge.Gate.SealKey = key
	e.Emit(who, model.EventSkill, "gate_sealed_done",
		fmt.Sprintf("Sealed %s with key %d.", entityName(w, gateID), key),
		map[string]any{"gate": gateID.Code(), "key": key})
	return true, true
}

// Unseal gate with key [3032] (olympia/gate.c:v_unseal_gate, d_unseal_gate).
func startUnsealGate(ctx *sim.Context) (int, bool) {
	if !checkAura(ctx.Engine, ctx.Who, 3) {
		return 0, false
	}
	gateID, _ := parseEntityArg(ctx.Args, 0)
	key := parseIntArg(ctx.Args, 1, 0)
	if key == 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "gate_key_error", "Must specify a key to unseal the gate.", nil)
		return 0, false
	}
	storeGateArgs(ctx, gateID, key)
	return ctx.Cmd.Wait, true
}

func finishUnsealGate(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	gateID := id.EntityID(ctx.Cmd.Data[dataGateID])
	key := ctx.Cmd.Data[dataGateKey]
	if !chargeAura(ctx.Engine, ctx.Who, 3) {
		return true, false
	}
	where := w.ResetCastWhere(who)
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil || w.Subloc(gateID) != where {
		e.Emit(who, model.EventSkill, "gate_missing",
			fmt.Sprintf("There is no gate %s at %s.", gateID, where), nil)
		return true, false
	}
	if ge.Gate.SealKey == 0 {
		e.Emit(who, model.EventSkill, "gate_not_sealed", "The gate is not sealed.", nil)
		return true, false
	}
	if key != ge.Gate.SealKey {
		e.Emit(who, model.EventSkill, "gate_bad_key", "Incorrect gate key. Unseal fails.",
			map[string]any{"gate": gateID.Code()})
		return true, true
	}
	unsealGate(e, who, gateID)
	e.Emit(who, model.EventSkill, "gate_unsealed",
		fmt.Sprintf("Successfully unsealed %s.", entityName(w, gateID)),
		map[string]any{"gate": gateID.Code()})
	return true, true
}

// Notify if gate unsealed [3033] (olympia/gate.c:v_notify_unseal, d_notify_unseal).
func startNotifyUnseal(ctx *sim.Context) (int, bool) {
	gateID, _ := parseEntityArg(ctx.Args, 0)
	key := parseIntArg(ctx.Args, 1, 0)
	if key == 0 {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "gate_key_error", "Must specify the gate seal.", nil)
		return 0, false
	}
	if !checkAura(ctx.Engine, ctx.Who, 5) {
		return 0, false
	}
	storeGateArgs(ctx, gateID, key)
	return ctx.Cmd.Wait, true
}

func finishNotifyUnseal(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	gateID := id.EntityID(ctx.Cmd.Data[dataGateID])
	key := ctx.Cmd.Data[dataGateKey]
	if !chargeAura(ctx.Engine, ctx.Who, 5) {
		return true, false
	}
	where := w.ResetCastWhere(who)
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil || w.Subloc(gateID) != where {
		e.Emit(who, model.EventSkill, "gate_missing",
			fmt.Sprintf("There is no gate %s at %s.", gateID, where), nil)
		return true, false
	}
	if ge.Gate.SealKey == 0 {
		e.Emit(who, model.EventSkill, "gate_not_sealed", "The gate is not sealed.", nil)
		return true, false
	}
	if key != ge.Gate.SealKey {
		e.Emit(who, model.EventSkill, "gate_bad_key", "Incorrect gate key. Spell fails.",
			map[string]any{"gate": gateID.Code()})
		return true, true
	}
	ge.Gate.NotifyUnseal = who
	e.Emit(who, model.EventSkill, "gate_notify_unseal_set", "Notification spell successfully cast.",
		map[string]any{"gate": gateID.Code()})
	return true, true
}

// Forcefully unseal gate [3034] (olympia/gate.c:v_rem_seal, d_rem_seal).
func startRemSeal(ctx *sim.Context) (int, bool) {
	if !checkAura(ctx.Engine, ctx.Who, 8) {
		return 0, false
	}
	gateID, _ := parseEntityArg(ctx.Args, 0)
	storeGateArgs(ctx, gateID, 0)
	return ctx.Cmd.Wait, true
}

func finishRemSeal(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	gateID := id.EntityID(ctx.Cmd.Data[dataGateID])
	if !chargeAura(ctx.Engine, ctx.Who, 8) {
		return true, false
	}
	where := w.ResetCastWhere(who)
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil || w.Subloc(gateID) != where {
		e.Emit(who, model.EventSkill, "gate_missing",
			fmt.Sprintf("There is no gate %s at %s.", gateID, where), nil)
		return true, false
	}
	if ge.Gate.SealKey == 0 {
		e.Emit(who, model.EventSkill, "gate_not_sealed", "The gate is not sealed.", nil)
		return true, false
	}
	unsealGate(e, who, gateID)
	e.Emit(who, model.EventSkill, "gate_unsealed",
		fmt.Sprintf("Unsealed %s.", entityName(w, gateID)),
		map[string]any{"gate": gateID.Code()})
	return true, true
}

// Reveal gate key [3035] (olympia/gate.c:v_reveal_key, d_reveal_key).
func startRevealKey(ctx *sim.Context) (int, bool) {
	if !checkAura(ctx.Engine, ctx.Who, 10) {
		return 0, false
	}
	gateID, _ := parseEntityArg(ctx.Args, 0)
	storeGateArgs(ctx, gateID, 0)
	return ctx.Cmd.Wait, true
}

func finishRevealKey(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	gateID := id.EntityID(ctx.Cmd.Data[dataGateID])
	if !chargeAura(ctx.Engine, ctx.Who, 10) {
		return true, false
	}
	where := w.ResetCastWhere(who)
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil || w.Subloc(gateID) != where {
		e.Emit(who, model.EventSkill, "gate_missing",
			fmt.Sprintf("There is no gate %s at %s.", gateID, where), nil)
		return true, false
	}
	if ge.Gate.SealKey == 0 {
		e.Emit(who, model.EventSkill, "gate_not_sealed",
			fmt.Sprintf("%s is not sealed.", entityName(w, gateID)), nil)
		return true, false
	}
	e.Emit(who, model.EventSkill, "gate_key_revealed",
		fmt.Sprintf("The key to %s is: %d", entityName(w, gateID), ge.Gate.SealKey),
		map[string]any{"gate": gateID.Code(), "key": ge.Gate.SealKey})
	return true, true
}

// Notify of gate jumps [3036] (olympia/gate.c:v_notify_jump, d_notify_jump).
func startNotifyJump(ctx *sim.Context) (int, bool) {
	if !checkAura(ctx.Engine, ctx.Who, 6) {
		return 0, false
	}
	gateID, _ := parseEntityArg(ctx.Args, 0)
	storeGateArgs(ctx, gateID, 0)
	return ctx.Cmd.Wait, true
}

func finishNotifyJump(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	gateID := id.EntityID(ctx.Cmd.Data[dataGateID])
	if !chargeAura(ctx.Engine, ctx.Who, 6) {
		return true, false
	}
	where := w.ResetCastWhere(who)
	ge, ok := w.Get(gateID)
	if !ok || ge.Kind != model.KindGate || ge.Gate == nil || w.Subloc(gateID) != where {
		e.Emit(who, model.EventSkill, "gate_missing",
			fmt.Sprintf("There is no gate %s at %s.", gateID, where), nil)
		return true, false
	}
	ge.Gate.NotifyJumps = who
	e.Emit(who, model.EventSkill, "gate_notify_jump_set", "Notification spell successfully cast.",
		map[string]any{"gate": gateID.Code()})
	return true, true
}
