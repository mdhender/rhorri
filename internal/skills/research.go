// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"cmp"
	"fmt"
	"slices"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// Research rules from olympia/use.c:v_research and d_research.
const (
	researchDays       = 7  // days per research attempt
	researchCost       = 25 // gold charged on completion
	researchBaseChance = 20 // base percent chance of success
	researchReligBonus = 10 // +/- percent for a follower's strength/weakness school
)

// isResearched reports whether who has unlocked sk via RESEARCH.
func isResearched(w *world.World, who, sk id.EntityID) bool {
	entry := w.GetSkillEntry(who, sk)
	return entry != nil && entry.Researched
}

// markResearched records sk as researched on who without starting paid study
// (olympia/use.c:d_research calls p_skill_ent with know == SKILL_dont).
func markResearched(w *world.World, who, sk id.EntityID) {
	if entry := w.GetSkillEntry(who, sk); entry != nil {
		entry.Researched = true
		return
	}
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil {
		return
	}
	ch.Char.Skills = append(ch.Char.Skills, model.SkillEntry{
		Skill:      sk,
		Know:       model.SkillDont,
		Researched: true,
	})
	slices.SortFunc(ch.Char.Skills, func(a, b model.SkillEntry) int {
		return cmp.Compare(a.Skill, b.Skill)
	})
}

