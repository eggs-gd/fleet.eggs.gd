package appconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
}

func TestCopyDirCopiesTheTreeWithItsModes(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	dst := filepath.Join(t.TempDir(), "dst")
	write(t, filepath.Join(src, "a.txt"), "a", 0o644)
	write(t, filepath.Join(src, "deep", "er", "b.sh"), "b", 0o755)
	if err := os.MkdirAll(filepath.Join(src, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := copyDir(src, dst); err != nil {
		t.Fatalf("copyDir: %v", err)
	}

	for path, want := range map[string]string{"a.txt": "a", "deep/er/b.sh": "b"} {
		got, err := os.ReadFile(filepath.Join(dst, path))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v; want %q", path, got, err, want)
		}
	}
	info, err := os.Stat(filepath.Join(dst, "deep", "er", "b.sh"))
	if err != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v, %v; want 0755", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(filepath.Join(dst, "empty")); err != nil || !info.IsDir() {
		t.Fatalf("an empty folder was not copied: %v", err)
	}
}

func TestCopyDirReportsAMissingSource(t *testing.T) {
	if err := copyDir(filepath.Join(t.TempDir(), "gone"), t.TempDir()); err == nil {
		t.Fatal("copying a folder that does not exist succeeded")
	}
}

func TestCopyFileFailsWithoutASourceOrAWritableTarget(t *testing.T) {
	dir := t.TempDir()
	if err := copyFile(filepath.Join(dir, "gone"), filepath.Join(dir, "out")); err == nil {
		t.Fatal("copying a missing file succeeded")
	}

	src := filepath.Join(dir, "src.txt")
	write(t, src, "x", 0o644)
	blocker := filepath.Join(dir, "blocker")
	write(t, blocker, "file", 0o644)
	if err := copyFile(src, filepath.Join(blocker, "sub", "out")); err == nil {
		t.Fatal("writing below a regular file succeeded")
	}
	if err := copyFile(src, dir); err == nil {
		t.Fatal("writing onto a folder succeeded")
	}
}

func TestMoveDataRootRefusesAFileAsDestination(t *testing.T) {
	base := t.TempDir()
	oldRoot := filepath.Join(base, "old")
	newRoot := filepath.Join(base, "new")
	write(t, filepath.Join(oldRoot, "a.txt"), "a", 0o644)
	write(t, newRoot, "i am a file", 0o644)

	err := MoveDataRoot(oldRoot, newRoot)

	if err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Fatalf("err = %v, want a refusal because the destination is a file", err)
	}
	if _, statErr := os.Stat(filepath.Join(oldRoot, "a.txt")); statErr != nil {
		t.Fatalf("the old root must stay intact: %v", statErr)
	}
}

func TestMoveDataRootReportsAnUnmakeableParent(t *testing.T) {
	base := t.TempDir()
	oldRoot := filepath.Join(base, "old")
	write(t, filepath.Join(oldRoot, "a.txt"), "a", 0o644)
	blocker := filepath.Join(base, "blocker")
	write(t, blocker, "file", 0o644)

	err := MoveDataRoot(oldRoot, filepath.Join(blocker, "sub", "new"))

	if err == nil {
		t.Fatal("moving below a regular file succeeded")
	}
	if _, statErr := os.Stat(filepath.Join(oldRoot, "a.txt")); statErr != nil {
		t.Fatalf("the old root must stay intact: %v", statErr)
	}
}

func TestLoadRejectsABrokenPointerFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path, err := PointerPath()
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "{not json", 0o644)

	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Fatalf("err = %v, want a parse error", err)
	}
}

func TestLoadReportsAPointerThatCannotBeRead(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path, err := PointerPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0o755); err != nil { // a folder where the file should be
		t.Fatal(err)
	}

	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "read") {
		t.Fatalf("err = %v, want a read error", err)
	}
}

func TestSaveFailsWhenTheFleetFolderIsAFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	write(t, filepath.Join(home, ".fleet"), "file", 0o644)

	if err := Save(Config{DataRoot: "/x"}); err == nil {
		t.Fatal("saving below a regular file succeeded")
	}
	if _, err := EnsureRuntimeRoot(); err == nil {
		t.Fatal("making the runtime root over a regular file succeeded")
	}
}

func TestResolveDataRootReportsAnUnreadablePointer(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path, err := PointerPath()
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "{not json", 0o644)

	if _, _, err := ResolveDataRoot(""); err == nil {
		t.Fatal("a broken pointer file was ignored")
	}
}

func TestEnsureDataRootReportsAnUnmakeableRoot(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	write(t, blocker, "file", 0o644)

	created, err := EnsureDataRoot(filepath.Join(blocker, "data"))

	if err == nil || created {
		t.Fatalf("created = %v, err = %v; want a failure", created, err)
	}
}
