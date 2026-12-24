import { useState, type ReactNode } from 'react';
import { Field, FieldDescription, FieldLabel, Input, RelativeTime, Stack, Text } from '@coditas-ai/sunset-ui';
import { ApiError, errorMessage } from '../api/client';
import type { AppInfo, Project, RepoInfo, UploadInfo } from '../api/types';
import { api } from '../api/client';
import { ConfirmDialog } from './ConfirmDialog';
import { useApp } from '../state/app';
import { useToast } from '../state/toast';

/** Repository URL without the scheme, for compact display. */
export function shortRepoUrl(url: string): string {
  return url.replace(/^https?:\/\//, '').replace(/\.git$/, '');
}

/** Friendly text for the clone/sync error codes; anything else keeps the server's own message. */
export function cloneErrorMessage(err: unknown, info?: Pick<AppInfo, 'cloneHosts' | 'maxProjects'> | null): { message: string; hint?: string } {
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'GIT_HOST_NOT_ALLOWED': {
        const hosts = info?.cloneHosts?.length ? `Allowed hosts: ${info.cloneHosts.join(', ')}.` : undefined;
        return { message: "That Git host isn't allowed on this server.", hint: hosts };
      }
      case 'INVALID_URL':
        return { message: "That doesn't look like a repository URL.", hint: 'Use a full https:// link, for example https://github.com/your-org/your-repo.' };
      case 'PROJECT_LIMIT': {
        const max = info?.maxProjects ? ` of ${info.maxProjects}` : '';
        return { message: `You've reached your limit${max ? ` (${info?.maxProjects} projects)` : ''}.`, hint: 'Remove a project you no longer need, then try again.' };
      }
      case 'CLONE_BUSY':
        return { message: 'Another download is already running.', hint: 'Wait a minute, then try again.' };
      case 'CLONE_FAILED':
        return { message: "Couldn't download the repository.", hint: err.hint ?? err.message };
      case 'GIT_UNAVAILABLE':
        return { message: "The server can't download repositories right now.", hint: 'Try again later, or ask the DevTakeoff admins.' };
      case 'ALREADY_EXISTS':
        return { message: 'You already added this repository.', hint: 'Open it from your projects, or use "Sync from git" there to update it.' };
      case 'NOT_A_CLONE':
        return { message: "This project wasn't downloaded from git, so there is nothing to sync." };
    }
  }
  return errorMessage(err);
}

/** "github.com/org/repo · main · synced 2 hr. ago". */
export function RepoLine({ repo }: { repo: RepoInfo }) {
  return (
    <Text size="sm" tone="muted" truncate>
      {shortRepoUrl(repo.url)} · {repo.ref || 'default branch'} · synced <RelativeTime date={repo.syncedAt} />
    </Text>
  );
}

/** "my-shop · scanned from your computer 2 hr. ago". */
export function UploadLine({ upload }: { upload: UploadInfo }) {
  return (
    <Text size="sm" tone="muted" truncate>
      {upload.folder} · scanned from your computer <RelativeTime date={upload.scannedAt} />
    </Text>
  );
}

/** Access-token field shared by the clone and sync dialogs. */
export function TokenField({ id, value, onChange, disabled }: { id: string; value: string; onChange: (v: string) => void; disabled?: boolean }) {
  return (
    <Field>
      <FieldLabel htmlFor={id}>Access token (optional)</FieldLabel>
      <Input id={id} type="password" value={value} onChange={(e) => onChange(e.target.value)} autoComplete="off" spellCheck={false} disabled={disabled} />
      <FieldDescription>Only needed for private repositories. Used once to download the code — never stored.</FieldDescription>
    </Field>
  );
}

/** Confirm re-downloading a cloned project (optional token), then re-analyze it. */
export function SyncDialog({ project, onClose, onSynced }: { project: Pick<Project, 'id' | 'name' | 'repo'>; onClose: () => void; onSynced: () => Promise<unknown> | unknown }) {
  const { info, reloadProjects } = useApp();
  const toast = useToast();
  const [token, setToken] = useState('');
  const description: ReactNode = project.repo
    ? `DevTakeoff downloads ${shortRepoUrl(project.repo.url)}${project.repo.ref ? ` (${project.repo.ref})` : ''} again and re-analyzes it. Your environment values stay as they are.`
    : 'DevTakeoff downloads the repository again and re-analyzes it.';
  return (
    <ConfirmDialog
      title={`Sync ${project.name} from git?`}
      description={description}
      confirmLabel="Sync from git"
      onClose={onClose}
      onConfirm={async () => {
        try {
          await api.syncProject(project.id, { token: token || undefined });
        } catch (err) {
          const m = cloneErrorMessage(err, info);
          throw new Error([m.message, m.hint].filter(Boolean).join(' '));
        }
        await reloadProjects();
        await onSynced();
        toast.success(`Synced ${project.name}`);
      }}
    >
      <Stack gap={2}>
        <TokenField id="sync-token" value={token} onChange={setToken} />
      </Stack>
    </ConfirmDialog>
  );
}
