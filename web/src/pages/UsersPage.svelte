<script lang="ts">
  import Icon from '../components/Icon.svelte';
  import ModalSheet from '../components/ModalSheet.svelte';
  import { api, ApiError } from '../lib/api';
  import { copyText, formatBytes, formatMonthLabel, formatRelativeTime, shortId } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { User } from '../lib/types';

  type SortKey = 'traffic' | 'name' | 'configs' | 'created';

  let users = $state<User[]>([]);
  let trafficMonth = $state('');
  let query = $state('');
  let sortBy = $state<SortKey>('traffic');
  let sortDir = $state<'asc' | 'desc'>('desc');
  let createOpen = $state(false);
  let newUsername = $state('');
  let newFirstName = $state('');
  let newIsAdmin = $state(false);
  let revealedApiKey = $state('');

  const monthLabel = $derived(formatMonthLabel(trafficMonth, app.lang));

  function toggleSort(key: SortKey): void {
    if (sortBy === key) {
      sortDir = sortDir === 'asc' ? 'desc' : 'asc';
    } else {
      sortBy = key;
      sortDir = key === 'name' ? 'asc' : 'desc';
    }
  }

  function sortIndicator(key: SortKey): string {
    if (sortBy !== key) return '';
    return sortDir === 'asc' ? ' ↑' : ' ↓';
  }

  const sortedUsers = $derived.by(() => {
    const dir = sortDir === 'asc' ? 1 : -1;
    return [...users].sort((a, b) => {
      let cmp = 0;
      switch (sortBy) {
        case 'traffic':
          cmp = (a.month_rx ?? 0) + (a.month_tx ?? 0) - ((b.month_rx ?? 0) + (b.month_tx ?? 0));
          break;
        case 'configs':
          cmp = (a.peer_count ?? 0) - (b.peer_count ?? 0);
          break;
        case 'created':
          cmp = a.created_at.localeCompare(b.created_at);
          break;
        case 'name':
          cmp = (a.username || a.first_name || a.id).localeCompare(b.username || b.first_name || b.id);
          break;
      }
      if (cmp !== 0) return cmp * dir;
      return (a.username || a.first_name || a.id).localeCompare(b.username || b.first_name || b.id);
    });
  });

  async function load(): Promise<void> {
    try {
      const res = await api.listUsers(query.trim());
      users = res.users ?? [];
      trafficMonth = res.month ?? '';
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  $effect(() => {
    if (app.userFilterQuery) {
      query = app.userFilterQuery;
      app.userFilterQuery = '';
    }
    void load();
  });

  async function submitUser(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    try {
      await api.createUser({
        username: newUsername.trim(),
        first_name: newFirstName.trim(),
        is_admin: newIsAdmin,
      });
      newUsername = '';
      newFirstName = '';
      newIsAdmin = false;
      createOpen = false;
      app.toast(app.t('saved'));
      void load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Create failed', 'err');
    }
  }

  async function rotateKey(id: string): Promise<void> {
    try {
      const res = await api.rotateUserApiKey(id);
      revealedApiKey = res.api_key;
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  async function removeUser(id: string): Promise<void> {
    try {
      await api.deleteUser(id);
      app.toast(app.t('delete'));
      void load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }
</script>

<div class="stack" style="gap:16px">
  <div class="row-between">
    <div>
      <h1 class="page-title">{app.t('nav_users')}</h1>
      <div class="mono muted" style="font-size:12px;margin-top:2px">
        {users.length} · {app.t('users_col_traffic')}: {monthLabel}
      </div>
    </div>
    <button type="button" class="btn btn-primary" onclick={() => (createOpen = true)}>
      <Icon name="plus" size={15} />
      {app.t('add_user')}
    </button>
  </div>

  <div class="card stack">
    <form
      class="row"
      onsubmit={(e) => {
        e.preventDefault();
        void load();
      }}
    >
      <input class="input" style="max-width:320px" bind:value={query} placeholder={app.t('users_search')} />
      <button type="submit" class="btn">
        <Icon name="search" size={14} />
        {app.lang === 'ru' ? 'Найти' : 'Search'}
      </button>
    </form>

    {#if sortedUsers.length === 0}
      <p class="muted" style="margin:12px 0;text-align:center">{app.t('users_empty')}</p>
    {:else}
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('name')}>{app.lang === 'ru' ? 'Пользователь' : 'User'}{sortIndicator('name')}</button></th>
              <th>Telegram</th>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('configs')}>{app.t('users_col_configs')}{sortIndicator('configs')}</button></th>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('traffic')}>{app.t('users_col_traffic')}{sortIndicator('traffic')}</button></th>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('created')}>{app.t('users_col_created')}{sortIndicator('created')}</button></th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {#each sortedUsers as u (u.id)}
              <tr>
                <td>
                  <div class="stack" style="gap:2px">
                    <div class="row" style="gap:6px">
                      <strong>{u.username ? `@${u.username}` : u.first_name || '—'}</strong>
                      {#if u.is_admin}<span class="badge badge-accent">admin</span>{/if}
                    </div>
                    <span class="mono subtle" style="font-size:11px">{shortId(u.id)}{u.username && u.first_name ? ` · ${u.first_name}` : ''}</span>
                  </div>
                </td>
                <td class="mono muted">{u.telegram_id ?? 'standalone'}</td>
                <td class="mono">{u.peer_count ?? 0}</td>
                <td class="mono">
                  <span style="color:var(--rx)">↓{formatBytes(u.month_rx ?? 0)}</span>
                  <span class="subtle"> / </span>
                  <span style="color:var(--tx)">↑{formatBytes(u.month_tx ?? 0)}</span>
                </td>
                <td class="mono muted">{formatRelativeTime(u.created_at, app.lang)}</td>
                <td class="row" style="justify-content:flex-end">
                  <button type="button" class="btn btn-sm" onclick={() => rotateKey(u.id)}>
                    <Icon name="key" size={13} />
                    {app.t('rotate_key')}
                  </button>
                  <button type="button" class="btn btn-sm btn-danger" onclick={() => removeUser(u.id)} aria-label={app.t('delete')}>
                    <Icon name="trash" size={13} />
                  </button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </div>
</div>

<ModalSheet open={createOpen} title={app.t('add_user')} onclose={() => (createOpen = false)}>
  <form class="stack" onsubmit={submitUser}>
    <div class="field"><label for="u-name">{app.t('username')}</label><input id="u-name" class="input" bind:value={newUsername} required /></div>
    <div class="field"><label for="u-first">{app.lang === 'ru' ? 'Отображаемое имя' : 'Display Name'}</label><input id="u-first" class="input" bind:value={newFirstName} /></div>
    <label class="switch-row">
      <span class="switch-meta">
        <span class="switch-title">{app.lang === 'ru' ? 'Права администратора в боте' : 'Telegram Admin privileges'}</span>
      </span>
      <input class="switch" type="checkbox" bind:checked={newIsAdmin} />
    </label>
    <button type="submit" class="btn btn-primary">{app.t('create')}</button>
  </form>
</ModalSheet>

<ModalSheet open={revealedApiKey !== ''} title="User X-Api-Key" onclose={() => (revealedApiKey = '')}>
  <div class="stack">
    <p class="muted" style="margin:0">{app.lang === 'ru' ? 'Одноразовый API-ключ (скопируйте сейчас):' : 'One-time API key (copy now):'}</p>
    <pre class="code-box">{revealedApiKey}</pre>
    <button
      type="button"
      class="btn btn-primary"
      onclick={async () => {
        if (await copyText(revealedApiKey)) app.toast(app.t('copied'));
      }}
    >
      {app.t('copy')}
    </button>
  </div>
</ModalSheet>

<style>
  .th-sort {
    border: none;
    background: transparent;
    padding: 0;
    color: inherit;
    font: inherit;
    text-transform: inherit;
    letter-spacing: inherit;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
  }

  .th-sort:hover {
    color: var(--fg-primary);
  }
</style>
