# Porting from C to Go

This roadmap tracks the Go port of Rich Skrenta and Scott Turner's Olympia: The Age of Gods (TAG) into rhorri.

**Phases 7 and 8 are complete.** Phases 1–7 describe the initial implementation. Phases 8–13 track the remaining work, including gaps in those earlier phases.

The audit at `e4846fd` (0.6.17-alpha) estimated **35–50 focused implementation and verification sessions** through game readiness. The parser and engine recognized 79 of 112 active C player command names. Go covered 226 of 240 distinct active C `USE` IDs. Those counts include aliases and automatic skills; they measure dispatch, not rule correctness. Complete the mechanics before the reports that describe them.

# Guiding Architecture

* Explicit state, no globals: All world state lives in a *world.World value passed explicitly, with typed IDs (EntityID, Kind, Subkind, ItemID, SkillID, Direction), Go slices/maps instead of ilist, and typed component
structs instead of C's monolithic struct box.
* Determinism: Every random draw goes through an injected *rand.Rand backed by math/rand/v2 PCG whose state is marshaled into the JSON store.
  Game logic never calls time.Now(), and all map iterations that affect state or output are sorted.
* JSON flat-file store: A directory of indented, sorted JSON files written atomically (write temp file in same dir, then rename).
  No C flat-file compatibility.
* Structured events instead of raw wout(): Simulation code emits structured turn events (attached to entities/locations/players); the report layer formats them.
  This keeps simulation logic testable without parsing prose.
