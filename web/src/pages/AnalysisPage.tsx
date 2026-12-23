import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  PageState,
  Section,
  StatCard,
  StatCardRow,
} from '@coditas-ai/sunset-ui';
import { CheckCircleIcon, InfoIcon, WarningIcon, XCircleIcon } from '@phosphor-icons/react';
import { api } from '../api/client';
import type { Issue, Severity } from '../api/types';
import { useProject } from '../state/project';
import { useReadOnlyGuard } from '../state/app';
import { useToast } from '../state/toast';
import { useResource } from '../hooks/useResource';
import { envBadgeVariant } from '../lib/env';
import { plural } from '../lib/format';
import { ProjectFrame } from '../components/ProjectLayout';
import { ErrorAlert, EmptyState } from '../components/Feedback';
import { IssueList } from '../components/IssueList';
import { ConfirmDialog } from '../components/ConfirmDialog';
import { SetValueDialog } from '../components/env/SetValueDialog';
import { unlinkFile } from '../lib/linkedFiles';

const SECTIONS: { severity: Severity; title: string }[] = [
  { severity: 'error', title: 'Errors: fix before launching' },
  { severity: 'warning', title: 'Warnings' },
  { severity: 'info', title: 'Notes' },
];

/** Issue codes where pointing the user at a variable's value helps. */
const VALUE_FIXES = new Set(['MISSING_REQUIRED', 'EMPTY_VALUE', 'INVALID_URL', 'INVALID_DB_URL', 'INVALID_PORT', 'INVALID_BOOL', 'INVALID_NUMBER', 'MISSING_UNKNOWN']);

