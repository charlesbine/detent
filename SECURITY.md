# Security policy

Detent can start, stop, and restart software on its host. Treat its
configuration and network boundary like administrative infrastructure.

## Safe defaults

- **Loopback-only by default:** Detent rejects non-loopback `--listen`
  addresses.
- **No shell evaluation:** Service and mode actions run committed argv arrays
  directly via `exec.CommandContext`; shell binaries (`sh`, `bash`, `zsh`, etc.)
  are rejected at config load time.
- **Session & CSRF protection:** Every mutating `POST` endpoint (service
  actions, operating-mode transitions, and one-click service adoption) requires
  a strict same-site session cookie, a matching `X-Detent-CSRF` header, and a
  same-origin `Origin` header.
- **Safe one-click adoption:** `POST /api/v1/discovered/adopt` writes only
  structured runtime bindings and, when opted in, fixed non-shell restart
  commands (`launchctl kickstart`, `brew services restart`, or `docker
  restart`). Arbitrary command entry from the browser is rejected, and every
  config update is validated with `config.Load` before atomic replace.
- **No secret leakage in discovery:** Host auto-discovery reads structural
  metadata from launchd plists and never reads `EnvironmentVariables`. CLI flags
  resembling tokens, passwords, or API keys are redacted.

Do not expose the current agent API directly to a LAN or the public internet.
Remote-agent authentication and enrollment are not implemented in this build.
Use an independently authenticated tunnel only if you understand that boundary.

## Reporting a vulnerability

Please open a private security advisory in the project repository. Do not post
working exploits in a public issue.
