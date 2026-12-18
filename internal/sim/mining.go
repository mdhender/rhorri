// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package sim

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/world"
)

// Mining skill IDs and constants (olympia/mining.c, internal/catalog/data/skills.json).
const (
	SkillMining      id.EntityID = 1700
	SkillMineIron    id.EntityID = 1701
	SkillMineGold    id.EntityID = 1702
	SkillBuildShaft  id.EntityID = 1703
	SkillMineMithril id.EntityID = 1730
	SkillMineCrystal id.EntityID = 1731

	MaxMineDepth = 20

	ShoringNone = 0
	ShoringWood = 1
	ShoringIron = 2

	shaftWoodRequired   = 5
	shaftEffortRequired = 50
	woodShoringCost     = 25
	ironShoringCost     = 5
)

var mineProducts = [4]id.EntityID{
	ItemIron,
	ItemGold,
	ItemMithril,
	ItemGateCrystal,
}

// mineQtyBounds holds min/max deposits per level 1..20 for
// [iron, gold, mithril, gate_crystal] (olympia/mining.c:mine_qties).
//
// INTENT: olympia/mining.c:141-153 computes 0-based mine_depth() while
// mine_qties[0] is all zeroes and mine_qties[1..20] hold level 1..20 deposits,
// leaving depth-0 shafts permanently empty in C. rhorri indexes levels 1..20
// directly against mineQtyBounds[0..19] so the first shaft level contains iron.
var mineQtyBounds = [MaxMineDepth]struct {
	mins [4]int
	maxs [4]int
}{
	/* 1  */ {[4]int{0, 0, 0, 0}, [4]int{10, 0, 0, 0}},
	/* 2  */ {[4]int{10, 0, 0, 0}, [4]int{20, 0, 0, 0}},
	/* 3  */ {[4]int{10, 0, 0, 0}, [4]int{30, 0, 0, 0}},
	/* 4  */ {[4]int{10, 0, 0, 0}, [4]int{40, 0, 0, 0}},
	/* 5  */ {[4]int{10, 0, 0, 0}, [4]int{30, 100, 0, 0}},
	/* 6  */ {[4]int{0, 0, 0, 0}, [4]int{20, 300, 0, 0}},
	/* 7  */ {[4]int{0, 100, 0, 0}, [4]int{20, 450, 0, 0}},
	/* 8  */ {[4]int{0, 120, 0, 0}, [4]int{20, 600, 0, 0}},
	/* 9  */ {[4]int{0, 140, 0, 0}, [4]int{20, 750, 0, 0}},
	/* 10 */ {[4]int{0, 160, 0, 0}, [4]int{20, 900, 1, 0}},
	/* 11 */ {[4]int{0, 180, 0, 0}, [4]int{0, 1000, 3, 0}},
	/* 12 */ {[4]int{0, 200, 0, 0}, [4]int{0, 1200, 6, 0}},
	/* 13 */ {[4]int{0, 220, 0, 0}, [4]int{0, 1300, 9, 0}},
	/* 14 */ {[4]int{0, 240, 0, 0}, [4]int{0, 1500, 12, 0}},
	/* 15 */ {[4]int{0, 200, 0, 0}, [4]int{0, 1200, 15, 1}},
	/* 16 */ {[4]int{0, 160, 0, 0}, [4]int{0, 900, 10, 1}},
	/* 17 */ {[4]int{0, 120, 0, 0}, [4]int{0, 600, 5, 1}},
	/* 18 */ {[4]int{0, 80, 0, 0}, [4]int{0, 300, 0, 1}},
	/* 19 */ {[4]int{0, 20, 0, 1}, [4]int{0, 100, 0, 1}},
	/* 20 */ {[4]int{0, 0, 0, 1}, [4]int{0, 100, 0, 3}},
}

