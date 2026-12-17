// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package skills_test

import (
	"fmt"
	"testing"

	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
)

const (
	churchOfDol = id.EntityID(2200) // holy terrain plain, holy plant beastnip [297]
	beastnip    = id.EntityID(297)
)

// religionScenario builds a plain with an undedicated temple. Piety limits
// keep priests without followers from gaining the month-end award, so the
// tests can count piety exactly (olympia/relig.c:add_piety).
func religionScenario(t *testing.T, s1, s2 uint64) (*simtest.Scenario, *model.Entity, *model.Entity, *model.Entity) {
	t.Helper()
	sc := newCombatSkillScenario(t, s1, s2)
	sc.World.System.PietyLimit = 3
	sc.World.System.HeadPriestPietyLimit = 5
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	temple := sc.AddSubloc(20000, model.SubTemple, "Shrine", prov.ID)
	pl := sc.AddPlayer(500, "Faithful", 5)
	return sc, prov, temple, pl
}

func addPriest(sc *simtest.Scenario, eid, pl, loc id.EntityID, piety int, prayers ...id.EntityID) *model.Entity {
	p := sc.AddNoble(eid, pl, loc, fmt.Sprintf("Priest %d", eid))
	sc.Teach(eid, churchOfDol).Teach(eid, skills.SkillBasicReligion)
	for _, sk := range prayers {
		sc.Teach(eid, sk)
	}
	p.Char.Religion = &model.CharReligion{Piety: piety}
	return p
}

func addHolySymbol(sc *simtest.Scenario, eid, owner id.EntityID) {
	_ = sc.World.Add(&model.Entity{ID: eid, Kind: model.KindItem, Subkind: model.SubHolySymbol, Name: "Holy symbol of Dol",
		Item: &model.Item{Weight: 1, WhoHas: owner, Magic: &model.ItemMagic{Religion: churchOfDol}}})
	sc.Give(owner, eid, 1)
}

func run(sc *simtest.Scenario, pl id.EntityID, units ...string) {
	block := "begin " + pl.String() + "\n"
	for _, u := range units {
		block += u
	}
	sc.SubmitOrders(block + "end\n")
	sc.RunTurn()
}

func piety(e *model.Entity) int { return e.Char.Religion.Piety }

// Devotional Prayer [3505] gives 2 piety in the priest's own temple and is
// refused outside one and in a safe haven (olympia/relig.c:v_prep_ritual,
// olympia/use.c:v_use).
func TestDevotionalPrayer(t *testing.T) {
	sc, prov, temple, pl := religionScenario(t, 1, 2)
	temple.Subloc.Guild = churchOfDol
	haven := sc.AddSubloc(20001, model.SubCity, "Haven", prov.ID)
	haven.Subloc.Safe = true
	inTemple := addPriest(sc, 5000, pl.ID, temple.ID, 0, skills.SkillPrayB)
	outside := addPriest(sc, 5001, pl.ID, prov.ID, 0, skills.SkillPrayB)
	inHaven := addPriest(sc, 5002, pl.ID, haven.ID, 0, skills.SkillPrayB)
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse 3505\n", inTemple.ID),
		fmt.Sprintf("unit %s\nuse 3505\n", outside.ID),
		fmt.Sprintf("unit %s\nuse 3505\n", inHaven.ID))

	if piety(inTemple) != 2 {
		t.Errorf("piety after prayer = %d, want 2", piety(inTemple))
	}
	if findEvent(sc, outside.ID, "prayer_needs_temple") == nil || piety(outside) != 0 {
		t.Errorf("prayer outside a temple should be refused")
	}
	if findEvent(sc, inHaven.ID, "prayer_safe_haven") == nil {
		t.Errorf("prayer in a safe haven should be refused")
	}
	assertWorldValid(t, sc.World)
}

// A hindered priest whose roll fails gains no piety; hinder level 3 fails
// 90% of rolls, and the hinder is spent either way
// (olympia/relig.c:d_prep_ritual).
func TestDevotionalPrayerHindered(t *testing.T) {
	failed := 0
	for seed := uint64(1); seed <= 10; seed++ {
		sc, _, temple, pl := religionScenario(t, seed, 7)
		temple.Subloc.Guild = churchOfDol
		p := addPriest(sc, 5000, pl.ID, temple.ID, 0, skills.SkillPrayB)
		p.Char.Magic = &model.CharMagic{HinderMeditation: 3}
		run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 3505\n", p.ID))
		if findEvent(sc, p.ID, "pray_hindered") != nil {
			failed++
			if piety(p) != 0 {
				t.Errorf("seed %d: hindered prayer gave piety %d", seed, piety(p))
			}
		}
		if p.Char.Magic.HinderMeditation != 0 {
			t.Errorf("seed %d: hinder not cleared", seed)
		}
	}
	if failed < 7 {
		t.Errorf("hinder 3 failed %d of 10 prayers, want about 9", failed)
	}
}

