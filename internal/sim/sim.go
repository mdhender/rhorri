// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package sim implements the Olympia: TAG 30-day turn engine, action
// scheduler, basic orders, movement, and daily/monthly maintenance
// (olympia/day.c, input.c, basic.c, c1.c, c2.c, move.c).
package sim

import (
	"cmp"
	"fmt"
	"slices"

	"rhorri/internal/catalog"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/orders"
	"rhorri/internal/world"
)

// MonthDays is the number of simulated days in a single Olympia turn.
const MonthDays = 30

// Standard TAG item IDs (olympia/oly.h).
const (
	ItemGold    id.EntityID = 1
	ItemPeasant id.EntityID = 10
	ItemWorker  id.EntityID = 11
	ItemSoldier id.EntityID = 12
	ItemSailor  id.EntityID = 19
	ItemWood    id.EntityID = 77
	ItemStone   id.EntityID = 78
)

// Command execution states persisted in model.Command.State.
const (
	StateDone = model.CommandDone
	StateLoad = model.CommandLoad
	StateRun  = model.CommandRun
)

// Context is passed to every command handler during execution.
type Context struct {
	Engine *Engine
	World  *world.World
	Who    id.EntityID
	Cmd    *model.Command
	Args   []string
}

// CommandSpec registers a command's scheduling metadata and lifecycle hooks.
type CommandSpec struct {
	Name      string
	Priority  int  // 0 (highest) .. 4 (lowest)
	Poll      bool // call Finish every evening while running
	PlayerOK  bool // allowed on player entities during day 0
	Start     func(ctx *Context) (waitDays int, ok bool)
	Finish    func(ctx *Context) (done bool, ok bool)
	Interrupt func(ctx *Context)
}

// HookFunc is a turn-lifecycle callback registered on an Engine.
type HookFunc func(e *Engine)

// Engine executes turns against a World with an explicit command table and
// read-only Catalog.
type Engine struct {
	World    *world.World
	Catalog  *catalog.Catalog
	commands map[string]CommandSpec

	preMonthHooks   []HookFunc
	dailyStartHooks []HookFunc
	autoAttackHooks []HookFunc
	dailyEndHooks   []HookFunc
	postMonthHooks  []HookFunc
	effectTickers   map[model.EffectType]world.EffectTicker

	// Cross-package subsystem callbacks wired by external packages (e.g. internal/combat).
	AttackTarget      func(attacker, target id.EntityID, seizeSlot bool) bool
	MayRuleHere       func(who, where id.EntityID) bool
	KillChar          func(who, killer id.EntityID)
	RestoreDeadBody   func(owner, body id.EntityID) bool
	SinkShip          func(shipID id.EntityID)
	BuildingCollapses func(bldgID id.EntityID)
	// TrapAttack makes up to attacks attacks on who's stack, each killing a
	// man or wounding a noble with chance percent (olympia/combat.c:do_trap_attack).
	TrapAttack func(who id.EntityID, attacks, chance int)
	// QueueNPCOrders queues a new NPC unit's first AI orders, so code that
	// creates monsters can start them acting without importing internal/npc
	// (olympia/npc.c:do_npc_orders). It is nil until npc.Register runs.
	QueueNPCOrders func(who id.EntityID)
	// TaughtSpecific reports whether who has instruction in sk itself, from
	// a teacher, the place or a book (olympia/use.c:being_taught ==
	// TAUGHT_SPECIFIC). It is nil until skills.Register runs.
	TaughtSpecific func(who, sk id.EntityID) bool

	// flags holds the signals given with FLAG this turn.
	flags []raisedFlag

	mineCollapseDay int
	weatherDays     []int
}

// New creates a new simulation Engine bound to w and cat (if cat is nil, the
// embedded TAG catalog is loaded automatically).
func New(w *world.World, cat *catalog.Catalog) (*Engine, error) {
	if w == nil {
		return nil, fmt.Errorf("sim: nil world")
	}
	if cat == nil {
		var err error
		cat, err = catalog.Default()
		if err != nil {
			return nil, fmt.Errorf("sim: load catalog: %w", err)
		}
	}
	if w.Catalog == nil {
		w.Catalog = cat
	}
	e := &Engine{
		World:    w,
		Catalog:  cat,
		commands: make(map[string]CommandSpec),
	}
	e.registerCoreCommands()
	e.registerFormCommand()
	e.registerExploreCommand()
	e.registerLoyaltyCommands()
	e.registerTradeSubsystem()
	e.registerProduceSubsystem()
	e.registerMakeSubsystem()
	e.registerMiningSubsystem()
	e.registerBuildSubsystem()
	e.registerShipcraftSubsystem()
	e.registerStormSubsystem()
	e.registerPlanesSubsystem()
	return e, nil
}

// OnPreMonth registers a hook executed during preMonth before day 1.
func (e *Engine) OnPreMonth(fn HookFunc) {
	if fn != nil {
		e.preMonthHooks = append(e.preMonthHooks, fn)
	}
}

// OnDailyStart registers a hook executed at the start of each day (days 1..30)
// before commands start.
func (e *Engine) OnDailyStart(fn HookFunc) {
	if fn != nil {
		e.dailyStartHooks = append(e.dailyStartHooks, fn)
	}
}

