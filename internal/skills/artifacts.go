// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
)

// usableSkill reports whether USE can run sk, for Speed Use artifacts
// (find_use_entry in olympia/use.c).
func usableSkill(sk id.EntityID) bool {
	_, ok := useTable[sk]
	return ok
}

// GenerateOneTreasure gives monster one random treasure
// (olympia/quest.c:generate_one_treasure).
func GenerateOneTreasure(e *sim.Engine, monster id.EntityID) error {
	return e.World.GenerateOneTreasure(monster, usableSkill)
}

// GenerateTreasure gives a monster stack treasure in proportion to its
// strength divided by divisor (olympia/quest.c:generate_treasure).
func GenerateTreasure(e *sim.Engine, unit id.EntityID, divisor int) error {
	_, err := e.World.GenerateTreasure(unit, divisor, usableSkill)
	return err
}

// CreateRandomArtifact makes a random artifact for holder
// (olympia/artifacts.c:create_random_artifact).
//
// SIMPLIFIED: the GM's immediate ARTIFACT command (v_make_artifact) waits
// for the GM tools in Phase 8; treasure and tests call this directly.
func CreateRandomArtifact(e *sim.Engine, holder id.EntityID) (*model.Entity, error) {
	return e.World.CreateRandomArtifact(holder, usableSkill)
}

// artFail reports a failed artifact use.
func artFail(ctx *sim.Context, code, msg string) bool {
	ctx.Engine.Emit(ctx.Who, model.EventSkill, code, msg, nil)
	return false
}

// artifactSpent reports an artifact that has run out of charges and
// destroys it.
func artifactSpent(ctx *sim.Context, item id.EntityID, a *model.Artifact) bool {
	if a.Uses >= 1 {
		return false
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "artifact_vanishes",
		fmt.Sprintf("Nothing happens. %s vanishes!", entityName(ctx.World, item)), nil)
	ctx.World.DestroyUniqueItem(ctx.Who, item)
	return true
}

// spendCharge uses one charge and reports when the artifact vanishes.
func spendCharge(ctx *sim.Context, item id.EntityID) {
	name := entityName(ctx.World, item)
	if ctx.World.UseArtifactCharge(ctx.Who, item) {
		ctx.Engine.Emit(ctx.Who, model.EventSkill, "artifact_vanishes", fmt.Sprintf("%s vanishes.", name), nil)
	}
}

// moveStackTo takes who and the units beneath him out of any stack and
// puts them at dest (olympia/move.c:move_stack).
func moveStackTo(e *sim.Engine, who, dest id.EntityID) bool {
	w := e.World
	if w.StackParent(who) != id.Zero {
		_ = w.Unstack(who)
	}
	if err := w.SetWhere(who, dest); err != nil {
		return false
	}
	for _, m := range w.StackMembers(who) {
		w.TouchLoc(m)
	}
	w.ClearContacts(who)
	return true
}

// useArtifact runs USE <artifact> [target] (olympia/use.c:v_use_item, the
// ART_*+100 cases, and olympia/artifacts.c).
func useArtifact(ctx *sim.Context, item id.EntityID, a *model.Artifact) (int, bool) {
	switch a.Type {
	case model.ArtDestroy:
		return useArtDestroy(ctx, item, a)
	case model.ArtPower:
		return usePowerJewel(ctx, item, a)
	case model.ArtSummonAid:
		return useSummonAid(ctx, item, a)
	case model.ArtTeleport:
		return useArtTeleport(ctx, item, a)
	case model.ArtOrb, model.ArtPen:
		return useArtOrb(ctx, item, a)
	case model.ArtCrown:
		return useArtCrown(ctx, item, a)
	case model.ArtProtFaery:
		return useFaeryArtifact(ctx, item, a)
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "use_item_nothing", "Nothing happens.", nil)
	return 0, false
}

