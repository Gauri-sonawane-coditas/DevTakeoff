import { useState, type FormEvent } from 'react';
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
import { api, errorMessage } from '../../api/client';
import type { Profile } from '../../api/types';
import { looksSecret } from '../../lib/secrets';
import { useToast } from '../../state/toast';
import { useApp } from '../../state/app';

interface Props {
  projectId: number;
  profile: Profile;
  /** Preset name (from a missing variable or an edit); read-only when given. */
  name?: string;
  /** Current non-secret value to edit. Secrets are never pre-filled. */
  currentValue?: string | null;
  secretDefault?: boolean;
  /** Non-secret example from config files: offered, never auto-filled. */
  exampleValue?: string | null;
  /** Where the current value comes from, e.g. "File: .env.uat:12". */
  currentSource?: string;
  onClose: () => void;
  onSaved: () => void;
}

const NAME_RE = /^[A-Za-z_][A-Za-z0-9_]*$/;

/** Shown on every edit: values are saved in DevTakeoff, never written to project files. */
export const LOCAL_VALUE_COPY = 'This saves a local value in DevTakeoff. Your project file is not changed.';

export function SetValueDialog({ projectId, profile, name: preset, currentValue, secretDefault, exampleValue, currentSource, onClose, onSaved }: Props) {
  const toast = useToast();
  const { secretsDisabled, info } = useApp();
  const [name, setName] = useState(preset ?? '');
  const [value, setValue] = useState(currentValue ?? '');
  const [secret, setSecret] = useState(secretDefault ?? (preset ? looksSecret(preset) : false));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<{ message: string; hint?: string } | null>(null);
  const trimmed = name.trim();
  const nameOk = NAME_RE.test(trimmed);
  const autoSecret = looksSecret(trimmed);
  const isSecret = secret || autoSecret;
  const hostedSecret = secretsDisabled && isSecret;
  const editingSecret = Boolean(preset) && isSecret && currentValue === undefined;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!nameOk || hostedSecret) return;
    setBusy(true);
    setError(null);
    try {
      await api.setProfileVariable(projectId, profile.id, trimmed, value, isSecret);
      toast.success(`${trimmed} saved as a local value in ${profile.name}`);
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
      <DialogContent size="md" closeDisabled={busy}>
        <DialogHeader>
          <DialogTitle>{preset ? `Set ${preset}` : 'Add local value'}</DialogTitle>
          <DialogDescription>
            {LOCAL_VALUE_COPY} It applies to {profile.name} and wins over linked files.
          </DialogDescription>
        </DialogHeader>
        <form id="set-value-form" onSubmit={submit}>
          <Stack gap={6}>
            <FieldGroup>
              <Field data-invalid={name.length > 0 && !nameOk ? true : undefined}>
                <FieldLabel htmlFor="sv-name" required>
                  Name
                </FieldLabel>
                <Input
                  id="sv-name"
                  mono
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  readOnly={Boolean(preset)}
                  aria-invalid={name.length > 0 && !nameOk}
                  autoFocus={!preset}
                  autoComplete="off"
                  spellCheck={false}
                />
                {name.length > 0 && !nameOk && <FieldError>Use letters, digits and underscores, not starting with a digit.</FieldError>}
              </Field>
              <Field>
                <FieldLabel htmlFor="sv-value">Value</FieldLabel>
                <Input
                  id="sv-value"
                  mono
                  type={isSecret ? 'password' : 'text'}
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                  autoComplete="off"
                  spellCheck={false}
                  autoFocus={Boolean(preset)}
                  placeholder={editingSecret ? 'Type a new value to replace the current one' : undefined}
                />
                {currentSource && <FieldDescription>Current value comes from {currentSource}. Saving overrides it in DevTakeoff only.</FieldDescription>}
                {exampleValue && !isSecret && (
                  <FieldDescription>
                    Example from the project:{' '}
                    <Button variant="link" inline onClick={() => setValue(exampleValue)}>
                      use “{exampleValue}”
                    </Button>
                  </FieldDescription>
                )}
              </Field>
              {secretsDisabled ? (
                hostedSecret && (
                  <Field data-invalid>
                    <FieldError>{info?.mode === 'team'
                        ? "This looks like a secret. Secrets aren't stored on the shared server; run DevTakeoff on your laptop for those."
                        : "This looks like a secret. Don't enter real secrets in the public demo; run DevTakeoff on your laptop instead."}</FieldError>
                  </Field>
                )
              ) : (
              <FieldLabel>
                <Field orientation="horizontal">
                  <Checkbox checked={isSecret} disabled={autoSecret} onCheckedChange={(c) => setSecret(c === true)} aria-label="Secret" />
                  <FieldContent>
                    <FieldTitle>Secret</FieldTitle>
                    <FieldDescription>{autoSecret ? 'The name looks sensitive, so it is always secret.' : 'Masked on screen and encrypted at rest.'}</FieldDescription>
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
        </form>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose} disabled={busy}>
            Cancel
          </Button>
          <Button type="submit" form="set-value-form" loading={busy} disabled={!nameOk || hostedSecret}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
