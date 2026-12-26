import { withMermaid } from 'vitepress-plugin-mermaid';

const enSidebar = [
  {
    text: 'How-To Guides',
    collapsed: false,
    items: [
      { text: 'Getting Started', link: '/how-to/getting-started' },
      { text: 'Deployment & Backups', link: '/how-to/deployment' },
      { text: 'Development & Quality Gates', link: '/how-to/development' },
      { text: 'Security Hardening (D-47)', link: '/security-hardening' },
    ],
  },
  {
    text: 'Explanation',
    collapsed: false,
    items: [
      { text: 'Architecture (Nezia)', link: '/explanation/architecture' },
      { text: 'VDS Onboarding Pipeline', link: '/explanation/vds-onboarding-pipeline' },
      { text: 'Web Admin Panel Design', link: '/explanation/web-panel-design' },
      { text: 'Testing Philosophy', link: '/explanation/testing' },
      { text: 'Open-Core Strategy', link: '/explanation/openness-strategy' },
    ],
  },
  {
    text: 'Reference',
    collapsed: false,
    items: [
      { text: 'Configuration & CLI', link: '/reference/configuration' },
      { text: 'HTTP API (/api/v1 & /sub)', link: '/reference/api' },
      { text: 'ADR Index', link: '/adr/index' },
      { text: 'ADR-0011: Unified Go + Svelte + SQLite', link: '/adr/0011-nezia-v2-unified-go-svelte-sqlite' },
    ],
  },
  {
    text: 'Project',
    items: [
      { text: 'Roadmap', link: '/roadmap' },
    ],
  },
];

const ruSidebar = [
  {
    text: 'Руководства (How-To)',
    collapsed: false,
    items: [
      { text: 'Быстрый старт', link: '/how-to/getting-started.ru' },
      { text: 'Развёртывание и бэкапы (EN)', link: '/how-to/deployment' },
      { text: 'Разработка и CI/CD (EN)', link: '/how-to/development' },
      { text: 'Закалка сервера D-47 (EN)', link: '/security-hardening' },
    ],
  },
  {
    text: 'Архитектура (EN)',
    collapsed: false,
    items: [
      { text: 'Архитектура Nezia', link: '/explanation/architecture' },
      { text: 'Онбординг VDS и Nezia Helper', link: '/explanation/vds-onboarding-pipeline' },
      { text: 'Дизайн веб-панели (PWA)', link: '/explanation/web-panel-design' },
      { text: 'Философия тестирования', link: '/explanation/testing' },
      { text: 'Open-Core модель', link: '/explanation/openness-strategy' },
    ],
  },
  {
    text: 'Справочник (EN)',
    collapsed: false,
    items: [
      { text: 'Конфигурация и CLI', link: '/reference/configuration' },
      { text: 'HTTP API (/api/v1 и /sub)', link: '/reference/api' },
      { text: 'Индекс ADR', link: '/adr/index' },
      { text: 'Дорожная карта', link: '/roadmap' },
    ],
  },
];

export default withMermaid({
  title: 'Nezia',
  base: '/nezia/',
  cleanUrls: true,
  lastUpdated: false,
  srcExclude: ['session_state.md', 'session_log.md', 'sessions_log.md'],

  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: '/nezia/logo-mark.svg' }],
    ['meta', { name: 'theme-color', content: '#09090b', media: '(prefers-color-scheme: dark)' }],
    ['meta', { name: 'theme-color', content: '#f6f6f8', media: '(prefers-color-scheme: light)' }],
    ['meta', { property: 'og:type', content: 'website' }],
    ['meta', { property: 'og:title', content: 'Nezia — Self-Hosted VPN Control Plane & Security Auditor' }],
    ['meta', { property: 'og:description', content: 'Single-binary Go 1.27 Control Plane (~20 MB RAM) for AmneziaWG 3.1+ Mode A & Xray Reality with embedded Svelte 5 PWA, SQLite WAL, Nezia Helper, and native Amnis router integration.' }],
  ],

  locales: {
    root: {
      label: 'English',
      lang: 'en-US',
      description: 'Single-binary, Zero-Exposure VPN Control Plane & Security Auditor for AmneziaWG 3.1+ Mode A and Xray Reality',
      themeConfig: {
        nav: [
          { text: 'Getting Started', link: '/how-to/getting-started' },
          { text: 'Architecture', link: '/explanation/architecture' },
          { text: 'CLI & Config', link: '/reference/configuration' },
          { text: 'HTTP API', link: '/reference/api' },
          { text: 'Nezia Helper', link: 'https://github.com/NeziaProject/nezia-helper/releases' },
        ],
        sidebar: enSidebar,
        footer: {
          message: 'Released under the GNU AGPL-3.0-only License.',
          copyright: 'Nezia Project — Self-Hosted VPN Control Plane & Security Auditor',
        },
      },
    },
    ru: {
      label: 'Русский',
      lang: 'ru-RU',
      link: '/ru/',
      description: 'Единый Go-бинарник (~20 МБ RAM) для управления AmneziaWG 3.1+ Mode A и Xray Reality со встроенной Svelte 5 PWA панелью и интеграцией с роутерами Amnis',
      themeConfig: {
        nav: [
          { text: 'Быстрый старт', link: '/how-to/getting-started.ru' },
          { text: 'Архитектура', link: '/explanation/architecture' },
          { text: 'CLI и конфиг', link: '/reference/configuration' },
          { text: 'HTTP API', link: '/reference/api' },
          { text: 'Nezia Helper', link: 'https://github.com/NeziaProject/nezia-helper/releases' },
        ],
        sidebar: ruSidebar,
        outline: { label: 'На этой странице' },
        docFooter: { prev: 'Предыдущая', next: 'Следующая' },
        darkModeSwitchLabel: 'Тема',
        sidebarMenuLabel: 'Меню',
        returnToTopLabel: 'Наверх',
        langMenuLabel: 'Сменить язык',
        footer: {
          message: 'Распространяется под лицензией GNU AGPL-3.0-only.',
          copyright: 'Nezia Project — Self-Hosted панель управления VPN и аудитор безопасности',
        },
      },
    },
  },

  themeConfig: {
    logo: '/logo-mark.svg',
    siteTitle: 'NEZIA',
    socialLinks: [
      { icon: 'github', link: 'https://github.com/NeziaProject/nezia' },
    ],
    search: {
      provider: 'local',
    },
  },
});
