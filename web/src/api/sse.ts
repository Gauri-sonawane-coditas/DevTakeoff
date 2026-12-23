export type SseHandlers = Record<string, (data: unknown) => void>;

export interface SseOptions {
  /** Called whenever the connection opens (including reconnects). */
  onOpen?: () => void;
  /** Called when the connection drops. */
  onError?: () => void;
  /** Max backoff between reconnect attempts. */
  maxBackoffMs?: number;
}

export interface SseConnection {
  close: () => void;
}

/** A fixed URL, or an async factory called before every (re)connect (e.g. to fetch a fresh ticket). */
export type SseUrl = string | (() => Promise<string>);

/**
 * Subscribe to a Server-Sent Events endpoint with automatic reconnect.
 * EventSource reconnects by itself on transient drops; when the browser gives
 * up (readyState CLOSED, e.g. after an HTTP error) we reconnect with backoff.
 * Payloads are JSON-decoded; malformed events are ignored.
 * When `url` is a factory it runs before every connect; if it rejects, we retry
 * with the same backoff.
 */
export function connectSse(url: SseUrl, handlers: SseHandlers, opts: SseOptions = {}): SseConnection {
  const maxBackoff = opts.maxBackoffMs ?? 15000;
  let es: EventSource | null = null;
  let closed = false;
  let attempt = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  // Bumped whenever the current attempt is abandoned (close, pagehide), so a
  // late URL factory result never opens a stale stream.
  let generation = 0;
  let connecting = false;

  const retry = () => {
    if (closed) return;
    const delay = Math.min(maxBackoff, 1000 * 2 ** attempt++);
    timer = setTimeout(open, delay);
  };

  const open = () => {
    if (closed || es || connecting) return;
    const gen = generation;
    if (typeof url === 'string') {
      attach(url);
      return;
    }
    connecting = true;
    url().then(
      (resolved) => {
        connecting = false;
        if (closed || gen !== generation) return;
        attach(resolved);
      },
      () => {
        connecting = false;
        if (closed || gen !== generation) return;
        opts.onError?.();
        retry();
      },
    );
  };

  const attach = (resolved: string) => {
    // No cookies: auth for streams is the ticket in the URL (or none in hosted mode).
    es = new EventSource(resolved, { withCredentials: false });
    es.onopen = () => {
      attempt = 0;
      opts.onOpen?.();
    };
    es.onerror = () => {
      opts.onError?.();
      // A ticket is single-use: when the browser gives up, or would retry the
      // same URL, open a fresh connection through the factory instead.
      if (es && !closed && (es.readyState === EventSource.CLOSED || typeof url !== 'string')) {
        es.close();
        es = null;
        retry();
      }
    };
    for (const [event, fn] of Object.entries(handlers)) {
      es.addEventListener(event, (ev) => {
        const raw = (ev as MessageEvent<string>).data;
        let data: unknown;
        try {
          data = raw ? JSON.parse(raw) : undefined;
        } catch {
          return;
        }
        fn(data);
      });
    }
  };
  open();

  // Chrome keeps recently left pages in the back/forward cache with their
  // EventSource connections open. Browsers allow only 6 HTTP/1.1 connections
  // per host, so a few reloads would block every later request. Close the
  // stream while the page is hidden in that cache and reopen it on return.
  const onPageHide = (ev: PageTransitionEvent) => {
    if (!ev.persisted) return;
    if (timer) clearTimeout(timer);
    generation++;
    connecting = false;
    es?.close();
    es = null;
  };
  const onPageShow = (ev: PageTransitionEvent) => {
    if (!ev.persisted || closed || es || connecting) return;
    attempt = 0;
    open();
  };
  window.addEventListener('pagehide', onPageHide);
  window.addEventListener('pageshow', onPageShow);

  return {
    close: () => {
      closed = true;
      generation++;
      if (timer) clearTimeout(timer);
      window.removeEventListener('pagehide', onPageHide);
      window.removeEventListener('pageshow', onPageShow);
      es?.close();
      es = null;
    },
  };
}
