package execution

import (
	"fmt"
	"strings"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

func (hub *sessionHub) OrphanByClaimID(claimID string) (OrphanedTask, bool) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	claimID = strings.TrimSpace(claimID)
	if claimID == "" {
		return OrphanedTask{}, false
	}
	for _, orphan := range hub.orphans {
		if orphan.ClaimID == claimID {
			return orphan, true
		}
	}
	return OrphanedTask{}, false
}

func (hub *sessionHub) ClearOrphanForSession(session RuntimeSession) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	hub.removeOrphanForSessionLocked(session)
	if session.TaskPath != "" || session.TaskID != "" || session.TaskRef != "" {
		hub.removeOrphanForTaskLocked(tasklifecycle.Task{
			RelativePath: session.TaskPath,
			ID:           session.TaskID,
			Ref:          session.TaskRef,
		})
	}
}

func (hub *sessionHub) UpsertOrphan(orphan OrphanedTask) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	key := orphan.TaskPath
	if key == "" {
		key = orphan.TaskID
	}
	if key == "" {
		return
	}
	if task, ok := hub.taskForOrphanLocked(orphan); ok && !hub.taskIsCurrentOrphanLocked(task) && !leftoverOrphanUnresolved(orphan) {
		delete(hub.orphans, key)
		return
	}
	if existing, ok := hub.orphans[key]; ok {
		orphan = mergeOrphanIdentity(existing, orphan)
	}
	hub.orphans[key] = orphan
}

func (hub *sessionHub) CurrentOrphanForTask(task tasklifecycle.Task) (OrphanedTask, bool) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	orphan, ok := hub.orphanForTaskLocked(task)
	if !ok || !hub.taskIsCurrentOrphanLocked(task) {
		return OrphanedTask{}, false
	}
	return orphan, true
}

func (hub *sessionHub) ActiveOrphanConflict(assignee string, session RuntimeSession) (RuntimeSession, bool) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	orphan, ok := hub.activeOrphanConflictLocked(assignee, session)
	if !ok {
		return RuntimeSession{}, false
	}
	return orphanRuntimeSession(orphan), true
}

func (hub *sessionHub) activeOrphanConflictLocked(assignee string, session RuntimeSession) (OrphanedTask, bool) {
	if assignee == "" || assignee == "unassigned" {
		return OrphanedTask{}, false
	}
	for _, orphan := range hub.orphans {
		if orphan.Assignee != assignee {
			continue
		}
		if sameTaskIdentity(session.TaskPath, orphan.TaskPath, session.TaskID, orphan.TaskID, session.TaskRef, orphan.TaskRef) {
			continue
		}
		task, ok := hub.taskForOrphanLocked(orphan)
		if !ok || !hub.taskIsCurrentOrphanLocked(task) {
			continue
		}
		return orphan, true
	}
	return OrphanedTask{}, false
}

func (hub *sessionHub) taskIsCurrentOrphanLocked(task tasklifecycle.Task) bool {
	if task.Status != "doing" {
		return false
	}
	return !hub.hasActiveSessionForTaskLocked(task)
}

func leftoverOrphanUnresolved(orphan OrphanedTask) bool {
	session := RuntimeSession{Status: orphan.ExecutionState, ExecutionStatus: orphan.ExecutionState}
	if session.IsActive() {
		return true
	}
	switch orphan.ExecutionState {
	case "dead", "orphaned", "unknown":
		return true
	default:
		return false
	}
}

func (hub *sessionHub) orphanIsVisibleLocked(orphan OrphanedTask) bool {
	task, ok := hub.taskForOrphanLocked(orphan)
	if ok && hub.taskIsCurrentOrphanLocked(task) {
		return true
	}
	return leftoverOrphanUnresolved(orphan)
}

func (hub *sessionHub) removeOrphanForTaskLocked(task tasklifecycle.Task) {
	for _, key := range orphanTaskKeys(task) {
		delete(hub.orphans, key)
	}
	for key, orphan := range hub.orphans {
		if sameTaskIdentity(task.RelativePath, orphan.TaskPath, task.ID, orphan.TaskID, task.Ref, orphan.TaskRef) {
			delete(hub.orphans, key)
		}
	}
}

