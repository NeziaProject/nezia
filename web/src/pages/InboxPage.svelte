<script lang="ts">
  import Icon from '../components/Icon.svelte';
  import { api, ApiError } from '../lib/api';
  import { formatRelativeTime, shortId } from '../lib/format';
  import { sseClient } from '../lib/sse';
  import { app } from '../lib/store.svelte';
  import type { Ticket, VPNRequest } from '../lib/types';

  let tab = $state<'requests' | 'tickets'>('requests');
  let requests = $state<VPNRequest[]>([]);
  let tickets = $state<Ticket[]>([]);
  let activeTicket = $state<Ticket | null>(null);
  let replyBody = $state('');

  async function load(): Promise<void> {
    try {
      const [rRes, tRes] = await Promise.all([api.listRequests(), api.listTickets()]);
      requests = rRes.requests ?? [];
      tickets = tRes.tickets ?? [];
      app.inboxCount =
        requests.filter((r) => r.status === 'pending').length +
        tickets.filter((t) => t.status === 'open').length;
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  $effect(() => {
    void load();
    return sseClient.subscribe(() => void load());
  });

  async function decide(id: string, status: 'approved' | 'rejected'): Promise<void> {
    try {
      await api.updateRequest(id, status);
      app.toast(app.t('saved'));
      void load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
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
      <div class="card muted">No VPN requests.</div>
    {:else}
      {#each requests as r (r.id)}
        <div class="card row-between">
          <div class="stack" style="gap:4px">
            <div class="row">
              <strong>{r.label}</strong>
              <span class="badge badge-accent">{r.device_type}</span>
              <span class={['badge', { 'badge-ok': r.status === 'approved', 'badge-warn': r.status === 'pending', 'badge-err': r.status === 'rejected' }]}>
                {r.status}
              </span>
            </div>
            <span class="mono muted" style="font-size:12px">
              user {shortId(r.user_id)} · {formatRelativeTime(r.created_at, app.lang)}
            </span>
          </div>
          {#if r.status === 'pending'}
            <div class="row">
              <button type="button" class="btn btn-sm btn-primary" onclick={() => decide(r.id, 'approved')}>
                <Icon name="check" size={13} />
                {app.t('approve')}
              </button>
              <button type="button" class="btn btn-sm btn-danger" onclick={() => decide(r.id, 'rejected')}>
                <Icon name="x" size={13} />
                {app.t('reject')}
              </button>
            </div>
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
            <span class="mono muted" style="font-size:12px">#{shortId(tk.id)} · {tk.category}</span>
          </button>
        {/each}
      </div>

      {#if activeTicket}
        <div class="card stack">
          <div class="row-between">
            <div>
              <strong>{activeTicket.subject}</strong>
              <div class="mono muted" style="font-size:12px">#{shortId(activeTicket.id)} · {activeTicket.category}</div>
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
              <input class="input" bind:value={replyBody} placeholder="Reply (forwarded to Telegram)..." required />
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
