<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type { NodeItem, PeerDetailResponse, User } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    open: boolean;
    nodes: NodeItem[];
    users: User[];
    defaultUserId?: string;
    onclose: () => void;
    oncreated: (detail: PeerDetailResponse) => void;
  }

  let { open, nodes, users, defaultUserId = '', onclose, oncreated }: Props = $props();

  let name = $state('');
  let nodeId = $state('');
  let interfaceName = $state('');
  let userId = $state('');
  let protocol = $state<'awg' | 'xray'>('awg');
  let deviceType = $state<'standard' | 'router'>('standard');
  let tunnelMode = $state<'full' | 'split'>('full');
  let splitCidrs = $state('');
  let routedCidrs = $state('');
  let expiryDays = $state(0);
  let notifyTelegram = $state(true);
  let busy = $state(false);
  let error = $state('');

  const isRu = $derived(app.lang === 'ru');
  const selectedNode = $derived(nodes.find((n) => n.id === nodeId));
  const selectedUser = $derived(users.find((u) => u.id === userId) ?? null);
  const awgInterfaces = $derived(
    (selectedNode?.interfaces ?? []).filter(
      (i) => i.protocol === 'awg' && i.client_params?.manage_mode !== 'readonly'
    )
  );
  const selectedIface = $derived(awgInterfaces.find((i) => i.name === interfaceName) ?? awgInterfaces[0] ?? null);
  const showSplitOption = $derived(
    protocol === 'awg' &&
      deviceType === 'standard' &&
      (awgInterfaces.length > 1 || selectedIface?.client_params?.network_role === 'roam')
  );
  const hasXray = $derived((selectedNode?.interfaces ?? []).some((i) => i.protocol === 'xray'));
  const hasAWG = $derived((selectedNode?.interfaces ?? []).some((i) => i.protocol === 'awg') || !hasXray);

  function userOptionLabel(u: User): string {
    const base = u.username ? `@${u.username}` : u.first_name || u.id.slice(0, 8);
    return u.telegram_id ? `${base} (TG ${u.telegram_id})` : base;
  }

  $effect(() => {
    if (!hasXray && protocol === 'xray') protocol = 'awg';
    if (!hasAWG && hasXray && protocol === 'awg') protocol = 'xray';
  });

  $effect(() => {
    if (awgInterfaces.length === 0) {
      interfaceName = '';
    } else if (!awgInterfaces.some((i) => i.name === interfaceName)) {
      interfaceName = (awgInterfaces.find((i) => i.is_primary) ?? awgInterfaces[0])?.name ?? '';
    }
  });

  $effect(() => {
    if (open) {
      if (defaultUserId) {
        userId = defaultUserId;
      }
      if (!nodeId && nodes.length > 0) {
        const preferred =
          nodes.find((n) => n.role === 'entry' && n.status === 'active') ??
          nodes.find((n) => n.role === 'standalone' && n.status === 'active') ??
          nodes.find((n) => n.role !== 'relay') ??
          nodes[0];
        nodeId = preferred?.id ?? '';
      }
    }
  });

  async function submit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!nodeId) {
      error = 'No node available';
      return;
    }
    error = '';
    busy = true;
    try {
      const res = await api.createPeer({
        node_id: nodeId,
        interface_name: protocol === 'awg' && interfaceName ? interfaceName : undefined,
        user_id: userId || undefined,
        protocol,
        name: name.trim(),
        device_type: protocol === 'xray' ? 'standard' : deviceType,
        routed_cidrs: protocol === 'awg' && deviceType === 'router' ? routedCidrs.trim() : undefined,
        tunnel_mode: showSplitOption ? tunnelMode : undefined,
        split_cidrs: showSplitOption && tunnelMode === 'split' && splitCidrs.trim() ? splitCidrs.trim() : undefined,
        expiry_days: expiryDays > 0 ? expiryDays : undefined,
        notify_telegram: Boolean(selectedUser?.telegram_id && notifyTelegram),
      });
      name = '';
      routedCidrs = '';
      splitCidrs = '';
      tunnelMode = 'full';
      app.toast(res.notified ? `${app.t('saved')} (Telegram)` : app.t('saved'));
      oncreated(res);
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Failed to create peer';
    } finally {
      busy = false;
    }
  }
</script>

