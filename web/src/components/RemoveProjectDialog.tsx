import { api } from '../api/client';
import type { Project } from '../api/types';
import { useApp } from '../state/app';
import { useToast } from '../state/toast';
import { ConfirmDialog } from './ConfirmDialog';

interface RemoveProjectDialogProps {
  project: Pick<Project, 'id' | 'name' | 'upload'>;
  onClose: () => void;
  /** Runs after the project is gone and the list has reloaded. */
  onRemoved?: () => void;
}

/** Confirms, then removes a project from DevTakeoff (never the user's own files). */
export function RemoveProjectDialog({ project, onClose, onRemoved }: RemoveProjectDialogProps) {
  const { info, reloadProjects } = useApp();
  const toast = useToast();
  const description =
    info?.mode === 'team'
      ? project.upload
        ? 'DevTakeoff forgets this project and everything it stored for it, and deletes its copy of the code on the server. The folder on your computer is not touched; you can scan it again later.'
        : 'DevTakeoff forgets this project and everything it stored for it, and deletes the downloaded copy of the code. Your repository is not touched; you can add it again later.'
      : 'DevTakeoff forgets this project and everything it stored for it. Files on disk stay exactly as they are; you can import the folder again later.';
  return (
    <ConfirmDialog
      title={`Remove ${project.name} from DevTakeoff?`}
      description={description}
      danger
      confirmLabel="Remove"
      onClose={onClose}
      onConfirm={async () => {
        await api.deleteProject(project.id);
        toast.success('Project removed from DevTakeoff');
        await reloadProjects();
        onRemoved?.();
      }}
    />
  );
}
