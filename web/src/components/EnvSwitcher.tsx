import { Badge, NativeSelect, NativeSelectOption, Stack, ToggleGroup, ToggleGroupItem } from '@coditas-ai/sunset-ui';
import { useProject } from '../state/project';
import { envBadgeVariant, sortEnvironments } from '../lib/env';

/**
 * The active-environment switcher (Dev / UAT / QA + custom). A segmented
 * control for up to five environments, a select beyond that. Switching calls
 * /activate; the project state then refreshes services, config and validation.
 */
export function EnvSwitcher() {
  const { profiles, activeProfile, activateProfile } = useProject();
  const envs = sortEnvironments(profiles);
  if (!envs.length) return <Badge variant="secondary">No environments</Badge>;
  const onChange = (v: string) => {
    if (v && Number(v) !== activeProfile?.id) void activateProfile(Number(v));
  };
  return (
    <Stack direction="row" gap={2} align="center">
      {activeProfile && (
        <Badge variant={envBadgeVariant(activeProfile.color)} dot>
          {activeProfile.name}
        </Badge>
      )}
      {envs.length <= 5 ? (
        <ToggleGroup
          type="single"
          variant="outline"
          spacing={0}
          size="small"
          value={activeProfile ? String(activeProfile.id) : ''}
          onValueChange={(v: string) => onChange(v)}
          aria-label="Active environment"
        >
          {envs.map((e) => (
            <ToggleGroupItem key={e.id} value={String(e.id)} aria-label={`Switch to ${e.name}`}>
              {e.name}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      ) : (
        <NativeSelect aria-label="Active environment" value={activeProfile ? String(activeProfile.id) : ''} onChange={(e) => onChange(e.target.value)}>
          {!activeProfile && <NativeSelectOption value="">Choose an environment</NativeSelectOption>}
          {envs.map((e) => (
            <NativeSelectOption key={e.id} value={String(e.id)}>
              {e.name}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      )}
    </Stack>
  );
}
