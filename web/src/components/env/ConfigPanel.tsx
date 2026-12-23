import { useState } from 'react';
import {
  Badge,
  InlineCode,
  RowActions,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableEmpty,
  TableHead,
  TableHeader,
  TableLoading,
  TableRow,
  Text,
} from '@coditas-ai/sunset-ui';
import { ArrowCounterClockwiseIcon, PencilSimpleIcon } from '@phosphor-icons/react';
import { api } from '../../api/client';
import type { Dependency, EffectiveDependency, EffectiveService, Profile, Service } from '../../api/types';
import { useResource } from '../../hooks/useResource';
import { commandLine } from '../../lib/format';
import { useToast } from '../../state/toast';
import { ConfirmDialog } from '../ConfirmDialog';
import { ErrorAlert } from '../Feedback';
import { DependencyOverrideDialog, ServiceOverrideDialog } from './OverrideDialogs';
import { useReadOnlyGuard } from '../../state/app';

interface Props {
  projectId: number;
  profile: Profile;
  baseServices: Service[];
  /** Called after an override changes (the active env's services may change). */
  onChanged: () => void;
}

function OverriddenBadges({ fields, enabled, envName }: { fields: string[]; enabled: boolean; envName: string }) {
  if (!enabled) return <Badge variant="secondary">Disabled in {envName}</Badge>;
  if (!fields.length) return <Badge variant="secondary">Inherits base</Badge>;
  return <Badge variant="info">Overridden: {fields.join(', ')}</Badge>;
}

