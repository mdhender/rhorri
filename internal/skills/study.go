// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills

import (
	"fmt"
	"slices"
	"strconv"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/world"
)

// teaching is the kind of instruction a student receives
// (NOT_TAUGHT, TAUGHT_SPECIFIC, TAUGHT_GENERIC, TAUGHT_STUDYPOINTS in olympia/use.h).
type teaching int

const (
	notTaught teaching = iota
	taughtSpecific
	taughtGeneric
	taughtStudyPoints
)

// Study rules from r.texi "Skills".
const (
	studyDays        = 7   // length of one STUDY order
	studyCost        = 100 // gold to begin studying a skill
	maxStudents      = 5   // students one teacher can instruct
	baseSkillsFreeNP = 3   // category skills learned before each costs an extra NP
	guildCost        = 250 // gold to dedicate a tower as a guild hall
)

// studyPointSkills are the common category skills that study points can
// teach (olympia/use.c:being_taught; r.texi "Study Points").
var studyPointSkills = []id.EntityID{
	SkillShipcraft, SkillCombat, SkillConstruction, SkillForestry,
	SkillMining, SkillTrading, SkillRanger,
}

// Keys STUDY keeps in model.Command.Data.
const (
	dataStudyAlone  = "alone"  // 1 while the student studies alone in a tower
	dataStudyPoints = "points" // 1 when the player allowed study points
)

// cmdStudyStart implements STUDY <skill> [use-study-points]
// (olympia/use.c:v_study). A non-zero second argument lets the noble spend
// the faction's study points when no other instruction is available.
func cmdStudyStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if len(ctx.Args) < 1 {
		e.Emit(who, model.EventSkill, "study_error", "Must specify a skill to study.", nil)
		return 0, false
	}
	sk, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		sk = id.Zero
	}
	points := 0
	if len(ctx.Args) >= 2 {
		if n, err := strconv.Atoi(ctx.Args[1]); err == nil && n != 0 {
			points = 1
		}
	}
	if !checkStudy(ctx, sk, points != 0, true) {
		return 0, false
	}
	if entry := w.GetSkillEntry(who, sk); (entry == nil || entry.Know == model.SkillDont) && !beginStudy(ctx, sk) {
		return 0, false
	}
	alone := 0
	if where, ok := w.Get(w.Subloc(who)); ok && where.Subkind == model.SubTower && aloneHere(e, who) {
		alone = 1
	}
	ctx.Cmd.UseSkill = sk
	ctx.Cmd.Data = map[string]int{dataStudyAlone: alone, dataStudyPoints: points}
	e.Emit(who, model.EventSkill, "study_start",
		fmt.Sprintf("Study %s for %d days.", w.SkillName(sk), studyDays),
		map[string]any{"skill": sk.Code()})
	return studyDays, true
}

