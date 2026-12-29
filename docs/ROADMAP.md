# Roadmap

Planning weights and implementation estimates, not build or production-readiness measurements.

| Phase | Weight | Code estimate | Scope |
|---|---:|---:|---|
| Foundation | 15% | 80% | Wails, React shell, local host CRUD, SQLite, MIT |
| SSH terminal | 20% | 70% | PTY, xterm.js, tabs per host, password/private keys, resize |
| Docker & Compose | 30% | 78% | discovery, container lifecycle, inspect/exec, logs/stats, images/networks/volumes, YAML editor, deploy/recreate |
| SFTP & forwarding | 15% | 65% | directory browser, bounded transfers, text editing, local forwarding |
| Security & reliability | 10% | 55% | pinned host keys, OS vault, limits, explicit confirmations |
| Release | 10% | 10% | MIT and documentation; packaging and validation pending |

Implemented at source level: Linux host snapshots, opt-in OS keyring, localhost-only forwarding, multi-tab SSH, SFTP, Docker lifecycle and Compose management, basic form-to-YAML stack designer, filtered resource lists, and auto-refreshing log snapshots. No mandatory service or telemetry.

Remaining: persistent cross-host terminal workspace, connection reuse, native file dialogs and transfer progress/cancellation, full round-trip Compose designer, lossless live logs/stats, registry and backup workflows, platform packaging, dependency pinning, build and test verification, security review. Avoid production use until reviewed. No force removal, prune, automatic sudo or exposed Docker API.
