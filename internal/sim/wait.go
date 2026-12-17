// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"strconv"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// waitStart validates a WAIT order and puts the unit into polling wait (-1)
// unless the condition is already satisfied (olympia/c2.c:v_wait).
func waitStart(ctx *Context) (int, bool) {
	if len(ctx.Args) == 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_error", "WAIT requires a condition.", nil)
		return 0, false
	}
	satisfied, err := evalWaitCondition(ctx, ctx.Args)
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_error", err.Error(), nil)
		return 0, false
	}
	if satisfied {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_done", "Wait finished immediately.", nil)
		return 0, true
	}
	return -1, true
}

func waitFinish(ctx *Context) (bool, bool) {
	satisfied, err := evalWaitCondition(ctx, ctx.Args)
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_error", err.Error(), nil)
		return true, false
	}
	if satisfied {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_done", "Wait finished.", nil)
		return true, true
	}
	return false, true
}

func evalWaitCondition(ctx *Context, args []string) (bool, error) {
	if len(args) == 0 {
		return false, fmt.Errorf("missing wait condition")
	}
	negate := false
	cond := strings.ToLower(args[0])
	rest := args[1:]
	if cond == "not" {
		if len(rest) == 0 {
			return false, fmt.Errorf("wait not requires a condition")
		}
		negate = true
		cond = strings.ToLower(rest[0])
		rest = rest[1:]
	}

	var matched bool
	switch cond {
	case "time":
		if len(rest) < 1 {
			return false, fmt.Errorf("wait time requires number of days")
		}
		days, err := strconv.Atoi(rest[0])
		if err != nil || days < 0 {
			return false, fmt.Errorf("wait time: invalid days %q", rest[0])
		}
		matched = ctx.Cmd.DaysExecuting >= days

	case "day":
		if len(rest) < 1 {
			return false, fmt.Errorf("wait day requires day number")
		}
		day, err := strconv.Atoi(rest[0])
		if err != nil || day < 1 || day > MonthDays {
			return false, fmt.Errorf("wait day: invalid day %q", rest[0])
		}
		matched = ctx.World.System.Clock.Day >= day

	case "loc":
		if len(rest) < 1 {
			return false, fmt.Errorf("wait loc requires a location id")
		}
		locID, err := id.ParseBracketed(rest[0])
		if err != nil {
			return false, fmt.Errorf("wait loc: invalid location %q", rest[0])
		}
		matched = ctx.World.Subloc(ctx.Who) == locID || ctx.World.Province(ctx.Who) == locID

	case "unit":
		if len(rest) < 1 {
			return false, fmt.Errorf("wait unit requires a character id")
		}
		uid, err := id.ParseBracketed(rest[0])
		if err != nil {
			return false, fmt.Errorf("wait unit: invalid unit %q", rest[0])
		}
		matched = ctx.World.Subloc(ctx.Who) == ctx.World.Subloc(uid)

	case "stack":
		if len(rest) < 1 {
			return false, fmt.Errorf("wait stack requires a character id")
		}
		uid, err := id.ParseBracketed(rest[0])
		if err != nil {
			return false, fmt.Errorf("wait stack: invalid unit %q", rest[0])
		}
		matched = ctx.World.StackLeader(ctx.Who) == ctx.World.StackLeader(uid)

	case "top":
		matched = ctx.World.StackParent(ctx.Who) == id.Zero

	case "gold":
		qty := 1
		if len(rest) >= 1 {
			q, err := strconv.Atoi(rest[0])
			if err != nil || q < 0 {
				return false, fmt.Errorf("wait gold: invalid qty %q", rest[0])
			}
			qty = q
		}
		matched = ctx.World.HasItem(ctx.Who, ItemGold) >= qty

	case "item":
		if len(rest) < 1 {
			return false, fmt.Errorf("wait item requires an item id")
		}
		itemID, err := id.ParseBracketed(rest[0])
		if err != nil {
			return false, fmt.Errorf("wait item: invalid item %q", rest[0])
		}
		qty := 1
		if len(rest) >= 2 {
			q, err := strconv.Atoi(rest[1])
			if err != nil || q < 0 {
				return false, fmt.Errorf("wait item: invalid qty %q", rest[1])
			}
			qty = q
		}
		matched = ctx.World.HasItem(ctx.Who, itemID) >= qty

	default:
		return false, fmt.Errorf("unknown wait condition %q", cond)
	}

	if negate {
		matched = !matched
	}
	return matched, nil
}
