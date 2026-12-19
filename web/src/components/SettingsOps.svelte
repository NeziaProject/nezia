<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { formatRelativeTime, shortId } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { AuditLog, FleetEvent } from '../lib/types';
  import Icon from './Icon.svelte';

  interface Props {
    mode: 'maintenance' | 'audit';
  }

  let { mode }: Props = $props();

  let events = $state<FleetEvent[]>([]);
  let logs = $state<AuditLog[]>([]);
  let actionFilter = $state('');
  let lastBackup = $state('');
  let busy = $state(false);

  async function load(): Promise<void> {
    try {
      if (mode === 'maintenance') {
        const res = await api.listEvents(40);
        events = res.events ?? [];
      } else {
        const res = await api.listAuditLogs(actionFilter.trim());
        logs = res.logs ?? [];
      }
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  $effect(() => {
    void mode;
    void load();
  });

  async function runBackup(): Promise<void> {
    busy = true;
    try {
      const res = await api.backupNow();
      lastBackup = res.backup;
      app.toast(`Backup: ${res.backup}`);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Backup failed', 'err');
    } finally {
      busy = false;
    }
  }
</script>

{#if mode === 'maintenance'}
  <div class="stack" style="gap:16px">
    <div class="card card-head">
      <div>
        <h2 class="section-title">
          <span class="accent-ico"><Icon name="disk" size={15} /></span>
          {app.t('backup_title')}
        </h2>
        <p class="card-desc">{app.t('backup_desc')}</p>
        {#if lastBackup}
          <div class="mono muted" style="font-size:12px;margin-top:6px">
            ✓ {lastBackup}
          </div>
        {/if}
      </div>
      <button type="button" class="btn btn-primary" disabled={busy} onclick={runBackup}>
        <Icon name="download" size={14} />
        {app.t('backup_now')}
      </button>
    </div>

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
                    <span class="badge" class:badge-ok={ev.severity === 'info'} class:badge-warn={ev.severity === 'warn'} class:badge-err={ev.severity === 'crit'}>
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
  .accent-ico {
    color: var(--accent);
    display: inline-flex;
  }
</style>
