import type { Lang, RouteName } from './types';

export type HelpCategory = 'overview' | 'nodes' | 'routing' | 'security' | 'peers' | 'settings';

export type HelpTopicId =
  | 'kpi_online'
  | 'kpi_traffic'
  | 'infra_peers'
  | 'stale_config'
  | 'sse_live'
  | 'node_roles'
  | 'awg_engine'
  | 'awg_port_cps'
  | 'cps_sni'
  | 'manage_mode'
  | 'network_role'
  | 'stealth_acl'
  | 'roam_mesh'
  | 'mss_clamping'
  | 'routed_cidrs'
  | 'uplinks_zerotrust'
  | 'uplinks_killswitch'
  | 'uplinks_adopt'
  | 'smart_entry_mode'
  | 'smart_entry_dns'
  | 'smart_entry_dot_aaaa'
  | 'smart_entry_probe'
  | 'd47_hardening'
  | 'zero_ssh_harden'
  | 'fleet_mtls'
  | 'rebind_cp'
  | 'zero_exposure_domain'
  | 'peer_device_types'
  | 'peer_split_roam'
  | 'sub_delivery'
  | 'backup_encryption'
  | 's3_backup'
  | 'ota_updates'
  | 'fleet_doctor'
  | 'fleet_link'
  | 'scenario_blueprints';

export interface BiText {
  ru: string;
  en: string;
}

export interface HelpTopic {
  id: HelpTopicId;
  category: HelpCategory;
  routes: RouteName[];
  title: BiText;
  summary: BiText;
  details: BiText;
  tip?: BiText;
  keywords?: string[];
}

export const HELP_CATEGORIES: Array<{ id: HelpCategory | 'all'; label: BiText }> = [
  { id: 'all', label: { ru: 'Все', en: 'All' } },
  { id: 'overview', label: { ru: 'Обзор', en: 'Overview' } },
  { id: 'nodes', label: { ru: 'Серверы', en: 'Nodes' } },
  { id: 'routing', label: { ru: 'Маршруты и DPI', en: 'Routing & DPI' } },
  { id: 'security', label: { ru: 'Безопасность', en: 'Security' } },
  { id: 'peers', label: { ru: 'Устройства', en: 'Peers' } },
  { id: 'settings', label: { ru: 'Настройки', en: 'Settings' } },
];

