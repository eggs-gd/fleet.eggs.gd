package execution

import (
	"sync"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

// sessionHub is execution's own black-box store of live runtime sessions and
// orphaned-doing-task records. listTasks/taskByPath read the board's current
// task list so orphan/session projections stay accurate without the hub
// owning tasks itself.
type sessionHub struct {
	mu   sync.RWMutex
	root string

	sessions map[string]RuntimeSession
	orphans  map[string]OrphanedTask

	listTasks  func() []tasklifecycle.Task
	taskByPath func(string) (tasklifecycle.Task, bool)
}

func newSessionHub(root string, listTasks func() []tasklifecycle.Task, taskByPath func(string) (tasklifecycle.Task, bool)) *sessionHub {
	return &sessionHub{
		root:       root,
		sessions:   map[string]RuntimeSession{},
		orphans:    map[string]OrphanedTask{},
		listTasks:  listTasks,
		taskByPath: taskByPath,
	}
}

func (hub *sessionHub) tasks() []tasklifecycle.Task {
	if hub.listTasks == nil {
		return nil
	}
	return hub.listTasks()
}

func (hub *sessionHub) UpsertSession(session RuntimeSession) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	if session.ClaimID == "" {
		return
	}
	if session.VisibilityMode == "" {
		session.VisibilityMode = VisibilityModeForSession(session)
	}
	if session.Capabilities.Provider == "" {
		session.Capabilities = ProviderCapabilityFlags(session.Agent, session.Backend)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if existing, ok := hub.sessions[session.ClaimID]; ok {
		stampChangedTimes(&session, existing, now)
	} else {
		stampNewTimes(&session, now)
	}
	if session.ExecutionStatus != "resumable" {
		session.LastSeenAt = now
	}
	// Runtime-only annotation; never persist control-channel liveness.
	session.ProviderControllable = false
	hub.sessions[session.ClaimID] = session
	_ = persistRuntimeSession(hub.root, session)
	hub.removeOrphanForSessionLocked(session)
}

// stampChangedTimes carries the timestamps of the stored session over and
// moves the ones whose field changed to now.
func stampChangedTimes(session *RuntimeSession, existing RuntimeSession, now string) {
	session.LastEventAt = firstNonEmpty(session.LastEventAt, existing.LastEventAt)
	session.LastOutputAt = firstNonEmpty(session.LastOutputAt, existing.LastOutputAt)
	session.LastStatusAt = firstNonEmpty(session.LastStatusAt, existing.LastStatusAt)
	if session.Result == nil {
		session.Result = existing.Result
	}
	if session.LastEvent != "" && session.LastEvent != existing.LastEvent {
		session.LastEventAt = now
	}
	if session.LastMessage != "" && session.LastMessage != existing.LastMessage {
		session.LastOutputAt = now
	}
	if firstNonEmpty(session.ExecutionStatus, session.Status) != firstNonEmpty(existing.ExecutionStatus, existing.Status) {
		session.LastStatusAt = now
	}
}

// stampNewTimes starts the timestamps of a session the hub has not seen.
func stampNewTimes(session *RuntimeSession, now string) {
	if session.LastEvent != "" && session.LastEventAt == "" {
		session.LastEventAt = now
	}
	if session.LastMessage != "" && session.LastOutputAt == "" {
		session.LastOutputAt = now
	}
	if firstNonEmpty(session.ExecutionStatus, session.Status) != "" && session.LastStatusAt == "" {
		session.LastStatusAt = now
	}
}

func (hub *sessionHub) TryReserveSession(session RuntimeSession) (RuntimeSession, string, bool) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	if session.ClaimID == "" {
		return RuntimeSession{}, "", false
	}
	if conflict, scope, ok := hub.activeSessionConflictLocked(session.ProjectID, session.Repository, session.Agent); ok {
		return conflict, scope, false
	}
	if orphan, ok := hub.activeOrphanConflictLocked(session.Agent, session); ok {
		return orphanRuntimeSession(orphan), "assignee_orphan", false
	}
	if session.Status == "" {
		session.Status = "starting"
	}
	if session.ExecutionStatus == "" {
		session.ExecutionStatus = "starting"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	session.LastSeenAt = now
	session.LastStatusAt = firstNonEmpty(session.LastStatusAt, now)
	hub.sessions[session.ClaimID] = session
	_ = persistRuntimeSession(hub.root, session)
	hub.removeOrphanForSessionLocked(session)
	return RuntimeSession{}, "", true
}

func (hub *sessionHub) RemoveSession(claimID string) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	session, ok := hub.sessions[claimID]
	delete(hub.sessions, claimID)
	if ok {
		hub.removeOrphanForSessionLocked(session)
	}
}

func (hub *sessionHub) Session(claimID string) (RuntimeSession, bool) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	session, ok := hub.sessions[claimID]
	return session, ok
}

func (hub *sessionHub) ActiveSessionConflict(projectID string, repository string, agent string) (RuntimeSession, string, bool) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	return hub.activeSessionConflictLocked(projectID, repository, agent)
}

func (hub *sessionHub) ActiveSessionForTask(task tasklifecycle.Task) (RuntimeSession, bool) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	return hub.activeSessionForTaskLocked(task)
}

func (hub *sessionHub) activeSessionForTaskLocked(task tasklifecycle.Task) (RuntimeSession, bool) {
	for _, session := range hub.sessions {
		if !session.IsActive() {
			continue
		}
		if sameTaskIdentity(session.TaskPath, task.RelativePath, session.TaskID, task.ID, session.TaskRef, task.Ref) {
			return session, true
		}
	}
	return RuntimeSession{}, false
}

func (hub *sessionHub) activeSessionConflictLocked(projectID string, repository string, agent string) (RuntimeSession, string, bool) {
	for _, session := range hub.sessions {
		if !session.IsActive() {
			continue
		}
		if projectID != "" && session.ProjectID == projectID {
			return session, "project", true
		}
		if repository != "" && session.Repository == repository {
			return session, "repository", true
		}
		if agent != "" && agent != "unassigned" && session.Agent == agent {
			return session, "assignee", true
		}
	}
	return RuntimeSession{}, "", false
}

func (hub *sessionHub) hasActiveSessionForTaskLocked(task tasklifecycle.Task) bool {
	for _, session := range hub.sessions {
		if !session.IsActive() {
			continue
		}
		if task.RelativePath != "" && session.TaskPath == task.RelativePath {
			return true
		}
		if task.ID != "" && session.TaskID == task.ID {
			return true
		}
		if task.Ref != "" && session.TaskRef == task.Ref {
			return true
		}
	}
	return false
}
