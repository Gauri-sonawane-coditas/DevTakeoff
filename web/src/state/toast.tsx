import { useMemo } from 'react';
import { toast } from '@coditas-ai/sunset-ui';
import { errorMessage } from '../api/client';

export type ToastKind = 'success' | 'error' | 'info' | 'warning';

export interface ToastApi {
  push: (kind: ToastKind, message: string, hint?: string) => void;
  success: (message: string) => void;
  error: (err: unknown, fallback?: string) => void;
}

/** Thin wrapper over Sunset's sonner toast. Never pass secret values here. */
export const notify: ToastApi = {
  push: (kind, message, hint) => {
    const opts = hint ? { description: hint } : undefined;
    if (kind === 'success') toast.success(message, opts);
    else if (kind === 'error') toast.error(message, { ...opts, duration: 8000 });
    else if (kind === 'warning') toast.warning(message, opts);
    else toast.info(message, opts);
  },
  success: (message) => toast.success(message),
  error: (err, fallback) => {
    const { message, hint } = errorMessage(err);
    toast.error(message || fallback || 'Something went wrong', { description: hint, duration: 8000 });
  },
};

export function useToast(): ToastApi {
  return useMemo(() => notify, []);
}
