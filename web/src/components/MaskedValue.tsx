import { InlineCode, Text } from '@coditas-ai/sunset-ui';
import { MASK } from '../lib/secrets';

interface MaskedValueProps {
  /** Plain value (null for secrets unless revealed). */
  value: string | null;
  /** Server-provided mask for secrets. */
  masked: string | null;
  secret: boolean;
  /** Value obtained via the reveal endpoint; shown only while set. */
  revealed?: string | null;
}

/**
 * Renders a profile variable value. Secrets are masked unless explicitly revealed;
 * the mask never hints at the real length. Other values are shown as the server
 * sends them (URL passwords already replaced by ••••).
 */
export function MaskedValue({ value, masked, secret, revealed }: MaskedValueProps) {
  if (secret) {
    if (revealed !== undefined && revealed !== null) {
      return (
        <span aria-label="Revealed secret value">
          <InlineCode>{revealed}</InlineCode>
        </span>
      );
    }
    return (
      <span aria-label="Secret value hidden">
        <InlineCode>{masked || MASK}</InlineCode>
      </span>
    );
  }
  // Non-secret values may still have a URL password masked by the server; reveal shows it in full.
  if (revealed !== undefined && revealed !== null) {
    return (
      <span aria-label="Revealed value">
        <InlineCode>{revealed}</InlineCode>
      </span>
    );
  }
  if (value === null || value === undefined) return <Text tone="muted">Not set</Text>;
  if (value === '') return <Text tone="muted">(empty)</Text>;
  return <InlineCode>{value}</InlineCode>;
}
