package db

import (
	"path/filepath"
	"testing"
)

func TestPathUsesTemporaryDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	if got := Path(); got != filepath.Join(dir, dbname) {
		t.Fatalf("Path() = %q", got)
	}
}
