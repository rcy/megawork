package tui

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/rcy/evoke"
	"megawork/internal/app"
	"megawork/internal/bell"
	"megawork/internal/session"
)

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Model is the bubbletea model for the megawork TUI.
type Model struct {
	app    *app.App
	state  session.State
	now    time.Time
	status session.Status

	phase        session.Phase
	cycle        int
	form         *form
	notes        *textarea.Model
	editForm     *form
	editPlanForm *form
	askAnother   bool
	confirm      string // "", "phase", or "session"

	width, height int
	notice        string
	bell          func(string)

	statusOut      io.Writer
	reportedStatus string
	reportedTitle  string
}

func New(a *app.App) *Model {
	m := &Model{
		app:   a,
		state: a.State(),
		now:   time.Now(),
		bell: func(sound string) {
			_ = bell.Play(sound)
		},
		statusOut: os.Stdout,
	}
	m.status = m.state.StatusAt(m.now)
	m.phase = m.status.Phase
	m.cycle = m.status.Cycle
	m.form = m.formFor(m.phase)
	return m
}

func (m *Model) Init() tea.Cmd {
	m.reportStatus()
	return tick()
}

// statusSnapshot maps the current phase to a herdr program status, status
// message, and terminal title. Work/break timers include minutes remaining.
func (m *Model) statusSnapshot() (state, msg, title string) {
	timer := func() string {
		return minutesLeft(m.status.PhaseEndsAt.Sub(m.now))
	}
	switch m.phase {
	case session.PhaseWork:
		left := timer()
		return "working", left + " left", fmt.Sprintf("%s work", left)
	case session.PhasePrepare:
		return "blocked", "prepare", "prepare"
	case session.PhasePlan:
		return "blocked", fmt.Sprintf("plan cycle %d", m.cycle), "plan"
	case session.PhaseReview:
		return "blocked", fmt.Sprintf("review cycle %d", m.cycle), "review"
	case session.PhaseDebrief:
		return "blocked", "debrief", "debrief"
	case session.PhaseBreak:
		if m.breakReviewPending() {
			return "blocked", fmt.Sprintf("review cycle %d", m.reviewCycle()), "review"
		}
		if m.askAnother || m.form != nil {
			return "blocked", "plan next cycle", "break"
		}
		left := timer()
		return "working", "break " + left + " left", fmt.Sprintf("%s break", left)
	case session.PhaseDone:
		return "done", "session complete", "done"
	}
	return "idle", "", "mw"
}

func (m *Model) reportStatus() {
	if m.statusOut == nil {
		return
	}
	st, msg, title := m.statusSnapshot()
	key := st + "\x00" + msg
	if key != m.reportedStatus {
		m.reportedStatus = key
		fmt.Fprint(m.statusOut, oscStatus(st, msg))
	}
	if title != m.reportedTitle {
		m.reportedTitle = title
		fmt.Fprint(m.statusOut, oscTitle(title))
	}
}

