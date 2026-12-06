package managerskills

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEveryNamedSkillIsEmbeddedAndNothingElse(t *testing.T) {
	embedded, err := EmbeddedNames()
	if err != nil {
		t.Fatalf("EmbeddedNames: %v", err)
	}
	want := slices.Clone(Names)
	slices.Sort(want)
	slices.Sort(embedded)
	if !slices.Equal(embedded, want) {
		t.Fatalf("embedded skills = %v, Names = %v; a skill was added to one and not the other", embedded, want)
	}
}

func TestEverySkillHasADescription(t *testing.T) {
	for _, name := range Names {
		desc, err := Description(name)
		if err != nil {
			t.Fatalf("Description(%s): %v", name, err)
		}
		if desc == "" || desc == "Manager skill" {
			t.Errorf("%s has no description in its frontmatter (got %q)", name, desc)
		}
	}
}

func TestDescriptionOfAnUnknownSkillIsAnError(t *testing.T) {
	if _, err := Description("no-such-skill"); err == nil {
		t.Fatal("an unknown skill had a description")
	}
}

func TestDescriptionFallsBackWhenTheFrontmatterHasNone(t *testing.T) {
	if got := descriptionOf([]byte("---\nname: x\n---\nbody")); got != "Manager skill" {
		t.Fatalf("got %q", got)
	}
	if got := descriptionOf([]byte("  description:   Does a thing  \n")); got != "Does a thing" {
		t.Fatalf("got %q", got)
	}
}

func TestReadReturnsTheInstalledSkill(t *testing.T) {
	root := t.TempDir()
	if err := Install(root); err != nil {
		t.Fatal(err)
	}

	body, err := Read(root, "intake")

	if err != nil || !strings.Contains(body, "intake") {
		t.Fatalf("Read = %q, %v", body, err)
	}
	if _, err := Read(root, "no-such-skill"); err == nil {
		t.Fatal("reading a skill that was never installed succeeded")
	}
}

func TestInstallNeedsARoot(t *testing.T) {
	if err := Install("  "); err == nil {
		t.Fatal("installing into an empty root succeeded")
	}
}

func TestInstallReportsAPathItCannotWrite(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".agents"), []byte("file"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := Install(root)

	if err == nil || !strings.Contains(err.Error(), "install manager skill") {
		t.Fatalf("err = %v, want the failing skill named", err)
	}
}

func TestInstallReportsAnUnreadableTarget(t *testing.T) {
	root := t.TempDir()
	// A folder where the skill file belongs: ReadFile fails with something other than not-exist.
	target := filepath.Join(root, ".agents", "skills", Names[0], skillFile)
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := Install(root); err == nil {
		t.Fatal("a folder in place of a skill file was ignored")
	}
}
