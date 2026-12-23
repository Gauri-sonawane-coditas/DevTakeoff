/**
 * Local API auth (v2): the server prints `http://127.0.0.1:<port>/#token=<token>`.
 * The fragment never reaches the server. On load we move the token into
 * localStorage (scoped to this exact origin, port included) and strip it from
 * the address bar, so it doesn't stay in history or get copied with the URL.
 * Every API call then sends `Authorization: Bearer <token>`.
 */
export const TOKEN_KEY = 'devtakeoff.token';

/** Token values are opaque; accept only URL-safe characters to keep headers clean. */
const TOKEN_RE = /^[A-Za-z0-9._~+/=-]{16,512}$/;

function storage(): Storage | null {
  try {
    return typeof window !== 'undefined' ? window.localStorage : null;
  } catch {
    return null; // storage disabled (privacy mode)
  }
}

export function getToken(): string | null {
  const v = storage()?.getItem(TOKEN_KEY) ?? null;
  return v && TOKEN_RE.test(v) ? v : null;
}

export function setToken(token: string): void {
  storage()?.setItem(TOKEN_KEY, token);
}

export function clearToken(): void {
  storage()?.removeItem(TOKEN_KEY);
}

/**
 * If the URL fragment carries `token=…`, store it and remove the fragment with
 * history.replaceState (no navigation, no new history entry). Returns true when
 * a token was captured.
 */
export function captureTokenFromLocation(loc: Location = window.location, hist: History = window.history): boolean {
  const hash = loc.hash.startsWith('#') ? loc.hash.slice(1) : loc.hash;
  if (!hash.includes('token=')) return false;
  const params = new URLSearchParams(hash);
  const token = params.get('token');
  // Always strip, even when the value is malformed, so it never lingers in the URL.
  hist.replaceState(hist.state, '', `${loc.pathname}${loc.search}`);
  if (!token || !TOKEN_RE.test(token)) return false;
  setToken(token);
  return true;
}