func (hub *sessionHub) removeOrphanForSessionLocked(session RuntimeSession) {
	for _, key := range orphanSessionKeys(session) {
		delete(hub.orphans, key)
	}
	for key, orphan := range hub.orphans {
		if sameTaskIdentity(session.TaskPath, orphan.TaskPath, session.TaskID, orphan.TaskID, session.TaskRef, orphan.TaskRef) {
			delete(hub.orphans, key)
		}
	}
}

func (hub *sessionHub) taskForOrphanLocked(orphan OrphanedTask) (tasklifecycle.Task, bool) {
	for _, task := range hub.tasks() {
		if sameTaskIdentity(task.RelativePath, orphan.TaskPath, task.ID, orphan.TaskID, task.Ref, orphan.TaskRef) {
			return task, true
		}
	}
	return tasklifecycle.Task{}, false
}

func (hub *sessionHub) orphanForTaskLocked(task tasklifecycle.Task) (OrphanedTask, bool) {
	for _, orphan := range hub.orphans {
		if sameTaskIdentity(task.RelativePath, orphan.TaskPath, task.ID, orphan.TaskID, task.Ref, orphan.TaskRef) {
			return orphan, true
		}
	}
	return OrphanedTask{}, false
}

func orphanTaskKeys(task tasklifecycle.Task) []string {
	return compactStrings(task.RelativePath, task.Path, task.ID, task.Ref)
}

func orphanSessionKeys(session RuntimeSession) []string {
	return compactStrings(session.TaskPath, session.TaskID, session.TaskRef)
}

func orphanRuntimeSession(orphan OrphanedTask) RuntimeSession {
	return RuntimeSession{
		ClaimID:        firstNonEmpty(orphan.ClaimID, "orphan:"+firstNonEmpty(orphan.TaskRef, orphan.TaskID, orphan.TaskPath)),
		TaskRef:        orphan.TaskRef,
		TaskID:         orphan.TaskID,
		TaskPath:       orphan.TaskPath,
		ProjectID:      orphan.ProjectID,
		Repository:     orphan.Repository,
		Agent:          orphan.Assignee,
		Backend:        orphan.Backend,
		VisibilityMode: orphan.VisibilityMode,
		ProcessID:      orphan.ProcessID,
		CodexSessionDetails: CodexSessionDetails{
			CodexThreadID: orphan.ThreadID,
			CodexTurnID:   orphan.TurnID,
		},
		CursorSessionDetails: CursorSessionDetails{
			CursorChatID: orphan.SessionID,
		},
		LogPath:         orphan.LogPath,
		LastEvent:       orphan.LastEvent,
		LastSeenAt:      orphan.LastActivityAt,
		ClaimedAt:       orphan.DetectedAt,
		Status:          "orphaned",
		ExecutionStatus: firstNonEmpty(orphan.ExecutionState, "orphaned"),
		ErrorMessage:    orphan.Reason,
	}
}

func mergeOrphanIdentity(existing OrphanedTask, next OrphanedTask) OrphanedTask {
	next.ClaimID = firstNonEmpty(next.ClaimID, existing.ClaimID)
	next.ExecutionState = firstNonEmpty(next.ExecutionState, existing.ExecutionState)
	next.Provider = firstNonEmpty(next.Provider, existing.Provider)
	next.Backend = firstNonEmpty(next.Backend, existing.Backend)
	next.VisibilityMode = firstNonEmpty(next.VisibilityMode, existing.VisibilityMode)
	if next.ProcessID == 0 {
		next.ProcessID = existing.ProcessID
	}
	next.ThreadID = firstNonEmpty(next.ThreadID, existing.ThreadID)
	next.SessionID = firstNonEmpty(next.SessionID, existing.SessionID)
	next.TurnID = firstNonEmpty(next.TurnID, existing.TurnID)
	next.LogPath = firstNonEmpty(next.LogPath, existing.LogPath)
	next.LastEvent = firstNonEmpty(next.LastEvent, existing.LastEvent)
	next.LastActivityAt = firstNonEmpty(next.LastActivityAt, existing.LastActivityAt)
	if next.Capabilities.Provider == "" {
		next.Capabilities = existing.Capabilities
	}
	if next.ProviderError == nil {
		next.ProviderError = existing.ProviderError
	}
	if existing.ExecutionState != "" && next.ExecutionState == existing.ExecutionState {
		next.Reason = firstNonEmpty(existing.Reason, next.Reason)
		next.BlockingReason = firstNonEmpty(existing.BlockingReason, next.BlockingReason)
	}
	return next
}

