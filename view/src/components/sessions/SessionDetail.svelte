<script lang="ts">
  import { sessionStatus } from '../../lib/sessionOutcome';
  import SessionActions from './SessionActions.svelte';
  import SessionEvidence from './SessionEvidence.svelte';
  import SessionMeta from './SessionMeta.svelte';
  import SessionOrphan from './SessionOrphan.svelte';
  import type { Session } from '../../lib/types';
  import './sessionDetail.css';

  export let session: Session;
  export let kind = 'closed';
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
  export let onResolveOrphan: (session: Session, status: string) => Promise<void> = async () => {};

  $: live = kind === 'live';
  $: orphan = kind === 'orphan';
  $: status = sessionStatus(session) || (live ? 'starting' : 'closed');
</script>

{#if orphan}
  <SessionOrphan {session} {onReleaseSession} {onResolveOrphan} />
{:else}
  <SessionMeta {session} {status} />
  <SessionEvidence {session} />
  <SessionActions {session} {live} {onControlSession} {onReleaseSession} />
  {#if session.result}
    <span class="session-result-chip" title={session.result.summary || ''}>
      result {session.result.outcome}
    </span>
  {/if}
  {#if session.result?.summary}
    <p class="session-message" title={session.result.summary}>{session.result.summary}</p>
  {:else if session.last_message}
    <p class="session-message">{session.last_message}</p>
  {/if}
  {#if session.blocking_reason}
    <p class="session-message">{session.blocking_reason}</p>
  {/if}
{/if}
