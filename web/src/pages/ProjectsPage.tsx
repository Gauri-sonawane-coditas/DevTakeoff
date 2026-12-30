import { useEffect, useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
  Grid,
  GridItem,
  Input,
  PageState,
  RelativeTime,
  Section,
  Stack,
  StatCard,
  StatCardRow,
  Step,
  Stepper,
  Text,
} from '@coditas-ai/sunset-ui';
import { FileMagnifyingGlassIcon, FolderOpenIcon, RocketLaunchIcon, StackIcon } from '@phosphor-icons/react';
import { ApiError, api, errorMessage } from '../api/client';
import { useApp, useReadOnlyGuard } from '../state/app';
import { GuardedButton } from '../components/GuardedButton';
import { useToast } from '../state/toast';
import { DirectoryBrowser } from '../components/DirectoryBrowser';
import { EmptyState, ErrorAlert } from '../components/Feedback';
import { PageFrame } from '../components/PageFrame';
import { HOW_IT_WORKS_PATH } from '../lib/links';
import { AddProjectDialog } from '../components/AddProjectDialog';
import { RemoveProjectDialog } from '../components/RemoveProjectDialog';
import { RepoLine, UploadLine } from '../components/RepoSource';
import type { Project } from '../api/types';

const STEPS = ['Scan files', 'Detect stack', 'Find variables', 'Build inventory'];

