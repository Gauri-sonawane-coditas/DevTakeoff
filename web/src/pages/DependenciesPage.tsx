import { useState, type FormEvent } from 'react';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
  CodeBlock,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  Grid,
  GridItem,
  InlineCode,
  Input,
  NativeSelect,
  NativeSelectOption,
  PageState,
  RelativeTime,
  Stack,
  Text,
} from '@coditas-ai/sunset-ui';
import { DatabaseIcon, DotsThreeIcon } from '@phosphor-icons/react';
import { ApiError, api, errorMessage } from '../api/client';
import type { Dependency, DependencyInput, DependencyKind } from '../api/types';
import { useProject } from '../state/project';
import { useExecutionGuard, useReadOnlyGuard } from '../state/app';
import { useToast } from '../state/toast';
import { useResource } from '../hooks/useResource';
import { ProjectFrame } from '../components/ProjectLayout';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { EmptyState, ErrorAlert } from '../components/Feedback';
import { GuardedButton } from '../components/GuardedButton';
import { DependencyStatusBadge } from '../components/StatusBadge';
import { parsePort } from '../lib/overrides';

const KINDS: { kind: DependencyKind; label: string; port: number }[] = [
  { kind: 'postgres', label: 'PostgreSQL', port: 5432 },
  { kind: 'mysql', label: 'MySQL', port: 3306 },
  { kind: 'redis', label: 'Redis', port: 6379 },
  { kind: 'kafka', label: 'Kafka', port: 9092 },
  { kind: 'mongodb', label: 'MongoDB', port: 27017 },
  { kind: 'custom', label: 'Other (TCP)', port: 0 },
];

