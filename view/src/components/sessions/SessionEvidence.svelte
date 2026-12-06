<script lang="ts">
  import {
    codexRemoteInstruction,
    copyText,
    formatRequiredToolChip,
    formatToolCall,
    providerErrorKind,
    providerErrorReason,
    providerErrorRetryPolicy,
    providerErrorSuggestedAction,
    remoteThreadTitle,
    toolUsageMissing,
    toolUsageProfiles,
    toolUsageRequired,
    toolUsageUsed,
    toolUsageWarning
  } from '../../lib/sessionDisplay';
  import type { Session } from '../../lib/types';

  export let session: Session;
</script>

{#if session.tool_usage}
  <section class="tool-evidence" aria-label="Tool usage evidence">
    <strong>Tool evidence</strong>
    {#if toolUsageProfiles(session).length}
      <div class="session-meta">
        {#each toolUsageProfiles(session) as profile (profile)}
          <span>profile {profile}</span>
        {/each}
      </div>
    {/if}
    <div class="session-meta">
      {#each toolUsageRequired(session) as tool (tool)}
        <span class:tool-missing={toolUsageMissing(session).includes(tool)}>
          {formatRequiredToolChip(tool, session)}
        </span>
      {:else}
        <span>no required tools</span>
      {/each}
      {#each toolUsageUsed(session) as call (formatToolCall(call))}
        <code title={call.summary || call.source || ''}>{formatToolCall(call)}</code>
      {/each}
    </div>
    {#if toolUsageWarning(session)}
      <p class="session-message tool-warning-text">{toolUsageWarning(session)}</p>
    {/if}
  </section>
{/if}
{#if session.agent === 'codex'}
  <p class="session-message">{codexRemoteInstruction(session)}</p>
  <div class="session-actions">
    {#if session.codex_thread_id}
      <button type="button" on:click={() => copyText(session.codex_thread_id)}>
        Copy thread id
      </button>
    {/if}
    {#if session.codex_turn_id}
      <button type="button" on:click={() => copyText(session.codex_turn_id)}>Copy turn id</button>
    {/if}
    {#if remoteThreadTitle(session)}
      <button type="button" on:click={() => copyText(remoteThreadTitle(session))}>
        Copy title
      </button>
    {/if}
  </div>
{/if}
{#if session.operator_command}
  <p class="session-message">Resume: <code>{session.operator_command}</code></p>
{/if}
{#if session.capabilities?.notes}
  <p class="session-message">{session.capabilities.notes}</p>
{/if}
{#if providerErrorReason(session)}
  <section class="provider-error" aria-label="Provider error">
    <strong>{providerErrorKind(session) || 'provider_error'}</strong>
    <p>{providerErrorReason(session)}</p>
    {#if providerErrorSuggestedAction(session)}
      <p>{providerErrorSuggestedAction(session)}</p>
    {/if}
    {#if providerErrorRetryPolicy(session)}
      <p>Retry policy: {providerErrorRetryPolicy(session)}</p>
    {/if}
  </section>
{/if}
