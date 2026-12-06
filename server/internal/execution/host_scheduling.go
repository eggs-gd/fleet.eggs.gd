package execution

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/eggs-gd/fleet.eggs.gd/internal/execution/providers"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
	l "github.com/eggs-gd/fleet.eggs.gd/lib/logger"
)

// HandleLaunchResult is the post-admission consumer for Contour 2 launches.
func (s *Service) HandleLaunchResult(ctx context.Context, task Task) {
	if s.board.UpsertTask != nil {
		s.board.UpsertTask(task)
	}
	decision := ClassifyLaunchLog(task)
	switch decision.Category {
	case LaunchLogCandidate:
		if s.logger != nil {
			s.logger.Info("launch-plan candidate",
				l.String("task", taskLabel(&task)),
				l.String("agent", task.LaunchEvaluation.Agent),
				l.String("cwd", task.LaunchEvaluation.WorkingDir),
				l.String("dry_run", strconv.FormatBool(s.cfg.DryRun)))
		}
		if s.cfg.AllowsProcessStart() {
			agent := task.LaunchEvaluation.Agent
			s.spawn(func() { s.launchNextForAssignee(ctx, agent) })
		}
	case LaunchLogSkipped:
		if !decision.Routine && s.logger != nil {
			s.logger.Info("launch skipped",
				l.String("task", taskLabel(&task)),
				l.String("stage", decision.Stage),
				l.String("reason", decision.Reason))
		}
	case LaunchLogNotReady:
		if s.logger != nil {
			s.logger.Warn("launch not ready",
				l.String("task", taskLabel(&task)),
				l.String("stage", decision.Stage),
				l.String("reason", decision.Reason))
		}
		s.BlockNotReadyLaunchTask(task, decision)
	}
	s.emitTaskEvent(decision.Event, task, decision.Reason, map[string]any{
		"stage":    decision.Stage,
		"category": string(decision.Category),
		"routine":  decision.Routine,
	})
}

// LaunchNextForAssignee picks the next launchable task for an assignee and starts it.
func (s *Service) LaunchNextForAssignee(ctx context.Context, assignee string) {
	s.launchNextForAssignee(ctx, assignee)
}

// LaunchPendingTasks scans the board for launchable todo/needs_rework tasks and
// starts one candidate per assignee when process start is allowed. Used after
// bootstrap so existing pickup tasks do not wait for an unrelated task event.
func (s *Service) LaunchPendingTasks(ctx context.Context) {
	if !s.cfg.AllowsProcessStart() {
		return
	}
	tasks := []Task{}
	if s.board.ListTasks != nil {
		tasks = s.board.ListTasks()
	}
	assignees := map[string]struct{}{}
	queued := 0
	for _, task := range tasks {
		if !tasklifecycle.LaunchablePickupStatus(task.Status) {
			continue
		}
		agent := task.Assignee
		if agent == "" {
			s.logLaunchSkipped(task, "bootstrap", "missing assignee")
			continue
		}
		assignees[agent] = struct{}{}
		queued++
		s.emitTaskEvent("launch_queued", task, "Launchable task queued for pickup evaluation", map[string]any{
			"stage":  "bootstrap",
			"agent":  agent,
			"status": task.Status,
		})
		if s.logger != nil {
			s.logger.Info("launchable and queued",
				l.String("task", taskLabel(&task)),
				l.String("agent", agent),
				l.String("status", task.Status),
				l.String("stage", "bootstrap"))
		}
	}
	if s.logger != nil {
		s.logger.Info("bootstrap launch scan",
			l.Int("launchable", queued),
			l.Int("assignees", len(assignees)))
	}
	for agent := range assignees {
		agent := agent
		s.spawn(func() { s.launchNextForAssignee(ctx, agent) })
	}
}

func (s *Service) launchNextForAssignee(ctx context.Context, assignee string) {
	tasks := []Task{}
	if s.board.ListTasks != nil {
		tasks = s.board.ListTasks()
	}
	candidates := tasklifecycle.LaunchableCandidatesForAssignee(tasks, assignee)
	if s.logger != nil {
		s.logger.Info("pickup queue",
			l.String("assignee", assignee),
			l.Int("candidates", len(candidates)),
			l.String("order", fmt.Sprintf("%v", TaskLabels(candidates))))
	}
	for _, candidate := range candidates {
		if s.EvaluateAndStartCandidate(ctx, candidate, nil) {
			return
		}
	}
}

