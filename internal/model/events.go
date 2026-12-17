// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package model

import (
	"encoding/json"
	"rhorri/internal/id"
)

// EventCategory groups structured simulation events for reporting and filtering.
type EventCategory string

const (
	EventGeneral  EventCategory = "general"
	EventOrder    EventCategory = "order"
	EventMove     EventCategory = "move"
	EventCombat   EventCategory = "combat"
	EventTrade    EventCategory = "trade"
	EventSkill    EventCategory = "skill"
	EventMagic    EventCategory = "magic"
	EventReligion EventCategory = "religion"
	EventSystem   EventCategory = "system"
)

// Event is a structured turn event emitted by the simulation layer in place of
// C's raw wout() prose buffers. The report package formats events for players.
type Event struct {
	Turn     int            `json:"turn"`
	Day      int            `json:"day"`
	Category EventCategory  `json:"category"`
	Code     string         `json:"code"`
	Actor    id.EntityID    `json:"actor,omitempty"`
	Target   id.EntityID    `json:"target,omitempty"`
	Location id.EntityID    `json:"location,omitempty"`
	Audience []id.EntityID  `json:"audience,omitempty"`
	Message  string         `json:"message,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
}

// MarshalJSON implements json.Marshaler (using standard struct marshaling).
func (e Event) MarshalJSON() ([]byte, error) {
	type alias Event
	return json.Marshal(alias(e))
}