// cmdStudyFinish runs one day of study (olympia/use.c:d_study). Each day of
// study this turn is worth less than the last; instruction multiplies it for
// teachable skills; solitude in a tower, a follower's god, and learning
// artifacts take days off the total needed.
func cmdStudyFinish(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	sk := ctx.Cmd.UseSkill
	def := skillDef(e, sk)
	ch, ok := w.Get(who)
	if def == nil || !ok || ch.Char == nil {
		return true, false
	}

	ch.Char.Studied++
	var diminish int
	switch {
	case ch.Char.Studied <= 7:
		diminish = 14
	case ch.Char.Studied <= 14:
		diminish = 8
	case ch.Char.Studied <= 21:
		diminish = 4
	default:
		diminish = 2
	}

	parent := skillSchool(e, sk)
	category := parent == sk
	teachable := !category && slices.Contains(skillDef(e, parent).Offered, sk)
	npc := w.IsNPC(who)
	researched := w.System.AllowResearch && isResearched(w, who, sk)

	bt, book, artifactBonus := beingTaught(e, who, sk)
	if !npc && category && bt == notTaught && !researched {
		e.Emit(who, model.EventSkill, "study_needs_teacher", "Category skills may only be learned with a teacher.", nil)
		return true, false
	}
	if (teachable || category) && bt == taughtStudyPoints && ctx.Cmd.Data[dataStudyPoints] == 0 {
		if category && !researched {
			e.Emit(who, model.EventSkill, "study_needs_points_flag",
				fmt.Sprintf("You have no source of instruction. To use study points, add a flag to your study command, e.g., study %s 1", sk), nil)
			return true, false
		}
		bt = notTaught
	}
	if teachable && bt != notTaught {
		switch bt {
		case taughtGeneric:
			diminish *= 2
		case taughtSpecific:
			diminish *= 4
		case taughtStudyPoints:
			useStudyPoint(w, who)
		}
	}
	if category && bt == taughtStudyPoints {
		useStudyPoint(w, who)
	}
	if (teachable || category) && bt != notTaught && book != id.Zero {
		consumeScroll(e, who, book, 1)
	}

	npcPenalty := 1
	if npc {
		npcPenalty = 2
	}
	entry := ensureSkillEntry(w, who, sk)
	entry.DaysStudied += model.StudyUnitsPerDay * diminish / (14 * npcPenalty)

	religionBonus := 0
	if rel := followerReligion(e, who); rel != nil {
		if rel.Strength == parent {
			religionBonus = model.StudyUnitsPerDay
		}
		if rel.Weakness == parent {
			religionBonus = -2 * model.StudyUnitsPerDay
		}
	}
	if where, ok := w.Get(w.Subloc(who)); !ok || where.Subkind != model.SubTower || !aloneHere(e, who) {
		if ctx.Cmd.Data == nil {
			ctx.Cmd.Data = make(map[string]int)
		}
		ctx.Cmd.Data[dataStudyAlone] = 0
	}
	buildingBonus := 0
	if ctx.Cmd.Data[dataStudyAlone] != 0 {
		buildingBonus = model.StudyUnitsPerDay
	}
	// INTENT: olympia/use.c:d_study adds the artifact's param1 (1 or 2) to a
	// total kept in TOUGH_NUM (1/2520 day) units, so Fast Learning and Fast
	// Teaching artifacts save a fraction of a second. r.texi "Fast Learning"
	// and "Fast Teaching" say they save one or two days; param1 is days here.
	if _, days := bestArtifact(e, who, model.ArtLearning, 0); days > 0 {
		artifactBonus += days * model.StudyUnitsPerDay
	}

	if entry.DaysStudied+religionBonus+buildingBonus+artifactBonus >= def.TimeToLearn*model.StudyUnitsPerDay {
		if buildingBonus > 0 {
			e.Emit(who, model.EventSkill, "study_solitude", "Your study benefits from the solitude of your tower.", nil)
		}
		if religionBonus > 0 {
			e.Emit(who, model.EventSkill, "study_inspired", "Your study is inspired by holy energy.", nil)
		}
		if religionBonus < 0 {
			e.Emit(who, model.EventSkill, "study_offended", "This topic offends your values and is difficult to learn.", nil)
		}
		if !endStudy(ctx, sk) {
			return true, false
		}
		learnSkill(e, who, sk)
		return true, true
	}
	if ctx.Cmd.DaysExecuting >= ctx.Cmd.Wait {
		e.Emit(who, model.EventSkill, "study_progress",
			fmt.Sprintf("Studied %s: %d.%02d of %d days.", w.SkillName(sk),
				entry.DaysStudied/model.StudyUnitsPerDay,
				entry.DaysStudied%model.StudyUnitsPerDay*100/model.StudyUnitsPerDay, def.TimeToLearn),
			map[string]any{"skill": sk.Code(), "units": entry.DaysStudied, "required": def.TimeToLearn})
		return true, true
	}
	return false, true
}

// checkSkillCompatibility enforces nation proscriptions and priest/mage/guild
// compatibility rules shared by STUDY and RESEARCH (olympia/use.c:check_study).
func checkSkillCompatibility(ctx *sim.Context, sk id.EntityID, prefix string) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	fail := func(suffix, msg string) bool {
		e.Emit(who, model.EventSkill, prefix+"_"+suffix, msg, nil)
		return false
	}
	parent := skillSchool(e, sk)
	if nation := w.NationDef(w.Nation(who)); nation != nil &&
		(slices.Contains(nation.ProscribedSkills, sk) || slices.Contains(nation.ProscribedSkills, parent)) {
		return fail("proscribed", fmt.Sprintf("%ss may not learn that skill.", nation.Citizen))
	}
	if sk == SkillBasicReligion || sk == SkillAdvSorcery {
		return fail("forbidden", fmt.Sprintf("You cannot %s that skill.", prefix))
	}
	priest := priestOf(e, who)
	religion := isReligionSkill(e, sk)
	magic := isMagicSkill(e, sk)
	if priest != id.Zero && religion && parent != SkillBasicReligion && parent != priest {
		return fail("second_religion", "A priest may not learn a second religion.")
	}
	if religion && parent != SkillBasicReligion {
		if g := guildMember(w, who); g != id.Zero {
			if rel := religionDef(e, parent); rel != nil && g != rel.Strength {
				return fail("guild_religion",
					fmt.Sprintf("Because you're a member of the %s Guild, the %s will not accept you.", w.SkillName(g), w.SkillName(sk)))
			}
		}
	}
	if magic && priest != id.Zero {
		return fail("priest_magic", "Priests may not study magic.")
	}
	if magic && followedPriest(w, who) != id.Zero {
		return fail("follower_magic", "Your dedication to your god prevents you from learning magic.")
	}
	if rel := religionDef(e, priest); rel != nil && rel.Weakness == sk {
		return fail("weakness", "Priests may not study their weakness skill.")
	}
	if religion && isWizard(e, who) {
		return fail("mage_religion", "Magicians may not study religion.")
	}
	return true
}

