import { useMemo, useState } from 'react';
import {
  Badge,
  Button,
  CodeBlock,
  DescriptionItem,
  DescriptionList,
  FilterChip,
  InputGroup,
  InputGroupInput,
  NativeSelect,
  NativeSelectOption,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableEmpty,
  TableExpandButton,
  TableHead,
  TableHeader,
  TableLoading,
  TableRow,
  Text,
} from '@coditas-ai/sunset-ui';
import { MagnifyingGlassIcon } from '@phosphor-icons/react';
import { api } from '../../api/client';
import type { DiscoveredVariable, Profile, RequiredState, VariableStatus } from '../../api/types';
import { useDebounced } from '../../hooks/useDebounced';
import { useResource } from '../../hooks/useResource';
import { useToast } from '../../state/toast';
import { useProject } from '../../state/project';
import { useApp, useReadOnlyGuard } from '../../state/app';
import { ReasonTooltip } from '../GuardedButton';
import { looksSecret } from '../../lib/secrets';
import { ConfirmDialog } from '../ConfirmDialog';
import { ErrorAlert } from '../Feedback';
import { SetValueDialog } from './SetValueDialog';

type StatusFilter = 'all' | VariableStatus;

const STATUS: Record<VariableStatus, { label: string; variant: 'destructive' | 'secondary' | 'success'; dot: 'destructive' | 'secondary' | 'success' }> = {
  missing: { label: 'Missing value', variant: 'destructive', dot: 'destructive' },
  unused: { label: 'Unused', variant: 'secondary', dot: 'secondary' },
  ok: { label: 'Has value', variant: 'success', dot: 'success' },
};

export function filterVariables(list: DiscoveredVariable[], status: StatusFilter, q: string): DiscoveredVariable[] {
  const needle = q.trim().toLowerCase();
  return list.filter((v) => (status === 'all' || v.status === status) && (!needle || v.name.toLowerCase().includes(needle) || v.sources.some((s) => s.toLowerCase().includes(needle))));
}

function UsageDetail({ v }: { v: DiscoveredVariable }) {
  return (
    <Stack gap={4}>
      <DescriptionList columns={2}>
        <DescriptionItem label="Found by">{v.methods.join(', ') || '—'}</DescriptionItem>
        <DescriptionItem label="Sources">{v.sources.join(', ') || '—'}</DescriptionItem>
        <DescriptionItem label="Default">{v.hasDefault ? 'Has a default or example' : 'None'}</DescriptionItem>
        <DescriptionItem label="Example" muted={!v.exampleValue}>
          {v.secret ? 'Hidden (secret)' : (v.exampleValue ?? 'None')}
        </DescriptionItem>
      </DescriptionList>
      {v.usages.length > 0 && (
        <Stack gap={2}>
          {v.usages.map((u, i) => (
            <Stack key={`${u.file}:${u.line}:${u.column}:${i}`} gap={1}>
              <Stack direction="row" gap={2} align="center" wrap>
                <Text size="sm" weight="medium">
                  {u.file}:{u.line}:{u.column}
                </Text>
                <Badge variant="secondary">{u.method}</Badge>
                {u.service && <Badge variant="violet">service: {u.service}</Badge>}
              </Stack>
              {u.snippet && (
                <CodeBlock size="sm" startLine={u.line} lineNumbers>
                  {u.snippet}
                </CodeBlock>
              )}
            </Stack>
          ))}
        </Stack>
      )}
    </Stack>
  );
}

interface Props {
  projectId: number;
  activeProfile: Profile | null;
  initialStatus?: StatusFilter;
  onChanged: () => void;
}

