// Copyright (c) 2026 Michael D Henderson.
// SPDX-License-Identifier: MIT

package model

import "rhorri/internal/id"

// Entity represents any game object ("box") in an Olympia: TAG world.
// Rather than C's monolithic struct box with untyped pointers and ilists,
// kind-specific state lives in optional typed component structs.
type Entity struct {
	ID      id.EntityID `json:"id"`
	Kind    Kind        `json:"kind"`
	Subkind Subkind     `json:"subkind,omitempty"`
	Name    string      `json:"name,omitempty"`

	Where id.EntityID   `json:"where,omitempty"`
	Here  []id.EntityID `json:"here,omitempty"`

	Items   []ItemEntry `json:"items,omitempty"`
	Trades  []Trade     `json:"trades,omitempty"`
	Effects []Effect    `json:"effects,omitempty"`

	Player    *Player      `json:"player,omitempty"`
	Char      *Character   `json:"char,omitempty"`
	Loc       *Location    `json:"loc,omitempty"`
	Subloc    *Sublocation `json:"subloc,omitempty"`
	Item      *Item        `json:"item,omitempty"`
	Skill     *Skill       `json:"skill,omitempty"`
	Nation    *Nation      `json:"nation,omitempty"`
	Gate      *Gate        `json:"gate,omitempty"`
	Misc      *Misc        `json:"misc,omitempty"`
	Attitudes *Attitudes   `json:"attitudes,omitempty"`
	Command   *Command     `json:"command,omitempty"`
}

// ItemEntry holds a quantity of an item carried by an entity.
type ItemEntry struct {
	Item id.EntityID `json:"item"`
	Qty  int         `json:"qty"`
}

// Trade represents a buy, sell, produce, or consume market entry.
type Trade struct {
	Kind      TradeKind   `json:"kind"`
	Item      id.EntityID `json:"item"`
	Qty       int         `json:"qty"`
	Cost      int         `json:"cost"`
	Cloak     bool        `json:"cloak,omitempty"`
	HaveLeft  int         `json:"have_left,omitempty"`
	MonthProd int         `json:"month_prod,omitempty"`
	OldQty    int         `json:"old_qty,omitempty"`
	Counter   int         `json:"counter,omitempty"`
}

// Effect represents a timed magical, religious, or skill effect on an entity.
type Effect struct {
	Type    EffectType `json:"type"`
	Subtype int        `json:"subtype,omitempty"`
	Days    int        `json:"days"`
	Data    int        `json:"data,omitempty"`
}

// Admit represents an access-control list entry for a player.
type Admit struct {
	Target id.EntityID   `json:"target"`
	Sense  bool          `json:"sense,omitempty"` // false = default deny, true = allow all except List
	List   []id.EntityID `json:"list,omitempty"`
}

// OrderList holds queued raw order lines for a single unit.
type OrderList struct {
	Unit   id.EntityID `json:"unit"`
	Orders []string    `json:"orders,omitempty"`
}

// Player holds faction-level state (struct entity_player in olympia/oly.h).
type Player struct {
	FullName      string        `json:"full_name,omitempty"`
	Email         string        `json:"email,omitempty"`
	VisEmail      string        `json:"vis_email,omitempty"`
	Password      string        `json:"password,omitempty"`
	FirstTurn     int           `json:"first_turn,omitempty"`
	LastOrderTurn int           `json:"last_order_turn,omitempty"`
	Orders        []OrderList   `json:"orders,omitempty"`
	Known         []id.EntityID `json:"known,omitempty"`
	Units         []id.EntityID `json:"units,omitempty"`
	Admits        []Admit       `json:"admits,omitempty"`
	Unformed      []id.EntityID `json:"unformed,omitempty"`
	Nation        id.EntityID   `json:"nation,omitempty"`
	Magic         int           `json:"magic,omitempty"`
	NoblePoints   int           `json:"noble_points,omitempty"`
	JumpStart     int           `json:"jump_start,omitempty"`
	Format        int           `json:"format,omitempty"`
	FirstTower    bool          `json:"first_tower,omitempty"`
	SentOrders    bool          `json:"sent_orders,omitempty"`
	NationList    bool          `json:"nation_list,omitempty"`
}

// NPTurnsLeft returns how many turns after turn the player's next Noble
// Point arrives; 0 means it arrives at the end of turn. A player gets one
// at the end of FirstTurn+6 and every NumMonths turns after
// (olympia/c1.c:next_np_turn).
func (p *Player) NPTurnsLeft(turn int) int {
	return (p.FirstTurn%NumMonths + NumMonths - 1 - (turn+1)%NumMonths) % NumMonths
}

