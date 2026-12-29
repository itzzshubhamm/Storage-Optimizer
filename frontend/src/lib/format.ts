export type ByteUnit = 'binary' | 'decimal';

export function formatBytes(bytes: number | null | undefined, unit: ByteUnit = 'binary', decimals = 1): string {
  if (bytes == null || isNaN(bytes) || bytes === 0) return '0 B';
  const k = unit === 'binary' ? 1024 : 1000;
  const sizes = unit === 'binary'
    ? ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
    : ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
  const i = Math.min(sizes.length - 1, Math.floor(Math.log(Math.abs(bytes)) / Math.log(k)));
  const val = bytes / Math.pow(k, i);
  return `${val.toFixed(i === 0 ? 0 : decimals)} ${sizes[i]}`;
}

export function truncateMiddle(path: string | null | undefined, maxLen = 48): string {
  if (!path) return '';
  if (path.length <= maxLen) return path;
  const keepStart = Math.ceil(maxLen * 0.38);
  const keepEnd = Math.floor(maxLen * 0.54);
  return `${path.slice(0, keepStart)}...${path.slice(path.length - keepEnd)}`;
}

export function formatDurationMs(ms: number | null | undefined): string {
  if (ms == null || isNaN(ms)) return '—';
  const totalSec = Math.max(0, Math.round(ms / 1000));
  if (totalSec < 60) return `${totalSec}s`;
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  return `${m}m ${s}s`;
}

export function formatDate(dateStr: string | null | undefined): string {
  if (!dateStr) return '—';
  const d = new Date(dateStr);
  if (isNaN(d.getTime())) return '—';
  return d.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' });
}

export function formatDateTime(dateStr: string | null | undefined): string {
  if (!dateStr) return '—';
  const d = new Date(dateStr);
  if (isNaN(d.getTime())) return '—';
  return d.toLocaleString('en-US', { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
}

export interface ParsedAuthError {
  code: string;
  label: string;
  message: string;
}

const AUTH_ERROR_LABELS: Record<string, string> = {
  not_configured: 'Configuration missing',
  unauthenticated: 'Sign-in required',
  invalid_credentials: 'Invalid credentials',
  email_not_confirmed: 'Email not confirmed',
  account_disabled: 'Account disabled',
  session_expired: 'Session expired',
  invalid_refresh_token: 'Session expired',
  rate_limited: 'Rate limited',
  network_error: 'Network error',
  invalid_input: 'Invalid input',
  keyring_error: 'Keyring error',
  provider_error: 'Authentication error',
};

export function extractErrorMessage(err: unknown): string {
  if (err instanceof Error) return err.message;
  if (typeof err === 'string') return err;
  if (err && typeof err === 'object' && 'message' in err) {
    return String((err as { message: unknown }).message);
  }
  return 'An unexpected error occurred.';
}

export function parseAuthError(err: unknown): ParsedAuthError {
  const raw = extractErrorMessage(err);
  // Backend auth errors format as: auth[<code>]: <message>
  const match = raw.match(/auth\[([a-z_]+)\]:\s*(.*)/i);
  if (match) {
    const code = match[1].toLowerCase();
    return {
      code,
      label: AUTH_ERROR_LABELS[code] || 'Authentication error',
      message: match[2] || raw,
    };
  }
  return {
    code: 'provider_error',
    label: 'Authentication error',
    message: raw,
  };
}

export function parseSizeToBytes(value: string, unitLabel: string): number | null {
  const trimmed = value.trim();
  if (!trimmed) return null;
  const num = Number(trimmed);
  if (!isFinite(num) || num < 0) return null;
  switch (unitLabel) {
    case 'KB':
      return Math.round(num * 1024);
    case 'MB':
      return Math.round(num * 1024 * 1024);
    case 'GB':
      return Math.round(num * 1024 * 1024 * 1024);
    default:
      return Math.round(num);
  }
}

export function minSizeKeyToBytes(key: string): number {
  switch (key) {
    case '1MB':
      return 1024 * 1024;
    case '10MB':
      return 10 * 1024 * 1024;
    case '100MB':
      return 100 * 1024 * 1024;
    default:
      return 1;
  }
}
