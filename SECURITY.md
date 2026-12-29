# Security

Development preview. Do not use production credentials before independent review.
- SSH requires a pinned SHA256 fingerprint obtained via a trusted channel. No insecure host-key fallback.
- Passwords are never persisted; the UI holds them in memory only while needed. OS keychain is planned; local private key files (including passphrase-protected ones) are supported. Private key paths are metadata, not copied into the database.
- Remote Docker actions use explicit allowlists and quoted arguments, with no arbitrary command binding.
- Docker privileges are equivalent to broad host access. No automatic elevation, public Docker socket, telemetry, or cloud account.
- Remote text is untrusted; render as text, not HTML. No remote web content in privileged Wails windows.
- Report security issues through GitHub private vulnerability reporting if enabled; otherwise contact the maintainer privately.

SFTP transfers never overwrite destinations; editor requires content revision check and atomic rename, but concurrent remote writes cannot be fully excluded and extended ACLs/xattrs are not preserved. No production config editing until reviewed.

Explicit Docker operations may interrupt workloads or delete unused volume contents. No force flags or prune are exposed. Compose can execute arbitrary workload definitions with the existing server account's privileges; review all YAML before deployment. Docker inspect intentionally excludes environment values; logs and remote file content may still contain secrets.