// checkStudy reports whether who may study sk, explaining why not
// (olympia/use.c:check_study). Instruction rules apply only when
// requiresInstruction is set and who is not an NPC.
func checkStudy(ctx *sim.Context, sk id.EntityID, points, requiresInstruction bool) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	fail := func(code, msg string) bool {
		e.Emit(who, model.EventSkill, code, msg, nil)
		return false
	}
	def := skillDef(e, sk)
	if def == nil {
		return fail("study_error", fmt.Sprintf("%s is not a valid skill.", ctx.Args[0]))
	}
	parent := skillSchool(e, sk)
	if parent != sk && SkillLevel(e, who, parent) < 1 {
		return fail("study_missing_prereq",
			fmt.Sprintf("%s must be learned before %s can be known.", w.SkillName(parent), sk))
	}
	if entry := w.GetSkillEntry(who, sk); entry != nil && entry.Know == model.SkillKnown {
		return fail("study_already_known", fmt.Sprintf("Already know %s.", w.SkillName(sk)))
	}
	if !checkSkillCompatibility(ctx, sk, "study") {
		return false
	}
	if w.IsNPC(who) || !requiresInstruction {
		return true
	}

	category := parent == sk
	var teachable, guild bool
	if !category {
		pdef := skillDef(e, parent)
		teachable = slices.Contains(pdef.Offered, sk)
		guild = slices.Contains(pdef.Guild, sk)
	}
	unteachable := !category && !teachable && !guild
	researched := w.System.AllowResearch && isResearched(w, who, sk)

	bt, _, _ := beingTaught(e, who, sk)
	if category && !researched && bt == taughtStudyPoints && !points {
		return fail("study_needs_points_flag",
			fmt.Sprintf("You have no source of instruction. To use study points, add a flag to your study command, e.g., study %s 1", sk))
	}
	if category && !researched && bt == notTaught {
		return fail("study_needs_teacher", "Category skills may only be learned with a teacher.")
	}
	if guild && guildMember(w, who) != parent {
		return fail("study_guild_member", "You must be a guild member to learn that skill.")
	}
	if guild && guildOf(w, w.Subloc(who)) != parent {
		return fail("study_guild_hall", "Guild skills may only be studied in a guild.")
	}
	if unteachable && w.System.AllowResearch && !researched {
		return fail("study_needs_research", fmt.Sprintf("Must research %s before studying it.", w.SkillName(sk)))
	}
	if unteachable && bt != notTaught {
		e.Emit(who, model.EventSkill, "study_unteachable",
			fmt.Sprintf("Instruction does not benefit in learning %s.", w.SkillName(sk)), nil)
	}
	return true
}

// beginStudy charges the study fee and records the skill as being learned
// (olympia/use.c:begin_study).
func beginStudy(ctx *sim.Context, sk id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if !w.IsNPC(who) {
		if np := studyNPs(e, who, sk, false); np > 0 {
			e.Emit(who, model.EventSkill, "study_np_notice",
				fmt.Sprintf("It will require %d noble point(s) to complete the study of %s.", np, sk), nil)
		}
		if !charge(w, who, studyCost) {
			e.Emit(who, model.EventSkill, "study_no_gold", fmt.Sprintf("Cannot afford %d gold to begin study.", studyCost), nil)
			return false
		}
		e.Emit(who, model.EventSkill, "study_paid", fmt.Sprintf("Paid %d gold to begin study.", studyCost),
			map[string]any{"gold": studyCost})
	}
	_ = w.SetSkill(who, sk, model.SkillLearning, 0)
	return true
}

// studyNPs returns the noble points needed to learn sk: its own cost plus
// one when it would be the fourth or later category skill. Basic Religion
// and Advanced Sorcery do not count. begin_study counts skills being
// learned too; end_study counts only known ones.
func studyNPs(e *sim.Engine, who, sk id.EntityID, knownOnly bool) int {
	def := skillDef(e, sk)
	np := def.NPReq
	ch, ok := e.World.Get(who)
	if !ok || ch.Char == nil || def.RequiredSkill != id.Zero {
		return np
	}
	schools := 0
	for _, s := range ch.Char.Skills {
		if s.Skill == SkillBasicReligion || s.Skill == SkillAdvSorcery || s.Know == model.SkillDont || (knownOnly && s.Know != model.SkillKnown) {
			continue
		}
		if sd := skillDef(e, s.Skill); sd != nil && sd.RequiredSkill == id.Zero {
			schools++
		}
	}
	if schools >= baseSkillsFreeNP {
		np++
	}
	return np
}

