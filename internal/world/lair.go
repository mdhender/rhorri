// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// Lair monsters and their treasure (olympia/quest.c).

// ProgSublocMonster is the NPC program of a monster guarding a
// sublocation (PROG_subloc_monster in olympia/oly.h).
const ProgSublocMonster = 2

// ProgBalrog is the NPC program of a monster that attacks everyone it
// meets (PROG_balrog in olympia/oly.h).
const ProgBalrog = 4

// ItemBalrog is the balrog beast (item_balrog in olympia/oly.h).
const ItemBalrog = itemBalrog

// Items lair treasure uses (olympia/oly.h).
const (
	itemPeasant      id.EntityID = 10
	itemPirate       id.EntityID = 24
	itemElf          id.EntityID = 25
	itemSpirit       id.EntityID = 26
	itemCorpse       id.EntityID = 31
	itemSkeleton     id.EntityID = 33
	itemWildHorse    id.EntityID = 51
	itemRidingHorse  id.EntityID = 52
	itemWarmount     id.EntityID = 53
	itemPegasus      id.EntityID = 54
	itemSpider       id.EntityID = 278
	itemDragon       id.EntityID = 286
	itemOrc          id.EntityID = 287
	itemCyclops      id.EntityID = 291
	itemFaery        id.EntityID = 293
	itemBalrog       id.EntityID = 310
	itemGoldTreasure id.EntityID = 1
)

// StackMonsterMark grades the strength of a stack: the monster marks of the
// fighting beasts it carries plus its leader's own attack and defense
// (olympia/quest.c:monstermark).
func (w *World) StackMonsterMark(unit id.EntityID) int {
	e, ok := w.Get(unit)
	if !ok || e.Char == nil {
		return 0
	}
	val := 0
	for _, it := range e.Items {
		if def := w.ItemDef(it.Item); def != nil && def.Attack != 0 && def.Defense != 0 {
			val += it.Qty * w.MonsterMark(it.Item)
		}
	}
	return val + e.Char.Attack + e.Char.Defense
}

// RandomTradeGood picks a trade good, weighted by its trade quantity
// (olympia/trading.c:random_trade_good).
func (w *World) RandomTradeGood() id.EntityID {
	selected, sofar := id.Zero, 0
	for _, e := range w.catalogItems() {
		if e.Subkind != model.SubTradeGood || e.Item.TradeGood <= 0 {
			continue
		}
		sofar += e.Item.TradeGood
		if w.rnd(1, sofar) <= e.Item.TradeGood {
			selected = e.ID
		}
	}
	return selected
}

