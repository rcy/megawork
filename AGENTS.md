# AGENTS.md

Megawork is a single-process Go TUI (bubbletea) for timeboxed work sessions modelled on the Ultraworking Work Cycles template: a session is prepared once, then repeats plan → 30m work → review → 10m break until the user ends it and completes a debrief. State is persisted as an event stream via the owner's `github.com/rcy/evoke` event-sourcing library so sessions auto-resume.

## Commands

- Build: `go build -o megawork .`
- Run: `go run .` (flags: `-work 30m`, `-break 10m`, `-datadir ~/.megawork`)
- Test: `go test ./...`
- Vet/format: `go vet ./...`, `gofmt -l .`
- Nix shell with Go + gopls: `nix-shell shell.nix`

## Layout

- `main.go` — flag parsing, opens `app`, runs bubbletea program with alt screen.
- `internal/session/` — domain. `events.go` (events, commands, sheet-shaped field structs), `session.go` (aggregate: command validation → events), `state.go` (projection: `Apply`, `Replay`, time-based `StatusAt`), tests.
- `internal/app/` — `Open(datadir, work, breakDur)`: opens evoke `NewFileStore(<datadir>/events.db)`, registers event types, wires `AggregateHandler` into `CommandBus`, resumes latest in-progress session or creates a new UUID. `Send` dispatches a command and reloads the projection.
- `internal/tui/` — bubbletea `Model` (screens keyed off `session.Phase`), `form.go` (generic field form), `style.go` (lipgloss styles), tests.
- `internal/bell/` — macOS `afplay` sound playback (silently fails elsewhere).

## Domain flow & time semantics

Phases: `prepare → plan → work → review → (break → plan → work → review)...`; the break is the *beginning* of the upcoming cycle (rest before planning it), so `StatusAt` reports `Cycle = n+1` during the break that precedes cycle n+1, and the next cycle's plan form is shown during that break. `e` during work/break edits the current cycle's plan; `E` edits the session plan; `x` ends the phase; `X` ends the session. Ending the session → `debrief → done`.

