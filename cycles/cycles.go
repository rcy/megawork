package cycles

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"
)

type sessionState string

const (
	StateReady     sessionState = "ready"
	StateWorking                = "working"
	StateCompleted              = "completed"
)

type Session struct {
	filename  string
	State     sessionState
	CreatedAt time.Time
	StartedAt *time.Time
	Periods   []*period
}

func mkPeriod(kind periodKind, duration time.Duration) *period {
	return &period{Kind: kind, Duration: duration}
}

func mkPreparePeriod() *period { return mkPeriod(Prepare, 5*time.Minute) }
func mkWorkPeriod() *period    { return mkPeriod(Work, 30*time.Minute) }
func mkBreakPeriod() *period   { return mkPeriod(Break, 10*time.Minute) }
func mkDebriefPeriod() *period { return mkPeriod(Debrief, 5*time.Minute) }

type periodKind string

const (
	Prepare periodKind = "prepare"
	Work               = "work"
	Break              = "break"
	Debrief            = "debrief"
)

type period struct {
	Kind      periodKind
	Duration  time.Duration
	StartedAt *time.Time //`json:",omitempty"`
	Plan      string     //`json:",omitempty"`
	Review    string     //`json:",omitempty"`
}

var ErrPeriodAlreadyStarted error = errors.New("period already started")

func (p *period) start() error {
	if p.StartedAt != nil {
		return ErrPeriodAlreadyStarted
	}
	t := time.Now()
	p.StartedAt = &t
	return nil
}

func (p *period) remaining() time.Duration {
	if p.StartedAt != nil {
		if p.StartedAt.After(time.Now()) {
			return p.Duration
		}

		remaining := (*p.StartedAt).Add(p.Duration).Sub(time.Now())
		if remaining > 0 {
			return remaining
		}
		return time.Duration(0)
	}
	return p.Duration
}

func formatTimeP(t time.Time) string {
	return t.Format(time.TimeOnly)
}

func (p *period) String() string {
	var startStr, endStr string
	if p.StartedAt != nil {
		startStr = formatTimeP(*p.StartedAt)
		endStr = formatTimeP(p.StartedAt.Add(p.Duration))
	}

	return fmt.Sprintf("%8s - %8s\t%s\t%s\n",
		startStr,
		endStr,
		p.remaining().Round(time.Second),
		p.Kind)
}

func (s *Session) CurrentPeriod() *period {
	i, ok := s.currentPeriodIndex()
	if ok {
		return s.Periods[i]
	}
	return nil
}

func (s *Session) currentPeriodIndex() (int, bool) {
	if s.StartedAt == nil {
		return -1, false
	}
	t := time.Since(*s.StartedAt)

	for i, period := range s.Periods {
		t -= period.Duration
		if t < 0 {
			return i, true
		}
	}

	return len(s.Periods), false
}

func (s *Session) Save() error {
	if s.filename == "" {
		return errors.New("filename not set")
	}
	file, err := os.OpenFile(s.filename, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return err
	}
	defer func() {
		err := file.Close()
		if err != nil {
			panic(err)
		}
		slog.Debug("file saved")
	}()

	return s.Write(file)
}

func (s *Session) Write(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(s)
}

func LoadSession(filename string) (*Session, error) {
	session := Session{}

	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	err = json.NewDecoder(file).Decode(&session)
	if err != nil {
		return nil, err
	}

	session.filename = filename

	return &session, nil
}

func (s *Session) Start(t time.Time) error {
	s.StartedAt = &t
	err := s.computeSchedule()
	if err != nil {
		return err
	}
	s.State = StateWorking
	err = s.Save()
	if err != nil {
		return err
	}
	return nil
}

func (s *Session) Print(w io.Writer) error {
	// _, err := fmt.Fprintf(w, "state=%s\n", s.State)
	// if err != nil {
	// 	return err
	// }

	for i, p := range s.Periods {
		var char string
		curPeriod, _ := s.currentPeriodIndex()
		if curPeriod == i {
			char = ">>>"
		} else if curPeriod > i {
			char = "[X]"
		} else {
			char = "   "
		}
		_, err := fmt.Fprintf(w, "%s %s", char, p)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Session) computeSchedule() error {
	if s.StartedAt == nil {
		return errors.New("session has not started")
	}
	for i, p := range s.Periods {
		if p.StartedAt == nil {
			if i == 0 {
				// first period, start time is same as session start time
				p.StartedAt = s.StartedAt
			} else {
				// second or later period
				pp := s.Periods[i-1]
				t := pp.StartedAt.Add(pp.Duration)
				p.StartedAt = &t
			}
		}
	}

	return nil
}

func NewSession(numCycles int, filename string) (*Session, error) {
	// 1 cycle =  p w d         (3 period)
	// 2 cycles = p w b w d     (5 periods)
	// 3 cycles = p w b w b w d (7 periods)
	// n cycles = 2n+1 periods

	periods := []*period{}

	periods = append(periods, mkPreparePeriod())
	periods = append(periods, mkWorkPeriod())
	for i := 0; i < numCycles-1; i++ {
		periods = append(periods, mkBreakPeriod(), mkWorkPeriod())
	}
	periods = append(periods, mkDebriefPeriod())

	session := Session{
		filename:  filename,
		State:     StateReady,
		CreatedAt: time.Now(),
		Periods:   periods,
	}

	err := session.Save()
	if err != nil {
		return nil, err
	}

	return &session, err
}