export const HELP_TOPICS: readonly HelpTopic[] = [
  {
    id: 'kpi_online',
    category: 'overview',
    routes: ['dashboard'],
    title: { ru: 'Устройства онлайн (< 3 мин)', en: 'Online Peers (< 3m)' },
    summary: {
      ru: 'Считает клиентские пиры, у которых успешный WireGuard/AWG handshake был меньше 3 минут назад.',
      en: 'Counts client peers whose last successful WireGuard/AWG handshake occurred within the past 3 minutes.',
    },
    details: {
      ru: 'WireGuard и AmneziaWG не держат постоянную TCP-сессию, поэтому «онлайн» определяется по свежести криптографического рукопожатия (handshake). Технические пиры с типом Infra (магистрали между нодами) в этот клиентский счётчик не попадают.',
      en: 'WireGuard/AmneziaWG are stateless UDP protocols, so online presence is derived from recent cryptographic handshakes. Infrastructure backbone peers (type Infra) are excluded from client counts.',
    },
    tip: {
      ru: 'Если на устройстве растут только исходящие байты (TX > 0, RX = 0), проверьте порт UDP, Stealth ACL или параметры CPS I1.',
      en: 'If a client shows TX > 0 with RX = 0, check the UDP port, Stealth ACL rules, or CPS I1 parameters.',
    },
    keywords: ['handshake', 'online', 'kpi', 'tx', 'rx'],
  },
  {
    id: 'kpi_traffic',
    category: 'overview',
    routes: ['dashboard'],
    title: { ru: 'Трафик за месяц vs Всё время', en: 'Monthly vs All-Time Traffic' },
    summary: {
      ru: 'Показывает суммарный трафик клиентов с 1-го числа текущего календарного месяца; при наведении на строку пира виден общий итог.',
      en: 'Displays cumulative client traffic since the 1st of the current calendar month; hover a peer row for all-time totals.',
    },
    details: {
      ru: 'Агенты регулярно присылают монотонные счётчики интерфейса, а Control Plane аккуратно учитывает перезагрузки серверов и строит суточные снапшоты. Инфраструктурные пиры (Infra) исключены, чтобы не задваивать клиентский трафик в каскадных схемах.',
      en: 'Agents stream monotonic interface counters while the Control Plane handles reboots cleanly and stores daily snapshots. Infra backbone peers are excluded to avoid double-counting cascaded traffic.',
    },
    keywords: ['traffic', 'month', 'snapshots', 'bytes'],
  },
  {
    id: 'infra_peers',
    category: 'overview',
    routes: ['dashboard', 'nodes'],
    title: { ru: 'Инфраструктурные пиры (Infra)', en: 'Infrastructure Peers (Infra)' },
    summary: {
      ru: 'Служебные туннели между вашими серверами (например, Entry → Exit). Не входят в клиентские графики и счётчики трафика.',
      en: 'Server-to-server backbone tunnels (e.g. Entry → Exit). Excluded from user traffic totals and client KPIs.',
    },
    details: {
      ru: 'При подключении Multi-Exit или роутерной магистрали Nezia автоматически помечает пир типом Infra. Его всегда можно увидеть через фильтр «Infra» на Дашборде или сменить классификацию в карточке пира.',
      en: 'When linking a Multi-Exit uplink or backbone tunnel, Nezia classifies the peer as Infra automatically. Use the Infra filter pill on Overview to inspect backbone peers anytime.',
    },
    keywords: ['infra', 'backbone', 'entry', 'exit'],
  },
  {
    id: 'stale_config',
    category: 'overview',
    routes: ['dashboard', 'users'],
    title: { ru: 'Устаревший конфиг (Stale)', en: 'Stale Client Config' },
    summary: {
      ru: 'На сервере изменились параметры обфускации AWG 3.1+ или порт — клиенту нужно обновить конфиг или ссылку /sub.',
      en: 'Server AWG 3.1+ obfuscation parameters or listen port changed — the client should re-import its config or refresh /sub.',
    },
    details: {
      ru: 'После смены I1/Jc/S1–S4 или переноса пира старый .conf перестаёт совпадать с сервером. Если клиент подключён через Amnis или открывает постоянную ссылку /sub/<token>, ему достаточно перетянуть свежий профиль без пересоздания ключей.',
      en: 'After rotating I1/Jc/S1–S4 or transferring a peer, older .conf files drift from the server. Clients using Amnis or the revocable /sub/<token> link can fetch the updated profile immediately without rotating keys.',
    },
    keywords: ['stale', 'outdated', 'sub', 'update'],
  },
  {
    id: 'sse_live',
    category: 'overview',
    routes: ['dashboard', 'nodes', 'inbox', 'users', 'settings'],
    title: { ru: 'Live SSE телеметрия', en: 'Live SSE Telemetry' },
    summary: {
      ru: 'Поток событий в реальном времени (Server-Sent Events): обновления нод, статусы синхронизации и новые заявки приходят без перезагрузки страницы.',
      en: 'Real-time Server-Sent Events stream: node reports, reconcile status, and inbox updates appear live without refreshing.',
    },
    details: {
      ru: 'Если индикатор временно стал жёлтым («Переподключение»), браузер автоматически восстановит поток через несколько секунд — например, после 1-Click обновления Control Plane.',
      en: 'If the indicator briefly turns amber (Reconnecting), the browser reconnects automatically within seconds — for instance right after a 1-Click Control Plane OTA restart.',
    },
    keywords: ['sse', 'live', 'events', 'reconnect'],
  },
  {
    id: 'node_roles',
    category: 'nodes',
    routes: ['nodes', 'dashboard'],
    title: { ru: 'Роли серверов (Standalone / Entry / Exit / Relay)', en: 'Node Roles (Standalone / Entry / Exit / Relay)' },
    summary: {
      ru: 'Роль определяет интерфейс управления и маршрутизацию: автономный VPN, умный вход (Smart Entry), зарубежный выход (Exit) или прозрачный L4 Relay.',
      en: 'Defines how a server participates in your topology: standalone VPN, Smart Entry split-router, foreign Exit, or transparent L4 Relay.',
    },
    details: {
      ru: 'Standalone — клиенты подключаются напрямую и выходят в интернет. Smart Entry (обычно RU VDS) — принимает клиентов, пускает локальные сайты напрямую, а зарубежные по зашифрованной магистрали на Exit. Exit — зарубежный сервер выхода. L4 Relay — прозрачный проброс UDP/TCP без расшифровки трафика.',
      en: 'Standalone serves clients directly. Smart Entry (typically domestic VDS) accepts clients, routes local sites direct, and tunnels foreign traffic to Exit. Exit terminates the backbone abroad. L4 Relay forwards encrypted UDP/TCP packets via nftables with zero decryption.',
    },
    tip: {
      ru: 'Вкладка «Smart Entry» и карточка Multi-Exit аплинков автоматически открываются для серверов с ролью Smart Entry.',
      en: 'The Smart Entry tab and Multi-Exit uplinks panel appear automatically on nodes with the Smart Entry role.',
    },
    keywords: ['role', 'standalone', 'entry', 'exit', 'relay', 'cascade'],
  },
  {
    id: 'awg_engine',
    category: 'nodes',
    routes: ['nodes'],
    title: { ru: 'Движок AmneziaWG: Kernel vs Userspace vs Lite', en: 'AmneziaWG Engine: Kernel vs Userspace vs Lite' },
    summary: {
      ru: 'Kernel (DKMS) — максимальная скорость на обычных KVM VDS; Userspace (amneziawg-go) — работает без заголовков ядра и без ребута; Lite — Docker Safe-Merge.',
      en: 'Kernel (DKMS) delivers peak speed on KVM VDS; Userspace (amneziawg-go) works without kernel headers or reboot; Lite wraps existing Docker.',
    },
    details: {
      ru: 'Если у провайдера устаревшее ядро и в репозитории нет linux-headers для текущей версии, Nezia сразу предупредит и предложит либо мгновенный Userspace (статический бинарник amneziawg-go без компиляции), либо обновление ядра с одной перезагрузкой для Kernel DKMS.',
      en: 'When a provider image lacks matching linux-headers, Nezia detects it upfront and lets you choose instant Userspace (prebuilt static amneziawg-go, zero reboot) or a confirmed kernel upgrade + reboot for DKMS.',
    },
    tip: {
      ru: 'Для гигабитных узлов и роутеров на свежем Debian 13 выбирайте Kernel; если нельзя перезагружать сервер — Userspace.',
      en: 'Pick Kernel on fresh Debian 13 KVM hosts for top throughput; pick Userspace when a reboot is undesirable or headers are missing.',
    },
    keywords: ['kernel', 'dkms', 'userspace', 'amneziawg-go', 'docker', 'lite'],
  },
  {
    id: 'awg_port_cps',
    category: 'nodes',
    routes: ['nodes'],
    title: { ru: 'Порт UDP и маскировка CPS I1 (QUIC / DTLS)', en: 'UDP Port & CPS I1 Mimicry (QUIC / DTLS)' },
    summary: {
      ru: 'I1 — первый пакет рукопожатия, имитирующий легитимный протокол. На UDP 443 используйте QUIC v1 (1200+ Б), на случайных портах 30000–60000 — DTLS 1.2.',
      en: 'I1 is the opening obfuscation packet mimicking a legitimate protocol. Use QUIC v1 (1200+ B) on UDP 443, and DTLS 1.2 on random 30000–60000 ports.',
    },
    details: {
      ru: 'Nezia генерирует RFC-валидные пакеты полностью офлайн: QUIC v1 Initial соответствует RFC 9000 §14.1 (1200–1248 Б, ALPN h3), а DTLS 1.2 ClientHello всегда ≥ 104 Б статического payload и помещается в один QR-код. Несоответствие порта (например, QUIC на порту 51234) — заметная аномалия для DPI.',
      en: 'Nezia generates RFC-compliant packets offline: QUIC v1 Initial follows RFC 9000 §14.1 (1200–1248 B, ALPN h3), while DTLS 1.2 ClientHello stays ≥ 104 B and fits a single QR code. Mismatched ports (e.g. QUIC on port 51234) stand out to DPI.',
    },
    tip: {
      ru: 'Оставьте поле I1 пустым — Nezia сама подберёт правильный пресет (QUIC для :443, DTLS для высокого порта) и случайный глобальный SNI.',
      en: 'Leave I1 blank to let Nezia auto-pick the matching preset (QUIC for :443, DTLS for random high ports) with a neutral global SNI.',
    },
    keywords: ['cps', 'i1', 'quic', 'dtls', 'stun', 'dpi', '443', 'udp'],
  },
  {
    id: 'cps_sni',
    category: 'nodes',
    routes: ['nodes'],
    title: { ru: 'Выбор SNI для CPS I1', en: 'Choosing SNI for CPS I1' },
    summary: {
      ru: 'Используйте нейтральные глобальные HTTP/3 домены (cloudflare.com, www.apple.com, www.microsoft.com). Не указывайте .ru домены на зарубежных серверах.',
      en: 'Use neutral global HTTP/3 hostnames (cloudflare.com, www.apple.com, www.microsoft.com). Avoid domestic .ru SNI on foreign VDS nodes.',
    },
    details: {
      ru: 'Если зарубежный IP внезапно отвечает на SNI вроде ya.ru или vk.com, это легко распознаётся эвристиками DPI. Случайный выбор из нейтрального пула снижает риск единого отпечатка на всём флоте.',
      en: 'A foreign VDS advertising domestic SNIs like ya.ru or vk.com is a classic DPI anomaly. Randomizing from a neutral global pool prevents identical fingerprints across nodes.',
    },
    keywords: ['sni', 'http3', 'dpi', 'cloudflare', 'ru'],
  },
  {
    id: 'manage_mode',
    category: 'nodes',
    routes: ['nodes'],
    title: { ru: 'Режим управления интерфейсом (Managed / Safe-Merge / Readonly)', en: 'Interface Mode (Managed / Safe-Merge / Readonly)' },
    summary: {
      ru: 'Managed — полный контроль Nezia; Safe-Merge — добавляет новых пиров, не удаляя существующих; Readonly — только мониторинг и статистика.',
      en: 'Managed gives Nezia full control; Safe-Merge adds peers without deleting external ones; Readonly monitors telemetry without editing configs.',
    },
    details: {
      ru: 'Режим Safe-Merge идеален при миграции с AmneziaVPN или ручных конфигов: чужие [Peer]-блоки аккуратно подхватываются в панель и не удаляются. Readonly защищает ручные инфраструктурные интерфейсы от любых правок агентом.',
      en: 'Safe-Merge is ideal when adopting existing AmneziaVPN or hand-crafted configs: unknown [Peer] blocks are preserved and imported rather than pruned. Readonly keeps manually maintained interfaces untouched.',
    },
    keywords: ['managed', 'safe_merge', 'readonly', 'adopt', 'interface'],
  },
  {
    id: 'network_role',
    category: 'nodes',
    routes: ['nodes'],
    title: { ru: 'Назначение сети (VPN / Home / Roam / Infra)', en: 'Network Role (VPN / Home / Roam / Infra)' },
    summary: {
      ru: 'Определяет профиль трафика и уровень изоляции интерфейса: клиентский VPN, домашний шлюз, роуминг-доступ к LAN или закрытая межсерверная магистраль (Infra).',
      en: 'Defines traffic profile and firewall isolation: client VPN, home gateway, roaming LAN access, or isolated inter-node backbone (Infra).',
    },
    details: {
      ru: 'Интерфейсы с ролью Infra автоматически изолируются от входного доступа к WebUI и SSH этого сервера (в table inet nezia_input), чтобы транзитные или входные ноды не могли обратиться к панели управления.',
      en: 'Interfaces marked Infra are automatically excluded from host input access (WebUI/SSH) in table inet nezia_input, preventing transit or entry nodes from reaching the Control Plane management ports.',
    },
    tip: {
      ru: 'Для бэкбон-туннеля между Entry и Exit всегда ставьте роль Infra + Stealth Source-IP ACL.',
      en: 'Always combine the Infra role with a Stealth Source-IP ACL on Entry ↔ Exit backbone interfaces.',
    },
    keywords: ['network_role', 'vpn', 'home', 'roam', 'infra', 'isolation'],
  },
  {
    id: 'stealth_acl',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Stealth Source-IP ACL (Скрытие порта)', en: 'Stealth Source-IP ACL (Port Cloaking)' },
    summary: {
      ru: 'Ограничивает UDP/TCP-порт интерфейса в nftables строго по белому списку IP/CIDR — для остальных сканеров порт полностью невидим (silent drop).',
      en: 'Restricts an interface UDP/TCP port in nftables to an explicit source IP/CIDR allowlist — unauthorized scanners see a silent drop.',
    },
    details: {
      ru: 'При задании хотя бы одного CIDR порт убирается из публичного набора в table inet nezia_input и принимает пакеты только от перечисленных адресов. Активный SSH-порт защищён анти-локаутом и никогда не блокируется этим правилом.',
      en: 'Once at least one source CIDR is configured, the port is removed from public allow sets in table inet nezia_input and admitted strictly from those IPs. Active SSH ports have built-in anti-lockout protection.',
    },
    tip: {
      ru: 'Используйте чипы быстрого выбора нод флота или свой статический домашний IP/32. При «1-Click Link Exit» IP входной ноды добавляется автоматически.',
      en: 'Use the fleet quick-pick chips or your static home IP/32. 1-Click Link Exit automatically appends the Entry node IP to the Exit ACL.',
    },
    keywords: ['acl', 'stealth', 'nftables', 'ip', 'cidr', 'scanner', 'silent drop'],
  },
  {
    id: 'roam_mesh',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Roam & Home LAN Mesh (table inet nezia_mesh)', en: 'Roam & Home LAN Mesh (table inet nezia_mesh)' },
    summary: {
      ru: 'Декларативные правила маршрутизации между вашими VPN-сетями: P2P внутри одной сети и мосты (Bridge) из удалённой сети (awg-roam) в домашнюю LAN за роутером.',
      en: 'Declarative forwarding between your VPN networks: intra-network P2P and bridges from roaming clients (awg-roam) into a home LAN behind a router.',
    },
    details: {
      ru: 'Межтуннельный трафик по умолчанию заблокирован политикой forward policy drop. Мост в nezia_mesh точечно открывает направление (например, awg-roam → awg0 только на 192.168.1.0/24) и автоматически разрешает обратные пакеты (established,related).',
      en: 'Inter-tunnel forwarding is denied by default via forward policy drop. A nezia_mesh bridge explicitly permits only the specified path (e.g. awg-roam → awg0 for 192.168.1.0/24) plus stateful return traffic.',
    },
    tip: {
      ru: 'Не забудьте указать подсеть домашнего роутера в поле Routed CIDRs у пира-роутера — агент автоматически синхронизирует маршрут в ядре Linux.',
      en: 'Make sure the router peer has its LAN subnet listed in Routed CIDRs — the agent automatically syncs the Linux kernel route on hot-reload.',
    },
    keywords: ['mesh', 'roam', 'bridge', 'p2p', 'lan', 'home', 'forward'],
  },
  {
    id: 'mss_clamping',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'TCP MSS Clamping', en: 'TCP MSS Clamping' },
    summary: {
      ru: 'Автоматически подгоняет размер TCP-сегментов под MTU туннеля (1340), устраняя «зависающие» HTTPS-сайты и медленную загрузку медиа.',
      en: 'Automatically clamps TCP SYN MSS to the tunnel path MTU (1340), preventing stalled HTTPS pages and broken large transfers.',
    },
    details: {
      ru: 'Когда пакеты идут через вложенные туннели (например, клиент → awg-roam → awg0 → домашняя сеть или Entry → Exit), Path MTU Discovery часто ломается из-за фильтрации ICMP. MSS Clamping в mangle_forward решает проблему на уровне ядра.',
      en: 'In cascaded or bridged tunnels (e.g. roaming client → home LAN or Entry → Exit), Path MTU Discovery often breaks when ICMP is filtered. MSS Clamping fixes this cleanly in the kernel mangle hook.',
    },
    keywords: ['mss', 'mtu', '1340', 'clamping', 'stalled', 'fragmentation'],
  },
  {
    id: 'routed_cidrs',
    category: 'routing',
    routes: ['nodes', 'dashboard', 'users'],
    title: { ru: 'Routed CIDRs (Site-to-Site подсети за роутером)', en: 'Routed CIDRs (Site-to-Site Router Subnets)' },
    summary: {
      ru: 'Локальные подсети за роутером (например, 192.168.1.0/24), которые должны быть доступны со стороны сервера или через Roam Mesh.',
      en: 'Local LAN subnets behind a router peer (e.g. 192.168.1.0/24) that should be reachable from the server or Roam Mesh clients.',
    },
    details: {
      ru: 'Nezia добавляет эти подсети в AllowedIPs пира на сервере и при синхронизации автоматически прописывает маршруты ядра Linux (`ip route replace <cidr> dev <iface>`), а при удалении пира — чисто убирает их.',
      en: 'Nezia appends these subnets to the server-side AllowedIPs and automatically reconciles Linux kernel routes (`ip route replace <cidr> dev <iface>`) on hot-sync, removing stale routes when the peer is disabled or deleted.',
    },
    keywords: ['routed_cidrs', 's2s', 'lan', 'amnis', 'router', 'ip route'],
  },
  {
    id: 'uplinks_zerotrust',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Multi-Exit аплинки (Zero-Trust On-Host Keygen)', en: 'Multi-Exit Uplinks (Zero-Trust On-Host Keygen)' },
    summary: {
      ru: 'Автоматический резерв между несколькими зарубежными Exit-серверами с переключением по приоритету и RTT. Приватные ключи создаются на Entry-ноде и никогда не покидают её.',
      en: 'Automatic failover across multiple foreign Exit servers by priority and RTT. Private keys are generated on the Entry host and never leave it.',
    },
    details: {
      ru: 'При «1-Click подключении Exit» Entry-агент сам генерирует пару ключей, присылает на Control Plane только публичный ключ, а CP автоматически регистрирует Infra-пир на Exit и добавляет IP Entry в его Stealth ACL. Watchdog проверяет каждый аплинк через SO_BINDTODEVICE с гистерезисом.',
      en: 'With 1-Click Link Exit, the Entry agent generates its keypair locally and reports only the public key; the Control Plane registers the Infra peer on Exit and updates its Stealth ACL. A hysteresis watchdog probes each uplink via SO_BINDTODEVICE.',
    },
    keywords: ['uplink', 'multi-exit', 'failover', 'watchdog', 'rtt', 'zero-trust'],
  },
  {
    id: 'uplinks_killswitch',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Kill-Switch (table 100 blackhole)', en: 'Kill-Switch (table 100 blackhole)' },
    summary: {
      ru: 'Если все зарубежные Exit-аплинки одновременно упадут, помеченный VPN-трафик (fwmark 0x10) сбрасывается в blackhole, а не утекает в открытый WAN.',
      en: 'If all foreign Exit uplinks fail simultaneously, marked VPN traffic (fwmark 0x10) hits a blackhole route instead of leaking via direct WAN.',
    },
    details: {
      ru: 'Маршрутизация построена через отдельную таблицу Linux `table 100` (приоритет 10 — активный аплинк, приоритет 100 — `blackhole default`). Локальный/прямой трафик (не помеченный `0x10`) продолжает работать напрямую без перерыва.',
      en: 'Policy routing uses Linux `table 100` (metric 10 active uplink, metric 100 `blackhole default`). Unmarked direct/local traffic keeps flowing normally.',
    },
    keywords: ['kill-switch', 'blackhole', 'table 100', 'fwmark', 'leak'],
  },
  {
    id: 'uplinks_adopt',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Подхватить существующий аплинк (Safe-Merge)', en: 'Adopt Existing Uplink (Safe-Merge)' },
    summary: {
      ru: 'Добавляет уже настроенный вручную интерфейс (например, awg-nl) под контроль failover-watchdog без перезаписи его .conf файла.',
      en: 'Places an already-configured host interface (e.g. awg-nl) under failover watchdog monitoring without overwriting its .conf file.',
    },
    details: {
      ru: 'Удобно, если основной туннель до Exit уже работает в продакшене и вы хотите без даунтайма добавить к нему второй резервный Exit-аплинк с автоматическим переключением.',
      en: 'Useful when your primary Exit tunnel is already live in production and you want to attach a managed backup Exit with zero downtime.',
    },
    keywords: ['adopt', 'safe-merge', 'unmanaged', 'uplink'],
  },
  {
    id: 'smart_entry_mode',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Smart Entry Mode B (Amnis ULM 2.0)', en: 'Smart Entry Mode B (Amnis ULM 2.0)' },
    summary: {
      ru: 'Умная маршрутизация прямо на входной ноде: домены и CIDR из выбранных списков идут в зарубежный Exit, а локальные сервисы и банки — напрямую без задержек.',
      en: 'Intelligent split-routing directly on the Entry node: matched domains/CIDRs traverse the foreign Exit while local sites go direct with low latency.',
    },
    details: {
      ru: 'Встроенный pure-Go движок использует единый каталог из 17 списков Amnis + пользовательские HTTPS-списки и правила. При обновлении списков `table inet brain` обновляется атомарно без сброса активного набора `@vpn_dst`, поэтому текущие соединения не рвутся.',
      en: 'The embedded pure-Go engine runs the 17-list Amnis catalog plus custom HTTPS lists and overrides. List refreshes update `table inet brain` atomically while preserving live `@vpn_dst` IPs so active streams never drop.',
    },
    keywords: ['smart entry', 'mode b', 'ulm', 'amnis', 'brain', 'split', 'vpn_dst'],
  },
  {
    id: 'smart_entry_dns',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Встроенный Go DNS (:5353) и nft redirect', en: 'Embedded Go DNS (:5353) & nft redirect' },
    summary: {
      ru: 'Перехватывает DNS-запросы клиентов (порт 53 → 5353), резолвит VPN-домены через защищённый DoH/DoT внутри магистрали и синхронно добавляет IP в @vpn_dst до ответа клиенту.',
      en: 'Redirects client DNS (:53 → :5353), resolves VPN domains over encrypted DoH/DoT through the Exit tunnel, and injects IPs into @vpn_dst before replying.',
    },
    details: {
      ru: 'Порт :5353 слушает строго на loopback и клиентских VPN-интерфейсах (никогда на WAN), поэтому не конфликтует с systemd-resolved и не создаёт открытый резолвер. Синхронная запись IP до отправки DNS-ответа гарантирует, что уже первый TCP/QUIC пакет пойдёт через Exit.',
      en: 'Port :5353 binds exclusively to loopback and client VPN interfaces (never WAN), avoiding systemd-resolved conflicts and open-resolver exposure. Synchronous @vpn_dst injection ensures even the very first packet uses the Exit tunnel.',
    },
    keywords: ['dns', '5353', 'doh', 'dot', 'systemd-resolved', 'vpn_dst'],
  },
  {
    id: 'smart_entry_dot_aaaa',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Block DoT (:853) и Block VPN AAAA (IPv6)', en: 'Block DoT (:853) & Block VPN AAAA (IPv6)' },
    summary: {
      ru: 'Block DoT не даёт телефонам обходить перехват DNS через порт 853; Block VPN AAAA убирает IPv6-ответы для VPN-доменов, предотвращая утечку трафика мимо IPv4-туннеля.',
      en: 'Block DoT stops mobile devices from bypassing DNS capture over port 853; Block VPN AAAA strips IPv6 answers for VPN domains to prevent IPv4 tunnel leaks.',
    },
    details: {
      ru: 'Android (Private DNS) и браузеры часто пытаются слать DNS поверх TLS на 853 или подключаться по IPv6 напрямую, из-за чего домен не попадает в IPv4-набор `@vpn_dst`. Рекомендуется держать обе опции включёнными.',
      en: 'Android Private DNS and modern browsers often query port 853 or prefer IPv6 directly, bypassing IPv4 `@vpn_dst` routing. Keeping both switches enabled is strongly recommended.',
    },
    tip: {
      ru: 'Оставьте обе опции включёнными для стабильного сплита YouTube, Telegram и AI-сервисов на смартфонах.',
      en: 'Keep both enabled for reliable split-routing of YouTube, messengers, and AI services on phones.',
    },
    keywords: ['dot', '853', 'aaaa', 'ipv6', 'leak', 'private dns'],
  },
  {
    id: 'smart_entry_probe',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'Проверка домена (Domain Probe)', en: 'Domain Probe' },
    summary: {
      ru: 'Показывает, куда пойдёт конкретный домен или IPv4 (`vpn`, `bypass` или `direct`) и какой именно список сработал — с учётом каталогов и пользовательских правил.',
      en: 'Tests how a domain or IPv4 address will be routed (`vpn`, `bypass`, or `direct`) and identifies the exact matching catalog or custom list.',
    },
    details: {
      ru: 'Приоритет правил: пользовательский Bypass → пользовательский VPN → каталожные Bypass-списки (например, amnis-ru-bypass) → каталожные VPN-списки → direct. Удобно для быстрой диагностики без SSH.',
      en: 'Precedence order: Custom Bypass → Custom VPN → Catalog Bypass (e.g. amnis-ru-bypass) → Catalog VPN → direct. Ideal for instant zero-SSH diagnostics.',
    },
    keywords: ['probe', 'test', 'domain', 'bypass', 'direct'],
  },
  {
    id: 'd47_hardening',
    category: 'security',
    routes: ['nodes'],
    title: { ru: 'D-47 Базовый харденинг хоста', en: 'D-47 Baseline Host Hardening' },
    summary: {
      ru: 'Включает TCP BBR, защиту ядра CVE-2026-98432, fail-closed фаервол (input + forward policy drop), лимит логов journald 200M, Swap (при ≤1 ГБ RAM), Fail2Ban и unattended-upgrades.',
      en: 'Enables TCP BBR, CVE-2026-98432 protection, fail-closed firewall (input + forward policy drop), 200M journald cap, 1G swap on low-RAM hosts, Fail2Ban, and unattended-upgrades.',
    },
    details: {
      ru: 'На Docker-хостах (Nezia Lite) автоматически включается безопасный профиль `docker-safe`, чтобы не сломать маршрутизацию контейнеров. На чистых VDS применяется полный default-deny с защитой от блокировки активного SSH-порта.',
      en: 'On Docker hosts (Nezia Lite), `docker-safe` mode is chosen automatically to preserve container networking. On clean VDS hosts, full default-deny is enforced with SSH anti-lockout guards.',
    },
    keywords: ['d-47', 'harden', 'bbr', 'fail2ban', 'swap', 'unattended-upgrades', 'nftables'],
  },
  {
    id: 'zero_ssh_harden',
    category: 'security',
    routes: ['nodes'],
    title: { ru: 'Zero-SSH защита OpenSSH', en: 'Zero-SSH OpenSSH Hardening' },
    summary: {
      ru: 'Переносит SSH на нестандартный порт и отключает вход по паролю силами локального агента — с проверкой ключей, валидацией `sshd -t` и синхронизацией фаервола.',
      en: 'Moves SSH to a custom port and disables password auth via the pull-only agent — with root key check, `sshd -t` validation, and firewall sync.',
    },
    details: {
      ru: 'Операция работает строго fail-closed: агент откажется отключать пароли, если в `authorized_keys` нет ни одного SSH-ключа (или вы не вставили свой публичный ключ в форму). Новый порт открывается в nftables/UFW до перезапуска sshd.',
      en: 'Strictly fail-closed: the agent refuses to disable password auth unless at least one valid SSH public key exists (or is supplied in the modal). The new port is opened in nftables/UFW before sshd reloads.',
    },
    tip: {
      ru: 'После смены порта проверьте вход в новом окне терминала, прежде чем закрывать старую SSH-сессию.',
      en: 'Always verify SSH login on the new port in a second terminal before closing your existing session.',
    },
    keywords: ['ssh', 'port', 'password', 'authorized_keys', 'sshd', 'lockout'],
  },
  {
    id: 'fleet_mtls',
    category: 'security',
    routes: ['settings', 'nodes'],
    title: { ru: 'Fleet mTLS (:8443) и table inet nezia_mtls', en: 'Fleet mTLS (:8443) & table inet nezia_mtls' },
    summary: {
      ru: 'Выделенный TLS 1.3 порт с взаимной проверкой сертификатов для подключения удалённых нод флота — автоматически закрыт белым списком IP ваших серверов.',
      en: 'Dedicated TLS 1.3 mutual-auth listener for remote fleet agents — automatically protected by a source-IP nftables allowlist of your fleet nodes.',
    },
    details: {
      ru: 'Локальный агент на том же сервере ходит через Unix-сокет, поэтому для одиночного сервера Fleet mTLS не нужен. Как только вы добавляете 2-ю ноду, включите `:8443`: Nezia сама выпустит Root CA, клиентские сертификаты и обновит `table inet nezia_mtls`.',
      en: 'The local agent uses a Unix socket, so single-node setups do not need Fleet mTLS. When adding remote nodes, enable `:8443`: Nezia manages the Root CA, per-node client certs, and `table inet nezia_mtls` automatically.',
    },
    keywords: ['mtls', '8443', 'pki', 'ca', 'fleet', 'agent'],
  },
  {
    id: 'rebind_cp',
    category: 'security',
    routes: ['settings'],
    title: { ru: 'Zero-SSH переключение Control Plane (Rebind CP)', en: 'Zero-SSH Control Plane Migration (Rebind CP)' },
    summary: {
      ru: 'Безопасно переводит удалённых агентов на новый Control Plane без SSH: сначала агент проверяет доступность нового URL, и только потом переключается.',
      en: 'Migrates remote fleet agents to a new Control Plane without SSH: each agent probes the new URL first and only mutates config if reachable.',
    },
    details: {
      ru: 'Перед переключением восстановите бэкап на новом сервере с флагом `nezia backup restore -promote-cp` — тогда сохранится общий Root CA и все клиентские сертификаты останутся валидными. При ошибке агент остаётся на старом CP.',
      en: 'Restore your backup on the target host with `nezia backup restore -promote-cp` first so the Root CA stays intact and existing agent certs remain trusted. On probe failure, the agent stays safely bound to the old CP.',
    },
    keywords: ['rebind', 'migrate', 'promote-cp', 'control plane', 'fail-closed'],
  },
  {
    id: 'zero_exposure_domain',
    category: 'security',
    routes: ['settings'],
    title: { ru: 'Публичный HTTPS-домен (Zero-Exposure)', en: 'Public HTTPS Domain (Zero-Exposure)' },
    summary: {
      ru: 'Открывает наружу только страницы выдачи `/sub/*` и `/invite/*` с автосертификатом Let’s Encrypt; админ-панель и API остаются доступны только через VPN или loopback.',
      en: 'Exposes only `/sub/*` and `/invite/*` delivery pages over automatic Let’s Encrypt TLS; admin UI and API stay strictly on VPN or loopback.',
    },
    details: {
      ru: 'Все остальные пути на публичном порту :443 отдают нейтральный stealth 404 без заголовков, раскрывающих Nezia. Если домен не настроен, панель и ссылки полностью изолированы внутри вашего VPN.',
      en: 'Every other path on public :443 returns a neutral stealth 404 without server banners. Without a public domain, everything remains strictly inside your VPN.',
    },
    keywords: ['domain', 'acme', 'https', 'zero-exposure', '443', 'stealth'],
  },
  {
    id: 'peer_device_types',
    category: 'peers',
    routes: ['dashboard', 'users'],
    title: { ru: 'Тип устройства (Client / Amnis Router / Infra)', en: 'Device Type (Client / Amnis Router / Infra)' },
    summary: {
      ru: 'Client — телефон/ПК; Amnis Router — роутер с поддержкой Routed CIDRs и автосинхронизации `/sub`; Infra — межсерверный туннель.',
      en: 'Client is a phone/laptop; Amnis Router unlocks Routed CIDRs S2S and `/sub` JSON v2 sync; Infra marks server-to-server backbones.',
    },
    details: {
      ru: 'Выбор «Amnis Router» автоматически добавляет вкладку быстрой настройки роутера (`amnis vpn add ...`, `AMNIS_S2S`) и позволяет задать домашние LAN-подсети (Routed CIDRs) для доступа извне.',
      en: 'Choosing Amnis Router exposes ready-to-paste router CLI commands (`amnis vpn add ...`, `AMNIS_S2S`) and lets you declare home LAN subnets (Routed CIDRs) for remote access.',
    },
    keywords: ['device', 'amnis', 'router', 'client', 'infra'],
  },
  {
    id: 'peer_split_roam',
    category: 'peers',
    routes: ['dashboard', 'users'],
    title: { ru: 'Split Roam vs Full Tunnel (AllowedIPs)', en: 'Split Roam vs Full Tunnel (AllowedIPs)' },
    summary: {
      ru: 'Full Tunnel (`0.0.0.0/0`) заворачивает весь интернет устройства в VPN; Split Roam направляет в туннель только домашнюю LAN и подсеть роуминга.',
      en: 'Full Tunnel (`0.0.0.0/0`) routes all internet traffic via VPN; Split Roam tunnels only your home LAN and roaming subnet while keeping internet direct.',
    },
    details: {
      ru: 'Split Roam удобен на ноутбуке или телефоне, когда нужен постоянный доступ к домашнему NAS/Proxmox/SSH (например, `192.168.1.0/24`) без прогона остального трафика через домашний шлюз.',
      en: 'Split Roam is ideal when you want permanent reachability to home NAS/Proxmox/SSH subnets without sending general internet browsing through your home gateway.',
    },
    keywords: ['split', 'roam', 'full tunnel', 'allowedips', '0.0.0.0/0'],
  },
  {
    id: 'sub_delivery',
    category: 'peers',
    routes: ['dashboard', 'users'],
    title: { ru: 'Отзываемая ссылка /sub/<token>', en: 'Revocable /sub/<token> Link' },
    summary: {
      ru: 'Постоянная персональная ссылка устройства с QR-кодами, `.conf`, `vpn://` и JSON v2 для Amnis. Её можно отозвать (перевыпустить) без пересоздания ключей.',
      en: 'Per-peer delivery page offering QR codes, `.conf`, `vpn://`, and Amnis JSON v2. Can be rotated anytime without changing VPN keys.',
    },
    details: {
      ru: 'Когда вы меняете порт, параметры AWG 3.1+ или L4 Relay на сервере, страница `/sub/<token>` автоматически отдаёт обновлённый конфиг (с поддержкой ETag/304 для роутеров Amnis).',
      en: 'Whenever you update server ports, AWG 3.1+ params, or L4 Relays, `/sub/<token>` automatically serves the latest config (including ETag/304 support for Amnis routers).',
    },
    keywords: ['sub', 'token', 'qr', 'uri', 'amnis', 'revoke'],
  },
  {
    id: 'backup_encryption',
    category: 'settings',
    routes: ['settings'],
    title: { ru: 'Полный зашифрованный бэкап (Argon2id + AES-256-GCM)', en: 'Encrypted Full Backup (Argon2id + AES-256-GCM)' },
    summary: {
      ru: 'Содержит консистентный снапшот SQLite (`VACUUM INTO`), `master.key` и `pki/*` (Root CA). При указании парольной фразы архив шифруется локально перед выгрузкой.',
      en: 'Bundles an online SQLite snapshot (`VACUUM INTO`), `master.key`, and `pki/*` (Root CA). Setting a passphrase encrypts the archive locally before download.',
    },
    details: {
      ru: 'Приватные VPN-ключи самих серверов никогда не попадают в SQLite и бэкап (Zero-Trust). Восстановление проверяет SHA-256 манифест и `PRAGMA integrity_check` в fail-closed режиме и автоматически сохраняет pre-restore копию.',
      en: 'Dataplane server private keys never enter SQLite or backups (Zero-Trust). Restore verifies SHA-256 checksums and `PRAGMA integrity_check` fail-closed and writes a pre-restore snapshot first.',
    },
    tip: {
      ru: 'Храните парольную фразу отдельно от S3/Telegram — без неё расшифровать `.nezia-backup.enc` невозможно.',
      en: 'Store your passphrase separately from S3/Telegram — encrypted `.nezia-backup.enc` bundles cannot be recovered without it.',
    },
    keywords: ['backup', 'restore', 'argon2', 'aes', 'passphrase', 'vacuum'],
  },
  {
    id: 's3_backup',
    category: 'settings',
    routes: ['settings'],
    title: { ru: 'Внешние S3 бэкапы и ротация (Keep Last)', en: 'Off-Site S3 Backups & Retention (Keep Last)' },
    summary: {
      ru: 'Автоматическая выгрузка зашифрованных бэкапов по расписанию (ежедневно/еженедельно) в любой S3-совместимый бакет (Cloudflare R2, Backblaze B2, MinIO, AWS) с автоочисткой старых копий.',
      en: 'Scheduled encrypted backups (daily/weekly) to any S3-compatible bucket (Cloudflare R2, Backblaze B2, MinIO, AWS) with automatic retention pruning.',
    },
    details: {
      ru: 'Ключи доступа S3 и парольная фраза шифрования хранятся в SQLite в зашифрованном виде (`AES-256-GCM`). После успешной загрузки старые файлы сверх лимита `Keep Last` удаляются автоматически.',
      en: 'S3 credentials and encryption passphrases are sealed at rest with `AES-256-GCM`. After each successful upload, archives older than `Keep Last` are pruned automatically.',
    },
    keywords: ['s3', 'r2', 'b2', 'minio', 'retention', 'keep_last'],
  },
  {
    id: 'ota_updates',
    category: 'settings',
    routes: ['settings'],
    title: { ru: '1-Click OTA обновления (Control Plane и Агенты)', en: '1-Click OTA Updates (Control Plane & Agents)' },
    summary: {
      ru: 'Загружает официальный релиз с GitHub, проверяет SHA-256 подпись, тестирует бинарник и автоматически откатывается при сбое — без SSH.',
      en: 'Downloads the official GitHub release, verifies SHA-256 checksums, self-checks the binary, and rolls back automatically on failure — zero SSH.',
    },
    details: {
      ru: 'Control Plane сам по себе работает без root-прав (`User=nezia`), поэтому его обновление выполняет доверенный локальный агент с криптографическим подтверждением `cp_instance_id`. На время рестарта WebUI автоматически переподключится.',
      en: 'Because `nezia serve` runs unprivileged (`User=nezia`), Control Plane OTA is executed by the local privileged agent verified via `cp_instance_id`. WebUI reconnects automatically once the restart completes.',
    },
    keywords: ['ota', 'update', 'upgrade', 'sha256', 'rollback', 'cp-ota'],
  },
  {
    id: 'fleet_doctor',
    category: 'nodes',
    routes: ['nodes', 'dashboard'],
    title: { ru: 'Единая диагностика флота (6 стадий, без SSH)', en: 'Unified Fleet Healthcheck (6-Stage, Zero-SSH)' },
    summary: {
      ru: 'Проверяет все серверы сразу без SSH: версии/heartbeat, фаервол, туннели (отлов TX>0/RX=0 и routed_cidrs), Multi-Exit failover, Smart Entry DNS и D-47.',
      en: 'Audits every node at once without SSH: versions/heartbeats, firewall isolation, tunnel liveness (TX>0/RX=0 & routed_cidrs), Multi-Exit failover, Smart Entry DNS, and D-47.',
    },
    details: {
      ru: 'То же самое доступно из CLI командой `nezia doctor --fleet --json` и из MCP-инструмента `nezia_fleet_doctor` с детерминированным кодом выхода PASS/FAIL.',
      en: 'Powered by the exact same engine as `nezia doctor --fleet --json` and the `nezia_fleet_doctor` MCP tool with deterministic PASS/FAIL exit codes.',
    },
    keywords: ['doctor', 'healthcheck', 'diagnostics', 'fleet', 'mcp'],
  },
  {
    id: 'fleet_link',
    category: 'routing',
    routes: ['nodes'],
    title: { ru: 'One-Step Inter-Node Link (Связка нод в 1 шаг)', en: 'One-Step Inter-Node Link' },
    summary: {
      ru: 'Автоматически связывает Entry и Exit (или резервный выход): при необходимости создаёт изолированную infra-сеть, прописывает Stealth ACL и поднимает Zero-Trust аплинк.',
      en: 'Links Entry to Primary/Backup Exit in one step: optionally provisions an isolated infra interface, configures Stealth ACL, and pushes the Zero-Trust uplink.',
    },
    details: {
      ru: 'Из CLI и AI-агентов вызывается одной командой `nezia fleet link --from ru-entry-1 --to nl-home --role backup-exit --preset dtls --json` без ручного копирования 25 AWG-параметров.',
      en: 'From CLI or AI agents, run `nezia fleet link --from ru-entry-1 --to nl-home --role backup-exit --preset dtls --json` with zero manual copy-paste.',
    },
    keywords: ['fleet link', 'backup-exit', 'primary-exit', 'infra', 'one-step'],
  },
  {
    id: 'scenario_blueprints',
    category: 'nodes',
    routes: ['nodes'],
    title: { ru: 'Декларативные сценарии (Blueprint Plan → Apply)', en: 'Declarative Scenario Blueprints (Plan → Apply)' },
    summary: {
      ru: 'Идемпотентная настройка типовых ролей (`home-gateway`, `roam-lan-mesh`, `ru-entry-smart`) или произвольного YAML с предпросмотром diff до применения.',
      en: 'Idempotent rollout of built-in topology presets (`home-gateway`, `roam-lan-mesh`, `ru-entry-smart`) or custom YAML with diff preview before applying.',
    },
    details: {
      ru: 'Сначала Plan вычисляет отличия (`create` / `update` / `noop` / `warn`), ничего не меняя, а Apply применяет только недостающие шаги. Повторный Plan после Apply всегда показывает 0 изменений. В CLI: `nezia plan` / `nezia apply`.',
      en: 'Plan computes a non-destructive diff (`create` / `update` / `noop` / `warn`), and Apply mutates only what differs. Re-running Plan after Apply yields 0 changes. CLI parity: `nezia plan` / `nezia apply`.',
    },
    keywords: ['blueprint', 'plan', 'apply', 'yaml', 'scenario', 'wizard', 'home-gateway', 'roam-lan-mesh'],
  },
];

const TOPIC_MAP = new Map<HelpTopicId, HelpTopic>(HELP_TOPICS.map((t) => [t.id, t]));

export function getHelpTopic(id: HelpTopicId): HelpTopic {
  const found = TOPIC_MAP.get(id);
  if (!found) {
    throw new Error(`Unknown help topic: ${id}`);
  }
  return found;
}

export function getRouteHelpTopics(route: RouteName): HelpTopic[] {
  return HELP_TOPICS.filter((t) => t.routes.includes(route));
}

export function searchHelpTopics(
  query: string,
  lang: Lang,
  category: HelpCategory | 'all' = 'all'
): HelpTopic[] {
  const q = query.trim().toLowerCase();
  return HELP_TOPICS.filter((t) => {
    if (category !== 'all' && t.category !== category) return false;
    if (!q) return true;
    const hay = [
      t.id,
      t.title[lang],
      t.title.en,
      t.title.ru,
      t.summary[lang],
      t.details[lang],
      t.tip?.[lang] ?? '',
      ...(t.keywords ?? []),
    ]
      .join(' ')
      .toLowerCase();
    return hay.includes(q);
  });
}