// Attitudes tracks a character or player's diplomatic/combat stances.
type Attitudes struct {
	Neutral []id.EntityID `json:"neutral,omitempty"`
	Hostile []id.EntityID `json:"hostile,omitempty"`
	Defend  []id.EntityID `json:"defend,omitempty"`
}

// StudyUnitsPerDay is the number of SkillEntry.DaysStudied units in one day
// of study (TOUGH_NUM in olympia/oly.h). Study credit is kept in these units
// because diminishing returns award fractions of a day.
const StudyUnitsPerDay = 2520

// SkillEntry tracks a character's progress and experience in a skill.
type SkillEntry struct {
	Skill        id.EntityID `json:"skill"`
	DaysStudied  int         `json:"days_studied,omitempty"` // study credit in StudyUnitsPerDay units
	Experience   int         `json:"experience,omitempty"`
	ExpThisMonth bool        `json:"exp_this_month,omitempty"` // experience already gained this turn
	Researched   bool        `json:"researched,omitempty"`     // unlocked via GM-optional RESEARCH
	Know         SkillKnow   `json:"know"`
}

// CharReligion tracks a character's religious dedication and piety.
type CharReligion struct {
	Priest    id.EntityID   `json:"priest,omitempty"`
	Followers []id.EntityID `json:"followers,omitempty"`
	Piety     int           `json:"piety,omitempty"`
}

// CharMagic holds magician-specific character state.
type CharMagic struct {
	MaxAura          int           `json:"max_aura,omitempty"`
	CurAura          int           `json:"cur_aura,omitempty"`
	Auraculum        id.EntityID   `json:"auraculum,omitempty"`
	Visions          []id.EntityID `json:"visions,omitempty"`
	Token            id.EntityID   `json:"token,omitempty"`
	ProjectCast      id.EntityID   `json:"project_cast,omitempty"`
	QuickCast        int           `json:"quick_cast,omitempty"`
	AbilityShroud    int           `json:"ability_shroud,omitempty"`
	HideMage         int           `json:"hide_mage,omitempty"`
	HinderMeditation int           `json:"hinder_meditation,omitempty"`
	Magician         bool          `json:"magician,omitempty"`
	AuraReflect      bool          `json:"aura_reflect,omitempty"`
	HideSelf         bool          `json:"hide_self,omitempty"`
	SwearOnRelease   bool          `json:"swear_on_release,omitempty"`
	KnowsWeather     bool          `json:"knows_weather,omitempty"`
}

// Character holds noble/unit state (struct entity_char in olympia/oly.h).
type Character struct {
	UnitItem           id.EntityID   `json:"unit_item,omitempty"`
	Health             int           `json:"health,omitempty"`
	Sick               bool          `json:"sick,omitempty"`
	Guard              bool          `json:"guard,omitempty"`
	LoyaltyKind        LoyaltyKind   `json:"loyalty_kind,omitempty"`
	LoyaltyRate        int           `json:"loyalty_rate,omitempty"`
	DeathTime          *GameTime     `json:"death_time,omitempty"`
	Skills             []SkillEntry  `json:"skills,omitempty"`
	Studied            int           `json:"studied,omitempty"` // days of study this turn, for diminishing returns
	Moving             int           `json:"moving,omitempty"`
	Lord               id.EntityID   `json:"lord,omitempty"`
	Contact            []id.EntityID `json:"contact,omitempty"`
	Magic              *CharMagic    `json:"magic,omitempty"`
	Prisoner           bool          `json:"prisoner,omitempty"`
	Behind             int           `json:"behind,omitempty"`
	TimeFlying         int           `json:"time_flying,omitempty"`
	BreakPoint         int           `json:"break_point,omitempty"`
	PersonalBreakPoint int           `json:"personal_break_point,omitempty"`
	Rank               int           `json:"rank,omitempty"`
	NPCProg            int           `json:"npc_prog,omitempty"`
	Guild              id.EntityID   `json:"guild,omitempty"`
	Attack             int           `json:"attack,omitempty"`
	Defense            int           `json:"defense,omitempty"`
	Missile            int           `json:"missile,omitempty"`
	Religion           *CharReligion `json:"religion,omitempty"`
	Pay                int           `json:"pay,omitempty"`
	FreshHire          bool          `json:"fresh_hire,omitempty"` // skip loyalty decay this turn
	NewLord            bool          `json:"new_lord,omitempty"`   // switched employers this turn
}

