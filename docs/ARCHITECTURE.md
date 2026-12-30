# DevTakeoff – Architecture & API Contract

> Single source of truth shared by backend and frontend. Change it only together with both sides.

## Layout

```
cmd/devtakeoff/main.go         entrypoint: loads config, wires deps, starts HTTP server
internal/config/               Config from env vars (no hardcoded values)
internal/domain/               plain structs + enums shared by all layers (no deps)
internal/analyzer/             project discovery (pluggable per language)
  analyzer.go                  Analyzer interface + Registry (Go analyzer registered; add Node/Python later)
  golang/                      go.mod detection, main packages/entry points, AST env discovery
  configfiles/                 .env / .env.* / YAML / JSON / TOML parsing for variables
internal/envdiscovery/         merges analyzer results into a variable inventory (missing/unused)
internal/validation/           rules engine: required/empty/format/duplicate/URL/port checks
internal/process/              process manager (os/exec, context, process groups, log ring buffers)
internal/deps/                 dependency graph (topological order, cycle detection), TCP health probes, port-conflict checks
internal/crypto/               AES-GCM sealing of secret values; key file 0600 in data dir
internal/store/                repository interfaces + SQLite impl (modernc.org/sqlite, pure Go, no CGO)
internal/service/              use-cases orchestrating the above (handlers call ONLY this layer)
internal/httpapi/              net/http handlers, JSON, SSE, middleware (security, recover, logging)
internal/watch/                fsnotify watcher: marks project "analysis stale" when config/go files change
internal/effective/            pure effective-config merge (base + env override + values), command approval hashes
internal/resolve/              pure value resolution (shell < linked files < local), cached linked-file reader, auto-link rules
internal/auth/                 team mode: Google OIDC sign-in (PKCE), stateless signed session cookies
internal/workspace/            team mode: per-person workspace (folder + DB + key + Service), idle eviction
internal/gitclone/             team mode: validated, sandboxed `git clone` (host allow-list, limits, sanitizing)
internal/redact/               removes secret values from config files (dotenv/YAML/JSON/TOML) before they are stored (team mode local scans)
internal/release/              release dir (SHA256SUMS allow-list, safe open) + embedded install.sh / install.ps1 templates
web/                           React + TypeScript + Vite dashboard -> built into web/dist
web/embed.go (package `web`)  //go:embed all:dist  (served at / with SPA fallback)
examples/sample-shop/          small Go microservices sample project used for tests + hosted demo
lab.yml                        Coditas Lab deployment
```

Go 1.23 (local toolchain is go1.23.6 — pin `go 1.23` in go.mod; choose dependency versions compatible with 1.23).
Dependencies: `github.com/fsnotify/fsnotify`, `modernc.org/sqlite`. Everything else stdlib (`net/http` 1.22 routing patterns).

## Configuration (env vars)

| Var | Default | Meaning |
|---|---|---|
| `PORT` | `7777` | HTTP port |
| `DEVTAKEOFF_HOST` | `127.0.0.1` | Bind address. Never default to 0.0.0.0 (the tool runs commands). |
| `DEVTAKEOFF_DATA_DIR` | `~/.devtakeoff` | SQLite db + encryption key file |
| `DEVTAKEOFF_MODE` | `local` | `local` or `hosted`. `hosted` = public demo: process execution and file writes DISABLED; project paths restricted to `DEVTAKEOFF_ALLOWED_ROOTS`. |
| `DEVTAKEOFF_ALLOWED_ROOTS` | empty (= any path in local mode) | `:`-separated list of directories projects must live under |
| `DEVTAKEOFF_ALLOWED_HOSTS` | `localhost,127.0.0.1` | Host header allow-list (DNS-rebinding protection). `LAB_URL`'s host is added automatically if set. |
| `DEVTAKEOFF_SHUTDOWN_TIMEOUT` | `10s` | Grace period before SIGKILL |
| `DEVTAKEOFF_LOG_BUFFER` | `5000` | Log lines kept per service |

## Security rules (both sides)

- Mutating requests (POST/PUT/PATCH/DELETE) must carry header `X-DevTakeoff: 1`; server rejects otherwise (CSRF guard). Server also checks `Host` against the allow-list.
- Secret values: stored AES-GCM encrypted. API returns `value: null, masked: "••••••"` for secrets unless `GET .../variables/{id}/reveal` is called. Never log values.
- Variable is treated as secret if user marks it, or name matches `(?i)(secret|password|passwd|pwd|token|api[_-]?key|private|credential|auth)`.
- Process log lines have every injected secret value (len ≥ 4) replaced with `******` before buffering/streaming.
- Never generate/guess secret values. Never write project files unless the request has `"confirm": true` AND mode is `local`.
- Starting a service requires: service `commandApproved == true` (set by explicit `POST /approve`; editing the command resets it) AND request body `{"confirm": true}`.
- Stopping kills only the process group DevTakeoff created (Setpgid on unix; build-tagged fallback on windows). Never kill by name/port.

## Domain model (JSON, camelCase)

