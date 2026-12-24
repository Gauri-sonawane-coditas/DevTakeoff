// Domain types — mirror docs/ARCHITECTURE.md exactly (JSON, camelCase).

export type StackKind = 'language' | 'framework' | 'config-library' | 'tool' | 'infra';

export interface StackItem {
  name: string;
  kind: StackKind;
  version?: string;
  evidence: string;
}

export interface Project {
  id: number;
  name: string;
  path: string;
  createdAt: string;
  analyzedAt: string | null;
  stale: boolean;
  stack: StackItem[];
  activeProfileId: number | null;
  /** Set for projects cloned from git (team mode); absent/null for folder imports. */
  repo?: RepoInfo | null;
  /** Set for projects scanned from the person's own computer (team mode). */
  upload?: UploadInfo | null;
}

export interface UploadInfo {
  /** Name of the scanned folder (never a path). */
  folder: string;
  scannedAt: string;
}

export interface RepoInfo {
  url: string;
  ref: string;
  syncedAt: string;
}

/** The signed-in person (team mode, GET /api/me). */
export interface Me {
  email: string;
  name: string;
  /** Google profile picture URL; may be empty. */
  picture?: string;
}

export type ConfigFormat = 'dotenv' | 'yaml' | 'json' | 'toml';

export interface ConfigFile {
  path: string;
  format: ConfigFormat;
  variableCount: number;
  /** Environment the file belongs to (e.g. `.env.uat` → "uat"); null/absent = shared. */
  envKey?: string | null;
}

export interface ProjectSummary {
  services: number;
  running: number;
  variables: number;
  missing: number;
  errors: number;
  warnings: number;
}

export type ProjectDetail = Project & {
  configFiles: ConfigFile[];
  summary: ProjectSummary;
};

export type DiscoveryMethod =
  | 'os.Getenv'
  | 'os.LookupEnv'
  | 'os.Environ'
  | 'dotenv'
  | 'yaml'
  | 'json'
  | 'toml'
  | 'manual';

export type RequiredState = 'unknown' | 'required' | 'optional';
export type VariableStatus = 'ok' | 'missing' | 'unused';

export interface Usage {
  file: string;
  line: number;
  column: number;
  method: string;
  snippet: string;
  service?: string;
}

export interface DiscoveredVariable {
  id: number;
  name: string;
  usages: Usage[];
  sources: string[];
  methods: DiscoveryMethod[];
  hasDefault: boolean;
  exampleValue: string | null;
  secret: boolean;
  required: RequiredState;
  status: VariableStatus;
}

export type EnvColor = 'blue' | 'amber' | 'violet' | 'gray';

/** Shown to users as an "Environment" (Dev / UAT / QA / custom). API paths keep /profiles. */
export interface Profile {
  id: number;
  projectId: number;
  name: string;
  description: string;
  createdAt: string;
  variableCount: number;
  /** "dev" | "uat" | "qa" | custom slug [a-z][a-z0-9-]{1,15} */
  envKey: string;
  builtin: boolean;
  color: EnvColor;
  /** Ordered dotenv files (relative to the project root) whose values are read live. Later files win. */
  linkedFiles?: string[];
  /** Number of local values stored in DevTakeoff for this environment (falls back to variableCount). */
  localCount?: number;
  /** Number of linked files (falls back to linkedFiles.length). */
  linkedCount?: number;
}

export interface ProfileVariable {
  id: number;
  profileId: number;
  name: string;
  value: string | null;
  masked: string | null;
  secret: boolean;
  updatedAt: string;
}

export type DiffStatus = 'only-left' | 'only-right' | 'different' | 'same';

export interface ProfileDiffEntry {
  name: string;
  status: DiffStatus;
  secret: boolean;
}

export interface ConfigDiffEntry {
  item: string;
  field: string;
  left: string | null;
  right: string | null;
}

export interface ProfileDiff {
  left: string;
  right: string;
  entries: ProfileDiffEntry[];
  /** Effective-config differences (commands, ports, hosts...). */
  config?: ConfigDiffEntry[];
}

export type Severity = 'error' | 'warning' | 'info';

