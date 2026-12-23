import { Badge, Table, TableBody, TableCell, TableEmpty, TableHead, TableHeader, TableRow, Text } from '@coditas-ai/sunset-ui';
import type { DiffStatus, ProfileDiff } from '../../api/types';

const META: Record<DiffStatus, { label: string; variant: 'info' | 'violet' | 'warning' | 'secondary' }> = {
  'only-left': { label: 'Only in left', variant: 'info' },
  'only-right': { label: 'Only in right', variant: 'violet' },
  different: { label: 'Different', variant: 'warning' },
  same: { label: 'Same', variant: 'secondary' },
};

export function diffCounts(diff: ProfileDiff): Record<DiffStatus, number> {
  const c: Record<DiffStatus, number> = { 'only-left': 0, 'only-right': 0, different: 0, same: 0 };
  diff.entries.forEach((e) => (c[e.status] = (c[e.status] ?? 0) + 1));
  return c;
}

/** Diff of two profiles. Shows presence and equality only, never values. */
export function ProfileDiffTable({ diff, onlyDifferences }: { diff: ProfileDiff; onlyDifferences: boolean }) {
  const rows = diff.entries.filter((e) => !onlyDifferences || e.status !== 'same').sort((a, b) => a.name.localeCompare(b.name));
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Variable</TableHead>
          <TableHead>{diff.left}</TableHead>
          <TableHead>{diff.right}</TableHead>
          <TableHead>Result</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.length === 0 ? (
          <TableEmpty colSpan={4}>{onlyDifferences ? 'No differences: both profiles set the same variables to the same values.' : 'Both profiles are empty.'}</TableEmpty>
        ) : (
          rows.map((e) => (
            <TableRow key={e.name} data-status={e.status} highlight={e.status === 'different' ? 'warning' : undefined}>
              <TableCell>
                <Text weight="medium">{e.name}</Text>
                {e.secret && (
                  <>
                    {' '}
                    <Badge variant="secondary">Secret</Badge>
                  </>
                )}
              </TableCell>
              <TableCell>{e.status === 'only-right' ? <Text tone="muted">Not set</Text> : 'Set'}</TableCell>
              <TableCell>{e.status === 'only-left' ? <Text tone="muted">Not set</Text> : 'Set'}</TableCell>
              <TableCell>
                <Badge variant={META[e.status].variant}>{META[e.status].label}</Badge>
              </TableCell>
            </TableRow>
          ))
        )}
      </TableBody>
    </Table>
  );
}