// OnAutoAttack registers a hook executed at priority 3 during startPhase
// (after priorities 0..2 and before priority 4 wait orders).
func (e *Engine) OnAutoAttack(fn HookFunc) {
	if fn != nil {
		e.autoAttackHooks = append(e.autoAttackHooks, fn)
	}
}

// OnDailyEnd registers a hook executed at the end of each day during dailyEvents.
func (e *Engine) OnDailyEnd(fn HookFunc) {
	if fn != nil {
		e.dailyEndHooks = append(e.dailyEndHooks, fn)
	}
}

// OnPostMonth registers a hook executed during postMonth after day 30.
func (e *Engine) OnPostMonth(fn HookFunc) {
	if fn != nil {
		e.postMonthHooks = append(e.postMonthHooks, fn)
	}
}

// EffectTickFunc gives one timed effect type its own daily behavior, such as
// a golem crumbling when its effect runs out (olympia/effect.c:update_effects).
// It runs at the end of each day before the generic countdown, and its result
// tells the engine whether to count the effect down, keep it, or remove it.
type EffectTickFunc func(e *Engine, owner id.EntityID, ef *model.Effect) world.EffectTick

// OnEffectTick registers fn as the daily ticker for effects of type t,
// replacing any earlier ticker for that type.
func (e *Engine) OnEffectTick(t model.EffectType, fn EffectTickFunc) {
	if fn == nil {
		return
	}
	if e.effectTickers == nil {
		e.effectTickers = make(map[model.EffectType]world.EffectTicker)
	}
	e.effectTickers[t] = func(owner id.EntityID, ef *model.Effect) world.EffectTick {
		return fn(e, owner, ef)
	}
}

// Register adds or replaces a command specification in the engine.
func (e *Engine) Register(spec CommandSpec) {
	e.commands[spec.Name] = spec
}

// Command returns the registered specification for name, so subsystems can
// run an existing command on a unit's behalf (e.g. USE <skill> running MINE).
func (e *Engine) Command(name string) (CommandSpec, bool) {
	spec, ok := e.commands[name]
	return spec, ok
}

// RunTurn executes a complete 30-day Olympia turn on e.World (olympia/input.c:process_orders
// and olympia/day.c:pre_month, daily_events, post_month).
func (e *Engine) RunTurn() error {
	w := e.World
	firstEvent := len(w.Events)
	w.System.Clock.Turn++
	w.System.Clock.Day = 0
	w.System.PostHasRun = false
	e.flags = nil
	removeOldPosts(w)

	e.preMonth()
	e.processInterruptedUnits()
	e.initialCommandLoad()
	e.processPlayerOrders()

	for day := 1; day <= MonthDays; day++ {
		w.System.Clock.Day = day
		w.System.Clock.DaysSinceEpoch++

		for _, fn := range e.dailyStartHooks {
			fn(e)
		}
		e.startPhase()
		e.eveningPhase()
		e.clearSecondWaits()
		e.dailyEvents()
	}

	e.postMonth()
	setLocationMessageReaders(w, w.Events[firstEvent:])
	return nil
}

func (e *Engine) preMonth() {
	w := e.World
	for _, loc := range w.ByKind(model.KindLoc) {
		if loc.Loc != nil {
			loc.Loc.Recruited = 0
		}
	}
	for _, ch := range w.ByKind(model.KindChar) {
		if !w.IsPrisoner(ch.ID) {
			w.TouchLoc(ch.ID)
		}
	}
	for _, fn := range e.preMonthHooks {
		fn(e)
	}
}

func (e *Engine) processInterruptedUnits() {
	w := e.World
	for _, ch := range w.ByKind(model.KindChar) {
		pl := w.Player(ch.ID)
		if pl == id.Zero || !orders.HasStopOrder(w, pl, ch.ID) {
			continue
		}
		_, _ = orders.PopOrder(w, pl, ch.ID)
		if ch.Command != nil && ch.Command.State == StateRun {
			e.emit(ch.ID, model.EventOrder, "order_stop", "Interrupt current order.", nil)
			e.InterruptOrder(ch.ID)
		} else {
			e.emit(ch.ID, model.EventOrder, "order_stop_idle", "No order is currently executing.", nil)
		}
	}
}

// InterruptOrder cancels any currently running command on who (olympia/input.c:interrupt_order).
func (e *Engine) InterruptOrder(who id.EntityID) {
	ent, ok := e.World.Get(who)
	if !ok {
		return
	}
	if ent.Kind == model.KindChar && e.World.StackLeader(who) == who {
		e.restoreStackMoving(who)
	}
	if ent.Command == nil || ent.Command.State != StateRun {
		return
	}
	if spec, ok := e.commands[ent.Command.Line]; ok && spec.Interrupt != nil {
		spec.Interrupt(&Context{
			Engine: e,
			World:  e.World,
			Who:    who,
			Cmd:    ent.Command,
			Args:   ent.Command.Args,
		})
	}
	e.finishAndReset(ent, false)
	e.loadNextCommand(ent)
}

func (e *Engine) restoreStackMoving(leader id.EntityID) {
	for _, member := range e.World.StackMembers(leader) {
		if me, ok := e.World.Get(member); ok && me.Char != nil {
			me.Char.Moving = 0
		}
	}
}

