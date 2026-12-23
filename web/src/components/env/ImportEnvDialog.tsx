import { useState, type FormEvent } from 'react';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldContent,
  FieldDescription,
  FieldGroup,
  FieldLabel,
  FieldTitle,
  Stack,
  Textarea,
} from '@coditas-ai/sunset-ui';
import { api, errorMessage } from '../../api/client';
import type { Profile } from '../../api/types';
import { useToast } from '../../state/toast';

interface Props {
  projectId: number;
  profile: Profile;
  onClose: () => void;
  onImported: () => void;
}

export function ImportEnvDialog({ projectId, profile, onClose, onImported }: Props) {
  const toast = useToast();
  const [content, setContent] = useState('');
  const [overwrite, setOverwrite] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      // Files are linked (read live), never copied; only pasted content is imported.
      const r = await api.importEnv(projectId, profile.id, { content, overwrite });
      toast.success(`Saved ${r.imported} local value${r.imported === 1 ? '' : 's'}${r.skipped ? `, skipped ${r.skipped}` : ''}`);
      setContent('');
      onImported();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent size="md" closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>Paste .env content into {profile.name}</DialogTitle>
        </DialogHeader>
        <form id="import-env-form" onSubmit={submit}>
          <Stack gap={6}>
            <Field>
              <FieldLabel htmlFor="imp-content">.env content</FieldLabel>
              <Textarea id="imp-content" rows={8} maxHeight={320} value={content} onChange={(e) => setContent(e.target.value)} placeholder={'DATABASE_URL=postgres://localhost:5432/app\nPORT=8080'} spellCheck={false} autoComplete="off" autoFocus />
              <FieldDescription>One KEY=value per line. Saved as local values in DevTakeoff; no file is written.</FieldDescription>
            </Field>
            <FieldGroup>
              <FieldLabel>
                <Field orientation="horizontal">
                  <Checkbox checked={overwrite} onCheckedChange={(c) => setOverwrite(c === true)} aria-label="Overwrite existing" />
                  <FieldContent>
                    <FieldTitle>Overwrite existing local values</FieldTitle>
                    <FieldDescription>Replace local values already set in this environment.</FieldDescription>
                  </FieldContent>
                </Field>
              </FieldLabel>
            </FieldGroup>
            {error && (
              <Alert variant="destructive">
                <AlertTitle>{error.message}</AlertTitle>
                {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
              </Alert>
            )}
          </Stack>
        </form>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" form="import-env-form" loading={busy} disabled={!content.trim()}>
            Save values
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
