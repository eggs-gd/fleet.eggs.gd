package providers

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	execution "github.com/eggs-gd/fleet.eggs.gd/internal/executionapi"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

// backgroundRun is the poll loop of one dispatched background session.
type backgroundRun struct {
	ctx          context.Context
	opts         RunnerOptions
	session      RuntimeSession
	task         tasklifecycle.Task
	logFile      io.Writer
	claudeBinary string
	backgroundID string

	idleTimeout  time.Duration
	readyTimeout time.Duration

	urlAnnounced      bool
	lastActivity      time.Time
	lastLogSize       int
	lastState         string
	attentionNotified bool
	resultApplied     bool
}

func newBackgroundRun(ctx context.Context, opts RunnerOptions, session RuntimeSession, task tasklifecycle.Task, logFile io.Writer, backgroundID string) *backgroundRun {
	idleTimeout := opts.SessionTimeout
	readyTimeout := BackgroundRemoteControlReadyTimeout()
	if readyTimeout <= 0 {
		readyTimeout = 2 * time.Minute
	}
	if idleTimeout > 0 && readyTimeout > idleTimeout {
		readyTimeout = idleTimeout
	}
	return &backgroundRun{
		ctx:          ctx,
		opts:         opts,
		session:      session,
		task:         task,
		logFile:      logFile,
		claudeBinary: session.Command[0],
		backgroundID: backgroundID,
		idleTimeout:  idleTimeout,
		readyTimeout: readyTimeout,
		lastActivity: time.Now(),
		lastLogSize:  -1,
	}
}

func (r *backgroundRun) loop() {
	for {
		select {
		case <-r.ctx.Done():
			_ = StopBackgroundSession(r.claudeBinary, r.backgroundID)
			r.finish("cancelled", "runtime shutting down")
			return
		default:
		}
		if r.poll() {
			return
		}
		select {
		case <-r.ctx.Done():
		case <-time.After(BackgroundRemotePollInterval()):
		}
	}
}

// poll runs one round of checks; true means the session was finished.
func (r *backgroundRun) poll() bool {
	if r.announceURL() || r.followStatus() || r.followTranscript() || r.checkHollow() {
		return true
	}
	r.checkIdle()
	return false
}

func (r *backgroundRun) finish(status string, errorMessage string) {
	finishBackgroundRemoteSession(r.opts, r.session, r.task, r.claudeBinary, status, errorMessage)
}

// progress marks fresh activity and keeps the session row in step with whether
// the remote-control URL is out yet.
func (r *backgroundRun) progress() {
	r.lastActivity = time.Now()
	r.attentionNotified = false
	if r.urlAnnounced {
		r.session.ExecutionStatus = "running"
		r.session.Status = "running"
	} else {
		r.session.ExecutionStatus = "waiting_for_visible_session"
		r.session.Status = "starting"
	}
	r.session.BlockingReason = ""
}

// socketFailure finishes the session when err is the provider's control socket
// being unavailable; any other error is left to the next poll.
func (r *backgroundRun) socketFailure(operation string, err error) bool {
	pe := classifyProviderError(r.opts, r.session.Agent, r.session.Backend, operation, err, "")
	if pe == nil || pe.Kind != "control_socket_unavailable" {
		return false
	}
	r.session.ProviderError = pe
	r.finish("failed", pe.Reason)
	return true
}

func (r *backgroundRun) announceURL() bool {
	if r.urlAnnounced {
		return false
	}
	url, logErr := ExtractRemoteControlURL(r.claudeBinary, r.backgroundID)
	if logErr != nil && r.socketFailure(claudeLogsOp, logErr) {
		return true
	}
	if url == "" {
		return false
	}
	r.urlAnnounced = true
	r.progress()
	r.session.RemoteControlURL = url
	r.session.LastEvent = "remote_control_ready"
	r.session.VisibilityMode = string(execution.VisibilityAppVisible)
	upsertSession(r.opts, r.session)
	appendSessionLogLine(r.logFile, "[core] remote-control url: %s\n", url)
	addTaskComment(r.opts, r.task, tasklifecycle.RemoteControlSessionLiveComment(url))
	return false
}

func (r *backgroundRun) followStatus() bool {
	status, found, statusErr := QueryBackgroundAgentStatus(r.claudeBinary, r.backgroundID)
	if statusErr != nil && r.socketFailure("claude agents --json", statusErr) {
		return true
	}
	if !found {
		captureBackgroundWorkerResult(r.opts, &r.session, r.task, r.claudeBinary, r.backgroundID, &r.resultApplied)
		r.finish("exited", "session no longer listed by `claude agents`")
		return true
	}
	if r.session.SessionID == "" && status.SessionID != "" {
		// Full session UUID, needed by --resume for project+agent session
		// reuse (_docs/AGENT_SESSION_REUSE.md) — BackgroundID alone forks
		// a copy instead of continuing the same session.
		r.session.SessionID = status.SessionID
		upsertSession(r.opts, r.session)
	}
	if IsTerminalBackgroundState(status) {
		captureBackgroundWorkerResult(r.opts, &r.session, r.task, r.claudeBinary, r.backgroundID, &r.resultApplied)
		if strings.EqualFold(status.State, "error") || strings.EqualFold(status.State, "failed") {
			r.finish("failed", "background agent ended with state "+status.State)
		} else {
			r.finish("exited", "")
		}
		return true
	}
	if state := strings.TrimSpace(status.State); state != "" && state != r.lastState {
		r.lastState = state
		r.progress()
		r.session.LastEvent = "state:" + state
		upsertSession(r.opts, r.session)
	}
	return false
}

