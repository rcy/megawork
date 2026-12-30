package session

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/rcy/evoke"
)

var testID = uuid.New()

func apply(t *testing.T, s *Session, cmd evoke.Command) {
	t.Helper()
	evs, err := s.HandleCommand(cmd)
	if err != nil {
		t.Fatalf("HandleCommand(%T): %v", cmd, err)
	}
	for _, e := range evs {
		if err := s.Apply(e); err != nil {
			t.Fatalf("Apply(%T): %v", e, err)
		}
	}
}

func prepared(t *testing.T, t0 time.Time) *Session {
	t.Helper()
	s := New(testID)
	apply(t, s, PrepareSession{
		ID:      testID,
		Prepare: Prepare{Goal: "write the program"},
		At:      t0,
	})
	return s
}

func TestFlowThroughPhases(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

	var st State
	if got := st.StatusAt(t0).Phase; got != PhasePrepare {
		t.Fatalf("fresh state phase = %v, want prepare", got)
	}

	s := prepared(t, t0)
	st = s.State()
	if got := st.StatusAt(t0).Phase; got != PhasePlan {
		t.Fatalf("after prepare phase = %v, want plan", got)
	}
	if got := st.StatusAt(t0).Cycle; got != 1 {
		t.Fatalf("cycle = %d, want 1", got)
	}

	planAt := t0.Add(time.Minute)
	apply(t, s, PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "do it", Energy: 7, Morale: 5}, At: planAt})
	st = s.State()

	mid := planAt.Add(10 * time.Minute)
	status := st.StatusAt(mid)
	if status.Phase != PhaseWork || status.Cycle != 1 {
		t.Fatalf("mid-cycle = %+v, want work cycle 1", status)
	}
	if want := planAt.Add(DefaultWorkDuration); !status.PhaseEndsAt.Equal(want) {
		t.Fatalf("work ends at %v, want %v", status.PhaseEndsAt, want)
	}

	// Work timer expired -> review is owed.
	if got := st.StatusAt(planAt.Add(DefaultWorkDuration)).Phase; got != PhaseReview {
		t.Fatalf("after work phase = %v, want review", got)
	}
	if got := st.StatusAt(planAt.Add(45 * time.Minute)).Phase; got != PhaseReview {
		t.Fatalf("long after work phase = %v, want review", got)
	}

	reviewAt := planAt.Add(31 * time.Minute)
	apply(t, s, RecordReview{ID: testID, Cycle: 1, Review: Review{CompletedTarget: true}, At: reviewAt})
	st = s.State()

	status = st.StatusAt(reviewAt.Add(5 * time.Minute))
	if status.Phase != PhaseBreak || status.Cycle != 2 {
		t.Fatalf("in break = %+v, want break before cycle 2", status)
	}
	if want := reviewAt.Add(DefaultBreakDuration); !status.PhaseEndsAt.Equal(want) {
		t.Fatalf("break ends at %v, want %v", status.PhaseEndsAt, want)
	}

	planAt2 := reviewAt.Add(2 * time.Minute)
	apply(t, s, PlanCycle{ID: testID, Cycle: 2, Plan: Plan{Target: "again", Energy: 8, Morale: 8}, At: planAt2})
	st = s.State()

	status = st.StatusAt(planAt2.Add(time.Minute))
	if status.Phase != PhaseBreak || status.Cycle != 2 {
		t.Fatalf("during break after planning cycle 2 = %+v, want break before cycle 2", status)
	}

	breakEnd := reviewAt.Add(DefaultBreakDuration)
	status = st.StatusAt(breakEnd)
	if status.Phase != PhaseWork || status.Cycle != 2 {
		t.Fatalf("after break = %+v, want work cycle 2", status)
	}
	if want := breakEnd.Add(DefaultWorkDuration); !status.PhaseEndsAt.Equal(want) {
		t.Fatalf("cycle 2 work ends at %v, want %v", status.PhaseEndsAt, want)
	}

	endAt := breakEnd.Add(10 * time.Minute)
	apply(t, s, EndSession{ID: testID, At: endAt})
	if got := s.State().StatusAt(endAt); got.Phase != PhaseDebrief {
		t.Fatalf("after end phase = %v, want debrief", got)
	}

	apply(t, s, RecordDebrief{ID: testID, Debrief: Debrief{Done: "lots"}, At: endAt.Add(time.Minute)})
	if got := s.State().StatusAt(endAt.Add(2 * time.Minute)); got.Phase != PhaseDone {
		t.Fatalf("after debrief phase = %v, want done", got)
	}
}

