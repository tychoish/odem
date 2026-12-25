package sqlite

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
)

func TestRedlinePreservesPayloadBytes(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	sg, err := st.CreateSinging(ctx, Singing{Title: "Test", Classification: ClassRegular, StartDate: "2026-12-25"}, "")
	if err != nil {
		t.Fatal(err)
	}
	lesson, _ := NewEventInput(EventLessonRecorded, LessonPayload{Leader: "Leader", Page: "47"}, "")
	if _, err := st.AppendEvents(ctx, sg.ID, 1, []EventInput{lesson}); err != nil {
		t.Fatal(err)
	}
	target := int64(2)
	raw := json.RawMessage(`{ "tombstone": true, "reason": "test" }`)
	events, err := st.AppendEvents(ctx, sg.ID, 2, []EventInput{{Type: EventEntryRedlined, Payload: raw, AmendsSequence: &target}})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(events[0].Payload, raw) {
		t.Fatalf("payload rewritten: %s", events[0].Payload)
	}
	if events[0].AmendsSequence == nil || *events[0].AmendsSequence != target {
		t.Fatal("target not resolved")
	}
}
