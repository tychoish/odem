package secretary

import "encoding/json"
import "github.com/tychoish/odem/pkg/secretary/model"

type Classification = model.Classification
type EventType = model.EventType
type BreakKind = model.BreakKind
type Singing = model.Singing
type Event = model.Event
type EventInput = model.EventInput
type SingingCreatedPayload = model.SingingCreatedPayload
type SessionStartedPayload = model.SessionStartedPayload
type LessonPayload = model.LessonPayload
type BreakPayload = model.BreakPayload
type MetadataPayload = model.MetadataPayload
type NotePayload = model.NotePayload
type RedlinePayload = model.RedlinePayload
type FinalizedPayload = model.FinalizedPayload

const (
	ClassRegular          = model.ClassRegular
	ClassPractice         = model.ClassPractice
	ClassAllDay           = model.ClassAllDay
	ClassConvention       = model.ClassConvention
	EventSingingCreated   = model.EventSingingCreated
	EventSessionStarted   = model.EventSessionStarted
	EventLessonRecorded   = model.EventLessonRecorded
	EventBreakRecorded    = model.EventBreakRecorded
	EventMetadataSet      = model.EventMetadataSet
	EventNoteAdded        = model.EventNoteAdded
	EventEntryRedlined    = model.EventEntryRedlined
	EventSingingFinalized = model.EventSingingFinalized
	BreakRecess           = model.BreakRecess
	BreakDinner           = model.BreakDinner
	BreakMemorial         = model.BreakMemorial
	BreakBusiness         = model.BreakBusiness
	BreakOpeningPrayer    = model.BreakOpeningPrayer
	BreakClosingPrayer    = model.BreakClosingPrayer
	BreakOther            = model.BreakOther
)

func ValidateMetadata(class Classification, meta MetadataPayload) error {
	return model.ValidateMetadata(class, meta)
}
func MustMarshalPayload(v any) json.RawMessage { return model.MustMarshalPayload(v) }
func NewEventInput(t EventType, payload any, actor string) (EventInput, error) {
	return model.NewEventInput(t, payload, actor)
}
func NewRedlineInput(seq int64, t EventType, tombstone bool, reason string, replacement any, actor string) (EventInput, error) {
	return model.NewRedlineInput(seq, t, tombstone, reason, replacement, actor)
}
