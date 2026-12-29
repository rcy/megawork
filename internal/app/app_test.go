package app

import (
	"testing"
	"time"

	"megawork/internal/session"
)

func TestResumeAndNewSession(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

	a, err := Open(dir, session.DefaultWorkDuration, session.DefaultBreakDuration)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Send(session.PrepareSession{ID: a.ID(), Prepare: session.Prepare{Goal: "g"}, At: now}); err != nil {
		t.Fatal(err)
	}
	if err := a.Send(session.PlanCycle{ID: a.ID(), Cycle: 1, Plan: session.Plan{Target: "t", Energy: 5, Morale: 5}, At: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := a.Send(session.RecordNote{ID: a.ID(), Cycle: 1, Text: "note", At: now.Add(2 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := a.Send(session.EditPrepare{ID: a.ID(), Prepare: session.Prepare{Goal: "g2"}, At: now.Add(3 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := a.Send(session.EndPhase{ID: a.ID(), Cycle: 1, At: now.Add(4 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	id := a.ID()
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopening resumes the in-progress session.
	b, err := Open(dir, time.Minute, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if b.ID() != id {
		t.Fatalf("resumed id = %v, want %v", b.ID(), id)
	}
	if len(b.State().Cycles) != 1 || b.State().Prepare.Goal != "g2" {
		t.Fatalf("resumed state = %+v", b.State())
	}
	if notes := b.State().Cycles[0].Notes; len(notes) != 1 || notes[0].Text != "note" {
		t.Fatalf("resumed notes = %+v", notes)
	}
	if b.State().Cycles[0].WorkEndedAt.IsZero() {
		t.Fatal("resumed state missing early work end")
	}
	if b.WorkDuration != session.DefaultWorkDuration {
		t.Fatalf("resumed work duration = %v, want stored default", b.WorkDuration)
	}
	if err := b.Send(session.EndSession{ID: b.ID(), At: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := b.Send(session.RecordDebrief{ID: b.ID(), Debrief: session.Debrief{Done: "x"}, At: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}

	// After a debriefed session, a fresh run starts a new session.
	c, err := Open(dir, session.DefaultWorkDuration, session.DefaultBreakDuration)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.ID() == id {
		t.Fatal("expected a new session after debrief")
	}
	if c.State().Prepared {
		t.Fatal("new session should not be prepared")
	}
}
