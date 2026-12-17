// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package id

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestFullRangeRoundTrip(t *testing.T) {
	for raw := EntityID(0); raw < MaxBox; raw++ {
		code := raw.Code()
		got, err := Parse(code)
		if err != nil {
			t.Fatalf("Parse(%q) for id %d failed: %v", code, raw, err)
		}
		if got != raw {
			t.Fatalf("round-trip mismatch for %d: code=%q parsed=%d", raw, code, got)
		}
	}
}

func TestBoundaryCodes(t *testing.T) {
	tests := []struct {
		id   EntityID
		code string
	}{
		{Zero, "0"},
		{MinReserved, "1"},
		{MaxReserved, "9999"},
		{MinProvince, "aa00"},
		{10099, "aa99"},
		{10100, "ab00"},
		{MaxProvince, "dv99"},
		{MinPlayer, "aa0"},
		{MaxPlayer, "zz9"},
		{MinLuckyChar, "a0a"},
		{MaxLuckyChar, "z9z"},
		{MinLuckyLoc, "a00"},
		{MaxLuckyLoc, "z99"},
		{MinRunoff, "aa0a"},
		{MaxBox - 1, "ju9f"},
	}

	for _, tc := range tests {
		if got := tc.id.Code(); got != tc.code {
			t.Errorf("EntityID(%d).Code() = %q, want %q", tc.id, got, tc.code)
		}
		parsed, err := Parse(tc.code)
		if err != nil {
			t.Errorf("Parse(%q) unexpected error: %v", tc.code, err)
		}
		if parsed != tc.id {
			t.Errorf("Parse(%q) = %d, want %d", tc.code, parsed, tc.id)
		}
	}
}

func TestParseCaseInsensitiveAndBracketed(t *testing.T) {
	cases := []struct {
		in   string
		want EntityID
	}{
		{"AA00", MinProvince},
		{"Dv99", MaxProvince},
		{"[aa00]", MinProvince},
		{"(ZZ9)", MaxPlayer},
		{"  [a0a]  ", MinLuckyChar},
		{"[10]", 10},
	}

	for _, tc := range cases {
		got, err := ParseBracketed(tc.in)
		if err != nil {
			t.Errorf("ParseBracketed(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ParseBracketed(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// TestParseInvalidCodes covers INTENT divergences from olympia/code.c:code_to_int()
// and scode(), verifying that trailing garbage, out-of-range CCNN/CCNC codes, and
// unmatched brackets are rejected.
func TestParseInvalidCodes(t *testing.T) {
	bad := []string{
		"",
		"-1",
		"123abc",
		"102400",
		"999999",
		"dw00", // CCNN > dv99 (would alias into player/runoff range in C)
		"zz99", // CCNN > dv99
		"ju9g", // CCNC >= MaxBox
		"zz9z", // CCNC >= MaxBox
		"aaa",  // CCC not a valid pattern
		"aaaa", // CCCC not a valid pattern
		"a",
		"ab",
		"abcde",
		"[aa00",
		"aa00]",
		"[aa00)",
	}

	for _, s := range bad {
		if got, err := ParseBracketed(s); err == nil {
			t.Errorf("ParseBracketed(%q) = %d, want error", s, got)
		}
	}
}

func TestJSONMarshaling(t *testing.T) {
	type payload struct {
		Loc   EntityID            `json:"loc"`
		Items map[EntityID]string `json:"items"`
	}

	orig := payload{
		Loc: MinProvince,
		Items: map[EntityID]string{
			10:           "peasant",
			MinRunoff:    "castle",
			MinLuckyChar: "noble",
		},
	}

	data, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}

	var decoded payload
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}

	if decoded.Loc != orig.Loc {
		t.Fatalf("Loc = %d, want %d", decoded.Loc, orig.Loc)
	}
	if len(decoded.Items) != len(orig.Items) {
		t.Fatalf("len(Items) = %d, want %d", len(decoded.Items), len(orig.Items))
	}
	for k, v := range orig.Items {
		if decoded.Items[k] != v {
			t.Errorf("Items[%v] = %q, want %q", k, decoded.Items[k], v)
		}
	}
}

func TestSort(t *testing.T) {
	ids := []EntityID{MinRunoff, 10, MinProvince, MinPlayer}
	Sort(ids)
	want := []EntityID{10, MinProvince, MinPlayer, MinRunoff}
	if !slices.Equal(ids, want) {
		t.Fatalf("Sort = %v, want %v", ids, want)
	}
}