func (m *Model) clearStatus() {
	if m.statusOut == nil || m.reportedStatus == "" {
		return
	}
	m.reportedStatus = ""
	m.reportedTitle = ""
	fmt.Fprint(m.statusOut, oscClear(), oscTitle(""))
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tickMsg:
		m.notice = ""
		return m, tea.Batch(m.refresh(time.Time(msg), true), tick())
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.clearStatus()
			return m, tea.Quit
		}
		if m.confirm != "" {
			switch msg.String() {
			case "y", "Y", "enter":
				action := m.confirm
				m.confirm = ""
				if action == "session" {
					return m, m.endSession()
				}
				return m, m.endPhase()
			case "n", "N", "esc":
				m.confirm = ""
			}
			return m, nil
		}
		if m.editPlanForm != nil {
			if msg.String() == "esc" {
				m.editPlanForm = nil
				return m, nil
			}
			submitted, cmd := m.editPlanForm.Update(msg)
			if submitted {
				return m, m.submitEditPlan()
			}
			return m, cmd
		}
		if m.editForm != nil {
			if msg.String() == "esc" {
				m.editForm = nil
				return m, nil
			}
			submitted, cmd := m.editForm.Update(msg)
			if submitted {
				return m, m.submitEditPrepare()
			}
			return m, cmd
		}
		if m.notes != nil {
			switch msg.String() {
			case "esc":
				m.notes.Blur()
				m.notes = nil
				return m, nil
			case "ctrl+s":
				return m, m.saveNotes()
			}
			tm, cmd := m.notes.Update(msg)
			*m.notes = tm
			return m, cmd
		}
		if m.askAnother {
			switch msg.String() {
			case "y", "Y", "enter":
				if m.state.Prepare.Cycles > 0 && m.state.Prepare.Cycles < m.cycle {
					prep := m.state.Prepare
					prep.Cycles = m.cycle
					if err := m.app.Send(session.EditPrepare{ID: m.app.ID(), Prepare: prep, At: time.Now()}); err != nil {
						m.notice = err.Error()
						return m, nil
					}
					m.state = m.app.State()
				}
				m.askAnother = false
				if m.form == nil {
					m.form = m.formFor(m.phase)
				}
				return m, nil
			case "n", "N", "esc":
				m.askAnother = false
				return m, m.endSession()
			}
			return m, nil
		}
		switch m.phase {
		case session.PhasePrepare, session.PhasePlan, session.PhaseReview, session.PhaseDebrief:
			submitted, cmd := m.form.Update(msg)
			if submitted {
				return m, m.submit()
			}
			return m, cmd
		case session.PhaseWork:
			switch msg.String() {
			case "q":
				m.clearStatus()
				return m, tea.Quit
			case "x":
				m.confirm = "phase"
				return m, nil
			case "X":
				m.confirm = "session"
				return m, nil
			case "n":
				m.openNotes()
				m.editForm = nil
				m.editPlanForm = nil
				return m, nil
			case "e":
				m.editPlanForm = m.newEditPlanForm()
				m.notes = nil
				m.editForm = nil
				return m, nil
			case "E":
				m.editForm = m.newEditPrepareForm()
				m.notes = nil
				m.editPlanForm = nil
				return m, nil
			}
		case session.PhaseBreak:
			if m.form != nil {
				submitted, cmd := m.form.Update(msg)
				if submitted {
					return m, m.submit()
				}
				return m, cmd
			}
			switch msg.String() {
			case "q":
				m.clearStatus()
				return m, tea.Quit
			case "x":
				m.confirm = "phase"
				return m, nil
			case "X":
				m.confirm = "session"
				return m, nil
			case "n":
				m.openNotes()
				m.editForm = nil
				m.editPlanForm = nil
				return m, nil
			case "e":
				m.editPlanForm = m.newEditPlanForm()
				m.notes = nil
				m.editForm = nil
				return m, nil
			case "E":
				m.editForm = m.newEditPrepareForm()
				m.notes = nil
				m.editPlanForm = nil
				return m, nil
			}
		case session.PhaseDone:
			if msg.String() == "q" || msg.String() == "enter" {
				m.clearStatus()
				return m, tea.Quit
			}
		}
	}
	return m, nil
}

// refresh recomputes the phase from the wall clock and resets the form if the
// phase or cycle changed. ring triggers the bell on automatic transitions.
func (m *Model) refresh(now time.Time, ring bool) tea.Cmd {
	m.now = now
	m.status = m.state.StatusAt(now)
	changed := m.status.Phase != m.phase || m.status.Cycle != m.cycle
	if changed {
		prevPhase := m.phase
		m.notes = nil
		m.editForm = nil
		m.editPlanForm = nil
		m.confirm = ""
		keepForm := m.form != nil && prevPhase == session.PhaseBreak &&
			((m.status.Phase == session.PhasePlan && m.status.Cycle == m.cycle) ||
				(m.status.Phase == session.PhaseReview && m.status.Cycle == m.cycle-1))
		m.phase = m.status.Phase
		m.cycle = m.status.Cycle
		if m.askAnother {
			m.form = nil
		} else if !keepForm {
			m.form = m.formFor(m.phase)
		}
		if ring && prevPhase != m.phase {
			go m.bell("Frog")
		}
	}
	if m.askAnother {
		m.form = nil
	}
	if m.phase == session.PhaseBreak && m.form != nil && len(m.state.Cycles) >= m.cycle {
		m.form = nil
	}
	m.reportStatus()
	return nil
}