func (e *Engine) registerMiningSubsystem() {
	e.Register(CommandSpec{Name: "dig", Priority: 1, Poll: true, Start: cmdDigShaftStart, Finish: cmdDigShaftFinish})
	e.Register(CommandSpec{Name: "shaft", Priority: 1, Poll: true, Start: cmdDigShaftStart, Finish: cmdDigShaftFinish})
	e.Register(CommandSpec{Name: "mine", Priority: 1, Start: cmdMineStart, Finish: cmdMineFinish})
	e.Register(CommandSpec{Name: "shore", Priority: 1, Start: cmdShoreStart, Finish: cmdShoreFinish})

	e.OnPreMonth(func(eng *Engine) {
		if day, err := eng.World.System.RNG.Range(1, MonthDays); err == nil {
			eng.mineCollapseDay = day
		} else {
			eng.mineCollapseDay = 15
		}
	})
	e.OnDailyEnd(func(eng *Engine) {
		if eng.World.System.Clock.Day == eng.mineCollapseDay {
			eng.dailyMineCalamityCheck()
		}
	})
}

// MineDepth returns the 1-based depth of a mine shaft (1 for the first shaft
// beneath a mine, 2 for the second, etc., or 0 if where is not a mine shaft).
func MineDepth(w *world.World, where id.EntityID) int {
	depth := 0
	cur := where
	for steps := 0; cur != id.Zero && steps < MaxMineDepth+4; steps++ {
		ent, ok := w.Get(cur)
		if !ok || ent.Subkind != model.SubMineShaft {
			break
		}
		depth++
		if ent.Loc == nil {
			break
		}
		cur = ent.Loc.Up
	}
	return depth
}

// MineRoot walks Up from a mine shaft to find the root mine location holding
// Location.Mine (olympia/mining.c:get_mine_info).
func MineRoot(w *world.World, where id.EntityID) id.EntityID {
	cur := where
	for steps := 0; cur != id.Zero && steps < MaxMineDepth+4; steps++ {
		ent, ok := w.Get(cur)
		if !ok {
			return id.Zero
		}
		if ent.Subkind != model.SubMineShaft && ent.Subkind != model.SubMineShaftNotDone {
			return cur
		}
		if ent.Loc == nil || ent.Loc.Up == id.Zero {
			return ent.Where
		}
		cur = ent.Loc.Up
	}
	return id.Zero
}

// EnsureMineInfo initializes Location.Mine (20 levels) on rootID if absent.
func EnsureMineInfo(w *world.World, rootID id.EntityID) []model.MineLevel {
	root, ok := w.Get(rootID)
	if !ok {
		return nil
	}
	if root.Loc == nil {
		root.Loc = &model.Location{}
	}
	if len(root.Loc.Mine) == MaxMineDepth {
		return root.Loc.Mine
	}
	levels := make([]model.MineLevel, MaxMineDepth)
	for lvl := range MaxMineDepth {
		var items []model.ItemEntry
		for j, itemID := range mineProducts {
			lo := mineQtyBounds[lvl].mins[j]
			hi := mineQtyBounds[lvl].maxs[j]
			if hi <= 0 {
				continue
			}
			qty := lo
			if hi > lo && w.System.RNG != nil {
				if v, err := w.System.RNG.Range(lo, hi); err == nil {
					qty = v
				}
			}
			if qty > 0 {
				items = append(items, model.ItemEntry{Item: itemID, Qty: qty})
			}
		}
		levels[lvl] = model.MineLevel{
			Items:   items,
			Shoring: ShoringNone,
		}
	}
	root.Loc.Mine = levels
	return root.Loc.Mine
}

func mineLevelHas(level *model.MineLevel, itemID id.EntityID) int {
	for _, it := range level.Items {
		if it.Item == itemID {
			return it.Qty
		}
	}
	return 0
}

func mineLevelSub(level *model.MineLevel, itemID id.EntityID, amount int) {
	for i := range level.Items {
		if level.Items[i].Item == itemID {
			level.Items[i].Qty -= amount
			if level.Items[i].Qty <= 0 {
				level.Items = slices.Delete(level.Items, i, i+1)
			}
			return
		}
	}
}