// useFaeryArtifact uses an Elfstone (ArtProtFaery) to reopen a closed Faery
// hill from inside or summon a closed Faery hill to an overworld wilderness
// province (olympia/faery.c:v_use_faery_artifact).
func useFaeryArtifact(ctx *sim.Context, item id.EntityID, a *model.Artifact) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if a.Uses < 1 {
		e.Emit(who, model.EventSkill, "faery_stone_vanished",
			fmt.Sprintf("%s gives off a blinding glow and suddenly vanishes!", entityName(w, item)),
			map[string]any{"item": item.Code()})
		w.DestroyUniqueItem(who, item)
		return 0, false
	}
	a.Uses--

	here := w.Subloc(who)
	if he, ok := w.Get(here); ok && he.Subkind == model.SubFaeryHill {
		if !sim.IsFaeryHillOpen(w, here) {
			e.Emit(who, model.EventSkill, "faery_hill_reopened",
				fmt.Sprintf("%s glows brightly and the way to Faery is opened.", entityName(w, item)),
				map[string]any{"item": item.Code(), "hill": here.Code()})
			sim.OpenFaeryHill(e, here)
		} else {
			e.Emit(who, model.EventSkill, "faery_stone_glow",
				fmt.Sprintf("%s glows briefly, but nothing happens.", entityName(w, item)),
				map[string]any{"item": item.Code()})
		}
		return 0, true
	}
	sim.LinkOpener(e, who, here)
	return 0, true
}

// useFaeryStone implements the legacy #if 0 UseKeyFaeryStone item handler
// behind World.System.AllowFaeryStone (olympia/faery.c:v_use_faery_stone).
func useFaeryStone(ctx *sim.Context, item id.EntityID) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !w.System.AllowFaeryStone {
		e.Emit(who, model.EventSkill, "use_item_nothing", "Nothing happens.", nil)
		return 0, false
	}
	ie, ok := w.Get(item)
	if !ok || ie.Item == nil || ie.Item.Magic == nil || ie.Item.Magic.OrbUseCount < 1 {
		e.Emit(who, model.EventSkill, "faery_stone_vanished",
			"The stone gives off a blinding glow and suddenly vanishes!",
			map[string]any{"item": item.Code()})
		w.DestroyUniqueItem(who, item)
		return 0, false
	}
	ie.Item.Magic.OrbUseCount--

	here := w.Subloc(who)
	if he, ok := w.Get(here); ok && he.Subkind == model.SubFaeryHill {
		if !sim.IsFaeryHillOpen(w, here) {
			e.Emit(who, model.EventSkill, "faery_hill_reopened",
				"The stone glows brightly and the way to Faery is opened.",
				map[string]any{"item": item.Code(), "hill": here.Code()})
			sim.OpenFaeryHill(e, here)
		} else {
			e.Emit(who, model.EventSkill, "faery_stone_glow",
				"The stone glows briefly, but nothing happens.",
				map[string]any{"item": item.Code()})
		}
		return 0, true
	}
	sim.LinkOpener(e, who, here)
	return 0, true
}

// useArtDestroy destroys every beast of the artifact's kind in the
// province (olympia/artifacts.c:v_art_destroy).
func useArtDestroy(ctx *sim.Context, item id.EntityID, a *model.Artifact) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if artifactSpent(ctx, item, a) {
		return 0, true
	}
	kind := id.EntityID(a.Param1)
	where := w.Province(w.Subloc(who))
	e.EmitLocation(where, who, model.EventSkill, "art_destroy_glow", "A golden glow suffuses the province.", nil)
	killed := 0
	for _, n := range w.AllHere(where) {
		if qty := w.HasItem(n, kind); qty > 0 {
			w.SubItem(n, kind, qty)
			killed += qty
			e.Emit(n, model.EventSkill, "art_destroy_vanished", fmt.Sprintf("%d %s vanished!", qty, e.ItemName(kind)), nil)
		}
		if ne, ok := w.Get(n); ok && ne.Kind == model.KindChar && ne.Subkind == model.SubNI && ne.Char.UnitItem == kind {
			killed++
			e.KillChar(n, id.Zero)
		}
	}
	e.Emit(who, model.EventSkill, "art_destroy_done", fmt.Sprintf("Destroyed %d %s.", killed, e.ItemName(kind)),
		map[string]any{"kind": kind.Code(), "qty": killed})
	spendCharge(ctx, item)
	return 0, true
}

