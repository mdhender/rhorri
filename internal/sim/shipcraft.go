// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import "rhorri/internal/model"

func cmdBuildShipStart(ctx *Context) (int, bool) {
	ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_error", "Ship construction not yet registered.", nil)
	return 0, false
}

func cmdBuildShipFinish(_ *Context) (bool, bool) {
	return true, false
}
