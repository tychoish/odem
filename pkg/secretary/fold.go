package secretary

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"
)

// Entry represents a single active lesson, break, or note in a folded singing
// projection after applying any redline replacements or tombstones.
type Entry struct {
	SequenceNumber int64          `json:"sequence_number"`
	EffectiveSeq   int64          `json:"effective_seq"`
	Session        string         `json:"session"`
	Type           EventType      `json:"type"`
	Lesson         *LessonPayload `json:"lesson,omitempty"`
	Break          *BreakPayload  `json:"break,omitempty"`
	Note           *NotePayload   `json:"note,omitempty"`
	Redlined       bool           `json:"redlined,omitempty"`
	RedlineReason  string         `json:"redline_reason,omitempty"`
	RedlinedBySeq  int64          `json:"redlined_by_seq,omitempty"`
	Actor          string         `json:"actor,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
}

// SessionProjection groups entries belonging to a single named session.
type SessionProjection struct {
	Name    string  `json:"name"`
	Date    string  `json:"date,omitempty"`
	Entries []Entry `json:"entries"`
}

// Projection is the deterministically folded current state of a singing stream.
type Projection struct {
	Singing          Singing             `json:"singing"`
	Version          int64               `json:"version"`
	Officers         map[string]string   `json:"officers,omitempty"`
	ArrangingComm    []string            `json:"arranging_committee,omitempty"`
	MemorialDeceased []string            `json:"memorial_deceased,omitempty"`
	MemorialSickShut []string            `json:"memorial_sick_shut_in,omitempty"`
	Resolutions      []string            `json:"resolutions,omitempty"`
	Attendance       map[string]int      `json:"attendance,omitempty"`
	TotalAttendance  *int                `json:"total_attendance,omitempty"`
	NextYearDate     string              `json:"next_year_date,omitempty"`
	Additional       map[string]string   `json:"additional,omitempty"`
	Sessions         []SessionProjection `json:"sessions"`
	Entries          []Entry             `json:"entries"`
	Finalized        bool                `json:"finalized,omitempty"`
	FinalizedSummary string              `json:"finalized_summary,omitempty"`
	SubmittedTo      string              `json:"submitted_to,omitempty"`
	EventCount       int                 `json:"event_count"`
	RedlineCount     int                 `json:"redline_count"`
	TombstoneCount   int                 `json:"tombstone_count"`
}

// AuditEntry describes a single immutable event along with its redline status.
type AuditEntry struct {
	SequenceNumber int64     `json:"sequence_number"`
	Type           EventType `json:"type"`
	Action         string    `json:"action"`
	AmendsSequence *int64    `json:"amends_sequence,omitempty"`
	Actor          string    `json:"actor,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	Summary        string    `json:"summary"`
	Reason         string    `json:"reason,omitempty"`
	SupersededBy   *int64    `json:"superseded_by,omitempty"`
	Tombstoned     bool      `json:"tombstoned,omitempty"`
}

type redlineRecord struct {
	event   Event
	payload RedlinePayload
}