// endStudy charges the noble points needed to finish learning sk
// (olympia/use.c:end_study).
//
// INTENT: end_study ignores the result of deduct_np, so a noble learns the
// skill even when the faction cannot pay. r.texi "Costs" says the points are
// paid when study is completed; without them study stops short and resumes
// later with the credit kept.
func endStudy(ctx *sim.Context, sk id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	np := studyNPs(e, who, sk, true)
	if np <= 0 {
		return true
	}
	pe, ok := w.Get(w.Player(who))
	if w.IsNPC(who) || !ok || pe.Player == nil || pe.Player.NoblePoints < np {
		e.Emit(who, model.EventSkill, "study_needs_np",
			fmt.Sprintf("%d noble point(s) are required to complete the study of %s.", np, sk), nil)
		return false
	}
	pe.Player.NoblePoints -= np
	e.Emit(who, model.EventSkill, "study_np_paid",
		fmt.Sprintf("Deducted %d noble point(s) to complete study.", np), map[string]any{"np": np})
	return true
}

// learnSkill grants sk to who with its side effects: archery's missile
// attack, magic's aura and break from any god, and a new priest's strength
// skill and Basic Religion, and piety enough to dedicate a temple
// (olympia/use.c:learn_skill).
func learnSkill(e *sim.Engine, who, sk id.EntityID) bool {
	w := e.World
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil {
		return false
	}
	parent := skillSchool(e, sk)
	if nation := w.NationDef(w.Nation(who)); nation != nil &&
		(slices.Contains(nation.ProscribedSkills, sk) || slices.Contains(nation.ProscribedSkills, parent)) {
		return false
	}
	ensureSkillEntry(w, who, sk)
	switch sk {
	case SkillArchery:
		if ch.Char.Missile < 50 {
			ch.Char.Missile += 50
		}
	case SkillPersonalFTTD:
		ch.Char.PersonalBreakPoint = 100
	}

	if isMagicSkill(e, sk) {
		if ch.Char.Magic == nil {
			ch.Char.Magic = &model.CharMagic{}
		}
		ch.Char.Magic.MaxAura++
		ch.Char.Magic.CurAura++
		ch.Char.Magic.Magician = true
		e.Emit(who, model.EventSkill, "aura_max", fmt.Sprintf("Maximum aura now %d.", ch.Char.Magic.MaxAura), nil)
		leaveGod(e, who, "has become a heretic")
	}

	if isReligionSkill(e, sk) && priestOf(e, who) == id.Zero {
		leaveGod(e, who, "has become a priest")
		for _, s := range slices.Clone(ch.Char.Skills) {
			if s.Know == model.SkillKnown && isMagicSkill(e, s.Skill) {
				forgetSkill(e, who, s.Skill)
			}
		}
		if ch.Char.Magic != nil {
			ch.Char.Magic.MaxAura = 0
			ch.Char.Magic.CurAura = 0
		}
		if rel := religionDef(e, sk); rel != nil {
			if skillDef(e, rel.Weakness) != nil {
				forgetSkill(e, who, rel.Weakness)
			}
			if skillDef(e, rel.Strength) != nil {
				learnSkill(e, who, rel.Strength)
			}
		}
		_ = w.SetSkill(who, sk, model.SkillKnown, 0)
		learnSkill(e, who, SkillBasicReligion)
		if def := skillDef(e, SkillDedicateTemple); def != nil && def.Piety > 0 {
			addPiety(e, who, def.Piety, false)
			god := w.SkillName(sk)
			if rel := religionDef(e, sk); rel != nil {
				god = rel.GodName
			}
			e.Emit(who, model.EventReligion, "priest_piety_grant",
				fmt.Sprintf("%s grants you %d piety for your new devotion as priest.", god, def.Piety),
				map[string]any{"piety": def.Piety})
		}
	}

	_ = w.SetSkill(who, sk, model.SkillKnown, 0)
	e.Emit(who, model.EventSkill, "skill_learned", fmt.Sprintf("Learned %s.", w.SkillName(sk)),
		map[string]any{"skill": sk.Code()})
	return true
}

// ensureSkillEntry returns who's entry for sk, adding one as being learned
// when there is none (olympia/use.c:p_skill_ent).
func ensureSkillEntry(w *world.World, who, sk id.EntityID) *model.SkillEntry {
	if entry := w.GetSkillEntry(who, sk); entry != nil {
		return entry
	}
	_ = w.SetSkill(who, sk, model.SkillLearning, 0)
	return w.GetSkillEntry(who, sk)
}

