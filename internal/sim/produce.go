// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"strconv"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

// Additional production/crafting item and skill IDs (internal/catalog/data/).
const (
	ItemGhostWarrior id.EntityID = 18
	ItemPostulant    id.EntityID = 27
	ItemWagon        id.EntityID = 44
	ItemWagonAlt     id.EntityID = 35
	ItemHvyWagon     id.EntityID = 45
	ItemWarWagon     id.EntityID = 46
	ItemWarmount     id.EntityID = 53
	ItemFlotsam      id.EntityID = 59
	ItemLongbow      id.EntityID = 72
	ItemPlateArmor   id.EntityID = 73
	ItemLongsword    id.EntityID = 74
	ItemPike         id.EntityID = 75
	ItemOx           id.EntityID = 76
	ItemLeather      id.EntityID = 80
	ItemRatspider    id.EntityID = 81
	ItemBlankScroll  id.EntityID = 84
	ItemCrossbow     id.EntityID = 85
	ItemHvyCrossbow  id.EntityID = 40
	ItemBasket       id.EntityID = 94
	ItemClayPot      id.EntityID = 95
	ItemDrum         id.EntityID = 98
	ItemCorpse       id.EntityID = 31

	SkillShipcraft      id.EntityID = 1000
	SkillFishing        id.EntityID = 1004
	SkillWeaponsmith    id.EntityID = 1106
	SkillConstruction   id.EntityID = 1400
	SkillQuarryStone    id.EntityID = 1402
	SkillAlchemy        id.EntityID = 1500
	SkillCollectElem    id.EntityID = 1503
	SkillForestry       id.EntityID = 1600
	SkillHarvestLumber  id.EntityID = 1602
	SkillHarvestYew     id.EntityID = 1603
	SkillCollectFoliage id.EntityID = 1604
	SkillHarvestOpium   id.EntityID = 1605
	SkillHarvestMallorn id.EntityID = 1630
	SkillBuildWagons    id.EntityID = 1801
	SkillCatchHorse     id.EntityID = 1930
	SkillTrainWildHorse id.EntityID = 1931
	SkillTrainWarmount  id.EntityID = 1932
	SkillSummonGhost    id.EntityID = 3201
	SkillSummonSavage   id.EntityID = 1332
	SkillRaiseCorpses   id.EntityID = 3202
	SkillProselytise    id.EntityID = 3509
)

// proselytisePiety is the piety Proselytise [3509] spends when it starts,
// whether or not any postulants are raised (harv_tbl in olympia/produce.c).
const proselytisePiety = 3

type terrProdRule struct {
	terrain model.Subkind
	item    id.EntityID
	qty     int
	maxQty  int
}

var terrProdTable = []terrProdRule{
	{model.SubForest, ItemWood, 30, 30},
	{model.SubSacredGrove, ItemWood, 5, 5},
	{model.SubTreeCircle, ItemWood, 5, 5},

	{model.SubMountain, ItemStone, 50, 50},
	{model.SubRockyHill, ItemStone, 50, 50},
	{model.SubDesert, ItemStone, 10, 10},

	{model.SubCave, ItemFarrenstone, 2, 2},
	{model.SubRuins, ItemRatspider, 1, 1},
	{model.SubPlain, ItemWildHorse, 1, 100},
	{model.SubPasture, ItemWildHorse, 3, 20},
	{model.SubOcean, ItemFish, 50, 50},

	{model.SubMallornGrove, ItemAviniaLeaf, 1, 4},
	{model.SubMallornGrove, ItemMallornWood, 2, 2},

	{model.SubBog, ItemSpinyRoot, 2, 2},
	{model.SubPits, ItemSpinyRoot, 2, 2},
	{model.SubSwamp, ItemSpinyRoot, 1, 1},

	{model.SubYewGrove, ItemYew, 5, 5},
	{model.SubGraveyard, ItemCorpse, 30, 30},
	{model.SubTreeCircle, ItemLanaBark, 3, 30},
	{model.SubSandPit, ItemPretusBones, 1, 1},
	{model.SubPoppyField, ItemOpium, 25, 25},
}

type harvestRule struct {
	item     id.EntityID
	skill    id.EntityID
	worker   id.EntityID
	chance   int // daily success % if > 0
	verb     string
	noneNow  string
	noneEver string
}

