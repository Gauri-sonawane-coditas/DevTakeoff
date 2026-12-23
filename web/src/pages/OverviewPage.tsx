import { useState } from 'react';
import { RepoLine } from '../components/RepoSource';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  DescriptionItem,
  DescriptionList,
  Grid,
  GridItem,
  InlineCode,
  PageState,
  RelativeTime,
  Section,
  Stack,
  StatCard,
  StatCardRow,
  Table,
  TableBody,
  TableCell,
  TableEmpty,
  TableHead,
  TableHeader,
  TableRow,
  Text,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@coditas-ai/sunset-ui';
import { BracketsCurlyIcon, FileTextIcon, ShieldCheckIcon, StackIcon, TreeStructureIcon, WarningIcon } from '@phosphor-icons/react';
import { api } from '../api/client';
import type { StackItem, StackKind, ValidationReport } from '../api/types';
import { useProject } from '../state/project';
import { useToast } from '../state/toast';
import { ProjectFrame } from '../components/ProjectLayout';

const KIND_LABEL: Record<StackKind, string> = {
  language: 'Languages',
  framework: 'Frameworks',
  'config-library': 'Config libraries',
  tool: 'Tools',
  infra: 'Infrastructure',
};
const KIND_ORDER: StackKind[] = ['language', 'framework', 'config-library', 'tool', 'infra'];
const KIND_VARIANT: Record<StackKind, 'info' | 'violet' | 'teal' | 'secondary' | 'gold'> = {
  language: 'info',
  framework: 'violet',
  'config-library': 'teal',
  tool: 'secondary',
  infra: 'gold',
};

export function groupStack(stack: StackItem[]): [StackKind, StackItem[]][] {
  return KIND_ORDER.map((k) => [k, stack.filter((s) => s.kind === k)] as [StackKind, StackItem[]]).filter(([, items]) => items.length > 0);
}

export function OverviewPage() {
  const { projectId, detail, services, analyze, analyzing, activeProfile, reloadDetail } = useProject();
  const toast = useToast();
  const [validating, setValidating] = useState(false);
  const [report, setReport] = useState<ValidationReport | null>(null);
  const base = `/p/${projectId}`;

  if (!detail) {
    return (
      <ProjectFrame section="Overview">
        <PageState state="loading" title="Loading project" />
      </ProjectFrame>
    );
  }

  const running = services ? services.filter((s) => s.runtime.status === 'running').length : detail.summary.running;
  const total = services ? services.length : detail.summary.services;
  const errors = report?.errors ?? detail.summary.errors;
  const warnings = report?.warnings ?? detail.summary.warnings;

  const validate = async () => {
    setValidating(true);
    try {
      const r = await api.validate(projectId, activeProfile?.id);
      setReport(r);
      void reloadDetail();
      toast.push(r.canLaunch ? 'success' : 'warning', r.canLaunch ? 'Ready to launch' : `Fix ${r.errors} error(s) before launching`);
    } catch (e) {
      toast.error(e);
    } finally {
      setValidating(false);
    }
  };

  return (
    <ProjectFrame
      section="Overview"
      eyebrow="Project overview"
      description={
        detail.repo ? <RepoLine repo={detail.repo} /> : <InlineCode>{detail.path}</InlineCode>
      }
      actions={
        <Stack direction="row" gap={2} wrap>
          <Button variant="secondary" onClick={analyze} loading={analyzing}>
            Re-analyze
          </Button>
          <Button variant="secondary" onClick={validate} loading={validating}>
            Validate
          </Button>
        </Stack>
      }
    >
      <StatCardRow minTileWidth={250}>
        <StatCard variant="secondary" icon={<TreeStructureIcon weight="duotone" />} value={`${running} / ${total}`} label="Services running" description="Running of total" href={`${base}/services`} tone={running > 0 ? 'success' : 'primary'} />
        <StatCard variant="secondary" icon={<BracketsCurlyIcon weight="duotone" />} value={detail.summary.variables} label="Variables found" description="In code and config files" href={`${base}/environment?tab=discovered`} />
        <StatCard
          variant="secondary"
          icon={<WarningIcon weight="duotone" />}
          value={detail.summary.missing}
          label="Missing values"
          description="Used in code, no value set"
          href={`${base}/environment?tab=discovered&status=missing`}
          tone={detail.summary.missing ? 'warning' : 'success'}
        />
        <StatCard
          variant="secondary"
          icon={<ShieldCheckIcon weight="duotone" />}
          value={`${errors} / ${warnings}`}
          label="Errors / warnings"
          description="From the last validation"
          href={`${base}/analysis`}
          tone={errors ? 'destructive' : warnings ? 'warning' : 'success'}
        />
      </StatCardRow>

      <Section>
        <Grid>
          <GridItem spanMd={8} spanLg={6}>
            <Card>
              <CardHeader>
                <CardTitle icon={<StackIcon weight="duotone" />}>Detected stack</CardTitle>
                <CardDescription>
                  Analyzed {detail.analyzedAt ? <RelativeTime date={detail.analyzedAt} /> : 'never'}. Hover an item to see the evidence.
                </CardDescription>
              </CardHeader>
              <CardContent>
                {detail.stack.length === 0 ? (
                  <Text tone="muted">Nothing detected yet. Re-analyze, or add services by hand.</Text>
                ) : (
                  <DescriptionList dividers>
                    {groupStack(detail.stack).map(([kind, items]) => (
                      <DescriptionItem key={kind} label={KIND_LABEL[kind]}>
                        <Stack direction="row" gap={2} wrap>
                          {items.map((s) => (
                            <Tooltip key={s.name}>
                              <TooltipTrigger merge>
                                <span tabIndex={0} aria-label={`${s.name}${s.version ? ` ${s.version}` : ''}. Evidence: ${s.evidence}`}>
                                  <Badge variant={KIND_VARIANT[kind]}>
                                    {s.name}
                                    {s.version ? ` ${s.version}` : ''}
                                  </Badge>
                                </span>
                              </TooltipTrigger>
                              <TooltipContent>Evidence: {s.evidence}</TooltipContent>
                            </Tooltip>
                          ))}
                        </Stack>
                      </DescriptionItem>
                    ))}
                  </DescriptionList>
                )}
              </CardContent>
            </Card>
          </GridItem>
          <GridItem spanMd={8} spanLg={6}>
            <Card>
              <CardHeader>
                <CardTitle icon={<FileTextIcon weight="duotone" />}>Config files</CardTitle>
                <CardDescription>.env, YAML, JSON and TOML files DevTakeoff read. They are never changed.</CardDescription>
              </CardHeader>
              <CardContent>
                <Table density="compact">
                  <TableHeader>
                    <TableRow>
                      <TableHead>File</TableHead>
                      <TableHead>Format</TableHead>
                      <TableHead align="numeric">Variables</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {detail.configFiles.length === 0 ? (
                      <TableEmpty colSpan={3}>No config files found.</TableEmpty>
                    ) : (
                      detail.configFiles.map((f) => (
                        <TableRow key={f.path}>
                          <TableCell maxWidth={320} truncate>
                            <InlineCode>{f.path}</InlineCode>
                          </TableCell>
                          <TableCell>
                            <Badge variant="secondary">{f.format}</Badge>
                          </TableCell>
                          <TableCell align="numeric">{f.variableCount}</TableCell>
                        </TableRow>
                      ))
                    )}
                  </TableBody>
                </Table>
              </CardContent>
            </Card>
          </GridItem>
        </Grid>
      </Section>
    </ProjectFrame>
  );
}
