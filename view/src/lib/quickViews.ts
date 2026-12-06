import { isOperatorAssignee } from './operator.ts';
import { operatorPause } from './taskDisplay.ts';
import type { Task } from './types.ts';

/** One entry of the sidebar's task views, with how many tasks it would show. */
export interface QuickView {
  id: string;
  label: string;
  icon: string;
  count: number;
}

/** The views the sidebar offers over every task, in display order. */
export function quickViews(tasks: Task[]): QuickView[] {
  const count = (keep: (task: Task) => boolean) => tasks.filter(keep).length;
  const withStatus = (status: string) => count((task) => task.status === status);
  return [
    { id: 'all', label: 'All tasks', icon: 'folder', count: tasks.length },
    {
      id: 'mine',
      label: 'Assigned to me',
      icon: 'users',
      count: count((task) => isOperatorAssignee(task.assignee))
    },
    {
      id: 'attention',
      label: 'Needs attention',
      icon: 'help-circle',
      count: count(
        (task) =>
          task.status === 'blocked' || task.status === 'needs_review' || operatorPause(task).waiting
      )
    },
    { id: 'blocked', label: 'Blocked', icon: 'x-circle', count: withStatus('blocked') },
    { id: 'review', label: 'In review', icon: 'check-circle', count: withStatus('needs_review') },
    { id: 'done', label: 'Done', icon: 'checks-circle', count: withStatus('done') },
    { id: 'archived', label: 'Archived', icon: 'folder', count: withStatus('archived') }
  ];
}
