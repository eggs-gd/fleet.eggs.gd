import assert from 'node:assert/strict';
import { afterEach, beforeEach, mock, test } from 'node:test';
import { get } from 'svelte/store';

import {
  actionError,
  attentionTasks,
  data,
  error,
  lastRefreshAt,
  liveSessions,
  loadData,
  onStateLoaded,
  readyTodoCount,
  refreshBusy,
  refreshError,
  requestManualRefresh,
  startPolling
} from './board.ts';
import { refreshMs } from './layout.ts';

const snapshot = (extra: Record<string, unknown> = {}) => ({
  tasks: [{ path: 'Work/demo/DEMO-1.md', status: 'todo' }],
  ...extra
});

/** Serves one /api/state answer and counts the requests that reached it. */
function serve(body: unknown, status = 200) {
  const calls = { count: 0 };
  globalThis.fetch = async () => {
    calls.count += 1;
    return new Response(JSON.stringify(body), { status });
  };
  return calls;
}

beforeEach(() => {
  data.set(null);
  error.set('');
  refreshError.set('');
  actionError.set('');
  lastRefreshAt.set('');
  refreshBusy.set(false);
});

afterEach(() => mock.timers.reset());

test('a loaded snapshot replaces the old one and clears every error', async () => {
  error.set('old');
  refreshError.set('old');
  actionError.set('old');
  serve(snapshot());

  await loadData();

  assert.equal(get(data)?.tasks.length, 1);
  assert.equal(get(error), '');
  assert.equal(get(refreshError), '');
  assert.equal(get(actionError), '');
  assert.notEqual(get(lastRefreshAt), '');
  assert.equal(get(refreshBusy), false);
});

test('a snapshot that lists one task twice keeps one copy', async () => {
  serve({
    tasks: [
      { path: 'Work/demo/DEMO-1.md', status: 'backlog' },
      { path: 'Work/demo/DEMO-1.md', status: 'todo' }
    ]
  });

  await loadData();

  const tasks = get(data)?.tasks;
  assert.equal(tasks.length, 1);
  assert.equal(tasks[0].status, 'todo');
});

test('listeners see the new snapshot before it replaces the current one', async () => {
  serve(snapshot({ marker: 'new' }));
  const seen: Array<[unknown, unknown]> = [];
  onStateLoaded((next) => seen.push([next.marker, get(data)?.marker]));

  await loadData();

  assert.deepEqual(seen, [['new', undefined]]);
});

test('with no snapshot yet a failed load replaces the whole dashboard', async () => {
  serve({}, 503);

  await loadData();

  assert.equal(get(error), 'Failed to load Fleet state (503)');
  assert.equal(get(refreshError), '');
  assert.equal(get(refreshBusy), false);
});

test('once a snapshot exists a failed load keeps it and only flags the refresh', async () => {
  serve(snapshot());
  await loadData();
  serve({}, 500);

  await loadData();

  assert.equal(get(data)?.tasks.length, 1, 'the last good snapshot stays on screen');
  assert.equal(get(error), '');
  assert.equal(get(refreshError), 'Failed to load Fleet state (500)');
});

test('a network failure is reported the same way', async () => {
  globalThis.fetch = async () => {
    throw new Error('connection refused');
  };

  await loadData();

  assert.equal(get(error), 'connection refused');
});

test('overlapping loads send one request', async () => {
  const calls = serve(snapshot());

  await Promise.all([loadData(), loadData(), requestManualRefresh()]);

  assert.equal(calls.count, 1);
});

test('a manual refresh shows busy at once, a poll only after a delay', async () => {
  mock.timers.enable({ apis: ['setTimeout'] });
  let release: (response: Response) => void = () => {};
  globalThis.fetch = () => new Promise<Response>((resolve) => (release = resolve));

  const manual = loadData({ manual: true });
  assert.equal(get(refreshBusy), true);
  release(new Response(JSON.stringify(snapshot())));
  await manual;
  assert.equal(get(refreshBusy), false);

  const poll = loadData();
  assert.equal(get(refreshBusy), false, 'a fast poll must not flash the menu');
  mock.timers.tick(400);
  assert.equal(get(refreshBusy), true, 'a slow poll raises it');
  release(new Response(JSON.stringify(snapshot())));
  await poll;
  assert.equal(get(refreshBusy), false);
});

test('polling loads on the chosen interval and stops when told to', async () => {
  mock.timers.enable({ apis: ['setInterval'] });
  const calls = serve(snapshot());
  refreshMs.set(1000);

  const stop = startPolling();
  mock.timers.tick(1000);
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(calls.count, 1);

  stop();
  mock.timers.tick(5000);
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(calls.count, 1, 'a stopped poller stays quiet');
});

test('changing the interval restarts the timer', async () => {
  mock.timers.enable({ apis: ['setInterval'] });
  const calls = serve(snapshot());
  refreshMs.set(1000);
  const stop = startPolling();

  refreshMs.set(4000);
  mock.timers.tick(1000);
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(calls.count, 0, 'the old interval is gone');
  mock.timers.tick(3000);
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(calls.count, 1);
  stop();
});

test('what waits on the operator is listed blocked first after paused, review last', () => {
  data.set({
    tasks: [
      { path: 'a', status: 'needs_review' },
      { path: 'b', status: 'blocked' },
      { path: 'c', status: 'doing' }
    ]
  });

  assert.deepEqual(
    get(attentionTasks).map((task) => task.path),
    ['b', 'a']
  );
});

test('only launchable todo tasks count as ready', () => {
  data.set({
    tasks: [
      { path: 'a', status: 'todo', launch_evaluation: { outcome: 'launchable' } },
      { path: 'b', status: 'todo', launch_evaluation: { outcome: 'blocked' } },
      { path: 'c', status: 'doing', launch_evaluation: { outcome: 'launchable' } }
    ]
  });

  assert.equal(get(readyTodoCount), 1);
});

test('live sessions are the running ones followed by orphans', () => {
  data.set({
    runtime_sessions: [
      { claim_id: 'run', status: 'running' },
      { claim_id: 'gone', status: 'completed' }
    ],
    orphaned_tasks: [{ task_path: 'Work/demo/DEMO-2.md' }]
  });

  const live = get(liveSessions);

  assert.equal(live.length, 2);
  assert.equal(live[0].claim_id, 'run');
  assert.equal(live[1].task_path, 'Work/demo/DEMO-2.md');
});
