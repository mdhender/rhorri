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

// Construction-related skill and item IDs (internal/catalog/data/).
const (
	SkillBuildCity id.EntityID = 1490
	ItemGlue       id.EntityID = 261
	ItemOrc        id.EntityID = 287

	moatEffortRequired  = 2500
	moatStonePerInstall = 10
)

type buildSpec struct {
	name        string
	skill1      id.EntityID
	skill2      id.EntityID
	kind        model.Kind
	unfinished  model.Subkind
	finished    model.Subkind
	minWorkers  int
	effort      int // centi-worker-days (1 worker-day = 100)
	minDays     int
	reqItem1    id.EntityID
	reqQty1     int // per 1/5th installment
	reqItem2    id.EntityID
	reqQty2     int // per 1/5th installment
	defaultName string
	locCheck    func(w *world.World, who, where id.EntityID) string
}

var buildingSpecs = []buildSpec{
	{
		name:        "castle",
		skill1:      SkillConstruction,
		kind:        model.KindLoc,
		unfinished:  model.SubCastleNotDone,
		finished:    model.SubCastle,
		minWorkers:  3,
		effort:      10000,
		minDays:     1,
		reqItem1:    ItemStone,
		reqQty1:     20,
		defaultName: "New castle",
		locCheck:    castleLocOK,
	},
	{
		name:        "tower",
		skill1:      SkillConstruction,
		kind:        model.KindLoc,
		unfinished:  model.SubTowerNotDone,
		finished:    model.SubTower,
		minWorkers:  3,
		effort:      2000,
		minDays:     1,
		reqItem1:    ItemStone,
		reqQty1:     4,
		defaultName: "New tower",
		locCheck:    towerLocOK,
	},
	{
		name:        "temple",
		skill1:      SkillConstruction,
		kind:        model.KindLoc,
		unfinished:  model.SubTempleNotDone,
		finished:    model.SubTemple,
		minWorkers:  3,
		effort:      1000,
		minDays:     1,
		reqItem1:    ItemStone,
		reqQty1:     2,
		defaultName: "New temple",
		locCheck:    templeLocOK,
	},
	{
		name:        "inn",
		skill1:      SkillConstruction,
		kind:        model.KindLoc,
		unfinished:  model.SubInnNotDone,
		finished:    model.SubInn,
		minWorkers:  3,
		effort:      300,
		minDays:     1,
		reqItem1:    ItemWood,
		reqQty1:     3,
		defaultName: "New inn",
		locCheck:    innLocOK,
	},
	{
		name:        "mine",
		skill1:      SkillConstruction,
		skill2:      SkillMining,
		kind:        model.KindLoc,
		unfinished:  model.SubMineNotDone,
		finished:    model.SubMine,
		minWorkers:  3,
		effort:      500,
		minDays:     1,
		reqItem1:    ItemWood,
		reqQty1:     5,
		defaultName: "New mine",
		locCheck:    mineLocOK,
	},
	{
		name:        "city",
		skill1:      SkillBuildCity,
		kind:        model.KindLoc,
		unfinished:  model.SubCityNotDone,
		finished:    model.SubCity,
		minWorkers:  3,
		effort:      50000,
		minDays:     14,
		reqItem1:    ItemStone,
		reqQty1:     80,
		reqItem2:    ItemWood,
		reqQty2:     20,
		defaultName: "New city",
		locCheck:    cityLocOK,
	},
	{
		name:        "stronghold",
		kind:        model.KindLoc,
		unfinished:  model.SubOrcStrongholdNotDone,
		finished:    model.SubOrcStronghold,
		minWorkers:  3,
		effort:      2500,
		minDays:     1,
		defaultName: "Orc Stronghold",
		locCheck:    OrcStrongholdLocOK,
	},
}

func (e *Engine) registerBuildSubsystem() {
	e.Register(CommandSpec{Name: "build", Priority: 1, Poll: true, Start: cmdBuildStart, Finish: cmdBuildFinish})
	e.Register(CommandSpec{Name: "fortify", Priority: 1, Poll: true, Start: cmdFortifyStart, Finish: cmdFortifyFinish})
	e.Register(CommandSpec{Name: "strengthen", Priority: 1, Poll: true, Start: cmdStrengthenStart, Finish: cmdStrengthenFinish})
	e.Register(CommandSpec{Name: "moat", Priority: 1, Poll: true, Start: cmdMoatStart, Finish: cmdMoatFinish})
	e.Register(CommandSpec{Name: "repair", Priority: 1, Poll: true, Start: cmdRepairStart, Finish: cmdRepairFinish})
	e.Register(CommandSpec{Name: "raze", Priority: 1, Poll: true, Start: cmdRazeStart, Finish: cmdRazeFinish})

	e.OnPostMonth(func(eng *Engine) {
		eng.monthlyBuildingUpkeep()
	})
}