func (e *Engine) initialCommandLoad() {
	w := e.World
	for _, ch := range w.ByKind(model.KindChar) {
		if ch.Command == nil || ch.Command.State == "" || ch.Command.State == StateDone {
			e.loadNextCommand(ch)
		}
	}
	for _, pl := range w.ByKind(model.KindPlayer) {
		if pl.Command == nil || pl.Command.State == "" || pl.Command.State == StateDone {
			e.loadNextCommand(pl)
		}
	}
}

func (e *Engine) loadNextCommand(ent *model.Entity) {
	pl := e.World.Player(ent.ID)
	if pl == id.Zero {
		return
	}
	prevStatus := 1
	if ent.Command != nil && ent.Command.Conditional == -1 {
		prevStatus = 0
	}

	for {
		raw, ok := orders.PopOrder(e.World, pl, ent.ID)
		if !ok {
			if ent.Command != nil {
				ent.Command.Clear()
			}
			return
		}
		po, parsed := orders.ParseLine(raw)
		if !parsed {
			continue
		}
		// INTENT: olympia/c2.c:parse_text_list reads MESSAGE and POST text
		// from the queue only when the order runs, so text left behind by a
		// refused, skipped or not-yet-run order is read as orders: a line
		// "stop" stops the unit next turn. #68 says text is never parsed as
		// orders, so the text block leaves the queue with its order here,
		// whatever happens to the order.
		var text []string
		textShort := false
		if n, ok := orders.TextBlockLines(po); ok {
			var full bool
			text, full = popTextBlock(e.World, ent.ID, n)
			textShort = !full
		}
		if po.Conditional && prevStatus == 0 {
			e.emit(ent.ID, model.EventOrder, "order_skipped", fmt.Sprintf("Skipped conditional order: %s", raw), nil)
			continue
		}
		spec, exists := e.commands[po.Command]
		if !exists {
			e.emit(ent.ID, model.EventOrder, "order_unknown", fmt.Sprintf("Unknown command %q.", po.Command), nil)
			prevStatus = 0
			continue
		}
		if ent.Kind == model.KindPlayer && !spec.PlayerOK {
			e.emit(ent.ID, model.EventOrder, "order_invalid_player", fmt.Sprintf("Command %q cannot be executed by a player entity.", po.Command), nil)
			prevStatus = 0
			continue
		}
		ent.Command = &model.Command{
			State:         StateLoad,
			Line:          po.Command,
			Args:          po.Args,
			Priority:      spec.Priority,
			Poll:          spec.Poll,
			DaysExecuting: 0,
			Wait:          0,
			Text:          text,
			TextShort:     textShort,
		}
		if po.Conditional {
			ent.Command.Conditional = 1
		}
		return
	}
}

// TransferOrders gives who's orders to the faction that now owns it, after a
// transfer away from oldPl (olympia/swear.c:set_lord): oldPl's queue and any
// order it loaded go, a running order is interrupted, and the new faction's
// first order loads (input.c:init_load_sup).
func (e *Engine) TransferOrders(who, oldPl id.EntityID) {
	orders.FlushUnitOrders(e.World, oldPl, who)
	ent, ok := e.World.Get(who)
	if !ok {
		return
	}
	if ent.Command != nil && ent.Command.State == StateLoad {
		ent.Command.Clear()
	}
	e.InterruptOrder(who)
	e.LoadOrders(who)
}

// LoadOrders readies an idle unit's next queued order, so a unit created
// mid-turn starts acting the next time orders start rather than next turn
// (olympia/input.c:init_load_sup).
func (e *Engine) LoadOrders(who id.EntityID) {
	ent, ok := e.World.Get(who)
	if ok && (ent.Command == nil || ent.Command.State == "" || ent.Command.State == StateDone) {
		e.loadNextCommand(ent)
	}
}

func (e *Engine) processPlayerOrders() {
	for _, pl := range e.World.ByKind(model.KindPlayer) {
		for pl.Command != nil && pl.Command.State == StateLoad {
			e.execStart(pl)
		}
	}
}

func (e *Engine) startPhase() {
	const (
		autoAttackPri = 3
		maxPri        = 5
	)
	autoAttackRan := false
	for {
		minPri := 99
		for _, ch := range e.World.ByKind(model.KindChar) {
			if e.isReadyToStart(ch) && ch.Command.Priority < minPri {
				minPri = ch.Command.Priority
			}
		}
		if !autoAttackRan && minPri > autoAttackPri {
			autoAttackRan = true
			if len(e.autoAttackHooks) > 0 {
				for _, fn := range e.autoAttackHooks {
					fn(e)
				}
				e.checkAllWaits()
				continue
			}
		}
		if minPri >= maxPri {
			return
		}

		// Snapshot ready units at minPri in ascending EntityID order.
		var ready []*model.Entity
		for _, ch := range e.World.ByKind(model.KindChar) {
			if e.isReadyToStart(ch) && ch.Command.Priority == minPri {
				ready = append(ready, ch)
			}
		}
		if len(ready) == 0 {
			return
		}

		for _, ch := range ready {
			if !e.isReadyToStart(ch) || ch.Command.Priority != minPri {
				continue
			}
			e.execStart(ch)
			e.checkAllWaits()
		}
	}
}

func (e *Engine) isReadyToStart(ch *model.Entity) bool {
	if ch.Kind != model.KindChar || ch.Char == nil || ch.Command == nil {
		return false
	}
	if ch.Command.State != StateLoad {
		return false
	}
	if ch.Char.Prisoner || ch.Char.Moving > 0 || ch.Command.SecondWait > 0 {
		return false
	}
	return true
}

