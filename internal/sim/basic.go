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

func (e *Engine) registerCoreCommands() {
	// Priority 0: Immediate / administrative / inventory / diplomatic / stacking
	e.Register(CommandSpec{Name: "give", Priority: 0, Start: cmdGive})
	e.Register(CommandSpec{Name: "drop", Priority: 0, Start: cmdDrop})
	e.Register(CommandSpec{Name: "discard", Priority: 0, Start: cmdDrop})
	e.Register(CommandSpec{Name: "get", Priority: 0, Start: cmdGet})
	e.Register(CommandSpec{Name: "claim", Priority: 0, Start: cmdClaim})
	e.Register(CommandSpec{Name: "name", Priority: 0, PlayerOK: true, Start: cmdName})
	e.Register(CommandSpec{Name: "banner", Priority: 0, PlayerOK: true, Start: cmdBanner})
	e.Register(CommandSpec{Name: "admit", Priority: 0, PlayerOK: true, Start: cmdAdmit})
	e.Register(CommandSpec{Name: "hostile", Priority: 0, PlayerOK: true, Start: cmdAttitude(model.AttHostile)})
	e.Register(CommandSpec{Name: "defend", Priority: 0, PlayerOK: true, Start: cmdAttitude(model.AttDefend)})
	e.Register(CommandSpec{Name: "neutral", Priority: 0, PlayerOK: true, Start: cmdAttitude(model.AttNeutral)})
	e.Register(CommandSpec{Name: "default", Priority: 0, PlayerOK: true, Start: cmdDefault})
	e.Register(CommandSpec{Name: "contact", Priority: 0, Start: cmdContact})
	e.Register(CommandSpec{Name: "message", Priority: 0, PlayerOK: true, Start: cmdMessage})
	e.Register(CommandSpec{Name: "post", Priority: 0, Start: cmdPost})
	e.Register(CommandSpec{Name: "emote", Priority: 0, Start: cmdEmote})
	e.Register(CommandSpec{Name: "stack", Priority: 0, Start: cmdStack})
	e.Register(CommandSpec{Name: "unstack", Priority: 0, Start: cmdUnstack})
	e.Register(CommandSpec{Name: "promote", Priority: 0, Start: cmdPromote})
	e.Register(CommandSpec{Name: "surrender", Priority: 0, Start: cmdSurrender})
	e.Register(CommandSpec{Name: "behind", Priority: 0, Start: cmdBehind})
	e.Register(CommandSpec{Name: "guard", Priority: 0, Start: cmdGuard})
	e.Register(CommandSpec{Name: "stop", Priority: 0, Start: cmdStop})

	// Priority 1: Multi-day personal / economic actions
	e.Register(CommandSpec{Name: "recruit", Priority: 1, Poll: true, Start: cmdRecruitStart, Finish: cmdRecruitFinish})
	e.Register(CommandSpec{Name: "train", Priority: 1, Poll: true, Start: cmdTrainStart, Finish: cmdTrainFinish})
	e.Register(CommandSpec{Name: "study", Priority: 1, Poll: true, Start: cmdStudyStart, Finish: cmdStudyFinish})

	// Priority 2: Movement
	e.Register(CommandSpec{Name: "move", Priority: 2, Start: cmdMoveStart, Finish: cmdMoveFinish, Interrupt: cmdMoveInterrupt})
	e.Register(CommandSpec{Name: "fly", Priority: 2, Start: cmdFlyStart, Finish: cmdMoveFinish, Interrupt: cmdMoveInterrupt})
	e.Register(CommandSpec{Name: "sail", Priority: 2, Start: cmdSailStart, Finish: cmdSailFinish, Interrupt: cmdMoveInterrupt})

	// Priority 4: Wait
	e.Register(CommandSpec{Name: "wait", Priority: 4, Poll: true, Start: waitStart, Finish: waitFinish})
}

func cmdStop(ctx *Context) (int, bool) {
	ctx.Engine.emit(ctx.Who, model.EventOrder, "order_stop_idle", "No order is currently executing.", nil)
	return 0, true
}

