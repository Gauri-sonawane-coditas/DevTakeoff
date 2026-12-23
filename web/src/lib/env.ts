import type { EffectiveService, EnvColor, Profile, Service } from '../api/types';
import { plural } from './format';

export type EnvBadgeVariant = 'info' | 'gold' | 'violet' | 'secondary';

const COLOR: Record<EnvColor, EnvBadgeVariant> = { blue: 'info', amber: 'gold', violet: 'violet', gray: 'secondary' };

export function envBadgeVariant(color: EnvColor | undefined): EnvBadgeVariant {
  return (color && COLOR[color]) || 'secondary';
}

const BUILTIN_ORDER = ['dev', 'uat', 'qa'];

/** Dev, UAT, QA first, then custom environments by name. */
export function sortEnvironments<T extends Pick<Profile, 'envKey' | 'name'>>(envs: T[]): T[] {
  return [...envs].sort((a, b) => {
    const ia = BUILTIN_ORDER.indexOf(a.envKey);
    const ib = BUILTIN_ORDER.indexOf(b.envKey);
    if (ia !== -1 || ib !== -1) return (ia === -1 ? 99 : ia) - (ib === -1 ? 99 : ib);
    return a.name.localeCompare(b.name);
  });
}

export const ENV_KEY_RE = /^[a-z][a-z0-9-]{1,15}$/;

/** Suggest an envKey slug from a display name ("Staging EU" → "staging-eu"). */
export function slugEnvKey(name: string): string {
  const s = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^[^a-z]+/, '')
    .replace(/-+$/, '')
    .slice(0, 16)
    .replace(/-+$/, '');
  return s;
}

/**
 * Overlay effective (per-environment) fields onto a live service. The live
 * service carries the runtime and commandApproved (already evaluated for the
 * active environment by the API); effective config carries command/port/enabled.
 */
export type LiveService = Service & { enabled: boolean; overridden: string[] };

export function withEffective(svc: Service, eff: EffectiveService | undefined): LiveService {
  if (!eff) return { ...svc, enabled: true, overridden: [] };
  return {
    ...svc,
    workDir: eff.workDir,
    command: eff.command,
    args: eff.args,
    port: eff.port,
    healthUrl: eff.healthUrl,
    env: eff.env,
    enabled: eff.enabled,
    overridden: eff.overridden ?? [],
  };
}

/** Local values and linked files of an environment, from the server counts when present. */
export function envCounts(p: Pick<Profile, 'localCount' | 'linkedCount' | 'variableCount' | 'linkedFiles'>): { local: number; linked: number } {
  return {
    local: p.localCount ?? p.variableCount ?? 0,
    linked: p.linkedCount ?? p.linkedFiles?.length ?? 0,
  };
}

/** "3 local values · 2 linked files" */
export function envCountsLabel(p: Pick<Profile, 'localCount' | 'linkedCount' | 'variableCount' | 'linkedFiles'>): string {
  const { local, linked } = envCounts(p);
  return `${plural(local, 'local value')} · ${plural(linked, 'linked file')}`;
}
