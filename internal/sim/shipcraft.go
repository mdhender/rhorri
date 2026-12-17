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

// Shipcraft skill IDs and design constants (olympia/shipcraft.c, olympia/oly.h).
const (
	SkillBuildHull   id.EntityID = 1002
	SkillAddSails    id.EntityID = 1005
	SkillAddPorts    id.EntityID = 1006
	SkillAddKeel     id.EntityID = 1090
	SkillAddFort     id.EntityID = 1091
	SkillRemoveKeel  id.EntityID = 1092
	SkillRemoveFort  id.EntityID = 1093
	SkillAddRam      id.EntityID = 1095
	SkillRemoveSails id.EntityID = 1096
	SkillRemovePorts id.EntityID = 1097
	SkillRemoveRam   id.EntityID = 1098

	HullBaseCapacity = 2500
	SailsPerHull     = 2
	KeelsPerHull     = 1
	PortsPerHull     = 2
	MaxShipHulls     = 20

	SailWeight     = 200
	KeelWeight     = 500
	FortWeight     = 500
	PortWeight     = 100
	RamWeight      = 500
	ShipFortsBonus = 20
)

func (e *Engine) registerShipcraftSubsystem() {
	e.Register(CommandSpec{Name: "add-sails", Priority: 1, Start: cmdShipModStart("add-sails"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "remove-sails", Priority: 1, Start: cmdShipModStart("remove-sails"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "add-keel", Priority: 1, Start: cmdShipModStart("add-keel"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "remove-keel", Priority: 1, Start: cmdShipModStart("remove-keel"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "add-ports", Priority: 1, Start: cmdShipModStart("add-ports"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "remove-ports", Priority: 1, Start: cmdShipModStart("remove-ports"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "add-fort", Priority: 1, Start: cmdShipModStart("add-fort"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "remove-fort", Priority: 1, Start: cmdShipModStart("remove-fort"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "add-ram", Priority: 1, Start: cmdShipModStart("add-ram"), Finish: cmdShipModFinish})
	e.Register(CommandSpec{Name: "remove-ram", Priority: 1, Start: cmdShipModStart("remove-ram"), Finish: cmdShipModFinish})
}

// ShipCapacity returns the available cargo/passenger weight capacity of ship
// (olympia/shipcraft.c:ship_cap).
func ShipCapacity(ship *model.Entity) int {
	if ship == nil || ship.Kind != model.KindShip {
		return 0
	}
	switch ship.Subkind {
	case model.SubGalley, model.SubGalleyNotDone:
		return 5000
	case model.SubRoundship, model.SubRoundshipNotDone, model.SubGhostShip:
		return 25000
	case model.SubRaft, model.SubRaftNotDone:
		return 450
	case model.SubShip, model.SubShipNotDone:
		if ship.Subloc == nil || ship.Subloc.Ship == nil {
			return HullBaseCapacity
		}
		s := ship.Subloc.Ship
		capVal := s.Hulls*HullBaseCapacity -
			s.Sails*SailWeight -
			s.Keels*KeelWeight -
			s.Forts*FortWeight -
			s.Ports*PortWeight
		if s.GalleyRam {
			capVal -= RamWeight
		}
		if capVal < 0 {
			return 0
		}
		return capVal
	default:
		return 0
	}
}

// ShipWeight returns the total carried weight aboard shipID (all characters,
// items, and loose cargo).
func ShipWeight(w *world.World, shipID id.EntityID) int {
	total := 0
	for _, cid := range w.AllCharHere(shipID) {
		total += w.UnitWeights(cid).TotalWeight
	}
	if ship, ok := w.Get(shipID); ok {
		for _, entry := range ship.Items {
			if it := w.ItemDef(entry.Item); it != nil && entry.Qty > 0 {
				total += it.Weight * entry.Qty
			}
		}
	}
	return total
}

type shipBuildSpec struct {
	name       string
	skill1     id.EntityID
	skill2     id.EntityID
	unfinished model.Subkind
	finished   model.Subkind
	minWorkers int
	effort     int // per hull (for custom ship) or total (for legacy)
	reqItem    id.EntityID
	reqQty     int // per 1/5th installment (per hull for custom ship)
	custom     bool
}

func findShipBuildSpec(kindArg string) *shipBuildSpec {
	switch strings.ToLower(kindArg) {
	case "ship", "hull":
		return &shipBuildSpec{
			name: "ship", skill1: SkillBuildHull, skill2: SkillShipcraft,
			unfinished: model.SubShipNotDone, finished: model.SubShip,
			minWorkers: 3, effort: 1000, reqItem: ItemWood, reqQty: 2, custom: true,
		}
	case "galley":
		return &shipBuildSpec{
			name: "galley", skill1: SkillShipcraft,
			unfinished: model.SubGalleyNotDone, finished: model.SubGalley,
			minWorkers: 3, effort: 2500, reqItem: ItemWood, reqQty: 10,
		}
	case "roundship":
		return &shipBuildSpec{
			name: "roundship", skill1: SkillShipcraft,
			unfinished: model.SubRoundshipNotDone, finished: model.SubRoundship,
			minWorkers: 3, effort: 5000, reqItem: ItemWood, reqQty: 20,
		}
	case "raft":
		return &shipBuildSpec{
			name:       "raft",
			unfinished: model.SubRaftNotDone, finished: model.SubRaft,
			minWorkers: 0, effort: 450, reqItem: ItemFlotsam, reqQty: 5,
		}
	default:
		return nil
	}
}

func shipBuildLocOK(w *world.World, where id.EntityID) bool {
	if w.IsPortCity(where) {
		return true
	}
	loc, ok := w.Get(where)
	if !ok {
		return false
	}
	if world.LocDepthOf(loc.Kind, loc.Subkind) == model.DepthProvince && loc.Subkind != model.SubOcean {
		return hasOceanAccess(w, where)
	}
	return false
}

// cmdBuildShipStart handles BUILD <ship|hull|galley|roundship|raft> [name] [hulls] [days].
func cmdBuildShipStart(ctx *Context) (int, bool) {
	w := ctx.World
	spec := findShipBuildSpec(ctx.Args[0])
	if spec == nil {
		return 0, false
	}

	if spec.skill1 != id.Zero {
		has1 := w.HasSkill(ctx.Who, spec.skill1) == model.SkillKnown
		has2 := spec.skill2 != id.Zero && w.HasSkill(ctx.Who, spec.skill2) == model.SkillKnown
		if !has1 && !has2 {
			ctx.Engine.emit(ctx.Who, model.EventSkill, "ship_missing_skill",
				fmt.Sprintf("Building a %s requires %s.", spec.name, w.SkillName(spec.skill1)), nil)
			return 0, false
		}
	}

	workers := w.HasItem(ctx.Who, ItemWorker)
	if workers < spec.minWorkers {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_missing_workers",
			fmt.Sprintf("Need at least %d workers to build a %s.", spec.minWorkers, spec.name), nil)
		return 0, false
	}

	where := w.Subloc(ctx.Who)
	loc, ok := w.Get(where)
	if !ok {
		return 0, false
	}

	// Resuming an unfinished ship we are already aboard.
	if loc.Kind == model.KindShip && loc.Subkind == spec.unfinished {
		days := -1
		if len(ctx.Args) >= 2 {
			if d, err := strconv.Atoi(ctx.Args[1]); err == nil && d > 0 {
				days = d
			}
		}
		ctx.Cmd.Target = loc.ID
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "ship_build_resume",
			fmt.Sprintf("Resuming construction of %s (%s).", loc.Name, loc.ID),
			map[string]any{"ship": loc.ID.Code()})
		return days, true
	}

	if !shipBuildLocOK(w, where) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_error",
			"Ships may only be built in port cities or coastal provinces.", nil)
		return 0, false
	}

	name := "New " + spec.name
	hulls := 1
	days := -1
	rest := ctx.Args[1:]
	if len(rest) >= 1 {
		if n, err := strconv.Atoi(rest[0]); err == nil && n > 0 {
			if spec.custom {
				hulls = n
			} else {
				days = n
			}
		} else {
			name = rest[0]
			rest = rest[1:]
			if len(rest) >= 1 {
				if n, err := strconv.Atoi(rest[0]); err == nil && n > 0 {
					if spec.custom {
						hulls = n
					} else {
						days = n
					}
				}
			}
			if spec.custom && len(rest) >= 2 {
				if d, err := strconv.Atoi(rest[1]); err == nil && d > 0 {
					days = d
				}
			}
		}
	}

	if spec.custom {
		if hulls < 1 || hulls > MaxShipHulls {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_error",
				fmt.Sprintf("Hull count must be between 1 and %d.", MaxShipHulls), nil)
			return 0, false
		}
	} else {
		hulls = 1
	}

	reqItem := spec.reqItem
	reqQty := spec.reqQty * hulls
	// Rafts may use flotsam or wood if flotsam is absent.
	if spec.finished == model.SubRaft && w.HasItem(ctx.Who, ItemFlotsam) < reqQty && w.HasItem(ctx.Who, ItemWood) >= reqQty {
		reqItem = ItemWood
	}
	if reqItem != id.Zero && w.HasItem(ctx.Who, reqItem) < reqQty {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_missing_materials",
			fmt.Sprintf("Need %d %s to start building %s.", reqQty, ctx.Engine.itemName(reqItem), spec.name), nil)
		return 0, false
	}
	if reqItem != id.Zero && reqQty > 0 {
		w.SubItem(ctx.Who, reqItem, reqQty)
	}

	ship, err := w.Alloc(model.KindShip, spec.unfinished, true)
	if err != nil {
		return 0, false
	}
	ship.Name = name
	ship.Subloc = &model.Sublocation{
		HP: 100,
		Builds: []model.BuildJob{
			{
				Type:           model.BuildConstruct,
				BuildMaterials: 1,
				EffortRequired: spec.effort * hulls,
				EffortGiven:    0,
			},
		},
	}
	if spec.custom {
		ship.Subloc.Ship = &model.Ship{Hulls: hulls}
	}

	if err := w.SetWhere(ship.ID, where); err != nil {
		_ = w.Remove(ship.ID)
		return 0, false
	}
	_ = w.SetWhere(ctx.Who, ship.ID)
	w.TouchLoc(ctx.Who)

	ctx.Cmd.Target = ship.ID
	ctx.Cmd.Data = map[string]int{"req_item": int(reqItem), "req_qty": reqQty}
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "ship_build_start",
		fmt.Sprintf("Began building %s (%s).", ship.Name, ship.ID),
		map[string]any{"ship": ship.ID.Code(), "type": spec.name, "hulls": hulls})
	return days, true
}

func cmdBuildShipFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	shipID := ctx.Cmd.Target
	ship, ok := w.Get(shipID)
	if !ok || ship.Kind != model.KindShip || ship.Subloc == nil {
		return true, false
	}

	var finishedSub model.Subkind
	var minWorkers int
	var reqItem id.EntityID
	var reqQty int
	switch ship.Subkind {
	case model.SubShipNotDone:
		finishedSub = model.SubShip
		minWorkers = 1
		hulls := 1
		if ship.Subloc.Ship != nil && ship.Subloc.Ship.Hulls > 0 {
			hulls = ship.Subloc.Ship.Hulls
		}
		reqItem = ItemWood
		reqQty = 2 * hulls
	case model.SubGalleyNotDone:
		finishedSub = model.SubGalley
		minWorkers = 1
		reqItem = ItemWood
		reqQty = 10
	case model.SubRoundshipNotDone:
		finishedSub = model.SubRoundship
		minWorkers = 1
		reqItem = ItemWood
		reqQty = 20
	case model.SubRaftNotDone:
		finishedSub = model.SubRaft
		minWorkers = 0
		reqItem = ItemFlotsam
		reqQty = 5
	default:
		return true, true
	}

	if ctx.Cmd.Data != nil && ctx.Cmd.Data["req_item"] > 0 {
		reqItem = id.EntityID(ctx.Cmd.Data["req_item"])
	}

	workers := w.HasItem(ctx.Who, ItemWorker)
	if minWorkers == 0 && workers == 0 {
		workers = 1 // noble builds raft solo
	}
	if workers < minWorkers {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "ship_build_paused",
			fmt.Sprintf("No workers remaining; construction of %s halted.", ship.Name), nil)
		return true, false
	}

	job := getBuildJob(ship, model.BuildConstruct)
	if job == nil {
		return true, true
	}

	step := workers * 100
	fifth := ((job.EffortGiven + step) * 5) / job.EffortRequired
	if fifth > 5 {
		fifth = 5
	}
	for job.BuildMaterials < fifth && job.BuildMaterials < 5 {
		useItem := reqItem
		if finishedSub == model.SubRaft && w.HasItem(ctx.Who, ItemFlotsam) < reqQty && w.HasItem(ctx.Who, ItemWood) >= reqQty {
			useItem = ItemWood
		}
		if useItem != id.Zero && w.HasItem(ctx.Who, useItem) < reqQty {
			ctx.Engine.emit(ctx.Who, model.EventGeneral, "ship_build_paused",
				fmt.Sprintf("Need %d more %s to continue %s.", reqQty, ctx.Engine.itemName(useItem), ship.Name), nil)
			return true, false
		}
		if useItem != id.Zero && reqQty > 0 {
			w.SubItem(ctx.Who, useItem, reqQty)
		}
		job.BuildMaterials++
	}

	job.EffortGiven += step
	if job.EffortGiven >= job.EffortRequired {
		ship.Subkind = finishedSub
		ship.Subloc.Defense = fortDefaultDefense(finishedSub)
		deleteBuildJob(ship, model.BuildConstruct)
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "ship_build_complete",
			fmt.Sprintf("Completed %s (%s).", ship.Name, ship.ID),
			map[string]any{"ship": ship.ID.Code(), "subkind": finishedSub.String()})
		return true, true
	}
	if ctx.Cmd.Wait > 0 && ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		return true, true
	}
	return false, true
}

