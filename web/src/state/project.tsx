import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import { api, ApiError, sseUrls } from '../api/client';
import type { EffectiveConfig, EnvFileChangedEvent, Profile, ProjectDetail, Service, ServiceRuntime, StatusEvent } from '../api/types';
import { withEffective, type LiveService } from '../lib/env';
import { useEventSource } from '../hooks/useEventSource';
import { useToast } from './toast';
import { StartConfirmDialog, type StartRequest } from '../components/StartConfirmDialog';

interface ProjectState {
  projectId: number;
  detail: ProjectDetail | null;
  detailError: string | null;
  reloadDetail: () => Promise<void>;
  profiles: Profile[];
  reloadProfiles: () => Promise<void>;
  activeProfile: Profile | null;
  activateProfile: (pid: number) => Promise<void>;
  /** Live services with the active environment's effective command/port/enabled applied. */
  services: LiveService[] | null;
  servicesError: string | null;
  /** Base (shared) service config, without environment overrides. Use for editing. */
  baseServices: Service[] | null;
  effective: EffectiveConfig | null;
  reloadEffective: () => Promise<void>;
  reloadServices: () => Promise<void>;
  upsertService: (s: Service) => void;
  applyStatus: (ev: StatusEvent) => void;
  stale: boolean;
  analyzing: boolean;
  analyze: () => Promise<void>;
  /** Open the confirmation dialog that gates every service start. */
  requestStart: (req: StartRequest) => void;
  eventsConnected: boolean;
  /** Bumped whenever a linked env file changes on disk: refetch resolved values, matrix, validation. */
  envVersion: number;
  bumpEnvVersion: () => void;
}

const Ctx = createContext<ProjectState | null>(null);

function isStatusEvent(d: unknown): d is StatusEvent {
  return typeof d === 'object' && d !== null && typeof (d as StatusEvent).service === 'string' && typeof (d as StatusEvent).runtime === 'object';
}

