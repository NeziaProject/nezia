<script lang="ts">
  import CreatePeerModal from '../components/CreatePeerModal.svelte';
  import Icon from '../components/Icon.svelte';
  import InvitesPanel from '../components/InvitesPanel.svelte';
  import ModalSheet from '../components/ModalSheet.svelte';
  import PeerDrawer from '../components/PeerDrawer.svelte';
  import UserDrawer from '../components/UserDrawer.svelte';
  import { api, ApiError } from '../lib/api';
  import { formatBytes, formatMonthLabel, formatRelativeTime, shortId } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { NodeItem, PeerDetailResponse, RelayForward, User } from '../lib/types';

  type SortKey = 'traffic' | 'name' | 'configs' | 'created';

  let tab = $state<'users' | 'invites'>('users');
  let users = $state<User[]>([]);
  let nodes = $state<NodeItem[]>([]);
  let relays = $state<RelayForward[]>([]);
  let trafficMonth = $state('');
  let query = $state('');
  let sortBy = $state<SortKey>('traffic');
  let sortDir = $state<'asc' | 'desc'>('desc');

  let createOpen = $state(false);
  let newUsername = $state('');
  let newFirstName = $state('');
  let newTgId = $state('');
  let newMaxConfigs = $state('');
  let newIsAdmin = $state(false);

  let selectedUserId = $state<string | null>(null);
  let createPeerForUserId = $state('');
  let createPeerOpen = $state(false);
  let selectedPeerId = $state<string | null>(null);
  let createdPeerDetail = $state<PeerDetailResponse | null>(null);

  const isRu = $derived(app.lang === 'ru');
  const monthLabel = $derived(formatMonthLabel(trafficMonth, app.lang));
  const selectedUser = $derived(selectedUserId ? (users.find((u) => u.id === selectedUserId) ?? null) : null);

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

  let userReqSeq = 0;
  let initialLoaded = false;

  async function loadMeta(): Promise<void> {
    try {
      const [nRes, rRes] = await Promise.all([api.listNodes(), api.listRelays()]);
      nodes = nRes.nodes ?? [];
      relays = rRes.relays ?? [];
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  async function loadUsers(searchTerm: string): Promise<void> {
    const seq = ++userReqSeq;
    try {
      const uRes = await api.listUsers(searchTerm);
      if (seq !== userReqSeq) return;
      users = uRes.users ?? [];
      trafficMonth = uRes.month ?? '';
    } catch (err) {
      if (seq !== userReqSeq) return;
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  async function load(): Promise<void> {
    await Promise.all([loadUsers(query.trim()), loadMeta()]);
  }

  $effect(() => {
    if (app.userFilterQuery) {
      query = app.userFilterQuery;
      app.userFilterQuery = '';
      tab = 'users';
    }
    const q = query.trim();
    if (!initialLoaded) {
      initialLoaded = true;
      void loadUsers(q);
      void loadMeta();
      return;
    }
    const timer = setTimeout(() => void loadUsers(q), 250);
    return () => clearTimeout(timer);
  });

  async function submitUser(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    let telegram_id: number | undefined;
    if (newTgId.trim()) {
      const parsed = Number(newTgId.trim());
      if (!Number.isSafeInteger(parsed) || parsed <= 0) {
        app.toast(isRu ? 'Некорректный Telegram ID' : 'Invalid Telegram ID', 'err');
        return;
      }
      telegram_id = parsed;
    }
    let max_configs: number | undefined;
    if (newMaxConfigs.trim()) {
      const parsed = Number(newMaxConfigs.trim());
      if (!Number.isSafeInteger(parsed) || parsed < 0) {
        app.toast(isRu ? 'Некорректный лимит конфигов' : 'Invalid config limit', 'err');
        return;
      }
      if (parsed > 0) max_configs = parsed;
    }
    try {
      await api.createUser({
        username: newUsername.trim(),
        first_name: newFirstName.trim(),
        telegram_id,
        max_configs,
        is_admin: newIsAdmin,
      });
      newUsername = '';
      newFirstName = '';
      newTgId = '';
      newMaxConfigs = '';
      newIsAdmin = false;
      createOpen = false;
      app.toast(app.t('saved'));
      void load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Create failed', 'err');
    }
  }
</script>

<div class="stack" style="gap:16px">
  <div class="row-between" style="flex-wrap:wrap;gap:10px">
    <div>
      <h1 class="page-title">{app.t('nav_users')}</h1>
      <div class="mono muted" style="font-size:12px;margin-top:2px">
        {users.length} · {app.t('users_col_traffic')}: {monthLabel}
      </div>
    </div>
    <div class="row" style="gap:8px;flex-wrap:wrap">
      <div class="seg-control" role="tablist">
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'users'}
          class={['seg-option', { active: tab === 'users' }]}
          onclick={() => (tab = 'users')}
        >
          <Icon name="users" size={13} />
          {app.t('nav_users')}
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={tab === 'invites'}
          class={['seg-option', { active: tab === 'invites' }]}
          onclick={() => (tab = 'invites')}
        >
          <Icon name="link" size={13} />
          {isRu ? 'Приглашения' : 'Invites'}
        </button>
      </div>
      {#if tab === 'users'}
        <button type="button" class="btn btn-primary" onclick={() => (createOpen = true)}>
          <Icon name="plus" size={15} />
          {app.t('add_user')}
        </button>
      {/if}
    </div>
  </div>

  {#if tab === 'invites'}
    <InvitesPanel {nodes} />
  {:else}
    <div class="card stack">
      <form
        class="row"
        onsubmit={(e) => {
          e.preventDefault();
          void loadUsers(query.trim());
        }}
      >
        <input class="input" style="max-width:320px" bind:value={query} placeholder={app.t('users_search')} />
        <button type="submit" class="btn">
          <Icon name="search" size={14} />
          {isRu ? 'Найти' : 'Search'}
        </button>
      </form>

      {#if sortedUsers.length === 0}
        <p class="muted" style="margin:12px 0;text-align:center">{app.t('users_empty')}</p>
      {:else}
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th><button type="button" class="th-sort" onclick={() => toggleSort('name')}>{isRu ? 'Пользователь' : 'User'}{sortIndicator('name')}</button></th>
                <th>Telegram</th>
                <th><button type="button" class="th-sort" onclick={() => toggleSort('configs')}>{app.t('users_col_configs')}{sortIndicator('configs')}</button></th>
                <th><button type="button" class="th-sort" onclick={() => toggleSort('traffic')}>{app.t('users_col_traffic')}{sortIndicator('traffic')}</button></th>
                <th><button type="button" class="th-sort" onclick={() => toggleSort('created')}>{app.t('users_col_created')}{sortIndicator('created')}</button></th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {#each sortedUsers as u (u.id)}
                <tr class="clickable" onclick={() => (selectedUserId = u.id)}>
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
                  <td class="mono">
                    {u.peer_count ?? 0}{#if u.max_configs}<span class="subtle"> / {u.max_configs}</span>{/if}
                  </td>
                  <td class="mono">
                    <span style="color:var(--rx)">↓{formatBytes(u.month_rx ?? 0)}</span>
                    <span class="subtle"> / </span>
                    <span style="color:var(--tx)">↑{formatBytes(u.month_tx ?? 0)}</span>
                  </td>
                  <td class="mono muted">{formatRelativeTime(u.created_at, app.lang)}</td>
                  <td style="text-align:right">
                    <span class="muted"><Icon name="chevron" size={14} /></span>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </div>
  {/if}
</div>

<ModalSheet open={createOpen} title={app.t('add_user')} onclose={() => (createOpen = false)}>
  <form class="stack" onsubmit={submitUser}>
    <div class="field"><label for="u-name">{app.t('username')}</label><input id="u-name" class="input" bind:value={newUsername} required /></div>
    <div class="field"><label for="u-first">{isRu ? 'Отображаемое имя' : 'Display Name'}</label><input id="u-first" class="input" bind:value={newFirstName} /></div>
    <div class="grid-2">
      <div class="field">
        <label for="u-tg">Telegram ID ({isRu ? 'опционально' : 'optional'})</label>
        <input id="u-tg" class="input mono" inputmode="numeric" bind:value={newTgId} placeholder="123456789" />
      </div>
      <div class="field">
        <label for="u-max">{isRu ? 'Лимит конфигов' : 'Max Configs'}</label>
        <input id="u-max" class="input mono" inputmode="numeric" bind:value={newMaxConfigs} placeholder="0 = ∞" />
      </div>
    </div>
    <label class="switch-row">
      <span class="switch-meta">
        <span class="switch-title">{isRu ? 'Права администратора в боте' : 'Telegram Admin privileges'}</span>
      </span>
      <input class="switch" type="checkbox" bind:checked={newIsAdmin} />
    </label>
    <button type="submit" class="btn btn-primary">{app.t('create')}</button>
  </form>
</ModalSheet>

<UserDrawer
  user={selectedUser}
  onclose={() => (selectedUserId = null)}
  onchanged={() => void load()}
  oncreatepeer={(uid) => {
    createPeerForUserId = uid;
    createPeerOpen = true;
  }}
  onopenpeer={(pid) => {
    createdPeerDetail = null;
    selectedPeerId = pid;
  }}
/>

<CreatePeerModal
  open={createPeerOpen}
  {nodes}
  {users}
  defaultUserId={createPeerForUserId}
  onclose={() => (createPeerOpen = false)}
  oncreated={(detail) => {
    createPeerOpen = false;
    createdPeerDetail = detail;
    selectedPeerId = detail.peer.id;
    void load();
  }}
/>

<PeerDrawer
  peerId={selectedPeerId}
  initialDetail={createdPeerDetail}
  {relays}
  {users}
  onclose={() => {
    selectedPeerId = null;
    createdPeerDetail = null;
  }}
  onchanged={() => void load()}
/>

<style>
  .grid-2 {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }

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
