package session

import (
	"time"

	"github.com/google/uuid"
)

const (
	DefaultWorkDuration  = 30 * time.Minute
	DefaultBreakDuration = 10 * time.Minute
)

// Prepare holds the answers to the session-level PREPARE sheet.
type Prepare struct {
	Goal       string // What am I trying to accomplish?
	Why        string // Why is this important and valuable?
	Done       string // How will I know this is complete?
	Risks      string // Any risks / hazards? Potential distractions, procrastination, etc.
	Measurable string // Is this concrete / measurable or subjective / ambiguous?
	Notes      string // Anything else noteworthy?
}

// Plan holds the answers to a cycle's PLAN sheet.
type Plan struct {
	Target     string // What am I trying to accomplish this cycle?
	GetStarted string // How will I get started?
	Hazards    string // Any hazards present?
	Energy     int    // 0-10
	Morale     int    // 0-10
}

// Review holds the answers to a cycle's REVIEW sheet.
type Review struct {
	CompletedTarget bool   // Completed cycle's target?
	Noteworthy      string // Anything noteworthy?
	Distractions    string // Any distractions?
	Improve         string // Things to improve for next cycle?
}

// Note is a free-form note captured while a cycle is running. Cycle and Phase
// record where it came from; the note belongs to the session as a whole.
type Note struct {
	Cycle int
	Phase Phase
	Text  string
	At    time.Time
}

// Debrief holds the answers to the session-level DEBRIEF sheet.
type Debrief struct {
	Done      string // What did I get done this session?
	Compare   string // How did this compare to my normal work output?
	Bogged    string // Did I get bogged down? Where?
	WentWell  string // What went well? How can I replicate this in the future?
	Takeaways string // Any other takeaways? Lessons to share with others?
}

type SessionPrepared struct {
	Prepare       Prepare
	WorkDuration  time.Duration
	BreakDuration time.Duration
	At            time.Time
}

type CyclePlanned struct {
	Cycle int // 1-based
	Plan  Plan
	At    time.Time
}

type ReviewRecorded struct {
	Cycle  int // 1-based
	Review Review
	At     time.Time
}

type NoteRecorded struct {
	Cycle int // 1-based
	Phase Phase
	Text  string
	At    time.Time
}

// NotesEdited replaces the session's notes field (empty clears them).
type NotesEdited struct {
	Text string
	At   time.Time
}

type PrepareEdited struct {
	Prepare Prepare
	At      time.Time
}

type PlanEdited struct {
	Cycle int // 1-based
	Plan  Plan
	At    time.Time
}

type PhaseEnded struct {
	Cycle int // 1-based cycle whose current phase ended early
	At    time.Time
}

type SessionEnded struct {
	At time.Time
}

type DebriefRecorded struct {
	Debrief Debrief
	At      time.Time
}

type PrepareSession struct {
	ID            uuid.UUID
	Prepare       Prepare
	WorkDuration  time.Duration
	BreakDuration time.Duration
	At            time.Time
}

func (c PrepareSession) AggregateID() uuid.UUID { return c.ID }

type PlanCycle struct {
	ID    uuid.UUID
	Cycle int
	Plan  Plan
	At    time.Time
}

func (c PlanCycle) AggregateID() uuid.UUID { return c.ID }

type RecordReview struct {
	ID     uuid.UUID
	Cycle  int
	Review Review
	At     time.Time
}

func (c RecordReview) AggregateID() uuid.UUID { return c.ID }

type RecordNote struct {
	ID    uuid.UUID
	Cycle int
	Phase Phase
	Text  string
	At    time.Time
}

func (c RecordNote) AggregateID() uuid.UUID { return c.ID }

type EditNotes struct {
	ID   uuid.UUID
	Text string
	At   time.Time
}

func (c EditNotes) AggregateID() uuid.UUID { return c.ID }

type EditPrepare struct {
	ID      uuid.UUID
	Prepare Prepare
	At      time.Time
}

func (c EditPrepare) AggregateID() uuid.UUID { return c.ID }

type EditPlan struct {
	ID    uuid.UUID
	Cycle int
	Plan  Plan
	At    time.Time
}

func (c EditPlan) AggregateID() uuid.UUID { return c.ID }

type EndPhase struct {
	ID    uuid.UUID
	Cycle int
	At    time.Time
}

func (c EndPhase) AggregateID() uuid.UUID { return c.ID }

type EndSession struct {
	ID uuid.UUID
	At time.Time
}

func (c EndSession) AggregateID() uuid.UUID { return c.ID }

type RecordDebrief struct {
	ID      uuid.UUID
	Debrief Debrief
	At      time.Time
}

func (c RecordDebrief) AggregateID() uuid.UUID { return c.ID }
