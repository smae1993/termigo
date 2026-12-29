# Security

Preview build. Linux runtime and integration checks pass against a disposable isolated host; independent security review and cross-platform (Windows/macOS) verification are still required before production use.

## Transport & authentication
- Hosts may be saved with a blank fingerprint for convenience, but **no credentials are ever sent** to an unverified host. Users must either enter an independently verified `SHA256:` fingerprint or explicitly confirm and pin the key retrieved via `ProbeHostFingerprint` (which aborts the handshake before authentication). No silent/insecure host-key acceptance fallback is provided.
- `HostKeyAlgorithms` explicitly prefers `ssh-ed25519` followed by ECDSA and `rsa-sha2-512`/`rsa-sha2-256`; legacy SHA-1 `ssh-rsa` and `ssh-dss` host keys are disabled.
- Credentials stay in memory unless explicitly saved to the OS keyring (`github.com/zalando/go-keyring`), bound to the exact host identity and authentication configuration (`ID`, `Address`, `Port`, `User`, `Fingerprint`, `Auth`, `KeyPath`). No plaintext SQLite fallback exists. When the OS keyring is unavailable, save/load fail cleanly and session-only credentials must be used.
- `hosts.db` is created with `0600` permissions inside a `0700` config directory. Private key paths are metadata only and never copied into the database; key bytes are zeroed via `clear()` after parsing.
- Pooled SSH connections are keyed by host identity and a per-process HMAC-SHA256 digest of the session credential (never storing plaintext secrets in the pool key). Explicit disconnect, host deletion, or host identity change evicts pooled connections, closes terminals, stops log streams, cancels active operations/transfers, and deletes the bound keyring entry when the keyring backend is accessible.
- A saved credential is returned to the trusted local UI only on explicit user action; never load untrusted web content into the Wails WebView.

## Command execution & Docker
- Remote Docker and Compose actions use explicit allowlists, strict regex validation, and POSIX single-quoting. No arbitrary command binding exists outside the user's interactive SSH terminal.
- No automatic `sudo`, exposed Docker socket, daemon modification, force removal flags, volume prune, `compose down`, telemetry, or mandatory cloud account.
- Docker access is effectively privileged on most Linux hosts; Compose YAML executes arbitrary workload definitions with the remote account's privileges. Review all YAML before deploying.
- `ContainerDetails` deliberately excludes environment variables and raw inspect output. Logs and remote files may still contain secrets.
- `DockerLogin` transmits registry passwords/tokens exclusively over `--password-stdin`, never on command-line arguments or shell history. Termigo does not store registry credentials, though the remote Docker CLI may persist them in its own config.
- Volume backup runs inside a locally present helper image (no implicit pulls) with `umask 077` and `chown` to the SSH user, never overwriting an existing archive. Restore requires an exact typed volume-name confirmation.
- Long mutating operations run on dedicated SSH connections with duplicate-operation guards and `SIGTERM` -> `SIGKILL` cancellation attempts. Note that disconnecting or cancelling an SSH command does not guarantee that server-side Docker daemon tasks stop.

## SFTP & remote file metadata
- Transfers never overwrite existing destinations; downloads and uploads are created with mode `0600`.
- Editing requires UTF-8 text (<= 1 MiB), SHA-256 revision match, `posix-rename@openssh.com` atomic replacement, matching UID/GID, and no setuid/setgid/sticky bits.
- Temp files created during `SaveRemoteFile` are `chmod 0600` before writing contents so secrets are never momentarily exposed by remote umask, then set to the original file's permission bits prior to atomic rename.
- Editing is **blocked** when hard links (`nlink > 1`), extended POSIX ACLs, extended attributes / SELinux contexts, or immutable/append-only flags are detected. When the server lacks `getfacl`/`getfattr`/`python3` inspection tools, the UI displays a warning and requires explicit acknowledgement before saving.
- `.env` creation validates `KEY=value` syntax without echoing secret line values in error messages.

## Tunneling & WebView
- SSH local port forwarding listeners bind strictly to `127.0.0.1` with bounded tunnel (16) and connection (32 per tunnel) limits. Other local processes on the same machine can reach forwarded ports. Stopping a tunnel or deleting its host closes listeners and active proxied connections.
- The embedded frontend sets a strict `Content-Security-Policy` meta tag and HTTP response headers (`X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, `CSP`), with remote data rendered as text rather than HTML.
- `AllowSimpleEventEmit` remains disabled (Wails v3 default). DevTools are disabled in production builds unless explicitly compiled with `-tags devtools`.

## Reporting
Report security issues through GitHub private vulnerability reporting if enabled; otherwise contact the maintainer privately.