// cmdGive implements GIVE <target> <item> [qty] [have-left] (olympia/c1.c:v_give).
func cmdGive(ctx *Context) (int, bool) {
	if len(ctx.Args) < 2 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "give_error", "GIVE requires target and item.", nil)
		return 0, false
	}
	targetID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "give_error", fmt.Sprintf("Invalid target %q.", ctx.Args[0]), nil)
		return 0, false
	}
	target, ok := ctx.World.Get(targetID)
	if !ok || target.Kind != model.KindChar {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "give_error", fmt.Sprintf("%s is not a character.", targetID), nil)
		return 0, false
	}
	if ctx.World.Subloc(ctx.Who) != ctx.World.Subloc(targetID) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "give_error", fmt.Sprintf("%s is not here.", targetID), nil)
		return 0, false
	}

	itemID, err := id.ParseBracketed(ctx.Args[1])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "give_error", fmt.Sprintf("Invalid item %q.", ctx.Args[1]), nil)
		return 0, false
	}
	if it := ctx.Engine.itemDef(itemID); it != nil && it.Ungiveable {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "give_error", fmt.Sprintf("Cannot give %s.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}

	have := ctx.World.HasItem(ctx.Who, itemID)
	qty := have
	if len(ctx.Args) >= 3 {
		q, err := strconv.Atoi(ctx.Args[2])
		if err != nil || q < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "give_error", fmt.Sprintf("Invalid quantity %q.", ctx.Args[2]), nil)
			return 0, false
		}
		if q > 0 {
			qty = q
		}
	}
	haveLeft := 0
	if len(ctx.Args) >= 4 {
		hl, err := strconv.Atoi(ctx.Args[3])
		if err == nil && hl > 0 {
			haveLeft = hl
		}
	}

	avail := have - haveLeft
	if avail <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "give_none", fmt.Sprintf("Have no %s to give.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}
	if qty > avail {
		qty = avail
	}

	taken := ctx.World.SubItem(ctx.Who, itemID, qty)
	if err := ctx.World.AddItem(targetID, itemID, taken); err != nil {
		_ = ctx.World.AddItem(ctx.Who, itemID, taken)
		return 0, false
	}
	ctx.Engine.emitTarget(ctx.Who, targetID, model.EventGeneral, "give",
		fmt.Sprintf("Gave %d %s to %s.", taken, ctx.Engine.itemName(itemID), targetID),
		map[string]any{"item": itemID.Code(), "qty": taken})
	return 0, true
}

// cmdDrop implements DROP <item> [qty] [have-left] (olympia/c1.c:v_drop).
func cmdDrop(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "drop_error", "DROP requires an item.", nil)
		return 0, false
	}
	itemID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "drop_error", fmt.Sprintf("Invalid item %q.", ctx.Args[0]), nil)
		return 0, false
	}
	locID := ctx.World.Subloc(ctx.Who)
	if locID == id.Zero {
		return 0, false
	}

	have := ctx.World.HasItem(ctx.Who, itemID)
	qty := have
	if len(ctx.Args) >= 2 {
		q, err := strconv.Atoi(ctx.Args[1])
		if err != nil || q < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "drop_error", fmt.Sprintf("Invalid quantity %q.", ctx.Args[1]), nil)
			return 0, false
		}
		if q > 0 {
			qty = q
		}
	}
	haveLeft := 0
	if len(ctx.Args) >= 3 {
		hl, err := strconv.Atoi(ctx.Args[2])
		if err == nil && hl > 0 {
			haveLeft = hl
		}
	}
	avail := have - haveLeft
	if avail <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "drop_none", fmt.Sprintf("Have no %s to drop.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}
	if qty > avail {
		qty = avail
	}

	taken := ctx.World.SubItem(ctx.Who, itemID, qty)
	_ = ctx.World.AddItem(locID, itemID, taken)
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "drop",
		fmt.Sprintf("Dropped %d %s.", taken, ctx.Engine.itemName(itemID)),
		map[string]any{"item": itemID.Code(), "qty": taken})
	return 0, true
}

// cmdGet implements GET <item> [qty] (olympia/c1.c:v_get).
func cmdGet(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "get_error", "GET requires an item.", nil)
		return 0, false
	}
	itemID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "get_error", fmt.Sprintf("Invalid item %q.", ctx.Args[0]), nil)
		return 0, false
	}
	locID := ctx.World.Subloc(ctx.Who)
	have := ctx.World.HasItem(locID, itemID)
	if have <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "get_none", fmt.Sprintf("No %s found here.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}
	qty := have
	if len(ctx.Args) >= 2 {
		q, err := strconv.Atoi(ctx.Args[1])
		if err != nil || q < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "get_error", fmt.Sprintf("Invalid quantity %q.", ctx.Args[1]), nil)
			return 0, false
		}
		if q > 0 && q < qty {
			qty = q
		}
	}

	taken := ctx.World.SubItem(locID, itemID, qty)
	_ = ctx.World.AddItem(ctx.Who, itemID, taken)
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "get",
		fmt.Sprintf("Picked up %d %s.", taken, ctx.Engine.itemName(itemID)),
		map[string]any{"item": itemID.Code(), "qty": taken})
	return 0, true
}

