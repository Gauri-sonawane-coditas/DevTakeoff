import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, CSRF_HEADER, api, buildQuery, onUnauthenticated, parseApiError } from './client';

function mockFetch(status: number, body: unknown, statusText = '') {
  const text = typeof body === 'string' ? body : JSON.stringify(body);
  const fn = vi.fn().mockImplementation(async () => new Response(status === 204 ? null : text, { status, statusText }));
  vi.stubGlobal('fetch', fn);
  return fn;
}

afterEach(() => vi.unstubAllGlobals());

describe('api client', () => {
  it('sends the CSRF header and JSON body on every request', async () => {
    const fn = mockFetch(200, { id: 1, name: 'shop' });
    await api.importProject('/code/shop');
    const [url, init] = fn.mock.calls[0];
    expect(url).toBe('/api/projects');
    expect(init.method).toBe('POST');
    expect(init.headers[CSRF_HEADER]).toBe('1');
    expect(init.headers['Content-Type']).toBe('application/json');
    expect(JSON.parse(init.body)).toEqual({ path: '/code/shop' });
    expect(init.credentials).toBe('omit');
  });

  it('sends the CSRF header on GETs too', async () => {
    const fn = mockFetch(200, []);
    await api.listProjects();
    expect(fn.mock.calls[0][1].headers[CSRF_HEADER]).toBe('1');
  });

  it('parses the error envelope into ApiError', async () => {
    mockFetch(403, { error: { code: 'EXECUTION_DISABLED', message: 'Execution is disabled', hint: 'Run locally' } });
    const err = await api.startService(1, 2).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    const e = err as ApiError;
    expect(e.status).toBe(403);
    expect(e.code).toBe('EXECUTION_DISABLED');
    expect(e.message).toBe('Execution is disabled');
    expect(e.hint).toBe('Run locally');
    expect(e.isExecutionDisabled).toBe(true);
  });

  it('extracts a ValidationReport from a 409', () => {
    const report = { profileId: 1, errors: 1, warnings: 0, canLaunch: false, issues: [{ severity: 'error', code: 'MISSING_REQUIRED', message: 'x', hint: '' }] };
    const e = parseApiError(409, 'Conflict', JSON.stringify({ error: { code: 'VALIDATION_FAILED', message: 'Fix errors', report } }));
    expect(e.isValidationBlocked).toBe(true);
    expect(e.report?.issues).toHaveLength(1);
  });

  it('falls back gracefully for non-JSON bodies', () => {
    const e = parseApiError(502, 'Bad Gateway', '<html>oops</html>');
    expect(e.code).toBe('HTTP_502');
    expect(e.message).toBe('Bad Gateway');
  });

  it('notifies listeners on 401 UNAUTHENTICATED', async () => {
    mockFetch(401, { error: { code: 'UNAUTHENTICATED', message: 'No session', hint: 'Open DevTakeoff from the link printed in your terminal.' } });
    const seen = vi.fn();
    const off = onUnauthenticated(seen);
    await api.listProjects().catch(() => undefined);
    off();
    expect(seen).toHaveBeenCalledTimes(1);
    expect(seen.mock.calls[0][0].hint).toMatch(/link printed/);
  });

  it('returns undefined for 204', async () => {
    mockFetch(204, '');
    await expect(api.deleteProject(3)).resolves.toBeUndefined();
  });

  it('maps network failures to NETWORK_ERROR', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('Failed to fetch')));
    const e = (await api.info().catch((x: unknown) => x)) as ApiError;
    expect(e.code).toBe('NETWORK_ERROR');
  });

  it('sends allowTracked only when asked', async () => {
    const fn = mockFetch(200, { path: '/p/.env.qa' });
    await api.exportEnv(1, 2, '.env.qa', false);
    expect(JSON.parse(fn.mock.calls[0][1].body)).toEqual({ fileName: '.env.qa', confirm: true, overwrite: false });
    await api.exportEnv(1, 2, '.env.qa', false, true);
    expect(JSON.parse(fn.mock.calls[1][1].body).allowTracked).toBe(true);
  });

  it('sends profileId, serviceIds and expectedHash where the security contract needs them', async () => {
    const fn = mockFetch(200, { order: [], services: [] });
    const body = (i: number) => JSON.parse(fn.mock.calls[i][1].body);
    await api.restartService(1, 2, 3);
    expect(body(0)).toEqual({ confirm: true, profileId: 3 });
    await api.startAll(1, [4, 5], 3);
    expect(body(1)).toEqual({ confirm: true, serviceIds: [4, 5], profileId: 3 });
    await api.approveService(1, 2, true, 3, 'h-abc');
    expect(body(2)).toEqual({ approved: true, profileId: 3, expectedHash: 'h-abc' });
    await api.approveDependency(1, 9, true, 3, 'h-dep');
    expect(body(3)).toEqual({ approved: true, profileId: 3, expectedHash: 'h-dep' });
    await api.startDependency(1, 9, 3);
    expect(body(4)).toEqual({ confirm: true, profileId: 3 });
    await api.approveService(1, 2, false);
    expect(body(5)).toEqual({ approved: false });
  });

  it('builds repeated query params and skips empties', () => {
    expect(buildQuery({ service: ['a', 'b'], q: '', limit: 10, x: undefined })).toBe('?service=a&service=b&limit=10');
  });
});
