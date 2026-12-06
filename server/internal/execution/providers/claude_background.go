package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	execution "github.com/eggs-gd/fleet.eggs.gd/internal/executionapi"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

const claudeLogsOp = "claude logs"

var backgroundSessionIDPattern = regexp.MustCompile(`backgrounded · (\S+) ·`)

// backgroundRemotePollInterval and backgroundRemoteControlReadyTimeout back
// BackgroundRemotePollInterval()/BackgroundRemoteControlReadyTimeout() below.
// They are atomic rather than plain vars because a test can reset them
// (SetBackgroundRemotePollIntervalForTest / …ReadyTimeoutForTest) while a
// background session goroutine from that same test's launch is still polling
// in RunBackgroundRemoteSession — a plain var there is an unsynchronized
// concurrent read/write, a real data race caught by `go test -race` that can
// corrupt unrelated state in whatever test happens to run next.
var backgroundRemotePollInterval atomic.Int64

var backgroundRemoteControlReadyTimeout atomic.Int64

func init() {
	backgroundRemotePollInterval.Store(int64(5 * time.Second))
	backgroundRemoteControlReadyTimeout.Store(int64(2 * time.Minute))
}

// BackgroundRemotePollInterval is how often RunBackgroundRemoteSession polls
// `claude agents --json` / `claude logs` while a background session is live.
func BackgroundRemotePollInterval() time.Duration {
	return time.Duration(backgroundRemotePollInterval.Load())
}

// SetBackgroundRemotePollInterval overrides the poll interval; see
// execution.SetBackgroundRemotePollIntervalForTest for the test-facing
// save/restore wrapper.
func SetBackgroundRemotePollInterval(d time.Duration) {
	backgroundRemotePollInterval.Store(int64(d))
}

// BackgroundRemoteControlReadyTimeout is how long Core waits after a
// successful `claude --bg --remote-control` dispatch for the phone/app
// remote-control URL to appear in `claude logs`. A background id without a
// URL is a hollow session: nothing appears on desktop/mobile and
// the transcript never grows. Fail that case as provider_error instead of
// waiting the full idle-attention threshold with a misleading "open the
// remote session" comment.
func BackgroundRemoteControlReadyTimeout() time.Duration {
	return time.Duration(backgroundRemoteControlReadyTimeout.Load())
}

// SetBackgroundRemoteControlReadyTimeout overrides the ready timeout; see
// execution.SetBackgroundRemoteControlReadyTimeoutForTest for the test-facing
// save/restore wrapper.
func SetBackgroundRemoteControlReadyTimeout(d time.Duration) {
	backgroundRemoteControlReadyTimeout.Store(int64(d))
}

type BackgroundAgentStatus struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Status    string `json:"status"`
	State     string `json:"state"`
	SessionID string `json:"sessionId"`
}

func RunBackgroundRemoteSession(ctx context.Context, session RuntimeSession, task tasklifecycle.Task, opts RunnerOptions) {
	logFile, err := openSessionLogFile(opts.RuntimeRoot, session)
	if err != nil {
		failLaunch(opts, session, task, err)
		return
	}
	defer logFile.Close()

	if err := validateSessionCommand(session); err != nil {
		failLaunch(opts, session, task, err)
		return
	}
	resuming := strings.TrimSpace(session.SessionID) != ""
	if resuming {
		session.Command = backgroundResumeCommand(session)
	}
	appendSessionLogLine(logFile, "[core] dispatching background-remote agent=%s cwd=%s resuming=%v command=%q\n\n", session.Agent, session.WorkingDir, resuming, session.Command)

	backgroundID, err := dispatchBackgroundSession(ctx, opts, &session, logFile)
	if err != nil {
		failLaunch(opts, session, task, err)
		return
	}
	noteBackgroundDispatched(opts, &session, task, logFile, backgroundID, resuming)

	run := newBackgroundRun(ctx, opts, session, task, logFile, backgroundID)
	run.loop()
}

// backgroundResumeCommand is the 1-1-1 session reuse command
// (_docs/AGENT_SESSION_REUSE.md): resume must be the full session UUID with no
// other flags repeated (--remote-control / --name / --permission-mode are
// restored from the session's own saved options) — passing them again, or the
// short BackgroundID instead of SessionID, forks a copy instead of continuing
// the same session. The prompt is always the original command's last argv.
func backgroundResumeCommand(session RuntimeSession) []string {
	command := session.Command
	return []string{command[0], "--bg", "--resume", session.SessionID, command[len(command)-1]}
}