// cmdRecruitStart implements RECRUIT [qty] (olympia/c1.c:v_recruit).
// Up to 10 peasants may be recruited per province per month, 1 day per peasant.
func cmdRecruitStart(ctx *Context) (int, bool) {
	provID := ctx.World.Province(ctx.Who)
	prov, ok := ctx.World.Get(provID)
	if !ok || prov.Loc == nil || prov.Subkind == model.SubOcean {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "recruit_error", "Cannot recruit here.", nil)
		return 0, false
	}
	want := 10
	if len(ctx.Args) >= 1 {
		q, err := strconv.Atoi(ctx.Args[0])
		if err != nil || q < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "recruit_error", fmt.Sprintf("Invalid recruit count %q.", ctx.Args[0]), nil)
			return 0, false
		}
		if q > 0 {
			want = q
		}
	}
	avail := 10 - prov.Loc.Recruited
	if avail <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "recruit_none", "No peasants available to recruit this month.", nil)
		return 0, false
	}
	if want > avail {
		want = avail
	}
	return want, true
}

func cmdRecruitFinish(ctx *Context) (bool, bool) {
	provID := ctx.World.Province(ctx.Who)
	prov, ok := ctx.World.Get(provID)
	if !ok || prov.Loc == nil {
		return true, false
	}
	if prov.Loc.Recruited < 10 {
		prov.Loc.Recruited++
		_ = ctx.World.AddItem(ctx.Who, ItemPeasant, 1)
	}
	if ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait || prov.Loc.Recruited >= 10 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "recruit",
			fmt.Sprintf("Recruited %d peasants.", ctx.Cmd.DaysExecuting),
			map[string]any{"qty": ctx.Cmd.DaysExecuting})
		return true, true
	}
	return false, true
}

// cmdTrainStart implements TRAIN <item> [qty] (olympia/c1.c:v_train).
// Trains peasants into workers (11), soldiers (12), or sailors (19) at 1 day per man.
func cmdTrainStart(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "train_error", "TRAIN requires a troop item id.", nil)
		return 0, false
	}
	itemID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "train_error", fmt.Sprintf("Invalid item %q.", ctx.Args[0]), nil)
		return 0, false
	}
	switch itemID {
	case ItemWorker, ItemSoldier, ItemSailor:
	default:
		ctx.Engine.emit(ctx.Who, model.EventOrder, "train_error", fmt.Sprintf("Cannot train %s with basic TRAIN.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}

	have := ctx.World.HasItem(ctx.Who, ItemPeasant)
	if have <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "train_error", "No peasants to train.", nil)
		return 0, false
	}
	want := have
	if len(ctx.Args) >= 2 {
		q, err := strconv.Atoi(ctx.Args[1])
		if err != nil || q < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "train_error", fmt.Sprintf("Invalid count %q.", ctx.Args[1]), nil)
			return 0, false
		}
		if q > 0 && q < want {
			want = q
		}
	}
	ctx.Cmd.UseSkill = itemID
	return want, true
}

func cmdTrainFinish(ctx *Context) (bool, bool) {
	itemID := ctx.Cmd.UseSkill
	if ctx.World.HasItem(ctx.Who, ItemPeasant) <= 0 {
		return true, true
	}
	ctx.World.SubItem(ctx.Who, ItemPeasant, 1)
	_ = ctx.World.AddItem(ctx.Who, itemID, 1)
	if ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait || ctx.World.HasItem(ctx.Who, ItemPeasant) <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "train",
			fmt.Sprintf("Trained %d %s.", ctx.Cmd.DaysExecuting, ctx.Engine.itemName(itemID)),
			map[string]any{"item": itemID.Code(), "qty": ctx.Cmd.DaysExecuting})
		return true, true
	}
	return false, true
}

