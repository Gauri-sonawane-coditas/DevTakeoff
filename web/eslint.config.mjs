// Sunset UI's own lint rules (sealed components, tokens, icon weights, overlays).
import sunset from '@coditas-ai/sunset-ui/eslint';
import tseslint from 'typescript-eslint';

export default [
  { ignores: ['dist/**', 'node_modules/**'] },
  { files: ['src/**/*.{jsx,tsx}'], languageOptions: { parser: tseslint.parser }, ...sunset.configs.recommended },
];
