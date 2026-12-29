package cycles

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"time"

	"github.com/spf13/viper"
)

type sessionState string

const (
	StateReady     sessionState = "ready"
	StateCycling                = "cycling"
	StateCompleted              = "completed"
)

type Session struct {
	filename  string
	CreatedAt time.Time
	StartedAt *time.Time
	Prepare   string
	Periods   []*Period
	Debrief   string
}

// func mkPeriod(index uint, kind periodKind, duration time.Duration) *Period {
// 	return &Period{Index: index, Kind: kind, Duration: duration}
// }

//func mkWorkPeriod(index uint) *Period  { return mkPeriod(index, Work, 30*time.Minute) }
//func mkBreakPeriod(index uint) *Period { return mkPeriod(index, Break, 10*time.Minute) }

//func mkPreparePeriod() *Period { return mkPeriod(Prepare, 5*time.Minute) }
//func mkDebriefPeriod() *Period { return mkPeriod(Debrief, 5*time.Minute) }

type periodKind string

const (
	//	Prepare periodKind = "prepare"
	Work  periodKind = "work"
	Break            = "break"
	//Debrief            = "debrief"
)

type Period struct {
	Index     int
	Kind      periodKind
	Duration  time.Duration
	StartedAt *time.Time //`json:",omitempty"`
	Plan      string     //`json:",omitempty"`
	Review    string     //`json:",omitempty"`
}

var ErrPeriodAlreadyStarted error = errors.New("period already started")

func (p *Period) start() error {
	if p.StartedAt != nil {
		return ErrPeriodAlreadyStarted
	}
	t := time.Now()
	p.StartedAt = &t
	return nil
}

func (p *Period) remaining() time.Duration {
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

func (p *Period) String() string {
	var startStr, endStr string
	if p.StartedAt != nil {
		startStr = formatTimeP(*p.StartedAt)
		endStr = formatTimeP(p.StartedAt.Add(p.Duration))
	}

	return fmt.Sprintf("%8s - %8s\t%s\t%s\t%s\n",
		startStr,
		endStr,
		p.remaining().Round(time.Second),
		p.Kind,
		p.Plan)
}

func (s *Session) CurrentPeriod() *Period {
	i, ok := s.currentPeriodIndex()
	if ok {
		return s.Periods[i]
	}
	return nil
}

func (s *Session) PreviousPeriod(p *Period) *Period {
	return s.Periods[p.Index-1]
}

func (s *Session) NextPeriod(p *Period) *Period {
	return s.Periods[p.Index+1]
}

func (s *Session) LastWorkPeriod() *Period {
	p := s.CurrentPeriod()

	if p == nil {
		return nil
	}

	for p.Index > 0 {
		p = s.PreviousPeriod(p)
		if p.Kind == Work {
			return p
		}
	}
	return nil
}

func (s *Session) NextOrCurrentWorkPeriod() *Period {
	p := s.CurrentPeriod()

	if p == nil {
		p = s.Periods[0]
	}

	for p.Index < len(s.Periods) {
		if p.Kind == Work {
			return p
		}
		p = s.NextPeriod(p)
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

var ErrNoSessions = errors.New("no sessions found")

func LoadSession() (*Session, error) {
	// open the most recent session file
	files, err := os.ReadDir(sessionDir())
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, ErrNoSessions
	}

	filename := sessionDir() + "/" + files[len(files)-1].Name()

	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	defer file.Close()

	var session Session
	err = json.NewDecoder(file).Decode(&session)
	if err != nil {
		return nil, fmt.Errorf("decoding %s %w", filename, err)
	}

	session.filename = filename

	fmt.Fprintf(os.Stderr, "Loaded: %s\n", filename)

	return &session, nil
}

func (s *Session) Start(t time.Time) error {
	if s.StartedAt != nil {
		return errors.New("session already started")
	}

	s.StartedAt = &t
	err := s.computeSchedule()
	if err != nil {
		return err
	}
	//s.State = StateWorking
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

func (s *Session) addPeriod(kind periodKind, duration time.Duration) {
	s.Periods = append(s.Periods, &Period{Index: len(s.Periods), Kind: kind, Duration: duration})
}

func (s *Session) Filename() string {
	return s.filename
}

func sessionDir() string {
	dir := viper.GetString("datadir") + "/sessions"
	err := os.MkdirAll(dir, 0755)
	if err != nil {
		log.Fatal(err)
	}
	return dir
}

func NewSession(dur time.Duration) (*Session, error) {
	filename := fmt.Sprintf("%s/%s.json", sessionDir(), time.Now().Format("20060102150405"))

	session := Session{
		filename:  filename,
		CreatedAt: time.Now(),
		Periods:   []*Period{},
	}

	session.addPeriod(Work, 30*time.Minute)
	dur -= 30 * time.Minute
	for dur >= 40*time.Minute {
		session.addPeriod(Break, 10*time.Minute)
		session.addPeriod(Work, 30*time.Minute)
		dur -= 40 * time.Minute
	}

	err := session.Save()
	if err != nil {
		return nil, err
	}

	return &session, err
}

func (s *Session) EndAt() *time.Time {
	if s.StartedAt == nil {
		return nil
	}
	endAt := s.StartedAt.Add(s.Duration())
	return &endAt
}

func (s *Session) Duration() time.Duration {
	var dur time.Duration
	for _, p := range s.Periods {
		dur += p.Duration
	}
	return dur

}

func (s *Session) State() sessionState {
	if s.StartedAt == nil {
		return StateReady
	}
	if s.EndAt().Before(time.Now()) {
		return StateCompleted
	}
	return StateCycling
}
