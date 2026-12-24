import { useEffect, useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
  DescriptionItem,
  DescriptionList,
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldTitle,
  Grid,
  GridItem,
  InlineCode,
  Input,
  NativeSelect,
  NativeSelectOption,
  PageState,
  RelativeTime,
  Stack,
  Switch,
  Text,
} from '@coditas-ai/sunset-ui';
import { api, signOut } from '../api/client';
import { GuardedButton } from '../components/GuardedButton';
import type { Settings, StartOrder } from '../api/types';
import { useApp, useReadOnlyGuard } from '../state/app';
import { useProject } from '../state/project';
import { useToast } from '../state/toast';
import { useResource } from '../hooks/useResource';
import { ProjectFrame } from '../components/ProjectLayout';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { ErrorAlert } from '../components/Feedback';
import { shortRepoUrl, SyncDialog } from '../components/RepoSource';
import { LocalScanDialog } from '../components/LocalScanDialog';

function SwitchField({ id, title, description, checked, onChange }: { id: string; title: string; description: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <FieldLabel htmlFor={id}>
      <Field orientation="horizontal">
        <Switch id={id} checked={checked} onCheckedChange={onChange} />
        <FieldContent>
          <FieldTitle>{title}</FieldTitle>
          <FieldDescription>{description}</FieldDescription>
        </FieldContent>
      </Field>
    </FieldLabel>
  );
}