// leaveGod ends who's dedication to a priest and tells the priest why.
func leaveGod(e *sim.Engine, who id.EntityID, why string) {
	w := e.World
	priest := followedPriest(w, who)
	if priest == id.Zero {
		return
	}
	e.EmitTarget(priest, who, model.EventSkill, "follower_lost",
		fmt.Sprintf("An angel informs you that your follower %s %s.", who, why), nil)
	if pe, ok := w.Get(priest); ok && pe.Char != nil && pe.Char.Religion != nil {
		pe.Char.Religion.Followers = slices.DeleteFunc(pe.Char.Religion.Followers, func(f id.EntityID) bool { return f == who })
	}
	if ch, ok := w.Get(who); ok && ch.Char != nil && ch.Char.Religion != nil {
		ch.Char.Religion.Priest = id.Zero
	}
}

// useStudyPoint spends one of the faction's study points (olympia/use.c:use_studypoint).
func useStudyPoint(w *world.World, who id.EntityID) {
	if pe, ok := w.Get(w.Player(who)); ok && pe.Player != nil && pe.Player.JumpStart > 0 {
		pe.Player.JumpStart--
	}
}

// beingTaught finds the best instruction who has for sk, preferring
// instruction in sk itself to instruction in its school, and a city, guild,
// or teacher to a book (olympia/use.c:being_taught). It returns the book
// used, if any, and the study credit a teacher's Fast Teaching artifact adds.
//
// INTENT: being_taught lets a student benefit while at most six other
// students are ahead of him (loc <= 6), so seven nobles share one class;
// r.texi "Instruction" and "teach" say a teacher has five students and show
// the sixth getting nothing. It also adds the teacher's Fast Teaching
// bonus to students of other subjects; here only his students get it.
func beingTaught(e *sim.Engine, who, sk id.EntityID) (teaching, id.EntityID, int) {
	w := e.World
	school := skillSchool(e, sk)
	where := w.Subloc(who)
	specific, generic := false, false
	if loc, ok := w.Get(where); ok && loc.Subloc != nil {
		specific = slices.Contains(loc.Subloc.Teaches, sk)
		generic = slices.Contains(loc.Subloc.Teaches, school)
	}

	bonus := 0
	if teachablePlace(e, where, sk) {
		var teacher *model.Entity
		for _, c := range w.AllCharHere(where) {
			if ce, ok := w.Get(c); ok && ce.Command != nil && ce.Command.Line == "teach" && ce.Command.State == sim.StateRun {
				teacher = ce
				break
			}
		}
		if teacher != nil {
			subject := teacher.Command.UseSkill
			ahead := 0
			for _, c := range w.AllCharHere(where) {
				if c == who {
					break
				}
				if ce, ok := w.Get(c); ok && ce.Command != nil && ce.Command.Line == "study" &&
					(ce.Command.UseSkill == subject || skillSchool(e, ce.Command.UseSkill) == subject) {
					ahead++
				}
			}
			if ahead < maxStudents && (subject == sk || subject == school) {
				specific = specific || subject == sk
				generic = generic || subject == school
				if _, days := bestArtifact(e, teacher.ID, model.ArtTeaching, 0); days > 0 {
					bonus = days * model.StudyUnitsPerDay
				}
			}
		}
	}

	var specificBook, genericBook id.EntityID
	if ch, ok := w.Get(who); ok {
		for _, it := range ch.Items {
			ie := entity(e, it.Item)
			if ie == nil || ie.Subkind != model.SubBook || ie.Item == nil || ie.Item.Magic == nil || ie.Item.Magic.OrbUseCount <= 0 {
				continue
			}
			if slices.Contains(ie.Item.Magic.MayStudy, sk) {
				specificBook = it.Item
				break
			}
			if slices.Contains(ie.Item.Magic.MayStudy, school) {
				genericBook = it.Item
			}
		}
	}

	points := false
	if slices.Contains(studyPointSkills, sk) {
		if pe, ok := w.Get(w.Player(who)); ok && pe.Player != nil && pe.Player.JumpStart > 0 {
			points = true
		}
	}

	switch {
	case specific:
		return taughtSpecific, id.Zero, bonus
	case specificBook != id.Zero:
		return taughtSpecific, specificBook, bonus
	case generic:
		return taughtGeneric, id.Zero, bonus
	case genericBook != id.Zero:
		return taughtGeneric, genericBook, bonus
	case points:
		return taughtStudyPoints, id.Zero, bonus
	}
	return notTaught, id.Zero, bonus
}

