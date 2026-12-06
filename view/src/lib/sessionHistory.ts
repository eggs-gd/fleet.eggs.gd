/** Which sessions are active or closed, and how the execution history is built. */

import type { Session, SessionGroup, Task } from './types.ts';
import { sessionGroupKey, executionHistoryGroupKey } from './dashboardState.ts';

export const EXECUTION_HISTORY_LIMITS = {
  maxTaskGroups: 12,
  maxSessionsPerTask: 5,
  hideTerminalOlderThanMs: 24 * 60 * 60 * 1000
};

const ACTIVE_SESSION_STATUSES = new Set([
  'queued',
  'claimed',
  'starting',
  'running',
  'waiting_input',
  'operator_attention',
  'stalled',
  'resumable'
]);

export const sessionIsActive = (session?: Session | null): boolean =>
  ACTIVE_SESSION_STATUSES.has(session?.execution_status || session?.status || '');

const OPERATOR_RELEASE_STATUSES = new Set([
  ...ACTIVE_SESSION_STATUSES,
  'dead',
  'provider_unavailable',
  'control_socket_unavailable',
  'orphaned',
  'unknown'
]);

export const sessionAllowsOperatorRelease = (session?: Session | null): boolean => {
  if (!session?.claim_id) return false;
  if (session.provider_controllable) return false;
  const state = session.execution_status || session.status || '';
  return OPERATOR_RELEASE_STATUSES.has(state);
};

export const sessionActivityAt = (session?: Session | null): string =>
  session?.last_output_at ||
  session?.last_event_at ||
  session?.last_status_change_at ||
  session?.exited_at ||
  session?.claimed_at ||
  '';

export const groupLatestSession = (group?: SessionGroup | null): Session | null => {
  const sessions = group?.sessions ?? [];
  return sessions.find((session) => session?.role === 'current') || sessions.at(-1) || null;
};

export const groupActivityAt = (group?: SessionGroup | null): string => {
  let latest = '';
  for (const session of group?.sessions ?? []) {
    const at = sessionActivityAt(session);
    if (at > latest) latest = at;
  }
  return latest;
};

export const taskTitleForSessionGroup = (
  group?: SessionGroup | null,
  tasks: Task[] = []
): string => {
  const match = (tasks ?? []).find(
    (task) =>
      (group?.task_path &&
        (task.path === group.task_path || task.relative_path === group.task_path)) ||
      (group?.task_id && task.id === group.task_id) ||
      (group?.task_ref && task.ref === group.task_ref)
  );
  return match?.title || '';
};

const parseTimestampMs = (value?: string | null): number => {
  if (!value) return Number.NaN;
  const ms = Date.parse(value);
  return Number.isFinite(ms) ? ms : Number.NaN;
};

export const visibleSessionsForGroup = (
  group: SessionGroup | null | undefined,
  {
    expanded = false,
    now = Date.now(),
    limits = EXECUTION_HISTORY_LIMITS
  }: { expanded?: boolean; now?: number; limits?: typeof EXECUTION_HISTORY_LIMITS } = {}
): { sessions: Session[]; hiddenCount: number } => {
  const sessions = [...(group?.sessions ?? [])].reverse();
  const cutoff =
    now - (limits.hideTerminalOlderThanMs ?? EXECUTION_HISTORY_LIMITS.hideTerminalOlderThanMs);
  const filtered = sessions.filter((session) => {
    if (session?.role === 'current' || sessionIsActive(session)) return true;
    if (expanded) return true;
    const activityMs = parseTimestampMs(sessionActivityAt(session));
    if (!Number.isFinite(activityMs)) return true;
    return activityMs >= cutoff;
  });
  const maxSessions = limits.maxSessionsPerTask ?? EXECUTION_HISTORY_LIMITS.maxSessionsPerTask;
  const limited = filtered.slice(0, maxSessions);
  const hiddenCount = Math.max(0, (group?.sessions?.length ?? 0) - limited.length);
  return { sessions: limited, hiddenCount };
};

export const sessionGroupProjectId = (group?: SessionGroup | null, tasks: Task[] = []): string => {
  const task = (tasks ?? []).find(
    (item) =>
      (group?.task_path &&
        (item.path === group.task_path || item.relative_path === group.task_path)) ||
      (group?.task_id && item.id === group.task_id) ||
      (group?.task_ref && item.ref === group.task_ref)
  );
  if (task) return task.project_id || task.project || task.workspace_id || '';
  const session = groupLatestSession(group);
  return session?.project_id || '';
};

