import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { connectSse } from './sse';
import { TOKEN_KEY } from './auth';
import { withSseTicket } from './client';

class FakeES {
  static CLOSED = 2;
  static instances: FakeES[] = [];
  url: string;
  readyState = 0;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  constructor(url: string) {
    this.url = url;
    FakeES.instances.push(this);
  }
  addEventListener() {}
  close() {
    this.closed = true;
    this.readyState = 2;
  }
}

beforeEach(() => {
  FakeES.instances = [];
  vi.stubGlobal('EventSource', FakeES);
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  localStorage.clear();
});

const flush = () => new Promise((r) => setTimeout(r, 0));

describe('connectSse with a URL factory', () => {
  it('calls the factory on every (re)connect and uses its URL', async () => {
    let n = 0;
    const factory = vi.fn(async () => `/api/projects/1/events?ticket=t${++n}`);
    const conn = connectSse(factory, {}, { maxBackoffMs: 5 });
    await flush();
    expect(factory).toHaveBeenCalledTimes(1);
    expect(FakeES.instances[0].url).toBe('/api/projects/1/events?ticket=t1');

    // A dropped stream reconnects through the factory with a fresh ticket.
    FakeES.instances[0].onerror?.();
    expect(FakeES.instances[0].closed).toBe(true);
    await new Promise((r) => setTimeout(r, 20));
    expect(factory).toHaveBeenCalledTimes(2);
    expect(FakeES.instances[1].url).toBe('/api/projects/1/events?ticket=t2');
    conn.close();
  });

  it('retries when the factory fails, and never opens after close', async () => {
    const factory = vi.fn().mockRejectedValueOnce(new Error('down')).mockResolvedValue('/x?ticket=ok');
    const conn = connectSse(factory, {}, { maxBackoffMs: 5 });
    await new Promise((r) => setTimeout(r, 30));
    expect(factory).toHaveBeenCalledTimes(2);
    expect(FakeES.instances).toHaveLength(1);
    conn.close();

    let resolve: (u: string) => void = () => {};
    const slow = vi.fn(() => new Promise<string>((r) => (resolve = r)));
    const conn2 = connectSse(slow, {});
    conn2.close();
    resolve('/late?ticket=z');
    await flush();
    expect(FakeES.instances).toHaveLength(1);
  });

  it('closes on bfcache pagehide and reopens with a new ticket on pageshow', async () => {
    let n = 0;
    const factory = vi.fn(async () => `/e?ticket=${++n}`);
    const conn = connectSse(factory, {});
    await flush();
    const hide = new Event('pagehide') as PageTransitionEvent;
    Object.defineProperty(hide, 'persisted', { value: true });
    window.dispatchEvent(hide);
    expect(FakeES.instances[0].closed).toBe(true);
    const show = new Event('pageshow') as PageTransitionEvent;
    Object.defineProperty(show, 'persisted', { value: true });
    window.dispatchEvent(show);
    await flush();
    expect(factory).toHaveBeenCalledTimes(2);
    expect(FakeES.instances[1].url).toBe('/e?ticket=2');
    conn.close();
  });
});

describe('withSseTicket', () => {
  it('POSTs /api/sse-ticket with the bearer token and appends ?ticket=', async () => {
    localStorage.setItem(TOKEN_KEY, 'b'.repeat(64));
    const fn = vi.fn(async () => new Response(JSON.stringify({ ticket: 'tk 1', expiresInSec: 30 }), { status: 200 }));
    vi.stubGlobal('fetch', fn);
    expect(await withSseTicket('/api/projects/1/events')).toBe('/api/projects/1/events?ticket=tk%201');
    expect(await withSseTicket('/api/projects/1/logs/stream?service=a')).toBe('/api/projects/1/logs/stream?service=a&ticket=tk%201');
    expect(fn).toHaveBeenCalledTimes(2);
    const [url, init] = fn.mock.calls[0] as unknown as [string, RequestInit & { headers: Record<string, string> }];
    expect(url).toBe('/api/sse-ticket');
    expect(init.method).toBe('POST');
    expect(init.headers.Authorization).toBe(`Bearer ${'b'.repeat(64)}`);
  });

  it('connects without a ticket in hosted mode when the ticket call fails, but not locally', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 500 })));
    expect(await withSseTicket('/e', true)).toBe('/e');
    await expect(withSseTicket('/e', false)).rejects.toBeTruthy();
  });
});