// cmdStudyStart implements STUDY <skill> [days] (olympia/use.c:v_study).
func cmdStudyStart(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "study_error", "STUDY requires a skill id.", nil)
		return 0, false
	}
	skillID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "study_error", fmt.Sprintf("Invalid skill %q.", ctx.Args[0]), nil)
		return 0, false
	}
	sk := ctx.Engine.skillDef(skillID)
	if sk == nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "study_error", fmt.Sprintf("Unknown skill %s.", skillID), nil)
		return 0, false
	}
	if ctx.World.HasSkill(ctx.Who, skillID) == model.SkillKnown {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "study_already_known", fmt.Sprintf("Already know skill %s.", skillID), nil)
		return 0, false
	}
	if sk.RequiredSkill != id.Zero && ctx.World.HasSkill(ctx.Who, sk.RequiredSkill) != model.SkillKnown {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "study_missing_prereq",
			fmt.Sprintf("Must know %s before studying %s.", sk.RequiredSkill, skillID), nil)
		return 0, false
	}

	reqDays := sk.TimeToLearn
	if reqDays <= 0 {
		reqDays = 7
	}
	studied := 0
	if entry := ctx.World.GetSkillEntry(ctx.Who, skillID); entry != nil {
		studied = entry.DaysStudied
	}
	remaining := reqDays - studied
	if remaining <= 0 {
		remaining = 1
	}

	studyDays := remaining
	if len(ctx.Args) >= 2 {
		d, err := strconv.Atoi(ctx.Args[1])
		if err != nil || d <= 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "study_error", fmt.Sprintf("Invalid study days %q.", ctx.Args[1]), nil)
			return 0, false
		}
		if d < studyDays {
			studyDays = d
		}
	}

	// Deduct noble points on first day of starting a new skill if required.
	if studied == 0 && sk.NPReq > 0 {
		pl := ctx.World.Player(ctx.Who)
		pe, ok := ctx.World.Get(pl)
		if !ok || pe.Player == nil || pe.Player.NoblePoints < sk.NPReq {
			ctx.Engine.emit(ctx.Who, model.EventSkill, "study_no_np",
				fmt.Sprintf("Requires %d noble point(s) to begin studying %s.", sk.NPReq, skillID), nil)
			return 0, false
		}
		pe.Player.NoblePoints -= sk.NPReq
	}

	_ = ctx.World.SetSkill(ctx.Who, skillID, model.SkillLearning, studied)
	ctx.Cmd.UseSkill = skillID
	return studyDays, true
}

func cmdStudyFinish(ctx *Context) (bool, bool) {
	skillID := ctx.Cmd.UseSkill
	sk := ctx.Engine.skillDef(skillID)
	reqDays := 7
	if sk != nil && sk.TimeToLearn > 0 {
		reqDays = sk.TimeToLearn
	}
	studied := 0
	if entry := ctx.World.GetSkillEntry(ctx.Who, skillID); entry != nil {
		studied = entry.DaysStudied
	}
	studied++
	if studied >= reqDays {
		_ = ctx.World.SetSkill(ctx.Who, skillID, model.SkillKnown, reqDays)
		ctx.Engine.emit(ctx.Who, model.EventSkill, "skill_learned",
			fmt.Sprintf("Learned skill %s.", skillID),
			map[string]any{"skill": skillID.Code()})
		return true, true
	}
	_ = ctx.World.SetSkill(ctx.Who, skillID, model.SkillLearning, studied)
	if ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		ctx.Engine.emit(ctx.Who, model.EventSkill, "skill_studied",
			fmt.Sprintf("Studied %s for %d days (%d/%d).", skillID, ctx.Cmd.DaysExecuting, studied, reqDays),
			map[string]any{"skill": skillID.Code(), "days": studied, "required": reqDays})
		return true, true
	}
	return false, true
}

// cmdName implements NAME [target] <new name> (olympia/c1.c:v_name).
func cmdName(ctx *Context) (int, bool) {
	if len(ctx.Args) == 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "name_error", "NAME requires a name.", nil)
		return 0, false
	}
	targetID := ctx.Who
	name := ctx.Args[0]
	if len(ctx.Args) >= 2 {
		if tid, err := id.ParseBracketed(ctx.Args[0]); err == nil {
			if _, ok := ctx.World.Get(tid); ok {
				targetID = tid
				name = strings.Join(ctx.Args[1:], " ")
			} else {
				name = strings.Join(ctx.Args, " ")
			}
		} else {
			name = strings.Join(ctx.Args, " ")
		}
	}
	target, ok := ctx.World.Get(targetID)
	if !ok {
		return 0, false
	}
	// Ownership check: self, own unit, or owned building/ship.
	whoPl := ctx.World.Player(ctx.Who)
	if targetID != ctx.Who && ctx.World.Player(targetID) != whoPl && ctx.World.BuildingOwner(targetID) != ctx.Who {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "name_denied", fmt.Sprintf("Cannot rename %s.", targetID), nil)
		return 0, false
	}
	target.Name = name
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "name",
		fmt.Sprintf("%s will now be known as %s.", targetID, name),
		map[string]any{"target": targetID.Code(), "name": name})
	return 0, true
}

