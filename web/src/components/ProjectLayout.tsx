import { useState, type ReactNode } from 'react';
import { Outlet, useParams } from 'react-router-dom';
import { Badge, Button, Page, PageState, Stack } from '@coditas-ai/sunset-ui';
import { EnvSwitcher } from './EnvSwitcher';
import { ProjectProvider, useProject } from '../state/project';
import { useExecutionGuard } from '../state/app';
import { useToast } from '../state/toast';
import { api } from '../api/client';
import { GuardedButton } from './GuardedButton';
import { PageFrame } from './PageFrame';

function TopStatus() {
  const { stale, eventsConnected } = useProject();
  return (
    <Stack direction="row" gap={2} align="center">
      {stale && (
        <Badge variant="warning" dot>
          Files changed
        </Badge>
      )}
      <Badge variant={eventsConnected ? 'success' : 'secondary'} dot={eventsConnected}>
        {eventsConnected ? 'Live' : 'Reconnecting'}
      </Badge>
      <EnvSwitcher />
    </Stack>
  );
}

function TopActions() {
  const { projectId, stale, analyze, analyzing, services, requestStart, upsertService } = useProject();
  const execBlocked = useExecutionGuard();
  const toast = useToast();
  const [stopping, setStopping] = useState(false);
  const anyRunning = (services ?? []).some((s) => s.runtime.status === 'running' || s.runtime.status === 'starting');

  const stopAll = async () => {
    setStopping(true);
    try {
      (await api.stopAll(projectId)).forEach(upsertService);
      toast.success('Stopping all services');
    } catch (e) {
      toast.error(e);
    } finally {
      setStopping(false);
    }
  };

  return (
    <Stack direction="row" gap={2} align="center">
      {stale && (
        <Button variant="secondary" size="small" onClick={analyze} loading={analyzing}>
          Re-analyze
        </Button>
      )}
      {anyRunning && (
        <Button variant="secondary" size="small" onClick={stopAll} loading={stopping}>
          Stop all
        </Button>
      )}
      <GuardedButton size="small" disabledReason={execBlocked ?? (services && services.length === 0 ? 'No services configured yet.' : undefined)} onClick={() => requestStart({ kind: 'all' })}>
        Start all
      </GuardedButton>
    </Stack>
  );
}

interface ProjectFrameProps {
  section: string;
  description?: ReactNode;
  actions?: ReactNode;
  badge?: ReactNode;
  eyebrow?: ReactNode;
  children: ReactNode;
}

/** PageFrame with the project's breadcrumb, profile picker, stale flag and Start all. */
export function ProjectFrame({ section, description, actions, badge, eyebrow, children }: ProjectFrameProps) {
  const { projectId, detail } = useProject();
  const name = detail?.name ?? 'Project';
  return (
    <PageFrame
      title={section === 'Overview' ? name : section}
      description={description}
      actions={actions}
      badge={badge}
      eyebrow={eyebrow}
      crumbs={section === 'Overview' ? [{ label: name }] : [{ label: name, href: `/p/${projectId}` }, { label: section }]}
      status={<TopStatus />}
      topActions={<TopActions />}
    >
      {children}
    </PageFrame>
  );
}

function Body() {
  const { detailError, reloadDetail, detail } = useProject();
  if (detailError && !detail) {
    return (
      <Page>
        <PageState state="error" title="Couldn't load this project" description={detailError}>
          <Button variant="secondary" onClick={reloadDetail}>
            Try again
          </Button>
        </PageState>
      </Page>
    );
  }
  return <Outlet />;
}

export function ProjectLayout() {
  const { projectId } = useParams();
  const id = Number(projectId);
  if (!Number.isInteger(id) || id <= 0) {
    return (
      <Page>
        <PageState state="error" title="Unknown project" description="Pick a project from the sidebar." />
      </Page>
    );
  }
  return (
    <ProjectProvider key={id} projectId={id}>
      <Body />
    </ProjectProvider>
  );
}
