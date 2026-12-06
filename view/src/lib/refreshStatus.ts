/** What the refresh indicator shows. */

/** Delay before quiet background polls show a busy indicator (avoids 5s flash). */
export const REFRESH_BUSY_DELAY_MS = 320;

/** Fixed-width clock for the last-updated slot (tabular digits, padded fields). */
export const formatRefreshClock = (
  iso?: string | null,
  formatTime: (value: string) => string = (value) =>
    new Date(value).toLocaleTimeString(undefined, {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit'
    })
): string => {
  if (!iso) return '';
  try {
    return formatTime(iso) || '';
  } catch {
    return '';
  }
};

/**
 * Whether the refresh strip should show a busy affordance.
 * Manual refresh is immediate; auto-poll waits so fast polls stay visually quiet.
 */
export const shouldShowRefreshBusy = ({
  manual = false,
  elapsedMs = 0,
  delayMs = REFRESH_BUSY_DELAY_MS
}: { manual?: boolean; elapsedMs?: number; delayMs?: number } = {}): boolean =>
  Boolean(manual) || elapsedMs >= delayMs;

/** Stable labels for the dashboard auto-refresh strip (reserved-width UI). */
export const refreshStatusPresentation = ({
  refreshing = false,
  refreshError = '',
  lastRefreshAt = '',
  formatTime
}: {
  refreshing?: boolean;
  refreshError?: string;
  lastRefreshAt?: string;
  formatTime?: (value: string) => string;
} = {}) => {
  const updatedAt = lastRefreshAt || '';
  const clock = formatRefreshClock(updatedAt, formatTime);
  const updatedText = clock ? `Updated ${clock}` : '';
  return {
    label: refreshError ? `Auto-refresh failed: ${refreshError}` : 'Auto-refresh every 5s',
    warning: Boolean(refreshError),
    busy: Boolean(refreshing),
    busyLabel: 'Refreshing',
    updatedAt,
    updatedText
  };
};
