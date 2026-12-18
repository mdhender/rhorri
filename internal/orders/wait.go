// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package orders

import (
	"fmt"
	"strconv"
	"strings"

	"rhorri/internal/id"
)

// waitAliases maps the alternate spellings in olympia/c1.c:wait_tags to their
// canonical conditions.
var waitAliases = map[string]string{
	"raining": "rain", "foggy": "fog", "windy": "wind", "misty": "mist",
	"teach": "teacher", "month": "turn",
}

// waitArity is the number of arguments each WAIT condition takes
// (olympia/c1.c:parse_wait_args). "item" takes an optional quantity and
// "flag" an optional unit or faction; both are handled in ParseWait.
var waitArity = map[string]int{
	"time": 1, "day": 1, "turn": 1, "unit": 1, "gold": 1, "loc": 1, "shiploc": 1,
	"stack": 1, "ferry": 1, "ship": 1, "teacher": 1, "item": 1, "flag": 1,
	"top": 0, "rain": 0, "fog": 0, "wind": 0, "mist": 0, "not": 0, "owner": 0,
	"clear": 0, "alone": 0,
}

// WaitCond is one parsed WAIT condition (olympia/c1.c:struct wait_arg).
type WaitCond struct {
	Tag  string
	N    int
	Ref  id.EntityID
	Qty  int
	Flag string
	// own is set for WAIT FLAG without a source: the waiting noble's faction.
	Own bool
}

// ParseWait parses WAIT conditions (olympia/c1.c:parse_wait_args).
func ParseWait(args []string) ([]WaitCond, error) {
	var out []WaitCond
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
		c := WaitCond{Tag: tag, Qty: 1}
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
				c.N = n
			case "flag":
				c.Flag = arg
			default:
				ref, err := id.ParseBracketed(arg)
				if err != nil {
					return nil, fmt.Errorf("Bad entity '%s' for '%s'.", arg, word)
				}
				c.Ref = ref
			}
		}
		switch tag {
		case "item":
			if i < len(args) {
				if q, err := strconv.Atoi(args[i]); err == nil && q >= 0 {
					c.Qty = q
					i++
				}
			}
		case "flag":
			// FLAG f [n]: n is a unit, a faction, or 0 for anyone; it defaults
			// to the waiting noble's faction (resolved when checked).
			c.Own = true
			if i < len(args) {
				if ref, err := id.ParseBracketed(args[i]); err == nil {
					c.Ref, c.Own = ref, false
					i++
				}
			}
		}
		out = append(out, c)
	}
	if len(out) == 0 || out[len(out)-1].Tag == "not" {
		return nil, fmt.Errorf("Must say what condition to wait for.")
	}
	return out, nil
}
