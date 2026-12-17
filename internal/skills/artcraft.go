// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Artifact construction [3100] spells (olympia/art.c).

// forgeArtGold is the gold a forged weapon, armor, or bow costs
// (olympia/art.c:v_forge_art_x).
const forgeArtGold = 500

// Keys the artifact construction spells keep in model.Command.Data.
const (
	dataArtTarget = "art_target" // the artifact or character the spell is cast on
)

// useAura is the aura the running USE skill costs (skill_aura).
func useAura(ctx *sim.Context) int {
	if def := skillDef(ctx.Engine, ctx.Cmd.UseSkill); def != nil {
		return def.Piety
	}
	return 0
}

// chargeUseAura charges the running skill's aura and reports it.
func chargeUseAura(ctx *sim.Context) bool {
	aura := useAura(ctx)
	if !chargeAura(ctx.Engine, ctx.Who, aura) {
		return false
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "aura_used",
		fmt.Sprintf("Used %d aura casting this spell.", aura), map[string]any{"aura": aura})
	return true
}

// setArtTarget remembers the spell's target for the finish.
func setArtTarget(ctx *sim.Context, target id.EntityID) {
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataArtTarget] = int(target)
}

// artRnd returns a random number in [low, high] (olympia/rnd.c:rnd).
func artRnd(w *world.World, low, high int) int {
	n, err := w.System.RNG.Range(low, high)
	if err != nil {
		return low
	}
	return n
}

// isUniqueArtifact reports whether item is a unique item with an enchantment.
func isUniqueArtifact(w *world.World, item id.EntityID) bool {
	ent, ok := w.Get(item)
	return ok && ent.Item != nil && ent.Item.WhoHas != id.Zero && ent.Item.Artifact != nil
}

func artTarget(ctx *sim.Context) id.EntityID {
	return id.EntityID(ctx.Cmd.Data[dataArtTarget])
}

// heldArtifact checks that the caster holds target and that it is an
// artifact, reporting why not with verb ("destroy", "mutate").
func heldArtifact(ctx *sim.Context, target id.EntityID, verb string) (*model.Artifact, bool) {
	w := ctx.World
	if target == id.Zero || w.HasItem(ctx.Who, target) < 1 {
		return nil, artFail(ctx, "art_not_held", fmt.Sprintf("%s does not have %s.", ctx.Who, target))
	}
	a := w.ArtifactOf(target)
	if a == nil {
		return nil, artFail(ctx, "art_not_artifact",
			fmt.Sprintf("Cannot %s %s with this spell.", verb, entityName(w, target)))
	}
	return a, true
}

// --- Detect Artifact [3101] (v_detect_arts, d_detect_arts) ---

// inMagicDeadRegion reports whether who is in Faery, Hades, or the Cloudlands,
// where the spell does not work.
func inMagicDeadRegion(w *world.World, who id.EntityID) bool {
	reg := w.Region(who)
	sys := w.System
	return reg != id.Zero && (reg == sys.FaeryRegion || reg == sys.HadesRegion || reg == sys.CloudRegion)
}

func startDetectArts(ctx *sim.Context) (int, bool) {
	if inMagicDeadRegion(ctx.World, ctx.Who) {
		return 0, artFail(ctx, "detect_arts_region", "Your magic does not work in this place.")
	}
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "detect_arts_start", "Will attempt to detect artifacts.", nil)
	return ctx.Cmd.Wait, true
}

func finishDetectArts(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if inMagicDeadRegion(w, who) {
		return true, artFail(ctx, "detect_arts_region", "Your magic does not work in this place.")
	}
	if !chargeUseAura(ctx) {
		return true, false
	}
	dist, found := nearestArtifact(w, who)
	if !found {
		e.Emit(who, model.EventSkill, "detect_arts_none", "The nearest artifact is very distant.", nil)
		return true, true
	}
	plural := "s"
	if dist == 1 {
		plural = ""
	}
	e.Emit(who, model.EventSkill, "detect_arts_done",
		fmt.Sprintf("The nearest artifact is %d province%s away.", dist, plural),
		map[string]any{"distance": dist})
	return true, true
}

