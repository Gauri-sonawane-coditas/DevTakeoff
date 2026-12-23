import { useCallback, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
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
  CardHeader,
  CardTitle,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Grid,
  Item,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemTitle,
  PageState,
  Stack,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@coditas-ai/sunset-ui';
import { DotsThreeIcon, GlobeIcon, PlusIcon } from '@phosphor-icons/react';
import { api } from '../api/client';
import type { Profile, VariableStatus } from '../api/types';
import { useProject } from '../state/project';
import { useApp, useExecutionGuard, useReadOnlyGuard } from '../state/app';
import { GuardedButton } from '../components/GuardedButton';
import { useToast } from '../state/toast';
import { useResource } from '../hooks/useResource';
import { envBadgeVariant, envCounts, envCountsLabel, sortEnvironments } from '../lib/env';
import { plural } from '../lib/format';
import { ProjectFrame } from '../components/ProjectLayout';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { EmptyState, ErrorAlert } from '../components/Feedback';
import { VariablesPanel } from '../components/env/VariablesPanel';
import { ConfigPanel } from '../components/env/ConfigPanel';
import { LinkedFilesPanel } from '../components/env/LinkedFilesPanel';
import { VariableMatrix } from '../components/env/VariableMatrix';
import { DiscoveredVariables } from '../components/env/DiscoveredVariables';
import { CompareEnvironments } from '../components/env/CompareEnvironments';
import { ImportEnvDialog } from '../components/env/ImportEnvDialog';
import { ExportEnvDialog } from '../components/env/ExportEnvDialog';
import { SetValueDialog } from '../components/env/SetValueDialog';
import { CreateEnvironmentDialog, RenameEnvironmentDialog } from '../components/env/EnvironmentDialogs';

type Tab = 'environments' | 'matrix' | 'discovered' | 'compare';
type Sub = 'variables' | 'config' | 'files';

function EnvironmentDetail({ profile, version, bump }: { profile: Profile; version: number; bump: () => void }) {
  const { projectId, detail, activeProfile, activateProfile, reloadProfiles, reloadDetail, reloadEffective, baseServices, envVersion } = useProject();
  const execBlocked = useExecutionGuard();
  const { info } = useApp();
  const readOnly = useReadOnlyGuard();
  const toast = useToast();
  const [params, setParams] = useSearchParams();
  const sub = (params.get('sub') as Sub) || 'variables';
  const focus = params.get('focus');
  const [dialog, setDialog] = useState<'import' | 'export' | 'rename' | 'delete' | null>(null);
  const isActive = activeProfile?.id === profile.id;

  const setSub = (s: string) => {
    const next = new URLSearchParams(params);
    next.set('sub', s);
    setParams(next, { replace: true });
  };
  const clearFocus = useCallback(() => {
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        next.delete('focus');
        return next;
      },
      { replace: true },
    );
  }, [setParams]);

  const changed = () => {
    bump();
    void reloadProfiles();
    void reloadDetail();
  };

  return (
    <Card>
      <CardHeader divider>
        <CardTitle>
          <Stack direction="row" gap={2} align="center" wrap>
            {profile.name}
            <Badge variant={envBadgeVariant(profile.color)} dot>
              {profile.envKey}
            </Badge>
            {profile.builtin && <Badge variant="secondary">Built-in</Badge>}
            {isActive && <Badge variant="success">Active</Badge>}
          </Stack>
        </CardTitle>
        <CardDescription>{profile.description || `${envCountsLabel(profile)}. Local values are stored on this machine, encrypted.`}</CardDescription>
        <CardAction>
          <Stack direction="row" gap={2}>
            {!isActive && (
              <Button variant="secondary" onClick={() => activateProfile(profile.id)}>
                Make active
              </Button>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger>
                <Button variant="secondary" square aria-label={`More for ${profile.name}`}>
                  <DotsThreeIcon />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuItem onSelect={() => setDialog('import')}>Paste .env content…</DropdownMenuItem>
                <DropdownMenuItem disabled={Boolean(execBlocked)} onSelect={() => setDialog('export')}>
                  Export to file{execBlocked ? (info?.mode === 'team' ? ' (not on the shared server)' : ' (not in hosted demo)') : '…'}
                </DropdownMenuItem>
                <DropdownMenuItem disabled={Boolean(readOnly)} onSelect={() => setDialog('rename')}>
                  Rename{readOnly ? ' (read-only demo)' : '…'}
                </DropdownMenuItem>
                {!profile.builtin && (
                  <>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem variant="destructive" disabled={Boolean(readOnly)} onSelect={() => setDialog('delete')}>
                      Delete environment{readOnly ? ' (read-only demo)' : ''}
                    </DropdownMenuItem>
                  </>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          </Stack>
        </CardAction>
        <Tabs value={sub} onValueChange={setSub} bare>
          <TabsList variant="line" attach="bottom">
            <TabsTrigger value="variables" count={envCounts(profile).local}>
              Variables
            </TabsTrigger>
            <TabsTrigger value="config">Config</TabsTrigger>
            <TabsTrigger value="files" count={envCounts(profile).linked}>
              Linked files
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </CardHeader>
      <CardContent collapse={false}>
        {sub === 'variables' && <VariablesPanel projectId={projectId} profile={profile} focus={focus} onFocusHandled={clearFocus} version={version + envVersion} onChanged={changed} />}
        {sub === 'config' && (
          <ConfigPanel
            projectId={projectId}
            profile={profile}
            baseServices={baseServices ?? []}
            onChanged={() => {
              void reloadEffective();
              void reloadDetail();
            }}
          />
        )}
        {sub === 'files' && <LinkedFilesPanel projectId={projectId} profile={profile} onChanged={changed} onPaste={() => setDialog('import')} />}
      </CardContent>
      {dialog === 'import' && <ImportEnvDialog projectId={projectId} profile={profile} onClose={() => setDialog(null)} onImported={changed} />}
      {dialog === 'export' && !execBlocked && <ExportEnvDialog projectId={projectId} projectPath={detail?.path ?? ''} profile={profile} onClose={() => setDialog(null)} />}
      {dialog === 'rename' && !readOnly && <RenameEnvironmentDialog projectId={projectId} profile={profile} onClose={() => setDialog(null)} onSaved={() => void reloadProfiles()} />}
      {dialog === 'delete' && !readOnly && (
        <ConfirmDialog
          title={`Delete ${profile.name}?`}
          description={`Deletes the ${profile.name} environment, its ${plural(envCounts(profile).local, 'local value')} and its config overrides from DevTakeoff. Project files aren't touched.`}
          danger
          confirmLabel="Delete"
          onClose={() => setDialog(null)}
          onConfirm={async () => {
            await api.deleteProfile(projectId, profile.id);
            toast.success(`Deleted ${profile.name}`);
            const next = new URLSearchParams(params);
            next.delete('env');
            setParams(next, { replace: true });
            await reloadProfiles();
            void reloadDetail();
          }}
        />
      )}
    </Card>
  );
}

function EnvironmentsTab() {
  const { projectId, profiles, activeProfile, reloadProfiles } = useProject();
  const readOnly = useReadOnlyGuard();
  const [params, setParams] = useSearchParams();
  const [creating, setCreating] = useState(false);
  const [version, setVersion] = useState(0);
  const envs = sortEnvironments(profiles);
  const selectedId = Number(params.get('env')) || activeProfile?.id || envs[0]?.id;
  const selected = envs.find((p) => p.id === selectedId) ?? envs[0];

  const select = (id: number) => {
    const next = new URLSearchParams(params);
    next.set('env', String(id));
    setParams(next, { replace: true });
  };

  return (
    <Grid rail="start" railWidth="md">
      <Card>
        <CardHeader>
          <CardTitle icon={<GlobeIcon weight="duotone" />}>Environments</CardTitle>
          <CardAction>
            <GuardedButton variant="secondary" size="small" square aria-label="Add environment" tooltip="Add environment" disabledReason={readOnly} onClick={() => setCreating(true)}>
              <PlusIcon />
            </GuardedButton>
          </CardAction>
        </CardHeader>
        <CardContent>
          <ItemGroup gap="none">
            {envs.map((p) => (
              <Item key={p.id} size="sm" selected={p.id === selected?.id} onClick={() => select(p.id)} aria-current={p.id === selected?.id ? 'true' : undefined}>
                <ItemContent>
                  <ItemTitle>
                    <Stack direction="row" gap={2} align="center">
                      <Badge variant={envBadgeVariant(p.color)} dot>
                        {p.name}
                      </Badge>
                      {p.id === activeProfile?.id && <Badge variant="success">Active</Badge>}
                    </Stack>
                  </ItemTitle>
                  <ItemDescription lines={1}>
                    {envCountsLabel(p)}
                  </ItemDescription>
                </ItemContent>
              </Item>
            ))}
          </ItemGroup>
        </CardContent>
      </Card>
      {selected ? (
        <EnvironmentDetail key={selected.id} profile={selected} version={version} bump={() => setVersion((v) => v + 1)} />
      ) : (
        <Card>
          <CardContent>
            <EmptyState illustration="no-data" title="No environments" action={
                <GuardedButton disabledReason={readOnly} onClick={() => setCreating(true)}>
                  Add environment
                </GuardedButton>
              }
            >
              Dev, UAT and QA are created when a project is imported. Add one to get started.
            </EmptyState>
          </CardContent>
        </Card>
      )}
      {creating && !readOnly && (
        <CreateEnvironmentDialog
          projectId={projectId}
          profiles={profiles}
          onClose={() => setCreating(false)}
          onCreated={(p) => {
            void reloadProfiles();
            select(p.id);
          }}
        />
      )}
    </Grid>
  );
}

function MatrixTab() {
  const { projectId, profiles, reloadProfiles, reloadDetail, envVersion } = useProject();
  const matrix = useResource(() => api.variableMatrix(projectId), [projectId, envVersion]);
  const [setting, setSetting] = useState<{ name: string; profile: Profile; secret: boolean } | null>(null);
  if (matrix.loading && !matrix.data) return <PageState state="loading" compact title="Loading variables" />;
  return (
    <Card>
      <CardHeader>
        <CardTitle>Variables by environment</CardTitle>
        <CardDescription>Set, empty or missing in each environment, and where the value comes from. Hover a cell to see a non-secret value; secrets are never shown here. Select a cell to set a local value.</CardDescription>
      </CardHeader>
      <CardContent collapse={false}>
        {matrix.error && <ErrorAlert message={matrix.error.message} hint={matrix.error.hint} onRetry={matrix.reload} />}
        {matrix.data && (
          <VariableMatrix
            matrix={matrix.data}
            profiles={profiles}
            onSetValue={(name, pid, secret) => {
              const p = profiles.find((x) => x.id === pid);
              if (p) setSetting({ name, profile: p, secret });
            }}
          />
        )}
      </CardContent>
      {setting && (
        <SetValueDialog
          projectId={projectId}
          profile={setting.profile}
          name={setting.name}
          secretDefault={setting.secret}
          onClose={() => setSetting(null)}
          onSaved={() => {
            void matrix.reload();
            void reloadProfiles();
            void reloadDetail();
          }}
        />
      )}
    </Card>
  );
}

export function EnvironmentPage() {
  const { projectId, profiles, activeProfile, reloadDetail } = useProject();
  const { secretsDisabled, info } = useApp();
  const [params, setParams] = useSearchParams();
  const tab = (params.get('tab') as Tab) || 'environments';
  const status = params.get('status') as VariableStatus | null;
  const setTab = (t: string) => {
    const next = new URLSearchParams();
    next.set('tab', t);
    setParams(next, { replace: true });
  };

  return (
    <ProjectFrame section="Environment" description="Dev, UAT, QA and your own environments: values and config for each, stored on this machine.">
      {secretsDisabled && (
        <Alert variant="info">
          <AlertTitle>{info?.mode === 'team' ? "Secrets aren't stored on the shared server." : "This is a public demo. Don't enter real secrets."}</AlertTitle>
          <AlertDescription>
            {info?.mode === 'team'
              ? 'Secret values can’t be stored or revealed here. Run DevTakeoff on your laptop to work with real secrets.'
              : 'Secret values can’t be stored or revealed here. Run DevTakeoff on your laptop for real projects.'}
          </AlertDescription>
        </Alert>
      )}
      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="environments">Environments</TabsTrigger>
          <TabsTrigger value="matrix">Variables matrix</TabsTrigger>
          <TabsTrigger value="discovered">Discovered variables</TabsTrigger>
          <TabsTrigger value="compare">Compare</TabsTrigger>
        </TabsList>
        <TabsContent value="environments">
          <EnvironmentsTab />
        </TabsContent>
        <TabsContent value="matrix">
          <MatrixTab />
        </TabsContent>
        <TabsContent value="discovered">
          <Card>
            <CardHeader>
              <CardTitle>Discovered variables</CardTitle>
            </CardHeader>
            <CardContent collapse={false}>
              <DiscoveredVariables projectId={projectId} activeProfile={activeProfile} initialStatus={status ?? 'all'} onChanged={() => void reloadDetail()} />
            </CardContent>
          </Card>
        </TabsContent>
        <TabsContent value="compare">
          <Card>
            <CardHeader>
              <CardTitle>Compare environments</CardTitle>
              <CardDescription>Which variables and config differ between two environments.</CardDescription>
            </CardHeader>
            <CardContent collapse={false}>
              <CompareEnvironments projectId={projectId} profiles={profiles} />
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>
    </ProjectFrame>
  );
}