func (m *Model) submit() tea.Cmd {
	at := time.Now()
	id := m.app.ID()
	wasReview := m.phase == session.PhaseReview || (m.phase == session.PhaseBreak && m.breakReviewPending())
	var cmd evoke.Command

	switch m.phase {
	case session.PhasePrepare:
		workDur, err := parseDurationField(m.form.text(1))
		if err != nil {
			m.form.errMsg = "work time: " + err.Error()
			return nil
		}
		breakDur, err := parseDurationField(m.form.text(2))
		if err != nil {
			m.form.errMsg = "break time: " + err.Error()
			return nil
		}
		cycles, err := m.form.integer(3)
		if err != nil {
			m.form.errMsg = err.Error()
			return nil
		}
		if cycles < 1 {
			m.form.errMsg = "number of cycles must be at least 1"
			return nil
		}
		cmd = session.PrepareSession{
			ID: id,
			Prepare: session.Prepare{
				Goal:   m.form.text(0),
				Cycles: cycles,
			},
			WorkDuration:  workDur,
			BreakDuration: breakDur,
			At:            at,
		}
	case session.PhasePlan:
		cmd = session.PlanCycle{
			ID:    id,
			Cycle: len(m.state.Cycles) + 1,
			Plan:  session.Plan{Target: m.form.text(0)},
			At:    at,
		}
	case session.PhaseBreak:
		if m.breakReviewPending() {
			cmd = session.RecordReview{
				ID:    id,
				Cycle: m.reviewCycle(),
				Review: session.Review{
					CompletedTarget: m.form.boolean(0),
				},
				At: at,
			}
		} else {
			cmd = session.PlanCycle{
				ID:    id,
				Cycle: len(m.state.Cycles) + 1,
				Plan:  session.Plan{Target: m.form.text(0)},
				At:    at,
			}
		}
	case session.PhaseReview:
		cmd = session.RecordReview{
			ID:    id,
			Cycle: m.reviewCycle(),
			Review: session.Review{
				CompletedTarget: m.form.boolean(0),
			},
			At: at,
		}
	case session.PhaseDebrief:
		cmd = session.RecordDebrief{
			ID: id,
			Debrief: session.Debrief{
				Done: m.form.text(0),
			},
			At: at,
		}
	default:
		return nil
	}

	if err := m.app.Send(cmd); err != nil {
		m.form.errMsg = err.Error()
		return nil
	}
	m.state = m.app.State()
	if wasReview {
		reviewed := m.reviewCycle()
		quota := m.state.Prepare.Cycles
		if quota > 0 && reviewed < quota {
			m.askAnother = false
			m.form = nil
			cmd := m.refresh(at, false)
			if m.phase == session.PhaseBreak || m.phase == session.PhasePlan {
				m.form = m.formFor(m.phase)
				m.reportStatus()
			}
			return cmd
		}
		m.askAnother = true
		m.form = nil
	}
	return m.refresh(at, false)
}

func (m *Model) notesCycle() int {
	if m.cycle >= 1 && m.cycle <= len(m.state.Cycles) {
		return m.cycle
	}
	return len(m.state.Cycles)
}

func (m *Model) openNotes() {
	ta := textarea.New()
	ta.Prompt = ""
	ta.Placeholder = "cycle notes…"
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	initial := m.state.Prepare.Notes
	if n := m.notesCycle(); n >= 1 && n <= len(m.state.Cycles) {
		initial = m.state.Cycles[n-1].Plan.Notes
	}
	ta.SetValue(initial)
	ta.SetWidth(m.contentWidth())
	ta.SetHeight(6)
	ta.Focus()
	m.notes = &ta
}

func (m *Model) saveNotes() tea.Cmd {
	at := time.Now()
	text := strings.TrimRight(m.notes.Value(), "\n")
	n := m.notesCycle()
	var err error
	if n >= 1 && n <= len(m.state.Cycles) {
		plan := m.state.Cycles[n-1].Plan
		plan.Notes = text
		err = m.app.Send(session.EditPlan{ID: m.app.ID(), Cycle: n, Plan: plan, At: at})
	} else {
		err = m.app.Send(session.EditNotes{ID: m.app.ID(), Text: text, At: at})
	}
	if err != nil {
		m.notice = err.Error()
		return nil
	}
	m.notes.Blur()
	m.notes = nil
	m.state = m.app.State()
	return m.refresh(at, false)
}

func (m *Model) newEditPlanForm() *form {
	idx := m.cycle - 1
	if idx < 0 || idx >= len(m.state.Cycles) {
		return m.planForm()
	}
	p := m.state.Cycles[idx].Plan
	f := m.planForm()
	f.fields[0].input.SetValue(p.Target)
	return f
}

