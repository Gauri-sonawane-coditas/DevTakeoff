import { Badge } from '@coditas-ai/sunset-ui';
import type { DependencyStatus, ServiceStatus } from '../api/types';

type Variant = 'success' | 'warning' | 'destructive' | 'secondary' | 'info';

const SERVICE: Record<ServiceStatus, { label: string; variant: Variant; dot?: boolean }> = {
  running: { label: 'Running', variant: 'success', dot: true },
  starting: { label: 'Starting', variant: 'info', dot: true },
  stopping: { label: 'Stopping', variant: 'warning', dot: true },
  stopped: { label: 'Stopped', variant: 'secondary' },
  failed: { label: 'Failed', variant: 'destructive' },
};

/** Status is always spelled out in text, never colour alone. */
export function ServiceStatusBadge({ status }: { status: ServiceStatus }) {
  const s = SERVICE[status] ?? { label: status, variant: 'secondary' as const };
  return (
    <Badge variant={s.variant} dot={s.dot}>
      {s.label}
    </Badge>
  );
}

const DEP: Record<DependencyStatus, { label: string; variant: Variant }> = {
  reachable: { label: 'Reachable', variant: 'success' },
  unreachable: { label: 'Unreachable', variant: 'destructive' },
  unknown: { label: 'Not checked', variant: 'secondary' },
};

export function DependencyStatusBadge({ status }: { status: DependencyStatus }) {
  const s = DEP[status] ?? DEP.unknown;
  return <Badge variant={s.variant}>{s.label}</Badge>;
}
