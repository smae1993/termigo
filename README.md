# Termigo

Free, open-source, local-first desktop workspace for SSH, SFTP, port forwarding, and graphical Docker / Docker Compose administration. No account, telemetry, mandatory cloud, Docker-on-host requirement, or remote agent.

**Preview status — not yet release-ready for production.** Verified on Linux (Ubuntu 24.04, GTK3 / WebKitGTK 4.1) with unit tests, in-process SSH/SFTP tests, an isolated disposable OpenSSH + Docker-in-Docker integration suite, and a desktop smoke test. Windows and macOS builds, native packaging, and artifact signing are still pending.

## Prerequisites
- Go 1.26+ (verified with Go 1.27.5)
- Node.js 22+ and npm (verified with Node 24.13.0 / npm 11.6.2)
- Wails v3 native dependencies (https://wails.io/quick-start/installation/):
  - **Linux (Ubuntu/Debian with GTK3 / WebKitGTK 4.1):** `libgtk-3-dev libwebkit2gtk-4.1-dev libsecret-1-dev pkg-config` (built automatically with `-tags "production,gtk3"` by `Makefile`).
  - **Linux (GTK4 / WebKitGTK 6.0):** default Wails v3 build tag without `gtk3`.
  - **macOS / Windows:** standard Wails v3 platform prerequisites (WebView2 on Windows).

No Docker installation is required on your desktop machine to run Termigo. Docker commands execute over authenticated SSH using the remote server's installed Docker CLI and Compose v2 plugin.

## Quick start
With `make` installed:

```bash
make run
```

Other targets:
- `make build` — installs frontend dependencies if needed, runs `tsc --noEmit && vite build`, and builds `./termigo`.
- `make test` / `make test-race` — runs Go unit tests (with `-race`).
- `make vet` — runs `go vet` (with `-tags gtk3` on Linux when GTK4/WebKitGTK 6.0 are absent).
- `make check` — runs frontend build, `test-race`, `vet`, and `gofmt -l .`.
- `make fmt` — formats Go source files.
- `make clean` — removes built binaries.

Manual build from a clean clone (Linux GTK3 / WebKitGTK 4.1):

```bash
cd frontend && npm ci && npm run build && cd ..
go test -race ./internal/...
go vet -tags gtk3 ./...
go build -tags "production,gtk3" -o termigo .
./termigo
```

On Windows/macOS (or Linux with GTK4 / WebKitGTK 6.0), omit `-tags gtk3` (use `-tags production`).

## Key capabilities
- **SSH & host management:** SQLite metadata (`0600` file permissions, `0700` directory), optional fingerprint on host creation with explicit first-connect verification & pinning (`ProbeHostFingerprint` sends no credentials) preferring `ssh-ed25519` (no weak SHA-1/DSA fallback), password or local private key (including passphrase-protected keys), optional OS keyring storage with no plaintext fallback, pooled SSH connection reuse with keepalive and idle reaper, and explicit **Disconnect** control.
- **Preserved multi-tab terminals:** Multiple interactive xterm.js terminal tabs per host preserved across host and tab switches; typing/clearing the password field does not tear down live sessions; bounded output buffer closes promptly on overflow; resize supported.
- **SFTP workspace:** Directory browsing, native local file picker (`OpenFile` / `SaveFile` dialogs via Wails v3), queued uploads/downloads with progress bar and cancellation (never overwriting destinations; created with mode `0600`), non-destructive rename (atomic hardlink+unlink when `hardlink@openssh.com` is supported), and bounded UTF-8 text editing that checks hard links, extended POSIX ACLs, extended attributes/SELinux context, immutable flags, ownership, special permission bits, and `posix-rename@openssh.com` support.
- **SSH local port forwarding:** Listeners bind strictly to `127.0.0.1`, bounded tunnel and connection counts, active across tab/host switches until stopped or app exit.
- **Docker & Compose workspace:** Container/project inventory, lifecycle actions, inspect (excluding env vars), exec shell, lossless incremental live log streaming (bounded 5,000-line / 4 MiB ring buffer with dropped-line counter), point-in-time stats with inline SVG CPU/memory history charts, image/network/volume management, ephemeral `--password-stdin` registry login/logout, volume backup/restore using a locally present helper image (`umask 077` + `chown` to SSH user; typed volume name confirmation for restore), Compose discovery/validation/pull/build/deploy/recreate/logs, round-trip visual Compose YAML designer (preserving unknown top-level and service keys), and safe `.env` creation (`0600`, `KEY=value` validation without echoing values).
- **Safety & visibility:** Global **Activity bar** visible across all tabs and hosts showing active/completed operations and transfers with cancellation and duplicate-operation guards; in-app confirmation/input dialogs replacing native `window.confirm`/`window.prompt`; strict WebView CSP and HTTP security headers.

## Security & license
See [SECURITY.md](SECURITY.md), [docs/ROADMAP.md](docs/ROADMAP.md), and [docs/LOCAL_AGENT_HANDOFF.md](docs/LOCAL_AGENT_HANDOFF.md). MIT license.
