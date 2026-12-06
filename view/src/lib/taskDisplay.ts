/** Pure display helpers shared by backoffice dashboard components. */

import { asText } from './text.ts';
import type { Project, Session, Task, Workspace } from './types.ts';

export const assigneeLabel = (value: unknown): string => (value as string) || 'unassigned';

export const priorityValue = (task?: Task | null): number => {
  const value = Number(task?.priority);
  return value >= 1 && value <= 5 ? value : 5;
};

export const priorityLabel = (task?: Task | null): string => `P${priorityValue(task)}`;

export const refNumber = (task?: Task | null): number =>
  Number((task?.ref || '').split('-')[1]) || Number.MAX_SAFE_INTEGER;

export const taskPickupCompare = (a: Task, b: Task): number => {
  const priorityDiff = priorityValue(a) - priorityValue(b);
  if (priorityDiff) return priorityDiff;
  const refDiff = refNumber(a) - refNumber(b);
  if (refDiff) return refDiff;
  return (a.relative_path || '').localeCompare(b.relative_path || '');
};

export const taskUpdatedCompare = (a: Task, b: Task): number => {
  const stamp = (task: Task) => task?.updated_at || task?.created_at || '';
  const diff = stamp(b).localeCompare(stamp(a));
  if (diff) return diff;
  return taskPickupCompare(a, b);
};

export const taskAgent = (task?: Task | null): string =>
  task?.execution?.agent || task?.assignee || '';

export const hasProjectTasks = (tasks: Task[], workspaceId: string): boolean =>
  tasks.some((task) => task.workspace_id === workspaceId);

export const workspaceRank = (tasks: Task[], workspace: Workspace): number => {
  return hasProjectTasks(tasks, workspace.id) ? 1 : 2;
};

export const workspaceTitle = (workspaces: Workspace[], workspaceId: string): string =>
  workspaces.find((workspace) => workspace.id === workspaceId)?.title || workspaceId;

export const projectById = (projects: Project[], projectId: string): Project =>
  projects.find((project) => project.id === projectId) || {
    id: projectId,
    title: projectId,
    workspace_id: projectId.includes('/') ? projectId.split('/')[0] : projectId,
    repositories: []
  };

export const projectTitle = (projects: Project[], projectId: string): string =>
  projectById(projects, projectId).title || projectId;

export const columnStatuses = (column: { statuses?: string[]; id: string }): string[] =>
  column.statuses || [column.id];

export const taskProjectId = (task: Task): string =>
  task.project_id || task.project || task.workspace_id || '';

export const launchEvaluation = (task: Task) => task.launch_evaluation || {};

export const launchOutcome = (task: Task): string => launchEvaluation(task).outcome || '';

export const execution = (task: Task) =>
  task.execution || { state: 'none', visibility_mode: 'unknown' };

export const executionState = (task: Task): string => execution(task).state || 'none';

export const executionVisibility = (task: Task): string =>
  execution(task).visibility_mode || 'unknown';

export const executionPointer = (task: Task): string => execution(task).session_pointer || '';

export const executionLabel = (task: Task): string =>
  `${executionState(task)} · ${executionVisibility(task)}`;

export const launchVisibility = (task: Task): string =>
  launchEvaluation(task).visibility_mode || '';

export const launchVisibilityLabel = (task: Task): string => {
  const mode = launchVisibility(task);
  return mode ? `visibility ${mode}` : '';
};

export const executionClass = (task: Task): string => {
  const state = executionState(task);
  if (['running', 'starting', 'claimed', 'resumable'].includes(state)) return 'execution-live';
  if (['waiting_input', 'operator_attention', 'stalled'].includes(state))
    return 'execution-waiting';
  if (['orphaned', 'dead', 'terminal', 'unknown'].includes(state)) return 'execution-orphaned';
  if (['failed', 'timed_out', 'cancelled'].includes(state)) return 'execution-failed';
  if (['succeeded', 'completed'].includes(state)) return 'execution-complete';
  return 'execution-none';
};

export const showExecutionSignal = (task: Task): boolean =>
  task.status === 'doing' || executionState(task) !== 'none';

export const executionReason = (task: Task): string =>
  execution(task).blocking_reason || execution(task).terminal_reason || '';

const pauseStates = new Set(['waiting_input', 'operator_attention', 'stalled']);

export const latestCommentText = (task?: Task | null): string => {
  const comments = task?.comments || [];
  for (let i = comments.length - 1; i >= 0; i -= 1) {
    const text = String(comments[i]?.text || '').trim();
    if (text) return text;
  }
  return '';
};