// cmdDigShaftStart starts or continues digging a mine shaft downward from a
// SubMine or SubMineShaft (SubMineShaftNotDone -> SubMineShaft).
func cmdDigShaftStart(ctx *Context) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	loc, ok := w.Get(where)
	if !ok {
		return 0, false
	}

	if w.HasSkill(ctx.Who, SkillBuildShaft) != model.SkillKnown {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "mine_missing_skill",
			fmt.Sprintf("Requires %s (%s).", w.SkillName(SkillBuildShaft), SkillBuildShaft), nil)
		return 0, false
	}
	if w.HasItem(ctx.Who, ItemWorker) < 10 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_missing_workers",
			"Digging a mine shaft requires at least 10 workers.", nil)
		return 0, false
	}

	// Resuming an unfinished shaft we are already inside.
	if loc.Subkind == model.SubMineShaftNotDone {
		ctx.Cmd.Target = loc.ID
		return -1, true
	}

	if loc.Subkind != model.SubMine && loc.Subkind != model.SubMineShaft {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_error",
			"Must be inside a mine or mine shaft to dig a shaft.", nil)
		return 0, false
	}

	if loc.Loc != nil && loc.Loc.Down != id.Zero {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_error",
			"A shaft already leads down from here.", nil)
		return 0, false
	}

	curDepth := MineDepth(w, where)
	if curDepth >= MaxMineDepth {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_error",
			fmt.Sprintf("Cannot dig deeper than level %d.", MaxMineDepth), nil)
		return 0, false
	}

	if w.HasItem(ctx.Who, ItemWood) < shaftWoodRequired {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_missing_wood",
			fmt.Sprintf("Digging a shaft requires %d wood.", shaftWoodRequired), nil)
		return 0, false
	}

	// Allocate unfinished shaft and move builder inside.
	w.SubItem(ctx.Who, ItemWood, shaftWoodRequired)
	shaft, err := w.Alloc(model.KindLoc, model.SubMineShaftNotDone, true)
	if err != nil {
		return 0, false
	}
	shaft.Name = fmt.Sprintf("Mine shaft (level %d)", curDepth+1)
	shaft.Loc = &model.Location{Up: where}
	shaft.Subloc = &model.Sublocation{
		HP: 100,
		Builds: []model.BuildJob{
			{
				Type:           model.BuildConstruct,
				BuildMaterials: shaftWoodRequired,
				EffortRequired: shaftEffortRequired,
				EffortGiven:    0,
			},
		},
	}

	parentContainer := w.Province(where)
	if parentContainer == id.Zero {
		parentContainer = where
	}
	if err := w.SetWhere(shaft.ID, parentContainer); err != nil {
		_ = w.Remove(shaft.ID)
		return 0, false
	}
	if err := w.SetExit(where, model.DirDown, shaft.ID); err != nil {
		_ = w.SetWhere(shaft.ID, id.Zero)
		_ = w.Remove(shaft.ID)
		return 0, false
	}
	_ = w.SetWhere(ctx.Who, shaft.ID)
	w.TouchLoc(ctx.Who)

	// Initialize mine deposits on the root mine.
	rootID := MineRoot(w, shaft.ID)
	if rootID != id.Zero {
		EnsureMineInfo(w, rootID)
	}

	ctx.Cmd.Target = shaft.ID
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "shaft_start",
		fmt.Sprintf("Began digging %s (%s).", shaft.Name, shaft.ID),
		map[string]any{"shaft": shaft.ID.Code(), "depth": curDepth + 1})
	return -1, true
}

func cmdDigShaftFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	shaftID := ctx.Cmd.Target
	shaft, ok := w.Get(shaftID)
	if !ok || shaft.Subkind != model.SubMineShaftNotDone || shaft.Subloc == nil {
		return true, false
	}
	workers := w.HasItem(ctx.Who, ItemWorker)
	if workers < 1 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "shaft_paused",
			"No workers remaining to continue digging shaft.", nil)
		return true, false
	}

	var job *model.BuildJob
	for i := range shaft.Subloc.Builds {
		if shaft.Subloc.Builds[i].Type == model.BuildConstruct {
			job = &shaft.Subloc.Builds[i]
			break
		}
	}
	if job == nil {
		shaft.Subkind = model.SubMineShaft
		return true, true
	}

	job.EffortGiven += workers
	if job.EffortGiven >= job.EffortRequired {
		shaft.Subkind = model.SubMineShaft
		shaft.Subloc.Builds = nil
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "shaft_complete",
			fmt.Sprintf("Completed %s (%s).", shaft.Name, shaft.ID),
			map[string]any{"shaft": shaft.ID.Code(), "depth": MineDepth(w, shaft.ID)})
		return true, true
	}
	return false, true
}

