<script lang="ts">
  import { remoteHostLabel, remoteThreadTitle, sessionResumeLabel } from '../../lib/sessionDisplay';
  import type { Session } from '../../lib/types';

  export let session: Session;
  export let status: string;
</script>

<div class="session-meta">
  <span>{status}</span>
  <span>{session.visibility_mode || 'unknown'}</span>
  {#if session.resumable === false}
    <span
      class="session-role role-unresumable"
      title="This provider/backend cannot auto-resume this session"
    >
      not auto-resumable
    </span>
  {/if}
  {#if sessionResumeLabel(session)}
    <span title="Resume outcome the launcher recorded for this session">
      {sessionResumeLabel(session)}
    </span>
  {/if}
  {#if session.supersedes_claim_id}
    <span title="This session supersedes an earlier session for this task">
      supersedes {session.supersedes_claim_id}
    </span>
  {/if}
  {#if session.remote_control_url}
    <a href={session.remote_control_url} target="_blank" rel="noreferrer">Open session</a>
  {:else if session.operator_command}
    <code>{session.operator_command}</code>
  {:else if session.codex_thread_title || session.codex_thread_id}
    <code>{session.codex_thread_title || session.codex_thread_id}</code>
  {/if}
  {#if session.claim_id}
    <code>claim {session.claim_id}</code>
  {/if}
  {#if session.process_id}
    <code>pid {session.process_id}</code>
  {/if}
  {#if remoteThreadTitle(session)}
    <code>title {remoteThreadTitle(session)}</code>
  {/if}
  {#if remoteHostLabel(session)}
    <code>host {remoteHostLabel(session)}</code>
  {/if}
  {#if session.last_event}
    <span>{session.last_event}</span>
  {/if}
  {#if session.last_event_at}
    <span>event {new Date(session.last_event_at).toLocaleTimeString()}</span>
  {/if}
  {#if session.last_output_at}
    <span>output {new Date(session.last_output_at).toLocaleTimeString()}</span>
  {/if}
  {#if session.last_status_change_at}
    <span>status {new Date(session.last_status_change_at).toLocaleTimeString()}</span>
  {/if}
  {#if session.codex_thread_id}
    <code>thread {session.codex_thread_id}</code>
  {/if}
  {#if session.codex_turn_id}
    <code>turn {session.codex_turn_id}</code>
  {/if}
  {#if session.cursor_chat_id}
    <code>cursor {session.cursor_chat_id}</code>
  {/if}
  {#if session.background_id}
    <code>bg {session.background_id}</code>
  {/if}
  {#if session.log_path}
    <code>{session.log_path}</code>
  {/if}
</div>
