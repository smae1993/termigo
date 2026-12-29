# Roadmap

Weights are planning estimates, not measured completion.
| Phase | Weight | Scope |
|---|---:|---|
| Foundation | 15% | Wails, React shell, local host CRUD, SQLite, MIT, reproducible builds |
| SSH terminal | 20% | PTY, xterm.js, tabs, key authentication, resize, reconnection |
| Docker & Compose | 30% | discovery, container lifecycle, logs/stats, images/networks/volumes, stack editor, deploy/recreate, confirmations |
| SFTP & forwarding | 15% | file manager, transfer progress, editor, SSH tunnels |
| Security & reliability | 10% | OS vault, host key workflow, cancellation, limits, tests |
| Release | 10% | platform installers, CI, signed artifacts, documentation |

Initial implementation: host CRUD, pinned SSH password authentication, bounded command execution, container inventory/actions/logs and Compose inventory/start/stop/restart. Single interactive SSH PTY with xterm.js, bounded byte polling and resize is implemented. Read-only image/network/volume inventories, container resource snapshots and per-project container drilldown are implemented. Multiple terminal tabs per selected host, private key authentication, SFTP listing, upload/download, mkdir and text editing are implemented. Cross-host sessions, OS vault, native file dialogs, transfer progress/cancellation, SSH forwarding, and release validation remain. Compose editor, validation, deployment, build/pull/recreate, logs, container exec/inspect, and selected Docker resource mutations are implemented. Visual form-based Compose editing, live streams, registry management and backups remain. No destructive remove/prune/down or automatic sudo in initial implementation.
