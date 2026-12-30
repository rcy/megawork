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

func TestPlanFormValidatesRatings(t *testing.T) {
	a, err := app.Open(t.TempDir(), session.DefaultWorkDuration, session.DefaultBreakDuration)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	m := New(a)
	m.bell = func(string) {}
	m.form.fields[0].input.SetValue("goal")
	m.submit()

	m.form.fields[0].input.SetValue("cycle target")
	m.form.fields[3].input.SetValue("11")
	m.form.fields[4].input.SetValue("5")
	m.submit()
	if m.form.errMsg == "" {
		t.Fatal("expected validation error for energy > 10")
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
	m.submit()
	if m.form.errMsg != "" || m.phase != session.PhasePlan || m.cycle != 1 {
		t.Fatalf("after prepare: err=%q phase=%v cycle=%d", m.form.errMsg, m.phase, m.cycle)
	}

	// Plan cycle 1
	view()
	planForm := m.form
	planForm.fields[0].input.SetValue("write tui")
	planForm.fields[3].input.SetValue("7")
	planForm.fields[4].input.SetValue("8")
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
	if m.form == nil {
		t.Fatal("expected plan form at the start of the break")
	}
	view()

	// Plan cycle 2 during the break
	planForm2 := m.form
	planForm2.fields[0].input.SetValue("second cycle")
	planForm2.fields[3].input.SetValue("5")
	planForm2.fields[4].input.SetValue("5")
	m.submit()
	if planForm2.errMsg != "" || m.phase != session.PhaseBreak || m.cycle != 2 {
		t.Fatalf("after plan 2 during break: err=%q phase=%v cycle=%d", planForm2.errMsg, m.phase, m.cycle)
	}
	if m.form != nil {
		t.Fatal("expected break timer after planning next cycle")
	}
	view()

	// Break runs out -> straight to work cycle 2
	m.refresh(time.Now().Add(brk+100*time.Millisecond), false)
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
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
	m.submit()

	m.refresh(time.Now().Add(work+time.Second), false)
	if m.phase != session.PhaseReview {
		t.Fatalf("phase = %v, want review", m.phase)
	}
	m.form.fields[0].checked = true
	m.submit()
	if m.phase != session.PhaseBreak || m.form == nil {
		t.Fatalf("phase=%v form=%v, want break plan form", m.phase, m.form)
	}

	m.form.fields[0].input.SetValue("draft plan")
	form := m.form
	m.refresh(time.Now().Add(brk+time.Second), false)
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
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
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
	if m2.phase != session.PhaseReview || m2.cycle != 1 {
		t.Fatalf("resumed phase=%v cycle=%d, want review cycle 1", m2.phase, m2.cycle)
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
	m.submit()
	want += oscStatus("blocked", "plan cycle 1") + oscTitle("plan")
	if got := out.String(); got != want {
		t.Fatalf("after prepare = %q, want %q", got, want)
	}

	// Plan -> work: working with minutes remaining in status message and title.
	m.form.fields[0].input.SetValue("target")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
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

	// Review -> break with next plan form is still blocked.
	m.form.fields[0].checked = true
	m.submit()
	want += oscStatus("blocked", "plan next cycle") + oscTitle("break")
	if got := out.String(); got != want {
		t.Fatalf("after review = %q, want %q", got, want)
	}

	// Planning next cycle during break leaves the timer running -> working.
	m.form.fields[0].input.SetValue("next")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
	m.submit()
	want += oscStatus("working", "break 10m left") + oscTitle("10m break")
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

func TestNotesDuringWorkAndLater(t *testing.T) {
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
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
	m.submit()
	if m.phase != session.PhaseWork {
		t.Fatalf("phase = %v, want work", m.phase)
	}

	// Press n during work, then save a note.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	if m.noteForm == nil {
		t.Fatal("expected note form after pressing n")
	}
	m.noteForm.fields[0].input.SetValue("first note")
	// Empty notes are rejected.
	pending := m.noteForm
	m.noteForm.fields[0].input.SetValue("")
	m.submitNote()
	if m.noteForm != pending || m.noteForm.errMsg == "" {
		t.Fatal("expected empty note to be rejected")
	}
	m.noteForm.fields[0].input.SetValue("first note")
	m.submitNote()
	if m.noteForm != nil {
		t.Fatal("expected note form to close after save")
	}
	if got := m.state.Cycles[0].Notes; len(got) != 1 || got[0].Text != "first note" {
		t.Fatalf("notes = %+v", got)
	}
	// Notes are visible while working.
	if v := m.View(); !strings.Contains(v, "CYCLE 1 - WORK") || !strings.Contains(v, "NOTES") || !strings.Contains(v, "first note") {
		t.Fatalf("work view missing note:\n%s", v)
	}

	// Esc cancels a pending note.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.noteForm != nil {
		t.Fatal("expected esc to cancel note form")
	}

	// Work expires -> review shows the notes.
	m.refresh(time.Now().Add(work+time.Second), false)
	if m.phase != session.PhaseReview {
		t.Fatalf("phase = %v, want review", m.phase)
	}
	if v := m.View(); !strings.Contains(v, "first note") {
		t.Fatalf("review view missing note:\n%s", v)
	}

	// Saving review starts the break with the next cycle's plan form, which
	// should show the notes from the cycle that just ended.
	m.form.fields[0].checked = true
	m.submit()
	if m.phase != session.PhaseBreak || m.form == nil {
		t.Fatalf("phase=%v form=%v, want break with plan form", m.phase, m.form)
	}
	if v := m.View(); !strings.Contains(v, "PLAN — CYCLE 2") || !strings.Contains(v, "CYCLE 1 - DONE") || !strings.Contains(v, "first note") {
		t.Fatalf("next planning view missing note or break phase:\n%s", v)
	}

	// Save the next plan so the break timer is alone on screen, then end.
	m.form.fields[0].input.SetValue("next")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
	m.submit()
	if m.form != nil {
		t.Fatal("expected plan form to close")
	}

	// End session -> debrief lists all notes.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'X'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.phase != session.PhaseDebrief {
		t.Fatalf("phase = %v, want debrief", m.phase)
	}
	if v := m.View(); !strings.Contains(v, "NOTE") || !strings.Contains(v, "first note") {
		t.Fatalf("debrief view missing note:\n%s", v)
	}

	// Done summary still shows the notes.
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
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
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
	m.editPlanForm.fields[3].input.SetValue("7")
	m.editPlanForm.fields[4].input.SetValue("8")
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
	m.editForm.fields[1].input.SetValue("new why")
	m.submitEditPrepare()
	if m.editForm != nil {
		t.Fatal("expected session edit form to close after save")
	}
	if m.state.Prepare.Goal != "new goal" || m.state.Prepare.Why != "new why" {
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
	m.submit()
	m.form.fields[0].input.SetValue("target")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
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

	// x then y ends work early and moves to review.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if m.phase != session.PhaseReview || m.cycle != 1 {
		t.Fatalf("after ending work phase: phase=%v cycle=%d, want review cycle 1", m.phase, m.cycle)
	}
	if len(m.state.Cycles) != 1 || m.state.Cycles[0].WorkEndedAt.IsZero() {
		t.Fatalf("state did not record early work end: %+v", m.state.Cycles)
	}
}

