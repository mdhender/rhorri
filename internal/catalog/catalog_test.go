// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package catalog

import (
	"testing"

	"rhorri/internal/model"
)

func TestLoadAndValidate(t *testing.T) {
	cat, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if got := len(cat.ItemIDs()); got != 191 {
		t.Errorf("len(ItemIDs) = %d, want 191", got)
	}
	if got := len(cat.SkillIDs()); got != 270 {
		t.Errorf("len(SkillIDs) = %d, want 270", got)
	}
	if got := len(cat.NationIDs()); got != 3 {
		t.Errorf("len(NationIDs) = %d, want 3", got)
	}
}

func TestKeyCatalogEntries(t *testing.T) {
	cat, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	// Items: gold (1), peasant (10), paladin (15).
	gold := cat.Item(1)
	if gold == nil || gold.Name != "gold" {
		t.Fatalf("item 1 = %+v, want gold", gold)
	}
	peasant := cat.Item(10)
	if peasant == nil || peasant.Item.Weight != 100 || !peasant.Item.IsManItem {
		t.Fatalf("item 10 (peasant) unexpected: %+v", peasant)
	}

	// Skills: Shipcraft (1000), Eres religion (2000), Heroism (3400), Basic Religion (3500).
	shipcraft := cat.Skill(1000)
	if shipcraft == nil || shipcraft.Name != "Shipcraft" || len(shipcraft.Skill.Offered) == 0 {
		t.Fatalf("skill 1000 unexpected: %+v", shipcraft)
	}
	eres := cat.Skill(2000)
	if eres == nil || eres.Subkind != model.SubReligion || eres.Skill.Religion == nil {
		t.Fatalf("skill 2000 (Eres) unexpected: %+v", eres)
	}
	if cat.Skill(3400) == nil || cat.Skill(3500) == nil {
		t.Fatalf("missing Heroism (3400) or Basic Religion (3500)")
	}

	// Nations: Imperial Empire (900), Mandor Confederacy (901), Pen (902).
	// INTENT: tag/new/nation sets "ne 1" on Pen (902); olympia/io.c:scan_nation()
	// omitted case 'ne'. Verify Pen is marked Neutral.
	pen := cat.Nation(902)
	if pen == nil || pen.Nation.Name != "Pen" || !pen.Nation.Neutral {
		t.Fatalf("nation 902 (Pen) unexpected: %+v", pen)
	}
	if cat.Nation(900).Nation.Neutral || cat.Nation(901).Nation.Neutral {
		t.Fatalf("Imperial/Mandor should not be neutral")
	}

	// Terrains (olympia/dir.c:exit_distance).
	ocean, ok := cat.Terrain(model.SubOcean)
	if !ok || ocean.MoveDays != 6 || ocean.SeaLaneDays != 5 || !ocean.IsWater {
		t.Fatalf("ocean terrain unexpected: %+v", ocean)
	}
	swamp, ok := cat.Terrain(model.SubSwamp)
	if !ok || swamp.MoveDays != 14 {
		t.Fatalf("swamp terrain unexpected: %+v", swamp)
	}
}
