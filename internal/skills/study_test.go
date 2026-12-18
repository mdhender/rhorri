// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
)

func know(sc *simtest.Scenario, who, sk id.EntityID) model.SkillKnow {
	return sc.World.HasSkill(who, sk)
}

func credit(sc *simtest.Scenario, who, sk id.EntityID) int {
	if entry := sc.World.GetSkillEntry(who, sk); entry != nil {
		return entry.DaysStudied
	}
	return 0
}

// learnedDay returns the day who learned sk this turn, or 0.
func learnedDay(sc *simtest.Scenario, who id.EntityID) int {
	if evs := events(sc, who, "skill_learned"); len(evs) > 0 {
		return evs[0].Day
	}
	return 0
}

// A noble teaching in a tower instructs the first five nobles there who study
// his subject; others are too far away to follow.
//
// INTENT: olympia/use.c:being_taught accepts a student while at most six
// others are ahead of him (loc <= 6); r.texi "Instruction" and "teach" give a
// teacher five students and show the sixth, Armweak, getting nothing.
func TestTeachInstructsFirstFiveStudents(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Newark", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Academy", city.ID)
	pl := sc.AddPlayer(500, "School", 10)

	teacher := sc.AddNoble(5000, pl.ID, tower.ID, "Oleg")
	sc.Teach(teacher.ID, skills.SkillCombat).Give(teacher.ID, sim.ItemGold, 100)
	blocks := []string{unitOrders(teacher.ID, "teach 1100")}
	var students []id.EntityID
	for i := range 6 {
		s := sc.AddNoble(id.EntityID(5001+i), pl.ID, tower.ID, "Student")
		sc.Give(s.ID, sim.ItemGold, 200)
		students = append(students, s.ID)
		blocks = append(blocks, unitOrders(s.ID, "study 1100"))
	}
	submitAll(sc, pl.ID, blocks...)
	sc.RunTurn()

	for _, s := range students[:5] {
		if know(sc, s, skills.SkillCombat) != model.SkillKnown {
			t.Fatalf("student %s did not learn Combat", s)
		}
		if day := learnedDay(sc, s); day != 7 {
			t.Fatalf("student %s learned on day %d, want 7 (the teacher's last day)", s, day)
		}
		if got := sc.World.HasItem(s, sim.ItemGold); got != 100 {
			t.Fatalf("student %s gold = %d, want 100 after the study fee", s, got)
		}
	}
	sixth := students[5]
	if len(events(sc, sixth, "study_needs_teacher")) != 1 || sc.World.GetSkillEntry(sixth, skills.SkillCombat) != nil {
		t.Fatalf("sixth student should be refused for lack of a teacher")
	}
	if got := sc.World.HasItem(sixth, sim.ItemGold); got != 200 {
		t.Fatalf("refused student was charged: gold = %d", got)
	}
}

// Instruction in a teachable subskill quadruples study, instruction in its
// school doubles it, and each later week of study in a turn yields less
// (r.texi "Instruction", "Diminishing returns").
func TestStudyInstructionAndDiminishingReturns(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
	towerA := sc.AddSubloc(20001, model.SubTower, "A", city.ID)
	towerB := sc.AddSubloc(20002, model.SubTower, "B", city.ID)
	pl := sc.AddPlayer(500, "School", 10)

	addPair := func(eid id.EntityID, tower id.EntityID) (teacher, student *model.Entity) {
		teacher = sc.AddNoble(eid, pl.ID, tower, "Teacher")
		sc.Teach(teacher.ID, skills.SkillCombat).Teach(teacher.ID, 1105)
		student = sc.AddNoble(eid+1, pl.ID, tower, "Student")
		sc.Teach(student.ID, skills.SkillCombat).Give(student.ID, sim.ItemGold, 300)
		return teacher, student
	}
	tA, specific := addPair(5000, towerA.ID)
	tB, generic := addPair(5002, towerB.ID)
	alone := sc.AddNoble(5004, pl.ID, prov.ID, "Self-taught")
	sc.Teach(alone.ID, skills.SkillCombat).Give(alone.ID, sim.ItemGold, 300)

	submitAll(sc, pl.ID,
		unitOrders(tA.ID, "teach 1105"), unitOrders(specific.ID, "study 1105"),
		unitOrders(tB.ID, "teach 1100"), unitOrders(generic.ID, "study 1105"),
		unitOrders(alone.ID, "study 1105", "study 1105"))
	sc.RunTurn()

	// Train Swordsmen takes 14 days: 4 days of credit a day learns it on day 4,
	// 2 a day on day 7.
	if day := learnedDay(sc, specific.ID); day != 4 {
		t.Fatalf("specific instruction learned on day %d, want 4", day)
	}
	if day := learnedDay(sc, generic.ID); day != 7 {
		t.Fatalf("generic instruction learned on day %d, want 7", day)
	}
	// Uninstructed: 7 full days, then 7 days at 8/14 = 4 days.
	if know(sc, alone.ID, 1105) != model.SkillLearning {
		t.Fatalf("uninstructed noble should still be learning")
	}
	if got, want := credit(sc, alone.ID, 1105), 11*model.StudyUnitsPerDay; got != want {
		t.Fatalf("uninstructed credit = %d, want %d", got, want)
	}
	if got := sc.World.HasItem(alone.ID, sim.ItemGold); got != 200 {
		t.Fatalf("gold = %d, want 200 (the fee is paid once per skill)", got)
	}
	ae, _ := sc.World.Get(alone.ID)
	if ae.Char.Studied != 0 {
		t.Fatalf("monthly study tally = %d, want 0 after the turn", ae.Char.Studied)
	}
}

