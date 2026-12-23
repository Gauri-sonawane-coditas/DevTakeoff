import { useEffect, useRef, useState } from 'react';
import { connectSse, type SseHandlers } from '../api/sse';
import { withSseTicket } from '../api/client';
import { useApp } from '../state/app';

/**
 * React wrapper around connectSse. Handlers are read through a ref so callers
 * can pass inline closures without re-opening the stream. Pass url=null to disconnect.
 * Every (re)connect fetches a fresh single-use ticket (POST /api/sse-ticket); in
 * hosted mode, where no auth exists, a failed ticket call connects without one.
 */
export function useEventSource(url: string | null, handlers: SseHandlers): { connected: boolean } {
  const ref = useRef(handlers);
  ref.current = handlers;
  const [connected, setConnected] = useState(false);
  const hosted = useApp().info?.mode === 'hosted';
  const hostedRef = useRef(hosted);
  hostedRef.current = hosted;
  const events = Object.keys(handlers).sort().join(',');

  useEffect(() => {
    if (!url || typeof EventSource === 'undefined') return;
    const proxied: SseHandlers = {};
    for (const name of events.split(',').filter(Boolean)) {
      proxied[name] = (d) => ref.current[name]?.(d);
    }
    const conn = connectSse(() => withSseTicket(url, hostedRef.current), proxied, {
      onOpen: () => setConnected(true),
      onError: () => setConnected(false),
    });
    return () => {
      conn.close();
      setConnected(false);
    };
  }, [url, events]);

  return { connected };
}