// DEDICATE makes a noble a follower of a priest he stands with; a wizard
// and a noble far from any priest are refused (olympia/c2.c:v_dedicate).
func TestDedicateFollower(t *testing.T) {
	sc, prov, _, pl := religionScenario(t, 3, 4)
	priest := addPriest(sc, 5000, pl.ID, prov.ID, 0)
	follower := sc.AddNoble(5001, pl.ID, prov.ID, "Follower")
	wizard := sc.AddNoble(5002, pl.ID, prov.ID, "Wizard")
	sc.Teach(wizard.ID, skills.SkillBasicMagic)
	elsewhere := sc.AddProvince(10001, model.SubForest, "Woods")
	loner := sc.AddNoble(5003, pl.ID, elsewhere.ID, "Loner")
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\ndedicate %s\n", follower.ID, priest.ID),
		fmt.Sprintf("unit %s\ndedicate %s\n", wizard.ID, priest.ID),
		fmt.Sprintf("unit %s\ndedicate %s\n", loner.ID, priest.ID))

	if follower.Char.Religion == nil || follower.Char.Religion.Priest != priest.ID {
		t.Fatalf("follower not dedicated to priest")
	}
	if len(priest.Char.Religion.Followers) != 1 || priest.Char.Religion.Followers[0] != follower.ID {
		t.Fatalf("priest followers = %v", priest.Char.Religion.Followers)
	}
	if findEvent(sc, wizard.ID, "dedicate_wizard") == nil {
		t.Errorf("wizard should be refused")
	}
	if findEvent(sc, loner.ID, "dedicate_no_priest") == nil {
		t.Errorf("a noble away from the priest should be refused")
	}
	assertWorldValid(t, sc.World)
}

// Heal [3501] cures a sick member of the priest's religion and spends 3
// piety and a holy plant; without a plant or for a non-member it is refused
// (olympia/relig.c:v_heal, olympia/use.c:v_use, d_use).
func TestHealPrayer(t *testing.T) {
	sc, prov, _, pl := religionScenario(t, 5, 6)
	healer := addPriest(sc, 5000, pl.ID, prov.ID, 8, skills.SkillHealB)
	sc.Give(healer.ID, beastnip, 2)
	noPlant := addPriest(sc, 5001, pl.ID, prov.ID, 5, skills.SkillHealB)
	follower := sc.AddNoble(5002, pl.ID, prov.ID, "Sick follower")
	follower.Char.Sick = true
	follower.Char.Religion = &model.CharReligion{Priest: healer.ID}
	healer.Char.Religion.Followers = []id.EntityID{follower.ID}
	stranger := sc.AddNoble(5003, pl.ID, prov.ID, "Sick stranger")
	stranger.Char.Sick = true
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse 3501 %s\nuse 3501 %s\n", healer.ID, follower.ID, stranger.ID),
		fmt.Sprintf("unit %s\nuse 3501 %s\n", noPlant.ID, follower.ID))

	if follower.Char.Sick {
		t.Errorf("follower still sick")
	}
	// 8 - 3 = 5 is over his limit of 3 per follower, so no month-end award.
	if piety(healer) != 5 || sc.World.HasItem(healer.ID, beastnip) != 1 {
		t.Errorf("healer piety=%d plants=%d, want 5 and 1", piety(healer), sc.World.HasItem(healer.ID, beastnip))
	}
	if !stranger.Char.Sick || findEvent(sc, healer.ID, "heal_not_member") == nil {
		t.Errorf("a non-member should not be healed")
	}
	if findEvent(sc, noPlant.ID, "prayer_no_plant") == nil || piety(noPlant) != 5 {
		t.Errorf("heal without a holy plant should be refused")
	}
	assertWorldValid(t, sc.World)
}

