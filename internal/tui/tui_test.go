package tui

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"megawork/internal/app"
	"megawork/internal/session"
)

func TestTickReschedules(t *testing.T) {
	a, err := app.Open(t.TempDir(), session.DefaultWorkDuration, session.DefaultBreakDuration)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	_, cmd := m.Update(tickMsg(time.Now()))
	if cmd == nil {
		t.Fatal("tickMsg should schedule the next tick")
	}
}

func TestPrepareSubmitAdvancesToPlan(t *testing.T) {
	a, err := app.Open(t.TempDir(), session.DefaultWorkDuration, session.DefaultBreakDuration)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	if m.phase != session.PhasePrepare {
		t.Fatalf("initial phase = %v, want prepare", m.phase)
	}
	m.form.fields[0].input.SetValue("ship it")
	m.submit()
	if m.form.errMsg != "" {
		t.Fatalf("submit error: %s", m.form.errMsg)
	}
	if m.phase != session.PhasePlan {
		t.Fatalf("phase after prepare = %v, want plan", m.phase)
	}
	if m.cycle != 1 {
		t.Fatalf("cycle after prepare = %d, want 1", m.cycle)
	}
}

func TestPlanFormRequiresTarget(t *testing.T) {
	a, err := app.Open(t.TempDir(), session.DefaultWorkDuration, session.DefaultBreakDuration)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.submit()

	m.submit()
	if m.form.errMsg == "" {
		t.Fatal("expected validation error for empty target")
	}
	if m.phase != session.PhasePlan {
		t.Fatalf("phase = %v, want still plan", m.phase)
	}
}