// A category skill needs instruction. Study points stand in for it, one per
// day, when the player asks for them; a book gives one day per charge.
func TestStudyCategoryNeedsInstruction(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Wilds")
	pl := sc.AddPlayer(500, "Wanderers", 10)
	pl.Player.JumpStart = 3

	lost := sc.AddNoble(5000, pl.ID, prov.ID, "Lost")
	sc.Give(lost.ID, sim.ItemGold, 300)
	pointed := sc.AddNoble(5001, pl.ID, prov.ID, "Pointed")
	sc.Give(pointed.ID, sim.ItemGold, 300)
	reader := sc.AddNoble(5002, pl.ID, prov.ID, "Reader")
	sc.Give(reader.ID, sim.ItemGold, 300)
	book := &model.Entity{ID: 60001, Kind: model.KindItem, Subkind: model.SubBook, Name: "Old book", Item: &model.Item{
		WhoHas: reader.ID, Magic: &model.ItemMagic{MayStudy: []id.EntityID{skills.SkillForestry}, OrbUseCount: 2},
	}}
	if err := sc.World.Add(book); err != nil {
		t.Fatal(err)
	}
	sc.Give(reader.ID, book.ID, 1)

	submitAll(sc, pl.ID,
		unitOrders(lost.ID, "study 1100"),
		unitOrders(pointed.ID, "study 1100 1"),
		unitOrders(reader.ID, "study 1600"))
	sc.RunTurn()

	if len(events(sc, lost.ID, "study_needs_points_flag")) != 1 || sc.World.GetSkillEntry(lost.ID, skills.SkillCombat) != nil {
		t.Fatalf("study without the points flag should be refused")
	}
	if got, want := credit(sc, pointed.ID, skills.SkillCombat), 3*model.StudyUnitsPerDay; got != want {
		t.Fatalf("study point credit = %d, want %d", got, want)
	}
	if pl.Player.JumpStart != 0 {
		t.Fatalf("study points left = %d, want 0", pl.Player.JumpStart)
	}
	if got, want := credit(sc, reader.ID, skills.SkillForestry), 2*model.StudyUnitsPerDay; got != want {
		t.Fatalf("book credit = %d, want %d", got, want)
	}
	if _, ok := sc.World.Get(book.ID); ok || sc.World.HasItem(reader.ID, book.ID) != 0 {
		t.Fatalf("book with no charges left should crumble")
	}
}