func TestCommandValidation(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

	t.Run("prepare requires goal", func(t *testing.T) {
		s := New(testID)
		if _, err := s.HandleCommand(PrepareSession{ID: testID, At: t0}); err == nil {
			t.Fatal("expected error for empty goal")
		}
	})

	t.Run("plan requires prepare", func(t *testing.T) {
		s := New(testID)
		_, err := s.HandleCommand(PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "x"}, At: t0})
		if !errors.Is(err, ErrNotPrepared) {
			t.Fatalf("err = %v, want ErrNotPrepared", err)
		}
	})

	t.Run("plan requires target and valid ratings", func(t *testing.T) {
		s := prepared(t, t0)
		if _, err := s.HandleCommand(PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Energy: 5, Morale: 5}, At: t0}); err == nil {
			t.Fatal("expected error for empty target")
		}
		if _, err := s.HandleCommand(PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 11, Morale: 5}, At: t0}); err == nil {
			t.Fatal("expected error for energy > 10")
		}
	})

	t.Run("cycle must be next in order", func(t *testing.T) {
		s := prepared(t, t0)
		_, err := s.HandleCommand(PlanCycle{ID: testID, Cycle: 2, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: t0})
		if err == nil {
			t.Fatal("expected error for out-of-order cycle")
		}
	})

	t.Run("review requires planned cycle", func(t *testing.T) {
		s := prepared(t, t0)
		_, err := s.HandleCommand(RecordReview{ID: testID, Cycle: 1, Review: Review{}, At: t0})
		if err == nil {
			t.Fatal("expected error for reviewing unplanned cycle")
		}
	})

	t.Run("cycle cannot be reviewed twice", func(t *testing.T) {
		s := prepared(t, t0)
		apply(t, s, PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: t0})
		apply(t, s, RecordReview{ID: testID, Cycle: 1, Review: Review{}, At: t0.Add(time.Hour)})
		if _, err := s.HandleCommand(RecordReview{ID: testID, Cycle: 1, Review: Review{}, At: t0.Add(time.Hour)}); err == nil {
			t.Fatal("expected error for double review")
		}
	})

	t.Run("next cycle can be planned during break", func(t *testing.T) {
		s := prepared(t, t0)
		apply(t, s, PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: t0})
		reviewAt := t0.Add(31 * time.Minute)
		apply(t, s, RecordReview{ID: testID, Cycle: 1, Review: Review{}, At: reviewAt})
		apply(t, s, PlanCycle{ID: testID, Cycle: 2, Plan: Plan{Target: "y", Energy: 5, Morale: 5}, At: reviewAt.Add(5 * time.Minute)})
		if got := s.State().StatusAt(reviewAt.Add(5 * time.Minute)); got.Phase != PhaseBreak {
			t.Fatalf("phase during break = %v, want break", got.Phase)
		}
		if got := s.State().StatusAt(reviewAt.Add(DefaultBreakDuration)); got.Phase != PhaseWork || got.Cycle != 2 {
			t.Fatalf("after break = %+v, want work cycle 2", got)
		}
	})

	t.Run("next cycle can be planned after break", func(t *testing.T) {
		s := prepared(t, t0)
		apply(t, s, PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: t0})
		reviewAt := t0.Add(31 * time.Minute)
		apply(t, s, RecordReview{ID: testID, Cycle: 1, Review: Review{}, At: reviewAt})
		planAt := reviewAt.Add(DefaultBreakDuration + time.Minute)
		apply(t, s, PlanCycle{ID: testID, Cycle: 2, Plan: Plan{Target: "y", Energy: 5, Morale: 5}, At: planAt})
		got := s.State().StatusAt(planAt.Add(time.Minute))
		if got.Phase != PhaseWork || got.Cycle != 2 {
			t.Fatalf("after late plan = %+v, want work cycle 2", got)
		}
		if want := planAt.Add(DefaultWorkDuration); !got.PhaseEndsAt.Equal(want) {
			t.Fatalf("work ends at %v, want %v", got.PhaseEndsAt, want)
		}
	})

	t.Run("debrief requires ending first", func(t *testing.T) {
		s := prepared(t, t0)
		_, err := s.HandleCommand(RecordDebrief{ID: testID, At: t0})
		if err == nil {
			t.Fatal("expected error for debrief before end")
		}
	})

	t.Run("cannot workout session after end", func(t *testing.T) {
		s := prepared(t, t0)
		apply(t, s, EndSession{ID: testID, At: t0})
		if _, err := s.HandleCommand(PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: t0}); !errors.Is(err, ErrSessionEnded) {
			t.Fatalf("err = %v, want ErrSessionEnded", err)
		}
	})

	t.Run("aggregate id mismatch", func(t *testing.T) {
		s := prepared(t, t0)
		if _, err := s.HandleCommand(EndSession{ID: uuid.New(), At: t0}); err == nil {
			t.Fatal("expected error for wrong aggregate id")
		}
	})
}

