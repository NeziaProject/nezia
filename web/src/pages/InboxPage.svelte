<script lang="ts">
  import Icon from '../components/Icon.svelte';
  import { api, ApiError } from '../lib/api';
  import { formatRelativeTime, shortId } from '../lib/format';
  import { sseClient } from '../lib/sse';
  import { app } from '../lib/store.svelte';
  import type { NodeItem, Ticket, User, VPNRequest } from '../lib/types';

  let tab = $state<'requests' | 'tickets'>('requests');
  let requests = $state<VPNRequest[]>([]);
  let tickets = $state<Ticket[]>([]);
  let users = $state<User[]>([]);
  let nodes = $state<NodeItem[]>([]);
  let activeTicket = $state<Ticket | null>(null);
  let replyBody = $state('');
  let reqNodeChoice = $state<Record<string, string>>({});
  let rejectingId = $state<string | null>(null);
  let rejectReason = $state('');
  let busy = $state(false);

  const isRu = $derived(app.lang === 'ru');
  const userById = $derived(new Map(users.map((u) => [u.id, u])));
  const clientNodes = $derived(nodes.filter((n) => n.role !== 'relay'));

  function userLabel(userId: string): string {
    const u = userById.get(userId);
    if (!u) return `user ${shortId(userId)}`;
    if (u.username) return `@${u.username}`;
    if (u.first_name) return u.first_name;
    if (u.telegram_id) return `TG ${u.telegram_id}`;
    return shortId(u.id);
  }

  async function load(silent = false): Promise<void> {
    try {
      const [rRes, tRes, uRes, nRes] = await Promise.all([
        api.listRequests(),
        api.listTickets(),
        api.listUsers(),
        api.listNodes(),
      ]);
      requests = rRes.requests ?? [];
      tickets = tRes.tickets ?? [];
      users = uRes.users ?? [];
      nodes = nRes.nodes ?? [];
      app.inboxCount =
        requests.filter((r) => r.status === 'pending').length +
        tickets.filter((t) => t.status === 'open').length;
    } catch (err) {
      if (!silent) {
        app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
      }
    }
  }

  $effect(() => {
    void load();
    return sseClient.subscribe(() => void load(true));
  });

  async function approveRequest(r: VPNRequest): Promise<void> {
    busy = true;
    try {
      const nodeId = reqNodeChoice[r.id] || r.node_id || '';
      await api.updateRequest(r.id, 'approved', '', nodeId);
      app.toast(isRu ? 'Заявка одобрена — конфиг создан' : 'Request approved — peer provisioned');
      await load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Approve failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function confirmReject(id: string): Promise<void> {
    busy = true;
    try {
      await api.updateRequest(id, 'rejected', rejectReason.trim());
      rejectingId = null;
      rejectReason = '';
      app.toast(app.t('saved'));
      await load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Reject failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function openTicket(id: string): Promise<void> {
    try {
      activeTicket = await api.getTicket(id);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  async function sendReply(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!activeTicket || !replyBody.trim()) return;
    try {
      await api.replyTicket(activeTicket.id, replyBody.trim());
      replyBody = '';
      activeTicket = await api.getTicket(activeTicket.id);
      app.toast(app.t('saved'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Reply failed', 'err');
    }
  }

  async function closeTicket(id: string): Promise<void> {
    await api.patchTicket(id, 'closed');
    app.toast(app.t('saved'));
    if (activeTicket?.id === id) activeTicket = await api.getTicket(id);
    void load();
  }
</script>

<div class="stack" style="gap:16px">
  <div class="row-between">
    <h1 class="page-title">{app.t('nav_inbox')}</h1>
    <div class="pills">
      <button type="button" class={['pill', { active: tab === 'requests' }]} onclick={() => (tab = 'requests')}>
        {app.t('tab_requests')} ({requests.filter((r) => r.status === 'pending').length})
      </button>
      <button type="button" class={['pill', { active: tab === 'tickets' }]} onclick={() => (tab = 'tickets')}>
        {app.t('tab_tickets')} ({tickets.filter((t) => t.status === 'open').length})
      </button>
    </div>
  </div>

  {#if tab === 'requests'}
    {#if requests.length === 0}
      <div class="card muted">{isRu ? 'Заявок на VPN пока нет.' : 'No VPN requests.'}</div>
    {:else}
      {#each requests as r (r.id)}
        <div class="card stack" style="gap:10px">
          <div class="row-between" style="flex-wrap:wrap;gap:10px">
            <div class="stack" style="gap:4px">
              <div class="row" style="flex-wrap:wrap">
                <strong>{r.label}</strong>
                <span class="badge badge-accent">{r.device_type}</span>
                <span class={['badge', { 'badge-ok': r.status === 'approved', 'badge-warn': r.status === 'pending', 'badge-err': r.status === 'rejected' }]}>
                  {r.status}
                </span>
              </div>
              <span class="mono muted" style="font-size:12px">
                {userLabel(r.user_id)} · {formatRelativeTime(r.created_at, app.lang)}
                {#if r.reason} · {r.reason}{/if}
              </span>
            </div>

            {#if r.status === 'pending'}
              <div class="row" style="flex-wrap:wrap">
                {#if clientNodes.length > 1}
                  <select
                    class="select"
                    style="width:auto;min-width:140px"
                    aria-label={app.t('col_node')}
                    value={reqNodeChoice[r.id] ?? r.node_id ?? ''}
                    onchange={(e) => {
                      reqNodeChoice = { ...reqNodeChoice, [r.id]: e.currentTarget.value };
                    }}
                  >
                    <option value="">{isRu ? 'Авто-сервер' : 'Auto node'}</option>
                    {#each clientNodes as n (n.id)}
                      <option value={n.id}>{n.name}</option>
                    {/each}
                  </select>
                {/if}
                <button type="button" class="btn btn-sm btn-primary" disabled={busy} onclick={() => approveRequest(r)}>
                  <Icon name="check" size={13} />
                  {app.t('approve')}
                </button>
                <button
                  type="button"
                  class="btn btn-sm btn-danger"
                  disabled={busy}
                  onclick={() => {
                    rejectingId = rejectingId === r.id ? null : r.id;
                    rejectReason = '';
                  }}
                >
                  <Icon name="x" size={13} />
                  {app.t('reject')}
                </button>
              </div>
            {/if}
          </div>

          {#if rejectingId === r.id}
            <form
              class="row surface"
              style="padding:8px 10px"
              onsubmit={(e) => {
                e.preventDefault();
                void confirmReject(r.id);
              }}
            >
              <input
                class="input"
                bind:value={rejectReason}
                placeholder={isRu ? 'Причина отклонения (опционально)...' : 'Rejection reason (optional)...'}
              />
              <button type="submit" class="btn btn-sm btn-danger" disabled={busy}>{app.t('reject')}</button>
              <button type="button" class="btn btn-sm" onclick={() => (rejectingId = null)}>{app.t('cancel')}</button>
            </form>
          {/if}
        </div>
      {/each}
    {/if}
  {:else}
    <div class="ticket-grid">
      <div class="stack">
        {#each tickets as tk (tk.id)}
          <button type="button" class={['card tk-card', { selected: activeTicket?.id === tk.id }]} onclick={() => openTicket(tk.id)}>
            <div class="row-between">
              <strong>{tk.subject}</strong>
              <span class={['badge', { 'badge-ok': tk.status === 'open' }]}>{tk.status}</span>
            </div>
            <span class="mono muted" style="font-size:12px">
              {userLabel(tk.user_id)} · #{shortId(tk.id)} · {tk.category}
            </span>
          </button>
        {/each}
      </div>

      {#if activeTicket}
        <div class="card stack">
          <div class="row-between">
            <div>
              <strong>{activeTicket.subject}</strong>
              <div class="mono muted" style="font-size:12px">
                {userLabel(activeTicket.user_id)} · #{shortId(activeTicket.id)} · {activeTicket.category}
              </div>
            </div>
            {#if activeTicket.status === 'open'}
              <button type="button" class="btn btn-sm btn-danger" onclick={() => closeTicket(activeTicket!.id)}>
                {app.t('close_ticket')}
              </button>
            {/if}
          </div>

          <div class="stack">
            {#each activeTicket.messages ?? [] as m (m.id)}
              <div class={['msg-bubble', { admin: m.sender === 'admin' }]}>
                <div class="muted" style="font-size:11px">{m.sender} · {formatRelativeTime(m.created_at, app.lang)}</div>
                <div>{m.body}</div>
              </div>
            {/each}
          </div>

          {#if activeTicket.status === 'open'}
            <form class="row" onsubmit={sendReply}>
              <input class="input" bind:value={replyBody} placeholder={isRu ? 'Ответ (уйдёт в Telegram)...' : 'Reply (forwarded to Telegram)...'} required />
              <button type="submit" class="btn btn-primary">{app.t('send_reply')}</button>
            </form>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .ticket-grid {
    display: grid;
    grid-template-columns: 1fr;
    gap: 14px;
  }

  @media (min-width: 820px) {
    .ticket-grid {
      grid-template-columns: 320px 1fr;
    }
  }

  .tk-card {
    text-align: left;
    cursor: pointer;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .tk-card.selected {
    border-color: var(--accent);
  }

  .msg-bubble {
    padding: 10px 12px;
    border-radius: var(--radius-sm);
    background: var(--bg-elevated);
    border: 1px solid var(--border);
  }

  .msg-bubble.admin {
    border-color: var(--accent);
  }
</style>
