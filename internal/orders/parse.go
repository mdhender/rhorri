// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package orders implements Olympia: TAG order parsing, submission ingestion,
// and per-unit order queues (olympia/input.c, olympia/eat.c, olympia/order.c).
package orders

import (
	"strconv"
	"strings"

	"rhorri/internal/model"
)

// ParsedOrder is a tokenized single order line ready for simulation dispatch.
type ParsedOrder struct {
	Raw         string
	Command     string
	Args        []string
	Conditional bool
}

// StripComment removes a trailing '#' comment from s while preserving '#'
// characters inside single- or double-quoted strings.
//
// INTENT: olympia/input.c:remove_comment has a loop bug where the inner
// while (*s && *s != '"') immediately exits on the opening quote without
// skipping quoted text, causing '#' inside quoted names/banners/messages to
// truncate the line. StripComment properly skips quoted spans.
func StripComment(s string) string {
	var quote byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '#' {
			return s[:i]
		}
	}
	return s
}

// SanitizeControl replaces ASCII control characters (< 32) with spaces and
// strips the high bit (olympia/input.c:remove_ctrl_chars).
func SanitizeControl(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		ch := s[i] & 0x7F
		if ch < 32 {
			ch = ' '
		}
		b.WriteByte(ch)
	}
	return b.String()
}

// Tokenize splits an order line into tokens, handling single- and double-quoted
// strings and trimming whitespace around each token (olympia/input.c:parse_line).
func Tokenize(line string) []string {
	clean := StripComment(SanitizeControl(line))
	var out []string
	i := 0
	n := len(clean)

	for i < n {
		for i < n && isSpace(clean[i]) {
			i++
		}
		if i >= n {
			break
		}
		var tok string
		if clean[i] == '"' || clean[i] == '\'' {
			q := clean[i]
			i++
			start := i
			for i < n && clean[i] != q {
				i++
			}
			tok = strings.TrimSpace(clean[start:i])
			if i < n && clean[i] == q {
				i++
			}
		} else {
			start := i
			for i < n && !isSpace(clean[i]) {
				i++
			}
			tok = clean[start:i]
		}
		out = append(out, tok)
	}
	return out
}

// ParseLine parses a raw order line into a ParsedOrder. Returns ok=false for
// blank or comment-only lines.
func ParseLine(line string) (ParsedOrder, bool) {
	trimmed := strings.TrimSpace(StripComment(SanitizeControl(line)))
	if trimmed == "" {
		return ParsedOrder{}, false
	}

	cond := false
	if strings.HasPrefix(trimmed, "?") {
		cond = true
		trimmed = strings.TrimSpace(trimmed[1:])
		if trimmed == "" {
			return ParsedOrder{}, false
		}
	}

	toks := Tokenize(trimmed)
	if len(toks) == 0 || toks[0] == "" {
		return ParsedOrder{}, false
	}

	verb := strings.ToLower(toks[0])
	args := toks[1:]
	if sc, ok := orderShortcuts[verb]; ok {
		verb, args = sc(args)
	}

	// Bare direction shorthands (n, s, e, w, north, in, out, ...) expand to "move <dir>".
	if dir, err := model.ParseDirection(verb); err == nil && dir != model.DirNone {
		newArgs := make([]string, 0, len(args)+1)
		newArgs = append(newArgs, dir.String())
		newArgs = append(newArgs, args...)
		return ParsedOrder{
			Raw:         line,
			Command:     "move",
			Args:        newArgs,
			Conditional: cond,
		}, true
	}

	return ParsedOrder{
		Raw:         line,
		Command:     verb,
		Args:        args,
		Conditional: cond,
	}, true
}

// orderShortcuts rewrites TAG's shortcut orders as the orders they stand
// for (olympia/glob.c). GO is MOVE; ENTER is MOVE IN, or MOVE to its first
// argument; EXIT is MOVE OUT (move.c:v_enter, v_exit); TAKE is GET; STONE,
// MALLORN, OPIUM and YEW are COLLECT of that resource (produce.c:v_quarry,
// v_mallorn, v_opium, v_yew). The retired TELL and the turn-13 XYZZY
// easter egg stay unknown orders.
var orderShortcuts = map[string]func(args []string) (string, []string){
	"go": func(args []string) (string, []string) { return "move", args },
	"enter": func(args []string) (string, []string) {
		if len(args) == 0 {
			return "move", []string{"in"}
		}
		return "move", args[:1]
	},
	"exit":    func([]string) (string, []string) { return "move", []string{"out"} },
	"take":    func(args []string) (string, []string) { return "get", args },
	"stone":   collectShortcut("stone"),
	"mallorn": collectShortcut("mallorn"),
	"opium":   collectShortcut("opium"),
	"yew":     collectShortcut("yew"),
}

func collectShortcut(resource string) func([]string) (string, []string) {
	return func(args []string) (string, []string) {
		return "collect", append([]string{resource}, args...)
	}
}

// TextBlockLines returns how many text lines follow a MESSAGE or POST order,
// 0 meaning "until a line reading END", and whether the order takes a text
// block at all (olympia/eat.c:do_eat_command, c2.c:parse_text_list).
func TextBlockLines(po ParsedOrder) (int, bool) {
	if po.Command != "message" && po.Command != "post" {
		return 0, false
	}
	n := 0
	if len(po.Args) > 0 {
		n, _ = strconv.Atoi(po.Args[0])
	}
	return max(n, 0), true
}

// TextLine cleans one line of MESSAGE or POST text: control characters
// become spaces and leading and trailing blanks go, but a '#' is text, not a
// comment (olympia/eat.c:eat_line_2, z.c:getlin_ew).
func TextLine(raw string) string {
	return strings.Trim(SanitizeControl(raw), " \t")
}

// IsStopLine reports whether a raw order line is a STOP order.
func IsStopLine(line string) bool {
	po, ok := ParseLine(line)
	return ok && po.Command == "stop"
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}