type shipModSpec struct {
	name       string
	skill      id.EntityID
	days       int
	minWorkers int
	inputs     []makeInput
	weight     int
	remove     bool
}

var shipModSpecs = map[string]shipModSpec{
	"add-sails":    {name: "add-sails", skill: SkillAddSails, days: 3, minWorkers: 3, inputs: []makeInput{{ItemWood, 2}, {ItemGold, 50}}, weight: SailWeight},
	"remove-sails": {name: "remove-sails", skill: SkillRemoveSails, days: 3, minWorkers: 1, remove: true},
	"add-ports":    {name: "add-ports", skill: SkillAddPorts, days: 3, minWorkers: 3, inputs: []makeInput{{ItemWood, 2}}, weight: PortWeight},
	"remove-ports": {name: "remove-ports", skill: SkillRemovePorts, days: 3, minWorkers: 1, remove: true},
	"add-keel":     {name: "add-keel", skill: SkillAddKeel, days: 5, minWorkers: 3, inputs: []makeInput{{ItemWood, 5}, {ItemIron, 2}}, weight: KeelWeight},
	"remove-keel":  {name: "remove-keel", skill: SkillRemoveKeel, days: 5, minWorkers: 1, remove: true},
	"add-fort":     {name: "add-fort", skill: SkillAddFort, days: 7, minWorkers: 3, inputs: []makeInput{{ItemWood, 5}, {ItemStone, 5}}, weight: FortWeight},
	"remove-fort":  {name: "remove-fort", skill: SkillRemoveFort, days: 7, minWorkers: 1, remove: true},
	"add-ram":      {name: "add-ram", skill: SkillAddRam, days: 10, minWorkers: 3, inputs: []makeInput{{ItemIron, 5}, {ItemGold, 100}}, weight: RamWeight},
	"remove-ram":   {name: "remove-ram", skill: SkillRemoveRam, days: 7, minWorkers: 1, remove: true},
}

