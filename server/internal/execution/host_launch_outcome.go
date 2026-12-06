package execution

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/taskflow"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
	l "github.com/eggs-gd/fleet.eggs.gd/lib/logger"
)

// FailLaunchSession records a launch-start failure and publishes Contour 3 outcome.
func (s *Service) FailLaunchSession(session RuntimeSession, task Task, err error) {
	session.Status = "failed"
	if session.ProviderError == nil {
		session.ProviderError = ClassifyProviderError(session.Agent, session.Backend, "launch", err, "")
	}
	if session.ProviderError == nil {
		session.ProviderError = tasklifecycle.NewProviderError(
			firstNonEmpty(session.Agent, task.LaunchEvaluation.Agent, task.Assignee, "agent"),
			"provider_startup_failed",
			"launch",
			"Provider startup failed.",
			err.Error(),
		)
	}
	if session.ProviderError != nil {
		session.ExecutionStatus = "provider_error"
	} else {
		session.ExecutionStatus = "failed"
	}
	session.ErrorMessage = err.Error()
	session.ExitedAt = time.Now().Format(time.RFC3339)
	s.upsertSession(session)
	s.removeSession(session.ClaimID)

	comment := tasklifecycle.LaunchStartFailedComment(err.Error())
	if session.ProviderError != nil {
		comment = ProviderErrorComment(session)
		s.noteSlotReleasedAfterProviderStartupFailure(session, task)
	}
	s.PublishExecutionOutcome(session, task, taskflow.ExecutionFailed, comment, err.Error(), session.LogPath)
	s.emitTaskEvent("agent_process_start_failed", task, err.Error(), map[string]any{
		"claim_id": session.ClaimID,
		"log_path": session.LogPath,
	})
	if s.logger != nil {
		s.logger.Warn("agent process start failed", l.String("task", taskLabel(&task)), l.String("claim_id", session.ClaimID), l.Error(err))
	}
	s.RequeueReleasedSlot(context.Background(), session)
}

func (s *Service) waitLaunchSession(ctx context.Context, process *RunningProcess, session RuntimeSession, task Task) {
	defer process.Close()

	s.recordProcessExit(&session, process, process.Cmd.Wait())
	s.recordWorkerOutcome(&session)
	s.CompleteProviderSession(session, task, firstNonEmpty(session.ErrorMessage, "Agent process exited"), map[string]any{
		"process_id": session.ProcessID,
		"exit_code":  session.ExitCode,
	})
	if s.logger != nil {
		s.logger.Info("agent process exited", l.String("task", taskLabel(&task)), l.String("claim_id", session.ClaimID), l.String("status", session.Status), l.Int("exit_code", session.ExitCode))
	}
	// Requeue is owned by CompleteProviderSession so provider backends share the same wake path.
	_ = ctx
}

// recordProcessExit stamps how the process ended: succeeded, failed with its
// exit code, timed out, or failed in a way the provider classifier recognises.
// A failure is also noted at the end of the session log.
func (s *Service) recordProcessExit(session *RuntimeSession, process *RunningProcess, err error) {
	session.ExitedAt = time.Now().Format(time.RFC3339)
	session.Status = "exited"
	session.ExecutionStatus = "succeeded"
	if err != nil {
		session.Status = "failed"
		session.ExecutionStatus = "failed"
		session.ErrorMessage = err.Error()
		if errors.Is(process.Context.Err(), context.DeadlineExceeded) {
			session.ExecutionStatus = "timed_out"
			session.ErrorMessage = "process timed out after " + process.Timeout.String()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			session.ExitCode = exitErr.ExitCode()
		}
	}
	if session.Status == "failed" {
		session.ProviderError = ClassifyProviderError(session.Agent, session.Backend, "process output", err, ReadSessionLog(s.cfg.RuntimeRoot, session.LogPath))
		if session.ProviderError != nil {
			session.ExecutionStatus = "provider_error"
		}
	}
	if session.Status == "failed" && session.ErrorMessage != "" {
		_, _ = fmt.Fprintf(process.LogFile, "\n[core] session failed: %s\n", session.ErrorMessage)
	}
}

