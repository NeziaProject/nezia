<script lang="ts">
  import Icon, { type IconName } from '../components/Icon.svelte';
  import SettingsBot from '../components/SettingsBot.svelte';
  import SettingsDomain from '../components/SettingsDomain.svelte';
  import SettingsOps from '../components/SettingsOps.svelte';
  import SettingsSecurity from '../components/SettingsSecurity.svelte';
  import SettingsUpdates from '../components/SettingsUpdates.svelte';
  import { api, ApiError } from '../lib/api';
  import type { I18nKey } from '../lib/i18n';
  import { app } from '../lib/store.svelte';
  import type { Lang, ThemeMode } from '../lib/types';

  type Tab = 'general' | 'security' | 'bot' | 'updates' | 'maintenance' | 'audit';
  const tabs: Array<{ id: Tab; icon: IconName; label: I18nKey; sub: I18nKey }> = [
    { id: 'general', icon: 'settings', label: 'tab_general', sub: 'tab_general_sub' },
    { id: 'security', icon: 'lock', label: 'tab_security', sub: 'tab_security_sub' },
    { id: 'bot', icon: 'bot', label: 'tab_bot', sub: 'tab_bot_sub' },
    { id: 'updates', icon: 'download', label: 'tab_updates', sub: 'tab_updates_sub' },
    { id: 'maintenance', icon: 'disk', label: 'tab_maintenance', sub: 'tab_maintenance_sub' },
    { id: 'audit', icon: 'terminal', label: 'tab_audit', sub: 'tab_audit_sub' },
  ];

  const themeOptions: Array<{ id: ThemeMode; icon: IconName; label: I18nKey }> = [
    { id: 'dark', icon: 'moon', label: 'theme_dark' },
    { id: 'light', icon: 'sun', label: 'theme_light' },
    { id: 'auto', icon: 'auto', label: 'theme_auto' },
  ];

  let tab = $state<Tab>('general');
  let publicBaseUrl = $state('');
  let busy = $state(false);

  const activeMeta = $derived(tabs.find((t) => t.id === tab) ?? tabs[0]!);

  async function loadGeneral(): Promise<void> {
    try {
      const res = await api.listSettings();
      publicBaseUrl = res.settings?.['public_base_url'] ?? '';
    } catch {
      // ignore initial read error
    }
  }

  $effect(() => {
    void loadGeneral();
  });

  async function saveGeneral(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    busy = true;
    try {
      await api.updateSettings({ public_base_url: publicBaseUrl.trim() });
      app.toast(app.t('saved'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Save failed', 'err');
    } finally {
      busy = false;
    }
  }
</script>

<div class="stack" style="gap:16px">
  <div class="row-between">
    <div>
      <h1 class="page-title">{app.t('nav_settings')}</h1>
      <div class="muted" style="font-size:12.5px;margin-top:2px">{app.t(activeMeta.sub)}</div>
    </div>
    {#if app.version}
      <span class="badge mono">Nezia {app.version}</span>
    {/if}
  </div>

  <div class="settings-layout">
    <nav class="settings-nav" aria-label={app.t('nav_settings')}>
      {#each tabs as t (t.id)}
        <button type="button" class={['snav-item', { active: tab === t.id }]} onclick={() => (tab = t.id)}>
          <span class="snav-ico"><Icon name={t.icon} size={16} /></span>
          <span class="snav-copy">
            <span class="snav-title">{app.t(t.label)}</span>
            <span class="snav-sub">{app.t(t.sub)}</span>
          </span>
        </button>
      {/each}
    </nav>

    <section class="settings-content stack" style="gap:16px">
      {#if tab === 'general'}
        <div class="card stack" style="gap:16px">
          <div>
            <h2 class="section-title">
              <span class="accent-ico"><Icon name="sun" size={15} /></span>
              {app.t('set_appearance_title')}
            </h2>
            <p class="card-desc">{app.t('set_appearance_desc')}</p>
          </div>

          <div class="grid-2">
            <div class="field">
              <label for="set-theme">{app.t('theme')}</label>
              <div class="seg-control" id="set-theme" role="group" aria-label={app.t('theme')}>
                {#each themeOptions as opt (opt.id)}
                  <button
                    type="button"
                    class={['seg-option', { active: app.theme === opt.id }]}
                    onclick={() => app.setTheme(opt.id)}
                  >
                    <Icon name={opt.icon} size={13} />
                    {app.t(opt.label)}
                  </button>
                {/each}
              </div>
            </div>

            <div class="field">
              <label for="set-lang">{app.t('language')}</label>
              <div class="seg-control" id="set-lang" role="group" aria-label={app.t('language')}>
                {#each (['ru', 'en'] as Lang[]) as l (l)}
                  <button
                    type="button"
                    class={['seg-option', { active: app.lang === l }]}
                    onclick={() => app.setLang(l)}
                  >
                    {l === 'ru' ? 'Русский' : 'English'}
                  </button>
                {/each}
              </div>
            </div>
          </div>

          <label class="row" style="gap:8px;cursor:pointer;font-size:13px;color:var(--fg-secondary);user-select:none">
            <input
              type="checkbox"
              style="accent-color:var(--accent);width:15px;height:15px"
              checked={app.showHints}
              onchange={(e) => app.setShowHints((e.currentTarget as HTMLInputElement).checked)}
            />
            <span>
              {app.lang === 'ru'
                ? 'Показывать всплывающие подсказки (?) в интерфейсе и формах (справочник всегда доступен по клавише ?)'
                : 'Show floating (?) help tooltips across forms and cards (press ? anytime for the Quick Guide)'}
            </span>
          </label>
        </div>

        <SettingsDomain onPublicURLUpdated={(url) => (publicBaseUrl = url)} />

        <form class="card stack" style="gap:14px" onsubmit={saveGeneral}>
          <div>
            <h2 class="section-title">
              <span class="accent-ico"><Icon name="link" size={15} /></span>
              {app.t('set_public_title')}
            </h2>
            <p class="card-desc">{app.t('set_public_desc')}</p>
          </div>

          <div class="field" style="max-width:520px">
            <label for="set-puburl">{app.t('public_url')}</label>
            <input
              id="set-puburl"
              class="input mono"
              bind:value={publicBaseUrl}
              placeholder="https://vpn.example.com"
            />
          </div>

          <div class="card-footer">
            <button type="submit" class="btn btn-primary" disabled={busy}>{app.t('save')}</button>
          </div>
        </form>
      {:else if tab === 'security'}
        <SettingsSecurity />
      {:else if tab === 'bot'}
        <SettingsBot />
      {:else if tab === 'updates'}
        <SettingsUpdates />
      {:else if tab === 'maintenance'}
        <SettingsOps mode="maintenance" />
      {:else}
        <SettingsOps mode="audit" />
      {/if}
    </section>
  </div>
</div>

<style>
  .settings-layout {
    display: flex;
    flex-direction: column;
    gap: 16px;
  }

  .settings-nav {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }

  .snav-item {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 7px 12px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border);
    background: var(--bg-card);
    color: var(--fg-secondary);
    font-size: 13px;
    font-weight: 500;
    cursor: pointer;
    text-align: left;
    transition: background 130ms ease, border-color 130ms ease, color 130ms ease;
  }

  .snav-item:hover {
    color: var(--fg-primary);
    border-color: var(--border-strong);
    background: var(--bg-elevated);
  }

  .snav-item.active {
    background: var(--accent-soft);
    border-color: var(--accent);
    color: var(--accent);
  }

  .snav-ico {
    display: inline-flex;
    flex-shrink: 0;
  }

  .snav-copy {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .snav-title {
    font-weight: 600;
    line-height: 1.25;
  }

  .snav-sub {
    display: none;
    font-size: 11.5px;
    font-weight: 400;
    color: var(--fg-muted);
    line-height: 1.3;
    margin-top: 2px;
  }

  .settings-content {
    min-width: 0;
    max-width: 840px;
    width: 100%;
  }

  .accent-ico {
    color: var(--accent);
    display: inline-flex;
  }

  @media (min-width: 900px) {
    .settings-layout {
      display: grid;
      grid-template-columns: 236px minmax(0, 1fr);
      gap: 20px;
      align-items: start;
    }

    .settings-nav {
      flex-direction: column;
      flex-wrap: nowrap;
      position: sticky;
      top: 16px;
      gap: 6px;
    }

    .snav-item {
      width: 100%;
      padding: 10px 12px;
      align-items: flex-start;
      background: transparent;
      border-color: transparent;
    }

    .snav-item:hover {
      background: var(--bg-card);
      border-color: var(--border);
    }

    .snav-item.active {
      background: var(--bg-card);
      border-color: var(--accent);
      box-shadow: inset 3px 0 0 var(--accent);
    }

    .snav-ico {
      margin-top: 2px;
    }

    .snav-sub {
      display: block;
    }
  }
</style>