// Create Holy Symbol [3503] makes a symbol of the priest's god in his
// temple for 100 gold and 5 piety (olympia/relig.c:d_create_holy_symbol).
func TestCreateHolySymbol(t *testing.T) {
	sc, prov, temple, pl := religionScenario(t, 7, 8)
	temple.Subloc.Guild = churchOfDol
	maker := addPriest(sc, 5000, pl.ID, temple.ID, 5, skills.SkillCreateHolyB)
	sc.Give(maker.ID, skills.ItemGold, 150)
	poor := addPriest(sc, 5001, pl.ID, prov.ID, 4, skills.SkillCreateHolyB)
	sc.Give(poor.ID, skills.ItemGold, 150)
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse 3503\n", maker.ID),
		fmt.Sprintf("unit %s\nuse 3503\n", poor.ID))

	var sym *model.Entity
	for _, it := range maker.Items {
		if e, ok := sc.World.Get(it.Item); ok && e.Subkind == model.SubHolySymbol {
			sym = e
		}
	}
	if sym == nil || sym.Item.Magic.Religion != churchOfDol || sym.Item.WhoHas != maker.ID {
		t.Fatalf("no holy symbol of Dol created: %v", maker.Items)
	}
	if piety(maker) != 0 || sc.World.HasItem(maker.ID, skills.ItemGold) != 50 {
		t.Errorf("maker piety=%d gold=%d, want 0 and 50", piety(maker), sc.World.HasItem(maker.ID, skills.ItemGold))
	}
	if findEvent(sc, poor.ID, "prayer_no_piety") == nil {
		t.Errorf("4 piety should not be enough for a 5-piety prayer")
	}
	assertWorldValid(t, sc.World)
}

// Dedicate Temple [3504] dedicates an undedicated temple in holy terrain to
// the owner's god; a temple in other terrain, a second temple of the same
// god in a province, and a rededication are refused. INTENT: C checks for
// another temple inside the temple itself and never checks rededication
// (olympia/relig.c:v_dedicate_temple, doc/r.texi "Dedicate Temple [3504]").
func TestDedicateTemple(t *testing.T) {
	sc, prov, temple, pl := religionScenario(t, 9, 10)
	owner := addPriest(sc, 5000, pl.ID, temple.ID, 10, skills.SkillDedicateTemple)
	sc.Give(owner.ID, skills.ItemGold, 1000)
	second := sc.AddSubloc(20001, model.SubTemple, "Second", prov.ID)
	rival := addPriest(sc, 5001, pl.ID, second.ID, 10, skills.SkillDedicateTemple)
	sc.Give(rival.ID, skills.ItemGold, 1000)
	woods := sc.AddProvince(10001, model.SubForest, "Woods")
	wrong := sc.AddSubloc(20002, model.SubTemple, "Grove temple", woods.ID)
	lost := addPriest(sc, 5002, pl.ID, wrong.ID, 10, skills.SkillDedicateTemple)
	sc.Give(lost.ID, skills.ItemGold, 1000)
	// The owner finishes first; the rival's start was checked on day 1, so he
	// starts a day later to see the dedicated temple.
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse 3504\n", owner.ID),
		fmt.Sprintf("unit %s\nwait time 1\nuse 3504\n", rival.ID),
		fmt.Sprintf("unit %s\nuse 3504\n", lost.ID))

	if sc.World.TempleReligion(temple.ID) != churchOfDol {
		t.Fatalf("temple not dedicated to Dol")
	}
	if piety(owner) != 5 || sc.World.HasItem(owner.ID, skills.ItemGold) != 500 {
		t.Errorf("owner piety=%d gold=%d, want 5 and 500", piety(owner), sc.World.HasItem(owner.ID, skills.ItemGold))
	}
	if sc.World.TempleReligion(second.ID) != id.Zero || findEvent(sc, rival.ID, "dedicate_temple_exists") == nil {
		t.Errorf("a second temple of Dol in the province should be refused")
	}
	if sc.World.TempleReligion(wrong.ID) != id.Zero || findEvent(sc, lost.ID, "dedicate_temple_terrain") == nil {
		t.Errorf("a temple outside holy terrain should be refused")
	}

	// A dedicated temple admits only priests of its god (olympia/move.c:check_guilds).
	layman := sc.AddNoble(5003, pl.ID, prov.ID, "Layman")
	run(sc, pl.ID, fmt.Sprintf("unit %s\nmove %s\n", layman.ID, temple.ID))
	if sc.World.Subloc(layman.ID) == temple.ID || findEvent(sc, layman.ID, "move_refused") == nil {
		t.Errorf("a layman should not enter a dedicated temple")
	}
	assertWorldValid(t, sc.World)
}

