import { useState } from 'react';
import {
  Badge,
  Button,
  InlineCode,
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemMedia,
  ItemTitle,
  PageState,
  Stack,
  Text,
} from '@coditas-ai/sunset-ui';
import { ArrowDownIcon, ArrowUpIcon, FileTextIcon, WarningIcon } from '@phosphor-icons/react';
import { api } from '../../api/client';
import type { Profile } from '../../api/types';
import { useResource } from '../../hooks/useResource';
import { linkFile, linkedFilesPayload, moveItem, unlinkFile } from '../../lib/linkedFiles';
import { useReadOnlyGuard } from '../../state/app';
import { useToast } from '../../state/toast';
import { ConfirmDialog } from '../ConfirmDialog';
import { EmptyState, ErrorAlert } from '../Feedback';

export const LINKED_EXPLAINER = 'Values are read from these files every time. Later files win. Local values in DevTakeoff win over files.';

interface Props {
  projectId: number;
  profile: Profile;
  onChanged: () => void;
  onPaste: () => void;
}

/** The ordered list of dotenv files an environment reads live. DevTakeoff never writes to them. */
export function LinkedFilesPanel({ projectId, profile, onChanged, onPaste }: Props) {
  const toast = useToast();
  // The read-only hosted demo can't change which files are linked.
  const readOnly = useReadOnlyGuard();
  const cand = useResource(() => api.linkedFileCandidates(projectId, profile.id), [projectId, profile.id, profile.linkedFiles?.join('|')]);
  const [files, setFiles] = useState<string[]>(profile.linkedFiles ?? []);
  const [saving, setSaving] = useState(false);
  const [unlinking, setUnlinking] = useState<string | null>(null);

  const save = async (next: string[], message: string) => {
    if (readOnly) return;
    const prev = files;
    setFiles(next);
    setSaving(true);
    try {
      const p = await api.setLinkedFiles(projectId, profile.id, linkedFilesPayload(next).files);
      if (p?.linkedFiles) setFiles(p.linkedFiles);
      toast.success(message);
      void cand.reload();
      onChanged();
    } catch (e) {
      setFiles(prev);
      toast.error(e);
    } finally {
      setSaving(false);
    }
  };

  const info = (f: string) => cand.data?.find((c) => c.file === f);
  const unlinked = (cand.data ?? []).filter((c) => !files.includes(c.file) && c.exists);

  return (
    <Stack gap={6}>
      <Text tone="muted">
        {LINKED_EXPLAINER}
        {readOnly ? ' Linked files can’t be changed in this read-only demo.' : ''}
      </Text>
      {cand.error && <ErrorAlert message={cand.error.message} hint={cand.error.hint} onRetry={cand.reload} />}
      <Stack gap={2}>
        <Text weight="semibold">Linked to {profile.name}, lowest precedence first</Text>
        {files.length === 0 ? (
          <EmptyState illustration="no-data" title="No linked files">
            Link a .env file below, or add local values on the Variables tab.
          </EmptyState>
        ) : (
          <ItemGroup variant="ruled">
            {files.map((f, i) => {
              const c = info(f);
              const missing = c ? !c.exists : false;
              return (
                <Item key={f} size="sm" data-missing={missing || undefined}>
                  <ItemMedia variant="icon" tone={missing ? 'warning' : 'muted'}>
                    {missing ? <WarningIcon weight="duotone" /> : <FileTextIcon weight="duotone" />}
                  </ItemMedia>
                  <ItemContent>
                    <ItemTitle>
                      <Stack direction="row" gap={2} align="center" wrap>
                        <Text size="sm" tone="muted">
                          {i + 1}.
                        </Text>
                        <InlineCode>{f}</InlineCode>
                        {missing && <Badge variant="warning">File missing</Badge>}
                        {i === files.length - 1 && files.length > 1 && <Badge variant="secondary">Wins over the others</Badge>}
                      </Stack>
                    </ItemTitle>
                    <ItemDescription>
                      {missing ? 'This file no longer exists. Restore it, or unlink it.' : c ? `${c.variableCount} variable${c.variableCount === 1 ? '' : 's'}` : 'Read live from the project'}
                    </ItemDescription>
                  </ItemContent>
                  {!readOnly && (
                  <ItemActions>
                    <Stack direction="row" gap={1}>
                      <Button variant="ghost" square size="small" aria-label={`Move ${f} up`} disabled={saving || i === 0} onClick={() => save(moveItem(files, i, -1), 'Order saved')}>
                        <ArrowUpIcon />
                      </Button>
                      <Button variant="ghost" square size="small" aria-label={`Move ${f} down`} disabled={saving || i === files.length - 1} onClick={() => save(moveItem(files, i, 1), 'Order saved')}>
                        <ArrowDownIcon />
                      </Button>
                      <Button variant="secondary" size="small" disabled={saving} onClick={() => setUnlinking(f)}>
                        Unlink
                      </Button>
                    </Stack>
                  </ItemActions>
                  )}
                </Item>
              );
            })}
          </ItemGroup>
        )}
      </Stack>
      <Stack gap={2}>
        <Text weight="semibold">Other .env files in the project</Text>
        {cand.loading && !cand.data ? (
          <PageState state="loading" compact title="Looking for .env files" />
        ) : unlinked.length === 0 ? (
          <Text tone="muted">None. Example files (.env.example) are never linked.</Text>
        ) : (
          <ItemGroup variant="ruled">
            {unlinked.map((c) => (
              <Item key={c.file} size="sm">
                <ItemMedia variant="icon" tone="muted">
                  <FileTextIcon weight="duotone" />
                </ItemMedia>
                <ItemContent>
                  <ItemTitle>
                    <Stack direction="row" gap={2} align="center">
                      <InlineCode>{c.file}</InlineCode>
                      {c.envKey && <Badge variant={c.envKey === profile.envKey ? 'info' : 'secondary'}>{c.envKey}</Badge>}
                    </Stack>
                  </ItemTitle>
                  <ItemDescription>
                    {c.variableCount} variable{c.variableCount === 1 ? '' : 's'}
                  </ItemDescription>
                </ItemContent>
                {!readOnly && (
                  <ItemActions>
                    <Button variant="secondary" size="small" disabled={saving} onClick={() => save(linkFile(files, c.file), `Linked ${c.file} to ${profile.name}`)}>
                      Link
                    </Button>
                  </ItemActions>
                )}
              </Item>
            ))}
          </ItemGroup>
        )}
      </Stack>
      <Stack direction="row" gap={2} align="center" wrap>
        <Text tone="muted">Have values that aren't in a file?</Text>
        <Button variant="secondary" size="small" onClick={onPaste}>
          Paste .env content
        </Button>
      </Stack>
      {unlinking && !readOnly && (
        <ConfirmDialog
          title={`Unlink ${unlinking} from ${profile.name}?`}
          description="DevTakeoff stops reading values from this file for this environment. The file itself isn't changed or deleted."
          confirmLabel="Unlink"
          onClose={() => setUnlinking(null)}
          onConfirm={() => save(unlinkFile(files, unlinking), `Unlinked ${unlinking}`)}
        />
      )}
    </Stack>
  );
}
