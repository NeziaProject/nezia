---
layout: home

hero:
  name: NEZIA
  text: Zero-Exposure VPN Control Plane & Security Auditor
  tagline: Single-binary Go 1.27 Control Plane (~20 MB RAM) for AmneziaWG 3.1+ Mode A & Xray Reality with embedded Svelte 5 PWA, SQLite WAL, Nezia Helper, and native Amnis router integration.
  image:
    src: /logo-mark.svg
    alt: Nezia
  actions:
    - theme: brand
      text: Getting Started
      link: /how-to/getting-started
    - theme: brand
      text: Download Nezia Helper
      link: https://github.com/NeziaProject/nezia-helper/releases
    - theme: alt
      text: Architecture
      link: /explanation/architecture
    - theme: alt
      text: CLI & API
      link: /reference/configuration

features:
  - icon: 🛡️
    title: AmneziaWG 3.1+ Mode A & Xray Reality
    details: Three-tier dataplane (kernel DKMS → userspace amneziawg-go 3.1+ → Nezia Lite Docker Safe-Merge) with zero-downtime parallel upgrade from legacy AWG < 3.1.
  - icon: ⚡
    title: Single Static Binary (~20 MB RAM)
    details: Zero PostgreSQL, zero Node.js, zero Docker Compose required. Unprivileged Control Plane (User=nezia), split-pool SQLite WAL, AES-256-GCM secrets, and single-bundle Argon2id encrypted backup/restore.
  - icon: 🧭
    title: Zero-Terminal Nezia Helper
    details: Portable desktop companion for Windows, macOS, and Linux (no install, no UAC, RAM-only SSH) for 1-click install, Safe-Merge, OTA updates, and encrypted SSH panel tunnels.
  - icon: 🖥️
    title: Embedded Svelte 5 Progressive PWA
    details: Obsidian & Gold Dark/Light themes, RU/EN localization, live SSE telemetry, multi-node Host Strip, calendar-month traffic & Top-5 consumers (excluding infra/backbones), peer delegation, Multi-QR, and revocable /sub/<token> delivery.
  - icon: 🌐
    title: Native Amnis Router & L4 Relays
    details: Dedicated router peer profile (MTU=1340), /sub/<token>?format=json v2 with ETag/304, stateless nftables L4 Relays, Smart Entry ULM 2.0 scripts, failover, and AMNIS_S2S.
  - icon: 🔒
    title: Supply-Chain & Host Security Auditor
    details: Built-in D-47 host auditor, AWG < 3.1 DPI risk alerts, fail-closed SHA-256 OTA updates with rollback, Keyless Cosign signatures, SPDX SBOMs, and GitHub SLSA attestations.
---

## Quick Start

### 1-Command SSH Bootstrap (Debian 13 / Ubuntu 24.04)

```bash
curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh \
  | sudo bash
```

*(Already running AmneziaVPN in Docker? Pass `-s -- --lite` for zero-downtime **Safe-Merge**, or use the portable **[Nezia Helper](https://github.com/NeziaProject/nezia-helper/releases)** without touching a terminal.)*

<div style="display: grid; gap: 16px; margin: 20px 0;">
  <img src="/assets/web-desktop.png" alt="Nezia Web Admin Panel Overview" style="width: 100%; border-radius: 12px;" />
  <img src="/assets/web-server.png" alt="Nezia Fleet Telemetry and Security Audit" style="width: 100%; border-radius: 12px;" />
</div>

## Documentation Map (Diátaxis)

| Section | Start Here |
| :--- | :--- |
| **How-To Guides** | [Getting Started (EN)](/how-to/getting-started) · [Быстрый старт (RU)](/how-to/getting-started.ru) · [Deployment](/how-to/deployment) · [Development](/how-to/development) · [Security Hardening](/security-hardening) |
| **Explanation** | [Architecture](/explanation/architecture) · [VDS Onboarding Pipeline](/explanation/vds-onboarding-pipeline) · [Web Panel Design](/explanation/web-panel-design) · [Testing](/explanation/testing) · [Open-Core Strategy](/explanation/openness-strategy) |
| **Reference** | [Configuration & CLI](/reference/configuration) · [HTTP API](/reference/api) · [ADR Index](/adr/index) · [Roadmap](/roadmap) |
| **AI Agents** | [llms.txt](https://github.com/NeziaProject/nezia/blob/main/llms.txt) · [skills/nezia/SKILL.md](https://github.com/NeziaProject/nezia/blob/main/skills/nezia/SKILL.md) · [AGENTS.md](https://github.com/NeziaProject/nezia/blob/main/AGENTS.md) |
