package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tychoish/dbx"
	"strings"
	"time"

	"github.com/tychoish/odem/pkg/secretary/model"
)

// CurrentVersion returns the highest sequence_number persisted for singingID.
func (s *Store) CurrentVersion(ctx context.Context, singingID string) (int64, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM singings WHERE id = ?`, singingID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("%w: %s", ErrSingingNotFound, singingID)
		}
		return 0, fmt.Errorf("secretary: check singing %q: %w", singingID, err)
	}
	var ver int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence_number), 0) FROM singing_events WHERE singing_id = ?`, singingID).Scan(&ver); err != nil {
		return 0, fmt.Errorf("secretary: current version for %q: %w", singingID, err)
	}
	return ver, nil
}

// ListEvents returns all events for singingID ordered by sequence_number ascending.
func (s *Store) ListEvents(ctx context.Context, singingID string) ([]model.Event, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM singings WHERE id = ?`, singingID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrSingingNotFound, singingID)
		}
		return nil, fmt.Errorf("secretary: check singing %q: %w", singingID, err)
	}

	query, args := dbx.SQL(`SELECT id, singing_id, sequence_number, type, payload, amends_sequence, actor, created_at
        FROM singing_events WHERE singing_id = %? ORDER BY sequence_number ASC`, singingID)
	var events []model.Event
	for row, err := range dbx.Query[eventRow](ctx, s.db.QueryContext, query, args...) {
		if err != nil {
			return nil, fmt.Errorf("secretary: list events for %q: %w", singingID, err)
		}
		ev, err := row.event()
		if err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, nil
}

// AppendEvents atomically appends inputs to singingID's event stream if and
// only if its current MAX(sequence_number) equals expectedVersion.
// On version mismatch it returns ErrVersionConflict without writing any rows.
// Invalid redline targets return ErrInvalidRedline without writing any rows.
func (s *Store) AppendEvents(ctx context.Context, singingID string, expectedVersion int64, inputs []model.EventInput) ([]model.Event, error) {
	if len(inputs) == 0 {
		return nil, nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("secretary: begin append tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	query, args := dbx.SQL("SELECT classification FROM singings WHERE id = %?", singingID)
	classStr, err := dbx.QueryRow[string](ctx, tx.QueryContext, query, args...)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: %s", ErrSingingNotFound, singingID)
		}
		return nil, fmt.Errorf("secretary: check singing %q: %w", singingID, err)
	}
	class := model.Classification(classStr)

	var currentVersion int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(sequence_number), 0) FROM singing_events WHERE singing_id = ?`, singingID).Scan(&currentVersion); err != nil {
		return nil, fmt.Errorf("secretary: read version for %q: %w", singingID, err)
	}
	if currentVersion != expectedVersion {
		return nil, fmt.Errorf("%w: singing %s expected version %d, got %d", ErrVersionConflict, singingID, expectedVersion, currentVersion)
	}

	var existingTypes map[int64]model.EventType
	needsIndex := false
	for _, in := range inputs {
		if in.Type == model.EventEntryRedlined {
			needsIndex = true
			break
		}
	}
	if needsIndex {
		existingTypes, err = loadEventTypesTx(ctx, tx, singingID)
		if err != nil {
			return nil, err
		}
	} else {
		existingTypes = make(map[int64]model.EventType, len(inputs))
	}

	persisted := make([]model.Event, 0, len(inputs))
	nextSeq := currentVersion
	var finalizedAt *time.Time

	for i, in := range inputs {
		if err := in.Type.Validate(); err != nil {
			return nil, fmt.Errorf("secretary: event[%d]: %w", i, err)
		}
		if len(in.Payload) == 0 {
			in.Payload = json.RawMessage(`{}`)
		}
		if !json.Valid(in.Payload) {
			return nil, fmt.Errorf("secretary: event[%d] (%s): invalid JSON payload", i, in.Type)
		}

		payload, amends, err := validateEventInput(class, in, existingTypes)
		if err != nil {
			return nil, fmt.Errorf("secretary: event[%d]: %w", i, err)
		}

		nextSeq++
		ts := in.CreatedAt.UTC().Truncate(time.Second)
		if in.CreatedAt.IsZero() {
			ts = time.Now().UTC().Truncate(time.Second)
		}
		ev := model.Event{
			ID:             newID("ev"),
			SingingID:      singingID,
			SequenceNumber: nextSeq,
			Type:           in.Type,
			Payload:        payload,
			AmendsSequence: amends,
			Actor:          in.Actor,
			CreatedAt:      ts,
		}

		var amendsArg any
		if ev.AmendsSequence != nil {
			amendsArg = *ev.AmendsSequence
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO singing_events (id, singing_id, sequence_number, type, payload, amends_sequence, actor, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			ev.ID,
			ev.SingingID,
			ev.SequenceNumber,
			string(ev.Type),
			string(ev.Payload),
			amendsArg,
			ev.Actor,
			ev.CreatedAt.Format(time.RFC3339),
		)
		if err != nil {
			return nil, fmt.Errorf("secretary: insert event seq %d: %w", ev.SequenceNumber, err)
		}

		existingTypes[ev.SequenceNumber] = ev.Type
		if ev.Type == model.EventSingingFinalized {
			ft := ev.CreatedAt
			finalizedAt = &ft
		}
		persisted = append(persisted, ev)
	}

	if finalizedAt != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE singings SET finalized_at = ? WHERE id = ?`, finalizedAt.Format(time.RFC3339), singingID); err != nil {
			return nil, fmt.Errorf("secretary: update finalized_at: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("secretary: commit append events: %w", err)
	}
	return persisted, nil
}

func validateEventInput(class model.Classification, in model.EventInput, existingTypes map[int64]model.EventType) (json.RawMessage, *int64, error) {
	switch in.Type {
	case model.EventSingingCreated:
		return nil, nil, fmt.Errorf("singing_created can only be written via CreateSinging")

	case model.EventSessionStarted:
		decoded, err := model.DecodeEvent[model.SessionStartedPayload](model.Event{Type: in.Type, Payload: in.Payload})
		if err != nil {
			return nil, nil, fmt.Errorf("decode session_started: %w", err)
		}
		p := decoded.Data
		if strings.TrimSpace(p.Name) == "" {
			return nil, nil, fmt.Errorf("session_started requires name")
		}
		return in.Payload, nil, nil

	case model.EventLessonRecorded:
		decoded, err := model.DecodeEvent[model.LessonPayload](model.Event{Type: in.Type, Payload: in.Payload})
		if err != nil {
			return nil, nil, fmt.Errorf("decode lesson_recorded: %w", err)
		}
		p := decoded.Data
		if err := validateLessonPayload(p); err != nil {
			return nil, nil, err
		}
		return in.Payload, nil, nil

	case model.EventBreakRecorded:
		decoded, err := model.DecodeEvent[model.BreakPayload](model.Event{Type: in.Type, Payload: in.Payload})
		if err != nil {
			return nil, nil, fmt.Errorf("decode break_recorded: %w", err)
		}
		p := decoded.Data
		if err := p.Kind.Validate(); err != nil {
			return nil, nil, err
		}
		return in.Payload, nil, nil

	case model.EventMetadataSet:
		decoded, err := model.DecodeEvent[model.MetadataPayload](model.Event{Type: in.Type, Payload: in.Payload})
		if err != nil {
			return nil, nil, fmt.Errorf("decode metadata_set: %w", err)
		}
		p := decoded.Data
		if err := model.ValidateMetadata(class, p); err != nil {
			return nil, nil, err
		}
		return in.Payload, nil, nil

	case model.EventNoteAdded:
		decoded, err := model.DecodeEvent[model.NotePayload](model.Event{Type: in.Type, Payload: in.Payload})
		if err != nil {
			return nil, nil, fmt.Errorf("decode note_added: %w", err)
		}
		p := decoded.Data
		if strings.TrimSpace(p.Text) == "" {
			return nil, nil, fmt.Errorf("note_added requires text")
		}
		return in.Payload, nil, nil

	case model.EventEntryRedlined:
		var rp model.RedlinePayload
		if err := json.Unmarshal(in.Payload, &rp); err != nil {
			return nil, nil, fmt.Errorf("%w: decode entry_redlined: %v", ErrInvalidRedline, err)
		}
		target := rp.TargetSequence
		if in.AmendsSequence != nil {
			if target > 0 && target != *in.AmendsSequence {
				return nil, nil, fmt.Errorf("%w: amends_sequence %d disagrees with payload target_sequence %d", ErrInvalidRedline, *in.AmendsSequence, target)
			}
			target = *in.AmendsSequence
		}
		if target <= 0 {
			return nil, nil, fmt.Errorf("%w: target sequence must be > 0", ErrInvalidRedline)
		}
		targetType, ok := existingTypes[target]
		if !ok {
			return nil, nil, fmt.Errorf("%w: sequence %d does not exist", ErrInvalidRedline, target)
		}
		if targetType == model.EventEntryRedlined {
			return nil, nil, fmt.Errorf("%w: cannot redline another redline event (seq %d)", ErrInvalidRedline, target)
		}
		if targetType == model.EventSingingCreated {
			return nil, nil, fmt.Errorf("%w: cannot redline singing_created (seq %d); use metadata_set", ErrInvalidRedline, target)
		}
		if !rp.Tombstone {
			if len(rp.Replacement) == 0 || !json.Valid(rp.Replacement) {
				return nil, nil, fmt.Errorf("%w: non-tombstone redline for seq %d requires valid replacement JSON", ErrInvalidRedline, target)
			}
			if _, _, err := validateEventInput(class, model.EventInput{Type: targetType, Payload: rp.Replacement}, existingTypes); err != nil {
				return nil, nil, fmt.Errorf("%w: invalid replacement for seq %d (%s): %v", ErrInvalidRedline, target, targetType, err)
			}
		}
		rp.TargetSequence = target
		if rp.TargetType == "" {
			rp.TargetType = targetType
		}
		// Keep the original payload bytes. The resolved target is stored in
		// amends_sequence, and Fold uses that column when replaying redlines.
		return in.Payload, &target, nil

	case model.EventSingingFinalized:
		_, err := model.DecodeEvent[model.FinalizedPayload](model.Event{Type: in.Type, Payload: in.Payload})
		if err != nil {
			return nil, nil, fmt.Errorf("decode singing_finalized: %w", err)
		}
		return in.Payload, nil, nil

	default:
		return nil, nil, fmt.Errorf("unsupported event type %q", in.Type)
	}
}

func validateLessonPayload(p model.LessonPayload) error {
	if strings.TrimSpace(p.Leader) == "" {
		return fmt.Errorf("lesson requires leader")
	}
	if strings.TrimSpace(p.Page) == "" && strings.TrimSpace(p.SongTitle) == "" {
		return fmt.Errorf("lesson requires page or song_title")
	}
	return nil
}

func loadEventTypesTx(ctx context.Context, tx *sql.Tx, singingID string) (map[int64]model.EventType, error) {
	query, args := dbx.SQL("SELECT sequence_number, type FROM singing_events WHERE singing_id = %?", singingID)
	type eventTypeRow struct {
		Sequence int64           `dbx:"sequence_number"`
		Type     model.EventType `dbx:"type"`
	}
	out := make(map[int64]model.EventType)
	for row, err := range dbx.Query[eventTypeRow](ctx, tx.QueryContext, query, args...) {
		if err != nil {
			return nil, fmt.Errorf("secretary: load event types: %w", err)
		}
		out[row.Sequence] = row.Type
	}
	return out, nil
}

// eventRow is the persisted SQLite representation of an event.
type eventRow struct {
	ID             string          `dbx:"id"`
	SingingID      string          `dbx:"singing_id"`
	SequenceNumber int64           `dbx:"sequence_number"`
	Type           model.EventType `dbx:"type"`
	Payload        string          `dbx:"payload"`
	AmendsSequence sql.NullInt64   `dbx:"amends_sequence"`
	Actor          string          `dbx:"actor"`
	CreatedAt      string          `dbx:"created_at"`
}

func (row eventRow) event() (model.Event, error) {
	ts, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return model.Event{}, fmt.Errorf("secretary: parse event created_at %q: %w", row.CreatedAt, err)
	}
	ev := model.Event{ID: row.ID, SingingID: row.SingingID, SequenceNumber: row.SequenceNumber, Type: row.Type, Payload: json.RawMessage(row.Payload), Actor: row.Actor, CreatedAt: ts}
	if row.AmendsSequence.Valid {
		v := row.AmendsSequence.Int64
		ev.AmendsSequence = &v
	}
	return ev, nil
}
