package secretary

import (
	"context"
	"fmt"
	"testing"
)

type mockSheetClient struct {
	data map[string][][]any
}

func (m *mockSheetClient) GetValues(_ context.Context, spreadsheetID, readRange string) ([][]any, error) {
	return m.data[fmt.Sprintf("%s/%s", spreadsheetID, readRange)], nil
}

func (m *mockSheetClient) UpdateValues(_ context.Context, spreadsheetID, writeRange string, values [][]any) error {
	if m.data == nil {
		m.data = make(map[string][][]any)
	}
	m.data[fmt.Sprintf("%s/%s", spreadsheetID, writeRange)] = values
	return nil
}

func TestSheetsExportAndImportRoundTrip(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	ctx := context.Background()

	sg, err := st.CreateSinging(ctx, Singing{
		Title:          "Sheet Singing",
		Location:       "Atlanta, GA",
		Classification: ClassAllDay,
		StartDate:      "2026-11-07",
		DefaultBook:    "Denson 1991",
	}, "alice")
	if err != nil {
		t.Fatalf("CreateSinging: %v", err)
	}
	total := 72
	metaIn, _ := NewEventInput(EventMetadataSet, MetadataPayload{
		Officers:        map[string]string{"Chair": "Alice", "Secretary": "Bob"},
		Resolutions:     []string{"Thanks to the church"},
		TotalAttendance: &total,
	}, "alice")
	lessonIn, _ := NewEventInput(EventLessonRecorded, LessonPayload{
		Session: "Morning", Leader: "Bud Oliver", Book: "Denson 1991", Page: "47b", SongTitle: "Idumea",
	}, "alice")
	if _, err := st.AppendEvents(ctx, sg.ID, 1, []EventInput{metaIn, lessonIn}); err != nil {
		t.Fatalf("AppendEvents: %v", err)
	}

	events, _ := st.ListEvents(ctx, sg.ID)
	proj, err := Fold(events)
	if err != nil {
		t.Fatalf("Fold: %v", err)
	}

	client := &mockSheetClient{}
	const sheetID = "sheet-123"
	if err := ExportToSheet(ctx, client, sheetID, proj); err != nil {
		t.Fatalf("ExportToSheet: %v", err)
	}

	if got := len(client.data[fmt.Sprintf("%s/%s", sheetID, DefaultLessonsRange)]); got != 2 {
		t.Fatalf("lessons tab row count = %d, want 2 (header + 1 lesson)", got)
	}
	if got := len(client.data[fmt.Sprintf("%s/%s", sheetID, DefaultMetadataRange)]); got < 8 {
		t.Fatalf("metadata tab row count = %d, want >= 8", got)
	}

	// Unmodified re-import produces zero events.
	noops, err := ImportFromSheet(ctx, client, st, sg.ID, proj.Version, "bob", sheetID)
	if err != nil {
		t.Fatalf("ImportFromSheet noop: %v", err)
	}
	if len(noops) != 0 {
		t.Fatalf("expected 0 noop events, got %d", len(noops))
	}

	// Modify both tabs and re-import.
	metaRows := client.data[fmt.Sprintf("%s/%s", sheetID, DefaultMetadataRange)]
	for i := range metaRows {
		if metaRows[i][0] == "total_attendance" {
			metaRows[i][1] = "80"
		}
	}
	lessonRows := client.data[fmt.Sprintf("%s/%s", sheetID, DefaultLessonsRange)]
	lessonRows[1][5] = "47t"
	lessonRows = append(lessonRows, []any{"Afternoon", "", "lesson", "Jane Doe", "Denson 1991", "142", "Stratfield", "", "false"})
	client.data[fmt.Sprintf("%s/%s", sheetID, DefaultLessonsRange)] = lessonRows

	imported, err := ImportFromSheet(ctx, client, st, sg.ID, proj.Version, "bob", sheetID)
	if err != nil {
		t.Fatalf("ImportFromSheet edited: %v", err)
	}
	if len(imported) != 3 {
		t.Fatalf("expected 3 events (metadata + redline + new lesson), got %d", len(imported))
	}

	eventsAfter, _ := st.ListEvents(ctx, sg.ID)
	projAfter, err := Fold(eventsAfter)
	if err != nil {
		t.Fatalf("Fold after import: %v", err)
	}
	if projAfter.TotalAttendance == nil || *projAfter.TotalAttendance != 80 {
		t.Errorf("expected TotalAttendance=80, got %v", projAfter.TotalAttendance)
	}
	if len(projAfter.Entries) != 2 || projAfter.Entries[0].Lesson.Page != "47t" {
		t.Errorf("unexpected entries after sheet import: %+v", projAfter.Entries)
	}
}
