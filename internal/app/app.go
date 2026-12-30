package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/rcy/evoke"
	"megawork/internal/session"
)

type debugStore interface {
	DebugEvents() ([]evoke.RecordedEvent, error)
	Close() error
}

// App wires the evoke event store and command bus together and keeps the
// active session's projection loaded.
type App struct {
	store         evoke.EventStore
	closer        interface{ Close() error }
	bus           evoke.CommandSender
	id            uuid.UUID
	state         session.State
	WorkDuration  time.Duration
	BreakDuration time.Duration
	sessionNumber int
	defaultCycles int
}

const fallbackDefaultCycles = 6

// Open opens the event store in datadir. If the most recent session is still
// in progress it is resumed (with its stored cycle/break durations);
// otherwise a new session is started with the given durations.
func Open(datadir string, work, breakDur time.Duration) (*App, error) {
	fs, err := evoke.NewFileStore(filepath.Join(datadir, "events.db"))
	if err != nil {
		return nil, fmt.Errorf("open event store: %w", err)
	}

	evoke.RegisterEvent(fs, session.SessionPrepared{})
	evoke.RegisterEvent(fs, session.PrepareEdited{})
	evoke.RegisterEvent(fs, session.PlanEdited{})
	evoke.RegisterEvent(fs, session.PhaseEnded{})
	evoke.RegisterEvent(fs, session.CyclePlanned{})
	evoke.RegisterEvent(fs, session.ReviewRecorded{})
	evoke.RegisterEvent(fs, session.NoteRecorded{})
	evoke.RegisterEvent(fs, session.NotesEdited{})
	evoke.RegisterEvent(fs, session.SessionEnded{})
	evoke.RegisterEvent(fs, session.DebriefRecorded{})

	a := &App{
		store:         fs,
		closer:        fs,
		WorkDuration:  work,
		BreakDuration: breakDur,
		defaultCycles: fallbackDefaultCycles,
	}

	dbg, ok := any(fs).(debugStore)
	if !ok {
		fs.Close()
		return nil, errors.New("event store does not support listing events")
	}

	evs, err := dbg.DebugEvents()
	if err != nil {
		fs.Close()
		return nil, fmt.Errorf("list events: %w", err)
	}

	seen := map[uuid.UUID]struct{}{}
	var latest uuid.UUID
	for _, ev := range evs {
		seen[ev.AggregateID] = struct{}{}
		latest = ev.AggregateID
	}
	a.sessionNumber = len(seen)

	handler := evoke.NewAggregateHandler(fs, func(id uuid.UUID) evoke.Aggregate {
		return session.New(id)
	})
	bus := evoke.NewCommandBus()
	bus.RegisterHandler(session.PrepareSession{}, handler)
	bus.RegisterHandler(session.EditPrepare{}, handler)
	bus.RegisterHandler(session.EditPlan{}, handler)
	bus.RegisterHandler(session.EndPhase{}, handler)
	bus.RegisterHandler(session.PlanCycle{}, handler)
	bus.RegisterHandler(session.RecordReview{}, handler)
	bus.RegisterHandler(session.RecordNote{}, handler)
	bus.RegisterHandler(session.EditNotes{}, handler)
	bus.RegisterHandler(session.EndSession{}, handler)
	bus.RegisterHandler(session.RecordDebrief{}, handler)
	a.bus = bus

	if latest == uuid.Nil {
		a.id = uuid.New()
		a.sessionNumber = 1
		return a, nil
	}

	st, err := a.loadState(latest)
	if err != nil {
		fs.Close()
		return nil, err
	}
	if st.Debriefed {
		// Previous session finished; default the next session's cycle count to
		// how many cycles were completed (reviewed) last time.
		done := 0
		for _, cyc := range st.Cycles {
			if cyc.Review != nil {
				done++
			}
		}
		if done > 0 {
			a.defaultCycles = done
		}
		a.id = uuid.New()
		a.sessionNumber++
		return a, nil
	}

	a.id = latest
	if st.Prepared {
		a.WorkDuration = st.WorkDuration
		a.BreakDuration = st.BreakDuration
	}
	a.state = st
	return a, nil
}

func (a *App) loadState(id uuid.UUID) (session.State, error) {
	recs, err := a.store.LoadStream(id)
	if err != nil {
		return session.State{}, fmt.Errorf("load stream: %w", err)
	}
	return session.Replay(recs)
}

func (a *App) ID() uuid.UUID {
	return a.id
}

// SessionNumber is the 1-based count of sessions for this user, including the
// active one.
func (a *App) SessionNumber() int {
	return a.sessionNumber
}

// DefaultCycles is the prefilled cycle count for a new session: the number of
// cycles completed in the previous session, or 6 if there is none.
func (a *App) DefaultCycles() int {
	return a.defaultCycles
}

func (a *App) State() session.State {
	return a.state
}

// Send dispatches a command and refreshes the projection.
func (a *App) Send(cmd evoke.Command) error {
	if err := a.bus.Send(cmd); err != nil {
		return err
	}
	st, err := a.loadState(a.id)
	if err != nil {
		return err
	}
	a.state = st
	return nil
}

func (a *App) Close() error {
	if a.closer != nil {
		return a.closer.Close()
	}
	return nil
}
