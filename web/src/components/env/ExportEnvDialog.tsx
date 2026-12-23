import { useState } from 'react';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  FieldTitle,
  Input,
  Stack,
} from '@coditas-ai/sunset-ui';
import { ApiError, api, errorMessage } from '../../api/client';
import type { Profile } from '../../api/types';
import { useToast } from '../../state/toast';

export function defaultExportName(profileName: string): string {
  return `.env.${profileName.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'profile'}`;
}

export function ExportEnvDialog({ projectId, projectPath, profile, onClose }: { projectId: number; projectPath: string; profile: Profile; onClose: () => void }) {
  const toast = useToast();
  const [fileName, setFileName] = useState(defaultExportName(profile.name));
  const [overwrite, setOverwrite] = useState(false);
  const [understood, setUnderstood] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);
  const [notIgnored, setNotIgnored] = useState(false);
  const [allowTracked, setAllowTracked] = useState(false);
  /** A "write anyway" answer only covers the file it was given for. */
  const changeFileName = (v: string) => {
    setFileName(v);
    setNotIgnored(false);
    setAllowTracked(false);
  };
  const validName = /^[\w.-]+$/.test(fileName) && fileName !== '.' && fileName !== '..';
  const sep = projectPath.includes('\\') && !projectPath.includes('/') ? '\\' : '/';
  const target = `${projectPath.replace(/[\\/]+$/, '')}${sep}${fileName}`;

  const run = async () => {
    setBusy(true);
    setError(null);
    try {
      const r = await api.exportEnv(projectId, profile.id, fileName, overwrite, allowTracked);
      toast.success(`Wrote ${r.path}`);
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.code === 'EXPORT_NOT_IGNORED') setNotIgnored(true);
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent size="md" closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>Write {profile.name} to a file?</DialogTitle>
          <DialogDescription>This writes a file inside your project folder. Every value, secrets included, is written in plain text. Keep the file out of git.</DialogDescription>
        </DialogHeader>
        <Stack gap={6}>
          <FieldGroup>
            <Field data-invalid={!validName || undefined}>
              <FieldLabel htmlFor="exp-name">File name</FieldLabel>
              <Input id="exp-name" mono value={fileName} onChange={(e) => changeFileName(e.target.value)} aria-invalid={!validName} autoFocus />
              {validName ? <FieldDescription>Writes {target}</FieldDescription> : <FieldError>Use a plain file name, without folders.</FieldError>}
            </Field>
            <FieldLabel>
              <Field orientation="horizontal">
                <Checkbox checked={overwrite} onCheckedChange={(c) => setOverwrite(c === true)} aria-label="Overwrite" />
                <FieldContent>
                  <FieldTitle>Replace the file if it exists</FieldTitle>
                </FieldContent>
              </Field>
            </FieldLabel>
            <FieldLabel>
              <Field orientation="horizontal">
                <Checkbox checked={understood} onCheckedChange={(c) => setUnderstood(c === true)} aria-label="I understand" />
                <FieldContent>
                  <FieldTitle>I understand a plain-text file will be written to my project</FieldTitle>
                </FieldContent>
              </Field>
            </FieldLabel>
            {notIgnored && (
              <FieldLabel>
                <Field orientation="horizontal">
                  <Checkbox checked={allowTracked} onCheckedChange={(c) => setAllowTracked(c === true)} aria-label="Write anyway" />
                  <FieldContent>
                    <FieldTitle>Write anyway</FieldTitle>
                    <FieldDescription>Git doesn't ignore this path, so the file could be committed with its secrets.</FieldDescription>
                  </FieldContent>
                </Field>
              </FieldLabel>
            )}
          </FieldGroup>
          {error && (
            <Alert variant="destructive">
              <AlertTitle>{error.message}</AlertTitle>
              {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
            </Alert>
          )}
        </Stack>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button variant="destructive" onClick={run} loading={busy} disabled={!understood || !validName || (notIgnored && !allowTracked)}>
            Write file
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