// EvaluateAndStartCandidate validates/plans a task and starts it when launchable.
func (s *Service) EvaluateAndStartCandidate(ctx context.Context, candidate Task, released *RuntimeSession) bool {
	task := candidate
	agent := task.Assignee
	if !providers.AgentEnabled(agent) {
		s.logLaunchSkipped(task, "disabled", "agent is disabled in Settings; live sessions are not stopped")
		return false
	}
	validated, err := (&Validator{Root: s.cfg.Root, KnownTasks: s.board.ListTasks}).Decorate(&task)
	if err != nil {
		s.logLaunchSkipped(task, "validate", err.Error())
		return false
	}
	planner := s.planner
	if planner == nil {
		planner = DefaultPlanner()
	}
	planned, err := (&AgentLauncher{Planner: planner}).Decorate(validated)
	if err != nil {
		s.logLaunchSkipped(*validated, "plan", err.Error())
		return false
	}
	if !planned.LaunchEvaluation.Launchable {
		if s.board.UpsertTask != nil {
			s.board.UpsertTask(*planned)
		}
		reason := firstNonEmpty(strings.Join(planned.LaunchEvaluation.FailedGates, "; "), "not launchable")
		s.logLaunchSkipped(*planned, "gates", reason)
		return false
	}
	if released != nil {
		s.emitTaskEvent("launch_requeue_selected", *planned, "Selected next launch candidate after slot release", map[string]any{
			"stage":               "slot-release",
			"released_claim_id":   released.ClaimID,
			"released_agent":      released.Agent,
			"released_project":    released.ProjectID,
			"released_repository": released.Repository,
		})
		if s.logger != nil {
			s.logger.Info("requeued after release",
				l.String("task", taskLabel(planned)),
				l.String("released_claim_id", released.ClaimID),
				l.String("agent", planned.LaunchEvaluation.Agent))
		}
	}
	s.startLaunchCandidate(ctx, *planned)
	return true
}

func (s *Service) logLaunchSkipped(task Task, stage string, reason string) {
	s.emitTaskEvent("launch_skipped", task, reason, map[string]any{
		"stage": stage,
	})
	if s.logger != nil {
		s.logger.Info("skipped",
			l.String("task", taskLabel(&task)),
			l.String("stage", stage),
			l.String("reason", reason))
	}
}

func TaskLabels(tasks []Task) []string {
	labels := make([]string, 0, len(tasks))
	for _, task := range tasks {
		labels = append(labels, taskLabel(&task))
	}
	return labels
}

func SessionConflictResource(scope string, task Task) string {
	if scope == "assignee" || scope == "assignee_orphan" {
		return firstNonEmpty(task.LaunchEvaluation.Agent, task.Assignee)
	}
	if scope == "repository" {
		return firstRepository(task)
	}
	return firstNonEmpty(task.ProjectID, firstRepository(task))
}

func LaunchConflictReason(conflict RuntimeSession, scope string, resource string) string {
	if scope == "assignee_orphan" {
		return fmt.Sprintf("assignee %q has unresolved orphaned doing task %s; move the orphan to blocked, needs_rework, todo, done, or another valid state to release this launch slot", resource, taskLabelFromParts(conflict.TaskRef, conflict.TaskID, conflict.TaskPath))
	}
	state := firstNonEmpty(conflict.ExecutionStatus, conflict.Status)
	if conflict.IsProviderStartup() {
		return fmt.Sprintf("active runtime session %s already owns %s %q during provider startup (state %s); wait for visible-session registration or startup failure before launching another task", conflict.ClaimID, scope, resource, state)
	}
	return fmt.Sprintf("active runtime session %s already owns %s %q", conflict.ClaimID, scope, resource)
}

func FirstRepository(task Task) string {
	if task.LaunchEvaluation.Repository != "" {
		return task.LaunchEvaluation.Repository
	}
	if len(task.Repositories) > 0 {
		return task.Repositories[0]
	}
	return ""
}

func firstRepository(task Task) string {
	return FirstRepository(task)
}

func taskLabelFromParts(ref string, id string, path string) string {
	return firstNonEmpty(ref, id, path, "unknown task")
}
