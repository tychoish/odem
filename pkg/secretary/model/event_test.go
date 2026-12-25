package model

import (
	"encoding/json"
	"testing"
)

func TestTypedEventRoundTrip(t *testing.T) {
	original := TypedEvent[LessonPayload]{Event: Event{ID: "test", Type: EventLessonRecorded}, Data: LessonPayload{Leader: "Leader", Page: "47"}}
	raw, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var decoded TypedEvent[LessonPayload]
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ID != original.ID || decoded.Data.Leader != original.Data.Leader || decoded.Data.Page != original.Data.Page {
		t.Fatalf("round trip: %+v", decoded)
	}
	if err := json.Unmarshal([]byte(`{"payload":42}`), &decoded); err == nil {
		t.Fatal("accepted invalid lesson payload")
	}
}
