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

Phases: `prepare → plan → work → (break with review/planning) → plan/work...`; the break starts the moment work ends (even before the review is recorded) and is reported as `Cycle = n+1` (the upcoming cycle it precedes). During the break the review form for cycle n is shown first; once reviewed the app asks whether to start another cycle before showing the next plan form. `e` during work/break edits the current cycle's plan; `E` edits the session plan; `x` ends the phase; `X` ends the session. Ending the session → `debrief → done`.

- Events: `SessionPrepared` (stores Prepare fields incl. `Cycles` quota + WorkDuration/BreakDuration), `PrepareEdited` (replaces Prepare fields; does not move timers), `PhaseEnded` (ends the running work or break phase early; stored as `WorkEndedAt`/`BreakEndedAt`), `CyclePlanned` (1-based `Cycle`, Plan), `NotesEdited` (replaces the session-level scratch `State.Notes`; empty text clears it). The legacy `NoteRecorded`/`RecordNote` types remain registered for old event streams but are no longer emitted, `ReviewRecorded` (Review), `SessionEnded`, `DebriefRecorded`.
- **No events are emitted on timer expiry**: phase/cycle is derived entirely in `State.StatusAt(now)` from the last event's timestamp plus wall-clock durations. Work ends at `workStart + WorkDuration`: cycle 1 starts at `PlannedAt`, every later cycle starts at the previous cycle's break end even if its plan was saved after the break ended (no unaccounted gaps between clocks). The break starts at work end (`workEnd + BreakDuration`, capped by `BreakEndedAt`), not at `ReviewedAt`. Review is still required before planning; if break ends before review is recorded the session waits in `review`. Planning cycle n+1 is allowed once cycle n is reviewed; if not planned by the time the break ends the session waits in `plan` (`Cycle = n+1`).
- Timers keep running while the app is closed. On resume a work phase may have rolled into its break/review, a planned cycle may still be in `break`, or an unplanned cycle may be waiting in `plan`/`review`.
- Aggregate validation (don't bypass it): prepare asks Goal, Work time, Break time (Go durations like 30m or bare minutes; stored as WorkDuration/BreakDuration), then Number of cycles (>=1); (UI asks "Number of cycles?"; new sessions prefill the number of cycles completed (reviewed) in the previous session, or 6 if none); edit prepare requires prepared/unended session and non-empty Goal; end phase requires prepared/unended session and a currently running work or break phase matching `status.Cycle` (for work the event records that cycle; for break it records `Cycle-1`, the reviewed cycle whose `BreakEndedAt` is set); plan requires prepared/unended session, sequential cycle number, previous cycle reviewed, non-empty Target (Plan also has optional Notes); notes requires prepared/unended session (text may be empty to clear); review requires a planned unreviewed cycle (auto-recorded by the TUI when work ends); debrief requires session ended; commands must carry the aggregate's UUID.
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
- In work/break timer screens `q` quits (state persists; relaunch resumes), `x` opens an `END PHASE?` confirmation (`y`/`enter` sends `EndPhase`, ending work early into review or break early into the next phase; `n`/`esc` cancels), `X` opens an `END SESSION?` confirmation (`y`/`enter` sends `EndSession`, `n`/`esc` cancels), `e` opens the edit-plan form for the current cycle (`enter` on last field saves via `EditPlan`, `esc` cancels) and `E` opens the edit-session form prefilled from `state.Prepare` (`enter` on last field saves via `EditPrepare`, `esc` cancels), and `n` opens the note form (`enter` saves via `RecordNote`, `esc` cancels). In forms only `ctrl+c` quits so `q`/`n`/`e`/`E` can be typed. Cycle notes live in `Plan.Notes` and render as `notes: ...` directly under each cycle headline (muted for past/upcoming, color for active). `n` opens a multi-line `textarea` prefilled with the current cycle's `Plan.Notes`; `ctrl+s` saves via `EditPlan` (empty clears it), `esc` cancels. Session setup still has `Prepare.Notes` (edited via `EditNotes`) but it is not shown in the session header.
- `Model.View` is a chat-style screen: a sticky header (session number/goal, setup fields incl. `notes:`, the debrief `done:` text on the done screen, separator), a body listing cycles in ascending order (ending with a dynamic `finish:` time derived from `State.EstimatedFinish`, using the quota and any shortened work/break timestamps) (`CYCLE N: done`, `CYCLE N: planned`, `CYCLE N: working 10m [bar]` amber, `CYCLE N: review`; green `BREAK: 5m [bar]` row inserted before the upcoming cycle during break), each cycle shows its `Plan.Notes` text directly under the cycle header line (no label prefix, one line per note line) (active in color, past/upcoming muted); active review cycles also show `target:`, and the debrief at the top on done. The active plan prompt (`CYCLE N: [plan] <input>`) and notes editor render inline inside the upcoming/current cycle block; other active forms/notes editor/confirmation (`inputView`) are pinned below the body and the key-hint/notice footer (`footerView`) at the very bottom; neither scrolls. `View` wraps to terminal width, truncates the body to the remaining height, and returns no trailing newline (a trailing newline makes bubbletea drop the top header line). Work uses `workPhaseStyle` (amber), break `breakPhaseStyle` (green).
- After all fields are edited, `Model.submit` sends the command via `app.Send` and calls `refresh(at, false)`.
- Key bindings and prompts are duplicated in `View()` help lines; keep them in sync with `Update`.
- `internal/tui/osc.go` emits herdr program status via OSC 7501 (`working` during work/timer phases, `blocked` when a form awaits input, `done` when complete, `clear` on quit) plus an OSC 0 terminal title (`24m work`, `9m break`, `review`, ...). Herdr's shipped sidebar shows the terminal title (for unnamed tabs), not the 7501 `msg` field, so both the rounded-up minutes-left `msg` (base64) and title are emitted. `Model.reportStatus` is called from `Init`/`refresh` and only writes when status/message or title changes; keep `statusSnapshot`/`refresh` in sync when adding phases.
- `go.mod` currently targets Go 1.24.2 (bubbletea/evoke requirement); local toolchain auto-upgrades if needed.