export function AnalysisPage() {
  const { projectId, activeProfile, reloadDetail, reloadProfiles, envVersion } = useProject();
  const readOnly = useReadOnlyGuard();
  const [unlinking, setUnlinking] = useState<string | null>(null);
  const [moving, setMoving] = useState<string | null>(null);
  const toast = useToast();
  const navigate = useNavigate();
  const report = useResource(() => api.validate(projectId, activeProfile?.id), [projectId, activeProfile?.id, envVersion]);
  const envName = activeProfile?.name ?? 'the active environment';

  const grouped = useMemo(() => {
    const issues = report.data?.issues ?? [];
    return SECTIONS.map((s) => ({ ...s, issues: issues.filter((i) => i.severity === s.severity) })).filter((s) => s.issues.length);
  }, [report.data]);

  const markOptional = async (variable: string) => {
    try {
      await api.patchVariable(projectId, variable, { required: 'optional' });
      toast.success(`${variable} marked optional`);
      void report.reload();
      void reloadDetail();
    } catch (e) {
      toast.error(e);
    }
  };

  const actions = (i: Issue) => {
    const btns = [];
    if (i.variable && VALUE_FIXES.has(i.code) && activeProfile) {
      btns.push(
        <Button key="set" variant="secondary" size="small" onClick={() => navigate(`/p/${projectId}/environment?tab=environments&env=${activeProfile.id}&sub=variables&focus=${encodeURIComponent(i.variable!)}`)}>
          Set value
        </Button>,
      );
    }
    // The hosted demo refuses flag, linked-file and secret changes: hide those fixes there.
    if (i.variable && i.code === 'MISSING_UNKNOWN' && !readOnly) {
      btns.push(
        <Button key="opt" variant="ghost" size="small" onClick={() => markOptional(i.variable!)}>
          Mark optional
        </Button>,
      );
    }
    if (i.service && (i.code === 'PORT_CONFLICT' || i.code === 'PORT_IN_USE' || i.code === 'DEP_CYCLE' || i.code === 'DISABLED_IN_ENV')) {
      btns.push(
        <Button key="svc" variant="ghost" size="small" onClick={() => navigate(`/p/${projectId}/environment?tab=environments&env=${activeProfile?.id ?? ''}&sub=config`)}>
          Open config
        </Button>,
      );
    }
    if (i.code === 'LINKED_FILE_MISSING' && activeProfile && !readOnly) {
      btns.push(
        i.file ? (
          <Button key="unlink" variant="secondary" size="small" onClick={() => setUnlinking(i.file!)}>
            Unlink
          </Button>
        ) : (
          <Button key="unlink" variant="secondary" size="small" onClick={() => navigate(`/p/${projectId}/environment?tab=environments&env=${activeProfile.id}&sub=files`)}>
            Unlink
          </Button>
        ),
      );
    }
    if (i.code === 'SECRET_IN_FILE' && i.variable && activeProfile && !readOnly) {
      btns.push(
        <Button key="move" variant="secondary" size="small" onClick={() => setMoving(i.variable!)}>
          Move to local value
        </Button>,
      );
    }
    if (i.code === 'DEP_UNREACHABLE') {
      btns.push(
        <Button key="dep" variant="ghost" size="small" onClick={() => navigate(`/p/${projectId}/dependencies`)}>
          Dependencies
        </Button>,
      );
    }
    return btns.length ? <>{btns}</> : null;
  };

  const r = report.data;
  return (
    <ProjectFrame
      section="Config analysis"
      description={`Validation of ${envName}: required values, formats, duplicates, ports and dependencies.`}
      badge={activeProfile ? <Badge variant={envBadgeVariant(activeProfile.color)} dot>{activeProfile.name}</Badge> : undefined}
      actions={
        <Button variant="secondary" onClick={() => void report.reload()} loading={report.loading}>
          Run again
        </Button>
      }
    >
      {report.error && <ErrorAlert message={report.error.message} hint={report.error.hint} onRetry={report.reload} />}
      {!r ? (
        <PageState state="loading" title="Validating configuration" />
      ) : (
        <>
          {r.canLaunch ? (
            <Alert variant="success">
              <AlertTitle>Ready to launch in {envName}</AlertTitle>
              <AlertDescription>{r.warnings ? `${plural(r.warnings, 'warning')} to review, but nothing blocks a start.` : 'No problems found.'}</AlertDescription>
            </Alert>
          ) : (
            <Alert variant="destructive">
              <AlertTitle>Fix {plural(r.errors, 'error')} before launching in {envName}</AlertTitle>
              <AlertDescription>Services won't start in this environment until the errors below are fixed.</AlertDescription>
            </Alert>
          )}
          <StatCardRow>
            <StatCard variant="secondary" icon={<XCircleIcon weight="duotone" />} value={r.errors} label="Errors" tone={r.errors ? 'destructive' : 'success'} />
            <StatCard variant="secondary" icon={<WarningIcon weight="duotone" />} value={r.warnings} label="Warnings" tone={r.warnings ? 'warning' : 'success'} />
            <StatCard variant="secondary" icon={<InfoIcon weight="duotone" />} value={r.issues.filter((i) => i.severity === 'info').length} label="Notes" tone="info" />
            <StatCard variant="secondary" icon={<CheckCircleIcon weight="duotone" />} value={r.canLaunch ? 'Yes' : 'No'} label="Can launch" tone={r.canLaunch ? 'success' : 'destructive'} />
          </StatCardRow>
          {grouped.length === 0 ? (
            <Card>
              <CardContent>
                <EmptyState illustration="done" title="Nothing to fix">
                  Every check passed for {envName}.
                </EmptyState>
              </CardContent>
            </Card>
          ) : (
            <Section>
              {grouped.map((g) => (
                <Card key={g.severity}>
                  <CardHeader>
                    <CardTitle>{g.title}</CardTitle>
                    <CardDescription>{plural(g.issues.length, 'issue')}</CardDescription>
                  </CardHeader>
                  <CardContent collapse={false}>
                    <IssueList issues={g.issues} actions={actions} size="default" />
                  </CardContent>
                </Card>
              ))}
            </Section>
          )}
        </>
      )}
      {unlinking && activeProfile && !readOnly && (
        <ConfirmDialog
          title={`Unlink ${unlinking} from ${activeProfile.name}?`}
          description="DevTakeoff stops reading this file for this environment. Nothing on disk changes."
          confirmLabel="Unlink"
          onClose={() => setUnlinking(null)}
          onConfirm={async () => {
            await api.setLinkedFiles(projectId, activeProfile.id, unlinkFile(activeProfile.linkedFiles ?? [], unlinking));
            toast.success(`Unlinked ${unlinking}`);
            await reloadProfiles();
            void report.reload();
          }}
        />
      )}
      {moving && activeProfile && (
        <SetValueDialog
          projectId={projectId}
          profile={activeProfile}
          name={moving}
          secretDefault
          currentSource="a linked file that git doesn't ignore"
          onClose={() => setMoving(null)}
          onSaved={() => {
            void report.reload();
            void reloadDetail();
          }}
        />
      )}
    </ProjectFrame>
  );
}
