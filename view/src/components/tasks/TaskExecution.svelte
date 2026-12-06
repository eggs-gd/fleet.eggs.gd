<script lang="ts">
  import {
    execution,
    executionClass,
    executionReason,
    showExecutionSignal
  } from '../../lib/taskDisplay';
  import {
    codexRemoteInstruction,
    copyText,
    executionIdentity,
    providerErrorKind,
    providerErrorReason,
    providerErrorRetryPolicy,
    providerErrorSuggestedAction,
    toolUsageWarning
  } from '../../lib/sessionDisplay';
  import type { Task } from '../../lib/types';

  export let task: Task;
</script>

{#if showExecutionSignal(task)}
  <section class={`execution-detail ${executionClass(task)}`}>
    <span>Execution identity</span>
    <div class="session-meta">
      {#each executionIdentity(execution(task)) as item (item)}
        <code>{item}</code>
      {/each}
      {#if execution(task).backend}
        <span>{execution(task).backend}</span>
      {/if}
      {#if execution(task).last_event}
        <span>{execution(task).last_event}</span>
      {/if}
      {#if execution(task).last_activity_at}
        <span>last {new Date(execution(task).last_activity_at!).toLocaleString()}</span>
      {/if}
      {#if execution(task).last_event_at}
        <span>event {new Date(execution(task).last_event_at!).toLocaleString()}</span>
      {/if}
      {#if execution(task).last_output_at}
        <span>output {new Date(execution(task).last_output_at!).toLocaleString()}</span>
      {/if}
      {#if execution(task).last_status_change_at}
        <span>status {new Date(execution(task).last_status_change_at!).toLocaleString()}</span>
      {/if}
    </div>
    {#if execution(task).provider === 'codex' || execution(task).backend === 'codex-app-server'}
      <p>{codexRemoteInstruction(execution(task))}</p>
      <div class="session-actions">
        {#if execution(task).thread_id}
          <button type="button" on:click={() => copyText(execution(task).thread_id)}>
            Copy thread id
          </button>
        {/if}
        {#if execution(task).turn_id}
          <button type="button" on:click={() => copyText(execution(task).turn_id)}>
            Copy turn id
          </button>
        {/if}
        {#if execution(task).thread_title}
          <button type="button" on:click={() => copyText(execution(task).thread_title)}>
            Copy title
          </button>
        {/if}
      </div>
    {/if}
    {#if executionReason(task)}
      <p>{executionReason(task)}</p>
    {/if}
    {#if providerErrorReason(execution(task))}
      <section class="provider-error" aria-label="Provider error">
        <strong>{providerErrorKind(execution(task)) || 'provider_error'}</strong>
        <p>{providerErrorReason(execution(task))}</p>
        {#if providerErrorSuggestedAction(execution(task))}
          <p>{providerErrorSuggestedAction(execution(task))}</p>
        {/if}
        {#if providerErrorRetryPolicy(execution(task))}
          <p>Retry policy: {providerErrorRetryPolicy(execution(task))}</p>
        {/if}
      </section>
    {/if}
    {#if toolUsageWarning(execution(task))}
      <section class="tool-evidence" aria-label="Tool usage warning">
        <strong>Tool evidence</strong>
        <p class="tool-warning-text">{toolUsageWarning(execution(task))}</p>
      </section>
    {/if}
  </section>
{/if}

<style>
  .execution-detail {
    border: 1px solid var(--border);
    border-left-width: 3px;
    border-radius: var(--radius-sm);
    background: var(--surface-muted);
    margin: 0 0 var(--space-lg);
    padding: var(--space-lg);
  }

  .execution-detail p {
    margin: var(--space-md) 0 0;
    color: var(--text);
    line-height: 1.45;
  }

  .execution-live {
    border-left-color: var(--green);
    background: var(--green-soft);
  }

  .execution-waiting {
    border-left-color: var(--amber);
    background: var(--amber-soft);
  }

  .execution-complete {
    border-left-color: var(--blue);
    background: var(--blue-soft);
  }

  .execution-none {
    border-left-color: var(--border-strong);
  }

  .execution-orphaned,
  .execution-failed {
    border-left-color: var(--red);
    background: var(--red-soft);
  }

  .execution-detail > span {
    display: block;
    color: var(--text-muted);
    font-size: var(--text-sm);
    font-weight: 700;
    margin-bottom: var(--space-sm);
    text-transform: uppercase;
  }
</style>
