/** Same heuristic as the backend (docs/ARCHITECTURE.md › Security rules). */
export const SECRET_NAME_RE = /(secret|password|passwd|pwd|token|api[_-]?key|private|credential|auth)/i;

export function looksSecret(name: string): boolean {
  return SECRET_NAME_RE.test(name);
}

export const MASK = '••••••';

/** The server replaces URL passwords in displayed values with this (postgres://shop:••••@host/db). */
export const URL_PASSWORD_MASK = '••••';

/** True when a displayed value had a URL password masked by the server (reveal returns the full value). */
export function hasMaskedPassword(value: string | null | undefined): boolean {
  return typeof value === 'string' && value.includes(URL_PASSWORD_MASK);
}
