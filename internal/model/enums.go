// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

// Package model defines the core domain types, enums, entity components, and
// structured turn events for Olympia: TAG.
//
// See olympia/oly.h and olympia/glob.c for the original C definitions.
package model

import (
	"encoding/json"
	"fmt"
)

// Kind is the primary entity type (T_* in olympia/oly.h).
type Kind uint8

const (
	KindDeleted  Kind = 0
	KindPlayer   Kind = 1
	KindChar     Kind = 2
	KindLoc      Kind = 3
	KindItem     Kind = 4
	KindSkill    Kind = 5
	KindGate     Kind = 6
	KindRoad     Kind = 7
	KindDeadChar Kind = 8
	KindShip     Kind = 9
	KindPost     Kind = 10
	KindStorm    Kind = 11
	KindUnform   Kind = 12
	KindLore     Kind = 13
	KindNation   Kind = 14
)

var kindNames = [...]string{
	KindDeleted:  "deleted",
	KindPlayer:   "player",
	KindChar:     "char",
	KindLoc:      "loc",
	KindItem:     "item",
	KindSkill:    "skill",
	KindGate:     "gate",
	KindRoad:     "road",
	KindDeadChar: "deadchar",
	KindShip:     "ship",
	KindPost:     "post",
	KindStorm:    "storm",
	KindUnform:   "unform",
	KindLore:     "lore",
	KindNation:   "nation",
}

var kindByName = func() map[string]Kind {
	m := make(map[string]Kind, len(kindNames))
	for i, name := range kindNames {
		m[name] = Kind(i)
	}
	return m
}()

// String returns the canonical lowercase name of k.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("kind(%d)", k)
}

// IsValid reports whether k is a known Kind.
func (k Kind) IsValid() bool {
	return int(k) < len(kindNames)
}

// ParseKind parses a canonical Kind name.
func ParseKind(s string) (Kind, error) {
	k, ok := kindByName[s]
	if !ok {
		return KindDeleted, fmt.Errorf("model: unknown kind %q", s)
	}
	return k, nil
}

