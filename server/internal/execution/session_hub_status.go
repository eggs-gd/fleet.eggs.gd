package execution

import (
	"sort"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

// status snapshots the active session strip, session history groups, and
// current orphans, mirroring corechain.Store.Snapshot's equivalent fields.
func (hub *sessionHub) status() Status {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	sessions := make([]RuntimeSession, 0, len(hub.sessions))
	for _, session := range hub.sessions {
		if !session.IsActive() {
			continue
		}
		if session.VisibilityMode == "" {
			session.VisibilityMode = VisibilityModeForSession(session)
		}
		sessions = append(sessions, session)
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].ClaimedAt < sessions[j].ClaimedAt
	})

	orphans := make([]OrphanedTask, 0, len(hub.orphans))
	for _, orphan := range hub.orphans {
		if !hub.orphanIsVisibleLocked(orphan) {
			continue
		}
		orphans = append(orphans, withOrphanDefaults(orphan))
	}
	sort.Slice(orphans, func(i, j int) bool {
		return orphans[i].TaskRef < orphans[j].TaskRef
	})

	return Status{
		RuntimeSessions: sessions,
		SessionGroups:   hub.buildSessionGroupsLocked(),
		OrphanedTasks:   orphans,
	}
}

// buildSessionGroupsLocked groups every known runtime session (live plus
// persisted history in the runtime sqlite database) by task ref/id/path.
// Must be called with hub.mu held (read or write).
func (hub *sessionHub) buildSessionGroupsLocked() []SessionGroup {
	all := map[string]RuntimeSession{}
	if records, err := loadRuntimeSessionRecords(hub.root); err == nil {
		for _, record := range records {
			all[record.ClaimID] = record
		}
	}
	for claimID, session := range hub.sessions {
		if session.VisibilityMode == "" {
			session.VisibilityMode = VisibilityModeForSession(session)
		}
		all[claimID] = session
	}
	if len(all) == 0 {
		return []SessionGroup{}
	}

	groups := map[string]*SessionGroup{}
	order := []string{}
	for _, session := range all {
		key := firstNonEmpty(session.TaskPath, session.TaskID, session.TaskRef)
		if key == "" {
			continue
		}
		group, ok := groups[key]
		if !ok {
			group = &SessionGroup{}
			groups[key] = group
			order = append(order, key)
		}
		group.TaskRef = firstNonEmpty(group.TaskRef, session.TaskRef)
		group.TaskID = firstNonEmpty(group.TaskID, session.TaskID)
		group.TaskPath = firstNonEmpty(group.TaskPath, session.TaskPath)
		group.Sessions = append(group.Sessions, sessionSummary(session))
	}

	sort.Strings(order)
	result := make([]SessionGroup, 0, len(groups))
	for _, key := range order {
		group := groups[key]
		sort.Slice(group.Sessions, func(i, j int) bool {
			return group.Sessions[i].ClaimedAt < group.Sessions[j].ClaimedAt
		})
		assignSessionRoles(group.Sessions)
		result = append(result, *group)
	}
	return result
}

func sessionSummary(session RuntimeSession) SessionSummary {
	capability := ProviderSessionReuseCapability(session.Backend)
	return SessionSummary{
		RuntimeSession: session,
		Resumable:      capability.Level == SessionReuseVerified,
		ReuseNote:      capability.Reason,
	}
}

// assignSessionRoles marks each session in a task's group. Exactly one
// session is "current": the newest that is not explicitly superseded.
// sessions must already be sorted oldest-to-newest by ClaimedAt.
func assignSessionRoles(sessions []SessionSummary) {
	currentIdx := -1
	for i := len(sessions) - 1; i >= 0; i-- {
		if sessions[i].SupersededByClaimID == "" {
			currentIdx = i
			break
		}
	}
	for i := range sessions {
		session := &sessions[i]
		switch {
		case session.SupersededByClaimID != "":
			session.Role = "superseded"
		case i == currentIdx:
			session.Role = "current"
		default:
			session.Role = "historical"
		}
	}
}

