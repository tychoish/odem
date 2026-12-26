package ep

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tychoish/odem/pkg/odemcli"
	"github.com/tychoish/odem/pkg/secretary"
)

func TestSecretaryCLIHelpAndAliases(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"odem", "secretary", "--help"},
		{"odem", "sec", "--help"},
		{"odem", "secretary"},
	} {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, args, &buf); err != nil {
			t.Fatalf("%v failed: %v", args, err)
		}
		for _, want := range []string{"new", "list", "log", "redline", "show", "export", "import", "format"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("%v help missing %q:\n%s", args, want, buf.String())
			}
		}
	}
}

// This test overrides stdout and must remain non-parallel.
func TestSecretaryCLIOutputErrors(t *testing.T) {
	ctx := context.Background()
	confPath := filepath.Join(t.TempDir(), "odem.yaml")
	if err := os.WriteFile(confPath, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "secretary.db")
	st, err := secretary.Open(ctx, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	sg, createErr := st.CreateSinging(ctx, secretary.Singing{
		Title: "Output Test", Classification: secretary.ClassAllDay, StartDate: "2026-12-25",
	}, "tester")
	closeErr := st.Close()
	if createErr != nil {
		t.Fatal(createErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}

	closed, err := os.CreateTemp(t.TempDir(), "closed-stdout")
	if err != nil {
		t.Fatal(err)
	}
	if err := closed.Close(); err != nil {
		t.Fatal(err)
	}
	original := os.Stdout
	os.Stdout = closed
	defer func() { os.Stdout = original }()

	for _, tt := range []struct {
		name string
		args []string
	}{
		{"new", []string{"new", "--title", "New Test", "--class", "all_day", "--date", "2026-12-25"}},
		{"list", []string{"list"}},
		{"log", []string{"log", "--singing", sg.ID, "--kind", "note", "--notes", "test note"}},
		{"show", []string{"show", "--singing", sg.ID}},
		{"audit", []string{"show", "--singing", sg.ID, "--audit"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := append([]string{"odem", "--conf", confPath, "secretary"}, tt.args...)
			args = append(args, "--db", dbPath)
			var output bytes.Buffer
			if err := odemcli.Run(ctx, &RootCmd{}, args, &output); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("got %v; want closed stdout error", err)
			}
		})
	}
}