func (e *Engine) execStart(ent *model.Entity) {
	cmd := ent.Command
	spec, ok := e.commands[cmd.Line]
	if !ok || spec.Start == nil {
		e.finishAndReset(ent, false)
		e.loadNextCommand(ent)
		return
	}

	ctx := &Context{
		Engine: e,
		World:  e.World,
		Who:    ent.ID,
		Cmd:    cmd,
		Args:   slices.Clone(cmd.Args),
	}

	e.reportUrchinSpies(ent)
	waitDays, succeeded := spec.Start(ctx)
	if !succeeded {
		e.finishAndReset(ent, false)
		e.loadNextCommand(ent)
		return
	}
	if waitDays == 0 {
		e.finishAndReset(ent, true)
		e.loadNextCommand(ent)
		return
	}

	cmd.State = StateRun
	cmd.Wait = waitDays
	cmd.DaysExecuting = 0
}

func (e *Engine) eveningPhase() {
	// Snapshot running chars by command priority, then ascending EntityID
	// (olympia/input.c:evening_phase sorts the run queue by priority, so a
	// teacher at priority 4 finishes after students at priority 3).
	var running []*model.Entity
	for _, ch := range e.World.ByKind(model.KindChar) {
		if ch.Command != nil && ch.Command.State == StateRun && ch.Command.SecondWait == 0 {
			running = append(running, ch)
		}
	}
	slices.SortStableFunc(running, func(a, b *model.Entity) int {
		return cmp.Compare(a.Command.Priority, b.Command.Priority)
	})

	for _, ch := range running {
		cmd := ch.Command
		if cmd == nil || cmd.State != StateRun || cmd.SecondWait > 0 {
			continue
		}
		if cmd.Line == "wait" {
			cmd.DaysExecuting++
			continue
		}
		cmd.DaysExecuting++
		if cmd.Poll || (cmd.Wait > 0 && cmd.DaysExecuting >= cmd.Wait) {
			spec, ok := e.commands[cmd.Line]
			if !ok {
				e.finishAndReset(ch, false)
				e.loadNextCommand(ch)
				continue
			}
			done := true
			succeeded := true
			if spec.Finish != nil {
				done, succeeded = spec.Finish(&Context{
					Engine: e,
					World:  e.World,
					Who:    ch.ID,
					Cmd:    cmd,
					Args:   slices.Clone(cmd.Args),
				})
			}
			if done || !succeeded {
				e.finishAndReset(ch, succeeded)
				e.loadNextCommand(ch)
			}
		}
	}

	e.checkAllWaits()
}

func (e *Engine) checkAllWaits() {
	for _, ch := range e.World.ByKind(model.KindChar) {
		cmd := ch.Command
		if cmd == nil || cmd.State != StateRun || cmd.Line != "wait" {
			continue
		}
		spec, ok := e.commands["wait"]
		if !ok || spec.Finish == nil {
			continue
		}
		done, succeeded := spec.Finish(&Context{
			Engine: e,
			World:  e.World,
			Who:    ch.ID,
			Cmd:    cmd,
			Args:   slices.Clone(cmd.Args),
		})
		if done || !succeeded {
			e.finishAndReset(ch, succeeded)
			e.loadNextCommand(ch)
		}
	}
}

// clearSecondWaits counts down each unit's days held from its orders
// (olympia/combat.c:clear_second_waits).
//
// INTENT: olympia/combat.c:clear_second_waits counts down only units held by
// a battle, so a unit detained by Enchant City Guards [2430] or Mesmerize
// Crowd [2632] (olympia/relig.c) is never released; doc/r.texi says they are
// held for 7 days. Every unit counts down.
func (e *Engine) clearSecondWaits() {
	for _, ch := range e.World.ByKind(model.KindChar) {
		if ch.Command != nil && ch.Command.SecondWait > 0 {
			ch.Command.SecondWait--
		}
	}
}

func (e *Engine) finishAndReset(ent *model.Entity, succeeded bool) {
	if ent.Command == nil {
		return
	}
	ent.Command.Clear()
	if succeeded {
		ent.Command.Conditional = 0
	} else {
		ent.Command.Conditional = -1
	}
}

func (e *Engine) dailyEvents() {
	w := e.World
	e.shipCoastalDamage()

	if w.System.Clock.Day%7 == 0 {
		e.healCharacters()
		e.weeklyPrisonerEscapeCheck()
	}

	w.TickEffects(e.effectTickers)
	for _, fn := range e.dailyEndHooks {
		fn(e)
	}
}

// NearRockyCoast classifies ocean proximity to coasts (olympia/day.c:near_rocky_coast):
//
//	0 = not on the ocean
//	1 = near a regular coast
//	2 = near a dangerous mountain coast
//	3 = open ocean (not near a coast)
//
// INTENT: olympia/day.c:32 writes `if (subkind(l[i]->destination == sub_mountain))`
// which passes a boolean (0 or 1) to subkind() and therefore never detects
// mountain coasts. NearRockyCoast checks dest.Subkind == model.SubMountain directly.
func NearRockyCoast(w *world.World, where id.EntityID) int {
	loc, ok := w.Get(where)
	if !ok || loc.Subkind != model.SubOcean {
		return 0
	}
	ret := 3
	for _, ex := range w.ExitsFromLocNSEW(id.Zero, where) {
		dest, ok := w.Get(ex.Destination)
		if !ok {
			continue
		}
		if dest.Subkind != model.SubOcean {
			if dest.Subkind == model.SubMountain {
				return 2
			}
			ret = 1
		}
	}
	return ret
}

