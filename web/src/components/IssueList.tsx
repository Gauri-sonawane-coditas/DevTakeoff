import type { ReactNode } from 'react';
import { Badge, InlineCode, Item, ItemActions, ItemContent, ItemDescription, ItemGroup, ItemMedia, ItemTitle, Stack } from '@coditas-ai/sunset-ui';
import { InfoIcon, WarningIcon, XCircleIcon } from '@phosphor-icons/react';
import type { Issue, Severity } from '../api/types';

const ORDER: Severity[] = ['error', 'warning', 'info'];
const META: Record<Severity, { label: string; tone: 'destructive' | 'warning' | 'muted'; Icon: typeof InfoIcon; badge: 'destructive' | 'warning' | 'info' }> = {
  error: { label: 'Error', tone: 'destructive', Icon: XCircleIcon, badge: 'destructive' },
  warning: { label: 'Warning', tone: 'warning', Icon: WarningIcon, badge: 'warning' },
  info: { label: 'Info', tone: 'muted', Icon: InfoIcon, badge: 'info' },
};

export function sortIssues(issues: Issue[]): Issue[] {
  return [...issues].sort((a, b) => ORDER.indexOf(a.severity) - ORDER.indexOf(b.severity));
}

interface IssueListProps {
  issues: Issue[];
  /** Optional per-issue action buttons. */
  actions?: (issue: Issue) => ReactNode;
  size?: 'default' | 'sm';
}

export function IssueList({ issues, actions, size = 'sm' }: IssueListProps) {
  return (
    <ItemGroup variant="ruled">
      {sortIssues(issues).map((i, idx) => {
        const m = META[i.severity] ?? META.info;
        const act = actions?.(i);
        return (
          <Item key={`${i.code}-${i.variable ?? ''}-${i.service ?? ''}-${idx}`} size={size}>
            <ItemMedia variant="icon" tone={m.tone}>
              <m.Icon weight="duotone" />
            </ItemMedia>
            <ItemContent>
              <ItemTitle>
                <Stack direction="row" gap={2} align="center" wrap>
                  <Badge variant={m.badge}>{m.label}</Badge>
                  <InlineCode>{i.code}</InlineCode>
                  {i.variable && <Badge variant="secondary">{i.variable}</Badge>}
                  {i.service && <Badge variant="violet">service: {i.service}</Badge>}
                </Stack>
              </ItemTitle>
              <ItemDescription lines="all">
                {i.message}
                {i.hint ? ` — ${i.hint}` : ''}
              </ItemDescription>
            </ItemContent>
            {act && <ItemActions>{act}</ItemActions>}
          </Item>
        );
      })}
    </ItemGroup>
  );
}
