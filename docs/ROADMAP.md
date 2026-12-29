# Roadmap

Planning weights and evidence-based estimates distinguishing source implementation from verified functionality.

| Phase | Weight | Code estimate | Linux verified | Scope |
|---|---:|---:|---:|---|
| Foundation | 15% | 95% | Yes (GTK3) | Wails v3.0.0, React/TS shell, `Makefile`, host CRUD, SQLite `0600`, schema migrations, CSP headers, MIT |
| SSH terminal | 20% | 90% | Yes | PTY, xterm.js, preserved cross-host tabs, pooled reuse + explicit disconnect, password/encrypted keys, ED25519 preference, resize |
| Docker & Compose | 30% | 90% | Yes (dind) | discovery, lifecycle, inspect/exec, lossless streaming logs, SVG stats charts, images/networks/volumes, registry login/logout, volume backup/restore, round-trip Compose designer, `.env` creation |
| SFTP & forwarding | 15% | 88% | Yes (dind) | directory browser, native file pickers, queued transfers with progress/cancel, non-destructive rename, ACL/xattr/hardlink edit protection, `127.0.0.1` forwarding |
| Security & reliability | 10% | 80% | Partial | pinned host keys, OS keyring vault (verified on GNOME Keyring + mocked unavailable), global Activity bar, duplicate-op guard, cancellation, in-app dialogs, `-race` tests; pending independent security audit |
| Release | 10% | 30% | CI added | GitHub Actions matrix workflow (`.github/workflows/ci.yml`); pending macOS/Windows runtime testing, native packaging (`.deb`/`.AppImage`/`.dmg`/NSIS), and code signing |

## Verified on Linux (2026-12-29)
- Frontend: `tsc --noEmit && vite build` clean (0 npm vulnerabilities).
- Go: `gofmt`, `go vet -tags gtk3 ./...`, `go build -tags "production,gtk3"`, and `go test -race -v ./internal/...` (15 tests passing).
- Integration (`-tags integration`): passed end-to-end against an isolated disposable `docker:27-dind` + OpenSSH host and live GNOME Keyring (host key mismatch refusal, encrypted Ed25519 key auth, vault save/load/has/forget, HostOverview, concurrent terminals & resize, SFTP CRUD/rename/upload/download & hard link edit refusal, Docker resources, volume backup/restore, Compose validate/services/deploy/recreate/discover, inspect env exclusion, live log stream, container exec, stats, SSH tunnel).
- Desktop smoke test: Wails v3 GTK3 / WebKitGTK 4.1 window launched at `1280x820`, rendered UI cleanly under strict CSP with `0600` `hosts.db`, zero errors, clean `SIGTERM` shutdown.

## Remaining before release
- Test and smoke-verify on Windows (WebView2) and macOS (WKWebView).
- Test Linux GTK4 / WebKitGTK 6.0 default build path (in addition to verified GTK3 / WebKitGTK 4.1).
- Interactive desktop E2E UI verification of every dialog/picker/chart flow (current UI smoke verified startup & rendering; backend flows verified via Go unit + integration suites).
- Native packaging, icons, installers, reproducible release artifacts, and code signing/notarization.
- Independent security audit before production credential use.
- Verify real POSIX ACL (`setfacl`) and xattr (`setfattr`) files on an ext4/tmpfs Linux VM where filesystem xattr support is enabled (unit-tested via `parseMetadataProbe`; hard link refusal tested live in dind).
- Note: YAML comments are not preserved on round-trip visual Compose export (explicitly disclosed in the UI).
- No force removal, volume prune, `compose down`, automatic `sudo`, exposed Docker socket, telemetry, or mandatory cloud.
