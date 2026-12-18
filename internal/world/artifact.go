// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package world

import (
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

// Combat artifact parts: which attacks or defenses an ArtCombat artifact
// improves, as bits of its Param2 (CA_* in olympia/oly.h). N parts help the
// noble himself, M parts the men he commands.
const (
	CANMelee    = 1 << 0
	CANMissile  = 1 << 1
	CANSpecial  = 1 << 2
	CAMMelee    = 1 << 3
	CAMMissile  = 1 << 4
	CAMSpecial  = 1 << 5
	CANMeleeD   = 1 << 6
	CANMissileD = 1 << 7
	CANSpecialD = 1 << 8
	CAMMeleeD   = 1 << 9
	CAMMissileD = 1 << 10
	CAMSpecialD = 1 << 11
)

// Artifact rarities: the weight of a table entry (olympia/artifacts.c).
const (
	rarityCommon  = 1000
	rarityUnusual = 10
	rarityRare    = 1
)

// Special parameter ranges that pick a random item or skill.
const (
	randomBeast   = -1
	randomSoldier = -2
	randomUse     = -4
)

// artifactEnt is one kind of random artifact (struct artifact_ent).
type artifactEnt struct {
	what           model.ArtifactType
	rarity         int
	min1, max1     int
	min2, max2     int
	minUse, maxUse int
}

// artifactTable lists the artifacts treasure can hold
// (artifact_tbl in olympia/artifacts.c). ART_SKILL is disabled there under
// #if 0 and is left out.
var artifactTable = []artifactEnt{
	{model.ArtCombat, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtCombat, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtCombat, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtCombat, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtCombat, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtCombat, rarityCommon, 25, 50, 0, 0, 0, 0},
	{model.ArtCombat, rarityRare, 50, 50, 4095, 4095, 0, 0},
	{model.ArtCtlMen, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtCtlBeasts, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtSafety, rarityCommon, randomBeast, 0, 0, 0, 0, 0},
	{model.ArtImprvAtt, rarityCommon, 5, 25, randomSoldier, 0, 0, 0},
	{model.ArtImprvDef, rarityCommon, 5, 25, randomSoldier, 0, 0, 0},
	{model.ArtSafeSea, rarityRare, 1, 1, 0, 0, 0, 0},
	{model.ArtTerrain, rarityCommon, 5, 25, int(model.SubOcean), int(model.SubPoppyField), 0, 0},
	{model.ArtFastTerr, rarityRare, 1, 2, int(model.SubOcean), int(model.SubSwamp), 0, 0},
	{model.ArtSpeedUse, rarityUnusual, 1, 2, randomUse, 0, 0, 0},
	{model.ArtProtHades, rarityUnusual, 0, 0, 0, 0, 0, 0},
	{model.ArtWorkers, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtIncome, rarityUnusual, 5, 25, int(model.SubInn), int(model.SubInn), 0, 0},
	{model.ArtIncome, rarityUnusual, 5, 25, int(model.SubTemple), int(model.SubTemple), 0, 0},
	{model.ArtLearning, rarityUnusual, 1, 2, 0, 0, 0, 0},
	{model.ArtTeaching, rarityRare, 1, 2, 0, 0, 0, 0},
	{model.ArtTraining, rarityUnusual, randomSoldier, 0, 0, 0, 0, 0},
	{model.ArtDestroy, rarityCommon, randomBeast, 0, 0, 0, 1, 3},
	{model.ArtFlying, rarityCommon, 100, 500, 0, 0, 0, 0},
	{model.ArtCarry, rarityCommon, 100, 500, 0, 0, 0, 0},
	{model.ArtRiding, rarityCommon, 100, 500, 0, 0, 0, 0},
	{model.ArtProtSkill, rarityCommon, 3203, 3203, 0, 0, 0, 0}, // aura blast
	{model.ArtProtSkill, rarityCommon, 2434, 2434, 0, 0, 0, 0}, // receive vision
	{model.ArtShieldProv, rarityRare, 0, 0, 0, 0, 0, 0},
	{model.ArtPower, rarityUnusual, 5, 25, 0, 0, 1, 1},
	{model.ArtSummonAid, rarityUnusual, randomSoldier, 0, 5, 25, 1, 2},
	{model.ArtMaintenance, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtBargain, rarityCommon, 5, 25, 0, 0, 0, 0},
	{model.ArtWeightless, rarityCommon, 100, 500, 0, 0, 0, 0},
	{model.ArtHealing, rarityCommon, 5, 15, 0, 0, 0, 0},
	{model.ArtSickness, rarityCommon, 0, 0, 0, 0, 0, 0},
	{model.ArtRestore, rarityRare, 0, 0, 0, 0, 1, 1},
	{model.ArtTeleport, rarityUnusual, 100, 500, 0, 0, 1, 3},
	{model.ArtOrb, rarityCommon, 0, 0, 0, 0, 3, 9},
	{model.ArtCrown, rarityCommon, randomBeast, 0, 0, 0, 1, 3},
	{model.ArtProtFaery, rarityCommon, 0, 0, 0, 0, 3, 9},
}

// rnd returns a random number in [low, high] (olympia/rnd.c:rnd).
func (w *World) rnd(low, high int) int {
	n, err := w.System.RNG.Range(low, high)
	if err != nil {
		return low
	}
	return n
}

// ArtifactOf returns the artifact properties of item, or nil.
func (w *World) ArtifactOf(item id.EntityID) *model.Artifact {
	if def := w.ItemDef(item); def != nil {
		return def.Artifact
	}
	return nil
}

// HasArtifact returns the first artifact who carries of type t whose Param1
// and Param2 match p1 and p2 (zero matches anything), with charges left
// when charges is set (olympia/artifacts.c:has_artifact).
func (w *World) HasArtifact(who id.EntityID, t model.ArtifactType, p1, p2 int, charges bool) id.EntityID {
	e, ok := w.Get(who)
	if !ok {
		return id.Zero
	}
	for _, it := range e.Items {
		a := w.ArtifactOf(it.Item)
		if a != nil && a.Type == t && (p1 == 0 || a.Param1 == p1) && (p2 == 0 || a.Param2 == p2) && (!charges || a.Uses > 0) {
			return it.Item
		}
	}
	return id.Zero
}

// BestArtifact returns the artifact of type t with the largest Param1 that
// who carries, restricted to Param2 == p2 when p2 is non-zero
// (olympia/artifacts.c:best_artifact).
func (w *World) BestArtifact(who id.EntityID, t model.ArtifactType, p2 int) (id.EntityID, int) {
	e, ok := w.Get(who)
	if !ok {
		return id.Zero, 0
	}
	best, bestVal := id.Zero, 0
	for _, it := range e.Items {
		a := w.ArtifactOf(it.Item)
		if a != nil && a.Type == t && a.Param1 > bestVal && (p2 == 0 || a.Param2 == p2) {
			best, bestVal = it.Item, a.Param1
		}
	}
	return best, bestVal
}

// CombatArtifactBonus returns the largest bonus of who's combat artifacts
// that improve part (olympia/artifacts.c:combat_artifact_bonus).
func (w *World) CombatArtifactBonus(who id.EntityID, part int) int {
	best := 0
	if e, ok := w.Get(who); ok {
		for _, it := range e.Items {
			if a := w.ArtifactOf(it.Item); a != nil && a.Type == model.ArtCombat && a.Param2&part != 0 {
				best = max(best, a.Param1)
			}
		}
	}
	return best
}

// UseArtifactCharge spends one charge of an artifact and destroys it when
// none are left, reporting whether it vanished.
func (w *World) UseArtifactCharge(who, item id.EntityID) bool {
	a := w.ArtifactOf(item)
	if a == nil {
		return false
	}
	a.Uses--
	if a.Uses > 0 {
		return false
	}
	w.DestroyUniqueItem(who, item)
	return true
}

// MonsterMark returns the combat strength of an item or of the unit item of
// a character (olympia/quest.c:MM).
func (w *World) MonsterMark(item id.EntityID) int {
	if e, ok := w.Get(item); ok && e.Kind == model.KindChar && e.Char != nil && e.Char.UnitItem != id.Zero {
		item = e.Char.UnitItem
	}
	if def := w.ItemDef(item); def != nil {
		return def.Attack + def.Defense
	}
	return 0
}

// catalogItems returns every item definition in id order (loop_item).
func (w *World) catalogItems() []*model.Entity {
	cat := w.catalog()
	if cat == nil {
		return nil
	}
	var out []*model.Entity
	for _, iid := range cat.ItemIDs() {
		if e := cat.Item(iid); e != nil && e.Item != nil {
			out = append(out, e)
		}
	}
	return out
}

// RandomSoldier picks a random troop type: a fighting man who costs
// maintenance (olympia/artifacts.c:random_soldier).
func (w *World) RandomSoldier() id.EntityID {
	choice, sum := id.Zero, 0
	for _, e := range w.catalogItems() {
		it := e.Item
		if it.Attack > 0 && it.Defense > 0 && it.IsManItem && it.Maintenance > 0 {
			sum++
			if w.rnd(1, sum) == 1 {
				choice = e.ID
			}
		}
	}
	return choice
}

// RandomBeast picks a random wild beast of subkind sub (any when SubNone),
// weaker beasts more often (olympia/artifacts.c:random_beast).
func (w *World) RandomBeast(sub model.Subkind) id.EntityID {
	maxMM := w.MonsterMark(55) // item_nazgul sets MAX_MM (olympia/io.c:4135)
	choice, sum := id.Zero, 0
	for _, e := range w.catalogItems() {
		it := e.Item
		if it.Attack > 0 && it.Defense > 0 && it.Wild > 0 && (sub == model.SubNone || e.Subkind == sub) && it.Maintenance == 0 {
			val := max(maxMM-w.MonsterMark(e.ID)+1, 1)
			sum += val
			if w.rnd(1, sum) <= val {
				choice = e.ID
			}
		}
	}
	return choice
}

// randomUseSkill picks a random usable subskill (olympia/artifacts.c:random_use).
func (w *World) randomUseSkill(usable func(id.EntityID) bool) id.EntityID {
	cat := w.catalog()
	if cat == nil || usable == nil {
		return id.Zero
	}
	choice, sum := id.Zero, 0
	for _, sk := range cat.SkillIDs() {
		if w.SkillSchool(sk) != sk && usable(sk) {
			sum++
			if w.rnd(1, sum) == 1 {
				choice = sk
			}
		}
	}
	return choice
}

// artifactParam fills in one parameter from a table range.
func (w *World) artifactParam(low, high int, usable func(id.EntityID) bool) int {
	switch {
	case low == high:
		return low
	case low == randomSoldier:
		return int(w.RandomSoldier())
	case low == randomBeast:
		return int(w.RandomBeast(model.SubNone))
	case low == randomUse:
		return int(w.randomUseSkill(usable))
	}
	return w.rnd(low, high)
}

// newArtifactItem creates an unenchanted artifact held by holder.
func (w *World) newArtifactItem(holder id.EntityID, name string, weight int) (*model.Entity, error) {
	piece, err := w.CreateUniqueItem(holder, model.SubMagicArtifact, name)
	if err != nil {
		return nil, fmt.Errorf("world: create artifact: %w", err)
	}
	piece.Item.Weight = weight
	piece.Item.Artifact = &model.Artifact{}
	return piece, nil
}

// enchant gives an artifact the properties of table entry ent, with a
// random set of combat parts for a combat artifact that names none
// (olympia/artifacts.c:create_random_artifact, create_combat_artifact).
func (w *World) enchant(a *model.Artifact, ent artifactEnt, usable func(id.EntityID) bool) {
	a.Type = ent.what
	a.Param1 = w.artifactParam(ent.min1, ent.max1, usable)
	a.Param2 = w.artifactParam(ent.min2, ent.max2, usable)
	a.Uses = w.artifactParam(ent.minUse, ent.maxUse, nil)
	if a.Type == model.ArtCombat && a.Param2 == 0 {
		for {
			a.Param2 |= 1 << w.rnd(0, 11)
			if w.rnd(1, 100) >= 30 {
				break
			}
		}
	}
}

// CreateRandomArtifact makes an artifact for holder: about one in five has
// no enchantment, and the rest are drawn from the artifact table by rarity.
// usable reports which skills a Speed Use artifact may speed
// (olympia/artifacts.c:create_random_artifact, get_random_artifact).
func (w *World) CreateRandomArtifact(holder id.EntityID, usable func(id.EntityID) bool) (*model.Entity, error) {
	piece, err := w.newArtifactItem(holder, "Unknown artifact", 5)
	if err != nil {
		return nil, err
	}
	if w.rnd(1, 100) < 20 {
		return piece, nil
	}
	choice, sum := 0, 0
	for i, ent := range artifactTable {
		sum += ent.rarity
		if w.rnd(1, sum) <= ent.rarity {
			choice = i
		}
	}
	w.enchant(piece.Item.Artifact, artifactTable[choice], usable)
	return piece, nil
}

// CreateSpecificArtifact makes an artifact of type t for holder, using the
// first table entry for t (olympia/artifacts.c:create_specific_artifact).
func (w *World) CreateSpecificArtifact(holder id.EntityID, t model.ArtifactType, usable func(id.EntityID) bool) (*model.Entity, error) {
	for _, ent := range artifactTable {
		if ent.what != t {
			continue
		}
		piece, err := w.newArtifactItem(holder, "Unknown ring", 5)
		if err != nil {
			return nil, err
		}
		w.enchant(piece.Item.Artifact, ent, usable)
		return piece, nil
	}
	return nil, fmt.Errorf("world: no artifact of type %d", t)
}

// NewSuffuseRing makes a one-charge Destroy Monster ring for a random beast
// (olympia/art.c:new_suffuse_ring).
func (w *World) NewSuffuseRing(holder id.EntityID) (*model.Entity, error) {
	ring, err := w.newArtifactItem(holder, "Golden ring", 1)
	if err != nil {
		return nil, err
	}
	*ring.Item.Artifact = model.Artifact{Type: model.ArtDestroy, Param1: int(w.RandomBeast(model.SubNone)), Uses: 1}
	return ring, nil
}

// MakeTeachBook makes a book (or scroll) of instruction in a random skill
// held by holder; a book has 7 to 28 days of instruction and may rarely be
// a Tome of Magic, Great Bible, or Tome of All Knowledge
// (olympia/quest.c:make_teach_book). Skills forbidden where the book is
// made are never chosen; see bookProscriptions.
func (w *World) MakeTeachBook(holder id.EntityID, rare, category bool, sub model.Subkind) (*model.Entity, error) {
	cat := w.catalog()
	if cat == nil {
		return nil, fmt.Errorf("world: make_teach_book: no catalog")
	}
	schoolSub := func(sk id.EntityID) model.Subkind {
		if e := w.skillEntity(w.SkillSchool(sk)); e != nil {
			return e.Subkind
		}
		return model.SubNone
	}
	common := func(sk id.EntityID) bool {
		s := schoolSub(sk)
		return s != model.SubMagic && s != model.SubReligion
	}
	const advSorcery, basicReligion = id.EntityID(3300), id.EntityID(3500)
	// INTENT: olympia/quest.c:make_teach_book compares only the skill itself
	// with the proscribed list, which names schools, so a city that forbids
	// Magic could still sell a book of a Magic spell; its school is checked
	// too, as STUDY does (olympia/use.c:check_study).
	forbidden := w.bookProscriptions(holder)
	proscribed := func(sk id.EntityID) bool {
		return slices.Contains(forbidden, sk) || slices.Contains(forbidden, w.SkillSchool(sk))
	}
	skill, count := id.Zero, 0
	for _, sk := range cat.SkillIDs() {
		if sk == advSorcery || sk == basicReligion || proscribed(sk) {
			continue
		}
		school := w.SkillSchool(sk)
		if sk != school {
			if def := w.SkillDef(school); def == nil || !slices.Contains(def.Offered, sk) {
				continue
			}
		}
		if category && school != sk {
			continue
		}
		if rare && common(sk) {
			continue
		}
		count++
		if w.rnd(1, count) == 1 {
			skill = sk
		}
		// A common skill counts twice, roughly doubling its chance.
		if common(sk) {
			count++
			if w.rnd(1, count) == 1 {
				skill = sk
			}
		}
	}

	book, err := w.CreateUniqueItem(holder, sub, "")
	if err != nil {
		return nil, fmt.Errorf("world: make_teach_book: %w", err)
	}
	book.Item.BasePrice = 200
	m := &model.ItemMagic{MayStudy: []id.EntityID{skill}}
	book.Item.Magic = m
	if sub == model.SubBook {
		book.Item.Weight = 5
		m.OrbUseCount = w.rnd(7, 28)
	} else {
		book.Item.Weight = 1
		m.OrbUseCount = 1
	}
	if def := w.SkillDef(skill); def != nil && m.OrbUseCount < def.TimeToLearn {
		m.OrbUseCount = def.TimeToLearn
	}
	book.Name = "scroll"
	if sub != model.SubBook {
		return book, nil
	}
	schools := func(keep func(id.EntityID) bool) []id.EntityID {
		var out []id.EntityID
		for _, sk := range cat.SkillIDs() {
			if w.SkillSchool(sk) == sk && keep(sk) {
				out = append(out, sk)
			}
		}
		return out
	}
	// INTENT: olympia/quest.c:make_teach_book tests the book's id against
	// sk_basic_religion (a typo for the skill) when filling the Tome of Magic
	// and Tome of All Knowledge; the skill is meant, so Basic Religion is
	// left out of the Tome of All Knowledge.
	// INTENT: olympia/quest.c:make_teach_book filters only the Tome of All
	// Knowledge by the forbidden skills, although its comment says no city
	// may produce a forbidden book; every tome leaves them out, and a tome
	// left with nothing to teach stays an ordinary book.
	tome := func(name string, keep func(id.EntityID) bool) bool {
		list := schools(func(sk id.EntityID) bool { return keep(sk) && !proscribed(sk) })
		if len(list) == 0 {
			return false
		}
		book.Name, m.MayStudy = name, list
		return true
	}
	switch w.rnd(1, 300) {
	case 1:
		if tome("Tome of Magic", func(sk id.EntityID) bool { return sk != advSorcery && schoolSub(sk) == model.SubMagic }) {
			return book, nil
		}
	case 2:
		if tome("Great Bible", func(sk id.EntityID) bool { return schoolSub(sk) == model.SubReligion }) {
			return book, nil
		}
	case 3:
		if tome("Tome of All Knowledge", func(sk id.EntityID) bool { return sk != advSorcery && sk != basicReligion }) {
			return book, nil
		}
	}
	if w.rnd(1, 100) < 75 {
		book.Name = "Manual of " + w.SkillName(skill)
	} else {
		book.Name = [...]string{"old book", "rare book", "strange tome"}[w.rnd(0, 2)]
	}
	return book, nil
}

// bookProscriptions returns the skills a book made by holder may not teach:
// those of the nation controlling holder, else of the nation whose capital
// it is, else the skills forbidden by every nation that controls or has its
// capital in a city of holder's region (olympia/quest.c:make_teach_book).
//
// INTENT: olympia/quest.c:make_teach_book tests the book's holder instead of
// each city when looking for controlled cities in the region, reuses the
// city loop's variable as the intersection loop's index, and filters only
// when the last city looked at belonged to a nation. Each city's own ruler
// is used, and the intersection always applies.
func (w *World) bookProscriptions(holder id.EntityID) []id.EntityID {
	capitalOf := func(loc id.EntityID) id.EntityID {
		for _, n := range w.Nations() {
			if n.Nation.Capital == loc {
				return n.ID
			}
		}
		return id.Zero
	}
	listOf := func(nat id.EntityID) []id.EntityID {
		if def := w.NationDef(nat); def != nil {
			return slices.Clone(def.ProscribedSkills)
		}
		return nil
	}
	if nat := w.Nation(w.PlayerControlsLoc(holder)); nat != id.Zero {
		return listOf(nat)
	}
	if nat := capitalOf(holder); nat != id.Zero {
		return listOf(nat)
	}
	region := w.Region(holder)
	var out []id.EntityID
	first := true
	for _, city := range w.BySubkind(model.SubCity) {
		if w.Region(city.ID) != region {
			continue
		}
		nat := capitalOf(city.ID)
		if nat == id.Zero {
			nat = w.Nation(w.PlayerControlsLoc(city.ID))
		}
		if nat == id.Zero {
			continue
		}
		if first {
			out, first = listOf(nat), false
			continue
		}
		natList := listOf(nat)
		out = slices.DeleteFunc(out, func(sk id.EntityID) bool { return !slices.Contains(natList, sk) })
	}
	return out
}