// GenerateTreasure gives a monster stack treasure in proportion to its
// strength divided by divisor: about one treasure per 25 orcs' worth, with
// a chance of far more, and dragons and balrogs carry their own treasures
// (olympia/quest.c:generate_treasure). It returns the number of treasures.
func (w *World) GenerateTreasure(unit id.EntityID, divisor int, usable func(id.EntityID) bool) (int, error) {
	unitMM := w.StackMonsterMark(unit) / max(divisor, 1)
	oneTreasure := 25 * w.MonsterMark(itemOrc)
	unitMM = max(unitMM, oneTreasure*80/100)
	unitMM = unitMM * (80 + w.rnd(1, 40)) / 100
	if w.rnd(1, 100) < 10 {
		unitMM *= w.rnd(5, 20)
	}
	count := 0
	for unitMM > 0 {
		if w.rnd(1, oneTreasure) < unitMM {
			if err := w.GenerateOneTreasure(unit, usable); err != nil {
				return count, err
			}
			count++
		}
		unitMM -= oneTreasure
		oneTreasure += oneTreasure
	}
	switch w.unitItem(unit) {
	case itemDragon:
		// INTENT: olympia/quest.c:generate_treasure says "Dragons always
		// have 1-6 power jewels" but loops "for (i=1; i<rnd(1,6); i++)",
		// rolling again each pass and giving none when the first roll is 1.
		for range w.rnd(1, 6) {
			if _, err := w.CreateSpecificArtifact(unit, model.ArtPower, usable); err != nil {
				return count, err
			}
			count++
		}
	case itemBalrog:
		if _, err := w.CreateSpecificArtifact(unit, model.ArtCombat, usable); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// EnsureIndepPlayer returns the independent player that owns monsters and
// freed prisoners, adding it to a world built without one.
func (w *World) EnsureIndepPlayer() id.EntityID {
	ip := w.System.IndepPlayer
	if ip == id.Zero {
		ip = 100
		w.System.IndepPlayer = ip
	}
	if _, ok := w.Get(ip); !ok {
		_ = w.Add(&model.Entity{ID: ip, Kind: model.KindPlayer, Subkind: model.SubPlayerNPC,
			Name: "Independent", Player: &model.Player{FullName: "Independent"}})
	}
	return ip
}

func (w *World) unitItem(unit id.EntityID) id.EntityID {
	if e, ok := w.Get(unit); ok && e.Char != nil {
		return e.Char.UnitItem
	}
	return id.Zero
}

// GenerateOneTreasure gives a monster one treasure: 45% gold, 25% an
// artifact, 10% rare trade goods, 10% horses, 5% a prisoner, and 5% a book
// (olympia/quest.c:generate_one_treasure).
//
// INTENT: the C tests rnd(1,100) with "<" against 45, 70, 80, 90, and 95,
// giving 44% gold and 6% books; its comment gives the shares above.
func (w *World) GenerateOneTreasure(monster id.EntityID, usable func(id.EntityID) bool) error {
	choice := w.rnd(1, 100)
	switch {
	case choice <= 45:
		return w.AddItem(monster, itemGoldTreasure, w.rnd(100, 500))
	case choice <= 70:
		_, err := w.CreateRandomArtifact(monster, usable)
		return err
	case choice <= 80:
		item := w.RandomTradeGood()
		def := w.ItemDef(item)
		if def == nil {
			return nil
		}
		return w.AddItem(monster, item, w.rnd(def.TradeGood/2, def.TradeGood*2))
	case choice <= 90:
		horses := [...]id.EntityID{itemPegasus, itemWildHorse, itemRidingHorse, itemWarmount}
		return w.AddItem(monster, horses[w.rnd(1, 4)-1], w.rnd(3, 10))
	case choice <= 95:
		names := [...]string{"Old man", "Old man", "Knight", "Princess", "King's daughter",
			"Nobleman", "Merchant", "Distressed Lady"}
		pris, err := w.NewChar(model.SubNone, id.Zero, monster, 100, w.EnsureIndepPlayer(),
			model.LoyUnsworn, 0, names[w.rnd(1, 8)-1])
		if err != nil {
			return err
		}
		pris.Char.Prisoner = true
		w.EnsureMagic(pris.ID).SwearOnRelease = true
		return nil
	default:
		_, err := w.MakeTeachBook(monster, false, false, model.SubBook)
		return err
	}
}

// CreateMonsterStack makes an independent stack of total beasts of kind
// item at where (olympia/npc.c:create_monster_stack). The caller queues the
// stack's first orders with sim.Engine.QueueNPCOrders once its NPC program
// is final, since the world has no engine.
func (w *World) CreateMonsterStack(item id.EntityID, total int, where id.EntityID) (*model.Entity, error) {
	if total < 1 {
		return nil, fmt.Errorf("world: create monster stack: total %d", total)
	}
	name := "Stack of monsters"
	if def := w.ItemDef(item); def != nil {
		plural := def.PluralName
		if total == 1 || plural == "" {
			plural = w.entityName(item)
		}
		name = "Stack of " + plural
	}
	stack, err := w.NewChar(model.SubNI, item, where, -1, w.EnsureIndepPlayer(), model.LoyNPC, 0, name)
	if err != nil {
		return nil, err
	}
	stack.Char.BreakPoint = 0
	if def := w.ItemDef(item); def != nil {
		stack.Char.NPCProg = def.Wild // item_prog
	}
	if total > 1 {
		if err := w.AddItem(stack.ID, item, total-1); err != nil {
			return nil, err
		}
	}
	return stack, nil
}

func (w *World) entityName(eid id.EntityID) string {
	if e, ok := w.Get(eid); ok {
		return e.Name
	}
	if cat := w.catalog(); cat != nil {
		if e := cat.Item(eid); e != nil {
			return e.Name
		}
	}
	return ""
}

// newLairMonster makes the monster stack that guards where: undead in
// graveyards and battlefields, elves or faeries in enchanted forests,
// often pirates, spiders, or cyclopes on islands, and a random beast
// elsewhere (olympia/quest.c:new_monster).
//
// INTENT: new_monster says "Base this on the split size" but sizes the
// stack with rnd(2, item_split(item) ? 10 : item_split(item)/2), which has
// its branches swapped (item_split is never 0, so every stack is 2-10); the
// stack is 2 to half the beast's split size.
func (w *World) newLairMonster(where id.EntityID) (*model.Entity, error) {
	var item id.EntityID
	e, _ := w.Get(where)
	switch e.Subkind {
	case model.SubGraveyard, model.SubBattlefield:
		item = [...]id.EntityID{itemCorpse, itemSkeleton, itemSpirit}[w.rnd(1, 3)-1]
	case model.SubEnchForest:
		item = [...]id.EntityID{itemElf, itemFaery}[w.rnd(1, 2)-1]
	case model.SubIsland:
		if w.rnd(1, 2) == 1 {
			item = [...]id.EntityID{itemPirate, itemSpider, itemCyclops}[w.rnd(1, 3)-1]
		}
	}
	if item == id.Zero {
		item = w.RandomBeast(model.SubNone)
	}
	split := 50
	if def := w.ItemDef(item); def != nil && def.NPCSplit > 0 {
		split = def.NPCSplit
	}
	stack, err := w.CreateMonsterStack(item, w.rnd(2, max(split/2, 2)), where)
	if err != nil {
		return nil, err
	}
	stack.Char.NPCProg = ProgSublocMonster
	return stack, nil
}

// SeedSublocWithMonster puts a treasure-bearing monster in where and closes
// its border; when limit is set, a third of the time it also narrows the
// entrance to 2-8 (olympia/quest.c:seed_subloc_with_monster). When
// System.LairArtifactQuests is set, one time in six the monster can be
// defeated only by someone holding an artifact another lair monster in the
// region carries.
func (w *World) SeedSublocWithMonster(where id.EntityID, limit bool, usable func(id.EntityID) bool) (*model.Entity, error) {
	monster, err := w.newLairMonster(where)
	if err != nil {
		return nil, err
	}
	if _, err := w.GenerateTreasure(monster.ID, 1, usable); err != nil {
		return nil, err
	}
	// The roll is skipped when the option is off, so TAG games keep the
	// random stream they had before the option existed.
	if w.System.LairArtifactQuests && w.rnd(1, 6) == 1 {
		if art := w.freeArtifact(monster.ID); art != id.Zero {
			if monster.Misc == nil {
				monster.Misc = &model.Misc{}
			}
			monster.Misc.OnlyVulnerable = art
		}
	}
	loc, _ := w.Get(where)
	if loc.Subloc == nil {
		loc.Subloc = &model.Sublocation{}
	}
	if loc.Subloc.Control == nil {
		loc.Subloc.Control = &model.LocControl{}
	}
	loc.Subloc.Control.Closed = true
	if limit && w.rnd(1, 6) < 3 {
		loc.Subloc.EntranceSize = w.rnd(1, 4) + w.rnd(1, 4)
	}
	return monster, nil
}

// OnlyDefeatable returns the artifact that alone lets a unit defeat who, or
// id.Zero if who can be defeated normally (only_defeatable in olympia/oly.h).
func (w *World) OnlyDefeatable(who id.EntityID) id.EntityID {
	if e, ok := w.Get(who); ok && e.Misc != nil {
		return e.Misc.OnlyVulnerable
	}
	return id.Zero
}

// ArtifactTieRule says what happens to a monster tied to an artifact (see
// OnlyDefeatable) when the artifact is destroyed.
type ArtifactTieRule string

const (
	// ArtifactTieKeep leaves the tie in place, so the monster can never be
	// defeated again, as in olympia/u.c:destroy_unique_item.
	ArtifactTieKeep ArtifactTieRule = ""
	// ArtifactTieRelease frees the monster: it can be defeated normally.
	ArtifactTieRelease ArtifactTieRule = "release"
	// ArtifactTieTransfer frees the monster as ArtifactTieRelease does,
	// except that Mutate Artifact moves the tie to the new artifact, as
	// olympia/artifacts.c:fix_quests does when it replaces an artifact.
	ArtifactTieTransfer ArtifactTieRule = "transfer"
)

// ParseArtifactTieRule parses "keep", "release" or "transfer".
func ParseArtifactTieRule(s string) (ArtifactTieRule, error) {
	switch s {
	case "keep":
		return ArtifactTieKeep, nil
	case string(ArtifactTieRelease), string(ArtifactTieTransfer):
		return ArtifactTieRule(s), nil
	}
	return ArtifactTieKeep, fmt.Errorf("world: unknown artifact tie rule %q (want keep, release or transfer)", s)
}

// RetieArtifact moves every character defeatable only with from to to, or
// frees them when to is id.Zero (olympia/artifacts.c:fix_quests).
//
// INTENT: olympia/u.c:destroy_unique_item never clears only_vulnerable, so
// a monster whose artifact is destroyed can never be defeated. Callers use
// this only when System.LostArtifactTies asks for it (owner's ruling on
// #53; the default keeps the C behavior).
func (w *World) RetieArtifact(from, to id.EntityID) {
	for _, e := range w.ByKind(model.KindChar) {
		if e.Misc != nil && e.Misc.OnlyVulnerable == from {
			e.Misc.OnlyVulnerable = to
		}
	}
}

// freeArtifact picks a random magic artifact held by a lair monster other
// than monster in monster's region, skipping monsters that are themselves
// defeatable only by an artifact, or returns id.Zero
// (olympia/quest.c:free_artifact).
//
// INTENT: free_artifact searches only sub_artifact items, which TAG never
// makes, so it always returns 0. olympia/artifacts.c:artifact_fixer swaps
// every sub_artifact for a new-style artifact and calls fix_quests to move
// each monster's only_vulnerable to it, so sub_magic_artifact is meant
// (owner's ruling on #51, behind System.LairArtifactQuests).
func (w *World) freeArtifact(monster id.EntityID) id.EntityID {
	reg := w.Region(monster)
	var found []id.EntityID
	for _, art := range w.BySubkind(model.SubMagicArtifact) {
		if art.Kind != model.KindItem || art.Item == nil {
			continue
		}
		owner := art.Item.WhoHas
		if owner == id.Zero || owner == monster || w.Region(owner) != reg {
			continue
		}
		oe, ok := w.Get(owner)
		if !ok || oe.Char == nil || !w.IsNPC(owner) || oe.Char.NPCProg != ProgSublocMonster {
			continue
		}
		if w.OnlyDefeatable(owner) != id.Zero {
			continue
		}
		found = append(found, art.ID)
	}
	if len(found) == 0 {
		return id.Zero
	}
	return found[w.rnd(0, len(found)-1)]
}

// lairSite reports whether where is a sublocation that can hold a lair
// monster: outside Faery and Hades, not a city, and in a province without
// sworn nobles; for reseeding, also with at most 100 peasants.
func (w *World) lairSite(where *model.Entity, reseed bool) bool {
	if w.LocDepth(where.ID) != model.DepthSubloc || where.Subkind == model.SubCity {
		return false
	}
	reg := w.Region(where.ID)
	if reg != id.Zero && (reg == w.System.FaeryRegion || reg == w.System.HadesRegion) {
		return false
	}
	prov := w.Province(where.ID)
	if w.ControlledHumansHere(prov) != id.Zero {
		return false
	}
	return !reseed || w.HasItem(prov, itemPeasant) <= 100
}

// ControlledHumansHere returns a sworn noble anywhere inside where, or
// id.Zero (olympia/npc.c:controlled_humans_here).
func (w *World) ControlledHumansHere(where id.EntityID) id.EntityID {
	for _, who := range w.AllHere(where) {
		if e, ok := w.Get(who); ok && e.Kind == model.KindChar && e.Subkind == model.SubNone &&
			e.Char != nil && e.Char.LoyaltyKind != model.LoyUnsworn {
			return who
		}
	}
	return id.Zero
}

// FirstCharacter returns the first character directly in where
// (olympia/u.c:first_character).
func (w *World) FirstCharacter(where id.EntityID) id.EntityID {
	e, ok := w.Get(where)
	if !ok {
		return id.Zero
	}
	for _, who := range e.Here {
		if c, ok := w.Get(who); ok && c.Kind == model.KindChar {
			return who
		}
	}
	return id.Zero
}

// SeedMonsterSublocs puts a monster in every sublocation that can hold one,
// when a new game starts (olympia/quest.c:seed_monster_sublocs). It returns
// the monsters made.
func (w *World) SeedMonsterSublocs(usable func(id.EntityID) bool) ([]id.EntityID, error) {
	var out []id.EntityID
	for _, where := range w.ByKind(model.KindLoc) {
		if !w.lairSite(where, false) {
			continue
		}
		m, err := w.SeedSublocWithMonster(where.ID, true, usable)
		if err != nil {
			return out, err
		}
		out = append(out, m.ID)
	}
	return out, nil
}

// ReseedMonsterSublocs adds lair monsters until a third of the wild
// sublocations have one (olympia/quest.c:reseed_monster_sublocs). It
// returns the monsters made.
func (w *World) ReseedMonsterSublocs(usable func(id.EntityID) bool) ([]id.EntityID, error) {
	sites, laired := 0, 0
	for _, where := range w.ByKind(model.KindLoc) {
		if !w.lairSite(where, true) {
			continue
		}
		sites++
		if owner := w.FirstCharacter(where.ID); owner != id.Zero && w.IsNPC(owner) {
			if e, _ := w.Get(owner); e.Char != nil && e.Char.NPCProg == ProgSublocMonster {
				laired++
			}
		}
	}
	var out []id.EntityID
	for range sites*33/100 - laired {
		m, err := w.AddLairMonster(usable)
		if err != nil || m == nil {
			return out, err
		}
		out = append(out, m.ID)
	}
	return out, nil
}

// AddLairMonster puts a monster in a random wild sublocation that no NPC
// holds (olympia/quest.c:add_lair_monster), or returns nil if there is none.
//
// INTENT: add_lair_monster picks a sublocation into choice but then seeds
// where, the loop variable, which is past the last location when the loop
// ends; choice is meant.
func (w *World) AddLairMonster(usable func(id.EntityID) bool) (*model.Entity, error) {
	choice, sum := id.Zero, 0
	for _, where := range w.ByKind(model.KindLoc) {
		if !w.lairSite(where, true) {
			continue
		}
		if owner := w.FirstCharacter(where.ID); owner != id.Zero && w.IsRealNPC(owner) {
			continue
		}
		sum++
		if w.rnd(1, sum) == 1 {
			choice = where.ID
		}
	}
	if choice == id.Zero {
		return nil, nil
	}
	return w.SeedSublocWithMonster(choice, false, usable)
}