func TestFullCycleFlow(t *testing.T) {
	work := 10 * time.Second
	brk := 50 * time.Millisecond
	a, err := app.Open(t.TempDir(), work, brk)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	view := func() {
		if s := m.View(); s == "" {
			t.Fatal("empty view")
		}
	}

	// Prepare
	view()
	m.form.fields[0].input.SetValue("ship megawork")
	m.form.fields[1].input.SetValue("1")
	m.submit()
	if m.form.errMsg != "" || m.phase != session.PhasePlan || m.cycle != 1 {
		t.Fatalf("after prepare: err=%q phase=%v cycle=%d", m.form.errMsg, m.phase, m.cycle)
	}

	// Plan cycle 1
	view()
	planForm := m.form
	planForm.fields[0].input.SetValue("write tui")
	m.submit()
	if planForm.errMsg != "" || m.phase != session.PhaseWork || m.cycle != 1 {
		t.Fatalf("after plan 1: err=%q phase=%v cycle=%d", planForm.errMsg, m.phase, m.cycle)
	}
	view()

	// Work timer runs out -> review
	m.refresh(time.Now().Add(work+time.Second), false)
	if m.phase != session.PhaseReview || m.cycle != 1 {
		t.Fatalf("after work: phase=%v cycle=%d", m.phase, m.cycle)
	}
	view()

	// Review cycle 1
	reviewForm := m.form
	reviewForm.fields[0].checked = true
	reviewForm.fields[1].input.SetValue("noteworthy")
	m.submit()
	if reviewForm.errMsg != "" || m.phase != session.PhaseBreak || m.cycle != 2 {
		t.Fatalf("after review 1: err=%q phase=%v cycle=%d", reviewForm.errMsg, m.phase, m.cycle)
	}
	if !m.askAnother || m.form != nil {
		t.Fatalf("expected another-cycle prompt after review (ask=%v form=%v)", m.askAnother, m.form)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.form == nil {
		t.Fatal("expected plan form at the start of the break")
	}
	view()

	// Plan cycle 2 during the break
	planForm2 := m.form
	planForm2.fields[0].input.SetValue("second cycle")
	m.submit()
	if planForm2.errMsg != "" || m.phase != session.PhaseBreak || m.cycle != 2 {
		t.Fatalf("after plan 2 during break: err=%q phase=%v cycle=%d", planForm2.errMsg, m.phase, m.cycle)
	}
	if m.form != nil {
		t.Fatal("expected break timer after planning next cycle")
	}
	view()

	// Break runs out -> straight to work cycle 2
	m.refresh(time.Now().Add(work+brk+100*time.Millisecond), false)
	if m.phase != session.PhaseWork || m.cycle != 2 {
		t.Fatalf("after break: phase=%v cycle=%d, want work cycle 2", m.phase, m.cycle)
	}
	view()

	// End session with 'X' during work (requires confirmation)
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	if m.phase != session.PhaseWork || m.confirm != "session" {
		t.Fatalf("after X: phase=%v confirm=%q, want work with session confirmation", m.phase, m.confirm)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.phase != session.PhaseDebrief {
		t.Fatalf("after end: phase=%v", m.phase)
	}
	view()

	// Debrief
	debriefForm := m.form
	debriefForm.fields[0].input.SetValue("did things")
	m.submit()
	if debriefForm.errMsg != "" || m.phase != session.PhaseDone {
		t.Fatalf("after debrief: err=%q phase=%v", debriefForm.errMsg, m.phase)
	}
	view()
}

func TestPlanFormPreservedWhenBreakEnds(t *testing.T) {
	work := 10 * time.Second
	brk := 20 * time.Millisecond
	a, err := app.Open(t.TempDir(), work, brk)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.submit()

	m.refresh(time.Now().Add(work+time.Second), false)
	if m.phase != session.PhaseReview {
		t.Fatalf("phase = %v, want review", m.phase)
	}
	m.form.fields[0].checked = true
	m.submit()
	if m.phase != session.PhaseBreak || !m.askAnother {
		t.Fatalf("phase=%v ask=%v, want ask after review", m.phase, m.askAnother)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.form == nil {
		t.Fatal("expected plan form after accepting another cycle")
	}

	m.form.fields[0].input.SetValue("draft plan")
	form := m.form
	m.refresh(time.Now().Add(work+brk+time.Second), false)
	if m.phase != session.PhasePlan || m.cycle != 2 {
		t.Fatalf("phase=%v cycle=%d, want plan cycle 2", m.phase, m.cycle)
	}
	if m.form != form || m.form.fields[0].input.Value() != "draft plan" {
		t.Fatal("plan form input was lost when the break ended")
	}
}

func TestResumeMidWork(t *testing.T) {
	dir := t.TempDir()
	a, err := app.Open(dir, 10*time.Millisecond, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	m := New(a)
	m.bell = func(string) {}
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.submit()
	id := a.ID()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)

	// Work time has elapsed while closed; reopening lands in review.
	b, err := app.Open(dir, time.Minute, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.ID() != id {
		t.Fatalf("did not resume session: got %v want %v", b.ID(), id)
	}
	m2 := New(b)
	m2.bell = func(string) {}
	if m2.phase != session.PhaseBreak || m2.cycle != 2 {
		t.Fatalf("resumed phase=%v cycle=%d, want break before cycle 2", m2.phase, m2.cycle)
	}
}

func TestOSCFormat(t *testing.T) {
	if got, want := oscStatus("working", "24m left"), "\x1b]7501;state=working:app=megawork:msg=MjRtIGxlZnQ=\x1b\\"; got != want {
		t.Fatalf("oscStatus = %q, want %q", got, want)
	}
	if got, want := oscTitle("24m work"), "\x1b]0;24m work\x07"; got != want {
		t.Fatalf("oscTitle = %q, want %q", got, want)
	}
	if got := oscTitle("a\x1b]0;b\nc"); got != "\x1b]0;a]0;bc\x07" {
		t.Fatalf("oscTitle sanitization = %q", got)
	}
	if got := minutesLeft(30 * time.Minute); got != "30m" {
		t.Fatalf("minutesLeft(30m) = %q", got)
	}
	if got := minutesLeft(29*time.Minute + time.Second); got != "30m" {
		t.Fatalf("minutesLeft(29m1s) = %q", got)
	}
	if got := minutesLeft(-time.Second); got != "0m" {
		t.Fatalf("minutesLeft(-1s) = %q", got)
	}
}

func TestStatusAndTitleOSC7501(t *testing.T) {
	work := 30 * time.Minute
	brk := 10 * time.Minute
	a, err := app.Open(t.TempDir(), work, brk)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	var out bytes.Buffer
	m.statusOut = &out
	m.Init()
	want := oscStatus("blocked", "prepare") + oscTitle("prepare")
	if got := out.String(); got != want {
		t.Fatalf("initial status = %q, want %q", got, want)
	}

	// Prepare -> plan: still blocked but message changes.
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.submit()
	want += oscStatus("blocked", "plan cycle 1") + oscTitle("plan")
	if got := out.String(); got != want {
		t.Fatalf("after prepare = %q, want %q", got, want)
	}

	// Plan -> work: working with minutes remaining in status message and title.
	m.form.fields[0].input.SetValue("target")
	m.submit()
	want += oscStatus("working", "30m left") + oscTitle("30m work")
	if got := out.String(); got != want {
		t.Fatalf("after plan = %q, want %q", got, want)
	}

	// A tick that crosses a minute boundary updates both message and title.
	m.refresh(m.now.Add(time.Minute), false)
	want += oscStatus("working", "29m left") + oscTitle("29m work")
	if got := out.String(); got != want {
		t.Fatalf("after one minute = %q, want %q", got, want)
	}

	// Work timer ends -> review requires input -> blocked.
	m.refresh(m.now.Add(work), false)
	want += oscStatus("blocked", "review cycle 1") + oscTitle("review")
	if got := out.String(); got != want {
		t.Fatalf("after work expiry = %q, want %q", got, want)
	}

	// Review -> break prompts to start another cycle; still blocked.
	m.form.fields[0].checked = true
	m.submit()
	want += oscStatus("blocked", "plan next cycle") + oscTitle("break")
	if got := out.String(); got != want {
		t.Fatalf("after review = %q, want %q", got, want)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})

	// Planning next cycle during break leaves the timer running -> working.
	m.form.fields[0].input.SetValue("next")
	m.submit()
	want += oscStatus("working", "break 40m left") + oscTitle("40m break")
	if got := out.String(); got != want {
		t.Fatalf("after plan during break = %q, want %q", got, want)
	}

	// Ending session -> debrief needs input -> blocked.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	want += oscStatus("blocked", "debrief") + oscTitle("debrief")
	if got := out.String(); got != want {
		t.Fatalf("after end = %q, want %q", got, want)
	}

	// Debrief -> done, then quit clears status and title.
	m.form.fields[0].input.SetValue("done")
	m.submit()
	want += oscStatus("done", "session complete") + oscTitle("done")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	want += oscClear() + oscTitle("")
	if got := out.String(); got != want {
		t.Fatalf("after debrief/quit = %q, want %q", got, want)
	}
}

func TestScratchNotesDuringWorkAndLater(t *testing.T) {
	work := 10 * time.Second
	brk := 10 * time.Minute
	a, err := app.Open(t.TempDir(), work, brk)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.statusOut = io.Discard
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.submit()
	if m.phase != session.PhaseWork {
		t.Fatalf("phase = %v, want work", m.phase)
	}

	// n opens the scratch notes editor.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.notes == nil {
		t.Fatal("expected notes editor after pressing n")
	}
	m.notes.SetValue("first line\nsecond line")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if m.notes != nil {
		t.Fatal("expected notes editor to close after save")
	}
	if m.state.Prepare.Notes != "first line\nsecond line" {
		t.Fatalf("notes = %q", m.state.Prepare.Notes)
	}
	if v := m.View(); !strings.Contains(v, "notes:") || !strings.Contains(v, "first line") || !strings.Contains(v, "second line") {
		t.Fatalf("work view missing notes:\n%s", v)
	}

	// esc cancels edits without changing the notes.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m.notes.SetValue("discard")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.notes != nil {
		t.Fatal("expected esc to close notes editor")
	}
	if m.state.Prepare.Notes != "first line\nsecond line" {
		t.Fatalf("cancel should not change notes: %q", m.state.Prepare.Notes)
	}

	// Erasing all text clears the notes.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m.notes.SetValue("")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if m.state.Prepare.Notes != "" {
		t.Fatalf("notes should be cleared, got %q", m.state.Prepare.Notes)
	}
	if strings.Contains(m.View(), "notes:") {
		t.Fatalf("empty notes should not be shown:\n%s", m.View())
	}

	// Re-add and confirm it persists into later phases.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m.notes.SetValue("first note")
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})

	m.refresh(time.Now().Add(work+time.Second), false)
	if m.phase != session.PhaseBreak {
		t.Fatalf("phase = %v, want break", m.phase)
	}
	if v := m.View(); !strings.Contains(v, "first note") {
		t.Fatalf("break view missing note:\n%s", v)
	}

	m.form.fields[0].checked = true
	m.submit()
	if m.phase != session.PhaseBreak || !m.askAnother {
		t.Fatalf("phase=%v ask=%v, want ask after review", m.phase, m.askAnother)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.form == nil {
		t.Fatal("expected plan form after accepting another cycle")
	}
	if v := m.View(); !strings.Contains(v, "first note") {
		t.Fatalf("break view missing note:\n%s", v)
	}

	m.form.fields[0].input.SetValue("next")
	m.submit()
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.phase != session.PhaseDebrief {
		t.Fatalf("phase = %v, want debrief", m.phase)
	}
	if v := m.View(); !strings.Contains(v, "first note") {
		t.Fatalf("debrief view missing note:\n%s", v)
	}

	m.form.fields[0].input.SetValue("done")
	m.submit()
	if m.phase != session.PhaseDone {
		t.Fatalf("phase = %v, want done", m.phase)
	}
	if v := m.View(); !strings.Contains(v, "first note") {
		t.Fatalf("summary view missing note:\n%s", v)
	}
}

