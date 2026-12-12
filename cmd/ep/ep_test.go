package ep

import (
	"bytes"
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tychoish/fun/confl"
	"github.com/tychoish/odem/pkg/dispatch"
	"github.com/tychoish/odem/pkg/odemcli"
)

func TestRootConflValidate(t *testing.T) {
	t.Parallel()
	if err := confl.Validate(&RootCmd{}); err != nil {
		t.Fatalf("confl.Validate(&RootCmd{}) failed: %v", err)
	}
}

func TestReportAndFuzzyMatchDispatchRegistry(t *testing.T) {
	t.Parallel()

	expected := map[string]bool{}
	for op := range dispatch.AllMinutesAppOps() {
		if op.Registry().HasReporter() {
			expected[op.String()] = true
		}
	}

	for _, tc := range []struct {
		name string
		val  any
	}{
		{"FuzzyCmd", FuzzyCmd{}},
		{"ReportCmd", ReportCmd{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			typ := reflect.TypeOf(tc.val)
			reportOpType := reflect.TypeFor[dispatch.ReportOpCmd]()
			seen := map[string]bool{}
			for i := range typ.NumField() {
				f := typ.Field(i)
				if f.Type != reportOpType {
					continue
				}
				cmdName := f.Tag.Get("cmd")
				if cmdName == "" {
					t.Errorf("field %s missing cmd tag", f.Name)
					continue
				}
				if !expected[cmdName] {
					t.Errorf("unexpected ReportOpCmd %q not in dispatch registry", cmdName)
				}
				seen[cmdName] = true
			}
			for opName := range expected {
				if !seen[opName] {
					t.Errorf("%s missing ReportOpCmd for %q", tc.name, opName)
				}
			}
		})
	}
}

func TestCLIHelpAndAliases(t *testing.T) {
	t.Run("root no args prints help", func(t *testing.T) {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem"}, &buf); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"setup", "report", "fuzzy", "build", "version"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("root help missing %q:\n%s", want, buf.String())
			}
		}
	})

	t.Run("root --help", func(t *testing.T) {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "--help"}, &buf); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(buf.String(), "-conf") || !strings.Contains(buf.String(), "build") {
			t.Errorf("unexpected root --help:\n%s", buf.String())
		}
	})

	t.Run("build deploy --help via aliases", func(t *testing.T) {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "make", "push", "--help"}, &buf); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"odem build deploy", "build", "update", "restart", "service", "db"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("deploy help missing %q:\n%s", want, buf.String())
			}
		}
		for _, unwanted := range []string{"-conf", "-level"} {
			if strings.Contains(buf.String(), unwanted) {
				t.Errorf("subcommand help should not repeat root flag %q:\n%s", unwanted, buf.String())
			}
		}
	})

	t.Run("help build deploy restart exposes deploy flags", func(t *testing.T) {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "help", "build", "deploy", "restart"}, &buf); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"deploy.instance", "deploy.global", "dry-run"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("deploy restart help missing %q:\n%s", want, buf.String())
			}
		}
		if strings.Contains(buf.String(), "deploy.target") {
			t.Errorf("deploy restart help should not contain removed deploy.target:\n%s", buf.String())
		}
	})

	t.Run("docs README alias", func(t *testing.T) {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "docs", "README"}, &buf); err != nil {
			t.Fatalf("docs README failed: %v", err)
		}
	})

	t.Run("version alias v", func(t *testing.T) {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "v"}, &buf); err != nil {
			t.Fatalf("v alias failed: %v", err)
		}
	})

	t.Run("build no subcommand prints build help", func(t *testing.T) {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "build"}, &buf); err != nil {
			t.Fatalf("build help failed: %v", err)
		}
		for _, want := range []string{"odem build", "deploy", "release"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("build help missing %q:\n%s", want, buf.String())
			}
		}
	})

	t.Run("invalid level returns error", func(t *testing.T) {
		var buf bytes.Buffer
		err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "-level", "not-a-level", "hack"}, &buf)
		if err == nil {
			t.Fatal("expected invalid level error, got nil")
		}
	})

	t.Run("upload requires tag", func(t *testing.T) {
		var buf bytes.Buffer
		err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "build", "release", "upload"}, &buf)
		if err == nil || !strings.Contains(err.Error(), "tag") {
			t.Fatalf("expected missing tag error, got: %v", err)
		}
	})

	t.Run("report params merge parent and child flags", func(t *testing.T) {
		parent := dispatch.ReportFlags{Stdout: true, Limit: 10, Years: []int{2022}}
		child := dispatch.ReportFlags{Prefix: "/tmp/out", NoAsk: true}
		p := child.ToParams([]string{"Bud Oliver"}, &parent)
		if p.Name != "Bud Oliver" {
			t.Errorf("Name = %q, want Bud Oliver", p.Name)
		}
		if !p.ToStdout {
			t.Error("expected ToStdout true")
		}
		if p.Limit != 10 {
			t.Errorf("Limit = %d, want 10", p.Limit)
		}
		if !slices.Equal(p.Years, []int{2022}) {
			t.Errorf("Years = %v, want [2022]", p.Years)
		}
		if p.PathPrefix != "/tmp/out" || !p.SuppressInteractivity {
			t.Errorf("unexpected params: %+v", p)
		}
	})
}