func TestReplay(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	recs := []evoke.RecordedEvent{
		{Event: SessionPrepared{Prepare: Prepare{Goal: "g"}, WorkDuration: DefaultWorkDuration, BreakDuration: DefaultBreakDuration, At: t0}},
		{Event: CyclePlanned{Cycle: 1, Plan: Plan{Target: "t1", Energy: 3, Morale: 4}, At: t0}},
		{Event: ReviewRecorded{Cycle: 1, Review: Review{CompletedTarget: true}, At: t0.Add(time.Hour)}},
	}
	st, err := Replay(recs)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Prepared || len(st.Cycles) != 1 || st.Cycles[0].Review == nil || !st.Cycles[0].Review.CompletedTarget {
		t.Fatalf("replayed state = %+v", st)
	}
	if st.StatusAt(t0.Add(time.Hour+5*time.Minute)).Phase != PhaseBreak {
		t.Fatalf("replayed state phase = %v", st.StatusAt(t0.Add(time.Hour+5*time.Minute)).Phase)
	}
}

func TestRecordNote(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	s := prepared(t, t0)
	if _, err := s.HandleCommand(RecordNote{ID: testID, Cycle: 1, Text: "no cycle yet", At: t0}); err == nil {
		t.Fatal("expected error noting unplanned cycle")
	}
	apply(t, s, PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: t0})
	if _, err := s.HandleCommand(RecordNote{ID: testID, Cycle: 1, Text: "   ", At: t0}); err == nil {
		t.Fatal("expected error for empty note")
	}
	noteAt := t0.Add(5 * time.Minute)
	apply(t, s, RecordNote{ID: testID, Cycle: 1, Text: "remember this", At: noteAt})
	notes := s.State().Cycles[0].Notes
	if len(notes) != 1 || notes[0].Text != "remember this" || !notes[0].At.Equal(noteAt) {
		t.Fatalf("notes = %+v", notes)
	}

	apply(t, s, EndSession{ID: testID, At: t0.Add(time.Hour)})
	if _, err := s.HandleCommand(RecordNote{ID: testID, Cycle: 1, Text: "late", At: t0.Add(time.Hour)}); !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("err after end = %v, want ErrSessionEnded", err)
	}
}

