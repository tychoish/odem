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

	"github.com/tychoish/dbx"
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
		t := sg.FinalizedAt.UTC().Truncate(time.Second)
		sg.FinalizedAt = &t
		v := t.Format(time.RFC3339)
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

const singingColumns = `SELECT id, title, location, classification, start_date, end_date,
 calendar_rule_id, default_book, created_at, finalized_at FROM singings`

// GetSinging fetches a singing record by ID.
func (s *Store) GetSinging(ctx context.Context, singingID string) (model.Singing, error) {
	query, args := dbx.SQL(fmt.Sprintf("%s WHERE id = %%?", singingColumns), singingID)
	for row, err := range dbx.Query[singingRow](ctx, s.db.QueryContext, query, args...) {
		if err != nil {
			return model.Singing{}, fmt.Errorf("secretary: get singing: %w", err)
		}
		return row.singing()
	}
	return model.Singing{}, fmt.Errorf("%w: %s", ErrSingingNotFound, singingID)
}

// ListSingings returns singings ordered by start date and creation time.
func (s *Store) ListSingings(ctx context.Context) ([]model.Singing, error) {
	query := fmt.Sprintf("%s ORDER BY start_date DESC, created_at DESC", singingColumns)
	var out []model.Singing
	for row, err := range dbx.Query[singingRow](ctx, s.db.QueryContext, query) {
		if err != nil {
			return nil, fmt.Errorf("secretary: list singings: %w", err)
		}
		sg, err := row.singing()
		if err != nil {
			return nil, err
		}
		out = append(out, sg)
	}
	return out, nil
}

type singingRow struct {
	ID             string               `dbx:"id"`
	Title          string               `dbx:"title"`
	Location       string               `dbx:"location"`
	Classification model.Classification `dbx:"classification"`
	StartDate      string               `dbx:"start_date"`
	EndDate        string               `dbx:"end_date"`
	CalendarRuleID string               `dbx:"calendar_rule_id"`
	DefaultBook    string               `dbx:"default_book"`
	CreatedAt      string               `dbx:"created_at"`
	FinalizedAt    sql.NullString       `dbx:"finalized_at"`
}

func (row singingRow) singing() (model.Singing, error) {
	created, err := parseTimestamp(row.CreatedAt)
	if err != nil {
		return model.Singing{}, fmt.Errorf("secretary: parse singing created_at %q: %w", row.CreatedAt, err)
	}
	sg := model.Singing{ID: row.ID, Title: row.Title, Location: row.Location, Classification: row.Classification, StartDate: row.StartDate, EndDate: row.EndDate, CalendarRuleID: row.CalendarRuleID, DefaultBook: row.DefaultBook, CreatedAt: created}
	if row.FinalizedAt.Valid && row.FinalizedAt.String != "" {
		ft, err := parseTimestamp(row.FinalizedAt.String)
		if err != nil {
			return model.Singing{}, fmt.Errorf("secretary: parse singing finalized_at %q: %w", row.FinalizedAt.String, err)
		}
		sg.FinalizedAt = &ft
	}
	return sg, nil
}

func parseTimestamp(raw string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, raw)
}

func newID(prefix string) string {
	return fmt.Sprintf("%s-%s", prefix, uuid.New())
}
