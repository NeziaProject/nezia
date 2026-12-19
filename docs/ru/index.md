---
layout: home

hero:
  name: NEZIA
  text: Self-Hosted панель управления VPN и аудитор безопасности
  tagline: Единый Go-бинарник (~20 МБ RAM) для AmneziaWG 3.1+ Mode A и Xray Reality со встроенной Svelte 5 PWA панелью, SQLite WAL, портативным Nezia Helper и нативной интеграцией с роутерами Amnis.
  image:
    src: /logo-mark.svg
    alt: Nezia
  actions:
    - theme: brand
      text: Быстрый старт
      link: /how-to/getting-started.ru
    - theme: brand
      text: Скачать Nezia Helper
      link: https://github.com/NeziaProject/nezia-helper/releases
    - theme: alt
      text: Архитектура (EN)
      link: /explanation/architecture
    - theme: alt
      text: CLI и API (EN)
      link: /reference/configuration

features:
  - icon: 🛡️
    title: AmneziaWG 3.1+ Mode A и Xray Reality
    details: Трёхуровневый датаплейн (модуль ядра DKMS → userspace amneziawg-go 3.1+ → Nezia Lite Docker Safe-Merge) и безопасный параллельный переход со старого AWG < 3.1 без разрыва связи.
  - icon: ⚡
    title: Один статический бинарник (~20 МБ RAM)
    details: Без PostgreSQL, Node.js и Docker Compose. Непривилегированный Control Plane (User=nezia), SQLite WAL, шифрование секретов AES-256-GCM и промышленный зашифрованный бэкап/восстановление (Argon2id + AES-256-GCM).
  - icon: 🧭
    title: Nezia Helper без терминала
    details: Портативный помощник для Windows, macOS и Linux (без установки, без UAC, SSH только в RAM) — установка, Safe-Merge поверх AmneziaVPN, OTA-обновления и защищённый SSH-туннель к панели.
  - icon: 🖥️
    title: Встроенная Svelte 5 PWA панель
    details: Тёмная/светлая тема, RU/EN, live SSE-телеметрия, полоса хостов, помесячный трафик и Top-5 потребителей (без учёта бэкбонов/infra), делегирование конфигов, Multi-QR и отзываемые ссылки /sub/<token>.
  - icon: 🌐
    title: Роутеры Amnis и L4-релеи
    details: Роутерный профиль (MTU=1340), /sub/<token>?format=json v2 с ETag/304, stateless L4 nftables-релеи, Smart Entry со списками Amnis ULM 2.0, Auto-Failover и AMNIS_S2S.
  - icon: 🔒
    title: Аудитор безопасности и Supply-Chain
    details: Проверка хоста D-47, предупреждения по рискам AWG < 3.1, SHA-256 OTA-обновления с откатом, Keyless Cosign подписи, SPDX SBOM и GitHub SLSA аттестации.
---

## Быстрый старт

### Одной командой по SSH (Debian 13 / Ubuntu 24.04)

```bash
curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh \
  | sudo bash
```

*(Уже работает AmneziaVPN в Docker? Добавьте `-s -- --lite` для бережного **Safe-Merge**, или запустите портативный **[Nezia Helper](https://github.com/NeziaProject/nezia-helper/releases)** без терминала.)*

<div style="display: grid; gap: 16px; margin: 20px 0;">
  <img src="/assets/web-desktop.png" alt="Nezia — Обзор панели управления" style="width: 100%; border-radius: 12px;" />
  <img src="/assets/web-server.png" alt="Nezia — Телеметрия и аудит безопасности" style="width: 100%; border-radius: 12px;" />
</div>

## Карта документации

| Раздел | С чего начать |
| :--- | :--- |
| **Руководства (How-To)** | [Быстрый старт (RU)](/how-to/getting-started.ru) · [Getting Started (EN)](/how-to/getting-started) · [Развёртывание (EN)](/how-to/deployment) · [Разработка (EN)](/how-to/development) · [Закалка D-47 (EN)](/security-hardening) |
| **Объяснения (EN)** | [Архитектура Nezia](/explanation/architecture) · [Онбординг VDS](/explanation/vds-onboarding-pipeline) · [Веб-панель (PWA)](/explanation/web-panel-design) · [Тестирование](/explanation/testing) · [Open-Core модель](/explanation/openness-strategy) |
| **Справочник (EN)** | [Конфигурация и CLI](/reference/configuration) · [HTTP API](/reference/api) · [Индекс ADR](/adr/index) · [Дорожная карта](/roadmap) |
| **AI-агенты** | [llms.txt](https://github.com/NeziaProject/nezia/blob/main/llms.txt) · [skills/nezia/SKILL.md](https://github.com/NeziaProject/nezia/blob/main/skills/nezia/SKILL.md) · [AGENTS.md](https://github.com/NeziaProject/nezia/blob/main/AGENTS.md) |