// Fold replays events in monotonic sequence order using a two-pass redline
// resolution strategy: pass 1 indexes all EventEntryRedlined amendments by
// target sequence (latest amendment wins for the same target), and pass 2
// projects active state without mutating or dropping historical metadata.
func Fold(events []Event) (*Projection, error) {
	sorted := sortEventsCopy(events)
	proj := &Projection{
		EventCount: len(sorted),
	}

	// Pass 1: index redlines by target sequence.
	redlines := make(map[int64]redlineRecord)
	for _, ev := range sorted {
		if ev.SequenceNumber > proj.Version {
			proj.Version = ev.SequenceNumber
		}
		if ev.Type != EventEntryRedlined {
			continue
		}
		var rp RedlinePayload
		if err := json.Unmarshal(ev.Payload, &rp); err != nil {
			return nil, fmt.Errorf("secretary: fold redline seq %d: %w", ev.SequenceNumber, err)
		}
		target := rp.TargetSequence
		if ev.AmendsSequence != nil && *ev.AmendsSequence > 0 {
			target = *ev.AmendsSequence
		}
		if target <= 0 {
			return nil, fmt.Errorf("%w: redline seq %d missing target sequence", ErrInvalidRedline, ev.SequenceNumber)
		}
		rp.TargetSequence = target
		redlines[target] = redlineRecord{event: ev, payload: rp}
		proj.RedlineCount++
	}

	sessionIdx := make(map[string]int)
	ensureSession := func(name, date string) int {
		name = strings.TrimSpace(name)
		if name == "" {
			name = defaultSessionName(proj.Singing.Classification)
		}
		if idx, ok := sessionIdx[name]; ok {
			if date != "" && proj.Sessions[idx].Date == "" {
				proj.Sessions[idx].Date = date
			}
			return idx
		}
		idx := len(proj.Sessions)
		proj.Sessions = append(proj.Sessions, SessionProjection{Name: name, Date: date})
		sessionIdx[name] = idx
		return idx
	}

	activeSession := ""

	// Pass 2: replay events applying indexed redlines.
	for _, ev := range sorted {
		if ev.Type == EventEntryRedlined {
			continue
		}
		rl, hasRedline := redlines[ev.SequenceNumber]
		if hasRedline && rl.payload.Tombstone {
			proj.TombstoneCount++
			continue
		}

		payload := ev.Payload
		effectiveSeq := ev.SequenceNumber
		actor := ev.Actor
		createdAt := ev.CreatedAt
		redlined := false
		redlineReason := ""
		var redlinedBySeq int64
		if hasRedline {
			if len(rl.payload.Replacement) > 0 {
				payload = rl.payload.Replacement
			}
			effectiveSeq = rl.event.SequenceNumber
			if rl.event.Actor != "" {
				actor = rl.event.Actor
			}
			if !rl.event.CreatedAt.IsZero() {
				createdAt = rl.event.CreatedAt
			}
			redlined = true
			redlineReason = rl.payload.Reason
			redlinedBySeq = rl.event.SequenceNumber
		}

		switch ev.Type {
		case EventSingingCreated:
			var p SingingCreatedPayload
			if err := json.Unmarshal(payload, &p); err != nil {
				return nil, fmt.Errorf("secretary: fold singing_created seq %d: %w", ev.SequenceNumber, err)
			}
			proj.Singing.ID = ev.SingingID
			proj.Singing.Title = p.Title
			proj.Singing.Location = p.Location
			proj.Singing.Classification = p.Classification
			proj.Singing.StartDate = p.StartDate
			proj.Singing.EndDate = p.EndDate
			proj.Singing.CalendarRuleID = p.CalendarRuleID
			proj.Singing.DefaultBook = p.DefaultBook
			proj.Singing.CreatedAt = ev.CreatedAt
			activeSession = defaultSessionName(p.Classification)

		case EventSessionStarted:
			var p SessionStartedPayload
			if err := json.Unmarshal(payload, &p); err != nil {
				return nil, fmt.Errorf("secretary: fold session_started seq %d: %w", ev.SequenceNumber, err)
			}
			name := cmp.Or(strings.TrimSpace(p.Name), defaultSessionName(proj.Singing.Classification))
			ensureSession(name, p.Date)
			activeSession = name

		case EventMetadataSet:
			var p MetadataPayload
			if err := json.Unmarshal(payload, &p); err != nil {
				return nil, fmt.Errorf("secretary: fold metadata_set seq %d: %w", ev.SequenceNumber, err)
			}
			proj.applyMetadata(p)

		case EventLessonRecorded:
			var p LessonPayload
			if err := json.Unmarshal(payload, &p); err != nil {
				return nil, fmt.Errorf("secretary: fold lesson seq %d: %w", ev.SequenceNumber, err)
			}
			if p.Book == "" {
				p.Book = proj.Singing.DefaultBook
			}
			sess := cmp.Or(strings.TrimSpace(p.Session), activeSession, defaultSessionName(proj.Singing.Classification))
			p.Session = sess
			entry := Entry{
				SequenceNumber: ev.SequenceNumber,
				EffectiveSeq:   effectiveSeq,
				Session:        sess,
				Type:           ev.Type,
				Lesson:         &p,
				Redlined:       redlined,
				RedlineReason:  redlineReason,
				RedlinedBySeq:  redlinedBySeq,
				Actor:          actor,
				CreatedAt:      createdAt,
			}
			idx := ensureSession(sess, "")
			proj.Sessions[idx].Entries = append(proj.Sessions[idx].Entries, entry)
			proj.Entries = append(proj.Entries, entry)

		case EventBreakRecorded:
			var p BreakPayload
			if err := json.Unmarshal(payload, &p); err != nil {
				return nil, fmt.Errorf("secretary: fold break seq %d: %w", ev.SequenceNumber, err)
			}
			sess := cmp.Or(strings.TrimSpace(p.Session), activeSession, defaultSessionName(proj.Singing.Classification))
			p.Session = sess
			entry := Entry{
				SequenceNumber: ev.SequenceNumber,
				EffectiveSeq:   effectiveSeq,
				Session:        sess,
				Type:           ev.Type,
				Break:          &p,
				Redlined:       redlined,
				RedlineReason:  redlineReason,
				RedlinedBySeq:  redlinedBySeq,
				Actor:          actor,
				CreatedAt:      createdAt,
			}
			idx := ensureSession(sess, "")
			proj.Sessions[idx].Entries = append(proj.Sessions[idx].Entries, entry)
			proj.Entries = append(proj.Entries, entry)

		case EventNoteAdded:
			var p NotePayload
			if err := json.Unmarshal(payload, &p); err != nil {
				return nil, fmt.Errorf("secretary: fold note seq %d: %w", ev.SequenceNumber, err)
			}
			sess := cmp.Or(strings.TrimSpace(p.Session), activeSession, defaultSessionName(proj.Singing.Classification))
			p.Session = sess
			entry := Entry{
				SequenceNumber: ev.SequenceNumber,
				EffectiveSeq:   effectiveSeq,
				Session:        sess,
				Type:           ev.Type,
				Note:           &p,
				Redlined:       redlined,
				RedlineReason:  redlineReason,
				RedlinedBySeq:  redlinedBySeq,
				Actor:          actor,
				CreatedAt:      createdAt,
			}
			idx := ensureSession(sess, "")
			proj.Sessions[idx].Entries = append(proj.Sessions[idx].Entries, entry)
			proj.Entries = append(proj.Entries, entry)

		case EventSingingFinalized:
			var p FinalizedPayload
			if err := json.Unmarshal(payload, &p); err != nil {
				return nil, fmt.Errorf("secretary: fold finalized seq %d: %w", ev.SequenceNumber, err)
			}
			proj.Finalized = true
			proj.FinalizedSummary = p.Summary
			proj.SubmittedTo = p.SubmittedTo
			ft := ev.CreatedAt
			proj.Singing.FinalizedAt = &ft

		default:
			return nil, fmt.Errorf("secretary: unknown event type %q at seq %d", ev.Type, ev.SequenceNumber)
		}
	}

	return proj, nil
}