export function ProjectProvider({ projectId, children }: { projectId: number; children: ReactNode }) {
  const toast = useToast();
  const [detail, setDetail] = useState<ProjectDetail | null>(null);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [rawServices, setServices] = useState<Service[] | null>(null);
  const [effective, setEffective] = useState<EffectiveConfig | null>(null);
  const [servicesError, setServicesError] = useState<string | null>(null);
  const [staleEvent, setStaleEvent] = useState(false);
  const [analyzing, setAnalyzing] = useState(false);
  const [startReq, setStartReq] = useState<StartRequest | null>(null);
  const [envVersion, setEnvVersion] = useState(0);
  const bumpEnvVersion = useCallback(() => setEnvVersion((v) => v + 1), []);

  const reloadDetail = useCallback(async () => {
    try {
      const d = await api.getProject(projectId);
      setDetail(d);
      setDetailError(null);
      if (!d.stale) setStaleEvent(false);
    } catch (e) {
      setDetailError(e instanceof Error ? e.message : 'Failed to load project');
    }
  }, [projectId]);

  const reloadProfiles = useCallback(async () => {
    try {
      setProfiles(await api.listProfiles(projectId));
    } catch (e) {
      toast.error(e);
    }
  }, [projectId, toast]);

  const reloadServices = useCallback(async () => {
    try {
      setServices(await api.listServices(projectId));
      setServicesError(null);
    } catch (e) {
      setServicesError(e instanceof Error ? e.message : 'Failed to load services');
    }
  }, [projectId]);

  useEffect(() => {
    setDetail(null);
    setServices(null);
    setEffective(null);
    setProfiles([]);
    setStaleEvent(false);
    void reloadDetail();
    void reloadProfiles();
    void reloadServices();
  }, [reloadDetail, reloadProfiles, reloadServices]);

  const activePid = detail?.activeProfileId ?? null;
  const reloadEffective = useCallback(async () => {
    if (!activePid) {
      setEffective(null);
      return;
    }
    try {
      setEffective(await api.effectiveConfig(projectId, activePid));
    } catch {
      // Older backends may not have effective config yet: fall back to base services.
      setEffective(null);
    }
  }, [projectId, activePid]);

  useEffect(() => {
    void reloadEffective();
  }, [reloadEffective]);

  const services = useMemo(() => {
    if (!rawServices) return null;
    const byId = new Map((effective?.services ?? []).map((e) => [e.id, e]));
    return rawServices.map((s) => withEffective(s, byId.get(s.id)));
  }, [rawServices, effective]);

  const applyStatus = useCallback((ev: StatusEvent) => {
    setServices((list) =>
      list ? list.map((s) => (s.name === ev.service ? { ...s, runtime: { ...s.runtime, ...ev.runtime } as ServiceRuntime } : s)) : list,
    );
  }, []);

  const upsertService = useCallback((svc: Service) => {
    setServices((list) => {
      if (!list) return [svc];
      return list.some((s) => s.id === svc.id) ? list.map((s) => (s.id === svc.id ? svc : s)) : [...list, svc];
    });
    // Base edits can change the effective config of the active environment.
    void reloadEffective();
  }, [reloadEffective]);

  const { connected: eventsConnected } = useEventSource(sseUrls.events(projectId), {
    status: (d) => {
      if (isStatusEvent(d)) applyStatus(d);
    },
    'analysis-stale': () => setStaleEvent(true),
    'env-file-changed': (d) => {
      const file = typeof d === 'object' && d !== null && typeof (d as EnvFileChangedEvent).file === 'string' ? (d as EnvFileChangedEvent).file : 'An env file';
      // File name only: never values.
      toast.push('info', `${file} changed`, 'Values were re-read. Running services keep their old values until restarted.');
      setEnvVersion((v) => v + 1);
      void reloadServices();
      void reloadDetail();
    },
  });

  const activeProfile = useMemo(
    () => profiles.find((p) => p.id === detail?.activeProfileId) ?? null,
    [profiles, detail?.activeProfileId],
  );

  const activateProfile = useCallback(
    async (pid: number) => {
      try {
        const proj = await api.activateProfile(projectId, pid);
        setDetail((d) => (d ? { ...d, ...proj } : d));
        const name = profiles.find((p) => p.id === pid)?.name ?? 'environment';
        toast.success(`Switched to ${name}`);
        // Approval, ports and commands are per environment: refresh everything derived from it.
        void reloadDetail();
        void reloadServices();
      } catch (e) {
        toast.error(e);
      }
    },
    [projectId, profiles, toast, reloadDetail],
  );

  const analyze = useCallback(async () => {
    setAnalyzing(true);
    try {
      await api.analyze(projectId);
      setStaleEvent(false);
      await Promise.all([reloadDetail(), reloadServices(), reloadProfiles(), reloadEffective()]);
      toast.success('Analysis complete');
    } catch (e) {
      // The hosted demo limits re-analysis per project: say so kindly instead of showing an error.
      if (e instanceof ApiError && e.isRateLimited) toast.push('info', 'This project was analyzed moments ago', e.hint ?? 'Try again in 30 seconds.');
      else toast.error(e);
    } finally {
      setAnalyzing(false);
    }
  }, [projectId, reloadDetail, reloadServices, reloadProfiles, reloadEffective, toast]);

  const value: ProjectState = {
    projectId,
    detail,
    detailError,
    reloadDetail,
    profiles,
    reloadProfiles,
    activeProfile,
    activateProfile,
    services,
    baseServices: rawServices,
    servicesError,
    effective,
    reloadEffective,
    reloadServices,
    upsertService,
    applyStatus,
    stale: staleEvent || Boolean(detail?.stale),
    analyzing,
    analyze,
    requestStart: setStartReq,
    envVersion,
    bumpEnvVersion,
    eventsConnected,
  };

  return (
    <Ctx.Provider value={value}>
      {children}
      {startReq && <StartConfirmDialog request={startReq} onClose={() => setStartReq(null)} />}
    </Ctx.Provider>
  );
}

export function useProject(): ProjectState {
  const c = useContext(Ctx);
  if (!c) throw new Error('useProject outside ProjectProvider');
  return c;
}
