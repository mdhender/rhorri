// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

const (
	skillDomingo         id.EntityID = 2700
	skillImprovedExplore id.EntityID = 3488
)

// exploreHints are the four messages for a failed search of a place that
// does hide something (olympia/c1.c:d_explore).
var exploreHints = [4]string{
	"Rumors speak of hidden features here, but none were found.",
	"We suspect something is hidden here, but did not find anything.",
	"Something may be hidden here.  Further exploration is needed.",
	"Nothing was found, but further exploration looks promising.",
}

func (e *Engine) registerExploreCommand() {
	e.Register(CommandSpec{Name: "explore", Priority: 3, Start: cmdExploreStart, Finish: cmdExploreFinish})
}

// cmdExploreStart implements EXPLORE: seven days searching the current
// location (olympia/c1.c:v_explore; doc/r.texi "explore").
func cmdExploreStart(ctx *Context) (int, bool) {
	return 7, true
}

// cmdExploreFinish recovers a lost unique item or uncovers one hidden route
// or inner location for the explorer's faction (olympia/c1.c:d_explore,
// dir.c:find_hidden_exit).
func cmdExploreFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	if findLostItems(ctx, where) {
		return true, true
	}
	// Exploring from a ship at sea searches the surrounding ocean.
	if w.IsShip(where) {
		if ship, ok := w.Get(where); ok {
			if sea, ok := w.Get(ship.Where); ok && sea.Subkind == model.SubOcean {
				where = sea.ID
				findLostItems(ctx, where)
			}
		}
	}

	r, _ := w.System.RNG.Range(1, 100)
	failAt, hintAt := 50, 67
	if w.PriestOf(ctx.Who) == skillDomingo {
		failAt, hintAt = 30, 50
	}
	// INTENT: doc/r.texi "Improved Explore [3488]" says each week of practice
	// improves the chance of success by 1%, to a maximum of +50%.
	// olympia/c1.c:d_explore guards the bonus with #ifdef HERO, which only
	// combat.c defines, so C never applies it; compiled in, it would add the
	// bonus to the failure threshold instead. Shift the roll toward success.
	r += min(50, w.SkillExp(ctx.Who, skillImprovedExplore))

	code := where.Code()
	if r <= failAt {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "explore_nothing",
			fmt.Sprintf("Exploration of %s uncovers no new features.", code), nil)
		return true, false
	}
	exits := w.ExitsFromLoc(ctx.Who, where)
	var hidden []world.ExitView
	for _, ex := range exits {
		if ex.Hidden {
			hidden = append(hidden, ex)
		}
	}
	if len(hidden) == 0 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "explore_nothing",
			fmt.Sprintf("Exploration of %s uncovers no new features.", code), nil)
		return true, false
	}
	if r <= hintAt {
		n, _ := w.System.RNG.Range(1, 4)
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "explore_hint", exploreHints[n-1], nil)
		return true, false
	}
	i, _ := w.System.RNG.Range(1, len(hidden))
	findHiddenExit(ctx, hidden[i-1])
	return true, true
}

// findHiddenExit makes one hidden exit known to the explorer's faction
// (olympia/dir.c:find_hidden_exit). A hidden road becomes known by itself;
// any other exit makes its destination known.
func findHiddenExit(ctx *Context, ex world.ExitView) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	if w.IsShip(where) {
		where = w.Subloc(where)
	}
	name := where.Code()
	if le, ok := w.Get(where); ok && le.Name != "" {
		name = fmt.Sprintf("%s %s", le.Name, where.Bracketed())
	}
	found, code, msg := ex.Destination, "explore_route", fmt.Sprintf("A hidden route has been found in %s!", name)
	switch {
	case ex.Road != id.Zero:
		found = ex.Road
	case ex.Direction == model.DirIn:
		code, msg = "explore_inner", fmt.Sprintf("A hidden inner location has been found in %s!", name)
	}
	w.SetKnown(ctx.Who, found)
	destName := ex.Destination.Bracketed()
	if de, ok := w.Get(ex.Destination); ok && de.Name != "" {
		destName = fmt.Sprintf("%s %s", de.Name, ex.Destination.Bracketed())
	}
	ctx.Engine.emit(ctx.Who, model.EventGeneral, code, msg+" It leads to "+destName+".",
		map[string]any{"found": found.Code(), "destination": ex.Destination.Code()})
}

// findLostItems moves the first unique item lying in where to the explorer:
// always in a sublocation, with a 40% chance in a province. Bodies in a
// graveyard and items for sale stay put (olympia/c1.c:find_lost_items).
func findLostItems(ctx *Context, where id.EntityID) bool {
	w := ctx.World
	le, ok := w.Get(where)
	if !ok {
		return false
	}
	item := id.Zero
	for _, it := range le.Items {
		ie, ok := w.Get(it.Item)
		if it.Qty <= 0 || !ok || ie.Kind != model.KindItem || ie.Item == nil || ie.Item.WhoHas == id.Zero {
			continue
		}
		if le.Subkind == model.SubGraveyard && ie.Subkind == model.SubDeadBody {
			continue
		}
		if findTrade(le, model.TradeSell, it.Item) != nil {
			continue
		}
		item = it.Item
		break
	}
	if item == id.Zero {
		return false
	}
	chance := 40
	if w.LocDepth(where) >= model.DepthSubloc {
		chance = 100
	}
	if r, _ := w.System.RNG.Range(1, 100); r > chance {
		return false
	}
	w.SubItem(where, item, 1)
	_ = w.AddItem(ctx.Who, item, 1)
	ie, _ := w.Get(item)
	ie.Item.WhoHas = ctx.Who
	me, _ := w.Get(ctx.Who)
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "explore_item",
		fmt.Sprintf("%s found one %s.", me.Name, ctx.Engine.itemName(item)),
		map[string]any{"item": item.Code()})
	return true
}
