package tui

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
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

	phase    session.Phase
	cycle    int
	form     *form
	noteForm *form
	editForm *form
	confirm  string // "", "phase", or "session"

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
				return m, nil
			case "e":
				m.editForm = m.newEditPrepareForm()
				m.noteForm = nil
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
				return m, nil
			case "e":
				m.editForm = m.newEditPrepareForm()
				m.noteForm = nil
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
		m.confirm = ""
		keepForm := m.form != nil && prevPhase == session.PhaseBreak &&
			m.status.Phase == session.PhasePlan && m.status.Cycle == m.cycle+1
		m.phase = m.status.Phase
		m.cycle = m.status.Cycle
		if !keepForm {
			m.form = m.formFor(m.phase)
		}
		if ring && prevPhase != m.phase {
			go m.bell("Frog")
		}
	}
	if m.phase == session.PhaseBreak && m.form != nil && len(m.state.Cycles) > m.cycle {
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
		energy, err := m.form.integer(4)
		if err != nil {
			m.form.errMsg = err.Error()
			return nil
		}
		morale, err := m.form.integer(5)
		if err != nil {
			m.form.errMsg = err.Error()
			return nil
		}
		cmd = session.RecordReview{
			ID:    id,
			Cycle: m.cycle,
			Review: session.Review{
				CompletedTarget: m.form.boolean(0),
				Noteworthy:      m.form.text(1),
				Distractions:    m.form.text(2),
				Improve:         m.form.text(3),
				Energy:          energy,
				Morale:          morale,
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
	cmd := session.RecordNote{ID: m.app.ID(), Cycle: m.cycle, Text: text, At: at}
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
		if len(m.state.Cycles) == m.cycle {
			return m.planForm()
		}
		return nil
	case session.PhaseReview:
		return newForm([]fieldSpec{
			{fieldBool, "Completed cycle's target? (y/n or space)"},
			{fieldText, "Anything noteworthy?"},
			{fieldText, "Any distractions?"},
			{fieldText, "Things to improve for next cycle?"},
			{fieldInt, "Energy"},
			{fieldInt, "Morale"},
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
	var b strings.Builder
	st := m.status

	header := "megawork"
	switch st.Phase {
	case session.PhasePrepare:
		header += " — prepare"
	case session.PhasePlan:
		header += fmt.Sprintf(" — cycle %d · plan", st.Cycle)
	case session.PhaseWork:
		header += fmt.Sprintf(" — cycle %d · work", st.Cycle)
	case session.PhaseReview:
		header += fmt.Sprintf(" — cycle %d · review", st.Cycle)
	case session.PhaseBreak:
		header += fmt.Sprintf(" — cycle %d · break", st.Cycle)
	case session.PhaseDebrief:
		header += " — debrief"
	case session.PhaseDone:
		header += " — complete"
	}
	b.WriteString(titleStyle.Render(header) + "\n\n")

	switch st.Phase {
	case session.PhasePrepare:
		b.WriteString(sectionStyle.Render("PREPARE") + "\n")
		b.WriteString(faintStyle.Render("What do you want to accomplish in this work session?") + "\n\n")
		b.WriteString(m.form.View())
		b.WriteString(helpStyle.Render("tab/enter: next · shift+tab: back · enter on last field: begin · ctrl+c: quit"))
	case session.PhasePlan:
		b.WriteString(m.goalBox())
		b.WriteString(m.notesBox(st.Cycle - 1))
		b.WriteString(sectionStyle.Render(fmt.Sprintf("PLAN — CYCLE %d", st.Cycle)) + "\n\n")
		b.WriteString(m.form.View())
		b.WriteString(helpStyle.Render("tab/enter: next · shift+tab: back · enter on last field: start cycle · ctrl+c: quit"))
	case session.PhaseWork:
		b.WriteString(m.timerView())
		b.WriteString(m.goalBox())
		b.WriteString(m.currentPlanBox())
		b.WriteString(m.notesBox(st.Cycle))
		if m.confirm != "" {
			b.WriteString(m.confirmBox())
		} else if m.editForm != nil {
			b.WriteString(sectionStyle.Render("EDIT SETUP") + "\n\n")
			b.WriteString(m.editForm.View())
			b.WriteString(helpStyle.Render("tab/enter: next · shift+tab: back · enter on last field: save · esc: cancel · ctrl+c: quit"))
		} else if m.noteForm != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("ADD NOTE — CYCLE %d", st.Cycle)) + "\n\n")
			b.WriteString(m.noteForm.View())
			b.WriteString(helpStyle.Render("enter: save note · esc: cancel · ctrl+c: quit"))
		} else {
			b.WriteString(helpStyle.Render("q: quit (resume later) · x: end phase · X: end session · n: add note · e: edit setup · ctrl+c: quit"))
		}
	case session.PhaseReview:
		b.WriteString(m.goalBox())
		b.WriteString(m.currentPlanBox())
		b.WriteString(m.notesBox(st.Cycle))
		b.WriteString(sectionStyle.Render(fmt.Sprintf("REVIEW — CYCLE %d", st.Cycle)) + "\n\n")
		b.WriteString(m.form.View())
		b.WriteString(helpStyle.Render("tab/enter: next · shift+tab: back · enter on last field: save review and start break · ctrl+c: quit"))
	case session.PhaseBreak:
		b.WriteString(m.timerView())
		b.WriteString(m.goalBox())
		b.WriteString(m.currentPlanBox())
		b.WriteString(m.notesBox(st.Cycle))
		if m.form != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("PLAN — CYCLE %d", st.Cycle+1)) + "\n\n")
			b.WriteString(m.form.View())
			b.WriteString(helpStyle.Render("tab/enter: next · shift+tab: back · enter on last field: save plan · ctrl+c: quit"))
		} else if m.confirm != "" {
			b.WriteString(m.confirmBox())
		} else if m.editForm != nil {
			b.WriteString(sectionStyle.Render("EDIT SETUP") + "\n\n")
			b.WriteString(m.editForm.View())
			b.WriteString(helpStyle.Render("tab/enter: next · shift+tab: back · enter on last field: save · esc: cancel · ctrl+c: quit"))
		} else if m.noteForm != nil {
			b.WriteString(sectionStyle.Render(fmt.Sprintf("ADD NOTE — CYCLE %d", st.Cycle)) + "\n\n")
			b.WriteString(m.noteForm.View())
			b.WriteString(helpStyle.Render("enter: save note · esc: cancel · ctrl+c: quit"))
		} else {
			b.WriteString(faintStyle.Render(fmt.Sprintf("Up next: work cycle %d", st.Cycle+1)) + "\n\n")
			b.WriteString(helpStyle.Render("q: quit (resume later) · x: end phase · X: end session · n: add note · e: edit setup · ctrl+c: quit"))
		}
	case session.PhaseDebrief:
		b.WriteString(m.sessionNotesBox())
		b.WriteString(sectionStyle.Render("DEBRIEF") + "\n\n")
		b.WriteString(m.form.View())
		b.WriteString(helpStyle.Render("tab/enter: next · shift+tab: back · enter on last field: finish · ctrl+c: quit"))
	case session.PhaseDone:
		b.WriteString(m.summaryView())
		b.WriteString(helpStyle.Render("q: quit"))
	}

	if m.notice != "" {
		b.WriteString("\n" + errStyle.Render(m.notice))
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

func (m *Model) goalBox() string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("SESSION GOAL") + "\n")
	b.WriteString("  " + m.state.Prepare.Goal + "\n")
	if m.state.Prepare.Done != "" {
		b.WriteString(valueStyle.Render("  Done when: ") + m.state.Prepare.Done + "\n")
	}
	b.WriteString("\n")
	return b.String()
}