// Gather Holy Plant [3507] works only in holy terrain and finds a plant on
// half its uses (olympia/relig.c:d_gather_holy_plant).
//
// INTENT: d_gather_holy_plant succeeds on rnd(1,100) < 50 (49%); doc/r.texi
// "Gather Holy Plant [3507]" gives 50%.
func TestGatherHolyPlant(t *testing.T) {
	found := 0
	for seed := uint64(1); seed <= 12; seed++ {
		sc, prov, _, pl := religionScenario(t, seed, 11)
		p := addPriest(sc, 5000, pl.ID, prov.ID, 1, skills.SkillGatherHolyB)
		woods := sc.AddProvince(10001, model.SubForest, "Woods")
		off := addPriest(sc, 5001, pl.ID, woods.ID, 1, skills.SkillGatherHolyB)
		run(sc, pl.ID,
			fmt.Sprintf("unit %s\nuse 3507\n", p.ID),
			fmt.Sprintf("unit %s\nuse 3507\n", off.ID))
		if piety(p) != 0 {
			t.Errorf("seed %d: piety = %d, want 0", seed, piety(p))
		}
		found += sc.World.HasItem(p.ID, beastnip)
		if findEvent(sc, off.ID, "gather_plant_terrain") == nil || piety(off) != 1 {
			t.Errorf("seed %d: gathering outside holy terrain should be refused", seed)
		}
		assertWorldValid(t, sc.World)
	}
	if found == 0 || found == 12 {
		t.Errorf("found %d plants in 12 tries, want some but not all", found)
	}
}

func addDeadBody(sc *simtest.Scenario, eid, holder, oldLord id.EntityID, name string) *model.Entity {
	body := &model.Entity{ID: eid, Kind: model.KindItem, Subkind: model.SubDeadBody, Name: "dead body",
		Item: &model.Item{Weight: 100, WhoHas: holder},
		Char: &model.Character{},
		Misc: &model.Misc{SaveName: name, OldLord: oldLord}}
	if err := sc.World.Add(body); err != nil {
		panic(err)
	}
	sc.Give(holder, eid, 1)
	return body
}

// Last rites [3502] lays a body to rest in the priest's temple, with an
// extra 10 piety for a magician when antipathy is on (doc/r.texi
// "Mage/Priest Antipathy"); a body the priest
// does not hold and that is not his follower is refused
// (olympia/relig.c:d_last_rites).
func TestLastRites(t *testing.T) {
	sc, prov, temple, pl := religionScenario(t, 13, 14)
	sc.World.System.MPAntipathy = true
	sc.World.System.PietyLimit, sc.World.System.HeadPriestPietyLimit = 0, 0
	temple.Subloc.Guild = churchOfDol
	priest := addPriest(sc, 5000, pl.ID, temple.ID, 10, skills.SkillLastRitesB)
	addHolySymbol(sc, 7000, priest.ID)
	mage := addDeadBody(sc, 6000, priest.ID, pl.ID, "Dead mage")
	mage.Char.Magic = &model.CharMagic{Magician: true}
	other := sc.AddNoble(5001, pl.ID, prov.ID, "Graverobber")
	stranger := addDeadBody(sc, 6001, other.ID, pl.ID, "Stranger")
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 3502 %s\nuse 3502 %s\n", priest.ID, mage.ID, stranger.ID))

	if _, ok := sc.World.Get(mage.ID); ok {
		t.Errorf("the magician's body should be gone")
	}
	// 10 - 5 + 10 magician bonus, then +12 as his god's only priest.
	if piety(priest) != 27 {
		t.Errorf("piety = %d, want 27", piety(priest))
	}
	if findEvent(sc, priest.ID, "last_rites_not_possessed") == nil {
		t.Errorf("a body held by someone else should be refused")
	}
	if _, ok := sc.World.Get(stranger.ID); !ok {
		t.Errorf("the stranger's body should remain")
	}
	assertWorldValid(t, sc.World)
}

