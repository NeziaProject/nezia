<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/banner-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="assets/banner-light.svg">
  <img alt="Nezia — Self-Hosted панель управления VPN и аудитор безопасности" src="assets/banner-dark.svg" width="100%">
</picture>

<p>
  <a href="README.md">English</a> · <strong>Русский</strong>
</p>

<p>
  <a href="https://github.com/NeziaProject/nezia/releases"><img src="https://img.shields.io/github/v/release/NeziaProject/nezia?include_prereleases&style=flat-square&color=d99b00&label=release" alt="Релиз"></a>
  <a href="https://github.com/NeziaProject/nezia/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/NeziaProject/nezia/ci.yml?style=flat-square&color=10b981&label=ci" alt="Статус CI"></a>
  <a href="go.mod"><img src="https://img.shields.io/badge/Go-1.27%20%7C%20CGO__ENABLED%3D0-18181c?style=flat-square&logo=go&logoColor=f5b400" alt="Go 1.27"></a>
  <a href="web/package.json"><img src="https://img.shields.io/badge/WebUI-Svelte%205%20PWA-18181c?style=flat-square&logo=svelte&logoColor=f5b400" alt="Svelte 5 PWA"></a>
  <a href="docs/explanation/architecture.md"><img src="https://img.shields.io/badge/storage-SQLite%20WAL-18181c?style=flat-square&logo=sqlite&logoColor=10b981" alt="SQLite WAL"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0--only-c2410c?style=flat-square" alt="Лицензия AGPL-3.0-only"></a>
</p>

<p>
  <a href="#быстрый-старт">Быстрый старт</a> ·
  <a href="#превью-интерфейса">Интерфейс</a> ·
  <a href="#ключевые-возможности">Возможности</a> ·
  <a href="#рекомендуемые-vpn-клиенты">Клиенты</a> ·
  <a href="https://neziaproject.github.io/nezia/ru/">Документация</a> ·
  <a href="llms.txt">Для AI-агентов (<code>llms.txt</code>)</a>
</p>

</div>

---