// Studying alone in a tower takes a day off, and a fourth category skill
// costs a noble point paid when study completes.
//
// INTENT: olympia/use.c:end_study ignores deduct_np failing, so the skill is
// learned for free; r.texi "Costs" says the points are paid on completion.
func TestStudySolitudeAndNoblePoints(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Retreat", city.ID)
	tower.Subloc.Teaches = []id.EntityID{skills.SkillForestry}
	pl := sc.AddPlayer(500, "Hermits", 0)
	hermit := sc.AddNoble(5000, pl.ID, tower.ID, "Hermit")
	sc.Teach(hermit.ID, skills.SkillShipcraft).Teach(hermit.ID, skills.SkillCombat).Teach(hermit.ID, skills.SkillConstruction)
	sc.Give(hermit.ID, sim.ItemGold, 300)

	submit(sc, pl.ID, hermit.ID, "study 1600")
	sc.RunTurn()
	// Forestry takes 7 days, 6 with solitude; with no NP the study stops there.
	needs := events(sc, hermit.ID, "study_needs_np")
	if len(needs) != 1 || needs[0].Day != 6 {
		t.Fatalf("needs-NP events = %+v, want one on day 6", needs)
	}
	if know(sc, hermit.ID, skills.SkillForestry) != model.SkillLearning {
		t.Fatalf("Forestry learned without paying its noble point")
	}

	// With an NP in hand, the next study completes and spends it.
	if pl.Player.NoblePoints != 0 {
		t.Fatalf("noble points = %d, want 0", pl.Player.NoblePoints)
	}
	pl.Player.NoblePoints = 1
	submit(sc, pl.ID, hermit.ID, "study 1600")
	sc.RunTurn()
	if know(sc, hermit.ID, skills.SkillForestry) != model.SkillKnown || learnedDay(sc, hermit.ID) != 1 {
		t.Fatalf("Forestry should be learned on day 1 of the second turn")
	}
	if len(events(sc, hermit.ID, "study_np_paid")) != 1 || len(events(sc, hermit.ID, "study_solitude")) != 1 {
		t.Fatalf("expected NP payment and solitude reports")
	}
}

// PRACTICE charges its cost and raises experience by one after the practice
// time, which grows with experience for progressive skills.
//
// INTENT: olympia/use.c:v_practice accepts a skill held only through an
// artifact and d_practice then adds an empty skill entry for it; practice
// here requires knowing the skill.
func TestPractice(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Drillers", 10)
	spy := sc.AddNoble(5000, pl.ID, prov.ID, "Spy")
	sc.Teach(spy.ID, 1200).Teach(spy.ID, 1290).Give(spy.ID, sim.ItemGold, 100)
	officer := sc.AddNoble(5001, pl.ID, prov.ID, "Officer")
	sc.Teach(officer.ID, skills.SkillCombat).Teach(officer.ID, 1107).Give(officer.ID, sim.ItemGold, 100)
	sc.World.GetSkillEntry(officer.ID, 1107).Experience = 20
	holder := sc.AddNoble(5002, pl.ID, prov.ID, "Holder")
	sc.Give(holder.ID, sim.ItemGold, 100)
	ring := &model.Entity{ID: 60001, Kind: model.KindItem, Subkind: model.SubMagicArtifact, Name: "Ring", Item: &model.Item{
		WhoHas: holder.ID, Artifact: &model.Artifact{Type: model.ArtSkill, Param1: 1290},
	}}
	if err := sc.World.Add(ring); err != nil {
		t.Fatal(err)
	}
	sc.Give(holder.ID, ring.ID, 1)

	submitAll(sc, pl.ID,
		unitOrders(spy.ID, "practice 1290"),
		unitOrders(officer.ID, "practice 1107"),
		unitOrders(holder.ID, "practice 1290"))
	sc.RunTurn()

	if got := experience(sc, spy.ID, 1290); got != 1 {
		t.Fatalf("conceal self experience = %d, want 1", got)
	}
	if got := sc.World.HasItem(spy.ID, sim.ItemGold); got != 65 {
		t.Fatalf("spy gold = %d, want 65 after the 35 gold practice cost", got)
	}
	done := events(sc, officer.ID, "practice_done")
	if len(done) != 1 || done[0].Day != 5 {
		t.Fatalf("officer practice = %+v, want done on day 5 (3 days + 20/10)", done)
	}
	if got := experience(sc, officer.ID, 1107); got != 21 {
		t.Fatalf("officer experience = %d, want 21", got)
	}
	if len(events(sc, holder.ID, "practice_unknown")) != 1 || sc.World.GetSkillEntry(holder.ID, 1290) != nil {
		t.Fatalf("practice through an artifact should be refused")
	}
	if got := sc.World.HasItem(holder.ID, sim.ItemGold); got != 100 {
		t.Fatalf("refused practice was charged: gold = %d", got)
	}
}

