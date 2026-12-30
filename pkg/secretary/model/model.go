// Package secretary implements event-sourced Sacred Harp singing minutes
// capture, redline editing, read-only minutes.db lookup, CSV and Google Sheets
// import/export, and canonical minutes formatting.
package model

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Classification identifies the kind of Sacred Harp singing being recorded.
type Classification string

const (
	ClassRegular    Classification = "regular"
	ClassPractice   Classification = "practice"
	ClassAllDay     Classification = "all_day"
	ClassConvention Classification = "convention"
)

// Validate returns an error if c is not a recognized singing classification.
func (c Classification) Validate() error {
	switch c {
	case ClassRegular, ClassPractice, ClassAllDay, ClassConvention:
		return nil
	default:
		return fmt.Errorf("secretary: invalid classification %q (want regular, practice, all_day, or convention)", c)
	}
}

// DefaultSessions returns the standard session names for the classification.
func (c Classification) DefaultSessions() []string {
	switch c {
	case ClassRegular, ClassPractice:
		return []string{"Main"}
	case ClassAllDay:
		return []string{"Morning", "Afternoon"}
	case ClassConvention:
		return []string{"Saturday Morning", "Saturday Afternoon", "Sunday Morning", "Sunday Afternoon"}
	default:
		return []string{"Main"}
	}
}

// RequiresOfficers reports whether the classification expects named officers
// (Chair, Vice Chair, Secretary) in canonical minutes output.
func (c Classification) RequiresOfficers() bool {
	return c == ClassAllDay || c == ClassConvention
}

// SupportsMultiDay reports whether the classification supports multi-day date
// ranges (StartDate..EndDate).
func (c Classification) SupportsMultiDay() bool {
	return c == ClassConvention
}

// EventType enumerates all immutable events in a singing's event stream.
type EventType string

const (
	EventSingingCreated   EventType = "singing_created"
	EventSessionStarted   EventType = "session_started"
	EventLessonRecorded   EventType = "lesson_recorded"
	EventBreakRecorded    EventType = "break_recorded"
	EventMetadataSet      EventType = "metadata_set"
	EventNoteAdded        EventType = "note_added"
	EventEntryRedlined    EventType = "entry_redlined"
	EventSingingFinalized EventType = "singing_finalized"
)

// Validate returns an error if t is not a recognized event type.
func (t EventType) Validate() error {
	switch t {
	case EventSingingCreated,
		EventSessionStarted,
		EventLessonRecorded,
		EventBreakRecorded,
		EventMetadataSet,
		EventNoteAdded,
		EventEntryRedlined,
		EventSingingFinalized:
		return nil
	default:
		return fmt.Errorf("secretary: invalid event type %q", t)
	}
}

// BreakKind categorizes non-lesson breaks and ceremonies in a singing.
type BreakKind string

const (
	BreakRecess        BreakKind = "recess"
	BreakDinner        BreakKind = "dinner"
	BreakMemorial      BreakKind = "memorial"
	BreakBusiness      BreakKind = "business"
	BreakOpeningPrayer BreakKind = "opening_prayer"
	BreakClosingPrayer BreakKind = "closing_prayer"
	BreakOther         BreakKind = "other"
)

// Validate returns an error if b is not a recognized break kind.
func (b BreakKind) Validate() error {
	switch b {
	case BreakRecess,
		BreakDinner,
		BreakMemorial,
		BreakBusiness,
		BreakOpeningPrayer,
		BreakClosingPrayer,
		BreakOther:
		return nil
	default:
		return fmt.Errorf("secretary: invalid break kind %q", b)
	}
}

