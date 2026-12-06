package providers

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	execution "github.com/eggs-gd/fleet.eggs.gd/internal/executionapi"
	"github.com/eggs-gd/fleet.eggs.gd/internal/runtimedb"
	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

const methodTurnStart = "turn/start"

const methodTurnInterrupt = "turn/interrupt"

func RunCodexAppServerSession(ctx context.Context, session RuntimeSession, task tasklifecycle.Task, opts RunnerOptions) {
	logFile, err := runtimedb.OpenLog(opts.RuntimeRoot, session.LogPath, true)
	if err != nil {
		failLaunch(opts, session, task, err)
		return
	}
	defer logFile.Close() //nolint:errcheck // the session log; a failed close has nowhere to be reported
	if len(session.Command) == 0 {
		failLaunch(opts, session, task, errors.New("launch command is empty"))
		return
	}

	idleTimeout := opts.SessionTimeout
	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(sessionCtx, session.Command[0], session.Command[1:]...)
	cmd.Dir = session.WorkingDir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		failLaunch(opts, session, task, err)
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		failLaunch(opts, session, task, err)
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		failLaunch(opts, session, task, err)
		return
	}
	_, _ = fmt.Fprintf(logFile, "[core] starting codex app-server agent=%s binary=%s cwd=%s idle_timeout=%s command=%q\n\n", session.Agent, session.Command[0], session.WorkingDir, idleTimeout, session.Command)
	if err := cmd.Start(); err != nil {
		failLaunch(opts, session, task, err)
		return
	}

	session.ProcessID = cmd.Process.Pid
	session.StartedAt = time.Now().Format(time.RFC3339)
	session.Status = "starting"
	session.ExecutionStatus = "waiting_for_visible_session"
	session.LastEvent = "waiting_for_visible_session"
	session.VisibilityMode = firstNonEmpty(session.VisibilityMode, string(execution.VisibilityFleetVisible))
	session.Capabilities = ProviderCapabilityFlags(session.Agent, session.Backend)
	upsertSession(opts, session)
	_, _ = fmt.Fprintf(logFile, "[core] provider visible-session wait started (codex thread/start handshake)\n")
	recordProviderStart(opts, session, task, "Codex app-server process started; waiting for visible session", map[string]any{
		"claim_id":        session.ClaimID,
		"process_id":      session.ProcessID,
		"backend":         BackendCodexAppServer,
		"visibility_mode": session.VisibilityMode,
		"log_path":        session.LogPath,
		"handshake":       "waiting_for_visible_session",
	})

	messages := make(chan CodexRPCMessage, 64)
	readDone := make(chan error, 1)
	go readCodexStdout(stdout, logFile, messages, readDone)
	go copyCodexStderr(stderr, logFile)

	client := NewCodexClient(stdin, logFile)
	controls := make(chan SessionControlRequest, 8)
	if opts.Callbacks.RegisterSessionControl != nil {
		opts.Callbacks.RegisterSessionControl(session.ClaimID, controls)
		defer opts.Callbacks.UnregisterSessionControl(session.ClaimID)
	}
	if err := (&codexTurn{ctx: sessionCtx, cancel: cancel, client: client, messages: messages, controls: controls, session: &session, task: task, idleTimeout: idleTimeout, opts: opts}).drive(); err != nil {
		if session.CodexThreadID != "" && session.CodexTurnID != "" {
			_, _ = client.request(methodTurnInterrupt, map[string]any{
				"threadId": session.CodexThreadID,
				"turnId":   session.CodexTurnID,
			})
		}
		cancel()
		_ = cmd.Wait()
		if session.ExecutionStatus != "operator_attention" && session.ExecutionStatus != "cancelled" {
			session.ProviderError = classifyProviderError(opts, session.Agent, session.Backend, "codex app-server", err, readSessionLog(opts.RuntimeRoot, session.LogPath))
			if session.ProviderError != nil {
				session.ExecutionStatus = "provider_error"
			}
		}
		finishCodexAppServerSession(opts, session, task, "failed", err.Error())
		return
	}

	_ = stdin.Close()
	waitDone := make(chan struct{})
	go func() {
		_ = cmd.Wait() // the exit status was already read from the app-server's messages
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-time.After(5 * time.Second):
		cancel()
		<-waitDone
	}
	finishCodexAppServerSession(opts, session, task, "exited", "")
}