// FORGET removes a skill, every subskill of a forgotten school, and a point
// of maximum aura for each magic skill.
func TestForget(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Forgetful", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Noble")
	sc.Teach(n.ID, skills.SkillCombat).Teach(n.ID, 1105).Teach(n.ID, 1200).Teach(n.ID, 2800).Teach(n.ID, 2801)
	n.Char.Magic = &model.CharMagic{MaxAura: 5, CurAura: 5, Magician: true}

	submit(sc, pl.ID, n.ID, "forget 1100", "forget 2800", "forget 1600")
	sc.RunTurn()
	for _, sk := range []id.EntityID{skills.SkillCombat, 1105, 2800, 2801} {
		if sc.World.GetSkillEntry(n.ID, sk) != nil {
			t.Fatalf("skill %s should be forgotten", sk)
		}
	}
	if know(sc, n.ID, 1200) != model.SkillKnown {
		t.Fatalf("Stealth should be kept")
	}
	if n.Char.Magic.MaxAura != 3 {
		t.Fatalf("max aura = %d, want 3", n.Char.Magic.MaxAura)
	}
	if len(events(sc, n.ID, "forget_unknown")) != 1 {
		t.Fatalf("forgetting an unknown skill should be refused")
	}
}

// GUILD turns a city tower into a guild hall that teaches its school, and
// makes its creator a member who may then study the guild's skills there.
func TestGuildDedicationAndGuildSkills(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "Market", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Tower", city.ID)
	other := sc.AddSubloc(20002, model.SubTower, "Other tower", city.ID)
	pl := sc.AddPlayer(500, "Merchants", 10)

	master := sc.AddNoble(5000, pl.ID, tower.ID, "Master")
	sc.Teach(master.ID, skills.SkillTrading)
	for _, sk := range []id.EntityID{1801, 1802, 1803, 1804, 1805, 1830, 1831, 1832} {
		sc.Teach(master.ID, sk)
	}
	sc.Give(master.ID, sim.ItemGold, 300)
	novice := sc.AddNoble(5001, pl.ID, other.ID, "Novice")
	sc.Teach(novice.ID, skills.SkillTrading).Give(novice.ID, sim.ItemGold, 300)

	submitAll(sc, pl.ID, unitOrders(master.ID, "guild 1800"), unitOrders(novice.ID, "guild 1800"))
	sc.RunTurn()

	if tower.Subkind != model.SubGuild || tower.Subloc.Guild != skills.SkillTrading {
		t.Fatalf("tower = %s guild %s, want a Trading guild hall", tower.Subkind, tower.Subloc.Guild)
	}
	if len(tower.Subloc.Teaches) != 1 || tower.Subloc.Teaches[0] != skills.SkillTrading {
		t.Fatalf("guild hall teaches %v, want [1800]", tower.Subloc.Teaches)
	}
	if master.Char.Guild != skills.SkillTrading {
		t.Fatalf("master guild = %s, want 1800", master.Char.Guild)
	}
	if got := sc.World.HasItem(master.ID, sim.ItemGold); got != 50 {
		t.Fatalf("master gold = %d, want 50", got)
	}
	if len(events(sc, novice.ID, "guild_unmastered")) != 1 || other.Subkind != model.SubTower {
		t.Fatalf("a noble who has not mastered Trading may not found a guild")
	}

	// Guild skills: the member may study Hide Money in the hall; the novice,
	// brought in, may not.
	if err := sc.World.SetWhere(novice.ID, tower.ID); err != nil {
		t.Fatal(err)
	}
	sc.Give(master.ID, sim.ItemGold, 100)
	submitAll(sc, pl.ID, unitOrders(master.ID, "study 1890"), unitOrders(novice.ID, "study 1890"))
	sc.RunTurn()
	if know(sc, master.ID, 1890) == model.SkillDont {
		t.Fatalf("guild member should be able to study Hide Money")
	}
	if len(events(sc, novice.ID, "study_guild_member")) != 1 {
		t.Fatalf("non-member should be refused a guild skill")
	}
}