func (e *Engine) shipCoastalDamage() {
	w := e.World
	for _, ship := range w.ByKind(model.KindShip) {
		if !ship.Subkind.IsCompletedShip() {
			continue
		}
		coast := NearRockyCoast(w, w.Subloc(ship.ID))
		switch coast {
		case 1:
			roll, err := w.System.RNG.Range(1, 75)
			if err == nil && roll == 1 {
				dmg, _ := w.System.RNG.Range(3, 5)
				e.applyShipCoastalHit(ship, dmg, "struck a coastal reef")
			}
		case 2:
			roll, err := w.System.RNG.Range(1, 50)
			if err == nil && roll == 1 {
				dmg, _ := w.System.RNG.Range(6, 10)
				e.applyShipCoastalHit(ship, dmg, "struck submerged rocks")
			}
		}
	}
}

func (e *Engine) applyShipCoastalHit(ship *model.Entity, dmg int, cause string) {
	if ship.Subloc == nil {
		ship.Subloc = &model.Sublocation{}
	}
	if s := ship.Subloc.Ship; s != nil && s.Keels > 0 && s.Hulls > 0 {
		reduction := int(float64(dmg) * (float64(s.Keels) / float64(s.Hulls)))
		dmg -= reduction
		if dmg < 0 {
			dmg = 0
		}
	}
	ship.Subloc.Damage += dmg
	if ship.Subloc.Damage > 100 {
		ship.Subloc.Damage = 100
	}
	e.emit(ship.ID, model.EventMove, "ship_coastal_damage",
		fmt.Sprintf("%s %s (damage +%d, total %d%%).", ship.Name, cause, dmg, ship.Subloc.Damage),
		map[string]any{"damage": dmg, "total_damage": ship.Subloc.Damage})
	if ship.Subloc.Damage >= 100 && e.SinkShip != nil {
		e.SinkShip(ship.ID)
	}
}

func (e *Engine) healCharacters() {
	for _, ch := range e.World.ByKind(model.KindChar) {
		if ch.Char == nil || ch.Char.Health <= 0 || ch.Char.Health >= 100 {
			continue
		}
		if ch.Char.Sick {
			continue
		}
		ch.Char.Health += 5
		if ch.Char.Health > 100 {
			ch.Char.Health = 100
		}
	}
}

func (e *Engine) weeklyPrisonerEscapeCheck() {
	w := e.World
	for _, ch := range w.ByKind(model.KindChar) {
		if w.IsPrisoner(ch.ID) {
			continue
		}
		sub := w.Subloc(ch.ID)
		if se, ok := w.Get(sub); ok && se.Subkind == model.SubOcean {
			continue
		}
		chance := 2
		if w.LocDepth(sub) >= model.DepthBuild {
			chance = 1
		}
		children := slices.Clone(ch.Here)
		for _, child := range children {
			if !w.IsPrisoner(child) {
				continue
			}
			ce, ok := w.Get(child)
			if !ok || ce.Char == nil {
				continue
			}
			if ce.Char.Magic != nil && ce.Char.Magic.SwearOnRelease {
				continue
			}
			roll, err := w.System.RNG.Range(1, 100)
			if err == nil && roll <= chance {
				ce.Char.Prisoner = false
				_ = w.Unstack(child)
				w.TouchLoc(child)
				e.emit(ch.ID, model.EventGeneral, "prisoner_escaped",
					fmt.Sprintf("Prisoner %s escaped!", child),
					map[string]any{"prisoner": child.Code()})
				e.emit(child, model.EventGeneral, "escaped", "We escaped!", nil)
			}
		}
	}
}

func (e *Engine) postMonth() {
	w := e.World
	for _, pl := range w.ByKind(model.KindPlayer) {
		if pl.Player == nil {
			continue
		}
		pl.Player.SentOrders = false
		// Regular factions gain one NP per game year of play (day.c:add_noble_points).
		if pl.Subkind == model.SubPlayerRegular && pl.Player.NPTurnsLeft(w.System.Clock.Turn) == 0 {
			pl.Player.NoblePoints++
		}
	}
	// day.c:add_unformed tops up every faction's reserve of noble IDs.
	for _, pl := range w.ByKind(model.KindPlayer) {
		if pl.Player != nil {
			_ = w.AddUnformed(pl.ID)
		}
	}

	for _, fn := range e.postMonthHooks {
		fn(e)
	}
	e.chargeMaintenance()
	e.loyaltyDecay()
	e.checkWinConditions()
	w.System.PostHasRun = true
}

