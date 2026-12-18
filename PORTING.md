# Porting from C to Go

Here is a high-level plan for porting Olympia: The Age of Gods (TAG) (~80K lines of C across 63 engine files plus mapgen/island) into rhorri.

Because we are not matching C output byte-for-byte, we can design clean Go domain models, JSON persistence, and structured event logging from day one—while still preserving TAG's rules, mechanics, and determinism.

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
4. Phase 7 verification & Phase 8 review: multi-turn NPC determinism and save/reload byte-identity tests with `world.Check(w)` clean after every turn, plus a review of Phase 8. The Phase 6 scenario (`internal/skills/phase6_scenario_test.go`) seeds lair monsters and Faery elven hunts, so once they get NPC orders, extend it to check their actions rather than letting them silently change its per-feature results.

## Phase 8 — Full Reporting, Administration & Polish

1. Complete turn reports (report.c, display.c, summary.c): resolve inventory/skill names via `World.ItemName`/`World.SkillName`, add Market Report, Pending Trades, Garrison Report (`garr.c:garrison_summary`), Ship Report, and Storm Report (`storm.c:storm_report` for Priests of Eres) sections, conceal character sightings in foggy/misty provinces (`doc/r.texi` "Summon fog"), add full `show_loc` vision reports (`internal/skills/religion.go`), plus ASCII maps (map.c) and lore sheets (lore.c).
2. Olympia Times (times.c).
3. Full player onboarding (add.c, expanding the minimal `add-player` added in Phase 4) and GM utilities (gm.c, including the GM immediate `ARTIFACT` command `v_make_artifact`).
4. Deferred work review: audit all remaining `// SIMPLIFIED:` markers, issue #1, and open follow-up issues (e.g. #49, #52) to check whether any deferred work remains to be completed.

# Verification Strategy (Without Byte-for-Byte C Matching)

Since we are not comparing raw output against C goldens, confidence comes from four layers of local tests:

1. Unit tests per subsystem with fixed PCG seeds (including regression tests for every `// INTENT:` bug fix).
2. Determinism & save/reload tests: Running 2 turns in memory must produce byte-identical JSON store and reports to running 1 turn → saving → reloading → running turn 2.
3. Invariant tests: Running check.c after every simulated turn (no dangling EntityIDs, valid containment trees, non-negative inventories, consistent road/gate links).
4. Scenario golden tests: Curated multi-turn Go scenarios under testdata/ (movement, trading, building, combat, magic, religion) whose Go-native outputs are pinned and reviewed on intentional changes.

# Tools and Helpers

- **Scenario testing (Phases 4–7):** Use a small typed Go fluent scenario builder paired with plain-text `begin/unit/end` order blocks rather than embedding a scripting interpreter. Revisit Starlark (`go.starlark.net`) only if a scriptable GM/immediate-mode console is desired in Phase 8.