// MarshalText implements encoding.TextMarshaler.
func (k Kind) MarshalText() ([]byte, error) {
	if !k.IsValid() {
		return nil, fmt.Errorf("model: invalid kind %d", k)
	}
	return []byte(k.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (k *Kind) UnmarshalText(text []byte) error {
	v, err := ParseKind(string(text))
	if err != nil {
		return err
	}
	*k = v
	return nil
}

// Subkind is the secondary entity classification (sub_* in olympia/oly.h).
type Subkind uint8

const (
	SubNone                 Subkind = 0
	SubOcean                Subkind = 1
	SubForest               Subkind = 2
	SubPlain                Subkind = 3
	SubMountain             Subkind = 4
	SubDesert               Subkind = 5
	SubSwamp                Subkind = 6
	SubUnder                Subkind = 7
	SubFaeryHill            Subkind = 8
	SubIsland               Subkind = 9
	SubStoneCir             Subkind = 10
	SubMallornGrove         Subkind = 11
	SubBog                  Subkind = 12
	SubCave                 Subkind = 13
	SubCity                 Subkind = 14
	SubLair                 Subkind = 15
	SubGraveyard            Subkind = 16
	SubRuins                Subkind = 17
	SubBattlefield          Subkind = 18
	SubEnchForest           Subkind = 19
	SubRockyHill            Subkind = 20
	SubTreeCircle           Subkind = 21
	SubPits                 Subkind = 22
	SubPasture              Subkind = 23
	SubOasis                Subkind = 24
	SubYewGrove             Subkind = 25
	SubSandPit              Subkind = 26
	SubSacredGrove          Subkind = 27
	SubPoppyField           Subkind = 28
	SubTemple               Subkind = 29
	SubGalley               Subkind = 30
	SubRoundship            Subkind = 31
	SubCastle               Subkind = 32
	SubGalleyNotDone        Subkind = 33
	SubRoundshipNotDone     Subkind = 34
	SubGhostShip            Subkind = 35
	SubTempleNotDone        Subkind = 36
	SubInn                  Subkind = 37
	SubInnNotDone           Subkind = 38
	SubCastleNotDone        Subkind = 39
	SubMine                 Subkind = 40
	SubMineNotDone          Subkind = 41
	SubScroll               Subkind = 42
	SubMagic                Subkind = 43
	SubPalantir             Subkind = 44
	SubAuraculum            Subkind = 45
	SubTower                Subkind = 46
	SubTowerNotDone         Subkind = 47
	SubPlayerSystem         Subkind = 48
	SubPlayerRegular        Subkind = 49
	SubRegion               Subkind = 50
	SubPlayerSavage         Subkind = 51
	SubPlayerNPC            Subkind = 52
	SubMineCollapsed        Subkind = 53
	SubNI                   Subkind = 54
	SubDemonLord            Subkind = 55
	SubDeadBody             Subkind = 56
	SubFog                  Subkind = 57
	SubWind                 Subkind = 58
	SubRain                 Subkind = 59
	SubHadesPit             Subkind = 60
	SubArtifact             Subkind = 61
	SubPlayerSilent         Subkind = 62
	SubNPCToken             Subkind = 63
	SubGarrison             Subkind = 64
	SubCloud                Subkind = 65
	SubRaft                 Subkind = 66
	SubRaftNotDone          Subkind = 67
	SubSuffuseRing          Subkind = 68
	SubReligion             Subkind = 69
	SubHolySymbol           Subkind = 70
	SubMist                 Subkind = 71
	SubBook                 Subkind = 72
	SubGuild                Subkind = 73
	SubTradeGood            Subkind = 74
	SubCityNotDone          Subkind = 75
	SubShip                 Subkind = 76
	SubShipNotDone          Subkind = 77
	SubMineShaft            Subkind = 78
	SubMineShaftNotDone     Subkind = 79
	SubOrcStronghold        Subkind = 80
	SubOrcStrongholdNotDone Subkind = 81
	SubSpecialStaff         Subkind = 82
	SubLostSoul             Subkind = 83
	SubUndead               Subkind = 84
	SubPenCrown             Subkind = 85
	SubAnimalPart           Subkind = 86
	SubMagicArtifact        Subkind = 87
)

var subkindNames = [...]string{
	SubNone:                 "none",
	SubOcean:                "ocean",
	SubForest:               "forest",
	SubPlain:                "plain",
	SubMountain:             "mountain",
	SubDesert:               "desert",
	SubSwamp:                "swamp",
	SubUnder:                "underground",
	SubFaeryHill:            "faery hill",
	SubIsland:               "island",
	SubStoneCir:             "ring of stones",
	SubMallornGrove:         "mallorn grove",
	SubBog:                  "bog",
	SubCave:                 "cave",
	SubCity:                 "city",
	SubLair:                 "lair",
	SubGraveyard:            "graveyard",
	SubRuins:                "ruins",
	SubBattlefield:          "field",
	SubEnchForest:           "enchanted forest",
	SubRockyHill:            "rocky hill",
	SubTreeCircle:           "circle of trees",
	SubPits:                 "pits",
	SubPasture:              "pasture",
	SubOasis:                "oasis",
	SubYewGrove:             "yew grove",
	SubSandPit:              "sand pit",
	SubSacredGrove:          "sacred grove",
	SubPoppyField:           "poppy field",
	SubTemple:               "temple",
	SubGalley:               "galley",
	SubRoundship:            "roundship",
	SubCastle:               "castle",
	SubGalleyNotDone:        "galley-in-progress",
	SubRoundshipNotDone:     "roundship-in-progress",
	SubGhostShip:            "ghost ship",
	SubTempleNotDone:        "temple-in-progress",
	SubInn:                  "inn",
	SubInnNotDone:           "inn-in-progress",
	SubCastleNotDone:        "castle-in-progress",
	SubMine:                 "mine",
	SubMineNotDone:          "mine-in-progress",
	SubScroll:               "scroll",
	SubMagic:                "magic",
	SubPalantir:             "palantir",
	SubAuraculum:            "auraculum",
	SubTower:                "tower",
	SubTowerNotDone:         "tower-in-progress",
	SubPlayerSystem:         "pl_system",
	SubPlayerRegular:        "pl_regular",
	SubRegion:               "region",
	SubPlayerSavage:         "pl_savage",
	SubPlayerNPC:            "pl_npc",
	SubMineCollapsed:        "collapsed mine",
	SubNI:                   "ni",
	SubDemonLord:            "demon lord",
	SubDeadBody:             "dead body",
	SubFog:                  "fog",
	SubWind:                 "wind",
	SubRain:                 "rain",
	SubHadesPit:             "pit",
	SubArtifact:             "artifact",
	SubPlayerSilent:         "pl_silent",
	SubNPCToken:             "npc_token",
	SubGarrison:             "garrison",
	SubCloud:                "cloud",
	SubRaft:                 "raft",
	SubRaftNotDone:          "raft-in-progress",
	SubSuffuseRing:          "suffuse_ring",
	SubReligion:             "religion",
	SubHolySymbol:           "holy symbol",
	SubMist:                 "mist",
	SubBook:                 "book",
	SubGuild:                "guild",
	SubTradeGood:            "trade_good",
	SubCityNotDone:          "city-in-progress",
	SubShip:                 "ship",
	SubShipNotDone:          "ship-in-progress",
	SubMineShaft:            "mine-shaft",
	SubMineShaftNotDone:     "mine-shaft-in-progress",
	SubOrcStronghold:        "orc-stronghold",
	SubOrcStrongholdNotDone: "orc-stronghold-in-progress",
	SubSpecialStaff:         "Staff-of-the-Sun",
	SubLostSoul:             "lost_soul",
	SubUndead:               "undead",
	SubPenCrown:             "pen-crown",
	SubAnimalPart:           "animal-part",
	SubMagicArtifact:        "magical-artifact",
}

var subkindByName = func() map[string]Subkind {
	m := make(map[string]Subkind, len(subkindNames))
	for i, name := range subkindNames {
		m[name] = Subkind(i)
	}
	return m
}()

// String returns the canonical name of s.
func (s Subkind) String() string {
	if int(s) < len(subkindNames) {
		return subkindNames[s]
	}
	return fmt.Sprintf("subkind(%d)", s)
}

// IsValid reports whether s is a known Subkind.
func (s Subkind) IsValid() bool {
	return int(s) < len(subkindNames)
}

// ParseSubkind parses a canonical Subkind name.
func ParseSubkind(name string) (Subkind, error) {
	s, ok := subkindByName[name]
	if !ok {
		return SubNone, fmt.Errorf("model: unknown subkind %q", name)
	}
	return s, nil
}

// MarshalText implements encoding.TextMarshaler.
func (s Subkind) MarshalText() ([]byte, error) {
	if !s.IsValid() {
		return nil, fmt.Errorf("model: invalid subkind %d", s)
	}
	return []byte(s.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (s *Subkind) UnmarshalText(text []byte) error {
	v, err := ParseSubkind(string(text))
	if err != nil {
		return err
	}
	*s = v
	return nil
}

// IsProvinceTerrain reports whether s is a province-level terrain subkind.
func (s Subkind) IsProvinceTerrain() bool {
	switch s {
	case SubOcean, SubForest, SubPlain, SubMountain, SubDesert, SubSwamp, SubUnder, SubCloud:
		return true
	default:
		return false
	}
}

// IsCompletedShip reports whether s is a completed vessel subkind.
func (s Subkind) IsCompletedShip() bool {
	switch s {
	case SubGalley, SubRoundship, SubRaft, SubShip, SubGhostShip:
		return true
	default:
		return false
	}
}

// Direction is a movement/exit direction (DIR_* in olympia/oly.h).
type Direction uint8

const (
	DirNone  Direction = 0
	DirNorth Direction = 1
	DirEast  Direction = 2
	DirSouth Direction = 3
	DirWest  Direction = 4
	DirUp    Direction = 5
	DirDown  Direction = 6
	DirIn    Direction = 7
	DirOut   Direction = 8
)

var dirFullNames = [...]string{
	DirNone:  "none",
	DirNorth: "north",
	DirEast:  "east",
	DirSouth: "south",
	DirWest:  "west",
	DirUp:    "up",
	DirDown:  "down",
	DirIn:    "in",
	DirOut:   "out",
}

var dirShortNames = [...]string{
	DirNone:  "",
	DirNorth: "n",
	DirEast:  "e",
	DirSouth: "s",
	DirWest:  "w",
	DirUp:    "u",
	DirDown:  "d",
	DirIn:    "i",
	DirOut:   "o",
}

var dirByName = map[string]Direction{
	"none":  DirNone,
	"n":     DirNorth,
	"north": DirNorth,
	"e":     DirEast,
	"east":  DirEast,
	"s":     DirSouth,
	"south": DirSouth,
	"w":     DirWest,
	"west":  DirWest,
	"u":     DirUp,
	"up":    DirUp,
	"d":     DirDown,
	"down":  DirDown,
	"i":     DirIn,
	"in":    DirIn,
	"o":     DirOut,
	"out":   DirOut,
}

// String returns the full lowercase direction name.
func (d Direction) String() string {
	if int(d) < len(dirFullNames) {
		return dirFullNames[d]
	}
	return fmt.Sprintf("dir(%d)", d)
}

// Short returns the single-letter abbreviation for d.
func (d Direction) Short() string {
	if int(d) < len(dirShortNames) {
		return dirShortNames[d]
	}
	return ""
}

// Opposite returns the opposite direction (olympia/glob.c:exit_opposite).
func (d Direction) Opposite() Direction {
	switch d {
	case DirNorth:
		return DirSouth
	case DirEast:
		return DirWest
	case DirSouth:
		return DirNorth
	case DirWest:
		return DirEast
	case DirUp:
		return DirDown
	case DirDown:
		return DirUp
	case DirIn:
		return DirOut
	case DirOut:
		return DirIn
	default:
		return DirNone
	}
}

// IsValid reports whether d is a known Direction.
func (d Direction) IsValid() bool {
	return int(d) < len(dirFullNames)
}

// ParseDirection parses a full or short direction name.
func ParseDirection(s string) (Direction, error) {
	d, ok := dirByName[s]
	if !ok {
		return DirNone, fmt.Errorf("model: unknown direction %q", s)
	}
	return d, nil
}

// MarshalText implements encoding.TextMarshaler.
func (d Direction) MarshalText() ([]byte, error) {
	if !d.IsValid() {
		return nil, fmt.Errorf("model: invalid direction %d", d)
	}
	return []byte(d.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Direction) UnmarshalText(text []byte) error {
	v, err := ParseDirection(string(text))
	if err != nil {
		return err
	}
	*d = v
	return nil
}

// LocDepth classifies a location's hierarchy level (LOC_* in olympia/oly.h).
type LocDepth uint8

const (
	DepthNone     LocDepth = 0
	DepthRegion   LocDepth = 1
	DepthProvince LocDepth = 2
	DepthSubloc   LocDepth = 3
	DepthBuild    LocDepth = 4
)

var depthNames = [...]string{
	DepthNone:     "none",
	DepthRegion:   "region",
	DepthProvince: "province",
	DepthSubloc:   "subloc",
	DepthBuild:    "build",
}

func (d LocDepth) String() string {
	if int(d) < len(depthNames) {
		return depthNames[d]
	}
	return fmt.Sprintf("depth(%d)", d)
}

// LoyaltyKind is a character's loyalty type (LOY_* in olympia/oly.h).
type LoyaltyKind uint8

const (
	LoyUnsworn  LoyaltyKind = 0
	LoyContract LoyaltyKind = 1
	LoyOath     LoyaltyKind = 2
	LoyFear     LoyaltyKind = 3
	LoyNPC      LoyaltyKind = 4
	LoySummon   LoyaltyKind = 5
)

var loyaltyNames = [...]string{
	LoyUnsworn:  "unsworn",
	LoyContract: "contract",
	LoyOath:     "oath",
	LoyFear:     "fear",
	LoyNPC:      "npc",
	LoySummon:   "summon",
}

var loyaltyByName = func() map[string]LoyaltyKind {
	m := make(map[string]LoyaltyKind, len(loyaltyNames))
	for i, name := range loyaltyNames {
		m[name] = LoyaltyKind(i)
	}
	return m
}()

func (l LoyaltyKind) String() string {
	if int(l) < len(loyaltyNames) {
		return loyaltyNames[l]
	}
	return fmt.Sprintf("loyalty(%d)", l)
}

func (l LoyaltyKind) MarshalText() ([]byte, error) {
	if int(l) >= len(loyaltyNames) {
		return nil, fmt.Errorf("model: invalid loyalty kind %d", l)
	}
	return []byte(l.String()), nil
}

func (l *LoyaltyKind) UnmarshalText(text []byte) error {
	v, ok := loyaltyByName[string(text)]
	if !ok {
		return fmt.Errorf("model: unknown loyalty kind %q", string(text))
	}
	*l = v
	return nil
}

// Attitude is a combat/diplomatic stance (ATT_* / NEUTRAL / HOSTILE / DEFEND).
type Attitude uint8

const (
	AttNone    Attitude = 0
	AttNeutral Attitude = 1
	AttHostile Attitude = 2
	AttDefend  Attitude = 3
)

var attitudeNames = [...]string{
	AttNone:    "none",
	AttNeutral: "neutral",
	AttHostile: "hostile",
	AttDefend:  "defend",
}

var attitudeByName = func() map[string]Attitude {
	m := make(map[string]Attitude, len(attitudeNames))
	for i, name := range attitudeNames {
		m[name] = Attitude(i)
	}
	return m
}()

func (a Attitude) String() string {
	if int(a) < len(attitudeNames) {
		return attitudeNames[a]
	}
	return fmt.Sprintf("attitude(%d)", a)
}

func (a Attitude) MarshalText() ([]byte, error) {
	if int(a) >= len(attitudeNames) {
		return nil, fmt.Errorf("model: invalid attitude %d", a)
	}
	return []byte(a.String()), nil
}

func (a *Attitude) UnmarshalText(text []byte) error {
	v, ok := attitudeByName[string(text)]
	if !ok {
		return fmt.Errorf("model: unknown attitude %q", string(text))
	}
	*a = v
	return nil
}

// TradeKind classifies a market order (BUY/SELL/PRODUCE/CONSUME).
type TradeKind uint8

const (
	TradeNone    TradeKind = 0
	TradeBuy     TradeKind = 1
	TradeSell    TradeKind = 2
	TradeProduce TradeKind = 3
	TradeConsume TradeKind = 4
)

var tradeNames = [...]string{
	TradeNone:    "none",
	TradeBuy:     "buy",
	TradeSell:    "sell",
	TradeProduce: "produce",
	TradeConsume: "consume",
}

var tradeByName = func() map[string]TradeKind {
	m := make(map[string]TradeKind, len(tradeNames))
	for i, name := range tradeNames {
		m[name] = TradeKind(i)
	}
	return m
}()

func (t TradeKind) String() string {
	if int(t) < len(tradeNames) {
		return tradeNames[t]
	}
	return fmt.Sprintf("trade(%d)", t)
}

func (t TradeKind) MarshalText() ([]byte, error) {
	if int(t) >= len(tradeNames) {
		return nil, fmt.Errorf("model: invalid trade kind %d", t)
	}
	return []byte(t.String()), nil
}

func (t *TradeKind) UnmarshalText(text []byte) error {
	v, ok := tradeByName[string(text)]
	if !ok {
		return fmt.Errorf("model: unknown trade kind %q", string(text))
	}
	*t = v
	return nil
}

// SkillKnow tracks a character's knowledge state for a skill.
type SkillKnow uint8

const (
	SkillDont     SkillKnow = 0
	SkillLearning SkillKnow = 1
	SkillKnown    SkillKnow = 2
)

var skillKnowNames = [...]string{
	SkillDont:     "unknown",
	SkillLearning: "learning",
	SkillKnown:    "known",
}

var skillKnowByName = func() map[string]SkillKnow {
	m := make(map[string]SkillKnow, len(skillKnowNames))
	for i, name := range skillKnowNames {
		m[name] = SkillKnow(i)
	}
	return m
}()

func (s SkillKnow) String() string {
	if int(s) < len(skillKnowNames) {
		return skillKnowNames[s]
	}
	return fmt.Sprintf("skill_know(%d)", s)
}

func (s SkillKnow) MarshalText() ([]byte, error) {
	if int(s) >= len(skillKnowNames) {
		return nil, fmt.Errorf("model: invalid skill know %d", s)
	}
	return []byte(s.String()), nil
}

func (s *SkillKnow) UnmarshalText(text []byte) error {
	v, ok := skillKnowByName[string(text)]
	if !ok {
		return fmt.Errorf("model: unknown skill know %q", string(text))
	}
	*s = v
	return nil
}

// SkillFlags is a bitmask of skill attributes (olympia/oly.h:1330-1333).
type SkillFlags uint32

const (
	FlagIsPolled      SkillFlags = 1 << 0
	FlagReqHolySymbol SkillFlags = 1 << 1
	FlagReqHolyPlant  SkillFlags = 1 << 2
	FlagCombatSkill   SkillFlags = 1 << 3
)

// BuildType classifies an ongoing construction job (BT_* in olympia/oly.h).
type BuildType uint8

const (
	BuildNone       BuildType = 0
	BuildConstruct  BuildType = 1
	BuildFortify    BuildType = 2
	BuildStrengthen BuildType = 3
	BuildMoat       BuildType = 4
)

var buildNames = [...]string{
	BuildNone:       "none",
	BuildConstruct:  "build",
	BuildFortify:    "fortify",
	BuildStrengthen: "strengthen",
	BuildMoat:       "moat",
}

var buildByName = func() map[string]BuildType {
	m := make(map[string]BuildType, len(buildNames))
	for i, name := range buildNames {
		m[name] = BuildType(i)
	}
	return m
}()

func (b BuildType) String() string {
	if int(b) < len(buildNames) {
		return buildNames[b]
	}
	return fmt.Sprintf("build(%d)", b)
}

func (b BuildType) MarshalText() ([]byte, error) {
	if int(b) >= len(buildNames) {
		return nil, fmt.Errorf("model: invalid build type %d", b)
	}
	return []byte(b.String()), nil
}

func (b *BuildType) UnmarshalText(text []byte) error {
	v, ok := buildByName[string(text)]
	if !ok {
		return fmt.Errorf("model: unknown build type %q", string(text))
	}
	*b = v
	return nil
}

// EffectType identifies a timed effect attached to an entity (ef_* in olympia/oly.h).
type EffectType int

const (
	EffectNone              EffectType = 0
	EffectDefense           EffectType = 1001
	EffectReligionTrap      EffectType = 1002
	EffectFastMove          EffectType = 1004
	EffectSlowMove          EffectType = 1005
	EffectImproveMine       EffectType = 1006
	EffectProtectMine       EffectType = 1007
	EffectBlessFort         EffectType = 1008
	EffectImproveProduction EffectType = 1010
	EffectImproveMake       EffectType = 1011
	EffectImproveFort       EffectType = 1012
	EffectEdgeOfKireus      EffectType = 1013
	EffectUrchinSpy         EffectType = 1014
	EffectCharisma          EffectType = 1015
	EffectImproveTaxes      EffectType = 1016
	EffectGuardLoyalty      EffectType = 1017
	EffectHideItem          EffectType = 1018
	EffectHideMoney         EffectType = 1019
	EffectSmuggleGoods      EffectType = 1020
	EffectSmuggleMen        EffectType = 1021
	EffectGrow              EffectType = 1022
	EffectWeightlessness    EffectType = 1023
	EffectScryOffense       EffectType = 1024
	EffectConcealNation     EffectType = 1025
	EffectKillDirtGolem     EffectType = 1026
	EffectKillFleshGolem    EffectType = 1027
	EffectFoodFound         EffectType = 1028
	EffectConcealArtifacts  EffectType = 1029
	EffectObscureArtifact   EffectType = 1030
	EffectForcedMarch       EffectType = 1031
	EffectFaeryWarning      EffectType = 1032
	EffectTapWound          EffectType = 1033
	EffectMagicBarrier      EffectType = 1034
	EffectInhibitBarrier    EffectType = 1035
	EffectCombatSpell       EffectType = 1036
)

var effectNames = map[EffectType]string{
	EffectNone:              "none",
	EffectDefense:           "defense",
	EffectReligionTrap:      "religion_trap",
	EffectFastMove:          "fast_move",
	EffectSlowMove:          "slow_move",
	EffectImproveMine:       "improve_mine",
	EffectProtectMine:       "protect_mine",
	EffectBlessFort:         "bless_fort",
	EffectImproveProduction: "improve_production",
	EffectImproveMake:       "improve_make",
	EffectImproveFort:       "improve_fort",
	EffectEdgeOfKireus:      "edge_of_kireus",
	EffectUrchinSpy:         "urchin_spy",
	EffectCharisma:          "charisma",
	EffectImproveTaxes:      "improve_taxes",
	EffectGuardLoyalty:      "guard_loyalty",
	EffectHideItem:          "hide_item",
	EffectHideMoney:         "hide_money",
	EffectSmuggleGoods:      "smuggle_goods",
	EffectSmuggleMen:        "smuggle_men",
	EffectGrow:              "grow",
	EffectWeightlessness:    "weightlessness",
	EffectScryOffense:       "scry_offense",
	EffectConcealNation:     "conceal_nation",
	EffectKillDirtGolem:     "kill_dirt_golem",
	EffectKillFleshGolem:    "kill_flesh_golem",
	EffectFoodFound:         "food_found",
	EffectConcealArtifacts:  "conceal_artifacts",
	EffectObscureArtifact:   "obscure_artifact",
	EffectForcedMarch:       "forced_march",
	EffectFaeryWarning:      "faery_warning",
	EffectTapWound:          "tap_wound",
	EffectMagicBarrier:      "magic_barrier",
	EffectInhibitBarrier:    "inhibit_barrier",
	EffectCombatSpell:       "combat_spell",
}

var effectByName = func() map[string]EffectType {
	m := make(map[string]EffectType, len(effectNames))
	for k, v := range effectNames {
		m[v] = k
	}
	return m
}()

func (e EffectType) String() string {
	if s, ok := effectNames[e]; ok {
		return s
	}
	return fmt.Sprintf("effect(%d)", e)
}

func (e EffectType) MarshalText() ([]byte, error) {
	s, ok := effectNames[e]
	if !ok {
		return nil, fmt.Errorf("model: invalid effect type %d", e)
	}
	return []byte(s), nil
}

func (e *EffectType) UnmarshalText(text []byte) error {
	v, ok := effectByName[string(text)]
	if !ok {
		return fmt.Errorf("model: unknown effect type %q", string(text))
	}
	*e = v
	return nil
}

// ArtifactType classifies a TAG magical artifact (ART_* in olympia/oly.h).
type ArtifactType uint8

const (
	ArtNone        ArtifactType = 0
	ArtCombat      ArtifactType = 1
	ArtCtlMen      ArtifactType = 2
	ArtCtlBeasts   ArtifactType = 3
	ArtSafety      ArtifactType = 4
	ArtImprvAtt    ArtifactType = 5
	ArtImprvDef    ArtifactType = 6
	ArtSafeSea     ArtifactType = 7
	ArtTerrain     ArtifactType = 8
	ArtFastTerr    ArtifactType = 9
	ArtSpeedUse    ArtifactType = 10
	ArtProtHades   ArtifactType = 11
	ArtProtFaery   ArtifactType = 12
	ArtWorkers     ArtifactType = 13
	ArtIncome      ArtifactType = 14
	ArtLearning    ArtifactType = 15
	ArtTeaching    ArtifactType = 16
	ArtTraining    ArtifactType = 17
	ArtDestroy     ArtifactType = 18
	ArtSkill       ArtifactType = 19
	ArtFlying      ArtifactType = 20
	ArtProtSkill   ArtifactType = 21
	ArtShieldProv  ArtifactType = 22
	ArtRiding      ArtifactType = 23
	ArtPower       ArtifactType = 24
	ArtSummonAid   ArtifactType = 25
	ArtMaintenance ArtifactType = 26
	ArtBargain     ArtifactType = 27
	ArtWeightless  ArtifactType = 28
	ArtHealing     ArtifactType = 29
	ArtSickness    ArtifactType = 30
	ArtRestore     ArtifactType = 31
	ArtTeleport    ArtifactType = 32
	ArtOrb         ArtifactType = 33
	ArtCrown       ArtifactType = 34
	ArtAuraculum   ArtifactType = 35
	ArtCarry       ArtifactType = 36
	ArtPen         ArtifactType = 37
)

var artifactNames = [...]string{
	ArtNone:        "none",
	ArtCombat:      "combat",
	ArtCtlMen:      "ctl_men",
	ArtCtlBeasts:   "ctl_beasts",
	ArtSafety:      "safety",
	ArtImprvAtt:    "imprv_att",
	ArtImprvDef:    "imprv_def",
	ArtSafeSea:     "safe_sea",
	ArtTerrain:     "terrain",
	ArtFastTerr:    "fast_terr",
	ArtSpeedUse:    "speed_use",
	ArtProtHades:   "prot_hades",
	ArtProtFaery:   "prot_faery",
	ArtWorkers:     "workers",
	ArtIncome:      "income",
	ArtLearning:    "learning",
	ArtTeaching:    "teaching",
	ArtTraining:    "training",
	ArtDestroy:     "destroy",
	ArtSkill:       "skill",
	ArtFlying:      "flying",
	ArtProtSkill:   "prot_skill",
	ArtShieldProv:  "shield_prov",
	ArtRiding:      "riding",
	ArtPower:       "power",
	ArtSummonAid:   "summon_aid",
	ArtMaintenance: "maintenance",
	ArtBargain:     "bargain",
	ArtWeightless:  "weightless",
	ArtHealing:     "healing",
	ArtSickness:    "sickness",
	ArtRestore:     "restore",
	ArtTeleport:    "teleport",
	ArtOrb:         "orb",
	ArtCrown:       "crown",
	ArtAuraculum:   "auraculum",
	ArtCarry:       "carry",
	ArtPen:         "pen",
}

var artifactByName = func() map[string]ArtifactType {
	m := make(map[string]ArtifactType, len(artifactNames))
	for i, name := range artifactNames {
		m[name] = ArtifactType(i)
	}
	return m
}()

func (a ArtifactType) String() string {
	if int(a) < len(artifactNames) {
		return artifactNames[a]
	}
	return fmt.Sprintf("artifact(%d)", a)
}

func (a ArtifactType) MarshalText() ([]byte, error) {
	if int(a) >= len(artifactNames) {
		return nil, fmt.Errorf("model: invalid artifact type %d", a)
	}
	return []byte(a.String()), nil
}

func (a *ArtifactType) UnmarshalText(text []byte) error {
	v, ok := artifactByName[string(text)]
	if !ok {
		return fmt.Errorf("model: unknown artifact type %q", string(text))
	}
	*a = v
	return nil
}

// Calendar constants from olympia/oly.h.
const (
	MonthDays = 30
	NumMonths = 8
)

var monthNames = [NumMonths]string{
	"Fierce winds",
	"Snowmelt",
	"Blossom bloom",
	"Sunsear",
	"Thunder and rain",
	"Harvest",
	"Waning days",
	"Dark night",
}

// GameTime tracks the in-game calendar (olytime in olympia/oly.h).
type GameTime struct {
	Day            int `json:"day"`
	Turn           int `json:"turn"`
	DaysSinceEpoch int `json:"days_since_epoch"`
}

// Month returns the 0-based month index [0, NumMonths).
//
// INTENT: olympia/oly.h:oly_month() computes (turn-1)%NUM_MONTHS, which yields
// -1 at turn 0 and indexes month_names[-1] (see playbymail/olympia-tag#1).
// For turn <= 0, Month returns 0 cleanly.
func (t GameTime) Month() int {
	if t.Turn <= 0 {
		return 0
	}
	return (t.Turn - 1) % NumMonths
}

// Year returns the 1-based game year (0 when Turn <= 0).
func (t GameTime) Year() int {
	if t.Turn <= 0 {
		return 0
	}
	return (t.Turn-1)/NumMonths + 1
}

// MonthName returns the Olympia calendar name for the current turn's month.
func (t GameTime) MonthName() string {
	return monthNames[t.Month()]
}

// Ensure json package is used for future custom marshalers if needed.
var _ json.Marshaler = (*Event)(nil)