func (hub *sessionHub) executionForTask(task tasklifecycle.Task) tasklifecycle.ExecutionState {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	if session, ok := hub.activeSessionForTaskLocked(task); ok {
		return executionStateForSession(session)
	}
	if orphan, ok := hub.orphanForTaskLocked(task); ok && hub.taskIsCurrentOrphanLocked(task) {
		return executionStateForOrphan(orphan)
	}
	return tasklifecycle.ExecutionState{
		State:          "none",
		VisibilityMode: "unknown",
		Agent:          task.Assignee,
		Provider:       task.Assignee,
	}
}

// ExecutionStateForSession maps a live session into the task Execution annotation.
func ExecutionStateForSession(session RuntimeSession) tasklifecycle.ExecutionState {
	return executionStateForSession(session)
}

func executionStateForSession(session RuntimeSession) tasklifecycle.ExecutionState {
	state := firstNonEmpty(session.ExecutionStatus, session.Status, "starting")
	return tasklifecycle.ExecutionState{
		State:          state,
		VisibilityMode: VisibilityModeForSession(session),
		SessionPointer: sessionPointerForSession(session),
		ClaimID:        session.ClaimID,
		Agent:          session.Agent,
		Provider:       session.Agent,
		Backend:        session.Backend,
		HostID:         session.HostID,
		HostName:       session.HostName,
		ProcessID:      session.ProcessID,
		ThreadID:       session.ProviderThreadID(),
		SessionID:      session.ProviderSessionID(),
		TurnID:         session.CodexTurnID,
		ThreadTitle:    session.CodexThreadTitle,
		LogPath:        session.LogPath,
		LastEvent:      session.LastEvent,
		LastActivityAt: firstNonEmpty(session.LastSeenAt, session.ExitedAt, session.StartedAt, session.ClaimedAt),
		LastEventAt:    firstNonEmpty(session.LastEventAt, session.LastSeenAt),
		LastOutputAt:   session.LastOutputAt,
		LastStatusAt:   firstNonEmpty(session.LastStatusAt, session.StartedAt, session.ClaimedAt),
		TerminalReason: session.ErrorMessage,
		BlockingReason: session.BlockingReason,
		ProviderError:  session.ProviderError,
		ToolWarning:    toolWarningFromSession(session),
	}
}

func executionStateForOrphan(orphan OrphanedTask) tasklifecycle.ExecutionState {
	return tasklifecycle.ExecutionState{
		State:          firstNonEmpty(orphan.ExecutionState, "orphaned"),
		VisibilityMode: firstNonEmpty(orphan.VisibilityMode, "unknown"),
		SessionPointer: firstNonEmpty(orphan.SessionID, orphan.ThreadID),
		ClaimID:        orphan.ClaimID,
		Agent:          firstNonEmpty(orphan.Assignee, orphan.Provider),
		Provider:       firstNonEmpty(orphan.Provider, orphan.Assignee),
		Backend:        orphan.Backend,
		ProcessID:      orphan.ProcessID,
		ThreadID:       orphan.ThreadID,
		SessionID:      orphan.SessionID,
		TurnID:         orphan.TurnID,
		LogPath:        orphan.LogPath,
		LastEvent:      orphan.LastEvent,
		LastActivityAt: firstNonEmpty(orphan.LastActivityAt, orphan.DetectedAt),
		TerminalReason: orphan.Reason,
		BlockingReason: firstNonEmpty(orphan.BlockingReason, orphanBlockingReason(orphan, firstNonEmpty(orphan.ExecutionState, "orphaned"))),
		ProviderError:  orphan.ProviderError,
	}
}

func sessionPointerForSession(session RuntimeSession) string {
	switch VisibilityModeForSession(session) {
	case string(VisibilityAppVisible):
		return firstNonEmpty(session.RemoteControlURL, session.BackgroundID)
	case string(VisibilityCLIVisible):
		return firstNonEmpty(session.OperatorCommand, session.CursorChatID)
	case string(VisibilityFleetVisible):
		return firstNonEmpty(session.CodexThreadTitle, session.CodexThreadID, session.ProviderThreadID())
	default:
		return session.ProviderSessionID()
	}
}
