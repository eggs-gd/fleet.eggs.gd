import assert from 'node:assert/strict';
import { beforeEach, test } from 'node:test';
import { get } from 'svelte/store';

import type { Task } from '../lib/types.ts';
import { actionError, data, loadData } from './board.ts';
import {
  closeCreateTask,
  closeTask,
  creatingTask,
  createError,
  draft,
  dropTaskOnMilestone,
  editError,
  openCreateTask,
  openTask,
  patchTask,
  saveCreatedTask,
  saveTaskDetails,
  saving,
  selectedTask,
  transitionTask
} from './tasks.ts';

const PATH = 'Work/demo/tasks/DEMO-1.md';
const todo = (extra: Partial<Task> = {}): Task => ({
  path: PATH,
  id: 'DEMO-1',
  status: 'todo',
  priority: 5,
  assignee: 'owner',
  project_id: 'demo',
  ...extra
});

type Sent = { method: string; body: Record<string, unknown> };

/** Stands in for the server: answers each write with `reply` and records what was sent. */
function serve(reply: (sent: Sent) => Response) {
  const sent: Sent[] = [];
  globalThis.fetch = async (_url, init) => {
    const entry = { method: String(init?.method), body: JSON.parse(String(init?.body ?? 'null')) };
    sent.push(entry);
    return reply(entry);
  };
  return sent;
}

const ok = (body: unknown) => new Response(JSON.stringify(body));
const refuse = (message: string) =>
  new Response(JSON.stringify({ error: message }), { status: 409 });
const board = (...tasks: Task[]) => data.set({ tasks, orphaned_tasks: [] });
const tasksOnBoard = () => get(data)?.tasks as Task[];

beforeEach(() => {
  data.set(null);
  selectedTask.set(null);
  creatingTask.set(false);
  actionError.set('');
  editError.set('');
  createError.set('');
  saving.set(false);
});

test('a patch is sent for the task path and the board shows the answer', async () => {
  board(todo());
  const sent = serve(() => ok(todo({ priority: 1 })));

  const result = await patchTask(PATH, { priority: 1 });

  assert.deepEqual(sent, [{ method: 'PATCH', body: { path: PATH, priority: 1 } }]);
  assert.equal(result.priority, 1);
  assert.equal(tasksOnBoard()[0].priority, 1);
});

test('a patch keeps the fields the operator asked for when the server omits them', async () => {
  board(todo());
  serve(() => ok({ path: PATH, id: 'DEMO-1' }));

  await patchTask(PATH, { status: 'doing', assignee: 'agent', project: 'other' });

  const task = tasksOnBoard()[0];
  assert.equal(task.status, 'doing');
  assert.equal(task.assignee, 'agent');
  assert.equal(task.project, 'other');
  assert.equal(task.project_id, 'other');
});

test('a refused patch throws the server message and leaves the board alone', async () => {
  board(todo());
  serve(() => refuse('status change not allowed'));

  await assert.rejects(patchTask(PATH, { status: 'done' }), /status change not allowed/);

  assert.equal(tasksOnBoard()[0].status, 'todo');
});

test('moving a task out of doing clears its orphan notice', async () => {
  data.set({
    tasks: [todo({ status: 'doing' })],
    orphaned_tasks: [{ task_path: PATH }, { task_path: 'Work/demo/tasks/DEMO-2.md' }]
  });
  serve(() => ok(todo({ status: 'blocked' })));

  await patchTask(PATH, { status: 'blocked' });

  assert.deepEqual(get(data)?.orphaned_tasks, [{ task_path: 'Work/demo/tasks/DEMO-2.md' }]);
});

test('a card button moves the task at once and keeps it when the server agrees', async () => {
  board(todo());
  serve(() => ok(todo({ status: 'doing' })));

  await transitionTask(tasksOnBoard()[0], 'doing');

  assert.equal(tasksOnBoard()[0].status, 'doing');
  assert.equal(get(actionError), '');
});

test('a card button move the server refuses is rolled back and explained', async () => {
  board(todo());
  serve(() => refuse('slot is taken'));

  await transitionTask(tasksOnBoard()[0], 'doing');

  assert.equal(tasksOnBoard()[0].status, 'todo');
  assert.equal(get(actionError), 'slot is taken');
});

test('a move the workflow does not allow never reaches the server', async () => {
  board(todo());
  const sent = serve(() => ok({}));

  await transitionTask(tasksOnBoard()[0], 'done');
  await transitionTask(todo({ path: '' }), 'doing');
  await transitionTask(tasksOnBoard()[0], '');

  assert.equal(sent.length, 0);
  assert.equal(tasksOnBoard()[0].status, 'todo');
});

test('the status rules the server published decide what is allowed', async () => {
  data.set({ tasks: [todo()], status_transitions: { todo: ['done'] } });
  const sent = serve(() => ok(todo({ status: 'done' })));

  await transitionTask(tasksOnBoard()[0], 'doing');
  await transitionTask(tasksOnBoard()[0], 'done');

  assert.equal(sent.length, 1);
  assert.equal(sent[0].body.status, 'done');
});