// cmdBanner implements BANNER [target] <text> (olympia/c1.c:v_banner).
func cmdBanner(ctx *Context) (int, bool) {
	targetID := ctx.Who
	banner := ""
	if len(ctx.Args) == 1 {
		banner = ctx.Args[0]
	} else if len(ctx.Args) >= 2 {
		if tid, err := id.ParseBracketed(ctx.Args[0]); err == nil {
			if _, ok := ctx.World.Get(tid); ok {
				targetID = tid
				banner = strings.Join(ctx.Args[1:], " ")
			} else {
				banner = strings.Join(ctx.Args, " ")
			}
		} else {
			banner = strings.Join(ctx.Args, " ")
		}
	}
	target, ok := ctx.World.Get(targetID)
	if !ok {
		return 0, false
	}
	whoPl := ctx.World.Player(ctx.Who)
	if targetID != ctx.Who && ctx.World.Player(targetID) != whoPl && ctx.World.BuildingOwner(targetID) != ctx.Who {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "banner_denied", fmt.Sprintf("Cannot set banner on %s.", targetID), nil)
		return 0, false
	}
	if target.Misc == nil {
		target.Misc = &model.Misc{}
	}
	target.Misc.Banner = banner
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "banner",
		fmt.Sprintf("Banner set on %s.", targetID),
		map[string]any{"target": targetID.Code(), "banner": banner})
	return 0, true
}

// cmdAdmit implements ADMIT <target> [all | <entity|nation>...] (olympia/perm.c:v_admit).
func cmdAdmit(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "admit_error", "Must specify an entity for admit.", nil)
		return 0, false
	}
	targ, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "admit_error", fmt.Sprintf("Invalid admit target %q.", ctx.Args[0]), nil)
		return 0, false
	}
	if _, ok := ctx.World.Get(targ); !ok {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "admit_error", fmt.Sprintf("Entity %s not found.", targ), nil)
		return 0, false
	}
	pl := ctx.World.Player(ctx.Who)
	adm, err := ctx.World.EnsureAdmit(pl, targ)
	if err != nil {
		return 0, false
	}

	if len(ctx.Args) == 1 {
		adm.Sense = false
		adm.List = nil
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "admit_clear", fmt.Sprintf("Cleared admit list for %s.", targ), nil)
		return 0, true
	}

	for _, arg := range ctx.Args[1:] {
		if strings.EqualFold(arg, "all") {
			adm.Sense = true
			continue
		}
		if nat := ctx.World.FindNation(arg); nat != id.Zero {
			if !slices.Contains(adm.List, nat) {
				adm.List = append(adm.List, nat)
			}
			continue
		}
		if eid, err := id.ParseBracketed(arg); err == nil {
			if ent, ok := ctx.World.Get(eid); ok &&
				(ent.Kind == model.KindChar || ent.Kind == model.KindPlayer || ent.Kind == model.KindUnform) {
				if !slices.Contains(adm.List, eid) {
					adm.List = append(adm.List, eid)
				}
				continue
			}
		}
		ctx.Engine.emit(ctx.Who, model.EventOrder, "admit_warn", fmt.Sprintf("%q is not a valid entity to admit.", arg), nil)
	}
	id.Sort(adm.List)
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "admit", fmt.Sprintf("Updated admit list for %s.", targ), nil)
	return 0, true
}