func findBuildSpec(name string) *buildSpec {
	q := strings.ToLower(strings.TrimSpace(name))
	for i := range buildingSpecs {
		if buildingSpecs[i].name == q {
			return &buildingSpecs[i]
		}
	}
	return nil
}

func findBuildSpecByUnfinished(sk model.Subkind) *buildSpec {
	for i := range buildingSpecs {
		if buildingSpecs[i].unfinished == sk {
			return &buildingSpecs[i]
		}
	}
	return nil
}

func fortDefaultDefense(sk model.Subkind) int {
	switch sk {
	case model.SubCastle:
		return 40
	case model.SubOrcStronghold:
		return 25
	case model.SubTower:
		return 20
	case model.SubGalley:
		return 10
	default:
		return 0
	}
}

func repairPointsFor(sk model.Subkind) int {
	switch sk {
	case model.SubCastle, model.SubCastleNotDone:
		return 3
	case model.SubTower, model.SubTowerNotDone,
		model.SubTemple, model.SubTempleNotDone,
		model.SubInn, model.SubInnNotDone,
		model.SubMine, model.SubMineNotDone,
		model.SubMineShaft, model.SubMineShaftNotDone,
		model.SubGuild:
		return 2
	default:
		return 1
	}
}

func getBuildJob(ent *model.Entity, bt model.BuildType) *model.BuildJob {
	if ent == nil || ent.Subloc == nil {
		return nil
	}
	for i := range ent.Subloc.Builds {
		if ent.Subloc.Builds[i].Type == bt {
			return &ent.Subloc.Builds[i]
		}
	}
	return nil
}

// deleteBuildJob removes the first BuildJob matching bt from ent.Subloc.Builds.
//
// INTENT: olympia/build.c:69-70 returns unconditionally after checking only the
// last element of builds, leaving non-tail BuildJobs behind. deleteBuildJob
// iterates cleanly and deletes the matching BuildType.
func deleteBuildJob(ent *model.Entity, bt model.BuildType) {
	if ent == nil || ent.Subloc == nil {
		return
	}
	for i := range ent.Subloc.Builds {
		if ent.Subloc.Builds[i].Type == bt {
			ent.Subloc.Builds = slices.Delete(ent.Subloc.Builds, i, i+1)
			return
		}
	}
}

func isSafeHaven(w *world.World, where id.EntityID) bool {
	if e, ok := w.Get(where); ok && e.Subloc != nil && e.Subloc.Safe {
		return true
	}
	return false
}

func countSublocs(w *world.World, where id.EntityID, sk1, sk2 model.Subkind) int {
	e, ok := w.Get(where)
	if !ok {
		return 0
	}
	n := 0
	for _, cid := range e.Here {
		if c, ok := w.Get(cid); ok && (c.Subkind == sk1 || (sk2 != model.SubNone && c.Subkind == sk2)) {
			n++
		}
	}
	return n
}

func castleLocOK(w *world.World, _, where id.EntityID) string {
	if isSafeHaven(w, where) {
		return "Building is not permitted in safe havens."
	}
	depth := w.LocDepth(where)
	if depth != model.DepthProvince && depth != model.DepthSubloc {
		return "Castles may only be built in provinces or cities."
	}
	if countSublocs(w, where, model.SubCastle, model.SubCastleNotDone) > 0 {
		return "There is already a castle here."
	}
	return ""
}

func towerLocOK(w *world.World, _, where id.EntityID) string {
	if isSafeHaven(w, where) {
		return "Building is not permitted in safe havens."
	}
	e, _ := w.Get(where)
	depth := w.LocDepth(where)
	if depth != model.DepthProvince && depth != model.DepthSubloc &&
		(e == nil || (e.Subkind != model.SubCastle && e.Subkind != model.SubCastleNotDone)) {
		return "A tower may not be built here."
	}
	if depth == model.DepthBuild && countSublocs(w, where, model.SubTower, model.SubTowerNotDone) >= 6 {
		return "Six towers at most can be built within a castle."
	}
	return ""
}

func templeLocOK(w *world.World, _, where id.EntityID) string {
	if isSafeHaven(w, where) {
		return "Building is not permitted in safe havens."
	}
	if w.LocDepth(where) == model.DepthBuild {
		return "A temple may not be built inside another building."
	}
	return ""
}

func innLocOK(w *world.World, _, where id.EntityID) string {
	if isSafeHaven(w, where) {
		return "Building is not permitted in safe havens."
	}
	e, _ := w.Get(where)
	if w.LocDepth(where) != model.DepthProvince && (e == nil || e.Subkind != model.SubCity) {
		return "Inns may only be built in cities and provinces."
	}
	return ""
}

