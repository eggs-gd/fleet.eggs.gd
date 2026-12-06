package execution

import (
	"strings"
)

// ApplySessionReuse links a new session to the most recent prior session for the task.
func (s *Service) ApplySessionReuse(session *RuntimeSession, task Task) {
	if s == nil {
		return
	}
	ApplySessionReuseAt(s.cfg.RuntimeRoot, session, task, s.emitTaskEvent)
}

func (s *Service) applySessionReuse(session *RuntimeSession, task Task) {
	s.ApplySessionReuse(session, task)
	s.applyAgentProjectSessionReuse(session, task)
}

// applyAgentProjectSessionReuse is the 1-1-1 fallback (see
// ApplyAgentProjectSessionReuse) used when this task has no same-task prior
// session to resume.
func (s *Service) applyAgentProjectSessionReuse(session *RuntimeSession, task Task) {
	if s == nil {
		return
	}
	ApplyAgentProjectSessionReuse(s.cfg.RuntimeRoot, session, task, s.emitTaskEvent)
}

// ApplySessionReuseAt implements relaunch reuse without requiring a Service.
func ApplySessionReuseAt(root string, session *RuntimeSession, task Task, emit func(eventType string, task Task, message string, details map[string]any)) {
	if session == nil {
		return
	}
	previous, ok := previousSessionForTask(root, task)
	if !ok {
		return
	}

	session.SupersedesClaimID = previous.ClaimID
	capability := ProviderSessionReuseCapability(session.Backend)
	session.ReuseCapability = string(capability.Level)
	session.ResumeOutcome = "not_attempted"

	if capability.CanAttempt {
		switch session.Backend {
		case BackendCodexAppServer:
			if strings.TrimSpace(previous.CodexThreadID) != "" {
				session.CodexThreadID = previous.CodexThreadID
				session.ResumeAttempted = true
				session.ResumeOutcome = "attempting"
			}
		case BackendCursorVisible:
			if strings.TrimSpace(previous.CursorChatID) != "" {
				session.CursorChatID = previous.CursorChatID
				session.ResumeAttempted = true
				session.ResumeOutcome = "attempting"
			}
		case BackendGeminiHeadless:
			if strings.TrimSpace(previous.GeminiConversationID) != "" {
				session.GeminiProjectID = previous.GeminiProjectID
				session.GeminiConversationID = previous.GeminiConversationID
				session.ResumeAttempted = true
				session.ResumeOutcome = "attempting"
			}
		}
	}

	previous.SupersededByClaimID = session.ClaimID
	_ = persistRuntimeSession(root, previous)

	if emit != nil {
		emit("session_superseded", task, "New runtime session supersedes prior session for this task", map[string]any{
			"claim_id":            session.ClaimID,
			"supersedes_claim_id": previous.ClaimID,
			"backend":             session.Backend,
			"reuse_capability":    string(capability.Level),
			"can_attempt":         capability.CanAttempt,
			"resume_attempted":    session.ResumeAttempted,
		})
	}
}

// ApplyAgentProjectSessionReuse implements the 1-1-1 session model
// (_docs/AGENT_SESSION_REUSE.md): Core keeps at most one live-or-stopped
// session per agent per project. When this task is not a same-task relaunch
// (ApplySessionReuseAt above found nothing to resume), look for the most
// recent session this agent ran anywhere else in the same project and carry
// its resumable identity forward, so a new task continues that session
// instead of always starting fresh.
//
// This intentionally does not touch SupersedesClaimID/SupersededByClaimID:
// those describe one task's own session history for dashboard grouping: a
// cross-task reuse here is a different thing and must not be mixed into it.
//
// Scope: exactly one persistent session per (project, agent). Do not extend
// this to pick among multiple candidate sessions, and do not add a "start a
// second parallel session for this agent" path here — running more than one
// agent session per project needs git-flow/worktree coordination rules Core
// does not define yet (branch or worktree isolation between concurrent
// sessions in the same repository). That is future work, not a parameter to
// flip on this function.
func ApplyAgentProjectSessionReuse(root string, session *RuntimeSession, task Task, emit func(eventType string, task Task, message string, details map[string]any)) {
	if session == nil {
		return
	}
	if strings.TrimSpace(session.SessionID) != "" || strings.TrimSpace(session.CodexThreadID) != "" || strings.TrimSpace(session.CursorChatID) != "" || strings.TrimSpace(session.GeminiConversationID) != "" {
		return // ApplySessionReuseAt already resolved a same-task session.
	}
	previous, ok := previousSessionForAgentProject(root, session.ProjectID, session.Agent)
	if !ok {
		return
	}
	capability := ProviderSessionReuseCapability(session.Backend)
	if !capability.CanAttempt {
		return
	}
	switch session.Backend {
	case BackendBackgroundRemote:
		if strings.TrimSpace(previous.SessionID) == "" {
			return
		}
		session.SessionID = previous.SessionID
		session.BackgroundID = previous.BackgroundID
	case BackendCodexAppServer:
		if strings.TrimSpace(previous.CodexThreadID) == "" {
			return
		}
		session.CodexThreadID = previous.CodexThreadID
	case BackendCursorVisible:
		if strings.TrimSpace(previous.CursorChatID) == "" {
			return
		}
		session.CursorChatID = previous.CursorChatID
	case BackendGeminiHeadless:
		if strings.TrimSpace(previous.GeminiConversationID) == "" {
			return
		}
		session.GeminiProjectID = previous.GeminiProjectID
		session.GeminiConversationID = previous.GeminiConversationID
	default:
		return
	}
	session.ReuseCapability = string(capability.Level)
	session.ResumeAttempted = true
	session.ResumeOutcome = "attempting"
	if emit != nil {
		emit("agent_project_session_reused", task, "Reusing this project's existing agent session for a new task", map[string]any{
			"claim_id":          session.ClaimID,
			"reused_from_claim": previous.ClaimID,
			"backend":           session.Backend,
			"agent":             session.Agent,
			"project_id":        session.ProjectID,
		})
	}
}
