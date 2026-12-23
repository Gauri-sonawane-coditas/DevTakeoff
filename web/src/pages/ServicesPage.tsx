import { useState } from 'react';
import {
  Badge,
  Button,
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  CodeBlock,
  DropdownMenuItem,
  DropdownMenuSeparator,
  InlineCode,
  RowActions,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableLoading,
  TableRow,
  Text,
} from '@coditas-ai/sunset-ui';
import { PencilSimpleIcon, TerminalWindowIcon, TreeStructureIcon } from '@phosphor-icons/react';
import { ApiError, api } from '../api/client';
import type { LiveService } from '../lib/env';
import { useProject } from '../state/project';
import { useApp, useExecutionGuard, useReadOnlyGuard } from '../state/app';
import { useToast } from '../state/toast';
import { useResource } from '../hooks/useResource';
import { useNow } from '../hooks/useNow';
import { EmptyState, ErrorAlert } from '../components/Feedback';
import { GuardedButton } from '../components/GuardedButton';
import { ServiceStatusBadge } from '../components/StatusBadge';
import { ServiceDialog } from '../components/ServiceDialog';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { ProjectFrame } from '../components/ProjectLayout';
import { commandLine, uptime } from '../lib/format';

function ApproveDialog({ serviceId, onClose }: { serviceId: number; onClose: () => void }) {
  const { projectId, upsertService, activeProfile, services, reloadServices, reloadEffective } = useProject();
  const toast = useToast();
  const envName = activeProfile?.name ?? 'this environment';
  // Always show the live (effective) command; it refreshes if approval turns out stale.
  const service = services?.find((s) => s.id === serviceId);
  if (!service) return null;
  return (
    <ConfirmDialog
      title={`Approve ${service.name} in ${envName}?`}
      description={`DevTakeoff will only run this exact command in ${envName}. Changing it, or its ${envName} override, revokes approval. Approving doesn't start anything: every start asks again.`}
      confirmLabel="Approve"
      onClose={onClose}
      onConfirm={async () => {
        try {
          upsertService(await api.approveService(projectId, service.id, true, activeProfile?.id, service.commandHash));
          toast.success(`Approved ${service.name} in ${envName}`);
        } catch (e) {
          if (e instanceof ApiError && e.code === 'APPROVAL_STALE') await Promise.all([reloadServices(), reloadEffective()]);
          throw e;
        }
      }}
    >
      <ServiceCommandBlock service={service} envName={envName} />
    </ConfirmDialog>
  );
}

/** Command, working folder, port, environment and approval state: shown wherever a command is approved or run. */
function ServiceCommandBlock({ service, envName }: { service: LiveService; envName: string }) {
  return (
    <Stack gap={1}>
      <CodeBlock size="sm" wrap>{`$ ${commandLine(service.command, service.args) || '(empty)'}`}</CodeBlock>
      <Text size="sm" tone="muted">
        Working folder: <InlineCode>{service.workDir || '.'}</InlineCode>
        {service.port ? (
          <>
            {' '}
            · port <InlineCode>{String(service.port)}</InlineCode>
          </>
        ) : null}{' '}
        · {envName} · {service.commandApproved ? 'approved' : 'not approved'}
      </Text>
    </Stack>
  );
}

