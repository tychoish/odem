package odemcli_test

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tychoish/grip/level"
	"github.com/tychoish/odem"
	"github.com/tychoish/odem/pkg/odemcli"
)

type testConfigRoot struct {
	odemcli.ConfigFlags
	Check testConfigLeaf `cmd:"check"`
	Noop  testNoopLeaf   `cmd:"noop"`
	Group testHelpGroup  `cmd:"group" help:"grouped commands"`
}

func (r *testConfigRoot) Run(context.Context) error { return flag.ErrHelp }

type testHelpGroup struct {
	Noop testNoopLeaf `cmd:"noop" help:"nested leaf"`
}

func (g *testHelpGroup) Run(context.Context) error { return flag.ErrHelp }

type testConfigLeaf struct {
	fn func(context.Context) error
}

func (l *testConfigLeaf) Run(ctx context.Context) error { return l.fn(ctx) }

type testNoopLeaf struct {
	ran bool
}

func (l *testNoopLeaf) Run(context.Context) error {
	l.ran = true
	return nil
}

func TestConfigOutsideRunReturnsError(t *testing.T) {
	t.Parallel()
	ctx, conf, err := odemcli.Config(context.Background())
	if err == nil {
		t.Fatal("expected error when calling Config outside odemcli.Run")
	}
	if conf != nil {
		t.Fatalf("expected nil conf, got %+v", conf)
	}
	if odem.GetConfiguration(ctx) != nil {
		t.Fatal("expected nil configuration on context")
	}
}

func TestConfigIsLazyWhenUnused(t *testing.T) {
	t.Parallel()
	badConf := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(badConf, []byte(":\n  [\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := &testConfigRoot{}
	var buf bytes.Buffer
	if err := odemcli.Run(context.Background(), root, []string{"odem", "-conf", badConf, "noop"}, &buf); err != nil {
		t.Fatalf("unexpected error for command not calling Config: %v", err)
	}
	if !root.Noop.ran {
		t.Fatal("expected noop command to run")
	}
}

func TestConfigResolvesOnceAndAttachesContext(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	confPath := filepath.Join(dir, "odem.yaml")
	if err := os.WriteFile(confPath, []byte("services:\n  port: 4321\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var first, second *odem.Configuration
	var attached *odem.Configuration
	root := &testConfigRoot{
		Check: testConfigLeaf{
			fn: func(ctx context.Context) error {
				var err error
				ctx, first, err = odemcli.Config(ctx)
				if err != nil {
					return err
				}
				attached = odem.GetConfiguration(ctx)
				// Overwrite the file after first resolution to prove sync.Once caches it.
				if err := os.WriteFile(confPath, []byte(":\n  [\n"), 0o644); err != nil {
					return err
				}
				_, second, err = odemcli.Config(ctx)
				return err
			},
		},
	}

	var buf bytes.Buffer
	err := odemcli.Run(context.Background(), root, []string{"odem", "-conf", confPath, "-level", "debug", "check"}, &buf)
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if first == nil || second == nil {
		t.Fatal("expected non-nil configuration")
	}
	if first != second {
		t.Fatal("expected Config to resolve only once per Run")
	}
	if attached != first {
		t.Fatal("expected Config to attach configuration to returned context")
	}
	if first.Services.Port != 4321 {
		t.Errorf("Services.Port = %d, want 4321", first.Services.Port)
	}
	if first.Settings.Level != level.Debug {
		t.Errorf("Settings.Level = %v, want %v", first.Settings.Level, level.Debug)
	}
}

func TestConfigPropagatesParseError(t *testing.T) {
	t.Parallel()
	badConf := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(badConf, []byte(":\n  [\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := &testConfigRoot{
		Check: testConfigLeaf{
			fn: func(ctx context.Context) error {
				_, _, err := odemcli.Config(ctx)
				return err
			},
		},
	}

	var buf bytes.Buffer
	err := odemcli.Run(context.Background(), root, []string{"odem", "-conf", badConf, "check"}, &buf)
	if err == nil {
		t.Fatal("expected parse error from invalid config file")
	}
}

func TestRunHelpAndNoGlobalMutation(t *testing.T) {
	t.Parallel()

	origArgs := slices.Clone(os.Args)
	origCL := flag.CommandLine

	t.Run("help flag returns nil and writes usage", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &testConfigRoot{}, []string{"odem", "--help"}, &buf); err != nil {
			t.Fatalf("Run --help failed: %v", err)
		}
		if !strings.Contains(buf.String(), "-conf") || !strings.Contains(buf.String(), "group") {
			t.Errorf("unexpected --help output:\n%s", buf.String())
		}
	})

	t.Run("bare group prints group usage and returns nil", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		if err := odemcli.Run(context.Background(), &testConfigRoot{}, []string{"odem", "group"}, &buf); err != nil {
			t.Fatalf("Run group failed: %v", err)
		}
		if !strings.Contains(buf.String(), "odem group") || !strings.Contains(buf.String(), "noop") {
			t.Errorf("unexpected group output:\n%s", buf.String())
		}
	})

	if !slices.Equal(os.Args, origArgs) {
		t.Fatalf("os.Args mutated: got %v, want %v", os.Args, origArgs)
	}
	if flag.CommandLine != origCL {
		t.Fatal("flag.CommandLine was mutated")
	}
}

func TestResolveConfigMiniappDefaults(t *testing.T) {
	t.Parallel()
	confPath := filepath.Join(t.TempDir(), "empty.yaml")
	if err := os.WriteFile(confPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	conf, err := odemcli.ResolveConfig(odemcli.ConfigFlags{Conf: confPath})
	if err != nil {
		t.Fatalf("ResolveConfig failed: %v", err)
	}
	if conf.Miniapp.ListenAddr != "127.0.0.1:8443" {
		t.Errorf("Miniapp.ListenAddr = %q, want 127.0.0.1:8443", conf.Miniapp.ListenAddr)
	}
	if conf.Miniapp.AuthTTL != 24*time.Hour {
		t.Errorf("Miniapp.AuthTTL = %v, want 24h", conf.Miniapp.AuthTTL)
	}
	if conf.Miniapp.HTMXCDNURL != "https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js" {
		t.Errorf("Miniapp.HTMXCDNURL = %q", conf.Miniapp.HTMXCDNURL)
	}
}