// teachablePlace reports whether nobles can teach sk at where: any tower, or
// a guild hall of sk's school (olympia/use.c:teachable_place).
func teachablePlace(e *sim.Engine, where, sk id.EntityID) bool {
	if loc, ok := e.World.Get(where); ok && loc.Subkind == model.SubTower {
		return true
	}
	g := guildOf(e.World, where)
	return g != id.Zero && g == skillSchool(e, sk)
}

// aloneHere reports whether who is the only noble where it is and has no
// men or fighters other than angels, golems and ninjas
// (olympia/use.c:alone_here, olympia/u.c:count_any_real).
func aloneHere(e *sim.Engine, who id.EntityID) bool {
	w := e.World
	if len(w.AllCharHere(w.Subloc(who))) != 1 {
		return false
	}
	ch, ok := w.Get(who)
	if !ok {
		return false
	}
	for _, it := range ch.Items {
		switch it.Item {
		case ItemNinja, ItemAngel, ItemDirtGolem, ItemFleshGolem, ItemIronGolem:
			continue
		}
		def := e.ItemDef(it.Item)
		if it.Qty > 0 && (it.Item == ItemGhostWarrior ||
			def != nil && (def.IsManItem || def.Attack > 0 || def.Defense > 0 || def.Missile > 0)) {
			return false
		}
	}
	return true
}

// cmdTeachStart implements TEACH <skill> [days] (olympia/use.c:v_teach).
// The teacher's priority drops by two so his class ends after his
// students' study each evening.
func cmdTeachStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	fail := func(code, msg string) (int, bool) {
		e.Emit(who, model.EventSkill, code, msg, nil)
		return 0, false
	}
	if len(ctx.Args) < 1 {
		return fail("teach_error", "Must specify a skill to teach.")
	}
	sk, err := id.ParseBracketed(ctx.Args[0])
	if err != nil || skillDef(e, sk) == nil {
		return fail("teach_error", fmt.Sprintf("%s is not a valid skill.", ctx.Args[0]))
	}
	if entry := w.GetSkillEntry(who, sk); entry == nil || entry.Know != model.SkillKnown {
		return fail("teach_unknown", "You cannot teach a skill you don't know.")
	}
	where := w.Subloc(who)
	if !teachablePlace(e, where, sk) {
		return fail("teach_place", "Teaching must be performed in a tower or (appropriate) guild.")
	}
	for _, c := range w.AllCharHere(where) {
		if c == who {
			break
		}
		if ce, ok := w.Get(c); ok && ce.Command != nil && ce.Command.Line == "teach" {
			e.Emit(who, model.EventSkill, "teach_other_teacher",
				"Someone else is already teaching here. Your teaching won't be effective until they stop.", nil)
			break
		}
	}
	days := studyDays
	if len(ctx.Args) >= 2 {
		if d, err := strconv.Atoi(ctx.Args[1]); err == nil && d > 0 {
			days = d
		}
	}
	ctx.Cmd.UseSkill = sk
	ctx.Cmd.Priority += 2
	e.Emit(who, model.EventSkill, "teach_start",
		fmt.Sprintf("Teaching %s for %d days.", w.SkillName(sk), days), map[string]any{"skill": sk.Code()})
	return days, true
}

// practiceCheck reports whether who may practice sk (shared by
// olympia/use.c:v_practice and d_practice).
//
// INTENT: v_practice accepts a skill granted only by an artifact, and
// d_practice then adds an empty, unknown skill entry to hold the experience.
// Practice here requires knowing the skill.
func practiceCheck(ctx *sim.Context, sk id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	def := skillDef(e, sk)
	if def == nil {
		e.Emit(who, model.EventSkill, "practice_error", fmt.Sprintf("%s is not a valid skill.", sk), nil)
		return false
	}
	if entry := w.GetSkillEntry(who, sk); entry == nil || entry.Know != model.SkillKnown {
		e.Emit(who, model.EventSkill, "practice_unknown", "Oddly enough, you must know a skill before practicing it.", nil)
		return false
	}
	if def.PracticeTime <= 0 {
		e.Emit(who, model.EventSkill, "practice_none", fmt.Sprintf("Cannot practice %s.", sk), nil)
		return false
	}
	return true
}

