// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// GarrisonHere returns the garrison character guarding province prov, or
// id.Zero if none (olympia/garr.c:garrison_here).
func GarrisonHere(w *world.World, prov id.EntityID) id.EntityID {
	return garrisonHere(w, prov)
}

// ProvinceAdmin returns the controlling noble (castle owner) of a province or
// garrison (olympia/garr.c:province_admin).
func ProvinceAdmin(w *world.World, whereOrGarr id.EntityID) id.EntityID {
	ent, ok := w.Get(whereOrGarr)
	if !ok {
		return id.Zero
	}
	var garr id.EntityID
	if ent.Kind == model.KindLoc {
		prov := w.Province(whereOrGarr)
		garr = garrisonHere(w, prov)
	} else if ent.Subkind == model.SubGarrison {
		garr = whereOrGarr
	}
	if garr == id.Zero {
		return id.Zero
	}
	ge, ok := w.Get(garr)
	if !ok || ge.Misc == nil || ge.Misc.GarrCastle == id.Zero {
		return id.Zero
	}
	return w.BuildingOwner(ge.Misc.GarrCastle)
}

// MayRuleHere reports whether who has rulership permission in where (either
// the castle owner's faction or explicitly admitted by the castle owner)
// (olympia/garr.c:may_rule_here).
func MayRuleHere(w *world.World, who, where id.EntityID) bool {
	admin := ProvinceAdmin(w, w.Province(where))
	if admin == id.Zero {
		return false
	}
	return w.WillAdmit(admin, who, admin)
}

func registerGarrisonSubsystem(e *sim.Engine) {
	e.Register(sim.CommandSpec{Name: "garrison", Priority: 3, Start: cmdGarrisonStart, Finish: cmdGarrisonFinish})
	e.Register(sim.CommandSpec{Name: "garison", Priority: 3, Start: cmdGarrisonStart, Finish: cmdGarrisonFinish})
	e.Register(sim.CommandSpec{Name: "ungarrison", Priority: 3, Start: cmdUngarrisonStart, Finish: cmdGarrisonFinish})
	e.Register(sim.CommandSpec{Name: "border", Priority: 0, Start: cmdBorder})
	e.Register(sim.CommandSpec{Name: "tax", Priority: 0, PlayerOK: true, Start: cmdTax})
	e.Register(sim.CommandSpec{Name: "pay", Priority: 0, Start: cmdPay})
	e.Register(sim.CommandSpec{Name: "decree", Priority: 0, Start: cmdDecree})

	e.MayRuleHere = func(who, where id.EntityID) bool {
		return MayRuleHere(e.World, who, where)
	}
	e.OnPostMonth(CollectTaxes)
}

func cmdGarrisonFinish(_ *sim.Context) (bool, bool) {
	return true, true
}

func ensureGarrisonPlayer(w *world.World) id.EntityID {
	gp := w.System.GarrisonPlayer
	if gp == id.Zero {
		gp = id.EntityID(207)
		w.System.GarrisonPlayer = gp
	}
	if _, ok := w.Get(gp); !ok {
		_ = w.Add(&model.Entity{
			ID:      gp,
			Kind:    model.KindPlayer,
			Subkind: model.SubPlayerNPC,
			Name:    "Garrison",
			Player:  &model.Player{FullName: "Garrison"},
		})
	}
	return gp
}

