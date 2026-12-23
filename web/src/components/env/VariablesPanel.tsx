import { useEffect, useMemo, useState } from 'react';
import {
  Badge,
  Button,
  DropdownMenuItem,
  InputGroup,
  InputGroupInput,
  List,
  ListItem,
  RowActions,
  Stack,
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
import { ArrowCounterClockwiseIcon, EyeIcon, EyeSlashIcon, MagnifyingGlassIcon, PencilSimpleIcon, TrashIcon } from '@phosphor-icons/react';
import { api } from '../../api/client';
import type { Profile, ResolvedVariable } from '../../api/types';
import { useResource } from '../../hooks/useResource';
import { useReveal } from '../../hooks/useReveal';
import { useToast } from '../../state/toast';
import { useApp } from '../../state/app';
import { ConfirmDialog } from '../ConfirmDialog';
import { ErrorAlert } from '../Feedback';
import { hasMaskedPassword } from '../../lib/secrets';
import { MaskedValue } from '../MaskedValue';
import { SetValueDialog } from './SetValueDialog';
import { SourceBadge, shadowedLines, sourceLabel } from './SourceBadge';

interface Props {
  projectId: number;
  profile: Profile;
  /** Variable to open for editing on arrival (from Config analysis / matrix). */
  focus?: string | null;
  onFocusHandled?: () => void;
  /** Bumped by the parent (or by env-file-changed) to force a reload. */
  version: number;
  onChanged: () => void;
}

/**
 * The resolved view of one environment: shell → linked files → local values,
 * highest wins. Edits always create local values; project files are never written.
 */
export function VariablesPanel({ projectId, profile, focus, onFocusHandled, version, onChanged }: Props) {
  const toast = useToast();
  const { secretsDisabled } = useApp();
  const vars = useResource(() => api.resolved(projectId, profile.id), [projectId, profile.id, version]);
  const { revealed, reveal, hide } = useReveal(projectId, profile.id, version);
  const [q, setQ] = useState('');
  const [editing, setEditing] = useState<{ name?: string; current?: ResolvedVariable } | null>(null);
  const [reverting, setReverting] = useState<ResolvedVariable | null>(null);

  useEffect(() => {
    if (!focus || !vars.data) return;
    setEditing({ name: focus, current: vars.data.find((x) => x.name === focus) });
    onFocusHandled?.();
  }, [focus, vars.data, onFocusHandled]);

  const rows = useMemo(() => {
    const list = [...(vars.data ?? [])].sort((a, b) => a.name.localeCompare(b.name));
    const needle = q.trim().toLowerCase();
    return needle ? list.filter((v) => v.name.toLowerCase().includes(needle) || (v.file ?? '').toLowerCase().includes(needle)) : list;
  }, [vars.data, q]);

  const toggleReveal = async (v: ResolvedVariable) => {
    if (v.name in revealed) return hide(v.name);
    try {
      await reveal(v.name);
    } catch (e) {
      toast.error(e);
    }
  };

  const changed = () => {
    void vars.reload();
    onChanged();
  };

  return (
    <Stack gap={4}>
      <Text tone="muted">Resolved values for {profile.name}: your shell, then linked files in order, then local values in DevTakeoff. The highest layer wins.</Text>
      {vars.error && <ErrorAlert message={vars.error.message} hint={vars.error.hint} onRetry={vars.reload} />}
      <Stack direction="row" gap={2} justify="between" align="center" wrap>
        <InputGroup>
          <InputGroupInput icon={<MagnifyingGlassIcon weight="duotone" />} placeholder="Filter by name or file" aria-label="Filter variables" value={q} onChange={(e) => setQ(e.target.value)} />
        </InputGroup>
        <Button variant="secondary" onClick={() => setEditing({})}>
          Add local value
        </Button>
      </Stack>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead width={40} aria-label="Details" />
            <TableHead>Name</TableHead>
            <TableHead>Value</TableHead>
            <TableHead>Source</TableHead>
            <TableHead align="right">Actions</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {vars.loading && !vars.data ? (
            <TableLoading colSpan={5} />
          ) : rows.length === 0 ? (
            <TableEmpty colSpan={5}>{q ? 'No variables match.' : `Nothing resolved for ${profile.name} yet. Link a .env file or add a local value.`}</TableEmpty>
          ) : (
            rows.map((v) => {
              const isRevealed = v.name in revealed;
              const lower = shadowedLines(v);
              const canRevert = v.hasLocalOverride && v.shadowed.some((s) => s.source !== 'local');
              const canReveal = !secretsDisabled && v.source !== 'none' && (v.secret || hasMaskedPassword(v.value));
              return (
                <TableRow
                  key={v.name}
                  detail={
                    lower.length ? (
                      <List>
                        {lower.map((l) => (
                          <ListItem key={l}>{l}</ListItem>
                        ))}
                      </List>
                    ) : undefined
                  }
                >
                  <TableCell>{lower.length > 0 && <TableExpandButton />}</TableCell>
                  <TableCell>
                    <Stack gap={1}>
                      <Text weight="medium">{v.name}</Text>
                      {lower.length > 0 && (
                        <Text size="xs" tone="muted">
                          {lower[0]}
                          {lower.length > 1 ? ` +${lower.length - 1}` : ''}
                        </Text>
                      )}
                    </Stack>
                  </TableCell>
                  <TableCell maxWidth={340} truncate>
                    <Stack direction="row" gap={2} align="center">
                      {v.source === 'none' ? <Text tone="muted">Not set</Text> : <MaskedValue value={v.value} masked={v.masked} secret={v.secret} revealed={revealed[v.name]} />}
                      {isRevealed && <Badge variant="warning">Hides in 30s</Badge>}
                    </Stack>
                  </TableCell>
                  <TableCell>
                    <SourceBadge v={v} />
                  </TableCell>
                  <TableCell align="right">
                    <RowActions
                      label={`More for ${v.name}`}
                      inline={[
                        ...(canReveal
                          ? [{ icon: isRevealed ? <EyeSlashIcon weight="duotone" /> : <EyeIcon weight="duotone" />, label: isRevealed ? 'Hide value' : 'Reveal for 30s', onClick: () => void toggleReveal(v) }]
                          : []),
                        { icon: <PencilSimpleIcon weight="duotone" />, label: v.source === 'local' ? 'Edit local value' : 'Set local value', onClick: () => setEditing({ name: v.name, current: v }) },
                        ...(canRevert
                          ? [{ icon: <ArrowCounterClockwiseIcon />, label: 'Revert to file value', onClick: () => setReverting(v) }]
                          : v.hasLocalOverride
                            ? [{ icon: <TrashIcon weight="duotone" />, label: 'Delete local value', destructive: true, onClick: () => setReverting(v) }]
                            : []),
                      ]}
                    >
                      <DropdownMenuItem onSelect={() => setEditing({ name: v.name, current: v })}>{v.source === 'local' ? 'Edit local value' : 'Set local value'}</DropdownMenuItem>
                    </RowActions>
                  </TableCell>
                </TableRow>
              );
            })
          )}
        </TableBody>
      </Table>
      {editing && (
        <SetValueDialog
          projectId={projectId}
          profile={profile}
          name={editing.name}
          // Only non-secret plain values are pre-filled; secrets and values with a masked URL password are typed fresh.
          currentValue={
            editing.current && !editing.current.secret && editing.current.value !== null && !hasMaskedPassword(editing.current.value) ? editing.current.value : undefined
          }
          secretDefault={editing.current?.secret}
          currentSource={editing.current && editing.current.source !== 'none' && editing.current.source !== 'local' ? sourceLabel(editing.current) : undefined}
          onClose={() => setEditing(null)}
          onSaved={() => {
            if (editing.name) hide(editing.name);
            changed();
          }}
        />
      )}
      {reverting && (
        <ConfirmDialog
          title={reverting.shadowed.some((s) => s.source !== 'local') ? `Revert ${reverting.name} to the file value?` : `Delete the local value of ${reverting.name}?`}
          description={
            reverting.shadowed.some((s) => s.source !== 'local')
              ? `Removes the local value in DevTakeoff, so ${profile.name} uses ${shadowedLines(reverting)[0]?.replace('also set in ', '').replace(' (overridden)', '') ?? 'the linked file'} again. No file is changed.`
              : `Removes the value stored in DevTakeoff for ${profile.name}. No file is changed.`
          }
          confirmLabel={reverting.shadowed.some((s) => s.source !== 'local') ? 'Revert' : 'Delete'}
          danger={!reverting.shadowed.some((s) => s.source !== 'local')}
          onClose={() => setReverting(null)}
          onConfirm={async () => {
            await api.deleteProfileVariable(projectId, profile.id, reverting.name);
            hide(reverting.name);
            toast.success(`${reverting.name} now uses ${reverting.shadowed.length ? 'the file value' : 'no local value'}`);
            changed();
          }}
        />
      )}
    </Stack>
  );
}
