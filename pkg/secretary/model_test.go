package secretary

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestClassificationValidationAndDefaults(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		class    Classification
		wantErr  bool
		officers bool
		multiDay bool
		sessions []string
	}{
		{ClassRegular, false, false, false, []string{"Main"}},
		{ClassPractice, false, false, false, []string{"Main"}},
		{ClassAllDay, false, true, false, []string{"Morning", "Afternoon"}},
		{ClassConvention, false, true, true, []string{"Saturday Morning", "Saturday Afternoon", "Sunday Morning", "Sunday Afternoon"}},
		{Classification("bogus"), true, false, false, []string{"Main"}},
	} {
		err := tc.class.Validate()
		if (err != nil) != tc.wantErr {
			t.Errorf("%q.Validate() err=%v, wantErr=%v", tc.class, err, tc.wantErr)
		}
		if got := tc.class.RequiresOfficers(); got != tc.officers {
			t.Errorf("%q.RequiresOfficers()=%v, want %v", tc.class, got, tc.officers)
		}
		if got := tc.class.SupportsMultiDay(); got != tc.multiDay {
			t.Errorf("%q.SupportsMultiDay()=%v, want %v", tc.class, got, tc.multiDay)
		}
		if got := tc.class.DefaultSessions(); !slices.Equal(got, tc.sessions) {
			t.Errorf("%q.DefaultSessions()=%v, want %v", tc.class, got, tc.sessions)
		}
	}
}

func TestEventTypeAndBreakKindValidation(t *testing.T) {
	t.Parallel()

	validEvents := []EventType{
		EventSingingCreated,
		EventSessionStarted,
		EventLessonRecorded,
		EventBreakRecorded,
		EventMetadataSet,
		EventNoteAdded,
		EventEntryRedlined,
		EventSingingFinalized,
	}
	for _, ev := range validEvents {
		if err := ev.Validate(); err != nil {
			t.Errorf("valid EventType %q failed: %v", ev, err)
		}
	}
	if err := EventType("unknown").Validate(); err == nil {
		t.Error("expected error for invalid EventType")
	}

	validBreaks := []BreakKind{
		BreakRecess,
		BreakDinner,
		BreakMemorial,
		BreakBusiness,
		BreakOpeningPrayer,
		BreakClosingPrayer,
		BreakOther,
	}
	for _, bk := range validBreaks {
		if err := bk.Validate(); err != nil {
			t.Errorf("valid BreakKind %q failed: %v", bk, err)
		}
	}
	if err := BreakKind("nap").Validate(); err == nil {
		t.Error("expected error for invalid BreakKind")
	}
}

func TestSingingAndMetadataValidation(t *testing.T) {
	t.Parallel()

	s := Singing{
		Title:          "Liberty Church",
		Location:       "Henagar, AL",
		Classification: ClassAllDay,
		StartDate:      "2026-08-01",
		EndDate:        "2026-08-01",
	}
	if err := s.Validate(); err != nil {
		t.Fatalf("expected valid singing, got %v", err)
	}

	bad := s
	bad.EndDate = "2026-07-31"
	if err := bad.Validate(); err == nil {
		t.Error("expected error when end_date < start_date")
	}
	bad = s
	bad.Title = "  "
	if err := bad.Validate(); err == nil {
		t.Error("expected error for empty title")
	}

	neg := -1
	if err := ValidateMetadata(ClassAllDay, MetadataPayload{TotalAttendance: &neg}); err == nil {
		t.Error("expected error for negative total_attendance")
	}
	if err := ValidateMetadata(ClassConvention, MetadataPayload{Attendance: map[string]int{"Sat": -2}}); err == nil {
		t.Error("expected error for negative attendance entry")
	}
	if err := ValidateMetadata(ClassRegular, MetadataPayload{Classification: ClassConvention}); err != nil {
		t.Errorf("expected valid classification upgrade, got %v", err)
	}
}

func TestPayloadJSONRoundTrip(t *testing.T) {
	t.Parallel()

	lesson := LessonPayload{
		Session:   "Morning",
		Leader:    "Bud Oliver",
		CoLeaders: []string{"Jane Doe"},
		Book:      "Denson 1991",
		Page:      "47b",
		SongTitle: "Idumea",
		Key:       "A Minor",
		Notes:     "opening",
		InMemory:  "John Smith",
	}
	in, err := NewEventInput(EventLessonRecorded, lesson, "sec1")
	if err != nil {
		t.Fatalf("NewEventInput: %v", err)
	}
	var gotLesson LessonPayload
	if err := json.Unmarshal(in.Payload, &gotLesson); err != nil {
		t.Fatalf("unmarshal lesson: %v", err)
	}
	if gotLesson.Leader != lesson.Leader || gotLesson.Page != lesson.Page || !slices.Equal(gotLesson.CoLeaders, lesson.CoLeaders) {
		t.Errorf("round-trip mismatch: got %+v, want %+v", gotLesson, lesson)
	}

	redlineIn, err := NewRedlineInput(2, EventLessonRecorded, false, "misheard page", LessonPayload{
		Session: "Morning",
		Leader:  "Bud Oliver",
		Book:    "Denson 1991",
		Page:    "47t",
	}, "sec1")
	if err != nil {
		t.Fatalf("NewRedlineInput: %v", err)
	}
	if redlineIn.AmendsSequence == nil || *redlineIn.AmendsSequence != 2 {
		t.Fatalf("expected AmendsSequence=2, got %v", redlineIn.AmendsSequence)
	}
	var gotRedline RedlinePayload
	if err := json.Unmarshal(redlineIn.Payload, &gotRedline); err != nil {
		t.Fatalf("unmarshal redline: %v", err)
	}
	if gotRedline.TargetSequence != 2 || gotRedline.Reason != "misheard page" {
		t.Errorf("unexpected redline payload: %+v", gotRedline)
	}

	ev := Event{
		ID:             "ev-1",
		SingingID:      "sg-1",
		SequenceNumber: 1,
		Type:           EventSingingCreated,
		Payload:        MustMarshalPayload(SingingCreatedPayload{Title: "Test", Classification: ClassRegular, StartDate: "2026-01-01"}),
		CreatedAt:      time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC),
	}
	b, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal Event: %v", err)
	}
	var gotEv Event
	if err := json.Unmarshal(b, &gotEv); err != nil {
		t.Fatalf("unmarshal Event: %v", err)
	}
	if gotEv.SequenceNumber != 1 || gotEv.Type != EventSingingCreated {
		t.Errorf("unexpected Event round-trip: %+v", gotEv)
	}
}