* Intent-first porting: For each subsystem, read the C implementation, compare against doc/r.texi and tag/new/, fix clear C bugs (e.g. day.c:32's `subkind(l[i]->destination == sub_mountain`)), mark divergences with `// INTENT:` or `// SIMPLIFIED:`, and log them on issue #1.

# Proposed Package Layout

* cmd/rhorri/ — CLI built with ff/v4 (version, mapgen, add-player, eat-orders, run-turn, report, check)
* internal/id/ — EntityID and Olympia box-code codec (code.c)
* internal/rng/ — PCG wrapper + state serialization
* internal/model/ — Core entity types, enums (Kind, Subkind, terrain, items, skills, nations, flags, effects)
* internal/catalog/ — Embedded static game definitions (items, skills, nations, terrain rules derived from tag/new/)
* internal/store/ — JSON flat-file loader/saver with atomic writes
* internal/world/ — World container, indexing, stacking/containment helpers, integrity checker (check.c)
* internal/mapgen/ — Map & island generation (mapgen.c, island.c) + world seeding (seed.c)
* internal/orders/ — Order parser, validation, queueing, wait conditions (input.c, eat.c, order.c)
* internal/sim/ — Turn loop, 30-day scheduler, basic/movement/economy/build commands (day.c, c1.c, c2.c, move.c, buy.c, build.c, …)
* internal/combat/ — Battles, garrisons, sieges, looting, death (combat.c, garr.c, kill.c)
* internal/skills/ — Skill dispatch, magic schools, religion, artifacts, quests (use.c, relig.c, artifacts.c, quest.c, …)
* internal/npc/ — AI factions, savages, monsters, wandering units (npc.c, savage.c, adv.c)
* internal/report/ — Turn reports, lore sheets, maps, Olympia Times (report.c, display.c, lore.c, times.c)

# Phased Porting Roadmap

## Phase 1 — Foundation, Data Model & Store

Build the skeleton everything else depends on:

1. Core types (EntityID + box-code encoding from code.c, Kind, Subkind, Direction, typed entity structs).
2. Deterministic PCG RNG wrapper + injectable clock.
3. JSON flat-file store with atomic writes, stable key/slice ordering, and round-trip tests.
4. Static catalog data (items, skills, nations, terrain rules) derived from tag/new/ and glob.c.
5. World integrity checker (check.c) and ff/v4 CLI skeleton (rhorri version, rhorri check).

## Phase 2 — World Generation & Bootstrap

Get a playable, valid world on disk before simulating turns:

1. Port mapgen.c and island.c to generate the world directly into the JSON store.
2. Port world seeding (seed.c, loc.c, dir.c, gate.c): regions, provinces, sublocations, roads, gates, Faery/Hades/Cloudlands, guilds, and starting cities/markets.
3. Verify generated worlds pass check.c invariants and are byte-identical for a given seed.

## Phase 3 — Core Turn Engine & Basic Playable Loop

Stand up an end-to-end minimal turn (eat-orders → run-turn → report):

1. Stacking, containment, permissions, and swearing (stack.c, perm.c, swear.c, u.c).
2. Order parser & queue (input.c, eat.c, order.c), including wait and standing orders.
3. 30-day turn loop (day.c) with action phases (start / poll / finish / interrupt) and monthly maintenance.
4. Basic orders (c1.c, c2.c, basic.c, immed.c): inventory (give/drop/get), recruit, train, study, name/banner, admit, hostile/defend/neutral, message/post.
5. Movement (move.c, dir.c, loc.c): land, sea, flying, hidden routes, ship navigation, coastal hazards.
6. Minimal structured-event turn report so we can inspect multi-turn runs.

## Phase 4 — Economy, Production & Construction

1. Engine prep: add turn-lifecycle hooks on `sim.Engine` (`PreMonth`, `DailyStart`, `AutoAttack` at priority 3, `DailyEnd`, `PostMonth`), add dedicated `Target`/`Data` fields to `model.Command` (avoiding `UseSkill` overloading), unify static catalog item/skill lookup, and add a minimal `rhorri add-player` CLI command for end-to-end playtesting.
2. City markets and trading (buy.c, trading.c), including wiring initial market turnover (`update_markets` / `do_production`) into `mapgen.SeedCities`.
3. Resource production and crafting (produce.c, make.c, mining.c).
4. Building and shipcrafting (build.c, shipcraft.c): castles, towers, temples, inns, mines, custom ships (hulls/keels/sails), repair, and decay.

## Phase 5 — Combat, Garrisons & Death

1. Cross-package prep: export event emission (`Emit` / `EmitTarget`) and shared helpers on `sim.Engine`, add a top-level wiring helper so `internal/combat`, `internal/skills`, and `internal/npc` register onto `sim.Engine` without circular imports, and extract the fluent `Scenario` test builder into an exported test-helper package (e.g. `internal/sim/simtest`).
2. Combat engine (combat.c): formations, missile/melee rounds, fortifications, morale/break, capture/prisoners, loot, pillage/raze (including contested/occupied `raze` in `internal/sim/build.go`).
3. Garrisons, patrols, and province ownership/taxes (garr.c): wire monthly peasant population growth, province gold tax-base generation, and `Subloc.Loot` pillage decay into `LocationProduction`, add `may_rule_here` market-tax exemption in `internal/sim/trade.go`, and upgrade `chargeMaintenance` to include castle/garrison pay and loyalty shifts.
4. Death, bodies, Hades/lost souls, and noble reformation (kill.c, hades.c): replace the `// SIMPLIFIED:` health clamp in mine collapse evacuation (`internal/sim/mining.go:evacuateShaft`) with `KillChar`, and wire ship sinking (`sink_ship`) and building collapse (`building_collapses`) when structural damage reaches 100%.
5. Phase review: based on what has been coded so far, check whether any updates are needed for Phases 6–8.

## Phase 6 — Skills, Magic & TAG-Specific Systems

Port in self-contained vertical slices behind the skill dispatch framework (use.c, effect.c), registering `skills.Register(eng)` via `internal/game.NewEngine`:

1. Skill dispatch (`use <skill>`): bridge `use <skill-id>` to both new Phase 6 skills and existing skill-backed Phase 4 commands (`mine`, `shore`, `add-sails`, etc.), including `Skill.Experience` progression.
2. Core non-magic skills: stealth (stealth.c), beastmastery (beast.c), alchemy (alchem.c), ranger (ranger.c), hero (hero.c, including wiring `extra_attacks`, `extra_missile_attacks`, `uncanny_accuracy`, and `blinding_speed` into `internal/combat`).
3. Magic schools: gatecraft (gate.c), scrying (scry.c), necromancy (necro.c, including `SurviveFatal` / `TranscendDeath` hooks in `combat.KillChar`), combat spells (`PhaseSpecial` in `internal/combat`), weather/storms (storm.c, including `ship_storm_check` in `shipcraft.c`), Faery/Cloudlands (faery.c, cloud.c).
4. TAG signature features:
   - Religion, piety, priests, holy symbols (relig.c), plus priest/deity matching and magician/undead antipathy in `temple_income` (`internal/sim/build.go`) and `combat.go`.
   - Artifacts & magic items (art.c, artifacts.c), plus `ART_BARGAIN` in trading, `ART_TRAINING` in crafting, `ART_INCOME` in temple income, `ART_MAINTENANCE` in maintenance, `ART_RESTORE` in `KillChar`, combat artifact bonuses in `internal/combat` (fixing the C bug at `combat.c:2070-2098` where defender artifact bonuses checked `f->unit`), and `add_scrolls`/`trade_suffuse_ring` in `UpdateMarkets`.
   - Quests (quest.c).
   - Nations & victory conditions (win.c), including instantiating catalog nations as live `KindNation` entities in `mapgen.SeedWorld`.
5. Phase review: based on what has been coded so far, check whether any updates are needed for Phases 7–8.

## Phase 7 — NPCs & World Life

Port in focused vertical slices registered via `internal/game.NewEngine` (keeping `internal/npc` out of `sim.New` and gating world-wide hooks when the relevant NPC player or population is absent so synthetic unit tests keep deterministic RNG streams):

1. Engine prep & NPC order framework (`npc.c`, `internal/npc`, `internal/sim`, `internal/game`): add a `sim.Engine.QueueNPCOrders` callback (`do_npc_orders`) to avoid downward imports, implement the core NPC order scheduler and turn hooks, and wire initial AI order queueing into `mapgen.SeedOrcs` (`internal/mapgen/seed.go`), `world.CreateMonsterStack` (`internal/world/lair.go`), and `sim.createElvenHunt` (`internal/sim/planes.go`, connecting `PROG_elf` patrolling with `CheckFaeryEncounter`).
2. Savages and city monster bounties (`savage.c`, `update_bounties`): savage raids/attacks and city monster bounty generation and payouts. City guards are not part of Phase 7; see #61.
3. Wandering beasts, undead/demon lords, Hades/Faery denizens, deep-mine Balrogs, and pillage mobs (`npc.c`, `adv.c`): wandering monster AI, undead/demon lord orders, Hades/Faery NPCs, deep-mine Balrog spawns (`depth > 15` in `CheckMineCalamity`), peasant mob spawns during `pillage` (`combat.c:4482`), and any clear `#if 0` NPC hooks (such as `auto_faery`) behind `World.System.Allow*` GM options.
4. [#57: NPC verification](https://github.com/mdhender/rhorri/issues/57). The [two-turn scenario](internal/npc/phase7_scenario_test.go) runs `game.NewEngine` through a savage raid and a bounty sale across a restart. It checks `world.Check(w)` after each turn and compares every store file and both factions' reports byte for byte. The [skills scenario](internal/skills/phase6_scenario_test.go) also checks lair guards and Faery Hunts in action. City guards remain a separate decision in [#61](https://github.com/mdhender/rhorri/issues/61).

## Phase 8: Reliable worlds, faction growth and player orders

1. [#62: Island placement](https://github.com/mdhender/rhorri/issues/62). The default 24×24 four-island map failed for 35 of seeds 1–100, including seed 1. Generate valid, repeatable worlds without dropping islands or relaxing spacing. Reject impossible inputs clearly.
2. [#63: Noble Points](https://github.com/mdhender/rhorri/issues/63). Award one point per eight turns relative to faction entry (`day.c:add_noble_points`, `c1.c:next_np_turn`). The audit's idle faction went from 10 to 18 instead of 11. Test late joiners and reload at the award boundary.
3. [#64: FORM](https://github.com/mdhender/rhorri/issues/64). Reserve and report unformed IDs. Check city, ownership and point requirements, including interrupted formation and reuse of an ID.
4. [#65: Loyalty](https://github.com/mdhender/rhorri/issues/65). Implement `HONOR`/`HONOUR`, `OATH`, `SWEAR` and `TERRORIZE` with costs, loyalty changes and faction transfers. Check order ownership after a transfer.
5. [#66: EXPLORE](https://github.com/mdhender/rhorri/issues/66). Discover hidden routes and locations, apply Improved Explore [3488] and persist knowledge only for entitled factions.
6. [#67: FLAG and WAIT](https://github.com/mdhender/rhorri/issues/67). Support multiple alternative conditions, negation and aliases from `c1.c:wait_tags`. Cover weather, ships, ownership, calendar, flags, isolation and teachers. Check immediate and interrupted waits and connect ferry signals in Phase 9.
7. [#68: Order syntax](https://github.com/mdhender/rhorri/issues/68). Parse counted `MESSAGE` and `POST` blocks. Route `GO`, `ENTER`, `EXIT`, `STONE`, `TAKE`, `MALLORN`, `OPIUM` and `YEW` through existing handlers. Exclude the retired `TELL` and special turn-13 `XYZZY` from required gameplay.
8. [#85: Starting cities](https://github.com/mdhender/rhorri/issues/85). Generated worlds have no nation capitals, so `add-player` starts every faction in the Faery city, where elves kill it by turn 3. Seed a distinct overworld capital for each nation and start factions as `add.c:pick_starting_city` does. Split from #81 because the exit check needs factions that survive.

**Exit check:** create a world with CLI defaults and use submitted orders to form a second noble, coordinate units and discover a site. Reload mid-scenario and compare both factions' knowledge and balances.

**Status: Phase 8 review corrections in 0.14.9-alpha, awaiting independent re-review.**

- #62–68 and #85 are closed.
- The exit check passes (`cmd/rhorri/phase8_exit_test.go`). On a default world, two factions start in their own capitals and each form a noble. Both lords leave on a flag from one new noble, and one faction finds a hidden site. Reloads between all four turns give the same store and the same reports as an uninterrupted run, and only the finder's faction knows the site.
- Capitals: each nation, in ID order, takes the largest overworld city in a region that holds no capital yet (ruling on #85). A default world has four continents, at least three with a city, so every nation gets one. A faction added without a nation never starts on Faery, Hades or the Cloudlands.
- MESSAGE and POST take counted or END-terminated text blocks, read when the order loads, so the text never runs as orders. MESSAGE reaches nobles, players, and locations, where the factions whose report shows the location read it (ruling on #86). GET and TAKE take from a unit, as `c1.c:v_get` does. GO, ENTER, EXIT, STONE, MALLORN, OPIUM and YEW parse as MOVE and COLLECT. TELL and XYZZY stay unknown.
- A noble that changes faction drops its old faction's orders, and both factions are told. If either faction has no nation, neither pays nor receives Noble Points.
- FORM requires the former to be directly in a city at both the start and the finish ([#87](https://github.com/mdhender/rhorri/issues/87)). Failure preserves the Noble Point and reserved ID.
- WAIT, MESSAGE and POST priorities differ from `glob.c` and are left to [#73](https://github.com/mdhender/rhorri/issues/73).

## Phase 9: Movement, permissions and turn scheduling

1. [#69: ATTACK and MOVE](https://github.com/mdhender/rhorri/issues/69). Support directional targets, `ATTACK OUT`, alternate destinations, travel and seizure flags (`move.c:v_move_attack`). Include the [#52 artifact-tie check](https://github.com/mdhender/rhorri/issues/52) before committing an attack.
2. [#70: ACCEPT](https://github.com/mdhender/rhorri/issues/70). Apply `c1.c:will_accept` consistently to `GIVE` and teleportation. Check limits, expiry, garrison restrictions and refusal without losing items.
3. [#71: Fees and borders](https://github.com/mdhender/rhorri/issues/71). Connect `FEE`, `MAXPAY` and monthly tariffs to movement and smuggling. Extend `BORDER` to eligible sublocations so NPC orders can secure strongholds and lairs.
4. [#72: Ferries](https://github.com/mdhender/rhorri/issues/72). Implement `FERRY`, `UNLOAD`, fares, capacity and `WAIT FERRY`. Decide boarding syntax separately: `r.texi` documents `BOARD`, but `glob.c` disables it.
5. [#73: Scheduling review](https://github.com/mdhender/rhorri/issues/73). Reconcile the 34 priority differences with `glob.c`, `input.c` and the rules before changing them. Check player-level `BANNER` and `STOP`, GM-only `EMOTE`, and the order of production, taxes, maintenance and loyalty decay.
6. [#74: Ranks and hazards](https://github.com/mdhender/rhorri/issues/74). Recalculate noble ranks from ownership. Check ocean flight exhaustion, inn calamities, weekly Hades corruption and periodic noncreator curse erosion against `garr.c`, `move.c` and `day.c`.

**Exit check:** use competing orders where priority changes the result. Verify denied and successful entry, transfer and payment exactly once, and restart across a month boundary.

## Phase 10: Skills, artifacts and deferred mechanics

1. [#75: Widen Entrance [1494]](https://github.com/mdhender/rhorri/issues/75). Enforce `EntranceSize` during entry and implement widening. Compare the five-day `use.c` entry with the one-week rule and catalog data. Test just below, at and above capacity.
2. [#76: Passive skills and practice](https://github.com/mdhender/rhorri/issues/76). Verify Avoid Illness [3481], Improved Recovery [3482], Acute Senses [3487] and Improved Explore [3488] at their points of use. Reconcile `USE` 1107 and 1990 with `PRACTICE`. Keep obsolete 1104/1105 uses and old religion IDs 2001–2009 out of dispatch.
3. [#77: Monster attrition and mobs](https://github.com/mdhender/rhorri/issues/77). Complete `day.c:lose_monsters` without duplicating elf losses. Reconcile `u.c:v_reclaim` with body restoration and the NPC `DIE` workaround. Verify mob cleanup and cookie return.
4. Review the Pen Crown's yearly check and optional Sun Staff lifecycle (`day.c:do_pen_crown`, `do_staff`) against TAG settings and rules. Establish which behaviors apply before adding hooks.
5. Keep unresolved decisions separate: [#49 persuasion chance](https://github.com/mdhender/rhorri/issues/49), [#59 blessed soldier](https://github.com/mdhender/rhorri/issues/59) and [#61 city guards](https://github.com/mdhender/rhorri/issues/61). Record rulings and intentional differences in [#1](https://github.com/mdhender/rhorri/issues/1).

**Exit check:** compare trained and untrained units with the same seed. Verify effects, costs and experience across reloads, including cases where a skill should do nothing.

## Phase 11: Reports, knowledge and Olympia Times

1. [#78: Player and location reports](https://github.com/mdhender/rhorri/issues/78). Use `World.ItemName` and `World.SkillName`. Show effects, combat abilities, capacities, fees, markets, pending trades, garrisons, taxation and ships. Include storm reports for eligible Priests of Eres (`storm.c:storm_report`). Apply fog, mist and faction visibility to sightings.
2. [#79: Visions, maps and lore](https://github.com/mdhender/rhorri/issues/79). Share location and character rendering with `internal/skills/religion.go:emitVision` for [2434] and [3533]. Add ASCII maps and lore sheets (`map.c`, `lore.c`) without revealing undiscovered sites.
3. [#80: Olympia Times](https://github.com/mdhender/rhorri/issues/80). Handle `PRESS`, `RUMOR`/`RUMORS`, `TIMES`, attribution, anonymity and subscriptions. Decide which `FORMAT`, `NOTAB` and `SPLIT` preferences apply to local reports.

**Exit check:** review golden reports for two observers of the same location with different knowledge, including remote visions and a non-subscriber. Rendering must leave the world unchanged.

## Phase 12: Onboarding and GM administration

1. [#81: Faction lifecycle](https://github.com/mdhender/rhorri/issues/81). Expand `add-player` with nation-specific resources. Reconcile restoration (`internal/combat/death.go:pickRestoreCity`) with the starting cities from [#85](https://github.com/mdhender/rhorri/issues/85). Cover `QUIT`, `REALNAME` and `NATIONLIST`.
2. [#82: GM operations](https://github.com/mdhender/rhorri/issues/82). Provide GM `ARTIFACT` creation (`v_make_artifact`). Classify the 26 immediate names, three GM-only names and 12 ingestion directives as supported, replaced or retired. Include inspection, correction, resend, lore, player settings, inactivity and turn limits. A mail server and obsolete debug commands are outside the required CLI scope.

**Exit check:** onboard and retire factions through the CLI. Confirm ordinary orders cannot invoke GM operations and rejected changes leave saved data intact. This is the feature-complete alpha milestone.

## Phase 13: Multiplayer verification and release readiness

[#83: Sustained multiplayer play](https://github.com/mdhender/rhorri/issues/83). The audit ran seeds 2, 3 and 42 for 50 turns each without submitted player orders. All 150 world checks passed. Turn-two stores and reports matched after a turn-one restart. Repeat with active factions before hosting a game.

1. Run 50–100 turns on multiple fixed seeds through generation, onboarding, order ingestion, simulation and reports. Exercise synchronized travel, trade, faction growth, combat, magic and victory conditions.
2. Check `world.Check(w)` every turn. Compare uninterrupted runs with restarts during outstanding orders. Check per-player reports, visibility, ownership and economic outcomes, not just byte equality.
3. Record the seed, orders and first failing turn for each regression. Keep minimal reproductions. Reconcile remaining `// SIMPLIFIED:` markers with [#1](https://github.com/mdhender/rhorri/issues/1) and open issues, distinguishing completed work from outstanding decisions.

**Release check:** all local checks pass, active scenarios reproduce after restart, and every remaining exception has a documented disposition.

# Verification Strategy (Without Byte-for-Byte C Matching)

Since we are not comparing raw output against C goldens, confidence comes from four layers of local tests:

1. Unit tests per subsystem with fixed PCG seeds (including regression tests for every `// INTENT:` bug fix).
2. Determinism & save/reload tests: Running 2 turns in memory must produce byte-identical JSON store and reports to running 1 turn → saving → reloading → running turn 2.
3. Invariant tests: Run `world.Check(w)` after every simulated turn (no dangling EntityIDs, valid containment trees, non-negative inventories, consistent road/gate links).
4. Scenario golden tests: Curated multi-turn Go scenarios under testdata/ (movement, trading, building, combat, magic, religion) whose Go-native outputs are pinned and reviewed on intentional changes.

# Tools and Helpers

- **Scenario testing:** Use `internal/sim/simtest` with plain-text `begin/unit/end` order blocks. Revisit Starlark (`go.starlark.net`) only if Phase 12 needs a scriptable GM console.
