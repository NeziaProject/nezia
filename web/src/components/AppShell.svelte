<script lang="ts">
  import type { Snippet } from 'svelte';
  import { app } from '../lib/store.svelte';
  import type { RouteName } from '../lib/types';
  import HelpDrawer from './HelpDrawer.svelte';
  import HelpTip from './HelpTip.svelte';
  import Icon, { type IconName } from './Icon.svelte';
  import LogoMark from './LogoMark.svelte';

  interface Props {
    children: Snippet;
  }

  let { children }: Props = $props();

  const navItems = $derived.by(() => {
    const nodeLabel =
      app.nodeCount >= 2 ? `${app.t('nav_nodes')} (${app.nodeCount})` : app.t('nav_server');
    const items: Array<{ id: RouteName; label: string; icon: IconName; badge?: number }> = [
      { id: 'dashboard', label: app.t('nav_dashboard'), icon: 'dashboard' },
      { id: 'nodes', label: nodeLabel, icon: 'server' },
      { id: 'inbox', label: app.t('nav_inbox'), icon: 'inbox', badge: app.inboxCount },
      { id: 'users', label: app.t('nav_users'), icon: 'users' },
      { id: 'settings', label: app.t('nav_settings'), icon: 'settings' },
    ];
    return items;
  });

  const themeIcon = $derived<IconName>(
    app.theme === 'dark' ? 'moon' : app.theme === 'light' ? 'sun' : 'auto'
  );

  function cycleTheme(): void {
    const order = ['dark', 'light', 'auto'] as const;
    const idx = order.indexOf(app.theme);
    app.setTheme(order[(idx + 1) % order.length] ?? 'dark');
  }

  function toggleLang(): void {
    app.setLang(app.lang === 'ru' ? 'en' : 'ru');
  }

  function onGlobalKey(e: KeyboardEvent): void {
    if (e.key !== '?' || e.ctrlKey || e.metaKey || e.altKey) return;
    const target = e.target as HTMLElement | null;
    if (
      target &&
      (target.tagName === 'INPUT' ||
        target.tagName === 'TEXTAREA' ||
        target.tagName === 'SELECT' ||
        target.isContentEditable)
    ) {
      return;
    }
    e.preventDefault();
    if (app.helpOpen) {
      app.closeHelp();
    } else {
      app.openHelp(null);
    }
  }
</script>

<svelte:window onkeydown={onGlobalKey} />