func (m *Model) newEditPrepareForm() *form {
	p := m.state.Prepare
	f := m.prepareForm()
	f.fields[0].input.SetValue(p.Goal)
	f.fields[1].input.SetValue(formatDuration(m.state.WorkDuration))
	f.fields[2].input.SetValue(formatDuration(m.state.BreakDuration))
	f.fields[3].input.SetValue(fmt.Sprintf("%d", p.Cycles))
	return f
}

func (m *Model) submitEditPlan() tea.Cmd {
	at := time.Now()
	notes := ""
	if m.cycle >= 1 && m.cycle <= len(m.state.Cycles) {
		notes = m.state.Cycles[m.cycle-1].Plan.Notes
	}
	cmd := session.EditPlan{
		ID:    m.app.ID(),
		Cycle: m.cycle,
		Plan:  session.Plan{Target: m.editPlanForm.text(0), Notes: notes},
		At:    at,
	}
	if err := m.app.Send(cmd); err != nil {
		m.editPlanForm.errMsg = err.Error()
		return nil
	}
	m.editPlanForm = nil
	m.state = m.app.State()
	return m.refresh(at, false)
}

func (m *Model) submitEditPrepare() tea.Cmd {
	at := time.Now()
	workDur, err := parseDurationField(m.editForm.text(1))
	if err != nil {
		m.editForm.errMsg = "work time: " + err.Error()
		return nil
	}
	breakDur, err := parseDurationField(m.editForm.text(2))
	if err != nil {
		m.editForm.errMsg = "break time: " + err.Error()
		return nil
	}
	cycles, err := m.editForm.integer(3)
	if err != nil {
		m.editForm.errMsg = err.Error()
		return nil
	}
	if cycles < 1 {
		m.editForm.errMsg = "number of cycles must be at least 1"
		return nil
	}
	cmd := session.EditPrepare{
		ID: m.app.ID(),
		Prepare: session.Prepare{
			Goal:   m.editForm.text(0),
			Cycles: cycles,
			Notes:  m.state.Prepare.Notes,
		},
		WorkDuration:  workDur,
		BreakDuration: breakDur,
		At:            at,
	}
	if err := m.app.Send(cmd); err != nil {
		m.editForm.errMsg = err.Error()
		return nil
	}
	m.editForm = nil
	m.state = m.app.State()
	return m.refresh(at, false)
}

func (m *Model) endPhase() tea.Cmd {
	at := time.Now()
	if err := m.app.Send(session.EndPhase{ID: m.app.ID(), Cycle: m.cycle, At: at}); err != nil {
		m.notice = err.Error()
		return nil
	}
	m.state = m.app.State()
	return m.refresh(at, false)
}

func (m *Model) endSession() tea.Cmd {
	at := time.Now()
	if err := m.app.Send(session.EndSession{ID: m.app.ID(), At: at}); err != nil {
		m.notice = err.Error()
		return nil
	}
	m.state = m.app.State()
	return m.refresh(at, false)
}

// reviewCycle returns the 1-based cycle whose review is pending. During a
// break after work, status.Cycle is the upcoming cycle, so the review belongs
// to the cycle before it.
func (m *Model) reviewCycle() int {
	if m.phase == session.PhaseBreak {
		return m.cycle - 1
	}
	return m.cycle
}

// breakReviewPending reports whether the current break follows work whose
// review has not been recorded yet.
func (m *Model) breakReviewPending() bool {
	if m.phase != session.PhaseBreak {
		return false
	}
	n := m.reviewCycle()
	return n >= 1 && n <= len(m.state.Cycles) && m.state.Cycles[n-1].Review == nil
}

func (m *Model) reviewForm() *form {
	return newForm([]fieldSpec{
		{fieldBool, "Done?"},
	})
}

func (m *Model) formFor(phase session.Phase) *form {
	switch phase {
	case session.PhasePrepare:
		return m.prepareForm()
	case session.PhasePlan:
		return m.planForm()
	case session.PhaseBreak:
		if m.breakReviewPending() {
			return m.reviewForm()
		}
		if len(m.state.Cycles) < m.cycle {
			return m.planForm()
		}
		return nil
	case session.PhaseReview:
		return m.reviewForm()
	case session.PhaseDebrief:
		return newForm([]fieldSpec{
			{fieldText, "What did I get done this session?"},
		})
	}
	return nil
}

