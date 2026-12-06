import { apiFetch, readApiError } from '../lib/api.ts';
import { operatorAssignee } from '../lib/operator.ts';
import type { AnyRecord, Session } from '../lib/types';
import { actionError, loadData } from './board.ts';
import { patchTask } from './tasks.ts';

/** Operator actions on running (or orphaned) agent sessions. */

/** A failed action is shown on the work area; the dashboard stays up. */
async function runSessionAction(action: () => Promise<void>) {
  try {
    actionError.set('');
    await action();
  } catch (err: any) {
    actionError.set(err.message);
  }
}

async function sendControl(session: Session, action: string, input = '', targetStatus = '') {
  const payload: AnyRecord = { claim_id: session.claim_id, action, input };
  if (targetStatus) payload.target_status = targetStatus;
  const response = await apiFetch('/api/sessions/control', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  });
  if (!response.ok) throw new Error(await readApiError(response));
  await loadData();
}

export async function controlSession(
  session: Session,
  action: string,
  input = '',
  targetStatus = ''
) {
  await runSessionAction(() => sendControl(session, action, input, targetStatus));
}

export async function releaseSession(
  session: Session,
  action = 'release',
  targetStatus = 'needs_review'
) {
  await runSessionAction(() => sendControl(session, action, '', targetStatus));
}

/** Settles a task whose runtime session vanished, as blocked or by moving it on. */
export async function resolveOrphan(orphan: AnyRecord, status: string) {
  const path = orphan.task_path;
  if (!path) return;
  await runSessionAction(async () => {
    await patchTask(path, {
      status,
      comment:
        status === 'blocked'
          ? `Marked blocked from orphaned runtime state: ${orphan.blocking_reason || orphan.reason || 'runtime session is not active'}`
          : `Resolved orphaned runtime state by moving task to ${status}.`,
      comment_author: operatorAssignee
    });
    await loadData();
  });
}
