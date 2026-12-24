import type {
  AppInfo,
  BrowseResult,
  PickFolderResult,
  DependencyInput,
  Dependency,
  DependencyOverride,
  EffectiveConfig,
  EnvFileSuggestion,
  DiscoveredVariable,
  ImportResult,
  LinkedFileCandidate,
  ResolvedVariable,
  LogLine,
  LogStream,
  Profile,
  ProfileDiff,
  ProfileVariable,
  Me,
  Project,
  ProjectDetail,
  RequiredState,
  Service,
  ServiceInput,
  ServiceOverride,
  Settings,
  StartAllResult,
  StartPlan,
  ValidationReport,
  VariableMatrix,
  VariableStatus,
} from './types';
import { clearToken, getToken } from './auth';

/** Header required by the backend CSRF guard on every request. */
export const CSRF_HEADER = 'X-DevTakeoff';

/** Base URL for API calls. Empty = same origin (dev proxy / embedded server). */
const BASE = (import.meta.env.VITE_API_BASE as string | undefined) ?? '';

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly hint?: string;
  /** Present on 409 validation-blocking responses. */
  readonly report?: ValidationReport;

  constructor(status: number, code: string, message: string, hint?: string, report?: ValidationReport) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.hint = hint;
    this.report = report;
  }

  get isExecutionDisabled(): boolean {
    return this.status === 403 && this.code === 'EXECUTION_DISABLED';
  }

  get isValidationBlocked(): boolean {
    return this.status === 409;
  }

  get isUnauthenticated(): boolean {
    return this.status === 401;
  }

  /** Hosted demo refuses configuration changes. */
  get isReadOnlyDemo(): boolean {
    return this.code === 'READ_ONLY_DEMO';
  }

  get isRateLimited(): boolean {
    return this.status === 429 || this.code === 'RATE_LIMITED';
  }

  /** Team mode: the clone/sync host is not on the allow-list. */
  get isGitHostNotAllowed(): boolean {
    return this.code === 'GIT_HOST_NOT_ALLOWED';
  }

  /** Team mode: another clone is already running. */
  get isCloneBusy(): boolean {
    return this.code === 'CLONE_BUSY';
  }
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

function looksLikeReport(v: unknown): v is ValidationReport {
  return isRecord(v) && Array.isArray(v.issues) && typeof v.canLaunch === 'boolean';
}

/**
 * Turn a non-2xx response body into an ApiError. Accepts the contract envelope
 * `{error:{code,message,hint}}` and tolerates plain-text / unexpected bodies.
 */
export function parseApiError(status: number, statusText: string, body: string): ApiError {
  let parsed: unknown;
  try {
    parsed = body ? JSON.parse(body) : undefined;
  } catch {
    parsed = undefined;
  }
  if (isRecord(parsed) && isRecord(parsed.error)) {
    const e = parsed.error;
    const code = typeof e.code === 'string' && e.code ? e.code : `HTTP_${status}`;
    const message = typeof e.message === 'string' && e.message ? e.message : statusText || `Request failed (${status})`;
    const hint = typeof e.hint === 'string' && e.hint ? e.hint : undefined;
    // The 409 validation report may be nested under a few plausible keys.
    const candidates = [e.report, e.validation, e.details, e.data, parsed.report];
    const report = candidates.find(looksLikeReport);
    return new ApiError(status, code, message, hint, report);
  }
  const text = body && body.length < 300 && !body.trimStart().startsWith('<') ? body.trim() : '';
  return new ApiError(status, `HTTP_${status}`, text || statusText || `Request failed (${status})`);
}

// ---- Session mode ----
// Local mode authenticates with a bearer token and never sends cookies (other localhost
// servers can set cookies on the same host). Team mode is the opposite: a server-side
// session cookie (same-origin) and no bearer token. The app switches this on once
// /api/info says mode === 'team'.
let cookieSession = false;

/** Team mode: authenticate with the same-origin session cookie instead of a bearer token. */
export function setCookieSession(enabled: boolean): void {
  cookieSession = enabled;
}