export function SettingsPage() {
  const { projectId, detail, reloadDetail, reloadServices, reloadProfiles, reloadEffective } = useProject();
  const { info, reloadProjects } = useApp();
  const readOnly = useReadOnlyGuard();
  const toast = useToast();
  const [signingOut, setSigningOut] = useState(false);
  const navigate = useNavigate();
  const res = useResource(() => api.getSettings(projectId), [projectId]);
  const [form, setForm] = useState<Settings | null>(null);
  const [saving, setSaving] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [rescanning, setRescanning] = useState(false);
  const team = info?.mode === 'team';
  const repo = detail?.repo ?? null;
  const upload = detail?.upload ?? null;

  useEffect(() => {
    if (res.data) setForm(res.data);
  }, [res.data]);

  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setForm((f) => (f ? { ...f, [k]: v } : f));
  const shutdownBad = form ? !(Number.isFinite(form.shutdownTimeoutSec) && form.shutdownTimeoutSec >= 1 && form.shutdownTimeoutSec <= 300) : false;
  const healthBad = form ? !(Number.isFinite(form.healthTimeoutSec) && form.healthTimeoutSec >= 1 && form.healthTimeoutSec <= 600) : false;
  const dirty = form && res.data ? JSON.stringify(form) !== JSON.stringify(res.data) : false;

  const save = async (e: FormEvent) => {
    e.preventDefault();
    if (!form || shutdownBad || healthBad || readOnly) return;
    setSaving(true);
    try {
      const s = await api.saveSettings(projectId, form);
      res.setData(s);
      toast.success('Settings saved');
    } catch (err) {
      toast.error(err);
    } finally {
      setSaving(false);
    }
  };

  return (
    <ProjectFrame section="Settings" description="How DevTakeoff starts, watches and stops this project.">
      {res.error && <ErrorAlert message={res.error.message} hint={res.error.hint} onRetry={res.reload} />}
      <Grid>
        <GridItem spanMd={8} spanLg={7}>
          {!form ? (
            <PageState state="loading" compact title="Loading settings" />
          ) : (
            <Card as="form" onSubmit={save}>
              <CardHeader>
                <CardTitle>Runtime</CardTitle>
                <CardDescription>Applies to every environment of this project.</CardDescription>
              </CardHeader>
              <CardContent>
                <FieldGroup>
                  <Grid columns={2}>
                    <GridItem>
                      <Field data-invalid={shutdownBad || undefined}>
                        <FieldLabel htmlFor="st-shutdown">Shutdown grace (seconds)</FieldLabel>
                        <Input id="st-shutdown" type="number" min={1} max={300} value={String(form.shutdownTimeoutSec)} onChange={(e) => set('shutdownTimeoutSec', Number(e.target.value))} aria-invalid={shutdownBad} />
                        {shutdownBad ? <FieldError>Use 1 to 300 seconds.</FieldError> : <FieldDescription>Time to exit after SIGTERM before SIGKILL.</FieldDescription>}
                      </Field>
                    </GridItem>
                    <GridItem>
                      <Field data-invalid={healthBad || undefined}>
                        <FieldLabel htmlFor="st-health">Health timeout (seconds)</FieldLabel>
                        <Input id="st-health" type="number" min={1} max={600} value={String(form.healthTimeoutSec)} onChange={(e) => set('healthTimeoutSec', Number(e.target.value))} aria-invalid={healthBad} />
                        {healthBad ? <FieldError>Use 1 to 600 seconds.</FieldError> : <FieldDescription>How long a service may take to become healthy.</FieldDescription>}
                      </Field>
                    </GridItem>
                  </Grid>
                  <Field>
                    <FieldLabel htmlFor="st-order">Start order</FieldLabel>
                    <NativeSelect id="st-order" value={form.startOrder} onChange={(e) => set('startOrder', e.target.value as StartOrder)}>
                      <NativeSelectOption value="dependency">Dependencies first</NativeSelectOption>
                      <NativeSelectOption value="parallel">All at once</NativeSelectOption>
                    </NativeSelect>
                  </Field>
                  <SwitchField id="st-restart" title="Restart crashed services" description="Restart a service when it exits with an error." checked={form.autoRestart} onChange={(v) => set('autoRestart', v)} />
                  <SwitchField id="st-watch" title="Watch project files" description="Flag the analysis as out of date when Go or config files change." checked={form.watchFiles} onChange={(v) => set('watchFiles', v)} />
                </FieldGroup>
              </CardContent>
              <CardFooter justify="end">
                <Stack direction="row" gap={2}>
                  <Button variant="secondary" onClick={() => res.data && setForm(res.data)} disabled={!dirty || saving}>
                    Discard
                  </Button>
                  <GuardedButton type="submit" disabledReason={readOnly} loading={saving} disabled={!dirty || shutdownBad || healthBad}>
                    Save
                  </GuardedButton>
                </Stack>
              </CardFooter>
            </Card>
          )}
        </GridItem>
        <GridItem spanMd={8} spanLg={5}>
          <Stack gap={3}>
            <Card>
              <CardHeader>
                <CardTitle>About DevTakeoff</CardTitle>
              </CardHeader>
              <CardContent>
                <DescriptionList>
                  <DescriptionItem label="Mode">
                    {info ? (
                      <Badge variant={info.mode === 'hosted' ? 'warning' : 'success'}>
                        {info.mode === 'hosted' ? 'Hosted demo' : info.mode === 'team' ? 'Team (shared server)' : 'Local'}
                      </Badge>
                    ) : (
                      '…'
                    )}
                  </DescriptionItem>
                  <DescriptionItem label="Version">{info?.version ?? '…'}</DescriptionItem>
                  <DescriptionItem label="Runs services">{info ? (info.executionEnabled ? 'Yes' : team ? 'No (shared server)' : 'No (hosted demo)') : '…'}</DescriptionItem>
                  {!team && (
                    <DescriptionItem label="Allowed folders" muted={!info?.allowedRoots.length}>
                      {info?.allowedRoots.length ? (
                        <Stack gap={1}>
                          {info.allowedRoots.map((r) => (
                            <InlineCode key={r}>{r}</InlineCode>
                          ))}
                        </Stack>
                      ) : (
                        'Any folder'
                      )}
                    </DescriptionItem>
                  )}
                  {!team && (
                    <DescriptionItem label="Project path">
                      <InlineCode>{detail?.path ?? '…'}</InlineCode>
                    </DescriptionItem>
                  )}
                </DescriptionList>
              </CardContent>
            </Card>
            {repo && (
              <Card>
                <CardHeader>
                  <CardTitle>Source</CardTitle>
                  <CardDescription>This project is a downloaded copy of a Git repository.</CardDescription>
                </CardHeader>
                <CardContent>
                  <DescriptionList>
                    <DescriptionItem label="Repository">
                      <InlineCode>{shortRepoUrl(repo.url)}</InlineCode>
                    </DescriptionItem>
                    <DescriptionItem label="Branch or tag">{repo.ref || 'Default branch'}</DescriptionItem>
                    <DescriptionItem label="Last synced">
                      <RelativeTime date={repo.syncedAt} />
                    </DescriptionItem>
                  </DescriptionList>
                </CardContent>
                <CardFooter>
                  <GuardedButton variant="secondary" disabledReason={readOnly} onClick={() => setSyncing(true)}>
                    Sync from git
                  </GuardedButton>
                </CardFooter>
              </Card>
            )}
            {upload && (
              <Card>
                <CardHeader>
                  <CardTitle>Source</CardTitle>
                  <CardDescription>This project is a copy of a folder on your computer, read by your browser. Secret values were not copied.</CardDescription>
                </CardHeader>
                <CardContent>
                  <DescriptionList>
                    <DescriptionItem label="Folder">
                      <InlineCode>{upload.folder}</InlineCode>
                    </DescriptionItem>
                    <DescriptionItem label="Last scanned">
                      <RelativeTime date={upload.scannedAt} />
                    </DescriptionItem>
                  </DescriptionList>
                </CardContent>
                <CardFooter>
                  <GuardedButton variant="secondary" disabledReason={readOnly} onClick={() => setRescanning(true)}>
                    Scan folder again
                  </GuardedButton>
                </CardFooter>
              </Card>
            )}
            {info?.mode === 'local' && (
              <Card>
                <CardHeader>
                  <CardTitle>Session</CardTitle>
                  <CardDescription>
                    This browser keeps the sign-in token from your terminal link. Sign out to remove it from this browser. Open the link printed in your terminal to
                    sign in again.
                  </CardDescription>
                </CardHeader>
                <CardFooter>
                  <Button variant="secondary" onClick={() => setSigningOut(true)}>
                    Sign out
                  </Button>
                </CardFooter>
              </Card>
            )}
            <Card tone="destructive">
              <CardHeader>
                <CardTitle>Remove project</CardTitle>
                <CardDescription>
                  {team
                    ? `Removes this project from DevTakeoff: its environments, stored values and settings. It also deletes the downloaded copy of the code on the server; ${upload ? 'the folder on your computer' : 'your repository itself'} is not touched.`
                    : 'Removes this project from DevTakeoff: its environments, stored values and settings. Your project files are not deleted or changed.'}
                </CardDescription>
              </CardHeader>
              <CardFooter>
                <GuardedButton variant="outline-destructive" disabledReason={readOnly} onClick={() => setRemoving(true)}>
                  Remove from DevTakeoff
                </GuardedButton>
              </CardFooter>
            </Card>
          </Stack>
        </GridItem>
      </Grid>
      {signingOut && (
        <ConfirmDialog
          title="Sign out of DevTakeoff?"
          description="This browser forgets its sign-in token. Running services keep running. To sign in again, open the link printed in your terminal."
          confirmLabel="Sign out"
          onClose={() => setSigningOut(false)}
          onConfirm={async () => {
            signOut();
          }}
        />
      )}
      {rescanning && upload && detail && (
        <LocalScanDialog
          onClose={() => setRescanning(false)}
          rescan={{
            project: { id: projectId, name: detail.name },
            folder: upload.folder,
            onDone: () => Promise.all([reloadDetail(), reloadServices(), reloadProfiles(), reloadEffective()]),
          }}
        />
      )}
      {syncing && repo && detail && (
        <SyncDialog
          project={{ id: projectId, name: detail.name, repo }}
          onClose={() => setSyncing(false)}
          onSynced={() => Promise.all([reloadDetail(), reloadServices(), reloadProfiles(), reloadEffective()])}
        />
      )}
      {removing && !readOnly && (
        <ConfirmDialog
          title={`Remove ${detail?.name ?? 'this project'} from DevTakeoff?`}
          description={
            team
              ? upload
                ? 'DevTakeoff forgets this project and everything it stored for it, and deletes its copy of the code on the server. The folder on your computer is not touched; you can scan it again later.'
                : 'DevTakeoff forgets this project and everything it stored for it, and deletes the downloaded copy of the code. Your repository is not touched; you can add it again later.'
              : 'DevTakeoff forgets this project and everything it stored for it. Files on disk stay exactly as they are; you can import the folder again later.'
          }
          danger
          confirmLabel="Remove"
          onClose={() => setRemoving(false)}
          onConfirm={async () => {
            await api.deleteProject(projectId);
            toast.success('Project removed from DevTakeoff');
            await reloadProjects();
            navigate('/');
          }}
        />
      )}
      <Text size="xs" tone="muted">
        DevTakeoff never writes project files without asking, and never runs a command you haven't approved.
      </Text>
    </ProjectFrame>
  );
}