// cmdResearchStart implements the GM-optional RESEARCH <skill|book> command
// (olympia/use.c:v_research, disabled under #if 0 in standard TAG).
//
// When World.System.AllowResearch is enabled, nobles may research category
// skills (unlocking study without a teacher) and unteachable subskills
// (required before studying them) from a tower or, for religion skills, a
// temple. Carrying a book or having a teacher for the skill completes
// research immediately.
func cmdResearchStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	fail := func(code, msg string) (int, bool) {
		e.Emit(who, model.EventSkill, code, msg, nil)
		return 0, false
	}
	if !w.System.AllowResearch {
		return fail("research_disabled", "Research is not enabled in this game.")
	}
	if len(ctx.Args) < 1 {
		return fail("research_error", "Must specify skill to research.")
	}

	target, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		return fail("research_error", fmt.Sprintf("%s is not a valid skill.", ctx.Args[0]))
	}

	// INTENT: olympia/use.c:correct_study_item sets c->c = item without checking
	// has_item, while v_research checks c->b, so book/scroll research never ran
	// its immediate branch and did not verify ownership. We check inventory and
	// resolve the first MayStudy skill directly.
	sk := target
	var bookItem id.EntityID
	if ent := entity(e, target); ent != nil && ent.Kind == model.KindItem {
		if w.HasItem(who, target) >= 1 && ent.Item != nil && ent.Item.Magic != nil && len(ent.Item.Magic.MayStudy) > 0 {
			bookItem = target
			sk = ent.Item.Magic.MayStudy[0]
		}
	}
	if skillDef(e, sk) == nil {
		return fail("research_error", fmt.Sprintf("%s is not a valid skill.", ctx.Args[0]))
	}
	if SkillLevel(e, who, sk) > 0 {
		return fail("research_already_known", fmt.Sprintf("%s already knows %s.", who, w.SkillName(sk)))
	}
	if entry := w.GetSkillEntry(who, sk); entry != nil && (entry.Researched || entry.Know != model.SkillDont) {
		return fail("research_already_researched", fmt.Sprintf("%s has already researched %s.", who, w.SkillName(sk)))
	}
	if !checkSkillCompatibility(ctx, sk, "research") {
		return 0, false
	}

	parent := skillSchool(e, sk)
	category := parent == sk
	var teachable, guild bool
	if !category {
		pdef := skillDef(e, parent)
		teachable = slices.Contains(pdef.Offered, sk)
		guild = slices.Contains(pdef.Guild, sk)
	}
	if teachable {
		return fail("research_not_required",
			fmt.Sprintf("%s does not require research. You may study that skill at any time.", w.SkillName(sk)))
	}
	if guild {
		return fail("research_guild", "Guild skills may only be studied in a guild.")
	}
	if !category && SkillLevel(e, who, parent) < 1 {
		return fail("research_missing_prereq",
			fmt.Sprintf("Before you can research %s, you must learn %s.", w.SkillName(sk), w.SkillName(parent)))
	}

	if bookItem != id.Zero {
		markResearched(w, who, sk)
		e.Emit(who, model.EventSkill, "research_immediate_book",
			fmt.Sprintf("You research %s immediately from %s.", w.SkillName(sk), e.ItemName(bookItem)),
			map[string]any{"skill": sk.Code(), "item": bookItem.Code()})
		consumeScroll(e, who, bookItem, researchDays)
		return 0, true
	}

	// Specific instruction (a teacher, location, or book teaching sk itself)
	// completes research immediately; generic school instruction does not unlock
	// unteachable subskills.
	if bt, book, _ := beingTaught(e, who, sk); bt == taughtSpecific {
		markResearched(w, who, sk)
		if book != id.Zero {
			e.Emit(who, model.EventSkill, "research_immediate_book",
				fmt.Sprintf("You research %s immediately from %s.", w.SkillName(sk), e.ItemName(book)),
				map[string]any{"skill": sk.Code(), "item": book.Code()})
			consumeScroll(e, who, book, researchDays)
		} else {
			e.Emit(who, model.EventSkill, "research_immediate_teacher",
				fmt.Sprintf("Your teacher helps you research %s immediately.", w.SkillName(sk)),
				map[string]any{"skill": sk.Code()})
		}
		return 0, true
	}

	if w.HasItem(who, ItemGold) < researchCost {
		return fail("research_no_gold", fmt.Sprintf("Can't afford %d gold to research.", researchCost))
	}

	where := w.Subloc(who)
	loc, ok := w.Get(where)
	// INTENT: olympia/use.c:3207 checks legacy G2 sk_religion (150) rather than
	// TAG's religion_skill(sk) (schools 2000..2700). Any religion skill requires
	// a temple; other skills require a tower.
	if isReligionSkill(e, sk) {
		if !ok || loc.Subkind != model.SubTemple {
			return fail("research_needs_temple", fmt.Sprintf("%s may only be researched in a temple.", w.SkillName(sk)))
		}
		if w.BuildingOwner(where) != who {
			return fail("research_not_owner", "Must be the first character inside the temple to research.")
		}
	} else {
		if !ok || loc.Subkind != model.SubTower {
			return fail("research_needs_tower", "Research must be performed in a tower.")
		}
		if w.BuildingOwner(where) != who {
			return fail("research_not_owner", "Must be the first character inside the tower to research.")
		}
	}

	ctx.Cmd.UseSkill = sk
	e.Emit(who, model.EventSkill, "research_start", fmt.Sprintf("Research %s.", w.SkillName(sk)),
		map[string]any{"skill": sk.Code()})
	return researchDays, true
}

// cmdResearchFinish completes a 7-day RESEARCH attempt (olympia/use.c:d_research).
func cmdResearchFinish(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	sk := ctx.Cmd.UseSkill
	if skillDef(e, sk) == nil {
		return true, false
	}
	if !charge(w, who, researchCost) {
		e.Emit(who, model.EventSkill, "research_no_gold", fmt.Sprintf("Can't afford %d gold to research.", researchCost), nil)
		return true, false
	}

	chance := researchBaseChance
	if rel := followerReligion(e, who); rel != nil {
		school := skillSchool(e, sk)
		if rel.Strength == school {
			chance += researchReligBonus
		}
		if rel.Weakness == school {
			chance -= researchReligBonus
		}
	}

	roll, err := w.System.RNG.Range(1, 100)
	if err != nil || roll > chance {
		e.Emit(who, model.EventSkill, "research_failed", "Research is unsuccessful.",
			map[string]any{"skill": sk.Code()})
		return true, false
	}

	markResearched(w, who, sk)
	e.Emit(who, model.EventSkill, "research_success",
		fmt.Sprintf("Research successful for %s. To begin learning this skill, order 'study %s'.", w.SkillName(sk), sk),
		map[string]any{"skill": sk.Code()})
	return true, true
}
