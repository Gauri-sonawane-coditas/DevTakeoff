/**
 * Reads a project folder on the person's own computer (File System Access API
 * where the browser has it, a folder <input> elsewhere) and keeps only what
 * DevTakeoff analyzes: go.mod, Go source, config files (.env*, YAML, JSON,
 * TOML, docker-compose) and .gitignore. Secret values are removed here, in the
 * browser, before anything is uploaded.
 */
import { redactConfig, type ConfigFormat } from './redact';

// Keep in step with service.UploadMax* and analyzer.SkipDir on the server.
export const MAX_FILES = 10000;
export const MAX_FILE_BYTES = 1 << 20;
export const MAX_TOTAL_BYTES = 32 << 20;
/** Stop walking here: the folder is far over the limit (someone picked their home folder). */
const MAX_CANDIDATES = MAX_FILES * 2;
const SKIP_DIRS = new Set(['node_modules', 'vendor', 'dist', 'build', 'target', 'testdata', '__pycache__', 'venv', 'bin', 'obj']);
const SKIP_FILES = new Set([
  'package-lock.json', 'npm-shrinkwrap.json', 'yarn.lock', 'pnpm-lock.yaml', 'composer.lock', 'Cargo.lock', 'go.sum',
  'tsconfig.json', 'tsconfig.app.json', 'tsconfig.node.json', 'jsconfig.json',
  // API descriptions, usually generated: big, and never configuration.
  'swagger.json', 'swagger.yaml', 'swagger.yml', 'openapi.json', 'openapi.yaml', 'openapi.yml',
]);

export const skipDir = (name: string) => SKIP_DIRS.has(name) || name.startsWith('.');

const baseName = (p: string) => p.slice(p.lastIndexOf('/') + 1);

/** Format of a config file by name, or '' (mirrors configfiles.Format). */
export function configFormat(path: string): ConfigFormat | '' {
  const base = baseName(path);
  const lower = base.toLowerCase();
  if (SKIP_FILES.has(base) || lower.endsWith('.min.json')) return '';
  if (lower === '.env' || lower.startsWith('.env.') || lower.endsWith('.env')) return 'dotenv';
  if (lower.endsWith('.yaml') || lower.endsWith('.yml')) return 'yaml';
  if (lower.endsWith('.json')) return 'json';
  if (lower.endsWith('.toml')) return 'toml';
  return '';
}

export const isEnvFile = (path: string) => configFormat(path) === 'dotenv';

/** Is this a file DevTakeoff reads? Go tests are not: the analyzer ignores them. */
export function wantedFile(path: string): boolean {
  const base = baseName(path);
  return base === 'go.mod' || base === '.gitignore' || (base.endsWith('.go') && !base.endsWith('_test.go')) || configFormat(path) !== '';
}

/** A file found in the folder, not read yet. `path` is relative to the folder, slash separated. */
export interface Candidate {
  path: string;
  file: File;
}

export interface UploadFile {
  path: string;
  content: string;
}

export interface ScanResult {
  folder: string;
  files: UploadFile[];
  /** Env files (.env, .env.uat…) in the scan: the ones that are often never pushed to git. */
  envFiles: string[];
  sourceFiles: number;
  /** Secret values removed in the browser. */
  secretsRemoved: number;
  /** Files too big to read, or left out because of the limits. */
  skipped: number;
}

export class ScanError extends Error {
  constructor(message: string, public hint?: string) {
    super(message);
  }
}

// ---- reading the folder ----------------------------------------------------

interface DirHandle {
  kind: 'directory';
  name: string;
  entries(): AsyncIterable<[string, DirHandle | FileHandle]>;
}
interface FileHandle {
  kind: 'file';
  name: string;
  getFile(): Promise<File>;
}

export const hasDirectoryPicker = () => typeof (window as unknown as { showDirectoryPicker?: unknown }).showDirectoryPicker === 'function';

/** Ask for a folder with the browser's own picker. Resolves null if the person cancelled. */
export async function pickDirectory(): Promise<{ folder: string; candidates: Candidate[] } | null> {
  const w = window as unknown as { showDirectoryPicker: (o?: { mode?: string }) => Promise<DirHandle> };
  let root: DirHandle;
  try {
    root = await w.showDirectoryPicker({ mode: 'read' });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return null;
    throw err;
  }
  const candidates: Candidate[] = [];
  const walk = async (dir: DirHandle, prefix: string): Promise<void> => {
    for await (const [name, handle] of dir.entries()) {
      if (candidates.length >= MAX_CANDIDATES) return;
      if (handle.kind === 'directory') {
        if (!skipDir(name)) await walk(handle, `${prefix}${name}/`);
      } else if (wantedFile(prefix + name)) {
        candidates.push({ path: prefix + name, file: await handle.getFile() });
      }
    }
  };
  await walk(root, '');
  return { folder: root.name, candidates };
}

