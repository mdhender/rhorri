// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// MaxUnformed is how many unformed noble IDs a faction holds in reserve
// (olympia/day.c:add_unformed_sup).
const MaxUnformed = 5

// AddUnformed tops up pl's reserve of unformed noble IDs to MaxUnformed,
// allocating short IDs, so players can name a new noble's ID before FORM
// creates it (olympia/day.c:add_unformed_sup).
func (w *World) AddUnformed(pl id.EntityID) error {
	pe, ok := w.Get(pl)
	if !ok || pe.Kind != model.KindPlayer || pe.Player == nil {
		return fmt.Errorf("world: add unformed: %s is not a player", pl)
	}
	for len(pe.Player.Unformed) < MaxUnformed {
		e, err := w.Alloc(model.KindUnform, model.SubNone, true)
		if err != nil {
			return err
		}
		pe.Player.Unformed = append(pe.Player.Unformed, e.ID)
	}
	return nil
}
