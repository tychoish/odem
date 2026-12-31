package secretary

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestCSVRoundTripAndRedlineImport(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	ctx := context.Background()

	sg1, err := st.CreateSinging(ctx, Singing{
		Title:          "Roundtrip Singing",
		Location:       "Test Hall",
		Classification: ClassAllDay,
		StartDate:      "2026-10-01",
		DefaultBook:    "Denson 1991",
	}, "alice")
	if err != nil {
		t.Fatalf("CreateSinging: %v", err)
	}

	l1, _ := NewEventInput(EventLessonRecorded, LessonPayload{
		Session: "Morning", Leader: "Bud Oliver", CoLeaders: []string{"Jane Doe"},
		Book: "Denson 1991", Page: "47b", SongTitle: "Idumea", Notes: "opener",
	}, "alice")
	b1, _ := NewEventInput(EventBreakRecorded, BreakPayload{
		Session: "Morning", Kind: BreakDinner, Label: "DINNER", Notes: "potluck",
	}, "alice")
	n1, _ := NewEventInput(EventNoteAdded, NotePayload{
		Session: "Afternoon", Category: "business", Text: "Next year same date",
	}, "alice")

	if _, err := st.AppendEvents(ctx, sg1.ID, 1, []EventInput{l1, b1, n1}); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}

	events1, _ := st.ListEvents(ctx, sg1.ID)
	proj1, err := Fold(events1)
	if err != nil {
		t.Fatalf("Fold: %v", err)
	}

	var buf bytes.Buffer
	if err := ExportCSV(&buf, proj1); err != nil {
		t.Fatalf("ExportCSV: %v", err)
	}
	csvText := buf.String()

	// Re-importing unchanged CSV into sg1 produces zero events.
	noops, err := ImportCSV(ctx, st, sg1.ID, proj1.Version, "bob", strings.NewReader(csvText))
	if err != nil {
		t.Fatalf("ImportCSV noop: %v", err)
	}
	if len(noops) != 0 {
		t.Fatalf("expected 0 noop events, got %d", len(noops))
	}

	// Importing edited CSV creates a redline event for the changed lesson and appends a new row.
	edited := strings.Replace(csvText, "47b,Idumea", "47t,Primrose", 1) +
		"Afternoon,,lesson,Alice Smith,Denson 1991,34b,St. Thomas,,false\n"
	imported, err := ImportCSV(ctx, st, sg1.ID, proj1.Version, "bob", strings.NewReader(edited))
	if err != nil {
		t.Fatalf("ImportCSV edited: %v", err)
	}
	if len(imported) != 2 {
		t.Fatalf("expected 2 events (1 redline + 1 new lesson), got %d", len(imported))
	}
	if imported[0].Type != EventEntryRedlined || imported[1].Type != EventLessonRecorded {
		t.Errorf("unexpected imported event types: %s, %s", imported[0].Type, imported[1].Type)
	}

	eventsAfter, _ := st.ListEvents(ctx, sg1.ID)
	projAfter, err := Fold(eventsAfter)
	if err != nil {
		t.Fatalf("Fold after edit: %v", err)
	}
	if len(projAfter.Entries) != 4 {
		t.Fatalf("len(Entries) = %d, want 4", len(projAfter.Entries))
	}
	if projAfter.Entries[0].Lesson == nil || projAfter.Entries[0].Lesson.Page != "47t" || !projAfter.Entries[0].Redlined {
		t.Errorf("expected redlined lesson 47t, got %+v", projAfter.Entries[0])
	}

	// Round-trip exported CSV into a brand-new singing yields identical entries.
	sg2, err := st.CreateSinging(ctx, Singing{
		Title: "Roundtrip Copy", Location: "Test Hall",
		Classification: ClassAllDay, StartDate: "2026-10-01", DefaultBook: "Denson 1991",
	}, "alice")
	if err != nil {
		t.Fatalf("CreateSinging sg2: %v", err)
	}
	if _, err := ImportCSV(ctx, st, sg2.ID, 1, "alice", strings.NewReader(csvText)); err != nil {
		t.Fatalf("ImportCSV into fresh singing: %v", err)
	}
	events2, _ := st.ListEvents(ctx, sg2.ID)
	proj2, err := Fold(events2)
	if err != nil {
		t.Fatalf("Fold sg2: %v", err)
	}
	if len(proj2.Entries) != len(proj1.Entries) {
		t.Fatalf("copy entry count = %d, want %d", len(proj2.Entries), len(proj1.Entries))
	}
	for i := range proj1.Entries {
		r1 := entryToStringRow(proj1.Entries[i])
		r2 := entryToStringRow(proj2.Entries[i])
		// Compare every column except seq (since copy assigns fresh sequence numbers).
		r1[1], r2[1] = "", ""
		if strings.Join(r1, "|") != strings.Join(r2, "|") {
			t.Errorf("row %d mismatch:\n got: %v\nwant: %v", i, r2, r1)
		}
	}
}
