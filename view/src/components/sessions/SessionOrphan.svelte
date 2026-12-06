<script lang="ts">
  import { executionIdentity, orphanCapabilitySummary } from '../../lib/sessionDisplay';
  import type { Session } from '../../lib/types';

  export let session: Session;
  export let onReleaseSession: (
    session: Session,
    action: string,
    targetStatus: string
  ) => Promise<void> = async () => {};
  export let onResolveOrphan: (session: Session, status: string) => Promise<void> = async () => {};
</script>

<div class="session-meta">
  <span>{session.visibility_mode || 'unknown'}</span>
  {#each executionIdentity(session) as item (item)}
    <code>{item}</code>
  {/each}
  {#if session.last_activity_at}
    <span>last {new Date(session.last_activity_at).toLocaleString()}</span>
  {/if}
</div>
{#if orphanCapabilitySummary(session)}
  <p class="session-message" title={session.capabilities?.notes || ''}>
    {orphanCapabilitySummary(session)}
  </p>
{/if}
<div class="session-actions">
  {#each ['blocked', 'needs_rework', 'todo', 'done'] as nextStatus (nextStatus)}
    <button type="button" on:click={() => onResolveOrphan(session, nextStatus)}>
      {nextStatus}
    </button>
  {/each}
  {#if session.claim_id}
    <button
      type="button"
      on:click={() =>
        onReleaseSession(
          {
            claim_id: session.claim_id,
            execution_status: session.execution_state || 'orphaned',
            status: session.execution_state || 'orphaned'
          },
          'release',
          'needs_review'
        )}
    >
      Release claim
    </button>
  {/if}
</div>
