<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { formatBytes, formatRelativeTime, shortId } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { AuditLog, BackupFileInfo, BackupManifest, FleetEvent } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import SettingsRebindCP from './SettingsRebindCP.svelte';
  import SettingsS3Backup from './SettingsS3Backup.svelte';

  interface Props {
    mode: 'maintenance' | 'audit';
  }

  let { mode }: Props = $props();

  let events = $state<FleetEvent[]>([]);
  let logs = $state<AuditLog[]>([]);
  let backups = $state<BackupFileInfo[]>([]);
  let actionFilter = $state('');
  let exportPass = $state('');
  let restorePass = $state('');
  let restoreFile = $state<File | null>(null);
  let verifiedMan = $state<BackupManifest | null>(null);
  let confirmRestore = $state(false);
  let busy = $state(false);

  let auditReqSeq = 0;
  let lastLoadedMode: 'maintenance' | 'audit' | null = null;

  async function loadAudit(filter: string): Promise<void> {
    const seq = ++auditReqSeq;
    try {
      const res = await api.listAuditLogs(filter);
      if (seq !== auditReqSeq) return;
      logs = res.logs ?? [];
    } catch (err) {
      if (seq !== auditReqSeq) return;
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  async function load(): Promise<void> {
    try {
      if (mode === 'maintenance') {
        const [evRes, bkRes] = await Promise.all([api.listEvents(40), api.listBackups()]);
        events = evRes.events ?? [];
        backups = bkRes.backups ?? [];
      } else {
        await loadAudit(actionFilter.trim());
      }
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  $effect(() => {
    const curMode = mode;
    if (curMode === 'maintenance') {
      lastLoadedMode = curMode;
      void load();
      return;
    }
    const filter = actionFilter.trim();
    if (lastLoadedMode !== 'audit') {
      lastLoadedMode = 'audit';
      void loadAudit(filter);
      return;
    }
    const timer = setTimeout(() => void loadAudit(filter), 250);
    return () => clearTimeout(timer);
  });

  async function exportFullBackup(): Promise<void> {
    busy = true;
    try {
      const { blob, filename } = await api.exportBackup(exportPass.trim());
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = filename;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      exportPass = '';
      app.toast(app.lang === 'ru' ? `Бэкап сохранён: ${filename}` : `Backup downloaded: ${filename}`);
      await load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Export failed', 'err');
    } finally {
      busy = false;
    }
  }

  function onPickFile(ev: Event): void {
    const input = ev.currentTarget as HTMLInputElement;
    restoreFile = input.files?.[0] ?? null;
    verifiedMan = null;
    confirmRestore = false;
  }

  async function verifySelected(): Promise<void> {
    if (!restoreFile) return;
    busy = true;
    verifiedMan = null;
    confirmRestore = false;
    try {
      const res = await api.verifyBackup(restoreFile, restorePass.trim());
      verifiedMan = res.manifest;
      app.toast(app.lang === 'ru' ? 'SHA-256 и целостность SQLite подтверждены' : 'SHA-256 & SQLite integrity verified');
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Verification failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function applyRestore(): Promise<void> {
    if (!restoreFile || !verifiedMan) return;
    busy = true;
    try {
      const res = await api.restoreBackup(restoreFile, restorePass.trim());
      app.toast(
        res.restarting
          ? (app.lang === 'ru' ? 'Восстановлено! Перезапуск Control Plane...' : 'Restored! Restarting Control Plane...')
          : (app.lang === 'ru' ? 'Данные восстановлены' : 'Backup restored'),
      );
      restoreFile = null;
      restorePass = '';
      verifiedMan = null;
      confirmRestore = false;
      if (res.restarting) {
        setTimeout(() => window.location.reload(), 2500);
      }
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Restore failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function removeBackup(name: string): Promise<void> {
    busy = true;
    try {
      await api.deleteBackup(name);
      await load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Delete failed', 'err');
    } finally {
      busy = false;
    }
  }
</script>

{#if mode === 'maintenance'}
  <div class="stack" style="gap:16px">
    <!-- Industrial Full Backup & Restore Grid -->
    <div class="backup-grid">
      <div class="card stack" style="gap:12px">
        <div>
          <h2 class="section-title">
            <span class="accent-ico"><Icon name="disk" size={15} /></span>
            {app.lang === 'ru' ? 'Полный бэкап (перенос и DR)' : 'Full Control Plane Backup'}
            <HelpTip topic="backup_encryption" />
          </h2>
          <p class="card-desc">
            {app.lang === 'ru'
              ? 'Единый переносимый бандл: горячий снимок SQLite (VACUUM INTO), master.key, mTLS PKI и манифест SHA-256.'
              : 'Portable bundle: online SQLite snapshot (VACUUM INTO), master.key, mTLS PKI, and SHA-256 manifest.'}
          </p>
        </div>

        <div class="field">
          <label for="bk-exp-pass">
            {app.lang === 'ru' ? 'Пароль шифрования Argon2id + AES-256-GCM (рекомендуется)' : 'Encryption passphrase Argon2id + AES-256-GCM (recommended)'}
          </label>
          <input
            id="bk-exp-pass"
            type="password"
            class="input"
            autocomplete="new-password"
            bind:value={exportPass}
            placeholder={app.lang === 'ru' ? 'Оставьте пустым для обычного .tar.gz' : 'Leave empty for unencrypted .tar.gz'}
          />
          <span class="field-hint">
            {app.lang === 'ru'
              ? 'С паролем файл .nezia-backup.enc безопасно хранить в облаке или Telegram.'
              : 'With a passphrase, .nezia-backup.enc is safe to store in cloud storage or Telegram.'}
          </span>
        </div>

        <div class="row" style="justify-content:flex-start">
          <button type="button" class="btn btn-primary" disabled={busy} onclick={exportFullBackup}>
            <Icon name="download" size={14} />
            {app.lang === 'ru' ? 'Скачать полный бэкап' : 'Download Full Backup'}
          </button>
        </div>
      </div>

      <div class="card stack" style="gap:12px">
        <div>
          <h2 class="section-title">
            <span class="accent-ico"><Icon name="refresh" size={15} /></span>
            {app.lang === 'ru' ? 'Восстановление / Переезд' : 'Verify & Restore'}
          </h2>
          <p class="card-desc">
            {app.lang === 'ru'
              ? 'Перед заменой проверяется SHA-256 всех файлов и целостность SQLite, а текущее состояние сохраняется в pre-restore.'
              : 'Verifies every file SHA-256 and SQLite integrity_check before touching live state, with an automatic pre-restore snapshot.'}
          </p>
        </div>

        <div class="field">
          <label for="bk-file">{app.lang === 'ru' ? 'Файл бэкапа (.tar.gz / .nezia-backup.enc)' : 'Backup file (.tar.gz / .nezia-backup.enc)'}</label>
          <input id="bk-file" type="file" class="input" accept=".gz,.enc" onchange={onPickFile} />
        </div>

        <div class="field">
          <label for="bk-res-pass">{app.lang === 'ru' ? 'Пароль (если файл .enc)' : 'Passphrase (if encrypted .enc)'}</label>
          <input id="bk-res-pass" type="password" class="input" autocomplete="off" bind:value={restorePass} placeholder="••••••••••••" />
        </div>

        {#if verifiedMan}
          <div class="verify-box">
            <div class="row-between">
              <strong style="color:var(--ok);font-size:12.5px">
                ✓ {app.lang === 'ru' ? 'Целостность подтверждена' : 'Integrity verified'}
              </strong>
              <span class="badge mono">{verifiedMan.nezia_version || 'nezia'}</span>
            </div>
            <div class="mono muted" style="font-size:11.5px;margin-top:4px">
              {new Date(verifiedMan.created_at).toLocaleString()} · {Object.keys(verifiedMan.files ?? {}).length} files
              {#if verifiedMan.nodes_count !== undefined}
                · {verifiedMan.nodes_count} nodes · {verifiedMan.peers_count ?? 0} peers
              {/if}
            </div>
          </div>
        {/if}

        <div class="row" style="gap:8px;flex-wrap:wrap">
          <button type="button" class="btn" disabled={busy || !restoreFile} onclick={verifySelected}>
            <Icon name="shield" size={14} />
            {app.lang === 'ru' ? 'Проверить' : 'Verify'}
          </button>
          {#if verifiedMan && !confirmRestore}
            <button type="button" class="btn btn-danger" disabled={busy} onclick={() => (confirmRestore = true)}>
              {app.lang === 'ru' ? 'Восстановить' : 'Restore'}
            </button>
          {:else if verifiedMan && confirmRestore}
            <button type="button" class="btn btn-danger" disabled={busy} onclick={applyRestore}>
              {app.lang === 'ru' ? 'Подтвердить восстановление и рестарт' : 'Confirm Restore & Restart'}
            </button>
          {/if}
        </div>
      </div>
    </div>

    <!-- S3-Compatible Off-Site Backups -->
    <SettingsS3Backup onuploaded={() => void load()} />

    <!-- Zero-SSH Control Plane Migration -->
    <SettingsRebindCP />

    <!-- Local Backups History -->
    {#if backups.length > 0}
      <div class="card stack" style="gap:10px">
        <div class="card-head">
          <h2 class="section-title">
            <span class="accent-ico"><Icon name="disk" size={15} /></span>
            {app.lang === 'ru' ? 'Локальные копии на сервере' : 'Local Server Backups'}
            <span class="badge mono">{backups.length}</span>
          </h2>
          <span class="mono muted" style="font-size:11.5px">
            {app.lang === 'ru' ? 'Хранятся последние 10 + pre-restore' : 'Auto-rotates last 10 + pre-restore'}
          </span>
        </div>
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>{app.lang === 'ru' ? 'Файл' : 'File'}</th>
                <th>{app.lang === 'ru' ? 'Защита' : 'Security'}</th>
                <th>{app.lang === 'ru' ? 'Размер' : 'Size'}</th>
                <th>{app.lang === 'ru' ? 'Создан' : 'Created'}</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {#each backups as b (b.name)}
                <tr>
                  <td class="mono" style="font-size:12px">{b.name}</td>
                  <td>
                    <span class={['badge', { 'badge-ok': b.encrypted, 'badge-warn': !b.encrypted }]}>
                      {b.encrypted ? 'AES-256-GCM' : 'Plain'}
                    </span>
                  </td>
                  <td class="mono muted">{formatBytes(b.size_bytes)}</td>
                  <td class="mono muted">{formatRelativeTime(b.created_at, app.lang)}</td>
                  <td style="text-align:right;white-space:nowrap">
                    <a class="btn btn-sm" href={`/api/v1/maintenance/backups/${encodeURIComponent(b.name)}`} download>
                      <Icon name="download" size={12} />
                    </a>
                    <button type="button" class="btn btn-sm btn-danger" disabled={busy} onclick={() => void removeBackup(b.name)}>
                      ×
                    </button>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </div>
    {/if}

    <div class="card stack" style="gap:14px">
      <div class="card-head">
        <h2 class="section-title">
          <span class="accent-ico"><Icon name="activity" size={15} /></span>
          {app.t('events_title')}
          <span class="badge mono">{events.length}</span>
        </h2>
        <button type="button" class="btn btn-sm" onclick={() => void load()}>
          <Icon name="refresh" size={13} />
          {app.t('refresh')}
        </button>
      </div>

      {#if events.length === 0}
        <p class="muted" style="margin:8px 0;font-size:13px">{app.t('events_empty')}</p>
      {:else}
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>{app.lang === 'ru' ? 'Уровень' : 'Level'}</th>
                <th>{app.lang === 'ru' ? 'Тип' : 'Kind'}</th>
                <th>{app.lang === 'ru' ? 'Сообщение' : 'Message'}</th>
                <th>{app.lang === 'ru' ? 'Время' : 'Time'}</th>
              </tr>
            </thead>
            <tbody>
              {#each events as ev (ev.id)}
                <tr>
                  <td>
                    <span class={['badge', { 'badge-ok': ev.severity === 'info', 'badge-warn': ev.severity === 'warn', 'badge-err': ev.severity === 'crit' }]}>
                      {ev.severity}
                    </span>
                  </td>
                  <td class="mono">{ev.kind}</td>
                  <td>{ev.message}</td>
                  <td class="mono muted">{formatRelativeTime(ev.created_at, app.lang)}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </div>
  </div>
{:else}
  <div class="card stack" style="gap:14px">
    <div class="card-head">
      <h2 class="section-title">
        <span class="accent-ico"><Icon name="terminal" size={15} /></span>
        {app.t('tab_audit')}
        <span class="badge mono">{logs.length}</span>
      </h2>
      <form
        class="row"
        onsubmit={(e) => {
          e.preventDefault();
          void load();
        }}
      >
        <input class="input" style="max-width:260px" bind:value={actionFilter} placeholder={app.t('audit_filter_placeholder')} />
        <button type="submit" class="btn btn-sm">
          <Icon name="search" size={13} />
          {app.lang === 'ru' ? 'Найти' : 'Filter'}
        </button>
      </form>
    </div>

    {#if logs.length === 0}
      <p class="muted" style="margin:8px 0;font-size:13px">{app.t('audit_empty')}</p>
    {:else}
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>{app.lang === 'ru' ? 'Действие' : 'Action'}</th>
              <th>{app.lang === 'ru' ? 'Контур' : 'Contour'}</th>
              <th>{app.lang === 'ru' ? 'Инициатор' : 'Actor'}</th>
              <th>{app.lang === 'ru' ? 'Цель' : 'Target'}</th>
              <th>{app.lang === 'ru' ? 'Время' : 'Time'}</th>
            </tr>
          </thead>
          <tbody>
            {#each logs as item (item.id)}
              <tr>
                <td class="mono"><strong>{item.action}</strong></td>
                <td><span class="badge">{item.contour || 'web'}</span></td>
                <td class="mono muted">{shortId(item.actor_id)}</td>
                <td class="mono muted">{item.target_id ? shortId(item.target_id) : '—'}</td>
                <td class="mono muted">{formatRelativeTime(item.created_at, app.lang)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </div>
{/if}

<style>
  .backup-grid {
    display: grid;
    grid-template-columns: 1fr;
    gap: 14px;
  }
  .verify-box {
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid rgba(16, 185, 129, 0.4);
    background: rgba(16, 185, 129, 0.08);
  }
  @media (min-width: 900px) {
    .backup-grid {
      grid-template-columns: 1fr 1fr;
    }
  }
</style>
