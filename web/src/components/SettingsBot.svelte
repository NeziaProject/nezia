<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type { BotStatus } from '../lib/types';
  import Icon from './Icon.svelte';

  let status = $state<BotStatus>({ enabled: false, running: false });
  let enabled = $state(false);
  let token = $state('');
  let adminIds = $state('');
  let alertsEnabled = $state(true);
  let showToken = $state(false);
  let busy = $state(false);

  async function load(): Promise<void> {
    try {
      const [sRes, bRes] = await Promise.all([api.listSettings(), api.botStatus()]);
      const map = sRes.settings ?? {};
      enabled = map['telegram_bot_enabled'] === 'true';
      token = map['telegram_bot_token'] ?? '';
      adminIds = map['telegram_bot_admin_ids'] ?? '';
      alertsEnabled = map['telegram_bot_alerts_enabled'] !== 'false';
      status = bRes;
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  $effect(() => {
    void load();
  });

  async function submit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    busy = true;
    try {
      await api.updateSettings({
        telegram_bot_enabled: enabled ? 'true' : 'false',
        telegram_bot_token: token.trim(),
        telegram_bot_admin_ids: adminIds.trim(),
        telegram_bot_alerts_enabled: alertsEnabled ? 'true' : 'false',
      });
      app.toast(app.t('saved'));
      setTimeout(() => void load(), 600);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Save failed', 'err');
    } finally {
      busy = false;
    }
  }
</script>

<form class="stack" style="gap:16px" onsubmit={submit}>
  <div class="card stack" style="gap:14px">
    <div class="card-head">
      <div class="row" style="gap:10px;flex-wrap:wrap">
        <span class="status-dot" class:ok={status.running} class:warn={status.enabled && !status.running}></span>
        <h2 class="section-title">{app.t('tab_bot')}</h2>
        <span class="badge" class:badge-ok={status.running} class:badge-warn={status.enabled && !status.running}>
          {status.running ? app.t('bot_running') : app.t('bot_stopped')}
        </span>
        {#if status.bot_username}
          <span class="badge badge-accent mono">@{status.bot_username}</span>
        {/if}
      </div>
      <button type="button" class="btn btn-sm" onclick={() => void load()}>
        <Icon name="refresh" size={13} />
        {app.t('refresh')}
      </button>
    </div>

    {#if status.last_error}
      <div class="alert-warn">
        <span style="margin-top:1px;display:inline-flex"><Icon name="warn" size={14} /></span>
        <span class="mono">{status.last_error}</span>
      </div>
    {/if}

    <label class="switch-row">
      <span class="switch-meta">
        <span class="switch-title">{app.t('bot_enabled')}</span>
        <span class="switch-sub">{app.t('bot_enabled_desc')}</span>
      </span>
      <input class="switch" type="checkbox" bind:checked={enabled} />
    </label>
  </div>

  <div class="card stack" style="gap:14px">
    <div class="grid-2">
      <div class="field">
        <label for="bot-tok">{app.t('bot_token')}</label>
        <div class="row">
          <input
            id="bot-tok"
            class="input mono"
            type={showToken ? 'text' : 'password'}
            bind:value={token}
            placeholder="123456:ABC..."
            autocomplete="off"
          />
          <button
            type="button"
            class="btn btn-sm"
            onclick={() => (showToken = !showToken)}
          >
            {showToken ? (app.lang === 'ru' ? 'Скрыть' : 'Hide') : (app.lang === 'ru' ? 'Показать' : 'Show')}
          </button>
        </div>
        <span class="field-hint">{app.t('bot_token_hint')}</span>
      </div>

      <div class="field">
        <label for="bot-adm">{app.t('bot_admins')}</label>
        <input id="bot-adm" class="input mono" bind:value={adminIds} placeholder="1001, 1002" />
        <span class="field-hint">{app.t('bot_admins_hint')}</span>
      </div>
    </div>

    <label class="switch-row">
      <span class="switch-meta">
        <span class="switch-title">{app.t('bot_alerts')}</span>
        <span class="switch-sub">{app.t('bot_alerts_desc')}</span>
      </span>
      <input class="switch" type="checkbox" bind:checked={alertsEnabled} />
    </label>

    <div class="card-footer">
      <button type="submit" class="btn btn-primary" disabled={busy}>{app.t('save')}</button>
    </div>
  </div>
</form>
