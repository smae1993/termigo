# Termigo

Free, open-source, local-first desktop workspace for SSH, SFTP and graphical Docker / Docker Compose administration. No account, telemetry, mandatory cloud or remote agent.

**Early development — not production-ready.** Linux, Windows and macOS are targets, not yet tested platforms.

## Development
Install Go 1.26+, Node.js 22+, and the native Wails v3 prerequisites (https://wails.io/quick-start/installation/).

    cd frontend
    npm install
    npm run build
    cd ..
    go mod tidy
    go test ./internal/...
    go build -tags production -o termigo .
    ./termigo

Run the resulting binary appropriate to your OS. Native packaging and signing are pending. The initial UI uses React, TypeScript, xterm.js and Wails v3. It includes a single interactive SSH terminal with resize and graphical Docker/Compose inventory and basic lifecycle operations. Images, volumes, networks and container usage snapshots are read-only; Compose projects can drill down to their containers. Host metadata lives in SQLite; passwords are entered per operation/session or explicitly stored in the OS keyring; never in SQLite. Verify SSH fingerprints independently before saving a host (e.g. on its trusted console: ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub).

Docker commands run over authenticated SSH using the server's installed Docker CLI and Compose v2 plugin; the SSH account must already have the appropriate permissions. No automatic sudo, socket exposure or daemon modification. Docker access is effectively privileged on many installations.

See [roadmap](docs/ROADMAP.md) and [security](SECURITY.md). MIT license.

SSH supports password or local private key authentication (including passphrase-protected keys), multiple terminal tabs per selected host, and SFTP browsing, explicit-path uploads/downloads and bounded text editing. Transfers are synchronous with a timeout; no native file picker or progress/cancellation yet. Editing requires OpenSSH atomic rename and matching ownership; extended ACLs/xattrs are not preserved. Avoid editing sensitive files.

Docker workspace now includes bounded Compose validation, service discovery, pull/build/up/recreate and logs, an explicit-path remote YAML editor, container inspect/exec/pause/remove and image/network/volume management. Destructive operations require confirmation; no force removal, volume prune or compose down. Long commands are bounded but a disconnected SSH session does not guarantee that the server-side operation stopped.

Termigo also includes a read-only Linux host overview, localhost-only SSH port forwarding and optional OS keyring credential storage. No plaintext credential database fallback is provided. If the keyring is unavailable, use session-only credentials.

The visual stack builder generates new YAML drafts (not a round-trip editor for arbitrary existing YAML). Container logs offer optional three-second polling and filtering; resource lists are searchable. See [local agent handoff](docs/LOCAL_AGENT_HANDOFF.md) for validation and release work.