// cmdPracticeStart implements PRACTICE <skill> (olympia/use.c:v_practice):
// pay the practice cost and practice for the skill's practice time, longer
// for experienced nobles when the skill is progressive.
func cmdPracticeStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	if len(ctx.Args) < 1 {
		e.Emit(who, model.EventSkill, "practice_error", "Must specify a skill to practice.", nil)
		return 0, false
	}
	sk, err := id.ParseBracketed(ctx.Args[0])
	if err != nil {
		e.Emit(who, model.EventSkill, "practice_error", fmt.Sprintf("%s is not a valid skill.", ctx.Args[0]), nil)
		return 0, false
	}
	if !practiceCheck(ctx, sk) {
		return 0, false
	}
	def := skillDef(e, sk)
	if !charge(w, who, def.PracticeCost) {
		e.Emit(who, model.EventSkill, "practice_no_gold",
			fmt.Sprintf("Can't afford %d gold to practice %s.", def.PracticeCost, w.SkillName(sk)), nil)
		return 0, false
	}
	days := def.PracticeTime
	if def.PracticeProg > 0 {
		days += w.GetSkillEntry(who, sk).Experience / def.PracticeProg
	}
	ctx.Cmd.UseSkill = sk
	e.Emit(who, model.EventSkill, "practice_start",
		fmt.Sprintf("Practice %s for %d days.", w.SkillName(sk), days), map[string]any{"skill": sk.Code()})
	return days, true
}

// cmdPracticeFinish raises who's experience in the practiced skill by one
// (olympia/use.c:d_practice). Practice cut short earns nothing.
func cmdPracticeFinish(ctx *sim.Context) (bool, bool) {
	sk := ctx.Cmd.UseSkill
	if !practiceCheck(ctx, sk) {
		return true, false
	}
	entry := ctx.World.GetSkillEntry(ctx.Who, sk)
	entry.Experience++
	ctx.Engine.Emit(ctx.Who, model.EventSkill, "practice_done",
		fmt.Sprintf("You are now level %d in experience for %s.", entry.Experience, ctx.World.SkillName(sk)),
		map[string]any{"skill": sk.Code(), "experience": entry.Experience})
	return true, true
}

// cmdForget implements FORGET <skill> (olympia/use.c:v_forget).
func cmdForget(ctx *sim.Context) (int, bool) {
	e, who := ctx.Engine, ctx.Who
	var sk id.EntityID
	if len(ctx.Args) >= 1 {
		sk, _ = id.ParseBracketed(ctx.Args[0])
	}
	if skillDef(e, sk) == nil {
		e.Emit(who, model.EventSkill, "forget_error", fmt.Sprintf("%s is not a skill.", sk), nil)
		return 0, false
	}
	if !forgetSkill(e, who, sk) {
		e.Emit(who, model.EventSkill, "forget_unknown", fmt.Sprintf("Don't know any %s.", sk), nil)
		return 0, false
	}
	return 0, true
}

// forgetSkill removes sk from who, with every subskill when sk is a school,
// and lowers a magician's maximum aura (olympia/use.c:forget_skill).
func forgetSkill(e *sim.Engine, who, sk id.EntityID) bool {
	w := e.World
	ch, ok := w.Get(who)
	if !ok || ch.Char == nil || w.GetSkillEntry(who, sk) == nil {
		return false
	}
	_ = w.SetSkill(who, sk, model.SkillDont, 0)
	e.Emit(who, model.EventSkill, "skill_forgotten", fmt.Sprintf("Forgot %s.", sk), map[string]any{"skill": sk.Code()})
	if skillSchool(e, sk) == sk {
		for _, s := range slices.Clone(ch.Char.Skills) {
			if skillSchool(e, s.Skill) == sk {
				forgetSkill(e, who, s.Skill)
			}
		}
	}
	if isMagicSkill(e, sk) && ch.Char.Magic != nil {
		ch.Char.Magic.MaxAura = max(ch.Char.Magic.MaxAura-1, 0)
	}
	return true
}

// guildCheck reports whether who may turn the tower it is in into a guild
// hall for school (shared by olympia/trading.c:v_dedicate_tower and
// d_dedicate_tower).
func guildCheck(ctx *sim.Context, school id.EntityID) bool {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	fail := func(code, msg string) bool {
		e.Emit(who, model.EventSkill, code, msg, nil)
		return false
	}
	where, ok := w.Get(w.Subloc(who))
	if !ok || where.Subkind != model.SubTower {
		return fail("guild_not_tower", "To dedicate a tower, you must be inside the tower.")
	}
	if len(where.Here) != 1 {
		return fail("guild_not_alone", "Must be alone in a tower to dedicate.")
	}
	city, ok := w.Get(where.Where)
	if !ok || city.Subkind != model.SubCity {
		return fail("guild_not_city", "You may only create a guild in a city.")
	}
	for _, other := range city.Here {
		if guildOf(w, other) == school {
			return fail("guild_exists", fmt.Sprintf("There is already a guild for %s in this city.", w.SkillName(school)))
		}
	}
	if guildMember(w, who) != school && !canJoinGuild(e, who, school) {
		return fail("guild_cannot_join", "You must be a guild member or ready to join to dedicate a guild.")
	}
	return true
}

