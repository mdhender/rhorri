// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// checkWinConditions runs at the end of each month of a close-ended game and
// announces a nation that has won to every player
// (olympia/win.c:check_win_conditions, called from olympia/main.c).
func (e *Engine) checkWinConditions() {
	w := e.World
	if w.System.OpenEnded {
		return
	}
	winner := w.CheckNationWin()
	if winner == id.Zero {
		return
	}
	var aud []id.EntityID
	for _, pl := range w.ByKind(model.KindPlayer) {
		if pl.Subkind == model.SubPlayerRegular {
			aud = append(aud, pl.ID)
		}
	}
	name := winner.Code()
	if def := w.NationDef(winner); def != nil && def.Name != "" {
		name = def.Name
	}
	w.Emit(model.Event{
		Category: model.EventSystem,
		Code:     "nation_win",
		Actor:    winner,
		Audience: aud,
		Message:  fmt.Sprintf("The %s has conquered Olympia and won the game!", name),
		Data:     map[string]any{"nation": winner.Code()},
	})
}
