// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
)

// raisedFlag is a signal given with FLAG; flags last for the turn
// (olympia/c1.c:struct flag_ent).
type raisedFlag struct {
	who  id.EntityID
	flag string
}

// checkWait returns why the wait ends, or "" when no condition holds yet.
// The first condition that holds ends it; NOT inverts only the condition that
// follows it (olympia/c1.c:check_wait_conditions).
func (e *Engine) checkWait(ctx *Context, conds []orders.WaitCond) (string, error) {
	w := ctx.World
	who := ctx.Who
	name := func(eid id.EntityID) string {
		if ent, ok := w.Get(eid); ok && ent.Name != "" {
			return fmt.Sprintf("%s %s", ent.Name, eid.Bracketed())
		}
		return eid.Bracketed()
	}
	not := false
	for _, c := range conds {
		if c.Tag == "not" {
			not = true
			continue
		}
		neg := not
		not = false
		isNot := ""
		if neg {
			isNot = " not"
		}
		var cond bool
		var msg string
		switch c.Tag {
		case "time":
			cond = ctx.Cmd.DaysExecuting >= c.N
			msg = fmt.Sprintf("%d days have%s passed.", c.N, isNot)
			if c.N == 1 {
				msg = fmt.Sprintf("1 day has%s passed.", isNot)
			}
		case "day":
			cond = w.System.Clock.Day >= c.N
			msg = fmt.Sprintf("today is day %d.", w.System.Clock.Day)
			if neg {
				msg = fmt.Sprintf("today is not day %d.", c.N)
			}
		case "turn":
			cond = w.System.Clock.Turn >= c.N
			msg = fmt.Sprintf("it is turn %d.", w.System.Clock.Turn)
			if neg {
				msg = fmt.Sprintf("it is not turn %d.", c.N)
			}
		case "unit":
			// INTENT: olympia/c1.c:check_wait_conditions accepts any valid
			// box and calls char_here, which for a non-character only
			// compares where the two boxes are; doc/r.texi "wait" waits
			// for a unit, so anything else is refused.
			if ent, ok := w.Get(c.Ref); !ok || ent.Kind != model.KindChar {
				return "", fmt.Errorf("%s does not exist.", c.Ref.Bracketed())
			}
			cond = w.CharHere(who, c.Ref)
			msg = fmt.Sprintf("%s is%s here.", c.Ref.Bracketed(), isNot)
		case "gold":
			have := w.HasItem(who, ItemGold)
			cond = have >= c.N
			msg = fmt.Sprintf("%s has %d gold.", name(who), have)
			if neg {
				msg = fmt.Sprintf("%s doesn't have %d gold.", name(who), c.N)
			}
		case "item":
			have := w.HasItem(who, c.Ref)
			cond = e.ItemDef(c.Ref) != nil && have >= c.Qty
			msg = fmt.Sprintf("%s has %d %s.", name(who), have, e.itemName(c.Ref))
			if neg {
				msg = fmt.Sprintf("%s doesn't have %d %s.", name(who), c.Qty, e.itemName(c.Ref))
			}
		case "flag":
			from := c.Ref
			if c.Own {
				from = w.Player(who)
			} else if from != id.Zero {
				if _, ok := w.Get(from); !ok {
					return "", fmt.Errorf("%s does not exist.", from.Bracketed())
				}
			}
			raised := e.flagRaised(from, c.Flag)
			if neg && raised < 0 {
				return "received no signal.", nil
			}
			if !neg && raised >= 0 {
				f := e.flags[raised]
				return fmt.Sprintf("%s signaled '%s'.", name(f.who), f.flag), nil
			}
			continue
		case "loc":
			cond = w.Subloc(who) == c.Ref
			msg = fmt.Sprintf("%sat %s.", strings.TrimPrefix(isNot+" ", " "), name(c.Ref))
		case "shiploc":
			ship := w.Subloc(who)
			if se, ok := w.Get(ship); !ok || se.Kind != model.KindShip {
				return "", fmt.Errorf("%s is not on a ship.", name(who))
			}
			if !w.IsLocOrShip(c.Ref) {
				return "", fmt.Errorf("%s is not a location or ship.", c.Ref.Bracketed())
			}
			cond = w.Subloc(ship) == c.Ref
			msg = fmt.Sprintf("%sat %s.", strings.TrimPrefix(isNot+" ", " "), name(c.Ref))
		case "stack":
			if ent, ok := w.Get(c.Ref); !ok || ent.Kind != model.KindChar {
				continue // C just hangs
			}
			cond = w.StackLeader(who) == w.StackLeader(c.Ref)
			msg = fmt.Sprintf("%s is%s stacked with us.", name(c.Ref), isNot)
		case "top":
			cond = w.StackLeader(who) == who
			msg = fmt.Sprintf("we are%s the stack leader.", isNot)
		case "ferry":
			if se, ok := w.Get(c.Ref); !ok || se.Kind != model.KindShip {
				return "", fmt.Errorf("%s is not a ship.", c.Ref.Bracketed())
			}
			// SIMPLIFIED: #72 adds FERRY and its horn; until then no ferry
			// has signaled (olympia/c1.c:check_wait_conditions, ferry_horn).
			cond = false
			msg = fmt.Sprintf("the ferry has%s signaled.", isNot)
		case "ship":
			if se, ok := w.Get(c.Ref); !ok || se.Kind != model.KindShip {
				return "", fmt.Errorf("%s is not a ship.", c.Ref.Bracketed())
			}
			where := w.Subloc(who)
			if we, ok := w.Get(where); ok && we.Kind == model.KindShip {
				where = w.Subloc(where)
			}
			cond = where == w.Subloc(c.Ref)
			msg = fmt.Sprintf("%s is%s here.", c.Ref.Bracketed(), isNot)
		case "rain", "fog", "wind", "mist":
			sk := map[string]model.Subkind{"rain": model.SubRain, "fog": model.SubFog, "wind": model.SubWind, "mist": model.SubMist}[c.Tag]
			cond = w.WeatherHere(w.Province(who), sk) > 0
			adj := map[string]string{"rain": "raining", "fog": "foggy", "wind": "windy", "mist": "misty"}[c.Tag]
			msg = fmt.Sprintf("it is%s %s.", isNot, adj)
		case "owner":
			cond = w.FirstCharacter(w.Subloc(who)) == who
			msg = fmt.Sprintf("we are%s the first character here.", isNot)
		case "clear":
			where := w.Subloc(who)
			cond = w.WeatherHere(where, model.SubFog) == 0 && w.WeatherHere(where, model.SubRain) == 0 &&
				w.WeatherHere(where, model.SubWind) == 0
			msg = fmt.Sprintf("it is%s clear.", isNot)
		case "alone":
			// INTENT: doc/r.texi "wait" says alone means "his stack is the only
			// stack in the location"; olympia/c1.c:check_wait_conditions counts
			// everything here, including sublocations, ships and roads, so a
			// noble in most places is never alone. Count stacks only.
			stacks := 0
			if le, ok := w.Get(w.Subloc(who)); ok {
				for _, h := range le.Here {
					if he, ok := w.Get(h); ok && he.Kind == model.KindChar {
						stacks++
					}
				}
			}
			cond = stacks == 1
			msg = fmt.Sprintf("you are%s alone.", isNot)
		case "teacher":
			cond = e.TaughtSpecific != nil && e.TaughtSpecific(who, c.Ref)
			msg = fmt.Sprintf("instruction for %s is%s available.", c.Ref.Bracketed(), isNot)
		}
		if cond != neg {
			return msg, nil
		}
	}
	return "", nil
}