var harvestTable = []harvestRule{
	{ItemWood, SkillHarvestLumber, ItemWorker, 0, "cut", "All ready timber has already been cut this month.", "Wood must be cut in forest provinces."},
	{ItemStone, SkillQuarryStone, ItemWorker, 0, "quarried", "No further stone may be quarried here this month.", "Stone must be quarried in mountains, rocky hills, or deserts."},
	{ItemYew, SkillHarvestYew, ItemWorker, 0, "cut", "All yew available this month has already been cut.", "Yew must be cut in yew groves."},
	{ItemFish, SkillFishing, ItemSailor, 50, "caught", "No further fish may be caught here this month.", "Fish must be caught in ocean provinces."},
	{ItemWildHorse, SkillCatchHorse, id.Zero, 25, "caught", "No wild horses can be found roaming here now.", "Wild horses are found on plains and pastures."},
	{ItemMallornWood, SkillHarvestMallorn, id.Zero, 20, "cut", "All mallorn wood ready this month has been cut here.", "Mallorn wood is found only in mallorn groves."},
	{ItemOpium, SkillHarvestOpium, id.Zero, 0, "harvested", "All opium ready this month has been harvested.", "Opium is harvested only in poppy fields."},
	{ItemAviniaLeaf, SkillCollectFoliage, id.Zero, 20, "collected", "All avinia leaves here have been collected.", "Avinia leaves are found in mallorn groves."},
	{ItemSpinyRoot, SkillCollectFoliage, id.Zero, 25, "collected", "All spiny roots here have been collected.", "Spiny roots are found in swamps, pits, and bogs."},
	{ItemLanaBark, SkillCollectFoliage, id.Zero, 50, "collected", "All lana bark here has been collected.", "Lana bark is found in tree circles."},
	{ItemFarrenstone, SkillCollectElem, id.Zero, 25, "collected", "This cave's farrenstone supply is exhausted for this month.", "Farrenstone is found in caves."},
	{ItemPretusBones, SkillCollectElem, id.Zero, 25, "collected", "No pretus bones can be found.", "Pretus bones are found in sand pits."},
	{ItemRatspider, SkillCollectElem, id.Zero, 1, "collected", "No ratspiders can be found.", "Ratspiders are found in ruins."},
	// INTENT: doc/r.texi "Raise undead [3202]" documents COLLECT 31 as the
	// Raise undead [3202] skill; olympia/produce.c:336 leaves skill=0 in
	// harv_tbl, letting anyone raise undead without knowing 3202. Require
	// SkillRaiseCorpses here.
	{ItemCorpse, SkillRaiseCorpses, id.Zero, 0, "raised", "No more corpses here.", "Corpses are found in graveyards."},
	{ItemPostulant, SkillProselytise, id.Zero, 0, "recruited", "There are no more postulants here to recruit.", "Postulants must be recruited near a temple."},
}

// priestMayRecruit reports whether who may recruit peasants or postulants
// here: a priest needs a temple of his religion in the province
// (olympia/produce.c:v_collect, doc/r.texi "Miscellaneous Notes").
func priestMayRecruit(w *world.World, who id.EntityID) bool {
	religion := w.PriestOf(who)
	if religion == id.Zero {
		return true
	}
	prov := w.Province(w.Subloc(who))
	for _, sub := range w.AllHere(prov) {
		if w.TempleReligion(sub) == religion {
			return true
		}
	}
	return false
}

var harvestNameAliases = map[string]id.EntityID{
	"wood":        ItemWood,
	"lumber":      ItemWood,
	"stone":       ItemStone,
	"yew":         ItemYew,
	"fish":        ItemFish,
	"horse":       ItemWildHorse,
	"horses":      ItemWildHorse,
	"wildhorse":   ItemWildHorse,
	"mallorn":     ItemMallornWood,
	"opium":       ItemOpium,
	"avinia":      ItemAviniaLeaf,
	"spiny":       ItemSpinyRoot,
	"lana":        ItemLanaBark,
	"farrenstone": ItemFarrenstone,
	"bones":       ItemPretusBones,
	"ratspider":   ItemRatspider,
	"corpse":      ItemCorpse,
	"corpses":     ItemCorpse,
	"undead":      ItemCorpse,
}

