<script lang="ts">
  import { sessionAllowsOperatorRelease } from '../../lib/sessionHistory';
  import type { Session } from '../../lib/types';

  export let session: Session;
  export let live = false;
  export let onControlSession: (
    session: Session,
    action: string,
    input?: string
  ) => Promise<void> = async () => {};
  export let onReleaseSession: (
    session: Session,
    action: string,
    targetStatus: string
  ) => Promise<void> = async () => {};
</script>

{#if live && session.provider_controllable && session.agent === 'codex'}
  <div class="session-actions">
    <button
      type="button"
      on:click={() =>
        onControlSession(session, 'continue', 'Continue from the current Fleet task context.')}
    >
      Continue
    </button>
    <button type="button" on:click={() => onControlSession(session, 'interrupt')}>
      Interrupt
    </button>
    <button
      type="button"
      on:click={() => {
        if (!window.confirm('Cancel this session?')) return;
        onControlSession(session, 'cancel');
      }}
    >
      Cancel
    </button>
  </div>
{:else if sessionAllowsOperatorRelease(session)}
  <div class="session-actions">
    <button type="button" on:click={() => onReleaseSession(session, 'release', 'needs_review')}>
      Release → review
    </button>
    <button type="button" on:click={() => onReleaseSession(session, 'release', 'needs_rework')}>
      Release → rework
    </button>
    <button
      type="button"
      on:click={() => {
        if (!window.confirm('Mark this session dead?')) return;
        onReleaseSession(session, 'mark_dead', 'blocked');
      }}
    >
      Mark dead
    </button>
    <button
      type="button"
      on:click={() => onReleaseSession(session, 'mark_provider_unavailable', 'blocked')}
    >
      Provider unavailable
    </button>
    <button
      type="button"
      on:click={() => {
        if (!window.confirm('Cancel this session without provider control?')) return;
        onReleaseSession(session, 'cancel_without_provider_control', 'needs_rework');
      }}
    >
      Cancel without control
    </button>
  </div>
{/if}
