package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// argSep joins the arguments handed to the child process, so a path with
// spaces stays one argument.
const argSep = "\x1f"

// TestMain lets the test binary stand in for the fleet binary: a test starts
// it again with FLEET_CLI_ARGS set and gets the real main, with its exit codes.
func TestMain(m *testing.M) {
	if args, ok := os.LookupEnv("FLEET_CLI_ARGS"); ok {
		os.Args = []string{"fleet"}
		if args != "" {
			os.Args = append(os.Args, strings.Split(args, argSep)...)
		}
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type cliResult struct {
	stdout, stderr string
	code           int
}

// fleet runs the CLI with its own empty home, so no real ~/.fleet is touched.
func fleet(t *testing.T, args ...string) cliResult {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "FLEET_CLI_ARGS="+strings.Join(args, argSep), "HOME="+t.TempDir())
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("run fleet: %v", err)
	}
	return cliResult{out.String(), errOut.String(), code}
}

func TestVersionPrintsTheBuildVersion(t *testing.T) {
	got := fleet(t, "version")

	if got.code != 0 || strings.TrimSpace(got.stdout) != version {
		t.Fatalf("version = %q (exit %d), want %q", got.stdout, got.code, version)
	}
}

func TestHelpGoesToStdoutAndNoCommandIsAnError(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		got := fleet(t, arg)
		if got.code != 0 || got.stdout != usageText {
			t.Errorf("%s: exit %d, stdout %q", arg, got.code, got.stdout)
		}
	}

	got := fleet(t)
	if got.code != 2 || got.stderr != usageText {
		t.Errorf("no command: exit %d, stderr %q; want exit 2 and the usage", got.code, got.stderr)
	}
}

func TestAnUnknownCommandIsNamedAndRefused(t *testing.T) {
	got := fleet(t, "frobnicate")

	if got.code != 2 || !strings.Contains(got.stderr, "unknown command: frobnicate") {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
}

func TestTheUsageNamesEveryCommand(t *testing.T) {
	for _, command := range []string{"serve", "scan", "rebuild-index", "version"} {
		if !strings.Contains(usageText, "fleet "+command) {
			t.Errorf("usage does not mention %q", command)
		}
	}
}

func TestScanNeedsAScanRoot(t *testing.T) {
	got := fleet(t, "scan", "--root", t.TempDir())

	if got.code == 0 || !strings.Contains(got.stderr, "--projects") {
		t.Fatalf("exit %d, stderr %q; want a refusal that names --projects", got.code, got.stderr)
	}
}

func TestScanReportsWhatItFoundAndWritesTheRegistry(t *testing.T) {
	data := t.TempDir()
	projects := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projects, "demo", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := fleet(t, "scan", "--root", data, "--projects", projects)

	if got.code != 0 {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
	for _, want := range []string{"Discovered 1 repositories", "deletion review candidates", "Wrote _registry to " + filepath.Join(data, "_registry")} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("stdout lacks %q:\n%s", want, got.stdout)
		}
	}
}

func TestRebuildIndexCreatesAFreshDataRoot(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")

	got := fleet(t, "rebuild-index", "--root", data)

	if got.code != 0 {
		t.Fatalf("exit %d, stderr %q", got.code, got.stderr)
	}
	if info, err := os.Stat(data); err != nil || !info.IsDir() {
		t.Fatalf("the Data root was not created: %v", err)
	}
}

func TestStringListKeepsEveryRootAndRefusesAnEmptyOne(t *testing.T) {
	var roots stringList

	if err := roots.Set(" /a "); err != nil {
		t.Fatal(err)
	}
	if err := roots.Set("/b"); err != nil {
		t.Fatal(err)
	}
	if err := roots.Set("  "); err == nil {
		t.Fatal("an empty scan root was accepted")
	}

	if roots.String() != "/a,/b" {
		t.Fatalf("roots = %q", roots.String())
	}
}

func TestResolveDashboardServesTheNamedDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	fsys, source, err := resolveDashboard(dir)

	if err != nil || source != dir {
		t.Fatalf("source = %q, err = %v", source, err)
	}
	if data, err := fsys.Open("index.html"); err != nil {
		t.Fatalf("index.html not served: %v", err)
	} else {
		_ = data.Close()
	}
}

func TestResolveDashboardWithoutABuildSaysHowToGetOne(t *testing.T) {
	_, source, err := resolveDashboard("")

	if err != nil { // a binary built with the dashboard has one
		if !strings.Contains(err.Error(), "make build") {
			t.Fatalf("err = %v, want the way to build the dashboard", err)
		}
		return
	}
	if source != "built into this binary" {
		t.Fatalf("source = %q", source)
	}
}
