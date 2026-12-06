package manager

import (
	"context"
	"slices"
	"testing"

	"github.com/eggs-gd/fleet.eggs.gd/internal/taskflow"
)

const opsLocator = "Work/core-eggs-gd/tasks/example.md"

// opsService is a Manager over one seeded task, CORE-57.
func opsService(t *testing.T) (*Service, *recordingProvider) {
	t.Helper()
	provider := newRecordingProvider(taskflow.Task{
		Ref:      "CORE-57",
		Title:    "Example",
		Status:   taskflow.StatusTodo,
		Project:  "core-eggs-gd",
		Locator:  opsLocator,
		ID:       opsLocator,
		Assignee: "unassigned",
		Priority: 5,
	})
	tasks := taskflow.NewService(provider)
	t.Cleanup(tasks.Close)
	return NewService(tasks, &fakeBoard{}), provider
}

func TestManagerChangesPriority(t *testing.T) {
	t.Parallel()
	service, provider := opsService(t)
	priority := 2

	resp := service.SubmitCommand(context.Background(), CommandRequest{Intent: Intent{
		Kind: KindPriorityChange, Ref: "CORE-57", Priority: &priority,
	}})

	if !resp.OK || resp.Result == nil || resp.Result.Action != "priority_change" {
		t.Fatalf("response = %#v", resp)
	}
	if got := provider.tasks[opsLocator].Priority; got != 2 {
		t.Fatalf("priority = %d, want 2", got)
	}
}

func TestManagerArchivesOnlyWhenConfirmed(t *testing.T) {
	t.Parallel()
	service, provider := opsService(t)
	ctx := context.Background()

	refused := service.SubmitCommand(ctx, CommandRequest{Intent: Intent{Kind: KindCancel, Ref: "CORE-57"}})
	if refused.OK || refused.Failure == nil || refused.Failure.Code != FailureUnsafeCommand {
		t.Fatalf("unconfirmed cancel = %#v", refused)
	}
	if got := provider.tasks[opsLocator].Status; got != taskflow.StatusTodo {
		t.Fatalf("status after a refused cancel = %q, want todo", got)
	}

	done := service.SubmitCommand(ctx, CommandRequest{Intent: Intent{Kind: KindCancel, Ref: "CORE-57", Confirm: true}})
	if !done.OK || done.Result == nil || done.Result.Action != "cancel_task" {
		t.Fatalf("confirmed cancel = %#v", done)
	}
	if got := provider.tasks[opsLocator].Status; got != taskflow.StatusArchived {
		t.Fatalf("status after cancel = %q, want archived", got)
	}
}

func TestManagerRefusesAnUnknownAssignee(t *testing.T) {
	t.Parallel()
	service, provider := opsService(t)

	resp := service.SubmitCommand(context.Background(), CommandRequest{Intent: Intent{
		Kind: KindAssigneeChange, Ref: "CORE-57", Assignee: "nobody",
	}})

	if resp.OK || resp.Failure == nil || resp.Failure.Code != FailureValidation {
		t.Fatalf("response = %#v", resp)
	}
	if !slices.Contains(resp.Failure.Suggestions, "unassigned") {
		t.Fatalf("suggestions = %v, want to offer unassigned", resp.Failure.Suggestions)
	}
	if got := provider.tasks[opsLocator].Assignee; got != "unassigned" {
		t.Fatalf("assignee = %q, a refused change must not apply", got)
	}
}

func TestManagerWritesToAnUnknownTaskFailWithNotFound(t *testing.T) {
	t.Parallel()
	priority := 1
	intents := map[string]Intent{
		"status":   {Kind: KindStatusChange, Ref: "CORE-999", Status: "todo"},
		"comment":  {Kind: KindComment, Ref: "CORE-999", Comment: "hello"},
		"assignee": {Kind: KindAssigneeChange, Ref: "CORE-999", Assignee: "claude"},
		"priority": {Kind: KindPriorityChange, Ref: "CORE-999", Priority: &priority},
		"cancel":   {Kind: KindCancel, Ref: "CORE-999", Confirm: true},
	}
	for name, intent := range intents {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, provider := opsService(t)

			resp := service.SubmitCommand(context.Background(), CommandRequest{Intent: intent})

			if resp.OK || resp.Failure == nil || resp.Failure.Code != FailureNotFound {
				t.Fatalf("response = %#v", resp)
			}
			if len(provider.patched) != 0 || len(provider.comments) != 0 {
				t.Fatalf("nothing may be written for an unknown task: patched=%v comments=%v", provider.patched, provider.comments)
			}
		})
	}
}

func TestManagerLookups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	service, _ := opsService(t)

	board := service.SubmitCommand(ctx, CommandRequest{Intent: Intent{Kind: KindBoardCommand, BoardAction: BoardShowBoard, Project: "core-eggs-gd"}})
	if !board.OK || board.Result == nil || board.Result.Action != "show_board" {
		t.Fatalf("show board = %#v", board)
	}
	if listed, ok := board.Result.Detail.([]TaskSummary); !ok || len(listed) != 1 || listed[0].Ref != "CORE-57" {
		t.Fatalf("board detail = %#v", board.Result.Detail)
	}

	other := service.SubmitCommand(ctx, CommandRequest{Intent: Intent{Kind: KindBoardCommand, BoardAction: BoardShowBoard, Project: "another-project"}})
	if !other.OK {
		t.Fatalf("show board of another project = %#v", other)
	}
	if listed, _ := other.Result.Detail.([]TaskSummary); len(listed) != 0 {
		t.Fatalf("another project's board = %#v, want it empty", listed)
	}

	asked := service.SubmitCommand(ctx, CommandRequest{Intent: Intent{Kind: KindQuestion, Ref: "CORE-57"}})
	if !asked.OK || asked.Result == nil || asked.Result.Action != "show_task" || asked.Result.Ref != "CORE-57" {
		t.Fatalf("a question about a ref = %#v", asked)
	}

	missing := service.SubmitCommand(ctx, CommandRequest{Intent: Intent{Kind: KindBoardCommand, BoardAction: BoardShowTask, Ref: "CORE-999"}})
	if missing.OK || missing.Failure == nil || missing.Failure.Code != FailureNotFound {
		t.Fatalf("show of an unknown task = %#v", missing)
	}
}

func TestManagerWithoutATaskServiceFailsCleanly(t *testing.T) {
	t.Parallel()
	service := NewService(nil, &fakeBoard{})

	resp := service.SubmitCommand(context.Background(), CommandRequest{Intent: Intent{Kind: KindCancel, Ref: "CORE-57", Confirm: true}})

	if resp.OK || resp.Failure == nil || resp.Failure.Code != FailureProviderError {
		t.Fatalf("response = %#v", resp)
	}
}
