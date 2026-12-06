import assert from 'node:assert/strict';
import test from 'node:test';
import { get } from 'svelte/store';

import { actionError, error } from './board.ts';
import { controlSession, releaseSession, resolveOrphan } from './sessions.ts';

const session = { claim_id: 'claim-1' };
const orphan = { task_path: 'Work/demo/DEMO-1.md' };

/** The server refuses every write, as it does for a session that already ended. */
function refuseWrites(message: string) {
  globalThis.fetch = async () => new Response(JSON.stringify({ error: message }), { status: 409 });
}

const actions: Array<[string, () => Promise<void>]> = [
  ['control', () => controlSession(session, 'interrupt')],
  ['release', () => releaseSession(session)],
  ['resolve orphan', () => resolveOrphan(orphan, 'blocked')]
];

for (const [name, act] of actions) {
  test(`a refused ${name} is shown on the work area and leaves the page up`, async () => {
    error.set('');
    actionError.set('');
    refuseWrites('session is not running');

    await act();

    assert.equal(get(actionError), 'session is not running');
    assert.equal(get(error), '', 'error replaces the whole dashboard');
  });
}