func HandleCodexSessionControl(client *CodexClient, session *RuntimeSession, control SessionControlRequest) error {
	switch control.Action {
	case "interrupt":
		if session.CodexThreadID == "" || session.CodexTurnID == "" {
			return errors.New("codex interrupt requires a known thread id and turn id")
		}
		_, err := client.request(methodTurnInterrupt, map[string]any{"threadId": session.CodexThreadID, "turnId": session.CodexTurnID})
		session.LastEvent = "operator_interrupt"
		session.ExecutionStatus = "running"
		session.BlockingReason = ""
		return err
	case "cancel":
		if session.CodexThreadID != "" && session.CodexTurnID != "" {
			_, _ = client.request(methodTurnInterrupt, map[string]any{"threadId": session.CodexThreadID, "turnId": session.CodexTurnID})
		}
		session.LastEvent = "operator_cancel"
		session.ExecutionStatus = "cancelled"
		session.BlockingReason = ""
		return nil
	case "input", "continue", "resume":
		if session.CodexThreadID == "" {
			return errors.New("codex input requires a known thread id")
		}
		input := strings.TrimSpace(control.Input)
		if input == "" {
			return errors.New("codex input/continue requires non-empty input")
		}
		id, err := client.request(methodTurnStart, codexTurnStartParams(session.CodexThreadID, input))
		if err != nil {
			return err
		}
		session.CodexTurnID = ""
		session.LastEvent = fmt.Sprintf("operator_%s:%d", control.Action, id)
		session.ExecutionStatus = "running"
		session.BlockingReason = ""
		return nil
	default:
		return fmt.Errorf("unsupported session control action %q", control.Action)
	}
}

func finishCodexAppServerSession(opts RunnerOptions, session RuntimeSession, task tasklifecycle.Task, status string, errorMessage string) {
	session.Status = status
	if session.ExecutionStatus == "" {
		session.ExecutionStatus = tasklifecycle.ExecutionStatusFor(status, errorMessage)
	}
	if status == "failed" && session.ProviderError == nil {
		session.ProviderError = classifyProviderError(opts, session.Agent, session.Backend, "codex app-server", errors.New(errorMessage), readSessionLog(opts.RuntimeRoot, session.LogPath))
		if session.ProviderError != nil {
			session.ExecutionStatus = "provider_error"
		}
	}
	session.ErrorMessage = errorMessage
	session.ExitedAt = time.Now().Format(time.RFC3339)
	session.LastEvent = firstNonEmpty(session.LastEvent, "app_server_ended")
	logText := readSessionLog(opts.RuntimeRoot, session.LogPath)
	refreshSessionToolUsageFromText(&session, logText)
	if session.Result == nil {
		adoptWorkerResult(&session, tasklifecycle.ParseWorkerResult(logText))
	}
	if status != "failed" {
		settleReportedResult(&session)
	}
	_ = runtimedb.AppendLog(opts.RuntimeRoot, session.LogPath, fmt.Sprintf("\n[core] codex app-server session ended status=%s %s\n", status, errorMessage))
	completeProviderSession(opts, session, task, firstNonEmpty(errorMessage, "Codex app-server session ended"), map[string]any{
		"claim_id":        session.ClaimID,
		"codex_thread_id": session.CodexThreadID,
		"codex_turn_id":   session.CodexTurnID,
		"status":          status,
		"exited_at":       session.ExitedAt,
		"log_path":        session.LogPath,
	})
}
