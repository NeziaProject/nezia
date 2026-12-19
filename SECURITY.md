# Security Policy

## Reporting a vulnerability

Please report security issues privately to the maintainer (do **not** open a
public issue). You will get an acknowledgement within a few days.

## Secret-handling policy

Nezia follows a **templates-not-secrets** rule: the repository ships
*placeholders and documentation*, never real credentials — not even encrypted
ones.

- **Runtime secrets** (TOTP keys, Telegram bot tokens) are encrypted at rest
  with `AES-256-GCM` using a host-local master key (`0600`). See
  [docs/reference/configuration.md](docs/reference/configuration.md).
- **CI/CD releases** use keyless Sigstore Cosign (OIDC) and GitHub SLSA Build
  Provenance — zero long-lived signing keys stored in repository secrets.
  the tree. Names and sources are documented in `docs/reference/configuration.md`.
- **Never committed:** `.env`, SSH private keys, age private keys, API tokens.
  Enforced by `.gitignore` **and** the `block-plaintext-secrets` pre-commit hook.

### age / SOPS (optional, for maintainers)

If you use SOPS to manage your own deployment secrets, keep the **private** age
key outside the repo (`~/.config/sops/age/keys.txt`, mode `600`) — only the
public recipient is ever shareable.

## Going open-source — pre-publication checklist

This repo is developed private-first and opened later. Before making it public:

1. **Move maintainer secrets out of core** into a private deployment overlay:
   `secrets/*.env` (SOPS), `.sops.yaml` (personal recipient), and the
   environment-specific `deploy.yml` (private registry / NAS / SSH).
2. **Scrub git history** with `git-filter-repo` (or start the public repo from a
   squashed clean commit) — encrypted blobs and any past tokens must not ship in
   history.
3. **Add a secret scanner** (`gitleaks` / `trufflehog`) to `ci.yml` to catch
   secrets in contributor PRs.
4. **Verify** `git grep` and a fresh clone contain no real tokens, keys, hosts,
   or chat ids — only `.example` placeholders.