func mineLocOK(w *world.World, _, where id.EntityID) string {
	if isSafeHaven(w, where) {
		return "Building is not permitted in safe havens."
	}
	e, ok := w.Get(where)
	if !ok || (e.Subkind != model.SubMountain && e.Subkind != model.SubRockyHill) {
		return "Mines may only be built in mountains and rocky hills."
	}
	if countSublocs(w, where, model.SubMine, model.SubMineNotDone) > 0 {
		return "A location may not have more than one mine."
	}
	if countSublocs(w, where, model.SubMineCollapsed, model.SubNone) > 0 {
		return "Cannot build a new mine until the collapsed mine vanishes."
	}
	return ""
}

func cityLocOK(w *world.World, _, where id.EntityID) string {
	if isSafeHaven(w, where) {
		return "Building is not permitted in safe havens."
	}
	if w.LocDepth(where) != model.DepthProvince {
		return "Cities may only be built in provinces."
	}
	e, _ := w.Get(where)
	if e == nil || e.Subkind == model.SubOcean {
		return "Cannot build a city in an ocean."
	}
	if countSublocs(w, where, model.SubCity, model.SubCityNotDone) > 0 {
		return "There is already a city in this province."
	}
	return ""
}

// OrcStrongholdLocOK returns why who cannot start an orc stronghold in
// where, or "" if he can: only orc stacks build them, and not in safe
// havens, inside buildings, among 100 or more peasants, or where a
// stronghold already stands (olympia/build.c:real_orc_loc_okay).
func OrcStrongholdLocOK(w *world.World, who, where id.EntityID) string {
	if e, ok := w.Get(who); !ok || e.Char == nil || !w.IsRealNPC(who) || e.Char.UnitItem != ItemOrc {
		return "Only orcs may build orc strongholds."
	}
	if isSafeHaven(w, where) {
		return "Building is not permitted in safe havens."
	}
	if w.LocDepth(where) == model.DepthBuild {
		return "Cannot build an orc stronghold inside another building."
	}
	if w.HasItem(where, ItemPeasant) >= 100 {
		return "Orcs will not build a stronghold among so many peasants."
	}
	if countSublocs(w, where, model.SubOrcStronghold, model.SubOrcStrongholdNotDone) > 0 {
		return "There is already an orc stronghold here."
	}
	return ""
}

// startingWorkers returns the crew who has to start a building and what it
// is made of: an NPC monster stack's own beasts, otherwise workers
// (olympia/build.c:build_structure).
func startingWorkers(w *world.World, who id.EntityID) (int, string) {
	if item := npcWorkItem(w, who); item != id.Zero {
		return w.HasItem(who, item), w.ItemName(item)
	}
	return w.HasItem(who, ItemWorker), "workers"
}

// buildWorkers returns how many workers who puts into a day of
// construction: his workers plus, for an NPC monster stack, all of its
// beasts (olympia/build.c:daily_build).
func buildWorkers(w *world.World, who id.EntityID) int {
	n := w.HasItem(who, ItemWorker)
	if item := npcWorkItem(w, who); item != id.Zero {
		n += w.HasItem(who, item)
	}
	return n
}

// npcWorkItem returns the beast an NPC monster stack is made of, or id.Zero
// for anyone else.
func npcWorkItem(w *world.World, who id.EntityID) id.EntityID {
	if e, ok := w.Get(who); ok && e.Char != nil && w.IsRealNPC(who) {
		return e.Char.UnitItem
	}
	return id.Zero
}

func hasBuildSkill(w *world.World, who id.EntityID, spec *buildSpec) bool {
	if spec.skill1 == id.Zero {
		return true
	}
	if w.HasSkill(who, spec.skill1) == model.SkillKnown {
		return true
	}
	if spec.skill2 != id.Zero && w.HasSkill(who, spec.skill2) == model.SkillKnown {
		return true
	}
	return false
}