// dispatchBackgroundSession runs `claude --bg` and returns the background id
// it printed. On failure it records the classified provider error on session.
func dispatchBackgroundSession(ctx context.Context, opts RunnerOptions, session *RuntimeSession, logFile io.Writer) (string, error) {
	dispatchCtx, cancelDispatch := context.WithTimeout(ctx, 30*time.Second)
	defer cancelDispatch()
	var dispatchOutput bytes.Buffer
	command := session.Command
	cmd := exec.CommandContext(dispatchCtx, command[0], command[1:]...)
	cmd.Dir = session.WorkingDir
	cmd.Stdout = io.MultiWriter(&dispatchOutput, logFile)
	cmd.Stderr = io.MultiWriter(&dispatchOutput, logFile)
	if err := cmd.Run(); err != nil {
		session.ProviderError = classifyProviderError(opts, session.Agent, session.Backend, "background dispatch", err, dispatchOutput.String())
		return "", fmt.Errorf("background dispatch failed: %w", err)
	}
	match := backgroundSessionIDPattern.FindStringSubmatch(dispatchOutput.String())
	if len(match) < 2 {
		session.ProviderError = classifyProviderError(opts, session.Agent, session.Backend, "background dispatch", nil, dispatchOutput.String())
		return "", errors.New("could not parse background session id from `claude --bg` dispatch output")
	}
	return match[1], nil
}

// noteBackgroundDispatched records the new background id and announces that the
// session is waiting for its remote-control URL.
func noteBackgroundDispatched(opts RunnerOptions, session *RuntimeSession, task tasklifecycle.Task, logFile io.Writer, backgroundID string, resuming bool) {
	// A resume that actually forked (e.g. the prior session was somehow
	// still running instead of stopped) comes back as a *different*
	// background id with a "started a copy"/"already running" note instead
	// of a "woke session ... with its saved options" one — Core's own
	// 1-1-1 invariant (_docs/AGENT_SESSION_REUSE.md) just silently broke.
	// This case is not handled beyond logging it: reconciling two live
	// identities for the same (project, agent) is out of scope until the
	// git-flow/worktree question for N>1 agents is settled.
	if resuming && session.BackgroundID != "" && backgroundID != session.BackgroundID {
		appendSessionLogLine(logFile, "[core] WARNING: resume of %s came back as a different background id %s — the prior session was not actually stopped, or Claude forked a copy anyway. Two sessions may now exist for this (project, agent); this is not reconciled automatically.\n", session.BackgroundID, backgroundID)
	}
	session.BackgroundID = backgroundID
	session.StartedAt = time.Now().Format(time.RFC3339)
	session.Status = "starting"
	session.ExecutionStatus = "waiting_for_visible_session"
	session.LastEvent = "waiting_for_visible_session"
	session.VisibilityMode = firstNonEmpty(session.VisibilityMode, string(execution.VisibilityAppVisible))
	session.Capabilities = ProviderCapabilityFlags(session.Agent, session.Backend)
	recordProviderStart(opts, *session, task, "Background remote-control agent dispatched; waiting for visible session", map[string]any{
		"claim_id":        session.ClaimID,
		"background_id":   backgroundID,
		"visibility_mode": session.VisibilityMode,
		"log_path":        session.LogPath,
		"handshake":       "waiting_for_visible_session",
	})
	appendSessionLogLine(logFile, "[core] background session id=%s\n", backgroundID)
	appendSessionLogLine(logFile, "[core] provider visible-session wait started (remote-control URL registration)\n")
}

func IsTerminalBackgroundState(status BackgroundAgentStatus) bool {
	switch strings.ToLower(status.State) {
	case "done", "stopped", "error", "failed":
		return true
	}
	return false
}

func QueryBackgroundAgentStatus(claudeBinary string, backgroundID string) (BackgroundAgentStatus, bool, error) {
	out, err := providerCommandOutput(10*time.Second, claudeBinary, "agents", "--json")
	if err != nil {
		return BackgroundAgentStatus{}, false, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	var sessions []BackgroundAgentStatus
	if err := json.Unmarshal(out, &sessions); err != nil {
		return BackgroundAgentStatus{}, false, err
	}
	for _, entry := range sessions {
		if entry.ID == backgroundID {
			return entry, true, nil
		}
	}
	return BackgroundAgentStatus{}, false, nil
}

func ExtractRemoteControlURL(claudeBinary string, backgroundID string) (string, error) {
	out, err := providerCommandOutput(10*time.Second, claudeBinary, "logs", backgroundID)
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return ParseRemoteControlURL(string(out)), nil
}

func FetchBackgroundSessionLogs(claudeBinary string, backgroundID string) (string, error) {
	if claudeBinary == "" || backgroundID == "" {
		return "", nil
	}
	out, err := providerCommandOutput(10*time.Second, claudeBinary, "logs", backgroundID)
	if err != nil {
		return string(out), fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func StopBackgroundSession(claudeBinary string, backgroundID string) error {
	return exec.Command(claudeBinary, "stop", backgroundID).Run()
}
