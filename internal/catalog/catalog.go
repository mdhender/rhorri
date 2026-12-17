// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package catalog provides read-only static game definitions for Olympia: TAG
// (items, skills, nations, and terrain rules), derived from tag/new/ and
// olympia/dir.c.
package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

//go:embed data/*.json
var dataFS embed.FS

// TerrainRule holds static movement and passability properties for a province
// terrain subkind (olympia/dir.c:exit_distance).
type TerrainRule struct {
	Subkind      model.Subkind
	MoveDays     int // base travel days to enter this province terrain
	SeaLaneDays  int // travel days when both origin and dest are sea lanes (ocean only)
	IsWater      bool
	IsPassable   bool
	IsUnderworld bool
	IsCloud      bool
}

// Catalog holds the immutable starting definitions for a TAG game.
type Catalog struct {
	items    map[id.EntityID]*model.Entity
	skills   map[id.EntityID]*model.Entity
	nations  map[id.EntityID]*model.Entity
	terrains map[model.Subkind]TerrainRule

	itemIDs   []id.EntityID
	skillIDs  []id.EntityID
	nationIDs []id.EntityID
}

var defaultCatalog = sync.OnceValues(Load)

// Default returns a shared, read-only instance of the embedded TAG catalog.
func Default() (*Catalog, error) {
	return defaultCatalog()
}

// Load decodes and validates the embedded TAG catalog data.
func Load() (*Catalog, error) {
	c := &Catalog{
		items:    make(map[id.EntityID]*model.Entity),
		skills:   make(map[id.EntityID]*model.Entity),
		nations:  make(map[id.EntityID]*model.Entity),
		terrains: defaultTerrains(),
	}

	if err := loadEntities("data/items.json", model.KindItem, c.items, &c.itemIDs); err != nil {
		return nil, err
	}
	if err := loadEntities("data/skills.json", model.KindSkill, c.skills, &c.skillIDs); err != nil {
		return nil, err
	}
	if err := loadEntities("data/nations.json", model.KindNation, c.nations, &c.nationIDs); err != nil {
		return nil, err
	}

	if err := c.Validate(); err != nil {
		return nil, err
	}
	return c, nil
}

func loadEntities(path string, wantKind model.Kind, dst map[id.EntityID]*model.Entity, order *[]id.EntityID) error {
	raw, err := dataFS.ReadFile(path)
	if err != nil {
		return fmt.Errorf("catalog: read %s: %w", path, err)
	}
	var list []*model.Entity
	if err := json.Unmarshal(raw, &list); err != nil {
		return fmt.Errorf("catalog: decode %s: %w", path, err)
	}
	for _, e := range list {
		if !e.ID.IsValid() {
			return fmt.Errorf("catalog: %s contains invalid id %d", path, e.ID)
		}
		if e.Kind != wantKind {
			return fmt.Errorf("catalog: %s entity %s has kind %s, want %s", path, e.ID, e.Kind, wantKind)
		}
		if _, dup := dst[e.ID]; dup {
			return fmt.Errorf("catalog: %s duplicate id %s", path, e.ID)
		}
		dst[e.ID] = e
		*order = append(*order, e.ID)
	}
	id.Sort(*order)
	return nil
}

// Item returns the catalog definition for itemID, or nil if unknown.
func (c *Catalog) Item(itemID id.EntityID) *model.Entity {
	return c.items[itemID]
}

// Skill returns the catalog definition for skillID, or nil if unknown.
func (c *Catalog) Skill(skillID id.EntityID) *model.Entity {
	return c.skills[skillID]
}

// Nation returns the catalog definition for nationID, or nil if unknown.
func (c *Catalog) Nation(nationID id.EntityID) *model.Entity {
	return c.nations[nationID]
}

// Terrain returns the TerrainRule for a province terrain subkind.
func (c *Catalog) Terrain(sk model.Subkind) (TerrainRule, bool) {
	r, ok := c.terrains[sk]
	return r, ok
}

// ItemIDs returns a sorted copy of all item IDs in the catalog.
func (c *Catalog) ItemIDs() []id.EntityID {
	return slices.Clone(c.itemIDs)
}

