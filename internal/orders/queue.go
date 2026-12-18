// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package orders

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

func getOrderList(w *world.World, pl, unit id.EntityID) *model.OrderList {
	pe, ok := w.Get(pl)
	if !ok || pe.Kind != model.KindPlayer || pe.Player == nil {
		return nil
	}
	for i := range pe.Player.Orders {
		if pe.Player.Orders[i].Unit == unit {
			return &pe.Player.Orders[i]
		}
	}
	return nil
}

func ensureOrderList(w *world.World, pl, unit id.EntityID) (*model.OrderList, error) {
	pe, ok := w.Get(pl)
	if !ok || pe.Kind != model.KindPlayer || pe.Player == nil {
		return nil, fmt.Errorf("orders: %s is not a player", pl)
	}
	for i := range pe.Player.Orders {
		if pe.Player.Orders[i].Unit == unit {
			return &pe.Player.Orders[i], nil
		}
	}
	pe.Player.Orders = append(pe.Player.Orders, model.OrderList{Unit: unit})
	slices.SortFunc(pe.Player.Orders, func(a, b model.OrderList) int {
		if a.Unit < b.Unit {
			return -1
		}
		if a.Unit > b.Unit {
			return 1
		}
		return 0
	})
	return getOrderList(w, pl, unit), nil
}

// TopOrder returns the next queued order line for unit under player pl.
func TopOrder(w *world.World, pl, unit id.EntityID) (string, bool) {
	ol := getOrderList(w, pl, unit)
	if ol == nil || len(ol.Orders) == 0 {
		return "", false
	}
	return ol.Orders[0], true
}

// PopOrder removes and returns the next queued order line for unit under pl.
func PopOrder(w *world.World, pl, unit id.EntityID) (string, bool) {
	ol := getOrderList(w, pl, unit)
	if ol == nil || len(ol.Orders) == 0 {
		return "", false
	}
	line := ol.Orders[0]
	ol.Orders = ol.Orders[1:]
	if len(ol.Orders) == 0 {
		ol.Orders = nil
	}
	return line, true
}

// QueueOrder appends an order line to unit's queue under player pl.
func QueueOrder(w *world.World, pl, unit id.EntityID, line string) error {
	ol, err := ensureOrderList(w, pl, unit)
	if err != nil {
		return err
	}
	ol.Orders = append(ol.Orders, line)
	return nil
}

// PrependOrder inserts an order line at the front of unit's queue under pl.
func PrependOrder(w *world.World, pl, unit id.EntityID, line string) error {
	ol, err := ensureOrderList(w, pl, unit)
	if err != nil {
		return err
	}
	ol.Orders = append([]string{line}, ol.Orders...)
	return nil
}

// FlushUnitOrders removes all queued orders for unit under player pl. When
// pl owns the unit, an order loaded but not yet started goes with them
// (olympia/order.c:flush_unit_orders).
func FlushUnitOrders(w *world.World, pl, unit id.EntityID) {
	ol := getOrderList(w, pl, unit)
	if ol != nil {
		ol.Orders = nil
	}
	if w.Player(unit) != pl {
		return
	}
	if e, ok := w.Get(unit); ok && e.Command != nil && e.Command.State == model.CommandLoad {
		e.Command.Clear()
	}
}

// HasStopOrder reports whether the top queued order for unit is a STOP order.
func HasStopOrder(w *world.World, pl, unit id.EntityID) bool {
	top, ok := TopOrder(w, pl, unit)
	return ok && IsStopLine(top)
}

// QueueStop prepends a "stop" order for unit if one is not already at the front.
func QueueStop(w *world.World, pl, unit id.EntityID) error {
	if HasStopOrder(w, pl, unit) {
		return nil
	}
	return PrependOrder(w, pl, unit, "stop")
}

// UnitOrders returns a copy of unit's currently queued orders.
func UnitOrders(w *world.World, pl, unit id.EntityID) []string {
	ol := getOrderList(w, pl, unit)
	if ol == nil {
		return nil
	}
	return slices.Clone(ol.Orders)
}