func (e *Engine) registerProduceSubsystem() {
	e.Register(CommandSpec{Name: "collect", Priority: 1, Poll: true, Start: cmdCollectStart, Finish: cmdHarvestFinish})
	e.Register(CommandSpec{Name: "harvest", Priority: 1, Poll: true, Start: cmdCollectStart, Finish: cmdHarvestFinish})
	e.Register(CommandSpec{Name: "produce", Priority: 1, Poll: true, Start: cmdCollectStart, Finish: cmdHarvestFinish})
	e.Register(CommandSpec{Name: "wood", Priority: 1, Poll: true, Start: cmdFixedHarvestStart(ItemWood), Finish: cmdHarvestFinish})
	e.Register(CommandSpec{Name: "quarry", Priority: 1, Poll: true, Start: cmdFixedHarvestStart(ItemStone), Finish: cmdHarvestFinish})
	e.Register(CommandSpec{Name: "catch", Priority: 1, Poll: true, Start: cmdFixedHarvestStart(ItemWildHorse), Finish: cmdHarvestFinish})
	e.Register(CommandSpec{Name: "fish", Priority: 1, Poll: true, Start: cmdFixedHarvestStart(ItemFish), Finish: cmdHarvestFinish})

	e.OnPreMonth(func(eng *Engine) {
		LocationProduction(eng.World)
	})
}

// LocationProduction replenishes monthly terrain resource pools across all
// locations in w (olympia/produce.c:location_production).
func LocationProduction(w *world.World) {
	if w == nil || w.System.RNG == nil {
		return
	}
	for _, loc := range w.ByKind(model.KindLoc) {
		for _, rule := range terrProdTable {
			if rule.terrain == loc.Subkind {
				replenishResource(w, loc.ID, rule.item, rule.qty, rule.maxQty)
			}
		}

		// Poppy fields cap to 25 opium and double when tended via Improve Opium
		// [1631] (olympia/produce.c:149-160).
		if loc.Subkind == model.SubPoppyField {
			if n := w.HasItem(loc.ID, ItemOpium); n > 25 {
				w.SubItem(loc.ID, ItemOpium, n-25)
			}
			if loc.Misc != nil && loc.Misc.OpiumDouble {
				loc.Misc.OpiumDouble = false
				if n := w.HasItem(loc.ID, ItemOpium); n > 0 {
					_ = w.AddItem(loc.ID, ItemOpium, n)
				}
			}
		}

		// Enclosed temple produces postulants in its parent province.
		for _, childID := range loc.Here {
			if child, ok := w.Get(childID); ok && child.Subkind == model.SubTemple {
				replenishResource(w, loc.ID, ItemPostulant, 5, 5)
			}
		}

		// Islands and coastal provinces replenish flotsam.
		if loc.Subkind == model.SubIsland ||
			(world.LocDepthOf(loc.Kind, loc.Subkind) == model.DepthProvince && hasOceanAccess(w, loc.ID)) {
			replenishResource(w, loc.ID, ItemFlotsam, 30, 30)
		}

		// Peasant population growth, province gold tax-base, and pillage decay
		// (olympia/produce.c:182-254, olympia/day.c:pillage_decay).
		if world.LocDepthOf(loc.Kind, loc.Subkind) == model.DepthProvince {
			hasCity := w.CityHere(loc.ID) != id.Zero
			if pop := w.HasItem(loc.ID, ItemPeasant); pop > 0 {
				var popGrow float64
				var popLimit int
				if hasCity {
					popGrow = 0.03
					popLimit = 10000
				} else {
					switch loc.Subkind {
					case model.SubPlain, model.SubForest:
						popGrow = 0.01
						popLimit = 1000
					case model.SubMountain, model.SubSwamp:
						popGrow = 0.005
						popLimit = 1000
					default:
						popGrow = 0.0
						popLimit = 500
					}
				}
				if w.GetEffect(loc.ID, model.EffectGrow, 0) != 0 {
					popGrow += 0.02
				}

				dpop := int(float64(pop) * popGrow)
				if popGrow > 0 && dpop < 1 {
					dpop = 1
				}
				if pop > popLimit {
					dpop = -(pop - popLimit) / 10
				}

				pillaged := loc.Subloc != nil && loc.Subloc.Loot > 0
				if dpop > 0 && !pillaged {
					_ = w.AddItem(loc.ID, ItemPeasant, dpop)
				} else if dpop < 0 {
					w.SubItem(loc.ID, ItemPeasant, -dpop)
				}
			}

			// Civilized (>100 peasants) provinces generate gold tax base.
			if pop := w.HasItem(loc.ID, ItemPeasant); pop > 100 {
				var goldGen int
				if hasCity {
					goldGen = int(float64(pop) * 0.10)
				} else {
					goldGen = int(float64(pop) * 0.05)
				}
				if goldGen > 0 {
					_ = w.AddItem(loc.ID, ItemGold, goldGen)
				}
			}

			// Monthly pillage trauma decay.
			if loc.Subloc != nil && loc.Subloc.Loot > 0 {
				loc.Subloc.Loot--
			}
		}
	}
}

