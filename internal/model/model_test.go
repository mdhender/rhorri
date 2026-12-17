// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package model

import (
	"encoding/json"
	"testing"

	"rhorri/internal/id"
)

func TestKindRoundTrip(t *testing.T) {
	for i := range kindNames {
		k := Kind(i)
		data, err := json.Marshal(k)
		if err != nil {
			t.Fatalf("Marshal Kind(%d) failed: %v", k, err)
		}
		var got Kind
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("Unmarshal %s failed: %v", data, err)
		}
		if got != k {
			t.Fatalf("Kind round-trip: got %v, want %v", got, k)
		}
	}

	var bad Kind
	if err := json.Unmarshal([]byte(`"not_a_kind"`), &bad); err == nil {
		t.Fatal("expected error for unknown kind")
	}
}

func TestSubkindRoundTrip(t *testing.T) {
	for i := range subkindNames {
		s := Subkind(i)
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatalf("Marshal Subkind(%d) failed: %v", s, err)
		}
		var got Subkind
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("Unmarshal %s failed: %v", data, err)
		}
		if got != s {
			t.Fatalf("Subkind round-trip: got %v, want %v", got, s)
		}
	}

	var bad Subkind
	if err := json.Unmarshal([]byte(`"bogus_subkind"`), &bad); err == nil {
		t.Fatal("expected error for unknown subkind")
	}
}

func TestDirectionOppositeAndParse(t *testing.T) {
	for d := DirNorth; d <= DirOut; d++ {
		if d.Opposite().Opposite() != d {
			t.Errorf("Opposite().Opposite() for %v = %v", d, d.Opposite().Opposite())
		}
		if got, err := ParseDirection(d.Short()); err != nil || got != d {
			t.Errorf("ParseDirection(%q) = (%v, %v), want (%v, nil)", d.Short(), got, err, d)
		}
		if got, err := ParseDirection(d.String()); err != nil || got != d {
			t.Errorf("ParseDirection(%q) = (%v, %v), want (%v, nil)", d.String(), got, err, d)
		}
	}
}

func TestEffectAndArtifactRoundTrip(t *testing.T) {
	for eff := range effectNames {
		data, err := json.Marshal(eff)
		if err != nil {
			t.Fatalf("Marshal EffectType(%d) failed: %v", eff, err)
		}
		var got EffectType
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("Unmarshal %s failed: %v", data, err)
		}
		if got != eff {
			t.Fatalf("EffectType round-trip: got %v, want %v", got, eff)
		}
	}

	for i := range artifactNames {
		art := ArtifactType(i)
		data, err := json.Marshal(art)
		if err != nil {
			t.Fatalf("Marshal ArtifactType(%d) failed: %v", art, err)
		}
		var got ArtifactType
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("Unmarshal %s failed: %v", data, err)
		}
		if got != art {
			t.Fatalf("ArtifactType round-trip: got %v, want %v", got, art)
		}
	}
}

// TestGameTime covers INTENT fix for olympia/oly.h:oly_month() at turn 0
// (playbymail/olympia-tag#1).
func TestGameTime(t *testing.T) {
	zero := GameTime{Turn: 0, Day: 0}
	if zero.Month() != 0 || zero.Year() != 0 || zero.MonthName() != "Fierce winds" {
		t.Fatalf("turn 0 GameTime = (month=%d, year=%d, name=%q)", zero.Month(), zero.Year(), zero.MonthName())
	}

	turn9 := GameTime{Turn: 9, Day: 15}
	if turn9.Month() != 0 || turn9.Year() != 2 || turn9.MonthName() != "Fierce winds" {
		t.Fatalf("turn 9 GameTime = (month=%d, year=%d, name=%q)", turn9.Month(), turn9.Year(), turn9.MonthName())
	}
}

func TestEntityAndEventJSONRoundTrip(t *testing.T) {
	orig := Entity{
		ID:      id.MinLuckyChar,
		Kind:    KindChar,
		Subkind: SubNone,
		Name:    "Ossicus",
		Where:   id.MinProvince,
		Items: []ItemEntry{
			{Item: 1, Qty: 500},
			{Item: 10, Qty: 10},
		},
		Effects: []Effect{
			{Type: EffectFastMove, Days: 7, Data: 1},
		},
		Char: &Character{
			Health:      100,
			LoyaltyKind: LoyOath,
			LoyaltyRate: 2,
			Lord:        id.MinPlayer,
			Attack:      80,
			Defense:     80,
			Skills: []SkillEntry{
				{Skill: 1100, Know: SkillKnown, Experience: 2},
			},
			Religion: &CharReligion{Piety: 15},
		},
	}

	data, err := json.Marshal(orig)
	if err != nil {
		t.Fatalf("json.Marshal(Entity) failed: %v", err)
	}

	var decoded Entity
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(Entity) failed: %v", err)
	}

	if decoded.ID != orig.ID || decoded.Kind != orig.Kind || decoded.Name != orig.Name {
		t.Fatalf("entity header mismatch: %+v vs %+v", decoded, orig)
	}
	if decoded.Char == nil || decoded.Char.LoyaltyKind != LoyOath || decoded.Char.Religion.Piety != 15 {
		t.Fatalf("character component mismatch: %+v", decoded.Char)
	}

	ev := Event{
		Turn:     1,
		Day:      3,
		Category: EventMove,
		Code:     "move.arrived",
		Actor:    id.MinLuckyChar,
		Location: id.MinProvince,
		Message:  "Arrived in Plain [aa00].",
		Data:     map[string]any{"days": float64(3)},
	}
	evBytes, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("json.Marshal(Event) failed: %v", err)
	}
	var decodedEv Event
	if err := json.Unmarshal(evBytes, &decodedEv); err != nil {
		t.Fatalf("json.Unmarshal(Event) failed: %v", err)
	}
	if decodedEv.Code != ev.Code || decodedEv.Actor != ev.Actor {
		t.Fatalf("event mismatch: %+v vs %+v", decodedEv, ev)
	}
}
