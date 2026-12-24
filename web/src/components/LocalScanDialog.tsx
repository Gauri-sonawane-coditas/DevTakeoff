import { useRef, useState, type ChangeEvent, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { Alert, AlertDescription, AlertTitle, Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Field, FieldDescription, FieldGroup, FieldLabel, InlineCode, Input, Spinner, Stack, Text } from '@coditas-ai/sunset-ui';
import { FolderOpenIcon } from '@phosphor-icons/react';
import { ApiError, api, errorMessage } from '../api/client';
import type { Project } from '../api/types';
import { useApp } from '../state/app';
import { useToast } from '../state/toast';
import { buildScan, candidatesFromFileList, hasDirectoryPicker, pickDirectory, ScanError, type Candidate, type ScanResult } from '../lib/localScan';

type Msg = { message: string; hint?: string };

/** Friendly text for the upload/rescan error codes; anything else keeps the server's own message. */
export function uploadErrorMessage(err: unknown, maxProjects?: number): Msg {
  if (err instanceof ScanError) return { message: err.message, hint: err.hint };
  if (err instanceof ApiError) {
    switch (err.code) {
      case 'PROJECT_LIMIT':
        return { message: `You've reached your limit${maxProjects ? ` (${maxProjects} projects)` : ''}.`, hint: 'Remove a project you no longer need, then try again.' };
      case 'ALREADY_EXISTS':
        return { message: 'You already added a folder with this name.', hint: 'Open it from your projects and use "Scan folder again" to update it.' };
      case 'UPLOAD_BUSY':
        return { message: 'Another scan is already running.', hint: 'Wait a minute, then try again.' };
      case 'UPLOAD_TOO_LARGE':
      case 'NOTHING_TO_SCAN':
      case 'INVALID_UPLOAD':
        return { message: err.message, hint: err.hint };
    }
  }
  return errorMessage(err);
}

interface Props {
  onClose: () => void;
  /** Scan a project's folder again instead of adding a new project. */
  rescan?: { project: Pick<Project, 'id' | 'name'>; folder: string; onDone: () => Promise<unknown> | unknown };
}

/**
 * Team mode: read a project folder on this computer in the browser and send the
 * files DevTakeoff analyzes. Finds .env files that were never pushed to git.
 */
export function LocalScanDialog({ onClose, rescan }: Props) {
  const { info, projects, reloadProjects } = useApp();
  const navigate = useNavigate();
  const toast = useToast();
  const input = useRef<HTMLInputElement>(null);
  const [scan, setScan] = useState<ScanResult | null>(null);
  const [name, setName] = useState('');
  const [reading, setReading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Msg | null>(null);

  const redactSecrets = info?.secretsDisabled !== false;
  const max = info?.maxProjects ?? 0;

  const read = async (folder: string, candidates: Candidate[]) => {
    setReading(true);
    setError(null);
    try {
      setScan(await buildScan(folder, candidates, { redactSecrets }));
    } catch (err) {
      setScan(null);
      setError(uploadErrorMessage(err, max));
    } finally {
      setReading(false);
    }
  };

  const choose = async () => {
    setError(null);
    if (!hasDirectoryPicker()) {
      input.current?.click();
      return;
    }
    setReading(true);
    try {
      const picked = await pickDirectory();
      if (picked) await read(picked.folder, picked.candidates);
    } catch {
      // The picker was refused (blocked, or the folder can't be read): the plain folder input still works.
      input.current?.click();
    } finally {
      setReading(false);
    }
  };

  const onInput = async (e: ChangeEvent<HTMLInputElement>) => {
    const list = e.target.files;
    if (!list || list.length === 0) return;
    const { folder, candidates } = candidatesFromFileList(list);
    e.target.value = '';
    await read(folder, candidates);
  };

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!scan || busy) return;
    setBusy(true);
    setError(null);
    try {
      if (rescan) {
        await api.rescanProject(rescan.project.id, { folder: scan.folder, files: scan.files });
        await reloadProjects();
        await rescan.onDone();
        toast.success(`Scanned ${rescan.project.name} again`);
        onClose();
      } else {
        const p = await api.uploadProject({ folder: scan.folder, name: name.trim() || undefined, files: scan.files });
        await reloadProjects();
        toast.success(`Added ${p.name}`);
        onClose();
        navigate(`/p/${p.id}`);
      }
    } catch (err) {
      setError(uploadErrorMessage(err, max));
    } finally {
      setBusy(false);
    }
  };

  const title = rescan ? 'Scan folder again' : 'Scan a folder on my computer';
  const working = reading || busy;
  return (
    <Dialog open onOpenChange={(o) => !o && !working && onClose()}>
      <DialogContent size="lg" closeDisabled={working}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>
            {rescan
              ? `Choose the folder of ${rescan.project.name} again. DevTakeoff replaces its copy with what is in the folder now; your environments and values stay as they are.`
              : 'Your browser reads the project folder on this computer, so env files you never pushed to git are found too. Nothing in the folder is ever run.'}
            {!rescan && max > 0 && projects ? ` You have ${projects.length} of ${max} projects.` : ''}
          </DialogDescription>
        </DialogHeader>
        <form id="scan-form" onSubmit={submit}>
          <Stack gap={8}>
            {/* The folder input is the fallback for browsers without a folder picker. */}
            <input ref={input} type="file" multiple hidden aria-label="Project folder" data-testid="folder-input" onChange={onInput} {...({ webkitdirectory: '' } as object)} />
            <FieldGroup>
              <Field>
                <FieldLabel>Project folder</FieldLabel>
                <Stack direction="row" gap={3} align="center">
                  <Button type="button" variant="secondary" onClick={choose} disabled={working}>
                    <FolderOpenIcon weight="duotone" />
                    {scan ? 'Choose another folder…' : 'Choose folder…'}
                  </Button>
                  {scan && <InlineCode>{scan.folder}</InlineCode>}
                </Stack>
                <FieldDescription>
                  {rescan ? `Last scanned from “${rescan.folder}”.` : 'Pick the folder that holds go.mod, your .env files or docker-compose.yml.'}
                </FieldDescription>
              </Field>
              {reading && <Spinner size="md" label="Reading the folder…" />}
              {scan && !reading && (
                <Stack gap={3}>
                  <Text size="sm">
                    Found {scan.files.length} {scan.files.length === 1 ? 'file' : 'files'} to analyze
                    {scan.sourceFiles > 0 ? ` (${scan.sourceFiles} Go source)` : ''}.
                  </Text>
                  {scan.envFiles.length > 0 ? (
                    <Text size="sm" tone="muted">
                      Env files: <InlineCode>{scan.envFiles.join(', ')}</InlineCode>
                    </Text>
                  ) : (
                    <Text size="sm" tone="muted">
                      No .env files in this folder.
                    </Text>
                  )}
                  <Text size="sm" tone="muted">
                    {redactSecrets
                      ? scan.secretsRemoved > 0
                        ? `${scan.secretsRemoved} secret ${scan.secretsRemoved === 1 ? 'value' : 'values'} (passwords, tokens, keys) removed in your browser — they never leave your computer. Non-secret values such as ports and hosts are kept.`
                        : 'Values that look secret (passwords, tokens, keys) are removed in your browser before anything is sent; none were found.'
                      : 'Your admins allow secrets on this server, so values are sent as they are.'}
                    {scan.skipped > 0 ? ` ${scan.skipped} ${scan.skipped === 1 ? 'file was' : 'files were'} too large to read and left out.` : ''}
                  </Text>
                </Stack>
              )}
              {scan && !rescan && (
                <Field>
                  <FieldLabel htmlFor="scan-name">Display name (optional)</FieldLabel>
                  <Input id="scan-name" value={name} onChange={(e) => setName(e.target.value)} placeholder={`Defaults to ${scan.folder}`} disabled={busy} />
                </Field>
              )}
            </FieldGroup>
            {busy && <Spinner size="md" label="Uploading and analyzing…" />}
            {error && (
              <Alert variant="destructive">
                <AlertTitle>{error.message}</AlertTitle>
                {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
              </Alert>
            )}
          </Stack>
        </form>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={working}>
            Cancel
          </Button>
          <Button type="submit" form="scan-form" loading={busy} disabled={!scan || reading}>
            {rescan ? 'Replace and analyze' : 'Add and analyze'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