// cmdGarrisonStart implements GARRISON <castle> (olympia/garr.c:v_garrison).
func cmdGarrisonStart(ctx *sim.Context) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	if w.LocDepth(where) != model.DepthProvince {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			"Garrisons may only be installed at province level.", nil)
		return 0, false
	}
	if garrisonHere(w, where) != id.Zero {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			"There is already a garrison here.", nil)
		return 0, false
	}
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			"Must specify a castle to claim the province in the name of.", nil)
		return 0, false
	}
	castleID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			fmt.Sprintf("Invalid castle %q.", ctx.Args[0]), nil)
		return 0, false
	}
	castle, ok := w.Get(castleID)
	if !ok {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			fmt.Sprintf("%s is not a castle.", castleID), nil)
		return 0, false
	}
	if castle.Subkind == model.SubCastleNotDone {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			fmt.Sprintf("%s is not finished; garrisons require completed castles.", castleID), nil)
		return 0, false
	}
	if castle.Subkind != model.SubCastle {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			fmt.Sprintf("%s is not a castle.", castleID), nil)
		return 0, false
	}
	if w.Region(castleID) != w.Region(where) {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			fmt.Sprintf("%s is not in this region.", castleID), nil)
		return 0, false
	}
	if w.HasItem(ctx.Who, ItemSoldier) < 10 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error",
			"Must have 10 soldiers to establish a new garrison.", nil)
		return 0, false
	}

	gp := ensureGarrisonPlayer(w)
	garr, err := w.NewChar(model.SubGarrison, id.Zero, where, -1, gp, model.LoyNPC, 0, "Garrison")
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "garrison_error", "Failed to install garrison.", nil)
		return 0, false
	}
	w.SubItem(ctx.Who, ItemSoldier, 10)
	_ = w.AddItem(garr.ID, ItemSoldier, 10)
	if garr.Misc == nil {
		garr.Misc = &model.Misc{}
	}
	garr.Misc.GarrCastle = castleID
	garr.Char.Guard = true
	garr.Char.BreakPoint = 0
	_ = w.PromotePos(garr.ID, 0)

	if pe, ok := w.Get(where); ok && pe.Loc != nil {
		pe.Loc.TaxRate = 0
	}

	ctx.Engine.EmitLocation(where, ctx.Who, model.EventGeneral, "garrison_installed",
		fmt.Sprintf("%s installed %s bound to %s.", entityName(w, ctx.Who), entityName(w, garr.ID), entityName(w, castleID)),
		map[string]any{"garrison": garr.ID.Code(), "castle": castleID.Code(), "province": where.Code()})
	return 1, true
}

// cmdUngarrisonStart implements UNGARRISON [garrison] (olympia/garr.c:v_ungarrison).
func cmdUngarrisonStart(ctx *sim.Context) (int, bool) {
	w := ctx.World
	where := w.Subloc(ctx.Who)
	garrID := garrisonHere(w, where)
	if len(ctx.Args) >= 1 {
		argID, err := id.ParseBracketed(ctx.Args[0])
		if err != nil || argID != garrID {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "ungarrison_error",
				fmt.Sprintf("No garrison %s is here.", ctx.Args[0]), nil)
			return 0, false
		}
	}
	if garrID == id.Zero {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "ungarrison_error", "There is no garrison here.", nil)
		return 0, false
	}
	admin := ProvinceAdmin(w, garrID)
	if admin == id.Zero || w.Player(ctx.Who) != w.Player(admin) {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "ungarrison_error",
			fmt.Sprintf("%s does not rule over %s.", entityName(w, ctx.Who), entityName(w, garrID)), nil)
		return 0, false
	}

	ge, ok := w.Get(garrID)
	if !ok {
		return 0, false
	}
	for _, entry := range slices.Clone(ge.Items) {
		if entry.Qty > 0 {
			taken := w.SubItem(garrID, entry.Item, entry.Qty)
			_ = w.AddItem(ctx.Who, entry.Item, taken)
		}
	}
	if ge.Misc != nil {
		ge.Misc.GarrCastle = id.Zero
	}
	_ = w.SetWhere(garrID, id.Zero)
	_ = w.SetLord(garrID, id.Zero)
	_ = w.Remove(garrID)

	ctx.Engine.EmitLocation(where, ctx.Who, model.EventGeneral, "garrison_disbanded",
		fmt.Sprintf("%s disbanded garrison %s.", entityName(w, ctx.Who), garrID),
		map[string]any{"garrison": garrID.Code(), "province": where.Code()})
	return 1, true
}

