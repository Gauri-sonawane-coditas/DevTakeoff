import { Badge } from '@coditas-ai/sunset-ui';
import type { ResolvedVariable, ValueSource } from '../../api/types';

/** Words for where a value comes from: "Shell", "File: .env.uat:12", "Local", "Local · secret". */
export function sourceLabel(v: Pick<ResolvedVariable, 'source' | 'file' | 'line' | 'secret'>): string {
  switch (v.source) {
    case 'shell':
      return 'Shell';
    case 'file':
      return `File: ${v.file ?? 'linked file'}${v.line ? `:${v.line}` : ''}`;
    case 'local':
      return v.secret ? 'Local · secret' : 'Local';
    default:
      return 'Not set';
  }
}

const VARIANT: Record<ValueSource, 'secondary' | 'info' | 'violet' | 'destructive'> = {
  shell: 'secondary',
  file: 'info',
  local: 'violet',
  none: 'destructive',
};

export function SourceBadge({ v }: { v: Pick<ResolvedVariable, 'source' | 'file' | 'line' | 'secret'> }) {
  return <Badge variant={VARIANT[v.source] ?? 'secondary'}>{sourceLabel(v)}</Badge>;
}

/** "also set in .env (overridden)" lines for lower layers. */
export function shadowedLines(v: Pick<ResolvedVariable, 'shadowed'>): string[] {
  return (v.shadowed ?? []).map((s) => `also set in ${s.source === 'file' ? (s.file ?? 'a linked file') : s.source === 'shell' ? 'your shell' : 'a local value'} (overridden)`);
}
