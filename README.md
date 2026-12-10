# DevRouter

[![Go Version](https://img.shields.io/badge/Go-1.20+-00ADD8?style=flat&logo=go)](https://golang.org)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

A local development router that eliminates port conflicts without modifying your applications. Run multiple monorepo services (`web/admin/api`) simultaneously across multiple projects with stable, consistent URLs.

## Features

- **Zero App Changes** - Run services in parallel without modifying port configurations
- **Host-based URLs** - Access services via fixed URLs like `https://<stack>-web.localtest.me`
- **Automatic Routing** - Traefik-powered routing using Docker labels
- **HTTPS Support** - Secure local development with mkcert
- **Minimal Config** - Simple `devrouter.yaml` for overrides when needed
- **Web UI** - Real-time stack management, logs, and resource monitoring

## Quick Start

```bash
# Start the global Traefik proxy
devrouter daemon up

# Start your monorepo stack
devrouter up /path/to/your/monorepo

# List running services
devrouter ls
# Example output: https://myrepo-web.localtest.me

# Stop the stack
devrouter down /path/to/your/monorepo
```

## Requirements

- macOS / Linux
- Docker (Docker Desktop or Colima)
- `docker` CLI with `docker compose`

### Build Requirements (for building from source)

- Go 1.20+
- Node.js 20+ (the frontend tests use Vitest 4; CI uses Node.js 22)
- pnpm (`npm install -g pnpm`)

## Installation

### Download Binary (Recommended)

Download the latest binary from [GitHub Releases](https://github.com/simota/devrouter/releases):

```bash
# macOS (Apple Silicon)
curl -L https://github.com/simota/devrouter/releases/latest/download/devrouter_darwin_arm64.tar.gz | tar xz
sudo mv devrouter /usr/local/bin/

# macOS (Intel)
curl -L https://github.com/simota/devrouter/releases/latest/download/devrouter_darwin_amd64.tar.gz | tar xz
sudo mv devrouter /usr/local/bin/

# Linux (amd64)
curl -L https://github.com/simota/devrouter/releases/latest/download/devrouter_linux_amd64.tar.gz | tar xz
sudo mv devrouter /usr/local/bin/
```

### Build from Source

> **Note**: `go install github.com/simota/devrouter/cmd/devrouter@latest` does not work because the Web UI frontend assets need to be built first and embedded into the binary.

```bash
git clone https://github.com/simota/devrouter.git
cd devrouter
make build
sudo mv devrouter /usr/local/bin/
```

Or install directly to `$GOPATH/bin`:

```bash
make install
```

Ensure `/usr/local/bin` or `$GOPATH/bin` is in your `PATH`.

## CLI Commands

| Command | Description |
|---------|-------------|
| `devrouter up [path]` | Start a stack from the specified path |
| `devrouter down [path\|stack]` | Stop a running stack |
| `devrouter ls` | List all running stacks and services |
| `devrouter logs <stack>[/<service>] [-f]` | View logs (with optional follow mode) |
| `devrouter open <stack>/<service>` | Open service URL in browser |
| `devrouter init [path]` | Generate `devrouter.yaml` from existing config |
| `devrouter exec <stack>/<service> [--] <cmd>` | Execute command in a service container |
| `devrouter doctor [path]` | Diagnose configuration issues |
| `devrouter daemon up [--config <path>]` | Start the global Traefik proxy |
| `devrouter daemon down` | Stop the global Traefik proxy |
| `devrouter ui [--addr :19847] [--no-open]` | Launch the Web UI |
| `devrouter history <stack> [--stats [--range 1h\|6h\|24h] \| --insights]` | Show the last 24 hours of events, stats history, or today's (UTC) insights |

For `up`, `doctor` and `init`, `[path]` is the repository directory (default:
the current directory); a file path means the directory that contains it.
`<stack>` accepts a stack name or ID. Run `devrouter help` for every option.

## Web UI

Launch with `devrouter ui` to access a browser-based management interface:

- **Stack Management** - View, restart, and stop running stacks
- **Real-time Logs** - WebSocket-powered log streaming with level filtering (ERROR/WARN/INFO/DEBUG)
- **Service Status** - HTTP health checks plus the Docker container state (for example `Exited` for a stopped container, `Not Found` when the service has no container)
- **Resource Monitoring** - CPU/memory usage with sparkline graphs
- **Dependency Graph** - SVG visualization of service dependencies
- **File Watcher** - Auto-restart on file changes with pattern matching
- **Service Templates** - Copy a ready-made Compose snippet for PostgreSQL, Redis, MongoDB, and more into your stack's Compose file, then run `devrouter up`
- **Desktop Notifications** - Browser notifications for service status changes

Log lines are limited to 1 MiB (including the Docker Compose prefix); an
oversized line reports an error in the log panel and closes the stream.

### Diagnostic snapshots

The Snapshot panel masks environment values by default. The same values can
also appear in the Compose file and dependency graph, so a masked export replaces
each nonempty environment value, the entire configuration content, and every
nonempty dependency URL/value with `******`. Dependency relationships, service
metadata, paths, health, resource statistics, and watch status remain available.
Empty or unavailable values stay empty; an unavailable environment response does
not disable masking of the other fields.

Select **Include raw env, config and dependency values** to include the original
API responses and configuration content. Values already redacted by the API
remain redacted in the environment list. The preview, Copy JSON, and Download
actions all use the selected export mode. Masked snapshots are not fully
anonymous: paths, service URLs, and other diagnostic metadata remain, so review
the export before sharing it.

## Configuration

Create `devrouter.yaml` in your repository root to customize behavior. Use `devrouter init` to auto-generate from existing `docker-compose.yaml` and `package.json`.

### Automatically discovered service names

Services discovered from workspaces use the workspace directory name, or an
`overrides.<workspace>.name` value, normalized to lowercase letters, digits, and
hyphens. The first occurrence of each normalized name keeps that name. Later
duplicates receive the first available numeric suffix starting at `-2`, skipping
all original names and names already assigned. Workspaces are processed in sorted
path order, so unchanged inputs produce the same names.

For example, `apps/web`, `packages/web`, and `services/web-2` become `web`,
`web-3`, and `web-2`. This keeps all three generated Compose definitions and their
default hostnames distinct. These names are also used when `devrouter init`
matches workspaces to Compose services. Services loaded directly from an external
Compose file keep the service keys in that file.

### Basic Configuration

```yaml
stack: myrepo
domain: localtest.me
```

### Port Overrides

```yaml
stack: myrepo
domain: localtest.me

defaults:
  env:
    HOST: "0.0.0.0"

overrides:
  apps/admin:
    port: 3001
  services/api:
    port: 4000
    env:
      PORT: "4000"
```

### External Compose File

Use your own `docker-compose.yaml` with DevRouter labels:

```yaml
stack: myrepo
compose: docker-compose.devrouter.yml
domain: localtest.me
```

Services must include DevRouter and Traefik labels:

```yaml
services:
  web:
    labels:
      - devrouter.enabled=true
      - traefik.enable=true
      - traefik.http.routers.myrepo-web.rule=Host(`myrepo-web.localtest.me`)
      - traefik.http.routers.myrepo-web.entrypoints=websecure
      - traefik.http.routers.myrepo-web.tls=true
      - traefik.http.services.myrepo-web.loadbalancer.server.port=3000
      - traefik.docker.network=devrouter_net
    networks:
      - devrouter_net
```

A long-running process without an HTTP URL (a scheduled job worker, a queue
consumer) can be added with `devrouter.kind=worker`. Workers need no Traefik
labels and no `devrouter_net`; they appear in `devrouter ls` with `-` as the URL,
work with `devrouter logs` and `devrouter exec`, and are reported `healthy`
while their container is running. `devrouter open` refuses them.

```yaml
services:
  worker:
    labels:
      - devrouter.enabled=true
      - devrouter.kind=worker
```

Any other `devrouter.kind` value is warned about and treated as an HTTP service.

### File Watching

Auto-restart services on file changes while `devrouter ui` is running:

```yaml
watch:
  enabled: true      # start watching automatically after each `devrouter up`
  debounce: 500ms    # Go duration string; default 500ms
  rules:             # first matching rule wins
    - pattern: "*.md"
      action: ignore
    - pattern: "apps/web/**/*.ts"
      action: restart      # restart the service whose workspace contains the file
    - pattern: "*.go"
      action: restart-all  # restart every service of the stack
```

Only the Web UI server watches files. With `enabled: true` it starts watching a
stack within one sync interval (30 seconds) of the stack's `devrouter up`, and
restarts the watcher with the `devrouter.yaml` settings after every later `up`
(replacing rules given to a watcher started through the API). A watcher stopped
in the UI stays stopped until the stack's next `up`, and watchers stop when their
stack is removed with `devrouter down`. Open watch event streams keep receiving
events when a watcher is replaced. Without `enabled: true`, the **Start** button in
the UI uses the same `debounce` and `rules`. When no rules are configured,
`*.go`, `*.ts`, `*.tsx`, `*.js`, `*.jsx` and `*.py` restart their service.

The watch settings are read from the `devrouter.yaml` the stack was started
with (`--config` is remembered in the registry). An invalid `watch` section
(unknown action, empty or malformed pattern, negative or unparsable debounce)
is a configuration error: every command that reads the file (`up`, `doctor`,
`daemon up --config`) rejects it, and the UI retries on each sync until it is
fixed.

Restarts from the UI and from file changes are recorded in the stack history
(`devrouter history <stack>`) with the trigger `manual` or `file-change`.

The UI's `POST /api/stacks/{stackID}/watch/start` accepts an optional JSON body
(at most 1 MiB) whose `rules` and `debounce` (integer nanoseconds) replace the
configured values. An invalid body returns HTTP 400 and leaves any running
watcher unchanged.

### AI-Assisted Configuration

Use an AI assistant (Claude, ChatGPT, etc.) to automatically generate configuration files for your project. See [`prompts/generate-config.md`](prompts/generate-config.md) for the full prompt.

Simply provide the prompt along with your project directory path, and the AI will analyze your codebase to generate:
- `devrouter.yaml` - DevRouter configuration
- `docker-compose.devrouter.yml` - Docker Compose with Traefik labels

## HTTPS Setup

Enable HTTPS for local development using [mkcert](https://github.com/FiloSottile/mkcert):

```bash
# Install mkcert and create local CA
mkcert -install

# Generate certificates
mkdir -p ~/.devrouter/certs
mkcert -cert-file ~/.devrouter/certs/localtest.me.pem \
       -key-file ~/.devrouter/certs/localtest.me-key.pem \
       "*.localtest.me"
```

Add TLS configuration to `devrouter.yaml`:

```yaml
stack: myrepo
domain: localtest.me
tls:
  enabled: true
  certFile: ~/.devrouter/certs/localtest.me.pem
  keyFile: ~/.devrouter/certs/localtest.me-key.pem
```

Relative `certFile`/`keyFile` paths are resolved against the directory that
contains the `devrouter.yaml`, so `devrouter up`, `devrouter doctor` and
`devrouter daemon up --config` find the same files from any working directory.
`~` expands to your home directory. `devrouter doctor` reports a missing
certificate as an error, because `devrouter up` refuses to start with it.

## How It Works

```
Browser
  |  Host: myrepo-web.localtest.me
  v
Host (80/443) --> Traefik (global) --> devrouter_net --> [myrepo-web:3000]
                                              |-------> [myrepo-admin:3001]
                                              |-------> [myrepo-api:4000]
```

1. **Global Traefik** listens on host ports 80/443
2. **Stack containers** join the shared `devrouter_net` network
3. **Host-based routing** directs requests to the correct `stack-service` container

### Registry consistency

The registry at `~/.devrouter/registry.json` is read as an independent snapshot
on every load. On macOS and Linux, registry changes from `up`, `down`, and the
UI's background sync use a short read-modify-write transaction protected by
`registry.json.lock`. Keep this lock file in place while DevRouter processes
are running. Updates use atomic replacement so readers see a complete file,
and concurrent operations preserve changes to unrelated stacks.

Each successful `up` records a new revision, and a delayed `down` that finds a
replacement stack keeps it and reports a conflict. Docker commands run outside
the registry lock, so the registry and Docker can briefly disagree.

Each stack record also stores the absolute `configPath` of the `devrouter.yaml`
it was started with (omitted when the built-in defaults were used); the Web UI
reads the watch settings from it. Records written by older versions lack the
field until the stack's next `up`; until then `<repoPath>/devrouter.yaml` is used.

Versions without locking do not take part in it, so run one DevRouter version
at a time. Registry storage must support advisory file locks and atomic rename.

## Troubleshooting

| Issue | Solution |
|-------|----------|
| `docker info` fails | Start Docker/Colima, check docker context |
| Host not reachable | Ensure `HOST=0.0.0.0` in your app config |
| Wrong port detected | Explicitly set ports in `devrouter.yaml` |
| External compose not working | Add `devrouter.enabled=true`, Traefik labels, and `devrouter_net` |
| Worker without a URL warns about Traefik or gets a placeholder URL | Add `devrouter.kind=worker`; Traefik labels and `devrouter_net` are not needed |
| HMR not working | Check WebSocket proxy and host restrictions |

Use `devrouter doctor` to diagnose common configuration issues.

## Security Considerations

- **Network Exposure** - Setting `HOST=0.0.0.0` makes services accessible from your LAN
- **Docker Socket** - The global Traefik container mounts the Docker socket read-only

## Architecture

```
+----------------------------------------------------------+
|           devrouter CLI (cmd/devrouter)                  |
|  up | down | ls | logs | open | init | exec | doctor     |
+----+-----------------------------------------------------+
     |
     v (starts daemon if needed)
+------------------------+
|  Global Traefik        |  <-- Listens on 80/443
|  (daemon.go)           |  <-- Network: devrouter_net
+------------------------+
     ^
     |
+----+-------------------------------------------------+
|        Per-Stack Docker Compose (compose.go)         |
|  Services connected via devrouter_net with Traefik   |
|  labels for Host-based routing                       |
+------------------------------------------------------+

+------------------------------------------------------+
|  Web UI (server.go)                                  |
|  - Svelte frontend embedded via go:embed             |
|  - REST API (api_handlers.go)                        |
|  - WebSocket streams for logs/stats/watch            |
+------------------------------------------------------+
```

## Contributing

### Local validation

`go build ./...`, `go vet ./...` and `go test ./...` work on a fresh clone: the
committed `internal/devrouter/web/dist/.keep` satisfies the asset embed, and a
binary built that way answers UI requests with HTTP 503. Build the frontend
before producing a binary you want to use, and before the full validation:

```bash
cd web
pnpm install --frozen-lockfile
pnpm run build
cd ..
make test
make lint
go test -race ./...
make build-go
```

CI (`.github/workflows/ci.yaml`) runs the same checks on Go 1.20 and stable Go,
on Linux and macOS. No test needs a Docker daemon.

### Changing configuration behavior

`LoadConfig` (`internal/devrouter/config.go`) is the only code that interprets
`devrouter.yaml`; validation added there applies to every command and the UI.
`Up` and `Doctor` run the same resolution steps, and
`TestUpAndDoctorAgreeOnConfiguration` fails when they disagree. The YAML examples
in this README and in `prompts/generate-config.md` are checked by
`TestDocumentedConfigExamples`. Restarts from the UI and the file watcher both go
through `Restart` (`ops.go`). Tests that need Docker use the fake executable from
`newRegistryHarness` (`registry_concurrency_test.go`).

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