function DependencyDialog({ dep, onClose, onSaved }: { dep: Dependency | null; onClose: () => void; onSaved: () => void }) {
  const { projectId } = useProject();
  const toast = useToast();
  const [name, setName] = useState(dep?.name ?? '');
  const [kind, setKind] = useState<DependencyKind>(dep?.kind ?? 'postgres');
  const [host, setHost] = useState(dep?.host ?? 'localhost');
  const [port, setPort] = useState(dep ? String(dep.port) : '5432');
  const [startCommand, setStartCommand] = useState(dep?.startCommand ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);
  const p = parsePort(port);
  const portError = p.error ?? (p.value === null ? 'A port is required.' : undefined);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (portError || !name.trim() || !host.trim()) return;
    const body: DependencyInput = { name: name.trim(), kind, host: host.trim(), port: p.value!, startCommand: startCommand.trim() || null };
    setBusy(true);
    setError(null);
    try {
      if (dep) await api.updateDependency(projectId, dep.id, body);
      else await api.createDependency(projectId, body);
      toast.success(dep ? `Saved ${body.name}` : `Added ${body.name}`);
      onSaved();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent size="md" closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>{dep ? `Edit ${dep.name}` : 'Add dependency'}</DialogTitle>
        </DialogHeader>
        <form id="dep-form" onSubmit={submit}>
          <Stack gap={6}>
            <FieldGroup>
              <Grid columns={2}>
                <GridItem>
                  <Field>
                    <FieldLabel htmlFor="dep-name" required>
                      Name
                    </FieldLabel>
                    <Input id="dep-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="orders-db" required autoFocus />
                  </Field>
                </GridItem>
                <GridItem>
                  <Field>
                    <FieldLabel htmlFor="dep-kind">Kind</FieldLabel>
                    <NativeSelect
                      id="dep-kind"
                      fullWidth
                      value={kind}
                      onChange={(e) => {
                        const k = e.target.value as DependencyKind;
                        setKind(k);
                        const def = KINDS.find((x) => x.kind === k)?.port;
                        if (!dep && def) setPort(String(def));
                      }}
                    >
                      {KINDS.map((k) => (
                        <NativeSelectOption key={k.kind} value={k.kind}>
                          {k.label}
                        </NativeSelectOption>
                      ))}
                    </NativeSelect>
                  </Field>
                </GridItem>
                <GridItem>
                  <Field>
                    <FieldLabel htmlFor="dep-host" required>
                      Host
                    </FieldLabel>
                    <Input id="dep-host" mono value={host} onChange={(e) => setHost(e.target.value)} required />
                  </Field>
                </GridItem>
                <GridItem>
                  <Field data-invalid={portError ? true : undefined}>
                    <FieldLabel htmlFor="dep-port" required>
                      Port
                    </FieldLabel>
                    <Input id="dep-port" inputMode="numeric" value={port} onChange={(e) => setPort(e.target.value)} aria-invalid={Boolean(portError)} />
                    {portError && <FieldError>{portError}</FieldError>}
                  </Field>
                </GridItem>
              </Grid>
              <Field>
                <FieldLabel htmlFor="dep-cmd">Start command</FieldLabel>
                <Input id="dep-cmd" mono value={startCommand} onChange={(e) => setStartCommand(e.target.value)} placeholder="docker compose up -d postgres" />
                <FieldDescription>Optional. It must be approved before it can run, and every run asks first.</FieldDescription>
              </Field>
            </FieldGroup>
            {error && (
              <Alert variant="destructive">
                <AlertTitle>{error.message}</AlertTitle>
                {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
              </Alert>
            )}
          </Stack>
        </form>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" form="dep-form" loading={busy} disabled={Boolean(portError) || !name.trim() || !host.trim()}>
            {dep ? 'Save' : 'Add dependency'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Command, working folder, environment and approval state: the same block for approve and start. */
export function DependencyCommandBlock({ dep, command, envName }: { dep: Dependency; command: string | null; envName: string }) {
  return (
    <Stack gap={1}>
      <CodeBlock size="sm" wrap>{`$ ${command ?? '(no start command)'}`}</CodeBlock>
      <Text size="sm" tone="muted">
        Working folder: <InlineCode>{dep.workDir || 'project root'}</InlineCode> · {envName} · {dep.commandApproved ? 'approved' : 'not approved'}
      </Text>
    </Stack>
  );
}

export function DependenciesPage() {
  const { projectId, activeProfile, effective } = useProject();
  const execBlocked = useExecutionGuard();
  const readOnly = useReadOnlyGuard();
  const toast = useToast();
  const deps = useResource(() => api.listDependencies(projectId), [projectId]);
  const [editing, setEditing] = useState<Dependency | 'new' | null>(null);
  const [confirm, setConfirm] = useState<{ kind: 'approve' | 'start' | 'delete'; dep: Dependency } | null>(null);
  const [checking, setChecking] = useState<number | null>(null);
  const envName = activeProfile?.name ?? 'this environment';

  const replace = (d: Dependency) => deps.setData((list) => list?.map((x) => (x.id === d.id ? d : x)));

  const check = async (d: Dependency) => {
    setChecking(d.id);
    try {
      const r = await api.checkDependency(projectId, d.id);
      replace(r);
      toast.push(r.status === 'reachable' ? 'success' : 'warning', `${r.name} is ${r.status}`, r.error ?? undefined);
    } catch (e) {
      toast.error(e);
    } finally {
      setChecking(null);
    }
  };

  const checkAll = async () => {
    for (const d of deps.data ?? []) await check(d);
  };

  // Effective (per-environment) address, when the active environment overrides it.
  const eff = (d: Dependency) => effective?.dependencies.find((x) => x.id === d.id);

  return (
    <ProjectFrame
      section="Dependencies"
      description="Databases, caches and brokers your services need. Checks are plain TCP connections."
      actions={
        <Stack direction="row" gap={2}>
          <Button variant="secondary" onClick={checkAll} disabled={!deps.data?.length}>
            Check all
          </Button>
          <GuardedButton disabledReason={readOnly} onClick={() => setEditing('new')}>
            Add dependency
          </GuardedButton>
        </Stack>
      }
    >
      {deps.error && <ErrorAlert message={deps.error.message} hint={deps.error.hint} onRetry={deps.reload} />}
      {!deps.data ? (
        <PageState state="loading" title="Loading dependencies" />
      ) : deps.data.length === 0 ? (
        <Card>
          <CardContent>
            <EmptyState illustration="no-data" title="No dependencies yet" action={
                <GuardedButton disabledReason={readOnly} onClick={() => setEditing('new')}>
                  Add dependency
                </GuardedButton>
              }
            >
              Add Postgres, Redis, Kafka or any TCP service so DevTakeoff can check it before starting your services.
            </EmptyState>
          </CardContent>
        </Card>
      ) : (
        <Grid>
          {deps.data.map((d) => {
            const e = eff(d);
            const host = e?.host ?? d.host;
            const port = e?.port ?? d.port;
            const cmd = e?.startCommand ?? d.startCommand;
            const disabled = e ? !e.enabled : false;
            const startReason = execBlocked ?? (disabled ? `Disabled in ${envName}.` : !d.commandApproved ? 'Approve the start command first.' : undefined);
            return (
              <GridItem key={d.id} spanMd={4} spanLg={4}>
                <Card>
                  <CardHeader>
                    <CardTitle icon={<DatabaseIcon weight="duotone" />}>{d.name}</CardTitle>
                    <CardDescription>
                      {KINDS.find((k) => k.kind === d.kind)?.label ?? d.kind} at <InlineCode>{`${host}:${port}`}</InlineCode>
                    </CardDescription>
                    <CardAction>
                      <DropdownMenu>
                        <DropdownMenuTrigger>
                          <Button variant="ghost" square aria-label={`More for ${d.name}`}>
                            <DotsThreeIcon />
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent>
                          <DropdownMenuItem disabled={Boolean(readOnly)} onSelect={() => setEditing(d)}>
                            Edit{readOnly ? ' (read-only demo)' : ''}
                          </DropdownMenuItem>
                          {d.startCommand && !d.commandApproved && (
                            <DropdownMenuItem disabled={Boolean(readOnly)} onSelect={() => setConfirm({ kind: 'approve', dep: d })}>
                              Review and approve command{readOnly ? ' (read-only demo)' : ''}
                            </DropdownMenuItem>
                          )}
                          {d.startCommand && d.commandApproved && (
                            <DropdownMenuItem
                              disabled={Boolean(readOnly)}
                              onSelect={async () => {
                                try {
                                  replace(await api.approveDependency(projectId, d.id, false, activeProfile?.id));
                                  toast.success('Approval revoked');
                                } catch (err) {
                                  toast.error(err);
                                }
                              }}
                            >
                              Revoke approval{readOnly ? ' (read-only demo)' : ''}
                            </DropdownMenuItem>
                          )}
                          <DropdownMenuSeparator />
                          <DropdownMenuItem variant="destructive" disabled={Boolean(readOnly)} onSelect={() => setConfirm({ kind: 'delete', dep: d })}>
                            Remove{readOnly ? ' (read-only demo)' : ''}
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </CardAction>
                  </CardHeader>
                  <CardContent>
                    <Stack gap={4}>
                      <Stack direction="row" gap={2} align="center" wrap>
                        <DependencyStatusBadge status={d.status} />
                        {disabled && <Badge variant="secondary">Disabled in {envName}</Badge>}
                        {e && e.overridden.length > 0 && <Badge variant="info">{envName} override</Badge>}
                        <Text size="sm" tone="muted">
                          Checked {d.checkedAt ? <RelativeTime date={d.checkedAt} /> : 'never'}
                        </Text>
                      </Stack>
                      {d.error && (
                        <Text size="sm" tone="muted">
                          {d.error}
                        </Text>
                      )}
                      {cmd ? (
                        <Stack gap={1}>
                          <Stack direction="row" gap={2} align="center">
                            <Text size="sm" weight="medium">
                              Start command
                            </Text>
                            {d.commandApproved ? <Badge variant="success">Approved</Badge> : <Badge variant="warning">Not approved</Badge>}
                          </Stack>
                          <CodeBlock size="sm" wrap>{`$ ${cmd}`}</CodeBlock>
                        </Stack>
                      ) : (
                        <Text size="sm" tone="muted">
                          No start command. Start it yourself, then check.
                        </Text>
                      )}
                    </Stack>
                  </CardContent>
                  <CardFooter>
                    <Stack direction="row" gap={2}>
                      <Button variant="secondary" size="small" loading={checking === d.id} onClick={() => check(d)}>
                        Check now
                      </Button>
                      {cmd && (
                        <GuardedButton variant="secondary" size="small" disabledReason={startReason} onClick={() => setConfirm({ kind: 'start', dep: d })}>
                          Start
                        </GuardedButton>
                      )}
                    </Stack>
                  </CardFooter>
                </Card>
              </GridItem>
            );
          })}
        </Grid>
      )}
      {editing && !readOnly && <DependencyDialog dep={editing === 'new' ? null : editing} onClose={() => setEditing(null)} onSaved={() => void deps.reload()} />}
      {confirm?.kind === 'approve' && !readOnly && (
        <ConfirmDialog
          title={`Approve the start command for ${confirm.dep.name} in ${envName}?`}
          description="DevTakeoff will only run this exact command, and asks again before every run."
          confirmLabel="Approve"
          onClose={() => setConfirm(null)}
          onConfirm={async () => {
            const live = deps.data?.find((x) => x.id === confirm.dep.id) ?? confirm.dep;
            try {
              replace(await api.approveDependency(projectId, live.id, true, activeProfile?.id, live.commandHash));
              toast.success(`Approved ${live.name} in ${envName}`);
            } catch (err) {
              if (err instanceof ApiError && err.code === 'APPROVAL_STALE') {
                const fresh = await api.listDependencies(projectId);
                deps.setData(fresh);
                const next = fresh.find((x) => x.id === live.id);
                if (next) setConfirm({ kind: 'approve', dep: next });
              }
              throw err;
            }
          }}
        >
          <DependencyCommandBlock dep={deps.data?.find((x) => x.id === confirm.dep.id) ?? confirm.dep} command={eff(confirm.dep)?.startCommand ?? confirm.dep.startCommand} envName={envName} />
        </ConfirmDialog>
      )}
      {confirm?.kind === 'start' && (
        <ConfirmDialog
          title={`Start ${confirm.dep.name} in ${envName}?`}
          description={`Runs this command on your machine. Its output appears in Logs as dep:${confirm.dep.name}.`}
          confirmLabel="Start"
          onClose={() => setConfirm(null)}
          onConfirm={async () => {
            replace(await api.startDependency(projectId, confirm.dep.id, activeProfile?.id));
            toast.success(`Starting ${confirm.dep.name} in ${envName}`);
          }}
        >
          <DependencyCommandBlock dep={deps.data?.find((x) => x.id === confirm.dep.id) ?? confirm.dep} command={eff(confirm.dep)?.startCommand ?? confirm.dep.startCommand} envName={envName} />
        </ConfirmDialog>
      )}
      {confirm?.kind === 'delete' && !readOnly && (
        <ConfirmDialog
          title={`Remove ${confirm.dep.name}?`}
          description="Removes it from DevTakeoff. Nothing is stopped or deleted on your machine. Services that depend on it keep the name in their list."
          danger
          confirmLabel="Remove"
          onClose={() => setConfirm(null)}
          onConfirm={async () => {
            await api.deleteDependency(projectId, confirm.dep.id);
            toast.success(`Removed ${confirm.dep.name}`);
            void deps.reload();
          }}
        />
      )}
    </ProjectFrame>
  );
}