// Resurrect dead noble [3530] restores a follower's body in the priest's
// temple for 10 piety, a holy symbol, and a holy plant
// (olympia/relig.c:d_resurrect, combat.RestoreDeadBody).
func TestResurrectFollower(t *testing.T) {
	sc, _, temple, pl := religionScenario(t, 15, 16)
	temple.Subloc.Guild = churchOfDol
	priest := addPriest(sc, 5000, pl.ID, temple.ID, 12, skills.SkillResurrectB)
	addHolySymbol(sc, 7000, priest.ID)
	sc.Give(priest.ID, beastnip, 1)
	body := addDeadBody(sc, 6000, priest.ID, pl.ID, "Lost follower")
	body.Char.Religion = &model.CharReligion{Priest: priest.ID}
	priest.Char.Religion.Followers = []id.EntityID{body.ID}
	stranger := addDeadBody(sc, 6001, priest.ID, pl.ID, "Unbeliever")
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 3530 %s\n", priest.ID, stranger.ID))
	if findEvent(sc, priest.ID, "resurrect_not_follower") == nil {
		t.Fatalf("a non-follower should not be resurrected")
	}
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 3530 %s\n", priest.ID, body.ID))

	if body.Kind != model.KindChar || body.Name != "Lost follower" || sc.World.StackParent(body.ID) != priest.ID {
		t.Fatalf("body not restored beneath priest: kind=%s name=%q", body.Kind, body.Name)
	}
	// 12 - 10, then 12 at month end: below his limit of 3 per follower.
	if piety(priest) != 14 || sc.World.HasItem(priest.ID, beastnip) != 0 {
		t.Errorf("piety=%d plants=%d, want 14 and 0", piety(priest), sc.World.HasItem(priest.ID, beastnip))
	}
	assertWorldValid(t, sc.World)
}

// Proselytise [3509] spends 3 piety and recruits postulants only in a
// province with a temple of the priest's god (olympia/relig.c:v_proselytise,
// olympia/produce.c:v_collect).
func TestProselytise(t *testing.T) {
	sc, prov, temple, pl := religionScenario(t, 17, 18)
	temple.Subloc.Guild = churchOfDol
	sc.Give(prov.ID, sim.ItemPostulant, 5)
	p := addPriest(sc, 5000, pl.ID, prov.ID, 4, skills.SkillProselytiseB)
	far := sc.AddProvince(10001, model.SubPlain, "Far plain")
	sc.Give(far.ID, sim.ItemPostulant, 5)
	lonely := addPriest(sc, 5001, pl.ID, far.ID, 4, skills.SkillProselytiseB)
	run(sc, pl.ID,
		fmt.Sprintf("unit %s\nuse 3509 3\n", p.ID),
		fmt.Sprintf("unit %s\nuse 3509 3\nrecruit 2\n", lonely.ID))

	if got := sc.World.HasItem(p.ID, sim.ItemPostulant); got != 3 {
		t.Errorf("postulants = %d, want 3", got)
	}
	if piety(p) != 1 {
		t.Errorf("piety = %d, want 1", piety(p))
	}
	if sc.World.HasItem(lonely.ID, sim.ItemPostulant) != 0 || piety(lonely) != 4 {
		t.Errorf("proselytising without a temple should be refused")
	}
	if sc.World.HasItem(lonely.ID, sim.ItemPeasant) != 0 {
		t.Errorf("a priest without a temple should not recruit peasants")
	}
	assertWorldValid(t, sc.World)
}

// Bless follower [3506] gives a member +10 defense for 30 days; with
// antipathy on a magician is refused (olympia/relig.c:v_bless_follower).
func TestBlessFollower(t *testing.T) {
	sc, prov, _, pl := religionScenario(t, 19, 20)
	sc.World.System.MPAntipathy = true
	priest := addPriest(sc, 5000, pl.ID, prov.ID, 5, skills.SkillBlessB)
	follower := sc.AddNoble(5001, pl.ID, prov.ID, "Follower")
	follower.Char.Religion = &model.CharReligion{Priest: priest.ID}
	mageFollower := sc.AddNoble(5002, pl.ID, prov.ID, "Mage")
	mageFollower.Char.Religion = &model.CharReligion{Priest: priest.ID}
	mageFollower.Char.Magic = &model.CharMagic{Magician: true}
	priest.Char.Religion.Followers = []id.EntityID{follower.ID, mageFollower.ID}
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 3506 %s\nuse 3506 %s\nuse 3506 %s\n",
		priest.ID, follower.ID, follower.ID, mageFollower.ID))

	// The 30-day blessing has run out by month end, so look at the report.
	if findEvent(sc, follower.ID, "blessed") == nil || piety(priest) != 16 {
		t.Errorf("follower not blessed for 1 piety: piety=%d", piety(priest))
	}
	if findEvent(sc, priest.ID, "bless_already") == nil {
		t.Errorf("a second blessing should be refused")
	}
	if findEvent(sc, mageFollower.ID, "blessed") != nil || findEvent(sc, priest.ID, "bless_mu_undead") == nil {
		t.Errorf("a magician should not be blessed with antipathy on")
	}
	assertWorldValid(t, sc.World)
}

