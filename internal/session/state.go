package session

import (
	"errors"
	"time"

	"github.com/rcy/evoke"
)

type Phase int

const (
	PhasePrepare Phase = iota
	PhasePlan
	PhaseWork
	PhaseReview
	PhaseBreak
	PhaseDebrief
	PhaseDone
)

func (p Phase) String() string {
	switch p {
	case PhasePrepare:
		return "prepare"
	case PhasePlan:
		return "plan"
	case PhaseWork:
		return "work"
	case PhaseReview:
		return "review"
	case PhaseBreak:
		return "break"
	case PhaseDebrief:
		return "debrief"
	case PhaseDone:
		return "done"
	}
	return "unknown"
}

// Cycle is one work cycle's plan plus (once recorded) its review.
type Cycle struct {
	Plan       Plan
	PlannedAt  time.Time
	Notes      []Note
	Review     *Review
	ReviewedAt time.Time
}

// State is the session projection rebuilt from the event stream.
type State struct {
	Prepared      bool
	Prepare       Prepare
	PreparedAt    time.Time
	WorkDuration  time.Duration
	BreakDuration time.Duration

	Cycles []Cycle

	Ended       bool
	EndedAt     time.Time
	Debrief     Debrief
	Debriefed   bool
	DebriefedAt time.Time
}

func (s *State) Apply(evt evoke.Event) error {
	switch e := evt.(type) {
	case SessionPrepared:
		s.Prepared = true
		s.Prepare = e.Prepare
		s.PreparedAt = e.At
		s.WorkDuration = e.WorkDuration
		s.BreakDuration = e.BreakDuration
	case CyclePlanned:
		s.Cycles = append(s.Cycles, Cycle{Plan: e.Plan, PlannedAt: e.At})
	case NoteRecorded:
		i := e.Cycle - 1
		if i < 0 || i >= len(s.Cycles) {
			return errors.New("note for unknown cycle")
		}
		s.Cycles[i].Notes = append(s.Cycles[i].Notes, Note{Text: e.Text, At: e.At})
	case ReviewRecorded:
		i := e.Cycle - 1
		if i < 0 || i >= len(s.Cycles) {
			return errors.New("review for unknown cycle")
		}
		r := e.Review
		s.Cycles[i].Review = &r
		s.Cycles[i].ReviewedAt = e.At
	case SessionEnded:
		s.Ended = true
		s.EndedAt = e.At
	case DebriefRecorded:
		s.Debriefed = true
		s.Debrief = e.Debrief
		s.DebriefedAt = e.At
	}
	return nil
}

// Replay rebuilds the state from a recorded event stream.
func Replay(recs []evoke.RecordedEvent) (State, error) {
	var st State
	for _, rec := range recs {
		if err := st.Apply(rec.Event); err != nil {
			return st, err
		}
	}
	return st, nil
}

// Status is the time-dependent view of the session at a given instant.
type Status struct {
	Phase         Phase
	Cycle         int       // 1-based for Plan/Work/Review/Break; the cycle being planned or running
	PhaseEndsAt   time.Time // Work or Break: when the timer runs out
	WorkDuration  time.Duration
	BreakDuration time.Duration
}

// StatusAt derives the current phase from the recorded state and the wall clock.
// Timers keep running when the app is closed, so resuming jumps ahead as needed.
func (s State) StatusAt(now time.Time) Status {
	st := Status{WorkDuration: s.WorkDuration, BreakDuration: s.BreakDuration}
	switch {
	case !s.Prepared:
		st.Phase = PhasePrepare
		return st
	case s.Debriefed:
		st.Phase = PhaseDone
		return st
	case s.Ended:
		st.Phase = PhaseDebrief
		return st
	}

	n := len(s.Cycles)
	if n == 0 {
		st.Phase = PhasePlan
		st.Cycle = 1
		return st
	}

	last := s.Cycles[n-1]
	if last.Review == nil {
		// A cycle planned during the previous cycle's break cannot start until
		// that break has run out.
		var breakEnd time.Time
		if n >= 2 {
			breakEnd = s.Cycles[n-2].ReviewedAt.Add(s.BreakDuration)
			if now.Before(breakEnd) {
				st.Phase = PhaseBreak
				st.Cycle = n - 1
				st.PhaseEndsAt = breakEnd
				return st
			}
		}
		start := last.PlannedAt
		if breakEnd.After(start) {
			start = breakEnd
		}
		end := start.Add(s.WorkDuration)
		if now.Before(end) {
			st.Phase = PhaseWork
			st.Cycle = n
			st.PhaseEndsAt = end
		} else {
			st.Phase = PhaseReview
			st.Cycle = n
		}
		return st
	}

	breakEnd := last.ReviewedAt.Add(s.BreakDuration)
	if now.Before(breakEnd) {
		st.Phase = PhaseBreak
		st.Cycle = n
		st.PhaseEndsAt = breakEnd
		return st
	}
	st.Phase = PhasePlan
	st.Cycle = n + 1
	return st
}