// LocControl holds entry closure and fee rules for a location or sublocation.
type LocControl struct {
	Closed bool `json:"closed,omitempty"`
	Nobles int  `json:"nobles,omitempty"`
	Men    int  `json:"men,omitempty"`
	Weight int  `json:"weight,omitempty"`
}

// MineLevel holds the remaining resources and shoring at one shaft depth.
type MineLevel struct {
	Items   []ItemEntry `json:"items,omitempty"`
	Shoring int         `json:"shoring,omitempty"`
}

// Location holds province/region-level geography state (struct entity_loc).
type Location struct {
	Exits         [4]id.EntityID `json:"exits,omitempty"` // N, E, S, W
	Up            id.EntityID    `json:"up,omitempty"`
	Down          id.EntityID    `json:"down,omitempty"`
	NearGrave     id.EntityID    `json:"near_grave,omitempty"`
	Shroud        int            `json:"shroud,omitempty"`
	Barrier       int            `json:"barrier,omitempty"`
	TaxRate       int            `json:"tax_rate,omitempty"`
	Recruited     int            `json:"recruited,omitempty"`
	Hidden        bool           `json:"hidden,omitempty"`
	DistFromSea   int            `json:"dist_from_sea,omitempty"`
	DistFromSwamp int            `json:"dist_from_swamp,omitempty"`
	DistFromGate  int            `json:"dist_from_gate,omitempty"`
	SeaLane       bool           `json:"sea_lane,omitempty"`
	Mine          []MineLevel    `json:"mine,omitempty"`
	Control       *LocControl    `json:"control,omitempty"`
}

// BuildJob describes an ongoing construction or fortification project.
type BuildJob struct {
	Type           BuildType `json:"type"`
	BuildMaterials int       `json:"build_materials,omitempty"`
	EffortRequired int       `json:"effort_required,omitempty"`
	EffortGiven    int       `json:"effort_given,omitempty"`
}

// Ship holds TAG custom shipcraft attributes (struct entity_ship).
type Ship struct {
	Hulls     int  `json:"hulls,omitempty"`
	Forts     int  `json:"forts,omitempty"`
	Sails     int  `json:"sails,omitempty"`
	Ports     int  `json:"ports,omitempty"`
	Keels     int  `json:"keels,omitempty"`
	GalleyRam bool `json:"galley_ram,omitempty"`
}

// Sublocation holds inner location/building/ship state (struct entity_subloc).
type Sublocation struct {
	Teaches      []id.EntityID `json:"teaches,omitempty"`
	OpiumEcon    int           `json:"opium_econ,omitempty"`
	Defense      int           `json:"defense,omitempty"`
	Loot         int           `json:"loot,omitempty"`
	HP           int           `json:"hp,omitempty"`
	Damage       int           `json:"damage,omitempty"`
	Moat         bool          `json:"moat,omitempty"`
	Builds       []BuildJob    `json:"builds,omitempty"`
	Moving       int           `json:"moving,omitempty"`
	Ship         *Ship         `json:"ship,omitempty"`
	NearCities   []id.EntityID `json:"near_cities,omitempty"`
	Safe         bool          `json:"safe,omitempty"`
	Major        bool          `json:"major,omitempty"`
	Prominence   int           `json:"prominence,omitempty"`
	LinkTo       []id.EntityID `json:"link_to,omitempty"`
	LinkFrom     []id.EntityID `json:"link_from,omitempty"`
	Guild        id.EntityID   `json:"guild,omitempty"`
	TaxMarket    int           `json:"tax_market,omitempty"`
	Control      *LocControl   `json:"control,omitempty"`
	EntranceSize int           `json:"entrance_size,omitempty"`
}

// ItemMagic holds legacy magical properties on an item entity.
type ItemMagic struct {
	Creator      id.EntityID   `json:"creator,omitempty"`
	Lore         id.EntityID   `json:"lore,omitempty"`
	Religion     id.EntityID   `json:"religion,omitempty"`
	CurseLoyalty bool          `json:"curse_loyalty,omitempty"`
	CloakRegion  bool          `json:"cloak_region,omitempty"`
	CloakCreator bool          `json:"cloak_creator,omitempty"`
	UseKey       int           `json:"use_key,omitempty"`
	MayUse       []id.EntityID `json:"may_use,omitempty"`
	MayStudy     []id.EntityID `json:"may_study,omitempty"`
	ProjectCast  id.EntityID   `json:"project_cast,omitempty"`
	TokenNI      id.EntityID   `json:"token_ni,omitempty"`
	QuickCast    int           `json:"quick_cast,omitempty"`
	AttackBonus  int           `json:"attack_bonus,omitempty"`
	DefenseBonus int           `json:"defense_bonus,omitempty"`
	MissileBonus int           `json:"missile_bonus,omitempty"`
	AuraBonus    int           `json:"aura_bonus,omitempty"`
	Aura         int           `json:"aura,omitempty"`
	TokenNum     int           `json:"token_num,omitempty"`
	OrbUseCount  int           `json:"orb_use_count,omitempty"`
}

