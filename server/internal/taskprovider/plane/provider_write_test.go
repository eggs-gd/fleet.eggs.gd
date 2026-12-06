package plane

import (
	"strings"
	"testing"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

func newPlaneTask(t *testing.T) (*Provider, tasklifecycle.Task, func()) {
	t.Helper()
	fake := newFakePlane()
	server := fake.server(t)
	provider := newTestProvider(t, server.URL)
	created, err := provider.CreateFromRequest(tasklifecycle.TaskCreateRequest{
		Title: "Mutate me", Request: "first text", Project: "core-eggs-gd",
	})
	if err != nil {
		t.Fatalf("CreateFromRequest: %v", err)
	}
	return provider, created, server.Close
}

func TestProvider_MutateChangesPriorityAssigneeAndBody(t *testing.T) {
	provider, created, closeServer := newPlaneTask(t)
	defer closeServer()
	priority := 2
	body := "rewritten text"

	got, err := provider.Mutate(tasklifecycle.TaskPatch{
		Path: created.RelativePath, Priority: &priority, Assignee: "claude", Body: &body,
	})
	if err != nil {
		t.Fatalf("Mutate: %v", err)
	}
	if got.Priority != 2 || got.Assignee != "claude" || got.Body != "rewritten text" {
		t.Fatalf("priority=%d assignee=%q body=%q", got.Priority, got.Assignee, got.Body)
	}

	// Reassigning replaces the assignee label instead of adding a second one.
	again, err := provider.Mutate(tasklifecycle.TaskPatch{Path: created.RelativePath, Assignee: "codex"})
	if err != nil {
		t.Fatalf("Mutate reassign: %v", err)
	}
	if again.Assignee != "codex" {
		t.Fatalf("assignee after reassign = %q, want codex", again.Assignee)
	}
	if again.Priority != 2 || again.Body != "rewritten text" {
		t.Fatalf("a patch that names only the assignee changed other fields: priority=%d body=%q", again.Priority, again.Body)
	}
}

func TestProvider_MutateRefusesWhatPlaneCannotDo(t *testing.T) {
	cases := map[string]struct {
		patch func(path string) tasklifecycle.TaskPatch
		want  string
	}{
		"priority out of range": {
			patch: func(path string) tasklifecycle.TaskPatch {
				p := 9
				return tasklifecycle.TaskPatch{Path: path, Priority: &p}
			},
			want: "unknown task priority 9",
		},
		"moving between projects": {
			patch: func(path string) tasklifecycle.TaskPatch {
				return tasklifecycle.TaskPatch{Path: path, Project: "another-project"}
			},
			want: "does not support moving tasks between projects",
		},
		"no locator": {
			patch: func(string) tasklifecycle.TaskPatch { return tasklifecycle.TaskPatch{Status: "todo"} },
			want:  "task locator is required",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			provider, created, closeServer := newPlaneTask(t)
			defer closeServer()

			_, err := provider.Mutate(tc.patch(created.RelativePath))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}

			after, err := provider.Load(created.RelativePath)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if after.Priority != created.Priority || after.Status != created.Status {
				t.Fatalf("a refused patch changed the task: before %+v after %+v", created, after)
			}
		})
	}
}

func TestProvider_MutateAddsACommentWithoutChangingFields(t *testing.T) {
	provider, created, closeServer := newPlaneTask(t)
	defer closeServer()

	got, err := provider.Mutate(tasklifecycle.TaskPatch{
		Path: created.RelativePath, Comment: "looks fine", CommentAuthor: "owner",
	})
	if err != nil {
		t.Fatalf("Mutate: %v", err)
	}
	if len(got.Comments) != 1 || got.Comments[0].Author != "owner" || got.Comments[0].Text != "looks fine" {
		t.Fatalf("comments = %+v", got.Comments)
	}
	if got.Status != created.Status || got.Priority != created.Priority {
		t.Fatalf("a comment-only patch changed status or priority: %+v", got)
	}
}