export function ServicesPage() {
  const { projectId, services, servicesError, reloadServices, requestStart, upsertService, activeProfile, baseServices } = useProject();
  const envName = activeProfile?.name ?? 'this environment';
  const execBlocked = useExecutionGuard();
  const { info } = useApp();
  const readOnly = useReadOnlyGuard();
  const toast = useToast();
  const now = useNow(1000);
  const deps = useResource(() => api.listDependencies(projectId), [projectId]);
  const [editing, setEditing] = useState<LiveService | 'new' | null>(null);
  const [approving, setApproving] = useState<number | null>(null);
  const [deleting, setDeleting] = useState<LiveService | null>(null);
  const [busyId, setBusyId] = useState<number | null>(null);

  const stop = async (s: LiveService) => {
    setBusyId(s.id);
    try {
      upsertService(await api.stopService(projectId, s.id));
    } catch (e) {
      toast.error(e);
    } finally {
      setBusyId(null);
    }
  };

  const setApproval = async (s: LiveService, approved: boolean) => {
    try {
      upsertService(await api.approveService(projectId, s.id, approved, activeProfile?.id, s.commandHash));
      toast.success(approved ? `Approved ${s.name}` : `Approval revoked for ${s.name}`);
    } catch (e) {
      toast.error(e);
    }
  };

  const startReason = (s: LiveService) =>
    execBlocked ?? (!s.enabled ? `Disabled in ${envName}. Enable it under Environment › Config.` : !s.commandApproved ? `Approve the command for ${envName} first.` : undefined);

  return (
    <ProjectFrame section="Services" description={`Commands, ports and approvals shown for ${envName}. Every start asks first and shows the exact command.`}>
      {servicesError && <ErrorAlert message={servicesError} onRetry={reloadServices} />}
      <Card>
        <CardHeader>
          <CardTitle icon={<TreeStructureIcon weight="duotone" />}>Services</CardTitle>
          <CardDescription>Detected from Go main packages, or added by hand.</CardDescription>
          <CardAction>
            <GuardedButton variant="secondary" disabledReason={readOnly} onClick={() => setEditing('new')}>
              Add service
            </GuardedButton>
          </CardAction>
        </CardHeader>
        <CardContent collapse={false}>
          {services && services.length === 0 ? (
            <EmptyState illustration="no-data" title="No services yet" action={
                <GuardedButton disabledReason={readOnly} onClick={() => setEditing('new')}>
                  Add service
                </GuardedButton>
              }
            >
              DevTakeoff looks for Go main packages. If it found none, add a service with its folder and command.
            </EmptyState>
          ) : (
            <Table stickyLastColumn="auto">
              <TableHeader>
                <TableRow>
                  <TableHead minWidth={260}>Service</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead align="numeric">PID</TableHead>
                  <TableHead align="numeric">Port</TableHead>
                  <TableHead align="numeric">Uptime</TableHead>
                  <TableHead align="numeric">Restarts</TableHead>
                  <TableHead align="right">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {services === null ? (
                  <TableLoading colSpan={7} label="Loading services…" />
                ) : (
                  services.map((s) => {
                    const r = s.runtime;
                    const active = r.status === 'running' || r.status === 'starting';
                    const err = r.error ?? (r.status === 'failed' && r.exitCode !== null ? `Exited with code ${r.exitCode}` : null);
                    return (
                      <TableRow key={s.id} verticalAlign="top" highlight={r.status === 'failed' ? 'destructive' : s.enabled && !s.commandApproved ? 'warning' : undefined}
                        tone={!s.enabled ? 'muted' : undefined}>
                        <TableCell wrap>
                          <Stack gap={1}>
                            <Stack direction="row" gap={2} align="center" wrap>
                              <Text weight="semibold">{s.name}</Text>
                              {s.autoDetected && <Badge variant="secondary">Detected</Badge>}
                              {!s.enabled && <Badge variant="secondary">Disabled in {envName}</Badge>}
                              {s.enabled && !s.commandApproved && <Badge variant="warning">Not approved in {envName}</Badge>}
                              {s.overridden.length > 0 && <Badge variant="info">{envName} override</Badge>}
                              {active && r.envStale && <Badge variant="warning" dot>Values changed — restart to apply</Badge>}
                            </Stack>
                            <Text size="sm" tone="muted">
                              <InlineCode>{`${s.workDir || '.'} $ ${commandLine(s.command, s.args)}`}</InlineCode>
                            </Text>
                            {s.dependsOn.length > 0 && (
                              <Text size="sm" tone="muted">
                                Depends on {s.dependsOn.join(', ')}
                              </Text>
                            )}
                            {err && (
                              <Text size="sm" tone="muted">
                                Last error: {err}
                              </Text>
                            )}
                            {s.enabled && !s.commandApproved && !readOnly && (
                              <div>
                                <Button variant="link" inline onClick={() => setApproving(s.id)}>
                                  Review and approve
                                </Button>
                              </div>
                            )}
                          </Stack>
                        </TableCell>
                        <TableCell>
                          <ServiceStatusBadge status={r.status} />
                        </TableCell>
                        <TableCell align="numeric">{r.pid ?? '—'}</TableCell>
                        <TableCell align="numeric">{s.port ?? '—'}</TableCell>
                        <TableCell align="numeric">{active ? uptime(r.startedAt, now) : '—'}</TableCell>
                        <TableCell align="numeric">{r.restarts}</TableCell>
                        <TableCell align="right">
                          <Stack direction="row" gap={2} align="center" justify="end">
                            {active && r.envStale && (
                              <GuardedButton size="small" disabledReason={startReason(s)} onClick={() => requestStart({ kind: 'service', action: 'restart', service: s })} aria-label={`Restart ${s.name} to apply new values`}>
                                Restart
                              </GuardedButton>
                            )}
                            {active ? (
                              <Button variant="secondary" size="small" loading={busyId === s.id} disabled={r.status === 'stopping'} onClick={() => stop(s)} aria-label={`Stop ${s.name}`}>
                                Stop
                              </Button>
                            ) : (
                              <GuardedButton variant="secondary" size="small" disabledReason={startReason(s)} onClick={() => requestStart({ kind: 'service', action: 'start', service: s })} aria-label={`Start ${s.name}`}>
                                Start
                              </GuardedButton>
                            )}
                            <RowActions
                              label={`More for ${s.name}`}
                              inline={[
                                { icon: <TerminalWindowIcon weight="duotone" />, label: 'Logs', href: `/p/${projectId}/logs?service=${encodeURIComponent(s.name)}` },
                                ...(readOnly ? [] : [{ icon: <PencilSimpleIcon weight="duotone" />, label: 'Edit', onClick: () => setEditing(s) }]),
                              ]}
                            >
                              <DropdownMenuItem disabled={Boolean(startReason(s))} onSelect={() => requestStart({ kind: 'service', action: 'restart', service: s })}>
                                Restart{startReason(s) ? ` (${execBlocked ? (info?.mode === 'team' ? 'shared server' : 'hosted demo') : !s.enabled ? 'disabled' : 'not approved'})` : ''}
                              </DropdownMenuItem>
                              {s.commandApproved ? (
                                <DropdownMenuItem disabled={Boolean(readOnly)} onSelect={() => setApproval(s, false)}>
                                  Revoke approval{readOnly ? ' (read-only demo)' : ''}
                                </DropdownMenuItem>
                              ) : (
                                <DropdownMenuItem disabled={Boolean(readOnly)} onSelect={() => setApproving(s.id)}>
                                  Review and approve{readOnly ? ' (read-only demo)' : ''}
                                </DropdownMenuItem>
                              )}
                              <DropdownMenuSeparator />
                              <DropdownMenuItem variant="destructive" disabled={Boolean(readOnly)} onSelect={() => setDeleting(s)}>
                                Remove service{readOnly ? ' (read-only demo)' : ''}
                              </DropdownMenuItem>
                            </RowActions>
                          </Stack>
                        </TableCell>
                      </TableRow>
                    );
                  })
                )}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>
      {editing && !readOnly && <ServiceDialog service={editing === 'new' ? null : (baseServices?.find((b) => b.id === editing.id) ?? editing)} dependencyNames={(deps.data ?? []).map((d) => d.name)} onClose={() => setEditing(null)} />}
      {approving !== null && !readOnly && <ApproveDialog serviceId={approving} onClose={() => setApproving(null)} />}
      {deleting && !readOnly && (
        <ConfirmDialog
          title={`Remove ${deleting.name}?`}
          description={`It's stopped first if running, then removed from DevTakeoff. No project files are touched.${deleting.autoDetected ? ' Detected services can come back after the next analysis.' : ''}`}
          danger
          confirmLabel="Remove"
          onClose={() => setDeleting(null)}
          onConfirm={async () => {
            await api.deleteService(projectId, deleting.id);
            toast.success(`Removed ${deleting.name}`);
            await reloadServices();
          }}
        />
      )}
    </ProjectFrame>
  );
}