export function ConfigPanel({ projectId, profile, baseServices, onChanged }: Props) {
  const toast = useToast();
  // Overrides can't be edited or reset in the read-only hosted demo.
  const readOnly = useReadOnlyGuard();
  const eff = useResource(() => api.effectiveConfig(projectId, profile.id), [projectId, profile.id]);
  const deps = useResource(() => api.listDependencies(projectId), [projectId]);
  const [editSvc, setEditSvc] = useState<Service | null>(null);
  const [editDep, setEditDep] = useState<Dependency | null>(null);
  const [reset, setReset] = useState<{ kind: 'service'; item: EffectiveService } | { kind: 'dependency'; item: EffectiveDependency } | null>(null);

  const changed = () => {
    void eff.reload();
    onChanged();
  };

  const services = eff.data?.services ?? [];
  const dependencies = eff.data?.dependencies ?? [];

  return (
    <Stack gap={6}>
      <Text tone="muted">
        Services and dependencies as they run in {profile.name}. Base settings apply unless overridden here. Changing a command means approving it again in {profile.name}.
      </Text>
      {eff.error && <ErrorAlert message={eff.error.message} hint={eff.error.hint} onRetry={eff.reload} />}
      <Stack gap={2}>
        <Text weight="semibold">Services</Text>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Service</TableHead>
              <TableHead>Runs</TableHead>
              <TableHead align="numeric">Port</TableHead>
              <TableHead>In {profile.name}</TableHead>
              <TableHead align="right">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {eff.loading && !eff.data ? (
              <TableLoading colSpan={5} />
            ) : services.length === 0 ? (
              <TableEmpty colSpan={5}>No services yet.</TableEmpty>
            ) : (
              services.map((s) => {
                const base = baseServices.find((b) => b.id === s.id) ?? s;
                const touched = s.overridden.length > 0 || !s.enabled;
                return (
                  <TableRow key={s.id} tone={s.enabled ? undefined : 'muted'}>
                    <TableCell>
                      <Text weight="medium">{s.name}</Text>
                    </TableCell>
                    <TableCell maxWidth={340} truncate>
                      <InlineCode>{`${s.workDir || '.'} $ ${commandLine(s.command, s.args)}`}</InlineCode>
                    </TableCell>
                    <TableCell align="numeric">{s.port ?? '—'}</TableCell>
                    <TableCell>
                      <OverriddenBadges fields={s.overridden} enabled={s.enabled} envName={profile.name} />
                    </TableCell>
                    <TableCell align="right">
                      {!readOnly && (<RowActions
                        label={`More for ${s.name}`}
                        inline={[
                          { icon: <PencilSimpleIcon weight="duotone" />, label: `Edit for ${profile.name}`, onClick: () => setEditSvc(base) },
                          ...(touched ? [{ icon: <ArrowCounterClockwiseIcon />, label: 'Reset to base', onClick: () => setReset({ kind: 'service', item: s }) }] : []),
                        ]}
                      />
                      )}
                    </TableCell>
                  </TableRow>
                );
              })
            )}
          </TableBody>
        </Table>
      </Stack>
      <Stack gap={2}>
        <Text weight="semibold">Dependencies</Text>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Dependency</TableHead>
              <TableHead>Address</TableHead>
              <TableHead>Start command</TableHead>
              <TableHead>In {profile.name}</TableHead>
              <TableHead align="right">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {eff.loading && !eff.data ? (
              <TableLoading colSpan={5} />
            ) : dependencies.length === 0 ? (
              <TableEmpty colSpan={5}>No dependencies yet. Add them on the Dependencies page.</TableEmpty>
            ) : (
              dependencies.map((d) => {
                const base = deps.data?.find((b) => b.id === d.id) ?? d;
                const touched = d.overridden.length > 0 || !d.enabled;
                return (
                  <TableRow key={d.id} tone={d.enabled ? undefined : 'muted'}>
                    <TableCell>
                      <Stack direction="row" gap={2} align="center">
                        <Text weight="medium">{d.name}</Text>
                        <Badge variant="secondary">{d.kind}</Badge>
                      </Stack>
                    </TableCell>
                    <TableCell>
                      <InlineCode>{`${d.host}:${d.port}`}</InlineCode>
                    </TableCell>
                    <TableCell maxWidth={240} truncate>
                      {d.startCommand ? <InlineCode>{d.startCommand}</InlineCode> : <Text tone="muted">None</Text>}
                    </TableCell>
                    <TableCell>
                      <OverriddenBadges fields={d.overridden} enabled={d.enabled} envName={profile.name} />
                    </TableCell>
                    <TableCell align="right">
                      {!readOnly && (<RowActions
                        label={`More for ${d.name}`}
                        inline={[
                          { icon: <PencilSimpleIcon weight="duotone" />, label: `Edit for ${profile.name}`, onClick: () => setEditDep(base) },
                          ...(touched ? [{ icon: <ArrowCounterClockwiseIcon />, label: 'Reset to base', onClick: () => setReset({ kind: 'dependency', item: d }) }] : []),
                        ]}
                      />
                      )}
                    </TableCell>
                  </TableRow>
                );
              })
            )}
          </TableBody>
        </Table>
      </Stack>
      {editSvc && !readOnly && <ServiceOverrideDialog projectId={projectId} profile={profile} base={editSvc} onClose={() => setEditSvc(null)} onSaved={changed} />}
      {editDep && !readOnly && <DependencyOverrideDialog projectId={projectId} profile={profile} base={editDep} onClose={() => setEditDep(null)} onSaved={changed} />}
      {reset && !readOnly && (
        <ConfirmDialog
          title={`Reset ${reset.item.name} in ${profile.name}?`}
          description={`Removes the ${profile.name} override, so the base settings apply again. If the command changes back, it may need approval again.`}
          confirmLabel="Reset to base"
          onClose={() => setReset(null)}
          onConfirm={async () => {
            if (reset.kind === 'service') await api.deleteServiceOverride(projectId, profile.id, reset.item.id);
            else await api.deleteDependencyOverride(projectId, profile.id, reset.item.id);
            toast.success(`${reset.item.name} uses base settings in ${profile.name}`);
            changed();
          }}
        />
      )}
    </Stack>
  );
}
