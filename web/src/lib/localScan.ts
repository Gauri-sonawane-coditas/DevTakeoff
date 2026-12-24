/**
 * Reads a project folder on the person's own computer (File System Access API
 * where the browser has it, a folder <input> elsewhere) and keeps only what
 * DevTakeoff analyzes: go.mod, Go source, config files (.env*, YAML, JSON,
 * TOML, docker-compose) and .gitignore. Secret values are removed here, in the
 * browser, before anything is uploaded.
 */
import { redactConfig, type ConfigFormat } from './redact';

// Keep in step with service.UploadMax* and analyzer.SkipDir on the server.
export const MAX_FILES = 3000;
export const MAX_FILE_BYTES = 1 << 20;
export const MAX_TOTAL_BYTES = 8 << 20;
const SKIP_DIRS = new Set(['node_modules', 'vendor', 'dist', 'build', 'target', 'testdata', '__pycache__', 'venv', 'bin', 'obj']);
const SKIP_FILES = new Set([
  'package-lock.json', 'npm-shrinkwrap.json', 'yarn.lock', 'pnpm-lock.yaml', 'composer.lock', 'Cargo.lock', 'go.sum',
  'tsconfig.json', 'tsconfig.app.json', 'tsconfig.node.json', 'jsconfig.json',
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

/** Is this a file DevTakeoff reads? */
export function wantedFile(path: string): boolean {
  const base = baseName(path);
  return base === 'go.mod' || base === '.gitignore' || base.endsWith('.go') || configFormat(path) !== '';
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
      if (candidates.length >= MAX_FILES) return;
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
    if (wantedFile(path) && candidates.length < MAX_FILES) candidates.push({ path, file });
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

/** Read the candidates and remove secret values (unless the server is set up to keep them). */
export async function buildScan(folder: string, candidates: Candidate[], opts: { redactSecrets: boolean }): Promise<ScanResult> {
  const files: UploadFile[] = [];
  const envFiles: string[] = [];
  let sourceFiles = 0;
  let secretsRemoved = 0;
  let skipped = 0;
  let total = 0;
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
    total += content.length;
    if (total > MAX_TOTAL_BYTES) {
      throw new ScanError('That folder has too much to scan.', 'Choose the project folder itself, or one service of a monorepo.');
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
