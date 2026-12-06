package execution

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/eggs-gd/fleet.eggs.gd/internal/tasklifecycle"
	l "github.com/eggs-gd/fleet.eggs.gd/lib/logger"
)

const stageSessionGate = "session-gate"

func (s *Service) StartLaunchCandidate(ctx context.Context, candidate Task) {
	s.startLaunchCandidate(ctx, candidate)
}

func (s *Service) startLaunchCandidate(ctx context.Context, candidate Task) {
	session := runtimeSessionForTask(candidate, s.cfg)
	if conflict, scope, ok := s.tryReserveSession(session); !ok {
		s.holdForConflict(candidate, conflict, scope)
		return
	}
	candidate.ClearLaunchWaiting()
	if s.board.UpsertTask != nil {
		s.board.UpsertTask(candidate)
	}
	s.emitTaskEvent("runtime_slot_reserved", candidate, "Launch slot reserved before provider start", map[string]any{
		"stage":      stageSessionGate,
		"claim_id":   session.ClaimID,
		"agent":      session.Agent,
		"project_id": session.ProjectID,
		"repository": session.Repository,
		"status":     firstNonEmpty(session.ExecutionStatus, session.Status),
	})
	if s.logger != nil {
		s.logger.Info("launch slot reserved before provider start",
			l.String("task", taskLabel(&candidate)),
			l.String("claim_id", session.ClaimID),
			l.String("agent", session.Agent),
			l.String("project", session.ProjectID),
			l.String("repository", session.Repository))
	}

	claimed, ok := s.claimCandidate(ctx, candidate, session)
	if !ok {
		return
	}
	s.fillSessionFromClaim(&session, claimed)
	s.upsertSession(session)
	s.emitTaskEvent("agent_process_starting", claimed, "Agent process launch starting", map[string]any{
		"claim_id":            session.ClaimID,
		"launcher":            session.Launcher,
		"command":             session.Command,
		"log_path":            session.LogPath,
		"session_timeout":     s.cfg.EffectiveSessionTimeout().String(),
		"supersedes_claim_id": session.SupersedesClaimID,
		"reuse_capability":    session.ReuseCapability,
		"resume_attempted":    session.ResumeAttempted,
	})

	if run, ok := backendRunners[claimed.LaunchEvaluation.Backend]; ok {
		s.spawnRunner(run, ctx, session, claimed)
		return
	}
	s.startPlainProcess(ctx, session, claimed)
}

// backendRunners are the backends that run their own session loop; every other
// backend is a plain process the service waits on.
var backendRunners = map[string]func(context.Context, RuntimeSession, Task, RunnerOptions){
	BackendBackgroundRemote: RunBackgroundRemoteSession,
	BackendCodexAppServer:   RunCodexAppServerSession,
	BackendCursorVisible:    RunCursorVisibleSession,
	BackendGeminiHeadless:   RunGeminiHeadlessSession,
}

// holdForConflict leaves the task waiting on the session or orphan that blocks it.
func (s *Service) holdForConflict(candidate Task, conflict RuntimeSession, scope string) {
	resource := SessionConflictResource(scope, candidate)
	reason := LaunchConflictReason(conflict, scope, resource)
	candidate.MarkLaunchWaiting(tasklifecycle.LaunchWait{
		Scope:           scope,
		Resource:        resource,
		ConflictClaimID: conflict.ClaimID,
		Reason:          reason,
		WaitingSince:    time.Now().Format(time.RFC3339),
	})
	if s.board.UpsertTask != nil {
		s.board.UpsertTask(candidate)
	}
	s.emitTaskEvent("launch_waiting", candidate, reason, map[string]any{
		"stage":             stageSessionGate,
		"conflict_claim_id": conflict.ClaimID,
		"scope":             scope,
		"conflict_status":   firstNonEmpty(conflict.ExecutionStatus, conflict.Status),
		"provider_startup":  conflict.IsProviderStartup(),
	})
	if s.logger == nil {
		return
	}
	if conflict.IsProviderStartup() {
		s.logger.Warn("waiting on in-progress provider startup",
			l.String("task", taskLabel(&candidate)),
			l.String("stage", stageSessionGate),
			l.String("scope", scope),
			l.String("conflict_claim_id", conflict.ClaimID),
			l.String("conflict_status", firstNonEmpty(conflict.ExecutionStatus, conflict.Status)),
			l.String("reason", reason))
		return
	}
	s.logger.Warn("waiting due to active session", l.String("task", taskLabel(&candidate)), l.String("stage", stageSessionGate), l.String("reason", reason))
}