// ---- Session (local API auth, bearer token) ----
// The token comes from the `#token=` link the server prints (see auth.ts). On 401
// we forget it and the app shows the "open the link in your terminal" screen.
type AuthListener = (err: ApiError) => void;
const authListeners = new Set<AuthListener>();

/** Subscribe to 401 UNAUTHENTICATED responses (and sign-out). Returns an unsubscribe function. */
export function onUnauthenticated(fn: AuthListener): () => void {
  authListeners.add(fn);
  return () => authListeners.delete(fn);
}

function notifyUnauthenticated(err: ApiError): void {
  if (!cookieSession) clearToken();
  authListeners.forEach((fn) => fn(err));
}

/** Forget the stored token on this browser and show the sign-in screen. */
export function signOut(): void {
  notifyUnauthenticated(new ApiError(401, 'SIGNED_OUT', 'Signed out.', 'Open DevTakeoff from the link printed in your terminal.'));
}

type Query = Record<string, string | number | boolean | undefined | null | (string | number)[]>;

export function buildQuery(q?: Query): string {
  if (!q) return '';
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(q)) {
    if (v === undefined || v === null || v === '') continue;
    if (Array.isArray(v)) v.forEach((x) => sp.append(k, String(x)));
    else sp.append(k, String(v));
  }
  const s = sp.toString();
  return s ? `?${s}` : '';
}

export interface RequestOptions {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  body?: unknown;
  query?: Query;
  signal?: AbortSignal;
}