/** From a folder <input webkitdirectory>: every file, with its path inside the folder. */
export function candidatesFromFileList(list: FileList | File[]): { folder: string; candidates: Candidate[] } {
  const candidates: Candidate[] = [];
  let folder = '';
  for (const file of Array.from(list)) {
    const rel = (file as File & { webkitRelativePath?: string }).webkitRelativePath || file.name;
    const parts = rel.split('/');
    if (parts.length > 1) {
      folder = folder || parts[0];
      parts.shift();
    }
    const dirs = parts.slice(0, -1);
    if (dirs.some(skipDir)) continue;
    const path = parts.join('/');
    if (wantedFile(path) && candidates.length < MAX_CANDIDATES) candidates.push({ path, file });
  }
  return { folder, candidates };
}

/** File.text(), with a FileReader fallback for older browsers and jsdom. */
function readText(file: File): Promise<string> {
  if (typeof file.text === 'function') return file.text();
  return new Promise((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result ?? ''));
    r.onerror = () => reject(r.error);
    r.readAsText(file);
  });
}

// ---- building the upload ---------------------------------------------------

const megabytes = (bytes: number) => `${(bytes / (1 << 20)).toFixed(1)} MB`;

/**
 * The folders that make a scan too big, biggest first. Goes down through
 * folders that hold nearly everything, so a repo with all its code in src/
 * names src/app and src/admin, not just src.
 */
export function biggestFolders(files: { path: string; size: number }[], by: 'bytes' | 'files' = 'bytes', count = 3): { path: string; bytes: number; files: number }[] {
  let prefix = '';
  let best: { path: string; bytes: number; files: number }[] = [];
  for (;;) {
    const inside = files.filter((f) => f.path.startsWith(prefix));
    const dirs = new Map<string, { path: string; bytes: number; files: number }>();
    for (const f of inside) {
      const slash = f.path.indexOf('/', prefix.length);
      if (slash < 0) continue;
      const path = f.path.slice(0, slash);
      const d = dirs.get(path) ?? { path, bytes: 0, files: 0 };
      d.bytes += f.size;
      d.files++;
      dirs.set(path, d);
    }
    if (dirs.size === 0) return best;
    const sorted = [...dirs.values()].sort((a, b) => b[by] - a[by]);
    best = sorted.slice(0, count);
    const all = by === 'files' ? inside.length : inside.reduce((n, f) => n + f.size, 0);
    if (sorted[0][by] < all * 0.8) return best;
    prefix = `${sorted[0].path}/`;
  }
}

/** Refuse a folder over the limits before reading it, saying how big it is and where the size comes from. */
function checkSize(candidates: Candidate[]) {
  const files = candidates.filter((c) => c.file.size <= MAX_FILE_BYTES).map((c) => ({ path: c.path, size: c.file.size }));
  const total = files.reduce((n, f) => n + f.size, 0);
  const tooMany = files.length > MAX_FILES;
  if (!tooMany && total <= MAX_TOTAL_BYTES) return;
  const atLeast = candidates.length >= MAX_CANDIDATES ? 'at least ' : '';
  const folders = biggestFolders(files, tooMany ? 'files' : 'bytes').map((d) => `${d.path} (${tooMany ? `${d.files} files` : megabytes(d.bytes)})`);
  throw new ScanError(
    `That folder has too much to scan: ${atLeast}${files.length} files, ${megabytes(total)}.`,
    `The limit is ${MAX_FILES} files and ${MAX_TOTAL_BYTES >> 20} MB.${folders.length ? ` Biggest folders: ${folders.join(', ')}.` : ''} Choose a smaller folder inside it; shared config outside that folder won't be read.`,
  );
}

/** Read the candidates and remove secret values (unless the server is set up to keep them). */
export async function buildScan(folder: string, candidates: Candidate[], opts: { redactSecrets: boolean }): Promise<ScanResult> {
  checkSize(candidates);
  const files: UploadFile[] = [];
  const envFiles: string[] = [];
  let sourceFiles = 0;
  let secretsRemoved = 0;
  let skipped = 0;
  for (const c of candidates) {
    if (c.file.size > MAX_FILE_BYTES) {
      skipped++;
      continue;
    }
    let content = await readText(c.file);
    if (content.includes('\u0000')) {
      skipped++;
      continue;
    }
    const format = configFormat(c.path);
    if (format && opts.redactSecrets) {
      const r = redactConfig(format, content);
      content = r.text;
      secretsRemoved += r.removed;
    }
    files.push({ path: c.path, content });
    if (format === 'dotenv') envFiles.push(c.path);
    else if (c.path.endsWith('.go')) sourceFiles++;
  }
  if (files.length === 0) {
    throw new ScanError('No project files were found in that folder.', 'Choose the folder that holds go.mod, .env files or docker-compose.yml.');
  }
  envFiles.sort();
  return { folder, files, envFiles, sourceFiles, secretsRemoved, skipped };
}
