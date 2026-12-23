import { useEffect, useState, type FormEvent } from 'react';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldLegend,
  FieldSet,
  FieldTitle,
  Grid,
  GridItem,
  Input,
  Skeleton,
  Stack,
  Switch,
} from '@coditas-ai/sunset-ui';
import { PlusIcon, TrashIcon } from '@phosphor-icons/react';
import { ApiError, api, errorMessage } from '../../api/client';
import type { Dependency, Profile, Service } from '../../api/types';
import { commandLine } from '../../lib/format';
import {
  changesCommand,
  dependencyOverridePayload,
  dependencyOverrideToForm,
  parsePort,
  serviceOverridePayload,
  serviceOverrideToForm,
  validateServiceOverride,
  type DependencyOverrideForm,
  type ServiceOverrideForm,
} from '../../lib/overrides';
import { useToast } from '../../state/toast';

interface ServiceProps {
  projectId: number;
  profile: Profile;
  /** Base (shared) service, for "inherits" placeholders. */
  base: Service;
  onClose: () => void;
  onSaved: () => void;
}

function ErrorBox({ error }: { error: { message: string; hint?: string } | null }) {
  if (!error) return null;
  return (
    <Alert variant="destructive">
      <AlertTitle>{error.message}</AlertTitle>
      {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
    </Alert>
  );
}

function EnabledSwitch({ checked, onChange, label, description }: { checked: boolean; onChange: (v: boolean) => void; label: string; description: string }) {
  return (
    <FieldLabel>
      <Field orientation="horizontal">
        <Switch checked={checked} onCheckedChange={onChange} aria-label={label} />
        <FieldContent>
          <FieldTitle>{label}</FieldTitle>
          <FieldDescription>{description}</FieldDescription>
        </FieldContent>
      </Field>
    </FieldLabel>
  );
}

/** Edit how one service runs in one environment. Blank fields inherit the base. */
export function ServiceOverrideDialog({ projectId, profile, base, onClose, onSaved }: ServiceProps) {
  const toast = useToast();
  const [initial, setInitial] = useState<ServiceOverrideForm | null>(null);
  const [form, setForm] = useState<ServiceOverrideForm | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .getServiceOverride(projectId, profile.id, base.id)
      .then((o) => serviceOverrideToForm(o))
      .catch((e: unknown) => {
        if (e instanceof ApiError && e.status === 404) return serviceOverrideToForm(null);
        setError(errorMessage(e));
        return serviceOverrideToForm(null);
      })
      .then((f) => {
        if (cancelled) return;
        setInitial(f);
        setForm(f);
      });
    return () => {
      cancelled = true;
    };
  }, [projectId, profile.id, base.id]);

  const set = <K extends keyof ServiceOverrideForm>(k: K, v: ServiceOverrideForm[K]) => setForm((f) => (f ? { ...f, [k]: v } : f));
  const errors = form ? validateServiceOverride(form) : {};
  const reapprove = form && initial ? changesCommand(form, initial) : false;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!form || errors.port || errors.env) return;
    setBusy(true);
    setError(null);
    try {
      await api.putServiceOverride(projectId, profile.id, base.id, serviceOverridePayload(form, profile.id, base.id));
      toast.success(`Saved ${base.name} for ${profile.name}`);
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
      <DialogContent size="lg" closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>
            {base.name} in {profile.name}
          </DialogTitle>
          <DialogDescription>Leave a field blank to use the base value shown in it.</DialogDescription>
        </DialogHeader>
        {!form ? (
          <Skeleton />
        ) : (
          <form id="svc-override-form" onSubmit={submit}>
            <Stack gap={8}>
              <FieldGroup>
                <EnabledSwitch
                  checked={form.enabled}
                  onChange={(v) => set('enabled', v)}
                  label={`Run in ${profile.name}`}
                  description={form.enabled ? 'Starts with Start all in this environment.' : `Skipped in ${profile.name}.`}
                />
                <Grid columns={2}>
                  <GridItem>
                    <Field>
                      <FieldLabel htmlFor="ov-workdir">Working folder</FieldLabel>
                      <Input id="ov-workdir" mono value={form.workDir} onChange={(e) => set('workDir', e.target.value)} placeholder={base.workDir || '.'} />
                    </Field>
                  </GridItem>
                  <GridItem>
                    <Field>
                      <FieldLabel htmlFor="ov-command">Command</FieldLabel>
                      <Input id="ov-command" mono value={form.command} onChange={(e) => set('command', e.target.value)} placeholder={base.command} />
                    </Field>
                  </GridItem>
                  <GridItem>
                    <Field>
                      <FieldLabel htmlFor="ov-args">Arguments</FieldLabel>
                      <Input id="ov-args" mono value={form.args} onChange={(e) => set('args', e.target.value)} placeholder={commandLine('', base.args).trim() || 'none'} />
                    </Field>
                  </GridItem>
                  <GridItem>
                    <Field data-invalid={errors.port ? true : undefined}>
                      <FieldLabel htmlFor="ov-port">Port</FieldLabel>
                      <Input id="ov-port" inputMode="numeric" value={form.port} onChange={(e) => set('port', e.target.value)} placeholder={base.port ? String(base.port) : 'none'} aria-invalid={Boolean(errors.port)} />
                      {errors.port && <FieldError>{errors.port}</FieldError>}
                    </Field>
                  </GridItem>
                </Grid>
                <Field>
                  <FieldLabel htmlFor="ov-health">Health URL</FieldLabel>
                  <Input id="ov-health" mono value={form.healthUrl} onChange={(e) => set('healthUrl', e.target.value)} placeholder={base.healthUrl ?? 'none'} />
                </Field>
                {reapprove && (
                  <Field data-invalid>
                    <FieldError>Changing what runs means approving the command again in {profile.name}.</FieldError>
                  </Field>
                )}
                <FieldSet>
                  <FieldLegend variant="label">Environment overrides</FieldLegend>
                  <FieldDescription>Merged key by key over the base service's overrides. Non-secret values only.</FieldDescription>
                  <Stack gap={2}>
                    {form.env.map((row, i) => (
                      <Stack key={i} direction="row" gap={2} align="center">
                        <Input
                          aria-label={`Override ${i + 1} name`}
                          mono
                          value={row.key}
                          placeholder="NAME"
                          onChange={(e) => set('env', form.env.map((r, j) => (j === i ? { ...r, key: e.target.value } : r)))}
                        />
                        <Input
                          aria-label={`Override ${i + 1} value`}
                          mono
                          value={row.value}
                          placeholder="value"
                          onChange={(e) => set('env', form.env.map((r, j) => (j === i ? { ...r, value: e.target.value } : r)))}
                        />
                        <Button variant="ghost" square aria-label={`Remove ${row.key || 'override'}`} onClick={() => set('env', form.env.filter((_, j) => j !== i))}>
                          <TrashIcon weight="duotone" />
                        </Button>
                      </Stack>
                    ))}
                    <div>
                      <Button variant="ghost" size="small" onClick={() => set('env', [...form.env, { key: '', value: '' }])}>
                        <PlusIcon /> Add override
                      </Button>
                    </div>
                    {errors.env && <FieldError>{errors.env}</FieldError>}
                  </Stack>
                </FieldSet>
              </FieldGroup>
              <ErrorBox error={error} />
            </Stack>
          </form>
        )}
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" form="svc-override-form" loading={busy} disabled={!form || Boolean(errors.port || errors.env)}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

interface DependencyProps {
  projectId: number;
  profile: Profile;
  base: Dependency;
  onClose: () => void;
  onSaved: () => void;
}

export function DependencyOverrideDialog({ projectId, profile, base, onClose, onSaved }: DependencyProps) {
  const toast = useToast();
  const [form, setForm] = useState<DependencyOverrideForm | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .getDependencyOverride(projectId, profile.id, base.id)
      .then((o) => dependencyOverrideToForm(o))
      .catch((e: unknown) => {
        if (!(e instanceof ApiError && e.status === 404)) setError(errorMessage(e));
        return dependencyOverrideToForm(null);
      })
      .then((f) => !cancelled && setForm(f));
    return () => {
      cancelled = true;
    };
  }, [projectId, profile.id, base.id]);

  const set = <K extends keyof DependencyOverrideForm>(k: K, v: DependencyOverrideForm[K]) => setForm((f) => (f ? { ...f, [k]: v } : f));
  const portError = form ? parsePort(form.port).error : undefined;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!form || portError) return;
    setBusy(true);
    setError(null);
    try {
      await api.putDependencyOverride(projectId, profile.id, base.id, dependencyOverridePayload(form, profile.id, base.id));
      toast.success(`Saved ${base.name} for ${profile.name}`);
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
          <DialogTitle>
            {base.name} in {profile.name}
          </DialogTitle>
          <DialogDescription>Leave a field blank to use the base value shown in it.</DialogDescription>
        </DialogHeader>
        {!form ? (
          <Skeleton />
        ) : (
          <form id="dep-override-form" onSubmit={submit}>
            <Stack gap={6}>
              <FieldGroup>
                <EnabledSwitch checked={form.enabled} onChange={(v) => set('enabled', v)} label={`Use in ${profile.name}`} description={form.enabled ? 'Checked and started in this environment.' : `Ignored in ${profile.name}.`} />
                <Grid columns={2}>
                  <GridItem>
                    <Field>
                      <FieldLabel htmlFor="dov-host">Host</FieldLabel>
                      <Input id="dov-host" mono value={form.host} onChange={(e) => set('host', e.target.value)} placeholder={base.host} />
                    </Field>
                  </GridItem>
                  <GridItem>
                    <Field data-invalid={portError ? true : undefined}>
                      <FieldLabel htmlFor="dov-port">Port</FieldLabel>
                      <Input id="dov-port" inputMode="numeric" value={form.port} onChange={(e) => set('port', e.target.value)} placeholder={String(base.port)} aria-invalid={Boolean(portError)} />
                      {portError && <FieldError>{portError}</FieldError>}
                    </Field>
                  </GridItem>
                </Grid>
                <Field>
                  <FieldLabel htmlFor="dov-cmd">Start command</FieldLabel>
                  <Input id="dov-cmd" mono value={form.startCommand} onChange={(e) => set('startCommand', e.target.value)} placeholder={base.startCommand ?? 'none'} />
                  <FieldDescription>A changed command must be approved again in {profile.name}.</FieldDescription>
                </Field>
              </FieldGroup>
              <ErrorBox error={error} />
            </Stack>
          </form>
        )}
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" form="dep-override-form" loading={busy} disabled={!form || Boolean(portError)}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