// chargeMaintenance deducts monthly upkeep for garrisons and regular player
// units, including local citizen garrison support, castle-owner fallback pay,
// stack-leader autocharge, and TAG's 1/3 round-robin partial desertion
// (olympia/day.c:charge_maint_costs, unit_maint_cost, men_starve).
func (e *Engine) chargeMaintenance() {
	w := e.World

	// 1. Garrisons first (olympia/day.c:1848).
	for _, garr := range w.BySubkind(model.SubGarrison) {
		if garr.Kind != model.KindChar || garr.Char == nil {
			continue
		}
		cost := e.unitMaintCost(garr)
		if cost > 0 {
			prov := w.Province(garr.ID)
			if prov != id.Zero {
				reduction := min(50, w.HasItem(prov, ItemPeasant)/20)
				if reduction > cost {
					reduction = cost
				}
				cost -= reduction
			}
		}
		if cost > 0 {
			gold := w.HasItem(garr.ID, ItemGold)
			if gold >= cost {
				w.SubItem(garr.ID, ItemGold, cost)
				e.emit(garr.ID, model.EventGeneral, "maintenance_paid",
					fmt.Sprintf("Garrison paid %d gold in maintenance.", cost),
					map[string]any{"gold": cost})
			} else {
				// Pull shortfall from controlling castle's owner if available.
				shortfall := cost - gold
				if garr.Misc != nil && garr.Misc.GarrCastle != id.Zero {
					if owner := w.BuildingOwner(garr.Misc.GarrCastle); owner != id.Zero {
						avail := w.HasItem(owner, ItemGold)
						pull := min(shortfall, avail)
						if pull > 0 {
							w.SubItem(owner, ItemGold, pull)
							_ = w.AddItem(garr.ID, ItemGold, pull)
							gold += pull
							e.emitTarget(owner, garr.ID, model.EventGeneral, "garrison_maint_paid",
								fmt.Sprintf("Paid %d gold toward garrison %s maintenance.", pull, garr.ID),
								map[string]any{"gold": pull, "garrison": garr.ID.Code()})
						}
					}
				}
				if gold >= cost {
					w.SubItem(garr.ID, ItemGold, cost)
					e.emit(garr.ID, model.EventGeneral, "maintenance_paid",
						fmt.Sprintf("Garrison paid %d gold in maintenance.", cost),
						map[string]any{"gold": cost})
				} else {
					e.menStarve(garr, gold)
				}
			}
		}
		if w.CountManItems(garr.ID) == 0 {
			prov := w.Province(garr.ID)
			e.EmitLocation(prov, garr.ID, model.EventGeneral, "garrison_disbanded",
				fmt.Sprintf("Garrison %s disbanded due to lack of men.", garr.ID),
				map[string]any{"garrison": garr.ID.Code()})
			if garr.Misc != nil {
				garr.Misc.GarrCastle = id.Zero
			}
			_ = w.SetWhere(garr.ID, id.Zero)
			_ = w.SetLord(garr.ID, id.Zero)
			_ = w.Remove(garr.ID)
		}
	}

	// 2. Regular player characters (olympia/day.c:1874).
	for _, ch := range w.ByKind(model.KindChar) {
		if ch.Char == nil || w.IsNPC(ch.ID) {
			continue
		}
		cost := e.unitMaintCost(ch)
		if cost <= 0 {
			continue
		}
		if e.autocharge(ch.ID, cost) {
			e.emit(ch.ID, model.EventGeneral, "maintenance_paid",
				fmt.Sprintf("Paid %d gold in maintenance.", cost),
				map[string]any{"gold": cost})
			continue
		}
		have := e.stackGold(ch.ID)
		e.menStarve(ch, have)
	}
}

func (e *Engine) unitMaintCost(ch *model.Entity) int {
	cost := 0
	num := 0
	for _, entry := range ch.Items {
		if entry.Qty <= 0 {
			continue
		}
		if ch.Char != nil && entry.Item == ch.Char.UnitItem {
			continue
		}
		it := e.itemDef(entry.Item)
		if it != nil && it.Maintenance > 0 {
			cost += it.Maintenance * entry.Qty
			num += entry.Qty
		}
	}
	if food := e.World.GetEffect(ch.ID, model.EffectFoodFound, 0); food > 0 {
		e.World.DeleteAllEffects(ch.ID, model.EffectFoodFound, 0)
		if num > 0 {
			if food > num {
				food = num
			}
			cost -= food
			if cost < 0 {
				cost = 0
			}
		}
	}
	// A Reduced Maintenance artifact cuts the rest by its percentage
	// (olympia/day.c:unit_maint_cost).
	if _, pct := e.World.BestArtifact(ch.ID, model.ArtMaintenance, 0); pct > 0 {
		cost -= min(cost*pct/100, cost)
	}
	return cost
}

func (e *Engine) stackGold(who id.EntityID) int {
	w := e.World
	total := w.HasItem(who, ItemGold)
	if leader := w.StackLeader(who); leader != id.Zero && leader != who {
		total += w.HasItem(leader, ItemGold)
	}
	return total
}

func (e *Engine) autocharge(who id.EntityID, amount int) bool {
	if amount <= 0 {
		return true
	}
	w := e.World
	have := w.HasItem(who, ItemGold)
	if have >= amount {
		w.SubItem(who, ItemGold, amount)
		return true
	}
	leader := w.StackLeader(who)
	if leader != id.Zero && leader != who {
		lHave := w.HasItem(leader, ItemGold)
		if have+lHave >= amount {
			w.SubItem(who, ItemGold, have)
			w.SubItem(leader, ItemGold, amount-have)
			return true
		}
	}
	return false
}