func (m *Model) prepareForm() *form {
	f := newForm([]fieldSpec{
		{fieldText, "What is my goal?"},
		{fieldText, "Work time? (e.g. 30m)"},
		{fieldText, "Break time? (e.g. 10m)"},
		{fieldInt, "Number of cycles?"},
	})
	f.fields[1].input.SetValue(formatDuration(m.app.WorkDuration))
	f.fields[2].input.SetValue(formatDuration(m.app.BreakDuration))
	f.fields[3].input.SetValue(fmt.Sprintf("%d", m.app.DefaultCycles()))
	return f
}

// formatDuration renders a duration compactly (e.g. "30m", "10s").
func formatDuration(d time.Duration) string {
	if d > 0 && d%time.Minute == 0 {
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return d.String()
}

// parseDurationField accepts Go durations ("30m", "90s") or a bare number of
// minutes ("30").
func parseDurationField(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("is required")
	}
	if d, err := time.ParseDuration(s); err == nil {
		if d <= 0 {
			return 0, fmt.Errorf("must be positive")
		}
		return d, nil
	}
	if n, err := strconv.Atoi(s); err == nil {
		if n <= 0 {
			return 0, fmt.Errorf("must be positive")
		}
		return time.Duration(n) * time.Minute, nil
	}
	return 0, fmt.Errorf("invalid value %q (use e.g. 30m)", s)
}

func (m *Model) planForm() *form {
	f := newForm([]fieldSpec{
		{fieldText, "Plan"},
	})
	work := m.state.WorkDuration
	if work <= 0 {
		work = m.app.WorkDuration
	}
	minutes := int(work / time.Minute)
	f.fields[0].input.Placeholder = fmt.Sprintf("What can I get done in the next %d minutes?", minutes)
	return f
}

func (m *Model) View() string {
	header := m.wrapText(m.headerView())
	body := m.wrapText(m.bodyView())
	input := m.wrapText(m.inputView())
	footer := m.wrapText(m.footerView())

	if m.height > 0 {
		lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
		avail := m.height - strings.Count(header, "\n") - strings.Count(input, "\n") - strings.Count(footer, "\n")
		if avail < 1 {
			avail = 1
		}
		if len(lines) > avail {
			lines = lines[:avail]
		} else {
			for len(lines) < avail {
				lines = append(lines, "")
			}
		}
		body = strings.Join(lines, "\n") + "\n"
	}
	// No trailing newline: bubbletea's renderer splits the view by newline and
	// would count a trailing empty line, then drop the top line to fit height.
	return strings.TrimRight(header+body+input+footer, "\n")
}

// wrapText wraps each line to the terminal width so rendered line counts match
// the height accounting that keeps the sticky header in place.
func (m *Model) wrapText(s string) string {
	if m.width <= 0 {
		return s
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if ansi.StringWidth(line) > m.width {
			lines[i] = ansi.Wrap(line, m.width, "")
		}
	}
	return strings.Join(lines, "\n")
}

// headerView is the sticky top: session plan (the active phase lives in the
// feed below and the prompt/form at the top of the scroll area).
func (m *Model) headerView() string {
	var b strings.Builder

	goal := strings.TrimSpace(m.state.Prepare.Goal)
	if goal == "" {
		b.WriteString(titleStyle.Render(fmt.Sprintf("SESSION %d GOAL: ", m.app.SessionNumber())) + faintStyle.Render("(finish prepare below)") + "\n")
	} else {
		b.WriteString(titleStyle.Render(fmt.Sprintf("SESSION %d GOAL: ", m.app.SessionNumber())) + valueStyle.Render(goal) + "\n")
	}
	if done := strings.TrimRight(m.state.Debrief.Done, "\n"); strings.TrimSpace(done) != "" {
		lines := strings.Split(done, "\n")
		if len(lines) == 1 {
			b.WriteString(faintStyle.Render("  done: ") + valueStyle.Render(lines[0]) + "\n")
		} else {
			b.WriteString(faintStyle.Render("  done:") + "\n")
			for _, line := range lines {
				b.WriteString("    " + valueStyle.Render(line) + "\n")
			}
		}
	}
	b.WriteString(faintStyle.Render(strings.Repeat("─", m.contentWidth())) + "\n")
	return b.String()
}

// bodyView renders the scrollable feed: the session-level notes list first,
// then cycles (reverse chronological). On the done screen the debrief comes
// after the notes and before the cycles.
func (m *Model) bodyView() string {
	return m.cycleFeed()
}

