# DevTakeoff

**From codebase to running application, faster.**

DevTakeoff is a local development environment manager. Point it at a project
on your laptop and it discovers the stack, the services, every environment
variable the code reads, and the infrastructure it needs. It then lets you
manage Dev / UAT / QA environments and start, monitor and stop all services
from one dashboard. Everything runs locally: there is no cloud account and no
external server.

## Installation

### One-liner (from the hosted demo)

macOS and Linux (amd64 or arm64), no sudo, installs to `~/.local/bin`:

```bash
curl -fsSL https://devtakeoff.coditas.net/install.sh | sh
```

Windows (PowerShell, x64), installs to `%LOCALAPPDATA%\DevTakeoff`:

```powershell
irm https://devtakeoff.coditas.net/install.ps1 | iex
```

The installer downloads the binary and `SHA256SUMS` over HTTPS, checks the SHA-256 checksum and
stops if it doesn't match (or if no checksum tool is found). Set `DEVTAKEOFF_INSTALL_DIR` to install
somewhere else. Single binaries and their checksums are also listed on the demo's
[How it works](https://devtakeoff.coditas.net/how-it-works#install) page.

### From source

Needs Go 1.23+, Node 20+ and a Sunset UI registry token from <https://npm.therixai.com> in your
`~/.npmrc` (never commit it):

```
//npm.therixai.com/:_authToken=<token>
```

```bash
git clone <repository URL> DevTakeoff
cd DevTakeoff
make build
./bin/devtakeoff
```

### First run

Run `devtakeoff`. It starts on <http://127.0.0.1:7777> (only your laptop can reach it) and prints a
login link (`http://127.0.0.1:7777/?token=...`): open it, your browser keeps the session. Data lives
in `~/.devtakeoff`. Main settings: `PORT` (7777), `DEVTAKEOFF_DATA_DIR` (`~/.devtakeoff`),
`DEVTAKEOFF_HOST` (127.0.0.1); see [Configuration](#configuration).

### Update and uninstall

Update: run the installer again (it replaces the binary and keeps your data), or `git pull && make build`.
Uninstall: delete the binary and the data folder. This deletes your local values and their key for
good; project files are never touched.

```bash
rm ~/.local/bin/devtakeoff
rm -rf ~/.devtakeoff
```

## Quick start

```bash
make build                 # npm ci + vite build, then a static Go binary (CGO_ENABLED=0)
./bin/devtakeoff           # prints http://127.0.0.1:7777/?token=... — open that link
```

Import `examples/sample-shop` from the dashboard to try it: three Go services
(api-gateway, orders, notifier), a docker-compose file and `.env.dev/.uat/.qa`.

Other targets: `make test` (`go test -race`), `make lint` (`go vet` + gofmt),
`make run`, `make build-go` (binary only, uses the existing `web/dist`), `make release`
(cross-compiled binaries + `SHA256SUMS` in `release/`).
Requires Go 1.23+ and Node 20+.

## Features

- **Project discovery**: `go.mod` (module, Go version, frameworks such as Gin/Echo/Fiber/chi/gRPC,
  config libraries such as Viper/envconfig/godotenv/koanf/cleanenv), every `package main` with
  `func main()` becomes a service (`go run .`), Dockerfile/Makefile/package.json, and
  docker-compose services (postgres/redis/kafka/mysql/mongo) become dependencies.
- **Environment variable discovery** with `go/parser` + `go/ast`: `os.Getenv`, `os.LookupEnv`,
  `os.Environ`, `syscall.Getenv`, import aliases, dot-imports, string constants (also across
  packages and `+` concatenation), helper wrappers like `getEnv("PORT", "8080")`, and fallback
  detection. Config files: dotenv, `${VAR}` references in YAML/JSON/TOML, compose `environment:`
  blocks. Variables are never assumed mandatory: you confirm required/optional.
- **Environments (Dev/UAT/QA + custom)**: values are resolved from layers
  `shell < linked project files (.env, .env.<env>, …) < local values`. Linked files are read live
  (never copied into the database); local values are AES-256-GCM encrypted. Per-environment
  overrides of service/dependency config (port, command, args, workdir, enabled…), effective-config
  view, variable matrix and environment comparison.
- **Validation** before launch: missing/empty required values, invalid URLs/DB URLs/ports/booleans/
  numbers, duplicates, port conflicts and ports already in use, dependency cycles, unreachable
  dependencies, missing linked files, secrets read from files git doesn't ignore.
- **Process management**: `os/exec` with process groups, dependency-ordered start, HTTP/TCP health
  checks, graceful SIGTERM → SIGKILL, unexpected-exit detection, optional auto-restart, log ring
  buffers with secret redaction, real-time logs and status over SSE.
- **File watching** (fsnotify): changes mark the analysis stale and notify about changed env files.

## Configuration

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `7777` | HTTP port |
| `DEVTAKEOFF_HOST` | `127.0.0.1` | Bind address (never defaults to 0.0.0.0: the tool runs commands) |
| `DEVTAKEOFF_DATA_DIR` | `~/.devtakeoff` | SQLite DB, encryption key, auth token (dir 0700, files 0600) |
| `DEVTAKEOFF_MODE` | `local` | `hosted` = public demo: no execution, no exports, no secret values |
| `DEVTAKEOFF_ALLOWED_ROOTS` | empty | `:`-separated dirs projects must live under (hosted: defaults to the seed projects) |
| `DEVTAKEOFF_SEED_PROJECTS` | empty | Hosted mode: projects imported on first start |
| `DEVTAKEOFF_ALLOWED_HOSTS` | `localhost,127.0.0.1,::1` | Host header allow-list; `LAB_URL`'s host is added |
| `DEVTAKEOFF_SHUTDOWN_TIMEOUT` | `10s` | Grace period before SIGKILL |
| `DEVTAKEOFF_HEALTH_TIMEOUT` | `30s` | Default health-check timeout |
| `DEVTAKEOFF_LOG_BUFFER` | `5000` | Log lines kept per service |
| `DEVTAKEOFF_MAX_RESTARTS` | `5` | Auto-restart limit |
| `DEVTAKEOFF_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `DEVTAKEOFF_AUTH` | on | `off` disables the API token (not recommended) |
| `DEVTAKEOFF_RELEASE_DIR` | empty | Release binaries + `SHA256SUMS` served at `/download/*`, `/install.sh`, `/install.ps1` (`make release` builds them) |
| `DEVTAKEOFF_REPO_URL` | empty | Source repository shown in the install instructions |

Relative paths are resolved against the working directory.

## Security model

- Binds to `127.0.0.1`; every `/api` request needs the local token (cookie set by the printed
  login link, or `Authorization: Bearer`), the `X-DevTakeoff: 1` header on mutations (CSRF) and an
  allowed `Host` header (DNS rebinding).
- Commands never run automatically: each effective command (workdir + command + args) must be
  approved per environment, and every start needs an explicit confirmation. Only process groups
  DevTakeoff created are signalled; working directories must stay inside the project.
- Local values are sealed with AES-256-GCM (key in the data dir, 0600). File values are never
  stored. Secret values are masked in every response, the matrix and diffs; reveal is explicit.
  Values never appear in logs, error or validation messages; process output is redacted.
- Project files are never modified, except an explicit, confirmed export (refused when the target
  is not git-ignored unless `allowTracked`).

## Project layout

```
cmd/devtakeoff/          entrypoint (config, wiring, graceful shutdown)
internal/config          env configuration
internal/domain          shared types and errors
internal/analyzer        Analyzer interface + registry; golang/ and configfiles/ analyzers
internal/envdiscovery    variable inventory (status, sources, secrets)
internal/resolve         value layering, linked-file cache, auto-link rules
internal/effective       effective config per environment, approval hashes
internal/validation      rules engine (pure)
internal/process         process manager, shell-words, log buffers
internal/deps            topological order, TCP probes, port checks
internal/crypto          AES-GCM sealing, key and token files
internal/store           repository interfaces + SQLite (modernc.org/sqlite, migrations)
internal/service         use-cases (handlers call only this layer)
internal/httpapi         REST, SSE, middleware, embedded dashboard
internal/watch           fsnotify watcher
internal/release         release downloads (SHA256SUMS allow-list) and install scripts
web/                     React + TypeScript dashboard (embedded via web/embed.go)
examples/sample-shop     sample microservices project (tests + demo)
docs/ARCHITECTURE.md     API contract
```

## Adding a language analyzer

1. Create `internal/analyzer/<lang>/` with a type implementing `analyzer.Analyzer`:
   `Name()`, `Detect(files []string) bool` and
   `Analyze(ctx, root, files) (*domain.Analysis, error)` returning stack items, detected services
   (name, workDir, command, entry point, port variables), variable references (`domain.VarRef`)
   and dependencies.
2. Register it in `analyzer.Default()`.
3. Add table-driven tests with a small fixture tree (see `golang/golang_test.go`).

Everything downstream (inventory, environments, validation, launching) is language-agnostic.

## Deploying to Coditas Lab

The public demo runs on [Coditas Lab](https://lab.coditas.net) at https://devtakeoff.coditas.net. It is a **read-only** copy: the lab puts no login in front of apps, so `DEVTAKEOFF_MODE=hosted` turns off running commands, revealing values, storing secrets and changing shared data. It also serves the installer (`/install.sh`, `/install.ps1`) and the release binaries (`/download/*`). The demo resets on every deploy.

How it is built:

- [`lab.yml`](lab.yml) describes the app. The lab has no Go runtime, so it uses `runtime: node22` for the dashboard build.
- [`deploy/lab/build.sh`](deploy/lab/build.sh) downloads a pinned Go toolchain, checks its SHA-256 against the official value, builds the dashboard, then compiles the server and the five release binaries into `release/`.
- Dashboard dependencies come from the private `@coditas-ai` registry. The lab adds a read-only token during install, so no token is stored in this repo.

To deploy: push to the `main` branch, open https://lab.coditas.net, click **New app**, pick this repository and the `main` branch, then click **Deploy**. Every later push to `main` deploys again. Check `lab.yml` before pushing with `node <coditas-lab skill>/scripts/check.mjs`.
