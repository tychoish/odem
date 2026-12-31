package secretary

import (
	"context"
	"errors"
	"testing"
)

func TestAppendEventsOCCAndRedlineValidation(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	ctx := context.Background()

	sg, err := st.CreateSinging(ctx, Singing{
		Title:          "Test Singing",
		Location:       "Test Hall",
		Classification: ClassAllDay,
		StartDate:      "2026-09-01",
		DefaultBook:    "Denson 1991",
	}, "alice")
	if err != nil {
		t.Fatalf("CreateSinging: %v", err)
	}

	ver, err := st.CurrentVersion(ctx, sg.ID)
	if err != nil {
		t.Fatalf("CurrentVersion: %v", err)
	}
	if ver != 1 {
		t.Fatalf("initial version = %d, want 1", ver)
	}

	l1, _ := NewEventInput(EventLessonRecorded, LessonPayload{Leader: "Bud Oliver", Page: "47b"}, "alice")
	b1, _ := NewEventInput(EventBreakRecorded, BreakPayload{Kind: BreakRecess, Label: "Recess"}, "alice")

	// Wrong expectedVersion must fail with ErrVersionConflict and write nothing.
	if _, err := st.AppendEvents(ctx, sg.ID, 0, []EventInput{l1}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	appended, err := st.AppendEvents(ctx, sg.ID, 1, []EventInput{l1, b1})
	if err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}
	if len(appended) != 2 || appended[0].SequenceNumber != 2 || appended[1].SequenceNumber != 3 {
		t.Fatalf("unexpected appended events: %+v", appended)
	}

	// Stale version fails with ErrVersionConflict.
	if _, err := st.AppendEvents(ctx, sg.ID, 1, []EventInput{l1}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict for stale version, got %v", err)
	}

	// Invalid redline: missing target sequence.
	missingRL, _ := NewRedlineInput(99, EventLessonRecorded, true, "nope", nil, "alice")
	if _, err := st.AppendEvents(ctx, sg.ID, 3, []EventInput{missingRL}); !errors.Is(err, ErrInvalidRedline) {
		t.Fatalf("expected ErrInvalidRedline for missing seq, got %v", err)
	}

	// Invalid redline: targeting singing_created (seq 1).
	createdRL, _ := NewRedlineInput(1, EventSingingCreated, true, "nope", nil, "alice")
	if _, err := st.AppendEvents(ctx, sg.ID, 3, []EventInput{createdRL}); !errors.Is(err, ErrInvalidRedline) {
		t.Fatalf("expected ErrInvalidRedline for singing_created, got %v", err)
	}

	// Invalid redline: non-tombstone without replacement payload.
	emptyRL, _ := NewRedlineInput(2, EventLessonRecorded, false, "missing repl", nil, "alice")
	if _, err := st.AppendEvents(ctx, sg.ID, 3, []EventInput{emptyRL}); !errors.Is(err, ErrInvalidRedline) {
		t.Fatalf("expected ErrInvalidRedline for missing replacement, got %v", err)
	}

	// Valid redline replacing seq 2.
	validRL, _ := NewRedlineInput(2, EventLessonRecorded, false, "typo", LessonPayload{Leader: "Bud Oliver", Page: "47t"}, "bob")
	rlEvents, err := st.AppendEvents(ctx, sg.ID, 3, []EventInput{validRL})
	if err != nil {
		t.Fatalf("AppendEvents valid redline: %v", err)
	}
	if rlEvents[0].SequenceNumber != 4 || rlEvents[0].AmendsSequence == nil || *rlEvents[0].AmendsSequence != 2 {
		t.Fatalf("unexpected redline event: %+v", rlEvents[0])
	}

	// Invalid redline: targeting another redline event (seq 4).
	rlOnRL, _ := NewRedlineInput(4, EventEntryRedlined, true, "chain", nil, "bob")
	if _, err := st.AppendEvents(ctx, sg.ID, 4, []EventInput{rlOnRL}); !errors.Is(err, ErrInvalidRedline) {
		t.Fatalf("expected ErrInvalidRedline for redline-on-redline, got %v", err)
	}

	// Finalize updates singing.FinalizedAt.
	finIn, _ := NewEventInput(EventSingingFinalized, FinalizedPayload{Summary: "done"}, "bob")
	if _, err := st.AppendEvents(ctx, sg.ID, 4, []EventInput{finIn}); err != nil {
		t.Fatalf("AppendEvents finalize: %v", err)
	}
	gotSG, err := st.GetSinging(ctx, sg.ID)
	if err != nil {
		t.Fatalf("GetSinging: %v", err)
	}
	if gotSG.FinalizedAt == nil {
		t.Error("expected FinalizedAt to be populated")
	}

	events, err := st.ListEvents(ctx, sg.ID)
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if len(events) != 5 {
		t.Fatalf("len(ListEvents) = %d, want 5", len(events))
	}
	proj, err := Fold(events)
	if err != nil {
		t.Fatalf("Fold: %v", err)
	}
	if proj.Entries[0].Lesson == nil || proj.Entries[0].Lesson.Page != "47t" || !proj.Finalized {
		t.Errorf("unexpected projection after full append cycle: %+v", proj)
	}
}