// inputView renders the active input/composer (form, note, edit, confirmation,
// or the break "Up next" line). It is pinned to the bottom above the key hints.
func (m *Model) inputView() string {
	if m.notes != nil {
		// Notes editing renders inline under the cycle header in the feed.
		return ""
	}
	if m.askAnother {
		var b strings.Builder
		b.WriteString(sectionStyle.Render("START ANOTHER CYCLE?") + "\n\n")
		b.WriteString("  Start another cycle? (y/n)\n")
		return b.String()
	}
	var b strings.Builder
	st := m.status

	switch st.Phase {
	case session.PhasePrepare:
		b.WriteString(sectionStyle.Render("SESSION PREP") + "\n")
		b.WriteString(faintStyle.Render("What do you want to accomplish in this work session?") + "\n\n")
		b.WriteString(m.form.View())
	case session.PhasePlan:
		// Plan prompt is rendered inline in the cycle feed.
	case session.PhaseWork:
		if m.confirm != "" {
			b.WriteString(m.confirmBox())
		} else if m.editPlanForm != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("EDIT PLAN — CYCLE %d", m.cycle)) + "\n\n")
			b.WriteString(m.editPlanForm.View())
		} else if m.editForm != nil {
			b.WriteString(sectionStyle.Render("EDIT SESSION PLAN") + "\n\n")
			b.WriteString(m.editForm.View())
		}
	case session.PhaseReview:
		// Review prompt is rendered inline in the cycle feed.
	case session.PhaseBreak:
		if m.form != nil {
			// Review and plan prompts render inline in the cycle feed.
		} else if m.confirm != "" {
			b.WriteString(m.confirmBox())
		} else if m.editPlanForm != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("EDIT PLAN — CYCLE %d", m.cycle)) + "\n\n")
			b.WriteString(m.editPlanForm.View())
		} else if m.editForm != nil {
			b.WriteString(sectionStyle.Render("EDIT SESSION PLAN") + "\n\n")
			b.WriteString(m.editForm.View())
		} else {
			b.WriteString(faintStyle.Render(fmt.Sprintf("Up next: work cycle %d", st.Cycle)) + "\n")
		}
	case session.PhaseDebrief:
		b.WriteString(sectionStyle.Render("DEBRIEF") + "\n\n")
		b.WriteString(m.form.View())
	}
	return b.String()
}

// footerView is the sticky bottom key-hint bar (plus any notice).
func (m *Model) footerView() string {
	var b strings.Builder
	if m.notice != "" {
		b.WriteString(errStyle.Render(m.notice) + "\n")
	}
	var help string
	if m.notes != nil {
		help = "ctrl+s: save · esc: cancel · ctrl+c: quit"
	} else if m.askAnother {
		help = "y/enter: start another cycle · n/esc: end session"
	} else {
		switch m.phase {
		case session.PhasePrepare:
			help = "tab/enter: next · shift+tab: back · enter on last field: begin · ctrl+c: quit"
		case session.PhasePlan:
			help = "enter: save plan · ctrl+c: quit"
		case session.PhaseWork:
			switch {
			case m.confirm == "session":
				help = "y/enter: end session · n/esc: cancel"
			case m.confirm == "phase":
				help = "y/enter: end phase · n/esc: cancel"
			case m.editPlanForm != nil:
				help = "tab/enter: next · shift+tab: back · enter on last field: save plan · esc: cancel · ctrl+c: quit"
			case m.editForm != nil:
				help = "tab/enter: next · shift+tab: back · enter on last field: save session · esc: cancel · ctrl+c: quit"
			default:
				help = "q: quit (resume later) · x: end phase · X: end session · n: notes · e: edit plan · E: edit session · ctrl+c: quit"
			}
		case session.PhaseReview:
			help = "y/n: yes/no · enter: save review · ctrl+c: quit"
		case session.PhaseBreak:
			switch {
			case m.form != nil && m.breakReviewPending():
				help = "y/n: yes/no · enter: save review · ctrl+c: quit"
			case m.form != nil:
				help = "enter: save plan · ctrl+c: quit"
			case m.confirm == "session":
				help = "y/enter: end session · n/esc: cancel"
			case m.confirm == "phase":
				help = "y/enter: end phase · n/esc: cancel"
			case m.editPlanForm != nil:
				help = "tab/enter: next · shift+tab: back · enter on last field: save plan · esc: cancel · ctrl+c: quit"
			case m.editForm != nil:
				help = "tab/enter: next · shift+tab: back · enter on last field: save session · esc: cancel · ctrl+c: quit"
			default:
				help = "q: quit (resume later) · x: end phase · X: end session · n: notes · e: edit plan · E: edit session · ctrl+c: quit"
			}
		case session.PhaseDebrief:
			help = "tab/enter: next · shift+tab: back · enter on last field: finish · ctrl+c: quit"
		case session.PhaseDone:
			help = "q: quit"
		}
	}
	b.WriteString(helpStyle.Render(help) + "\n")
	return b.String()
}

