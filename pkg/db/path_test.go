package db

import (
	"path/filepath"
	"testing"
)

func TestDBPathUsesTemporaryDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	if got, want := getDBpath(), filepath.Join(dir, dbname); got != want {
		t.Fatalf("database path = %q, want %q", got, want)
	}
}
