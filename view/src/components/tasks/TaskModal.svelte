<script lang="ts">
  import { tick } from 'svelte';
  import { blockedReason, launchReason } from '../../lib/taskDisplay';
  import { focusDialog } from '../../lib/dialog';
  import TaskComments from './TaskComments.svelte';
  import TaskExecution from './TaskExecution.svelte';
  import TaskFields from './TaskFields.svelte';
  import { draftIsDirty, emptyTaskDraft, type TaskDraft } from '../../lib/taskDraft';
  import type { Project, Task, Workspace } from '../../lib/types';

  export let task: Task;
  export let workspaces: Workspace[] = [];
  export let projects: Project[] = [];
  export let statuses: string[] = [];
  export let assignees: string[] = [];
  export let draft: TaskDraft = emptyTaskDraft();
  export let saving = false;
  export let editError = '';
  export let onSave: () => Promise<void> = async () => {};
  export let onClose: () => void = () => {};

  let commentField: HTMLTextAreaElement;

  function resizeCommentField() {
    if (!commentField) {
      return;
    }
    commentField.style.height = 'auto';
    commentField.style.height = `${commentField.scrollHeight}px`;
  }

  // Grow on typing/paste and when an existing longer draft is restored.
  $: (draft.comment, tick().then(resizeCommentField));

  function requestClose() {
    if (saving) return;
    if (draftIsDirty(task, draft) && !window.confirm('Discard unsaved changes to this task?'))
      return;
    onClose();
  }

  function closeFromBackdrop(event: MouseEvent) {
    if (event.target === event.currentTarget) requestClose();
  }
</script>

<section class="modal-backdrop" role="presentation" on:click={closeFromBackdrop}>
  <div
    class="task-modal"
    role="dialog"
    aria-modal="true"
    aria-labelledby="task-title"
    tabindex="-1"
    use:focusDialog={requestClose}
  >
    <header>
      <div>
        <p class="eyebrow">{task.ref || task.type}</p>
        <h2 id="task-title">{task.title}</h2>
      </div>
      <div class="task-modal-actions">
        <button type="button" class="primary-action" disabled={saving} on:click={onSave}>
          {saving ? 'Saving…' : 'Save Task'}
        </button>
        <button type="button" disabled={saving} on:click={requestClose}>Close</button>
      </div>
    </header>

    <TaskFields {task} bind:draft {workspaces} {projects} {statuses} {assignees} />

    {#if launchReason(task)}
      <section class="launch-detail">
        <span>Launch evaluation</span>
        <p>{launchReason(task)}</p>
      </section>
    {/if}

    <TaskExecution {task} />

    {#if blockedReason(task)}
      <section class="blocked-detail">
        <span>Needs you</span>
        <p>{blockedReason(task)}</p>
      </section>
    {/if}

    <TaskComments comments={task.comments} />

    <label class="body-editor comment-editor">
      <span>
        Add Review Comment
        {#if task.status === 'blocked' && draft.status === 'needs_review'}
          <em>(required for blocked → needs_review)</em>
        {/if}
      </span>
      <textarea
        bind:this={commentField}
        bind:value={draft.comment}
        rows="3"
        class="comment-input"
        placeholder={task.status === 'blocked' && draft.status === 'needs_review'
          ? 'Why is this blocked task ready for review without re-running?'
          : 'What should the next worker fix?'}
        on:input={resizeCommentField}></textarea>
    </label>

    <label class="body-editor">
      <span>Description</span>
      <textarea bind:value={draft.body} rows="18"></textarea>
    </label>

    {#if editError}
      <p class="edit-error">{editError}</p>
    {/if}

    <footer>
      <code>{task.relative_path}</code>
    </footer>
  </div>
</section>

<style>
  .comment-editor textarea.comment-input {
    min-height: calc(1.4em * 3 + 20px);
    height: auto;
    max-height: min(40vh, 280px);
    overflow-y: auto;
    resize: none;
    line-height: 1.4;
    field-sizing: content;
  }

  .launch-detail {
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    background: var(--surface-muted);
    margin: 0 0 var(--space-lg);
    padding: var(--space-lg);
  }

  .launch-detail span {
    display: block;
    color: var(--text-muted);
    font-size: var(--text-sm);
    font-weight: 700;
    margin-bottom: var(--space-sm);
    text-transform: uppercase;
  }

  .launch-detail p {
    margin: 0;
  }

  .blocked-detail {
    border: 1px solid var(--error-border);
    border-radius: var(--radius-sm);
    background: var(--red-soft);
    margin: 0 0 var(--space-lg);
    padding: var(--space-lg);
  }

  .blocked-detail span {
    display: block;
    color: var(--red-text);
    font-size: var(--text-sm);
    font-weight: 700;
    margin-bottom: var(--space-sm);
    text-transform: uppercase;
  }

  .blocked-detail p {
    margin: 0;
    color: var(--red-text);
    line-height: 1.45;
  }
</style>