export type IssueCode =
  | 'MISSING_REQUIRED'
  | 'EMPTY_VALUE'
  | 'DUPLICATE_DEFINITION'
  | 'INVALID_URL'
  | 'INVALID_DB_URL'
  | 'INVALID_PORT'
  | 'PORT_CONFLICT'
  | 'PORT_IN_USE'
  | 'INVALID_BOOL'
  | 'INVALID_NUMBER'
  | 'UNUSED_VARIABLE'
  | 'MISSING_UNKNOWN'
  | 'DEP_UNREACHABLE'
  | 'DEP_CYCLE'
  | 'DISABLED_IN_ENV'
  | 'LINKED_FILE_MISSING'
  | 'SECRET_IN_FILE'
  | 'EXEC_ENV_FROM_FILE';

export interface Issue {
  severity: Severity;
  /** One of IssueCode, but kept open so new backend codes don't break the UI. */
  code: IssueCode | (string & {});
  variable?: string;
  service?: string;
  /** Project-relative file the issue is about (e.g. LINKED_FILE_MISSING), when the server provides it. */
  file?: string;
  message: string;
  hint: string;
}

export interface ValidationReport {
  profileId: number;
  errors: number;
  warnings: number;
  issues: Issue[];
  canLaunch: boolean;
}

export type ServiceStatus = 'stopped' | 'starting' | 'running' | 'stopping' | 'failed';

export interface ServiceRuntime {
  status: ServiceStatus;
  pid: number | null;
  startedAt: string | null;
  exitCode: number | null;
  error: string | null;
  restarts: number;
  /** Hash of the resolved values the process started with. */
  envHash?: string | null;
  /** True when linked files / values changed since start: restart to apply. */
  envStale?: boolean;
}

export interface Service {
  id: number;
  projectId: number;
  name: string;
  workDir: string;
  command: string;
  args: string[];
  port: number | null;
  healthUrl: string | null;
  dependsOn: string[];
  autoDetected: boolean;
  entryPoint: string | null;
  commandApproved: boolean;
  /** Hash of the effective (workDir, command, args) shown to the user; sent back as expectedHash on approve. */
  commandHash?: string | null;
  env: Record<string, string>;
  runtime: ServiceRuntime;
}

/** Fields a client may send when creating/updating a service. */
export interface ServiceInput {
  name: string;
  workDir: string;
  command: string;
  args: string[];
  port: number | null;
  healthUrl: string | null;
  dependsOn: string[];
  env: Record<string, string>;
}

export type DependencyKind = 'postgres' | 'redis' | 'kafka' | 'mysql' | 'mongodb' | 'custom';
export type DependencyStatus = 'unknown' | 'reachable' | 'unreachable';

export interface Dependency {
  id: number;
  projectId: number;
  name: string;
  kind: DependencyKind;
  host: string;
  port: number;
  startCommand: string | null;
  commandApproved: boolean;
  commandHash?: string | null;
  workDir?: string | null;
  status: DependencyStatus;
  checkedAt: string | null;
  error: string | null;
}

export interface DependencyInput {
  name: string;
  kind: DependencyKind;
  host: string;
  port: number;
  startCommand: string | null;
}

export type LogStream = 'stdout' | 'stderr' | 'system';

export interface LogLine {
  seq: number;
  service: string;
  stream: LogStream;
  time: string;
  text: string;
}

export type StartOrder = 'dependency' | 'parallel';

export interface Settings {
  projectId: number;
  shutdownTimeoutSec: number;
  startOrder: StartOrder;
  healthTimeoutSec: number;
  autoRestart: boolean;
  watchFiles: boolean;
}

export interface AppInfo {
  mode: 'local' | 'hosted' | 'team';
  version: string;
  executionEnabled: boolean;
  allowedRoots: string[];
  /** Team mode: projects can be added by cloning a git repo (absent on older servers). */
  canClone?: boolean;
  /** Team mode: projects can be added by scanning a folder on the person's computer (absent on older servers). */
  canUpload?: boolean;
  /** Team mode: hosts a project may be cloned from. */
  cloneHosts?: string[];
  /** Secret values can't be stored or revealed (absent on older servers: hosted only). */
  secretsDisabled?: boolean;
  /** Projects allowed per person; 0 = unlimited. */
  maxProjects?: number;
  /** How to install DevTakeoff on a laptop (absent on older servers). */
  install?: InstallInfo;
}

export interface Download {
  os: 'linux' | 'darwin' | 'windows';
  arch: 'amd64' | 'arm64';
  file: string;
  size: number;
  sha256: string;
  url: string;
}