// Golems crumble when their effect runs out, and hidden caches age instead
// of expiring (olympia/effect.c:update_effects).
func TestEffectTickers(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Makers", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Maker")
	sc.Give(n.ID, skills.ItemDirtGolem, 2).Give(n.ID, sim.ItemGold, 100)
	_ = sc.World.AddEffect(n.ID, model.Effect{Type: model.EffectKillDirtGolem, Days: 3, Data: 1})
	_ = sc.World.AddEffect(n.ID, model.Effect{Type: model.EffectHideMoney, Days: 1, Data: 50})

	sc.RunTurn()
	crumbled := events(sc, n.ID, "golem_crumbles")
	if len(crumbled) != 1 || crumbled[0].Day != 3 {
		t.Fatalf("golem crumble events = %+v, want one on day 3", crumbled)
	}
	if got := sc.World.HasItem(n.ID, skills.ItemDirtGolem); got != 1 {
		t.Fatalf("dirt golems = %d, want 1", got)
	}
	if got := sc.World.GetEffect(n.ID, model.EffectKillDirtGolem, 0); got != 0 {
		t.Fatalf("golem effect should be gone")
	}
	if len(n.Effects) != 1 || n.Effects[0].Type != model.EffectHideMoney || n.Effects[0].Days != 31 {
		t.Fatalf("hidden money effect = %+v, want one aged to 31 days", n.Effects)
	}
}

// A cache hidden 3030 days is certain to be forgotten on its next 30-day
// check, and forgetting it leaves the noble's other effects alone.
//
// INTENT: olympia/effect.c:update_effects deletes the forgotten effect and
// then increments the days of the effect that slides into its place, which
// here would make the golem crumble a day late.
func TestForgottenCacheLeavesOtherEffects(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	pl := sc.AddPlayer(500, "Makers", 10)
	n := sc.AddNoble(5000, pl.ID, prov.ID, "Maker")
	sc.Give(n.ID, skills.ItemDirtGolem, 1).Give(n.ID, sim.ItemGold, 100)
	_ = sc.World.AddEffect(n.ID, model.Effect{Type: model.EffectHideMoney, Days: 3030, Data: 50})
	_ = sc.World.AddEffect(n.ID, model.Effect{Type: model.EffectKillDirtGolem, Days: 3, Data: 1})

	sc.RunTurn()
	if forgot := events(sc, n.ID, "hidden_forgotten"); len(forgot) != 1 || forgot[0].Day != 1 {
		t.Fatalf("forgotten events = %+v, want one on day 1", forgot)
	}
	if crumbled := events(sc, n.ID, "golem_crumbles"); len(crumbled) != 1 || crumbled[0].Day != 3 {
		t.Fatalf("golem crumble events = %+v, want one on day 3", crumbled)
	}
}

// Fast Learning and Fast Teaching artifacts each take their days off the
// time a student needs (r.texi "Fast Learning", "Fast Teaching").
//
// INTENT: olympia/use.c:d_study adds the artifacts' 1 or 2 to study credit
// kept in 1/2520-day units, so they save almost nothing.
func TestLearningAndTeachingArtifacts(t *testing.T) {
	sc := newScenario(t)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	city := sc.AddSubloc(20000, model.SubCity, "City", prov.ID)
	tower := sc.AddSubloc(20001, model.SubTower, "Academy", city.ID)
	pl := sc.AddPlayer(500, "School", 10)
	teacher := sc.AddNoble(5000, pl.ID, tower.ID, "Teacher")
	sc.Teach(teacher.ID, skills.SkillCombat)
	student := sc.AddNoble(5001, pl.ID, tower.ID, "Student")
	sc.Give(student.ID, sim.ItemGold, 200)

	addArtifact := func(eid, holder id.EntityID, t2 model.ArtifactType, days int) {
		t.Helper()
		art := &model.Entity{ID: eid, Kind: model.KindItem, Subkind: model.SubMagicArtifact, Name: "Charm", Item: &model.Item{
			WhoHas: holder, Artifact: &model.Artifact{Type: t2, Param1: days},
		}}
		if err := sc.World.Add(art); err != nil {
			t.Fatal(err)
		}
		sc.Give(holder, eid, 1)
	}
	addArtifact(60001, student.ID, model.ArtLearning, 2)
	addArtifact(60002, teacher.ID, model.ArtTeaching, 1)

	submitAll(sc, pl.ID, unitOrders(teacher.ID, "teach 1100"), unitOrders(student.ID, "study 1100"))
	sc.RunTurn()
	// Combat takes 7 days; 2 + 1 days off leaves 4.
	if day := learnedDay(sc, student.ID); day != 4 {
		t.Fatalf("learned on day %d, want 4", day)
	}
}