// usePowerJewel adds piety to a priest, aura to a magician, or health to
// anyone else (olympia/artifacts.c:v_power_jewel).
func usePowerJewel(ctx *sim.Context, item id.EntityID, a *model.Artifact) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if artifactSpent(ctx, item, a) {
		return 0, true
	}
	ch, _ := w.Get(who)
	switch {
	case priestOf(e, who) != id.Zero:
		if ch.Char.Religion == nil {
			ch.Char.Religion = &model.CharReligion{}
		}
		ch.Char.Religion.Piety += a.Param1
		e.Emit(who, model.EventSkill, "power_jewel_piety", "A golden glow suffuses your being. You feel the hand of your god.",
			map[string]any{"piety": a.Param1})
	case w.IsMagician(who):
		w.AddAura(who, a.Param1)
		e.Emit(who, model.EventSkill, "power_jewel_aura", "A golden glow suffuses your being. You feel charged with power!",
			map[string]any{"aura": a.Param1})
	case ch.Char.Health < 100:
		ch.Char.Health = min(ch.Char.Health+a.Param1, 100)
		e.Emit(who, model.EventSkill, "power_jewel_health", "A golden glow suffuses your being. You feel healing suffuse your body!",
			map[string]any{"health": ch.Char.Health})
	default:
		e.Emit(who, model.EventSkill, "power_jewel_wasted", "A golden glow suffuses your being. You feel a vague sense of loss.", nil)
	}
	spendCharge(ctx, item)
	return 0, true
}

// useSummonAid brings the artifact's troops to its user
// (olympia/artifacts.c:v_summon_aid).
func useSummonAid(ctx *sim.Context, item id.EntityID, a *model.Artifact) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if artifactSpent(ctx, item, a) {
		return 0, true
	}
	kind := id.EntityID(a.Param1)
	_ = w.AddItem(who, kind, a.Param2)
	e.Emit(who, model.EventSkill, "summon_aid", fmt.Sprintf("A bright yellow light momentarily blinds you. You are now accompanied by %d %s.",
		a.Param2, e.ItemName(kind)), map[string]any{"item": kind.Code(), "qty": a.Param2})
	spendCharge(ctx, item)
	return 0, true
}

// useArtTeleport moves its user's stack to any location, if the stack
// weighs no more than the artifact's limit (olympia/artifacts.c:v_art_teleport).
func useArtTeleport(ctx *sim.Context, item id.EntityID, a *model.Artifact) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	dest, ok := parseEntityArg(ctx.Args, 1)
	if !ok || !w.IsLocOrShip(dest) {
		return 0, artFail(ctx, "art_teleport_no_loc", fmt.Sprintf("There is no location %s.", strings.Join(ctx.Args[1:], " ")))
	}
	if artifactSpent(ctx, item, a) {
		return 0, true
	}
	if w.StackWeights(who).TotalWeight > a.Param1 {
		return 0, artFail(ctx, "art_hums", fmt.Sprintf("%s hums briefly but nothing happens.", entityName(w, item)))
	}
	from := w.Subloc(who)
	if !moveStackTo(e, who, dest) {
		return 0, artFail(ctx, "art_hums", fmt.Sprintf("%s hums briefly but nothing happens.", entityName(w, item)))
	}
	e.Emit(who, model.EventSkill, "art_teleport", fmt.Sprintf("A bright yellow light momentarily blinds you. Arrived at %s.", dest),
		map[string]any{"from": from.Code(), "to": dest.Code()})
	spendCharge(ctx, item)
	return 0, true
}

// useArtOrb shows the province where a location, character, or unique item
// is (olympia/artifacts.c:v_art_orb).
func useArtOrb(ctx *sim.Context, item id.EntityID, a *model.Artifact) (int, bool) {
	w := ctx.World
	if artifactSpent(ctx, item, a) {
		return 0, true
	}
	target, _ := parseEntityArg(ctx.Args, 1)
	where := id.Zero
	if te, ok := w.Get(target); ok {
		switch te.Kind {
		case model.KindLoc, model.KindChar:
			where = w.Province(target)
		case model.KindItem:
			if te.Item != nil && te.Item.WhoHas != id.Zero {
				where = w.Province(te.Item.WhoHas)
			}
		}
	}
	if where == id.Zero {
		return 0, artFail(ctx, "art_hums", fmt.Sprintf("%s hums briefly but nothing happens.", entityName(w, item)))
	}
	emitVision(ctx, "art_orb_vision", where)
	alertPalantirScry(ctx.Engine, ctx.Who, where)
	spendCharge(ctx, item)
	return 0, true
}