func TestEditPrepareDuringWork(t *testing.T) {
	work := 10 * time.Minute
	a, err := app.Open(t.TempDir(), work, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.statusOut = io.Discard
	m.form.fields[0].input.SetValue("old goal")
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.submit()
	if m.phase != session.PhaseWork {
		t.Fatalf("phase = %v, want work", m.phase)
	}

	// e opens the cycle plan edit form; E opens the session plan edit form.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if m.editPlanForm == nil {
		t.Fatal("expected cycle plan edit form after pressing e")
	}
	if m.editForm != nil {
		t.Fatal("e should not open the session plan form")
	}
	if m.phase != session.PhaseWork {
		t.Fatalf("phase after e = %v, want still work", m.phase)
	}
	if got := m.editPlanForm.fields[0].input.Value(); got != "target" {
		t.Fatalf("prefilled target = %q, want target", got)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.editPlanForm != nil {
		t.Fatal("expected esc to cancel plan edit form")
	}

	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'E'}})
	if m.editForm == nil {
		t.Fatal("expected session plan edit form after pressing E")
	}
	if m.phase != session.PhaseWork {
		t.Fatalf("phase after E = %v, want still work", m.phase)
	}
	if got := m.editForm.fields[0].input.Value(); got != "old goal" {
		t.Fatalf("prefilled goal = %q, want old goal", got)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.editForm != nil {
		t.Fatal("expected esc to cancel session plan edit form")
	}

	// Edit the cycle plan and save.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m.editPlanForm.fields[0].input.SetValue("")
	m.submitEditPlan()
	if m.editPlanForm == nil || m.editPlanForm.errMsg == "" {
		t.Fatal("expected empty target to be rejected")
	}
	m.editPlanForm.fields[0].input.SetValue("revised target")
	m.editPlanForm.fields[1].input.SetValue("revised start")
	m.submitEditPlan()
	if m.editPlanForm != nil {
		t.Fatal("expected plan edit form to close after save")
	}
	if got := m.state.Cycles[0].Plan.Target; got != "revised target" {
		t.Fatalf("cycle target = %q, want revised target", got)
	}
	if m.phase != session.PhaseWork {
		t.Fatalf("phase = %v, want work", m.phase)
	}
	if v := m.View(); !strings.Contains(v, "revised target") {
		t.Fatalf("view missing revised target:\n%s", v)
	}

	// Edit the session plan and save.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'E'}})
	m.editForm.fields[0].input.SetValue("")
	m.submitEditPrepare()
	if m.editForm == nil || m.editForm.errMsg == "" {
		t.Fatal("expected empty goal to be rejected")
	}
	m.editForm.fields[0].input.SetValue("new goal")
	m.editForm.fields[1].input.SetValue("3")
	m.editForm.fields[2].input.SetValue("new notes")
	m.submitEditPrepare()
	if m.editForm != nil {
		t.Fatal("expected session edit form to close after save")
	}
	if m.state.Prepare.Goal != "new goal" || m.state.Prepare.Cycles != 3 || m.state.Prepare.Notes != "new notes" {
		t.Fatalf("prepare = %+v", m.state.Prepare)
	}
	if m.phase != session.PhaseWork {
		t.Fatalf("phase = %v, want work", m.phase)
	}
	if v := m.View(); !strings.Contains(v, "new goal") {
		t.Fatalf("view missing edited goal:\n%s", v)
	}

	// X asks for confirmation; n cancels, y ends the whole session.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	if m.confirm != "session" || m.phase != session.PhaseWork {
		t.Fatalf("after X: confirm=%q phase=%v, want session confirmation in work", m.confirm, m.phase)
	}
	if v := m.View(); !strings.Contains(v, "END SESSION?") {
		t.Fatalf("view missing confirmation prompt:\n%s", v)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.confirm != "" || m.phase != session.PhaseWork {
		t.Fatalf("after n: confirm=%q phase=%v, want work without confirmation", m.confirm, m.phase)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.phase != session.PhaseDebrief {
		t.Fatalf("phase after x = %v, want debrief", m.phase)
	}
}

func TestEndPhaseKey(t *testing.T) {
	work := 10 * time.Minute
	a, err := app.Open(t.TempDir(), work, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.statusOut = io.Discard
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.submit()
	if m.phase != session.PhaseWork {
		t.Fatalf("phase = %v, want work", m.phase)
	}

	// x asks to end the current phase; n cancels.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	if m.confirm != "phase" || m.phase != session.PhaseWork {
		t.Fatalf("after x: confirm=%q phase=%v", m.confirm, m.phase)
	}
	if v := m.View(); !strings.Contains(v, "END PHASE?") {
		t.Fatalf("view missing END PHASE prompt:\n%s", v)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.confirm != "" || m.phase != session.PhaseWork {
		t.Fatalf("after n: confirm=%q phase=%v", m.confirm, m.phase)
	}

	// x then y ends work early; the break starts immediately.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.phase != session.PhaseBreak || m.cycle != 2 {
		t.Fatalf("after ending work phase: phase=%v cycle=%d, want break before cycle 2", m.phase, m.cycle)
	}
	if len(m.state.Cycles) != 1 || m.state.Cycles[0].WorkEndedAt.IsZero() {
		t.Fatalf("state did not record early work end: %+v", m.state.Cycles)
	}
}

func TestFeedShowsOnlyCurrentCycle(t *testing.T) {
	a, err := app.Open(t.TempDir(), session.DefaultWorkDuration, session.DefaultBreakDuration)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	now := time.Now()
	m := New(a)
	m.bell = func(string) {}
	m.statusOut = io.Discard
	m.state.Prepare.Goal = "ship the chat ui"
	m.state.Prepare.Notes = "note 1\nnote 2"
	var cycles []session.Cycle
	for i := 0; i < 10; i++ {
		cyc := session.Cycle{
			Plan: session.Plan{Target: fmt.Sprintf("target %d", i+1), GetStarted: "start"},
		}
		if i < 9 {
			cyc.Review = &session.Review{CompletedTarget: true}
		}
		cycles = append(cycles, cyc)
	}
	m.state.Cycles = cycles
	m.now = now
	m.phase = session.PhaseWork
	m.cycle = 10
	m.status = session.Status{
		Phase:         session.PhaseWork,
		Cycle:         10,
		PhaseEndsAt:   now.Add(10 * time.Minute),
		WorkDuration:  30 * time.Minute,
		BreakDuration: 10 * time.Minute,
	}
	m.width, m.height = 80, 14

	v := m.View()
	lines := strings.Split(strings.TrimRight(v, "\n"), "\n")
	for _, want := range []string{"SESSION", "ship the chat ui"} {
		if !strings.Contains(v, want) {
			t.Fatalf("sticky header missing %q:\n%s", want, v)
		}
	}
	if !strings.Contains(lines[len(lines)-1], "ctrl+c: quit") {
		t.Fatalf("footer keys not pinned to bottom:\n%s", v)
	}

	body := m.bodyView()
	if !strings.Contains(body, "CYCLE 10: [work:10m0s] target 10") {
		t.Fatalf("current cycle headline missing from the feed:\n%s", body)
	}
	if strings.Contains(body, "target: target 10") {
		t.Fatalf("target attribute should be removed (shown on headline):\n%s", body)
	}
	if strings.Contains(body, "[") && strings.Contains(body, "#") {
		t.Fatalf("progress bar should be removed:\n%s", body)
	}
	if !strings.Contains(body, "CYCLE 1: [done] target 1") || !strings.Contains(body, "CYCLE 9: [done] target 9") {
		t.Fatalf("past cycles should show target and done marker:\n%s", body)
	}
	if strings.Index(body, "CYCLE 1: [done] target 1") > strings.Index(body, "CYCLE 10: [work:") {
		t.Fatalf("cycles should be in ascending order:\n%s", body)
	}
	if !strings.Contains(body, "start: start") {
		t.Fatalf("active cycle attributes missing:\n%s", body)
	}
	if strings.Contains(body, "energy:") || strings.Contains(body, "morale:") {
		t.Fatalf("energy/morale should not be rendered:\n%s", body)
	}
	// Notes render in the session header, not in the cycle feed.
	if !strings.Contains(m.headerView(), "notes:") || !strings.Contains(m.headerView(), "note 1") || !strings.Contains(m.headerView(), "note 2") {
		t.Fatalf("scratch notes missing from the session header:\n%s", m.headerView())
	}
	if strings.Contains(body, "notes:") {
		t.Fatalf("notes should not be in the cycle feed:\n%s", body)
	}

	// Pressing n opens the notes editor, anchored above the key hints.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.notes == nil {
		t.Fatal("expected notes editor after pressing n")
	}
	withInput := m.View()
	lines = strings.Split(strings.TrimRight(withInput, "\n"), "\n")
	if !strings.Contains(lines[len(lines)-1], "ctrl+c: quit") {
		t.Fatalf("footer missing with notes editor:\n%s", withInput)
	}
	if !strings.Contains(withInput, "note 1") {
		t.Fatalf("notes editor should be prefilled:\n%s", withInput)
	}
}

