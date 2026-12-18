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

// raisedFlag is a signal given with FLAG; flags last for the turn
// (olympia/c1.c:struct flag_ent).
type raisedFlag struct {
	who  id.EntityID
	flag string
}

// waitAliases maps the alternate spellings in olympia/c1.c:wait_tags to their
// canonical conditions.
var waitAliases = map[string]string{
	"raining": "rain", "foggy": "fog", "windy": "wind", "misty": "mist",
	"teach": "teacher", "month": "turn",
}

// waitArity is the number of arguments each WAIT condition takes
// (olympia/c1.c:parse_wait_args). "item" takes an optional quantity and
// "flag" an optional unit or faction; both are handled in parseWait.
var waitArity = map[string]int{
	"time": 1, "day": 1, "turn": 1, "unit": 1, "gold": 1, "loc": 1, "shiploc": 1,
	"stack": 1, "ferry": 1, "ship": 1, "teacher": 1, "item": 1, "flag": 1,
	"top": 0, "rain": 0, "fog": 0, "wind": 0, "mist": 0, "not": 0, "owner": 0,
	"clear": 0, "alone": 0,
}

// waitCond is one parsed WAIT condition (olympia/c1.c:struct wait_arg).
type waitCond struct {
	tag  string
	n    int
	ref  id.EntityID
	qty  int
	flag string
	// own is set for WAIT FLAG without a source: the waiting noble's faction.
	own bool
}

// parseWait parses WAIT conditions (olympia/c1.c:parse_wait_args).
func (e *Engine) parseWait(args []string) ([]waitCond, error) {
	var out []waitCond
	for i := 0; i < len(args); {
		word := args[i]
		tag := strings.ToLower(word)
		if alias, ok := waitAliases[tag]; ok {
			tag = alias
		}
		arity, ok := waitArity[tag]
		if !ok {
			return nil, fmt.Errorf("Unknown condition '%s'.", word)
		}
		i++
		c := waitCond{tag: tag, qty: 1}
		if arity > 0 {
			if i >= len(args) {
				if tag == "flag" {
					return nil, fmt.Errorf("Flag missing.")
				}
				return nil, fmt.Errorf("Argument missing for '%s'.", word)
			}
			arg := args[i]
			i++
			switch tag {
			case "time", "day", "turn", "gold":
				n, err := strconv.Atoi(arg)
				if err != nil || n < 0 {
					return nil, fmt.Errorf("Bad number '%s' for '%s'.", arg, word)
				}
				c.n = n
			case "flag":
				c.flag = arg
			default:
				ref, err := id.ParseBracketed(arg)
				if err != nil {
					return nil, fmt.Errorf("Bad entity '%s' for '%s'.", arg, word)
				}
				c.ref = ref
			}
		}
		switch tag {
		case "item":
			if i < len(args) {
				if q, err := strconv.Atoi(args[i]); err == nil && q >= 0 {
					c.qty = q
					i++
				}
			}
		case "flag":
			// FLAG f [n]: n is a unit, a faction, or 0 for anyone; it defaults
			// to the waiting noble's faction (resolved when checked).
			c.own = true
			if i < len(args) {
				if ref, err := id.ParseBracketed(args[i]); err == nil {
					c.ref, c.own = ref, false
					i++
				}
			}
		}
		out = append(out, c)
	}
	if len(out) == 0 || out[len(out)-1].tag == "not" {
		return nil, fmt.Errorf("Must say what condition to wait for.")
	}
	return out, nil
}