// useArtCrown takes control of a beast of the crown's kind in the same
// place (olympia/artifacts.c:v_art_crown).
func useArtCrown(ctx *sim.Context, item id.EntityID, a *model.Artifact) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if artifactSpent(ctx, item, a) {
		return 0, true
	}
	target, _ := parseEntityArg(ctx.Args, 1)
	te, ok := w.Get(target)
	if !ok || te.Kind != model.KindChar || w.Subloc(target) != w.Subloc(who) {
		return 0, artFail(ctx, "art_crown_nothing", "You are momentarily blinded by a flash of yellow light. Nothing happens.")
	}
	// A failed command still spends the charge when the target is here
	// but of the wrong kind, as in C.
	if te.Char.UnitItem == id.EntityID(a.Param1) && w.Player(who) != id.Zero {
		_ = w.SetLord(target, w.Player(who))
		if te.Misc == nil {
			te.Misc = &model.Misc{}
		}
		te.Misc.CmdAllow = "r"
		te.Char.BreakPoint = 0
		e.Emit(who, model.EventSkill, "art_crown_joins", fmt.Sprintf("%s joins your faction.", entityName(w, target)),
			map[string]any{"target": target.Code()})
	}
	spendCharge(ctx, item)
	return 0, true
}

// useSpecialStaff tells a magician or priest how far away the other parts
// of the Staff of the Sun in his region are (olympia/use.c:v_use_special_staff).
func useSpecialStaff(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	reg := w.Region(who)
	sys := w.System
	if (w.CurAura(who) < 1 && !hasPiety(e, who, 1)) ||
		(reg != id.Zero && (reg == sys.FaeryRegion || reg == sys.HadesRegion || reg == sys.CloudRegion)) {
		e.Emit(who, model.EventSkill, "use_item_nothing", "Nothing special happens.", nil)
		return 0, false
	}
	found := false
	for _, staff := range w.BySubkind(model.SubSpecialStaff) {
		if staff.Item == nil || staff.Item.WhoHas == id.Zero || staff.Item.WhoHas == who || w.Region(staff.Item.WhoHas) != reg {
			continue
		}
		dist := w.LOSProvinceDistance(who, staff.Item.WhoHas)
		e.Emit(who, model.EventSkill, "staff_sensed",
			fmt.Sprintf("You sense another part of the staff %d province(s) away.", dist), map[string]any{"distance": dist})
		found = true
	}
	if !found {
		e.Emit(who, model.EventSkill, "use_item_nothing", "Nothing special happens.", nil)
		return 0, false
	}
	return 0, true
}