func parseMineProduct(arg string) (itemID, skillID id.EntityID, ok bool) {
	switch strings.ToLower(arg) {
	case "iron":
		return ItemIron, SkillMineIron, true
	case "gold":
		return ItemGold, SkillMineGold, true
	case "mithril":
		return ItemMithril, SkillMineMithril, true
	case "crystal", "gate-crystal", "gate_crystal":
		return ItemGateCrystal, SkillMineCrystal, true
	}
	if eid, err := id.ParseBracketed(arg); err == nil {
		switch eid {
		case ItemIron:
			return ItemIron, SkillMineIron, true
		case ItemGold:
			return ItemGold, SkillMineGold, true
		case ItemMithril:
			return ItemMithril, SkillMineMithril, true
		case ItemGateCrystal:
			return ItemGateCrystal, SkillMineCrystal, true
		}
	}
	return id.Zero, id.Zero, false
}

// cmdMineStart implements MINE <iron|gold|mithril|crystal> [days]
// (olympia/mining.c:start_generic_mine).
func cmdMineStart(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_error", "MINE requires a mineral (iron, gold, mithril, crystal).", nil)
		return 0, false
	}
	itemID, skillID, ok := parseMineProduct(ctx.Args[0])
	if !ok {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_error", fmt.Sprintf("Cannot mine %q.", ctx.Args[0]), nil)
		return 0, false
	}
	if ctx.World.HasSkill(ctx.Who, skillID) != model.SkillKnown {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "mine_missing_skill",
			fmt.Sprintf("Requires %s (%s).", ctx.World.SkillName(skillID), skillID), nil)
		return 0, false
	}

	where := ctx.World.Subloc(ctx.Who)
	loc, ok := ctx.World.Get(where)
	if !ok || loc.Subkind != model.SubMineShaft {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_error",
			fmt.Sprintf("Must be in a completed mine shaft to extract %s.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}
	if ctx.World.HasItem(ctx.Who, ItemWorker) < 10 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_missing_workers",
			"Mining requires at least 10 workers.", nil)
		return 0, false
	}

	days := 7
	if len(ctx.Args) >= 2 {
		d, err := strconv.Atoi(ctx.Args[1])
		if err != nil || d < 1 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "mine_error", fmt.Sprintf("Invalid mining days %q.", ctx.Args[1]), nil)
			return 0, false
		}
		days = d
	}

	ctx.Cmd.Target = itemID
	ctx.Cmd.UseSkill = skillID
	return days, true
}

func mineDailyChance(w *world.World, who, itemID, skillID id.EntityID) float64 {
	var base float64
	switch itemID {
	case ItemIron:
		base = 70.0
	case ItemGold:
		base = 50.0
	case ItemMithril:
		base = 30.0
	case ItemGateCrystal:
		base = 10.0
	default:
		return 0
	}
	expBonus := 0.0
	if sk := w.GetSkillEntry(who, skillID); sk != nil {
		expBonus = float64(sk.Experience) * 5.0
		if expBonus > 50.0 {
			expBonus = 50.0
		}
	}
	workerBonus := float64(w.HasItem(who, ItemWorker)) * 0.20
	if workerBonus > 20.0 {
		workerBonus = 20.0
	}
	return (base + expBonus + workerBonus) / 7.0
}

func cmdMineFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	itemID := ctx.Cmd.Target
	skillID := ctx.Cmd.UseSkill
	where := w.Subloc(ctx.Who)
	loc, ok := w.Get(where)
	if !ok || loc.Subkind != model.SubMineShaft {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "mine_aborted", "No longer in a mine shaft.", nil)
		return true, false
	}
	workers := w.HasItem(ctx.Who, ItemWorker)
	if workers < 10 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "mine_aborted", "No longer have at least 10 workers.", nil)
		return true, false
	}

	chance := mineDailyChance(w, ctx.Who, itemID, skillID) * float64(ctx.Cmd.DaysExecuting)
	roll, _ := w.System.RNG.Range(1, 100)
	if chance < float64(roll) {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "mine_miss",
			fmt.Sprintf("Mining yielded no %s.", ctx.Engine.itemName(itemID)),
			map[string]any{"item": itemID.Code()})
		return true, false
	}

	depth := MineDepth(w, where)
	rootID := MineRoot(w, where)
	levels := EnsureMineInfo(w, rootID)
	if depth < 1 || depth > len(levels) {
		return true, false
	}
	level := &levels[depth-1]
	has := mineLevelHas(level, itemID)
	if has <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "mine_empty",
			fmt.Sprintf("Mining yielded no %s; this level appears mined out.", ctx.Engine.itemName(itemID)),
			map[string]any{"item": itemID.Code(), "depth": depth})
		return true, false
	}

	effWorkers := min(workers, 100)
	pct, _ := w.System.RNG.Range(40, 40+(effWorkers/5))
	qty := (has * pct) / 100
	if qty < 1 {
		qty = 1
	}
	if qty > has {
		qty = has
	}
	mineLevelSub(level, itemID, qty)

	if w.GetEffect(where, model.EffectImproveMine, 0) > 0 {
		qty += int(float64(qty)*0.5 + 0.5)
	}

	// Rich lode check (olympia/mining.c:389-399).
	if lode, err := w.System.RNG.Range(1, 5000); err == nil {
		switch {
		case lode < ctx.Cmd.DaysExecuting:
			qty *= 100
		case lode < ctx.Cmd.DaysExecuting*10:
			qty *= 10
		case lode < ctx.Cmd.DaysExecuting*100:
			qty *= 2
		}
	}

	_ = w.AddItem(ctx.Who, itemID, qty)
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "mine_yield",
		fmt.Sprintf("Mining yielded %d %s.", qty, ctx.Engine.itemName(itemID)),
		map[string]any{"item": itemID.Code(), "qty": qty, "depth": depth})
	return true, true
}

// cmdShoreStart implements SHORE [wood|iron] (olympia/mining.c:v_add_wooden_shoring, v_add_iron_shoring).
func cmdShoreStart(ctx *Context) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	loc, ok := w.Get(where)
	if !ok || loc.Subkind != model.SubMineShaft {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "shore_error", "Must be in a mine shaft to add shoring.", nil)
		return 0, false
	}

	kind := ShoringWood
	if len(ctx.Args) >= 1 && strings.EqualFold(ctx.Args[0], "iron") {
		kind = ShoringIron
	}

	depth := MineDepth(w, where)
	rootID := MineRoot(w, where)
	levels := EnsureMineInfo(w, rootID)
	if depth < 1 || depth > len(levels) {
		return 0, false
	}
	if levels[depth-1].Shoring >= kind {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "shore_error", "This shaft already has equal or stronger shoring.", nil)
		return 0, false
	}

	if kind == ShoringWood {
		if w.HasItem(ctx.Who, ItemWood) < woodShoringCost {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "shore_error",
				fmt.Sprintf("Wooden shoring requires %d wood.", woodShoringCost), nil)
			return 0, false
		}
	} else {
		if w.HasItem(ctx.Who, ItemIron) < ironShoringCost {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "shore_error",
				fmt.Sprintf("Iron shoring requires %d iron.", ironShoringCost), nil)
			return 0, false
		}
	}

	ctx.Cmd.Target = where
	ctx.Cmd.Data = map[string]int{"shoring": kind}
	return 7, true
}

func cmdShoreFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	loc, ok := w.Get(where)
	if !ok || loc.Subkind != model.SubMineShaft {
		return true, false
	}
	kind := ctx.Cmd.Data["shoring"]
	depth := MineDepth(w, where)
	rootID := MineRoot(w, where)
	levels := EnsureMineInfo(w, rootID)
	if depth < 1 || depth > len(levels) {
		return true, false
	}
	if kind == ShoringWood {
		if w.HasItem(ctx.Who, ItemWood) < woodShoringCost {
			return true, false
		}
		w.SubItem(ctx.Who, ItemWood, woodShoringCost)
	} else {
		if w.HasItem(ctx.Who, ItemIron) < ironShoringCost {
			return true, false
		}
		w.SubItem(ctx.Who, ItemIron, ironShoringCost)
	}
	levels[depth-1].Shoring = kind
	material := "wooden"
	if kind == ShoringIron {
		material = "iron"
	}
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "mine_shored",
		fmt.Sprintf("Added %s shoring to %s (%s, level %d).", material, loc.Name, where, depth),
		map[string]any{"shaft": where.Code(), "depth": depth, "shoring": kind})
	return true, true
}

func (e *Engine) dailyMineCalamityCheck() {
	w := e.World
	// Snapshot shafts because collapsing removes shafts from the world.
	shafts := w.BySubkind(model.SubMineShaft)
	for _, shaft := range shafts {
		if _, exists := w.Get(shaft.ID); !exists {
			continue
		}
		if w.GetEffect(shaft.ID, model.EffectProtectMine, 0) > 0 {
			continue
		}
		if roll, err := w.System.RNG.Range(1, 30); err == nil && roll == 1 {
			e.CheckMineCalamity(shaft.ID)
		}
	}
}

// CheckMineCalamity rolls for a collapse at shaftID based on depth and shoring
// (olympia/day.c:check_mine_calamity).
func (e *Engine) CheckMineCalamity(shaftID id.EntityID) bool {
	w := e.World
	shaft, ok := w.Get(shaftID)
	if !ok || shaft.Subkind != model.SubMineShaft {
		return false
	}
	if w.GetEffect(shaftID, model.EffectProtectMine, 0) > 0 {
		return false
	}
	depth := MineDepth(w, shaftID)
	rootID := MineRoot(w, shaftID)
	levels := EnsureMineInfo(w, rootID)
	shoring := ShoringNone
	if depth >= 1 && depth <= len(levels) {
		shoring = levels[depth-1].Shoring
	}
	chance := 10*depth - 70*shoring
	if chance < 6 {
		chance = 6
	}
	roll, err := w.System.RNG.Range(1, 100)
	if err == nil && roll < chance {
		e.CollapseMine(shaftID)
		return true
	}
	// olympia/day.c:check_mine_calamity tests depth > 15 with mine_depth
	// counting the first shaft as 0; MineDepth counts it as 1.
	if depth > 16 {
		if roll, err := w.System.RNG.Range(1, 100); err == nil && roll < 25 {
			e.uncoverBalrogs(shaftID)
		}
	}
	return false
}

// uncoverBalrogs brings 3-8 balrogs out of hiding in a deep mine shaft
// (olympia/day.c:check_mine_calamity).
//
// INTENT: the balrog item has no NPC program (item_prog is 0), so the C's
// mine balrogs never act; PROG_balrog is named for them, and npc.c:npc_move
// gives it its own rules, so they run it.
func (e *Engine) uncoverBalrogs(shaftID id.EntityID) {
	w := e.World
	n, err := w.System.RNG.Range(3, 8)
	if err != nil {
		return
	}
	stack, err := w.CreateMonsterStack(world.ItemBalrog, n, shaftID)
	if err != nil {
		return
	}
	stack.Char.NPCProg = world.ProgBalrog
	if e.QueueNPCOrders != nil {
		e.QueueNPCOrders(stack.ID)
	}
	e.EmitLocation(shaftID, stack.ID, model.EventGeneral, "balrogs_uncovered",
		fmt.Sprintf("%s come out of hiding.", stack.Name),
		map[string]any{"unit": stack.ID.Code(), "qty": n})
}