func (r *backgroundRun) followTranscript() bool {
	transcript, _ := FetchBackgroundSessionLogs(r.claudeBinary, r.backgroundID)
	if transcript == "" {
		return false
	}
	if size := len(transcript); size != r.lastLogSize {
		r.lastLogSize = size
		r.progress()
		r.session.LastEvent = "transcript_updated"
		r.session.LastMessage = fmt.Sprintf("transcript bytes=%d", size)
		refreshSessionToolUsageFromText(&r.session, transcript)
		upsertSession(r.opts, r.session)
	}
	if r.resultApplied {
		return false
	}
	result := tasklifecycle.ParseWorkerResult(transcript)
	if result == nil {
		return false
	}
	r.resultApplied = true
	applyWorkerReportedResult(r.opts, &r.session, r.task, result)
	// 1-1-1 session reuse (_docs/AGENT_SESSION_REUSE.md): once this task's
	// outcome is in, stop the background process so the next task for the same
	// (project, agent) can resume this exact session instead of forking a copy —
	// `claude --bg --resume` only continues under the same id when the prior
	// process is already stopped. Skip this for needs_input/waiting_input: the
	// operator may want to answer directly in the still-live phone/app session.
	if tasklifecycle.WorkerResultNeedsInput(result) {
		return false
	}
	_ = StopBackgroundSession(r.claudeBinary, r.backgroundID)
	r.finish("exited", "stopped after task outcome; resumable for the next task in this project")
	return true
}

// checkHollow handles a hollow session: the background id exists but Claude
// never published an app-visible URL. Prefer a concrete auth/quota/billing
// classification from provider output; only fall back to
// remote_control_unavailable when nothing more specific is recognizable.
func (r *backgroundRun) checkHollow() bool {
	if r.urlAnnounced || time.Since(r.lastActivity) <= r.readyTimeout {
		return false
	}
	transcript, _ := FetchBackgroundSessionLogs(r.claudeBinary, r.backgroundID)
	if excerpt := truncateForSessionLog(transcript, 1200); excerpt != "" {
		appendSessionLogLine(r.logFile, "[core] claude logs excerpt while waiting for remote-control URL:\n%s\n", excerpt)
	}
	session := &r.session
	if pe := classifyProviderError(r.opts, session.Agent, session.Backend, claudeLogsOp, nil, transcript); pe != nil {
		session.ProviderError = pe
		session.LastEvent = pe.Kind
		session.BlockingReason = pe.Reason
		appendSessionLogLine(r.logFile, "[core] classified hollow-session provider failure kind=%s: %s\n", pe.Kind, pe.Reason)
		_ = StopBackgroundSession(r.claudeBinary, r.backgroundID)
		r.finish("failed", pe.Reason)
		return true
	}
	reason := fmt.Sprintf("Claude background session %s never published a remote-control URL within %s (app-visible registration failed). Nothing will appear on Claude desktop/mobile until the provider publishes Continue-here/session URL. Check Claude Desktop login, `claude agents --json`, and `claude logs %s`.", r.backgroundID, r.readyTimeout, r.backgroundID)
	appendSessionLogLine(r.logFile, "[core] %s\n", reason)
	session.ProviderError = tasklifecycle.NewProviderError(session.Agent, "remote_control_unavailable", claudeLogsOp, reason, truncateForSessionLog(transcript, 360))
	session.LastEvent = "remote_control_unavailable"
	session.BlockingReason = reason
	_ = StopBackgroundSession(r.claudeBinary, r.backgroundID)
	r.finish("failed", reason)
	return true
}

// checkIdle asks the operator for attention once when nothing has moved for the
// idle threshold; it never stops the session.
func (r *backgroundRun) checkIdle() {
	idle := time.Since(r.lastActivity)
	if idle <= r.idleTimeout || r.attentionNotified {
		return
	}
	reason := fmt.Sprintf("No Claude activity observed for %s (idle attention threshold %s). Session was not stopped; open the remote session or cancel explicitly.", idle.Round(time.Second), r.idleTimeout)
	appendSessionLogLine(r.logFile, "[core] %s\n", reason)
	markOperatorAttention(r.opts, r.session, r.task, reason)
	r.session.ExecutionStatus = "operator_attention"
	r.session.LastEvent = "idle_operator_attention"
	r.session.BlockingReason = reason
	upsertSession(r.opts, r.session)
	r.attentionNotified = true
}