**Nezia** — единый статический Go-бинарник для self-hosted управления VPN-серверами **AmneziaWG 3.1+ Mode A** (и опционально **Xray VLESS Reality**) с принципом Zero-Exposure, встроенной Svelte 5 PWA админ-панелью, SQLite (WAL), pull-only агентами узлов и нативной интеграцией с роутерами **[Amnis](https://github.com/AmnisProject/amnis)**.

---

## Быстрый старт

### Вариант A: Без терминала — через **Nezia Helper** (Windows / macOS / Linux)

Скачайте портативный **[Nezia Helper](https://github.com/NeziaProject/nezia-helper/releases)** (без установки, без прав администратора/UAC, без VPN-драйверов, пароль/ключ SSH живут только в RAM и стираются при закрытии):

- **Чистый VDS:** сам установит Nezia и откроет временный защищённый туннель прямо в `/setup`.
- **Уже стоит AmneziaVPN / AWG:** сам определит контейнеры, включит **Nezia Lite (`Safe-Merge`)** и поможет без обрыва перейти со старого AWG `< 3.1` на **AWG 3.1+ Mode A**.
- **Nezia уже стоит:** в один клик откроет **SSH-туннель к панели** или запустит проверенное **обновление (`nezia update`)**.

### Вариант B: Интерактивный установщик одной командой по SSH (Debian 11–13 / Ubuntu 22.04–24.04, `amd64` / `arm64`)

Работает даже на минимальном образе Debian без `curl` и `sudo`:

```bash
wget -qO- https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh | bash
```

*(Если вы не под `root` или предпочитаете `curl`: `curl -fsSL https://raw.githubusercontent.com/NeziaProject/nezia/main/deploy/bootstrap/install.sh | sudo bash`.)*

Двуязычный **RU/EN** интерактивный мастер сам проверяет сервер (ОС, наличие заголовков ядра, Docker-контейнеры Amnezia, хостовые конфиги AWG) и пошагово помогает выбрать роль (`Standalone`, `Exit`, `Entry`, `Relay` или `Только агент`), движок (`Userspace amneziawg-go` без перезагрузки, `Kernel DKMS`, `Nezia Lite Docker` или `Host Safe-Merge`), уникальные рандомизированные параметры AWG 3.1+ Mode A (`ContentPaddingAddition`, `I1`–`I5`, `MTU 1340`, нативный `nftables` + MSS clamping), согласованную с портом CPS-мимикрию (`UDP 443` + RFC 9000 QUIC 1200–1248 Б или случайный порт `30000–60000` + DTLS 1.2) — и сразу выводит QR-коды в терминал для входа без `ssh -L`.

Флаги для неинтерактивной/скриптовой установки (передаются после `bash -s --`):
- `--lite` / `--safe-merge` — **Nezia Lite (`Safe-Merge`):** бережное подключение к уже работающему Docker-контейнеру `amnezia-awg*`/`amnezia-xray` или хостовому AWG без простоя, правила `D-47 docker-safe`, и чистое удаление `sudo nezia uninstall --keep-vpn`.
- `--engine userspace|kernel|docker --setup-awg --harden --non-interactive` — автоматическая установка (поддерживает `--ssh-port 5559`, `--stealth-acl <cidr>`, `--upgrade-kernel` и `--no-default-peer` для подготовки хоста под восстановление бэкапа).
- **Удалённый тонкий CLI и встроенный MCP (`v1.12`):** `nezia login https://10.8.1.1 -token <tok>`, 6-стадийная диагностика `nezia doctor --fleet --json`, одношаговая связка `nezia fleet link`, декларативные сценарии `nezia plan` / `nezia apply`, экспорт `nezia peer export --qr` и встроенный `nezia mcp` (read-only по умолчанию).
- `--agent-only --cp-url https://<cp>:8443 --token <tok>` — подключить дополнительный сервер к уже существующей панели Nezia.
- `--domain vpn.example.com` — автоматический HTTPS через Let's Encrypt (по умолчанию включён Zero-Exposure доступ по VPN).
- `--port 443` — задать `UDP 443` (автоматически включает QUIC CPS `I1` 1200–1248 Б) или любой порт `1024–65535` (по умолчанию `0` выбирает случайный порт в `30000–60000` в паре с DTLS 1.2).

### Выберите ваш сценарий

- **Чистый VDS за 60 секунд:** [Быстрый старт → Сценарий 1](docs/how-to/getting-started.ru.md)
- **Поверх существующей AmneziaVPN / переход со старого AWG `< 3.1`:** [Быстрый старт → Сценарий 2](docs/how-to/getting-started.ru.md)
- **Второй сервер, L4-релей или Точка входа (Smart Entry):** [Быстрый старт → Сценарий 3](docs/how-to/getting-started.ru.md)
- **Домашний роутер `Amnis` (Keenetic / OpenWrt):** [Быстрый старт → Сценарий 4](docs/how-to/getting-started.ru.md)
- **Бесплатный домен и авто-HTTPS (`deSEC` / `DuckDNS` + Let's Encrypt, режим «снаружи только `/sub/*`»):** [Быстрый старт → Сценарий 5](docs/how-to/getting-started.ru.md)
- **Работа через AI-агентов (Antigravity / Claude Code / Cursor / Codex):** укажите агенту [`llms.txt`](llms.txt) и [`skills/nezia/SKILL.md`](skills/nezia/SKILL.md).

---

## Превью интерфейса

![Nezia Web Admin Panel — Обзор](docs/assets/web-desktop.png)

![Nezia Web Admin Panel — Телеметрия и аудит безопасности](docs/assets/web-server.png)

<table>
  <tr>
    <td align="center" width="50%">
      <img src="docs/assets/web-mobile.png" alt="Nezia Mobile-First PWA" width="320" /><br />
      <sub><b>Mobile-First PWA</b> (адаптация под iOS/Android и нижняя навигация)</sub>
    </td>
    <td align="center" width="50%">
      <img src="docs/assets/sub-delivery.png" alt="Страница выдачи /sub" width="420" /><br />
      <sub><b>Отзываемая выдача <code>/sub/&lt;token&gt;</code></b> (переключатель маршрута, <code>.conf</code>, <code>vpn://</code>, Amnis CLI)</sub>
    </td>
  </tr>
</table>

---

## Реальное потребление в продакшене

Замерено на Debian 13 (1 vCPU / 1 GB RAM), управляющем флотом из 3 узлов (`entry` + `exit` + `standalone`) со включённой WebUI, SQLite WAL и встроенным Telegram-ботом:

| Метрика | Значение |
| :--- | :--- |
| **Память Control Plane (`nezia.service`)** | **~19–25 MiB RSS** (без PostgreSQL, Docker и Node.js) |
| **Размер бинарника (`nezia`)** | **~15 MB** (`CGO_ENABLED=0`, встроенный Svelte 5 PWA) |
| **Права (`nezia serve`)** | Непривилегированный пользователь `nezia` (`0 CAP_NET_ADMIN`, `0 docker.sock`) |
| **Уровни датаплейна** | `kernel` (модуль ядра DKMS) → `userspace` (`amneziawg-go` 3.1+) → `docker` (`Nezia Lite`) |

---

## Ключевые возможности

- **Жёсткое разделение привилегий и Zero-SSH устойчивость флота:** `nezia serve` работает без прав root и никогда не получает приватные ключи VPN-сервера; `nezia agent` / `nezia-agent` забирает целевое состояние по Unix-сокету или TLS 1.3 mTLS (`/agent/v1`). Декларативный Fleet mTLS (`:8443`), периметровые **Stealth Source-IP ACL** по интерфейсам (`PortACLs`), `nezia promote-cp` и fail-closed Zero-SSH перепривязка агентов (`rebind-cp`) позволяют переносить и защищать флот без ручного SSH.
- **Декларативный Mode B Smart Entry и Zero-Trust Multi-Exit Failover (паритет Amnis ULM 2.0):** встроенный в `nezia-agent` **нативный Go DNS Engine** (`:5353` DoH/DoT с `SO_MARK=0x10`, LRU/TTL + serve-stale кэшем, синхронной инъекцией `@vpn_dst` без конфликта с `systemd-resolved` и неразрушающей `table inet brain`), 17 каталожных списков Amnis ULM, live-превью внешних URL, проверка доменов и 1-клик **Multi-Exit `table 100` Failover** с локальной генерацией ключей на Entry, автообновлением Stealth ACL на Exit и `blackhole` kill-switch.
- **Трёхуровневый датаплейн и `Nezia Lite` (`Safe-Merge`):** автоматический выбор нативного модуля ядра `amneziawg`, fallback на статический `amneziawg-go` 3.1+ для OpenVZ/LXC, либо безопасное управление существующими контейнерами Amnezia (`amnezia-awg`, `amnezia-awg2`, `amnezia-xray`) без простоя.
- **Безопасный переход со старого AWG `< 3.1`:** любой AWG `1.0` / `1.5` / `2.0` сразу подсвечивается как критический риск блокировки IP/VDS, а встроенный 2-шаговый мастер поднимает параллельный **AWG 3.1+ Mode A** без разрыва связи у текущих клиентов.
- **Встроенная Web-панель (Svelte 5 PWA):** тёмная/светлая/авто тема, RU/EN, live-обновления по SSE, интерактивная полоса хостов (Host Strip), календарный помесячный трафик и Top-5 потребителей (с автоматическим исключением бэкбонов/`infra`-пиров), полноценный безопасный CRUD (`UserDrawer`, `PeerDrawer` со сроками и `+30d`, `EditNodeModal`, 2-шаговые подтверждения удаления), система **приглашений (Invites)** для Telegram и `/invite/<code>`, подключение узлов «под ключ» в 1 клик, Zero-SSH усиление OpenSSH и развёртывание AWG 3.1+, мульти-интерфейсы (`managed`/`safe_merge`/`readonly`), декларативный Roam / Home LAN Mesh (`table inet nezia_mesh`), делегирование конфигов и 2-частный Multi-QR.
- **Промышленный шифрованный бэкап и восстановление (Локально, Telegram и S3):** единый бандл Control Plane (`VACUUM INTO` SQLite + `master.key` + `pki/*` + SHA-256 манифест) с опциональным шифрованием **Argon2id + AES-256-GCM** (`.nezia-backup.enc`), снимками `pre-restore`, плановой отправкой в Telegram и автономными **S3-совместимыми off-site бэкапами** (AWS S3, Cloudflare R2, MinIO, Backblaze B2, Yandex Object Storage) с ротацией.
- **Аудитор безопасности, Watchdog и Day-2 транзит:** проверка хоста и протокола (DKMS, BBR, SSH-ключи, Fail2Ban, Swap, аудит AWG 3.1+ Mode A), 30-секундный Watchdog доступности флота с edge-triggered алертами в Telegram, stateless L4 `nftables` релеи и скрипты Smart Entry с SHA-256 синхронизацией списков **Amnis ULM 2.0**.
- **Нативная интеграция с роутерами `Amnis`:** роутерный профиль (`MTU=1340`, `Keepalive=25`), `/sub/<token>?format=json` v2 с `ETag`/`304`, `failover_endpoints`, подсети `AMNIS_S2S` и готовые команды `amnis` CLI.
- **OTA-обновления в 1 клик и эволюция протокола:** вкладка *Настройки → Обновления и протокол* обновляет и **Control Plane** (через локального привилегированного агента), и **агенты флота** в 1 клик с SHA-256 проверкой и автооткатом (плюс `sudo nezia update` в CLI), а также адаптирует будущие параметры AmneziaWG (`ExtraParams`).
- **Встроенный Telegram-бот 2.1 (опционально):** работает в том же процессе без лишних контейнеров, включается на лету, шифрует токен `AES-256-GCM`; постоянная ролевая `ReplyKeyboard`-клавиатура с явным переключением **Режим клиента ↔ В админку** и in-place карточки со стилями Bot API 9.4, активация приглашений `/start inv_<code>` в 1 клик, 1-тап копирование инвайтов, `/sub` и `amnis` CLI, бережный просмотр `/sub` без авто-ротации, выбор L4 Relay для `.conf`, PNG QR-коды, `/weblogin` OTP и полный админ-паритет (дашборд, серверы, фильтры/мастер/переименование/роль/передача пиров, клиенты и лимиты, управление инвайтами, **1-Click Control Plane OTA**, **загрузка бэкапа в S3**, плановые шифрованные бэкапы, заявки, тикеты и алерты `invite.redeemed` / `backup.s3_failed`).

---

## Рекомендуемые VPN-клиенты

Nezia не навязывает собственный клиент — система выдаёт стандартные конфиги **AmneziaWG 3.1+ Mode A** и **Xray Reality** для проверенных приложений:

1. **#1 DefaultVPN** *(Рекомендуется для iOS / РФ)* — полная поддержка `vpn://`, AWG 3.1+ и L4-релеев для iPhone и iPad; доступен в российском App Store ([App Store](https://apps.apple.com/app/defaultvpn/id6744725017)).
2. **#2 AmneziaVPN** — универсальный клиент с `vpn://` и 2-частным Multi-QR для Android ([Google Play](https://play.google.com/store/apps/details?id=org.amnezia.vpn)), Windows/macOS/Linux/APK ([официальное зеркало](https://storage.googleapis.com/amnezia/amnezia.org?m-path=/ru/downloads)) и зарубежного iOS ([App Store](https://apps.apple.com/app/amneziavpn/id1600529900)).
3. **#3 AmneziaWG** — лёгкий нативный клиент ([App Store](https://apps.apple.com/app/amneziawg/id6478942365) · [Google Play](https://play.google.com/store/apps/details?id=org.amnezia.awg)) *(**понимает только файлы `.conf`** — не поддерживает `vpn://` и Multi-QR)*.
4. **#4 [Роутер Amnis](https://github.com/AmnisProject/amnis)** — выборочная маршрутизация и автосинхронизация `/sub` на роутерах Keenetic и OpenWrt.

---

## Проверка подлинности релизов (Supply-Chain)

```bash
# 1. Проверка контрольных сумм SHA-256
sha256sum -c checksums.txt --ignore-missing

# 2. Проверка подписи Keyless Sigstore Cosign (OIDC)
cosign verify-blob \
  --bundle checksums.txt.bundle \
  --certificate-identity-regexp "^https://github.com/NeziaProject/nezia/.github/workflows/release.yml@refs/tags/v[0-9]+\." \
  --certificate-oidc-issuer "https://token.actions.githubusercontent.com" \
  checksums.txt

# 3. Проверка SLSA Build Provenance через GitHub CLI
gh attestation verify nezia_*.tar.gz --repo NeziaProject/nezia
```

## Лицензия

Распространяется под **GNU AGPL-3.0-only** ([LICENSE](LICENSE)). Опциональные коммерческие/биллинговые расширения вынесены строго вне процесса ([ADR-0002](docs/adr/0002-core-license-and-plugin-boundary.md)).