func (m *Model) currentPlanBox() string {
	n := len(m.state.Cycles)
	if n == 0 {
		return ""
	}
	cyc := m.state.Cycles[n-1]
	var b strings.Builder
	b.WriteString(sectionStyle.Render(fmt.Sprintf("CYCLE %d TARGET", n)) + "\n")
	b.WriteString("  " + cyc.Plan.Target + "\n")
	if cyc.Plan.GetStarted != "" {
		b.WriteString(valueStyle.Render("  How to start: ") + cyc.Plan.GetStarted + "\n")
	}
	if cyc.Plan.Hazards != "" {
		b.WriteString(valueStyle.Render("  Hazards: ") + cyc.Plan.Hazards + "\n")
	}
	b.WriteString(valueStyle.Render(fmt.Sprintf("  Energy %d · Morale %d", cyc.Plan.Energy, cyc.Plan.Morale)) + "\n\n")
	return b.String()
}

func (m *Model) confirmBox() string {
	var b strings.Builder
	if m.confirm == "session" {
		b.WriteString(sectionStyle.Render("END SESSION?") + "\n\n")
		b.WriteString("  End this work session and go to debrief?\n\n")
		b.WriteString(helpStyle.Render("y/enter: end session · n/esc: cancel"))
		return b.String()
	}
	b.WriteString(sectionStyle.Render("END PHASE?") + "\n\n")
	if m.phase == session.PhaseBreak {
		b.WriteString("  End this break early?\n\n")
	} else {
		b.WriteString("  End this work phase early and go to review?\n\n")
	}
	b.WriteString(helpStyle.Render("y/enter: end phase · n/esc: cancel"))
	return b.String()
}

