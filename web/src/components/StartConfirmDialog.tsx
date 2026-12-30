import { useEffect, useMemo, useState } from 'react';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  CodeBlock,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  FieldError,
  InlineCode,
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemTitle,
  Skeleton,
  Stack,
  Text,
} from '@coditas-ai/sunset-ui';
import { ArrowRightIcon, CheckCircleIcon } from '@phosphor-icons/react';
import { ApiError, api, errorMessage } from '../api/client';
import type { Issue, LaunchEnvEntry, Service, StartPlan, ValidationReport } from '../api/types';
import { useProject } from '../state/project';
import { useExecutionGuard } from '../state/app';
import { useToast } from '../state/toast';
import { commandLine, plural } from '../lib/format';
import { envBadgeVariant, type LiveService } from '../lib/env';
import { IssueList } from './IssueList';
import { ExecRiskAlert, LaunchEnvTable } from './LaunchEnvTable';

export type StartRequest =
  | { kind: 'service'; action: 'start' | 'restart'; service: Pick<Service, 'id' | 'name'> }
  | { kind: 'all'; serviceIds?: number[] };

interface Loaded {
  report: ValidationReport | null;
  plan: StartPlan | null;
  loadError?: string;
}

function orderByPlan(targets: LiveService[], order: string[] | undefined): LiveService[] {
  if (!order?.length) return targets;
  const byName = new Map(targets.map((t) => [t.name, t]));
  const first = order.map((n) => byName.get(n)).filter((s): s is LiveService => Boolean(s));
  return [...first, ...targets.filter((t) => !order.includes(t.name))];
}

/** Why a start must not proceed, or undefined when it may. Exported for tests. */
export function startBlockReason(args: {
  execBlocked?: string;
  loaded: boolean;
  targets: Pick<LiveService, 'name' | 'commandApproved' | 'enabled'>[];
  report: ValidationReport | null;
  planIssues: Issue[];
}): string | undefined {
  const { execBlocked, loaded, targets, report, planIssues } = args;
  if (execBlocked) return execBlocked;
  if (!loaded) return 'Checking configuration…';
  const runnable = targets.filter((t) => t.enabled !== false);
  if (!runnable.length) return targets.length ? 'Every selected service is disabled in this environment.' : 'No services selected.';
  const unapproved = runnable.filter((t) => !t.commandApproved);
  if (unapproved.length) return `Approve the command for ${unapproved.map((u) => u.name).join(', ')} first.`;
  if (report && !report.canLaunch) return `Fix ${plural(report.errors, 'validation error')} before launching.`;
  const planErrors = planIssues.filter((i) => i.severity === 'error');
  if (planErrors.length) return `Resolve ${plural(planErrors.length, 'port or dependency error')} first.`;
  return undefined;
}

/** The ids start-all must send: exactly the enabled services shown in the dialog. */
export function startAllIds(targets: Pick<LiveService, 'id' | 'enabled'>[]): number[] {
  return targets.filter((t) => t.enabled !== false).map((t) => t.id);
}

/** All exec-risk launch variables across the given services, deduplicated. */
export function execRiskEntries(plan: StartPlan | null, names: string[]): LaunchEnvEntry[] {
  const seen = new Set<string>();
  const out: LaunchEnvEntry[] = [];
  for (const n of names) {
    for (const e of plan?.launchEnv?.[n] ?? []) {
      const key = `${e.name}|${e.source}|${e.file ?? ''}`;
      if (e.execRisk && !seen.has(key)) {
        seen.add(key);
        out.push(e);
      }
    }
  }
  return out;
}

