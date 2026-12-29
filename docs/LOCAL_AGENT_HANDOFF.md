# Local coding agent handoff — status

Completed Linux verification pass on `main` (2026-12-29). No unrelated branches were created and history was not rewritten.

## Completed in this pass
- Verified real versions: Go 1.27.5 (`go.mod` `go 1.26.0`), Wails v3 `v3.0.0` stable (`github.com/wailsapp/wails/v3 v3.0.0` and `@wailsio/runtime 3.0.0`), Node v24.13.0 / npm 11.6.2, GTK3 `3.24.41`, WebKitGTK 4.1 `2.52.6`, `libsecret-1 0.21.4`.
- Generated and committed `go.sum` and `frontend/package-lock.json`; added `Makefile` (`make run` auto-detects `gtk3` on Linux when `gtk4`/`webkitgtk-6.0` are absent) and `.github/workflows/ci.yml`.
- Fixed bugs uncovered during audit and live integration testing:
  1. **SSH host key algorithm order:** `golang.org/x/crypto/ssh` placed `ssh-ed25519` last in default preference order, breaking ED25519-pinned hosts on default OpenSSH servers. Explicitly set `HostKeyAlgorithms` preferring `ssh-ed25519` first and omitting weak SHA-1/DSA host keys.
  2. **Volume backup ownership/permissions:** `docker run ... tar` created root-owned archives so non-root `chmod 600` failed. Changed to `umask 077 && tar -czf ... && chown "$uid:$gid" ...` inside the helper container.
  3. **`limitedBuffer` data race & swallowed `2>&1` errors:** Protected snapshots with mutex and surfaced UTF-8-safe stdout tail when stderr is empty on failure.
  4. **Temp file umask exposure:** `SaveRemoteFile` and `UploadFile` now `chmod 0600` immediately before writing file contents.
  5. **Host/session lifecycle & limits:** Reserved terminal/tunnel slots before dialing SSH; closed terminals, log streams, pooled connections, and active ops on `DeleteHost`/`DisconnectHost`; handled absent Secret Service gracefully without plaintext fallback.
  6. **UI safety & state preservation:** Preserved terminal, SFTP, Compose, overview, and tunnel panes across host/tab switches and password edits; added global Activity bar with cancellation & duplicate-op guards; replaced `window.confirm`/`window.prompt` with accessible in-app dialogs; added strict CSP headers.
- Implemented remaining core feature work: SSH connection pooling + explicit disconnect, native Wails v3 file pickers, queued SFTP transfers with progress/cancel, non-destructive rename, remote metadata/ACL/xattr/hardlink/immutable protection, lossless live streaming container logs, inline SVG CPU/memory stats charts, round-trip Compose designer (`yaml` v2 preserving unknown keys), safe `.env` creation, `--password-stdin` registry login/logout, and volume backup/restore with typed confirmation.
- Verified with unit + `-race` tests (15 tests), disposable `docker:27-dind` + OpenSSH + live GNOME Keyring integration test (`-tags integration`), and Linux GTK3/WebKitGTK 4.1 desktop smoke test (`1280x820`, `hosts.db` `0600`, clean `SIGTERM`). Disposable test container, image, and throwaway keys were removed.

## Remaining limitations & follow-up
- Windows (WebView2) and macOS (WKWebView) builds and smoke tests have not been executed locally.
- Linux GTK4 / WebKitGTK 6.0 default build path was not installed here; CI and local Linux tested GTK3 / WebKitGTK 4.1.
- Real filesystem `setfacl`/`setfattr` checks were unit-tested via `parseMetadataProbe`; run live against an ext4/tmpfs VM with `acl`/`attr` enabled when available.
- Round-trip Compose designer preserves unknown keys/fields but drops YAML comments on export (disclosed in UI).
- Native packaging, icons, installers, code signing/notarization, and independent security review remain pending before declaring release readiness.