// claimCandidate moves the task to doing. On failure it frees the reserved
// slot and reports false.
func (s *Service) claimCandidate(ctx context.Context, candidate Task, session RuntimeSession) (Task, bool) {
	locator := firstNonEmpty(candidate.RelativePath, candidate.Path)
	flowClaimed, err := s.tasks.Claim(ctx, locator)
	if err != nil {
		s.removeSession(session.ClaimID)
		s.emitTaskEvent("launch_claim_failed", candidate, err.Error(), map[string]any{
			"stage":    "claim",
			"claim_id": session.ClaimID,
		})
		if s.logger != nil {
			s.logger.Warn("launch claim failed", l.String("task", taskLabel(&candidate)), l.Error(err))
		}
		return Task{}, false
	}
	claimed := TaskFromFlow(flowClaimed)
	if s.reload != nil {
		if loaded, loadErr := s.reload(locator); loadErr == nil {
			claimed = loaded
		}
	}
	claimed.LaunchEvaluation = candidate.LaunchEvaluation
	s.emitTaskEvent("launch_claimed", claimed, "Task claimed for agent start", map[string]any{
		"stage":    "claim",
		"claim_id": session.ClaimID,
		"agent":    claimed.LaunchEvaluation.Agent,
	})
	if s.logger != nil {
		s.logger.Info("claimed",
			l.String("task", taskLabel(&claimed)),
			l.String("claim_id", session.ClaimID),
			l.String("agent", claimed.LaunchEvaluation.Agent))
	}
	return claimed, true
}

// fillSessionFromClaim copies what the claimed task decided about the launch
// (agent, backend, command, visibility) onto the reserved session.
func (s *Service) fillSessionFromClaim(session *RuntimeSession, claimed Task) {
	session.TaskRef = claimed.Ref
	session.TaskID = claimed.ID
	session.TaskPath = claimed.RelativePath
	session.TaskTitle = claimed.Title
	session.ProjectID = claimed.ProjectID
	session.Repository = claimed.LaunchEvaluation.Repository
	session.Agent = claimed.LaunchEvaluation.Agent
	session.Backend = claimed.LaunchEvaluation.Backend
	session.VisibilityMode = firstNonEmpty(claimed.LaunchEvaluation.VisibilityMode, VisibilityModeForSession(*session))
	session.Capabilities = ProviderCapabilityFlags(session.Agent, session.Backend)
	if session.VisibilityMode == "" || session.VisibilityMode == string(VisibilityUnknown) {
		session.VisibilityMode = firstNonEmpty(session.Capabilities.OperatorVisibility, VisibilityModeForSession(*session))
	}
	session.Command = append([]string{}, claimed.LaunchEvaluation.Command...)
	session.WorkingDir = claimed.LaunchEvaluation.WorkingDir
	if session.Backend == BackendCodexAppServer {
		session.CodexThreadTitle = CodexRemoteThreadTitle(claimed.Ref, claimed.Title, claimed.ID)
	}
	s.applySessionReuse(session, claimed)
	InitSessionToolUsage(session, claimed)
}