// Artifact holds TAG generalized artifact properties (struct entity_artifact).
type Artifact struct {
	Type   ArtifactType `json:"type"`
	Param1 int          `json:"param1,omitempty"`
	Param2 int          `json:"param2,omitempty"`
	Uses   int          `json:"uses,omitempty"`
	// ForgedIn is the province an auraculum was forged in, which the C
	// never records; zero when unknown.
	ForgedIn id.EntityID `json:"forged_in,omitempty"`
}

// Item holds item definition or unique-item instance state (struct entity_item).
type Item struct {
	PluralName  string      `json:"plural_name,omitempty"`
	Weight      int         `json:"weight,omitempty"`
	LandCap     int         `json:"land_cap,omitempty"`
	RideCap     int         `json:"ride_cap,omitempty"`
	FlyCap      int         `json:"fly_cap,omitempty"`
	Attack      int         `json:"attack,omitempty"`
	Defense     int         `json:"defense,omitempty"`
	Missile     int         `json:"missile,omitempty"`
	Maintenance int         `json:"maintenance,omitempty"`
	NPCSplit    int         `json:"npc_split,omitempty"`
	AnimalPart  id.EntityID `json:"animal_part,omitempty"`
	IsManItem   bool        `json:"is_man_item,omitempty"`
	Animal      bool        `json:"animal,omitempty"`
	Prominent   bool        `json:"prominent,omitempty"`
	Capturable  bool        `json:"capturable,omitempty"`
	Ungiveable  bool        `json:"ungiveable,omitempty"`
	Wild        int         `json:"wild,omitempty"`
	BasePrice   int         `json:"base_price,omitempty"`
	TradeGood   int         `json:"trade_good,omitempty"`
	WhoHas      id.EntityID `json:"who_has,omitempty"`
	Magic       *ItemMagic  `json:"magic,omitempty"`
	Artifact    *Artifact   `json:"artifact,omitempty"`
}

// SkillReq specifies an item requirement to use or cast a skill.
type SkillReq struct {
	Item    id.EntityID `json:"item"`
	Qty     int         `json:"qty"`
	Consume int         `json:"consume,omitempty"` // ReqNo, ReqYes, or ReqOr
}

// SkillReq.Consume values (REQ_NO, REQ_YES, REQ_OR in olympia/oly.h).
const (
	ReqNo  = 0 // needed but not used up
	ReqYes = 1 // used up
	ReqOr  = 2 // alternative to the next entry, which says whether it is used up
)

// ReligionSkill holds deity-specific metadata for a religion skill school.
type ReligionSkill struct {
	GodName    string         `json:"god_name,omitempty"`
	Strength   id.EntityID    `json:"strength,omitempty"`
	Weakness   id.EntityID    `json:"weakness,omitempty"`
	Plant      id.EntityID    `json:"plant,omitempty"`
	Animal     id.EntityID    `json:"animal,omitempty"`
	Terrain    Subkind        `json:"terrain,omitempty"`
	HighPriest id.EntityID    `json:"high_priest,omitempty"`
	Bishops    [2]id.EntityID `json:"bishops,omitempty"`
}

// Skill holds skill definition state (struct entity_skill).
type Skill struct {
	TimeToLearn   int            `json:"time_to_learn,omitempty"`
	TimeToUse     int            `json:"time_to_use,omitempty"`
	Flags         SkillFlags     `json:"flags,omitempty"`
	RequiredSkill id.EntityID    `json:"required_skill,omitempty"`
	NPReq         int            `json:"np_req,omitempty"`
	Offered       []id.EntityID  `json:"offered,omitempty"`
	Research      []id.EntityID  `json:"research,omitempty"`
	Guild         []id.EntityID  `json:"guild,omitempty"`
	Req           []SkillReq     `json:"req,omitempty"`
	Produced      id.EntityID    `json:"produced,omitempty"`
	NoExp         bool           `json:"no_exp,omitempty"`
	PracticeCost  int            `json:"practice_cost,omitempty"`
	PracticeTime  int            `json:"practice_time,omitempty"`
	PracticeProg  int            `json:"practice_prog,omitempty"`
	Religion      *ReligionSkill `json:"religion,omitempty"`
	Piety         int            `json:"piety,omitempty"`
}

