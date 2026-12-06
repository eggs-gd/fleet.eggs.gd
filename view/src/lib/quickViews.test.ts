import assert from 'node:assert/strict';
import test from 'node:test';

import { quickViews } from './quickViews.ts';
import type { Task } from './types.ts';

const task = (status: string, assignee = 'codex', extra: Partial<Task> = {}): Task => ({
  path: `Work/demo/${status}-${assignee}.md`,
  status,
  assignee,
  ...extra
});

const counts = (tasks: Task[]) =>
  Object.fromEntries(quickViews(tasks).map((view) => [view.id, view.count]));

test('the views come in the order the sidebar shows them', () => {
  assert.deepEqual(
    quickViews([]).map((view) => view.id),
    ['all', 'mine', 'attention', 'blocked', 'review', 'done', 'archived']
  );
});

test('an empty board counts nothing in every view', () => {
  assert.ok(quickViews([]).every((view) => view.count === 0));
});

test('each status view counts only its own status', () => {
  const tasks = [
    task('blocked'),
    task('blocked'),
    task('needs_review'),
    task('done'),
    task('archived'),
    task('todo')
  ];

  assert.deepEqual(counts(tasks), {
    all: 6,
    mine: 0,
    attention: 3,
    blocked: 2,
    review: 1,
    done: 1,
    archived: 1
  });
});

test('mine counts what is assigned to the operator, whichever the status', () => {
  const tasks = [task('todo', 'owner'), task('done', 'owner'), task('todo', 'codex')];

  assert.equal(counts(tasks).mine, 2);
});

test('a task paused for the operator needs attention even while it is doing', () => {
  const paused = task('doing', 'codex', {
    comments: [{ text: 'Waiting on operator input. Question: which branch?' }]
  } as unknown as Partial<Task>);

  assert.equal(counts([paused, task('doing')]).attention, 1);
});
