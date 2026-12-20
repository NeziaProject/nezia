# Security Policy

## Supported Versions

Security fixes are released on the latest `main` branch and latest tagged release of `NeziaProject/nezia`.

## Reporting a Vulnerability

Please **do not** open a public GitHub issue for security vulnerabilities (privilege escalation, mTLS/auth bypass, `/sub` token leakage, SQLite/key exposure, or remote code execution).

Report vulnerabilities privately via **[GitHub Security Advisories](https://github.com/NeziaProject/nezia/security/advisories/new)** (*Security → Advisories → Report a vulnerability*).

Please include:
- A clear description of the vulnerability and its impact.
- Reproduction steps or a minimal proof-of-concept.
- Affected version (`nezia version`), OS, and dataplane tier (`kernel`, `userspace`, or `docker` `Nezia Lite`).

We aim to acknowledge reports within **48 hours** and coordinate disclosure once a fix is verified.

## Security Model

- **Zero-Exposure by Default:** The management panel stays off the public internet (local/VPN or SSH tunnel via [Nezia Helper](https://github.com/NeziaProject/nezia-helper)) unless `--domain` is explicitly enabled.
- **Privilege Separation:** `nezia serve` runs unprivileged (`User=nezia`, `0 CAP_NET_ADMIN`, `0 docker.sock`); server VPN private keys never enter SQLite.
- **Encryption at Rest:** Runtime secrets (TOTP secrets, Telegram bot tokens, SSH credentials during enrolment) are encrypted at rest with `AES-256-GCM` using a host-local master key (`0600`). Backups support optional `Argon2id + AES-256-GCM` encryption (`.nezia-backup.enc`). See [docs/reference/configuration.md](docs/reference/configuration.md).
- **Node Transport:** Local agents talk over a Unix socket; remote agents pull desired state over TLS 1.3 mTLS (`/agent/v1`).
- **Verifiable Supply Chain:** Tagged releases are built with `CGO_ENABLED=0` in GitHub Actions and ship with `checksums.txt`, keyless Sigstore Cosign `.bundle` signatures, Syft SPDX SBOMs, and GitHub SLSA Build Provenance attestations.
- **Zero Plaintext Secrets in Git:** `.env`, private keys, and real tokens are never committed and are blocked by `.gitignore` and `gitleaks` CI checks.
