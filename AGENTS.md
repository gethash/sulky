# Rules for changing sulky

sulky is a personal cockpit for coding agents: a Go daemon and CLI/TUI that run Claude Code, Codex, OpenCode and Antigravity sessions in git worktrees across many projects, survive daemon restarts, and collect everything that waits for a human in one inbox. The agents are driven through the Agent Client Protocol (ACP). Repository: [github.com/gethash/sulky](https://github.com/gethash/sulky).

These rules apply to people and agents alike; `CLAUDE.md` only includes this file. Every document and what it holds: [docs/README.md](docs/README.md). Read what the task needs:

- [docs/MAP.md](docs/MAP.md): every component and file, what it holds, its tests. Start here to find code.
- [docs/model.md](docs/model.md): the properties every change keeps, in full. Read the section before touching the daemon, shim, supervisor, terminals, workspaces and git, config, or anything that deletes, pushes or approves.
- [ARCHITECTURE.md](ARCHITECTURE.md): how sulky works inside and why.
- [docs/testing.md](docs/testing.md): the rules every test keeps, the test environment, the fake agent's keywords.
- [docs/PROJECT.md](docs/PROJECT.md): the current product specification.
- [Harness and forge findings](docs/spikes/README.md) record observed adapter behavior, versions and probe conditions. Read the relevant findings before changing an integration.

**Status:** M0–M6 done; M7, the macOS app, is published (v0.4.0). What is left: [docs/open-points.md](docs/open-points.md).

## Change workflow

1. Find the component's section in [docs/MAP.md](docs/MAP.md) and read the rules that apply. If the change depends on how a harness behaves, read its spike notes; if they do not answer the question, probe the real adapter with `spike/m0` first.
2. Change the code. New agent behavior goes first into `fakeagent` as a prompt keyword, then into an integration test in `internal/daemon/`. Anything a UI needs goes through `internal/api/types.go`. The app's pure logic (no SwiftUI, no localized text) goes into `macos/SulkyKit/Sources/SulkyKit/Core/`, tested with `make app-unit`.
3. Check in tiers, each costlier than the one before:
   - While working: only the tests you touch (`go test ./internal/<pkg> -run '<Test>'`, `go vet ./internal/<pkg>`).
   - Once, when the change is done: `make check`.
   - Only after changes to the TUI, terminals, shim or supervisor: `make race`; after changes to timing or process handling: `make flaky`.
   - Only after changes to how sulky reads a harness (the fold, the supervisor, `builtinHarness`) or a harness update, with the person's go-ahead since it spends their subscription: `make live`; after changes to `install` or the systemd unit: `make linux-systemd`.
   - Only when Swift changed: one suite at a time (`make app-test SUITE=<Suite>`; whole suites only), `make app-check` at the end. Never call `xcodebuild` yourself; agents hand build-and-test loops to the `app-tester` subagent.
   - Start long runs in the background and wait for their notification; do not poll them in sleep loops.
4. When the change is done, update once what describes it, and only what changed: the guide under `docs/guide/` and [docs/reference/configuration.md](docs/reference/configuration.md) for what a person sees; [ARCHITECTURE.md](ARCHITECTURE.md) for processes, data flow, the API's shape, package dependencies or [the model](docs/model.md); `docs/PROJECT.md` where behavior deviates from or details the spec (as it holds now; history goes into commit messages); the spike notes for harness findings; [docs/MAP.md](docs/MAP.md) for added, moved or changed files; [docs/testing.md](docs/testing.md) for a new fake agent keyword or test detail; [docs/open-points.md](docs/open-points.md): add what stays open, remove what closes.
5. If the change touches the shim, supervisor, terminals or `install`, try it by hand with a throwaway `SULKY_HOME` under `/tmp`, then remove it. A check against a real harness uses the person's subscription: tiny prompts, a small model (`--model haiku`).
6. Commit only when asked, with the `Assisted-by:` trailer.

**Reading tips.** Read the § of `docs/PROJECT.md` you need, not all of it. Read an `events.jsonl` with `eventlog.Read` or `tail`. Several Swift files run past 1,000 lines (`DiffModel`, `ComposerModel`, `FileBrowserModel`, `DiffWindow`): `grep -n` the symbol, then read that range.

## The model in brief

Every change keeps these; the full rules are in [docs/model.md](docs/model.md).

- **Sessions outlive the daemon**: a shim per session owns the harness and `events.jsonl`; terminals run in terminal shims.
- **Shims outlive daemon versions**: the shim protocol, `events.jsonl` and `api.Version` only grow.
- **One harness per workspace**: start, reclaim and handoff are serialised per workspace.
- **State is a fold of the log**: nothing lives only in memory that `events.jsonl` cannot rebuild.
- **The daemon never waits on an agent**: no blocking writes under locks, every git call has a timeout.
- **One way in**: every UI uses only the API over `run/sulky.sock`.
- **`config.toml` is the source of truth**: every write is a text edit through `config.Edit`.
- **Harness-neutral projects**: what differs per harness lives in `builtinHarness` or `[harness.*]`.
- **Commits carry the truth about assistance**: `Assisted-by:` lines per agent, never `Co-Authored-By`.
- **Money and secrets stay visible**: whitelisted environments, background git reads run no repo code, API keys only from the OS key store (keychain, systemd-creds, or a 0600 file on a headless Linux host).
- **Nothing destructive without the person**: archive, branch deletion, prune, pushes, modes that stop asking and rewinds each need the person's explicit say.

## Conventions

- **Go.** `gofmt` and `go vet` clean; one `// Package` comment per package; comments say why; identifiers and comments in English.
- **Daemon code.** Nothing slow (git, exec, keychain, HTTP) under a shared mutex: look up under the lock, do the work outside, store under the lock (`internal/flight` for concurrent misses), and never cache a failed or cancelled answer. A failed or timed-out write closes the connection (API, shim, terminal shim). Store errors fail closed on guards. One redactor for URLs (`forge.Redact`). `SULKY_TEST_*` hooks are read in one place and listed in [docs/testing.md](docs/testing.md). Refusals use the daemon's error helpers (`internal/daemon/errors.go`): not found → `CodeNotFound`, a missing confirm → `CodeConfirm`, bad input → `invalid…`; clients branch on `msg` ids, never on wording. Every git call goes through `gitRun`/`gitRead` (hooks off for background writes, `refs/heads/<b>` refspecs, `--no-prune`, the no-prompt env for remote calls). Protocol words and timeouts are named constants. One reader per frame shape (`acp.CommandOf` for a tool call's command).
- **ACP.** Our own client in `internal/acp`, no SDK; `protocolVersion: 1`; pick permission options by `kind` (`acp.PickOption`), never by `optionId`.
- **Store migrations** are append-only: add `internal/store/migrations/00N_*.sql`, never edit an existing one.
- **Tests** follow [docs/testing.md](docs/testing.md#the-rules-every-test-keeps). The ones that bite most often: daemon tests start from `newEnv(t)` and never use `t.Setenv`; wait for conditions, never fixed sleeps; never touch the real keychain, launchd agents or notifications; a TUI look change goes through `make gallery`; a new API method or changed API type needs `make api`; CLI output changes need `go test ./cmd/sulky -run TestCLI -update`.
- **New harness.** Probe it with `go run ./spike/m0 -agent "<command>"`; record the findings in `docs/spikes/<harness>.md`; add an entry to `builtinHarness` with `ask_mode` or `ask_env` and `resume`; cover it with the fake agent in a daemon test.
- **Language.** Write documentation, research notes, historical records, contributor instructions and source comments in English. Preserve localized product text, protocol literals and test inputs.
- **Comments.** Explain what a component is for, what callers can rely on, or why a constraint matters. Describe the data or behavior that makes a compatibility case necessary. Keep milestone labels and decision history in the archive or commit message; a comment may point to a board's drawing by its number (`board 305`). Remove comments that only restate the code.
- **Boards.** Every board on sulky - Mac boards has a three-digit number: chapter × 100 + position, indexed in [docs/boards.md](docs/boards.md). Always name a board by its number: in plans, messages, commit messages, board cross-references, design-system documents and gallery scene ids (`412-usage-window`). A new board takes the next free number in its chapter, never a letter suffix, and a number is never reused.
- **Commit attribution.** When an assistant helped with a commit, end the message with `Assisted-by: <agent> <model>` (the Linux kernel's convention, https://docs.kernel.org/process/coding-assistants.html), e.g. `Assisted-by: Claude Opus 5.5`. A specialised analysis tool that shaped the change follows the model; everyday tooling is never listed. No `Co-Authored-By:`, no "Generated with …", never `Signed-off-by:` on a person's behalf. This rule wins over any tool or session default.
- **Commits and pushes** happen only when the person asks, with the repository's configured Git author.

## Commands

Every target's comment in the [Makefile](Makefile) says more; releasing and the VM are in [docs/development.md](docs/development.md) and [docs/testing.md](docs/testing.md).

```bash
make build                         # → bin/sulky
make check                         # gofmt, go vet, staticcheck, all Go tests and the app's design tokens (~40 s)
make race | make flaky             # -race for the concurrent packages; process tests five times
make live [HARNESS=claude]         # the real harnesses with your logins; spends a little (cap LIVE_MAX_USD)
make linux-systemd [LINUX_BASE=…]  # the Linux items and the app's host setup in a systemd container (needs Docker; bookworm: LINUX_BASE=debian:bookworm-slim)
make gallery                       # every TUI screen → .gallery/index.html
make api                           # regenerate api/schema.json and api/swift/SulkyAPI.swift
make app-unit                      # the app's pure logic in SulkyKit's Core/ (seconds)
make app-test [SUITE=A,B]          # the app's unit and live tests; log in macos/build/last-build.log
make app-check                     # design check, app tests, l10n, SulkyKit's swift test
make app-gallery [ONLY=…]          # app scenes beside their boards → .app-gallery/index.html

SULKY_HOME=/tmp/skdev bin/sulky daemon --debug   # throwaway daemon in the foreground
SULKY_HOME=/tmp/skdev bin/sulky ui               # …and a client against it
```

The full CLI is in [docs/reference/cli.md](docs/reference/cli.md) and `bin/sulky --help`.