func TestBreakCycleOrdering(t *testing.T) {
	work := 10 * time.Second
	brk := 20 * time.Minute
	a, err := app.Open(t.TempDir(), work, brk)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.statusOut = io.Discard
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.submit()
	m.form.fields[0].input.SetValue("cycle 1")
	m.submit()

	// End work into review, save review -> break with next plan form.
	m.refresh(time.Now().Add(work+time.Second), false)
	m.form.fields[0].checked = true
	m.submit()
	if m.phase != session.PhaseBreak || !m.askAnother {
		t.Fatalf("phase=%v ask=%v, want ask after review", m.phase, m.askAnother)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.form == nil {
		t.Fatal("expected plan form after accepting another cycle")
	}

	// Plan cycle 2 during the break.
	m.form.fields[0].input.SetValue("cycle 2")
	m.form.fields[1].input.SetValue("start 2")
	m.submit()
	if m.phase != session.PhaseBreak {
		t.Fatalf("phase = %v, want break", m.phase)
	}

	v := m.View()
	// Cycles are ascending: done cycle 1, then BREAK, then planned cycle 2.
	iDone := strings.Index(v, "CYCLE 1: [done] cycle 1")
	iBar := strings.Index(v, "BREAK: 20m")
	iPlanned := strings.Index(v, "CYCLE 2: [next] cycle 2")
	if iDone < 0 || iBar < 0 || iPlanned < 0 {
		t.Fatalf("missing expected rows:\n%s", v)
	}
	if iDone > iBar || iBar > iPlanned {
		t.Fatalf("expected order: done cycle, BREAK, planned cycle:\n%s", v)
	}
	// The planned cycle shows its plan items (all gray during break).
	if strings.Contains(v, "target: cycle 2") || !strings.Contains(v, "start: start 2") {
		t.Fatalf("planned cycle attributes wrong during break:\n%s", v)
	}
	if strings.Contains(v, "energy:") || strings.Contains(v, "morale:") {
		t.Fatalf("energy/morale should not be rendered:\n%s", v)
	}
}

func TestReviewDeclineAnotherCycleEndsSession(t *testing.T) {
	work := 10 * time.Second
	a, err := app.Open(t.TempDir(), work, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.statusOut = io.Discard
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.submit()
	m.refresh(time.Now().Add(work+time.Second), false)
	m.form.fields[0].checked = true
	m.submit()
	if !m.askAnother {
		t.Fatal("expected another-cycle prompt after review")
	}
	if v := m.View(); !strings.Contains(v, "START ANOTHER CYCLE?") {
		t.Fatalf("view missing another-cycle prompt:\n%s", v)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.askAnother {
		t.Fatal("prompt should close after answering n")
	}
	if m.phase != session.PhaseDebrief {
		t.Fatalf("phase = %v, want debrief", m.phase)
	}
}

func TestSessionCycleQuota(t *testing.T) {
	work := 10 * time.Second
	brk := 20 * time.Minute
	a, err := app.Open(t.TempDir(), work, brk)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.statusOut = io.Discard
	m.form.fields[0].input.SetValue("goal")
	m.form.fields[1].input.SetValue("1")
	m.form.fields[1].input.SetValue("2")
	m.submit()
	if m.form.errMsg != "" {
		t.Fatalf("prepare error: %s", m.form.errMsg)
	}
	if got := m.state.Prepare.Cycles; got != 2 {
		t.Fatalf("cycles = %d, want 2", got)
	}
	// All planned cycles are shown as upcoming placeholders before they're planned.
	if v := m.View(); !strings.Contains(v, "CYCLE 1: []") || !strings.Contains(v, "CYCLE 2: []") {
		t.Fatalf("upcoming placeholders missing:\n%s", v)
	}

	m.form.fields[0].input.SetValue("cycle 1")
	m.submit()
	if v := m.View(); !strings.Contains(v, "CYCLE 1: [work:") || !strings.Contains(v, "CYCLE 2: []") {
		t.Fatalf("work view missing future placeholder:\n%s", v)
	}

	// Work ends -> break with review form.
	m.refresh(time.Now().Add(work+time.Second), false)
	if m.phase != session.PhaseBreak || !m.breakReviewPending() {
		t.Fatalf("phase=%v pendingReview=%v, want break with review", m.phase, m.breakReviewPending())
	}
	m.form.fields[0].checked = true
	m.submit()
	// One of two cycles done: no prompt, go straight to planning cycle 2.
	if m.askAnother {
		t.Fatal("should not ask to add a cycle while quota remains")
	}
	if m.phase != session.PhaseBreak || m.form == nil {
		t.Fatalf("phase=%v form=%v, want plan form for cycle 2", m.phase, m.form)
	}

	m.form.fields[0].input.SetValue("cycle 2")
	m.submit()
	// Move into cycle 2 work, then let it end.
	m.refresh(time.Now().Add(work+brk+5*time.Second), false)
	if m.phase != session.PhaseWork || m.cycle != 2 {
		t.Fatalf("phase=%v cycle=%d, want work cycle 2", m.phase, m.cycle)
	}
	m.refresh(m.now.Add(work+time.Second), false)
	if m.phase != session.PhaseBreak || !m.breakReviewPending() {
		t.Fatalf("phase=%v pendingReview=%v, want break with review 2", m.phase, m.breakReviewPending())
	}
	m.form.fields[0].checked = true
	m.submit()
	// Quota exhausted: now ask about adding another cycle.
	if !m.askAnother {
		t.Fatal("expected another-cycle prompt once quota is exhausted")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if got := m.state.Prepare.Cycles; got != 3 {
		t.Fatalf("cycles after accepting = %d, want 3", got)
	}
	if v := m.View(); !strings.Contains(v, "CYCLE 3: []") {
		t.Fatalf("new upcoming cycle placeholder missing:\n%s", v)
	}
}
