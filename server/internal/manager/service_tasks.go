package manager

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/taskflow"
	"github.com/eggs-gd/fleet.eggs.gd/internal/workfiles"
)

func (s *Service) createTask(ctx context.Context, intent Intent, path, source string) Response {
	if resolved, fail := s.resolveProject(intent.Project); fail != nil {
		return failResponse(*fail)
	} else {
		intent.Project = resolved
	}
	if intent.Repository != "" {
		if resolved, fail := s.resolveRepository(intent.Repository, intent.Project); fail != nil {
			return failResponse(*fail)
		} else {
			intent.Repository = resolved
		}
	}

	reason := "Created by the Manager."
	if source == "voice" {
		reason = "Created by the Manager from voice input."
	}
	repository := intent.Repository
	if repository == "" && len(intent.Repositories) > 0 {
		repository = intent.Repositories[0]
	}
	task, err := createViaService(ctx, s.Tasks, taskflow.CreateTask{
		Title:            intent.Title,
		Description:      intent.Description,
		Acceptance:       intent.Acceptance,
		Context:          intent.Context,
		SourceInbox:      intent.SourceInbox,
		Project:          intent.Project,
		Repository:       repository,
		Status:           taskflow.Status(intent.Status),
		Type:             intent.Type,
		Assignee:         intent.Assignee,
		AssignmentReason: reason,
		Source:           source,
		DependsOn:        append([]string{}, intent.DependsOn...),
	}, intent.Priority)
	if err != nil {
		return failureFromErr(err)
	}
	var warnings []string
	// One capture can spawn several tasks (a decomposition). Link every one of
	// them back onto the Inbox item instead of only the first, so a person or
	// the Manager can always find every task a raw input produced.
	if ref := strings.TrimSpace(intent.SourceInbox); ref != "" {
		if err := workfiles.LinkInboxToTask(s.DataRoot, ref, task.Ref, time.Now()); err != nil {
			warnings = append(warnings, fmt.Sprintf("task %s was created but %s could not be linked back to it: %s", task.Ref, ref, err))
		}
	}
	return Response{
		OK:     true,
		Path:   path,
		Intent: &intent,
		Result: &Result{Action: "create_task", Ref: task.Ref, Path: task.RelativePath, Status: task.Status, Detail: task, Warnings: warnings},
	}
}

func (s *Service) patchStatus(ctx context.Context, intent Intent, path string) Response {
	task, err := patchViaService(ctx, s.Tasks, intent.Ref, taskflow.PatchInput{
		Status: taskflow.Status(intent.Status),
		Actor:  "manager",
	})
	if err != nil {
		return failureFromErr(err)
	}
	return Response{
		OK:     true,
		Path:   path,
		Intent: &intent,
		Result: &Result{Action: "status_change", Ref: task.Ref, Path: task.RelativePath, Status: task.Status, Detail: task},
	}
}

func (s *Service) addComment(ctx context.Context, intent Intent, path string) Response {
	author := intent.CommentAuthor
	if author == "" {
		author = "owner"
	}
	task, err := patchViaService(ctx, s.Tasks, intent.Ref, taskflow.PatchInput{
		Comment:       intent.Comment,
		CommentAuthor: author,
		Actor:         "manager",
	})
	if err != nil {
		return failureFromErr(err)
	}
	return Response{
		OK:     true,
		Path:   path,
		Intent: &intent,
		Result: &Result{Action: "add_comment", Ref: task.Ref, Path: task.RelativePath, Status: task.Status, Detail: task},
	}
}

func (s *Service) patchAssignee(ctx context.Context, intent Intent, path string) Response {
	if !s.knownAssignee(intent.Assignee) {
		return failResponse(Failure{
			Code:        FailureValidation,
			Message:     fmt.Sprintf("unknown assignee %q", intent.Assignee),
			Suggestions: append([]string{"unassigned"}, workerAgents...),
		})
	}
	task, err := patchViaService(ctx, s.Tasks, intent.Ref, taskflow.PatchInput{
		Assignee: intent.Assignee,
		Actor:    "manager",
	})
	if err != nil {
		return failureFromErr(err)
	}
	return Response{
		OK:     true,
		Path:   path,
		Intent: &intent,
		Result: &Result{Action: "assignee_change", Ref: task.Ref, Path: task.RelativePath, Status: task.Status, Detail: task},
	}
}

func (s *Service) patchPriority(ctx context.Context, intent Intent, path string) Response {
	task, err := patchViaService(ctx, s.Tasks, intent.Ref, taskflow.PatchInput{
		Priority: intent.Priority,
		Actor:    "manager",
	})
	if err != nil {
		return failureFromErr(err)
	}
	return Response{
		OK:     true,
		Path:   path,
		Intent: &intent,
		Result: &Result{Action: "priority_change", Ref: task.Ref, Path: task.RelativePath, Status: task.Status, Detail: task},
	}
}

func (s *Service) cancelTask(ctx context.Context, intent Intent, path string) Response {
	if !intent.Confirm {
		return failResponse(Failure{
			Code:    FailureUnsafeCommand,
			Message: fmt.Sprintf("refusing to archive %s without confirm=true", intent.Ref),
		})
	}
	task, err := patchViaService(ctx, s.Tasks, intent.Ref, taskflow.PatchInput{
		Status: taskflow.StatusArchived,
		Actor:  "manager",
	})
	if err != nil {
		return failureFromErr(err)
	}
	return Response{
		OK:     true,
		Path:   path,
		Intent: &intent,
		Result: &Result{Action: "cancel_task", Ref: task.Ref, Path: task.RelativePath, Status: task.Status, Detail: task},
	}
}

func (s *Service) lookup(ctx context.Context, intent Intent, path string) Response {
	if intent.BoardAction == BoardShowTask || intent.Kind == KindQuestion {
		if intent.Ref != "" {
			task, err := findByRef(ctx, s.Tasks, intent.Ref)
			if err != nil {
				return failureFromErr(err)
			}
			return Response{
				OK:     true,
				Path:   path,
				Intent: &intent,
				Result: &Result{Action: "show_task", Ref: task.Ref, Path: task.RelativePath, Status: task.Status, Detail: task},
			}
		}
	}
	tasks, err := listViaService(ctx, s.Tasks, intent.Project, "", intent.Ref)
	if err != nil {
		return failureFromErr(err)
	}
	return Response{
		OK:     true,
		Path:   path,
		Intent: &intent,
		Result: &Result{Action: "show_board", Detail: tasks},
	}
}
