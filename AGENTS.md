# AGENTS.md

Megawork is a small Go (1.22) CLI for timeboxed work sessions (pomodoro-style cycles). It stores each session as a JSON file and drives an interactive loop that prompts for prepare/plan/review/debrief text while a timer runs.

## Commands

- Build: `go build -o megawork .` (or `go run . <subcommand>`)
- Run subcommands: `go run . init [-d 3h50m]`, `go run . start`, `go run . show`, `go run . loop`, `go run . soundcheck`
- Tests: none exist in the repo (no `_test.go` files); there is no Makefile or CI config.
- Nix shell with Go + gopls: `nix-shell shell.nix`

## Layout

- `main.go` → `cmd.Execute()`
- `cmd/` — Cobra subcommands (`root.go`, `init.go`, `start.go`, `show.go`, `loop.go`, `soundcheck.go`). Each registers itself in `init()` via `rootCmd.AddCommand`.
- `cycles/` — session/period model, JSON persistence, schedule computation, time/state logic. This is the core domain package.
- `internal/ui/` — interactive loop (`ui.Loop`) that prompts via stdin and ticks every second.
- `internal/bell/` — sound playback.

(Note: `bell/bell.go` at repo root is a stale tracked copy; active code is `internal/bell/bell.go`.)

## Data & Config

- Session files live in `<datadir>/sessions/`, where `datadir` is a persistent flag on `rootCmd` defaulting to `/tmp/megawork`. It is read through viper (`viper.GetString("datadir")`), not the flag directly.
- Viper config file is `$HOME/.megawork.yaml` (or `--config`).
- `LoadSession()` opens the **last** file from `os.ReadDir(sessionDir())` — i.e. newest by filename because `NewSession` names files `YYYYMMDDHHMMSS.json`. It prints `Loaded: <path>` to stderr.
- `Session`/`Period` have no JSON tags, so serialized keys are PascalCase (`CreatedAt`, `StartedAt`, `Periods`, `Kind`, ...). `Session.filename` is unexported and thus not persisted; it is re-derived on load and required by `Save()`.

## Architecture / Flow

1. `init` calls `cycles.NewSession(dur)` which builds the schedule: 30m `work`, then repeating 10m `break` + 30m `work` while remaining ≥ 40m. Leftover < 40m is discarded. Minimum flag duration is 1m, but the constructor subtracts 30m unconditionally.
2. `start` calls `session.Start(now)`: sets `StartedAt`, runs `computeSchedule()` which back-fills each `Period.StartedAt` sequentially from session start, and saves.
3. `show` prints periods with markers: `>>>` current, `[X]` past, blank future.
4. `loop` loads the session and enters `ui.Loop()`, which polls `State()` every second. State transitions (`ready`→`cycling`→`completed`) trigger `bell.Play` in a goroutine.
   - The loop collects `Prepare` (once), `Review` on the last work period, `Plan` on the next/current work period, and `Debrief` at completion, saving after each prompt.
   - Status messages (`state:...`, lastWorkCycle, etc.) are printed to stdout alongside prompts.

## Gotchas

- Current period is derived purely from wall-clock elapsed time since `Session.StartedAt` by summing period durations in `currentPeriodIndex()`; it does not check per-period `StartedAt`.
- `State()` returns `completed` once `StartedAt + total Duration` has passed, even before `show`/`loop` are ever run.
- `bell.Play` shells out to macOS-only `afplay /System/Library/Sounds/<name>.aiff`; `loop` uses `"Frog"`, `soundcheck` uses `"Hero"`. It will fail on non-macOS.
- `readline()` creates a new `bufio.Reader` per prompt and treats EOF as empty input; piped input may behave oddly across successive prompts.
- `internal/ui.sessionUI` embeds `cycles.Session` by value (via `New(s cycles.Session)`), so mutations go through the embedded copy and `Save()` persists it.
- `Period.start()` is unused by the main flow (schedule filling happens in `computeSchedule`).
- `Accessors PreviousPeriod`/`NextPeriod` index directly without bounds checks; `LastWorkPeriod`/`NextOrCurrentWorkPeriod` rely on `Period.Index` matching slice position.
- No locking or atomic writes: `Save()` truncates and rewrites the JSON file in place. A crash mid-write corrupts the session.
- Root contains editor backup artifacts (`main.go~`, `main.go.orig*`, `session.json~`, `shell.nix~`) and a stray `session.json`; ignore them.

## Conventions

- Errors returned by Cobra `RunE` commands propagate; `show` uses `log.Fatal`/stderr messages instead. Sentinel errors: `cycles.ErrNoSessions`, `cycles.ErrPeriodAlreadyStarted`.
- Comments are minimal and sometimes stale (large commented-out blocks for state/period kinds exist in `cycles/cycles.go` and `cmd/show.go`); don't rely on commented code as current behavior.
- Code style follows standard `gofmt`.
