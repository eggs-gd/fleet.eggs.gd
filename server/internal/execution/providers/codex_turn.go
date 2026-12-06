package providers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

// codexTurn is one Codex turn being driven over the app-server JSON-RPC.
type codexTurn struct {
	ctx         context.Context
	cancel      context.CancelFunc
	client      *CodexClient
	messages    <-chan CodexRPCMessage
	controls    <-chan SessionControlRequest
	session     *RuntimeSession
	task        tasklifecycle.Task
	idleTimeout time.Duration
	opts        RunnerOptions
}

// drive initializes the app-server, starts or resumes the thread, sends the
// task prompt and follows the turn until it completes.
func (t *codexTurn) drive() error {
	id, err := t.client.request("initialize", codexInitializeParams())
	if err != nil {
		return err
	}
	if _, err := t.waitForResponse(id); err != nil {
		return err
	}
	if err := t.client.notify("initialized", nil); err != nil {
		return err
	}
	threadID, err := t.startOrResumeThread()
	if err != nil {
		return err
	}
	t.session.Status = "running"
	t.session.ExecutionStatus = "running"
	t.session.LastEvent = firstNonEmpty(t.session.LastEvent, "thread_ready")
	upsertSession(t.opts, *t.session)
	id, err = t.client.request(methodTurnStart, codexTurnStartParams(threadID, t.task.LaunchEvaluation.Prompt))
	if err != nil {
		return err
	}
	response, err := t.waitForResponse(id)
	if err != nil {
		return err
	}
	if turnID := CodexTurnID(response.Result); turnID != "" {
		t.session.CodexTurnID = turnID
		t.session.LastEvent = methodTurnStart
		upsertSession(t.opts, *t.session)
	}
	return t.awaitCompletion()
}

// noteIdle flags the session for operator attention, notifying once per quiet spell.
func (t *codexTurn) noteIdle(reason string, notified *bool) {
	t.session.ExecutionStatus = "operator_attention"
	t.session.LastEvent = "idle_operator_attention"
	t.session.BlockingReason = reason
	upsertSession(t.opts, *t.session)
	if !*notified {
		markOperatorAttention(t.opts, *t.session, t.task, reason)
		*notified = true
	}
}

// refuseServerRequest answers a request the app-server sent us; the launcher
// services none, so the session waits for the operator.
func (t *codexTurn) refuseServerRequest(msg CodexRPCMessage) bool {
	if msg.Method == "" || len(msg.ID) == 0 {
		return false
	}
	_ = t.client.respondError(msg.ID, -32601, "Fleet launcher does not service Codex server-initiated requests")
	t.session.LastEvent = "server_request:" + msg.Method
	t.session.ExecutionStatus = "waiting_input"
	upsertSession(t.opts, *t.session)
	return true
}

// awaitCompletion follows the turn until turn/completed, the operator cancels,
// or the context ends.
func (t *codexTurn) awaitCompletion() error {
	timer := time.NewTimer(t.idleTimeout)
	defer timer.Stop()
	notified := false
	for {
		select {
		case <-t.ctx.Done():
			return t.ctx.Err()
		case <-timer.C:
			t.noteIdle(fmt.Sprintf("No Codex JSON-RPC activity observed for %s. Session was not interrupted; use continue, interrupt, or cancel.", t.idleTimeout), &notified)
			resetTimer(timer, t.idleTimeout)
		case control := <-t.controls:
			reset, err := t.handleControl(control)
			if err != nil {
				return err
			}
			if reset {
				notified = false
				resetTimer(timer, t.idleTimeout)
			}
		case msg, ok := <-t.messages:
			if !ok {
				return errors.New("codex app-server stdout closed before turn/completed")
			}
			notified = false
			resetTimer(timer, t.idleTimeout)
			if t.refuseServerRequest(msg) {
				continue
			}
			if updateCodexSessionFromMessage(t.session, msg, t.opts) && msg.Method == "turn/completed" {
				return t.completion(msg)
			}
		}
	}
}