function ImportDialog({ onClose }: { onClose: () => void }) {
  const { info, reloadProjects } = useApp();
  const navigate = useNavigate();
  const toast = useToast();
  const [path, setPath] = useState(info?.allowedRoots[0] ?? '');
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);
  const [step, setStep] = useState(0);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);
  // The OS folder chooser is the default; the in-app list is the fallback.
  const [picking, setPicking] = useState(false);
  const [showList, setShowList] = useState(false);
  const [pickNote, setPickNote] = useState<string | null>(null);

  const choose = async () => {
    setPicking(true);
    setPickNote(null);
    setError(null);
    try {
      const r = await api.pickFolder(path.trim() || undefined);
      if (!r.cancelled && r.path) setPath(r.path);
    } catch (err) {
      const e = errorMessage(err);
      if (err instanceof ApiError && err.code === 'PICKER_UNAVAILABLE') {
        // No desktop to open a dialog on (remote/headless): use the in-app list.
        setPickNote([e.message, e.hint].filter(Boolean).join('. '));
        setShowList(true);
      } else {
        setError(e);
      }
    } finally {
      setPicking(false);
    }
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!path.trim()) return;
    setBusy(true);
    setError(null);
    setStep(0);
    const ticker = setInterval(() => setStep((s) => Math.min(s + 1, STEPS.length - 1)), 700);
    try {
      const p = await api.importProject(path.trim(), name.trim() || undefined);
      await reloadProjects();
      toast.success(`Imported ${p.name}`);
      onClose();
      navigate(`/p/${p.id}`);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      clearInterval(ticker);
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent size="lg" closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>Import project</DialogTitle>
        </DialogHeader>
        <form id="import-form" onSubmit={submit}>
          <Stack gap={8}>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="import-path">Project folder</FieldLabel>
                <Stack direction="row" gap={2}>
                  <Input id="import-path" mono value={path} onChange={(e) => setPath(e.target.value)} placeholder="/home/you/code/shop" autoComplete="off" spellCheck={false} disabled={busy} />
                  <Button type="button" variant="secondary" onClick={choose} loading={picking} disabled={busy}>
                    <FolderOpenIcon weight="duotone" />
                    Choose folder…
                  </Button>
                </Stack>
                <FieldDescription>
                  {picking
                    ? 'Waiting for you to pick a folder in the window that just opened…'
                    : pickNote ?? 'Choose the folder on your computer, or paste its path. Importing only reads files.'}
                </FieldDescription>
              </Field>
              {!busy && (
                <Stack gap={2}>
                  <Button type="button" variant="link" inline onClick={() => setShowList((v) => !v)}>
                    {showList ? 'Hide folder list' : 'Browse folders inside DevTakeoff instead'}
                  </Button>
                  {showList && <DirectoryBrowser selected={path} onSelect={setPath} />}
                </Stack>
              )}
              <Field>
                <FieldLabel htmlFor="import-name">Name</FieldLabel>
                <Input id="import-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Defaults to the folder name" disabled={busy} />
              </Field>
            </FieldGroup>
            {busy && (
              <Stepper compact>
                {STEPS.map((label, i) => (
                  <Step key={label} label={label} status={i < step ? 'complete' : i === step ? 'current' : 'upcoming'} />
                ))}
              </Stepper>
            )}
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
          <Button type="submit" form="import-form" loading={busy} disabled={!path.trim()}>
            Import and analyze
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function ProjectsPage() {
  const { projects, projectsError, reloadProjects, info } = useApp();
  const readOnly = useReadOnlyGuard();
  const team = info?.mode === 'team';
  const max = info?.maxProjects ?? 0;
  // Team mode: the per-person project limit disables "Add project" with the reason.
  const atLimit = team && max > 0 && (projects?.length ?? 0) >= max;
  const addBlocked = readOnly ?? (atLimit ? `You've reached your limit of ${max} projects. Remove one to add another.` : undefined);
  const addLabel = team ? 'Add project' : 'Import project';
  const [removing, setRemoving] = useState<Project | null>(null);
  const [params, setParams] = useSearchParams();
  const [importing, setImporting] = useState(params.get('import') === '1');

  useEffect(() => {
    if (params.get('import') === '1') {
      setImporting(!addBlocked);
      setParams({}, { replace: true });
    }
  }, [params, setParams, addBlocked]);
  // The hosted demo is read-only: never leave the import dialog open there.
  const showImport = importing && !addBlocked;
  const staleCount = projects?.filter((p) => p.stale).length ?? 0;
  const techCount = new Set((projects ?? []).flatMap((p) => p.stack.map((s) => s.name))).size;

  return (
    <PageFrame
      title="Projects"
      eyebrow={team ? 'Your projects' : 'Local dev environments'}
      description="From codebase to running application, faster."
      hero={
        projects && projects.length > 0 ? (
          <StatCardRow minTileWidth={250}>
            <StatCard icon={<RocketLaunchIcon weight="duotone" />} value={projects.length} label="Projects" description={team ? 'In your private workspace' : 'Imported on this machine'} />
            <StatCard icon={<StackIcon weight="duotone" />} value={techCount} label="Technologies" description="Detected across projects" />
            <StatCard
              icon={<FileMagnifyingGlassIcon weight="duotone" />}
              value={staleCount}
              label="Need re-analysis"
              description="Files changed since last scan"
              tone={staleCount ? 'warning' : 'success'}
            />
          </StatCardRow>
        ) : undefined
      }
      actions={
        <Stack direction="row" gap={3} align="center">
          {team && max > 0 && projects && (
            <Text size="sm" tone="muted">
              {projects.length} of {max} projects
            </Text>
          )}
          <GuardedButton disabledReason={addBlocked} onClick={() => setImporting(true)}>
            {addLabel}
          </GuardedButton>
        </Stack>
      }
    >
      {projectsError && <ErrorAlert message={projectsError} onRetry={reloadProjects} />}
      {projects === null ? (
        <PageState state="loading" title="Loading projects" />
      ) : projects.length === 0 ? (
        <Card>
          <CardContent>
            <EmptyState
              illustration="first-run"
              title={team ? 'Add your first project' : 'Import your first project'}
              action={
                <Stack direction="row" gap={2} justify="center" wrap>
                  <GuardedButton disabledReason={addBlocked} onClick={() => setImporting(true)}>
                    {addLabel}
                  </GuardedButton>
                  <Button variant="secondary" href={HOW_IT_WORKS_PATH}>
                    How it works
                  </Button>
                </Stack>
              }
            >
              {team
                ? 'Pick the project folder on your computer, or paste a Git repository link. DevTakeoff finds the stack, services and environment variables, including env files you never pushed to git. Only you can see your projects.'
                : 'Point DevTakeoff at a project folder. It finds the stack, services and environment variables, so you can launch everything from here.'}
            </EmptyState>
          </CardContent>
        </Card>
      ) : (
        <Section>
          <Grid>
            {projects.map((p) => (
              <GridItem key={p.id} spanMd={4} spanLg={4}>
                <Card href={`/p/${p.id}`}>
                  <CardHeader>
                    <CardTitle icon={<RocketLaunchIcon weight="duotone" />} truncate>
                      {p.name}
                    </CardTitle>
                    <CardDescription>
                      {p.repo ? (
                        <RepoLine repo={p.repo} />
                      ) : p.upload ? (
                        <UploadLine upload={p.upload} />
                      ) : team ? null : (
                        <Text size="sm" tone="muted" truncate>
                          {p.path}
                        </Text>
                      )}
                    </CardDescription>
                  </CardHeader>
                  <CardContent>
                    <Stack direction="row" gap={2} wrap>
                      {p.stack.slice(0, 5).map((s) => (
                        <Badge key={`${s.kind}-${s.name}`} variant="secondary">
                          {s.name}
                        </Badge>
                      ))}
                      {p.stale && <Badge variant="warning">Files changed</Badge>}
                    </Stack>
                  </CardContent>
                  <CardFooter justify="between">
                    <Text size="sm" tone="muted">
                      Analyzed {p.analyzedAt ? <RelativeTime date={p.analyzedAt} /> : 'never'}
                    </Text>
                    <span className="above-card-link">
                      <GuardedButton variant="ghost" size="small" disabledReason={readOnly} aria-label={`Remove ${p.name}`} onClick={() => setRemoving(p)}>
                        Remove
                      </GuardedButton>
                    </span>
                  </CardFooter>
                </Card>
              </GridItem>
            ))}
          </Grid>
        </Section>
      )}
      {removing && !readOnly && <RemoveProjectDialog project={removing} onClose={() => setRemoving(null)} />}
      {showImport && (team ? <AddProjectDialog onClose={() => setImporting(false)} /> : <ImportDialog onClose={() => setImporting(false)} />)}
    </PageFrame>
  );
}
