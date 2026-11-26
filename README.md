<p align="center">
  <img src="public/detent-mark.svg" width="72" height="72" alt="Detent logo">
</p>

<h1 align="center">Detent</h1>

<p align="center">
  <strong>Local-first launch control and auto-discovery for your workstation and homelab.</strong>
</p>

<p align="center">
  <a href="https://github.com/charlesbine/detent/actions/workflows/ci.yml"><img src="https://github.com/charlesbine/detent/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="MIT License"></a>
  <img src="https://img.shields.io/badge/go-1.25+-00ADD8.svg" alt="Go 1.25+">
</p>

Detent is a single-binary control plane for Docker Compose, standalone Docker containers, `launchd` (GUI, user, and system domains), `systemd`, and native processes. It auto-discovers unmanaged scripts, LaunchAgents, daemons, cron jobs, Homebrew services, Docker containers, listening TCP servers, and active Tailscale Serve routes — and lets you adopt any unmanaged item into `detent.yaml` in one click.

<p align="center">
  <img src="docs/images/control.png" alt="Detent Control view showing operating modes, managed stacks, live telemetry, and service inspector">
</p>

<p align="center">
  <img src="docs/images/discovered.png" alt="Detent Discovered view surfacing failing LaunchAgents, unmanaged local scripts, Docker containers, and one-click adoption">
</p>

## Why Detent

Self-hosted workstations accumulate background pieces fast: a couple of Docker Compose stacks, a LaunchAgent for a backup script you wrote six months ago, an ad-hoc Python/Node listener, and a Tailscale Serve proxy you forgot was open.

Detent gives you one calm console on `127.0.0.1:7777` without turning your browser into a root shell:

- **Host auto-discovery (`On this machine`):** Scans `~/Library/LaunchAgents`, `/Library/LaunchAgents`, `/Library/LaunchDaemons`, non-Apple Login Items, `crontab`, active Homebrew services, running Docker containers, and listening TCP sockets (`lsof`). Separates your **custom** scripts from vendor noise, pins **failing** jobs (`exit != 0`) to the top, and correlates PIDs with open ports and live CPU/RAM/uptime.
- **One-click adoption:** Click **Add to Detent** on any unmanaged item to append it straight into `detent.yaml` (preserving comments/formatting via `yaml.v3` AST), validate before atomic save, hot-reload, and optionally wire a safe non-shell restart action (`launchctl kickstart`, `brew services restart`, or `docker restart`).
- **Operating modes with impact preview:** Group services into named stacks and switch modes (`Sleep`, `Dashboard`, `Local AI`, etc.) with a live diff showing what will start, stop, or stay untouched plus the exact command before confirming.
- **Tailscale Serve awareness:** Live read-only view of open `HTTPS`/`HTTP`/`TCP`/`TLS` Tailscale Serve routes, distinguishing **Tailnet** routes from **Public funnel** exposure.
- **Homepage metadata import:** Optionally imports names, descriptions, URLs, and icons you already maintain for [Homepage](https://gethomepage.dev/) without duplicating them.
- **SQLite audit log:** Every action run records timestamp, exit status, git config revision, and bounded output (64 KiB) in local SQLite (`modernc.org/sqlite`, zero CGO).

## Quickstart

### Prebuilt binary (macOS & Linux)

Download the latest archive from [GitHub Releases](https://github.com/charlesbine/detent/releases), extract `detent`, and run against the demo config:

```sh
./detent serve --config examples/detent.demo.yaml
```

### Build from source

Requirements: Go 1.25+, Node 22+, npm, and [`just`](https://github.com/casey/just).

```sh
git clone https://github.com/charlesbine/detent.git
cd detent
npm ci
just demo
```

Open **`http://127.0.0.1:7777`**. Press `/` anywhere to search across managed stacks, discovered scripts, and Tailscale Serve routes.

## Configuration

A minimal `detent.yaml`:

```yaml
version: 1

host:
  id: workstation
  name: Workstation

services:
  ollama:
    order: 1
    display:
      name: Ollama
      description: Local LLM runtime
    runtime: { kind: process, match: [ollama, serve] }
    health: { http: http://127.0.0.1:11434/api/version, timeout: 2s }

  open-webui:
    order: 2
    display:
      name: Open WebUI
      endpoint: http://127.0.0.1:8080
    runtime: { kind: compose, project: ./compose.yml, service: open-webui }
    depends_on: [ollama]
    actions:
      restart: { command: [docker, compose, -f, compose.yml, restart, open-webui], cwd: ., timeout: 90s }

  backup-sync:
    order: 3
    display:
      name: Backup Sync
    runtime: { kind: launchd, label: com.example.backup.sync, domain: gui }

stacks:
  local-ai:
    order: 1
    name: Local AI
    services: [ollama, open-webui]

modes:
  sleep:
    order: 1
    name: Sleep
    stopped: [local-ai]
    action: { command: [docker, compose, stop], cwd: ., timeout: 60s, confirmation: required }
  local-ai:
    order: 2
    name: Local AI
    started: [local-ai]
    action: { command: [docker, compose, up, -d], cwd: ., timeout: 120s }
```

Supported runtime adapters:
- `compose` (`project`, `service`)
- `docker` (`container`)
- `launchd` (`label`, optional `domain: gui | user | system` with automatic fallback)
- `systemd` (`unit`)
- `process` (`match` argv tokens)
- `static` (`status`, for explicit demo fixtures)

See [`docs/architecture.md`](docs/architecture.md) and [`examples/detent.demo.yaml`](examples/detent.demo.yaml) for the complete schema.

## CLI

```sh
detent serve --config /path/to/detent.yaml   # hub + API + embedded UI
detent agent --config /path/to/detent.yaml   # headless local API
```

Flags:
- `--config` — path to `detent.yaml` (default `examples/detent.demo.yaml`)
- `--listen` — loopback HTTP listen address (default `127.0.0.1:7777`)
- `--data` — SQLite action history path (default OS user config dir)

## Security model

- **Loopback-only:** Non-loopback `--listen` addresses are rejected.
- **Session & CSRF boundary:** Mutations require a strict `SameSite=Strict` cookie, matching `X-Detent-CSRF` header, and same-origin `Origin` header.
- **No shell execution:** Commands run directly as argv arrays; shell binaries (`sh`, `bash`, `zsh`, etc.) are rejected at config validation time.
- **Safe discovery:** Plist scanning reads structural metadata only — never `EnvironmentVariables` — and redacts secret-looking CLI flags.
- **Validated writes:** One-click adoption writes only structured runtime entries and fixed non-shell restart commands, validating the full config before atomic rename.

See [`SECURITY.md`](SECURITY.md) before exposing Detent beyond loopback.

## Development

```sh
just test    # tsc --noEmit, vite build, go test ./...
just build   # build embedded UI + bin/detent
just fmt     # go fmt ./...
```

## License

MIT. See [`LICENSE`](LICENSE).
