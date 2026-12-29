# Security

Development preview. Do not use production credentials before independent review.
- SSH requires a pinned SHA256 fingerprint obtained via a trusted channel. No insecure host-key fallback.
- Passwords are never persisted; the UI holds them in memory only while needed. OS keychain and encrypted private-key support are planned.
- Remote Docker actions use explicit allowlists and quoted arguments, with no arbitrary command binding.
- Docker privileges are equivalent to broad host access. No automatic elevation, public Docker socket, telemetry, or cloud account.
- Remote text is untrusted; render as text, not HTML. No remote web content in privileged Wails windows.
- Report security issues through GitHub private vulnerability reporting if enabled; otherwise contact the maintainer privately.