test('opening a task fills the form from it and closing forgets the error', () => {
  editError.set('stale');

  openTask(todo({ priority: 2, body: 'text' }));
  assert.equal(get(selectedTask)?.id, 'DEMO-1');
  assert.equal(get(draft).priority, 2);
  assert.equal(get(draft).body, 'text');
  assert.equal(get(editError), '');

  editError.set('again');
  closeTask();
  assert.equal(get(selectedTask), null);
  assert.equal(get(editError), '');
});

test('the create form and the edit modal never open together', () => {
  openTask(todo());

  openCreateTask();
  assert.equal(get(selectedTask), null);
  assert.equal(get(creatingTask), true);

  createError.set('x');
  closeCreateTask();
  assert.equal(get(creatingTask), false);
  assert.equal(get(createError), '');
});

test('saving sends the draft with the operator as comment author and closes the modal', async () => {
  board(todo());
  openTask(tasksOnBoard()[0]);
  draft.update((value) => ({ ...value, priority: 1, comment: ' done ' }));
  const sent = serve(() => ok(todo({ priority: 1 })));

  await saveTaskDetails();

  assert.equal(sent.length, 1);
  assert.equal(sent[0].body.path, PATH);
  assert.equal(sent[0].body.priority, 1);
  assert.equal(sent[0].body.comment, 'done');
  assert.equal(sent[0].body.comment_author, 'owner');
  assert.equal(get(selectedTask), null);
  assert.equal(get(saving), false);
});

test('a blocked task cannot go to review without a comment', async () => {
  board(todo({ status: 'blocked' }));
  openTask(tasksOnBoard()[0]);
  draft.update((value) => ({ ...value, status: 'needs_review' }));
  const sent = serve(() => ok({}));

  await saveTaskDetails();

  assert.equal(sent.length, 0);
  assert.match(get(editError), /review comment/);
  assert.equal(get(selectedTask)?.id, 'DEMO-1', 'the modal stays open');
});

test('a refused save keeps the modal open with the reason', async () => {
  board(todo());
  openTask(tasksOnBoard()[0]);
  serve(() => refuse('version conflict'));

  await saveTaskDetails();

  assert.equal(get(editError), 'version conflict');
  assert.equal(get(selectedTask)?.id, 'DEMO-1');
  assert.equal(get(saving), false);
});

test('saving with nothing open, or while a save runs, sends nothing', async () => {
  const sent = serve(() => ok({}));

  await saveTaskDetails();
  board(todo());
  openTask(tasksOnBoard()[0]);
  saving.set(true);
  await saveTaskDetails();

  assert.equal(sent.length, 0);
});

test('a created task lands on the board and opens for editing', async () => {
  board();
  openCreateTask();
  const sent = serve(() => ok(todo({ id: 'DEMO-7', path: 'Work/demo/tasks/DEMO-7.md' })));

  await saveCreatedTask({ title: 'New one' });

  assert.deepEqual(sent, [{ method: 'POST', body: { title: 'New one' } }]);
  assert.equal(tasksOnBoard().length, 1);
  assert.equal(get(creatingTask), false);
  assert.equal(get(selectedTask)?.id, 'DEMO-7');
});

test('a refused create keeps the form open with the reason', async () => {
  board();
  openCreateTask();
  serve(() => refuse('title is required'));

  await saveCreatedTask({});

  assert.equal(get(createError), 'title is required');
  assert.equal(get(creatingTask), true);
  assert.equal(tasksOnBoard().length, 0);
});

test('dropping a task on its own milestone does nothing, elsewhere it moves it', async () => {
  board(todo({ milestone: 'v1' }));
  const sent = serve(() => ok(todo({ milestone: 'v2' })));

  await dropTaskOnMilestone(PATH, 'v1');
  assert.equal(sent.length, 0);

  await dropTaskOnMilestone(PATH, 'v2');
  assert.deepEqual(sent, [{ method: 'PATCH', body: { path: PATH, milestone: 'v2' } }]);
  assert.equal(tasksOnBoard()[0].milestone, 'v2');
});

test('a refused drop is shown on the work area', async () => {
  board(todo());
  serve(() => refuse('milestone is closed'));

  await dropTaskOnMilestone(PATH, 'v2');

  assert.equal(get(actionError), 'milestone is closed');
});

test('a refresh that no longer lists the open task closes it, one that does updates it', async () => {
  board(todo());
  openTask(tasksOnBoard()[0]);
  editError.set('old');

  globalThis.fetch = async () => ok({ tasks: [todo({ priority: 9 })] });
  await loadData();
  assert.equal(get(selectedTask)?.priority, 9);

  globalThis.fetch = async () => ok({ tasks: [] });
  await loadData();
  assert.equal(get(selectedTask), null);
  assert.equal(get(editError), '');
});
