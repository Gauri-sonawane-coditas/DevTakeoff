import type { DependencyOverride, ServiceOverride } from '../api/types';
import { commandLine, splitArgs } from './format';
import { looksSecret } from './secrets';

/** Form state for a per-environment service override. Empty string = inherit base. */
export interface ServiceOverrideForm {
  enabled: boolean;
  workDir: string;
  command: string;
  args: string;
  port: string;
  healthUrl: string;
  env: { key: string; value: string }[];
}

export interface DependencyOverrideForm {
  enabled: boolean;
  host: string;
  port: string;
  startCommand: string;
}

export const emptyServiceOverrideForm = (): ServiceOverrideForm => ({ enabled: true, workDir: '', command: '', args: '', port: '', healthUrl: '', env: [] });
export const emptyDependencyOverrideForm = (): DependencyOverrideForm => ({ enabled: true, host: '', port: '', startCommand: '' });

export function serviceOverrideToForm(o: Partial<ServiceOverride> | null | undefined): ServiceOverrideForm {
  if (!o) return emptyServiceOverrideForm();
  return {
    enabled: o.enabled ?? true,
    workDir: o.workDir ?? '',
    command: o.command ?? '',
    args: o.args ? commandLine('', o.args).trim() : '',
    port: o.port != null ? String(o.port) : '',
    healthUrl: o.healthUrl ?? '',
    env: Object.entries(o.env ?? {}).map(([key, value]) => ({ key, value })),
  };
}

export function dependencyOverrideToForm(o: Partial<DependencyOverride> | null | undefined): DependencyOverrideForm {
  if (!o) return emptyDependencyOverrideForm();
  return { enabled: o.enabled ?? true, host: o.host ?? '', port: o.port != null ? String(o.port) : '', startCommand: o.startCommand ?? '' };
}

export function parsePort(s: string): { value: number | null; error?: string } {
  const t = s.trim();
  if (!t) return { value: null };
  const n = Number(t);
  if (!Number.isInteger(n) || n < 1 || n > 65535) return { value: null, error: 'Use a port from 1 to 65535.' };
  return { value: n };
}

export interface FormErrors {
  port?: string;
  env?: string;
}

export function validateServiceOverride(form: ServiceOverrideForm): FormErrors {
  const errors: FormErrors = {};
  const p = parsePort(form.port);
  if (p.error) errors.port = p.error;
  const secretKeys = form.env.map((r) => r.key.trim()).filter((k) => k && looksSecret(k));
  if (secretKeys.length) errors.env = `${secretKeys.join(', ')} look like secrets. Overrides aren't encrypted; set them as environment variables instead.`;
  const keys = form.env.map((r) => r.key.trim()).filter(Boolean);
  const dup = keys.find((k, i) => keys.indexOf(k) !== i);
  if (dup) errors.env = `${dup} is listed twice.`;
  return errors;
}

/** Form → PUT body. Blank fields become null, which means "inherit the base value". */
export function serviceOverridePayload(form: ServiceOverrideForm, profileId: number, serviceId: number): ServiceOverride {
  const env: Record<string, string> = {};
  for (const r of form.env) {
    const k = r.key.trim();
    if (k) env[k] = r.value;
  }
  return {
    profileId,
    serviceId,
    enabled: form.enabled,
    workDir: form.workDir.trim() || null,
    command: form.command.trim() || null,
    args: form.args.trim() ? splitArgs(form.args) : null,
    port: parsePort(form.port).value,
    healthUrl: form.healthUrl.trim() || null,
    env,
  };
}

export function dependencyOverridePayload(form: DependencyOverrideForm, profileId: number, dependencyId: number): DependencyOverride {
  return {
    profileId,
    dependencyId,
    enabled: form.enabled,
    host: form.host.trim() || null,
    port: parsePort(form.port).value,
    startCommand: form.startCommand.trim() || null,
  };
}

/** True when the override changes what would run (so approval is needed again). */
export function changesCommand(form: ServiceOverrideForm, initial: ServiceOverrideForm): boolean {
  return form.command.trim() !== initial.command.trim() || form.args.trim() !== initial.args.trim() || form.workDir.trim() !== initial.workDir.trim();
}