// cmdBorder implements BORDER <province> <open|closed> (olympia/c2.c:v_border).
func cmdBorder(ctx *sim.Context) (int, bool) {
	w := ctx.World
	if len(ctx.Args) < 2 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "border_error", "BORDER requires <province> <open|closed>.", nil)
		return 0, false
	}
	provID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "border_error", fmt.Sprintf("Invalid province %q.", ctx.Args[0]), nil)
		return 0, false
	}
	prov, ok := w.Get(provID)
	if !ok || prov.Kind != model.KindLoc || prov.Loc == nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "border_error", fmt.Sprintf("%s is not a province.", provID), nil)
		return 0, false
	}
	if !MayRuleHere(w, ctx.Who, provID) {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "border_denied",
			fmt.Sprintf("You do not rule %s.", entityName(w, provID)), nil)
		return 0, false
	}
	mode := strings.ToLower(ctx.Args[1])
	var closed bool
	switch mode {
	case "closed", "close":
		closed = true
	case "open":
		closed = false
	default:
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "border_error", fmt.Sprintf("Unknown border state %q.", ctx.Args[1]), nil)
		return 0, false
	}
	if prov.Loc.Control == nil {
		prov.Loc.Control = &model.LocControl{}
	}
	prov.Loc.Control.Closed = closed
	stateStr := "open"
	if closed {
		stateStr = "closed"
	}
	ctx.Engine.Emit(ctx.Who, model.EventGeneral, "border_set",
		fmt.Sprintf("Border of %s set to %s.", entityName(w, provID), stateStr),
		map[string]any{"province": provID.Code(), "closed": closed})
	return 0, true
}

// cmdTax implements TAX <rate> [province] and TAX market <rate> <city>
// (olympia/c2.c:v_tax).
func cmdTax(ctx *sim.Context) (int, bool) {
	w := ctx.World
	if len(ctx.Args) < 1 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_error", "TAX requires a rate.", nil)
		return 0, false
	}

	if strings.EqualFold(ctx.Args[0], "market") {
		if len(ctx.Args) < 3 {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_error", "TAX market requires <rate> <city>.", nil)
			return 0, false
		}
		rate, err := strconv.Atoi(ctx.Args[1])
		if err != nil || rate < 0 || rate > 25 {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_error", "Market tax rate must be 0..25.", nil)
			return 0, false
		}
		cityID, err := id.ParseBracketed(ctx.Args[2])
		if err != nil {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_error", fmt.Sprintf("Invalid city %q.", ctx.Args[2]), nil)
			return 0, false
		}
		city, ok := w.Get(cityID)
		if !ok || city.Subkind != model.SubCity {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_error", fmt.Sprintf("%s is not a city.", cityID), nil)
			return 0, false
		}
		if !MayRuleHere(w, ctx.Who, cityID) {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_denied",
				fmt.Sprintf("You do not rule %s.", entityName(w, cityID)), nil)
			return 0, false
		}
		if city.Subloc == nil {
			city.Subloc = &model.Sublocation{}
		}
		city.Subloc.TaxMarket = rate
		ctx.Engine.Emit(ctx.Who, model.EventGeneral, "tax_market_set",
			fmt.Sprintf("Market tax in %s set to %d%%.", entityName(w, cityID), rate),
			map[string]any{"city": cityID.Code(), "rate": rate})
		return 0, true
	}

	rate, err := strconv.Atoi(ctx.Args[0])
	if err != nil || rate < 0 || rate > 100 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_error", "Tax rate must be 0..100.", nil)
		return 0, false
	}
	provID := w.Province(ctx.Who)
	if len(ctx.Args) >= 2 {
		pid, err := id.ParseBracketed(ctx.Args[1])
		if err != nil {
			ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_error", fmt.Sprintf("Invalid province %q.", ctx.Args[1]), nil)
			return 0, false
		}
		provID = pid
	}
	prov, ok := w.Get(provID)
	if !ok || prov.Kind != model.KindLoc || prov.Loc == nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_error", fmt.Sprintf("%s is not a province.", provID), nil)
		return 0, false
	}
	if !MayRuleHere(w, ctx.Who, provID) {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "tax_denied",
			fmt.Sprintf("You do not rule %s.", entityName(w, provID)), nil)
		return 0, false
	}
	prov.Loc.TaxRate = rate
	ctx.Engine.Emit(ctx.Who, model.EventGeneral, "tax_rate_set",
		fmt.Sprintf("Tax rate in %s set to %d%%.", entityName(w, provID), rate),
		map[string]any{"province": provID.Code(), "rate": rate})
	return 0, true
}

