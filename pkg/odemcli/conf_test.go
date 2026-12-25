package odemcli_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tychoish/odem/pkg/home"
	"github.com/tychoish/odem/pkg/odemcli"
)

func TestResolveConfigSecretaryDefaults(t *testing.T) {
	dir := t.TempDir()
	confPath := filepath.Join(dir, "odem.yaml")
	if err := os.WriteFile(confPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("fallback to home local share", func(t *testing.T) {
		t.Setenv("XDG_DATA_HOME", "")
		conf, err := odemcli.ResolveConfig(odemcli.ConfigFlags{Conf: confPath})
		if err != nil {
			t.Fatalf("ResolveConfig failed: %v", err)
		}
		want := home.TryExpandDirectory("~/.local/share/odem/secretary.db")
		if conf.Secretary.DBPath != want {
			t.Errorf("Secretary.DBPath = %q, want %q", conf.Secretary.DBPath, want)
		}
		if strings.HasPrefix(conf.Secretary.DBPath, "~") {
			t.Errorf("Secretary.DBPath should be expanded, got %q", conf.Secretary.DBPath)
		}
		if conf.Secretary.DefaultBook != "Denson 1991" {
			t.Errorf("Secretary.DefaultBook = %q, want %q", conf.Secretary.DefaultBook, "Denson 1991")
		}
	})

	t.Run("respects XDG_DATA_HOME", func(t *testing.T) {
		xdg := filepath.Join(dir, "xdg-data")
		t.Setenv("XDG_DATA_HOME", xdg)
		conf, err := odemcli.ResolveConfig(odemcli.ConfigFlags{Conf: confPath})
		if err != nil {
			t.Fatalf("ResolveConfig failed: %v", err)
		}
		want := filepath.Join(xdg, "odem", "secretary.db")
		if conf.Secretary.DBPath != want {
			t.Errorf("Secretary.DBPath = %q, want %q", conf.Secretary.DBPath, want)
		}
	})

	t.Run("expands configured tilde paths", func(t *testing.T) {
		customPath := filepath.Join(dir, "custom.yaml")
		content := "secretary:\n  db_path: \"~/sec/test.db\"\n  google_credentials_file: \"~/sec/sa.json\"\n  default_book: \"Cooper 2012\"\n"
		if err := os.WriteFile(customPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		conf, err := odemcli.ResolveConfig(odemcli.ConfigFlags{Conf: customPath})
		if err != nil {
			t.Fatalf("ResolveConfig failed: %v", err)
		}
		wantDB := home.TryExpandDirectory("~/sec/test.db")
		if conf.Secretary.DBPath != wantDB {
			t.Errorf("Secretary.DBPath = %q, want %q", conf.Secretary.DBPath, wantDB)
		}
		wantCreds := home.TryExpandDirectory("~/sec/sa.json")
		if conf.Secretary.GoogleCredentialsFile != wantCreds {
			t.Errorf("Secretary.GoogleCredentialsFile = %q, want %q", conf.Secretary.GoogleCredentialsFile, wantCreds)
		}
		if conf.Secretary.DefaultBook != "Cooper 2012" {
			t.Errorf("Secretary.DefaultBook = %q, want %q", conf.Secretary.DefaultBook, "Cooper 2012")
		}
	})
}