export function StartConfirmDialog({ request, onClose }: { request: StartRequest; onClose: () => void }) {
  const { projectId, services, activeProfile, upsertService, reloadServices: reloadBase, reloadEffective } = useProject();
  const reloadServices = async () => {
    await Promise.all([reloadBase(), reloadEffective()]);
  };
  const execBlocked = useExecutionGuard();
  const toast = useToast();
  const [loaded, setLoaded] = useState<Loaded | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [busy, setBusy] = useState(false);
  const [approvingAll, setApprovingAll] = useState(false);
  const [serverError, setServerError] = useState<{ message: string; hint?: string; issues?: Issue[] } | null>(null);

  // Targets are fixed when the dialog opens.
  const targetIds = useMemo(() => {
    if (request.kind === 'service') return [request.service.id];
    return request.serviceIds ?? (services ?? []).map((s) => s.id);
  }, [request]);

  const pid = activeProfile?.id;
  useEffect(() => {
    let cancelled = false;
    setLoaded(null);
    Promise.allSettled([api.validate(projectId, pid), api.plan(projectId, targetIds, pid)]).then(([v, p]) => {
      if (cancelled) return;
      const failures = [v, p].filter((r) => r.status === 'rejected') as PromiseRejectedResult[];
      setLoaded({
        report: v.status === 'fulfilled' ? v.value : null,
        plan: p.status === 'fulfilled' ? p.value : null,
        loadError: failures.length ? errorMessage(failures[0].reason).message : undefined,
      });
    });
    return () => {
      cancelled = true;
    };
  }, [projectId, pid, targetIds, reloadKey]);

  // Live service objects, so approving inline updates the dialog.
  const liveById = new Map((services ?? []).map((s) => [s.id, s]));
  const targets = targetIds.map((id) => liveById.get(id)).filter((s): s is LiveService => Boolean(s));
  const ordered = orderByPlan(targets, loaded?.plan?.order);
  const envName = activeProfile?.name ?? 'no environment';
  const issues: Issue[] = [...(loaded?.report?.issues ?? []), ...(loaded?.plan?.issues ?? [])];
  const risky = execRiskEntries(loaded?.plan ?? null, targets.filter((t) => t.enabled).map((t) => t.name));
  const blockedReason = startBlockReason({ execBlocked, loaded: Boolean(loaded), targets, report: loaded?.report ?? null, planIssues: loaded?.plan?.issues ?? [] });

  const approve = async (svc: LiveService) => {
    try {
      upsertService(await api.approveService(projectId, svc.id, true, pid, svc.commandHash));
      toast.success(`Command approved for ${svc.name} in ${envName}`);
      setReloadKey((k) => k + 1);
    } catch (e) {
      if (e instanceof ApiError && e.code === 'APPROVAL_STALE') {
        // The command changed after it was shown: refresh and show the new one.
        toast.push('warning', `The command for ${svc.name} changed`, 'Review the new command, then approve again.');
        await reloadServices();
        setReloadKey((k) => k + 1);
      } else toast.error(e);
    }
  };

  const unapproved = execBlocked ? [] : ordered.filter((t) => t.enabled && !t.commandApproved);

  /** Approves every command listed as unapproved, each bound to the hash shown. Starts nothing. */
  const approveAll = async () => {
    setApprovingAll(true);
    try {
      const results = await Promise.allSettled(unapproved.map((s) => api.approveService(projectId, s.id, true, pid, s.commandHash)));
      let approved = 0;
      const changed: string[] = [];
      const failed: { name: string; reason: unknown }[] = [];
      results.forEach((r, i) => {
        const { name } = unapproved[i];
        if (r.status === 'fulfilled') {
          upsertService(r.value);
          approved++;
        } else if (r.reason instanceof ApiError && r.reason.code === 'APPROVAL_STALE') changed.push(name);
        else failed.push({ name, reason: r.reason });
      });
      if (approved) toast.success(`${plural(approved, 'command')} approved in ${envName}`);
      if (changed.length) toast.push('warning', `Changed since shown: ${changed.join(', ')}`, 'Review the new commands, then approve again.');
      if (failed.length) toast.push('error', `Could not approve ${failed.map((f) => f.name).join(', ')}`, errorMessage(failed[0].reason).message);
      // Show the new commands before anything can be approved again.
      if (changed.length || failed.length) await reloadServices();
      setLoaded(null);
      setReloadKey((k) => k + 1);
    } finally {
      setApprovingAll(false);
    }
  };

  const confirm = async () => {
    setBusy(true);
    setServerError(null);
    try {
      if (request.kind === 'service') {
        const s = request.action === 'restart' ? await api.restartService(projectId, request.service.id, pid) : await api.startService(projectId, request.service.id, pid);
        upsertService(s);
        toast.success(`${request.action === 'restart' ? 'Restarting' : 'Starting'} ${s.name} in ${envName}`);
      } else {
        const res = await api.startAll(projectId, startAllIds(targets), pid);
        res.services.forEach(upsertService);
        toast.success(`Starting ${plural(res.services.length, 'service')} in ${envName}`);
      }
      onClose();
    } catch (e) {
      if (e instanceof ApiError) {
        setServerError({ message: e.message, hint: e.hint, issues: e.report?.issues });
        if (e.status === 404 || e.code === 'APPROVAL_STALE' || e.code === 'COMMAND_NOT_APPROVED') {
          await reloadServices();
          setReloadKey((k) => k + 1);
        }
      } else setServerError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const verb = request.kind === 'service' && request.action === 'restart' ? 'Restart' : 'Start';
  const title = request.kind === 'service' ? `${verb} ${request.service.name} in ${envName}?` : `Start ${plural(targets.filter((t) => t.enabled).length, 'service')} in ${envName}?`;

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && !approvingAll && onClose()}>
      <DialogContent size="lg" closeDisabled={busy || approvingAll}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            <Stack direction="row" gap={2} align="center" wrap>
              {activeProfile && (
                <Badge variant={envBadgeVariant(activeProfile.color)} dot>
                  {activeProfile.name}
                </Badge>
              )}
              <span>
                DevTakeoff runs {targets.length > 1 ? 'these commands' : 'this command'} on your machine, as configured for <Text weight="semibold">{envName}</Text>.
              </span>
            </Stack>
          </DialogDescription>
        </DialogHeader>
        <Stack gap={8}>
          <ExecRiskAlert entries={risky} />
          {serverError && (
            <Alert variant="destructive">
              <AlertTitle>{serverError.message}</AlertTitle>
              {serverError.hint && <AlertDescription>{serverError.hint}</AlertDescription>}
            </Alert>
          )}
          {serverError?.issues && serverError.issues.length > 0 && <IssueList issues={serverError.issues} />}

          {request.kind === 'all' && loaded?.plan && loaded.plan.order.length > 0 && (
            <Stack gap={2}>
              <Text weight="semibold">Start order</Text>
              <Stack direction="row" gap={2} align="center" wrap>
                {loaded.plan.order.map((n, i) => (
                  <Stack key={n} direction="row" gap={2} align="center">
                    <Badge variant="secondary">{n}</Badge>
                    {i < loaded.plan!.order.length - 1 && <ArrowRightIcon aria-hidden />}
                  </Stack>
                ))}
              </Stack>
            </Stack>
          )}

          <Stack gap={2}>
            <Stack direction="row" gap={2} align="center" justify="between" wrap>
              <Text weight="semibold">{targets.length > 1 ? 'Commands and their environment' : 'Command and its environment'}</Text>
              {(unapproved.length > 1 || approvingAll) && (
                <Button variant="secondary" size="small" onClick={approveAll} loading={approvingAll} disabled={!loaded || busy}>
                  Approve all ({unapproved.length})
                </Button>
              )}
            </Stack>
            <ItemGroup variant="ruled">
              {ordered.map((s) => (
                <Item key={s.id} size="sm">
                  <ItemContent>
                    <ItemTitle>
                      <Stack direction="row" gap={2} align="center" wrap>
                        {s.name}
                        {!s.enabled ? (
                          <Badge variant="secondary">Disabled in {envName}, skipped</Badge>
                        ) : s.commandApproved ? (
                          <Badge variant="success">Approved in {envName}</Badge>
                        ) : (
                          <Badge variant="warning">Not approved in {envName}</Badge>
                        )}
                        {s.overridden.length > 0 && <Badge variant="info">Overridden: {s.overridden.join(', ')}</Badge>}
                      </Stack>
                    </ItemTitle>
                    <Stack gap={2}>
                      <CodeBlock size="sm" wrap>{`$ ${commandLine(s.command, s.args) || '(no command configured)'}`}</CodeBlock>
                      <ItemDescription>
                        in <InlineCode>{s.workDir || '.'}</InlineCode>
                        {s.port ? (
                          <>
                            {' '}
                            on port <InlineCode>{String(s.port)}</InlineCode>
                          </>
                        ) : null}
                      </ItemDescription>
                      {s.enabled &&
                        (!loaded ? (
                          <Skeleton />
                        ) : loaded.plan?.launchEnv ? (
                          <LaunchEnvTable entries={loaded.plan.launchEnv[s.name] ?? []} />
                        ) : (
                          <Text size="sm" tone="muted">
                            The server didn't return the launch environment for this service.
                          </Text>
                        ))}
                    </Stack>
                  </ItemContent>
                  {s.enabled && !s.commandApproved && !execBlocked && (
                    <ItemActions>
                      <Button variant="secondary" size="small" onClick={() => approve(s)} disabled={approvingAll}>
                        Approve command
                      </Button>
                    </ItemActions>
                  )}
                </Item>
              ))}
            </ItemGroup>
          </Stack>

          <Stack gap={2}>
            <Text weight="semibold">Pre-launch checks</Text>
            {!loaded ? (
              <Skeleton />
            ) : (
              <>
                {loaded.loadError && <Text tone="muted">Some checks could not run: {loaded.loadError}</Text>}
                {issues.length ? (
                  <IssueList issues={issues} />
                ) : (
                  <Stack direction="row" gap={2} align="center">
                    <CheckCircleIcon weight="duotone" color="var(--sunset-status-success)" aria-hidden />
                    <Text>No validation, port or dependency issues.</Text>
                  </Stack>
                )}
              </>
            )}
          </Stack>
          {blockedReason && loaded && <FieldError>{blockedReason}</FieldError>}
        </Stack>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy || approvingAll}>
            Cancel
          </Button>
          <Button onClick={confirm} loading={busy} disabled={Boolean(blockedReason) || approvingAll}>
            {request.kind === 'all' ? 'Start all' : verb}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
