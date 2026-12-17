// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"strconv"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

type makeInput struct {
	item id.EntityID
	qty  int
}

type makeRecipe struct {
	item     id.EntityID
	inputs   []makeInput
	reqSkill id.EntityID
	worker   id.EntityID
	days     int
	aura     int
	factor   int
	verb     string
}

var makeRecipes = []makeRecipe{
	{item: ItemBlankScroll, inputs: []makeInput{{ItemLanaBark, 1}}, reqSkill: SkillAlchemy, days: 1, verb: "made"},
	{item: ItemBasket, days: 1, verb: "made"},
	{item: ItemClayPot, days: 1, verb: "made"},
	{item: ItemCrossbow, inputs: []makeInput{{ItemWood, 1}}, reqSkill: SkillWeaponsmith, days: 1, verb: "made"},
	{item: ItemHvyCrossbow, inputs: []makeInput{{ItemWood, 1}, {ItemIron, 1}}, reqSkill: SkillWeaponsmith, days: 1, verb: "made"},
	{item: ItemPike, inputs: []makeInput{{ItemWood, 1}}, reqSkill: SkillWeaponsmith, days: 1, verb: "made"},
	{item: ItemLongsword, inputs: []makeInput{{ItemIron, 1}}, reqSkill: SkillWeaponsmith, days: 1, verb: "made"},
	{item: ItemPlateArmor, inputs: []makeInput{{ItemIron, 1}}, reqSkill: SkillWeaponsmith, days: 1, verb: "made"},
	{item: ItemLongbow, inputs: []makeInput{{ItemYew, 1}}, reqSkill: SkillWeaponsmith, days: 1, verb: "made"},
	{item: ItemDrum, inputs: []makeInput{{ItemMallornWood, 1}}, reqSkill: SkillForestry, days: 1, verb: "made"},
	{item: ItemLeather, inputs: []makeInput{{ItemOx, 1}}, days: 1, verb: "made"},
	{item: ItemGhostWarrior, reqSkill: SkillSummonGhost, days: 1, aura: 1, factor: 2, verb: "summoned"},
	{item: ItemRidingHorse, inputs: []makeInput{{ItemWildHorse, 1}}, reqSkill: SkillTrainWildHorse, days: 5, verb: "trained"},
	{item: ItemWarmount, inputs: []makeInput{{ItemWildHorse, 1}}, reqSkill: SkillTrainWarmount, days: 10, verb: "trained"},
	{item: ItemWagon, inputs: []makeInput{{ItemRidingHorse, 2}, {ItemWood, 5}}, reqSkill: SkillBuildWagons, days: 7, verb: "built"},
	{item: ItemWagonAlt, inputs: []makeInput{{ItemRidingHorse, 2}, {ItemWood, 5}}, reqSkill: SkillBuildWagons, days: 7, verb: "built"},
	{item: ItemHvyWagon, inputs: []makeInput{{ItemRidingHorse, 4}, {ItemWood, 10}, {ItemIron, 1}}, reqSkill: SkillBuildWagons, days: 10, verb: "built"},
	{item: ItemWarWagon, inputs: []makeInput{{ItemRidingHorse, 4}, {ItemWood, 10}, {ItemIron, 1}}, reqSkill: SkillBuildWagons, days: 14, verb: "built"},
}

func (e *Engine) registerMakeSubsystem() {
	e.Register(CommandSpec{Name: "make", Priority: 1, Poll: true, Start: cmdMakeStart, Finish: cmdMakeFinish})
}

func (e *Engine) findMakeRecipe(itemID id.EntityID) *makeRecipe {
	for i := range makeRecipes {
		if makeRecipes[i].item == itemID {
			r := makeRecipes[i]
			return &r
		}
	}
	// Fallback to catalog skills that declare Produced == itemID (e.g. catapult, siege tower, battering ram).
	if e.Catalog != nil {
		for _, sid := range e.Catalog.SkillIDs() {
			sk := e.Catalog.Skill(sid)
			if sk != nil && sk.Skill != nil && sk.Skill.Produced == itemID {
				var inputs []makeInput
				var worker id.EntityID
				for _, req := range sk.Skill.Req {
					if req.Consume == 1 {
						inputs = append(inputs, makeInput{item: req.Item, qty: req.Qty})
					} else if req.Item == ItemWorker || req.Item == ItemSailor {
						worker = req.Item
					}
				}
				days := sk.Skill.TimeToUse
				if days < 1 {
					days = 1
				}
				return &makeRecipe{
					item:     itemID,
					inputs:   inputs,
					reqSkill: sid,
					worker:   worker,
					days:     days,
					verb:     "made",
				}
			}
		}
	}
	return nil
}