// Banish undead [3510] destroys a target's undead for one piety each, up
// to the priest's piety (doc/r.texi "Banish undead [3510]").
//
// INTENT: olympia/use.c:301 wires 3510 to necromancy's demon-lord banish
// (6 aura); r.texi describes d_banish_corpses spending piety.
func TestBanishUndeadPrayer(t *testing.T) {
	sc, prov, _, pl := religionScenario(t, 21, 22)
	p := addPriest(sc, 5000, pl.ID, prov.ID, 3, skills.SkillBanishUndeadB)
	necro := sc.AddNoble(5001, pl.ID, prov.ID, "Necromancer")
	sc.Give(necro.ID, skills.ItemCorpse, 5)
	clean := sc.AddNoble(5002, pl.ID, prov.ID, "Clean")
	run(sc, pl.ID, fmt.Sprintf("unit %s\nuse 3510 %s\nuse 3510 %s\n", p.ID, clean.ID, necro.ID))

	if got := sc.World.HasItem(necro.ID, skills.ItemCorpse); got != 2 {
		t.Errorf("undead left = %d, want 2", got)
	}
	if piety(p) != 0 {
		t.Errorf("piety = %d, want 0", piety(p))
	}
	if findEvent(sc, p.ID, "banish_b_none") == nil {
		t.Errorf("a target without undead should be refused")
	}
	assertWorldValid(t, sc.World)
}

// Each month the priest with most followers becomes High Priest with 12
// piety and 10 angels, the next two Bishops with 6 and 5 angels, and the
// better half of the rest get 3; angels leave at the next month's end
// (olympia/day.c:increment_current_piety).
func TestMonthlyPietyRanking(t *testing.T) {
	sc, prov, _, pl := religionScenario(t, 23, 24)
	sc.World.System.PietyLimit, sc.World.System.HeadPriestPietyLimit = 0, 0
	var priests []*model.Entity
	next := id.EntityID(6000)
	for i, nf := range []int{1, 4, 3, 2, 0} {
		p := addPriest(sc, id.EntityID(5000+i), pl.ID, prov.ID, 0)
		for range nf {
			f := sc.AddNoble(next, pl.ID, prov.ID, "Follower")
			f.Char.Religion = &model.CharReligion{Priest: p.ID}
			p.Char.Religion.Followers = append(p.Char.Religion.Followers, next)
			next++
		}
		priests = append(priests, p)
	}
	sc.RunTurn()

	// 5 priests: ranks 0..2 are clergy; cut = 3+(5-2)/2 = 4, so rank 3 gets 3.
	want := map[int][2]int{1: {12, 10}, 2: {6, 5}, 3: {6, 5}, 0: {3, 0}, 4: {0, 0}}
	for i, w := range want {
		if piety(priests[i]) != w[0] || sc.World.HasItem(priests[i].ID, skills.ItemAngel) != w[1] {
			t.Errorf("priest %d: piety=%d angels=%d, want %v", i, piety(priests[i]),
				sc.World.HasItem(priests[i].ID, skills.ItemAngel), w)
		}
	}
	if c := sc.World.ClergyOf(churchOfDol); c == nil || c.HighPriest != priests[1].ID || c.Bishops != [2]id.EntityID{priests[2].ID, priests[3].ID} {
		t.Errorf("clergy = %+v", c)
	}

	// With limits of 3 (5 for the High Priest) per follower, the High Priest
	// at 12 of 20 still gains, the bottom priest with no followers does not.
	sc.World.System.PietyLimit, sc.World.System.HeadPriestPietyLimit = 3, 5
	sc.RunTurn()
	if piety(priests[1]) != 24 || piety(priests[4]) != 0 {
		t.Errorf("limited piety: high=%d bottom=%d, want 24 and 0", piety(priests[1]), piety(priests[4]))
	}
	if sc.World.HasItem(priests[1].ID, skills.ItemAngel) != 10 {
		t.Errorf("last month's angels should be recalled before new ones arrive")
	}
	assertWorldValid(t, sc.World)
}