```ts
Project { id: number; name: string; path: string; createdAt: string; analyzedAt: string|null; stale: boolean;
          stack: StackItem[]; activeProfileId: number|null }
StackItem { name: string; kind: "language"|"framework"|"config-library"|"tool"|"infra"; version?: string; evidence: string }
ConfigFile { path: string; format: "dotenv"|"yaml"|"json"|"toml"; variableCount: number }

DiscoveredVariable {
  id: number; name: string;
  usages: Usage[];                 // where referenced/defined
  sources: string[];               // distinct files
  methods: ("os.Getenv"|"os.LookupEnv"|"os.Environ"|"dotenv"|"yaml"|"json"|"toml"|"manual")[];
  hasDefault: boolean;             // e.g. value present in .env.example or LookupEnv fallback
  exampleValue: string|null;       // non-secret example only; null for secrets
  secret: boolean;
  required: "unknown"|"required"|"optional";   // user-confirmed; default "unknown"
  status: "ok"|"missing"|"unused";  // missing = referenced in code but no value in active profile; unused = defined in config but not referenced in code
}
Usage { file: string; line: number; column: number; method: string; snippet: string; service?: string }

Profile { id: number; projectId: number; name: string; description: string; createdAt: string; variableCount: number }
ProfileVariable { id: number; profileId: number; name: string; value: string|null; masked: string|null; secret: boolean; updatedAt: string }
ProfileDiff { left: string; right: string; entries: { name: string; status: "only-left"|"only-right"|"different"|"same"; secret: boolean }[] }

Issue { severity: "error"|"warning"|"info"; code: string; variable?: string; service?: string; message: string; hint: string }
  // codes: MISSING_REQUIRED, EMPTY_VALUE, DUPLICATE_DEFINITION, INVALID_URL, INVALID_DB_URL, INVALID_PORT,
  //        PORT_CONFLICT, PORT_IN_USE, INVALID_BOOL, INVALID_NUMBER, UNUSED_VARIABLE, MISSING_UNKNOWN, DEP_UNREACHABLE, DEP_CYCLE
ValidationReport { profileId: number; errors: number; warnings: number; issues: Issue[]; canLaunch: boolean }

Service { id: number; projectId: number; name: string; workDir: string; command: string; args: string[];
          port: number|null; healthUrl: string|null; dependsOn: string[] /* service or dependency names */;
          autoDetected: boolean; entryPoint: string|null; commandApproved: boolean; env: Record<string,string> /* per-service overrides, non-secret */;
          runtime: ServiceRuntime }
ServiceRuntime { status: "stopped"|"starting"|"running"|"stopping"|"failed"; pid: number|null; startedAt: string|null;
                 exitCode: number|null; error: string|null; restarts: number }

Dependency { id: number; projectId: number; name: string; kind: "postgres"|"redis"|"kafka"|"mysql"|"mongodb"|"custom";
             host: string; port: number; startCommand: string|null; commandApproved: boolean;
             status: "unknown"|"reachable"|"unreachable"; checkedAt: string|null; error: string|null }

LogLine { seq: number; service: string; stream: "stdout"|"stderr"|"system"; time: string; text: string }

Settings { projectId: number; shutdownTimeoutSec: number; startOrder: "dependency"|"parallel"; healthTimeoutSec: number;
           autoRestart: boolean; watchFiles: boolean }
AppInfo { mode: "local"|"hosted"; version: string; executionEnabled: boolean; allowedRoots: string[] }
```

## REST API (prefix `/api`, JSON; errors `{ "error": { "code": string, "message": string, "hint"?: string } }`)

