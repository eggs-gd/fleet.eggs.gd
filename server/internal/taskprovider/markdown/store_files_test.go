package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeTaskPath(t *testing.T) {
	root := t.TempDir()
	task := filepath.Join(root, "Work", "core-eggs-gd", "tasks", "CORE-1.md")

	t.Run("a relative path inside the root resolves under it", func(t *testing.T) {
		got, err := safeTaskPath(root, "Work/core-eggs-gd/tasks/CORE-1.md")
		if err != nil || got != task {
			t.Fatalf("got %q, %v; want %q", got, err, task)
		}
	})
	t.Run("an absolute path inside the root is kept", func(t *testing.T) {
		got, err := safeTaskPath(root, task)
		if err != nil || got != task {
			t.Fatalf("got %q, %v; want %q", got, err, task)
		}
	})

	refused := map[string]struct{ path, want string }{
		"empty":                      {"", "task path is required"},
		"climbing out of the root":   {"Work/core-eggs-gd/tasks/../../../../outside/tasks/x.md", "outside the Data root"},
		"one level up":               {"../tasks/x.md", "outside the Data root"},
		"an absolute path elsewhere": {filepath.Join(os.TempDir(), "elsewhere", "tasks", "x.md"), "outside the Data root"},
		"not a task file":            {"Work/core-eggs-gd/PROJECT.md", "not a Fleet task markdown file"},
		"a README in tasks":          {"Work/core-eggs-gd/tasks/README.md", "not a Fleet task markdown file"},
	}
	for name, tc := range refused {
		t.Run("refuses "+name, func(t *testing.T) {
			got, err := safeTaskPath(root, tc.path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %q, %v; want an error containing %q", got, err, tc.want)
			}
		})
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a", "b", "task.md")

	if err := writeFileAtomic(path, []byte("one"), 0o600); err != nil {
		t.Fatalf("first write: %v", err)
	}
	if err := writeFileAtomic(path, []byte("two"), 0o600); err != nil {
		t.Fatalf("overwrite: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil || string(got) != "two" {
		t.Fatalf("content = %q, %v; want two", got, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, %v; want 0600", info.Mode().Perm(), err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("directory holds %d entries after two writes, want only the task (a temp file was left): %v %v", len(entries), entries, err)
	}
}

func TestWriteFileAtomicFailsWhenTheDirectoryCannotBeMade(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := writeFileAtomic(filepath.Join(blocker, "sub", "task.md"), []byte("x"), 0o600); err == nil {
		t.Fatal("writing below a regular file succeeded")
	}
}

func TestUniqueTaskDestinationPath(t *testing.T) {
	root := t.TempDir()
	tasks := filepath.Join(root, "Work", "other", "tasks")
	if err := os.MkdirAll(tasks, 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := uniqueTaskDestinationPath(root, "other", "CORE-1.md")
	if err != nil || got != filepath.Join(tasks, "CORE-1.md") {
		t.Fatalf("free name: %q, %v", got, err)
	}

	for _, name := range []string{"CORE-1.md", "CORE-1-2.md"} {
		if err := os.WriteFile(filepath.Join(tasks, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err = uniqueTaskDestinationPath(root, "other", "CORE-1.md")
	if err != nil || got != filepath.Join(tasks, "CORE-1-3.md") {
		t.Fatalf("name taken twice: %q, %v; want CORE-1-3.md", got, err)
	}
}

func TestUniqueTaskDestinationPathReportsAnUnreadableFolder(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Work"), []byte("a file where the folder should be"), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, err := uniqueTaskDestinationPath(root, "other", "CORE-1.md"); err == nil {
		t.Fatalf("got %q, want an error when Work is not a directory", got)
	}
}

func TestValidateMilestone(t *testing.T) {
	root := t.TempDir()
	task := filepath.Join(root, "Work", "core-eggs-gd", "tasks", "CORE-1.md")
	card := filepath.Join(root, "Work", "core-eggs-gd", "PROJECT.md")

	if err := validateMilestone(task, "v1"); err == nil || !strings.Contains(err.Error(), "read project card") {
		t.Fatalf("no card: %v", err)
	}

	writeTestFile(t, card, "---\nid: core-eggs-gd\nmilestones:\n  - id: v1\n    title: v1\n    state: parked\n---\n")
	if err := validateMilestone(task, "v1"); err != nil {
		t.Fatalf("a milestone the card has: %v", err)
	}
	if err := validateMilestone(task, "v2"); err == nil || !strings.Contains(err.Error(), `has no milestone "v2"`) {
		t.Fatalf("a milestone the card lacks: %v", err)
	}

	writeTestFile(t, card, "a project card without the frontmatter envelope\n")
	if err := validateMilestone(task, "v1"); err == nil || !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("a malformed card: %v", err)
	}
}