// nearestArtifact returns the distance in provinces from who to the nearest
// artifact outside Faery, Hades, and the Cloudlands whose holder has not
// concealed it (olympia/art.c:find_nearest_artifact).
//
// INTENT: find_nearest_artifact returns 9999 when no artifact is found, which
// d_detect_arts prints as "9999 provinces away"; its -1 result is meant for
// "very distant", so no artifact at all reports that. It also measures
// artifacts nobody holds from province 0; only held artifacts are counted.
func nearestArtifact(w *world.World, who id.EntityID) (int, bool) {
	if inMagicDeadRegion(w, who) {
		return 0, false
	}
	best, found := 0, false
	for _, art := range w.BySubkind(model.SubMagicArtifact) {
		if art.Item == nil || art.Item.Artifact == nil || art.Item.WhoHas == id.Zero {
			continue
		}
		holder := art.Item.WhoHas
		if inMagicDeadRegion(w, holder) || w.GetEffect(holder, model.EffectConcealArtifacts, 0) != 0 {
			continue
		}
		if d := w.LOSProvinceDistance(holder, who); !found || d < best {
			best, found = d, true
		}
	}
	return best, found
}

// --- Reveal Artifacts [3102] and Conceal Artifacts [3132] ---
// (v_reveal_arts, d_reveal_arts, v_conceal_arts, d_conceal_arts)

func startCharSpell(code, msg string) func(ctx *sim.Context) (int, bool) {
	return func(ctx *sim.Context) (int, bool) {
		target, _ := parseEntityArg(ctx.Args, 0)
		if !castCheckCharHere(ctx.Engine, ctx.Who, target) {
			return 0, artFail(ctx, "cast_bad_target", "Cannot cast on that target.")
		}
		setArtTarget(ctx, target)
		ctx.Engine.Emit(ctx.Who, model.EventSkill, code, fmt.Sprintf(msg, entityName(ctx.World, target)), nil)
		return ctx.Cmd.Wait, true
	}
}

// finishCharSpell checks the target is still in range and charges aura.
func finishCharSpell(ctx *sim.Context) (id.EntityID, bool) {
	target := artTarget(ctx)
	if !castCheckCharHere(ctx.Engine, ctx.Who, target) {
		return id.Zero, artFail(ctx, "cast_bad_target", "Cannot cast on that target.")
	}
	if !chargeUseAura(ctx) {
		return id.Zero, false
	}
	return target, true
}

func finishRevealArts(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target, ok := finishCharSpell(ctx)
	if !ok {
		return true, false
	}
	w.ResetCastWhere(who)
	var found []string
	if w.GetEffect(target, model.EffectConcealArtifacts, 0) == 0 {
		ent, _ := w.Get(target)
		for _, it := range ent.Items {
			if it.Qty > 0 && isUniqueArtifact(w, it.Item) {
				found = append(found, it.Item.Code())
				e.Emit(who, model.EventSkill, "reveal_arts_found",
					fmt.Sprintf("%s is carrying an artifact %s.", entityName(w, target), entityName(w, it.Item)),
					map[string]any{"target": target.Code(), "item": it.Item.Code()})
			}
		}
	}
	if len(found) == 0 {
		e.Emit(who, model.EventSkill, "reveal_arts_none",
			fmt.Sprintf("%s is carrying no artifacts.", entityName(w, target)),
			map[string]any{"target": target.Code()})
	}
	return true, true
}

func finishConcealArts(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target, ok := finishCharSpell(ctx)
	if !ok {
		return true, false
	}
	if err := w.AddEffect(target, model.Effect{Type: model.EffectConcealArtifacts, Days: 30, Data: 1}); err != nil {
		return true, artFail(ctx, "spell_failed", "For some odd reason, your spell fails.")
	}
	e.Emit(who, model.EventSkill, "conceal_arts_done",
		fmt.Sprintf("%s now has artifacts concealed for 30 days.", entityName(w, target)),
		map[string]any{"target": target.Code()})
	w.ResetCastWhere(who)
	return true, true
}

// --- Destroy artifact [3103] (v_destroy_art, d_destroy_art) ---