func TestChatFeedScrollsUnderStickyHeader(t *testing.T) {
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
	var cycles []session.Cycle
	for i := 0; i < 10; i++ {
		cyc := session.Cycle{
			Plan:  session.Plan{Target: fmt.Sprintf("target %d", i+1), Energy: 5, Morale: 5},
			Notes: []session.Note{{Cycle: i + 1, Phase: session.PhaseWork, Text: fmt.Sprintf("note %d", i+1), At: now}},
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

	checkSticky := func(v string) {
		t.Helper()
		for _, want := range []string{"SESSION", "ship the chat ui", "C-p/C-n"} {
			if !strings.Contains(v, want) {
				t.Fatalf("sticky header missing %q:\n%s", want, v)
			}
		}
		lines := strings.Split(strings.TrimRight(v, "\n"), "\n")
		if len(lines) > m.height {
			t.Fatalf("view has %d lines, want <= %d:\n%s", len(lines), m.height, v)
		}
		// Key help is pinned to the last line of the screen.
		if !strings.Contains(lines[len(lines)-1], "ctrl+c: quit") {
			t.Fatalf("footer keys not pinned to bottom:\n%s", v)
		}
	}

	before := m.View()
	checkSticky(before)
	// Notes are the first thing in the feed, above the phase bar.
	if !strings.Contains(before, "NOTES") || !strings.Contains(before, "c1 work: note 1") {
		t.Fatalf("session notes should be at the top of the feed:\n%s", before)
	}

	// Down arrow scrolls down one line; C-n does too.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	oneDown := m.View()
	if oneDown == before {
		t.Fatal("down arrow did not scroll the feed")
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlN})
	after := m.View()
	checkSticky(after)
	if after == oneDown {
		t.Fatal("ctrl+n did not scroll the feed")
	}
	// Scroll down until both the current cycle and its completed predecessor
	// are visible, then verify cycles are in reverse order (newest above older).
	cur := m.View()
	for i := 0; i < 160 && !(strings.Contains(cur, "CYCLE 10 - WORK") && strings.Contains(cur, "CYCLE 9 - DONE")); i++ {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		cur = m.View()
	}
	checkSticky(cur)
	if !strings.Contains(cur, "CYCLE 10 - WORK") {
		t.Fatalf("current cycle headline not found after scrolling:\n%s", cur)
	}
	if !strings.Contains(cur, "CYCLE 9 - DONE") {
		t.Fatalf("completed cycles should read DONE:\n%s", cur)
	}
	if strings.Index(cur, "CYCLE 10 -") > strings.Index(cur, "CYCLE 9 -") {
		t.Fatalf("cycles should be in reverse order:\n%s", cur)
	}
	// The phase bar sits between the notes and the cycles.
	if !strings.Contains(m.bodyView(), "WORK 10m [") {
		t.Fatalf("phase bar missing from the feed:\n%s", m.bodyView())
	}
	if strings.Index(m.bodyView(), "WORK 10m [") > strings.Index(m.bodyView(), "CYCLE 10 -") {
		t.Fatalf("phase bar should be above the cycles:\n%s", m.bodyView())
	}
	if !strings.Contains(cur, strings.Repeat("─", m.contentWidth())) {
		t.Fatalf("missing divider between cycles:\n%s", cur)
	}

	// Keep scrolling to the oldest cycle.
	for i := 0; i < 120 && !strings.Contains(m.View(), "CYCLE 1 - DONE"); i++ {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	after = m.View()
	checkSticky(after)
	if !strings.Contains(after, "CYCLE 1 - DONE") {
		t.Fatalf("scrolled view should reach cycle 1:\n%s", after)
	}

	// Up arrow and C-p scroll back toward the top (notes section).
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	for i := 0; i < 200; i++ {
		_, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	}
	checkSticky(m.View())
	if !strings.Contains(m.View(), "NOTES") {
		t.Fatalf("up arrow should return to the top notes:\n%s", m.View())
	}

	// Input (note form) is anchored at the bottom above the key hints even while scrolling.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	withInput := m.View()
	checkSticky(withInput)
	lines := strings.Split(strings.TrimRight(withInput, "\n"), "\n")
	if !strings.Contains(lines[len(lines)-1], "ctrl+c: quit") {
		t.Fatalf("footer missing with note input:\n%s", withInput)
	}
	foundNote := false
	for _, line := range lines[max(0, len(lines)-8):] {
		if strings.Contains(line, "ADD NOTE") {
			foundNote = true
		}
	}
	if !foundNote {
		t.Fatalf("note input should be pinned near the bottom:\n%s", withInput)
	}
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if !strings.Contains(m.View(), "ADD NOTE") {
		t.Fatalf("input should stay pinned while scrolling:\n%s", m.View())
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
	m.submit()
	m.form.fields[0].input.SetValue("cycle 1")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
	m.submit()

	// End work into review, save review -> break with next plan form.
	m.refresh(time.Now().Add(work+time.Second), false)
	m.form.fields[0].checked = true
	m.submit()
	if m.phase != session.PhaseBreak || m.form == nil {
		t.Fatalf("phase=%v form=%v, want break with plan form", m.phase, m.form)
	}

	// Plan cycle 2 during the break.
	m.form.fields[0].input.SetValue("cycle 2")
	m.form.fields[3].input.SetValue("5")
	m.form.fields[4].input.SetValue("5")
	m.submit()
	if m.phase != session.PhaseBreak {
		t.Fatalf("phase = %v, want break", m.phase)
	}

	v := m.View()
	// The break bar is decoupled and sits above the cycles, which are in
	// reverse order (upcoming cycle 2 above the current cycle 1).
	iBar := strings.Index(v, "BREAK 20m [")
	iUpcoming := strings.Index(v, "CYCLE 2 - NEXT")
	iPast := strings.Index(v, "CYCLE 1 - DONE")
	if iBar < 0 {
		t.Fatalf("missing standalone break bar:\n%s", v)
	}
	if iUpcoming < 0 || iPast < 0 {
		t.Fatalf("missing cycle headlines:\n%s", v)
	}
	if iBar > iUpcoming {
		t.Fatalf("break bar should be above the cycles:\n%s", v)
	}
	if iUpcoming > iPast {
		t.Fatalf("upcoming cycle should be above past cycles:\n%s", v)
	}
}
