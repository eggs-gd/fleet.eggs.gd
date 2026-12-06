/** Display helpers for sessions, orphans, provider errors and tool usage. */

import type { AnyRecord, ToolCall } from './types.ts';

export const providerErrorReason = (record?: AnyRecord | null): string =>
  record?.provider_error?.reason || '';

export const providerErrorDetail = (record?: AnyRecord | null): string =>
  record?.provider_error?.detail || '';

export const providerErrorKind = (record?: AnyRecord | null): string =>
  record?.provider_error?.kind || '';

export const providerErrorSuggestedAction = (record?: AnyRecord | null): string =>
  record?.provider_error?.suggested_action || '';

export const providerErrorRetryPolicy = (record?: AnyRecord | null): string =>
  record?.provider_error?.retry_policy || '';

export const sessionRoleClass = (session?: AnyRecord | null): string =>
  `session-role role-${session?.role || 'historical'}`;

export const sessionResumeLabel = (session?: AnyRecord | null): string => {
  if (!session?.resume_attempted) return '';
  if (session.resume_outcome === 'resumed') return 'resumed prior session';
  if (session.resume_outcome === 'fallback_new') return 'resume failed, started new session';
  return 'resume in progress';
};

export const remoteThreadTitle = (record?: AnyRecord | null): string =>
  record?.codex_thread_title || record?.thread_title || '';

export const remoteHostLabel = (record?: AnyRecord | null): string =>
  record?.host_name || record?.host_id || '';

export const codexRemoteInstruction = (record?: AnyRecord | null): string => {
  const title =
    remoteThreadTitle(record) ||
    record?.task_ref ||
    record?.task_id ||
    record?.thread_id ||
    record?.codex_thread_id ||
    '';
  const host = remoteHostLabel(record);
  const project = record?.repository || record?.project_id || '';
  return [
    'Open Codex Remote',
    host ? `host ${host}` : '',
    project ? `project ${project}` : '',
    title ? `thread ${title}` : ''
  ]
    .filter(Boolean)
    .join(' · ');
};

export const orphanRecoveryLabel = (orphan?: AnyRecord | null): string => {
  const state = orphan?.execution_state || 'orphaned';
  if (state === 'resumable') return 'orphaned but resumable';
  if (state === 'dead' || state === 'terminal') return 'orphaned and dead';
  if (state === 'unknown') return 'unknown provider capability';
  return state;
};

export const orphanCapabilitySummary = (orphan?: AnyRecord | null): string => {
  const caps = orphan?.capabilities;
  if (!caps) return '';
  return [
    `detect ${caps.can_detect_running_session || 'unknown'}`,
    `resume ${caps.can_resume_session || 'unknown'}`,
    `query ${caps.can_query_thread_status || 'unknown'}`,
    `link ${caps.can_show_app_visible_link || 'unknown'}`,
    `input ${caps.can_accept_operator_input || 'unknown'}`,
    `terminal ${caps.can_confirm_terminal_outcome || 'unknown'}`
  ].join(' · ');
};

export const executionIdentity = (record?: AnyRecord | null): string[] =>
  [
    remoteThreadTitle(record) ? `title ${remoteThreadTitle(record)}` : '',
    remoteHostLabel(record) ? `host ${remoteHostLabel(record)}` : '',
    record?.claim_id ? `claim ${record.claim_id}` : '',
    record?.process_id ? `pid ${record.process_id}` : '',
    record?.thread_id ? `thread ${record.thread_id}` : '',
    record?.codex_thread_id ? `thread ${record.codex_thread_id}` : '',
    record?.cursor_chat_id ? `cursor ${record.cursor_chat_id}` : '',
    record?.session_id && record.session_id !== record.thread_id
      ? `session ${record.session_id}`
      : '',
    record?.turn_id ? `turn ${record.turn_id}` : '',
    record?.codex_turn_id ? `turn ${record.codex_turn_id}` : '',
    record?.log_path ? record.log_path : ''
  ].filter(Boolean);

export const toolUsage = (record?: AnyRecord | null) => record?.tool_usage || null;

export const toolUsageWarning = (record?: AnyRecord | null): string =>
  record?.tool_usage?.warning || record?.tool_warning || '';

export const toolUsageHasMissing = (record?: AnyRecord | null): boolean => {
  const missing = record?.tool_usage?.missing;
  return Array.isArray(missing) && missing.length > 0;
};

export const toolUsageProfiles = (record?: AnyRecord | null): string[] => {
  const profiles = record?.tool_usage?.profiles;
  return Array.isArray(profiles) ? profiles : [];
};

export const toolUsageRequired = (record?: AnyRecord | null): string[] => {
  const required = record?.tool_usage?.required;
  return Array.isArray(required) ? required : [];
};

export const toolUsageUsed = (record?: AnyRecord | null): ToolCall[] => {
  const used = record?.tool_usage?.used;
  return Array.isArray(used) ? used : [];
};

export const toolUsageMissing = (record?: AnyRecord | null): string[] => {
  const missing = record?.tool_usage?.missing;
  return Array.isArray(missing) ? missing : [];
};

// One chip per required tool: "missing X" when unmet, "req X" when observed.
// Do not also render a separate missing list — that produced "req X missing X".
export const formatRequiredToolChip = (tool: string, record?: AnyRecord | null): string => {
  if (!tool) return '';
  return toolUsageMissing(record).includes(tool) ? `missing ${tool}` : `req ${tool}`;
};

export const formatToolCall = (call?: ToolCall | null): string => {
  if (!call?.name) return '';
  const when = call.called_at ? new Date(call.called_at).toLocaleTimeString() : '';
  const bits = [call.name, call.status, when].filter(Boolean);
  return bits.join(' · ');
};

export async function copyText(value: string | null | undefined): Promise<void> {
  if (!value) return;
  await navigator.clipboard?.writeText(value);
}