func startDestroyArt(ctx *sim.Context) (int, bool) {
	target, _ := parseEntityArg(ctx.Args, 0)
	a, ok := heldArtifact(ctx, target, "destroy")
	if !ok || !auraculumDestroyableHere(ctx, target, a) {
		return 0, false
	}
	setArtTarget(ctx, target)
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "destroy_art_start",
		fmt.Sprintf("Attempt to destroy %s.", entityName(ctx.World, target)), nil)
	return ctx.Cmd.Wait, true
}

func finishDestroyArt(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := artTarget(ctx)
	a, ok := heldArtifact(ctx, target, "destroy")
	if !ok || !auraculumDestroyableHere(ctx, target, a) {
		return true, false
	}
	if !chargeUseAura(ctx) {
		return true, false
	}
	aura := destroyedArtifactAura(w, a)
	w.AddAura(who, aura)
	e.Emit(who, model.EventSkill, "destroy_art_done",
		fmt.Sprintf("You gain %d aura from the destroyed artifact.", aura),
		map[string]any{"item": target.Code(), "aura": aura})
	name := entityName(w, target)
	maker := id.EntityID(a.Param1)
	bound := w.System.AuraculumBound && a.Type == model.ArtAuraculum
	w.DestroyUniqueItem(who, target)
	if bound {
		killAuraculumMaker(ctx, maker, name)
	}
	return true, true
}

// auraculumDestroyableHere refuses to destroy an auraculum outside the
// province where it was forged when World.System.AuraculumBound is set.
// An auraculum whose forge province is unknown may be destroyed anywhere.
//
// INTENT: doc/r.texi "Forge auraculum" says "An auraculum may only be
// destroyed in the province in which it was created";
// olympia/art.c:d_destroy_art destroys it anywhere and never records where
// it was made. The owner chose a GM option, off by default (#50).
func auraculumDestroyableHere(ctx *sim.Context, target id.EntityID, a *model.Artifact) bool {
	w := ctx.World
	if !w.System.AuraculumBound || a.Type != model.ArtAuraculum || a.ForgedIn == id.Zero ||
		w.Province(ctx.Who) == a.ForgedIn {
		return true
	}
	return artFail(ctx, "destroy_art_auraculum_province",
		fmt.Sprintf("%s may only be destroyed in %s, where it was forged.",
			entityName(w, target), entityName(w, a.ForgedIn)))
}

// killAuraculumMaker kills the living noble who forged a destroyed
// auraculum. The caster still gains the aura invested in it, as Destroy
// artifact [3103] promises for any artifact.
//
// INTENT: doc/r.texi "Forge auraculum" says the auraculum's "destruction
// would deal him an instant, fatal blow"; olympia/art.c:d_destroy_art only
// refunds aura. The owner chose a GM option, off by default (#50).
func killAuraculumMaker(ctx *sim.Context, maker id.EntityID, item string) {
	e, w := ctx.Engine, ctx.World
	ent, ok := w.Get(maker)
	if !ok || ent.Kind != model.KindChar || e.KillChar == nil {
		return
	}
	e.Emit(maker, model.EventSkill, "auraculum_destroyed",
		fmt.Sprintf("%s has been destroyed, and the aura bound into it is torn from %s!",
			item, entityName(w, maker)),
		map[string]any{"maker": maker.Code()})
	e.KillChar(maker, id.Zero)
}

// destroyedArtifactAura is the aura a mage recovers from destroying a.
//
// INTENT: olympia/art.c:d_destroy_art picks the aura with a chain of plain
// "if"s and decides combat artifacts by any combat bit in Param2, which an
// auraculum's Param2 (twice its aura) or another type's parameter can set;
// the later cases only override it by luck. The cases are meant to be
// exclusive by type, and doc/r.texi "Destroy artifact" says the caster never
// regains more than was invested: a combat artifact returns its aura
// (Param1/5), an auraculum the aura invested (Param2/2), a palantir up to
// its 8, and anything else 1-20. It also reports the caster's whole current
// aura as the amount gained; the amount gained is reported.
func destroyedArtifactAura(w *world.World, a *model.Artifact) int {
	var aura int
	switch a.Type {
	case model.ArtCombat:
		aura = a.Param1 / 5
	case model.ArtAuraculum:
		aura = a.Param2 / 2
	case model.ArtOrb:
		aura = artRnd(w, 1, 8)
	default:
		aura = artRnd(w, 1, 20)
	}
	return min(aura, 20)
}