// menStarve pays as many men as possible round-robin and deserts ceil(unpaid/3)
// of the remaining unpaid men (olympia/day.c:men_starve).
func (e *Engine) menStarve(ch *model.Entity, have int) {
	w := e.World
	type slot struct {
		item   id.EntityID
		qty    int
		cost   int
		starve int
	}
	var slots []slot
	nmen := 0
	for _, entry := range ch.Items {
		if entry.Qty <= 0 {
			continue
		}
		if ch.Char != nil && entry.Item == ch.Char.UnitItem {
			continue
		}
		it := e.itemDef(entry.Item)
		if it == nil || it.Maintenance <= 0 {
			continue
		}
		slots = append(slots, slot{item: entry.Item, qty: entry.Qty, cost: it.Maintenance})
		nmen += entry.Qty
	}
	if len(slots) == 0 {
		return
	}

	gold := have
	npaid := 0
	for {
		hitOne := false
		for i := range slots {
			if slots[i].qty > 0 && have >= slots[i].cost {
				have -= slots[i].cost
				slots[i].qty--
				npaid++
				hitOne = true
			}
		}
		if !hitOne || have <= 0 {
			break
		}
	}

	spent := gold - have
	if spent > 0 {
		_ = e.autocharge(ch.ID, spent)
	}

	nstarve := (nmen - npaid + 2) / 3
	idx := 0
	for nstarve > 0 {
		if slots[idx].qty > 0 {
			nstarve--
			slots[idx].starve++
			slots[idx].qty--
		}
		idx = (idx + 1) % len(slots)
	}

	for _, s := range slots {
		if s.starve <= 0 {
			continue
		}
		w.SubItem(ch.ID, s.item, s.starve)
		e.emit(ch.ID, model.EventGeneral, "maintenance_desert",
			fmt.Sprintf("%d unpaid %s deserted.", s.starve, e.itemName(s.item)),
			map[string]any{"item": s.item.Code(), "qty": s.starve})
	}
}

// loyaltyDecay applies monthly loyalty shifts for contract and fear loyalty
// (olympia/day.c:loyalty_decay).
func (e *Engine) loyaltyDecay() {
	w := e.World
	for _, ch := range w.ByKind(model.KindChar) {
		if ch.Char == nil {
			continue
		}
		fresh := ch.Char.FreshHire
		ch.Char.FreshHire = false
		ch.Char.NewLord = false
		if fresh {
			continue
		}
		if ch.Char.LoyaltyKind == model.LoySummon {
			e.summonDecay(ch)
			continue
		}
		if w.IsNPC(ch.ID) {
			continue
		}
		switch ch.Char.LoyaltyKind {
		case model.LoyContract:
			ch.Char.LoyaltyRate -= 100
			if ch.Char.LoyaltyRate <= 0 {
				ch.Char.LoyaltyRate = 0
				e.emit(ch.ID, model.EventGeneral, "loyalty_desert",
					fmt.Sprintf("%s deserted due to expired contract!", ch.Name),
					map[string]any{"unit": ch.ID.Code()})
				if dp := w.System.DesertedPlayer; dp != id.Zero {
					if _, ok := w.Get(dp); ok {
						_ = w.UnitDeserts(ch.ID, dp, model.LoyUnsworn, 0)
						continue
					}
				}
				ch.Char.LoyaltyKind = model.LoyUnsworn
			}
		case model.LoyFear:
			if ch.Char.LoyaltyRate > 0 {
				ch.Char.LoyaltyRate--
			}
		}
	}
}

// summonDecay counts down a summoned unit's bond, such as a savage stack's
// or a rallied mob's; when it runs out the unit leaves its leader's stack
// and is an NPC again, unless Guard Loyalty holds it
// (olympia/day.c:loyalty_decay, LOY_summon).
func (e *Engine) summonDecay(ch *model.Entity) {
	w := e.World
	ch.Char.LoyaltyRate--
	if ch.Char.LoyaltyRate > 0 || w.GetEffect(ch.ID, model.EffectGuardLoyalty, 0) != 0 {
		ch.Char.LoyaltyRate = max(ch.Char.LoyaltyRate, 0)
		return
	}
	if leader := w.StackParent(ch.ID); leader != id.Zero {
		e.emit(leader, model.EventGeneral, "summon_unstacks", fmt.Sprintf("%s unstacks from us.", ch.Name), map[string]any{"unit": ch.ID.Code()})
		_ = w.Unstack(ch.ID)
	}
	_ = w.SetLoyalty(ch.ID, model.LoyNPC, 0)
}

// AddCharDamage inflicts amount health damage on who, potentially killing who
// or causing sickness (olympia/u.c:add_char_damage).
func (e *Engine) AddCharDamage(who id.EntityID, amount int, inherit id.EntityID) {
	if amount <= 0 {
		return
	}
	w := e.World
	ch, ok := w.Get(who)
	if !ok || ch.Kind != model.KindChar || ch.Char == nil {
		return
	}
	if ch.Char.Health == -1 {
		if amount >= 50 && e.KillChar != nil {
			e.KillChar(who, inherit)
		}
		return
	}
	if ch.Char.Health > 0 {
		if amount > ch.Char.Health {
			amount = ch.Char.Health
		}
		ch.Char.Health -= amount
		e.emit(who, model.EventGeneral, "char_wounded",
			fmt.Sprintf("%s is wounded. Health is now %d.", ch.Name, ch.Char.Health),
			map[string]any{"health": ch.Char.Health, "damage": amount})
	}
	if ch.Char.Health <= 0 {
		if e.KillChar != nil {
			e.KillChar(who, inherit)
		}
		return
	}
	if !ch.Char.Sick {
		hasImmunity := false
		for _, it := range ch.Items {
			if it.Qty > 0 {
				if def := e.itemDef(it.Item); def != nil && def.Artifact != nil && def.Artifact.Type == model.ArtSickness {
					hasImmunity = true
					break
				}
			}
		}
		if !hasImmunity {
			if roll, err := w.System.RNG.Range(1, 100); err == nil && roll > ch.Char.Health {
				ch.Char.Sick = true
				e.emit(who, model.EventGeneral, "char_sick",
					fmt.Sprintf("%s has fallen ill.", ch.Name), nil)
			}
		}
	}
}

