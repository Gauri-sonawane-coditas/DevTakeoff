import { useState } from 'react';
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Stack, Text } from '@coditas-ai/sunset-ui';
import { FolderOpenIcon, GitBranchIcon } from '@phosphor-icons/react';
import { useApp } from '../state/app';
import { CloneProjectDialog } from './CloneProjectDialog';
import { LocalScanDialog } from './LocalScanDialog';

/**
 * Team mode: how to add a project. Scanning the folder on your own computer is
 * the first choice (it sees env files that were never pushed to git); cloning
 * from git is for repositories that have everything committed.
 */
export function AddProjectDialog({ onClose }: { onClose: () => void }) {
  const { info } = useApp();
  const canUpload = info?.canUpload === true;
  const canClone = info?.canClone !== false;
  const [choice, setChoice] = useState<'local' | 'git' | null>(canUpload && canClone ? null : canUpload ? 'local' : 'git');
  if (choice === 'local') return <LocalScanDialog onClose={onClose} />;
  if (choice === 'git') return <CloneProjectDialog onClose={onClose} />;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent size="lg">
        <DialogHeader>
          <DialogTitle>Add project</DialogTitle>
          <DialogDescription>Choose where DevTakeoff should read your project from.</DialogDescription>
        </DialogHeader>
        <Stack gap={4}>
          <Button variant="secondary" onClick={() => setChoice('local')}>
            <FolderOpenIcon weight="duotone" />
            Scan a folder on my computer
          </Button>
          <Text size="sm" tone="muted">
            Recommended. Finds your .env files even if you never pushed them to git. Secret values stay on your computer.
          </Text>
          <Button variant="secondary" onClick={() => setChoice('git')}>
            <GitBranchIcon weight="duotone" />
            Download from git
          </Button>
          <Text size="sm" tone="muted">
            For repositories that have everything committed, including their env files.
          </Text>
        </Stack>
        <DialogFooter>
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