// cmdBuildStart implements BUILD <type> [name] [days] (olympia/build.c:v_build).
func cmdBuildStart(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "build_error", "BUILD requires a structure type.", nil)
		return 0, false
	}

	kindArg := strings.ToLower(ctx.Args[0])
	// Delegate shipcraft types to shipcraft.go when registered.
	if kindArg == "ship" || kindArg == "hull" || kindArg == "galley" || kindArg == "roundship" || kindArg == "raft" {
		return cmdBuildShipStart(ctx)
	}

	spec := findBuildSpec(kindArg)
	if spec == nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "build_error", fmt.Sprintf("Unknown structure type %q.", ctx.Args[0]), nil)
		return 0, false
	}

	w := ctx.World
	if !hasBuildSkill(w, ctx.Who, spec) {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "build_missing_skill",
			fmt.Sprintf("Building a %s requires %s.", spec.name, w.SkillName(spec.skill1)), nil)
		return 0, false
	}

	if crew, need := startingWorkers(w, ctx.Who); crew < spec.minWorkers {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "build_missing_workers",
			fmt.Sprintf("Need at least %d %s to build a %s.", spec.minWorkers, need, spec.name), nil)
		return 0, false
	}

	where := w.Subloc(ctx.Who)
	loc, ok := w.Get(where)
	if !ok {
		return 0, false
	}

	// Continuing an unfinished building we are already inside.
	if loc.Subkind == spec.unfinished {
		days := -1
		if len(ctx.Args) >= 2 {
			if d, err := strconv.Atoi(ctx.Args[1]); err == nil && d > 0 {
				days = d
			}
		}
		ctx.Cmd.Target = loc.ID
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "build_resume",
			fmt.Sprintf("Resuming construction of %s (%s).", loc.Name, loc.ID),
			map[string]any{"building": loc.ID.Code(), "type": spec.name})
		return days, true
	}

	// Starting a brand-new structure.
	if spec.locCheck != nil {
		if reason := spec.locCheck(w, ctx.Who, where); reason != "" {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "build_error", reason, nil)
			return 0, false
		}
	}

	if spec.reqItem1 != id.Zero && w.HasItem(ctx.Who, spec.reqItem1) < spec.reqQty1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "build_missing_materials",
			fmt.Sprintf("Need %d %s to start building %s.", spec.reqQty1, ctx.Engine.itemName(spec.reqItem1), spec.name), nil)
		return 0, false
	}
	if spec.reqItem2 != id.Zero && w.HasItem(ctx.Who, spec.reqItem2) < spec.reqQty2 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "build_missing_materials",
			fmt.Sprintf("Need %d %s to start building %s.", spec.reqQty2, ctx.Engine.itemName(spec.reqItem2), spec.name), nil)
		return 0, false
	}

	name := spec.defaultName
	days := -1
	if len(ctx.Args) >= 2 {
		if d, err := strconv.Atoi(ctx.Args[1]); err == nil && d > 0 {
			days = d
		} else {
			name = ctx.Args[1]
		}
	}
	if len(ctx.Args) >= 3 {
		if d, err := strconv.Atoi(ctx.Args[2]); err == nil && d > 0 {
			days = d
		}
	}

	// Deduct initial 1/5th materials.
	if spec.reqItem1 != id.Zero && spec.reqQty1 > 0 {
		w.SubItem(ctx.Who, spec.reqItem1, spec.reqQty1)
	}
	if spec.reqItem2 != id.Zero && spec.reqQty2 > 0 {
		w.SubItem(ctx.Who, spec.reqItem2, spec.reqQty2)
	}

	bldg, err := w.Alloc(spec.kind, spec.unfinished, true)
	if err != nil {
		return 0, false
	}
	bldg.Name = name
	bldg.Loc = &model.Location{}
	bldg.Subloc = &model.Sublocation{
		HP: 100,
		Builds: []model.BuildJob{
			{
				Type:           model.BuildConstruct,
				BuildMaterials: 1,
				EffortRequired: spec.effort,
				EffortGiven:    0,
			},
		},
	}
	if err := w.SetWhere(bldg.ID, where); err != nil {
		_ = w.Remove(bldg.ID)
		return 0, false
	}
	// Move builder (and stack) inside the new structure.
	_ = w.SetWhere(ctx.Who, bldg.ID)
	w.TouchLoc(ctx.Who)

	ctx.Cmd.Target = bldg.ID
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "build_start",
		fmt.Sprintf("Began building %s (%s).", bldg.Name, bldg.ID),
		map[string]any{"building": bldg.ID.Code(), "type": spec.name})
	return days, true
}

func cmdBuildFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	bldgID := ctx.Cmd.Target
	bldg, ok := w.Get(bldgID)
	if !ok || bldg.Subloc == nil {
		return true, false
	}
	if bldg.Kind == model.KindShip {
		return cmdBuildShipFinish(ctx)
	}

	spec := findBuildSpecByUnfinished(bldg.Subkind)
	if spec == nil {
		return true, true
	}

	workers := buildWorkers(w, ctx.Who)
	if workers < 1 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "build_paused",
			fmt.Sprintf("No workers remaining; construction of %s halted.", bldg.Name), nil)
		return true, false
	}

	job := getBuildJob(bldg, model.BuildConstruct)
	if job == nil {
		return true, true
	}

	effortStep := workers * 100
	fifth := ((job.EffortGiven + effortStep) * 5) / job.EffortRequired
	if fifth > 5 {
		fifth = 5
	}
	for job.BuildMaterials < fifth && job.BuildMaterials < 5 {
		if spec.reqItem1 != id.Zero && w.HasItem(ctx.Who, spec.reqItem1) < spec.reqQty1 {
			ctx.Engine.emit(ctx.Who, model.EventGeneral, "build_paused",
				fmt.Sprintf("Need %d more %s to continue %s.", spec.reqQty1, ctx.Engine.itemName(spec.reqItem1), bldg.Name), nil)
			return true, false
		}
		if spec.reqItem2 != id.Zero && w.HasItem(ctx.Who, spec.reqItem2) < spec.reqQty2 {
			ctx.Engine.emit(ctx.Who, model.EventGeneral, "build_paused",
				fmt.Sprintf("Need %d more %s to continue %s.", spec.reqQty2, ctx.Engine.itemName(spec.reqItem2), bldg.Name), nil)
			return true, false
		}
		if spec.reqItem1 != id.Zero && spec.reqQty1 > 0 {
			w.SubItem(ctx.Who, spec.reqItem1, spec.reqQty1)
		}
		if spec.reqItem2 != id.Zero && spec.reqQty2 > 0 {
			w.SubItem(ctx.Who, spec.reqItem2, spec.reqQty2)
		}
		job.BuildMaterials++
	}

	job.EffortGiven += effortStep
	if job.EffortGiven >= job.EffortRequired && ctx.Cmd.DaysExecuting >= spec.minDays {
		bldg.Subkind = spec.finished
		bldg.Subloc.Defense = fortDefaultDefense(spec.finished)
		if bldg.Subloc.HP <= 0 {
			bldg.Subloc.HP = 100
		}
		deleteBuildJob(bldg, model.BuildConstruct)
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "build_complete",
			fmt.Sprintf("Completed %s (%s).", bldg.Name, bldg.ID),
			map[string]any{"building": bldg.ID.Code(), "type": spec.name})
		return true, true
	}

	if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "build_progress",
			fmt.Sprintf("Worked on %s (%d/%d effort).", bldg.Name, job.EffortGiven, job.EffortRequired),
			map[string]any{"building": bldg.ID.Code(), "effort": job.EffortGiven, "required": job.EffortRequired})
		return true, true
	}
	return false, true
}

func startCastleUpgrade(ctx *Context, bt model.BuildType) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	castle, ok := w.Get(where)
	if !ok || castle.Subkind != model.SubCastle || castle.Subloc == nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "upgrade_error", "Must be inside a completed castle.", nil)
		return 0, false
	}
	if castle.Subloc.Damage > 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "upgrade_error", "Cannot upgrade a damaged castle.", nil)
		return 0, false
	}
	if bt == model.BuildMoat && castle.Subloc.Moat {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "upgrade_error", "Castle already has a moat.", nil)
		return 0, false
	}
	if w.HasItem(ctx.Who, ItemWorker) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "upgrade_error", "Need at least 1 worker.", nil)
		return 0, false
	}

	days := -1
	if len(ctx.Args) >= 1 {
		if d, err := strconv.Atoi(ctx.Args[0]); err == nil && d > 0 {
			days = d
		}
	}

	if getBuildJob(castle, bt) == nil {
		var effortReq, stoneReq int
		switch bt {
		case model.BuildFortify:
			def := max(1, castle.Subloc.Defense)
			effortReq = def * 500
			stoneReq = max(1, def/5)
		case model.BuildStrengthen:
			hp := max(100, castle.Subloc.HP)
			effortReq = hp * 500
			stoneReq = max(1, hp/5)
		case model.BuildMoat:
			effortReq = moatEffortRequired
			stoneReq = moatStonePerInstall
		}
		if w.HasItem(ctx.Who, ItemStone) < stoneReq {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "upgrade_missing_stone",
				fmt.Sprintf("Requires %d stone to begin %s.", stoneReq, bt), nil)
			return 0, false
		}
		w.SubItem(ctx.Who, ItemStone, stoneReq)
		castle.Subloc.Builds = append(castle.Subloc.Builds, model.BuildJob{
			Type:           bt,
			BuildMaterials: 1,
			EffortRequired: effortReq,
			EffortGiven:    0,
		})
	}

	ctx.Cmd.Target = where
	ctx.Cmd.Data = map[string]int{"build_type": int(bt)}
	return days, true
}