func cmdShipModStart(op string) func(*Context) (int, bool) {
	return func(ctx *Context) (int, bool) {
		w := ctx.World
		spec, ok := shipModSpecs[op]
		if !ok {
			return 0, false
		}
		if w.HasSkill(ctx.Who, spec.skill) != model.SkillKnown && w.HasSkill(ctx.Who, SkillShipcraft) != model.SkillKnown {
			ctx.Engine.emit(ctx.Who, model.EventSkill, "ship_mod_missing_skill",
				fmt.Sprintf("Requires %s.", w.SkillName(spec.skill)), nil)
			return 0, false
		}
		if w.HasItem(ctx.Who, ItemWorker) < spec.minWorkers {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_missing_workers",
				fmt.Sprintf("Requires at least %d workers.", spec.minWorkers), nil)
			return 0, false
		}

		shipID := w.Subloc(ctx.Who)
		ship, ok := w.Get(shipID)
		if !ok || ship.Kind != model.KindShip || ship.Subkind != model.SubShip || ship.Subloc == nil || ship.Subloc.Ship == nil {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error",
				"Must be aboard a completed custom ship.", nil)
			return 0, false
		}
		s := ship.Subloc.Ship

		// Validate slot/capacity/existence limits (olympia/shipcraft.c).
		// INTENT: olympia/shipcraft.c:739 omits `return FALSE` when a ship already
		// has a ram, and olympia/shipcraft.c:780-829 copy-pasted add_ram into
		// remove_ram. We enforce proper checks and toggle GalleyRam cleanly.
		switch op {
		case "add-sails":
			if s.Sails >= s.Hulls*SailsPerHull {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "No room for more sails on this ship.", nil)
				return 0, false
			}
		case "remove-sails":
			if s.Sails <= 0 {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "This ship has no sails to remove.", nil)
				return 0, false
			}
		case "add-ports":
			if s.Ports >= s.Hulls*PortsPerHull {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "No room for more rowing ports on this ship.", nil)
				return 0, false
			}
		case "remove-ports":
			if s.Ports <= 0 {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "This ship has no rowing ports to remove.", nil)
				return 0, false
			}
		case "add-keel":
			if s.Keels >= s.Hulls*KeelsPerHull {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "No room for more keels on this ship.", nil)
				return 0, false
			}
		case "remove-keel":
			if s.Keels <= 0 {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "This ship has no keels to remove.", nil)
				return 0, false
			}
		case "remove-fort":
			if s.Forts <= 0 {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "This ship has no fortifications to remove.", nil)
				return 0, false
			}
		case "add-ram":
			if s.GalleyRam {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "This ship already has a ram.", nil)
				return 0, false
			}
		case "remove-ram":
			if !s.GalleyRam {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error", "This ship has no ram to remove.", nil)
				return 0, false
			}
		}

		if !spec.remove && spec.weight > 0 && ShipCapacity(ship) < spec.weight {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_error",
				"Ship does not have enough capacity for this component.", nil)
			return 0, false
		}

		for _, inp := range spec.inputs {
			if w.HasItem(ctx.Who, inp.item) < inp.qty {
				ctx.Engine.emit(ctx.Who, model.EventOrder, "ship_mod_missing_materials",
					fmt.Sprintf("Requires %d %s.", inp.qty, ctx.Engine.itemName(inp.item)), nil)
				return 0, false
			}
		}

		ctx.Cmd.Target = shipID
		return spec.days, true
	}
}

