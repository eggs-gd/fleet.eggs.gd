package taskflow

import (
	"context"
	"fmt"
	"strings"
)

func claimLocked(ctx context.Context, p TaskProvider, id string) (Task, error) {
	task, err := p.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}
	switch task.Status {
	case StatusTodo, StatusNeedsRework:
		// launchable pickup statuses
	default:
		return Task{}, fmt.Errorf("%w: status is %q", ErrAlreadyClaimed, task.Status)
	}
	if err := transitionLocked(ctx, p, id, StatusDoing, TransitionMeta{Actor: "launcher"}); err != nil {
		return Task{}, err
	}
	return p.Get(ctx, id)
}

func transitionLocked(ctx context.Context, p TaskProvider, id string, to Status, meta TransitionMeta) error {
	task, err := p.Get(ctx, id)
	if err != nil {
		return err
	}
	if !AllowedStatusTransition(task.Status, to) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, task.Status, to)
	}
	if task.Status != to {
		task.Status = to
		if strings.TrimSpace(meta.Reason) != "" && to == StatusBlocked {
			task.BlockedReason = strings.TrimSpace(meta.Reason)
		}
		// Clear Body so provider Update leaves the markdown body untouched.
		task.Body = ""
		if err := p.Update(ctx, task); err != nil {
			return err
		}
	}
	if comment := transitionComment(meta); comment != "" {
		if err := p.AddComment(ctx, id, comment); err != nil {
			return err
		}
	}
	return nil
}

func patchLocked(ctx context.Context, p TaskProvider, id string, patch PatchInput) (Task, error) {
	task, err := p.Get(ctx, id)
	if err != nil {
		return Task{}, err
	}

	needsUpdate, err := applyPatchFields(&task, patch)
	if err != nil {
		return Task{}, err
	}
	if needsUpdate {
		updateCtx := ctx
		if patch.AllowStatusOverride {
			updateCtx = WithStatusOverride(ctx)
		}
		if projectPatch := strings.TrimSpace(patch.Project); projectPatch != "" {
			updateCtx = WithProjectPatch(updateCtx, projectPatch, strings.TrimSpace(patch.Repository))
		}
		if err := p.Update(updateCtx, task); err != nil {
			return Task{}, err
		}
	}

	locator := currentLocator(ctx, p, id, task.Ref)
	if comment := strings.TrimSpace(patch.Comment); comment != "" {
		commentCtx := WithCommentAuthor(ctx, patch.CommentAuthor)
		if err := p.AddComment(commentCtx, locator, comment); err != nil {
			return Task{}, err
		}
	}

	result, err := p.Get(ctx, locator)
	if err != nil {
		return Task{}, err
	}
	if patch.Milestone != nil && result.Milestone != strings.TrimSpace(*patch.Milestone) {
		return Task{}, ErrMilestoneNotPersisted
	}
	return result, nil
}

// applyPatchFields copies the set fields of patch onto task and reports whether
// anything needs saving. A status change is checked against the allowed moves.
func applyPatchFields(task *Task, patch PatchInput) (bool, error) {
	needsUpdate, err := applyStatusPatch(task, patch)
	if err != nil {
		return false, err
	}
	if patch.Priority != nil {
		task.Priority = *patch.Priority
		needsUpdate = true
	}
	if assignee := strings.TrimSpace(patch.Assignee); assignee != "" {
		task.Assignee = assignee
		needsUpdate = true
	}
	if project := strings.TrimSpace(patch.Project); project != "" {
		task.Project = project
		task.Repositories = nil
		if repo := strings.TrimSpace(patch.Repository); repo != "" {
			task.Repositories = []string{repo}
		}
		needsUpdate = true
	}
	if patch.Milestone != nil {
		task.Milestone = strings.TrimSpace(*patch.Milestone)
		needsUpdate = true
	}
	if patch.DependsOn != nil {
		task.DependsOn = NormalizeDependsOn(*patch.DependsOn)
		needsUpdate = true
	}
	if patch.Body != nil {
		task.Body = *patch.Body
		needsUpdate = true
	} else {
		// Omit body rewrite on field/status patches.
		task.Body = ""
	}
	return needsUpdate, nil
}

func applyStatusPatch(task *Task, patch PatchInput) (bool, error) {
	status := Status(strings.TrimSpace(string(patch.Status)))
	if status == "" {
		return false, nil
	}
	if !patch.AllowStatusOverride && !AllowedStatusTransition(task.Status, status) {
		return false, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, task.Status, status)
	}
	changed := task.Status != status
	task.Status = status
	if reason := strings.TrimSpace(patch.Reason); reason != "" && status == StatusBlocked {
		task.BlockedReason = reason
		changed = true
	}
	return changed, nil
}

// currentLocator is where the task lives now. A project move can change the
// storage locator, so when the old one is gone the durable ref finds it again.
func currentLocator(ctx context.Context, p TaskProvider, id string, ref string) string {
	if refreshed, err := p.Get(ctx, id); err == nil {
		if loc := strings.TrimSpace(refreshed.Locator); loc != "" {
			return loc
		}
		return id
	}
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return id
	}
	listed, err := p.List(ctx, TaskFilter{Ref: ref})
	if err != nil || len(listed) != 1 {
		return id
	}
	if loc := strings.TrimSpace(listed[0].Locator); loc != "" {
		return loc
	}
	return id
}

func reportExecutionLocked(ctx context.Context, p TaskProvider, result ExecutionResult) error {
	to, ok := MapExecutionOutcomeToStatus(result.Outcome)
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownOutcome, result.Outcome)
	}
	comment := formatExecutionComment(result)
	if comment != "" {
		if err := p.AddComment(ctx, result.TaskID, comment); err != nil {
			return err
		}
	}
	return transitionLocked(ctx, p, result.TaskID, to, TransitionMeta{
		Actor: "finalizer",
	})
}