<div class="shell">
  <aside class="sidebar">
    <div class="brand">
      <LogoMark size={32} />
      <div class="brand-meta">
        <span class="brand-name">{app.t('brand')}</span>
        <span class="brand-ver mono">{app.version || 'v2'}</span>
      </div>
    </div>

    <nav class="nav-list" aria-label="Main navigation">
      {#each navItems as item (item.id)}
        <button
          type="button"
          class={['nav-item', { active: app.route === item.id }]}
          onclick={() => (app.route = item.id)}
        >
          <Icon name={item.icon} size={17} />
          <span class="nav-label">{item.label}</span>
          {#if item.badge && item.badge > 0}
            <span class="nav-badge mono">{item.badge}</span>
          {:else if item.id === 'settings' && app.updateHasAction}
            <span class="status-dot warn" title={app.t('upd_available')}></span>
          {/if}
        </button>
      {/each}
    </nav>

    <div class="sidebar-foot">
      <div class="foot-row">
        <HelpTip topic="sse_live" alwaysShow>
          <span class={['sse-pill', { live: app.sseConnected }]}>
            <span class={['status-dot', { ok: app.sseConnected, warn: !app.sseConnected }]}></span>
            <span>{app.sseConnected ? app.t('sse_live') : app.t('sse_offline')}</span>
          </span>
        </HelpTip>
        <div class="row" style="gap:4px">
          <button
            type="button"
            class={['btn btn-ghost btn-icon', { 'help-active': app.helpOpen }]}
            onclick={() => app.openHelp(null)}
            title={app.lang === 'ru' ? 'Справочник (?)' : 'Quick Guide (?)'}
            aria-label={app.lang === 'ru' ? 'Справочник' : 'Quick Guide'}
          >
            <Icon name="help" size={15} />
          </button>
          <button type="button" class="btn btn-ghost btn-sm mono" onclick={toggleLang} title={app.t('language')}>
            {app.lang.toUpperCase()}
          </button>
          <button type="button" class="btn btn-ghost btn-icon" onclick={cycleTheme} title={app.t('theme')}>
            <Icon name={themeIcon} size={15} />
          </button>
        </div>
      </div>

      {#if app.admin}
        <div class="foot-user">
          <div class="user-chip">
            <span class="avatar mono">{app.admin.username.slice(0, 1).toUpperCase()}</span>
            <span class="mono user-name">{app.admin.username}</span>
          </div>
          <button
            type="button"
            class="btn btn-ghost btn-icon"
            onclick={() => app.logout()}
            title={app.t('sign_out')}
            aria-label={app.t('sign_out')}
          >
            <Icon name="logout" size={15} />
          </button>
        </div>
      {/if}
    </div>
  </aside>

  <main class="content">
    <header class="mobile-bar">
      <div class="row">
        <LogoMark size={24} />
        <strong class="brand-name-sm">{app.t('brand')}</strong>
        <span class={['status-dot', { ok: app.sseConnected, warn: !app.sseConnected }]} title="SSE"></span>
      </div>
      <div class="row" style="gap:4px">
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          onclick={() => app.openHelp(null)}
          aria-label={app.lang === 'ru' ? 'Справочник' : 'Quick Guide'}
        >
          <Icon name="help" size={15} />
        </button>
        <button type="button" class="btn btn-ghost btn-sm mono" onclick={toggleLang}>
          {app.lang.toUpperCase()}
        </button>
        <button type="button" class="btn btn-ghost btn-icon" onclick={cycleTheme} aria-label={app.t('theme')}>
          <Icon name={themeIcon} size={15} />
        </button>
        <button type="button" class="btn btn-ghost btn-icon" onclick={() => app.logout()} aria-label={app.t('sign_out')}>
          <Icon name="logout" size={15} />
        </button>
      </div>
    </header>

    <div class="page-inner">
      {@render children()}
    </div>
  </main>

  <nav class="tab-bar" aria-label="Mobile navigation">
    {#each navItems as item (item.id)}
      <button
        type="button"
        class={['tab-btn', { active: app.route === item.id }]}
        onclick={() => (app.route = item.id)}
      >
        <span class="tab-ico-wrap">
          <Icon name={item.icon} size={19} />
          {#if item.badge && item.badge > 0}
            <span class="tab-badge mono">{item.badge}</span>
          {/if}
        </span>
        <span class="tab-text">{item.label}</span>
      </button>
    {/each}
  </nav>
</div>

<HelpDrawer />

<style>
  .shell {
    min-height: 100dvh;
    display: flex;
    flex-direction: column;
  }

  .sidebar {
    display: none;
  }

  .mobile-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: calc(10px + env(safe-area-inset-top, 0px)) 14px 10px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-card);
    position: fixed;
    top: 0;
    left: 0;
    right: 0;
    z-index: 30;
  }

  .brand-name-sm {
    font-size: 15px;
    letter-spacing: -0.02em;
  }

  .content {
    flex: 1;
    min-width: 0;
    padding-top: calc(52px + env(safe-area-inset-top, 0px));
    padding-bottom: calc(76px + env(safe-area-inset-bottom, 0px));
  }

  .page-inner {
    max-width: 1180px;
    margin: 0 auto;
    padding: 14px;
  }

  .tab-bar {
    position: fixed;
    left: 0;
    right: 0;
    bottom: 0;
    z-index: 30;
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    background: var(--bg-card);
    border-top: 1px solid var(--border);
    padding: 6px 4px calc(6px + env(safe-area-inset-bottom, 0px));
  }

  .tab-btn {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 3px;
    border: none;
    background: transparent;
    color: var(--fg-secondary);
    font-size: 10px;
    font-weight: 500;
    padding: 4px 2px;
    cursor: pointer;
    min-width: 0;
    transition: color 130ms ease;
  }

  .tab-btn.active {
    color: var(--accent);
    font-weight: 600;
  }

  .tab-ico-wrap {
    position: relative;
    display: inline-flex;
  }

  .tab-badge {
    position: absolute;
    top: -5px;
    right: -10px;
    min-width: 16px;
    height: 16px;
    padding: 0 4px;
    border-radius: 999px;
    background: var(--accent);
    color: var(--accent-fg);
    font-size: 10px;
    font-weight: 700;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }

  .tab-text {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  @media (min-width: 860px) {
    .shell {
      flex-direction: row;
    }

    .sidebar {
      display: flex;
      flex-direction: column;
      width: 236px;
      flex-shrink: 0;
      background: var(--bg-card);
      border-right: 1px solid var(--border);
      padding: 16px 12px 14px;
      position: sticky;
      top: 0;
      height: 100dvh;
    }

    .brand {
      display: flex;
      align-items: center;
      gap: 10px;
      padding: 4px 8px 18px;
      margin-bottom: 6px;
      border-bottom: 1px solid var(--border);
    }

    .brand-meta {
      display: flex;
      flex-direction: column;
      min-width: 0;
    }

    .brand-name {
      font-weight: 700;
      font-size: 15px;
      letter-spacing: -0.02em;
      line-height: 1.2;
    }

    .brand-ver {
      font-size: 11px;
      color: var(--fg-muted);
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .nav-list {
      display: flex;
      flex-direction: column;
      gap: 3px;
      flex: 1;
      padding-top: 8px;
    }

    .nav-item {
      display: flex;
      align-items: center;
      gap: 10px;
      padding: 9px 10px;
      border-radius: var(--radius-sm);
      border: 1px solid transparent;
      background: transparent;
      color: var(--fg-secondary);
      font-size: 13.5px;
      font-weight: 500;
      text-align: left;
      cursor: pointer;
      transition: background 130ms ease, color 130ms ease, border-color 130ms ease;
    }

    .nav-item:hover {
      background: var(--bg-hover);
      color: var(--fg-primary);
    }

    .nav-item.active {
      background: var(--accent-soft);
      color: var(--accent);
      border-color: rgba(245, 180, 0, 0.22);
      font-weight: 600;
    }

    .nav-label {
      flex: 1;
      min-width: 0;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .nav-badge {
      padding: 1px 7px;
      border-radius: 999px;
      background: var(--accent);
      color: var(--accent-fg);
      font-size: 11px;
      font-weight: 700;
    }

    .sidebar-foot {
      display: flex;
      flex-direction: column;
      gap: 8px;
      padding-top: 12px;
      border-top: 1px solid var(--border);
    }

    .foot-row {
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 0 4px;
    }

    .sse-pill {
      display: inline-flex;
      align-items: center;
      gap: 7px;
      font-size: 12px;
      color: var(--fg-secondary);
    }

    .foot-user {
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 6px 6px 6px 8px;
      border-radius: var(--radius-sm);
      background: var(--bg-elevated);
      border: 1px solid var(--border);
    }

    .user-chip {
      display: flex;
      align-items: center;
      gap: 8px;
      min-width: 0;
    }

    .avatar {
      width: 24px;
      height: 24px;
      border-radius: 6px;
      background: var(--accent-soft);
      color: var(--accent);
      font-size: 12px;
      font-weight: 700;
      display: inline-flex;
      align-items: center;
      justify-content: center;
      flex-shrink: 0;
    }

    .user-name {
      font-size: 12.5px;
      color: var(--fg-primary);
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    .mobile-bar,
    .tab-bar {
      display: none;
    }

    .content {
      padding-top: 0;
      padding-bottom: 28px;
    }

    .page-inner {
      padding: 24px 28px;
    }
  }
</style>