| Method & path | Body / query | Returns |
|---|---|---|
| GET `/health` (no prefix) | | `{ok:true}` |
| GET `/api/info` | | `AppInfo` |
| GET `/api/fs/browse?path=` | | `{ path, parent, entries: {name, path, isDir, isProject}[] }` (dirs only; respects allowed roots) |
| GET `/api/projects` | | `Project[]` |
| POST `/api/projects` | `{ path, name? }` | `Project` (imports + runs analysis) |
| GET `/api/projects/{id}` | | `Project & { configFiles: ConfigFile[], summary: {services, running, variables, missing, errors, warnings} }` |
| DELETE `/api/projects/{id}` | | 204 (removes DevTakeoff metadata only, never project files) |
| POST `/api/projects/{id}/analyze` | | `Project` (re-scan; upserts auto-detected services, keeps user edits) |
| GET `/api/projects/{id}/variables?status=&q=` | | `DiscoveredVariable[]` (status computed vs active profile) |
| PATCH `/api/projects/{id}/variables/{name}` | `{ required?, secret? }` | `DiscoveredVariable` |
| GET `/api/projects/{id}/profiles` | | `Profile[]` |
| POST `/api/projects/{id}/profiles` | `{ name, description?, copyFromId? }` | `Profile` |
| PUT `/api/projects/{id}/profiles/{pid}` | `{ name?, description? }` | `Profile` |
| DELETE `/api/projects/{id}/profiles/{pid}` | | 204 |
| POST `/api/projects/{id}/profiles/{pid}/activate` | | `Project` |
| GET `/api/projects/{id}/profiles/{pid}/variables` | | `ProfileVariable[]` (secrets masked) |
| PUT `/api/projects/{id}/profiles/{pid}/variables/{name}` | `{ value, secret? }` | `ProfileVariable` |
| DELETE `/api/projects/{id}/profiles/{pid}/variables/{name}` | | 204 |
| GET `/api/projects/{id}/profiles/{pid}/variables/{name}/reveal` | | `{ value }` |
| POST `/api/projects/{id}/profiles/{pid}/import` | `{ filePath? , content?, overwrite: bool }` (filePath relative to project) | `{ imported, skipped }` |
| POST `/api/projects/{id}/profiles/{pid}/export` | `{ fileName, confirm: true }` (local mode only; refuses to overwrite existing unless `overwrite:true`) | `{ path }` |
| GET `/api/projects/{id}/profiles/diff?left=&right=` | | `ProfileDiff` (never includes secret values) |
| GET `/api/projects/{id}/validation?profileId=` | defaults to active | `ValidationReport` |
| GET `/api/projects/{id}/services` | | `Service[]` |
| POST `/api/projects/{id}/services` | Service fields (manual) | `Service` |
| PUT `/api/projects/{id}/services/{sid}` | Service fields | `Service` (command change ⇒ commandApproved=false) |
| DELETE `/api/projects/{id}/services/{sid}` | | 204 (stops it first) |
| POST `/api/projects/{id}/services/{sid}/approve` | `{ approved: bool }` | `Service` |
| POST `/api/projects/{id}/services/{sid}/start` | `{ confirm: true, profileId? }` | `Service` / 409 with `ValidationReport` in error if blocking errors / 403 in hosted mode |
| POST `/api/projects/{id}/services/{sid}/stop` | | `Service` |
| POST `/api/projects/{id}/services/{sid}/restart` | `{ confirm: true }` | `Service` |
| POST `/api/projects/{id}/services/start-all` | `{ confirm: true, serviceIds?: number[], profileId? }` | `{ order: string[], services: Service[] }` (dependency order) |
| POST `/api/projects/{id}/services/stop-all` | | `Service[]` |
| GET `/api/projects/{id}/services/plan?serviceIds=` | | `{ order: string[], issues: Issue[] }` (dry run: order, port conflicts, cycles) |
| GET/POST `/api/projects/{id}/dependencies` | Dependency fields | `Dependency[]` / `Dependency` |
| PUT/DELETE `/api/projects/{id}/dependencies/{did}` | | |
| POST `/api/projects/{id}/dependencies/{did}/check` | | `Dependency` (TCP probe) |
| POST `/api/projects/{id}/dependencies/{did}/approve` | `{ approved }` | `Dependency` |
| POST `/api/projects/{id}/dependencies/{did}/start` | `{ confirm: true }` | `Dependency` (runs approved startCommand via process manager, logs under name `dep:<name>`) |
| GET `/api/projects/{id}/logs?service=&q=&stream=&limit=&since=` | `service` repeatable/omitted = all | `LogLine[]` |
| GET `/api/projects/{id}/logs/stream?service=` | SSE: `event: log` data=LogLine; `event: status` data=`{service, runtime: ServiceRuntime}` | |
| DELETE `/api/projects/{id}/logs?service=` | | 204 (clear buffer) |
| GET/PUT `/api/projects/{id}/settings` | `Settings` | `Settings` |
| GET `/api/projects/{id}/events` | SSE: `event: analysis-stale` (fsnotify), `event: status` | |

## Frontend dev
- Vite dev server on 5173 proxies `/api` and `/health` to `http://127.0.0.1:7777`.
- `npm run build` outputs `web/dist`, embedded by Go via `//go:embed all:dist` in `web/embed.go` (package `web`).
- All fetches add header `X-DevTakeoff: 1`.

## Environments: dev / uat / qa (added by user request — supersedes anything above that conflicts)

"Profiles" are presented to users as **Environments**. The API keeps the `/profiles` paths and the `Profile` type, extended:

```ts
Profile { ...as above; envKey: string /* "dev" | "uat" | "qa" | custom slug [a-z][a-z0-9-]{1,15} */; builtin: boolean; color: "blue"|"amber"|"violet"|"gray" }
```

- On project import, DevTakeoff creates three built-in environments: **Dev** (`dev`, active by default), **UAT** (`uat`) and **QA** (`qa`). Builtins can be renamed/emptied but not deleted. Users may add custom ones (e.g. `local`, `staging`). `envKey` is unique per project.
- The active environment drives everything: variable status, validation, plan, start/restart, effective config. Every endpoint that takes `profileId` defaults to the active one.

### Per-environment config overrides

Base service/dependency config is shared; each environment may override parts of it. `null`/absent field = inherit base.

```ts
ServiceOverride { profileId: number; serviceId: number; enabled: boolean /* false = service not run in this env */;
  workDir?: string|null; command?: string|null; args?: string[]|null; port?: number|null; healthUrl?: string|null;
  env?: Record<string,string> /* merged key-by-key over base service env; non-secret only */ }
DependencyOverride { profileId: number; dependencyId: number; enabled: boolean; host?: string|null; port?: number|null; startCommand?: string|null }
EffectiveConfig { profileId: number; envKey: string; services: (Service & { overridden: string[] /* field names */; enabled: boolean })[];
                  dependencies: (Dependency & { overridden: string[]; enabled: boolean })[] }
```

| Method & path | Body | Returns |
|---|---|---|
| GET `/api/projects/{id}/profiles/{pid}/effective-config` | | `EffectiveConfig` |
| GET / PUT / DELETE `/api/projects/{id}/profiles/{pid}/services/{sid}/override` | `ServiceOverride` fields | `ServiceOverride` / 204 (delete = reset to base) |
| GET / PUT / DELETE `/api/projects/{id}/profiles/{pid}/dependencies/{did}/override` | `DependencyOverride` fields | `DependencyOverride` / 204 |
| GET `/api/projects/{id}/variables/matrix` | | `{ environments: {profileId, envKey, name}[], rows: { name, secret, required, status: Record<envKey,"set"|"empty"|"missing">, values: Record<envKey, string|null> /* null for secrets, ALWAYS */ }[] }` |
| GET `/api/projects/{id}/profiles/suggestions` | | `{ envKey, file, format, variableCount, profileId|null }[]` env-specific files found in the project that can be imported into the matching environment (import uses the existing import endpoint with `filePath`) |

