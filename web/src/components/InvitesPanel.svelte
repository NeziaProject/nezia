<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText, formatRelativeTime } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { Invite, InviteRedemption, NodeItem } from '../lib/types';
  import Icon from './Icon.svelte';

  interface Props {
    nodes: NodeItem[];
  }

  let { nodes }: Props = $props();

  let invites = $state<Invite[]>([]);
  let botUsername = $state('');
  let publicBaseUrl = $state('');
  let loading = $state(false);
  let busy = $state(false);
  let customOpen = $state(false);

  // Custom invite form fields
  let label = $state('');
  let nodeId = $state('');
  let maxUses = $state(1);
  let expiresInHours = $state(168);
  let peerExpiryDays = $state(0);

  let expandedId = $state<string | null>(null);
  let redemptions = $state<Record<string, InviteRedemption[]>>({});

  const isRu = $derived(app.lang === 'ru');
  const clientNodes = $derived(nodes.filter((n) => n.role !== 'relay'));
  const nodeNameById = $derived(new Map(nodes.map((n) => [n.id, n.name])));

  async function load(): Promise<void> {
    loading = true;
    try {
      const res = await api.listInvites();
      invites = res.invites ?? [];
      botUsername = res.bot_username ?? '';
      publicBaseUrl = res.public_base_url ?? '';
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Load failed', 'err');
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    void load();
  });

  function isActive(inv: Invite): boolean {
    if (inv.revoked_at) return false;
    if (inv.expires_at && new Date(inv.expires_at).getTime() <= Date.now()) return false;
    if (inv.max_uses > 0 && inv.used_count >= inv.max_uses) return false;
    return true;
  }

  function statusLabel(inv: Invite): { text: string; tone: 'ok' | 'warn' | 'err' } {
    if (inv.revoked_at) return { text: isRu ? 'Отозван' : 'Revoked', tone: 'err' };
    if (inv.expires_at && new Date(inv.expires_at).getTime() <= Date.now()) {
      return { text: isRu ? 'Истёк' : 'Expired', tone: 'warn' };
    }
    if (inv.max_uses > 0 && inv.used_count >= inv.max_uses) {
      return { text: isRu ? 'Исчерпан' : 'Exhausted', tone: 'warn' };
    }
    return { text: isRu ? 'Активен' : 'Active', tone: 'ok' };
  }

  function tgLink(code: string): string {
    return botUsername ? `https://t.me/${botUsername}?start=inv_${code}` : '';
  }

  function webLink(code: string): string {
    return publicBaseUrl ? `${publicBaseUrl}/invite/${code}` : '';
  }

  async function quickCreate(presetLabel: string, uses: number, hours: number): Promise<void> {
    busy = true;
    try {
      const res = await api.createInvite({
        label: presetLabel,
        max_uses: uses,
        expires_in_hours: hours,
      });
      botUsername = res.bot_username ?? botUsername;
      publicBaseUrl = res.public_base_url ?? publicBaseUrl;
      const preferred = tgLink(res.invite.code) || webLink(res.invite.code);
      if (preferred && (await copyText(preferred))) {
        app.toast(isRu ? 'Инвайт создан и скопирован' : 'Invite created & copied');
      } else {
        app.toast(app.t('saved'));
      }
      await load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function submitCustom(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    busy = true;
    try {
      const res = await api.createInvite({
        label: label.trim() || (isRu ? 'Приглашение' : 'Invite'),
        node_id: nodeId || undefined,
        max_uses: Math.max(0, Number(maxUses) || 0),
        expires_in_hours: Math.max(0, Number(expiresInHours) || 0),
        peer_expiry_days: Math.max(0, Number(peerExpiryDays) || 0),
      });
      label = '';
      customOpen = false;
      const preferred = tgLink(res.invite.code) || webLink(res.invite.code);
      if (preferred && (await copyText(preferred))) {
        app.toast(isRu ? 'Инвайт создан и скопирован' : 'Invite created & copied');
      } else {
        app.toast(app.t('saved'));
      }
      await load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function toggleRedemptions(id: string): Promise<void> {
    if (expandedId === id) {
      expandedId = null;
      return;
    }
    expandedId = id;
    try {
      const res = await api.listInviteRedemptions(id);
      redemptions = { ...redemptions, [id]: res.redemptions ?? [] };
    } catch {
      redemptions = { ...redemptions, [id]: [] };
    }
  }

  async function revoke(id: string): Promise<void> {
    busy = true;
    try {
      await api.revokeInvite(id);
      app.toast(app.t('saved'));
      await load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function remove(id: string): Promise<void> {
    busy = true;
    try {
      await api.deleteInvite(id);
      app.toast(app.t('delete'));
      await load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function copyVal(val: string): Promise<void> {
    if (await copyText(val)) app.toast(app.t('copied'));
  }
</script>

<div class="stack" style="gap:14px">
  <!-- Quick Creation Presets -->
  <div class="card stack" style="gap:12px">
    <div class="row-between" style="flex-wrap:wrap;gap:10px">
      <div>
        <strong style="font-size:14px">{isRu ? 'Быстрое создание приглашения' : 'Quick Invite'}</strong>
        <div class="muted" style="font-size:12px;margin-top:2px">
          {isRu
            ? 'Ссылка сразу выдаёт готовый VPN-конфиг в 1 клик (в Telegram-боте или через /invite).'
            : 'Shareable link provisions a ready-to-use VPN config in 1 click (Telegram bot or /invite page).'}
        </div>
      </div>
      <button type="button" class="btn btn-sm" onclick={() => (customOpen = !customOpen)}>
        <Icon name="settings" size={13} />
        {isRu ? 'Свои параметры' : 'Custom'}
      </button>
    </div>

    <div class="row" style="flex-wrap:wrap;gap:8px">
      <button
        type="button"
        class="btn btn-primary btn-sm"
        disabled={busy}
        onclick={() => quickCreate(isRu ? 'Личный инвайт' : 'Personal invite', 1, 168)}
      >
        <Icon name="plus" size={13} />
        {isRu ? 'Личный (1× · 7д)' : 'Personal (1× · 7d)'}
      </button>
      <button
        type="button"
        class="btn btn-sm"
        disabled={busy}
        onclick={() => quickCreate(isRu ? 'Групповой инвайт' : 'Group invite', 5, 720)}
      >
        <Icon name="plus" size={13} />
        {isRu ? 'Группа (5× · 30д)' : 'Group (5× · 30d)'}
      </button>
      <button
        type="button"
        class="btn btn-sm"
        disabled={busy}
        onclick={() => quickCreate(isRu ? 'Открытый инвайт' : 'Open invite', 0, 720)}
      >
        <Icon name="plus" size={13} />
        {isRu ? 'Безлимит (∞ · 30д)' : 'Unlimited (∞ · 30d)'}
      </button>
    </div>

    {#if !botUsername && !publicBaseUrl}
      <div class="alert-warn">
        <span style="margin-top:1px;display:inline-flex"><Icon name="warn" size={14} /></span>
        <span>
          {isRu
            ? 'Подключите Telegram-бот или публичный домен в Настройках, чтобы делиться готовыми ссылками.'
            : 'Enable the Telegram bot or a public domain in Settings to generate shareable invite URLs.'}
        </span>
      </div>
    {/if}

    {#if customOpen}
      <form class="surface stack" style="padding:12px;gap:10px" onsubmit={submitCustom}>
        <div class="inv-grid">
          <div class="field">
            <label for="inv-label">{isRu ? 'Метка' : 'Label'}</label>
            <input id="inv-label" class="input" bind:value={label} placeholder={isRu ? 'Друзья / Команда' : 'Friends / Team'} />
          </div>
          {#if clientNodes.length > 1}
            <div class="field">
              <label for="inv-node">{app.t('col_node')}</label>
              <select id="inv-node" class="select" bind:value={nodeId}>
                <option value="">{isRu ? 'По умолчанию' : 'Default node'}</option>
                {#each clientNodes as n (n.id)}
                  <option value={n.id}>{n.name}</option>
                {/each}
              </select>
            </div>
          {/if}
          <div class="field">
            <label for="inv-uses">{isRu ? 'Макс. активаций (0 = ∞)' : 'Max uses (0 = ∞)'}</label>
            <input id="inv-uses" type="number" min="0" class="input mono" bind:value={maxUses} />
          </div>
          <div class="field">
            <label for="inv-exp">{isRu ? 'Срок ссылки (часы, 0 = ∞)' : 'Link TTL (hours, 0 = ∞)'}</label>
            <input id="inv-exp" type="number" min="0" class="input mono" bind:value={expiresInHours} />
          </div>
          <div class="field">
            <label for="inv-pexp">{isRu ? 'Срок пира (дни, 0 = ∞)' : 'Peer expiry (days, 0 = ∞)'}</label>
            <input id="inv-pexp" type="number" min="0" class="input mono" bind:value={peerExpiryDays} />
          </div>
        </div>
        <div class="row" style="justify-content:flex-end">
          <button type="button" class="btn btn-sm" onclick={() => (customOpen = false)}>{app.t('cancel')}</button>
          <button type="submit" class="btn btn-sm btn-primary" disabled={busy}>{app.t('create')}</button>
        </div>
      </form>
    {/if}
  </div>

  <!-- Invites List -->
  {#if loading && invites.length === 0}
    <div class="card muted" style="text-align:center">...</div>
  {:else if invites.length === 0}
    <div class="card muted" style="text-align:center">
      {isRu ? 'Приглашений пока нет. Создайте первую ссылку выше.' : 'No invites yet. Create your first link above.'}
    </div>
  {:else}
    <div class="stack" style="gap:10px">
      {#each invites as inv (inv.id)}
        {const st = $derived(statusLabel(inv))}
        {const active = $derived(isActive(inv))}
        {const tg = $derived(tgLink(inv.code))}
        {const web = $derived(webLink(inv.code))}
        <div class="card stack" style="gap:10px">
          <div class="row-between" style="flex-wrap:wrap;gap:8px">
            <div class="row" style="gap:8px;flex-wrap:wrap">
              <strong>{inv.label || inv.code.slice(0, 8)}</strong>
              <span class={['badge', { 'badge-ok': st.tone === 'ok', 'badge-warn': st.tone === 'warn', 'badge-err': st.tone === 'err' }]}>
                {st.text}
              </span>
              <span class="badge mono">
                {inv.used_count} / {inv.max_uses > 0 ? inv.max_uses : '∞'}
              </span>
              {#if inv.node_id && nodeNameById.has(inv.node_id)}
                <span class="badge mono">{nodeNameById.get(inv.node_id)}</span>
              {/if}
              {#if inv.peer_expiry_days > 0}
                <span class="badge mono">{isRu ? `пир ${inv.peer_expiry_days}д` : `peer ${inv.peer_expiry_days}d`}</span>
              {/if}
            </div>
            <span class="mono muted" style="font-size:11.5px">
              {formatRelativeTime(inv.created_at, app.lang)}
            </span>
          </div>

          <div class="row-between" style="flex-wrap:wrap;gap:8px">
            <div class="row" style="flex-wrap:wrap;gap:6px">
              {#if tg}
                <button type="button" class="btn btn-sm btn-primary" disabled={!active} onclick={() => copyVal(tg)}>
                  <Icon name="bot" size={13} />
                  {isRu ? 'Копировать TG-ссылку' : 'Copy Telegram Link'}
                </button>
              {/if}
              {#if web}
                <button type="button" class="btn btn-sm" disabled={!active} onclick={() => copyVal(web)}>
                  <Icon name="link" size={13} />
                  {isRu ? 'Копировать Web-ссылку' : 'Copy Web Link'}
                </button>
              {/if}
              <button type="button" class="btn btn-sm" onclick={() => toggleRedemptions(inv.id)}>
                <Icon name="users" size={13} />
                {isRu ? `Активации (${inv.used_count})` : `Claims (${inv.used_count})`}
              </button>
            </div>

            <div class="row" style="gap:6px">
              {#if !inv.revoked_at}
                <button type="button" class="btn btn-sm" disabled={busy} onclick={() => revoke(inv.id)}>
                  {isRu ? 'Отозвать' : 'Revoke'}
                </button>
              {/if}
              <button type="button" class="btn btn-sm btn-danger" disabled={busy} onclick={() => remove(inv.id)} aria-label={app.t('delete')}>
                <Icon name="trash" size={13} />
              </button>
            </div>
          </div>

          {#if expandedId === inv.id}
            <div class="surface stack" style="padding:10px 12px;gap:6px">
              {#if (redemptions[inv.id] ?? []).length === 0}
                <span class="muted" style="font-size:12px">
                  {isRu ? 'Активаций по этой ссылке ещё не было.' : 'No redemptions recorded yet.'}
                </span>
              {:else}
                {#each redemptions[inv.id] ?? [] as rec (rec.id)}
                  <div class="row-between" style="font-size:12px">
                    <span>
                      <strong>{rec.user_label || rec.user_id.slice(0, 8)}</strong>
                      <span class="muted"> → {rec.peer_name || rec.peer_id.slice(0, 8)}</span>
                    </span>
                    <span class="mono muted">{formatRelativeTime(rec.redeemed_at, app.lang)}</span>
                  </div>
                {/each}
              {/if}
            </div>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
</div>

<style>
  .inv-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: 10px;
  }
</style>
