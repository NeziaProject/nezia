<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { formatBytes, formatRelativeTime } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { S3BackupSettings } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';

  interface Props {
    onuploaded?: () => void;
  }

  let { onuploaded }: Props = $props();

  let enabled = $state(false);
  let endpoint = $state('');
  let region = $state('us-east-1');
  let bucket = $state('');
  let prefix = $state('nezia-backups');
  let accessKeyId = $state('');
  let secretKey = $state('');
  let hasSecretKey = $state(false);
  let pathStyle = $state(true);
  let schedule = $state<'off' | 'daily' | 'weekly'>('daily');
  let keepLast = $state(14);
  let passphrase = $state('');
  let hasPassphrase = $state(false);
  let clearPassphrase = $state(false);
  let lastAt = $state('');
  let lastKey = $state('');
  let lastError = $state('');
  let busy = $state(false);
  let testing = $state(false);
  let uploading = $state(false);

  function applyView(v: S3BackupSettings): void {
    enabled = v.enabled;
    endpoint = v.endpoint || '';
    region = v.region || 'us-east-1';
    bucket = v.bucket || '';
    prefix = v.prefix || '';
    accessKeyId = v.access_key_id || '';
    hasSecretKey = v.has_secret_key;
    pathStyle = v.path_style;
    schedule = v.schedule || 'off';
    keepLast = v.keep_last || 10;
    hasPassphrase = v.has_passphrase;
    lastAt = v.last_at || '';
    lastKey = v.last_key || '';
    lastError = v.last_error || '';
    secretKey = '';
    passphrase = '';
    clearPassphrase = false;
  }

  async function load(): Promise<void> {
    try {
      applyView(await api.getS3Backup());
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed to load S3 settings', 'err');
    }
  }

  $effect(() => {
    void load();
  });

  async function save(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    busy = true;
    try {
      const res = await api.updateS3Backup({
        enabled,
        endpoint: endpoint.trim(),
        region: region.trim() || 'us-east-1',
        bucket: bucket.trim(),
        prefix: prefix.trim(),
        access_key_id: accessKeyId.trim(),
        secret_access_key: secretKey.trim() || undefined,
        path_style: pathStyle,
        schedule,
        keep_last: Number(keepLast) || 10,
        passphrase: passphrase.trim() || undefined,
        clear_passphrase: clearPassphrase,
      });
      applyView(res);
      app.toast(app.t('saved'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Save failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function testConn(): Promise<void> {
    testing = true;
    try {
      const res = await api.testS3Backup({
        endpoint: endpoint.trim(),
        region: region.trim() || 'us-east-1',
        bucket: bucket.trim(),
        prefix: prefix.trim(),
        access_key_id: accessKeyId.trim(),
        secret_access_key: secretKey.trim() || undefined,
        path_style: pathStyle,
      });
      app.toast(
        app.lang === 'ru'
          ? `S3 подключён: бакет ${res.bucket} доступен`
          : `S3 connected: bucket ${res.bucket} reachable`,
        'ok'
      );
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Connection test failed', 'err');
    } finally {
      testing = false;
    }
  }

  async function uploadNow(): Promise<void> {
    uploading = true;
    try {
      const res = await api.uploadS3Backup();
      app.toast(
        app.lang === 'ru'
          ? `Загружено в S3: ${res.filename} (${formatBytes(res.size_bytes)})`
          : `Uploaded to S3: ${res.filename} (${formatBytes(res.size_bytes)})`,
        'ok'
      );
      await load();
      onuploaded?.();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'S3 upload failed', 'err');
      await load();
    } finally {
      uploading = false;
    }
  }
</script>

<form class="card stack" style="gap:14px" onsubmit={save}>
  <div class="card-head">
    <div>
      <h2 class="section-title">
        <span class="accent-ico"><Icon name="cloud" size={15} /></span>
        {app.lang === 'ru' ? 'S3 Off-Site бэкапы (MinIO / R2 / AWS S3 / B2)' : 'S3-Compatible Off-Site Backups'}
        <HelpTip topic="s3_backup" />
      </h2>
      <p class="card-desc">
        {app.lang === 'ru'
          ? 'Автоматическая отправка зашифрованных копий Control Plane в любое S3-совместимое хранилище (AWS S3, Cloudflare R2, MinIO, Backblaze B2, Yandex Object Storage) с ротацией.'
          : 'Push encrypted Control Plane bundles to any S3-compatible bucket (AWS S3, Cloudflare R2, MinIO, Backblaze B2) with automatic retention pruning.'}
      </p>
    </div>
    <span class={['badge', enabled ? 'badge-ok' : '']}>
      {enabled ? (app.lang === 'ru' ? 'Включено' : 'Enabled') : (app.lang === 'ru' ? 'Отключено' : 'Off')}
    </span>
  </div>

  <label class="switch-row">
    <span class="switch-meta">
      <span class="switch-title">{app.lang === 'ru' ? 'Включить S3 off-site бэкапы' : 'Enable S3 Off-Site Backups'}</span>
      <span class="switch-sub">
        {app.lang === 'ru'
          ? 'Работает автономно по расписанию, даже если Telegram Bot отключён.'
          : 'Runs on its own background schedule, independently of Telegram Bot.'}
      </span>
    </span>
    <input class="switch" type="checkbox" bind:checked={enabled} />
  </label>

  <div class="s3-grid">
    <div class="field">
      <label for="s3-ep">{app.lang === 'ru' ? 'Endpoint URL' : 'Endpoint URL'}</label>
      <input id="s3-ep" class="input mono" bind:value={endpoint} placeholder="https://s3.eu-central-1.amazonaws.com" />
    </div>
    <div class="field">
      <label for="s3-reg">{app.lang === 'ru' ? 'Регион' : 'Region'}</label>
      <input id="s3-reg" class="input mono" bind:value={region} placeholder="us-east-1 / auto" />
    </div>
    <div class="field">
      <label for="s3-bkt">{app.lang === 'ru' ? 'Бакет (Bucket)' : 'Bucket'}</label>
      <input id="s3-bkt" class="input mono" bind:value={bucket} placeholder="nezia-dr-backups" />
    </div>
    <div class="field">
      <label for="s3-pfx">{app.lang === 'ru' ? 'Префикс (папка)' : 'Key Prefix'}</label>
      <input id="s3-pfx" class="input mono" bind:value={prefix} placeholder="nezia/prod" />
    </div>
    <div class="field">
      <label for="s3-ak">Access Key ID</label>
      <input id="s3-ak" class="input mono" autocomplete="off" bind:value={accessKeyId} placeholder="AKIA..." />
    </div>
    <div class="field">
      <label for="s3-sk">
        Secret Access Key
        {#if hasSecretKey}
          <span class="badge badge-ok" style="margin-left:6px">AES-256-GCM</span>
        {/if}
      </label>
      <input
        id="s3-sk"
        type="password"
        class="input mono"
        autocomplete="new-password"
        bind:value={secretKey}
        placeholder={hasSecretKey ? '•••••••• (saved, leave empty to keep)' : 'Secret key'}
      />
    </div>
    <div class="field">
      <label for="s3-sched">{app.lang === 'ru' ? 'Расписание' : 'Schedule'}</label>
      <select id="s3-sched" class="input" bind:value={schedule}>
        <option value="off">{app.lang === 'ru' ? 'Только вручную' : 'Manual only'}</option>
        <option value="daily">{app.lang === 'ru' ? 'Ежедневно (24ч)' : 'Daily (every 24h)'}</option>
        <option value="weekly">{app.lang === 'ru' ? 'Еженедельно (7д)' : 'Weekly (every 7d)'}</option>
      </select>
    </div>
    <div class="field">
      <label for="s3-keep">{app.lang === 'ru' ? 'Хранить последних копий' : 'Retention (keep last N)'}</label>
      <input id="s3-keep" type="number" min="1" max="365" class="input mono" bind:value={keepLast} />
    </div>
  </div>

  <div class="field">
    <label for="s3-pass">
      {app.lang === 'ru' ? 'Пароль шифрования архива (Argon2id + AES-256-GCM)' : 'Bundle Encryption Passphrase (Argon2id + AES-256-GCM)'}
      {#if hasPassphrase && !clearPassphrase}
        <span class="badge badge-ok" style="margin-left:6px">{app.lang === 'ru' ? 'Задан' : 'Set'}</span>
      {/if}
    </label>
    <div class="row" style="gap:8px">
      <input
        id="s3-pass"
        type="password"
        class="input"
        autocomplete="new-password"
        bind:value={passphrase}
        placeholder={hasPassphrase
          ? (app.lang === 'ru' ? '•••••••• (оставьте пустым чтобы сохранить)' : '•••••••• (leave empty to keep)')
          : (app.lang === 'ru' ? 'Рекомендуется для облачных бакетов (.nezia-backup.enc)' : 'Recommended for cloud buckets (.nezia-backup.enc)')}
      />
      {#if hasPassphrase}
        <button type="button" class="btn btn-sm" onclick={() => (clearPassphrase = !clearPassphrase)}>
          {clearPassphrase
            ? (app.lang === 'ru' ? 'Отменить сброс' : 'Undo clear')
            : (app.lang === 'ru' ? 'Сбросить пароль' : 'Clear')}
        </button>
      {/if}
    </div>
  </div>

  <label class="switch-row">
    <span class="switch-meta">
      <span class="switch-title">{app.lang === 'ru' ? 'Path-style адресация' : 'Path-style addressing'}</span>
      <span class="switch-sub">
        {app.lang === 'ru'
          ? 'Включите для MinIO, Garage, R2 и кастомных S3 endpoint (https://host/bucket/key).'
          : 'Enable for MinIO, Garage, R2, and custom S3 endpoints (https://host/bucket/key).'}
      </span>
    </span>
    <input class="switch" type="checkbox" bind:checked={pathStyle} />
  </label>

  {#if lastAt || lastError}
    <div class="surface stack" style="gap:4px;font-size:12px">
      {#if lastAt}
        <div class="row-between" style="gap:8px;flex-wrap:wrap">
          <span class="muted">
            {app.lang === 'ru' ? 'Последняя загрузка:' : 'Last upload:'}
            <strong class="mono">{formatRelativeTime(lastAt, app.lang)}</strong>
          </span>
          {#if lastKey}
            <span class="mono subtle">{lastKey}</span>
          {/if}
        </div>
      {/if}
      {#if lastError}
        <div style="color:var(--err)">{lastError}</div>
      {/if}
    </div>
  {/if}

  <div class="row" style="gap:8px;flex-wrap:wrap">
    <button type="submit" class="btn btn-primary" disabled={busy}>
      {app.t('save')}
    </button>
    <button type="button" class="btn" disabled={testing || !endpoint.trim() || !bucket.trim()} onclick={() => void testConn()}>
      <Icon name="shield" size={13} />
      {app.lang === 'ru' ? 'Проверить подключение' : 'Test Connection'}
    </button>
    <button type="button" class="btn" disabled={uploading || !endpoint.trim() || !bucket.trim() || !hasSecretKey} onclick={() => void uploadNow()}>
      <Icon name="upload" size={13} />
      {app.lang === 'ru' ? 'Загрузить сейчас' : 'Upload Now'}
    </button>
  </div>
</form>

<style>
  .accent-ico {
    color: var(--accent);
    display: inline-flex;
  }
  .s3-grid {
    display: grid;
    grid-template-columns: 1fr;
    gap: 10px 14px;
  }
  @media (min-width: 760px) {
    .s3-grid {
      grid-template-columns: 1fr 1fr;
    }
  }
</style>
