import { useState, type FormEvent } from 'react';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldDescription,
  FieldError,
  FieldGroup,
  FieldLabel,
  Input,
  NativeSelect,
  NativeSelectOption,
  Stack,
} from '@coditas-ai/sunset-ui';
import { api, errorMessage } from '../../api/client';
import type { Profile } from '../../api/types';
import { ENV_KEY_RE, slugEnvKey, sortEnvironments } from '../../lib/env';
import { useToast } from '../../state/toast';

function ErrorBox({ error }: { error: { message: string; hint?: string } | null }) {
  if (!error) return null;
  return (
    <Alert variant="destructive">
      <AlertTitle>{error.message}</AlertTitle>
      {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
    </Alert>
  );
}

export function CreateEnvironmentDialog({ projectId, profiles, onClose, onCreated }: { projectId: number; profiles: Profile[]; onClose: () => void; onCreated: (p: Profile) => void }) {
  const toast = useToast();
  const [name, setName] = useState('');
  const [envKey, setEnvKey] = useState('');
  const [keyTouched, setKeyTouched] = useState(false);
  const [description, setDescription] = useState('');
  const [copyFrom, setCopyFrom] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);
  const key = keyTouched ? envKey : slugEnvKey(name);
  const keyTaken = profiles.some((p) => p.envKey === key);
  const keyInvalid = key.length > 0 && !ENV_KEY_RE.test(key);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim() || keyInvalid || keyTaken || !key) return;
    setBusy(true);
    setError(null);
    try {
      const p = await api.createProfile(projectId, {
        name: name.trim(),
        envKey: key,
        description: description.trim() || undefined,
        copyFromId: copyFrom ? Number(copyFrom) : undefined,
      });
      toast.success(`Created ${p.name}`);
      onCreated(p);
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
          <DialogTitle>Add environment</DialogTitle>
        </DialogHeader>
        <form id="env-create-form" onSubmit={submit}>
          <Stack gap={6}>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="env-name" required>
                  Name
                </FieldLabel>
                <Input id="env-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Staging" required autoFocus />
              </Field>
              <Field data-invalid={keyInvalid || keyTaken || undefined}>
                <FieldLabel htmlFor="env-key" required>
                  Key
                </FieldLabel>
                <Input
                  id="env-key"
                  mono
                  value={key}
                  onChange={(e) => {
                    setKeyTouched(true);
                    setEnvKey(e.target.value);
                  }}
                  aria-invalid={keyInvalid || keyTaken}
                  placeholder="staging"
                />
                {keyInvalid ? (
                  <FieldError>2–16 characters: lowercase letters, digits and dashes, starting with a letter.</FieldError>
                ) : keyTaken ? (
                  <FieldError>Another environment already uses “{key}”.</FieldError>
                ) : (
                  <FieldDescription>Matches files such as .env.{key || 'staging'}.</FieldDescription>
                )}
              </Field>
              <Field>
                <FieldLabel htmlFor="env-desc">Description</FieldLabel>
                <Input id="env-desc" value={description} onChange={(e) => setDescription(e.target.value)} />
              </Field>
              <Field>
                <FieldLabel htmlFor="env-copy">Copy variables from</FieldLabel>
                <NativeSelect id="env-copy" fullWidth value={copyFrom} onChange={(e) => setCopyFrom(e.target.value)}>
                  <NativeSelectOption value="">Start empty</NativeSelectOption>
                  {sortEnvironments(profiles).map((p) => (
                    <NativeSelectOption key={p.id} value={String(p.id)}>
                      {p.name} ({p.variableCount})
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </Field>
            </FieldGroup>
            <ErrorBox error={error} />
          </Stack>
        </form>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" form="env-create-form" loading={busy} disabled={!name.trim() || !key || keyInvalid || keyTaken}>
            Add environment
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function RenameEnvironmentDialog({ projectId, profile, onClose, onSaved }: { projectId: number; profile: Profile; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [name, setName] = useState(profile.name);
  const [description, setDescription] = useState(profile.description);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    setBusy(true);
    setError(null);
    try {
      await api.updateProfile(projectId, profile.id, { name: name.trim(), description: description.trim() });
      toast.success('Saved');
      onSaved();
      onClose();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>Rename {profile.name}</DialogTitle>
        </DialogHeader>
        <form id="env-rename-form" onSubmit={submit}>
          <Stack gap={6}>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="ren-name" required>
                  Name
                </FieldLabel>
                <Input id="ren-name" value={name} onChange={(e) => setName(e.target.value)} required autoFocus />
                <FieldDescription>The key “{profile.envKey}” stays the same.</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="ren-desc">Description</FieldLabel>
                <Input id="ren-desc" value={description} onChange={(e) => setDescription(e.target.value)} />
              </Field>
            </FieldGroup>
            <ErrorBox error={error} />
          </Stack>
        </form>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" form="env-rename-form" loading={busy} disabled={!name.trim()}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