// artifactDescription describes an artifact's enchantment
// (artifact_names and artifact_identify in olympia/artifacts.c).
func artifactDescription(e *sim.Engine, a *model.Artifact) string {
	w := e.World
	name := func(n int) string { return entityName(w, id.EntityID(n)) }
	sub := func(n int) string { return model.Subkind(n).String() }
	switch a.Type {
	case model.ArtCombat:
		parts := []string{"personal melee attack", "personal missile attack", "personal special attack",
			"commanded men melee attack", "commanded men missile attack", "commanded men special attack",
			"personal melee defense", "personal missile defense", "personal special defense",
			"commanded men melee defense", "commanded men missile defense", "commanded men special defense"}
		var on []string
		for i, p := range parts {
			if a.Param2&(1<<i) != 0 {
				on = append(on, p)
			}
		}
		return fmt.Sprintf("Combat Artifact, +%d, affects: %s.", a.Param1, strings.Join(on, ", "))
	case model.ArtCtlMen:
		return fmt.Sprintf("Leadership of Men, +%d%%.", a.Param1)
	case model.ArtCtlBeasts:
		return fmt.Sprintf("Control Beasts, +%d%%.", a.Param1)
	case model.ArtSafety:
		return fmt.Sprintf("Safety from Attack from %s.", name(a.Param1))
	case model.ArtImprvAtt:
		return fmt.Sprintf("Improved Attack, %s, +%d%%.", name(a.Param2), a.Param1)
	case model.ArtImprvDef:
		return fmt.Sprintf("Improved Defense, %s, +%d%%.", name(a.Param2), a.Param1)
	case model.ArtSafeSea:
		return "Safety at Sea."
	case model.ArtTerrain:
		return fmt.Sprintf("Defensive Terrain Enchantment in %s, +%d%%.", sub(a.Param2), a.Param1)
	case model.ArtFastTerr:
		return fmt.Sprintf("Fast Terrain in %s, +%d day(s).", sub(a.Param2), a.Param1)
	case model.ArtSpeedUse:
		return fmt.Sprintf("Speed Use of %s by %d day(s).", w.SkillName(id.EntityID(a.Param2)), a.Param1)
	case model.ArtProtHades:
		return "Hellring."
	case model.ArtProtFaery:
		return "Elfstone."
	case model.ArtWorkers:
		return fmt.Sprintf("Hard Workers, +%d%% effort.", a.Param1)
	case model.ArtIncome:
		return fmt.Sprintf("Increased Income in %s, +%d%%.", sub(a.Param2), a.Param1)
	case model.ArtLearning:
		return fmt.Sprintf("Fast Learning, +%d day(s).", a.Param1)
	case model.ArtTeaching:
		return fmt.Sprintf("Fast Teaching, +%d day(s).", a.Param1)
	case model.ArtTraining:
		return fmt.Sprintf("Fast Training of %s.", name(a.Param1))
	case model.ArtDestroy:
		return fmt.Sprintf("Destroy Monster: %s, %d charges.", name(a.Param1), a.Uses)
	case model.ArtSkill:
		return fmt.Sprintf("Grant Skill: %s.", w.SkillName(id.EntityID(a.Param1)))
	case model.ArtFlying:
		return fmt.Sprintf("Flying, %d weight.", a.Param1)
	case model.ArtProtSkill:
		return fmt.Sprintf("Protection from Skill: %s.", w.SkillName(id.EntityID(a.Param1)))
	case model.ArtShieldProv:
		return "Shield Location."
	case model.ArtRiding:
		return fmt.Sprintf("Riding, %d weight.", a.Param1)
	case model.ArtPower:
		return fmt.Sprintf("Power Jewel, +%d aura/piety, %d charge(s).", a.Param1, a.Uses)
	case model.ArtSummonAid:
		return fmt.Sprintf("Summon Aid, %d %s, %d charges.", a.Param2, name(a.Param1), a.Uses)
	case model.ArtMaintenance:
		return fmt.Sprintf("Reduced Maintenance, %d%%.", a.Param1)
	case model.ArtBargain:
		return fmt.Sprintf("Improve Bargaining, %d%%.", a.Param1)
	case model.ArtWeightless:
		return fmt.Sprintf("Weightlessness, %d weight.", a.Param1)
	case model.ArtHealing:
		return fmt.Sprintf("Increased Healing, +%d health points.", a.Param1)
	case model.ArtSickness:
		return "Protection from Sickness."
	case model.ArtRestore:
		return fmt.Sprintf("Restore Life, %d charges.", a.Uses)
	case model.ArtTeleport:
		return fmt.Sprintf("Teleport, %d weight, %d charges.", a.Param1, a.Uses)
	case model.ArtAuraculum:
		return fmt.Sprintf("Auraculum belonging to %s, +%d aura.", name(a.Param1), a.Param2)
	case model.ArtOrb:
		return fmt.Sprintf("Orb of Scrying, %d charges.", a.Uses)
	case model.ArtCrown:
		return fmt.Sprintf("Crown of Control over %s, %d charges.", name(a.Param1), a.Uses)
	case model.ArtCarry:
		return fmt.Sprintf("Carry Great Loads, +%d weight.", a.Param1)
	case model.ArtPen:
		return fmt.Sprintf("The Pen Crown: (+%d, +%d) in combat, %d uses as an Orb of Scrying.", a.Param1, a.Param2, a.Uses)
	}
	return "No enchantment."
}

// cmdIdentifyStart implements IDENTIFY <artifact>: read the runes of an
// artifact the noble carries. Auraculums, obscured artifacts, and one
// artifact in five (by id) cannot be read (olympia/artifacts.c:v_identify).
func cmdIdentifyStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target, _ := parseEntityArg(ctx.Args, 0)
	a := w.ArtifactOf(target)
	if a == nil || w.HasItem(who, target) < 1 || a.Type == model.ArtAuraculum ||
		w.GetEffect(target, model.EffectObscureArtifact, 0) != 0 || target%5 == 0 {
		e.Emit(who, model.EventSkill, "identify_failed", "You are unable to identify that item.", nil)
		return 0, true
	}
	e.Emit(who, model.EventSkill, "identify_done",
		"You carefully read the runes on this artifact and identify it as: "+artifactDescription(e, a),
		map[string]any{"item": target.Code(), "type": int(a.Type), "param1": a.Param1, "param2": a.Param2, "uses": a.Uses})
	return 0, true
}
