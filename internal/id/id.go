// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package id implements Olympia: TAG entity identifiers and box-code encoding.
//
// See olympia/code.c for the original C implementation.
package id

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// EntityID uniquely identifies an entity ("box") in an Olympia world.
// Valid entity IDs are in [1, MaxBox). Zero represents the absence of an entity.
type EntityID int

// Entity ID ranges from olympia/code.c and olympia/oly.h.
const (
	Zero EntityID = 0

	MinReserved EntityID = 1
	MaxReserved EntityID = 9999

	MinProvince EntityID = 10000 // aa00..dv99 (CCNN, 10,000 IDs)
	MaxProvince EntityID = 19999

	MinPlayer EntityID = 20000 // aa0..zz9 (CCN, 6,760 IDs)
	MaxPlayer EntityID = 26759

	MinLuckyChar EntityID = 26760 // a0a..z9z (CNC, 6,760 IDs)
	MaxLuckyChar EntityID = 33519

	MinLuckyLoc EntityID = 33520 // a00..z99 (CNN, 2,600 IDs)
	MaxLuckyLoc EntityID = 36119

	MinRunoff EntityID = 36120 // aa0a..ju9f (CCNC, 66,280 IDs)
	MaxBox    EntityID = 102400
)

const letters = "abcdefghijklmnopqrstuvwxyz"

// IsValid reports whether id is in the valid entity range [1, MaxBox).
func (id EntityID) IsValid() bool {
	return id > 0 && id < MaxBox
}

// Code returns the canonical lowercase Olympia box code without brackets
// (olympia/code.c:int_to_code).
func (id EntityID) Code() string {
	n := int(id)
	if n < 0 || n >= int(MaxBox) {
		return strconv.Itoa(n)
	}
	if n < int(MinProvince) {
		return strconv.Itoa(n)
	}
	if n < int(MinPlayer) {
		// CCNN: 10,000..19,999
		v := n - int(MinProvince)
		num := v % 100
		v /= 100
		a := v % 26
		b := v / 26
		return fmt.Sprintf("%c%c%02d", letters[b], letters[a], num)
	}
	if n < int(MinLuckyChar) {
		// CCN: 20,000..26,759
		v := n - int(MinPlayer)
		num := v % 10
		v /= 10
		a := v % 26
		b := v / 26
		return fmt.Sprintf("%c%c%d", letters[b], letters[a], num)
	}
	if n < int(MinLuckyLoc) {
		// CNC: 26,760..33,519
		v := n - int(MinLuckyChar)
		c := v % 26
		v /= 26
		num := v % 10
		b := v / 10
		return fmt.Sprintf("%c%d%c", letters[b], num, letters[c])
	}
	if n < int(MinRunoff) {
		// CNN: 33,520..36,119
		v := n - int(MinLuckyLoc)
		d2 := v % 10
		v /= 10
		d1 := v % 10
		b := v / 10
		return fmt.Sprintf("%c%d%d", letters[b], d1, d2)
	}
	// CCNC: 36,120..102,399
	v := n - int(MinRunoff)
	a := v % 26
	v /= 26
	b := v % 10
	v /= 10
	c := v % 26
	v /= 26
	return fmt.Sprintf("%c%c%d%c", letters[v], letters[c], b, letters[a])
}

// Bracketed returns the box code wrapped in square brackets, e.g. "[aa00]"
// (olympia/code.c:box_code).
func (id EntityID) Bracketed() string {
	return "[" + id.Code() + "]"
}

// String implements fmt.Stringer.
func (id EntityID) String() string {
	return id.Code()
}

