package tui

import (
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

	// End session with 'e' during work
	_, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'e'}})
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
