<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText, formatBytes, formatMonthLabel, formatRelativeTime } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { PeerDetailResponse, PeerShareInfo, RelayForward, User } from '../lib/types';
  import AmnisRouterPanel from './AmnisRouterPanel.svelte';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';
  import PeerQrBlock from './PeerQrBlock.svelte';

  interface Props {
    peerId: string | null;
    initialDetail?: PeerDetailResponse | null;
    relays?: RelayForward[];
    users?: User[];
    ownerLabel?: string;
    onopenuser?: () => void;
    onclose: () => void;
    onchanged: () => void;
  }

  let { peerId, initialDetail = null, relays = [], users = [], ownerLabel = '', onopenuser, onclose, onchanged }: Props = $props();

  let detail = $state<PeerDetailResponse | null>(null);
  let drawerTab = $state<'client' | 'amnis'>('client');
  let share = $state<PeerShareInfo>({ active: false });
  let shareUrl = $state('');
  let publicBaseUrl = $state('');
  let editName = $state('');
  let editCidrs = $state('');
  let editDeviceType = $state<'standard' | 'router' | 'infra'>('standard');
  let editExpiresDate = $state('');
  let confirmDelete = $state(false);
  let transferUserId = $state('');
  let transferTgId = $state('');
  let transferNotify = $state(true);
  let busy = $state(false);
  let loadSeq = 0;

  function mergePatchedPeer(prev: PeerDetailResponse['peer'], updated: PeerDetailResponse['peer']): PeerDetailResponse['peer'] {
    return {
      ...prev,
      ...updated,
      month_rx: updated.month_rx ?? prev.month_rx,
      month_tx: updated.month_tx ?? prev.month_tx,
      config_stale: updated.config_stale ?? prev.config_stale,
    };
  }

  const isRu = $derived(app.lang === 'ru');

  function toDateInput(iso?: string): string {
    if (!iso) return '';
    return iso.slice(0, 10);
  }

  const isPrivateDelivery = $derived.by(() => {
    if (publicBaseUrl) return false;
    if (typeof window === 'undefined') return true;
    const h = window.location.hostname;
    return h === 'localhost' || h === '127.0.0.1' || h.startsWith('10.') || h.startsWith('192.168.') || /^172\.(1[6-9]|2\d|3[01])\./.test(h);
  });

  $effect(() => {
    if (!peerId) {
      loadSeq += 1;
      detail = null;
      shareUrl = '';
      drawerTab = 'client';
      transferUserId = '';
      transferTgId = '';
      confirmDelete = false;
      return;
    }
    const id = peerId;
    transferUserId = '';
    transferTgId = '';
    confirmDelete = false;
    if (initialDetail && initialDetail.peer.id === id) {
      detail = initialDetail;
      editName = initialDetail.peer.name;
      editCidrs = initialDetail.peer.routed_cidrs ?? '';
      editDeviceType = initialDetail.peer.device_type ?? 'standard';
      editExpiresDate = toDateInput(initialDetail.peer.expires_at);
      drawerTab = initialDetail.peer.device_type === 'router' ? 'amnis' : 'client';
    } else {
      detail = null;
    }
    void load(id);
  });

  async function load(id: string): Promise<void> {
    const seq = ++loadSeq;
    try {
      const [d, s, cfg] = await Promise.all([api.getPeer(id), api.getPeerShare(id), api.listSettings()]);
      if (seq !== loadSeq || peerId !== id) return;
      detail = d;
      share = s;
      publicBaseUrl = (cfg.settings?.['public_base_url'] ?? '').replace(/\/+$/, '');
      editName = d.peer.name;
      editCidrs = d.peer.routed_cidrs ?? '';
      editDeviceType = d.peer.device_type ?? 'standard';
      editExpiresDate = toDateInput(d.peer.expires_at);
      if (!initialDetail && d.peer.device_type === 'router') {
        drawerTab = 'amnis';
      }
    } catch (err) {
      if (seq !== loadSeq || peerId !== id) return;
      app.toast(err instanceof ApiError ? err.message : 'Load failed', 'err');
    }
  }

  async function issueLink(): Promise<void> {
    if (!detail) return;
    busy = true;
    try {
      const res = await api.issuePeerShare(detail.peer.id, 168);
      const base = publicBaseUrl || (typeof window !== 'undefined' ? window.location.origin : '');
      shareUrl = `${base}${res.share_path}`;
      share = { active: true, created_at: res.created_at, expires_at: res.expires_at, access_count: 0 };
      if (await copyText(shareUrl)) app.toast(app.t('copied'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function revokeLink(): Promise<void> {
    if (!detail) return;
    busy = true;
    try {
      await api.revokePeerShare(detail.peer.id);
      share = { active: false };
      shareUrl = '';
      app.toast(app.t('saved'));
    } finally {
      busy = false;
    }
  }

  async function toggleStatus(): Promise<void> {
    if (!detail) return;
    busy = true;
    const next = detail.peer.status === 'disabled' ? 'active' : 'disabled';
    try {
      const updated = await api.patchPeer(detail.peer.id, { status: next });
      detail = { ...detail, peer: mergePatchedPeer(detail.peer, updated) };
      onchanged();
      app.toast(app.t('saved'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function saveMeta(): Promise<void> {
    if (!detail) return;
    busy = true;
    try {
      const updated = await api.patchPeer(detail.peer.id, {
        name: editName.trim(),
        device_type: editDeviceType,
        routed_cidrs: editCidrs.trim(),
        expires_at: editExpiresDate.trim(),
      });
      detail = { ...detail, peer: mergePatchedPeer(detail.peer, updated) };
      editExpiresDate = toDateInput(updated.expires_at);
      onchanged();
      app.toast(app.t('saved'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Invalid input', 'err');
    } finally {
      busy = false;
    }
  }

  async function extendExpiry(days: number): Promise<void> {
    if (!detail) return;
    busy = true;
    try {
      const updated = await api.patchPeer(detail.peer.id, { extend_days: days });
      detail = { ...detail, peer: mergePatchedPeer(detail.peer, updated) };
      editExpiresDate = toDateInput(updated.expires_at);
      onchanged();
      app.toast(isRu ? `Продлено на +${days}д` : `Extended by +${days}d`);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Extend failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function removePeer(): Promise<void> {
    if (!detail) return;
    busy = true;
    try {
      await api.deletePeer(detail.peer.id);
      app.toast(app.t('delete'));
      onchanged();
      onclose();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Delete failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function copyVal(v: string): Promise<void> {
    if (await copyText(v)) app.toast(app.t('copied'));
  }

  async function reissue(mode: 'rerender' | 'rotate_keys'): Promise<void> {
    if (!detail) return;
    busy = true;
    try {
      const updated = await api.reissuePeer(detail.peer.id, mode);
      detail = updated;
      onchanged();
      app.toast(app.t('saved'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Reissue failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function transferConfig(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!detail) return;
    const payload: { user_id?: string; telegram_id?: number; notify_telegram: boolean } = {
      notify_telegram: transferNotify,
    };
    if (transferUserId) {
      payload.user_id = transferUserId;
    } else {
      const parsed = Number(transferTgId.trim());
      if (!Number.isSafeInteger(parsed) || parsed <= 0) {
        app.toast(app.lang === 'ru' ? 'Укажите пользователя или корректный Telegram ID' : 'Select a user or valid Telegram ID', 'err');
        return;
      }
      payload.telegram_id = parsed;
    }
    busy = true;
    try {
      const res = await api.transferPeer(detail.peer.id, payload);
      detail = { ...detail, peer: res.peer };
      share = { active: false };
      shareUrl = '';
      transferUserId = '';
      transferTgId = '';
      onchanged();
      app.toast(res.notified ? `${app.t('transfer_done')} (Telegram)` : app.t('transfer_done'));
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Transfer failed', 'err');
    } finally {
      busy = false;
    }
  }

  const otherUsers = $derived(users.filter((u) => !detail || u.id !== detail.peer.user_id));

  function userOptionLabel(u: User): string {
    const name = u.username ? `@${u.username}` : u.first_name || u.id.slice(0, 8);
    return u.telegram_id ? `${name} (TG ${u.telegram_id})` : name;
  }
</script>

<ModalSheet open={peerId !== null} title={detail?.peer.name ?? '...'} drawer {onclose}>
  {#if detail}
    <div class="stack">
      <div class="row-between">
        <div class="row">
          <span class="badge badge-accent mono">{detail.peer.protocol.toUpperCase()}</span>
          <span class="badge mono">{detail.peer.allowed_ips || '—'}</span>
          <span class={['badge', { 'badge-ok': detail.peer.status === 'active', 'badge-warn': detail.peer.status === 'provisioning' }]}>
            {detail.peer.status}
          </span>
        </div>
        <div class="mono" style="text-align:right;font-size:12px">
          <div>
            <span style="color:var(--rx)">↓ {formatBytes(detail.peer.month_rx ?? 0)}</span>
            <span class="subtle"> / </span>
            <span style="color:var(--tx)">↑ {formatBytes(detail.peer.month_tx ?? 0)}</span>
            <span class="muted" style="margin-left:4px">({formatMonthLabel(detail.month, app.lang)})</span>
          </div>
          {#if detail.peer.traffic_rx + detail.peer.traffic_tx > (detail.peer.month_rx ?? 0) + (detail.peer.month_tx ?? 0)}
            <div class="subtle" style="font-size:11px">
              {app.t('traffic_all_time')}: ↓ {formatBytes(detail.peer.traffic_rx)} / ↑ {formatBytes(detail.peer.traffic_tx)}
            </div>
          {/if}
        </div>
      </div>

      {#if ownerLabel && onopenuser}
        <div class="row-between surface" style="padding:8px 12px">
          <span class="muted" style="font-size:12px">{app.lang === 'ru' ? 'Владелец' : 'Owner'}</span>
          <button type="button" class="btn btn-ghost btn-sm mono" style="color:var(--accent)" onclick={onopenuser}>
            <Icon name="users" size={13} />
            {ownerLabel}
            <Icon name="chevron" size={13} />
          </button>
        </div>
      {/if}

      {#if detail.peer.config_stale}
        <div class="card stack" style="gap:10px;border-color:rgba(245, 180, 0, 0.55);background:rgba(245, 180, 0, 0.06)">
          <div class="row" style="gap:8px;align-items:flex-start">
            <span style="color:var(--warn);margin-top:2px;display:inline-flex"><Icon name="warn" size={15} /></span>
            <span style="font-size:12.5px">{app.t('stale_config_banner')}</span>
          </div>
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <button type="button" class="btn btn-sm btn-primary" disabled={busy} onclick={() => void reissue('rerender')}>
              <Icon name="refresh" size={13} />
              {app.t('reissue_rerender')}
            </button>
            <button type="button" class="btn btn-sm" disabled={busy} onclick={() => void reissue('rotate_keys')}>
              <Icon name="key" size={13} />
              {app.t('reissue_rotate')}
            </button>
          </div>
        </div>
      {/if}

      <div class="seg-control" role="tablist">
        <button type="button" role="tab" aria-selected={drawerTab === 'client'} class={['seg-option', { active: drawerTab === 'client' }]} onclick={() => (drawerTab = 'client')}>
          <Icon name="key" size={13} />
          {app.t('tab_client')}
        </button>
        <button type="button" role="tab" aria-selected={drawerTab === 'amnis'} class={['seg-option', { active: drawerTab === 'amnis' }]} onclick={() => (drawerTab = 'amnis')}>
          <Icon name="router" size={13} />
          {app.t('tab_amnis')}
        </button>
      </div>

      {#if drawerTab === 'amnis'}
        <AmnisRouterPanel
          {detail}
          {relays}
          {shareUrl}
          cidrs={editCidrs}
          {busy}
          onchangecidrs={(v) => (editCidrs = v)}
          onsavecidrs={saveMeta}
          onissuelink={issueLink}
        />
      {:else if detail.vpn_uri}
          <PeerQrBlock vpnUri={detail.vpn_uri} />
          {#if detail.has_double_dash}
            <div class="alert-warn">
              <span style="margin-top:1px;display:inline-flex"><Icon name="warn" size={14} /></span>
              <span>{app.t('ios_warn')}</span>
            </div>
          {/if}
          <div class="row" style="flex-wrap:wrap">
            <button type="button" class="btn btn-primary" style="flex:1" onclick={() => copyVal(detail!.vpn_uri)}>
              <Icon name="copy" size={14} />
              {app.t('copy_uri')}
            </button>
            {#if detail.has_conf}
              <a class="btn" href={`/api/v1/peers/${encodeURIComponent(detail.peer.id)}/conf`} download>
                <Icon name="download" size={14} />
                {app.t('download_conf')}
              </a>
            {/if}
          </div>
        {/if}

        <div class="card stack" style="background:var(--bg-elevated)">
          <div class="row-between">
            <strong style="font-size:13px">{app.t('delivery_link')} <HelpTip topic="sub_delivery" /></strong>
            <span class={['badge', { 'badge-ok': share.active }]}>{share.active ? 'active' : 'none'}</span>
          </div>
          {#if isPrivateDelivery}
            <div class="alert-warn">
              <span style="margin-top:1px;display:inline-flex"><Icon name="warn" size={14} /></span>
              <span>{app.t('sub_private_hint')}</span>
            </div>
          {/if}
          {#if shareUrl}<pre class="code-box">{shareUrl}</pre>{/if}
          <div class="row">
            <button type="button" class="btn btn-sm btn-primary" disabled={busy} onclick={issueLink}>{app.t('issue_link')}</button>
            {#if share.active}
              <button type="button" class="btn btn-sm btn-danger" disabled={busy} onclick={revokeLink}>{app.t('revoke_link')}</button>
            {/if}
          </div>
        </div>

        <form class="card stack" style="gap:10px;background:var(--bg-elevated)" onsubmit={transferConfig}>
          <div>
            <strong style="font-size:13px">{app.t('transfer_title')}</strong>
            <p class="muted" style="margin:4px 0 0;font-size:12px">{app.t('transfer_desc')}</p>
          </div>
          {#if otherUsers.length > 0}
            <div class="field">
              <label for="xfer-user">{app.t('transfer_pick_user')}</label>
              <select
                id="xfer-user"
                class="select"
                bind:value={transferUserId}
                onchange={() => { if (transferUserId) transferTgId = ''; }}
              >
                <option value="">{app.t('transfer_pick_none')}</option>
                {#each otherUsers as u (u.id)}
                  <option value={u.id}>{userOptionLabel(u)}</option>
                {/each}
              </select>
            </div>
          {/if}
          <div class="field">
            <label for="xfer-tgid">{app.t('transfer_or_tgid')}</label>
            <input
              id="xfer-tgid"
              class="input mono"
              inputmode="numeric"
              placeholder="123456789"
              bind:value={transferTgId}
              oninput={() => { if (transferTgId.trim()) transferUserId = ''; }}
            />
          </div>
          <label class="switch-row">
            <span class="switch-meta">
              <span class="switch-title" style="font-size:12.5px">{app.t('transfer_notify_tg')}</span>
            </span>
            <input class="switch" type="checkbox" bind:checked={transferNotify} />
          </label>
          <div class="row" style="justify-content:flex-end">
            <button
              type="submit"
              class="btn btn-sm btn-primary"
              disabled={busy || (!transferUserId && !transferTgId.trim())}
            >
              <Icon name="users" size={13} />
              {app.t('transfer_btn')}
            </button>
          </div>
        </form>

      <form
        class="card stack"
        style="gap:10px"
        onsubmit={(e) => {
          e.preventDefault();
          void saveMeta();
        }}
      >
        <div class="field">
          <label for="drawer-name">{app.t('col_name')}</label>
          <input id="drawer-name" class="input" bind:value={editName} required />
        </div>
        <div class="field">
          <label for="drawer-dtype">{isRu ? 'Тип пира' : 'Peer Role'}</label>
          <select id="drawer-dtype" class="select" bind:value={editDeviceType}>
            <option value="standard">{isRu ? 'Клиент (телефон / ПК)' : 'Client (Phone / PC)'}</option>
            <option value="router">{isRu ? 'Роутер Amnis' : 'Amnis Router'}</option>
            <option value="infra">{isRu ? 'Инфраструктура / Бэкбон' : 'Infrastructure / Backbone'}</option>
          </select>
        </div>
        <div class="field">
          <label for="drawer-exp">{app.t('expiry_days')}</label>
          <div class="row" style="flex-wrap:wrap">
            <input id="drawer-exp" type="date" class="input mono" style="flex:1;min-width:140px" bind:value={editExpiresDate} />
            <button type="button" class="btn btn-sm" disabled={busy} onclick={() => extendExpiry(30)}>+30d</button>
            {#if editExpiresDate}
              <button type="button" class="btn btn-sm" disabled={busy} onclick={() => (editExpiresDate = '')}>
                {app.t('expiry_never')}
              </button>
            {/if}
          </div>
        </div>
        <div class="row-between">
          <span class="muted" style="font-size:12px">
            {app.t('col_handshake')}: <span class="mono">{formatRelativeTime(detail.peer.last_handshake_at, app.lang)}</span>
          </span>
          <button type="submit" class="btn btn-primary btn-sm" disabled={busy}>{app.t('save')}</button>
        </div>
      </form>

      <div class="card stack" style="gap:10px">
        {#if !confirmDelete}
          <div class="row-between">
            <button type="button" class="btn" disabled={busy} onclick={toggleStatus}>
              <Icon name={detail.peer.status === 'disabled' ? 'play' : 'pause'} size={13} />
              {detail.peer.status === 'disabled' ? app.t('resume_peer') : app.t('pause_peer')}
            </button>
            <button type="button" class="btn btn-danger" disabled={busy} onclick={() => (confirmDelete = true)}>
              <Icon name="trash" size={13} />
              {app.t('delete')}
            </button>
          </div>
        {:else}
          <p style="margin:0;font-size:12.5px;color:var(--err)">
            {isRu
              ? `Удалить пир «${detail.peer.name}» (${detail.peer.allowed_ips || '—'})? Конфиг перестанет работать.`
              : `Delete peer "${detail.peer.name}" (${detail.peer.allowed_ips || '—'})? This cannot be undone.`}
          </p>
          <div class="row" style="justify-content:flex-end">
            <button type="button" class="btn btn-sm" disabled={busy} onclick={() => (confirmDelete = false)}>
              {app.t('cancel')}
            </button>
            <button type="button" class="btn btn-sm btn-danger" disabled={busy} onclick={removePeer}>
              {isRu ? 'Да, удалить пир' : 'Yes, Delete Peer'}
            </button>
          </div>
        {/if}
      </div>
    </div>
  {/if}
</ModalSheet>
