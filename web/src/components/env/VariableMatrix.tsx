import {
  Badge,
  Button,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableEmpty,
  TableHead,
  TableHeader,
  TableRow,
  Text,
} from '@coditas-ai/sunset-ui';
import { CheckCircleIcon, WarningIcon, XCircleIcon } from '@phosphor-icons/react';
import type { MatrixCell, Profile, VariableMatrix as Matrix, VariableMatrixRow } from '../../api/types';
import { envBadgeVariant } from '../../lib/env';

const CELL: Record<MatrixCell, { label: string; Icon: typeof CheckCircleIcon; color: string }> = {
  set: { label: 'Set', Icon: CheckCircleIcon, color: 'var(--sunset-status-success)' },
  empty: { label: 'Empty', Icon: WarningIcon, color: 'var(--sunset-status-warning)' },
  missing: { label: 'Missing', Icon: XCircleIcon, color: 'var(--sunset-destructive)' },
};

const REQUIRED_LABEL = { required: 'Required', optional: 'Optional', unknown: 'Unconfirmed' } as const;

/** "file" / "local" / "shell" for a cell, or null when unset or unknown. */
export function cellSource(row: VariableMatrixRow, envKey: string): string | null {
  const s = row.sources?.[envKey];
  return s && s !== 'none' ? s : null;
}

interface Props {
  matrix: Matrix;
  /** Full environment list, for colours; matched by profileId. */
  profiles: Profile[];
  onSetValue: (name: string, profileId: number, secret: boolean) => void;
}

/** Rows = variables, columns = environments; each cell says set / empty / missing in words. */
export function VariableMatrix({ matrix, profiles, onSetValue }: Props) {
  const envs = matrix.environments;
  return (
    <Table stickyFirstColumn>
      <TableHeader>
        <TableRow>
          <TableHead minWidth={220}>Variable</TableHead>
          {envs.map((e) => {
            const p = profiles.find((x) => x.id === e.profileId);
            return (
              <TableHead key={e.envKey}>
                <Badge variant={envBadgeVariant(p?.color)} dot>
                  {e.name}
                </Badge>
              </TableHead>
            );
          })}
        </TableRow>
      </TableHeader>
      <TableBody>
        {matrix.rows.length === 0 ? (
          <TableEmpty colSpan={envs.length + 1}>No variables discovered yet.</TableEmpty>
        ) : (
          matrix.rows.map((row) => (
            <TableRow key={row.name}>
              <TableCell>
                <Stack gap={1}>
                  <Text weight="medium">{row.name}</Text>
                  <Stack direction="row" gap={2}>
                    <Badge variant={row.required === 'required' ? 'warning' : 'secondary'}>{REQUIRED_LABEL[row.required] ?? 'Unconfirmed'}</Badge>
                    {row.secret && <Badge variant="secondary">Secret</Badge>}
                  </Stack>
                </Stack>
              </TableCell>
              {envs.map((e) => {
                const state: MatrixCell = row.status?.[e.envKey] ?? 'missing';
                const c = CELL[state] ?? CELL.missing;
                const src = cellSource(row, e.envKey);
                const label = `${row.name} in ${e.name}: ${c.label}${src ? ` from ${src}` : ''}. ${state === 'set' ? 'Change' : 'Set'} local value`;
                // Values are never shown in the matrix (not even on hover): status and source only.
                return (
                  <TableCell key={e.envKey}>
                  <Button variant="ghost" size="small" onClick={() => onSetValue(row.name, e.profileId, row.secret)} aria-label={label} data-cell={state}>
                    <c.Icon weight="duotone" color={c.color} aria-hidden />
                    {c.label}
                    {src && <Text size="xs" tone="muted">{src}</Text>}
                  </Button>
                  </TableCell>
                );
              })}
            </TableRow>
          ))
        )}
      </TableBody>
    </Table>
  );
}