// BuildAuditTrail returns the full chronological event history annotated with
// which entries were superseded or tombstoned by redline events.
func BuildAuditTrail(events []Event) ([]AuditEntry, error) {
	sorted := sortEventsCopy(events)
	redlines := make(map[int64]redlineRecord)
	for _, ev := range sorted {
		if ev.Type != EventEntryRedlined {
			continue
		}
		var rp RedlinePayload
		if err := json.Unmarshal(ev.Payload, &rp); err != nil {
			return nil, fmt.Errorf("secretary: audit redline seq %d: %w", ev.SequenceNumber, err)
		}
		target := rp.TargetSequence
		if ev.AmendsSequence != nil && *ev.AmendsSequence > 0 {
			target = *ev.AmendsSequence
		}
		rp.TargetSequence = target
		redlines[target] = redlineRecord{event: ev, payload: rp}
	}

	trail := make([]AuditEntry, 0, len(sorted))
	for _, ev := range sorted {
		ae := AuditEntry{
			SequenceNumber: ev.SequenceNumber,
			Type:           ev.Type,
			AmendsSequence: ev.AmendsSequence,
			Actor:          ev.Actor,
			CreatedAt:      ev.CreatedAt,
		}
		if rl, ok := redlines[ev.SequenceNumber]; ok {
			seq := rl.event.SequenceNumber
			ae.SupersededBy = &seq
			ae.Tombstoned = rl.payload.Tombstone
			ae.Reason = rl.payload.Reason
		}

		switch ev.Type {
		case EventSingingCreated:
			var p SingingCreatedPayload
			_ = json.Unmarshal(ev.Payload, &p)
			ae.Action = "created"
			ae.Summary = fmt.Sprintf("Created singing %q (%s, %s)", p.Title, p.Classification, p.StartDate)
		case EventSessionStarted:
			var p SessionStartedPayload
			_ = json.Unmarshal(ev.Payload, &p)
			ae.Action = "session"
			ae.Summary = fmt.Sprintf("Started session %q", p.Name)
		case EventLessonRecorded:
			var p LessonPayload
			_ = json.Unmarshal(ev.Payload, &p)
			ae.Action = "recorded"
			ae.Summary = fmt.Sprintf("Lesson: %s — %s", p.Leader, formatPageRef(p.Page, p.Book, p.SongTitle))
		case EventBreakRecorded:
			var p BreakPayload
			_ = json.Unmarshal(ev.Payload, &p)
			ae.Action = "recorded"
			ae.Summary = fmt.Sprintf("Break (%s): %s", p.Kind, cmp.Or(p.Label, p.Notes, string(p.Kind)))
		case EventMetadataSet:
			ae.Action = "metadata"
			ae.Summary = "Updated singing metadata"
		case EventNoteAdded:
			var p NotePayload
			_ = json.Unmarshal(ev.Payload, &p)
			ae.Action = "recorded"
			ae.Summary = fmt.Sprintf("Note: %s", p.Text)
		case EventEntryRedlined:
			var rp RedlinePayload
			_ = json.Unmarshal(ev.Payload, &rp)
			target := rp.TargetSequence
			if ev.AmendsSequence != nil && *ev.AmendsSequence > 0 {
				target = *ev.AmendsSequence
			}
			ae.Reason = rp.Reason
			if rp.Tombstone {
				ae.Action = "tombstoned"
				ae.Summary = fmt.Sprintf("Redlined (tombstoned) seq %d", target)
			} else {
				ae.Action = "replaced"
				ae.Summary = fmt.Sprintf("Redlined (replaced) seq %d", target)
			}
			if rp.Reason != "" {
				ae.Summary = fmt.Sprintf("%s: %s", ae.Summary, rp.Reason)
			}
		case EventSingingFinalized:
			var p FinalizedPayload
			_ = json.Unmarshal(ev.Payload, &p)
			ae.Action = "finalized"
			ae.Summary = cmp.Or(p.Summary, "Singing finalized")
		default:
			ae.Action = "unknown"
			ae.Summary = string(ev.Type)
		}
		trail = append(trail, ae)
	}
	return trail, nil
}