<ModalSheet {open} title={app.t('new_config')} {onclose}>
  <form class="stack" onsubmit={submit}>
    {#if error}
      <div class="badge badge-err" style="padding:8px 10px;border-radius:8px">{error}</div>
    {/if}

    <div class="field">
      <label for="peer-name">{app.t('col_name')}</label>
      <input id="peer-name" class="input" bind:value={name} required placeholder="Work Laptop / Amnis Home" />
    </div>

    {#if nodes.length > 1}
      <div class="field">
        <label for="peer-node">{app.t('col_node')}</label>
        <select id="peer-node" class="select" bind:value={nodeId}>
          {#each nodes.filter((n) => n.role !== 'relay') as n (n.id)}
            <option value={n.id}>{n.name} ({n.role})</option>
          {/each}
        </select>
      </div>
    {/if}

    {#if users.length > 0}
      <div class="field">
        <label for="peer-user">{isRu ? 'Владелец' : 'Owner'}</label>
        <select id="peer-user" class="select" bind:value={userId}>
          <option value="">{isRu ? 'По умолчанию (владелец панели)' : 'Default owner'}</option>
          {#each users as u (u.id)}
            <option value={u.id}>{userOptionLabel(u)}</option>
          {/each}
        </select>
      </div>
    {/if}

    {#if selectedUser?.telegram_id}
      <label class="switch-row">
        <span class="switch-meta">
          <span class="switch-title" style="font-size:12.5px">
            {isRu ? 'Отправить готовый конфиг в Telegram' : 'Send ready config via Telegram'}
          </span>
        </span>
        <input class="switch" type="checkbox" bind:checked={notifyTelegram} />
      </label>
    {/if}

    {#if hasAWG && hasXray}
      <div class="field">
        <span>{isRu ? 'Протокол' : 'Protocol'}</span>
        <div class="pills">
          <button type="button" class={['pill', { active: protocol === 'awg' }]} onclick={() => (protocol = 'awg')}>
            AmneziaWG 3.1+
          </button>
          <button type="button" class={['pill', { active: protocol === 'xray' }]} onclick={() => (protocol = 'xray')}>
            Xray VLESS Reality
          </button>
        </div>
      </div>
    {/if}

    {#if protocol === 'awg'}
      {#if awgInterfaces.length > 1}
        <div class="field">
          <label for="peer-iface">{isRu ? 'Сеть (интерфейс)' : 'Network (interface)'}</label>
          <select id="peer-iface" class="select mono" bind:value={interfaceName}>
            {#each awgInterfaces as iface (iface.name)}
              <option value={iface.name}>
                {iface.name} ({iface.subnet_prefix || '—'}.0/24 · {iface.client_params?.network_role || 'vpn'})
              </option>
            {/each}
          </select>
        </div>
      {/if}

      <div class="pills" style="align-items:center">
        <button type="button" class={['pill', { active: deviceType === 'standard' }]} onclick={() => (deviceType = 'standard')}>
          {app.t('device_standard')}
        </button>
        <button type="button" class={['pill', { active: deviceType === 'router' }]} onclick={() => (deviceType = 'router')}>
          {app.t('device_router')}
        </button>
        <HelpTip topic="peer_device_types" />
      </div>

      {#if showSplitOption}
        <div class="field">
          <span>{isRu ? 'Режим туннеля' : 'Tunnel Routing'} <HelpTip topic="peer_split_roam" /></span>
          <div class="pills">
            <button type="button" class={['pill', { active: tunnelMode === 'full' }]} onclick={() => (tunnelMode = 'full')}>
              {isRu ? 'Весь интернет (Full VPN)' : 'Full Internet VPN'}
            </button>
            <button type="button" class={['pill', { active: tunnelMode === 'split' }]} onclick={() => (tunnelMode = 'split')}>
              {isRu ? 'Только дом и Roam (Split)' : 'Home & Roam Only (Split)'}
            </button>
          </div>
          {#if tunnelMode === 'split'}
            <input
              id="peer-split-cidrs"
              class="input mono"
              style="margin-top:6px"
              bind:value={splitCidrs}
              placeholder={isRu ? 'Авто из политики Roam (или 10.200.20.0/24, 192.168.1.0/24)' : 'Auto from Roam policy (or 10.200.20.0/24, 192.168.1.0/24)'}
            />
          {/if}
        </div>
      {/if}

      {#if deviceType === 'router'}
        <div class="field">
          <label for="peer-cidrs">{app.t('routed_cidrs')} <HelpTip topic="routed_cidrs" /></label>
          <input id="peer-cidrs" class="input mono" bind:value={routedCidrs} placeholder="192.168.1.0/24" />
        </div>
      {/if}
    {/if}

    <div class="field">
      <label for="peer-exp">{app.t('expiry_days')}</label>
      <select id="peer-exp" class="select" bind:value={expiryDays}>
        <option value={0}>{app.t('expiry_never')}</option>
        <option value={7}>{isRu ? '7 дней' : '7 days'}</option>
        <option value={30}>{isRu ? '30 дней' : '30 days'}</option>
        <option value={90}>{isRu ? '90 дней' : '90 days'}</option>
        <option value={365}>{isRu ? '365 дней' : '365 days'}</option>
      </select>
    </div>

    <div class="row" style="justify-content:flex-end">
      <button type="button" class="btn" onclick={onclose}>{app.t('cancel')}</button>
      <button type="submit" class="btn btn-primary" disabled={busy}>{app.t('create')}</button>
    </div>
  </form>
</ModalSheet>
