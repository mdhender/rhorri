// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Command gencatalog converts Olympia: TAG tag/new/{item,skill,nation}
// flat-file templates into rhorri's embedded JSON catalog files.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"rhorri/internal/id"
	"rhorri/internal/model"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintf(os.Stderr, "usage: gencatalog <tag-new-dir> <out-dir>\n")
		os.Exit(1)
	}
	srcDir := os.Args[1]
	outDir := os.Args[2]

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		die(err)
	}

	items, err := parseFile(filepath.Join(srcDir, "item"))
	if err != nil {
		die(err)
	}
	skills, err := parseFile(filepath.Join(srcDir, "skill"))
	if err != nil {
		die(err)
	}
	nations, err := parseFile(filepath.Join(srcDir, "nation"))
	if err != nil {
		die(err)
	}

	writeJSON(filepath.Join(outDir, "items.json"), items)
	writeJSON(filepath.Join(outDir, "skills.json"), skills)
	writeJSON(filepath.Join(outDir, "nations.json"), nations)

	fmt.Printf("wrote %d items, %d skills, %d nations\n", len(items), len(skills), len(nations))
}

func die(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}

func writeJSON(path string, entities []*model.Entity) {
	slices.SortFunc(entities, func(a, b *model.Entity) int {
		return int(a.ID) - int(b.ID)
	})
	data, err := json.MarshalIndent(entities, "", "  ")
	if err != nil {
		die(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		die(err)
	}
}

func parseFile(path string) ([]*model.Entity, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		raw := sc.Text()
		for strings.HasSuffix(strings.TrimRight(raw, " \t"), "\\") && sc.Scan() {
			raw = strings.TrimSuffix(strings.TrimRight(raw, " \t"), "\\") + " " + strings.TrimSpace(sc.Text())
		}
		lines = append(lines, raw)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	var out []*model.Entity
	var cur *model.Entity
	section := ""
	inReligion := false

	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			fields := strings.Fields(line)
			if len(fields) >= 2 && isDigits(fields[0]) {
				n, err := strconv.Atoi(fields[0])
				if err != nil {
					return nil, fmt.Errorf("%s: bad box id %q: %w", path, fields[0], err)
				}
				k, err := model.ParseKind(fields[1])
				if err != nil {
					return nil, fmt.Errorf("%s: bad kind %q: %w", path, fields[1], err)
				}
				var sk model.Subkind
				if len(fields) >= 3 && fields[2] != "0" {
					skName := strings.Join(fields[2:], " ")
					sk, err = model.ParseSubkind(skName)
					if err != nil {
						return nil, fmt.Errorf("%s: box %d bad subkind %q: %w", path, n, skName, err)
					}
				}
				cur = &model.Entity{
					ID:      id.EntityID(n),
					Kind:    k,
					Subkind: sk,
				}
				out = append(out, cur)
				section = ""
				inReligion = false
				continue
			}
			if cur == nil {
				continue
			}
			if strings.HasPrefix(line, "na ") {
				cur.Name = strings.TrimSpace(line[3:])
				section = ""
				continue
			}
			section = strings.TrimSpace(line)
			inReligion = false
			switch section {
			case "IT":
				if cur.Item == nil {
					cur.Item = &model.Item{}
				}
			case "IM":
				if cur.Item == nil {
					cur.Item = &model.Item{}
				}
				if cur.Item.Magic == nil {
					cur.Item.Magic = &model.ItemMagic{}
				}
			case "SK":
				if cur.Skill == nil {
					cur.Skill = &model.Skill{}
				}
			case "NA":
				if cur.Nation == nil {
					cur.Nation = &model.Nation{}
				}
			}
			continue
		}

		if cur == nil {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Keys are separated from values by a space or a tab (e.g. " rq\t11 10 0").
		key, val, _ := strings.Cut(trimmed, " ")
		if k, v, ok := strings.Cut(trimmed, "\t"); ok && len(k) < len(key) {
			key, val = k, v
		}
		val = strings.TrimSpace(val)

		switch section {
		case "IT":
			applyItem(cur.Item, key, val)
		case "IM":
			applyItemMagic(cur.Item.Magic, key, val)
		case "SK":
			if inReligion {
				if key == "ER" {
					inReligion = false
				} else {
					applyReligion(cur.Skill.Religion, key, val)
				}
			} else if key == "RL" {
				cur.Skill.Religion = &model.ReligionSkill{}
				inReligion = true
			} else {
				applySkill(cur.Skill, key, val)
			}
		case "NA":
			applyNation(cur.Nation, key, val)
		}
	}

	return out, nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseInt(s string) int {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(fields[0])
	return n
}

func parseIDList(s string) []id.EntityID {
	var res []id.EntityID
	for _, f := range strings.Fields(s) {
		n, err := strconv.Atoi(f)
		if err == nil && n > 0 {
			res = append(res, id.EntityID(n))
		}
	}
	return res
}

func applyItem(it *model.Item, key, val string) {
	switch key {
	case "pl":
		it.PluralName = val
	case "tg":
		it.TradeGood = parseInt(val)
	case "wt":
		it.Weight = parseInt(val)
	case "lc":
		it.LandCap = parseInt(val)
	case "rc":
		it.RideCap = parseInt(val)
	case "fc":
		it.FlyCap = parseInt(val)
	case "mu":
		it.IsManItem = parseInt(val) != 0
	case "pr":
		it.Prominent = parseInt(val) != 0
	case "an":
		it.Animal = parseInt(val) != 0
	case "un":
		it.WhoHas = id.EntityID(parseInt(val))
	case "at":
		it.Attack = parseInt(val)
	case "df":
		it.Defense = parseInt(val)
	case "mi":
		it.Missile = parseInt(val)
	case "bp":
		it.BasePrice = parseInt(val)
	case "ca":
		it.Capturable = parseInt(val) != 0
	case "ug":
		it.Ungiveable = parseInt(val) != 0
	case "wi":
		it.Wild = parseInt(val)
	case "mt":
		it.Maintenance = parseInt(val)
	case "sp":
		it.NPCSplit = parseInt(val)
	case "ap":
		it.AnimalPart = id.EntityID(parseInt(val))
	}
}

func applyItemMagic(im *model.ItemMagic, key, val string) {
	switch key {
	case "au":
		im.Aura = parseInt(val)
	case "cl":
		im.CurseLoyalty = parseInt(val) != 0
	case "cr":
		im.CloakRegion = parseInt(val) != 0
	case "cc":
		im.CloakCreator = parseInt(val) != 0
	case "uk":
		im.UseKey = parseInt(val)
	case "pc":
		im.ProjectCast = id.EntityID(parseInt(val))
	case "ct":
		im.Creator = id.EntityID(parseInt(val))
	case "lo":
		im.Lore = id.EntityID(parseInt(val))
	case "qc":
		im.QuickCast = parseInt(val)
	case "ab":
		im.AttackBonus = parseInt(val)
	case "db":
		im.DefenseBonus = parseInt(val)
	case "mb":
		im.MissileBonus = parseInt(val)
	case "ba":
		im.AuraBonus = parseInt(val)
	case "tn":
		im.TokenNum = parseInt(val)
	case "ti":
		im.TokenNI = id.EntityID(parseInt(val))
	case "oc":
		im.OrbUseCount = parseInt(val)
	case "rl":
		im.Religion = id.EntityID(parseInt(val))
	case "mu":
		im.MayUse = parseIDList(val)
	case "ms":
		im.MayStudy = parseIDList(val)
	}
}

func applySkill(sk *model.Skill, key, val string) {
	switch key {
	case "tl":
		sk.TimeToLearn = parseInt(val)
	case "tu":
		sk.TimeToUse = parseInt(val)
	case "ne":
		sk.NoExp = parseInt(val) != 0
	case "np":
		sk.NPReq = parseInt(val)
	case "rs":
		sk.RequiredSkill = id.EntityID(parseInt(val))
	case "pr":
		sk.Produced = id.EntityID(parseInt(val))
	case "pt":
		sk.Piety = parseInt(val)
	case "pc":
		sk.PracticeCost = parseInt(val)
	case "tp":
		sk.PracticeTime = parseInt(val)
	case "pp":
		sk.PracticeProg = parseInt(val)
	case "of":
		sk.Offered = parseIDList(val)
	case "re":
		sk.Research = parseIDList(val)
	case "gl":
		sk.Guild = parseIDList(val)
	case "rq":
		fields := strings.Fields(val)
		for i := 0; i+2 < len(fields); i += 3 {
			it, _ := strconv.Atoi(fields[i])
			qty, _ := strconv.Atoi(fields[i+1])
			cons, _ := strconv.Atoi(fields[i+2])
			sk.Req = append(sk.Req, model.SkillReq{
				Item:    id.EntityID(it),
				Qty:     qty,
				Consume: cons,
			})
		}
	case "pl":
		sk.Flags |= model.FlagIsPolled
	case "hs":
		sk.Flags |= model.FlagReqHolySymbol
	case "hp":
		sk.Flags |= model.FlagReqHolyPlant
	case "cs":
		sk.Flags |= model.FlagCombatSkill
	}
}

func applyReligion(r *model.ReligionSkill, key, val string) {
	switch key {
	case "na":
		r.GodName = val
	case "st":
		r.Strength = id.EntityID(parseInt(val))
	case "wk":
		r.Weakness = id.EntityID(parseInt(val))
	case "pl":
		r.Plant = id.EntityID(parseInt(val))
	case "an":
		r.Animal = id.EntityID(parseInt(val))
	case "tr":
		r.Terrain = model.Subkind(parseInt(val))
	case "hp":
		r.HighPriest = id.EntityID(parseInt(val))
	case "b0":
		r.Bishops[0] = id.EntityID(parseInt(val))
	case "b1":
		r.Bishops[1] = id.EntityID(parseInt(val))
	}
}

// applyNation parses NA section fields.
//
// INTENT: tag/new/nation sets "ne 1" on Pen (902) to mark it neutral
// (olympia/oly.h:1559 "Can't capture/lose NPs"), while olympia/io.c:scan_nation()
// omits case 'ne'. We honor "ne" here so Pen's intended neutral flag is preserved.
func applyNation(n *model.Nation, key, val string) {
	switch key {
	case "na":
		n.Name = val
	case "ci":
		n.Citizen = val
	case "cp":
		fields := strings.Fields(val)
		if len(fields) > 0 && isDigits(fields[0]) {
			n.Capital = id.EntityID(parseInt(val))
		}
	case "wi":
		n.Win = parseInt(val)
	case "pl":
		n.PlayerLimit = parseInt(val)
	case "js":
		n.JumpStart = parseInt(val)
	case "ne":
		n.Neutral = parseInt(val) != 0
	case "ps":
		n.ProscribedSkills = parseIDList(val)
	}
}