// ItemDef looks up item metadata from the world entity table or static catalog.
func (e *Engine) ItemDef(itemID id.EntityID) *model.Item {
	if ent, ok := e.World.Get(itemID); ok && ent.Item != nil {
		return ent.Item
	}
	if e.Catalog != nil {
		if ent := e.Catalog.Item(itemID); ent != nil {
			return ent.Item
		}
	}
	return e.World.ItemDef(itemID)
}

func (e *Engine) itemDef(itemID id.EntityID) *model.Item {
	return e.ItemDef(itemID)
}

// ItemName returns the display name of itemID from the world or static catalog.
func (e *Engine) ItemName(itemID id.EntityID) string {
	if ent, ok := e.World.Get(itemID); ok && ent.Name != "" {
		return ent.Name
	}
	if e.Catalog != nil {
		if ent := e.Catalog.Item(itemID); ent != nil && ent.Name != "" {
			return ent.Name
		}
	}
	return e.World.ItemName(itemID)
}

func (e *Engine) itemName(itemID id.EntityID) string {
	return e.ItemName(itemID)
}

// SkillDef looks up skill metadata from the world entity table or static catalog.
func (e *Engine) SkillDef(skillID id.EntityID) *model.Skill {
	if ent, ok := e.World.Get(skillID); ok && ent.Skill != nil {
		return ent.Skill
	}
	if e.Catalog != nil {
		if ent := e.Catalog.Skill(skillID); ent != nil {
			return ent.Skill
		}
	}
	return e.World.SkillDef(skillID)
}

func (e *Engine) skillDef(skillID id.EntityID) *model.Skill {
	return e.SkillDef(skillID)
}

// HasCommand reports whether a command with the given name is registered.
func (e *Engine) HasCommand(name string) bool {
	_, ok := e.commands[name]
	return ok
}

// Emit records a structured turn event attributed to actor and visible to
// actor's controlling player.
func (e *Engine) Emit(actor id.EntityID, cat model.EventCategory, code, msg string, data map[string]any) {
	loc := e.World.Subloc(actor)
	var aud []id.EntityID
	if pl := e.World.Player(actor); pl != id.Zero {
		aud = []id.EntityID{pl}
	}
	e.World.Emit(model.Event{
		Category: cat,
		Code:     code,
		Actor:    actor,
		Location: loc,
		Audience: aud,
		Message:  msg,
		Data:     data,
	})
}

func (e *Engine) emit(actor id.EntityID, cat model.EventCategory, code, msg string, data map[string]any) {
	e.Emit(actor, cat, code, msg, data)
}

// EmitTarget records a structured turn event involving both actor and target,
// visible to both controlling players.
func (e *Engine) EmitTarget(actor, target id.EntityID, cat model.EventCategory, code, msg string, data map[string]any) {
	loc := e.World.Subloc(actor)
	var aud []id.EntityID
	if pl := e.World.Player(actor); pl != id.Zero {
		aud = append(aud, pl)
	}
	if tpl := e.World.Player(target); tpl != id.Zero && !slices.Contains(aud, tpl) {
		aud = append(aud, tpl)
	}
	e.World.Emit(model.Event{
		Category: cat,
		Code:     code,
		Actor:    actor,
		Target:   target,
		Location: loc,
		Audience: aud,
		Message:  msg,
		Data:     data,
	})
}

func (e *Engine) emitTarget(actor, target id.EntityID, cat model.EventCategory, code, msg string, data map[string]any) {
	e.EmitTarget(actor, target, cat, code, msg, data)
}

// EmitLocation records a structured turn event at locID visible to all players
// with units present in locID (plus any extraPlayers).
func (e *Engine) EmitLocation(locID, actor id.EntityID, cat model.EventCategory, code, msg string, data map[string]any, extraPlayers ...id.EntityID) {
	var aud []id.EntityID
	addAud := func(pl id.EntityID) {
		if pl != id.Zero && !slices.Contains(aud, pl) {
			aud = append(aud, pl)
		}
	}
	addAud(e.World.Player(actor))
	for _, pl := range extraPlayers {
		addAud(pl)
	}
	if loc, ok := e.World.Get(locID); ok {
		for _, child := range loc.Here {
			if ce, ok := e.World.Get(child); ok && ce.Kind == model.KindChar {
				addAud(e.World.Player(child))
			}
		}
	}
	slices.Sort(aud)
	e.World.Emit(model.Event{
		Category: cat,
		Code:     code,
		Actor:    actor,
		Location: locID,
		Audience: aud,
		Message:  msg,
		Data:     data,
	})
}
