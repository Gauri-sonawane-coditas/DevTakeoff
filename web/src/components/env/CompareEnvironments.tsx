import { useEffect, useState } from 'react';
import {
  Field,
  FieldLabel,
  NativeSelect,
  NativeSelectOption,
  Stack,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableEmpty,
  TableHead,
  TableHeader,
  TableRow,
  Text,
  InlineCode,
  PageState,
} from '@coditas-ai/sunset-ui';
import { api, errorMessage } from '../../api/client';
import type { Profile, ProfileDiff } from '../../api/types';
import { sortEnvironments } from '../../lib/env';
import { ErrorAlert } from '../Feedback';
import { ProfileDiffTable, diffCounts } from './ProfileDiffTable';

export function CompareEnvironments({ projectId, profiles }: { projectId: number; profiles: Profile[] }) {
  const envs = sortEnvironments(profiles);
  const [left, setLeft] = useState<number | null>(envs[0]?.id ?? null);
  const [right, setRight] = useState<number | null>(envs[1]?.id ?? null);
  const [onlyDiff, setOnlyDiff] = useState(true);
  const [diff, setDiff] = useState<ProfileDiff | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);

  // Environments load asynchronously: pick the first two once they arrive.
  useEffect(() => {
    if (left === null && envs[0]) setLeft(envs[0].id);
    if (right === null && envs[1]) setRight(envs[1].id);
  }, [envs, left, right]);

  useEffect(() => {
    if (!left || !right || left === right) {
      setDiff(null);
      return;
    }
    let cancelled = false;
    setLoading(true);
    api
      .diffProfiles(projectId, left, right)
      .then((d) => !cancelled && (setDiff(d), setError(null)))
      .catch((e: unknown) => !cancelled && setError(errorMessage(e)))
      .finally(() => !cancelled && setLoading(false));
    return () => {
      cancelled = true;
    };
  }, [projectId, left, right]);

  const counts = diff ? diffCounts(diff) : null;
  const config = diff?.config ?? [];

  const picker = (id: string, label: string, value: number | null, onChange: (v: number) => void) => (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <NativeSelect id={id} value={value ? String(value) : ''} onChange={(e) => onChange(Number(e.target.value))}>
        {envs.map((p) => (
          <NativeSelectOption key={p.id} value={String(p.id)}>
            {p.name}
          </NativeSelectOption>
        ))}
      </NativeSelect>
    </Field>
  );

  return (
    <Stack gap={6}>
      <Stack direction="row" gap={4} align="end" wrap>
        {picker('cmp-left', 'Left', left, setLeft)}
        {picker('cmp-right', 'Right', right, setRight)}
        <Stack direction="row" gap={2} align="center">
          <Switch id="cmp-only" checked={onlyDiff} onCheckedChange={setOnlyDiff} />
          <label htmlFor="cmp-only">
            <Text>Only differences</Text>
          </label>
        </Stack>
      </Stack>
      {left === right && <Text tone="muted">Pick two different environments.</Text>}
      {error && <ErrorAlert message={error.message} hint={error.hint} />}
      {loading && !diff && <PageState state="loading" compact title="Comparing" />}
      {diff && counts && (
        <>
          <Text tone="muted">
            {counts.different} different, {counts['only-left']} only in {diff.left}, {counts['only-right']} only in {diff.right}, {counts.same} the same. Values are never shown here.
          </Text>
          <Stack gap={2}>
            <Text weight="semibold">Variables</Text>
            <ProfileDiffTable diff={diff} onlyDifferences={onlyDiff} />
          </Stack>
          <Stack gap={2}>
            <Text weight="semibold">Config differences</Text>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Service or dependency</TableHead>
                  <TableHead>Field</TableHead>
                  <TableHead>{diff.left}</TableHead>
                  <TableHead>{diff.right}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {config.length === 0 ? (
                  <TableEmpty colSpan={4}>Services and dependencies run the same way in both.</TableEmpty>
                ) : (
                  config.map((c, i) => (
                    <TableRow key={`${c.item}-${c.field}-${i}`} highlight="warning">
                      <TableCell>
                        <Text weight="medium">{c.item}</Text>
                      </TableCell>
                      <TableCell>{c.field}</TableCell>
                      <TableCell maxWidth={280} truncate>
                        {c.left === null ? <Text tone="muted">Base / not set</Text> : <InlineCode>{c.left}</InlineCode>}
                      </TableCell>
                      <TableCell maxWidth={280} truncate>
                        {c.right === null ? <Text tone="muted">Base / not set</Text> : <InlineCode>{c.right}</InlineCode>}
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </Stack>
        </>
      )}
    </Stack>
  );
}