func sortEventsCopy(events []Event) []Event {
	sorted := slices.Clone(events)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].SequenceNumber < sorted[j].SequenceNumber
	})
	return sorted
}

func defaultSessionName(class Classification) string {
	defs := class.DefaultSessions()
	if len(defs) > 0 {
		return defs[0]
	}
	return "Main"
}

func (proj *Projection) applyMetadata(p MetadataPayload) {
	if p.Title != "" {
		proj.Singing.Title = p.Title
	}
	if p.Location != "" {
		proj.Singing.Location = p.Location
	}
	if p.Classification != "" {
		proj.Singing.Classification = p.Classification
	}
	if p.StartDate != "" {
		proj.Singing.StartDate = p.StartDate
	}
	if p.EndDate != "" {
		proj.Singing.EndDate = p.EndDate
	}
	if p.DefaultBook != "" {
		proj.Singing.DefaultBook = p.DefaultBook
	}
	if len(p.Officers) > 0 {
		if proj.Officers == nil {
			proj.Officers = make(map[string]string, len(p.Officers))
		}
		maps.Copy(proj.Officers, p.Officers)
	}
	if p.ArrangingComm != nil {
		proj.ArrangingComm = slices.Clone(p.ArrangingComm)
	}
	if p.MemorialDeceased != nil {
		proj.MemorialDeceased = slices.Clone(p.MemorialDeceased)
	}
	if p.MemorialSickShut != nil {
		proj.MemorialSickShut = slices.Clone(p.MemorialSickShut)
	}
	if p.Resolutions != nil {
		proj.Resolutions = slices.Clone(p.Resolutions)
	}
	if len(p.Attendance) > 0 {
		if proj.Attendance == nil {
			proj.Attendance = make(map[string]int, len(p.Attendance))
		}
		maps.Copy(proj.Attendance, p.Attendance)
	}
	if p.TotalAttendance != nil {
		v := *p.TotalAttendance
		proj.TotalAttendance = &v
	}
	if p.NextYearDate != "" {
		proj.NextYearDate = p.NextYearDate
	}
	if len(p.Additional) > 0 {
		if proj.Additional == nil {
			proj.Additional = make(map[string]string, len(p.Additional))
		}
		maps.Copy(proj.Additional, p.Additional)
	}
}

func formatPageRef(page, book, title string) string {
	ref := page
	if book != "" {
		ref = fmt.Sprintf("%s (%s)", ref, book)
	}
	if title != "" {
		ref = fmt.Sprintf("%s %s", ref, title)
	}
	return strings.TrimSpace(ref)
}