// recordWorkerOutcome reads what the worker reported in the session log: its
// result, the tools it used, and the status that result implies.
func (s *Service) recordWorkerOutcome(session *RuntimeSession) {
	if session.Result == nil {
		if result := tasklifecycle.ParseWorkerResult(ReadSessionLog(s.cfg.RuntimeRoot, session.LogPath)); result != nil {
			session.Result = result
			session.LastEvent = "worker_result_reported"
			if summary := strings.TrimSpace(result.Summary); summary != "" {
				session.LastMessage = summary
			}
		}
	}
	RefreshSessionToolUsageFromLog(session, ReadSessionLog(s.cfg.RuntimeRoot, session.LogPath))
	markSessionStatusFromWorkerResult(session)
}

// RecordProviderSessionStart persists a running session and emits started breadcrumbs.
func (s *Service) RecordProviderSessionStart(session RuntimeSession, task Task, message string, details map[string]any) {
	s.upsertSession(session)
	s.emitTaskEvent("agent_process_started", task, message, details)
}

// CompleteProviderSession finalizes Contour 3, persists/removes the session, and emits exited.
// After the slot is freed it wakes waiting launchable tasks — Cursor/Claude/Codex
// backends finish only through this path, so requeue must live here (not only on
// the generic process Wait path). Provider startup failures (including
// remote_control_unavailable) must release the assignee/project/repository slot
// deterministically so later tasks can retry.
// HITL (needs_input / waiting_input) is a pause, not a close: keep the session
// in the hub so 1-1-1 still blocks the rest of the project queue.
func (s *Service) CompleteProviderSession(session RuntimeSession, task Task, exitMessage string, details map[string]any) {
	if sessionNeedsOperatorPause(&session) {
		s.pauseSessionForOperatorInput(&session, task)
		return
	}
	s.FinalizeTaskForExecution(&session, task)
	s.upsertSession(session)
	startupFailed := session.ProviderError != nil
	s.removeSession(session.ClaimID)
	if details == nil {
		details = map[string]any{}
	}
	if _, ok := details["claim_id"]; !ok {
		details["claim_id"] = session.ClaimID
	}
	if _, ok := details["status"]; !ok {
		details["status"] = session.Status
	}
	if _, ok := details["exited_at"]; !ok {
		details["exited_at"] = session.ExitedAt
	}
	if _, ok := details["log_path"]; !ok {
		details["log_path"] = session.LogPath
	}
	s.emitTaskEvent("agent_process_exited", task, firstNonEmpty(exitMessage, session.ErrorMessage, "Agent session ended"), details)
	if startupFailed {
		s.noteSlotReleasedAfterProviderStartupFailure(session, task)
	}
	s.RequeueReleasedSlot(context.Background(), session)
}

// noteSlotReleasedAfterProviderStartupFailure records, as a runtime event and a
// log line, that a launch slot was freed because the provider did not start.
func (s *Service) noteSlotReleasedAfterProviderStartupFailure(session RuntimeSession, task Task) {
	s.emitRuntimeEvent("runtime_slot_released_after_provider_startup_failure", "", "Provider startup failed; launch slot released", map[string]any{
		"claim_id":         session.ClaimID,
		"task_ref":         session.TaskRef,
		"task_id":          session.TaskID,
		"agent":            session.Agent,
		"project_id":       session.ProjectID,
		"repository":       session.Repository,
		"execution_status": session.ExecutionStatus,
		"provider_error":   providerErrorKind(session),
	})
	if s.logger != nil {
		s.logger.Warn("provider startup failed; launch slot released",
			l.String("task", taskLabel(&task)),
			l.String("claim_id", session.ClaimID),
			l.String("agent", session.Agent),
			l.String("execution_status", session.ExecutionStatus),
			l.String("provider_error", providerErrorKind(session)))
	}
}

func providerErrorKind(session RuntimeSession) string {
	if session.ProviderError == nil {
		return ""
	}
	return session.ProviderError.Kind
}
