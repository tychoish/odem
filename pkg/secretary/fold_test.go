package secretary

import (
	"testing"
	"time"
)

func TestFoldReplayRedlineAndTombstone(t *testing.T) {
	t.Parallel()
	base := time.Date(2026, 8, 1, 9, 0, 0, 0, time.UTC)
	seq2 := int64(2)
	seq4 := int64(4)
	total := 85

	events := []Event{
		{
			ID: "e1", SingingID: "sg1", SequenceNumber: 1, Type: EventSingingCreated,
			Payload: MustMarshalPayload(SingingCreatedPayload{
				Title: "Liberty Church", Location: "Henagar, AL",
				Classification: ClassAllDay, StartDate: "2026-08-01", DefaultBook: "Denson 1991",
			}),
			Actor: "sec", CreatedAt: base,
		},
		{
			ID: "e2", SingingID: "sg1", SequenceNumber: 2, Type: EventLessonRecorded,
			Payload: MustMarshalPayload(LessonPayload{
				Session: "Morning", Leader: "Bud Oliver", Page: "47b",
			}),
			Actor: "sec", CreatedAt: base.Add(time.Minute),
		},
		{
			ID: "e3", SingingID: "sg1", SequenceNumber: 3, Type: EventBreakRecorded,
			Payload: MustMarshalPayload(BreakPayload{
				Session: "Morning", Kind: BreakDinner, Label: "DINNER",
			}),
			Actor: "sec", CreatedAt: base.Add(2 * time.Minute),
		},
		{
			ID: "e4", SingingID: "sg1", SequenceNumber: 4, Type: EventNoteAdded,
			Payload: MustMarshalPayload(NotePayload{
				Session: "Afternoon", Category: "business", Text: "duplicate note",
			}),
			Actor: "sec", CreatedAt: base.Add(3 * time.Minute),
		},
		{
			ID: "e5", SingingID: "sg1", SequenceNumber: 5, Type: EventEntryRedlined,
			AmendsSequence: &seq2,
			Payload: MustMarshalPayload(RedlinePayload{
				TargetSequence: 2, TargetType: EventLessonRecorded, Reason: "misheard page",
				Replacement: MustMarshalPayload(LessonPayload{
					Session: "Morning", Leader: "Bud Oliver", Page: "47t", SongTitle: "Primrose",
				}),
			}),
			Actor: "chair", CreatedAt: base.Add(4 * time.Minute),
		},
		{
			ID: "e6", SingingID: "sg1", SequenceNumber: 6, Type: EventEntryRedlined,
			AmendsSequence: &seq4,
			Payload: MustMarshalPayload(RedlinePayload{
				TargetSequence: 4, TargetType: EventNoteAdded, Tombstone: true, Reason: "entered twice",
			}),
			Actor: "sec", CreatedAt: base.Add(5 * time.Minute),
		},
		{
			ID: "e7", SingingID: "sg1", SequenceNumber: 7, Type: EventMetadataSet,
			Payload: MustMarshalPayload(MetadataPayload{
				Officers:        map[string]string{"Chair": "Alice", "Secretary": "Bob"},
				TotalAttendance: &total,
			}),
			Actor: "sec", CreatedAt: base.Add(6 * time.Minute),
		},
		{
			ID: "e8", SingingID: "sg1", SequenceNumber: 8, Type: EventSingingFinalized,
			Payload: MustMarshalPayload(FinalizedPayload{Summary: "approved", SubmittedTo: "file"}),
			Actor:   "sec", CreatedAt: base.Add(7 * time.Minute),
		},
	}

	// Pass events in reverse order to verify deterministic sorting.
	reversed := make([]Event, len(events))
	for i := range events {
		reversed[len(events)-1-i] = events[i]
	}

	proj, err := Fold(reversed)
	if err != nil {
		t.Fatalf("Fold: %v", err)
	}

	if proj.Version != 8 || proj.EventCount != 8 {
		t.Errorf("version=%d count=%d, want 8/8", proj.Version, proj.EventCount)
	}
	if proj.RedlineCount != 2 || proj.TombstoneCount != 1 {
		t.Errorf("redlines=%d tombstones=%d, want 2/1", proj.RedlineCount, proj.TombstoneCount)
	}
	if len(proj.Entries) != 2 {
		t.Fatalf("len(Entries) = %d, want 2 (lesson replaced + break; note tombstoned)", len(proj.Entries))
	}
	lesson := proj.Entries[0]
	if !lesson.Redlined || lesson.Lesson == nil || lesson.Lesson.Page != "47t" || lesson.Lesson.Book != "Denson 1991" {
		t.Errorf("unexpected folded lesson: %+v", lesson)
	}
	if lesson.RedlineReason != "misheard page" || lesson.EffectiveSeq != 5 || lesson.RedlinedBySeq != 5 {
		t.Errorf("unexpected redline metadata: %+v", lesson)
	}
	if proj.Entries[1].Break == nil || proj.Entries[1].Break.Kind != BreakDinner {
		t.Errorf("unexpected break entry: %+v", proj.Entries[1])
	}
	if proj.Officers["Chair"] != "Alice" || proj.TotalAttendance == nil || *proj.TotalAttendance != 85 {
		t.Errorf("unexpected metadata: officers=%v total=%v", proj.Officers, proj.TotalAttendance)
	}
	if !proj.Finalized || proj.SubmittedTo != "file" {
		t.Errorf("expected finalized projection, got finalized=%v submitted=%q", proj.Finalized, proj.SubmittedTo)
	}

	trail, err := BuildAuditTrail(reversed)
	if err != nil {
		t.Fatalf("BuildAuditTrail: %v", err)
	}
	if len(trail) != 8 {
		t.Fatalf("len(AuditTrail) = %d, want 8", len(trail))
	}
	if trail[1].SupersededBy == nil || *trail[1].SupersededBy != 5 || trail[1].Tombstoned {
		t.Errorf("expected seq 2 superseded by 5 (not tombstoned), got %+v", trail[1])
	}
	if trail[3].SupersededBy == nil || *trail[3].SupersededBy != 6 || !trail[3].Tombstoned {
		t.Errorf("expected seq 4 tombstoned by 6, got %+v", trail[3])
	}
	if trail[4].Action != "replaced" || trail[5].Action != "tombstoned" {
		t.Errorf("unexpected audit actions: %q, %q", trail[4].Action, trail[5].Action)
	}
}
