package release_test

// Binary integration tests.  A single odem binary is compiled once per
// `go test` invocation (via TestMain) and then exercised from various
// working directories to cover both normal and outside-source-tree usage.

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tychoish/fun/strut"
)

// --------------------------------------------------------------------------
// TestMain – compile the binary once for the whole package test run.
// --------------------------------------------------------------------------

var (
	testBinaryPath string
	testBinaryOnce sync.Once
	testBinaryErr  error
)

func ensureTestBinary(t *testing.T) string {
	t.Helper()
	testBinaryOnce.Do(func() {
		dir, err := os.MkdirTemp("", "odem-bin-test-*")
		if err != nil {
			testBinaryErr = fmt.Errorf("MkdirTemp: %w", err)
			return
		}
		// Locate module root so `go build` runs from the right directory.
		out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}").CombinedOutput()
		if err != nil {
			testBinaryErr = fmt.Errorf("go list: %w\n%s", err, out)
			return
		}
		moduleRoot := strings.TrimSpace(string(out))

		testBinaryPath = filepath.Join(dir, "odem")
		cmd := exec.Command("go", "build", "-o", testBinaryPath, "./cmd/odem.go")
		cmd.Dir = moduleRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			testBinaryErr = fmt.Errorf("go build: %w\n%s", err, out)
			testBinaryPath = ""
		}
	})
	if testBinaryErr != nil {
		t.Fatalf("could not build odem binary: %v", testBinaryErr)
	}
	return testBinaryPath
}

// --------------------------------------------------------------------------
// Helper
// --------------------------------------------------------------------------

type odemResult struct {
	Stdout   string
	Stderr   string
	Combined string
	ExitCode int
}

// runFrom invokes the test binary from dir with the given args.
// If dir is empty the test's TempDir is used.
func runFrom(t *testing.T, dir string, args ...string) odemResult {
	t.Helper()
	return runFromEnv(t, dir, nil, args...)
}

// runFromEnv invokes the test binary from dir with optional environment
// overrides and the given args.
func runFromEnv(t *testing.T, dir string, envOverrides map[string]string, args ...string) odemResult {
	t.Helper()
	bin := ensureTestBinary(t)
	if dir == "" {
		dir = t.TempDir()
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	if len(envOverrides) > 0 {
		env := make([]string, 0, len(os.Environ())+len(envOverrides))
		for _, kv := range os.Environ() {
			k, _, _ := strings.Cut(kv, "=")
			if _, overridden := envOverrides[k]; !overridden {
				env = append(env, kv)
			}
		}
		for k, v := range envOverrides {
			env = append(env, fmt.Sprintf("%s=%s", k, v))
		}
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	combined := strut.JOIN.WithConcat().Strings(stdout.String(), stderr.String())
	return odemResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Combined: combined,
		ExitCode: exitCode,
	}
}

// emptyConfPath writes an empty yaml config file and returns its path.
// Pass it as: odem build --conf <path> <subcommand>
// This prevents tests from inheriting deploy settings (remote, instance, etc.)
// from the developer's ~/.odem.yaml.
func emptyConfPath(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "empty.yaml")
	if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("emptyConfPath: %v", err)
	}
	return p
}

// --------------------------------------------------------------------------
// Basic smoke tests
// --------------------------------------------------------------------------

func TestBinaryVersionCommand(t *testing.T) {
	t.Parallel()
	r := runFrom(t, "", "version")
	if r.ExitCode != 0 {
		t.Errorf("exit=%d want 0; output:\n%s", r.ExitCode, r.Combined)
	}
	if !strings.Contains(r.Combined, "release") {
		t.Errorf("version output should contain 'release'; got:\n%s", r.Combined)
	}
}

func TestBinaryRootHelp(t *testing.T) {
	t.Parallel()
	r := runFrom(t, "", "--help")
	if r.ExitCode != 0 {
		t.Errorf("exit=%d want 0; output:\n%s", r.ExitCode, r.Combined)
	}
	for _, want := range []string{"build", "setup", "version"} {
		if !strings.Contains(r.Combined, want) {
			t.Errorf("help should mention %q; got:\n%s", want, r.Combined)
		}
	}
}

func TestBinaryBuildHelp(t *testing.T) {
	t.Parallel()
	r := runFrom(t, "", "build", "--help")
	if r.ExitCode != 0 {
		t.Errorf("exit=%d want 0; output:\n%s", r.ExitCode, r.Combined)
	}
	for _, want := range []string{"deploy", "release", "all", "link", "update"} {
		if !strings.Contains(r.Combined, want) {
			t.Errorf("build help should mention %q; got:\n%s", want, r.Combined)
		}
	}
}

// --------------------------------------------------------------------------
// Upload sub-command validation
// --------------------------------------------------------------------------

func TestBinaryUploadRequiresTag(t *testing.T) {
	t.Parallel()
	r := runFrom(t, "", "build", "release", "upload")
	if r.ExitCode == 0 {
		t.Errorf("expected non-zero exit; output:\n%s", r.Combined)
	}
	// confl says "required flag -tag not set"
	if !strings.Contains(r.Combined, "tag") {
		t.Errorf("error should mention 'tag'; got:\n%s", r.Combined)
	}
}

func TestBinaryUploadInvalidTag(t *testing.T) {
	t.Parallel()
	r := runFrom(t, "", "build", "release", "upload", "--tag", "notaversion")
	if r.ExitCode == 0 {
		t.Errorf("expected non-zero exit; output:\n%s", r.Combined)
	}
	if !strings.Contains(r.Combined, "notaversion") {
		t.Errorf("error should echo the bad tag; got:\n%s", r.Combined)
	}
}

