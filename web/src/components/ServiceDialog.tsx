import { useState, type FormEvent } from 'react';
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
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldLegend,
  FieldSet,
  FilterChip,
  Grid,
  GridItem,
  Input,
  Stack,
  Text,
} from '@coditas-ai/sunset-ui';
import { PlusIcon, TrashIcon } from '@phosphor-icons/react';
import { api, errorMessage } from '../api/client';
import type { Service, ServiceInput } from '../api/types';
import { useProject } from '../state/project';
import { useToast } from '../state/toast';
import { commandLine, splitArgs } from '../lib/format';
import { looksSecret } from '../lib/secrets';

interface Props {
  service: Service | null; // null = create
  dependencyNames: string[];
  onClose: () => void;
}

type EnvRow = { key: string; value: string };

/** Create / edit a service (one-step form, so a Dialog per Sunset rules). */
export function ServiceDialog({ service, dependencyNames, onClose }: Props) {
  const { projectId, services, upsertService } = useProject();
  const toast = useToast();
  const [name, setName] = useState(service?.name ?? '');
  const [workDir, setWorkDir] = useState(service?.workDir ?? '.');
  const [command, setCommand] = useState(service?.command ?? '');
  const [args, setArgs] = useState(service ? commandLine('', service.args).trim() : '');
  const [port, setPort] = useState(service?.port ? String(service.port) : '');
  const [healthUrl, setHealthUrl] = useState(service?.healthUrl ?? '');
  const [dependsOn, setDependsOn] = useState<string[]>(service?.dependsOn ?? []);
  const [env, setEnv] = useState<EnvRow[]>(Object.entries(service?.env ?? {}).map(([key, value]) => ({ key, value })));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);

  const options = Array.from(new Set([...(services ?? []).filter((s) => s.id !== service?.id).map((s) => s.name), ...dependencyNames])).sort();
  const parsedArgs = splitArgs(args);
  const commandChanged = service
    ? service.command !== command.trim() || commandLine('', service.args) !== commandLine('', parsedArgs) || service.workDir !== workDir.trim()
    : false;
  const secretOverrides = env.filter((r) => r.key && looksSecret(r.key)).map((r) => r.key);
  const portNum = port.trim() ? Number(port) : null;
  const portInvalid = portNum !== null && (!Number.isInteger(portNum) || portNum < 1 || portNum > 65535);

  const toggleDep = (n: string, on: boolean) => setDependsOn((d) => (on ? [...d.filter((x) => x !== n), n] : d.filter((x) => x !== n)));

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (portInvalid || secretOverrides.length) return;
    const body: ServiceInput = {
      name: name.trim(),
      workDir: workDir.trim() || '.',
      command: command.trim(),
      args: parsedArgs,
      port: portNum,
      healthUrl: healthUrl.trim() || null,
      dependsOn,
      env: Object.fromEntries(env.filter((r) => r.key.trim()).map((r) => [r.key.trim(), r.value])),
    };
    setBusy(true);
    setError(null);
    try {
      const saved = service ? await api.updateService(projectId, service.id, body) : await api.createService(projectId, body);
      upsertService(saved);
      toast.success(service ? `Saved ${saved.name}` : `Added ${saved.name}`);
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()} confirmDiscard>
      <DialogContent size="lg" closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>{service ? `Edit ${service.name}` : 'Add service'}</DialogTitle>
          <DialogDescription>Base settings, shared by every environment. Override them for one environment under Environment › Config.</DialogDescription>
        </DialogHeader>
        <form id="service-form" onSubmit={submit}>
          <Stack gap={8}>
            <FieldGroup>
              <Grid columns={2}>
                <GridItem>
                  <Field>
                    <FieldLabel htmlFor="svc-name" required>
                      Name
                    </FieldLabel>
                    <Input id="svc-name" value={name} onChange={(e) => setName(e.target.value)} required autoFocus />
                  </Field>
                </GridItem>
                <GridItem>
                  <Field>
                    <FieldLabel htmlFor="svc-workdir">Working folder</FieldLabel>
                    <Input id="svc-workdir" mono value={workDir} onChange={(e) => setWorkDir(e.target.value)} />
                    <FieldDescription>Relative to the project root.</FieldDescription>
                  </Field>
                </GridItem>
                <GridItem>
                  <Field>
                    <FieldLabel htmlFor="svc-cmd" required>
                      Command
                    </FieldLabel>
                    <Input id="svc-cmd" mono value={command} onChange={(e) => setCommand(e.target.value)} placeholder="go" required />
                  </Field>
                </GridItem>
                <GridItem>
                  <Field>
                    <FieldLabel htmlFor="svc-args">Arguments</FieldLabel>
                    <Input id="svc-args" mono value={args} onChange={(e) => setArgs(e.target.value)} placeholder="run ./cmd/api" />
                  </Field>
                </GridItem>
              </Grid>
              <Field data-invalid={commandChanged && service?.commandApproved ? true : undefined}>
                <FieldDescription>
                  Runs: <Text weight="medium">{commandLine(command.trim(), parsedArgs) || '—'}</Text>
                </FieldDescription>
                {commandChanged && service?.commandApproved && <FieldError>Saving resets approval. You'll need to approve the new command before it can start.</FieldError>}
              </Field>
              <Grid columns={2}>
                <GridItem>
                  <Field data-invalid={portInvalid || undefined}>
                    <FieldLabel htmlFor="svc-port">Port</FieldLabel>
                    <Input id="svc-port" inputMode="numeric" value={port} onChange={(e) => setPort(e.target.value)} placeholder="8080" aria-invalid={portInvalid} />
                    {portInvalid && <FieldError>Use a port from 1 to 65535.</FieldError>}
                  </Field>
                </GridItem>
                <GridItem>
                  <Field>
                    <FieldLabel htmlFor="svc-health">Health URL</FieldLabel>
                    <Input id="svc-health" mono value={healthUrl} onChange={(e) => setHealthUrl(e.target.value)} placeholder="http://localhost:8080/health" />
                  </Field>
                </GridItem>
              </Grid>
              <FieldSet>
                <FieldLegend variant="label">Depends on</FieldLegend>
                {options.length === 0 ? (
                  <FieldDescription>No other services or dependencies yet.</FieldDescription>
                ) : (
                  <Stack direction="row" gap={2} wrap>
                    {options.map((o) => (
                      <FilterChip key={o} pressed={dependsOn.includes(o)} onPressedChange={(on) => toggleDep(o, on)}>
                        {o}
                      </FilterChip>
                    ))}
                  </Stack>
                )}
              </FieldSet>
              <FieldSet>
                <FieldLegend variant="label">Environment overrides</FieldLegend>
                <FieldDescription>Non-secret values for this service only, on top of the active profile.</FieldDescription>
                <Stack gap={2}>
                  {env.map((row, i) => (
                    <Stack key={i} direction="row" gap={2} align="center">
                      <Input
                        aria-label={`Override ${i + 1} name`}
                        mono
                        value={row.key}
                        placeholder="NAME"
                        onChange={(e) => setEnv((rows) => rows.map((r, j) => (j === i ? { ...r, key: e.target.value } : r)))}
                      />
                      <Input
                        aria-label={`Override ${i + 1} value`}
                        mono
                        value={row.value}
                        placeholder="value"
                        onChange={(e) => setEnv((rows) => rows.map((r, j) => (j === i ? { ...r, value: e.target.value } : r)))}
                      />
                      <Button variant="ghost" square aria-label={`Remove ${row.key || 'override'}`} onClick={() => setEnv((rows) => rows.filter((_, j) => j !== i))}>
                        <TrashIcon weight="duotone" />
                      </Button>
                    </Stack>
                  ))}
                  <div>
                    <Button variant="ghost" size="small" onClick={() => setEnv((r) => [...r, { key: '', value: '' }])}>
                      <PlusIcon /> Add override
                    </Button>
                  </div>
                  {secretOverrides.length > 0 && (
                    <FieldError>
                      {secretOverrides.join(', ')} look like secrets. Overrides aren't encrypted, so set these in a profile instead.
                    </FieldError>
                  )}
                </Stack>
              </FieldSet>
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
          <Button type="submit" form="service-form" loading={busy} disabled={portInvalid || !name.trim() || !command.trim() || secretOverrides.length > 0}>
            {service ? 'Save' : 'Add service'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