// checkWait returns why the wait ends, or "" when no condition holds yet.
// The first condition that holds ends it; NOT inverts only the condition that
// follows it (olympia/c1.c:check_wait_conditions).
func (e *Engine) checkWait(ctx *Context, conds []waitCond) (string, error) {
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
		if c.tag == "not" {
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
		switch c.tag {
		case "time":
			cond = ctx.Cmd.DaysExecuting >= c.n
			msg = fmt.Sprintf("%d days have%s passed.", c.n, isNot)
			if c.n == 1 {
				msg = fmt.Sprintf("1 day has%s passed.", isNot)
			}
		case "day":
			cond = w.System.Clock.Day >= c.n
			msg = fmt.Sprintf("today is day %d.", w.System.Clock.Day)
			if neg {
				msg = fmt.Sprintf("today is not day %d.", c.n)
			}
		case "turn":
			cond = w.System.Clock.Turn >= c.n
			msg = fmt.Sprintf("it is turn %d.", w.System.Clock.Turn)
			if neg {
				msg = fmt.Sprintf("it is not turn %d.", c.n)
			}
		case "unit":
			if ent, ok := w.Get(c.ref); !ok || ent.Kind != model.KindChar {
				return "", fmt.Errorf("%s does not exist.", c.ref.Bracketed())
			}
			cond = w.CharHere(who, c.ref)
			msg = fmt.Sprintf("%s is%s here.", c.ref.Bracketed(), isNot)
		case "gold":
			have := w.HasItem(who, ItemGold)
			cond = have >= c.n
			msg = fmt.Sprintf("%s has %d gold.", name(who), have)
			if neg {
				msg = fmt.Sprintf("%s doesn't have %d gold.", name(who), c.n)
			}
		case "item":
			have := w.HasItem(who, c.ref)
			cond = e.ItemDef(c.ref) != nil && have >= c.qty
			msg = fmt.Sprintf("%s has %d %s.", name(who), have, e.itemName(c.ref))
			if neg {
				msg = fmt.Sprintf("%s doesn't have %d %s.", name(who), c.qty, e.itemName(c.ref))
			}
		case "flag":
			from := c.ref
			if c.own {
				from = w.Player(who)
			} else if from != id.Zero {
				if _, ok := w.Get(from); !ok {
					return "", fmt.Errorf("%s does not exist.", from.Bracketed())
				}
			}
			raised := e.flagRaised(from, c.flag)
			if neg && raised < 0 {
				return "received no signal.", nil
			}
			if !neg && raised >= 0 {
				f := e.flags[raised]
				return fmt.Sprintf("%s signaled '%s'.", name(f.who), f.flag), nil
			}
			continue
		case "loc":
			cond = w.Subloc(who) == c.ref
			msg = fmt.Sprintf("%sat %s.", strings.TrimPrefix(isNot+" ", " "), name(c.ref))
		case "shiploc":
			ship := w.Subloc(who)
			if se, ok := w.Get(ship); !ok || se.Kind != model.KindShip {
				return "", fmt.Errorf("%s is not on a ship.", name(who))
			}
			if !w.IsLocOrShip(c.ref) {
				return "", fmt.Errorf("%s is not a location or ship.", c.ref.Bracketed())
			}
			cond = w.Subloc(ship) == c.ref
			msg = fmt.Sprintf("%sat %s.", strings.TrimPrefix(isNot+" ", " "), name(c.ref))
		case "stack":
			if ent, ok := w.Get(c.ref); !ok || ent.Kind != model.KindChar {
				continue // C just hangs
			}
			cond = w.StackLeader(who) == w.StackLeader(c.ref)
			msg = fmt.Sprintf("%s is%s stacked with us.", name(c.ref), isNot)
		case "top":
			cond = w.StackLeader(who) == who
			msg = fmt.Sprintf("we are%s the stack leader.", isNot)
		case "ferry":
			if se, ok := w.Get(c.ref); !ok || se.Kind != model.KindShip {
				return "", fmt.Errorf("%s is not a ship.", c.ref.Bracketed())
			}
			// SIMPLIFIED: #72 adds FERRY and its horn; until then no ferry
			// has signaled (olympia/c1.c:check_wait_conditions, ferry_horn).
			cond = false
			msg = fmt.Sprintf("the ferry has%s signaled.", isNot)
		case "ship":
			if se, ok := w.Get(c.ref); !ok || se.Kind != model.KindShip {
				return "", fmt.Errorf("%s is not a ship.", c.ref.Bracketed())
			}
			where := w.Subloc(who)
			if we, ok := w.Get(where); ok && we.Kind == model.KindShip {
				where = w.Subloc(where)
			}
			cond = where == w.Subloc(c.ref)
			msg = fmt.Sprintf("%s is%s here.", c.ref.Bracketed(), isNot)
		case "rain", "fog", "wind", "mist":
			sk := map[string]model.Subkind{"rain": model.SubRain, "fog": model.SubFog, "wind": model.SubWind, "mist": model.SubMist}[c.tag]
			cond = w.WeatherHere(w.Province(who), sk) > 0
			adj := map[string]string{"rain": "raining", "fog": "foggy", "wind": "windy", "mist": "misty"}[c.tag]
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
			cond = e.TaughtSpecific != nil && e.TaughtSpecific(who, c.ref)
			msg = fmt.Sprintf("instruction for %s is%s available.", c.ref.Bracketed(), isNot)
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
	conds, err := ctx.Engine.parseWait(ctx.Args)
	if err == nil {
		for _, c := range conds {
			if c.tag == "loc" && !ctx.World.IsLocOrShip(c.ref) {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "wait_warning",
					fmt.Sprintf("Warning: %s is not a location or ship.", c.ref.Bracketed()), nil)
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
	conds, err := ctx.Engine.parseWait(ctx.Args)
	var msg string
	if err == nil {
		msg, err = ctx.Engine.checkWait(ctx, conds)
	}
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