// CollapseMine collapses shaftID and all levels beneath it, evacuating stacks
// and loose items upward to shaftID's Up exit and cleaning up all exits and
// entities cleanly (olympia/day.c:collapse_mine, evacuate).
func (e *Engine) CollapseMine(shaftID id.EntityID) {
	w := e.World
	shaft, ok := w.Get(shaftID)
	if !ok || (shaft.Subkind != model.SubMineShaft && shaft.Subkind != model.SubMineShaftNotDone) {
		return
	}
	if shaft.Loc == nil || shaft.Loc.Up == id.Zero {
		return
	}
	exitID := shaft.Loc.Up
	rootID := MineRoot(w, shaftID)
	levels := EnsureMineInfo(w, rootID)
	depth := MineDepth(w, shaftID)

	// Unlink exitID's Down pointer before deleting shafts.
	_ = w.SetExit(exitID, model.DirDown, id.Zero)

	evacLevels := 1
	curID := shaftID
	for curID != id.Zero {
		cur, ok := w.Get(curID)
		if !ok {
			break
		}
		var nextID id.EntityID
		if cur.Loc != nil {
			nextID = cur.Loc.Down
			cur.Loc.Up = id.Zero
			cur.Loc.Down = id.Zero
		}

		e.evacuateShaft(curID, exitID, evacLevels)

		if depth >= 1 && depth <= len(levels) {
			levels[depth-1].Shoring = ShoringNone
		}

		_ = w.SetWhere(curID, id.Zero)
		_ = w.Remove(curID)

		curID = nextID
		evacLevels++
		depth++
	}
}

func (e *Engine) evacuateShaft(shaftID, exitID id.EntityID, evacLevels int) {
	w := e.World
	shaft, ok := w.Get(shaftID)
	if !ok {
		return
	}

	// Evacuate all characters / stacks in this shaft.
	for _, childID := range slices.Clone(shaft.Here) {
		child, ok := w.Get(childID)
		if !ok {
			continue
		}
		if child.Kind == model.KindChar {
			// Apply deterministic evacuation losses and health damage.
			for _, m := range w.StackMembers(childID) {
				e.InterruptOrder(m)
				me, ok := w.Get(m)
				if !ok || me.Char == nil {
					continue
				}
				dmg := 0
				for range evacLevels {
					if d, err := w.System.RNG.Range(1, 20); err == nil {
						dmg += d
					}
				}
				// Lose 10% per evacuated level of non-gold items.
				pct := min(90, 10*evacLevels)
				for _, entry := range slices.Clone(me.Items) {
					if entry.Item == ItemGold || entry.Qty <= 0 {
						continue
					}
					loss := (entry.Qty * pct) / 100
					if loss > 0 {
						w.SubItem(m, entry.Item, loss)
					}
				}
				me.Char.Health -= dmg
				e.emit(m, model.EventGeneral, "mine_collapse",
					fmt.Sprintf("Mine shaft %s collapsed! Evacuated to %s (took %d damage).", shaftID, exitID, dmg),
					map[string]any{"shaft": shaftID.Code(), "exit": exitID.Code(), "damage": dmg, "levels": evacLevels})
				if me.Char.Health <= 0 {
					me.Char.Health = 0
					if e.KillChar != nil {
						e.KillChar(m, id.Zero)
					}
				}
			}
			// Only move surviving stack leader to exitID.
			if ce, ok := w.Get(childID); ok && ce.Kind == model.KindChar {
				_ = w.SetWhere(childID, exitID)
				w.TouchLoc(childID)
			}
		} else if child.Kind == model.KindLoc {
			e.evacuateShaft(childID, exitID, evacLevels)
			_ = w.SetWhere(childID, id.Zero)
			_ = w.Remove(childID)
		} else {
			_ = w.SetWhere(childID, exitID)
		}
	}

	// Move any loose items in the shaft up to exitID.
	for _, entry := range slices.Clone(shaft.Items) {
		if entry.Qty > 0 {
			taken := w.SubItem(shaftID, entry.Item, entry.Qty)
			_ = w.AddItem(exitID, entry.Item, taken)
		}
	}
}
