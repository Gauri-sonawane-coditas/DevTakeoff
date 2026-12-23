import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from 'react';
import { api, onUnauthenticated, READ_ONLY_MESSAGE } from '../api/client';
import type { AppInfo, Project } from '../api/types';

interface AppState {
  info: AppInfo | null;
  infoError: string | null;
  projects: Project[] | null;
  projectsError: string | null;
  reloadProjects: () => Promise<void>;
  executionEnabled: boolean;
  /** Set when the API answered 401: the user must open the link printed in the terminal. */
  authHint: string | null;
  /** True in hosted mode: secrets can't be stored or revealed. */
  secretsDisabled: boolean;
}

const Ctx = createContext<AppState | null>(null);

/** Shown on every control the hosted demo refuses with READ_ONLY_DEMO. */
export const READ_ONLY_REASON = READ_ONLY_MESSAGE;

export const HOSTED_REASON = "Hosted demo — services can't be started here. Run DevTakeoff on your laptop to launch services.";

export function AppProvider({ children }: { children: ReactNode }) {
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [infoError, setInfoError] = useState<string | null>(null);
  const [projects, setProjects] = useState<Project[] | null>(null);
  const [projectsError, setProjectsError] = useState<string | null>(null);
  const [authHint, setAuthHint] = useState<string | null>(null);

  useEffect(
    () =>
      onUnauthenticated((err) => {
        setAuthHint(err.hint ?? 'Open DevTakeoff from the link printed in your terminal.');
      }),
    [],
  );

  const reloadProjects = useCallback(async () => {
    try {
      setProjects(await api.listProjects());
      setProjectsError(null);
    } catch (e) {
      setProjectsError(e instanceof Error ? e.message : 'Failed to load projects');
      setProjects((p) => p ?? []);
    }
  }, []);

  useEffect(() => {
    api
      .info()
      .then((i) => {
        setInfo(i);
        setInfoError(null);
      })
      .catch((e: unknown) => {
        if (e instanceof Error && 'status' in e && (e as { status: number }).status === 401) return;
        setInfoError(e instanceof Error ? e.message : 'Cannot reach server');
      });
    void reloadProjects();
  }, [reloadProjects]);

  // Until /api/info answers, be conservative: execution disabled.
  const executionEnabled = info?.executionEnabled ?? false;

  return (
    <Ctx.Provider value={{ info, infoError, projects, projectsError, reloadProjects, executionEnabled, authHint, secretsDisabled: info?.mode === 'hosted' }}>
      {children}
    </Ctx.Provider>
  );
}

export function useApp(): AppState {
  const c = useContext(Ctx);
  if (!c) throw new Error('useApp outside AppProvider');
  return c;
}

/** Reason string for disabling execution/file-write controls, or undefined when allowed. */
export function useExecutionGuard(): string | undefined {
  const { info, executionEnabled } = useApp();
  if (executionEnabled) return undefined;
  if (!info) return 'Waiting for server information…';
  return HOSTED_REASON;
}

/**
 * Reason string for configuration changes the hosted demo refuses (READ_ONLY_DEMO),
 * or undefined when allowed. Setting non-secret local values is not covered.
 */
export function useReadOnlyGuard(): string | undefined {
  const { info } = useApp();
  return info?.mode === 'hosted' ? READ_ONLY_REASON : undefined;
}
