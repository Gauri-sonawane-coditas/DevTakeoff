import { useState, type ReactNode } from 'react';
import {
  Alert,
  AlertDescription,
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Stack,
} from '@coditas-ai/sunset-ui';
import { errorMessage } from '../api/client';

interface ConfirmDialogProps {
  title: string;
  description: ReactNode;
  /** Extra content under the description (e.g. a command preview). */
  children?: ReactNode;
  confirmLabel?: string;
  danger?: boolean;
  /** Disable the confirm button (e.g. until a checkbox is ticked). */
  confirmDisabled?: boolean;
  onConfirm: () => Promise<unknown> | unknown;
  onClose: () => void;
  size?: 'default' | 'md';
}

/** AlertDialog that stays open while the action runs and shows a returned error. */
export function ConfirmDialog({ title, description, children, confirmLabel = 'Confirm', danger, confirmDisabled, onConfirm, onClose, size = 'md' }: ConfirmDialogProps) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);
  const run = async () => {
    setBusy(true);
    setError(null);
    try {
      await onConfirm();
      onClose();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <AlertDialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <AlertDialogContent size={size}>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        {(children || error) && (
          <Stack gap={4}>
            {children}
            {error && (
              <Alert variant="destructive">
                <AlertDescription>
                  {error.message}
                  {error.hint ? ` ${error.hint}` : ''}
                </AlertDescription>
              </Alert>
            )}
          </Stack>
        )}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>Cancel</AlertDialogCancel>
          <AlertDialogAction variant={danger ? 'destructive' : 'default'} closeOnClick={false} loading={busy} disabled={confirmDisabled} onClick={run}>
            {confirmLabel}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