// cmdPay implements PAY <target> <gold> (olympia/c2.c:v_pay): transfers gold
// to a co-located character (or a ruled garrison) and increases contract
// loyalty if paying a contract-loyal noble.
func cmdPay(ctx *sim.Context) (int, bool) {
	w := ctx.World
	if len(ctx.Args) < 2 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "pay_error", "PAY requires <target> <gold>.", nil)
		return 0, false
	}
	targID, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "pay_error", fmt.Sprintf("Invalid target %q.", ctx.Args[0]), nil)
		return 0, false
	}
	amt, err := strconv.Atoi(ctx.Args[1])
	if err != nil || amt <= 0 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "pay_error", fmt.Sprintf("Invalid gold amount %q.", ctx.Args[1]), nil)
		return 0, false
	}
	te, ok := w.Get(targID)
	if !ok || te.Kind != model.KindChar || te.Char == nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "pay_error", fmt.Sprintf("%s is not a character.", targID), nil)
		return 0, false
	}
	canReach := w.Subloc(ctx.Who) == w.Subloc(targID) ||
		(te.Subkind == model.SubGarrison && MayRuleHere(w, ctx.Who, w.Province(targID)))
	if !canReach {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "pay_error", fmt.Sprintf("%s is not here.", targID), nil)
		return 0, false
	}
	have := w.HasItem(ctx.Who, sim.ItemGold)
	if have < amt {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "pay_error",
			fmt.Sprintf("Don't have %d gold (have %d).", amt, have), nil)
		return 0, false
	}
	w.SubItem(ctx.Who, sim.ItemGold, amt)
	_ = w.AddItem(targID, sim.ItemGold, amt)
	te.Char.Pay += amt
	if te.Char.LoyaltyKind == model.LoyContract {
		te.Char.LoyaltyRate += amt
	}
	ctx.Engine.EmitTarget(ctx.Who, targID, model.EventGeneral, "pay_sent",
		fmt.Sprintf("Paid %d gold to %s.", amt, entityName(w, targID)),
		map[string]any{"target": targID.Code(), "gold": amt})
	return 0, true
}

// cmdDecree implements DECREE <watch|hostile> <target> (olympia/garr.c:v_decree).
func cmdDecree(ctx *sim.Context) (int, bool) {
	w := ctx.World
	if len(ctx.Args) < 2 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "decree_error", "DECREE requires <watch|hostile> <target>.", nil)
		return 0, false
	}
	kind := strings.ToLower(ctx.Args[0])
	if kind != "watch" && kind != "hostile" {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "decree_error", fmt.Sprintf("Unknown decree %q.", ctx.Args[0]), nil)
		return 0, false
	}
	targID, err := id.ParseBracketed(ctx.Args[1])
	if err != nil {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "decree_error", fmt.Sprintf("Invalid target %q.", ctx.Args[1]), nil)
		return 0, false
	}
	te, ok := w.Get(targID)
	if !ok || te.Kind != model.KindChar {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "decree_error", fmt.Sprintf("%s is not a character.", targID), nil)
		return 0, false
	}

	nControl := 0
	nOrdered := 0
	for _, garr := range w.BySubkind(model.SubGarrison) {
		if ProvinceAdmin(w, garr.ID) != ctx.Who {
			continue
		}
		nControl++
		if garr.Misc == nil {
			garr.Misc = &model.Misc{}
		}
		if kind == "watch" {
			if len(garr.Misc.GarrWatch) < 3 && !slices.Contains(garr.Misc.GarrWatch, targID) {
				garr.Misc.GarrWatch = append(garr.Misc.GarrWatch, targID)
				id.Sort(garr.Misc.GarrWatch)
				nOrdered++
			}
		} else {
			if len(garr.Misc.GarrHost) < 3 && !slices.Contains(garr.Misc.GarrHost, targID) {
				garr.Misc.GarrHost = append(garr.Misc.GarrHost, targID)
				id.Sort(garr.Misc.GarrHost)
				nOrdered++
			}
		}
	}
	if nControl == 0 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "decree_error", "We rule over no garrisons.", nil)
		return 0, false
	}
	if nOrdered == 0 {
		ctx.Engine.Emit(ctx.Who, model.EventOrder, "decree_error",
			fmt.Sprintf("No garrisons accepted the %s decree (max 3 per garrison).", kind), nil)
		return 0, false
	}
	ctx.Engine.Emit(ctx.Who, model.EventGeneral, "decree_issued",
		fmt.Sprintf("%s decree for %s given to %d garrison(s).", kind, targID, nOrdered),
		map[string]any{"decree": kind, "target": targID.Code(), "garrisons": nOrdered})
	return 0, true
}