export interface OperatorPause {
  waiting: boolean;
  question: string;
}

export const operatorPause = (task: Task): OperatorPause => {
  const state = executionState(task);
  if (pauseStates.has(state)) {
    return { waiting: true, question: executionReason(task) };
  }
  if (task?.status !== 'doing') return { waiting: false, question: '' };
  const text = latestCommentText(task);
  if (!/waiting on operator input/i.test(text)) return { waiting: false, question: '' };
  return { waiting: true, question: (questionIn(text) || text).trim() };
};

/** The question the worker left, up to the section that follows it; empty when there is none. */
const questionIn = (text: string): string => {
  const start = text.indexOf('Question:');
  if (start < 0) return '';
  const rest = text.slice(start + 'Question:'.length);
  const end = /\s(?:Artifacts:|Session log:|Tests\/checks:)/.exec(rest);
  return (end ? rest.slice(0, end.index) : rest).trim();
};

export const cardStatusLabel = (task: Task): string => {
  if (operatorPause(task).waiting) return 'waiting for a decision';
  return String(task?.status || '').replaceAll('_', ' ');
};

export const sessionCoversTask = (
  session: Session | null | undefined,
  task: Task | null | undefined
): boolean => {
  if (!session || !task) return false;
  return Boolean(
    (session.task_path &&
      (task.path === session.task_path || task.relative_path === session.task_path)) ||
    (session.task_id && task.id === session.task_id) ||
    (session.task_ref && task.ref === session.task_ref)
  );
};

export const taskShownOnRight = (task: Task): boolean =>
  task?.status === 'done' ||
  task?.status === 'blocked' ||
  task?.status === 'needs_review' ||
  operatorPause(task).waiting;

export const taskInBacklog = (
  task: Task | null | undefined,
  liveSessions: Session[] = []
): boolean => {
  if (!task || task.status === 'archived') return false;
  if (taskShownOnRight(task)) return false;
  return !liveSessions.some((session) => sessionCoversTask(session, task));
};

export const launchReason = (task: Task): string => {
  const evaluation = launchEvaluation(task);
  if (evaluation.waiting?.reason) return evaluation.waiting.reason;
  return evaluation.failed_gates?.[0] || '';
};

export const blockedReason = (task?: Task | null): string =>
  task?.status === 'blocked' ? task?.blocked_reason || launchReason(task!) : '';

export const dependsOnList = (task?: Task | null): string[] =>
  Array.isArray(task?.depends_on)
    ? task!.depends_on!.map((ref) => String(ref || '').trim()).filter(Boolean)
    : [];

export const dependsOnDraft = (task?: Task | null): string => dependsOnList(task).join(', ');

export const parseDependsOnDraft = (text: unknown): string[] => {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of asText(text).split(/[\n,]+/)) {
    const ref = part.trim();
    if (!ref) continue;
    const key = ref.toUpperCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(ref);
  }
  return out;
};

export const showLaunchSignal = (task: Task): boolean => {
  const outcome = launchOutcome(task);
  return Boolean(outcome) && outcome !== 'launchable';
};

const KNOWN_AGENT_COLORS = new Set(['claude', 'codex', 'cursor', 'gemini']);

export const agentColorClass = (agent: unknown): string => {
  const name = asText(agent).toLowerCase();
  return KNOWN_AGENT_COLORS.has(name) ? `agent-${name}` : 'agent-other';
};

export const elapsedClock = (startedAt?: string | null, now: number = Date.now()): string => {
  if (!startedAt) return '';
  const startMs = Date.parse(startedAt);
  if (!Number.isFinite(startMs)) return '';
  const totalMinutes = Math.max(0, Math.floor((now - startMs) / 60000));
  const hours = Math.floor(totalMinutes / 60);
  const minutes = totalMinutes % 60;
  return `${String(hours).padStart(2, '0')}:${String(minutes).padStart(2, '0')}`;
};

export const timeAgo = (iso?: string | null, now: number = Date.now()): string => {
  if (!iso) return '';
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return '';
  const diffMinutes = Math.round((now - ms) / 60000);
  if (diffMinutes < 1) return 'just now';
  if (diffMinutes < 60) return `${diffMinutes}m ago`;
  const diffHours = Math.round(diffMinutes / 60);
  if (diffHours < 24) return `${diffHours}h ago`;
  const diffDays = Math.round(diffHours / 24);
  return `${diffDays}d ago`;
};