// cmdGuildStart implements GUILD <skill school>: dedicate the tower who is
// alone in, inside a city, as that school's guild hall
// (olympia/trading.c:v_dedicate_tower).
func cmdGuildStart(ctx *sim.Context) (int, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	fail := func(code, msg string) (int, bool) {
		e.Emit(who, model.EventSkill, code, msg, nil)
		return 0, false
	}
	var school id.EntityID
	if len(ctx.Args) >= 1 {
		school, _ = id.ParseBracketed(ctx.Args[0])
	}
	if skillDef(e, school) == nil || skillSchool(e, school) != school {
		return fail("guild_error", "To dedicate a tower, you must specify the skill school.")
	}
	if !masteredSchool(e, who, school) {
		return fail("guild_unmastered", "You must master all available skills before creating a guild.")
	}
	if g := guildMember(w, who); g != id.Zero && g != school {
		return fail("guild_other_member",
			fmt.Sprintf("You cannot dedicate this tower, because you're already a member of the %s Guild.", w.SkillName(g)))
	}
	if !guildCheck(ctx, school) {
		return 0, false
	}
	if w.HasItem(who, ItemGold) < guildCost {
		return fail("guild_no_gold", fmt.Sprintf("Dedicating a tower requires %d gold.", guildCost))
	}
	ctx.Cmd.UseSkill = school
	return studyDays, true
}

// cmdGuildFinish converts the tower into a guild hall that teaches its school
// and makes who a member (olympia/trading.c:d_dedicate_tower, make_tower_guild).
func cmdGuildFinish(ctx *sim.Context) (bool, bool) {
	e, w, who := ctx.Engine, ctx.World, ctx.Who
	school := ctx.Cmd.UseSkill
	if !guildCheck(ctx, school) {
		return true, false
	}
	if !charge(w, who, guildCost) {
		e.Emit(who, model.EventSkill, "guild_no_gold", fmt.Sprintf("Dedicating a tower requires %d gold.", guildCost), nil)
		return true, false
	}
	tower, _ := w.Get(w.Subloc(who))
	MakeGuildHall(tower, school)
	e.Emit(who, model.EventSkill, "guild_dedicated",
		fmt.Sprintf("%s now dedicated to %s.", tower.Name, w.SkillName(school)),
		map[string]any{"guild": tower.ID.Code(), "skill": school.Code()})
	if guildMember(w, who) != school {
		joinGuild(e, who, school)
	}
	w.TouchLoc(who)
	return true, true
}

// MakeGuildHall turns tower into the guild hall of school. Guild halls teach
// their school, as tag/new/system sets guild_teaching=1
// (olympia/trading.c:make_tower_guild).
func MakeGuildHall(tower *model.Entity, school id.EntityID) {
	tower.Subkind = model.SubGuild
	if tower.Subloc == nil {
		tower.Subloc = &model.Sublocation{}
	}
	tower.Subloc.Guild = school
	if !slices.Contains(tower.Subloc.Teaches, school) {
		tower.Subloc.Teaches = append(tower.Subloc.Teaches, school)
	}
}

// masteredSchool reports whether who knows every offered and researchable
// skill of school.
func masteredSchool(e *sim.Engine, who, school id.EntityID) bool {
	def := skillDef(e, school)
	for _, sk := range slices.Concat(def.Offered, def.Research) {
		if SkillLevel(e, who, sk) == 0 {
			return false
		}
	}
	return true
}

// canJoinGuild reports whether who may join the guild of school, explaining
// why not (olympia/move.c:can_join_guild).
func canJoinGuild(e *sim.Engine, who, school id.EntityID) bool {
	w := e.World
	if guildMember(w, who) != id.Zero {
		e.Emit(who, model.EventSkill, "guild_already_member", fmt.Sprintf("%s is already a guild member.", who), nil)
		return false
	}
	if rel := religionDef(e, priestOf(e, who)); rel != nil && school != rel.Strength {
		e.Emit(who, model.EventSkill, "guild_priest",
			fmt.Sprintf("You may only join the %s Guild.", w.SkillName(rel.Strength)), nil)
		return false
	}
	if !masteredSchool(e, who, school) {
		e.Emit(who, model.EventSkill, "guild_unmastered", "You must master all available skills before entering a guild.", nil)
		return false
	}
	return true
}

// joinGuild makes who a member of school's guild (olympia/move.c:join_guild).
func joinGuild(e *sim.Engine, who, school id.EntityID) bool {
	if skillSchool(e, school) != school || !canJoinGuild(e, who, school) {
		return false
	}
	ch, _ := e.World.Get(who)
	ch.Char.Guild = school
	e.Emit(who, model.EventSkill, "guild_joined",
		fmt.Sprintf("%s joins the %s Guild.", who, e.World.SkillName(school)), map[string]any{"guild": school.Code()})
	return true
}