func replenishResource(w *world.World, where, item id.EntityID, qty, maxQty int) {
	cur := w.HasItem(where, item)
	if cur == 0 && maxQty != qty {
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll > 50 {
			_ = w.AddItem(where, item, 1)
		}
		return
	}
	if cur < maxQty {
		add := min(maxQty-cur, qty)
		if add > 0 {
			_ = w.AddItem(where, item, add)
		}
	}
}

func hasOceanAccess(w *world.World, provID id.EntityID) bool {
	for _, ex := range w.ExitsFromLocNSEW(id.Zero, provID) {
		if dest, ok := w.Get(ex.Destination); ok && dest.Subkind == model.SubOcean {
			return true
		}
	}
	return false
}

func terrainProducesItem(w *world.World, where, item id.EntityID) bool {
	loc, ok := w.Get(where)
	if !ok {
		return false
	}
	for _, rule := range terrProdTable {
		if rule.terrain == loc.Subkind && rule.item == item {
			return true
		}
	}
	return false
}

func findHarvestRule(item id.EntityID) *harvestRule {
	for i := range harvestTable {
		if harvestTable[i].item == item {
			return &harvestTable[i]
		}
	}
	return nil
}

func parseHarvestItem(arg string) (id.EntityID, bool) {
	if eid, err := id.ParseBracketed(arg); err == nil {
		return eid, true
	}
	if eid, ok := harvestNameAliases[strings.ToLower(arg)]; ok {
		return eid, true
	}
	return id.Zero, false
}

func cmdCollectStart(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "harvest_error", "COLLECT requires an item id or name.", nil)
		return 0, false
	}
	itemID, ok := parseHarvestItem(ctx.Args[0])
	if !ok {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "harvest_error", fmt.Sprintf("Unknown resource %q.", ctx.Args[0]), nil)
		return 0, false
	}
	return startHarvest(ctx, itemID, ctx.Args[1:])
}

func cmdFixedHarvestStart(itemID id.EntityID) func(*Context) (int, bool) {
	return func(ctx *Context) (int, bool) {
		return startHarvest(ctx, itemID, ctx.Args)
	}
}

func startHarvest(ctx *Context, itemID id.EntityID, rest []string) (int, bool) {
	rule := findHarvestRule(itemID)
	if rule == nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "harvest_error",
			fmt.Sprintf("Cannot harvest %s.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}

	want := 0
	if len(rest) >= 1 {
		q, err := strconv.Atoi(rest[0])
		if err != nil || q < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "harvest_error", fmt.Sprintf("Invalid quantity %q.", rest[0]), nil)
			return 0, false
		}
		want = q
	}
	days := 0
	if len(rest) >= 2 {
		d, err := strconv.Atoi(rest[1])
		if err != nil || d < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "harvest_error", fmt.Sprintf("Invalid days %q.", rest[1]), nil)
			return 0, false
		}
		days = d
	}

	where := ctx.World.Subloc(ctx.Who)
	if itemID == ItemFish && ctx.World.IsShip(where) {
		where = ctx.World.Subloc(where)
	}

	if rule.skill != id.Zero && ctx.World.HasSkill(ctx.Who, rule.skill) != model.SkillKnown {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "harvest_missing_skill",
			fmt.Sprintf("Requires %s (%s).", ctx.World.SkillName(rule.skill), rule.skill),
			map[string]any{"skill": rule.skill.Code()})
		return 0, false
	}

	if itemID == ItemPostulant {
		if !priestMayRecruit(ctx.World, ctx.Who) {
			ctx.Engine.emit(ctx.Who, model.EventSkill, "recruit_needs_temple",
				"Priest may only recruit in a province with a temple of the priest's religion.", nil)
			return 0, false
		}
		ch, ok := ctx.World.Get(ctx.Who)
		if !ok || ctx.World.PriestOf(ctx.Who) == id.Zero || ch.Char.Religion == nil || ch.Char.Religion.Piety < proselytisePiety {
			ctx.Engine.emit(ctx.Who, model.EventSkill, "harvest_no_piety", "You do not have the piety for that prayer.", nil)
			return 0, false
		}
		ch.Char.Religion.Piety -= proselytisePiety
	}

	if rule.worker != id.Zero && ctx.World.HasItem(ctx.Who, rule.worker) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "harvest_missing_worker",
			fmt.Sprintf("Need at least one %s.", ctx.Engine.itemName(rule.worker)),
			map[string]any{"worker": rule.worker.Code()})
		return 0, false
	}

	if !terrainProducesItem(ctx.World, where, itemID) && ctx.World.HasItem(where, itemID) <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "harvest_wrong_terrain", rule.noneEver,
			map[string]any{"item": itemID.Code(), "where": where.Code()})
		return 0, false
	}

	if ctx.World.HasItem(where, itemID) <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "harvest_exhausted", rule.noneNow,
			map[string]any{"item": itemID.Code(), "where": where.Code()})
		return 0, false
	}

	ctx.Cmd.Target = itemID
	ctx.Cmd.Data = map[string]int{
		"want": want,
		"got":  0,
	}
	if days <= 0 {
		return -1, true // poll until want reached or resource exhausted
	}
	return days, true
}

