<script lang="ts">
  import { renderQrSvgDataUrl } from '../lib/amneziaQr';
  import { api, ApiError } from '../lib/api';
  import { copyText, formatRelativeTime, summarizeUserAgent } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { WebSession } from '../lib/types';
  import Icon from './Icon.svelte';
  import SettingsMTLS from './SettingsMTLS.svelte';

  let sessions = $state<WebSession[]>([]);
  let currentId = $state('');
  let tgIdInput = $state(app.admin?.telegram_id ? String(app.admin.telegram_id) : '');
  let totpSecret = $state('');
  let totpQr = $state('');
  let totpCode = $state('');
  let busyTg = $state(false);

  async function load(): Promise<void> {
    try {
      const res = await api.listSessions();
      sessions = res.sessions ?? [];
      currentId = res.current_id;
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  $effect(() => {
    void load();
  });

  async function saveTelegramId(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    const trimmed = tgIdInput.trim();
    let num: number | null = null;
    if (trimmed !== '') {
      if (!/^\d+$/.test(trimmed)) {
        app.toast(
          app.lang === 'ru'
            ? 'Telegram ID должен содержать только цифры'
            : 'Telegram ID must be a positive numeric ID',
          'err'
        );
        return;
      }
      const parsed = Number(trimmed);
      if (!Number.isSafeInteger(parsed) || parsed <= 0) {
        app.toast(app.lang === 'ru' ? 'Некорректный Telegram ID' : 'Invalid Telegram ID', 'err');
        return;
      }
      num = parsed;
    }
    busyTg = true;
    try {
      const res = await api.patchMe(num);
      app.admin = res.admin;
      app.toast(app.t('saved'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busyTg = false;
    }
  }

  async function startTotp(): Promise<void> {
    try {
      const res = await api.totpEnroll();
      totpSecret = res.secret;
      totpQr = await renderQrSvgDataUrl(res.otpauth_uri);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  async function enableTotp(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    try {
      await api.totpEnable(totpCode.trim());
      if (app.admin) app.admin = { ...app.admin, totp_enabled: true };
      totpSecret = '';
      totpQr = '';
      totpCode = '';
      app.toast(app.t('saved'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Invalid code', 'err');
    }
  }

  async function disableTotp(): Promise<void> {
    await api.totpDisable();
    if (app.admin) app.admin = { ...app.admin, totp_enabled: false };
    app.toast(app.t('saved'));
  }

  async function revokeSession(id: string): Promise<void> {
    await api.deleteSession(id);
    void load();
  }

  async function revokeAll(): Promise<void> {
    await api.deleteAllSessions();
    await app.logout();
  }

  const jumpCmd = 'ssh -J root@<RU-RELAY-IP> -L 8000:127.0.0.1:8000 root@<EXIT-SERVER-IP>';

  async function copyJumpCmd(): Promise<void> {
    if (await copyText(jumpCmd)) app.toast(app.t('copied'));
  }
</script>

<div class="stack" style="gap:16px">
  <SettingsMTLS />
  <div class="grid-2">
    <form class="card stack card-stretch" onsubmit={saveTelegramId}>
      <div>
        <h2 class="section-title">
          <span class="accent-ico"><Icon name="bot" size={15} /></span>
          {app.t('tg_link_title')}
        </h2>
        <p class="card-desc">{app.t('tg_link_desc')}</p>
      </div>
      <div class="field">
        <label for="adm-tg">{app.t('tg_link_label')}</label>
        <input id="adm-tg" class="input mono" bind:value={tgIdInput} placeholder="123456789" />
      </div>
      <div class="card-footer" style="margin-top:auto">
        <button type="submit" class="btn btn-primary btn-sm" disabled={busyTg}>{app.t('save')}</button>
      </div>
    </form>

    <div class="card stack card-stretch">
      <div class="card-head">
        <div>
          <h2 class="section-title">
            <span class="accent-ico"><Icon name="lock" size={15} /></span>
            TOTP 2FA
          </h2>
          <p class="card-desc">{app.t('totp_desc')}</p>
        </div>
        <span class={['badge', { 'badge-ok': app.admin?.totp_enabled }]}>
          {app.admin?.totp_enabled ? app.t('totp_enabled_badge') : app.t('totp_disabled_badge')}
        </span>
      </div>

      {#if app.admin?.totp_enabled}
        <div class="card-footer" style="margin-top:auto">
          <button type="button" class="btn btn-danger btn-sm" onclick={disableTotp}>{app.t('totp_disable')}</button>
        </div>
      {:else if !totpSecret}
        <div class="card-footer" style="margin-top:auto">
          <button type="button" class="btn btn-primary btn-sm" onclick={startTotp}>{app.t('totp_enroll')}</button>
        </div>
      {:else}
        <div class="stack" style="align-items:flex-start;gap:10px">
          {#if totpQr}
            <div class="qr-box">
              <img src={totpQr} alt="TOTP QR" width="160" height="160" />
            </div>
          {/if}
          <pre class="code-box" style="width:100%">{totpSecret}</pre>
          <form class="row" style="width:100%" onsubmit={enableTotp}>
            <input class="input mono" bind:value={totpCode} placeholder="123456" maxlength="6" required />
            <button type="submit" class="btn btn-primary btn-sm">{app.t('save')}</button>
          </form>
        </div>
      {/if}
    </div>
  </div>

  <div class="card stack" style="gap:14px">
    <div class="card-head">
      <div>
        <h2 class="section-title">
          <span class="accent-ico"><Icon name="activity" size={15} /></span>
          {app.t('sessions_title')}
          <span class="badge mono">{sessions.length}</span>
        </h2>
        <p class="card-desc">{app.t('sessions_desc')}</p>
      </div>
      <button type="button" class="btn btn-sm btn-danger" onclick={revokeAll}>{app.t('revoke_all')}</button>
    </div>

    <div class="table-wrap">
      <table class="data-table">
        <thead>
          <tr>
            <th>IP</th>
            <th>{app.lang === 'ru' ? 'Клиент' : 'Client'}</th>
            <th>{app.lang === 'ru' ? 'Активность' : 'Last Seen'}</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {#each sessions as s (s.id)}
            <tr>
              <td class="mono">
                {s.ip_address}
                {#if s.id === currentId}
                  <span class="badge badge-ok" style="margin-left:6px">{app.lang === 'ru' ? 'текущая' : 'current'}</span>
                {/if}
              </td>
              <td title={s.user_agent}>
                <span class="muted">{summarizeUserAgent(s.user_agent)}</span>
              </td>
              <td class="mono muted">{formatRelativeTime(s.last_seen, app.lang)}</td>
              <td style="text-align:right">
                {#if s.id !== currentId}
                  <button type="button" class="btn btn-sm btn-danger" onclick={() => revokeSession(s.id)}>
                    {app.lang === 'ru' ? 'Завершить' : 'Revoke'}
                  </button>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <details class="card recovery-details">
    <summary class="recovery-summary">
      <span class="section-title">
        <span class="accent-ico"><Icon name="shield" size={15} /></span>
        {app.t('recovery_title')}
      </span>
      <span class="muted chevron-ico"><Icon name="chevron" size={15} /></span>
    </summary>
    <div class="stack" style="margin-top:12px;gap:10px;font-size:12.5px">
      <p class="muted" style="margin:0">{app.t('recovery_desc')}</p>
      <div class="surface stack" style="gap:8px">
        <span>{app.t('recovery_jump')}</span>
        <pre class="code-box">{jumpCmd}</pre>
        <div>
          <button type="button" class="btn btn-sm" onclick={copyJumpCmd}>
            <Icon name="copy" size={13} />
            {app.t('copy')}
          </button>
        </div>
      </div>
      <div class="grid-2">
        <div class="surface">{app.t('recovery_vnc')}</div>
        <div class="surface">{app.t('recovery_prevent')}</div>
      </div>
    </div>
  </details>
</div>

<style>
  .accent-ico {
    color: var(--accent);
    display: inline-flex;
  }

  .card-stretch {
    height: 100%;
  }

  .qr-box {
    background: #fff;
    padding: 8px;
    border-radius: 10px;
  }

  .recovery-summary {
    list-style: none;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    cursor: pointer;
    user-select: none;
  }

  .recovery-summary::-webkit-details-marker {
    display: none;
  }

  .chevron-ico {
    display: inline-flex;
    transition: transform 150ms ease;
  }

  .recovery-details[open] .chevron-ico {
    transform: rotate(90deg);
  }
</style>
