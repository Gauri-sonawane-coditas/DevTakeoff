import { useCallback, useEffect, useRef, useState } from 'react';
import { errorMessage } from '../api/client';

export interface Resource<T> {
  data: T | undefined;
  error: { message: string; hint?: string } | undefined;
  loading: boolean;
  reload: () => Promise<void>;
  setData: (updater: T | ((prev: T | undefined) => T | undefined)) => void;
}

/** Minimal data-fetching hook: loads on mount / when deps change, exposes reload. */
export function useResource<T>(loader: (() => Promise<T>) | null, deps: unknown[]): Resource<T> {
  const [data, setDataState] = useState<T | undefined>(undefined);
  const [error, setError] = useState<{ message: string; hint?: string } | undefined>();
  const [loading, setLoading] = useState<boolean>(loader !== null);
  const loaderRef = useRef(loader);
  loaderRef.current = loader;
  const gen = useRef(0);

  const reload = useCallback(async () => {
    const fn = loaderRef.current;
    if (!fn) return;
    const my = ++gen.current;
    setLoading(true);
    try {
      const d = await fn();
      if (my === gen.current) {
        setDataState(d);
        setError(undefined);
      }
    } catch (e) {
      if (my === gen.current) setError(errorMessage(e));
    } finally {
      if (my === gen.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
  }, deps);

  const setData = useCallback((u: T | ((prev: T | undefined) => T | undefined)) => {
    setDataState((prev) => (typeof u === 'function' ? (u as (p: T | undefined) => T | undefined)(prev) : u));
  }, []);

  return { data, error, loading, reload, setData };
}