export const closedSessionsInGroup = (group?: SessionGroup | null): Session[] =>
  (group?.sessions ?? []).filter((session) => !sessionIsActive(session));

const sessionWithGroupContext = (
  session: Session,
  group: SessionGroup,
  tasks: Task[] = []
): Session => {
  const projectId = session.project_id || sessionGroupProjectId(group, tasks);
  return {
    ...session,
    task_title: session.task_title || taskTitleForSessionGroup(group, tasks),
    task_ref: session.task_ref || group.task_ref,
    task_id: session.task_id || group.task_id,
    task_path: session.task_path || group.task_path,
    project_id: projectId,
    repository: session.repository || session.project_id || projectId
  };
};

// Unbounded on a long-lived project this would re-render every closed session
// ever recorded on every 5s poll; cap it to the same order of magnitude the
// old grouped Execution History view used (12 task groups x 5 sessions).
export const MAX_CLOSED_SESSIONS = 60;

export const flattenClosedSessions = (
  groups: SessionGroup[] | null | undefined,
  tasks: Task[] = [],
  limit: number = MAX_CLOSED_SESSIONS
): Session[] => {
  const rows: Session[] = [];
  for (const group of groups ?? []) {
    for (const session of closedSessionsInGroup(group)) {
      rows.push(sessionWithGroupContext(session, group, tasks));
    }
  }
  rows.sort((a, b) => String(sessionActivityAt(b)).localeCompare(String(sessionActivityAt(a))));
  return limit ? rows.slice(0, limit) : rows;
};

export interface ExecutionHistoryRow {
  key: string;
  accordionKey: string;
  group: SessionGroup;
  title: string;
  latest: Session | null;
  activityAt: string;
  sessionCount: number;
  agent: string;
  status: string;
  expanded: boolean;
  visibleSessions: Session[];
  hiddenSessionCount: number;
}

export const prepareExecutionHistory = (
  groups: SessionGroup[] | null | undefined,
  {
    tasks = [],
    now = Date.now(),
    limits = EXECUTION_HISTORY_LIMITS,
    expandedGroupKeys = new Set<string>(),
    projectId = '',
    closedOnly = false
  }: {
    tasks?: Task[];
    now?: number;
    limits?: typeof EXECUTION_HISTORY_LIMITS;
    expandedGroupKeys?: Set<string>;
    projectId?: string;
    closedOnly?: boolean;
  } = {}
): { totalGroups: number; hiddenGroupCount: number; groups: ExecutionHistoryRow[] } => {
  const maxGroups = limits.maxTaskGroups ?? EXECUTION_HISTORY_LIMITS.maxTaskGroups;
  const source = (groups ?? [])
    .map((group) => {
      if (!closedOnly) return group;
      const sessions = closedSessionsInGroup(group);
      return sessions.length ? { ...group, sessions } : null;
    })
    .filter((group): group is SessionGroup => Boolean(group))
    .filter((group) => !projectId || sessionGroupProjectId(group, tasks) === projectId);
  const ranked: ExecutionHistoryRow[] = source
    .map((group) => {
      const latest = groupLatestSession(group);
      const key = sessionGroupKey(group);
      const accordionKey = executionHistoryGroupKey(group);
      const expanded = expandedGroupKeys.has(accordionKey);
      const visible = visibleSessionsForGroup(group, { expanded, now, limits });
      return {
        key,
        accordionKey,
        group,
        title: taskTitleForSessionGroup(group, tasks),
        latest,
        activityAt: groupActivityAt(group),
        sessionCount: group?.sessions?.length ?? 0,
        agent: latest?.agent || latest?.provider || '',
        status: latest?.execution_status || latest?.status || '',
        expanded,
        visibleSessions: visible.sessions,
        hiddenSessionCount: visible.hiddenCount
      };
    })
    .sort((a, b) => {
      if (a.activityAt !== b.activityAt) return a.activityAt < b.activityAt ? 1 : -1;
      return a.key.localeCompare(b.key);
    });

  const visibleGroups = ranked.slice(0, maxGroups);
  return {
    totalGroups: ranked.length,
    hiddenGroupCount: Math.max(0, ranked.length - visibleGroups.length),
    groups: visibleGroups
  };
};