func (m *Model) notesBox(cycle int) string {
	if cycle < 1 || cycle > len(m.state.Cycles) {
		return ""
	}
	notes := m.state.Cycles[cycle-1].Notes
	if len(notes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(sectionStyle.Render(fmt.Sprintf("NOTES — CYCLE %d", cycle)) + "\n")
	for _, n := range notes {
		b.WriteString("  • " + n.Text + "\n")
	}
	b.WriteString("\n")
	return b.String()
}

// sessionNotesBox lists every note across all cycles, for debrief and summary.
func (m *Model) sessionNotesBox() string {
	has := false
	for _, cyc := range m.state.Cycles {
		if len(cyc.Notes) > 0 {
			has = true
			break
		}
	}
	if !has {
		return ""
	}
	var b strings.Builder
	b.WriteString(sectionStyle.Render("NOTES") + "\n")
	for i, cyc := range m.state.Cycles {
		for _, n := range cyc.Notes {
			b.WriteString(valueStyle.Render(fmt.Sprintf("  c%d ", i+1)) + n.Text + "\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}

func (m *Model) timerView() string {
	st := m.status
	remaining := st.PhaseEndsAt.Sub(m.now)
	if remaining < 0 {
		remaining = 0
	}
	total := st.WorkDuration
	if st.Phase == session.PhaseBreak {
		total = st.BreakDuration
	}
	elapsed := total - remaining
	if elapsed < 0 {
		elapsed = 0
	}

	secs := int(math.Ceil(remaining.Seconds()))
	clock := fmt.Sprintf("%02d:%02d", secs/60, secs%60)
	return clockStyle.Render(clock) + "\n" +
		progressBar(elapsed, total, m.contentWidth()) + "\n\n"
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
	return progressStyle.Render(strings.Repeat("█", filled) + strings.Repeat("░", width-filled))
}

func (m *Model) summaryView() string {
	var b strings.Builder
	b.WriteString(m.goalBox())
	b.WriteString(sectionStyle.Render("CYCLES") + "\n")
	for i, cyc := range m.state.Cycles {
		mark := "[ ]"
		if cyc.Review != nil && cyc.Review.CompletedTarget {
			mark = "[x]"
		}
		line := fmt.Sprintf("  %d. %s %s", i+1, mark, cyc.Plan.Target)
		if cyc.Review != nil {
			line += fmt.Sprintf("  (energy %d, morale %d)", cyc.Review.Energy, cyc.Review.Morale)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")
	b.WriteString(m.sessionNotesBox())
	b.WriteString(sectionStyle.Render("DEBRIEF") + "\n")
	d := m.state.Debrief
	for _, kv := range []struct{ k, v string }{
		{"Done", d.Done},
		{"Compared to normal", d.Compare},
		{"Bogged down", d.Bogged},
		{"Went well", d.WentWell},
		{"Takeaways", d.Takeaways},
	} {
		if kv.v != "" {
			b.WriteString(valueStyle.Render("  "+kv.k+": ") + kv.v + "\n")
		}
	}
	b.WriteString("\n")
	return b.String()
}