// --- Deep Identify [3104] (v_deep_identify) ---

// startDeepIdentify charges aura and identifies at once, as in C, where the
// spell has no finish and the caster then spends the use time.
func startDeepIdentify(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !chargeUseAura(ctx) {
		return 0, false
	}
	target, _ := parseEntityArg(ctx.Args, 0)
	a := w.ArtifactOf(target)
	if a == nil || w.HasItem(who, target) < 1 || w.GetEffect(target, model.EffectObscureArtifact, 0) != 0 {
		e.Emit(who, model.EventSkill, "identify_failed", "You are unable to identify that item.", nil)
		return ctx.Cmd.Wait, true
	}
	e.Emit(who, model.EventSkill, "identify_done",
		"You study the aura of this artifact and identify it as: "+artifactDescription(e, a),
		map[string]any{"item": target.Code(), "type": int(a.Type), "param1": a.Param1, "param2": a.Param2, "uses": a.Uses})
	return ctx.Cmd.Wait, true
}

// --- Forge auraculum [3130] (v_forge_aura, d_forge_aura) ---

func startForgeAura(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if m := w.EnsureMagic(who); m != nil && m.Auraculum != id.Zero {
		return 0, artFail(ctx, "forge_aura_once", fmt.Sprintf("%s may only be used once.", w.SkillName(ctx.Cmd.UseSkill)))
	}
	aura := max(parseIntArg(ctx.Args, 0, 1), 1)
	if !checkAura(e, who, aura) {
		return 0, false
	}
	if aura > w.MaxAura(who) {
		return 0, artFail(ctx, "forge_aura_max",
			fmt.Sprintf("The specified amount of aura exceeds the maximum aura level of %s.", who))
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicAura] = aura
	e.Emit(who, model.EventSkill, "forge_aura_start", "Attempt to forge an auraculum.", nil)
	return ctx.Cmd.Wait, true
}

func finishForgeAura(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	aura := ctx.Cmd.Data[dataMagicAura]
	if aura > w.MaxAura(who) {
		return true, artFail(ctx, "forge_aura_max",
			fmt.Sprintf("The specified amount of aura exceeds the maximum aura level of %s.", who))
	}
	if !chargeAura(e, who, aura) {
		return true, false
	}
	name := ""
	if len(ctx.Args) >= 2 {
		name = ctx.Args[1]
	} else {
		name = [...]string{"Gold ring", "Wooden staff", "Jeweled crown"}[artRnd(w, 1, 3)-1]
	}
	art, err := w.CreateUniqueItem(who, model.SubMagicArtifact, name)
	if err != nil {
		return true, artFail(ctx, "spell_failed", "Spell failed.")
	}
	art.Item.Weight = artRnd(w, 1, 3)
	art.Item.Artifact = &model.Artifact{Type: model.ArtAuraculum, Param1: int(who), Param2: aura * 2,
		ForgedIn: w.Province(who)}
	m := w.EnsureMagic(who)
	m.Auraculum = art.ID
	m.MaxAura -= aura
	e.Emit(who, model.EventSkill, "forge_aura_done", fmt.Sprintf("Created %s.", entityName(w, art.ID)),
		map[string]any{"item": art.ID.Code(), "aura": aura})
	for _, ch := range w.ByKind(model.KindChar) {
		if ch.ID != who && w.IsMagician(ch.ID) && w.HasAuraculum(ch.ID) != id.Zero {
			e.Emit(ch.ID, model.EventSkill, "auraculum_notice",
				fmt.Sprintf("%s has constructed an auraculum.", entityName(w, who)), nil)
		}
	}
	if learnSkill(e, who, SkillAdvSorcery) {
		e.Emit(who, model.EventSkill, "learned",
			fmt.Sprintf("Learned %s.", w.SkillName(SkillAdvSorcery)), map[string]any{"skill": SkillAdvSorcery.Code()})
	}
	return true, true
}

// --- Mutate Artifact [3131] (v_mutate_art, d_mutate_art) ---

