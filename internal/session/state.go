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
	Plan         Plan
	PlannedAt    time.Time
	Notes        []Note
	WorkEndedAt  time.Time // set when work was ended early
	Review       *Review
	ReviewedAt   time.Time
	BreakEndedAt time.Time // set when the break after this cycle was ended early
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
	case PrepareEdited:
		s.Prepare = e.Prepare
		if e.WorkDuration > 0 {
			s.WorkDuration = e.WorkDuration
		}
		if e.BreakDuration > 0 {
			s.BreakDuration = e.BreakDuration
		}
	case PhaseEnded:
		i := e.Cycle - 1
		if i < 0 || i >= len(s.Cycles) {
			return errors.New("phase end for unknown cycle")
		}
		if e.Phase == PhaseBreak || (e.Phase == 0 && s.Cycles[i].Review != nil) {
			s.Cycles[i].BreakEndedAt = e.At
		} else {
			s.Cycles[i].WorkEndedAt = e.At
		}
	case CyclePlanned:
		s.Cycles = append(s.Cycles, Cycle{Plan: e.Plan, PlannedAt: e.At})
	case NoteRecorded:
		i := e.Cycle - 1
		if i < 0 || i >= len(s.Cycles) {
			return errors.New("note for unknown cycle")
		}
		s.Cycles[i].Notes = append(s.Cycles[i].Notes, Note{Cycle: e.Cycle, Phase: e.Phase, Text: e.Text, At: e.At})
	case NotesEdited:
		s.Prepare.Notes = e.Text
	case PlanEdited:
		i := e.Cycle - 1
		if i < 0 || i >= len(s.Cycles) {
			return errors.New("plan edit for unknown cycle")
		}
		s.Cycles[i].Plan = e.Plan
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

// workEndAt returns when cycle i's work ends, accounting for an early end and
// for waiting out the previous cycle's break.
func (s State) workEndAt(i int) time.Time {
	cyc := s.Cycles[i]
	// Cycle 1 starts when its plan is submitted. Every later cycle's work
	// window starts the instant the previous break ends, even if the plan is
	// submitted late — time is never left unaccounted for.
	start := cyc.PlannedAt
	if i > 0 {
		start = s.breakEndAt(i - 1)
	}
	end := start.Add(s.WorkDuration)
	if !cyc.WorkEndedAt.IsZero() && cyc.WorkEndedAt.Before(end) {
		end = cyc.WorkEndedAt
	}
	return end
}

// breakEndAt returns when the break after cycle i's work ends, accounting for
// an early break end.
func (s State) breakEndAt(i int) time.Time {
	cyc := s.Cycles[i]
	end := s.workEndAt(i).Add(s.BreakDuration)
	if !cyc.BreakEndedAt.IsZero() && cyc.BreakEndedAt.Before(end) {
		end = cyc.BreakEndedAt
	}
	return end
}

// EstimatedFinish estimates when all quota cycles (work + following break)
// will complete, using the fixed schedule and any already-shortened work or
// break phases. Returns the zero time if the session has no cycle quota.
func (s State) EstimatedFinish(now time.Time) time.Time {
	quota := s.Prepare.Cycles
	if quota <= 0 {
		return time.Time{}
	}
	k := len(s.Cycles)
	if k == 0 {
		return now.Add(time.Duration(quota) * (s.WorkDuration + s.BreakDuration))
	}
	total := quota
	if k > total {
		total = k
	}
	finish := s.breakEndAt(k - 1)
	if total > k {
		finish = finish.Add(time.Duration(total-k) * (s.WorkDuration + s.BreakDuration))
	}
	return finish
}

// Status is the time-dependent view of the session at a given instant.
type Status struct {
	Phase         Phase
	Cycle         int       // 1-based; the cycle being planned/worked/reviewed, or (for break) the upcoming cycle the break precedes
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
		if n >= 2 {
			if prevBreakEnd := s.breakEndAt(n - 2); now.Before(prevBreakEnd) {
				st.Phase = PhaseBreak
				st.Cycle = n
				st.PhaseEndsAt = prevBreakEnd
				return st
			}
		}
		workEnd := s.workEndAt(n - 1)
		if now.Before(workEnd) {
			st.Phase = PhaseWork
			st.Cycle = n
			st.PhaseEndsAt = workEnd
			return st
		}
		// The break starts as soon as work ends, even while the review is pending.
		breakEnd := s.breakEndAt(n - 1)
		if now.Before(breakEnd) {
			st.Phase = PhaseBreak
			st.Cycle = n + 1
			st.PhaseEndsAt = breakEnd
			return st
		}
		st.Phase = PhaseReview
		st.Cycle = n
		return st
	}

	breakEnd := s.breakEndAt(n - 1)
	if now.Before(breakEnd) {
		st.Phase = PhaseBreak
		st.Cycle = n + 1
		st.PhaseEndsAt = breakEnd
		return st
	}
	st.Phase = PhasePlan
	st.Cycle = n + 1
	return st
}