export function DiscoveredVariables({ projectId, activeProfile, initialStatus = 'all', onChanged }: Props) {
  const toast = useToast();
  const { envVersion } = useProject();
  const { secretsDisabled } = useApp();
  const readOnly = useReadOnlyGuard();
  const [unmarking, setUnmarking] = useState<DiscoveredVariable | null>(null);
  const vars = useResource(() => api.listVariables(projectId), [projectId, activeProfile?.id, envVersion]);
  const [status, setStatus] = useState<StatusFilter>(initialStatus);
  const [q, setQ] = useState('');
  const dq = useDebounced(q, 200);
  const [setting, setSetting] = useState<DiscoveredVariable | null>(null);

  const all = vars.data ?? [];
  const rows = useMemo(() => filterVariables(all, status, dq), [all, status, dq]);
  const count = (s: VariableStatus) => all.filter((v) => v.status === s).length;

  const patch = async (v: DiscoveredVariable, body: { required?: RequiredState; secret?: boolean }) => {
    if (readOnly) return;
    try {
      const updated = await api.patchVariable(projectId, v.name, body);
      vars.setData((list) => list?.map((x) => (x.name === v.name ? updated : x)));
      onChanged();
    } catch (e) {
      toast.error(e);
    }
  };

  return (
    <Stack gap={4}>
      <Text tone="muted">
        Found in Go code (os.Getenv, os.LookupEnv, os.Environ) and config files. Status is for {activeProfile?.name ?? 'the active environment'}. Nothing is assumed
        required: mark each one once you know.
      </Text>
      {vars.error && <ErrorAlert message={vars.error.message} hint={vars.error.hint} onRetry={vars.reload} />}
      <Stack direction="row" gap={2} align="center" justify="between" wrap>
        <Stack direction="row" gap={2} wrap>
          <FilterChip pressed={status === 'all'} onPressedChange={() => setStatus('all')} count={all.length}>
            All
          </FilterChip>
          {(['missing', 'unused', 'ok'] as VariableStatus[]).map((s) => (
            <FilterChip key={s} pressed={status === s} onPressedChange={(on) => setStatus(on ? s : 'all')} count={count(s)} dot={STATUS[s].dot}>
              {STATUS[s].label}
            </FilterChip>
          ))}
        </Stack>
        <InputGroup>
          <InputGroupInput icon={<MagnifyingGlassIcon weight="duotone" />} placeholder="Search name or file" aria-label="Search variables" value={q} onChange={(e) => setQ(e.target.value)} />
        </InputGroup>
      </Stack>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead width={40} aria-label="Details" />
            <TableHead>Variable</TableHead>
            <TableHead>Status</TableHead>
            <TableHead>Required?</TableHead>
            {!secretsDisabled && <TableHead>Secret</TableHead>}
            <TableHead align="numeric">Uses</TableHead>
            <TableHead align="right">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {vars.loading && !vars.data ? (
            <TableLoading colSpan={secretsDisabled ? 6 : 7} />
          ) : rows.length === 0 ? (
            <TableEmpty colSpan={secretsDisabled ? 6 : 7}>{all.length ? 'No variables match.' : 'No variables discovered. Re-analyze after adding code or config.'}</TableEmpty>
          ) : (
            rows.map((v) => (
              <TableRow key={v.name} detail={<UsageDetail v={v} />} highlight={v.status === 'missing' && v.required === 'required' ? 'destructive' : undefined}>
                <TableCell>
                  <TableExpandButton />
                </TableCell>
                <TableCell>
                  <Text weight="medium">{v.name}</Text>
                </TableCell>
                <TableCell>
                  <Badge variant={STATUS[v.status].variant}>{STATUS[v.status].label}</Badge>
                </TableCell>
                <TableCell>
                  <ReasonTooltip reason={readOnly}>
                    <NativeSelect
                      aria-label={`Is ${v.name} required?`}
                      value={v.required}
                      disabled={Boolean(readOnly)}
                      onChange={(e) => patch(v, { required: e.target.value as RequiredState })}
                    >
                      <NativeSelectOption value="unknown">Unconfirmed</NativeSelectOption>
                      <NativeSelectOption value="required">Required</NativeSelectOption>
                      <NativeSelectOption value="optional">Optional</NativeSelectOption>
                    </NativeSelect>
                  </ReasonTooltip>
                </TableCell>
                {!secretsDisabled && (
                  <TableCell>
                    <Switch
                      checked={v.secret}
                      disabled={v.secret && looksSecret(v.name)}
                      onCheckedChange={(c) => (c ? patch(v, { secret: true }) : setUnmarking(v))}
                      aria-label={v.secret && looksSecret(v.name) ? `${v.name} is always secret` : `Mark ${v.name} as secret`}
                    />
                  </TableCell>
                )}
                <TableCell align="numeric">{v.usages.length}</TableCell>
                <TableCell align="right">
                  {v.status !== 'unused' && activeProfile && (
                    <Button variant={v.status === 'missing' ? 'default' : 'secondary'} size="small" onClick={() => setSetting(v)}>
                      {v.status === 'missing' ? 'Set value' : 'Change'}
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            ))
          )}
        </TableBody>
      </Table>
      {unmarking && (
        <ConfirmDialog
          title={`Stop treating ${unmarking.name} as secret?`}
          description="Its values will be shown on screen, in comparisons and in launch previews. Only do this if the value is not sensitive."
          confirmLabel="Not secret"
          danger
          onClose={() => setUnmarking(null)}
          onConfirm={() => patch(unmarking, { secret: false })}
        />
      )}
      {setting && activeProfile && (
        <SetValueDialog
          projectId={projectId}
          profile={activeProfile}
          name={setting.name}
          secretDefault={setting.secret}
          exampleValue={setting.secret ? null : setting.exampleValue}
          onClose={() => setSetting(null)}
          onSaved={() => {
            void vars.reload();
            onChanged();
          }}
        />
      )}
    </Stack>
  );
}
