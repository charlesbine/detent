# Architecture

Detent separates observation, presentation, and control so it does not become
a second, drifting infrastructure definition.

## Authority

1. Runtime adapters determine live state.
2. Homepage supplies display metadata such as name, group, URL, description,
   and icon.
3. `detent.yaml` supplies runtime bindings, dependencies, actions, stacks,
   operating modes, and safety policy.

Detent configuration may override imported presentation metadata explicitly,
but importing Homepage never creates executable actions.

## Process model

The same binary supports two roles:

- `serve` runs the dashboard, API, SQLite history, and local agent.
- `agent` runs the headless API and local runtime adapters.

The current build completes the local process boundary. Remote enrollment,
mutual authentication, and aggregation remain the next control-plane slice;
until those exist, `agent` must remain loopback-bound or be placed behind a
separately managed authenticated tunnel.

## Runtime adapters

Implemented probes:

- Docker Compose
- launchd (GUI `gui/<uid>`, user `user/<uid>`, and system `system` domains)
- systemd
- native processes via `pgrep`
- explicit static/demo state
- optional HTTP health checks
- Tailscale Serve routes via the local CLI, shown separately from controlled services
- Host auto-discovery (`GET /api/v1/discovered`) for unmanaged LaunchAgents, LaunchDaemons, Login Items, crontab entries, active Homebrew services, running Docker containers, and ad-hoc listening TCP processes

Compose, launchd, and process adapters report live uptime, resident memory, and
CPU when the host exposes those measurements. Missing values remain unknown;
configuration is never presented as an observation.

Actions are not synthesized by adapters. A service can be observed without
being controllable, and only committed actions are executable.

The Tailscale Serve panel reads `tailscale serve status --json` when opened and
every 30 seconds while visible. It reports web handlers and TCP forwards, with
public Funnel exposure distinguished from tailnet-only routes. It does not add
these routes to stacks or operating modes, and it cannot change Serve settings.

Host auto-discovery scans launchd plists (structural metadata only, never
`EnvironmentVariables`, with secret-like CLI flags redacted), `launchctl list`
and `launchctl print system/<label>`, user `crontab`, active `brew services`,
running `docker ps` containers, and listening TCP sockets (`lsof`). Items are
classified into `custom` vs `vendor` origin and cross-referenced against
`detent.yaml` so unmanaged scripts and failing scheduled jobs stand out clearly.

### One-click adoption

`POST /api/v1/discovered/adopt` (protected by the same CSRF + Origin session
check as service actions) appends an unmanaged discovered item directly into
`detent.yaml` using `yaml.v3` AST nodes (preserving comments and formatting),
validates the updated file with `config.Load` before atomic rename, hot-reloads
Detent's in-memory configuration, and publishes an SSE update. When requested
for user LaunchAgents, Homebrew services, or Docker containers, adoption can
optionally attach a fixed, non-shell restart command (`launchctl kickstart`,
`brew services restart`, or `docker restart`); arbitrary shell commands remain
disallowed.

## Action lifecycle

1. Resolve the service and action from loaded configuration.
2. Reject undeclared service/action pairs.
3. apply the configured timeout and working directory.
4. Execute an argv array directly without a shell.
5. Bound captured output to 64 KiB.
6. Record timestamps, exit status, output, host, service, action, and revision.
7. Publish a state event to connected clients.

## Persistence

SQLite is an evidence log, not a scheduler or coordination system. WAL mode,
one writer connection, and a busy timeout keep local action recording simple.
Current observed state stays in memory and is regenerated from runtime probes.
Recent action history is read back into the UI and associated with affected
stacks.

## Browser boundary

Detent refuses non-loopback listen addresses in the current single-host build.
Mutations require a strict same-site session cookie, a matching CSRF header, and
a same-origin request when the browser sends an Origin header. Confirmation is
an additional policy gate, not a substitute for request authentication.

## Deliberate non-goals for the first release

- Kubernetes
- In-browser configuration editing
- Arbitrary plugins or shell snippets
- Automatic remediation
- Secrets management
- Multi-user RBAC
- Replacing Prometheus or Grafana
