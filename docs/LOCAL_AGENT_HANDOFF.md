# Local coding agent handoff

The maintainer explicitly deferred dependency installation, builds and test execution to a local coding agent. No successful build, platform package, or integration test is claimed. Continue on main; do not introduce unrelated branches or rewrite history.

## First priority: make the existing implementation runnable
- Read README, SECURITY and ROADMAP. Inspect all source files and current Wails stable APIs. Verify actual Go/Wails/npm versions; align the module, runtime package, application startup and binding names. Generate binding code if required. Do not retain invented or unavailable dependency versions.
- Install platform prerequisites, generate lockfiles and go.sum, format Go sources, run TypeScript checking, build the embedded production frontend and desktop executable. Fix all compile/lint/runtime failures. Commit lockfiles, never node_modules, binaries or credentials.
- Run unit tests including host schema migrations, credential vault behavior when unavailable, Compose argument validation, Docker JSON output, terminal lifecycle, SFTP limits and forwarding cleanup. Add regression tests for failures.
- Use an isolated disposable SSH-enabled Linux VM or container host with Docker/Compose. Never use production hosts. Verify host key mismatch refusal, password and encrypted SSH key, vault save/load/delete, concurrent terminals, resize, SSH tunnels, SFTP create/read/edit/download/upload, and all Docker/Compose controls.
- Verify navigation cannot hide destructive tasks or accidentally replay actions. Check long operation cancellation semantics, remote orphan processes, credential handling, session cleanup, shell quoting, race conditions, output limits, local-only tunnel binding, and WebView security. Protect remote file metadata; consider disabling edit where ACL/xattr preservation cannot be guaranteed.
- Improve UI responsiveness, accessibility, errors and confirmations. Test Linux first, then Windows/macOS. Verify native packaging and signing before release.

## Remaining feature work
- Preserve terminal workspaces across host switches; add efficient SSH connection reuse and explicit disconnect handling.
- Native local file picker, SFTP transfer progress/cancellation/queue and non-destructive file operations.
- Lossless live logs, resource charts, Compose round-trip editor, safe environment management, registry auth, backup/restore with explicit safeguards.
- Reliable release builds, CI matrix and artifact signing; no telemetry or mandatory cloud.
- Maintain documentation and update the estimated roadmap based on evidence, distinguishing code completion from verified functionality.

## Acceptance
A clean clone can build and run with documented commands, unit/integration tests pass, Linux desktop smoke test passes, no plaintext credential storage, no insecure host key acceptance, no automatic sudo or exposed Docker socket. Report exact commands, outcomes, remaining bugs, platform limitations and commit SHA. Do not claim release readiness before verification.
