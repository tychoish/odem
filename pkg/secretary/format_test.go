package secretary

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFormatMinutesGoldenFiles(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)

	totalAllDay := 85
	totalConv := 570

	cases := []struct {
		name   string
		golden string
		events []Event
	}{
		{
			name:   "regular",
			golden: "regular.golden",
			events: []Event{
				{ID: "e1", SingingID: "reg1", SequenceNumber: 1, Type: EventSingingCreated, CreatedAt: base,
					Payload: MustMarshalPayload(SingingCreatedPayload{
						Title: "Tuesday Evening Practice Singing", Location: "First Baptist Church, Seattle, WA",
						Classification: ClassRegular, StartDate: "2026-05-12", DefaultBook: "Denson 1991",
					})},
				{ID: "e2", SingingID: "reg1", SequenceNumber: 2, Type: EventLessonRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(LessonPayload{Leader: "Bud Oliver", Page: "47b"})},
				{ID: "e3", SingingID: "reg1", SequenceNumber: 3, Type: EventLessonRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(LessonPayload{Leader: "Jane Doe", Book: "Cooper 2012", Page: "142"})},
				{ID: "e4", SingingID: "reg1", SequenceNumber: 4, Type: EventBreakRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(BreakPayload{Kind: BreakClosingPrayer, Leader: "Alice Smith"})},
			},
		},
		{
			name:   "all_day",
			golden: "all_day.golden",
			events: []Event{
				{ID: "e1", SingingID: "ad1", SequenceNumber: 1, Type: EventSingingCreated, CreatedAt: base,
					Payload: MustMarshalPayload(SingingCreatedPayload{
						Title: "Liberty Church All-Day Singing", Location: "Henagar, AL",
						Classification: ClassAllDay, StartDate: "2026-08-01", DefaultBook: "Denson 1991",
					})},
				{ID: "e2", SingingID: "ad1", SequenceNumber: 2, Type: EventMetadataSet, CreatedAt: base,
					Payload: MustMarshalPayload(MetadataPayload{
						Officers:        map[string]string{"Chair": "Alice Smith", "Vice Chair": "Bob Jones", "Secretary": "Carol Lee"},
						ArrangingComm:   []string{"Dan Brown", "Eve White"},
						TotalAttendance: &totalAllDay,
						NextYearDate:    "First Saturday in August, 2027",
					})},
				{ID: "e3", SingingID: "ad1", SequenceNumber: 3, Type: EventSessionStarted, CreatedAt: base,
					Payload: MustMarshalPayload(SessionStartedPayload{Name: "Morning"})},
				{ID: "e4", SingingID: "ad1", SequenceNumber: 4, Type: EventBreakRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(BreakPayload{Kind: BreakOpeningPrayer, Leader: "Alice Smith"})},
				{ID: "e5", SingingID: "ad1", SequenceNumber: 5, Type: EventLessonRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(LessonPayload{Leader: "Bud Oliver", Page: "47b"})},
				{ID: "e6", SingingID: "ad1", SequenceNumber: 6, Type: EventBreakRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(BreakPayload{Kind: BreakDinner})},
				{ID: "e7", SingingID: "ad1", SequenceNumber: 7, Type: EventSessionStarted, CreatedAt: base,
					Payload: MustMarshalPayload(SessionStartedPayload{Name: "Afternoon"})},
				{ID: "e8", SingingID: "ad1", SequenceNumber: 8, Type: EventLessonRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(LessonPayload{Leader: "Jane Doe", CoLeaders: []string{"Bob Jones"}, Page: "34t"})},
				{ID: "e9", SingingID: "ad1", SequenceNumber: 9, Type: EventBreakRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(BreakPayload{Kind: BreakClosingPrayer, Leader: "Carol Lee"})},
			},
		},
		{
			name:   "convention",
			golden: "convention.golden",
			events: []Event{
				{ID: "e1", SingingID: "conv1", SequenceNumber: 1, Type: EventSingingCreated, CreatedAt: base,
					Payload: MustMarshalPayload(SingingCreatedPayload{
						Title: "National Sacred Harp Convention", Location: "Birmingham, AL",
						Classification: ClassConvention, StartDate: "2026-06-11", EndDate: "2026-06-13", DefaultBook: "Denson 1991",
					})},
				{ID: "e2", SingingID: "conv1", SequenceNumber: 2, Type: EventMetadataSet, CreatedAt: base,
					Payload: MustMarshalPayload(MetadataPayload{
						Officers:         map[string]string{"Chair": "Alice Smith", "Vice Chair": "Bob Jones", "Secretary": "Carol Lee", "Treasurer": "Dan Brown"},
						MemorialDeceased: []string{"John Smith", "Mary Roe"},
						MemorialSickShut: []string{"Tom Thumb"},
						Resolutions:      []string{"Thanks to the host committee."},
						Attendance:       map[string]int{"Thursday": 150, "Friday": 180, "Saturday": 240},
						TotalAttendance:  &totalConv,
					})},
				{ID: "e3", SingingID: "conv1", SequenceNumber: 3, Type: EventSessionStarted, CreatedAt: base,
					Payload: MustMarshalPayload(SessionStartedPayload{Name: "Saturday Morning", Date: "2026-06-13"})},
				{ID: "e4", SingingID: "conv1", SequenceNumber: 4, Type: EventLessonRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(LessonPayload{Leader: "Bud Oliver", Page: "47b", InMemory: "John Smith"})},
				{ID: "e5", SingingID: "conv1", SequenceNumber: 5, Type: EventBreakRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(BreakPayload{Kind: BreakMemorial, Leader: "Bob Jones"})},
				{ID: "e6", SingingID: "conv1", SequenceNumber: 6, Type: EventBreakRecorded, CreatedAt: base,
					Payload: MustMarshalPayload(BreakPayload{Kind: BreakBusiness})},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			proj, err := Fold(tc.events)
			if err != nil {
				t.Fatalf("Fold: %v", err)
			}
			got, err := FormatMinutesText(proj)
			if err != nil {
				t.Fatalf("FormatMinutesText: %v", err)
			}
			wantBytes, err := os.ReadFile(filepath.Join("testdata", tc.golden))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			if got != string(wantBytes) {
				t.Errorf("golden mismatch for %s:\n--- got ---\n%s--- want ---\n%s", tc.name, got, string(wantBytes))
			}

			bundle, err := BuildSubmissionBundle(proj, tc.events)
			if err != nil {
				t.Fatalf("BuildSubmissionBundle: %v", err)
			}
			jb, err := FormatSubmissionJSON(bundle)
			if err != nil {
				t.Fatalf("FormatSubmissionJSON: %v", err)
			}
			var decoded SubmissionBundle
			if err := json.Unmarshal(jb, &decoded); err != nil {
				t.Fatalf("unmarshal bundle json: %v", err)
			}
			if decoded.MinutesText != got || decoded.EventCount != len(tc.events) {
				t.Errorf("unexpected bundle: %+v", decoded)
			}
		})
	}
}