// Mutating makes a random artifact, whose Speed Use pick reads useTable, so
// the entry is added here to avoid an initialization cycle.
func init() {
	useTable[3131] = useEntry{start: startMutateArt, finish: finishMutateArt}
}

func mutableArtifact(ctx *sim.Context, target id.EntityID) bool {
	a, ok := heldArtifact(ctx, target, "mutate")
	if !ok {
		return false
	}
	if a.Type == model.ArtCombat || a.Type == model.ArtAuraculum || a.Type == model.ArtOrb {
		return artFail(ctx, "mutate_immutable", fmt.Sprintf("%s is not a mutable artifact.", entityName(ctx.World, target)))
	}
	return true
}

func startMutateArt(ctx *sim.Context) (int, bool) {
	target, _ := parseEntityArg(ctx.Args, 0)
	if !mutableArtifact(ctx, target) {
		return 0, false
	}
	setArtTarget(ctx, target)
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "mutate_art_start",
		fmt.Sprintf("Attempt to mutate %s.", entityName(ctx.World, target)), nil)
	return ctx.Cmd.Wait, true
}

func finishMutateArt(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := artTarget(ctx)
	if !mutableArtifact(ctx, target) || !chargeUseAura(ctx) {
		return true, false
	}
	art, err := CreateRandomArtifact(e, who)
	if err != nil {
		return true, artFail(ctx, "spell_failed", "Spell failed.")
	}
	e.Emit(who, model.EventSkill, "mutate_art_done",
		fmt.Sprintf("%s mutates into %s!", entityName(w, target), entityName(w, art.ID)),
		map[string]any{"from": target.Code(), "to": art.ID.Code()})
	if w.System.LostArtifactTies == world.ArtifactTieTransfer {
		w.RetieArtifact(target, art.ID)
	}
	w.DestroyUniqueItem(who, target)
	return true, true
}

// --- Obscure Artifact [3133] and Remove Obscurity [3137] ---
// (v_obscure_art, d_obscure_art, v_unobscure_art, d_unobscure_art)

func startObscure(msg string) func(ctx *sim.Context) (int, bool) {
	return func(ctx *sim.Context) (int, bool) {
		target, _ := parseEntityArg(ctx.Args, 0)
		if target == id.Zero || ctx.World.HasItem(ctx.Who, target) < 1 {
			return 0, artFail(ctx, "obscure_not_held", msg)
		}
		setArtTarget(ctx, target)
		return ctx.Cmd.Wait, true
	}
}

func finishObscureArt(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := artTarget(ctx)
	if w.HasItem(who, target) < 1 {
		return true, artFail(ctx, "obscure_not_held", "You must possess an artifact to obscure it.")
	}
	if !chargeUseAura(ctx) {
		return true, false
	}
	if err := w.AddEffect(target, model.Effect{Type: model.EffectObscureArtifact, Days: -1, Data: 1}); err != nil {
		return true, artFail(ctx, "spell_failed", "For some odd reason, your spell fails.")
	}
	e.Emit(who, model.EventSkill, "obscure_art_done",
		fmt.Sprintf("%s is now permanently obscured.", entityName(w, target)), map[string]any{"item": target.Code()})
	return true, true
}

func finishUnobscureArt(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	target := artTarget(ctx)
	if w.HasItem(who, target) < 1 {
		return true, artFail(ctx, "obscure_not_held", "You must possess an artifact to remove an obscurity.")
	}
	if !chargeUseAura(ctx) {
		return true, false
	}
	w.DeleteEffect(target, model.EffectObscureArtifact, 0)
	e.Emit(who, model.EventSkill, "unobscure_art_done",
		fmt.Sprintf("Remove obscurity cast upon %s.", entityName(w, target)), map[string]any{"item": target.Code()})
	return true, true
}

// --- Forge magical weapon, armor, bow [3134-3136] (v_forge_art_x, d_forge_art_x) ---

// forgeArtKind is what each forge spell makes: the rare material it needs,
// the combat parts it improves, and its default name.
type forgeArtKind struct {
	rare  id.EntityID
	parts int
	name  string
}

