import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../api/client';

export const REVEAL_MS = 30_000;

/**
 * Holds secret values revealed on explicit request, in memory only, and hides
 * each again after REVEAL_MS. Everything is cleared when the environment or the
 * data `version` changes (save, env-file-changed reload) and on unmount.
 * A per-name generation counter drops a reveal response if the name was hidden
 * (or everything was cleared) after the request started. Values are never logged.
 */
export function useReveal(projectId: number, profileId: number | null, version = 0) {
  const [revealed, setRevealed] = useState<Record<string, string>>({});
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
  const gen = useRef(new Map<string, number>());
  const epoch = useRef(0);

  const bump = (name: string) => gen.current.set(name, (gen.current.get(name) ?? 0) + 1);

  const hide = useCallback((name: string) => {
    bump(name);
    const t = timers.current.get(name);
    if (t) clearTimeout(t);
    timers.current.delete(name);
    setRevealed((r) => {
      if (!(name in r)) return r;
      const next = { ...r };
      delete next[name];
      return next;
    });
  }, []);

  const reveal = useCallback(
    async (name: string) => {
      if (!profileId) return;
      bump(name);
      const myGen = gen.current.get(name);
      const myEpoch = epoch.current;
      // Resolved reveal works for any source (shell, file or local).
      const { value } = await api.revealResolved(projectId, profileId, name);
      if (gen.current.get(name) !== myGen || epoch.current !== myEpoch) return; // hidden or cleared meanwhile
      setRevealed((r) => ({ ...r, [name]: value }));
      const old = timers.current.get(name);
      if (old) clearTimeout(old);
      timers.current.set(
        name,
        setTimeout(() => hide(name), REVEAL_MS),
      );
      return true;
    },
    [projectId, profileId, hide],
  );

  useEffect(() => {
    const map = timers.current;
    return () => {
      epoch.current += 1;
      map.forEach((t) => clearTimeout(t));
      map.clear();
      setRevealed({});
    };
  }, [projectId, profileId, version]);

  return { revealed, reveal, hide };
}