func TestReplayNotes(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	recs := []evoke.RecordedEvent{
		{Event: SessionPrepared{Prepare: Prepare{Goal: "g"}, WorkDuration: DefaultWorkDuration, BreakDuration: DefaultBreakDuration, At: t0}},
		{Event: CyclePlanned{Cycle: 1, Plan: Plan{Target: "t1", Energy: 3, Morale: 4}, At: t0}},
		{Event: NoteRecorded{Cycle: 1, Text: "note one", At: t0.Add(time.Minute)}},
	}
	st, err := Replay(recs)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Cycles[0].Notes) != 1 || st.Cycles[0].Notes[0].Text != "note one" {
		t.Fatalf("replayed notes = %+v", st.Cycles[0].Notes)
	}
}

func TestEditPrepare(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	s := New(testID)
	if _, err := s.HandleCommand(EditPrepare{ID: testID, Prepare: Prepare{Goal: "x"}, At: t0}); !errors.Is(err, ErrNotPrepared) {
		t.Fatalf("err before prepare = %v, want ErrNotPrepared", err)
	}
	apply(t, s, PrepareSession{ID: testID, Prepare: Prepare{Goal: "old"}, At: t0})
	if _, err := s.HandleCommand(EditPrepare{ID: testID, Prepare: Prepare{Goal: " "}, At: t0}); err == nil {
		t.Fatal("expected error for empty goal")
	}
	apply(t, s, EditPrepare{ID: testID, Prepare: Prepare{Goal: "new", Why: "why"}, At: t0.Add(time.Minute)})
	if got := s.State().Prepare; got.Goal != "new" || got.Why != "why" {
		t.Fatalf("prepare = %+v", got)
	}
	if got := s.State().StatusAt(t0.Add(time.Minute)).Phase; got != PhasePlan {
		t.Fatalf("phase = %v, want plan (edit must not move timers)", got)
	}
	apply(t, s, EndSession{ID: testID, At: t0.Add(2 * time.Minute)})
	if _, err := s.HandleCommand(EditPrepare{ID: testID, Prepare: Prepare{Goal: "late"}, At: t0.Add(2 * time.Minute)}); !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("err after end = %v, want ErrSessionEnded", err)
	}
}

func TestEndPhaseEarly(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	s := prepared(t, t0)
	if _, err := s.HandleCommand(EndPhase{ID: testID, Cycle: 1, At: t0}); err == nil {
		t.Fatal("expected error ending phase while waiting to plan")
	}
	planAt := t0.Add(time.Minute)
	apply(t, s, PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: planAt})

	// Ending work early moves straight to review.
	endWork := planAt.Add(5 * time.Minute)
	apply(t, s, EndPhase{ID: testID, Cycle: 1, At: endWork})
	if got := s.State().StatusAt(endWork).Phase; got != PhaseReview {
		t.Fatalf("phase right after early work end = %v, want review", got)
	}
	if got := s.State().StatusAt(endWork.Add(time.Minute)).Phase; got != PhaseReview {
		t.Fatalf("phase later = %v, want review", got)
	}

	// Review, then plan next cycle during break and end that break early.
	reviewAt := endWork.Add(time.Minute)
	apply(t, s, RecordReview{ID: testID, Cycle: 1, Review: Review{}, At: reviewAt})
	plan2At := reviewAt.Add(time.Minute)
	apply(t, s, PlanCycle{ID: testID, Cycle: 2, Plan: Plan{Target: "y", Energy: 5, Morale: 5}, At: plan2At})
	endBreak := reviewAt.Add(2 * time.Minute)
	apply(t, s, EndPhase{ID: testID, Cycle: 2, At: endBreak})
	status := s.State().StatusAt(endBreak)
	if status.Phase != PhaseWork || status.Cycle != 2 {
		t.Fatalf("after early break end = %+v, want work cycle 2", status)
	}
	if want := endBreak.Add(DefaultWorkDuration); !status.PhaseEndsAt.Equal(want) {
		t.Fatalf("cycle 2 work ends at %v, want %v", status.PhaseEndsAt, want)
	}

	// Ending break early with no next plan lands in plan for the next cycle.
	apply(t, s, EndPhase{ID: testID, Cycle: 2, At: endBreak.Add(time.Minute)})
	status = s.State().StatusAt(endBreak.Add(time.Minute))
	if status.Phase != PhaseReview || status.Cycle != 2 {
		t.Fatalf("after early cycle 2 work end = %+v, want review cycle 2", status)
	}
	review2At := endBreak.Add(2 * time.Minute)
	apply(t, s, RecordReview{ID: testID, Cycle: 2, Review: Review{}, At: review2At})
	apply(t, s, EndPhase{ID: testID, Cycle: 3, At: review2At.Add(time.Minute)})
	if got := s.State().StatusAt(review2At.Add(time.Minute)); got.Phase != PhasePlan || got.Cycle != 3 {
		t.Fatalf("after early break end without plan = %+v, want plan cycle 3", got)
	}

	// No timer phase to end once in plan.
	if _, err := s.HandleCommand(EndPhase{ID: testID, Cycle: 3, At: review2At.Add(2 * time.Minute)}); err == nil {
		t.Fatal("expected error ending phase while in plan")
	}
}