var forgeArtKinds = map[id.EntityID]forgeArtKind{
	3134: {sim.ItemMithril, world.CANMelee, "enchanted sword"},
	3135: {sim.ItemMithril, world.CANMeleeD | world.CANMissileD | world.CANSpecialD, "enchanted armor"},
	3136: {sim.ItemMallornWood, world.CANMissile, "enchanted bow"},
}

// forgeArtReady checks the caster can pay for a forged artifact.
//
// INTENT: olympia/art.c tests the material with "!has_item(...) >= 1",
// which works only because !n is 0 or 1; a missing item is meant.
func forgeArtReady(ctx *sim.Context, aura int, k forgeArtKind) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !checkAura(e, who, aura) {
		return false
	}
	if w.HasItem(who, sim.ItemGold) < forgeArtGold {
		return artFail(ctx, "forge_art_gold", fmt.Sprintf("Requires %d gold.", forgeArtGold))
	}
	if w.HasItem(who, k.rare) < 1 {
		return artFail(ctx, "forge_art_material", fmt.Sprintf("Requires 1 %s.", e.ItemName(k.rare)))
	}
	return true
}

func startForgeArt(ctx *sim.Context) (int, bool) {
	k := forgeArtKinds[ctx.Cmd.UseSkill]
	aura := min(max(parseIntArg(ctx.Args, 0, 1), 1), 20)
	if !forgeArtReady(ctx, aura, k) {
		return 0, false
	}
	if ctx.Cmd.Data == nil {
		ctx.Cmd.Data = make(map[string]int)
	}
	ctx.Cmd.Data[dataMagicAura] = aura
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "forge_art_start",
		fmt.Sprintf("Attempt to forge an %s.", k.name), nil)
	return ctx.Cmd.Wait, true
}

// INTENT: olympia/art.c:d_forge_art_x charges the 500 gold twice, once in
// its "if (!charge(...))" check and again after it; v_forge_art_x and both
// messages ask for 500 gold, so it is charged once.
func finishForgeArt(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	k := forgeArtKinds[ctx.Cmd.UseSkill]
	aura := ctx.Cmd.Data[dataMagicAura]
	if !forgeArtReady(ctx, aura, k) || !chargeAura(e, who, aura) {
		return true, false
	}
	w.SubItem(who, sim.ItemGold, forgeArtGold)
	w.SubItem(who, k.rare, 1)
	name := k.name
	if len(ctx.Args) >= 2 && ctx.Args[1] != "" {
		name = ctx.Args[1]
	}
	art, err := w.CreateUniqueItem(who, model.SubMagicArtifact, name)
	if err != nil {
		return true, artFail(ctx, "spell_failed", "Spell failed.")
	}
	art.Item.Weight = 10
	art.Item.Artifact = &model.Artifact{Type: model.ArtCombat, Param1: aura * 5, Param2: k.parts}
	e.Emit(who, model.EventSkill, "forge_art_done", fmt.Sprintf("Created %s.", entityName(w, art.ID)),
		map[string]any{"item": art.ID.Code(), "bonus": aura * 5})
	return true, true
}

// --- Forge palantir [3139] (v_forge_palantir, d_forge_palantir) ---
//
// A palantir is an Orb of Scrying; USE <palantir> runs useArtOrb, which
// replaces olympia/art.c:v_use_palantir and v_use_orb.

func startForgePalantir(ctx *sim.Context) (int, bool) {
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "forge_palantir_start", "Attempt to create a palantir.", nil)
	return ctx.Cmd.Wait, true
}

func finishForgePalantir(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !chargeUseAura(ctx) {
		return true, false
	}
	art, err := w.CreateUniqueItem(who, model.SubMagicArtifact, "Palantir")
	if err != nil {
		return true, artFail(ctx, "spell_failed", "Spell failed.")
	}
	art.Item.Weight = 2
	art.Item.Artifact = &model.Artifact{Type: model.ArtOrb, Uses: artRnd(w, 3, 9)}
	e.Emit(who, model.EventSkill, "forge_palantir_done", fmt.Sprintf("Created %s.", entityName(w, art.ID)),
		map[string]any{"item": art.ID.Code(), "uses": art.Item.Artifact.Uses})
	return true, true
}
