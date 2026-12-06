package providers

import (
	"fmt"
	"strings"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/runtimedb"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

func finishBackgroundRemoteSession(opts RunnerOptions, session RuntimeSession, task tasklifecycle.Task, claudeBinary string, status string, errorMessage string) {
	session.Status = status
	session.ExecutionStatus = tasklifecycle.ExecutionStatusFor(status, errorMessage)
	session.ErrorMessage = errorMessage
	session.ExitedAt = time.Now().Format(time.RFC3339)
	session.LastEvent = firstNonEmpty(session.LastEvent, "background_session_ended")
	transcript, fetchErr := FetchBackgroundSessionLogs(claudeBinary, session.BackgroundID)
	readFinalTranscript(opts, &session, transcript, fetchErr)
	if session.Result == nil {
		adoptWorkerResult(&session, tasklifecycle.ParseWorkerResult(readSessionLog(opts.RuntimeRoot, session.LogPath)))
	}
	settleFinishedExecutionStatus(&session)
	_ = runtimedb.AppendLog(opts.RuntimeRoot, session.LogPath, fmt.Sprintf("\n[core] background session ended status=%s %s\n", status, errorMessage))
	if transcript != "" {
		_ = runtimedb.AppendLog(opts.RuntimeRoot, session.LogPath, fmt.Sprintf("\n[core] final transcript (claude logs %s):\n%s\n", session.BackgroundID, transcript))
	}
	completeProviderSession(opts, session, task, firstNonEmpty(errorMessage, "Background agent session ended"), map[string]any{
		"background_id": session.BackgroundID,
		"status":        status,
	})
}

// adoptWorkerResult keeps the result the worker reported, if any, on the session.
func adoptWorkerResult(session *RuntimeSession, result *tasklifecycle.WorkerResult) {
	if result == nil {
		return
	}
	session.Result = result
	session.LastEvent = "worker_result_reported"
	if summary := strings.TrimSpace(result.Summary); summary != "" {
		session.LastMessage = summary
	}
}

// readFinalTranscript takes the tool usage, the worker result and a provider
// error from the final `claude logs` output (or from the fetch failure).
func readFinalTranscript(opts RunnerOptions, session *RuntimeSession, transcript string, fetchErr error) {
	if transcript == "" {
		if fetchErr != nil && session.ProviderError == nil {
			session.ProviderError = classifyProviderError(opts, session.Agent, session.Backend, claudeLogsOp, fetchErr, "")
		}
		return
	}
	refreshSessionToolUsageFromText(session, transcript)
	if session.Result == nil {
		adoptWorkerResult(session, tasklifecycle.ParseWorkerResult(transcript))
	}
	if session.ProviderError == nil {
		session.ProviderError = classifyProviderError(opts, session.Agent, session.Backend, claudeLogsOp, fetchErr, transcript)
	}
}

// settleFinishedExecutionStatus turns the end state into the execution status:
// a provider error wins, then a reported result (which may be a pause for input).
func settleFinishedExecutionStatus(session *RuntimeSession) {
	switch {
	case session.ProviderError != nil:
		session.ExecutionStatus = "provider_error"
	case session.Result == nil || session.ExecutionStatus == "cancelled":
	case tasklifecycle.WorkerResultNeedsInput(session.Result):
		session.ExecutionStatus = "waiting_input"
		session.Status = "waiting_input"
		session.ExitedAt = ""
	default:
		session.ExecutionStatus = "succeeded"
	}
}

func captureBackgroundWorkerResult(opts RunnerOptions, session *RuntimeSession, task tasklifecycle.Task, claudeBinary string, backgroundID string, resultApplied *bool) {
	if session == nil {
		return
	}
	if resultApplied != nil && *resultApplied {
		return
	}
	if session.Result != nil {
		if resultApplied != nil {
			*resultApplied = true
		}
		return
	}
	transcript, _ := FetchBackgroundSessionLogs(claudeBinary, backgroundID)
	if transcript == "" {
		return
	}
	result := tasklifecycle.ParseWorkerResult(transcript)
	if result == nil {
		return
	}
	if resultApplied != nil {
		*resultApplied = true
	}
	applyWorkerReportedResult(opts, session, task, result)
}