func TestEditPlan(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	s := prepared(t, t0)
	if _, err := s.HandleCommand(EditPlan{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: t0}); err == nil {
		t.Fatal("expected error editing plan of unplanned cycle")
	}
	apply(t, s, PlanCycle{ID: testID, Cycle: 1, Plan: Plan{Target: "orig", Energy: 5, Morale: 5}, At: t0})
	if _, err := s.HandleCommand(EditPlan{ID: testID, Cycle: 1, Plan: Plan{Target: "  ", Energy: 5, Morale: 5}, At: t0}); err == nil {
		t.Fatal("expected error for empty target")
	}
	if _, err := s.HandleCommand(EditPlan{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 11, Morale: 5}, At: t0}); err == nil {
		t.Fatal("expected error for energy > 10")
	}
	apply(t, s, EditPlan{ID: testID, Cycle: 1, Plan: Plan{Target: "revised", Energy: 7, Morale: 8}, At: t0.Add(time.Minute)})
	got := s.State().Cycles[0].Plan
	if got.Target != "revised" || got.Energy != 7 || got.Morale != 8 {
		t.Fatalf("plan = %+v", got)
	}
	apply(t, s, EndSession{ID: testID, At: t0.Add(2 * time.Minute)})
	if _, err := s.HandleCommand(EditPlan{ID: testID, Cycle: 1, Plan: Plan{Target: "x", Energy: 5, Morale: 5}, At: t0.Add(2 * time.Minute)}); !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("err after end = %v, want ErrSessionEnded", err)
	}
}

func TestEditNotes(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)
	s := New(testID)
	if _, err := s.HandleCommand(EditNotes{ID: testID, Text: "x", At: t0}); !errors.Is(err, ErrNotPrepared) {
		t.Fatalf("err before prepare = %v, want ErrNotPrepared", err)
	}
	apply(t, s, PrepareSession{ID: testID, Prepare: Prepare{Goal: "g"}, At: t0})
	apply(t, s, EditNotes{ID: testID, Text: "first line\nsecond line", At: t0.Add(time.Minute)})
	if got := s.State().Prepare.Notes; got != "first line\nsecond line" {
		t.Fatalf("notes = %q", got)
	}
	// Empty text clears the notes.
	apply(t, s, EditNotes{ID: testID, Text: "", At: t0.Add(2 * time.Minute)})
	if got := s.State().Prepare.Notes; got != "" {
		t.Fatalf("notes after clear = %q", got)
	}
	apply(t, s, EndSession{ID: testID, At: t0.Add(3 * time.Minute)})
	if _, err := s.HandleCommand(EditNotes{ID: testID, Text: "late", At: t0.Add(3 * time.Minute)}); !errors.Is(err, ErrSessionEnded) {
		t.Fatalf("err after end = %v, want ErrSessionEnded", err)
	}
}
