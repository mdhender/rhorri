// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package world holds the explicit in-memory state of an Olympia: TAG game
// with zero global mutable state and deterministic entity iteration.
package world

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/rng"
)

// CurrentSchemaVersion is written to system.json so incompatible store changes
// are caught on load.
const CurrentSchemaVersion = 1

// SystemConfig holds game-wide metadata persisted in system.json.
type SystemConfig struct {
	SchemaVersion  int            `json:"schema_version"`
	GameNumber     int            `json:"game_number"`
	Clock          model.GameTime `json:"clock"`
	MapWidth       int            `json:"map_width"`
	MapHeight      int            `json:"map_height"`
	IndepPlayer    id.EntityID    `json:"indep_player,omitempty"`
	GMPlayer       id.EntityID    `json:"gm_player,omitempty"`
	DesertedPlayer id.EntityID    `json:"deserted_player,omitempty"`
	SkillPlayer    id.EntityID    `json:"skill_player,omitempty"`
	NPCPlayer      id.EntityID    `json:"npc_player,omitempty"`
	GarrisonPlayer id.EntityID    `json:"garrison_player,omitempty"`
	FaeryRegion    id.EntityID    `json:"faery_region,omitempty"`
	FaeryPlayer    id.EntityID    `json:"faery_player,omitempty"`
	HadesRegion    id.EntityID    `json:"hades_region,omitempty"`
	HadesPit       id.EntityID    `json:"hades_pit,omitempty"`
	HadesPlayer    id.EntityID    `json:"hades_player,omitempty"`
	CloudRegion    id.EntityID    `json:"cloud_region,omitempty"`
	PostHasRun     bool           `json:"post_has_run,omitempty"`
	SeedHasRun     bool           `json:"seed_has_run,omitempty"`
	RNG            *rng.RNG       `json:"rng"`
}

// World is the complete, explicit state of an Olympia: TAG game.
type World struct {
	System   SystemConfig
	entities map[id.EntityID]*model.Entity
	Events   []model.Event
}

// New constructs an empty World with a fresh deterministic RNG and default TAG
// system parameters (olympia/glob.c).
func New(seed1, seed2 uint64) *World {
	return &World{
		System: SystemConfig{
			SchemaVersion:  CurrentSchemaVersion,
			GameNumber:     1,
			Clock:          model.GameTime{Turn: 0, Day: 0, DaysSinceEpoch: 0},
			MapWidth:       100,
			MapHeight:      100,
			IndepPlayer:    100,
			GMPlayer:       200,
			DesertedPlayer: 201,
			SkillPlayer:    202,
			NPCPlayer:      206,
			GarrisonPlayer: 207,
			RNG:            rng.New(seed1, seed2),
		},
		entities: make(map[id.EntityID]*model.Entity),
	}
}

// Count returns the number of entities currently in the world.
func (w *World) Count() int {
	return len(w.entities)
}

// Get returns the entity with the given ID, if present.
func (w *World) Get(eid id.EntityID) (*model.Entity, bool) {
	e, ok := w.entities[eid]
	return e, ok
}

// Add inserts an entity into the world, rejecting invalid or duplicate IDs.
func (w *World) Add(e *model.Entity) error {
	if e == nil {
		return fmt.Errorf("world: cannot add nil entity")
	}
	if !e.ID.IsValid() {
		return fmt.Errorf("world: invalid entity id %d", e.ID)
	}
	if !e.Kind.IsValid() || e.Kind == model.KindDeleted {
		return fmt.Errorf("world: invalid kind %s for entity %s", e.Kind, e.ID)
	}
	if _, exists := w.entities[e.ID]; exists {
		return fmt.Errorf("world: duplicate entity id %s", e.ID)
	}
	w.entities[e.ID] = e
	return nil
}

// Remove deletes an entity from the world by ID.
func (w *World) Remove(eid id.EntityID) error {
	if _, exists := w.entities[eid]; !exists {
		return fmt.Errorf("world: entity %s not found", eid)
	}
	delete(w.entities, eid)
	return nil
}

// Alloc allocates a new entity with a free ID in the TAG range for kind
// (olympia/code.c:new_ent and rnd_alloc_num).
func (w *World) Alloc(kind model.Kind, subkind model.Subkind, prime bool) (*model.Entity, error) {
	if !kind.IsValid() || kind == model.KindDeleted {
		return nil, fmt.Errorf("world: cannot allocate kind %s", kind)
	}
	if w.System.RNG == nil {
		return nil, fmt.Errorf("world: nil RNG")
	}

	var eid id.EntityID
	var err error

	switch kind {
	case model.KindPlayer:
		eid, err = w.allocRange(id.MinPlayer, id.MaxPlayer)
		if err != nil {
			eid, err = w.allocRange(id.MinRunoff, id.MaxBox-1)
		}
	case model.KindChar, model.KindUnform:
		if prime {
			eid, err = w.allocRange(id.MinLuckyChar, id.MaxLuckyChar)
		}
		if !prime || err != nil {
			eid, err = w.allocRange(id.MinRunoff, id.MaxBox-1)
		}
	case model.KindLoc:
		if prime {
			eid, err = w.allocRange(id.MinLuckyLoc, id.MaxLuckyLoc)
		}
		if !prime || err != nil {
			eid, err = w.allocRange(id.MinRunoff, id.MaxBox-1)
		}
	default:
		eid, err = w.allocRange(id.MinRunoff, id.MaxBox-1)
	}
	if err != nil {
		return nil, fmt.Errorf("world: allocate %s: %w", kind, err)
	}

	e := &model.Entity{
		ID:      eid,
		Kind:    kind,
		Subkind: subkind,
	}
	w.entities[eid] = e
	return e, nil
}

func (w *World) allocRange(low, high id.EntityID) (id.EntityID, error) {
	start, err := w.System.RNG.Range(int(low), int(high))
	if err != nil {
		return id.Zero, err
	}
	for n := id.EntityID(start); n <= high; n++ {
		if _, used := w.entities[n]; !used {
			return n, nil
		}
	}
	for n := low; n < id.EntityID(start); n++ {
		if _, used := w.entities[n]; !used {
			return n, nil
		}
	}
	return id.Zero, fmt.Errorf("no free IDs in [%d, %d]", low, high)
}

// IDs returns all entity IDs in ascending numeric order.
func (w *World) IDs() []id.EntityID {
	ids := make([]id.EntityID, 0, len(w.entities))
	for eid := range w.entities {
		ids = append(ids, eid)
	}
	id.Sort(ids)
	return ids
}

// ByKind returns all entities of the given kind in ascending ID order.
func (w *World) ByKind(kind model.Kind) []*model.Entity {
	var out []*model.Entity
	for _, eid := range w.IDs() {
		if e := w.entities[eid]; e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

// BySubkind returns all entities of the given subkind in ascending ID order.
func (w *World) BySubkind(sk model.Subkind) []*model.Entity {
	var out []*model.Entity
	for _, eid := range w.IDs() {
		if e := w.entities[eid]; e.Subkind == sk {
			out = append(out, e)
		}
	}
	return out
}

// Emit records a structured turn event, defaulting Turn and Day from the world clock.
func (w *World) Emit(ev model.Event) {
	if ev.Turn == 0 {
		ev.Turn = w.System.Clock.Turn
	}
	if ev.Day == 0 {
		ev.Day = w.System.Clock.Day
	}
	w.Events = append(w.Events, ev)
}
