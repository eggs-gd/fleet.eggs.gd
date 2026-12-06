package execution

import (
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
)

// revalidateLaunchWaiting re-checks a task's stored launch-wait reason
// against the current session/orphan hub, clearing or replacing it with the
// current blocker. Returns the (possibly updated) task and whether it
// changed.
func (hub *sessionHub) revalidateLaunchWaiting(task tasklifecycle.Task) (tasklifecycle.Task, bool) {
	wait := task.LaunchEvaluation.Waiting
	if wait == nil {
		return task, false
	}

	hub.mu.RLock()
	current, ok := hub.currentLaunchWaitBlockerLocked(task, *wait)
	hub.mu.RUnlock()

	if !ok {
		task.ClearLaunchWaiting()
		return task, true
	}
	if launchWaitMatches(*wait, current) {
		return task, false
	}
	task.MarkLaunchWaiting(current)
	return task, true
}

func (hub *sessionHub) currentLaunchWaitBlockerLocked(task tasklifecycle.Task, wait tasklifecycle.LaunchWait) (tasklifecycle.LaunchWait, bool) {
	resource := wait.Resource
	var conflict RuntimeSession
	var ok bool
	switch wait.Scope {
	case "assignee_orphan":
		assignee := firstNonEmpty(wait.Resource, task.LaunchEvaluation.Agent, task.Assignee)
		orphan, found := hub.activeOrphanConflictLocked(assignee, runtimeSessionForTaskIdentity(task))
		if !found {
			return tasklifecycle.LaunchWait{}, false
		}
		conflict, ok, resource = orphanRuntimeSession(orphan), true, assignee
	case "assignee":
		resource = firstNonEmpty(wait.Resource, task.LaunchEvaluation.Agent, task.Assignee)
		conflict, ok = hub.otherTaskSessionLocked(task, func(s RuntimeSession) bool { return s.Agent != "" && s.Agent == resource })
	case "project":
		conflict, ok = hub.otherTaskSessionLocked(task, func(s RuntimeSession) bool { return s.ProjectID != "" && s.ProjectID == wait.Resource })
	case "repository":
		conflict, ok = hub.otherTaskSessionLocked(task, func(s RuntimeSession) bool { return s.Repository != "" && s.Repository == wait.Resource })
	}
	if !ok {
		return tasklifecycle.LaunchWait{}, false
	}
	return tasklifecycle.LaunchWait{
		Scope:           wait.Scope,
		Resource:        resource,
		ConflictClaimID: conflict.ClaimID,
		Reason:          LaunchConflictReason(conflict, wait.Scope, resource),
		WaitingSince:    firstNonEmpty(wait.WaitingSince, time.Now().Format(time.RFC3339)),
	}, true
}

// otherTaskSessionLocked finds an active session that matches and belongs to
// a different task than the one waiting.
func (hub *sessionHub) otherTaskSessionLocked(task tasklifecycle.Task, match func(RuntimeSession) bool) (RuntimeSession, bool) {
	for _, session := range hub.sessions {
		if !session.IsActive() || !match(session) {
			continue
		}
		if sameTaskIdentity(session.TaskPath, task.RelativePath, session.TaskID, task.ID, session.TaskRef, task.Ref) {
			continue
		}
		return session, true
	}
	return RuntimeSession{}, false
}

func runtimeSessionForTaskIdentity(task tasklifecycle.Task) RuntimeSession {
	return RuntimeSession{
		TaskRef:  task.Ref,
		TaskID:   task.ID,
		TaskPath: task.RelativePath,
		Agent:    firstNonEmpty(task.LaunchEvaluation.Agent, task.Assignee),
	}
}

func launchWaitMatches(left tasklifecycle.LaunchWait, right tasklifecycle.LaunchWait) bool {
	return left.Scope == right.Scope &&
		left.Resource == right.Resource &&
		left.ConflictClaimID == right.ConflictClaimID &&
		left.Reason == right.Reason
}
