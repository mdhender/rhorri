# AGENTS.md

Guidance for AI agents and contributors working on **rhorri**.

## What this project is

rhorri is a Go command-line program that runs **Olympia: The Age of Gods (TAG)**, the play-by-mail strategy game by Rich Skrenta and Scott Turner.

We are not making a byte-for-byte copy of the C engine.
We are building the game Skrenta and Turner would have built if they had had Go and good coding agents: the same game, with the bugs fixed, the unfinished parts finished where their intent is clear, and code that is idiomatic, testable and deterministic.

- **Module:** `rhorri` (see `go.mod`)
- **Go:** the version in `go.mod`.
- **License:** MIT (see `LICENSE`).
  The original Olympia and TAG sources are in the public domain.
  Credit Skrenta and Turner in user-facing docs.
- **Issues:** https://github.com/mdhender/rhorri/issues

## Reference sources (read-only)

None of these are part of this repository.
Never edit them.

| What                     | Where | Use it for |
|--------------------------|-------|------------|
| Modernized TAG C engine  | `/Users/wraith/Software/playbymail/olympia-tag/` (`olympia/`, `lib/`) | The implementation. It builds, runs a golden turn, and behaves the same as the original. Read this first. |
| Original TAG tarball     | `/Users/wraith/JetBrains/skrenta/oly/archives/olympia-tag.tgz` (upstream https://www.pbm.com/oly/olympia-tag.tgz) | Checking original comments and code that the modernization might have changed. Extract it into a scratch directory, not into this repo. |
| TAG rules (Turner, 1998) | `/Users/wraith/Software/playbymail/olympia-tag/doc/r.texi` (HTML copy in `/Users/wraith/Software/mdhender/golympia/tag/html/`) | The main evidence of **intent**: what the game is meant to do. |
| Data templates           | `tag/new/` in the tarball (`skill`, `item`, `nation`, `system`, `defines`) | Starting data for skills, items and nations. |
| Known C bugs             | https://github.com/playbymail/olympia-tag/issues | Check here before you report a bug in the C as new. |

In an Amp orb, `.agents/setup` puts shallow clones of `playbymail/olympia-tag` and `playbymail/olympia-g3` under `~/legacy/`, already built (`build/debug/`).
Run a golden turn with `./run/olympia-<tag|g3>.sh`, then `./tests/olympia/golden_check.sh`.
TAG needs Linux build flags (see `.agents/setup`), and on Linux one file of its golden turn, `save/2/205`, lists the same entries in a different order from the macOS manifest.
The rules (`doc/r.texi`) are in the TAG clone; the original tarball is not.

When you port a behavior, read the C first, then the rules for the same feature, then compare them (see below).

## Implementation vs. intent

The source shows what was implemented, which was sometimes incomplete or wrong.
Comments, the rules, the `new/` data and other documents show what was intended, which sometimes points another way.

1. **They agree:** follow the implementation.
2. **The evidence clearly shows a different intent:** follow the intent without asking.
   Then:
   - mark the Go code with `// INTENT:` and the source of the evidence, e.g. `// INTENT: r.texi "Pillage" says ...; combat.c:pillage() does ...`;
   - cite the same source in the test that covers it;
   - add the divergence to the list on [issue #1](https://github.com/mdhender/rhorri/issues/1).
3. **The evidence is unclear:** do not guess.
   Open an issue asking the owner, give the evidence on each side, and assign it with `--assignee @me`.
   Leave that behavior out until it is answered (mark the gap `// SIMPLIFIED:` with the issue number) and work on something else.
4. **Simplifications and deferrals:** mark them `// SIMPLIFIED:` with a reason and add them to the list on issue #1.

A bug in the C (a crash, an off-by-one, a check that works only by accident) is a divergence too: fix it, mark it `// INTENT:`, add a regression test, and list it on issue #1.
Fix design bugs the same way when the intent is clear, and ask when it is not.

**Updating issue #1:** the list is in the issue body.
Read the current body, append your entries, and write it back (`gh issue view 1 --json body -q .body > …`, edit, `gh issue edit 1 --body-file …`).
Never overwrite entries you did not add.
Use one line per entry: the marker, the Go location, the source cited, and a short description.

## Design rules

### Idiomatic Go, not transliterated C

- No global mutable state.
  The C keeps the world in global arrays (`bx[]`) and globals.
  Put it in an explicit game or world value and pass it in.
- Use named Go types for entity ids, kinds and subkinds, and enums in place of magic ints.
  Return errors where the C would `assert` or `exit`.
  Use slices and maps in place of `ilist` and hand-rolled lists.
- Keep packages small and focused: commands under `cmd/rhorri/`, the engine under `internal/`.
- Use `github.com/peterbourgon/ff/v4` for the CLI and flags, not Cobra.

### Determinism

The same store, orders and seed must give byte-identical output every time.

- **Random numbers:** use `math/rand/v2` with a `rand.PCG` source.
  Never call the package-level `rand` functions.
  Pass a `*rand.Rand` (or a small interface around it) to the code that needs it.
  Save the generator state in the store (`PCG` implements `encoding.BinaryMarshaler`), so a save and reload continues the same stream.
- **Time:** game logic never calls `time.Now()`.
  The turn number and game date come from the store; any wall-clock time is injected.
- **Ordering:** never let output depend on map iteration order or goroutine scheduling.
  Sort keys before iterating to produce output.

### Data store: JSON flat files

- The store is a directory of JSON files read and written with the standard library.
  Do not write custom parsers or serializers for it.
- Output must be stable (fixed field order, sorted collections, indented) so that diffs of the store between turns are readable.
- Write each file to a temporary file in the same directory, then rename it, so a crash never leaves a half-written store.
- We do not read or write the original C flat-file format.

## Testing

```sh
gofmt -l .        # must print nothing
go vet ./...
go test ./...
```

- Every ported subsystem gets tests.
  Tests use fixed seeds and are deterministic.
  Never skip or loosen a test to make it pass.
- Tests for `// INTENT:` code cite the same evidence in a comment.
- Golden files live under `testdata/`.
  Never edit a golden file just to make a test pass.
  When a behavior changes on purpose, regenerate the golden file and review the diff in the same commit.
- **Tests run locally only.** There is no CI.
  Never add GitHub Actions or any other CI configuration (`.github/workflows/`, etc.).

## Working agreements

- **All commits go to `main`.**
  No branches, no worktrees and no pull requests.
- **Agents may commit and push to `main`** without asking when `gofmt -l .` prints nothing, `go vet ./...` and `go test ./...` pass, and the version follows the rules below.
  Run every test locally before each commit; nothing else will run them.
  If any check fails, fix it or stop and report; never commit or push a failing tree.
- Keep commits small and focused.
- In commits and comments, cite the C file and function when behavior is not obvious.
- **Keep closing keywords away from issue references.**
  In commit messages, issue comments and issue bodies, never put "fix", "fixed", "fixes", "close", "closes", "closed", "resolve", "resolves" or "resolved" next to an issue reference unless that commit should close the issue.
  GitHub reads "not fixed: playbymail/olympia-tag#38" as a closing keyword, and that works across repositories: it would close a C bug in another project.
  - Use `Refs #N` for references, and keep closing keywords for `Closes #N` lines only.
  - For a C bug the port copies on purpose, write something like "C bug copied as-is (see playbymail/olympia-tag#38)".
  - Before committing, check the message for these words near a `#`.
- Create issues with `--assignee @me`.
- For repeated or multi-step work, build a tool rather than running ad-hoc shell commands.
  See [TOOLING.md](TOOLING.md).
- Guard every `rm` of a path built from a variable with `${VAR:?}`.

## Versioning

The version is in `version.go` and follows [Semantic Versioning](https://semver.org/) via `github.com/maloquacious/semver`.

- **Every commit that changes anything other than documentation bumps the version** in that same commit.
  This covers Go code, `go.mod`/`go.sum`, test data and tools.
- **Documentation-only commits** (Markdown files, or comment-only changes) do not need a bump, but may have one.
- While the major version is `0`:
  - bump **minor** (and reset patch to `0`) for a change that breaks compatibility: the JSON store format, order syntax, report format, or CLI commands and flags;
  - bump **patch** for anything else: bug fixes, new features that break nothing, refactors, tests.
- Never change the major version or the `alpha` pre-release marker; only the owner does that.
- Bump once per commit, not once per change inside it.
