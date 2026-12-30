package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/tychoish/odem/pkg/secretary/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "secretary.db")
	st, err := Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("Open(%q): %v", dbPath, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestStoreOpenAndIdempotentMigration(t *testing.T) {
	t.Parallel()
	dbPath := filepath.Join(t.TempDir(), "nested", "secretary.db")
	ctx := context.Background()

	st1, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	var ver int
	if err := st1.db.QueryRowContext(ctx, "PRAGMA user_version;").Scan(&ver); err != nil {
		t.Fatalf("query user_version: %v", err)
	}
	if ver != schemaVersion {
		t.Fatalf("user_version = %d, want %d", ver, schemaVersion)
	}
	if err := st1.Close(); err != nil {
		t.Fatalf("close first: %v", err)
	}

	st2, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer func() { _ = st2.Close() }()
	if st2.Path() != dbPath {
		t.Errorf("Path() = %q, want %q", st2.Path(), dbPath)
	}
}

func TestStoreSingingCRUD(t *testing.T) {
	t.Parallel()
	st := openTestStore(t)
	ctx := context.Background()

	if _, err := st.GetSinging(ctx, "missing"); !errors.Is(err, ErrSingingNotFound) {
		t.Fatalf("expected ErrSingingNotFound, got %v", err)
	}

	s1, err := st.CreateSinging(ctx, model.Singing{
		Title:          "Liberty Church",
		Location:       "Henagar, AL",
		Classification: model.ClassAllDay,
		StartDate:      "2026-08-01",
		DefaultBook:    "Denson 1991",
	}, "alice")
	if err != nil {
		t.Fatalf("CreateSinging s1: %v", err)
	}
	if s1.ID == "" {
		t.Fatal("expected generated singing ID")
	}

	s2, err := st.CreateSinging(ctx, model.Singing{
		Title:          "National Sacred Harp Convention",
		Location:       "Birmingham, AL",
		Classification: model.ClassConvention,
		StartDate:      "2026-06-11",
		EndDate:        "2026-06-13",
		CalendarRuleID: "nat-conv",
		DefaultBook:    "Denson 2025",
	}, "bob")
	if err != nil {
		t.Fatalf("CreateSinging s2: %v", err)
	}

	got, err := st.GetSinging(ctx, s1.ID)
	if err != nil {
		t.Fatalf("GetSinging: %v", err)
	}
	if got.Title != s1.Title || got.Classification != model.ClassAllDay || got.DefaultBook != "Denson 1991" {
		t.Errorf("GetSinging mismatch: got %+v, want %+v", got, s1)
	}

	list, err := st.ListSingings(ctx)
	if err != nil {
		t.Fatalf("ListSingings: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("len(ListSingings) = %d, want 2", len(list))
	}
	// Ordered by start_date DESC -> s1 (Aug) before s2 (Jun)
	if list[0].ID != s1.ID || list[1].ID != s2.ID {
		t.Errorf("unexpected list order: [%s, %s], want [%s, %s]", list[0].ID, list[1].ID, s1.ID, s2.ID)
	}

	// Verify initial singing_created event exists at sequence 1.
	var count int
	if err := st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM singing_events WHERE singing_id = ? AND sequence_number = 1 AND type = 'singing_created'", s1.ID).Scan(&count); err != nil {
		t.Fatalf("check event: %v", err)
	}
	if count != 1 {
		t.Errorf("expected 1 singing_created event, got %d", count)
	}
}