// SkillIDs returns a sorted copy of all skill IDs in the catalog.
func (c *Catalog) SkillIDs() []id.EntityID {
	return slices.Clone(c.skillIDs)
}

// NationIDs returns a sorted copy of all nation IDs in the catalog.
func (c *Catalog) NationIDs() []id.EntityID {
	return slices.Clone(c.nationIDs)
}

// Validate checks internal referential integrity across items, skills, and nations.
func (c *Catalog) Validate() error {
	for _, eid := range c.itemIDs {
		it := c.items[eid]
		if it.Item == nil {
			return fmt.Errorf("catalog: item %s missing Item component", eid)
		}
		if it.Item.AnimalPart != id.Zero {
			if _, ok := c.items[it.Item.AnimalPart]; !ok {
				return fmt.Errorf("catalog: item %s references unknown animal_part %s", eid, it.Item.AnimalPart)
			}
		}
	}

	for _, sid := range c.skillIDs {
		sk := c.skills[sid]
		if sk.Skill == nil {
			return fmt.Errorf("catalog: skill %s missing Skill component", sid)
		}
		if sk.Skill.RequiredSkill != id.Zero {
			if _, ok := c.skills[sk.Skill.RequiredSkill]; !ok {
				return fmt.Errorf("catalog: skill %s references unknown required_skill %s", sid, sk.Skill.RequiredSkill)
			}
		}
		for _, off := range sk.Skill.Offered {
			if _, ok := c.skills[off]; !ok {
				return fmt.Errorf("catalog: skill %s offers unknown skill %s", sid, off)
			}
		}
		for _, res := range sk.Skill.Research {
			if _, ok := c.skills[res]; !ok {
				return fmt.Errorf("catalog: skill %s researches unknown skill %s", sid, res)
			}
		}
		for _, g := range sk.Skill.Guild {
			if _, ok := c.skills[g]; !ok {
				return fmt.Errorf("catalog: skill %s guild lists unknown skill %s", sid, g)
			}
		}
		if sk.Skill.Produced != id.Zero {
			if _, ok := c.items[sk.Skill.Produced]; !ok {
				return fmt.Errorf("catalog: skill %s produces unknown item %s", sid, sk.Skill.Produced)
			}
		}
		for _, req := range sk.Skill.Req {
			if _, ok := c.items[req.Item]; !ok {
				return fmt.Errorf("catalog: skill %s requires unknown item %s", sid, req.Item)
			}
		}
	}

	for _, nid := range c.nationIDs {
		nat := c.nations[nid]
		if nat.Nation == nil {
			return fmt.Errorf("catalog: nation %s missing Nation component", nid)
		}
		for _, ps := range nat.Nation.ProscribedSkills {
			if _, ok := c.skills[ps]; !ok {
				return fmt.Errorf("catalog: nation %s proscribes unknown skill %s", nid, ps)
			}
		}
	}

	return nil
}

// defaultTerrains returns TAG province terrain travel rules from olympia/dir.c:exit_distance.
func defaultTerrains() map[model.Subkind]TerrainRule {
	return map[model.Subkind]TerrainRule{
		model.SubOcean: {
			Subkind:     model.SubOcean,
			MoveDays:    6,
			SeaLaneDays: 5,
			IsWater:     true,
			IsPassable:  true,
		},
		model.SubPlain: {
			Subkind:    model.SubPlain,
			MoveDays:   7,
			IsPassable: true,
		},
		model.SubForest: {
			Subkind:    model.SubForest,
			MoveDays:   8,
			IsPassable: true,
		},
		model.SubDesert: {
			Subkind:    model.SubDesert,
			MoveDays:   8,
			IsPassable: true,
		},
		model.SubMountain: {
			Subkind:    model.SubMountain,
			MoveDays:   10,
			IsPassable: true,
		},
		model.SubSwamp: {
			Subkind:    model.SubSwamp,
			MoveDays:   14,
			IsPassable: true,
		},
		model.SubUnder: {
			Subkind:      model.SubUnder,
			MoveDays:     7,
			IsPassable:   true,
			IsUnderworld: true,
		},
		model.SubCloud: {
			Subkind:    model.SubCloud,
			MoveDays:   7,
			IsPassable: true,
			IsCloud:    true,
		},
	}
}
