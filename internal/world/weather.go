// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"rhorri/internal/id"
	"rhorri/internal/model"
)

// WeatherHere returns the summed strength of all KindStorm entities of subkind
// sk in the province containing where, or 0 inside a building/ship
// (olympia/storm.c:weather_here).
func (w *World) WeatherHere(where id.EntityID, sk model.Subkind) int {
	if w.LocDepth(where) == model.DepthBuild {
		return 0
	}
	prov := w.Province(where)
	if prov == id.Zero {
		return 0
	}
	pe, ok := w.Get(prov)
	if !ok {
		return 0
	}
	sum := 0
	for _, cid := range pe.Here {
		ce, ok := w.Get(cid)
		if ok && ce.Kind == model.KindStorm && ce.Subkind == sk && ce.Misc != nil {
			sum += ce.Misc.StormStrength
		}
	}
	return sum
}

// StormStrength returns storm's current strength, or 0 if not a storm.
func (w *World) StormStrength(storm id.EntityID) int {
	if e, ok := w.Get(storm); ok && e.Kind == model.KindStorm && e.Misc != nil {
		return e.Misc.StormStrength
	}
	return 0
}

// StormSummoner returns the character controlling storm, or id.Zero.
func (w *World) StormSummoner(storm id.EntityID) id.EntityID {
	if e, ok := w.Get(storm); ok && e.Kind == model.KindStorm && e.Misc != nil {
		return e.Misc.SummonedBy
	}
	return id.Zero
}

// StormBind returns the ship storm is bound to, or id.Zero.
func (w *World) StormBind(storm id.EntityID) id.EntityID {
	if e, ok := w.Get(storm); ok && e.Kind == model.KindStorm && e.Misc != nil {
		return e.Misc.BindStorm
	}
	return id.Zero
}
