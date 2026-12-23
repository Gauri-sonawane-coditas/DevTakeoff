import type { ReactNode } from 'react';
import { Alert, AlertAction, AlertDescription, AlertTitle, Button, Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle, Illustration } from '@coditas-ai/sunset-ui';

export function ErrorAlert({ message, hint, onRetry }: { message: string; hint?: string; onRetry?: () => void }) {
  return (
    <Alert variant="destructive">
      <AlertTitle>{message}</AlertTitle>
      {hint && <AlertDescription>{hint}</AlertDescription>}
      {onRetry && (
        <AlertAction>
          <Button variant="secondary" size="small" onClick={onRetry}>
            Retry
          </Button>
        </AlertAction>
      )}
    </Alert>
  );
}

export function EmptyState({
  illustration,
  icon,
  title,
  children,
  action,
}: {
  illustration?: 'no-data' | 'no-results' | 'first-run' | 'done' | 'error' | 'offline';
  icon?: ReactNode;
  title: string;
  children?: ReactNode;
  action?: ReactNode;
}) {
  return (
    <Empty>
      <EmptyHeader>
        {illustration ? (
          <EmptyMedia>
            <Illustration name={illustration} size="sm" />
          </EmptyMedia>
        ) : icon ? (
          <EmptyMedia variant="icon">{icon}</EmptyMedia>
        ) : null}
        <EmptyTitle>{title}</EmptyTitle>
        {children && <EmptyDescription>{children}</EmptyDescription>}
      </EmptyHeader>
      {action && <EmptyContent>{action}</EmptyContent>}
    </Empty>
  );
}
