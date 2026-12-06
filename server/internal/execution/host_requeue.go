package execution

import (
	"context"
	"slices"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
	l "github.com/eggs-gd/fleet.eggs.gd/lib/logger"
)

// RequeueDependentsOf starts launch evaluation for pickup tasks that list
// completed as a depends_on prerequisite.
func (s *Service) RequeueDependentsOf(ctx context.Context, completed Task) {
	if s == nil || !s.cfg.AllowsProcessStart() {
		return
	}
	if !tasklifecycle.DependencySatisfied(completed.Status) {
		return
	}
	tasks := []Task{}
	if s.board.ListTasks != nil {
		tasks = s.board.ListTasks()
	}
	dependents := tasklifecycle.TasksDependingOn(tasks, completed)
	if len(dependents) == 0 {
		return
	}
	assignees := map[string]struct{}{}
	for _, dependent := range dependents {
		agent := dependent.Assignee
		if agent == "" {
			continue
		}
		assignees[agent] = struct{}{}
		s.emitTaskEvent("launch_dependency_unblocked", dependent, "Prerequisite reached done; dependent returned to launch evaluation", map[string]any{
			"stage":            "depends_on",
			"prerequisite_ref": firstNonEmpty(completed.Ref, completed.ID),
			"prerequisite_id":  completed.ID,
			"dependent_ref":    dependent.Ref,
			"dependent_status": dependent.Status,
		})
		if s.logger != nil {
			s.logger.Info("dependency unblocked",
				l.String("task", taskLabel(&dependent)),
				l.String("prerequisite", firstNonEmpty(completed.Ref, completed.ID)),
				l.String("agent", agent))
		}
	}
	for agent := range assignees {
		agent := agent
		s.spawn(func() { s.launchNextForAssignee(ctx, agent) })
	}
}

// RequeueReleasedSlot evaluates pending launchable tasks after a session ends.
func (s *Service) RequeueReleasedSlot(ctx context.Context, ended RuntimeSession) {
	if !s.cfg.AllowsProcessStart() {
		return
	}
	scopes := ReleasedSlotScopes(ended)
	s.emitRuntimeEvent("runtime_slot_released", "", "Runtime launch slot released; evaluating pending tasks", map[string]any{
		"claim_id":         ended.ClaimID,
		"task_ref":         ended.TaskRef,
		"task_id":          ended.TaskID,
		"task_path":        ended.TaskPath,
		"project_id":       ended.ProjectID,
		"repository":       ended.Repository,
		"agent":            ended.Agent,
		"status":           ended.Status,
		"execution_status": ended.ExecutionStatus,
		"released_scopes":  scopes,
	})

	candidates := s.requeueCandidatesForReleasedSlot(ended)
	refs := TaskLabels(candidates)
	if s.logger != nil {
		s.logger.Info("runtime slot released",
			l.String("claim_id", ended.ClaimID),
			l.String("agent", ended.Agent),
			l.String("project", ended.ProjectID),
			l.String("repository", ended.Repository),
			l.Int("tasks", len(candidates)))
	}
	s.emitRuntimeEvent("launch_requeue_pending", "", "Pending launch tasks matched released slot", map[string]any{
		"released_claim_id": ended.ClaimID,
		"released_scopes":   scopes,
		"task_refs":         refs,
		"task_count":        len(candidates),
	})

	for _, candidate := range candidates {
		if candidate.LaunchEvaluation.Waiting != nil {
			candidate.ClearLaunchWaiting()
			if s.board.UpsertTask != nil {
				s.board.UpsertTask(candidate)
			}
		}
		s.emitTaskEvent("launch_wait_requeued", candidate, "Task matched released launch slot and returned to launch evaluation", map[string]any{
			"stage":               "slot-release",
			"released_claim_id":   ended.ClaimID,
			"released_agent":      ended.Agent,
			"released_repository": ended.Repository,
			"released_project_id": ended.ProjectID,
		})
		if s.logger != nil {
			s.logger.Info("requeued after release",
				l.String("task", taskLabel(&candidate)),
				l.String("released_claim_id", ended.ClaimID),
				l.String("status", candidate.Status))
		}
		if s.EvaluateAndStartCandidate(ctx, candidate, &ended) {
			return
		}
	}

	s.emitRuntimeEvent("launch_requeue_no_eligible", "", "No eligible launch candidate found after slot release", map[string]any{
		"released_claim_id": ended.ClaimID,
		"released_scopes":   scopes,
		"task_refs":         refs,
		"task_count":        len(candidates),
	})
}

func (s *Service) requeueCandidatesForReleasedSlot(ended RuntimeSession) []Task {
	candidates := []Task{}
	tasks := []Task{}
	if s.board.ListTasks != nil {
		tasks = s.board.ListTasks()
	}
	for _, task := range tasks {
		if !tasklifecycle.LaunchablePickupStatus(task.Status) {
			continue
		}
		if TaskMatchesReleasedSlot(task, ended) {
			candidates = append(candidates, task)
		}
	}
	return tasklifecycle.SortTasksForPickup(candidates)
}

// RequeueCandidatesForReleasedSlot lists launchable tasks that match a freed slot.
func (s *Service) RequeueCandidatesForReleasedSlot(ended RuntimeSession) []Task {
	return s.requeueCandidatesForReleasedSlot(ended)
}

func TaskMatchesReleasedSlot(task Task, ended RuntimeSession) bool {
	if ended.Agent != "" && task.Assignee == ended.Agent {
		return true
	}
	if ended.ProjectID != "" && task.ProjectID == ended.ProjectID {
		return true
	}
	if ended.Repository != "" && (firstRepository(task) == ended.Repository || slices.Contains(task.Repositories, ended.Repository)) {
		return true
	}
	wait := task.LaunchEvaluation.Waiting
	return wait != nil && waitMatchesReleasedSlot(*wait, ended)
}

// waitMatchesReleasedSlot says whether a task's stored launch wait was on the
// slot that just ended.
func waitMatchesReleasedSlot(wait tasklifecycle.LaunchWait, ended RuntimeSession) bool {
	if wait.ConflictClaimID == ended.ClaimID {
		return true
	}
	switch wait.Scope {
	case "assignee", "assignee_orphan":
		return ended.Agent != "" && wait.Resource == ended.Agent
	case "project":
		return ended.ProjectID != "" && wait.Resource == ended.ProjectID
	case "repository":
		return ended.Repository != "" && wait.Resource == ended.Repository
	default:
		return false
	}
}

func ReleasedSlotScopes(session RuntimeSession) []string {
	scopes := []string{}
	if session.Agent != "" {
		scopes = append(scopes, "assignee:"+session.Agent)
	}
	if session.ProjectID != "" {
		scopes = append(scopes, "project:"+session.ProjectID)
	}
	if session.Repository != "" {
		scopes = append(scopes, "repository:"+session.Repository)
	}
	return scopes
}
