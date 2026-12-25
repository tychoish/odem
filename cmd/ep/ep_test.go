package ep

import (
	"bytes"
	"context"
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

	expected := map[string]dispatch.MinutesOpRegistration{}
	for op := range dispatch.AllMinutesAppOps() {
		reg := op.Registry()
		if reg.HasReporter() {
			expected[reg.Command] = reg
		}
	}

	for _, tc := range []struct {
		name string
		sc   confl.Subcommander
	}{
		{"FuzzyCmd", &FuzzyCmd{}},
		{"ReportCmd", &ReportCmd{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			specs := tc.sc.Subcommands()
			seen := map[string]bool{}
			for _, spec := range specs {
				reg, ok := expected[spec.Name]
				if !ok {
					t.Errorf("unexpected subcommand %q not in dispatch registry", spec.Name)
					continue
				}
				if seen[spec.Name] {
					t.Errorf("duplicate subcommand %q", spec.Name)
				}
				seen[spec.Name] = true
				if spec.Help != reg.Description {
					t.Errorf("%s Help = %q, want %q", spec.Name, spec.Help, reg.Description)
				}
				if _, ok := spec.Cmd.(*dispatch.ReportOpCmd); !ok {
					t.Errorf("%s Cmd = %T, want *dispatch.ReportOpCmd", spec.Name, spec.Cmd)
				}
				for _, wantAlias := range reg.Aliases {
					wantAlias = strings.TrimSpace(wantAlias)
					if wantAlias == "" || wantAlias == reg.Command {
						continue
					}
					if !slices.Contains(spec.Aliases, wantAlias) {
						t.Errorf("%s missing alias %q in %v", spec.Name, wantAlias, spec.Aliases)
					}
				}
			}
			for opName := range expected {
				if !seen[opName] {
					t.Errorf("%s missing SubcommandSpec for %q", tc.name, opName)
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
		for _, want := range []string{"setup", "report", "fuzzy", "build", "version", "miniapp"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("root help missing %q:\n%s", want, buf.String())
			}
		}
	})

	t.Run("miniapp --help via alias ma", func(t *testing.T) {
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &RootCmd{}, []string{"odem", "ma", "--help"}, &buf); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		for _, want := range []string{"listen", "base-url", "auth-ttl", "dev", "local-assets", "htmx-cdn-url"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("miniapp --help missing %q:\n%s", want, buf.String())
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

	t.Run("report and fuzzy dynamic subcommands and aliases", func(t *testing.T) {
		for _, tc := range [][]string{
			{"odem", "report", "--help"},
			{"odem", "rpt", "leaderboard", "--help"},
			{"odem", "fuzzy", "leaderboard", "--help"},
		} {
			var buf bytes.Buffer
			if err := odemcli.Run(context.Background(), &RootCmd{}, tc, &buf); err != nil {
				t.Fatalf("%v failed: %v", tc, err)
			}
			if tc[1] == "report" {
				for _, want := range []string{"generate", "batch", "top-leaders (leaderboard)"} {
					if !strings.Contains(buf.String(), want) {
						t.Errorf("report help missing %q:\n%s", want, buf.String())
					}
				}
			} else if !strings.Contains(buf.String(), "top-leaders") {
				t.Errorf("expected top-leaders usage for %v:\n%s", tc, buf.String())
			}
		}
	})

	t.Run("report params convert flags and positional args", func(t *testing.T) {
		flags := dispatch.ReportFlags{Stdout: true, Limit: 10, Years: []int{2022}, Prefix: "/tmp/out", NoAsk: true}
		p := flags.ToParams([]string{"Bud Oliver"})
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