// flagRaised returns the index of flag f raised by from (a unit, any unit of
// a faction, or anyone when zero), or -1 (olympia/c1.c:flag_raised).
func (e *Engine) flagRaised(from id.EntityID, f string) int {
	for i, r := range e.flags {
		if from != id.Zero && r.who != from && e.World.Player(r.who) != from {
			continue
		}
		if strings.EqualFold(r.flag, f) {
			return i
		}
	}
	return -1
}

// cmdFlag implements FLAG <signal>: signals nobles waiting with WAIT FLAG for
// the rest of the turn (olympia/c1.c:v_flag).
func cmdFlag(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "flag_missing", "Must specify what message to signal.", nil)
		return 0, false
	}
	f := ctx.Args[0]
	for _, r := range ctx.Engine.flags {
		if r.who == ctx.Who && strings.EqualFold(r.flag, f) {
			me, _ := ctx.World.Get(ctx.Who)
			ctx.Engine.emit(ctx.Who, model.EventOrder, "flag_repeat",
				fmt.Sprintf("%s has already given that signal this month.", me.Name), nil)
			return 0, false
		}
	}
	ctx.Engine.flags = append(ctx.Engine.flags, raisedFlag{who: ctx.Who, flag: f})
	return 0, true
}

// waitStart validates a WAIT order and puts the unit into polling wait (-1)
// unless a condition already holds (olympia/c1.c:v_wait).
func waitStart(ctx *Context) (int, bool) {
	conds, err := orders.ParseWait(ctx.Args)
	if err == nil {
		for _, c := range conds {
			if c.Tag == "loc" && !ctx.World.IsLocOrShip(c.Ref) {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_warning",
					fmt.Sprintf("Warning: %s is not a location or ship.", c.Ref.Bracketed()), nil)
			}
		}
	}
	done, ok := waitFinish(ctx)
	if done {
		return 0, ok
	}
	return -1, true
}

// waitFinish ends the wait once one of its conditions holds
// (olympia/c1.c:d_wait).
func waitFinish(ctx *Context) (bool, bool) {
	conds, err := orders.ParseWait(ctx.Args)
	var msg string
	if err == nil {
		msg, err = ctx.Engine.checkWait(ctx, conds)
	}
	// INTENT: olympia/c1.c:check_wait_conditions returns a parse error as
	// the reason the wait ended, so v_wait reports "Wait finished: Unknown
	// condition ..." and succeeds, and a trailing NOT never ends; eat.c
	// reports the same input as "Bad WAIT", an error. A malformed WAIT
	// fails here, so a following conditional order sees the failure.
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_error", err.Error(), nil)
		return true, false
	}
	if msg == "" {
		return false, true
	}
	ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_done", "Wait finished: "+msg, nil)
	return true, true
}