// startPlainProcess starts the agent as a child process and waits on it.
func (s *Service) startPlainProcess(ctx context.Context, session RuntimeSession, claimed Task) {
	process, err := StartProcess(ctx, Plan{
		Agent:        session.Agent,
		Backend:      claimed.LaunchEvaluation.Backend,
		Command:      session.Command,
		WorkingDir:   session.WorkingDir,
		InitialInput: claimed.LaunchEvaluation.InitialInput,
	}, filepath.Join(s.cfg.RuntimeRoot, session.LogPath), s.cfg.EffectiveSessionTimeout())
	if err != nil {
		s.FailLaunchSession(session, claimed, err)
		return
	}

	session.ProcessID = process.Cmd.Process.Pid
	session.StartedAt = time.Now().Format(time.RFC3339)
	session.Status = "running"
	session.ExecutionStatus = "running"
	s.upsertSession(session)
	s.emitTaskEvent("agent_process_started", claimed, "Agent process started", map[string]any{
		"claim_id":   session.ClaimID,
		"process_id": session.ProcessID,
		"launcher":   session.Launcher,
		"log_path":   session.LogPath,
	})
	if s.logger != nil {
		s.logger.Info("agent process started", l.String("task", taskLabel(&claimed)), l.String("claim_id", session.ClaimID), l.Int("process_id", session.ProcessID))
	}

	s.spawn(func() { s.waitLaunchSession(ctx, process, session, claimed) })
}

func (s *Service) runnerOptions() RunnerOptions {
	return RunnerOptions{
		RuntimeRoot:    s.cfg.RuntimeRoot,
		SessionTimeout: s.cfg.EffectiveSessionTimeout(),
		Callbacks: RunnerCallbacks{
			ClassifyProviderError:      ClassifyProviderError,
			FailLaunchSession:          s.FailLaunchSession,
			RecordProviderSessionStart: s.RecordProviderSessionStart,
			CompleteProviderSession:    s.CompleteProviderSession,
			UpsertSession:              s.upsertSession,
			AddTaskComment: func(locator string, comment string) error {
				return s.tasks.AddComment(context.Background(), locator, comment)
			},
			MarkSessionOperatorAttention: s.MarkSessionOperatorAttention,
			ApplyWorkerReportedResult:    s.ApplyWorkerReportedResult,
			RegisterSessionControl:       s.registerSessionControl,
			UnregisterSessionControl:     s.unregisterSessionControl,
		},
	}
}

// RuntimeSessionForTask builds the initial session reservation for a launch candidate.
func RuntimeSessionForTask(task Task, cfg Config) RuntimeSession {
	now := time.Now()
	claimID := strings.ToLower(firstNonEmpty(task.Ref, task.ID, "task")) + "-" + strconv.FormatInt(now.UnixNano(), 10)
	evaluation := task.LaunchEvaluation
	hostName := currentHostName()
	return RuntimeSession{
		ClaimID:         claimID,
		TaskRef:         task.Ref,
		TaskID:          task.ID,
		TaskPath:        task.RelativePath,
		TaskTitle:       task.Title,
		ProjectID:       task.ProjectID,
		Repository:      evaluation.Repository,
		Agent:           evaluation.Agent,
		Launcher:        firstNonEmpty(cfg.LauncherIdentity, "core"),
		Backend:         evaluation.Backend,
		HostID:          hostName,
		HostName:        hostName,
		Command:         append([]string{}, evaluation.Command...),
		LogPath:         filepath.ToSlash(filepath.Join("_registry", "sessions", claimID+".log")),
		WorkingDir:      evaluation.WorkingDir,
		ClaimedAt:       now.Format(time.RFC3339),
		Status:          "starting",
		ExecutionStatus: "starting",
	}
}

func runtimeSessionForTask(task Task, cfg Config) RuntimeSession {
	return RuntimeSessionForTask(task, cfg)
}

func RuntimeSessionForReleasedTask(task Task, claimID string, reason string) RuntimeSession {
	return RuntimeSession{
		ClaimID:         claimID,
		TaskRef:         task.Ref,
		TaskID:          task.ID,
		TaskPath:        task.RelativePath,
		TaskTitle:       task.Title,
		ProjectID:       task.ProjectID,
		Repository:      firstRepository(task),
		Agent:           task.Assignee,
		Status:          "released",
		ExecutionStatus: "released",
		ErrorMessage:    reason,
		ExitedAt:        time.Now().Format(time.RFC3339),
	}
}

func currentHostName() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}
