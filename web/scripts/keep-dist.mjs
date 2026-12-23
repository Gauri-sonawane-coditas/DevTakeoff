// Vite empties dist/ on every build; Go's //go:embed needs the directory (and a tracked file) to exist.
import { mkdirSync, writeFileSync, existsSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dist = join(dirname(fileURLToPath(import.meta.url)), '..', 'dist');
mkdirSync(dist, { recursive: true });
const keep = join(dist, '.gitkeep');
if (!existsSync(keep)) writeFileSync(keep, '');
console.log('ensured dist/.gitkeep');
