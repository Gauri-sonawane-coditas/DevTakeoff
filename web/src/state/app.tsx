import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react';
import { api, onUnauthenticated, READ_ONLY_MESSAGE, setCookieSession } from '../api/client';
import type { AppInfo, Me, Project } from '../api/types';

interface AppState {
  info: AppInfo | null;
  infoError: string | null;
  projects: Project[] | null;
  projectsError: string | null;
  reloadProjects: () => Promise<void>;
  executionEnabled: boolean;
  /** Set when the API answered 401: the user must open the link printed in the terminal (local mode). */
  authHint: string | null;
  /** True when secrets can't be stored or revealed (hosted demo; team mode unless the server allows them). */
  secretsDisabled: boolean;
  /** Team mode: the signed-in person, once known. */
  me: Me | null;
  /** Team mode: there is no (valid) session, so the login page replaces the app. */
  loginRequired: boolean;
  /** Team mode: /api/info answered but the session isn't checked yet. */
  checkingSession: boolean;
}

const Ctx = createContext<AppState | null>(null);

/** Shown on every control the hosted demo refuses with READ_ONLY_DEMO. */
export const READ_ONLY_REASON = READ_ONLY_MESSAGE;

export const HOSTED_REASON = "Hosted demo — services can't be started here. Run DevTakeoff on your laptop to launch services.";
export const TEAM_REASON = "Services can't be started on the shared server — run DevTakeoff on your laptop to launch them.";

function isUnauthorized(e: unknown): boolean {
  return e instanceof Error && 'status' in e && (e as { status: number }).status === 401;
}

export function AppProvider({ children }: { children: ReactNode }) {
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [infoError, setInfoError] = useState<string | null>(null);
  const [projects, setProjects] = useState<Project[] | null>(null);
  const [projectsError, setProjectsError] = useState<string | null>(null);
  const [authHint, setAuthHint] = useState<string | null>(null);
  const [me, setMe] = useState<Me | null>(null);
  const [loginRequired, setLoginRequired] = useState(false);
  const teamRef = useRef(false);

  useEffect(
    () =>
      onUnauthenticated((err) => {
        // Team mode: a 401 (also an expired session later on) means "sign in again".
        if (teamRef.current) {
          setMe(null);
          setLoginRequired(true);
          return;
        }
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
    let cancelled = false;
    (async () => {
      let i: AppInfo | null = null;
      try {
        i = await api.info();
        if (cancelled) return;
        setInfo(i);
        setInfoError(null);
      } catch (e: unknown) {
        if (cancelled) return;
        if (!isUnauthorized(e)) setInfoError(e instanceof Error ? e.message : 'Cannot reach server');
      }
      if (i?.mode === 'team') {
        // Team mode: sign-in comes first; no project request until there is a session.
        teamRef.current = true;
        setCookieSession(true);
        try {
          const who = await api.me();
          if (cancelled) return;
          setMe(who);
          setLoginRequired(false);
        } catch (e) {
          if (cancelled) return;
          if (isUnauthorized(e)) setLoginRequired(true);
          else setInfoError(e instanceof Error ? e.message : 'Cannot reach server');
          return;
        }
      }
      await reloadProjects();
    })();
    return () => {
      cancelled = true;
    };
  }, [reloadProjects]);

  // Until /api/info answers, be conservative: execution disabled.
  const executionEnabled = info?.executionEnabled ?? false;
  const secretsDisabled = info?.secretsDisabled ?? info?.mode === 'hosted';
  // No page may load before /api/info says how to authenticate (and, in team mode, /api/me
  // confirms the session): its requests would go out without the session cookie and get a 401.
  const checkingSession = !loginRequired && !authHint && !infoError && (!info || (info.mode === 'team' && !me));

  return (
    <Ctx.Provider
      value={{ info, infoError, projects, projectsError, reloadProjects, executionEnabled, authHint, secretsDisabled, me, loginRequired, checkingSession }}
    >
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
  return info.mode === 'team' ? TEAM_REASON : HOSTED_REASON;
}

/**
 * Reason string for configuration changes the hosted demo refuses (READ_ONLY_DEMO),
 * or undefined when allowed. Setting non-secret local values is not covered.
 * Team mode is NOT read-only: people edit their own projects.
 */
export function useReadOnlyGuard(): string | undefined {
  const { info } = useApp();
  return info?.mode === 'hosted' ? READ_ONLY_REASON : undefined;
}