// Temple income goes only to a priest of the temple's god, and with
// antipathy on a magician in the province stops it
// (olympia/day.c:temple_income, doc/r.texi "Temples").
//
// INTENT: temple_income looks for a magician only inside the temple;
// doc/r.texi "Temples" says a magician in the province stops offerings, so
// the magician here stands outside the temple.
func TestTempleIncomeAntipathy(t *testing.T) {
	sc, prov, temple, pl := religionScenario(t, 25, 26)
	temple.Subloc.Guild = churchOfDol
	sc.Give(prov.ID, sim.ItemPeasant, 1000)
	priest := addPriest(sc, 5000, pl.ID, temple.ID, 0)
	sc.RunTurn()
	if got := sc.World.HasItem(priest.ID, skills.ItemGold); got < 100 {
		t.Fatalf("priest income = %d, want 100", got)
	}

	sc.World.SubItem(priest.ID, skills.ItemGold, 1000)
	sc.World.System.MPAntipathy = true
	mage := sc.AddNoble(5001, pl.ID, prov.ID, "Mage")
	mage.Char.Magic = &model.CharMagic{Magician: true}
	sc.RunTurn()
	if got := sc.World.HasItem(priest.ID, skills.ItemGold); got != 0 || findEvent(sc, priest.ID, "temple_income_fear") == nil {
		t.Errorf("a magician in the province should stop offerings, got %d gold", got)
	}

	other := sc.AddSubloc(20001, model.SubTemple, "Other", prov.ID)
	other.Subloc.Guild = id.EntityID(2000) // Eres
	layOwner := sc.AddNoble(5002, pl.ID, other.ID, "Squatter")
	sc.World.System.MPAntipathy = false
	sc.RunTurn()
	if sc.World.HasItem(layOwner.ID, skills.ItemGold) != 0 || findEvent(sc, layOwner.ID, "temple_income_refused") == nil {
		t.Errorf("a non-priest owner should collect nothing")
	}
	assertWorldValid(t, sc.World)
}

// Priests and magicians refuse to stack only with antipathy on
// (olympia/stack.c:734, doc/r.texi "Mage/Priest Antipathy").
func TestStackAntipathyOption(t *testing.T) {
	for _, on := range []bool{false, true} {
		sc, prov, _, pl := religionScenario(t, 27, 28)
		sc.World.System.MPAntipathy = on
		priest := addPriest(sc, 5000, pl.ID, prov.ID, 0)
		mage := sc.AddNoble(5001, pl.ID, prov.ID, "Mage")
		mage.Char.Magic = &model.CharMagic{Magician: true}
		run(sc, pl.ID, fmt.Sprintf("unit %s\nstack %s\n", mage.ID, priest.ID))
		if stacked := sc.World.StackParent(mage.ID) == priest.ID; stacked == on {
			t.Errorf("antipathy=%v: stacked=%v", on, stacked)
		}
	}
}

// UNBLESS turns a noble's blessed soldiers back into soldiers, only when the
// GM enables it (olympia/relig.c:d_remove_bless).
func TestUnbless(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		sc, prov, _, pl := religionScenario(t, 31, 32)
		sc.World.System.AllowUnbless = allowed
		lord := sc.AddNoble(5000, pl.ID, prov.ID, "Lord")
		sc.Give(lord.ID, skills.ItemBlessedSoldier, 4).Give(lord.ID, skills.ItemGold, 100) // soldiers' upkeep
		empty := sc.AddNoble(5001, pl.ID, prov.ID, "Empty")
		run(sc, pl.ID,
			fmt.Sprintf("unit %s\nunbless\n", lord.ID),
			fmt.Sprintf("unit %s\nunbless\n", empty.ID))
		blessed, plain := sc.World.HasItem(lord.ID, skills.ItemBlessedSoldier), sc.World.HasItem(lord.ID, skills.ItemSoldier)
		if allowed && (blessed != 0 || plain != 4) || !allowed && (blessed != 4 || plain != 0) {
			t.Errorf("allowed=%v: blessed=%d soldiers=%d", allowed, blessed, plain)
		}
		if allowed && findEvent(sc, empty.ID, "unbless_none") == nil {
			t.Errorf("a noble without blessed soldiers should be refused")
		}
		assertWorldValid(t, sc.World)
	}
}
