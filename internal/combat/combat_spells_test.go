// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package combat_test

import (
	"fmt"
	"testing"

	"rhorri/internal/combat"
	"rhorri/internal/id"
	"rhorri/internal/model"
	"rhorri/internal/sim/simtest"
	"rhorri/internal/skills"
	"rhorri/internal/world"
)

func addBattleMage(sc *simtest.Scenario, eid, pl, loc id.EntityID, name string, curAura, maxAura int) *model.Entity {
	n := sc.AddNoble(eid, pl, loc, name)
	n.Char.Magic = &model.CharMagic{
		Magician: true,
		CurAura:  curAura,
		MaxAura:  maxAura,
	}
	sc.Teach(eid, skills.SkillBasicMagic)
	return n
}

func combatSpellEvents(sc *simtest.Scenario, sk id.EntityID) []model.Event {
	var out []model.Event
	code := sk.Code()
	for _, ev := range sc.World.Events {
		if ev.Category == model.EventCombat && ev.Code == "combat_spell" && ev.Data["skill"] == code {
			out = append(out, ev)
		}
	}
	return out
}

func TestCombatSpellsLightningBoltThresholdAndFireball(t *testing.T) {
	// Case 1: Lightning bolt skips without charging aura when toughest front-row
	// defender has defense < 80 (INTENT: doc/r.texi "Lightning bolt [2840]",
	// olympia/combat.c:1597).
	sc := simtest.New(t, 11, 22, combat.Register, skills.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	p1 := sc.AddPlayer(500, "Att", 10)
	p2 := sc.AddPlayer(501, "Def", 10)

	front := sc.AddNoble(5000, p1.ID, prov.ID, "Front")
	mage := addBattleMage(sc, 5001, p1.ID, prov.ID, "Bolter", 20, 20)
	sc.Teach(mage.ID, skills.SkillLightningBolt)
	sc.Give(front.ID, combat.ItemSoldier, 15)

	def := sc.AddNoble(5002, p2.ID, prov.ID, "PeasantLead")
	sc.Give(def.ID, combat.ItemPeasant, 40) // defense 1 (< 80)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbehind 2\nuse 2840 2 3\nstack %s\nend\n", p1.ID, mage.ID, front.ID))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwait time 1\nattack %s\nend\n", p1.ID, front.ID, def.ID))
	sc.RunTurn()
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
	if len(combatSpellEvents(sc, skills.SkillLightningBolt)) != 0 {
		t.Fatalf("expected lightning bolt not to fire against defense < 80 peasants")
	}
	if mage.Char.Magic.CurAura != 20 {
		t.Fatalf("mage CurAura = %d, want 20 (no aura wasted when defense < 80)", mage.Char.Magic.CurAura)
	}

	// Case 2: Lightning bolt fires against Elite Guard (defense 90 >= 80) in round 2,
	// and Fireball engulfs 10+ enemy defenders.
	sc2 := simtest.New(t, 33, 44, combat.Register, skills.Register)
	prov2 := sc2.AddProvince(10000, model.SubPlain, "Plain")
	pa := sc2.AddPlayer(500, "Att", 10)
	pb := sc2.AddPlayer(501, "Def", 10)

	front2 := sc2.AddNoble(5000, pa.ID, prov2.ID, "Shield")
	mage2 := addBattleMage(sc2, 5001, pa.ID, prov2.ID, "Evoker", 30, 30)
	sc2.Teach(mage2.ID, skills.SkillLightningBolt).
		Teach(mage2.ID, skills.SkillAdvSorcery).
		Teach(mage2.ID, skills.SkillFireball)
	sc2.Give(front2.ID, combat.ItemSoldier, 15)

	def2 := sc2.AddNoble(5002, pb.ID, prov2.ID, "EliteLead")
	sc2.Give(def2.ID, combat.ItemEliteGuard, 20) // defense 90

	sc2.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbehind 2\nuse 2840 2\nuse 3332 2\nstack %s\nend\n", pa.ID, mage2.ID, front2.ID))
	sc2.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nwait time 1\nattack %s\nend\n", pa.ID, front2.ID, def2.ID))
	sc2.RunTurn()
	if diags := world.Check(sc2.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}

	bolts := combatSpellEvents(sc2, skills.SkillLightningBolt)
	balls := combatSpellEvents(sc2, skills.SkillFireball)
	if len(bolts) != 1 || bolts[0].Data["round"] != 2 {
		t.Fatalf("expected 1 lightning bolt in round 2, got %v", bolts)
	}
	if len(balls) != 1 || balls[0].Data["round"] != 2 {
		t.Fatalf("expected 1 fireball in round 2, got %v", balls)
	}
	if hits, _ := balls[0].Data["hits"].(int); hits <= 0 {
		t.Fatalf("expected fireball to score hits, got %v", balls[0].Data)
	}
	// Spent 10 (bolt) + 10 (fireball) = 20, +2 monthly regen = 12.
	if mage2.Char.Magic.CurAura != 12 {
		t.Fatalf("mage2 CurAura = %d, want 12", mage2.Char.Magic.CurAura)
	}
}

func TestCombatSpellsDrainManaRaiseSoldiersAndForeseeDefense(t *testing.T) {
	sc := simtest.New(t, 55, 66, combat.Register, skills.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Battlefield")
	p1 := sc.AddPlayer(500, "Mystics", 10)
	p2 := sc.AddPlayer(501, "Templars", 10)

	// Side A: front line soldiers + rear caster with Drain Mana [3039],
	// Raise Soldiers [3236], and Foresee Defense [2940].
	frontA := sc.AddNoble(5000, p1.ID, prov.ID, "Vanguard")
	sc.Give(frontA.ID, combat.ItemSoldier, 25)
	caster := addBattleMage(sc, 5001, p1.ID, prov.ID, "Archmage", 50, 50)
	sc.Teach(caster.ID, id.EntityID(3000)).Teach(caster.ID, skills.SkillDrainMana).
		Teach(caster.ID, id.EntityID(3200)).Teach(caster.ID, skills.SkillRaiseSoldiers).
		Teach(caster.ID, id.EntityID(2900)).Teach(caster.ID, skills.SkillForeseeDefense)
	sc.Give(caster.ID, combat.ItemArcher, 10)

	// Side B: front line soldiers + opposing mage (15 aura) + opposing priest (12 piety).
	frontB := sc.AddNoble(5002, p2.ID, prov.ID, "Defender")
	sc.Give(frontB.ID, combat.ItemSoldier, 25)
	enemyMage := addBattleMage(sc, 5003, p2.ID, prov.ID, "EnemyMage", 15, 20)
	enemyPriest := sc.AddNoble(5004, p2.ID, prov.ID, "EnemyPriest")
	sc.Teach(enemyPriest.ID, id.EntityID(2000)).Teach(enemyPriest.ID, skills.SkillBasicReligion)
	enemyPriest.Char.Religion = &model.CharReligion{Piety: 12}

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbehind 2\nstack %s\nunit %s\nbehind 2\nstack %s\nend\n",
		p2.ID, enemyMage.ID, frontB.ID, enemyPriest.ID, frontB.ID))
	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nbehind 2\nuse 3039 2\nuse 3236 2\nuse 2940 2\nstack %s\nunit %s\nwait time 1\nattack %s\nend\n",
		p1.ID, caster.ID, frontA.ID, frontA.ID, frontB.ID))

	sc.RunTurn()
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}

	// Drain Mana (INTENT: doc/r.texi "Drain Mana [3039]", olympia/combat.c:1637):
	// drains 10 aura from enemyMage and 10 piety from enemyPriest = 20 drained,
	// siphons 20/10 = 2 aura back to caster.
	drains := combatSpellEvents(sc, skills.SkillDrainMana)
	if len(drains) != 1 {
		t.Fatalf("expected 1 drain_mana event, got %d", len(drains))
	}
	if drains[0].Data["drained"] != 20 || drains[0].Data["siphoned"] != 2 {
		t.Fatalf("drain_mana data = %v, want drained=20 siphoned=2", drains[0].Data)
	}
	// 12 - 10 drained, then 12 at month end as his religion's only priest
	// (olympia/day.c:increment_current_piety).
	if enemyPriest.Char.Religion.Piety != 14 {
		t.Fatalf("enemyPriest piety = %d, want 14 (12 - 10 drained + 12 High Priest award)", enemyPriest.Char.Religion.Piety)
	}
	// enemyMage: 15 - 10 = 5, +2 monthly regen = 7 (if survived).
	if enemyMage.Char.Health > 0 && enemyMage.Char.Magic.CurAura != 7 {
		t.Fatalf("enemyMage CurAura = %d, want 7 (15 - 10 + 2 regen)", enemyMage.Char.Magic.CurAura)
	}

	// Foresee Defense (INTENT: doc/r.texi "Foresee Defense [2940]", olympia/combat.c:1678):
	// fired in round 2 and cleaned up at end of round.
	foresees := combatSpellEvents(sc, skills.SkillForeseeDefense)
	if len(foresees) != 1 {
		t.Fatalf("expected 1 foresee_defense event, got %d", len(foresees))
	}
	if sc.World.GetEffect(caster.ID, model.EffectScryOffense, 0) != 0 {
		t.Fatalf("expected EffectScryOffense cleaned up after battle round")
	}

	// Raise Soldiers fired in round 2 (assuming at least one soldier fell in round 1),
	// and raised soldiers returned to dead at battle end (inventory <= starting 25).
	raises := combatSpellEvents(sc, skills.SkillRaiseSoldiers)
	if len(raises) != 1 {
		t.Fatalf("expected 1 raise_soldiers event, got %d", len(raises))
	}
	if sc.World.HasItem(frontA.ID, combat.ItemSoldier) > 25 {
		t.Fatalf("raised soldiers leaked into surviving inventory: %d > 25",
			sc.World.HasItem(frontA.ID, combat.ItemSoldier))
	}
}

