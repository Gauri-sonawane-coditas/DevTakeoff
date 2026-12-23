import { Alert, AlertDescription, AlertTitle, Badge, InlineCode, List, ListItem, Table, TableBody, TableCell, TableEmpty, TableHead, TableHeader, TableRow, Text } from '@coditas-ai/sunset-ui';
import type { LaunchEnvEntry } from '../api/types';
import { MaskedValue } from './MaskedValue';

const SOURCE_LABEL: Record<string, string> = { shell: 'Shell', file: 'File', local: 'Local', service: 'Service setting', override: 'Environment override' };

export function launchSourceLabel(e: Pick<LaunchEnvEntry, 'source' | 'file'>): string {
  const base = SOURCE_LABEL[e.source] ?? e.source;
  return e.source === 'file' && e.file ? `File: ${e.file}` : base;
}

/** Exec-risk warning text for one variable. */
export function execRiskText(e: Pick<LaunchEnvEntry, 'name' | 'file' | 'source'>): string {
  const from = e.file ?? (e.source === 'shell' ? 'your shell' : e.source === 'local' ? 'a local value' : launchSourceLabel(e).toLowerCase());
  return `${e.name} from ${from} changes how programs run. Only continue if you trust this file.`;
}

/** Warning block for variables that change how programs run (PATH, LD_PRELOAD, ...). */
export function ExecRiskAlert({ entries }: { entries: LaunchEnvEntry[] }) {
  if (!entries.length) return null;
  return (
    <Alert variant="destructive">
      <AlertTitle>Check these variables before starting</AlertTitle>
      <AlertDescription>
        <List>
          {entries.map((e) => (
            <ListItem key={`${e.name}-${e.file ?? e.source}`}>{execRiskText(e)}</ListItem>
          ))}
        </List>
      </AlertDescription>
    </Alert>
  );
}

/** The exact environment a service launches with. Secret values arrive as null and stay masked. */
export function LaunchEnvTable({ entries }: { entries: LaunchEnvEntry[] }) {
  return (
    <Table density="compact">
      <TableHeader>
        <TableRow>
          <TableHead>Variable</TableHead>
          <TableHead>From</TableHead>
          <TableHead>Value</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {entries.length === 0 ? (
          <TableEmpty colSpan={3}>No variables are injected.</TableEmpty>
        ) : (
          [...entries]
            .sort((a, b) => Number(b.execRisk) - Number(a.execRisk) || a.name.localeCompare(b.name))
            .map((e) => (
              <TableRow key={`${e.name}-${e.source}-${e.file ?? ''}`} highlight={e.execRisk ? 'destructive' : undefined}>
                <TableCell>
                  <Text weight="medium">{e.name}</Text> {e.execRisk && <Badge variant="destructive">Changes how programs run</Badge>}
                </TableCell>
                <TableCell>
                  <Badge variant={e.source === 'file' ? 'info' : e.source === 'local' ? 'violet' : 'secondary'}>{launchSourceLabel(e)}</Badge>
                </TableCell>
                <TableCell maxWidth={280} truncate>
                  {/* A null value is a secret: always masked, never fetched here. */}
                  {e.value === null ? <MaskedValue value={null} masked={null} secret /> : e.value === '' ? <Text tone="muted">(empty)</Text> : <InlineCode>{e.value}</InlineCode>}
                </TableCell>
              </TableRow>
            ))
        )}
      </TableBody>
    </Table>
  );
}