- Precedence when launching: OS env < base service env < env-override service env < environment (profile) variables. (Profile variables win so the selected environment is authoritative.)
- **Command approval is per effective command.** Approval stores a hash of (effective workDir, command, args). `Service.commandApproved` in any response reflects the effective command for the requested/active environment. `POST .../services/{sid}/approve` accepts `{ approved, profileId? }`. Changing a base or override command invalidates only the approvals whose hash changed.
- Validation, `/services/plan`, port-conflict checks and `start-all` use the effective config of the chosen environment; disabled services/dependencies are skipped (plan lists them as `info` issue `DISABLED_IN_ENV`).
- Diff (`/profiles/diff`) is the "Compare environments" feature; it also compares effective config (add `config: { item: string, field: string, left: string|null, right: string|null }[]` to `ProfileDiff`; commands/ports/hosts are not secret, env override values are shown only if the key is not secret-looking).

### Environment-specific file discovery

`ConfigFile` gains `envKey?: string|null`. Mapping (case-insensitive, also for `config/<env>.yaml`, `config.<env>.yaml`, `application-<env>.yml`, `<env>.env`, `settings.<env>.json|toml`):
`dev`, `development`, `local` → `dev`; `uat`, `staging`, `stage`, `preprod` → `uat`; `qa`, `test`, `testing` → `qa`. `.env` and `.env.example` → no env (shared).
Files are never auto-imported (values may be real secrets); they are offered through `/profiles/suggestions`.

## Secret handling hardening (supersedes anything above that conflicts)

1. **Encrypt every variable value**, not only ones marked secret (name-based secret detection can miss things). `profile_variables.value_sealed` holds AES-256-GCM ciphertext (random 12-byte nonce per value); plaintext exists only in memory. Non-secret values may still be returned in API responses; secret values only via `reveal`.
2. **Local API auth token.** On first run generate a random 32-byte token, stored in `<data dir>/auth.token` (0600). The server prints `http://127.0.0.1:<port>/?token=<token>` at startup. `GET /?token=` sets cookie `devtakeoff_session` (HttpOnly, SameSite=Strict, Path=/) and redirects to `/`. Every `/api/*` request needs that cookie or `Authorization: Bearer <token>` (constant-time compare), else 401 `{code:"UNAUTHENTICATED", hint:"Open DevTakeoff from the link printed in your terminal."}`. `/health` stays open. This stops other local users/processes and web pages from reading values. (`DEVTAKEOFF_AUTH=off` disables it; startup logs a warning.)
3. **Hosted mode (public Coditas Lab demo):** `reveal` returns 403 `SECRETS_DISABLED`; creating/updating a variable that is marked secret or has a secret-looking name returns 403 `SECRETS_DISABLED` ("Don't enter real secrets in the public demo"); import skips secret-looking keys and reports them as skipped. Auth token is not used in hosted mode (no way to deliver it), so nothing sensitive may be storable there.
4. Values never appear in logs, error messages, the diff, the matrix, SSE events or validation messages (validation messages name the variable, never echo the value). Process output lines are redacted against all injected secret values.
5. Export to a `.env` file writes plaintext by nature: the confirm dialog must say so, and the server refuses to export into a path tracked by git when `.gitignore` doesn't ignore it (warning code `EXPORT_NOT_IGNORED`, overridable with `allowTracked:true`).

## Contract clarifications (from frontend integration)

- `GET /services/plan?serviceIds=1,2` — comma-joined list.
- 409 from start/restart/start-all: `{ "error": { "code": "VALIDATION_FAILED", "message", "hint", "report": ValidationReport } }` (report under `error.report`).
- `GET .../override` when none exists: 404 `{error:{code:"NOT_FOUND"}}` means "no override yet".
- `POST /profiles` body includes `envKey`.

## Linked env files: values are READ from project files, not copied (user decision — supersedes import-as-default)

Each environment has an ordered list of **linked files** (dotenv format only in v1, paths relative to the project root, must resolve inside the project after symlink resolution). DevTakeoff reads them fresh (cached, invalidated by fsnotify) every time values are needed. It never writes to them. Values from files are **never copied into SQLite**.

**Auto-linking on analysis** (read-only, so no confirmation needed; the user can unlink/relink):
- `.env` → linked to every environment, first (shared base).
- `.env.<x>` / `<x>.env` / `config/<x>.env` per the envKey mapping table → linked to the matching environment, after `.env`.
- `.env.example`, `.env.sample`, `.env.template` → never linked (used only for `hasDefault`/`exampleValue`).
- `.env.local` / `.env.<x>.local` → linked last for the matching env (or all, for `.env.local`), if present.