func finishCastleUpgrade(ctx *Context, bt model.BuildType) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	castle, ok := w.Get(where)
	if !ok || castle.Subkind != model.SubCastle || castle.Subloc == nil || castle.Subloc.Damage > 0 {
		return true, false
	}
	workers := w.HasItem(ctx.Who, ItemWorker)
	if workers < 1 {
		return true, false
	}
	job := getBuildJob(castle, bt)
	if job == nil {
		return true, true
	}

	var stonePerInstall int
	switch bt {
	case model.BuildFortify:
		stonePerInstall = max(1, castle.Subloc.Defense/5)
	case model.BuildStrengthen:
		stonePerInstall = max(1, max(100, castle.Subloc.HP)/5)
	case model.BuildMoat:
		stonePerInstall = moatStonePerInstall
	}

	step := workers * 100
	fifth := ((job.EffortGiven + step) * 5) / job.EffortRequired
	if fifth > 5 {
		fifth = 5
	}
	for job.BuildMaterials < fifth && job.BuildMaterials < 5 {
		if w.HasItem(ctx.Who, ItemStone) < stonePerInstall {
			ctx.Engine.emit(ctx.Who, model.EventGeneral, "upgrade_paused",
				fmt.Sprintf("Need %d more stone to continue %s.", stonePerInstall, bt), nil)
			return true, false
		}
		w.SubItem(ctx.Who, ItemStone, stonePerInstall)
		job.BuildMaterials++
	}

	job.EffortGiven += step
	if job.EffortGiven >= job.EffortRequired {
		deleteBuildJob(castle, bt)
		switch bt {
		case model.BuildFortify:
			castle.Subloc.Defense++
			ctx.Engine.emit(ctx.Who, model.EventGeneral, "fortify_complete",
				fmt.Sprintf("Fortification of %s complete (defense %d).", castle.Name, castle.Subloc.Defense),
				map[string]any{"building": castle.ID.Code(), "defense": castle.Subloc.Defense})
		case model.BuildStrengthen:
			castle.Subloc.HP += 5
			ctx.Engine.emit(ctx.Who, model.EventGeneral, "strengthen_complete",
				fmt.Sprintf("Strengthened walls of %s (HP %d).", castle.Name, castle.Subloc.HP),
				map[string]any{"building": castle.ID.Code(), "hp": castle.Subloc.HP})
		case model.BuildMoat:
			castle.Subloc.Moat = true
			ctx.Engine.emit(ctx.Who, model.EventGeneral, "moat_complete",
				fmt.Sprintf("Completed moat around %s.", castle.Name),
				map[string]any{"building": castle.ID.Code()})
		}
		return true, true
	}
	if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		return true, true
	}
	return false, true
}

func cmdFortifyStart(ctx *Context) (int, bool)   { return startCastleUpgrade(ctx, model.BuildFortify) }
func cmdFortifyFinish(ctx *Context) (bool, bool) { return finishCastleUpgrade(ctx, model.BuildFortify) }
func cmdStrengthenStart(ctx *Context) (int, bool) {
	return startCastleUpgrade(ctx, model.BuildStrengthen)
}
func cmdStrengthenFinish(ctx *Context) (bool, bool) {
	return finishCastleUpgrade(ctx, model.BuildStrengthen)
}
func cmdMoatStart(ctx *Context) (int, bool)   { return startCastleUpgrade(ctx, model.BuildMoat) }
func cmdMoatFinish(ctx *Context) (bool, bool) { return finishCastleUpgrade(ctx, model.BuildMoat) }

// cmdRepairStart implements REPAIR [days] (olympia/build.c:v_repair).
func cmdRepairStart(ctx *Context) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	structEnt, ok := w.Get(where)
	if !ok || (w.LocDepth(where) != model.DepthBuild && !w.IsShip(where)) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "repair_error", "Must be inside a repairable structure or ship.", nil)
		return 0, false
	}
	if structEnt.Subloc == nil || structEnt.Subloc.Damage <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "repair_error", "Structure is not damaged.", nil)
		return 0, false
	}
	if w.HasItem(ctx.Who, ItemWorker) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "repair_error", "Need at least 1 worker to repair.", nil)
		return 0, false
	}
	if w.IsShip(where) && structEnt.Subkind != model.SubRaft {
		if w.HasItem(ctx.Who, ItemGlue) < 1 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "repair_error", "Ship repair requires 1 glue.", nil)
			return 0, false
		}
		w.SubItem(ctx.Who, ItemGlue, 1)
	}

	days := -1
	if len(ctx.Args) >= 1 {
		if d, err := strconv.Atoi(ctx.Args[0]); err == nil && d > 0 {
			days = d
		}
	}
	ctx.Cmd.Target = where
	ctx.Cmd.Data = map[string]int{"rem": 0, "repaired": 0}
	return days, true
}

func cmdRepairFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	structEnt, ok := w.Get(where)
	if !ok || structEnt.Subloc == nil {
		return true, false
	}
	if structEnt.Subloc.Damage <= 0 {
		return true, true
	}
	workers := w.HasItem(ctx.Who, ItemWorker)
	if workers < 1 {
		return true, false
	}

	perPoint := repairPointsFor(structEnt.Subkind)
	total := workers + ctx.Cmd.Data["rem"]
	pts := total / perPoint
	ctx.Cmd.Data["rem"] = total % perPoint

	if pts > structEnt.Subloc.Damage {
		pts = structEnt.Subloc.Damage
	}
	structEnt.Subloc.Damage -= pts
	ctx.Cmd.Data["repaired"] += pts

	if structEnt.Subloc.Damage <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "repair_complete",
			fmt.Sprintf("Repaired %d damage to %s (now fully repaired).", ctx.Cmd.Data["repaired"], structEnt.Name),
			map[string]any{"target": where.Code(), "repaired": ctx.Cmd.Data["repaired"]})
		return true, true
	}
	if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "repair_progress",
			fmt.Sprintf("Repaired %d damage to %s (%d%% damage remaining).", ctx.Cmd.Data["repaired"], structEnt.Name, structEnt.Subloc.Damage),
			map[string]any{"target": where.Code(), "repaired": ctx.Cmd.Data["repaired"], "damage": structEnt.Subloc.Damage})
		return true, true
	}
	return false, true
}

