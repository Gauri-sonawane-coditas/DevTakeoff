import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TOKEN_KEY, captureTokenFromLocation, getToken } from './auth';
import { api, onUnauthenticated, signOut } from './client';

const TOKEN = 'a'.repeat(64);

function mockFetch(status: number, body: unknown) {
  const fn = vi.fn().mockImplementation(async () => new Response(JSON.stringify(body), { status }));
  vi.stubGlobal('fetch', fn);
  return fn;
}

beforeEach(() => {
  localStorage.clear();
  window.history.replaceState(null, '', '/');
});
afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

describe('local auth token', () => {
  it('captures #token= into localStorage and strips it from the URL', () => {
    window.history.replaceState(null, '', `/p/1?x=1#token=${TOKEN}`);
    const replace = vi.spyOn(window.history, 'replaceState');
    expect(captureTokenFromLocation()).toBe(true);
    expect(localStorage.getItem(TOKEN_KEY)).toBe(TOKEN);
    expect(replace).toHaveBeenCalledTimes(1);
    expect(window.location.hash).toBe('');
    expect(window.location.href).not.toContain(TOKEN);
    expect(window.location.pathname + window.location.search).toBe('/p/1?x=1');
    replace.mockRestore();
  });

  it('strips a malformed token without storing it, and ignores other hashes', () => {
    window.history.replaceState(null, '', '/#token=<script>');
    expect(captureTokenFromLocation()).toBe(false);
    expect(window.location.hash).toBe('');
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull();

    window.history.replaceState(null, '', '/how-it-works#install');
    expect(captureTokenFromLocation()).toBe(false);
    expect(window.location.hash).toBe('#install');
  });

  it('sends Authorization: Bearer on API calls when a token is stored', async () => {
    localStorage.setItem(TOKEN_KEY, TOKEN);
    const fn = mockFetch(200, []);
    await api.listProjects();
    const init = fn.mock.calls[0][1] as RequestInit & { headers: Record<string, string> };
    expect(init.headers.Authorization).toBe(`Bearer ${TOKEN}`);
    expect(init.credentials).toBe('omit');
  });

  it('sends no Authorization header without a token', async () => {
    const fn = mockFetch(200, []);
    await api.listProjects();
    expect((fn.mock.calls[0][1] as { headers: Record<string, string> }).headers.Authorization).toBeUndefined();
  });

  it('clears the token and notifies on 401', async () => {
    localStorage.setItem(TOKEN_KEY, TOKEN);
    mockFetch(401, { error: { code: 'UNAUTHENTICATED', message: 'No session' } });
    const seen = vi.fn();
    const off = onUnauthenticated(seen);
    await expect(api.listProjects()).rejects.toMatchObject({ status: 401 });
    off();
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull();
    expect(getToken()).toBeNull();
    expect(seen).toHaveBeenCalledTimes(1);
  });

  it('sign out clears the token and shows the sign-in screen', () => {
    localStorage.setItem(TOKEN_KEY, TOKEN);
    const seen = vi.fn();
    const off = onUnauthenticated(seen);
    signOut();
    off();
    expect(localStorage.getItem(TOKEN_KEY)).toBeNull();
    expect(seen).toHaveBeenCalledTimes(1);
  });
});
