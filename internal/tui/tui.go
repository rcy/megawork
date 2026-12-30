package tui

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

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
	noteForm     *form
	editForm     *form
	editPlanForm *form
	confirm      string // "", "phase", or "session"

	width, height int
	notice        string
	bell          func(string)

	statusOut      io.Writer
	reportedStatus string
	reportedTitle  string
	scroll         int // lines scrolled up from the bottom of the feed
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
		if m.form != nil {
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
		switch msg.String() {
		case "up", "ctrl+p":
			if m.scroll > 0 {
				m.scroll--
			}
			return m, nil
		case "down", "ctrl+n":
			m.scroll++
			return m, nil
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
		if m.noteForm != nil {
			if msg.String() == "esc" {
				m.noteForm = nil
				return m, nil
			}
			submitted, cmd := m.noteForm.Update(msg)
			if submitted {
				return m, m.submitNote()
			}
			return m, cmd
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
				m.noteForm = m.newNoteForm()
				m.editForm = nil
				m.editPlanForm = nil
				return m, nil
			case "e":
				m.editPlanForm = m.newEditPlanForm()
				m.noteForm = nil
				m.editForm = nil
				return m, nil
			case "E":
				m.editForm = m.newEditPrepareForm()
				m.noteForm = nil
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
				m.noteForm = m.newNoteForm()
				m.editForm = nil
				m.editPlanForm = nil
				return m, nil
			case "e":
				m.editPlanForm = m.newEditPlanForm()
				m.noteForm = nil
				m.editForm = nil
				return m, nil
			case "E":
				m.editForm = m.newEditPrepareForm()
				m.noteForm = nil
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
		m.noteForm = nil
		m.editForm = nil
		m.editPlanForm = nil
		m.confirm = ""
		m.scroll = 0
		keepForm := m.form != nil && prevPhase == session.PhaseBreak &&
			m.status.Phase == session.PhasePlan && m.status.Cycle == m.cycle
		m.phase = m.status.Phase
		m.cycle = m.status.Cycle
		if !keepForm {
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
	var cmd evoke.Command

	switch m.phase {
	case session.PhasePrepare:
		cmd = session.PrepareSession{
			ID: id,
			Prepare: session.Prepare{
				Goal:       m.form.text(0),
				Why:        m.form.text(1),
				Done:       m.form.text(2),
				Risks:      m.form.text(3),
				Measurable: m.form.text(4),
				Notes:      m.form.text(5),
			},
			WorkDuration:  m.app.WorkDuration,
			BreakDuration: m.app.BreakDuration,
			At:            at,
		}
	case session.PhasePlan, session.PhaseBreak:
		energy, err := m.form.integer(3)
		if err != nil {
			m.form.errMsg = err.Error()
			return nil
		}
		morale, err := m.form.integer(4)
		if err != nil {
			m.form.errMsg = err.Error()
			return nil
		}
		cmd = session.PlanCycle{
			ID:    id,
			Cycle: len(m.state.Cycles) + 1,
			Plan: session.Plan{
				Target:     m.form.text(0),
				GetStarted: m.form.text(1),
				Hazards:    m.form.text(2),
				Energy:     energy,
				Morale:     morale,
			},
			At: at,
		}
	case session.PhaseReview:
		cmd = session.RecordReview{
			ID:    id,
			Cycle: m.cycle,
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
	return m.refresh(at, false)
}

func (m *Model) newNoteForm() *form {
	return newForm([]fieldSpec{{fieldText, "Note"}})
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
	f.fields[2].input.SetValue(p.Hazards)
	if p.Energy > 0 {
		f.fields[3].input.SetValue(strconv.Itoa(p.Energy))
	}
	if p.Morale > 0 {
		f.fields[4].input.SetValue(strconv.Itoa(p.Morale))
	}
	return f
}

func (m *Model) newEditPrepareForm() *form {
	p := m.state.Prepare
	f := m.prepareForm()
	for i, v := range []string{p.Goal, p.Why, p.Done, p.Risks, p.Measurable, p.Notes} {
		if v != "" {
			f.fields[i].input.SetValue(v)
		}
	}
	return f
}

func (m *Model) submitEditPlan() tea.Cmd {
	at := time.Now()
	energy, err := m.editPlanForm.integer(3)
	if err != nil {
		m.editPlanForm.errMsg = err.Error()
		return nil
	}
	morale, err := m.editPlanForm.integer(4)
	if err != nil {
		m.editPlanForm.errMsg = err.Error()
		return nil
	}
	cmd := session.EditPlan{
		ID:    m.app.ID(),
		Cycle: m.cycle,
		Plan: session.Plan{
			Target:     m.editPlanForm.text(0),
			GetStarted: m.editPlanForm.text(1),
			Hazards:    m.editPlanForm.text(2),
			Energy:     energy,
			Morale:     morale,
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
	cmd := session.EditPrepare{
		ID: m.app.ID(),
		Prepare: session.Prepare{
			Goal:       m.editForm.text(0),
			Why:        m.editForm.text(1),
			Done:       m.editForm.text(2),
			Risks:      m.editForm.text(3),
			Measurable: m.editForm.text(4),
			Notes:      m.editForm.text(5),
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

func (m *Model) submitNote() tea.Cmd {
	at := time.Now()
	text := m.noteForm.text(0)
	if text == "" {
		m.noteForm.errMsg = "note is required"
		return nil
	}
	cmd := session.RecordNote{ID: m.app.ID(), Cycle: m.cycle, Phase: m.phase, Text: text, At: at}
	if err := m.app.Send(cmd); err != nil {
		m.noteForm.errMsg = err.Error()
		return nil
	}
	m.noteForm = nil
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

func (m *Model) formFor(phase session.Phase) *form {
	switch phase {
	case session.PhasePrepare:
		return m.prepareForm()
	case session.PhasePlan:
		return m.planForm()
	case session.PhaseBreak:
		if len(m.state.Cycles) < m.cycle {
			return m.planForm()
		}
		return nil
	case session.PhaseReview:
		return newForm([]fieldSpec{
			{fieldBool, "Completed cycle's target? (y/n or space)"},
			{fieldText, "Anything noteworthy?"},
			{fieldText, "Any distractions?"},
			{fieldText, "Things to improve for next cycle?"},
		})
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
	return newForm([]fieldSpec{
		{fieldText, "What am I trying to accomplish?"},
		{fieldText, "Why is this important and valuable?"},
		{fieldText, "How will I know this is complete?"},
		{fieldText, "Any risks / hazards? Potential distractions, procrastination, etc."},
		{fieldText, "Is this concrete / measurable or subjective / ambiguous?"},
		{fieldText, "Anything else noteworthy?"},
	})
}

func (m *Model) planForm() *form {
	return newForm([]fieldSpec{
		{fieldText, "What am I trying to accomplish this cycle?"},
		{fieldText, "How will I get started?"},
		{fieldText, "Any hazards present?"},
		{fieldInt, "Energy"},
		{fieldInt, "Morale"},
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
			maxOffset := len(lines) - avail
			offset := m.scroll
			if offset < 0 {
				offset = 0
			}
			if offset > maxOffset {
				offset = maxOffset
			}
			lines = lines[offset : offset+avail]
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

// sessionNotes returns a flat "NOTES" section listing every note across all
// cycles, with a muted (cycle phase) provenance tag. Notes belong to the
// session, not a single cycle, so they live under the session header.
func (m *Model) sessionNotes() string {
	var entries []session.Note
	for _, cyc := range m.state.Cycles {
		entries = append(entries, cyc.Notes...)
	}
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(sectionStyle.Render("NOTES") + "\n")
	for _, n := range entries {
		tag := fmt.Sprintf("c%d %s", n.Cycle, n.Phase)
		b.WriteString("  " + faintStyle.Render(tag+": ") + valueStyle.Render(n.Text) + "\n")
	}
	b.WriteString(faintStyle.Render(strings.Repeat("─", m.contentWidth())) + "\n")
	return b.String()
}

// headerView is the sticky top: session plan (the active phase lives in the
// feed below and the prompt/form at the top of the scroll area).
func (m *Model) headerView() string {
	var b strings.Builder

	goal := strings.TrimSpace(m.state.Prepare.Goal)
	b.WriteString(titleStyle.Render(fmt.Sprintf("SESSION %d", m.app.SessionNumber())))
	if goal == "" {
		b.WriteString("  " + faintStyle.Render("(finish prepare below)"))
	}
	b.WriteString("\n")
	for _, kv := range []struct{ k, v string }{
		{"goal", m.state.Prepare.Goal},
		{"done when", m.state.Prepare.Done},
		{"why", m.state.Prepare.Why},
		{"risks", m.state.Prepare.Risks},
		{"measurable", m.state.Prepare.Measurable},
		{"notes", m.state.Prepare.Notes},
	} {
		if strings.TrimSpace(kv.v) == "" {
			continue
		}
		b.WriteString(faintStyle.Render("  "+kv.k+": ") + valueStyle.Render(kv.v) + "\n")
	}
	suffix := "  ↑/↓ · C-p/C-n: scroll"
	dashes := m.contentWidth() - ansi.StringWidth(suffix)
	if dashes < 1 {
		dashes = 1
	}
	b.WriteString(faintStyle.Render(strings.Repeat("─", dashes)+suffix) + "\n")
	return b.String()
}

// bodyView renders the scrollable feed: the session-level notes list first,
// then cycles (reverse chronological). On the done screen the debrief comes
// after the notes and before the cycles.
func (m *Model) bodyView() string {
	var b strings.Builder
	b.WriteString(m.phaseBar())
	b.WriteString(m.sessionNotes())
	if m.status.Phase == session.PhaseDone {
		b.WriteString(m.debriefFeed())
	}
	b.WriteString(m.cycleFeed())
	return b.String()
}

// inputView renders the active input/composer (form, note, edit, confirmation,
// or the break "Up next" line). It is pinned to the bottom above the key hints.
func (m *Model) inputView() string {
	var b strings.Builder
	st := m.status

	switch st.Phase {
	case session.PhasePrepare:
		b.WriteString(sectionStyle.Render("PREPARE") + "\n")
		b.WriteString(faintStyle.Render("What do you want to accomplish in this work session?") + "\n\n")
		b.WriteString(m.form.View())
	case session.PhasePlan:
		b.WriteString(sectionStyle.Render(fmt.Sprintf("PLAN — CYCLE %d", st.Cycle)) + "\n\n")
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
		} else if m.noteForm != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("ADD NOTE — CYCLE %d", st.Cycle)) + "\n\n")
			b.WriteString(m.noteForm.View())
		}
	case session.PhaseReview:
		b.WriteString(sectionStyle.Render(fmt.Sprintf("REVIEW — CYCLE %d", st.Cycle)) + "\n\n")
		b.WriteString(m.form.View())
	case session.PhaseBreak:
		if m.form != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("PLAN — CYCLE %d", st.Cycle)) + "\n\n")
			b.WriteString(m.form.View())
		} else if m.confirm != "" {
			b.WriteString(m.confirmBox())
		} else if m.editPlanForm != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("EDIT PLAN — CYCLE %d", m.cycle)) + "\n\n")
			b.WriteString(m.editPlanForm.View())
		} else if m.editForm != nil {
			b.WriteString(sectionStyle.Render("EDIT SESSION PLAN") + "\n\n")
			b.WriteString(m.editForm.View())
		} else if m.noteForm != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("ADD NOTE — CYCLE %d", st.Cycle)) + "\n\n")
			b.WriteString(m.noteForm.View())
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
		case m.noteForm != nil:
			help = "enter: save note · esc: cancel · ctrl+c: quit"
		default:
			help = "q: quit (resume later) · x: end phase · X: end session · n: add note · e: edit plan · E: edit session · ctrl+c: quit"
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
		case m.noteForm != nil:
			help = "enter: save note · esc: cancel · ctrl+c: quit"
		default:
			help = "q: quit (resume later) · x: end phase · X: end session · n: add note · e: edit plan · E: edit session · ctrl+c: quit"
		}
	case session.PhaseDebrief:
		help = "tab/enter: next · shift+tab: back · enter on last field: finish · ctrl+c: quit"
	case session.PhaseDone:
		help = "q: quit"
	}
	b.WriteString(helpStyle.Render(help) + "\n")
	return b.String()
}

func (m *Model) cycleFeed() string {
	if len(m.state.Cycles) == 0 {
		return ""
	}
	var b strings.Builder
	for i := len(m.state.Cycles) - 1; i >= 0; i-- {
		cyc := m.state.Cycles[i]
		n := i + 1
		muted := !m.isCurrentCycle(n)

		if i != len(m.state.Cycles)-1 {
			b.WriteString(m.cycleDivider())
		}
		b.WriteString(m.cycleHeadline(i, cyc) + "\n")
		b.WriteString(m.chatLine(muted, "PLAN", "target: "+cyc.Plan.Target))
		var details []string
		if cyc.Plan.GetStarted != "" {
			details = append(details, "start: "+cyc.Plan.GetStarted)
		}
		if cyc.Plan.Hazards != "" {
			details = append(details, "hazards: "+cyc.Plan.Hazards)
		}
		details = append(details, fmt.Sprintf("energy %d", cyc.Plan.Energy), fmt.Sprintf("morale %d", cyc.Plan.Morale))
		b.WriteString(m.chatContinuation(muted, strings.Join(details, " · ")))
		if cyc.Review != nil {
			mark := "[ ] target not completed"
			if cyc.Review.CompletedTarget {
				mark = "[x] target completed"
			}
			b.WriteString(m.chatLine(muted, "REVIEW", mark))
			for _, kv := range []struct{ k, v string }{
				{"noteworthy", cyc.Review.Noteworthy},
				{"distractions", cyc.Review.Distractions},
				{"improve", cyc.Review.Improve},
			} {
				if kv.v != "" {
					b.WriteString(m.chatContinuation(muted, kv.k+": "+kv.v))
				}
			}
		}
	}
	return b.String()
}

// cycleDivider separates consecutive cycles in the feed.
func (m *Model) cycleDivider() string {
	return faintStyle.Render(strings.Repeat("─", m.contentWidth())) + "\n"
}

// isCurrentCycle reports whether cycle n is the one currently driving the UI
// (the running work/break cycle, or the cycle being planned/reviewed).
func (m *Model) isCurrentCycle(n int) bool {
	return m.status.Cycle == n
}

// cycleHeadline renders "CYCLE N - WORK - 23m [bar]" (or BREAK/REVIEW/PLANNED/DONE).
func (m *Model) cycleHeadline(i int, cyc session.Cycle) string {
	n := i + 1
	st := m.status
	switch {
	case st.Phase == session.PhaseWork && st.Cycle == n:
		return workPhaseStyle.Render(fmt.Sprintf("CYCLE %d - WORK", n))
	case st.Phase == session.PhaseBreak && st.Cycle == n:
		return breakPhaseStyle.Render(fmt.Sprintf("CYCLE %d - BREAK", n))
	case st.Phase == session.PhaseReview && st.Cycle == n && cyc.Review == nil:
		return workPhaseStyle.Render(fmt.Sprintf("CYCLE %d - REVIEW", n))
	case cyc.Review != nil:
		return faintStyle.Render(fmt.Sprintf("CYCLE %d - DONE", n))
	default:
		return faintStyle.Render(fmt.Sprintf("CYCLE %d - PLANNED", n))
	}
}

// phaseBar renders the current work/break countdown as a standalone bar above
// the cycle list (empty outside work/break).
func (m *Model) phaseBar() string {
	st := m.status
	if st.Phase != session.PhaseWork && st.Phase != session.PhaseBreak {
		return ""
	}
	remaining := st.PhaseEndsAt.Sub(m.now)
	if remaining < 0 {
		remaining = 0
	}
	left := minutesLeft(remaining)
	total := st.WorkDuration
	label := "WORK"
	style := workPhaseStyle
	if st.Phase == session.PhaseBreak {
		total = st.BreakDuration
		label = "BREAK"
		style = breakPhaseStyle
	}
	elapsed := total - remaining
	if elapsed < 0 {
		elapsed = 0
	}
	bar := progressBar(elapsed, total, 20)
	return style.Render(fmt.Sprintf("%s %s [%s]", label, left, bar)) + "\n\n"
}

// chatLine renders a feed message with a fixed-width label gutter. The label
// and padding are styled separately so muted (gray) rendering never re-styles
// another style's escape codes, which keeps columns aligned.
func (m *Model) chatLine(muted bool, label, text string) string {
	ls := sectionStyle
	if muted {
		ls = faintStyle
		text = faintStyle.Render(text)
	}
	gutter := ls.Render(label) + strings.Repeat(" ", m.labelGutter()-len(label))
	return "  " + gutter + " " + text + "\n"
}

func (m *Model) chatContinuation(muted bool, text string) string {
	ts := valueStyle
	if muted {
		ts = faintStyle
	}
	return "  " + strings.Repeat(" ", m.labelGutter()) + " " + ts.Render(text) + "\n"
}

// labelGutter is the fixed width reserved for feed labels (PLAN/NOTE/REVIEW).
func (m *Model) labelGutter() int {
	return 8
}

func (m *Model) debriefFeed() string {
	var b strings.Builder
	d := m.state.Debrief
	wrote := false
	for _, kv := range []struct{ k, v string }{
		{"Done", d.Done},
		{"Compared to normal", d.Compare},
		{"Bogged down", d.Bogged},
		{"Went well", d.WentWell},
		{"Takeaways", d.Takeaways},
	} {
		if kv.v == "" {
			continue
		}
		if !wrote {
			b.WriteString(sectionStyle.Render("DEBRIEF") + "\n")
			wrote = true
		}
		b.WriteString(m.chatLine(false, strings.ToUpper(kv.k), kv.v))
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

func progressBar(elapsed, total time.Duration, width int) string {
	if width < 10 {
		width = 10
	}
	if total <= 0 {
		total = 1
	}
	frac := float64(elapsed) / float64(total)
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	filled := int(frac * float64(width))
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}