// cmdRazeStart implements RAZE [target] [days] for owned or unoccupied structures
// (olympia/build.c:v_raze; combat siege/raze deferred to Phase 5).
func cmdRazeStart(ctx *Context) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	targetID := where
	days := -1

	if len(ctx.Args) >= 1 {
		if tid, err := id.ParseBracketed(ctx.Args[0]); err == nil {
			if _, ok := w.Get(tid); ok {
				targetID = tid
				if len(ctx.Args) >= 2 {
					if d, err := strconv.Atoi(ctx.Args[1]); err == nil && d > 0 {
						days = d
					}
				}
			} else if d, err := strconv.Atoi(ctx.Args[0]); err == nil && d > 0 {
				days = d
			}
		} else if d, err := strconv.Atoi(ctx.Args[0]); err == nil && d > 0 {
			days = d
		}
	}

	target, ok := w.Get(targetID)
	if !ok || (w.LocDepth(targetID) != model.DepthBuild && !w.IsShip(targetID)) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "raze_error", "You can only raze buildings or ships.", nil)
		return 0, false
	}

	if where == targetID {
		if w.BuildingOwner(targetID) != ctx.Who {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "raze_error", "Must be the owner of a structure to raze it from inside.", nil)
			return 0, false
		}
	} else if w.Subloc(targetID) == where {
		if len(w.AllCharHere(targetID)) > 0 {
			owner := w.BuildingOwner(targetID)
			if owner != id.Zero && w.Player(ctx.Who) != id.Zero && w.Player(ctx.Who) == w.Player(owner) {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "raze_error", "Cannot raze a structure occupied by your own faction from outside.", nil)
				return 0, false
			}
			if ctx.Engine.AttackTarget == nil {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "raze_error", "Cannot raze an occupied structure from outside.", nil)
				return 0, false
			}
			if w.StackLeader(ctx.Who) != ctx.Who {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "raze_error", "Only the stack leader may assault an occupied structure to raze it.", nil)
				return 0, false
			}
			if !ctx.Engine.AttackTarget(ctx.Who, targetID, true) {
				ctx.Engine.emit(ctx.Who, model.EventCombat, "raze_repelled",
					fmt.Sprintf("Assault on %s failed; cannot raze structure.", target.Name),
					map[string]any{"target": targetID.Code()})
				return 0, false
			}
		}
	} else {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "raze_error", "Must be inside or adjacent to a structure to raze it.", nil)
		return 0, false
	}

	if target.Subloc == nil {
		target.Subloc = &model.Sublocation{HP: 100}
	}
	ctx.Cmd.Target = targetID
	ctx.Cmd.Data = map[string]int{"rem": 0}
	return days, true
}

func cmdRazeFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	targetID := ctx.Cmd.Target
	target, ok := w.Get(targetID)
	if !ok || target.Subloc == nil {
		return true, false
	}

	perPoint := repairPointsFor(target.Subkind)
	men := w.CountManItems(ctx.Who) + 1
	total := men + ctx.Cmd.Data["rem"]
	pts := total / perPoint
	ctx.Cmd.Data["rem"] = total % perPoint

	target.Subloc.Damage += pts
	if target.Subloc.Damage >= 100 {
		target.Subloc.Damage = 100
		name := target.Name
		ctx.Engine.destroyStructure(targetID)
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "raze_complete",
			fmt.Sprintf("Razed %s (%s) to the ground.", name, targetID),
			map[string]any{"target": targetID.Code()})
		return true, true
	}

	if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "raze_progress",
			fmt.Sprintf("Damaged %s (%d%% damage).", target.Name, target.Subloc.Damage),
			map[string]any{"target": targetID.Code(), "damage": target.Subloc.Damage})
		return true, true
	}
	return false, true
}

// DestroyStructure removes a structure entity, evacuating occupants and
// loose items to its parent location and cleaning up mine links.
func (e *Engine) DestroyStructure(targetID id.EntityID) {
	e.destroyStructure(targetID)
}