func cmdHarvestFinish(ctx *Context) (bool, bool) {
	itemID := ctx.Cmd.Target
	rule := findHarvestRule(itemID)
	if rule == nil {
		return true, false
	}
	where := ctx.World.Subloc(ctx.Who)
	if itemID == ItemFish && ctx.World.IsShip(where) {
		where = ctx.World.Subloc(where)
	}

	want := ctx.Cmd.Data["want"]
	got := ctx.Cmd.Data["got"]

	// Check daily probability for probabilistic resources (olympia/produce.c:719).
	if rule.chance > 0 {
		chance := rule.chance
		if pct := improvedProduction(ctx.World, where, itemID); pct > 0 {
			chance += chance * pct / 100
			if chance > 100 {
				chance = 100
			}
		}
		roll, err := ctx.World.System.RNG.Range(1, 100)
		if err == nil && roll > chance {
			if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
				emitHarvestSummary(ctx, rule, got)
				return true, true
			}
			return false, true
		}
	}

	avail := ctx.World.HasItem(where, itemID)
	if avail <= 0 {
		emitHarvestSummary(ctx, rule, got)
		return true, true
	}

	qty := 1
	if rule.worker != id.Zero {
		workers := ctx.World.HasItem(ctx.Who, rule.worker)
		if workers <= 0 {
			emitHarvestSummary(ctx, rule, got)
			return true, true
		}
		qty = min(avail, workers)
		if want > 0 && got+qty > want {
			qty = want - got
		}
	} else {
		qty = min(avail, 1)
		if want > 0 && got+qty > want {
			qty = want - got
		}
	}

	if qty > 0 {
		taken := ctx.World.SubItem(where, itemID, qty)
		_ = ctx.World.AddItem(ctx.Who, itemID, taken)
		got += taken

		// EffectImproveProduction grants a bonus without draining location stockpile (olympia/produce.c:748).
		if pct := improvedProduction(ctx.World, where, itemID); pct > 0 {
			bonus := 0
			if taken > 1 {
				bonus = (taken*pct + 50) / 100
			} else if taken == 1 {
				if roll, err := ctx.World.System.RNG.Range(1, 100); err == nil && roll > 100-pct {
					bonus = 1
				}
			}
			if bonus > 0 {
				_ = ctx.World.AddItem(ctx.Who, itemID, bonus)
				got += bonus
			}
		}
		ctx.Cmd.Data["got"] = got
	}

	if ctx.World.HasItem(where, itemID) <= 0 {
		emitHarvestSummary(ctx, rule, got)
		return true, true
	}
	if want > 0 && got >= want {
		emitHarvestSummary(ctx, rule, got)
		return true, true
	}
	if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		emitHarvestSummary(ctx, rule, got)
		return true, true
	}
	return false, true
}

func emitHarvestSummary(ctx *Context, rule *harvestRule, got int) {
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "harvest_done",
		fmt.Sprintf("%s %d %s.", strings.ToUpper(rule.verb[:1])+rule.verb[1:], got, ctx.Engine.itemName(rule.item)),
		map[string]any{"item": rule.item.Code(), "qty": got})
}

// ImproveProductionDouble is the EffectImproveProduction data value that
// doubles production instead of adding half again.
const ImproveProductionDouble = 100

// improvedProduction returns the percent by which a blessing improves
// collecting item at where: 50, 100, or 0 when there is none
// (olympia/produce.c:748).
//
// INTENT: olympia/produce.c gives every ef_improve_production 50%; doc/r.texi
// "Improve Quarrying [2530]" improves stone by 100%, while "Improve Forestry
// [2332]" and "Draw Crowds [2432]" give 50%. An effect whose data is
// ImproveProductionDouble doubles production.
func improvedProduction(w *world.World, where, item id.EntityID) int {
	d := max(w.GetEffect(where, model.EffectImproveProduction, int(item)), w.GetEffect(where, model.EffectImproveProduction, 0))
	switch {
	case d >= ImproveProductionDouble:
		return 100
	case d > 0:
		return 50
	}
	return 0
}
