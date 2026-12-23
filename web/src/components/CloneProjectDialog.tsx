import { useState, type FormEvent } from 'react';
import { useNavigate } from 'react-router-dom';
import { Alert, AlertDescription, AlertTitle, Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Field, FieldDescription, FieldGroup, FieldLabel, Input, Spinner, Stack } from '@coditas-ai/sunset-ui';
import { api } from '../api/client';
import { useApp } from '../state/app';
import { useToast } from '../state/toast';
import { cloneErrorMessage, TokenField } from './RepoSource';

/** Team mode: add a project by cloning a git repository into the person's private workspace. */
export function CloneProjectDialog({ onClose }: { onClose: () => void }) {
  const { info, projects, reloadProjects } = useApp();
  const navigate = useNavigate();
  const toast = useToast();
  const [url, setUrl] = useState('');
  const [ref, setRef] = useState('');
  const [name, setName] = useState('');
  const [token, setToken] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);

  const hosts = info?.cloneHosts ?? [];
  const max = info?.maxProjects ?? 0;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!url.trim() || busy) return;
    setBusy(true);
    setError(null);
    try {
      const p = await api.cloneProject({ url, ref, name, token });
      await reloadProjects();
      toast.success(`Added ${p.name}`);
      onClose();
      navigate(`/p/${p.id}`);
    } catch (err) {
      setError(cloneErrorMessage(err, info));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent size="lg" closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>Add project from git</DialogTitle>
          <DialogDescription>
            DevTakeoff downloads a copy into your private workspace and analyzes it. Nothing in the repository is ever run.
            {max > 0 && projects ? ` You have ${projects.length} of ${max} projects.` : ''}
          </DialogDescription>
        </DialogHeader>
        <form id="clone-form" onSubmit={submit}>
          <Stack gap={8}>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="clone-url">Repository URL</FieldLabel>
                <Input id="clone-url" mono value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://github.com/your-org/your-repo" autoComplete="off" spellCheck={false} disabled={busy} />
                <FieldDescription>{hosts.length ? `An https:// link on ${hosts.join(', ')}.` : 'An https:// link to the repository.'}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="clone-ref">Branch or tag (optional)</FieldLabel>
                <Input id="clone-ref" mono value={ref} onChange={(e) => setRef(e.target.value)} placeholder="Defaults to the repository's default branch" autoComplete="off" spellCheck={false} disabled={busy} />
              </Field>
              <Field>
                <FieldLabel htmlFor="clone-name">Display name (optional)</FieldLabel>
                <Input id="clone-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Defaults to the repository name" disabled={busy} />
              </Field>
              <TokenField id="clone-token" value={token} onChange={setToken} disabled={busy} />
            </FieldGroup>
            {busy && <Spinner size="md" label="Downloading and analyzing…" />}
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
          <Button type="submit" form="clone-form" loading={busy} disabled={!url.trim()}>
            Add and analyze
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