// Singing holds the persistent top-level record for a singing event stream.
type Singing struct {
	ID             string         `json:"id"`
	Title          string         `json:"title"`
	Location       string         `json:"location"`
	Classification Classification `json:"classification"`
	StartDate      string         `json:"start_date"`
	EndDate        string         `json:"end_date,omitempty"`
	CalendarRuleID string         `json:"calendar_rule_id,omitempty"`
	DefaultBook    string         `json:"default_book,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	FinalizedAt    *time.Time     `json:"finalized_at,omitempty"`
}

// Validate checks that required fields and classification invariants hold.
func (s Singing) Validate() error {
	if strings.TrimSpace(s.Title) == "" {
		return fmt.Errorf("secretary: singing title is required")
	}
	if err := s.Classification.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(s.StartDate) == "" {
		return fmt.Errorf("secretary: singing start_date is required")
	}
	if s.EndDate != "" && s.EndDate < s.StartDate {
		return fmt.Errorf("secretary: end_date %q precedes start_date %q", s.EndDate, s.StartDate)
	}
	return nil
}

// Event is an immutable persisted event in a singing's append-only stream.
type Event struct {
	ID             string          `json:"id"`
	SingingID      string          `json:"singing_id"`
	SequenceNumber int64           `json:"sequence_number"`
	Type           EventType       `json:"type"`
	Payload        json.RawMessage `json:"payload"`
	AmendsSequence *int64          `json:"amends_sequence,omitempty"`
	Actor          string          `json:"actor,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

// EventInput represents a new event to append via Store.AppendEvents.
type EventInput struct {
	Type           EventType       `json:"type"`
	Payload        json.RawMessage `json:"payload"`
	AmendsSequence *int64          `json:"amends_sequence,omitempty"`
	Actor          string          `json:"actor,omitempty"`
	CreatedAt      time.Time       `json:"created_at,omitempty"`
}

// SingingCreatedPayload is recorded as sequence 1 when a singing is created.
type SingingCreatedPayload struct {
	Title          string         `json:"title"`
	Location       string         `json:"location"`
	Classification Classification `json:"classification"`
	StartDate      string         `json:"start_date"`
	EndDate        string         `json:"end_date,omitempty"`
	CalendarRuleID string         `json:"calendar_rule_id,omitempty"`
	DefaultBook    string         `json:"default_book,omitempty"`
}

// SessionStartedPayload opens or switches the active session block.
type SessionStartedPayload struct {
	Name string `json:"name"`
	Date string `json:"date,omitempty"`
}

// LessonPayload describes a single song leading.
type LessonPayload struct {
	Session   string   `json:"session,omitempty"`
	Leader    string   `json:"leader"`
	CoLeaders []string `json:"co_leaders,omitempty"`
	Book      string   `json:"book,omitempty"`
	Page      string   `json:"page"`
	SongTitle string   `json:"song_title,omitempty"`
	Key       string   `json:"key,omitempty"`
	Notes     string   `json:"notes,omitempty"`
	InMemory  string   `json:"in_memory,omitempty"`
}

// BreakPayload describes a recess, meal, memorial lesson, business meeting, or prayer.
type BreakPayload struct {
	Session string    `json:"session,omitempty"`
	Kind    BreakKind `json:"kind"`
	Label   string    `json:"label,omitempty"`
	Leader  string    `json:"leader,omitempty"`
	Notes   string    `json:"notes,omitempty"`
}

// MetadataPayload updates singing-level metadata such as officers, committee,
// classification, memorial lists, resolutions, or attendance.
type MetadataPayload struct {
	Title            string            `json:"title,omitempty"`
	Location         string            `json:"location,omitempty"`
	Classification   Classification    `json:"classification,omitempty"`
	StartDate        string            `json:"start_date,omitempty"`
	EndDate          string            `json:"end_date,omitempty"`
	DefaultBook      string            `json:"default_book,omitempty"`
	Officers         map[string]string `json:"officers,omitempty"`
	ArrangingComm    []string          `json:"arranging_committee,omitempty"`
	MemorialDeceased []string          `json:"memorial_deceased,omitempty"`
	MemorialSickShut []string          `json:"memorial_sick_shut_in,omitempty"`
	Resolutions      []string          `json:"resolutions,omitempty"`
	Attendance       map[string]int    `json:"attendance,omitempty"`
	TotalAttendance  *int              `json:"total_attendance,omitempty"`
	NextYearDate     string            `json:"next_year_date,omitempty"`
	Additional       map[string]string `json:"additional,omitempty"`
}

// NotePayload attaches a free-form summary, announcement, or business note.
type NotePayload struct {
	Session  string `json:"session,omitempty"`
	Category string `json:"category,omitempty"`
	Text     string `json:"text"`
}

// RedlinePayload replaces or tombstones a previously recorded entry identified
// by Event.AmendsSequence.
type RedlinePayload struct {
	TargetSequence int64           `json:"target_sequence"`
	TargetType     EventType       `json:"target_type,omitempty"`
	Tombstone      bool            `json:"tombstone,omitempty"`
	Reason         string          `json:"reason,omitempty"`
	Replacement    json.RawMessage `json:"replacement,omitempty"`
}

// FinalizedPayload marks a singing as finalized/submitted.
type FinalizedPayload struct {
	Summary     string `json:"summary,omitempty"`
	SubmittedTo string `json:"submitted_to,omitempty"`
}

// ValidateMetadata checks classification-aware invariants on MetadataPayload.
func ValidateMetadata(class Classification, meta MetadataPayload) error {
	if meta.Classification != "" {
		if err := meta.Classification.Validate(); err != nil {
			return err
		}
		class = meta.Classification
	}
	if class != "" {
		if err := class.Validate(); err != nil {
			return err
		}
	}
	if meta.StartDate != "" && meta.EndDate != "" && meta.EndDate < meta.StartDate {
		return fmt.Errorf("secretary: end_date %q precedes start_date %q", meta.EndDate, meta.StartDate)
	}
	if meta.TotalAttendance != nil && *meta.TotalAttendance < 0 {
		return fmt.Errorf("secretary: total_attendance cannot be negative: %d", *meta.TotalAttendance)
	}
	for k, v := range meta.Attendance {
		if v < 0 {
			return fmt.Errorf("secretary: attendance[%q] cannot be negative: %d", k, v)
		}
	}
	return nil
}

// MustMarshalPayload marshals v to JSON RawMessage, panicking only on
// unmarshalable types (never on valid payload structs).
func MustMarshalPayload(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("secretary: marshal payload %T: %v", v, err))
	}
	return b
}

