package tui

import (
	"bytes"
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
	reviewForm.fields[4].input.SetValue("6")
	reviewForm.fields[5].input.SetValue("6")
	m.submit()
	if reviewForm.errMsg != "" || m.phase != session.PhaseBreak || m.cycle != 1 {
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
	if planForm2.errMsg != "" || m.phase != session.PhaseBreak || m.cycle != 1 {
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
	m.form.fields[4].input.SetValue("5")
	m.form.fields[5].input.SetValue("5")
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
	m.form.fields[4].input.SetValue("5")
	m.form.fields[5].input.SetValue("5")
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
	if v := m.View(); !strings.Contains(v, "NOTES — CYCLE 1") || !strings.Contains(v, "first note") {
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
	m.form.fields[4].input.SetValue("5")
	m.form.fields[5].input.SetValue("5")
	m.submit()
	if m.phase != session.PhaseBreak || m.form == nil {
		t.Fatalf("phase=%v form=%v, want break with plan form", m.phase, m.form)
	}
	if v := m.View(); !strings.Contains(v, "PLAN — CYCLE 2") || !strings.Contains(v, "first note") {
		t.Fatalf("next planning view missing note:\n%s", v)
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
	if v := m.View(); !strings.Contains(v, "NOTES") || !strings.Contains(v, "first note") {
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

	// e opens the setup edit form instead of ending the session.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	if m.editForm == nil {
		t.Fatal("expected edit form after pressing e")
	}
	if m.phase != session.PhaseWork {
		t.Fatalf("phase after e = %v, want still work", m.phase)
	}
	if got := m.editForm.fields[0].input.Value(); got != "old goal" {
		t.Fatalf("prefilled goal = %q, want old goal", got)
	}
	// Esc cancels.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.editForm != nil {
		t.Fatal("expected esc to cancel edit form")
	}

	// Edit and save.
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
	m.editForm.fields[0].input.SetValue("")
	m.submitEditPrepare()
	if m.editForm == nil || m.editForm.errMsg == "" {
		t.Fatal("expected empty goal to be rejected")
	}
	m.editForm.fields[0].input.SetValue("new goal")
	m.editForm.fields[1].input.SetValue("new why")
	m.submitEditPrepare()
	if m.editForm != nil {
		t.Fatal("expected edit form to close after save")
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