// CollectTaxes collects monthly province taxes into garrisons and routes
// surplus gold to the controlling castle owner (olympia/day.c:collect_taxes).
func CollectTaxes(e *sim.Engine) {
	w := e.World
	for _, prov := range w.ByKind(model.KindLoc) {
		if world.LocDepthOf(prov.Kind, prov.Subkind) != model.DepthProvince || prov.Loc == nil {
			continue
		}
		if prov.Loc.TaxRate <= 0 {
			continue
		}
		garrID := garrisonHere(w, prov.ID)
		if garrID == id.Zero {
			continue
		}
		admin := ProvinceAdmin(w, prov.ID)
		if admin == id.Zero {
			continue
		}
		hasCity := w.CityHere(prov.ID) != id.Zero
		peasants := w.HasItem(prov.ID, ItemPeasant)
		minPop := 100
		if hasCity {
			minPop = 1000
		}
		if peasants <= minPop {
			continue
		}

		amount := (prov.Loc.TaxRate * peasants) / 100
		if amount < 1 {
			amount = 1
		}
		provGold := w.HasItem(prov.ID, sim.ItemGold)
		treasury := min(amount, provGold)
		peasantTax := amount - treasury
		if peasantTax > peasants {
			peasantTax = peasants
		}

		if treasury > 0 {
			w.SubItem(prov.ID, sim.ItemGold, treasury)
		}
		if peasantTax > 0 {
			w.SubItem(prov.ID, ItemPeasant, peasantTax)
		}

		totalTax := treasury + peasantTax
		if w.GetEffect(prov.ID, model.EffectImproveTaxes, 0) != 0 {
			totalTax *= 2
		}
		if totalTax <= 0 {
			continue
		}

		_ = w.AddItem(garrID, sim.ItemGold, totalTax)
		if ge, ok := w.Get(garrID); ok {
			if ge.Misc == nil {
				ge.Misc = &model.Misc{}
			}
			ge.Misc.GarrTax = totalTax
		}

		// Forward surplus tax above garrison's monthly maintenance reserve to
		// the controlling castle owner.
		reserve := garrisonMaintEstimate(e, garrID, prov.ID)
		garrGold := w.HasItem(garrID, sim.ItemGold)
		forwarded := 0
		if garrGold > reserve {
			forwarded = garrGold - reserve
			w.SubItem(garrID, sim.ItemGold, forwarded)
			_ = w.AddItem(admin, sim.ItemGold, forwarded)
		}

		e.EmitTarget(admin, garrID, model.EventGeneral, "taxes_collected",
			fmt.Sprintf("Garrison %s collected %d gold in taxes from %s (forwarded %d to %s).",
				garrID, totalTax, entityName(w, prov.ID), forwarded, entityName(w, admin)),
			map[string]any{
				"garrison":  garrID.Code(),
				"province":  prov.ID.Code(),
				"collected": totalTax,
				"forwarded": forwarded,
			})
	}
}

func garrisonMaintEstimate(e *sim.Engine, garrID, provID id.EntityID) int {
	w := e.World
	ge, ok := w.Get(garrID)
	if !ok {
		return 0
	}
	cost := 0
	for _, entry := range ge.Items {
		if entry.Qty <= 0 {
			continue
		}
		if it := e.ItemDef(entry.Item); it != nil && it.Maintenance > 0 {
			cost += it.Maintenance * entry.Qty
		}
	}
	reduction := min(50, w.HasItem(provID, ItemPeasant)/20)
	if reduction > cost {
		reduction = cost
	}
	return cost - reduction
}