// orphanForTaskSession builds an OrphanedTask record from a task/session
// pair that restart recovery or startup-orphan detection has classified as
// unresolved.
func orphanForTaskSession(task tasklifecycle.Task, session RuntimeSession, state string, reason string) OrphanedTask {
	lastActivityAt := firstNonEmpty(session.LastSeenAt, session.LastEventAt, session.LastOutputAt, session.ExitedAt, session.StartedAt, session.ClaimedAt)
	detectedAt := firstNonEmpty(time.Now().Format(time.RFC3339), lastActivityAt)
	if session.ClaimedAt != "" && session.ClaimID == "" {
		detectedAt = session.ClaimedAt
	}
	provider := firstNonEmpty(session.Agent, task.Assignee)
	orphan := OrphanedTask{
		TaskRef:        firstNonEmpty(session.TaskRef, task.Ref),
		TaskID:         firstNonEmpty(session.TaskID, task.ID),
		TaskPath:       firstNonEmpty(session.TaskPath, task.RelativePath),
		ProjectID:      firstNonEmpty(session.ProjectID, task.ProjectID),
		Repository:     firstNonEmpty(session.Repository, FirstRepository(task)),
		Assignee:       provider,
		ClaimID:        session.ClaimID,
		ExecutionState: state,
		Provider:       provider,
		Backend:        session.Backend,
		VisibilityMode: VisibilityModeForSession(session),
		ProcessID:      session.ProcessID,
		ThreadID:       session.ProviderThreadID(),
		SessionID:      session.ProviderSessionID(),
		TurnID:         session.CodexTurnID,
		LogPath:        session.LogPath,
		LastEvent:      session.LastEvent,
		LastActivityAt: lastActivityAt,
		DetectedAt:     detectedAt,
		Reason:         reason,
		Capabilities:   session.Capabilities,
	}
	if orphan.Capabilities.Provider == "" {
		orphan.Capabilities = ProviderCapabilityFlags(provider, session.Backend)
	}
	if orphan.VisibilityMode == "" {
		orphan.VisibilityMode = "unknown"
	}
	orphan.BlockingReason = orphanBlockingReason(orphan, state)
	return orphan
}

func orphanBlockingReason(orphan OrphanedTask, state string) string {
	task := firstNonEmpty(orphan.TaskRef, orphan.TaskID, orphan.TaskPath, "unknown task")
	agent := firstNonEmpty(orphan.Assignee, orphan.Provider, "assigned agent")
	reason := firstNonEmpty(orphan.Reason, "runtime session is not active")
	return fmt.Sprintf("Unresolved %s execution for %s blocks later %s launches until the task leaves doing or is reclaimed: %s", state, task, agent, reason)
}

// withOrphanDefaults fills the display fields an orphan row may lack.
func withOrphanDefaults(orphan OrphanedTask) OrphanedTask {
	orphan.ExecutionState = firstNonEmpty(orphan.ExecutionState, "orphaned")
	orphan.VisibilityMode = firstNonEmpty(orphan.VisibilityMode, "unknown")
	if orphan.Capabilities.Provider == "" {
		orphan.Capabilities = ProviderCapabilityFlags(firstNonEmpty(orphan.Provider, orphan.Assignee), orphan.Backend)
	}
	if orphan.BlockingReason == "" {
		orphan.BlockingReason = orphanBlockingReason(orphan, orphan.ExecutionState)
	}
	return orphan
}