- Events: `SessionPrepared` (stores Prepare fields + WorkDuration/BreakDuration), `PrepareEdited` (replaces Prepare fields; does not move timers), `PhaseEnded` (ends the running work or break phase early; stored as `WorkEndedAt`/`BreakEndedAt`), `CyclePlanned` (1-based `Cycle`, Plan), `NotesEdited` (replaces the session-level scratch `State.Notes`; empty text clears it). The legacy `NoteRecorded`/`RecordNote` types remain registered for old event streams but are no longer emitted, `ReviewRecorded` (Review), `SessionEnded`, `DebriefRecorded`.
- **No events are emitted on timer expiry**: phase/cycle is derived entirely in `State.StatusAt(now)` from the last event's timestamp plus wall-clock durations. Work ends at `workStart + WorkDuration` where `workStart` is `PlannedAt`, or the previous cycle's `ReviewedAt + BreakDuration` if the cycle was planned during that break. Review then waits for user input; the break starts at `ReviewedAt`, lasts `BreakDuration`, and is reported as `Cycle = n+1` (the upcoming cycle it precedes). Planning cycle n+1 is allowed once cycle n is reviewed (including during the break); if not planned by the time the break ends, the session waits in `plan` (still `Cycle = n+1`).
- Timers keep running while the app is closed. On resume a work phase may instantly be in `review`, a planned cycle may still be in `break`, or an unplanned cycle may be waiting in `plan`.
- Aggregate validation (don't bypass it): prepare requires Goal; edit prepare requires prepared/unended session and non-empty Goal; end phase requires prepared/unended session and a currently running work or break phase matching `status.Cycle` (for work the event records that cycle; for break it records `Cycle-1`, the reviewed cycle whose `BreakEndedAt` is set); plan requires prepared/unended session, sequential cycle number, previous cycle reviewed, non-empty Target, Energy/Morale 0-10; notes requires prepared/unended session (text may be empty to clear); review requires a planned unreviewed cycle; debrief requires session ended; commands must carry the aggregate's UUID.
- `StatusAt` has a value receiver (callers use it on copied states); `Apply`/`Replay` tolerate only these event types.

## Persistence gotchas (evoke)

- Events are typed by `evoke.TypeName` (struct name) and JSON-marshaled; every event type must be registered with `evoke.RegisterEvent(fs, ...)` before reading or `LoadStream` fails with "event not registered". Add registration in `app.Open` when adding a new event type.
- Commands are keyed by type name in the `CommandBus`; register value types in `app.Open` (not pointers).
- `evoke.FileStore` only exposes aggregate lookup via `DebugEvents()` (not on the `EventStore` interface); `app.Open` type-asserts for it and treats the last event's `AggregateID` as the active session. If that session is debriefed, a new UUID session starts.
- Store path is `<datadir>/events.db` (default `~/.megawork`), SQLite + WAL.

## TUI conventions & gotchas

- `Model.Update` on `tickMsg` must return both `refresh(...)` and `tick()` (1s `tea.Tick`); forgetting to reschedule freezes the countdown.
- `refresh` only rebuilds the form when phase or cycle changes (except it preserves the plan form when a break ends mid-planning), and rings the bell (goroutine `bell.Play("Frog")`) only on automatic transitions, not on form submission.
- During a break, the plan form for the next cycle is shown until submitted; afterwards the break timer screen shows with `q`/`e`. Forms: `tab` and `shift+tab` move focus (arrows scroll the feed), `enter` advances and submits on the last field, bool fields toggle with space/y/n/arrows, `ctrl+c` quits. Submission errors go to `form.errMsg`; domain validation errors surface there too.
- In work/break timer screens `q` quits (state persists; relaunch resumes), `x` opens an `END PHASE?` confirmation (`y`/`enter` sends `EndPhase`, ending work early into review or break early into the next phase; `n`/`esc` cancels), `X` opens an `END SESSION?` confirmation (`y`/`enter` sends `EndSession`, `n`/`esc` cancels), `e` opens the edit-plan form for the current cycle (`enter` on last field saves via `EditPlan`, `esc` cancels) and `E` opens the edit-session form prefilled from `state.Prepare` (`enter` on last field saves via `EditPrepare`, `esc` cancels), and `n` opens the note form (`enter` saves via `RecordNote`, `esc` cancels). In forms only `ctrl+c` quits so `q`/`n`/`e`/`E` can be typed. Notes are the session's existing `Prepare.Notes` field, rendered in the sticky session header (multi-line). `n` opens a multi-line `textarea` prefilled with `Prepare.Notes`; `ctrl+s` saves via `EditNotes` (empty text clears it), `esc` cancels.
- `Model.View` is a chat-style feed: a sticky header (session goal, separator) over a scrollable body of numbered cycles in reverse order (newest/upcoming at the top, the current work/break countdown as a standalone bar (`WORK 23m [bar]` / `BREAK 3m [bar]`) at the top, then only the focused cycle (the one being worked/reviewed, or `CYCLE N - NEXT` during break); past cycles stay off screen. Cycles are headed `CYCLE N - WORK` / `CYCLE N - BREAK` / `CYCLE N - REVIEW` / `CYCLE N - PLANNED` / `CYCLE N - DONE`, followed by PLAN/NOTE/REVIEW messages; consecutive cycles are separated by a divider; past cycles are grayed out (`faintStyle`) while the active cycle keeps its accent); the active form/note/edit/confirmation input (`inputView`) is pinned below the feed, and the key-hint/notice footer (`footerView`) is pinned at the very bottom; neither scrolls. Work phases use amber accented phase lines (`workPhaseStyle`), break uses green (`breakPhaseStyle`); the remaining-time progress bar lives in the current cycle headline in the scroll feed, not the sticky header. Body text is wrapped to terminal width; `View` prepares room for the header and pinned footer, slices body lines to the remaining height with `m.scroll` as the top offset (default top; `up`/`ctrl+p` scroll up, `down`/`ctrl+n` scroll down; `refresh` resets it to 0 on phase/cycle change).
- After all fields are edited, `Model.submit` sends the command via `app.Send` and calls `refresh(at, false)`.
- Key bindings and prompts are duplicated in `View()` help lines; keep them in sync with `Update`.
- `internal/tui/osc.go` emits herdr program status via OSC 7501 (`working` during work/timer phases, `blocked` when a form awaits input, `done` when complete, `clear` on quit) plus an OSC 0 terminal title (`24m work`, `9m break`, `review`, ...). Herdr's shipped sidebar shows the terminal title (for unnamed tabs), not the 7501 `msg` field, so both the rounded-up minutes-left `msg` (base64) and title are emitted. `Model.reportStatus` is called from `Init`/`refresh` and only writes when status/message or title changes; keep `statusSnapshot`/`refresh` in sync when adding phases.
- `go.mod` currently targets Go 1.24.2 (bubbletea/evoke requirement); local toolchain auto-upgrades if needed.