func cmdAttitude(att model.Attitude) func(*Context) (int, bool) {
	return func(ctx *Context) (int, bool) {
		if len(ctx.Args) == 0 {
			ctx.World.ClearAttitude(ctx.Who, att)
			ctx.Engine.emit(ctx.Who, model.EventGeneral, "attitude_clear",
				fmt.Sprintf("Cleared %s list.", att), nil)
			return 0, true
		}
		for _, arg := range ctx.Args {
			if strings.EqualFold(arg, "monster") || strings.EqualFold(arg, "monsters") {
				_ = ctx.World.SetAttitude(ctx.Who, world.MonsterAttID, att)
				continue
			}
			if nat := ctx.World.FindNation(arg); nat != id.Zero {
				_ = ctx.World.SetAttitude(ctx.Who, nat, att)
				continue
			}
			if eid, err := id.ParseBracketed(arg); err == nil {
				if _, ok := ctx.World.Get(eid); ok {
					_ = ctx.World.SetAttitude(ctx.Who, eid, att)
					continue
				}
			}
			ctx.Engine.emit(ctx.Who, model.EventOrder, "attitude_warn",
				fmt.Sprintf("Unknown target %q for %s.", arg, att), nil)
		}
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "attitude",
			fmt.Sprintf("Updated %s attitudes.", att), nil)
		return 0, true
	}
}

// cmdMessage implements MESSAGE <target> <text...> (olympia/c2.c:v_message).
func cmdMessage(ctx *Context) (int, bool) {
	if len(ctx.Args) < 2 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "message_error", "MESSAGE requires target and text.", nil)
		return 0, false
	}
	targ, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "message_error", fmt.Sprintf("Invalid target %q.", ctx.Args[0]), nil)
		return 0, false
	}
	if _, ok := ctx.World.Get(targ); !ok {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "message_error", fmt.Sprintf("Target %s not found.", targ), nil)
		return 0, false
	}
	text := strings.Join(ctx.Args[1:], " ")
	ctx.Engine.emitTarget(ctx.Who, targ, model.EventGeneral, "message", text, map[string]any{"text": text})
	return 0, true
}

// cmdPost implements POST <text...> creating a KindPost notice in the current location.
func cmdPost(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "post_error", "POST requires message text.", nil)
		return 0, false
	}
	locID := ctx.World.Subloc(ctx.Who)
	if locID == id.Zero {
		return 0, false
	}
	text := strings.Join(ctx.Args, " ")
	post, err := ctx.World.Alloc(model.KindPost, model.SubNone, false)
	if err != nil {
		return 0, false
	}
	post.Name = text
	_ = ctx.World.SetWhere(post.ID, locID)
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "post",
		fmt.Sprintf("Posted notice at %s: %s", locID, text),
		map[string]any{"post": post.ID.Code(), "text": text})
	return 0, true
}

// cmdStack implements STACK <target> (olympia/stack.c:v_stack).
func cmdStack(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "stack_error", "STACK requires a target character.", nil)
		return 0, false
	}
	targ, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "stack_error", fmt.Sprintf("Invalid target %q.", ctx.Args[0]), nil)
		return 0, false
	}
	if !ctx.World.WillAdmit(targ, ctx.Who, targ) {
		ctx.Engine.emitTarget(ctx.Who, targ, model.EventGeneral, "stack_refused",
			fmt.Sprintf("%s refuses to let us stack.", targ), nil)
		return 0, false
	}
	if (ctx.World.StackContainsPriest(ctx.Who) && ctx.World.StackContainsMUUndead(targ)) ||
		(ctx.World.StackContainsPriest(targ) && ctx.World.StackContainsMUUndead(ctx.Who)) {
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "stack_antipathy",
			"Priests cannot stack with magicians or undead.", nil)
		return 0, false
	}
	if err := ctx.World.JoinStack(ctx.Who, targ); err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "stack_error", err.Error(), nil)
		return 0, false
	}
	ctx.Engine.emitTarget(ctx.Who, targ, model.EventGeneral, "stack",
		fmt.Sprintf("%s stacks beneath %s.", ctx.Who, targ), nil)
	return 0, true
}

// cmdUnstack implements UNSTACK [target] (olympia/stack.c:v_unstack).
func cmdUnstack(ctx *Context) (int, bool) {
	if len(ctx.Args) == 0 {
		parent := ctx.World.StackParent(ctx.Who)
		if parent == id.Zero {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "unstack_error", "Not stacked under anyone.", nil)
			return 0, false
		}
		if err := ctx.World.Unstack(ctx.Who); err != nil {
			return 0, false
		}
		ctx.Engine.emitTarget(ctx.Who, parent, model.EventGeneral, "unstack",
			fmt.Sprintf("%s unstacks from %s.", ctx.Who, parent), nil)
		return 0, true
	}

	targ, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		return 0, false
	}
	if targ == ctx.Who {
		if err := ctx.World.ExtractStackedUnit(ctx.Who); err != nil {
			return 0, false
		}
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "unstack", fmt.Sprintf("%s unstacks.", ctx.Who), nil)
		return 0, true
	}
	if ctx.World.StackParent(targ) != ctx.Who {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "unstack_error", fmt.Sprintf("%s is not stacked beneath us.", targ), nil)
		return 0, false
	}
	if ctx.World.IsPrisoner(targ) {
		if te, ok := ctx.World.Get(targ); ok && te.Char != nil {
			te.Char.Prisoner = false
		}
	}
	if err := ctx.World.Unstack(targ); err != nil {
		return 0, false
	}
	ctx.Engine.emitTarget(ctx.Who, targ, model.EventGeneral, "unstack_drop",
		fmt.Sprintf("Dropped %s from stack.", targ), nil)
	return 0, true
}