// handleControl runs one operator control. reset says the idle timer should
// restart; a non-nil error ends the turn (cancel).
func (t *codexTurn) handleControl(control SessionControlRequest) (bool, error) {
	if err := HandleCodexSessionControl(t.client, t.session, control); err != nil {
		control.Done <- err
		return false, nil //nolint:nilerr // the control error goes back to the caller on control.Done
	}
	upsertSession(t.opts, *t.session)
	control.Done <- nil
	if control.Action != "cancel" {
		return true, nil
	}
	t.session.ExecutionStatus = "cancelled"
	upsertSession(t.opts, *t.session)
	t.cancel()
	return false, context.Canceled
}

func (t *codexTurn) completion(msg CodexRPCMessage) error {
	status := codexTurnStatus(msg.Params)
	if status == "" || status == "completed" {
		t.session.ExecutionStatus = "succeeded"
		return nil
	}
	if status == "interrupted" {
		t.session.ExecutionStatus = "cancelled"
	}
	return fmt.Errorf("codex turn completed with status %q", status)
}

func (t *codexTurn) waitForResponse(id int) (CodexRPCMessage, error) {
	timer := time.NewTimer(t.idleTimeout)
	defer timer.Stop()
	notified := false
	for {
		select {
		case <-t.ctx.Done():
			return CodexRPCMessage{}, t.ctx.Err()
		case <-timer.C:
			t.noteIdle(fmt.Sprintf("No Codex JSON-RPC response observed for %s. Session was not interrupted; operator attention may be required.", t.idleTimeout), &notified)
			resetTimer(timer, t.idleTimeout)
		case msg, ok := <-t.messages:
			if !ok {
				return CodexRPCMessage{}, errors.New("codex app-server stdout closed before response")
			}
			notified = false
			resetTimer(timer, t.idleTimeout)
			if t.refuseServerRequest(msg) {
				continue
			}
			if codexMessageID(msg) == id {
				if msg.Error != nil {
					return CodexRPCMessage{}, errors.New(msg.Error.Message)
				}
				return msg, nil
			}
			updateCodexSessionFromMessage(t.session, msg, t.opts)
		}
	}
}

// startOrResumeThread resumes the session's thread when it has one, and starts
// a new thread when there is none or the resume fails.
func (t *codexTurn) startOrResumeThread() (string, error) {
	if strings.TrimSpace(t.session.CodexThreadID) != "" {
		if threadID, ok := t.tryResumeThread(); ok {
			return threadID, t.nameThread(threadID)
		}
		t.session.ResumeOutcome = "fallback_new"
		t.session.CodexThreadID = ""
		upsertSession(t.opts, *t.session)
	}

	id, err := t.client.request("thread/start", codexThreadStartParams(*t.session))
	if err != nil {
		return "", err
	}
	response, err := t.waitForResponse(id)
	if err != nil {
		return "", err
	}
	threadID := CodexThreadID(response.Result)
	if threadID == "" {
		return "", errors.New("codex app-server thread/start response did not include thread.id")
	}
	t.session.CodexThreadID = threadID
	t.session.LastEvent = "thread/start"
	upsertSession(t.opts, *t.session)
	return threadID, t.nameThread(threadID)
}

func (t *codexTurn) tryResumeThread() (string, bool) {
	id, err := t.client.request("thread/resume", codexThreadResumeParams(*t.session))
	if err != nil {
		return "", false
	}
	response, err := t.waitForResponse(id)
	if err != nil {
		return "", false
	}
	threadID := CodexThreadID(response.Result)
	if threadID == "" {
		return "", false
	}
	t.session.CodexThreadID = threadID
	t.session.ResumeOutcome = "resumed"
	t.session.LastEvent = "thread/resume"
	upsertSession(t.opts, *t.session)
	return threadID, true
}

func (t *codexTurn) nameThread(threadID string) error {
	title := strings.TrimSpace(firstNonEmpty(t.session.CodexThreadTitle, CodexRemoteThreadTitle(t.task.Ref, t.task.Title, t.task.ID)))
	if title == "" {
		return nil
	}
	t.session.CodexThreadTitle = title
	id, err := t.client.request("thread/name/set", codexThreadSetNameParams(threadID, title))
	if err != nil {
		return err
	}
	if _, err := t.waitForResponse(id); err != nil {
		return fmt.Errorf("codex thread/name/set failed: %w", err)
	}
	t.session.LastEvent = "thread/name/set"
	upsertSession(t.opts, *t.session)
	return nil
}