func (m *Model) cycleFeed() string {
	var blocks []string
	st := m.status
	breakShown := false
	underBreak := -1
	if st.Phase == session.PhaseBreak && m.breakReviewPending() {
		underBreak = m.reviewCycle() - 1
	}
	for i, cyc := range m.state.Cycles {
		n := i + 1
		// The break precedes the upcoming cycle, so it appears just before it.
		if st.Phase == session.PhaseBreak && st.Cycle == n {
			blocks = append(blocks, m.breakBlock())
			breakShown = true
		}
		if i == underBreak {
			// The cycle awaiting review is shown under the break until closed off.
			continue
		}
		var block strings.Builder
		if st.Phase == session.PhaseWork && st.Cycle == n {
			if bar := m.activePhaseBar(); bar != "" {
				block.WriteString(bar + "\n")
			}
		}
		reviewHere := (st.Phase == session.PhaseReview && st.Cycle == n && cyc.Review == nil)
		if reviewHere {
			block.WriteString(m.reviewQuestionView(i, cyc))
			block.WriteString(notesBlock(cyc.Plan.Notes, false))
		} else {
			block.WriteString(m.cycleHeadline(i, cyc) + "\n")
			active := (st.Phase == session.PhaseWork || st.Phase == session.PhaseReview) && st.Cycle == n ||
				(st.Phase == session.PhaseBreak && st.Cycle == n+1 && cyc.Review == nil)
			if m.notes != nil && n == m.notesCycle() {
				block.WriteString(m.notes.View() + "\n")
			} else {
				block.WriteString(notesBlock(cyc.Plan.Notes, !active))
			}
		}
		blocks = append(blocks, strings.TrimRight(block.String(), "\n"))
	}
	if st.Phase == session.PhaseBreak && !breakShown {
		blocks = append(blocks, m.breakBlock())
	}
	if underBreak >= 0 && underBreak < len(m.state.Cycles) {
		cyc := m.state.Cycles[underBreak]
		var block strings.Builder
		block.WriteString(m.reviewQuestionView(underBreak, cyc))
		block.WriteString(notesBlock(cyc.Plan.Notes, false))
		blocks = append(blocks, strings.TrimRight(block.String(), "\n"))
	}
	// Remaining cycles from the session quota are shown as upcoming placeholders.
	hasPlanPrompt := m.form != nil && (st.Phase == session.PhasePlan ||
		(st.Phase == session.PhaseBreak && !m.breakReviewPending()))
	upper := m.state.Prepare.Cycles
	if hasPlanPrompt && upper < st.Cycle {
		upper = st.Cycle
	}
	for n := len(m.state.Cycles) + 1; n <= upper; n++ {
		if hasPlanPrompt && n == st.Cycle {
			line := workPhaseStyle.Render(fmt.Sprintf("CYCLE %d: [plan] ", n)) + m.form.fields[0].input.View()
			if m.form.errMsg != "" {
				line += "\n" + errStyle.Render("error: "+m.form.errMsg)
			}
			blocks = append(blocks, line)
		} else {
			blocks = append(blocks, faintStyle.Render(fmt.Sprintf("CYCLE %d: []", n)))
		}
	}
	if finish := m.state.EstimatedFinish(m.now); !finish.IsZero() {
		blocks = append(blocks, faintStyle.Render("finish: "+finish.Local().Format("3:04pm")))
	}
	if len(blocks) == 0 {
		return ""
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

func (m *Model) cycleHeadline(i int, cyc session.Cycle) string {
	n := i + 1
	st := m.status
	switch {
	case st.Phase == session.PhaseWork && st.Cycle == n:
		return workPhaseStyle.Render(fmt.Sprintf("CYCLE %d: [work] %s", n, cyc.Plan.Target))
	case st.Phase == session.PhaseBreak && st.Cycle == n+1 && cyc.Review == nil:
		return workPhaseStyle.Render(fmt.Sprintf("CYCLE %d: [review] %s", n, cyc.Plan.Target))
	case st.Phase == session.PhaseReview && st.Cycle == n && cyc.Review == nil:
		return workPhaseStyle.Render(fmt.Sprintf("CYCLE %d: review", n))
	case cyc.Review != nil:
		mark := "not done"
		if cyc.Review.CompletedTarget {
			mark = "done"
		}
		return faintStyle.Render(fmt.Sprintf("CYCLE %d: [%s] %s", n, mark, cyc.Plan.Target))
	case st.Phase == session.PhaseBreak && st.Cycle == n:
		return faintStyle.Render(fmt.Sprintf("CYCLE %d: [next] %s", n, cyc.Plan.Target))
	default:
		return faintStyle.Render(fmt.Sprintf("CYCLE %d: planned", n))
	}
}

// phaseTimeLeft returns the remaining time in the current timed phase
// (e.g. "28m30s").
func (m *Model) phaseTimeLeft() string {
	return timeLeft(m.status.PhaseEndsAt.Sub(m.now))
}

// reviewQuestionView renders the inline review question for a cycle:
// CYCLE N: did you "target"? yes no
func (m *Model) reviewQuestionView(i int, cyc session.Cycle) string {
	checked := m.form != nil && m.form.boolean(0)
	yesStyle, noStyle := toggleOffStyle, toggleOnStyle
	if checked {
		yesStyle, noStyle = toggleOnStyle, toggleOffStyle
	}
	return workPhaseStyle.Render(fmt.Sprintf("CYCLE %d: did you %q? ", i+1, cyc.Plan.Target)) +
		yesStyle.Render("yes") + " " + noStyle.Render("no") + "\n"
}

// breakBlock renders the break row with the phase bar directly above it.
func (m *Model) breakBlock() string {
	line := breakPhaseStyle.Render("BREAK")
	if bar := m.activePhaseBar(); bar != "" {
		return bar + "\n" + line
	}
	return line
}

// activePhaseBar renders a 60-character progress bar for the running work or
// break phase (empty when no clock is running).
func (m *Model) activePhaseBar() string {
	st := m.status
	if st.Phase != session.PhaseWork && st.Phase != session.PhaseBreak {
		return ""
	}
	remaining := st.PhaseEndsAt.Sub(m.now)
	if remaining < 0 {
		remaining = 0
	}
	total := st.WorkDuration
	style := workPhaseStyle
	if st.Phase == session.PhaseBreak {
		total = st.BreakDuration
		style = breakPhaseStyle
	}
	if total <= 0 {
		total = 1
	}
	elapsed := total - remaining
	if elapsed < 0 {
		elapsed = 0
	}
	frac := float64(elapsed) / float64(total)
	if frac > 1 {
		frac = 1
	}
	filled := int(frac * 60)
	return style.Render(strings.Repeat("#", filled) + strings.Repeat("-", 60-filled) + " " + m.phaseTimeLeft())
}

// fieldLine renders "  label: value" in the same style as the session header
// (a faint lowercase label followed by a colon and the value). Empty values
// render nothing.
func fieldLine(label, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return faintStyle.Render(label+": ") + valueStyle.Render(value) + "\n"
}

// notesBlock writes the cycle's notes directly below its headline, without a
// label prefix. Past/upcoming notes are grayed.
func notesBlock(notes string, muted bool) string {
	text := strings.TrimRight(notes, "\n")
	if strings.TrimSpace(text) == "" {
		return ""
	}
	style := valueStyle
	if muted {
		style = faintStyle
	}
	var b strings.Builder
	for _, line := range strings.Split(text, "\n") {
		b.WriteString(style.Render(line) + "\n")
	}
	return b.String()
}

// fieldLineMuted renders a label: value line entirely in gray (planned cycle
// shown during a break).
func fieldLineMuted(label, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return faintStyle.Render(label+": "+value) + "\n"
}

func (m *Model) contentWidth() int {
	if m.width <= 0 {
		return 70
	}
	w := m.width - 4
	if w > 80 {
		w = 80
	}
	return w
}

func (m *Model) confirmBox() string {
	var b strings.Builder
	if m.confirm == "session" {
		b.WriteString(sectionStyle.Render("END SESSION?") + "\n\n")
		b.WriteString("  End this work session and go to debrief?\n")
		return b.String()
	}
	b.WriteString(sectionStyle.Render("END PHASE?") + "\n\n")
	if m.phase == session.PhaseBreak {
		b.WriteString("  End this break early?\n")
	} else {
		b.WriteString("  End this work phase early and go to review?\n")
	}
	return b.String()
}