// NewEventInput builds an EventInput by JSON-marshaling payload.
func NewEventInput(evType EventType, payload any, actor string) (EventInput, error) {
	if err := evType.Validate(); err != nil {
		return EventInput{}, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return EventInput{}, fmt.Errorf("secretary: marshal %s payload: %w", evType, err)
	}
	return EventInput{
		Type:    evType,
		Payload: raw,
		Actor:   actor,
	}, nil
}

// NewRedlineInput builds an EventInput for an EventEntryRedlined event targeting
// targetSeq. When tombstone is true, replacement is omitted.
func NewRedlineInput(targetSeq int64, targetType EventType, tombstone bool, reason string, replacement any, actor string) (EventInput, error) {
	if targetSeq <= 0 {
		return EventInput{}, fmt.Errorf("secretary: invalid redline target sequence %d", targetSeq)
	}
	var replRaw json.RawMessage
	if !tombstone && replacement != nil {
		var err error
		replRaw, err = json.Marshal(replacement)
		if err != nil {
			return EventInput{}, fmt.Errorf("secretary: marshal redline replacement: %w", err)
		}
	}
	payload := RedlinePayload{
		TargetSequence: targetSeq,
		TargetType:     targetType,
		Tombstone:      tombstone,
		Reason:         reason,
		Replacement:    replRaw,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return EventInput{}, fmt.Errorf("secretary: marshal redline payload: %w", err)
	}
	seq := targetSeq
	return EventInput{
		Type:           EventEntryRedlined,
		Payload:        raw,
		AmendsSequence: &seq,
		Actor:          actor,
	}, nil
}

// TypedEvent decodes a persisted event payload into its application type.
// JSON conversion belongs at persistence and transport boundaries; validators
// operate on Data directly.
type TypedEvent[T any] struct {
	Event
	Data T
}

// DecodeEvent returns an event with its decoded payload.
func DecodeEvent[T any](event Event) (TypedEvent[T], error) {
	out := TypedEvent[T]{Event: event}
	err := json.Unmarshal(event.Payload, &out.Data)
	return out, err
}

// MarshalJSON encodes Data at the transport boundary.
func (event TypedEvent[T]) MarshalJSON() ([]byte, error) {
	raw, err := json.Marshal(event.Data)
	if err != nil {
		return nil, err
	}
	envelope := event.Event
	envelope.Payload = raw
	return json.Marshal(envelope)
}

// UnmarshalJSON decodes both the envelope and its typed payload.
func (event *TypedEvent[T]) UnmarshalJSON(raw []byte) error {
	var envelope Event
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	decoded, err := DecodeEvent[T](envelope)
	if err != nil {
		return err
	}
	*event = decoded
	return nil
}