// Nation holds TAG nation state (struct entity_nation).
type Nation struct {
	Name             string        `json:"name,omitempty"`
	Citizen          string        `json:"citizen,omitempty"`
	Nobles           int           `json:"nobles,omitempty"`
	NPs              int           `json:"nps,omitempty"`
	Gold             int           `json:"gold,omitempty"`
	Players          int           `json:"players,omitempty"`
	Win              int           `json:"win,omitempty"`
	ProscribedSkills []id.EntityID `json:"proscribed_skills,omitempty"`
	PlayerLimit      int           `json:"player_limit,omitempty"`
	Capital          id.EntityID   `json:"capital,omitempty"`
	JumpStart        int           `json:"jump_start,omitempty"`
	Neutral          bool          `json:"neutral,omitempty"`
}

// Gate holds gate or road link state (struct entity_gate).
type Gate struct {
	ToLoc        id.EntityID `json:"to_loc"`
	NotifyJumps  id.EntityID `json:"notify_jumps,omitempty"`
	NotifyUnseal id.EntityID `json:"notify_unseal,omitempty"`
	SealKey      int         `json:"seal_key,omitempty"`
	RoadHidden   bool        `json:"road_hidden,omitempty"`
}

// Misc holds auxiliary per-entity metadata (struct entity_misc).
type Misc struct {
	Banner         string        `json:"banner,omitempty"`
	NPCCreated     int           `json:"npc_created,omitempty"`
	NPCHome        id.EntityID   `json:"npc_home,omitempty"`
	NPCCookie      id.EntityID   `json:"npc_cookie,omitempty"`
	SummonedBy     id.EntityID   `json:"summoned_by,omitempty"`
	SaveName       string        `json:"save_name,omitempty"`
	OldLord        id.EntityID   `json:"old_lord,omitempty"`
	NPCMemory      []id.EntityID `json:"npc_memory,omitempty"`
	OnlyVulnerable id.EntityID   `json:"only_vulnerable,omitempty"`
	GarrCastle     id.EntityID   `json:"garr_castle,omitempty"`
	GarrWatch      []id.EntityID `json:"garr_watch,omitempty"`
	GarrHost       []id.EntityID `json:"garr_host,omitempty"`
	GarrTax        int           `json:"garr_tax,omitempty"`
	BorderOpen     bool          `json:"border_open,omitempty"`
	BindStorm      id.EntityID   `json:"bind_storm,omitempty"`
	StormStrength  int           `json:"storm_strength,omitempty"`
	StormMove      id.EntityID   `json:"storm_move,omitempty"`
	NPCDir         Direction     `json:"npc_dir,omitempty"`
	MineDelay      int           `json:"mine_delay,omitempty"`
	CmdAllow       string        `json:"cmd_allow,omitempty"`
	OpiumDouble    bool          `json:"opium_double,omitempty"`
	PostText       []string      `json:"post_text,omitempty"`
	PostedBy       id.EntityID   `json:"posted_by,omitempty"`
}

// Command holds an in-progress order on a unit (struct command).
type Command struct {
	State         string         `json:"state,omitempty"`
	Line          string         `json:"line,omitempty"`
	Wait          int            `json:"wait,omitempty"`
	DaysExecuting int            `json:"days_executing,omitempty"`
	UseSkill      id.EntityID    `json:"use_skill,omitempty"`
	Target        id.EntityID    `json:"target,omitempty"`
	Data          map[string]int `json:"data,omitempty"`
	Args          []string       `json:"args,omitempty"`
	Poll          bool           `json:"poll,omitempty"`
	Priority      int            `json:"priority,omitempty"`
	Conditional   int            `json:"conditional,omitempty"`
	// SecondWait is how many more days the unit is held from starting or
	// finishing an order, after a battle or a detaining prayer
	// (second_wait in olympia/oly.h).
	SecondWait int `json:"second_wait,omitempty"`
	// Text is the MESSAGE or POST text block read when the order loaded;
	// TextShort means the orders ran out before the block ended.
	Text      []string `json:"text,omitempty"`
	TextShort bool     `json:"text_short,omitempty"`
}

// Command states persisted in Command.State.
const (
	CommandDone = "done"
	CommandLoad = "load"
	CommandRun  = "run"
)

// Clear ends the order: the command is done and keeps only the fields that
// outlive an order (priority, the conditional status and SecondWait).
func (c *Command) Clear() {
	*c = Command{State: CommandDone, Priority: c.Priority, Conditional: c.Conditional, SecondWait: c.SecondWait}
}
