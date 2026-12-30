package session

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rcy/evoke"
)

var (
	ErrNotPrepared      = errors.New("session has not been prepared")
	ErrAlreadyPrepared  = errors.New("session already prepared")
	ErrSessionEnded     = errors.New("session has ended")
	ErrAlreadyDebriefed = errors.New("session already debriefed")
)

// Session is the aggregate that validates and turns commands into events.
type Session struct {
	id    uuid.UUID
	state State
}

func New(id uuid.UUID) *Session {
	return &Session{id: id}
}

func (s *Session) Apply(evt evoke.Event) error {
	return s.state.Apply(evt)
}

func (s *Session) State() State {
	return s.state
}

func (s *Session) HandleCommand(cmd evoke.Command) ([]evoke.Event, error) {
	if cmd.AggregateID() != s.id {
		return nil, fmt.Errorf("aggregate id mismatch")
	}

	st := &s.state
	switch c := cmd.(type) {
	case PrepareSession:
		if st.Prepared {
			return nil, ErrAlreadyPrepared
		}
		if strings.TrimSpace(c.Prepare.Goal) == "" {
			return nil, errors.New("session goal is required")
		}
		if c.Prepare.Cycles < 1 {
			return nil, errors.New("number of cycles must be at least 1")
		}
		wd := c.WorkDuration
		if wd <= 0 {
			wd = DefaultWorkDuration
		}
		bd := c.BreakDuration
		if bd <= 0 {
			bd = DefaultBreakDuration
		}
		return []evoke.Event{SessionPrepared{
			Prepare:       c.Prepare,
			WorkDuration:  wd,
			BreakDuration: bd,
			At:            atOrNow(c.At),
		}}, nil

	case EditPrepare:
		if !st.Prepared {
			return nil, ErrNotPrepared
		}
		if st.Ended {
			return nil, ErrSessionEnded
		}
		if strings.TrimSpace(c.Prepare.Goal) == "" {
			return nil, errors.New("session goal is required")
		}
		if c.Prepare.Cycles < 1 {
			return nil, errors.New("number of cycles must be at least 1")
		}
		wd := c.WorkDuration
		if wd <= 0 {
			wd = st.WorkDuration
		}
		if wd <= 0 {
			wd = DefaultWorkDuration
		}
		bd := c.BreakDuration
		if bd <= 0 {
			bd = st.BreakDuration
		}
		if bd <= 0 {
			bd = DefaultBreakDuration
		}
		return []evoke.Event{PrepareEdited{
			Prepare:       c.Prepare,
			WorkDuration:  wd,
			BreakDuration: bd,
			At:            atOrNow(c.At),
		}}, nil

	case PlanCycle:
		if !st.Prepared {
			return nil, ErrNotPrepared
		}
		if st.Ended {
			return nil, ErrSessionEnded
		}
		next := len(st.Cycles) + 1
		if c.Cycle != next {
			return nil, fmt.Errorf("cannot plan cycle %d: next cycle is %d", c.Cycle, next)
		}
		if n := len(st.Cycles); n > 0 {
			if st.Cycles[n-1].Review == nil {
				return nil, fmt.Errorf("cycle %d has not been reviewed yet", n)
			}
		}
		if strings.TrimSpace(c.Plan.Target) == "" {
			return nil, errors.New("cycle target is required")
		}
		return []evoke.Event{CyclePlanned{
			Cycle: c.Cycle,
			Plan:  c.Plan,
			At:    atOrNow(c.At),
		}}, nil

	case RecordReview:
		if !st.Prepared {
			return nil, ErrNotPrepared
		}
		if st.Ended {
			return nil, ErrSessionEnded
		}
		if c.Cycle < 1 || c.Cycle > len(st.Cycles) {
			return nil, fmt.Errorf("cannot review cycle %d: no such cycle", c.Cycle)
		}
		cyc := st.Cycles[c.Cycle-1]
		if cyc.Review != nil {
			return nil, fmt.Errorf("cycle %d has already been reviewed", c.Cycle)
		}
		return []evoke.Event{ReviewRecorded{
			Cycle:  c.Cycle,
			Review: c.Review,
			At:     atOrNow(c.At),
		}}, nil

	case EditPlan:
		if !st.Prepared {
			return nil, ErrNotPrepared
		}
		if st.Ended {
			return nil, ErrSessionEnded
		}
		if c.Cycle < 1 || c.Cycle > len(st.Cycles) {
			return nil, fmt.Errorf("cannot edit plan of cycle %d: no such cycle", c.Cycle)
		}
		if strings.TrimSpace(c.Plan.Target) == "" {
			return nil, errors.New("cycle target is required")
		}
		return []evoke.Event{PlanEdited{
			Cycle: c.Cycle,
			Plan:  c.Plan,
			At:    atOrNow(c.At),
		}}, nil

	case EditNotes:
		if !st.Prepared {
			return nil, ErrNotPrepared
		}
		if st.Ended {
			return nil, ErrSessionEnded
		}
		return []evoke.Event{NotesEdited{
			Text: c.Text,
			At:   atOrNow(c.At),
		}}, nil

	case RecordNote:
		if !st.Prepared {
			return nil, ErrNotPrepared
		}
		if st.Ended {
			return nil, ErrSessionEnded
		}
		if c.Cycle < 1 || c.Cycle > len(st.Cycles) {
			return nil, fmt.Errorf("cannot note cycle %d: no such cycle", c.Cycle)
		}
		if strings.TrimSpace(c.Text) == "" {
			return nil, errors.New("note text is required")
		}
		return []evoke.Event{NoteRecorded{
			Cycle: c.Cycle,
			Phase: c.Phase,
			Text:  c.Text,
			At:    atOrNow(c.At),
		}}, nil

	case EndPhase:
		if !st.Prepared {
			return nil, ErrNotPrepared
		}
		if st.Ended {
			return nil, ErrSessionEnded
		}
		at := atOrNow(c.At)
		status := st.StatusAt(at)
		switch status.Phase {
		case PhaseWork:
			if c.Cycle != status.Cycle {
				return nil, fmt.Errorf("cannot end phase of cycle %d: currently cycle %d", c.Cycle, status.Cycle)
			}
			return []evoke.Event{PhaseEnded{Cycle: status.Cycle, Phase: PhaseWork, At: at}}, nil
		case PhaseBreak:
			// The break precedes the upcoming cycle (status.Cycle), but its end
			// is recorded on the reviewed cycle that came before it.
			if c.Cycle != status.Cycle {
				return nil, fmt.Errorf("cannot end break before cycle %d: currently break before cycle %d", c.Cycle, status.Cycle)
			}
			return []evoke.Event{PhaseEnded{Cycle: status.Cycle - 1, Phase: PhaseBreak, At: at}}, nil
		default:
			return nil, errors.New("no running work or break phase to end")
		}

	case EndSession:
		if !st.Prepared {
			return nil, ErrNotPrepared
		}
		if st.Ended {
			return nil, ErrSessionEnded
		}
		return []evoke.Event{SessionEnded{At: atOrNow(c.At)}}, nil

	case RecordDebrief:
		if !st.Ended {
			return nil, errors.New("session must be ended before debrief")
		}
		if st.Debriefed {
			return nil, ErrAlreadyDebriefed
		}
		return []evoke.Event{DebriefRecorded{
			Debrief: c.Debrief,
			At:      atOrNow(c.At),
		}}, nil
	}

	return nil, fmt.Errorf("unknown command %T", cmd)
}

func atOrNow(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now()
	}
	return t
}