// cmdMakeStart implements MAKE <item> [qty] (olympia/make.c:v_make, v_generic_make).
func cmdMakeStart(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "make_error", "MAKE requires an item id.", nil)
		return 0, false
	}
	itemID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "make_error", fmt.Sprintf("Invalid item %q.", ctx.Args[0]), nil)
		return 0, false
	}
	recipe := ctx.Engine.findMakeRecipe(itemID)
	if recipe == nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "make_error",
			fmt.Sprintf("Don't know how to make %s.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}

	want := 0
	if len(ctx.Args) >= 2 {
		q, err := strconv.Atoi(ctx.Args[1])
		if err != nil || q < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "make_error", fmt.Sprintf("Invalid quantity %q.", ctx.Args[1]), nil)
			return 0, false
		}
		want = q
	}

	if recipe.reqSkill != id.Zero && ctx.World.HasSkill(ctx.Who, recipe.reqSkill) != model.SkillKnown {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "make_missing_skill",
			fmt.Sprintf("Requires %s (%s).", ctx.World.SkillName(recipe.reqSkill), recipe.reqSkill),
			map[string]any{"skill": recipe.reqSkill.Code()})
		return 0, false
	}

	if recipe.worker != id.Zero && ctx.World.HasItem(ctx.Who, recipe.worker) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "make_missing_worker",
			fmt.Sprintf("Need at least one %s.", ctx.Engine.itemName(recipe.worker)), nil)
		return 0, false
	}

	for _, inp := range recipe.inputs {
		if ctx.World.HasItem(ctx.Who, inp.item) < inp.qty {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "make_missing_input",
				fmt.Sprintf("Don't have enough %s (need %d).", ctx.Engine.itemName(inp.item), inp.qty),
				map[string]any{"item": inp.item.Code(), "need": inp.qty})
			return 0, false
		}
	}
	if recipe.aura > 0 && ctx.World.CurAura(ctx.Who) < recipe.aura {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "make_missing_aura",
			fmt.Sprintf("Need at least %d aura.", recipe.aura),
			map[string]any{"need": recipe.aura})
		return 0, false
	}

	ctx.Cmd.Target = itemID
	ctx.Cmd.Data = map[string]int{
		"want":     want,
		"got":      0,
		"progress": 0,
	}

	// Non-resource-limited recipes with qty 0 run through end of month (olympia/make.c:280).
	if want == 0 && len(recipe.inputs) == 0 && recipe.aura == 0 {
		rem := (MonthDays + 1) - ctx.World.System.Clock.Day
		if rem < 1 {
			rem = 1
		}
		return rem, true
	}
	return -1, true
}

func cmdMakeFinish(ctx *Context) (bool, bool) {
	itemID := ctx.Cmd.Target
	recipe := ctx.Engine.findMakeRecipe(itemID)
	if recipe == nil {
		return true, false
	}

	want := ctx.Cmd.Data["want"]
	got := ctx.Cmd.Data["got"]
	improved := ctx.World.GetEffect(ctx.Who, model.EffectImproveMake, int(itemID)) > 0 ||
		ctx.World.GetEffect(ctx.Who, model.EffectImproveMake, 0) > 0
	// A Fast Training artifact for the item doubles the work done
	// (olympia/make.c:d_generic_make).
	trained := ctx.World.HasArtifact(ctx.Who, model.ArtTraining, int(itemID), 0, false) != id.Zero

	// Multi-day recipe: accumulate progress days.
	if recipe.days > 1 {
		step := 1
		if improved {
			step *= 2
		}
		if trained {
			step *= 2
		}
		ctx.Cmd.Data["progress"] += step
		if ctx.Cmd.Data["progress"] < recipe.days {
			return false, true
		}
		// Check inputs before completing this unit.
		for _, inp := range recipe.inputs {
			if ctx.World.HasItem(ctx.Who, inp.item) < inp.qty {
				emitMakeSummary(ctx, recipe, got)
				return true, true
			}
		}
		for _, inp := range recipe.inputs {
			ctx.World.SubItem(ctx.Who, inp.item, inp.qty)
		}
		_ = ctx.World.AddItem(ctx.Who, itemID, 1)
		got++
		ctx.Cmd.Data["got"] = got
		ctx.Cmd.Data["progress"] = 0

		if want > 0 && got >= want {
			emitMakeSummary(ctx, recipe, got)
			return true, true
		}
		// Stop if we can't start another unit due to missing inputs.
		for _, inp := range recipe.inputs {
			if ctx.World.HasItem(ctx.Who, inp.item) < inp.qty {
				emitMakeSummary(ctx, recipe, got)
				return true, true
			}
		}
		return false, true
	}

	// 1-day recipe: craft daily batch.
	qty := 1
	if recipe.worker != id.Zero {
		qty = ctx.World.HasItem(ctx.Who, recipe.worker)
	}
	if improved {
		qty *= 2
	}
	if trained {
		qty *= 2
	}
	for _, inp := range recipe.inputs {
		if inp.qty > 0 {
			qty = min(qty, ctx.World.HasItem(ctx.Who, inp.item)/inp.qty)
		}
	}
	if recipe.aura > 0 {
		qty = min(qty, ctx.World.CurAura(ctx.Who)/recipe.aura)
	}
	if want > 0 && got+qty > want {
		qty = want - got
	}

	if qty <= 0 {
		emitMakeSummary(ctx, recipe, got)
		return true, true
	}

	for _, inp := range recipe.inputs {
		ctx.World.SubItem(ctx.Who, inp.item, qty*inp.qty)
	}
	if recipe.aura > 0 {
		ctx.World.DeductAura(ctx.Who, qty*recipe.aura)
	}
	factor := recipe.factor
	if factor < 1 {
		factor = 1
	}
	_ = ctx.World.AddItem(ctx.Who, itemID, qty*factor)
	got += qty
	ctx.Cmd.Data["got"] = got

	if want > 0 && got >= want {
		emitMakeSummary(ctx, recipe, got*factor)
		return true, true
	}
	if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		emitMakeSummary(ctx, recipe, got*factor)
		return true, true
	}
	// Check if inputs or aura remain for another day.
	for _, inp := range recipe.inputs {
		if ctx.World.HasItem(ctx.Who, inp.item) < inp.qty {
			emitMakeSummary(ctx, recipe, got*factor)
			return true, true
		}
	}
	if recipe.aura > 0 && ctx.World.CurAura(ctx.Who) < recipe.aura {
		emitMakeSummary(ctx, recipe, got*factor)
		return true, true
	}
	return false, true
}

func emitMakeSummary(ctx *Context, recipe *makeRecipe, got int) {
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "make_done",
		fmt.Sprintf("%s %d %s.", recipe.verb, got, ctx.Engine.itemName(recipe.item)),
		map[string]any{"item": recipe.item.Code(), "qty": got})
}