**Resolution order (low → high):** shell (DevTakeoff's own process env, i.e. what `.bashrc` exported if DevTakeoff was started from a terminal) → linked files in list order → **local values** stored in DevTakeoff (encrypted; used for secrets and personal overrides). The highest layer wins. Shell values are only considered for variable names the project references or the files define (never list the whole user env).

```ts
Profile { ...; linkedFiles: string[] }
ResolvedVariable { name: string; value: string|null /* null if secret */; masked: string|null; secret: boolean;
  source: "shell"|"file"|"local"|"none"; file?: string; line?: number;
  shadowed: { source: "shell"|"file"|"local"; file?: string }[] /* lower layers that also define it */;
  hasLocalOverride: boolean }
```

| Method & path | Body | Returns |
|---|---|---|
| GET `/api/projects/{id}/profiles/{pid}/resolved?q=` | | `ResolvedVariable[]` (main data for the Variables tab) |
| PUT `/api/projects/{id}/profiles/{pid}/linked-files` | `{ files: string[] }` (ordered) | `Profile` |
| GET `/api/projects/{id}/profiles/{pid}/linked-files/candidates` | | `{ file, envKey|null, linked: boolean, exists: boolean, variableCount }[]` (replaces `/profiles/suggestions`; that path may remain as an alias) |
| GET `/api/projects/{id}/profiles/{pid}/resolved/{name}/reveal` | | `{ value }` (local mode only, any source) |

- `PUT .../variables/{name}` now means **set a local value/override** (encrypted). `DELETE .../variables/{name}` removes the local value → falls back to file/shell. Editing a file-sourced value in the UI creates a local override; the UI must say "Your project file is not changed".
- Copy-import (`POST .../import`) stays for pasted content only; files are linked, not imported.
- Inventory status, matrix (`status` per env + `source`), validation, diff and process launch all use resolved values. Matrix gains `sources: Record<envKey, "shell"|"file"|"local"|"none">`.
- Validation: `LINKED_FILE_MISSING` (warning) when a linked file no longer exists; `SECRET_IN_FILE` (warning) when a secret-looking variable gets its value from a file that is not git-ignored ("Move it to a local value").
- fsnotify: a change to a linked file emits SSE `env-file-changed` `{ file, profileIds }` on `/events`. Running services keep the values they started with; the UI shows "Values changed — restart to apply" on running services of affected environments (backend records the resolved-values hash at start in `ServiceRuntime.envHash`; add `ServiceRuntime.envStale: boolean`).
- Hosted mode: file values that look secret are masked; reveal disabled.

## Backend implementation notes (deviations/additions, kept compatible)

- `Service.portEnv: string|null` — env var controlling the port (e.g. `ORDERS_PORT`, detected by analysis). Effective port = override port > resolved value of `portEnv` > base port; a loopback `healthUrl` follows the effective port. When the port comes from an explicit override, `portEnv` is injected with it at launch.
- `Service.workDir` is stored relative to the project root (absolute input inside the project is converted).
- Extra issue codes: `UNKNOWN_DEPENDENCY` (warning, dependsOn names nothing), `DYNAMIC_ENV` (info, `os.Environ()` / non-constant `os.Getenv`), `COMMAND_NOT_APPROVED` (plan warning). `DiscoveredVariable.methods` may contain `syscall.Getenv`.
- Error codes: `CONFIRMATION_REQUIRED` 400, `COMMAND_NOT_APPROVED` 409, `ALREADY_RUNNING` 409, `SERVICE_RUNNING` 409 (rename while running), `BUILTIN_ENVIRONMENT` 409, `DISABLED_IN_ENV` 409 (start of a disabled service), `FILE_EXISTS` 409, `START_FAILED` 422 (exec not found / workdir missing or outside project), `HOST_NOT_ALLOWED` 403, `CSRF_HEADER_MISSING` 403, `PATH_NOT_ALLOWED` 403, `USE_LINKED_FILES` 400 (`import` with `filePath`: files are linked, not copied).
- `POST .../import` returns `{ imported, skipped, skippedSecrets: string[] }`.
- `start-all` validates synchronously, then starts in the background (dependency order, waiting for each to become healthy unless `startOrder=parallel`); progress arrives via `status` SSE events and logs.
- `ServiceRuntime.envHash/envStale` are computed for the environment the request resolves (active by default).
- Hosted mode additionally ignores the shell layer (the server's own environment is never exposed) and disables the auth token; in hosted mode with no `DEVTAKEOFF_ALLOWED_ROOTS`, the seed project paths are the allowed roots.
- Values from files are never persisted: the stored analysis keeps definition values only for documentation files (`*.example`, `*.sample`, `*.template`), which feed `exampleValue`.
- `DEVTAKEOFF_HEALTH_TIMEOUT` (30s), `DEVTAKEOFF_MAX_RESTARTS` (5), `DEVTAKEOFF_LOG_LEVEL` (info), `DEVTAKEOFF_AUTH` (`off` disables the token) are additional env vars.
- Security fixes (review): approval hash = sha256(workDir, command, args, sorted service/override env, and execution-affecting variables — `LD_*`, `DYLD_*`, `NODE_OPTIONS`, `GOFLAGS`, `PATH`, … see `domain.IsExecAffecting` — whose value comes from a linked file or a local value). `Service.commandHash` / `Dependency.commandHash` are returned; `approve` accepts `expectedHash` and answers 409 `APPROVAL_STALE` on mismatch. `Dependency.workDir` is always `"."` (start commands run in the project root). `ValidationReport.execRisk: string[]` + warning `EXEC_ENV_FROM_FILE` (with `variable` and `file`). `/services/plan` returns `execRisk: string[]` and `launchEnv: Record<serviceName, {name, source: "shell"|"file"|"local"|"service"|"override", file?, value: string|null (null for secrets), execRisk: boolean}[]>`. `start-all` requires a non-empty `serviceIds` (400 otherwise) and starts exactly those (dependencies are not added implicitly). `restart`, dependency `approve` and dependency `start` accept `profileId`. The matrix never carries values (`values[env]` is always null). A secret-looking name can never be downgraded to non-secret; `secret:false` writes are 403 `SECRETS_DISABLED` in hosted mode.

## Install & downloads

Lets users of the hosted demo (and anyone else) install DevTakeoff on their own laptop. Off unless `DEVTAKEOFF_RELEASE_DIR` is set.

| Var | Default | Meaning |
|---|---|---|
| `DEVTAKEOFF_RELEASE_DIR` | empty (= off) | Directory with `devtakeoff_<os>_<arch>[.exe]` binaries and a `SHA256SUMS` file (sha256sum format). Relative paths resolve against the working directory. |
| `DEVTAKEOFF_REPO_URL` | empty | Source repository, shown in the "From source" steps only. No whitespace/control characters. |
| `LAB_URL` | (set by the lab) | Public base URL used in install commands. When unset, the base is the request's scheme (`https` if TLS or `X-Forwarded-Proto: https`) and `Host`, which has already passed the Host allow-list. |

Producing the files: `make release` (`CGO_ENABLED=0`, `-trimpath`, `-ldflags "-s -w -X main.version=$(VERSION)"`, `RELEASE_DIR`/`PLATFORMS` overridable; never touches `bin/`) builds linux/amd64, linux/arm64, darwin/amd64, darwin/arm64 and windows/amd64 into `release/` plus `SHA256SUMS`. `deploy/lab/build.sh build` does the same on the lab with `VERSION` = first 12 characters of `LAB_COMMIT_SHA` (or `dev`).

Endpoints (outside `/api`, **no auth token** on purpose — an installer can't have one; the Host allow-list still applies; all 404 when the feature is off):

| Method & path | Returns |
|---|---|
| GET `/download/{file}` | The file, `application/octet-stream`, `Content-Disposition: attachment`. Only names listed in `SHA256SUMS` (plus `SHA256SUMS` itself) that match `^[A-Za-z0-9][A-Za-z0-9._-]*$`, contain no `..`, and are regular files directly in the release dir (symlinks refused). Anything else, including nested paths under `/download/`, is 404 `NOT_FOUND`. |
| GET `/install.sh` | POSIX sh installer (`text/x-shellscript`), rendered from an embedded template (`internal/release/templates`) with the base URL. Detects linux/darwin × amd64/arm64, downloads the binary and `SHA256SUMS` (https only; plain http only for `127.0.0.1`/`localhost` bases), verifies with `sha256sum` or `shasum -a 256` and **aborts** on mismatch or when no checksum tool exists, installs to `${DEVTAKEOFF_INSTALL_DIR:-$HOME/.local/bin}/devtakeoff` (0755, no sudo, atomic rename, re-run to update), warns when that dir isn't on `PATH`, prints next steps. |
| GET `/install.ps1` | PowerShell equivalent (`text/plain`) for windows/amd64: `Get-FileHash` verification, installs to `$env:LOCALAPPDATA\DevTakeoff\devtakeoff.exe`. |

The base URL is validated (`http`/`https`, no credentials/query/fragment, only `[A-Za-z0-9.:/_~%[\]-]`) before it is put into a script, so it can't break out of the single-quoted string.

`AppInfo` gains `install`:

```ts
AppInfo { ...; install: InstallInfo }
InstallInfo { available: boolean /* release dir set and lists at least one devtakeoff_<os>_<arch> binary */;
  baseUrl: string|null; unixCommand: string|null /* curl -fsSL <base>/install.sh | sh */;
  windowsCommand: string|null /* irm <base>/install.ps1 | iex */;
  downloads: { os: "linux"|"darwin"|"windows"; arch: "amd64"|"arm64"; file: string; size: number; sha256: string; url: string }[];
  repoUrl: string|null; version: string /* the running server's version */ }
```

`/api/info` keeps its auth rules: open in hosted mode (no token there), token required in local mode. Layering: `internal/release` (pure: SHA256SUMS parsing, safe open, script templates) ← `service.InfoFor / OpenDownload / InstallScript` ← thin handlers in `httpapi/install.go`.

Dashboard: top-level route `/how-it-works` (sidebar "Help → How it works", link from the empty projects list, hosted banner action "Install on your laptop" → `/how-it-works#install`). Sections (anchors): `what-it-does`, `install`, `first-run`, `where-values-are-stored`, `update-and-uninstall`. When `install.available` is false it shows build-from-source steps (local mode: "You're already running DevTakeoff").

## Local auth v2: bearer token, no cookie (supersedes "Local API auth token" cookie rules)

Cookies are not isolated by port, so any other server on 127.0.0.1/localhost (including services DevTakeoff starts) would receive a session cookie. Therefore:
- Startup prints `http://127.0.0.1:<port>/#token=<token>` (URL **fragment**: never sent to the server, never in server logs). `GET /?token=` is no longer supported (returns the SPA; no cookie is set). No `Set-Cookie` anywhere.
- Frontend: on load, if `location.hash` contains `token=`, store it in `localStorage["devtakeoff.token"]` (origin-scoped incl. port, so other localhost ports can't read it) and immediately `history.replaceState` to remove the hash. Every API call sends `Authorization: Bearer <token>`. On 401: remove the stored token and show the "open the link printed in your terminal" screen. A "Sign out" item in Settings clears it.
- SSE: `POST /api/sse-ticket` (bearer auth, X-DevTakeoff header) → `{ ticket: string, expiresInSec: 30 }`. EventSource URLs carry `?ticket=<ticket>`; a ticket is random (32 bytes), single-use, expires after 30 s, and is accepted only on `/api/projects/{id}/logs/stream` and `/api/projects/{id}/events`. Every (re)connect fetches a fresh ticket. The request logger must never log query strings.
- Hosted mode: no auth at all (unchanged); `/api/sse-ticket` still works and SSE accepts requests without a ticket.

## Final hardening batch

- Data dir: on startup chmod the data dir to 0700 if it is group/other accessible; set process umask 077 (unix) before opening SQLite so `-wal`/`-shm` are 0600; chmod existing `-wal`/`-shm` to 0600.
- Values shown anywhere (resolved, launchEnv, effective env, snippets) that parse as URLs with a password get the password replaced by `••••` (e.g. `postgres://shop:••••@host/db`); the reveal endpoint returns the full value.
- Analyzer: `environment:` keys of docker-compose services whose image is known infrastructure (postgres, mysql, mariadb, redis, kafka, bitnami/kafka, confluentinc/*, zookeeper, mongo, rabbitmq, elasticsearch, localstack, minio, mailhog) are NOT project variables (they configure the container). `${VAR}` references inside them still are.
- `/download/*` in hosted mode: limit 10 downloads per IP per 10 minutes (429).
- Environment list shows "<n> local values · <m> linked files" instead of "<n> variables".
- Hosted mode UI: every action the backend refuses with `READ_ONLY_DEMO` is hidden or disabled with a tooltip "Read-only demo — install DevTakeoff to change this", linking to /how-it-works#install.

### Backend notes for auth v2 / final hardening
- `Profile` gains `localCount` (= `variableCount`, local values) and `linkedCount` (= `linkedFiles.length`).
- URL masking uses `domain.MaskURLPasswords` (`scheme://user:••••@host`): resolved values, profile variable values, launchEnv, service/effective/override env, config diffs, exampleValue and snippets. Sending a masked value back (variable PUT, service/override env) keeps the stored password.
- Compose infra filter: `environment:` keys of infra-image services are skipped; `${VAR}` references inside them still count (so in examples/sample-shop `POSTGRES_PASSWORD` remains only as the `${POSTGRES_PASSWORD:-shop}` reference; `POSTGRES_USER`, `POSTGRES_DB`, `KAFKA_CFG_*` are gone).
- umask 077 is applied while the data dir, key and SQLite files are created, then restored, so services started by DevTakeoff keep the user's umask; the 0700 data dir protects files created later.
- `/download/*` returns 429 `RATE_LIMITED` after 10 requests per IP (first `X-Forwarded-For` entry) in 10 minutes, hosted mode only.

## Team mode: Google login, one private workspace per person (`DEVTAKEOFF_MODE=team`)

For a shared deployment (Coditas Lab). Everyone signs in with their Coditas Google account and sees **only their own projects**. Execution stays disabled on the shared server (same as hosted); people run DevTakeoff on their laptop to start services.

**Isolation model.** There is no `owner_id` column to forget in a query. Each person gets a separate *workspace*: own SQLite DB, own encryption key, own clone folder, own `service.Service`, all under `<data dir>/users/<hash of Google sub>/` (0700). The login session decides which workspace serves a request; ids in URLs only ever address that workspace's rows. A reserved `_public` workspace backs the unauthenticated routes (`/api/info`, `/download/*`, `/install.sh`) and never holds user data.

### Configuration (team mode only)
| Var | Default | Meaning |
|---|---|---|
| `DEVTAKEOFF_MODE` | | `team` |
| `LAB_URL` | **required** | Public https base URL. OAuth redirect URI is `<LAB_URL>/auth/google/callback`. |
| `DEVTAKEOFF_GOOGLE_CLIENT_ID` / `DEVTAKEOFF_GOOGLE_CLIENT_SECRET` | **required** | Google OAuth web client. Startup fails without them. |
| `DEVTAKEOFF_ALLOWED_EMAIL_DOMAIN` | `coditas.com` | Only verified accounts of this Google Workspace domain (`hd` claim and email suffix) may sign in. |
| `DEVTAKEOFF_SESSION_SECRET` | random, kept in `<data dir>/session.key` | HMAC key for session cookies. |
| `DEVTAKEOFF_SESSION_TTL` | `12h` | Session lifetime. |
| `DEVTAKEOFF_GIT_HOSTS` | `github.com,gitlab.com` | Hosts projects may be cloned from (https only). |
| `DEVTAKEOFF_MAX_PROJECTS` | `10` | Projects per person. |
| `DEVTAKEOFF_TEAM_SECRETS` | `off` | `on` allows storing/revealing secret values (encrypted with the person's own key). Default: secrets are refused as in the public demo. |
| `DEVTAKEOFF_DATA_DIR` | `~/.devtakeoff` | **Must be persistent storage** or everyone's projects vanish on each deploy. |

### Auth routes (all outside `/api`, public)
- `GET /auth/login` → 302 to Google (authorization-code flow with PKCE, `state`, `nonce`, `hd` hint). State lives in a signed, HttpOnly, 10-minute cookie `dt_oauth`.
- `GET /auth/google/callback` → verifies state, exchanges the code, validates the ID token (iss, aud, exp, nonce, `email_verified`, `hd` and email domain), sets the signed session cookie `dt_session` (HttpOnly, SameSite=Lax, Secure on https) and 302s to `/`. On failure 302 to `/?auth_error=<denied|domain|expired|failed>`.
- `POST /auth/logout` (needs `X-DevTakeoff: 1`) → 204, clears the cookie.
- `GET /api/me` → `{ email, name, picture }` or 401 `UNAUTHENTICATED` (hint: "Sign in with your Coditas Google account."). 404 in other modes.
- Every other `/api/*` route needs the session (401 otherwise). Same-origin cookies also authenticate SSE, so tickets aren't needed (`/api/sse-ticket` still works). Mutating requests need `X-DevTakeoff: 1` and, when an `Origin` header is sent, it must match the request host.

### API additions
- `AppInfo` gains `canClone: boolean`, `cloneHosts: string[]`, `secretsDisabled: boolean`, `maxProjects: number` (0 = unlimited); `mode` may be `"team"`. In team mode `executionEnabled` is false, `secretsDisabled` follows `DEVTAKEOFF_TEAM_SECRETS`.
- `Project` gains `repo: { url: string; ref: string; syncedAt: string } | null` (set for cloned projects).
- `POST /api/projects/clone` `{ url, ref?, name?, token? }` → 201 `Project`. `token` (a personal access token for private repos) is used for that one request and never stored or logged. Errors: 400 `INVALID_URL` / `GIT_HOST_NOT_ALLOWED`, 403 `PROJECT_LIMIT`, 409 `ALREADY_EXISTS`, 422 `CLONE_FAILED` (hint says why), 429 `CLONE_BUSY`, 503 `GIT_UNAVAILABLE`.
- `POST /api/projects/{id}/sync` `{ token? }` → 200 `Project`: re-downloads the repo and re-analyzes. Same errors; 422 `NOT_A_CLONE` for projects without `repo`.
- `POST /api/projects` (path import) → 403 `IMPORT_PATH_DISABLED` in team mode. `DELETE /api/projects/{id}` also deletes the clone folder.

### Clone safety
https only and host allow-list; no credentials in the URL; `git clone --depth 1` with an isolated environment (no system/global config, no prompts, no redirects, no hooks, `core.symlinks=false`); token passed through `GIT_CONFIG_*` env, not argv; 90 s timeout; size (200 MB) / file-count (20 000) caps enforced while cloning and after; symlinks removed; the history is dropped and only an empty `.git` marker stays (so the "env file is tracked" warnings keep working). DevTakeoff never executes anything from a cloned repo: analysis only parses files.

### Scan a folder on the person's own computer (team mode)

The team server can't see anyone's disk, and env files are often never pushed to git, so a clone misses them. The browser reads the folder instead (File System Access API, or `<input webkitdirectory>` as a fallback) and sends only the files the analyzer reads: `go.mod`, `*.go` except `*_test.go`, config files (`configfiles.Format`: `.env*`, `*.env`, YAML, JSON, TOML, docker-compose; not lock files or `swagger.*`/`openapi.*`) and `.gitignore`. Directories skipped by `analyzer.SkipDir` (`node_modules`, `vendor`, `dist`, `build`, … and every dot-directory) are never read. Secret values are removed **in the browser first** (`web/src/lib/redact.ts`) and again on the server (`internal/redact`, authoritative) unless `DEVTAKEOFF_TEAM_SECRETS=on`. Go source is stored as sent.

- `AppInfo.canUpload` (true in team mode). `Project.upload: { folder: string, scannedAt: string } | null` (folder name only, never a path); migration `0005` adds `upload_folder`, `uploaded_at`.
- `POST /api/projects/upload` `{ folder, name?, files: { path, content }[] }` → 201 `Project`. `POST /api/projects/{id}/rescan` same body → 200 `Project` (replaces the files only after the new copy is complete; environments, values and settings are kept; 422 `NOT_A_LOCAL_SCAN` for other projects). Body limit 56 MiB, read timeout 5 minutes.
- Limits: 10000 files, 1 MiB per file, 32 MiB in total (`service.UploadMax*`, mirrored in `web/src/lib/localScan.ts`, which names the biggest folders when a scan is refused). Errors: 400 `INVALID_UPLOAD` (any path that is absolute, contains `..`, `\`, NUL, an empty segment or a `.git` segment, or is sent twice: the whole request is refused, nothing is written), 400 `UPLOAD_TOO_LARGE`, 422 `NOTHING_TO_SCAN`, 403 `PROJECT_LIMIT`, 409 `ALREADY_EXISTS` (same folder name), 429 `UPLOAD_BUSY` (one clone/sync/scan at a time per person), 403 `UPLOAD_UNAVAILABLE` outside team mode.
- Files are written 0600 under the person's `repos/` folder with the same empty `.git` marker a clone has, so "this value is committed to git" warnings use the `.gitignore` that was sent. Deleting the project deletes the copy.
- Dashboard: "Add project" asks "Scan a folder on my computer" (recommended) or "Download from git"; the settings page has **Scan folder again**.
