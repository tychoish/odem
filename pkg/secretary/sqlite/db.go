package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	_ "modernc.org/sqlite"

	"github.com/tychoish/odem/pkg/secretary/model"
)

//go:embed schema.sql
var schemaSQL string

const schemaVersion = 1

var (
	// ErrVersionConflict indicates that AppendEvents saw a stream version
	// different from expectedVersion.
	ErrVersionConflict = errors.New("secretary: version conflict")

	// ErrInvalidRedline indicates that an model.EventEntryRedlined event references a
	// missing sequence, a non-amendable event, or another redline event.
	ErrInvalidRedline = errors.New("secretary: invalid redline target")

	// ErrSingingNotFound indicates that the requested singing ID does not exist.
	ErrSingingNotFound = errors.New("secretary: singing not found")
)

// Store persists singings and their append-only event streams in SQLite.
type Store struct {
	db   *sql.DB
	path string
}

// Open opens or creates the persistent secretary SQLite database at dbPath and
// applies idempotent schema migrations using PRAGMA user_version.
func Open(ctx context.Context, dbPath string) (*Store, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, fmt.Errorf("secretary: db path is required")
	}
	isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
	if !isMemory {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("secretary: create db directory: %w", err)
		}
	}

	sqlDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("secretary: open sqlite %q: %w", dbPath, err)
	}
	// Single connection keeps SQLite writes serialized and preserves :memory: DBs.
	sqlDB.SetMaxOpenConns(1)

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("secretary: ping sqlite %q: %w", dbPath, err)
	}

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
	}
	if !isMemory {
		pragmas = append(pragmas, "PRAGMA journal_mode = WAL;")
	}
	for _, p := range pragmas {
		if _, err := sqlDB.ExecContext(ctx, p); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("secretary: exec %s: %w", p, err)
		}
	}

	if err := migrate(ctx, sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	return &Store{db: sqlDB, path: dbPath}, nil
}

// Close closes the underlying SQLite database handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Path returns the filesystem path (or ":memory:") passed to Open.
func (s *Store) Path() string {
	return s.path
}

func migrate(ctx context.Context, sqlDB *sql.DB) error {
	var current int
	if err := sqlDB.QueryRowContext(ctx, "PRAGMA user_version;").Scan(&current); err != nil {
		return fmt.Errorf("secretary: read schema version: %w", err)
	}
	if current > schemaVersion {
		return fmt.Errorf("secretary: database schema version %d is newer than supported version %d", current, schemaVersion)
	}
	if current == schemaVersion {
		return nil
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("secretary: begin migration tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return fmt.Errorf("secretary: apply schema: %w", err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d;", schemaVersion)); err != nil {
		return fmt.Errorf("secretary: set schema version: %w", err)
	}
	return tx.Commit()
}

// CreateSinging persists a new singing record and writes its initial
// model.EventSingingCreated event (sequence_number = 1) atomically.
func (s *Store) CreateSinging(ctx context.Context, sg model.Singing, actor string) (model.Singing, error) {
	if err := sg.Validate(); err != nil {
		return model.Singing{}, err
	}
	if sg.ID == "" {
		sg.ID = newID("sg")
	}
	if sg.CreatedAt.IsZero() {
		sg.CreatedAt = time.Now().UTC().Truncate(time.Second)
	} else {
		sg.CreatedAt = sg.CreatedAt.UTC().Truncate(time.Second)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Singing{}, fmt.Errorf("secretary: begin create tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var finalizedAt *string
	if sg.FinalizedAt != nil {
		v := sg.FinalizedAt.UTC().Format(time.RFC3339)
		finalizedAt = &v
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO singings (id, title, location, classification, start_date, end_date, calendar_rule_id, default_book, created_at, finalized_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sg.ID,
		sg.Title,
		sg.Location,
		string(sg.Classification),
		sg.StartDate,
		sg.EndDate,
		sg.CalendarRuleID,
		sg.DefaultBook,
		sg.CreatedAt.Format(time.RFC3339),
		finalizedAt,
	)
	if err != nil {
		return model.Singing{}, fmt.Errorf("secretary: insert singing: %w", err)
	}

	payload := model.MustMarshalPayload(model.SingingCreatedPayload{
		Title:          sg.Title,
		Location:       sg.Location,
		Classification: sg.Classification,
		StartDate:      sg.StartDate,
		EndDate:        sg.EndDate,
		CalendarRuleID: sg.CalendarRuleID,
		DefaultBook:    sg.DefaultBook,
	})
	evID := newID("ev")
	_, err = tx.ExecContext(ctx, `
		INSERT INTO singing_events (id, singing_id, sequence_number, type, payload, amends_sequence, actor, created_at)
		VALUES (?, ?, 1, ?, ?, NULL, ?, ?)`,
		evID,
		sg.ID,
		string(model.EventSingingCreated),
		string(payload),
		actor,
		sg.CreatedAt.Format(time.RFC3339),
	)
	if err != nil {
		return model.Singing{}, fmt.Errorf("secretary: insert singing_created event: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return model.Singing{}, fmt.Errorf("secretary: commit create singing: %w", err)
	}
	return sg, nil
}

// GetSinging fetches a singing record by ID.
func (s *Store) GetSinging(ctx context.Context, singingID string) (model.Singing, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, title, location, classification, start_date, end_date, calendar_rule_id, default_book, created_at, finalized_at
		FROM singings
		WHERE id = ?`, singingID)
	sg, err := scanSinging(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Singing{}, fmt.Errorf("%w: %s", ErrSingingNotFound, singingID)
	}
	return sg, err
}

// ListSingings returns all singings ordered by start_date descending, then created_at descending.
func (s *Store) ListSingings(ctx context.Context) ([]model.Singing, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, title, location, classification, start_date, end_date, calendar_rule_id, default_book, created_at, finalized_at
		FROM singings
		ORDER BY start_date DESC, created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("secretary: list singings: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []model.Singing
	for rows.Next() {
		sg, err := scanSinging(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("secretary: iterate singings: %w", err)
	}
	return out, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSinging(sc scanner) (model.Singing, error) {
	var sg model.Singing
	var class string
	var createdStr string
	var finalizedStr sql.NullString
	err := sc.Scan(
		&sg.ID,
		&sg.Title,
		&sg.Location,
		&class,
		&sg.StartDate,
		&sg.EndDate,
		&sg.CalendarRuleID,
		&sg.DefaultBook,
		&createdStr,
		&finalizedStr,
	)
	if err != nil {
		return model.Singing{}, err
	}
	sg.Classification = model.Classification(class)
	created, err := parseTimestamp(createdStr)
	if err != nil {
		return model.Singing{}, fmt.Errorf("secretary: parse singing created_at %q: %w", createdStr, err)
	}
	sg.CreatedAt = created
	if finalizedStr.Valid && finalizedStr.String != "" {
		ft, err := parseTimestamp(finalizedStr.String)
		if err != nil {
			return model.Singing{}, fmt.Errorf("secretary: parse singing finalized_at %q: %w", finalizedStr.String, err)
		}
		sg.FinalizedAt = &ft
	}
	return sg, nil
}

func parseTimestamp(raw string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, raw)
}

func newID(prefix string) string {
	return fmt.Sprintf("%s-%s", prefix, uuid.New())
}