export async function request<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { [CSRF_HEADER]: '1', Accept: 'application/json' };
  const token = cookieSession ? null : getToken();
  if (token) headers.Authorization = `Bearer ${token}`;
  let body: string | undefined;
  if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(opts.body);
  }
  let res: Response;
  try {
    res = await fetch(`${BASE}${path}${buildQuery(opts.query)}`, {
      method: opts.method ?? 'GET',
      headers,
      body,
      signal: opts.signal,
      // Local: auth is the bearer header; never send cookies (other localhost servers can set them).
      // Team: the session cookie, same origin only.
      credentials: cookieSession ? 'same-origin' : 'omit',
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
    throw new ApiError(0, 'NETWORK_ERROR', 'Cannot reach the DevTakeoff server.', 'Is the backend running? Start it with `devtakeoff` and reload.');
  }
  if (!res.ok) {
    const text = await res.text().catch(() => '');
    const err = parseApiError(res.status, res.statusText, text);
    if (res.status === 401) notifyUnauthenticated(err);
    throw err;
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  if (!text) return undefined as T;
  try {
    return JSON.parse(text) as T;
  } catch {
    throw new ApiError(res.status, 'BAD_RESPONSE', 'The server returned an unexpected response.');
  }
}

const p = (id: number) => `/api/projects/${id}`;

/** Add optional fields only when they have a value (keeps request bodies minimal). */
function withOpt<T extends object>(body: T, opt: Record<string, string | number | null | undefined>): T & Record<string, string | number> {
  const out: Record<string, unknown> = { ...(body as Record<string, unknown>) };
  for (const [k, v] of Object.entries(opt)) if (v !== undefined && v !== null && v !== '') out[k] = v;
  return out as T & Record<string, string | number>;
}
const enc = encodeURIComponent;

export interface CloneInput {
  url: string;
  ref?: string;
  name?: string;
  /** Personal access token for private repos; used for this request only. */
  token?: string;
}

/** Trim values and drop empty optional fields. */
function cleanClone(b: CloneInput): CloneInput {
  const out: CloneInput = { url: b.url.trim() };
  if (b.ref?.trim()) out.ref = b.ref.trim();
  if (b.name?.trim()) out.name = b.name.trim();
  if (b.token) out.token = b.token;
  return out;
}

export interface UploadBody {
  folder: string;
  name?: string;
  files: { path: string; content: string }[];
}

export const api = {
  health: () => request<{ ok: boolean }>('/health'),
  info: () => request<AppInfo>('/api/info'),
  /** Team mode: the signed-in person. 401 when there is no session. */
  me: () => request<Me>('/api/me'),
  /** Team mode: end the session. Not under /api. */
  logout: () => request<void>('/auth/logout', { method: 'POST' }),
  browse: (path?: string) => request<BrowseResult>('/api/fs/browse', { query: { path } }),
  /** Opens the OS folder chooser on this computer; resolves with path "" if cancelled. */
  pickFolder: (path?: string) =>
    request<PickFolderResult>('/api/fs/pick-folder', { method: 'POST', body: path ? { path } : {} }),

  // Projects
  listProjects: () => request<Project[]>('/api/projects'),
  importProject: (path: string, name?: string) =>
    request<Project>('/api/projects', { method: 'POST', body: name ? { path, name } : { path } }),
  /** Team mode: download a git repo into the person's workspace and analyze it. */
  cloneProject: (body: CloneInput) => request<Project>('/api/projects/clone', { method: 'POST', body: cleanClone(body) }),
  /** Team mode: add a project from files read in a folder on the person's own computer. */
  uploadProject: (body: UploadBody) => request<Project>('/api/projects/upload', { method: 'POST', body }),
  /** Team mode: replace a scanned project's files with a fresh scan of the folder. */
  rescanProject: (id: number, body: UploadBody) => request<Project>(`${p(id)}/rescan`, { method: 'POST', body }),
  /** Team mode: re-download a cloned project and re-analyze it. */
  syncProject: (id: number, body: { token?: string } = {}) =>
    request<Project>(`${p(id)}/sync`, { method: 'POST', body: body.token ? { token: body.token } : {} }),
  getProject: (id: number) => request<ProjectDetail>(p(id)),
  deleteProject: (id: number) => request<void>(p(id), { method: 'DELETE' }),
  analyze: (id: number) => request<Project>(`${p(id)}/analyze`, { method: 'POST' }),

  // Discovered variables
  listVariables: (id: number, filter?: { status?: VariableStatus | ''; q?: string }) =>
    request<DiscoveredVariable[]>(`${p(id)}/variables`, { query: filter }),
  patchVariable: (id: number, name: string, patch: { required?: RequiredState; secret?: boolean }) =>
    request<DiscoveredVariable>(`${p(id)}/variables/${enc(name)}`, { method: 'PATCH', body: patch }),

  // Profiles
  listProfiles: (id: number) => request<Profile[]>(`${p(id)}/profiles`),
  createProfile: (id: number, body: { name: string; envKey?: string; description?: string; copyFromId?: number }) =>
    request<Profile>(`${p(id)}/profiles`, { method: 'POST', body }),
  updateProfile: (id: number, pid: number, body: { name?: string; description?: string }) =>
    request<Profile>(`${p(id)}/profiles/${pid}`, { method: 'PUT', body }),
  deleteProfile: (id: number, pid: number) => request<void>(`${p(id)}/profiles/${pid}`, { method: 'DELETE' }),
  activateProfile: (id: number, pid: number) =>
    request<Project>(`${p(id)}/profiles/${pid}/activate`, { method: 'POST' }),
  listProfileVariables: (id: number, pid: number) =>
    request<ProfileVariable[]>(`${p(id)}/profiles/${pid}/variables`),
  setProfileVariable: (id: number, pid: number, name: string, value: string, secret?: boolean) =>
    request<ProfileVariable>(`${p(id)}/profiles/${pid}/variables/${enc(name)}`, {
      method: 'PUT',
      body: secret === undefined ? { value } : { value, secret },
    }),
  deleteProfileVariable: (id: number, pid: number, name: string) =>
    request<void>(`${p(id)}/profiles/${pid}/variables/${enc(name)}`, { method: 'DELETE' }),
  revealProfileVariable: (id: number, pid: number, name: string) =>
    request<{ value: string }>(`${p(id)}/profiles/${pid}/variables/${enc(name)}/reveal`),
  importEnv: (id: number, pid: number, body: { filePath?: string; content?: string; overwrite: boolean }) =>
    request<ImportResult>(`${p(id)}/profiles/${pid}/import`, { method: 'POST', body }),
  exportEnv: (id: number, pid: number, fileName: string, overwrite: boolean, allowTracked = false) =>
    request<{ path: string }>(`${p(id)}/profiles/${pid}/export`, {
      method: 'POST',
      body: allowTracked ? { fileName, confirm: true, overwrite, allowTracked: true } : { fileName, confirm: true, overwrite },
    }),
  diffProfiles: (id: number, left: number, right: number) =>
    request<ProfileDiff>(`${p(id)}/profiles/diff`, { query: { left, right } }),

  // Environments: effective config, overrides, matrix, suggestions
  effectiveConfig: (id: number, pid: number) => request<EffectiveConfig>(`${p(id)}/profiles/${pid}/effective-config`),
  getServiceOverride: (id: number, pid: number, sid: number) =>
    request<ServiceOverride>(`${p(id)}/profiles/${pid}/services/${sid}/override`),
  putServiceOverride: (id: number, pid: number, sid: number, body: ServiceOverride) =>
    request<ServiceOverride>(`${p(id)}/profiles/${pid}/services/${sid}/override`, { method: 'PUT', body }),
  deleteServiceOverride: (id: number, pid: number, sid: number) =>
    request<void>(`${p(id)}/profiles/${pid}/services/${sid}/override`, { method: 'DELETE' }),
  getDependencyOverride: (id: number, pid: number, did: number) =>
    request<DependencyOverride>(`${p(id)}/profiles/${pid}/dependencies/${did}/override`),
  putDependencyOverride: (id: number, pid: number, did: number, body: DependencyOverride) =>
    request<DependencyOverride>(`${p(id)}/profiles/${pid}/dependencies/${did}/override`, { method: 'PUT', body }),
  deleteDependencyOverride: (id: number, pid: number, did: number) =>
    request<void>(`${p(id)}/profiles/${pid}/dependencies/${did}/override`, { method: 'DELETE' }),
  resolved: (id: number, pid: number, q?: string) => request<ResolvedVariable[]>(`${p(id)}/profiles/${pid}/resolved`, { query: { q } }),
  revealResolved: (id: number, pid: number, name: string) =>
    request<{ value: string }>(`${p(id)}/profiles/${pid}/resolved/${enc(name)}/reveal`),
  setLinkedFiles: (id: number, pid: number, files: string[]) =>
    request<Profile>(`${p(id)}/profiles/${pid}/linked-files`, { method: 'PUT', body: { files } }),
  linkedFileCandidates: (id: number, pid: number) =>
    request<LinkedFileCandidate[]>(`${p(id)}/profiles/${pid}/linked-files/candidates`),
  variableMatrix: (id: number) => request<VariableMatrix>(`${p(id)}/variables/matrix`),
  envSuggestions: (id: number) => request<EnvFileSuggestion[]>(`${p(id)}/profiles/suggestions`),

  // Validation
  validate: (id: number, profileId?: number | null) =>
    request<ValidationReport>(`${p(id)}/validation`, { query: { profileId } }),

  // Services
  listServices: (id: number) => request<Service[]>(`${p(id)}/services`),
  createService: (id: number, body: ServiceInput) => request<Service>(`${p(id)}/services`, { method: 'POST', body }),
  updateService: (id: number, sid: number, body: ServiceInput) =>
    request<Service>(`${p(id)}/services/${sid}`, { method: 'PUT', body }),
  deleteService: (id: number, sid: number) => request<void>(`${p(id)}/services/${sid}`, { method: 'DELETE' }),
  /** `expectedHash` is the commandHash the user was shown; a mismatch returns 409 APPROVAL_STALE. */
  approveService: (id: number, sid: number, approved: boolean, profileId?: number | null, expectedHash?: string | null) =>
    request<Service>(`${p(id)}/services/${sid}/approve`, { method: 'POST', body: withOpt({ approved }, { profileId, expectedHash }) }),
  startService: (id: number, sid: number, profileId?: number | null) =>
    request<Service>(`${p(id)}/services/${sid}/start`, { method: 'POST', body: withOpt({ confirm: true }, { profileId }) }),
  stopService: (id: number, sid: number) => request<Service>(`${p(id)}/services/${sid}/stop`, { method: 'POST' }),
  restartService: (id: number, sid: number, profileId?: number | null) =>
    request<Service>(`${p(id)}/services/${sid}/restart`, { method: 'POST', body: withOpt({ confirm: true }, { profileId }) }),
  /** serviceIds is required: always the exact services the user confirmed. */
  startAll: (id: number, serviceIds: number[], profileId?: number | null) =>
    request<StartAllResult>(`${p(id)}/services/start-all`, { method: 'POST', body: withOpt({ confirm: true, serviceIds }, { profileId }) }),
  stopAll: (id: number) => request<Service[]>(`${p(id)}/services/stop-all`, { method: 'POST' }),
  plan: (id: number, serviceIds?: number[], profileId?: number | null) =>
    request<StartPlan>(`${p(id)}/services/plan`, {
      query: { serviceIds: serviceIds && serviceIds.length ? serviceIds.join(',') : undefined, profileId },
    }),

  // Dependencies
  listDependencies: (id: number) => request<Dependency[]>(`${p(id)}/dependencies`),
  createDependency: (id: number, body: DependencyInput) =>
    request<Dependency>(`${p(id)}/dependencies`, { method: 'POST', body }),
  updateDependency: (id: number, did: number, body: DependencyInput) =>
    request<Dependency>(`${p(id)}/dependencies/${did}`, { method: 'PUT', body }),
  deleteDependency: (id: number, did: number) => request<void>(`${p(id)}/dependencies/${did}`, { method: 'DELETE' }),
  checkDependency: (id: number, did: number) =>
    request<Dependency>(`${p(id)}/dependencies/${did}/check`, { method: 'POST' }),
  approveDependency: (id: number, did: number, approved: boolean, profileId?: number | null, expectedHash?: string | null) =>
    request<Dependency>(`${p(id)}/dependencies/${did}/approve`, { method: 'POST', body: withOpt({ approved }, { profileId, expectedHash }) }),
  startDependency: (id: number, did: number, profileId?: number | null) =>
    request<Dependency>(`${p(id)}/dependencies/${did}/start`, { method: 'POST', body: withOpt({ confirm: true }, { profileId }) }),

  // Logs
  logs: (
    id: number,
    q: { service?: string[]; q?: string; stream?: LogStream | ''; limit?: number; since?: number },
    signal?: AbortSignal,
  ) => request<LogLine[]>(`${p(id)}/logs`, { query: q, signal }),
  clearLogs: (id: number, service?: string) =>
    request<void>(`${p(id)}/logs`, { method: 'DELETE', query: { service } }),

  // Settings
  getSettings: (id: number) => request<Settings>(`${p(id)}/settings`),
  saveSettings: (id: number, s: Settings) => request<Settings>(`${p(id)}/settings`, { method: 'PUT', body: s }),
};

/**
 * EventSource can't send headers, so SSE uses a short-lived single-use ticket.
 * Call this on every (re)connect. In hosted mode (no auth) a failed ticket call
 * falls back to connecting without one.
 */
export async function withSseTicket(url: string, allowWithoutTicket = false): Promise<string> {
  try {
    const { ticket } = await request<{ ticket: string; expiresInSec: number }>('/api/sse-ticket', { method: 'POST' });
    if (!ticket) throw new ApiError(0, 'BAD_RESPONSE', 'The server returned no stream ticket.');
    return `${url}${url.includes('?') ? '&' : '?'}ticket=${encodeURIComponent(ticket)}`;
  } catch (err) {
    if (allowWithoutTicket && !(err instanceof ApiError && err.isUnauthenticated)) return url;
    throw err;
  }
}

export const sseUrls = {
  logs: (id: number, services?: string[]) => `${BASE}${p(id)}/logs/stream${buildQuery({ service: services })}`,
  events: (id: number) => `${BASE}${p(id)}/events`,
};

export const READ_ONLY_MESSAGE = 'Read-only demo — install DevTakeoff to change this';

/** Human-readable message for any thrown value (never includes request bodies). */
export function errorMessage(err: unknown): { message: string; hint?: string } {
  if (err instanceof ApiError) {
    if (err.isReadOnlyDemo) return { message: READ_ONLY_MESSAGE, hint: err.hint };
    return { message: err.message, hint: err.hint };
  }
  if (err instanceof Error) return { message: err.message };
  return { message: 'Something went wrong.' };
}