// cmdPromote implements PROMOTE <target> (olympia/stack.c:v_promote).
func cmdPromote(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "promote_error", "PROMOTE requires a target character.", nil)
		return 0, false
	}
	targ, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		return 0, false
	}
	if ctx.World.Subloc(ctx.Who) != ctx.World.Subloc(targ) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "promote_error", fmt.Sprintf("%s is not here.", targ), nil)
		return 0, false
	}
	if err := ctx.World.PromoteStack(targ, ctx.Who); err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "promote_error", err.Error(), nil)
		return 0, false
	}
	ctx.Engine.emitTarget(ctx.Who, targ, model.EventGeneral, "promote",
		fmt.Sprintf("Promoted %s.", targ), nil)
	return 0, true
}

// cmdSurrender implements SURRENDER <target> (olympia/stack.c:v_surrender).
func cmdSurrender(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "surrender_error", "SURRENDER requires a target character.", nil)
		return 0, false
	}
	targ, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		return 0, false
	}
	if targ == ctx.Who || ctx.World.Subloc(ctx.Who) != ctx.World.Subloc(targ) {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "surrender_error", fmt.Sprintf("Cannot surrender to %s.", targ), nil)
		return 0, false
	}
	we, ok := ctx.World.Get(ctx.Who)
	if !ok || we.Char == nil {
		return 0, false
	}
	_ = ctx.World.ExtractStackedUnit(ctx.Who)
	we.Char.Prisoner = true
	if err := ctx.World.JoinStack(ctx.Who, targ); err != nil {
		we.Char.Prisoner = false
		return 0, false
	}
	ctx.Engine.emitTarget(ctx.Who, targ, model.EventGeneral, "surrender",
		fmt.Sprintf("%s surrenders to %s.", ctx.Who, targ), nil)
	return 0, true
}

func cmdBehind(ctx *Context) (int, bool) {
	level := 0
	if len(ctx.Args) >= 1 {
		n, err := strconv.Atoi(ctx.Args[0])
		if err != nil || n < 0 || n > 9 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "behind_error", "BEHIND takes a number from 0 to 9.", nil)
			return 0, false
		}
		level = n
	}
	if we, ok := ctx.World.Get(ctx.Who); ok && we.Char != nil {
		we.Char.Behind = level
	}
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "behind",
		fmt.Sprintf("Set combat rear-rank level to %d.", level), map[string]any{"behind": level})
	return 0, true
}

func cmdGuard(ctx *Context) (int, bool) {
	flag := true
	if len(ctx.Args) >= 1 {
		n, err := strconv.Atoi(ctx.Args[0])
		if err != nil {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "guard_error", "GUARD takes 0 or 1.", nil)
			return 0, false
		}
		flag = n != 0
	}
	if we, ok := ctx.World.Get(ctx.Who); ok && we.Char != nil {
		we.Char.Guard = flag
	}
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "guard",
		fmt.Sprintf("Guard set to %v.", flag), map[string]any{"guard": flag})
	return 0, true
}

