package tui

import (
	"fmt"
	"io"
	"os"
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
		cycles, err := m.form.integer(5)
		if err != nil {
			m.form.errMsg = err.Error()
			return nil
		}
		cmd = session.PrepareSession{
			ID: id,
			Prepare: session.Prepare{
				Goal:   m.form.text(0),
				Why:    m.form.text(1),
				Done:   m.form.text(2),
				Risks:  m.form.text(3),
				Notes:  m.form.text(4),
				Cycles: cycles,
			},
			WorkDuration:  m.app.WorkDuration,
			BreakDuration: m.app.BreakDuration,
			At:            at,
		}
	case session.PhasePlan:
		cmd = session.PlanCycle{
			ID:    id,
			Cycle: len(m.state.Cycles) + 1,
			Plan: session.Plan{
				Target:     m.form.text(0),
				GetStarted: m.form.text(1),
			},
			At: at,
		}
	case session.PhaseBreak:
		if m.breakReviewPending() {
			cmd = session.RecordReview{
				ID:    id,
				Cycle: m.reviewCycle(),
				Review: session.Review{
					CompletedTarget: m.form.boolean(0),
					Noteworthy:      m.form.text(1),
					Distractions:    m.form.text(2),
					Improve:         m.form.text(3),
				},
				At: at,
			}
		} else {
			cmd = session.PlanCycle{
				ID:    id,
				Cycle: len(m.state.Cycles) + 1,
				Plan: session.Plan{
					Target:     m.form.text(0),
					GetStarted: m.form.text(1),
				},
				At: at,
			}
		}
	case session.PhaseReview:
		cmd = session.RecordReview{
			ID:    id,
			Cycle: m.reviewCycle(),
			Review: session.Review{
				CompletedTarget: m.form.boolean(0),
				Noteworthy:      m.form.text(1),
				Distractions:    m.form.text(2),
				Improve:         m.form.text(3),
			},
			At: at,
		}
	case session.PhaseDebrief:
		cmd = session.RecordDebrief{
			ID: id,
			Debrief: session.Debrief{
				Done:      m.form.text(0),
				Compare:   m.form.text(1),
				Bogged:    m.form.text(2),
				WentWell:  m.form.text(3),
				Takeaways: m.form.text(4),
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
			// More cycles were planned at setup; go straight to the next plan.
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

func (m *Model) openNotes() {
	ta := textarea.New()
	ta.Prompt = ""
	ta.Placeholder = "session notes…"
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.SetValue(m.state.Prepare.Notes)
	ta.SetWidth(m.contentWidth())
	ta.SetHeight(6)
	ta.Focus()
	m.notes = &ta
}

func (m *Model) saveNotes() tea.Cmd {
	at := time.Now()
	text := strings.TrimRight(m.notes.Value(), "\n")
	if err := m.app.Send(session.EditNotes{ID: m.app.ID(), Text: text, At: at}); err != nil {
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
	f.fields[1].input.SetValue(p.GetStarted)
	return f
}

func (m *Model) newEditPrepareForm() *form {
	p := m.state.Prepare
	f := m.prepareForm()
	for i, v := range []string{p.Goal, p.Why, p.Done, p.Risks, p.Notes} {
		if v != "" {
			f.fields[i].input.SetValue(v)
		}
	}
	if p.Cycles > 0 {
		f.fields[5].input.SetValue(fmt.Sprintf("%d", p.Cycles))
	}
	return f
}

func (m *Model) submitEditPlan() tea.Cmd {
	at := time.Now()
	cmd := session.EditPlan{
		ID:    m.app.ID(),
		Cycle: m.cycle,
		Plan: session.Plan{
			Target:     m.editPlanForm.text(0),
			GetStarted: m.editPlanForm.text(1),
		},
		At: at,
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
	cycles, err := m.editForm.integer(5)
	if err != nil {
		m.editForm.errMsg = err.Error()
		return nil
	}
	cmd := session.EditPrepare{
		ID: m.app.ID(),
		Prepare: session.Prepare{
			Goal:   m.editForm.text(0),
			Why:    m.editForm.text(1),
			Done:   m.editForm.text(2),
			Risks:  m.editForm.text(3),
			Notes:  m.editForm.text(4),
			Cycles: cycles,
		},
		At: at,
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
		{fieldBool, "Completed cycle's target? (y/n or space)"},
		{fieldText, "Anything noteworthy?"},
		{fieldText, "Any distractions?"},
		{fieldText, "Things to improve for next cycle?"},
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
			{fieldText, "How did this compare to my normal work output?"},
			{fieldText, "Did I get bogged down? Where?"},
			{fieldText, "What went well? How can I replicate this in the future?"},
			{fieldText, "Any other takeaways? Lessons to share with others?"},
		})
	}
	return nil
}

func (m *Model) prepareForm() *form {
	f := newForm([]fieldSpec{
		{fieldText, "What am I trying to accomplish?"},
		{fieldText, "Why is this important and valuable?"},
		{fieldText, "How will I know this is complete?"},
		{fieldText, "Any risks / hazards? Potential distractions, procrastination, etc."},
		{fieldText, "Anything else noteworthy?"},
		{fieldInt, "How many cycles?"},
	})
	f.fields[5].input.SetValue("1")
	return f
}

func (m *Model) planForm() *form {
	return newForm([]fieldSpec{
		{fieldText, "What am I trying to accomplish this cycle?"},
		{fieldText, "How will I get started?"},
	})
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
		b.WriteString(titleStyle.Render(fmt.Sprintf("SESSION %d", m.app.SessionNumber())) + "  " + faintStyle.Render("(finish prepare below)") + "\n")
	} else {
		b.WriteString(titleStyle.Render(fmt.Sprintf("SESSION %d: ", m.app.SessionNumber())) + valueStyle.Render(goal) + "\n")
	}
	for _, kv := range []struct{ k, v string }{
		{"done when", m.state.Prepare.Done},
		{"why", m.state.Prepare.Why},
		{"risks", m.state.Prepare.Risks},
	} {
		if strings.TrimSpace(kv.v) == "" {
			continue
		}
		b.WriteString(faintStyle.Render("  "+kv.k+": ") + valueStyle.Render(kv.v) + "\n")
	}
	// Notes are session-level scratch text; render them multi-line.
	if notes := strings.TrimRight(m.state.Prepare.Notes, "\n"); strings.TrimSpace(notes) != "" {
		lines := strings.Split(notes, "\n")
		if len(lines) == 1 {
			b.WriteString(faintStyle.Render("  notes: ") + valueStyle.Render(lines[0]) + "\n")
		} else {
			b.WriteString(faintStyle.Render("  notes:") + "\n")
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
	var b strings.Builder
	if m.status.Phase == session.PhaseDone {
		b.WriteString(m.debriefFeed())
	}
	b.WriteString(m.cycleFeed())
	return b.String()
}

// inputView renders the active input/composer (form, note, edit, confirmation,
// or the break "Up next" line). It is pinned to the bottom above the key hints.
func (m *Model) inputView() string {
	if m.notes != nil {
		var b strings.Builder
		b.WriteString(sectionStyle.Render("NOTES") + "\n")
		b.WriteString(m.notes.View())
		return b.String()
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
		b.WriteString(sectionStyle.Render("PREPARE") + "\n")
		b.WriteString(faintStyle.Render("What do you want to accomplish in this work session?") + "\n\n")
		b.WriteString(m.form.View())
	case session.PhasePlan:
		b.WriteString(sectionStyle.Render(fmt.Sprintf("CYCLE %d - PLAN", st.Cycle)) + "\n\n")
		b.WriteString(m.form.View())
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
		b.WriteString(sectionStyle.Render(fmt.Sprintf("REVIEW — CYCLE %d", st.Cycle)) + "\n\n")
		b.WriteString(m.form.View())
	case session.PhaseBreak:
		if m.form != nil {
			if m.breakReviewPending() {
				b.WriteString(sectionStyle.Render(fmt.Sprintf("REVIEW — CYCLE %d", m.reviewCycle())) + "\n\n")
			} else {
				b.WriteString(sectionStyle.Render(fmt.Sprintf("CYCLE %d - PLAN", st.Cycle)) + "\n\n")
			}
			b.WriteString(m.form.View())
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
			help = "tab/enter: next · shift+tab: back · enter on last field: start cycle · ctrl+c: quit"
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
			help = "tab/enter: next · shift+tab: back · enter on last field: save review and start break · ctrl+c: quit"
		case session.PhaseBreak:
			switch {
			case m.form != nil:
				help = "tab/enter: next · shift+tab: back · enter on last field: save plan · ctrl+c: quit"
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
	for i, cyc := range m.state.Cycles {
		n := i + 1
		// The break precedes the upcoming cycle, so it appears just before it.
		if st.Phase == session.PhaseBreak && st.Cycle == n {
			blocks = append(blocks, breakPhaseStyle.Render("BREAK: "+m.phaseTimeLeft()))
			breakShown = true
		}
		var block strings.Builder
		block.WriteString(m.cycleHeadline(i, cyc) + "\n")
		switch {
		case st.Phase == session.PhaseWork && st.Cycle == n:
			block.WriteString(fieldLine("start", cyc.Plan.GetStarted))
		case st.Phase == session.PhaseBreak && st.Cycle == n+1 && cyc.Review == nil:
			block.WriteString(fieldLine("start", cyc.Plan.GetStarted))
		case st.Phase == session.PhaseReview && st.Cycle == n:
			block.WriteString(fieldLine("target", cyc.Plan.Target))
			block.WriteString(fieldLine("start", cyc.Plan.GetStarted))
		case st.Phase == session.PhaseBreak && st.Cycle == n:
			block.WriteString(fieldLineMuted("start", cyc.Plan.GetStarted))
		}
		blocks = append(blocks, strings.TrimRight(block.String(), "\n"))
	}
	if st.Phase == session.PhaseBreak && !breakShown {
		blocks = append(blocks, breakPhaseStyle.Render("BREAK: "+m.phaseTimeLeft()))
	}
	// Remaining cycles from the session quota are shown as upcoming placeholders.
	if quota := m.state.Prepare.Cycles; quota > 0 {
		for n := len(m.state.Cycles) + 1; n <= quota; n++ {
			blocks = append(blocks, faintStyle.Render(fmt.Sprintf("CYCLE %d: []", n)))
		}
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
		return workPhaseStyle.Render(fmt.Sprintf("CYCLE %d: [work:%s] %s", n, m.phaseTimeLeft(), cyc.Plan.Target))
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

// fieldLine renders "  label: value" in the same style as the session header
// (a faint lowercase label followed by a colon and the value). Empty values
// render nothing.
func fieldLine(label, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return faintStyle.Render(label+": ") + valueStyle.Render(value) + "\n"
}

// fieldLineMuted renders a label: value line entirely in gray (planned cycle
// shown during a break).
func fieldLineMuted(label, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return faintStyle.Render(label+": "+value) + "\n"
}

func (m *Model) debriefFeed() string {
	var b strings.Builder
	d := m.state.Debrief
	wrote := false
	for _, kv := range []struct{ k, v string }{
		{"done", d.Done},
		{"compared to normal", d.Compare},
		{"bogged down", d.Bogged},
		{"went well", d.WentWell},
		{"takeaways", d.Takeaways},
	} {
		if strings.TrimSpace(kv.v) == "" {
			continue
		}
		if !wrote {
			b.WriteString(sectionStyle.Render("DEBRIEF") + "\n")
			wrote = true
		}
		b.WriteString(fieldLine(kv.k, kv.v))
	}
	if wrote {
		b.WriteString("\n")
	}
	return b.String()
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