func cmdShipModFinish(ctx *Context) (bool, bool) {
	w := ctx.World
	op := ctx.Cmd.Line
	spec, ok := shipModSpecs[op]
	if !ok {
		return true, false
	}
	shipID := w.Subloc(ctx.Who)
	ship, ok := w.Get(shipID)
	if !ok || ship.Kind != model.KindShip || ship.Subkind != model.SubShip || ship.Subloc == nil || ship.Subloc.Ship == nil {
		return true, false
	}
	for _, inp := range spec.inputs {
		if w.HasItem(ctx.Who, inp.item) < inp.qty {
			return true, false
		}
	}
	for _, inp := range spec.inputs {
		w.SubItem(ctx.Who, inp.item, inp.qty)
	}

	s := ship.Subloc.Ship
	switch op {
	case "add-sails":
		s.Sails++
	case "remove-sails":
		if s.Sails > 0 {
			s.Sails--
		}
	case "add-ports":
		s.Ports++
	case "remove-ports":
		if s.Ports > 0 {
			s.Ports--
		}
	case "add-keel":
		s.Keels++
	case "remove-keel":
		if s.Keels > 0 {
			s.Keels--
		}
	case "add-fort":
		s.Forts++
		ship.Subloc.Defense = int((float64(s.Forts)/float64(max(1, s.Hulls)))*ShipFortsBonus + 0.5)
	case "remove-fort":
		if s.Forts > 0 {
			s.Forts--
		}
		ship.Subloc.Defense = int((float64(s.Forts)/float64(max(1, s.Hulls)))*ShipFortsBonus + 0.5)
	case "add-ram":
		s.GalleyRam = true
	case "remove-ram":
		s.GalleyRam = false
	}

	ctx.Engine.emit(ctx.Who, model.EventGeneral, "ship_mod_complete",
		fmt.Sprintf("Completed %s on %s (%s).", op, ship.Name, ship.ID),
		map[string]any{"ship": ship.ID.Code(), "op": op})
	return true, true
}