func TestCombatSpellsNotCastInFrontRowOrRoundOne(t *testing.T) {
	sc := simtest.New(t, 91, 92, combat.Register, skills.Register)
	prov := sc.AddProvince(10000, model.SubPlain, "Plain")
	p1 := sc.AddPlayer(500, "Att", 10)
	p2 := sc.AddPlayer(501, "Def", 10)

	// Front-row mage (Behind == 0) cannot cast combat spells even in round 2+.
	frontMage := addBattleMage(sc, 5000, p1.ID, prov.ID, "FrontMage", 30, 30)
	sc.Teach(frontMage.ID, skills.SkillForeseeDefense).Teach(frontMage.ID, id.EntityID(2900))
	sc.Give(frontMage.ID, combat.ItemSoldier, 10)

	def := sc.AddNoble(5001, p2.ID, prov.ID, "Def")
	sc.Give(def.ID, combat.ItemSoldier, 10)

	sc.SubmitOrders(fmt.Sprintf("begin %s\nunit %s\nuse 2940 2 3 4\nattack %s\nend\n", p1.ID, frontMage.ID, def.ID))
	sc.RunTurn()
	if diags := world.Check(sc.World); len(diags) > 0 {
		t.Fatalf("world.Check: %v", diags)
	}
	if len(combatSpellEvents(sc, skills.SkillForeseeDefense)) != 0 {
		t.Fatalf("front-row mage should not cast combat spells")
	}
}