// MarshalText implements encoding.TextMarshaler so EntityID serializes as its
// canonical box code in JSON values and JSON map keys.
func (id EntityID) MarshalText() ([]byte, error) {
	if id < 0 || id >= MaxBox {
		return nil, fmt.Errorf("id: out of range: %d", id)
	}
	return []byte(id.Code()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (id *EntityID) UnmarshalText(text []byte) error {
	parsed, err := Parse(string(text))
	if err != nil {
		return err
	}
	*id = parsed
	return nil
}

// Parse parses a bare Olympia box code (case-insensitive) or decimal integer
// into an EntityID.
//
// INTENT: olympia/code.c:code_to_int() uses atoi() on digit-prefixed strings
// (silently ignoring trailing garbage like "123abc") and does not bounds-check
// CCNN codes (so "zz99" silently aliases into the CCNC range). Parse rejects
// malformed strings, out-of-range CCNN codes (> dv99), and IDs >= MaxBox.
func Parse(s string) (EntityID, error) {
	if s == "" {
		return Zero, fmt.Errorf("id: empty code")
	}

	if isASCIIDigit(s[0]) {
		for i := 1; i < len(s); i++ {
			if !isASCIIDigit(s[i]) {
				return Zero, fmt.Errorf("id: invalid numeric code %q", s)
			}
		}
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 || n >= int(MaxBox) {
			return Zero, fmt.Errorf("id: numeric code out of range %q", s)
		}
		return EntityID(n), nil
	}

	if !isASCIILetter(s[0]) {
		return Zero, fmt.Errorf("id: invalid code %q", s)
	}

	switch len(s) {
	case 3:
		c0 := lowerLetter(s[0])
		if isASCIIDigit(s[1]) && isASCIILetter(s[2]) {
			// CNC: 26,760..33,519
			b := int(s[1] - '0')
			c := lowerLetter(s[2])
			return EntityID(c0*260 + b*26 + c + int(MinLuckyChar)), nil
		}
		if isASCIILetter(s[1]) && isASCIIDigit(s[2]) {
			// CCN: 20,000..26,759
			b := lowerLetter(s[1])
			c := int(s[2] - '0')
			return EntityID(c0*260 + b*10 + c + int(MinPlayer)), nil
		}
		if isASCIIDigit(s[1]) && isASCIIDigit(s[2]) {
			// CNN: 33,520..36,119
			b := int(s[1] - '0')
			c := int(s[2] - '0')
			return EntityID(c0*100 + b*10 + c + int(MinLuckyLoc)), nil
		}
		return Zero, fmt.Errorf("id: invalid 3-char code %q", s)

	case 4:
		c0 := lowerLetter(s[0])
		if isASCIILetter(s[1]) && isASCIIDigit(s[2]) && isASCIIDigit(s[3]) {
			// CCNN: 10,000..19,999 (aa00..dv99)
			b := lowerLetter(s[1])
			c := int(s[2] - '0')
			d := int(s[3] - '0')
			n := c0*2600 + b*100 + c*10 + d + int(MinProvince)
			if n > int(MaxProvince) {
				return Zero, fmt.Errorf("id: province code out of range %q", s)
			}
			return EntityID(n), nil
		}
		if isASCIILetter(s[1]) && isASCIIDigit(s[2]) && isASCIILetter(s[3]) {
			// CCNC: 36,120..102,399
			b := lowerLetter(s[1])
			c := int(s[2] - '0')
			d := lowerLetter(s[3])
			n := c0*6760 + b*260 + c*26 + d + int(MinRunoff)
			if n >= int(MaxBox) {
				return Zero, fmt.Errorf("id: runoff code out of range %q", s)
			}
			return EntityID(n), nil
		}
		return Zero, fmt.Errorf("id: invalid 4-char code %q", s)

	default:
		return Zero, fmt.Errorf("id: invalid code %q", s)
	}
}

// ParseBracketed parses a box code optionally surrounded by matching [...] or (...)
// brackets (olympia/code.c:scode).
//
// INTENT: olympia/code.c:scode() strips a leading '[' or '(' without checking
// for a matching closing delimiter. ParseBracketed requires matching delimiters
// when present.
func ParseBracketed(s string) (EntityID, error) {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '[' && s[len(s)-1] == ']') || (s[0] == '(' && s[len(s)-1] == ')') {
			s = s[1 : len(s)-1]
		}
	}
	return Parse(s)
}

// Sort sorts a slice of EntityIDs in ascending numeric order.
func Sort(ids []EntityID) {
	slices.Sort(ids)
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func lowerLetter(b byte) int {
	if b >= 'A' && b <= 'Z' {
		return int(b - 'A')
	}
	return int(b - 'a')
}