func (e *Engine) destroyStructure(targetID id.EntityID) {
	w := e.World
	target, ok := w.Get(targetID)
	if !ok {
		return
	}
	parent := target.Where

	// Move any occupants and sub-structures out to parent.
	for _, childID := range slices.Clone(target.Here) {
		if parent != id.Zero {
			_ = w.SetWhere(childID, parent)
			if child, ok := w.Get(childID); ok && child.Kind == model.KindChar {
				w.TouchLoc(childID)
			}
		} else {
			_ = w.SetWhere(childID, id.Zero)
		}
	}
	// Move loose items out to parent.
	for _, entry := range slices.Clone(target.Items) {
		if entry.Qty > 0 {
			taken := w.SubItem(targetID, entry.Item, entry.Qty)
			if parent != id.Zero {
				_ = w.AddItem(parent, entry.Item, taken)
			}
		}
	}
	// Clean up any Up/Down links (e.g. mine shafts).
	if target.Loc != nil {
		if target.Loc.Down != id.Zero {
			e.CollapseMine(target.Loc.Down)
		}
		if target.Loc.Up != id.Zero {
			_ = w.SetExit(target.Loc.Up, model.DirDown, id.Zero)
		}
		target.Loc.Up = id.Zero
		target.Loc.Down = id.Zero
	}
	_ = w.SetWhere(targetID, id.Zero)
	_ = w.Remove(targetID)
}

func (e *Engine) monthlyBuildingUpkeep() {
	w := e.World

	// 1. Inn income (olympia/day.c:inn_income).
	for _, inn := range w.BySubkind(model.SubInn) {
		owner := w.BuildingOwner(inn.ID)
		if owner == id.Zero {
			continue
		}
		base, _ := w.System.RNG.Range(50, 75)
		provID := w.Province(inn.ID)
		if prov, ok := w.Get(provID); ok && prov.Subloc != nil && prov.Subloc.Loot > 0 {
			base /= 2
		}
		// An Increased Income artifact for inns raises the take
		// (olympia/day.c:inn_income).
		if _, pct := w.BestArtifact(owner, model.ArtIncome, int(model.SubInn)); pct > 0 {
			base += base * pct / 100
		}
		if base > 0 {
			_ = w.AddItem(owner, ItemGold, base)
			e.emit(owner, model.EventGeneral, "inn_income",
				fmt.Sprintf("%s yielded %d gold in income.", inn.Name, base),
				map[string]any{"inn": inn.ID.Code(), "gold": base})
		}
	}

	// 2. Temple income (olympia/day.c:temple_income). Only a priest of the
	// temple's god collects offerings.
	for _, temple := range w.BySubkind(model.SubTemple) {
		owner := w.BuildingOwner(temple.ID)
		if owner == id.Zero {
			continue
		}
		religion := w.TempleReligion(temple.ID)
		if religion == id.Zero || w.PriestOf(owner) != religion {
			e.emit(owner, model.EventGeneral, "temple_income_refused",
				fmt.Sprintf("Only a priest of the %s may collect offerings in %s.", w.SkillName(religion), temple.Name),
				map[string]any{"temple": temple.ID.Code()})
			continue
		}
		provID := w.Province(temple.ID)
		// INTENT: olympia/day.c:temple_income looks for a magician or undead
		// only among the characters inside the temple, where antipathy and
		// the entry rule keep them out anyway; doc/r.texi "Temples" says a
		// magician anywhere in the province stops the offerings.
		if w.System.MPAntipathy && slices.ContainsFunc(w.AllCharsIn(provID), w.ContainsMUUndead) {
			e.emit(owner, model.EventGeneral, "temple_income_fear", "No peasants make offerings this month.",
				map[string]any{"temple": temple.ID.Code()})
			continue
		}
		peasants := 0
		if provID != id.Zero {
			peasants = w.HasItem(provID, ItemPeasant)
		}
		income := min(100, peasants/10)
		// An Increased Income artifact for temples raises the offerings
		// above the 100-gold cap (olympia/day.c:temple_income, doc/r.texi
		// "Temples").
		if _, pct := w.BestArtifact(owner, model.ArtIncome, int(model.SubTemple)); pct > 0 {
			income += income * pct / 100
		}
		if income > 0 {
			_ = w.AddItem(owner, ItemGold, income)
			e.emit(owner, model.EventGeneral, "temple_income",
				fmt.Sprintf("%s collected offerings of %d gold.", temple.Name, income),
				map[string]any{"temple": temple.ID.Code(), "gold": income})
		}
	}

	// 3. Structural decay of unattended damaged buildings & collapsed mines.
	for _, loc := range w.ByKind(model.KindLoc) {
		if loc.Subkind == model.SubMineCollapsed {
			if loc.Misc == nil {
				loc.Misc = &model.Misc{}
			}
			if loc.Misc.MineDelay > 0 {
				loc.Misc.MineDelay--
			}
			if loc.Misc.MineDelay <= 0 {
				e.destroyStructure(loc.ID)
			}
			continue
		}
		if w.LocDepth(loc.ID) == model.DepthBuild && loc.Subloc != nil && loc.Subloc.Damage > 0 && len(w.AllCharHere(loc.ID)) == 0 {
			loc.Subloc.Damage += 5
			if loc.Subloc.Damage >= 100 {
				if e.BuildingCollapses != nil {
					e.BuildingCollapses(loc.ID)
				} else {
					e.destroyStructure(loc.ID)
				}
			}
		}
	}
}