export interface InstallInfo {
  /** False when the server has no release binaries (e.g. a local DevTakeoff). */
  available: boolean;
  baseUrl: string | null;
  /** curl -fsSL <base>/install.sh | sh */
  unixCommand: string | null;
  /** irm <base>/install.ps1 | iex */
  windowsCommand: string | null;
  downloads: Download[];
  repoUrl: string | null;
  version: string;
}

export interface BrowseEntry {
  name: string;
  path: string;
  isDir: boolean;
  isProject: boolean;
}

export interface PickFolderResult {
  path: string;
  cancelled: boolean;
}

export interface BrowseResult {
  path: string;
  parent: string;
  entries: BrowseEntry[];
}

/** One variable a service will be started with, as resolved for the environment. */
export interface LaunchEnvEntry {
  name: string;
  /** "shell" | "file" | "local" | "service" (base override) | "override" (env override) */
  source: string;
  file?: string;
  /** null for secrets (never sent in clear). */
  value: string | null;
  /** True for variables that change how programs run (PATH, LD_PRELOAD, GOFLAGS, NODE_OPTIONS...). */
  execRisk: boolean;
}

export interface StartPlan {
  order: string[];
  issues: Issue[];
  /** Per service name: the environment it would launch with. */
  launchEnv?: Record<string, LaunchEnvEntry[]>;
}

export interface StartAllResult {
  order: string[];
  services: Service[];
}

export interface ImportResult {
  imported: number;
  skipped: number;
}

/** SSE `status` event payload. */
export interface StatusEvent {
  service: string;
  runtime: ServiceRuntime;
}

export interface ErrorEnvelope {
  error: {
    code: string;
    message: string;
    hint?: string;
    /** 409 on start carries the blocking ValidationReport. */
    report?: ValidationReport;
    [k: string]: unknown;
  };
}

// ---- Per-environment config (docs/ARCHITECTURE.md › Environments) ----

export interface ServiceOverride {
  profileId: number;
  serviceId: number;
  /** false = service is not run in this environment */
  enabled: boolean;
  workDir?: string | null;
  command?: string | null;
  args?: string[] | null;
  port?: number | null;
  healthUrl?: string | null;
  /** Merged key-by-key over the base service env; non-secret only. */
  env?: Record<string, string>;
}

export interface DependencyOverride {
  profileId: number;
  dependencyId: number;
  enabled: boolean;
  host?: string | null;
  port?: number | null;
  startCommand?: string | null;
}

export type EffectiveService = Service & { overridden: string[]; enabled: boolean };
export type EffectiveDependency = Dependency & { overridden: string[]; enabled: boolean };

export interface EffectiveConfig {
  profileId: number;
  envKey: string;
  services: EffectiveService[];
  dependencies: EffectiveDependency[];
}

export type MatrixCell = 'set' | 'empty' | 'missing';

export interface VariableMatrixRow {
  name: string;
  secret: boolean;
  required: RequiredState;
  status: Record<string, MatrixCell>;
  /** No longer returned by the server; never rendered. */
  values?: Record<string, string | null>;
  /** Where each environment's value comes from. */
  sources?: Record<string, ValueSource>;
}

export interface VariableMatrix {
  environments: { profileId: number; envKey: string; name: string }[];
  rows: VariableMatrixRow[];
}

export interface EnvFileSuggestion {
  envKey: string;
  file: string;
  format: ConfigFormat;
  variableCount: number;
  profileId: number | null;
}

// ---- Linked env files (values read live from project files) ----

export type ValueSource = 'shell' | 'file' | 'local' | 'none';

export interface ResolvedVariable {
  name: string;
  /** null if secret */
  value: string | null;
  masked: string | null;
  secret: boolean;
  source: ValueSource;
  file?: string;
  line?: number;
  /** Lower layers that also define it. */
  shadowed: { source: Exclude<ValueSource, 'none'>; file?: string }[];
  hasLocalOverride: boolean;
}

export interface LinkedFileCandidate {
  file: string;
  envKey: string | null;
  linked: boolean;
  exists: boolean;
  variableCount: number;
}

/** SSE `env-file-changed` on /events. */
export interface EnvFileChangedEvent {
  file: string;
  profileIds: number[];
}