// cmdClaim implements CLAIM <item> [qty] to draw items from the faction's
// unclaimed reserve (Player.Items) into the unit (olympia/c1.c:v_claim).
func cmdClaim(ctx *Context) (int, bool) {
	if len(ctx.Args) < 1 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "claim_error", "CLAIM requires an item id.", nil)
		return 0, false
	}
	itemID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "claim_error", fmt.Sprintf("Invalid item %q.", ctx.Args[0]), nil)
		return 0, false
	}
	pl := ctx.World.Player(ctx.Who)
	if pl == id.Zero {
		return 0, false
	}
	have := ctx.World.HasItem(pl, itemID)
	if have <= 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "claim_none", fmt.Sprintf("No unclaimed %s in faction reserve.", ctx.Engine.itemName(itemID)), nil)
		return 0, false
	}
	qty := have
	if len(ctx.Args) >= 2 {
		q, err := strconv.Atoi(ctx.Args[1])
		if err != nil || q < 0 {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "claim_error", fmt.Sprintf("Invalid quantity %q.", ctx.Args[1]), nil)
			return 0, false
		}
		if q > 0 && q < qty {
			qty = q
		}
	}
	taken := ctx.World.SubItem(pl, itemID, qty)
	_ = ctx.World.AddItem(ctx.Who, itemID, taken)
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "claim",
		fmt.Sprintf("Claimed %d %s.", taken, ctx.Engine.itemName(itemID)),
		map[string]any{"item": itemID.Code(), "qty": taken})
	return 0, true
}

// cmdDefault implements DEFAULT <target...> to clear explicit attitudes toward
// targets (reverting to default stance) (olympia/perm.c:v_default).
func cmdDefault(ctx *Context) (int, bool) {
	if len(ctx.Args) == 0 {
		ctx.World.ClearAllAttitudes(ctx.Who)
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "attitude_default", "Cleared all explicit attitudes.", nil)
		return 0, true
	}
	for _, arg := range ctx.Args {
		if strings.EqualFold(arg, "monster") || strings.EqualFold(arg, "monsters") {
			_ = ctx.World.SetAttitude(ctx.Who, world.MonsterAttID, model.AttNone)
			continue
		}
		if nat := ctx.World.FindNation(arg); nat != id.Zero {
			_ = ctx.World.SetAttitude(ctx.Who, nat, model.AttNone)
			continue
		}
		if eid, err := id.ParseBracketed(arg); err == nil {
			_ = ctx.World.SetAttitude(ctx.Who, eid, model.AttNone)
			continue
		}
		ctx.Engine.emit(ctx.Who, model.EventOrder, "attitude_warn", fmt.Sprintf("Unknown target %q for default.", arg), nil)
	}
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "attitude_default", "Reset attitudes to default.", nil)
	return 0, true
}

// cmdContact implements CONTACT <target...> to add entities to Char.Contact
// (olympia/c1.c:v_contact).
func cmdContact(ctx *Context) (int, bool) {
	we, ok := ctx.World.Get(ctx.Who)
	if !ok || we.Char == nil {
		return 0, false
	}
	if len(ctx.Args) == 0 {
		we.Char.Contact = nil
		ctx.Engine.emit(ctx.Who, model.EventGeneral, "contact_clear", "Cleared contact list.", nil)
		return 0, true
	}
	for _, arg := range ctx.Args {
		eid, err := id.ParseBracketed(arg)
		if err != nil {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "contact_warn", fmt.Sprintf("Invalid contact %q.", arg), nil)
			continue
		}
		if _, ok := ctx.World.Get(eid); !ok {
			ctx.Engine.emit(ctx.Who, model.EventOrder, "contact_warn", fmt.Sprintf("Contact %s not found.", eid), nil)
			continue
		}
		if !slices.Contains(we.Char.Contact, eid) {
			we.Char.Contact = append(we.Char.Contact, eid)
		}
	}
	id.Sort(we.Char.Contact)
	ctx.Engine.emit(ctx.Who, model.EventGeneral, "contact", "Updated contact list.", nil)
	return 0, true
}

// cmdEmote implements EMOTE <text...> emitting a location-scoped event to all
// players with units in the same location.
func cmdEmote(ctx *Context) (int, bool) {
	if len(ctx.Args) == 0 {
		ctx.Engine.emit(ctx.Who, model.EventOrder, "emote_error", "EMOTE requires text.", nil)
		return 0, false
	}
	text := strings.Join(ctx.Args, " ")
	locID := ctx.World.Subloc(ctx.Who)
	var aud []id.EntityID
	if pl := ctx.World.Player(ctx.Who); pl != id.Zero {
		aud = append(aud, pl)
	}
	if locID != id.Zero {
		for _, ch := range ctx.World.AllCharHere(locID) {
			if pl := ctx.World.Player(ch); pl != id.Zero && !slices.Contains(aud, pl) {
				aud = append(aud, pl)
			}
		}
	}
	id.Sort(aud)
	ctx.World.Emit(model.Event{
		Category: model.EventGeneral,
		Code:     "emote",
		Actor:    ctx.Who,
		Location: locID,
		Audience: aud,
		Message:  text,
	})
	return 0, true
}
