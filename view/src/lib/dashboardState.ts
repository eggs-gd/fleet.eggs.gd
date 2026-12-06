/** Keys, accordion state and task-record merging for the dashboard. */

import type { AnyRecord, Project, Session, SessionGroup, Task, Workspace } from './types.ts';

/** Any object identified by an id — accordion-key helpers key on id alone,
 * so they accept task/project/workspace groups as well as the real entities. */
type Identified = { id?: string } | null | undefined;

export const taskKey = (task?: Task | null): string =>
  task?.path || task?.relative_path || task?.id || task?.ref || '';

export const sessionKey = (session?: Session | null): string =>
  session?.claim_id ||
  `${session?.task_ref || session?.task_id || 'session'}:${session?.agent || ''}:${session?.repository || session?.project_id || ''}`;

export const orphanKey = (orphan?: AnyRecord | null): string =>
  `${orphan?.task_path || orphan?.task_id || orphan?.task_ref || 'orphan'}:${orphan?.assignee || ''}:${orphan?.repository || orphan?.project_id || ''}`;

export const sessionGroupKey = (group?: SessionGroup | null): string =>
  group?.task_path || group?.task_id || group?.task_ref || 'session-group';

export const workspaceAccordionKey = (workspace?: Identified): string =>
  `workspace:${workspace?.id || ''}`;

export const projectAccordionKey = (project?: Identified): string => `project:${project?.id || ''}`;

export const repositoryAccordionKey = (project?: Identified, repo?: AnyRecord | null): string =>
  `repository:${project?.id || ''}:${repo?.relative_path || repo?.path || repo?.id || ''}`;

export const executionHistoryPanelKey = (): string => 'execution-history:panel';

export const executionHistoryGroupKey = (group?: SessionGroup | null): string =>
  `execution-history:${sessionGroupKey(group)}`;

export const archiveWorkspaceAccordionKey = (workspace?: Identified): string =>
  `archive-workspace:${workspace?.id || ''}`;

export const archiveProjectAccordionKey = (project?: Identified): string =>
  `archive-project:${project?.id || ''}`;

export const milestoneAccordionKey = (
  projectId?: string | null,
  milestoneId?: string | null
): string => `milestone:${projectId || ''}:${milestoneId || ''}`;

export const isAccordionOpen = (
  accordionOpen: Record<string, boolean>,
  key: string,
  defaultOpen = false
): boolean => accordionOpen[key] ?? defaultOpen;

export const updateAccordionOpen = (
  accordionOpen: Record<string, boolean>,
  key: string,
  open: boolean
): Record<string, boolean> => ({
  ...accordionOpen,
  [key]: open
});

export const sameTaskRecord = (a?: Task | null, b?: Task | null, fallbackPath = ''): boolean => {
  if (!a || !b) return false;
  if (fallbackPath && (a.path === fallbackPath || a.relative_path === fallbackPath)) {
    return true;
  }
  return Boolean(
    (a.path && b.path && a.path === b.path) ||
    (a.relative_path && b.relative_path && a.relative_path === b.relative_path) ||
    (a.path && b.relative_path && a.path === b.relative_path) ||
    (a.relative_path && b.path && a.relative_path === b.path) ||
    (a.id && b.id && a.id === b.id) ||
    (a.ref && b.ref && a.ref === b.ref)
  );
};

export const applyTaskUpdate = (
  tasks: Task[] | null | undefined,
  updatedTask: Task | null | undefined,
  fallbackPath = ''
): Task[] => {
  const list = Array.isArray(tasks) ? tasks : [];
  if (!updatedTask) return list;

  let merged: Task | null = null;
  const next: Task[] = [];
  for (const task of list) {
    if (!sameTaskRecord(task, updatedTask, fallbackPath)) {
      next.push(task);
      continue;
    }
    if (merged) {
      // Drop identity duplicates so a status move cannot leave a backlog copy behind.
      continue;
    }
    merged = { ...task, ...updatedTask };
    next.push(merged);
  }
  if (!merged) {
    next.push({ ...updatedTask });
  }
  return next;
};

export const preferTaskRecord = (a?: Task | null, b?: Task | null): Task | null => {
  if (!a) return b ?? null;
  if (!b) return a;
  if (a.updated_at && b.updated_at && a.updated_at !== b.updated_at) {
    return a.updated_at > b.updated_at ? { ...b, ...a } : { ...a, ...b };
  }
  if (a.status === 'backlog' && b.status && b.status !== 'backlog') {
    return { ...a, ...b };
  }
  if (b.status === 'backlog' && a.status && a.status !== 'backlog') {
    return { ...b, ...a };
  }
  return { ...a, ...b };
};

export const dedupeTasksByIdentity = (tasks: Task[] | null | undefined): Task[] => {
  const list = Array.isArray(tasks) ? tasks : [];
  const next: Task[] = [];
  for (const task of list) {
    const duplicateIndex = next.findIndex((existing) => sameTaskRecord(existing, task));
    if (duplicateIndex >= 0) {
      next[duplicateIndex] = preferTaskRecord(next[duplicateIndex], task) as Task;
      continue;
    }
    next.push(task);
  }
  return next;
};

export const isArchivedStatus = (status?: string | null): boolean => status === 'archived';

export const isBoardStatus = (status?: string | null): boolean =>
  Boolean(status) && status !== 'backlog' && status !== 'archived';

export const partitionTasksByBoard = (tasks: Task[] | null | undefined) => {
  const list = Array.isArray(tasks) ? tasks : [];
  return {
    backlog: list.filter((task) => task.status === 'backlog'),
    board: list.filter((task) => isBoardStatus(task.status)),
    archived: list.filter((task) => isArchivedStatus(task.status))
  };
};

const techRepositories = (item?: AnyRecord | null): AnyRecord[] =>
  item?.technology?.repositories || [];

export const accordionKeysForState = (state?: {
  workspaces?: Workspace[];
  projects?: Project[];
  session_groups?: SessionGroup[];
}): Set<string> => {
  const keys = new Set([executionHistoryPanelKey()]);
  for (const workspace of state?.workspaces ?? []) {
    keys.add(workspaceAccordionKey(workspace));
    keys.add(archiveWorkspaceAccordionKey(workspace));
  }
  for (const project of state?.projects ?? []) {
    keys.add(projectAccordionKey(project));
    keys.add(archiveProjectAccordionKey(project));
    for (const repo of techRepositories(project)) {
      keys.add(repositoryAccordionKey(project, repo));
    }
    keys.add(milestoneAccordionKey(project.id, ''));
    for (const milestone of project.milestones ?? []) {
      keys.add(milestoneAccordionKey(project.id, milestone.id));
    }
  }
  for (const group of state?.session_groups ?? []) {
    keys.add(executionHistoryGroupKey(group));
  }
  return keys;
};

export const pruneAccordionOpen = (
  accordionOpen: Record<string, boolean>,
  state?: { workspaces?: Workspace[]; projects?: Project[]; session_groups?: SessionGroup[] }
): Record<string, boolean> => {
  const keys = accordionKeysForState(state);
  const nextOpen: Record<string, boolean> = {};
  let changed = false;
  for (const [key, open] of Object.entries(accordionOpen)) {
    if (keys.has(key)) {
      nextOpen[key] = open;
    } else {
      changed = true;
    }
  }
  return changed ? nextOpen : accordionOpen;
};

export const reconcileSelectedTaskFromState = (
  selectedTask: Task | null | undefined,
  state?: { tasks?: Task[] }
): Task | null => {
  if (!selectedTask) return null;
  return (state?.tasks ?? []).find((task) => sameTaskRecord(task, selectedTask)) || null;
};