// TestBinaryUploadMissingBuildDir verifies that a valid tag passes semver
// validation and the binary then fails because the build directory doesn't
// exist – not with a generic panic about an empty tag.
func TestBinaryUploadMissingBuildDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir() // no build/ sub-directory
	r := runFrom(t, dir, "build", "release", "upload", "--tag", "v1.2.3")
	if r.ExitCode == 0 {
		t.Errorf("expected non-zero exit; output:\n%s", r.Combined)
	}
	if !strings.Contains(r.Combined, "does not exist") {
		t.Errorf("error should mention missing directory; got:\n%s", r.Combined)
	}
	// Confirm the tag reached the function (path includes tag)
	if !strings.Contains(r.Combined, "v1.2.3") {
		t.Errorf("error should include the tag in the path; got:\n%s", r.Combined)
	}
}

func TestBinaryUploadOdemPrefixedTag(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := runFrom(t, dir, "build", "release", "upload", "--tag", "odem-v2.0.0")
	if r.ExitCode == 0 {
		t.Errorf("expected non-zero exit (missing build dir); output:\n%s", r.Combined)
	}
	// Prefix-stripped or full tag should appear in the path error
	if !strings.Contains(r.Combined, "does not exist") {
		t.Errorf("error should mention missing directory; got:\n%s", r.Combined)
	}
}

// --------------------------------------------------------------------------
// Deploy sub-command validation
// --------------------------------------------------------------------------

func TestBinaryDeployRestartRequiresInstance(t *testing.T) {
	t.Parallel()
	conf := emptyConfPath(t)
	r := runFrom(t, t.TempDir(), "build", "deploy", "--conf", conf, "restart")
	if r.ExitCode == 0 {
		t.Errorf("expected non-zero exit; output:\n%s", r.Combined)
	}
	if !strings.Contains(r.Combined, "instance") {
		t.Errorf("error should mention 'instance'; got:\n%s", r.Combined)
	}
}

func TestBinaryDeployServiceRequiresInstance(t *testing.T) {
	t.Parallel()
	conf := emptyConfPath(t)
	r := runFrom(t, t.TempDir(), "build", "deploy", "--conf", conf, "service")
	if r.ExitCode == 0 {
		t.Errorf("expected non-zero exit; output:\n%s", r.Combined)
	}
	if !strings.Contains(r.Combined, "instance") {
		t.Errorf("error should mention 'instance'; got:\n%s", r.Combined)
	}
}

// --------------------------------------------------------------------------
// Outside-source-tree: LocalBuild must work from any working directory
// via build.local_repo_path or the ~/src/odem/ fallback.
// --------------------------------------------------------------------------

func writeMinimalOdemRepo(t *testing.T, root string) {
	t.Helper()
	cmdDir := filepath.Join(root, "cmd")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatalf("mkdir cmd: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/odem\n\ngo 1.26.0\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cmdDir, "odem.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatalf("write cmd/odem.go: %v", err)
	}
}

// TestBinaryBuildFromTempDir verifies that `odem build odem` launched from an
// outside-source-tree temporary directory discovers the checkout via both
// the ~/src/odem/ fallback and build.local_repo_path without depending on the
// host environment.
func TestBinaryBuildFromTempDir(t *testing.T) {
	t.Parallel()

	t.Run("HomeFallback", func(t *testing.T) {
		t.Parallel()
		fakeHome := t.TempDir()
		repoDir := filepath.Join(fakeHome, "src", "odem")
		writeMinimalOdemRepo(t, repoDir)

		workDir := t.TempDir()
		r := runFromEnv(t, workDir, map[string]string{"HOME": fakeHome}, "build", "odem")
		if strings.Contains(r.Combined, "no odem checkout discoverable") {
			t.Fatalf("binary should find source tree via ~/src/odem/; output:\n%s", r.Combined)
		}
		if r.ExitCode != 0 {
			t.Fatalf("exit=%d want 0; output:\n%s", r.ExitCode, r.Combined)
		}
		if _, err := os.Stat(filepath.Join(repoDir, "build", "odem")); err != nil {
			t.Errorf("expected built binary at %s: %v", filepath.Join(repoDir, "build", "odem"), err)
		}
	})

	t.Run("LocalRepoPath", func(t *testing.T) {
		t.Parallel()
		fakeHome := t.TempDir()
		repoDir := t.TempDir()
		writeMinimalOdemRepo(t, repoDir)

		confPath := filepath.Join(t.TempDir(), "conf.yaml")
		confBody := fmt.Sprintf("build:\n  local_repo_path: %q\n", repoDir)
		if err := os.WriteFile(confPath, []byte(confBody), 0o644); err != nil {
			t.Fatalf("write conf: %v", err)
		}

		workDir := t.TempDir()
		r := runFromEnv(t, workDir, map[string]string{"HOME": fakeHome}, "build", "odem", "--conf", confPath)
		if strings.Contains(r.Combined, "no odem checkout discoverable") {
			t.Fatalf("binary should find source tree via local_repo_path; output:\n%s", r.Combined)
		}
		if r.ExitCode != 0 {
			t.Fatalf("exit=%d want 0; output:\n%s", r.ExitCode, r.Combined)
		}
		if _, err := os.Stat(filepath.Join(repoDir, "build", "odem")); err != nil {
			t.Errorf("expected built binary at %s: %v", filepath.Join(repoDir, "build", "odem"), err)
		}
	})
}
