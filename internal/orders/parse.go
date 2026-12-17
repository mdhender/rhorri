// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package orders implements Olympia: TAG order parsing, submission ingestion,
// and per-unit order queues (olympia/input.c, olympia/eat.c, olympia/order.c).
package orders

import (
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

// IsStopLine reports whether a raw order line is a STOP order.
func IsStopLine(line string) bool {
	po, ok := ParseLine(line)
	return ok && po.Command == "stop"
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}
