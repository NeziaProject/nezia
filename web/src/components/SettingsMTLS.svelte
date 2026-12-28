<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { MTLSSettings } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';

  let info = $state<MTLSSettings | null>(null);
  let enabled = $state(false);
  let addrInput = $state(':8443');
  let busy = $state(false);
  let restarting = $state(false);

  const ru = $derived(app.lang === 'ru');

  async function load(): Promise<void> {
    try {
      const res = await api.getMTLSSettings();
      info = res;
      enabled = Boolean(res.configured_addr || res.enabled);
      addrInput = res.configured_addr || res.active_addr || ':8443';
    } catch {
      // ignore initial error
    }
  }

  $effect(() => {
    void load();
  });

  async function waitForRestart(): Promise<void> {
    restarting = true;
    for (let i = 0; i < 18; i++) {
      await new Promise((r) => setTimeout(r, 1000));
      try {
        await api.getMTLSSettings();
        restarting = false;
        await load();
        app.toast(ru ? 'Fleet mTLS обновлён и перезапущен' : 'Fleet mTLS updated and restarted');
        return;
      } catch {
        // still restarting
      }
    }
    restarting = false;
    await load();
  }

  async function save(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    busy = true;
    try {
      const res = await api.putMTLSSettings({ enabled, addr: enabled ? addrInput.trim() || ':8443' : '' });
      if (res.restart_scheduled) {
        app.toast(ru ? 'Сохранено. Перезапускаем Control Plane…' : 'Saved. Restarting Control Plane…', 'info');
        void waitForRestart();
      } else {
        app.toast(app.t('saved'));
        await load();
      }
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed to update Fleet mTLS', 'err');
    } finally {
      busy = false;
    }
  }
</script>

<form class="card stack" style="gap:14px" onsubmit={save}>
  <div class="card-head">
    <div>
      <h2 class="section-title">
        <span class="accent-ico"><Icon name="shield" size={15} /></span>
        {ru ? 'Fleet mTLS (:8443) — канал удалённых агентов' : 'Fleet mTLS (:8443) — Remote Agent Channel'}
        <HelpTip topic="fleet_mtls" />
      </h2>
      <p class="card-desc">
        {ru
          ? 'Выделенный TLS 1.3 mTLS порт для pull-only агентов (/agent/v1), защищённый nftables source-IP allowlist (table inet nezia_mtls).'
          : 'Dedicated TLS 1.3 mTLS listener for pull-only agents (/agent/v1), protected by nftables source-IP allowlist (table inet nezia_mtls).'}
      </p>
    </div>
    <span class={['badge', { 'badge-ok': info?.enabled, 'badge-warn': !info?.enabled }]}>
      {info?.enabled ? `Active ${info.active_addr}` : ru ? 'Выключен' : 'Disabled'}
    </span>
  </div>

  {#if info?.managed_by_env}
    <div class="alert-warn">
      <Icon name="lock" size={14} />
      <span>
        {ru
          ? 'Адрес зафиксирован через NEZIA_MTLS_ADDR в /etc/nezia/serve.env. Уберите его там, чтобы управлять из WebUI.'
          : 'Bind address is pinned by NEZIA_MTLS_ADDR in /etc/nezia/serve.env. Remove it there to manage from WebUI.'}
      </span>
    </div>
  {/if}

  <div class="grid-2">
    <label class="row" style="gap:8px;font-size:13px;cursor:pointer">
      <input type="checkbox" bind:checked={enabled} disabled={info?.managed_by_env || busy || restarting} />
      <span>
        <strong>{ru ? 'Включить Fleet mTLS listener' : 'Enable Fleet mTLS listener'}</strong>
      </span>
    </label>

    <div class="field">
      <label for="mtls-addr">{ru ? 'Адрес прослушивания' : 'Listen Address'}</label>
      <input
        id="mtls-addr"
        class="input mono"
        bind:value={addrInput}
        disabled={!enabled || info?.managed_by_env || busy || restarting}
        placeholder=":8443"
      />
    </div>
  </div>

  {#if info?.recommended_url}
    <div class="surface row-between" style="padding:9px 11px;gap:8px;flex-wrap:wrap">
      <div class="stack" style="gap:2px">
        <span class="subtle" style="font-size:11px">{ru ? 'Рекомендуемый адрес для удалённых агентов:' : 'Recommended remote agent URL:'}</span>
        <code class="mono" style="font-size:12.5px">{info.recommended_url}</code>
      </div>
      <button
        type="button"
        class="btn btn-sm"
        onclick={async () => {
          if (info?.recommended_url && (await copyText(info.recommended_url))) app.toast(app.t('copied'));
        }}
      >
        <Icon name="copy" size={12} />
        {app.t('copy')}
      </button>
    </div>
  {/if}

  {#if info && ((info.allowed_ips?.length ?? 0) > 0 || (info.cert_sans?.length ?? 0) > 0)}
    <div class="grid-2" style="font-size:12px">
      <div class="surface stack" style="gap:4px;padding:9px 11px">
        <span class="subtle">{ru ? 'Allowlist (table inet nezia_mtls):' : 'Allowlist (table inet nezia_mtls):'}</span>
        <span class="mono">
          {(info.allowed_ips ?? []).length > 0 ? info.allowed_ips!.join(', ') : ru ? 'Только lo + awg*' : 'lo + awg* only'}
        </span>
      </div>
      <div class="surface stack" style="gap:4px;padding:9px 11px">
        <span class="subtle">{ru ? 'SAN сертификата:' : 'Server Cert SANs:'}</span>
        <span class="mono">{(info.cert_sans ?? []).join(', ') || '—'}</span>
      </div>
    </div>
  {/if}

  <div class="card-footer">
    <button type="submit" class="btn btn-primary btn-sm" disabled={info?.managed_by_env || busy || restarting}>
      {#if restarting}
        {ru ? 'Перезапуск Control Plane…' : 'Restarting Control Plane…'}
      {:else if busy}
        {ru ? 'Сохранение…' : 'Saving…'}
      {:else}
        <Icon name="check" size={13} />
        {ru ? 'Применить и перезапустить' : 'Apply & Restart'}
      {/if}
    </button>
  </div>
</form>

<style>
  .accent-ico {
    color: var(--accent);
    display: inline-flex;
  }
</style>
