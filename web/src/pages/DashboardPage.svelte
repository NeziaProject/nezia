<script lang="ts">
  import { onMount } from 'svelte';
  import ClientAppsModal from '../components/ClientAppsModal.svelte';
  import CreatePeerModal from '../components/CreatePeerModal.svelte';
  import HelpTip from '../components/HelpTip.svelte';
  import Icon from '../components/Icon.svelte';
  import PeerDrawer from '../components/PeerDrawer.svelte';
  import TopologySvg from '../components/TopologySvg.svelte';
  import TrafficChart from '../components/TrafficChart.svelte';
  import { api, ApiError } from '../lib/api';
  import { copyText, formatBytes, formatMonthLabel, formatRelativeTime, shortId } from '../lib/format';
  import { sseClient } from '../lib/sse';
  import { app } from '../lib/store.svelte';
  import type { NodeItem, Peer, PeerDetailResponse, RelayForward, TrafficSnapshot, User } from '../lib/types';

  type SortKey = 'name' | 'user' | 'node' | 'ip' | 'status' | 'traffic' | 'handshake';

  let nodes = $state<NodeItem[]>([]);
  let relays = $state<RelayForward[]>([]);
  let peers = $state<Peer[]>([]);
  let users = $state<User[]>([]);
  let trafficMonth = $state('');
  let snapshots = $state<TrafficSnapshot[]>([]);
  let chartDays = $state<7 | 30>(30);
  let query = $state('');
  let selectedNodeId = $state<string>('all');
  let filter = $state<'all' | 'online' | 'active' | 'provisioning' | 'disabled' | 'infra'>('all');
  let sortBy = $state<SortKey>('handshake');
  let sortDir = $state<'asc' | 'desc'>('desc');
  let createOpen = $state(false);
  let appsOpen = $state(false);
  let selectedPeerId = $state<string | null>(null);
  let createdDetail = $state<PeerDetailResponse | null>(null);

  function isPeerOnline(p: Peer): boolean {
    if (!p.last_handshake_at) return false;
    const diff = Date.now() - new Date(p.last_handshake_at).getTime();
    return Number.isFinite(diff) && diff >= 0 && diff <= 3 * 60 * 1000;
  }

  function daysUntilExpiry(p: Peer): number | null {
    if (!p.expires_at) return null;
    const diff = new Date(p.expires_at).getTime() - Date.now();
    if (!Number.isFinite(diff)) return null;
    return Math.ceil(diff / (24 * 60 * 60 * 1000));
  }

  async function quickTogglePeer(e: MouseEvent, p: Peer): Promise<void> {
    e.stopPropagation();
    const next = p.status === 'disabled' ? 'active' : 'disabled';
    try {
      await api.patchPeer(p.id, { status: next });
      app.toast(app.t('saved'));
      void loadAll();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  async function quickCopyPeerKey(e: MouseEvent, p: Peer): Promise<void> {
    e.stopPropagation();
    try {
      const detail = await api.getPeer(p.id);
      if (detail.vpn_uri && (await copyText(detail.vpn_uri))) {
        app.toast(app.t('copied'));
      } else {
        openPeer(p.id);
      }
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  function ipOrder(cidr: string | undefined): number {
    if (!cidr) return 0;
    const ip = cidr.split('/')[0] ?? '';
    const parts = ip.split('.').map((n) => Number(n));
    if (parts.length !== 4 || parts.some((n) => Number.isNaN(n))) return 0;
    return ((parts[0]! << 24) >>> 0) + (parts[1]! << 16) + (parts[2]! << 8) + parts[3]!;
  }

  function toggleSort(key: SortKey): void {
    if (sortBy === key) {
      sortDir = sortDir === 'asc' ? 'desc' : 'asc';
    } else {
      sortBy = key;
      sortDir = key === 'traffic' || key === 'handshake' ? 'desc' : 'asc';
    }
  }

  function sortIndicator(key: SortKey): string {
    if (sortBy !== key) return '';
    return sortDir === 'asc' ? ' ↑' : ' ↓';
  }

  async function loadAll(silent = false): Promise<void> {
    try {
      const [nRes, relRes, pRes, uRes, hRes, rRes, tRes] = await Promise.all([
        api.listNodes(),
        api.listRelays(),
        api.listPeers('?limit=200'),
        api.listUsers(),
        api.analyticsHistory(chartDays),
        api.listRequests('pending'),
        api.listTickets('open'),
      ]);
      nodes = nRes.nodes ?? [];
      relays = relRes.relays ?? [];
      peers = pRes.peers ?? [];
      trafficMonth = pRes.month ?? '';
      users = uRes.users ?? [];
      snapshots = hRes.snapshots ?? [];
      app.nodeCount = nodes.length;
      app.inboxCount = (rRes.requests?.length ?? 0) + (tRes.tickets?.length ?? 0);
    } catch (err) {
      if (!silent) {
        app.toast(err instanceof ApiError ? err.message : 'Load failed', 'err');
      }
    }
  }

  async function changeChartDays(d: 7 | 30): Promise<void> {
    chartDays = d;
    try {
      const hRes = await api.analyticsHistory(d);
      snapshots = hRes.snapshots ?? [];
    } catch {
      // keep previous snapshots
    }
  }

  onMount(() => {
    void loadAll();
    const unsub = sseClient.subscribe(() => {
      void loadAll(true);
    });
    return unsub;
  });

  const nodeById = $derived(new Map(nodes.map((n) => [n.id, n])));
  const userById = $derived(new Map(users.map((u) => [u.id, u])));
  const multiNode = $derived(nodes.length >= 2);
  const onlineNodes = $derived(nodes.filter((n) => n.status === 'active').length);
  const selectedNode = $derived(selectedNodeId === 'all' ? null : (nodeById.get(selectedNodeId) ?? null));
  const infraPeersCount = $derived(
    peers.filter((p) => p.device_type === 'infra' && (selectedNodeId === 'all' || p.node_id === selectedNodeId)).length,
  );
  const scopedPeers = $derived.by(() => {
    const byNode = selectedNodeId === 'all' ? peers : peers.filter((p) => p.node_id === selectedNodeId);
    // In fleet-wide view, exclude infrastructure/backbone peers to avoid double-counting exit backbones.
    if (selectedNodeId === 'all') {
      return byNode.filter((p) => p.device_type !== 'infra');
    }
    // On an explicit exit/relay node, show all peers; on client nodes, focus KPIs on non-infra peers if any exist.
    const nonInfra = byNode.filter((p) => p.device_type !== 'infra');
    return nonInfra.length > 0 ? nonInfra : byNode;
  });
  const activePeers = $derived(scopedPeers.filter((p) => p.status === 'active').length);
  const onlinePeers = $derived(scopedPeers.filter(isPeerOnline).length);
  const monthRx = $derived(scopedPeers.reduce((acc, p) => acc + (p.month_rx ?? 0), 0));
  const monthTx = $derived(scopedPeers.reduce((acc, p) => acc + (p.month_tx ?? 0), 0));
  const monthLabel = $derived(formatMonthLabel(trafficMonth, app.lang));
  const scopeLabel = $derived(
    selectedNode
      ? selectedNode.name
      : (app.lang === 'ru' ? 'Клиенты' : 'Clients'),
  );

  const nodeStats = $derived.by(() =>
    nodes.map((n) => {
      const np = peers.filter((p) => p.node_id === n.id);
      const clientOnly = np.filter((p) => p.device_type !== 'infra');
      const basis = clientOnly.length > 0 ? clientOnly : np;
      const rx = basis.reduce((a, p) => a + (p.month_rx ?? 0), 0);
      const tx = basis.reduce((a, p) => a + (p.month_tx ?? 0), 0);
      return {
        node: n,
        online: basis.filter(isPeerOnline).length,
        total: basis.length,
        infraCount: np.length - clientOnly.length,
        monthTotal: rx + tx,
      };
    }),
  );

  const topPeers = $derived.by(() => {
    const sorted = [...scopedPeers]
      .filter((p) => (p.month_rx ?? 0) + (p.month_tx ?? 0) > 0)
      .sort((a, b) => (b.month_rx ?? 0) + (b.month_tx ?? 0) - ((a.month_rx ?? 0) + (a.month_tx ?? 0)))
      .slice(0, 5);
    const maxBytes = sorted.length > 0 ? (sorted[0]!.month_rx ?? 0) + (sorted[0]!.month_tx ?? 0) : 1;
    return sorted.map((p) => ({
      peer: p,
      total: (p.month_rx ?? 0) + (p.month_tx ?? 0),
      pct: Math.max(4, Math.round((((p.month_rx ?? 0) + (p.month_tx ?? 0)) / Math.max(1, maxBytes)) * 100)),
    }));
  });

  function ownerLabel(userId: string): string {
    const u = userById.get(userId);
    if (!u) return shortId(userId);
    if (u.username) return `@${u.username}`;
    if (u.first_name) return u.first_name;
    return shortId(u.id);
  }

  function jumpToUser(userId: string): void {
    const u = userById.get(userId);
    const q = u?.username || u?.first_name || (u?.telegram_id ? String(u.telegram_id) : userId);
    app.openUser(q);
  }

  const scopedSnapshots = $derived(
    selectedNodeId === 'all' ? snapshots : snapshots.filter((s) => s.node_id === selectedNodeId)
  );
  const chartScopeLabel = $derived(
    selectedNode ? selectedNode.name : (app.lang === 'ru' ? 'Весь флот' : 'All nodes')
  );

  function evaluatePosture(list: NodeItem[]): { label: string; tone: 'muted' | 'err' | 'warn' | 'ok' } {
    const scores = list.map((n) => n.last_audit?.score).filter((v) => v !== undefined);
    if (scores.length === 0) return { label: '—', tone: 'muted' };
    if (scores.some((s) => s === 'critical' || (typeof s === 'number' && s < 60))) {
      return { label: app.t('audit_critical'), tone: 'err' };
    }
    if (scores.some((s) => s === 'warning' || (typeof s === 'number' && s < 85))) {
      return { label: app.t('audit_warning'), tone: 'warn' };
    }
    return { label: app.t('audit_optimal'), tone: 'ok' };
  }

  const posture = $derived(evaluatePosture(nodes));
  const scopedPosture = $derived(selectedNode ? evaluatePosture([selectedNode]) : posture);

  const legacyInstances = $derived.by(() => {
    const out: { nodeName: string; iface: string; proto: string }[] = [];
    for (const n of nodes) {
      for (const inst of n.last_audit?.instances ?? []) {
        if (inst.protocol === '1.0' || inst.protocol === '1.5' || inst.protocol === '2.0') {
          out.push({ nodeName: n.name, iface: inst.name, proto: inst.protocol });
        }
      }
    }
    return out;
  });

  const filteredPeers = $derived.by(() => {
    const q = query.trim().toLowerCase();
    const list = peers.filter((p) => {
      if (selectedNodeId !== 'all' && p.node_id !== selectedNodeId) return false;
      if (filter === 'infra') {
        if (p.device_type !== 'infra') return false;
      } else {
        // Hide infra/backbone tunnels from client tabs unless viewing an exit/relay node with only infra peers.
        if (p.device_type === 'infra' && !(selectedNode && (selectedNode.role === 'exit' || selectedNode.role === 'relay'))) {
          return false;
        }
        if (filter === 'online' && !isPeerOnline(p)) return false;
        if (filter !== 'all' && filter !== 'online' && p.status !== filter) return false;
      }
      if (!q) return true;
      return (
        p.name.toLowerCase().includes(q) ||
        ownerLabel(p.user_id).toLowerCase().includes(q) ||
        (p.allowed_ips ?? '').toLowerCase().includes(q) ||
        (nodeById.get(p.node_id)?.name ?? '').toLowerCase().includes(q)
      );
    });

    const dir = sortDir === 'asc' ? 1 : -1;
    return [...list].sort((a, b) => {
      let cmp = 0;
      switch (sortBy) {
        case 'name':
          cmp = a.name.localeCompare(b.name);
          break;
        case 'user':
          cmp = ownerLabel(a.user_id).localeCompare(ownerLabel(b.user_id));
          break;
        case 'node':
          cmp = (nodeById.get(a.node_id)?.name ?? '').localeCompare(nodeById.get(b.node_id)?.name ?? '');
          break;
        case 'ip':
          cmp = ipOrder(a.allowed_ips) - ipOrder(b.allowed_ips);
          break;
        case 'status':
          cmp = a.status.localeCompare(b.status);
          break;
        case 'traffic':
          cmp = (a.month_rx ?? 0) + (a.month_tx ?? 0) - ((b.month_rx ?? 0) + (b.month_tx ?? 0));
          break;
        case 'handshake': {
          const ta = a.last_handshake_at ? new Date(a.last_handshake_at).getTime() : 0;
          const tb = b.last_handshake_at ? new Date(b.last_handshake_at).getTime() : 0;
          cmp = ta - tb;
          break;
        }
      }
      return cmp !== 0 ? cmp * dir : a.name.localeCompare(b.name);
    });
  });

  function openPeer(id: string): void {
    createdDetail = null;
    selectedPeerId = id;
  }

  const selectedOwner = $derived.by(() => {
    if (!selectedPeerId) return null;
    const p = peers.find((x) => x.id === selectedPeerId);
    if (!p) return null;
    return { id: p.user_id, label: ownerLabel(p.user_id) };
  });
</script>

<div class="stack" style="gap:16px">
  <div class="row-between">
    <div>
      <h1 class="page-title">{multiNode ? app.t('fleet_summary') : app.t('my_server')}</h1>
      <div class="mono muted" style="font-size:12px;margin-top:2px">
        {onlineNodes}/{nodes.length} {app.t('kpi_nodes_online').toLowerCase()} · {app.t('kpi_audit_score')}:
        <span class={`tone-${posture.tone}`} style="font-weight:600">{posture.label}</span>
      </div>
    </div>
    <div class="row" style="gap:8px;flex-wrap:wrap">
      <button type="button" class="btn" onclick={() => (appsOpen = true)}>
        <Icon name="download" size={15} />
        {app.t('vpn_apps')}
      </button>
      <button type="button" class="btn btn-primary" onclick={() => (createOpen = true)}>
        <Icon name="plus" size={15} />
        {app.t('new_config')}
      </button>
    </div>
  </div>

  <!-- Critical Legacy Protocol (< 3.1) Warning -->
  {#if legacyInstances.length > 0}
    <div class="legacy-alert">
      <div class="row-between" style="gap:10px;flex-wrap:wrap">
        <div class="row" style="gap:10px;align-items:flex-start;flex:1;min-width:240px">
          <span style="color:var(--err);margin-top:2px;display:inline-flex"><Icon name="warn" size={18} /></span>
          <div>
            <strong style="color:var(--err);font-size:13.5px">
              {app.lang === 'ru'
                ? `Небезопасный AmneziaWG < 3.1 (${legacyInstances.map((x) => `${x.nodeName}/${x.iface} v${x.proto}`).join(', ')}) — риск блокировки IP и VDS`
                : `Unsafe Legacy AmneziaWG < 3.1 (${legacyInstances.map((x) => `${x.nodeName}/${x.iface} v${x.proto}`).join(', ')}) — IP & VDS Blocking Risk`}
            </strong>
            <p class="muted" style="margin:3px 0 0;font-size:12.5px">
              {app.lang === 'ru'
                ? 'Откройте Настройки → Обновления и протокол, чтобы перенести клиентов на AWG 3.1+ Mode A без обрыва и отключить старый интерфейс.'
                : 'Open Settings → Updates & Protocol to migrate peers to AWG 3.1+ Mode A without downtime and shut down the legacy interface.'}
            </p>
          </div>
        </div>
        <button type="button" class="btn btn-danger btn-sm" onclick={() => (app.route = 'settings')}>
          {app.lang === 'ru' ? 'Перевести на AWG 3.1+' : 'Migrate to AWG 3.1+'}
        </button>
      </div>
    </div>
  {/if}

  <!-- Interactive Host Selector & Live Node Health Strip -->
  {#if multiNode}
    <section class="host-strip" aria-label="Host breakdown">
      <button
        type="button"
        class={['host-chip', { active: selectedNodeId === 'all' }]}
        onclick={() => (selectedNodeId = 'all')}
      >
        <div class="row-between" style="gap:6px">
          <strong>{app.lang === 'ru' ? 'Все клиенты' : 'All Clients'}</strong>
          <span class="badge badge-ok">{onlineNodes}/{nodes.length}</span>
        </div>
        <div class="mono muted" style="font-size:11.5px">
          {app.lang === 'ru' ? 'Без бэкбонов' : 'Excl. backbones'}
        </div>
      </button>
      {#each nodeStats as ns (ns.node.id)}
        <button
          type="button"
          class={['host-chip', { active: selectedNodeId === ns.node.id }]}
          onclick={() => (selectedNodeId = selectedNodeId === ns.node.id ? 'all' : ns.node.id)}
        >
          <div class="row-between" style="gap:6px">
            <div class="row" style="gap:6px;min-width:0">
              <span class={['status-dot', { ok: ns.node.status === 'active' }]}></span>
              <strong class="truncate">{ns.node.name}</strong>
            </div>
            <span class="badge">{ns.node.role}</span>
          </div>
          <div class="row-between mono muted" style="font-size:11.5px;gap:8px">
            <span>{ns.online}/{ns.total} on · {formatBytes(ns.monthTotal)}</span>
            {#if ns.node.last_audit?.system?.cpu_percent !== undefined}
              <span>{Math.round(ns.node.last_audit.system.cpu_percent)}% CPU</span>
            {/if}
          </div>
        </button>
      {/each}
    </section>
  {/if}

  <!-- 4-card Telemetry KPI Strip -->
  <section class="grid-kpi" aria-label="Key metrics">
    <button type="button" class="card kpi-card" onclick={() => (filter = 'all')}>
      <div class="kpi-head">
        <span class="kpi-label">{app.t('kpi_active_peers')} · {scopeLabel}</span>
        <span class="kpi-ico"><Icon name="users" size={16} /></span>
      </div>
      <div class="kpi-val mono">{activePeers}</div>
      <div class="kpi-sub mono muted">
        {scopedPeers.length} {app.lang === 'ru' ? 'клиент.' : 'client'}{infraPeersCount > 0 ? ` · +${infraPeersCount} infra` : ''}
      </div>
    </button>

    <button type="button" class="card kpi-card kpi-ok" onclick={() => (filter = filter === 'online' ? 'all' : 'online')}>
      <div class="kpi-head">
        <span class="kpi-label">{app.t('kpi_online_now')} <HelpTip topic="kpi_online" /></span>
        <span class="kpi-ico tone-ok"><Icon name="activity" size={16} /></span>
      </div>
      <div class="kpi-val mono tone-ok">{onlinePeers}</div>
      <div class="kpi-sub mono muted">{app.t('kpi_online_sub')}</div>
    </button>

    <div class="card kpi-card">
      <div class="kpi-head">
        <span class="kpi-label">{scopeLabel} · {monthLabel} <HelpTip topic="kpi_traffic" /></span>
        <span class="kpi-ico tone-rx"><Icon name="traffic" size={16} /></span>
      </div>
      <div class="kpi-val mono tone-rx">{formatBytes(monthRx + monthTx)}</div>
      <div class="kpi-sub mono muted">↓{formatBytes(monthRx)} · ↑{formatBytes(monthTx)}</div>
    </div>

    <button
      type="button"
      class={['card kpi-card', { 'kpi-gold': app.inboxCount > 0 }]}
      onclick={() => {
        if (app.inboxCount > 0) {
          app.route = 'inbox';
        } else if (selectedNode) {
          app.openNode(selectedNode.id);
        } else {
          app.route = 'nodes';
        }
      }}
    >
      <div class="kpi-head">
        <span class="kpi-label">
          {app.inboxCount > 0 ? app.t('kpi_inbox') : `${app.t('kpi_audit_score')}${selectedNode ? ` · ${selectedNode.name}` : ''}`}
        </span>
        <span class={['kpi-ico', { 'tone-gold': app.inboxCount > 0, 'tone-ok': app.inboxCount === 0 && scopedPosture.tone === 'ok' }]}>
          <Icon name={app.inboxCount > 0 ? 'inbox' : 'shield'} size={16} />
        </span>
      </div>
      {#if app.inboxCount > 0}
        <div class="kpi-val mono tone-gold">{app.inboxCount}</div>
        <div class="kpi-sub mono muted">{app.t('kpi_inbox_sub')}</div>
      {:else}
        <div class={`kpi-val mono tone-${scopedPosture.tone}`}>{scopedPosture.label}</div>
        <div class="kpi-sub mono muted">
          {selectedNode
            ? `${selectedNode.role} · ${selectedNode.status}`
            : `${onlineNodes}/${nodes.length} ${app.t('nav_nodes').toLowerCase()}`}
        </div>
      {/if}
    </button>
  </section>

  {#if nodes.length > 0}
    <div class="card">
      <TopologySvg {nodes} {relays} compact onselectnode={(id) => app.openNode(id)} />
    </div>
  {/if}

  <div class="insights-grid">
    <div class="card">
      <TrafficChart snapshots={scopedSnapshots} scopeLabel={chartScopeLabel} days={chartDays} onchangedays={changeChartDays} />
    </div>
    {#if topPeers.length > 0}
      <div class="card stack" style="gap:10px">
        <div class="row-between">
          <strong style="font-size:13.5px">
            {app.lang === 'ru' ? `Топ-5 за ${monthLabel}` : `Top 5 · ${monthLabel}`}
          </strong>
          <span class="mono muted" style="font-size:11.5px">{scopeLabel}</span>
        </div>
        <div class="stack" style="gap:8px">
          {#each topPeers as item (item.peer.id)}
            <button type="button" class="top-row" onclick={() => openPeer(item.peer.id)}>
              <div class="row-between" style="gap:8px">
                <span class="truncate" style="font-size:12.5px;font-weight:500">{item.peer.name}</span>
                <span class="mono" style="font-size:12px;color:var(--rx);flex-shrink:0">{formatBytes(item.total)}</span>
              </div>
              <div class="top-bar-track"><div class="top-bar-fill" style={`width:${item.pct}%`}></div></div>
            </button>
          {/each}
        </div>
      </div>
    {/if}
  </div>

  <!-- Peers Table (Desktop) + Sortable Peer Cards (Mobile) -->
  <div class="card stack">
    <div class="row-between">
      <div class="search-wrap">
        <span class="search-ico"><Icon name="search" size={15} /></span>
        <input class="input search-input" bind:value={query} placeholder={app.t('search_peers')} />
      </div>
      <div class="pills">
        {#each (['all', 'online', 'active', 'provisioning', 'disabled'] as const) as f (f)}
          <button type="button" class={['pill', { active: filter === f }]} onclick={() => (filter = f)}>
            {app.t(`filter_${f}`)}
          </button>
        {/each}
        {#if infraPeersCount > 0}
          <button type="button" class={['pill', { active: filter === 'infra' }]} onclick={() => (filter = 'infra')}>
            {app.lang === 'ru' ? 'Инфра' : 'Infra'} ({infraPeersCount})
          </button>
        {/if}
      </div>
    </div>

    <!-- Mobile Sort Bar (< 768px) -->
    <div class="mobile-sort">
      <select class="select" aria-label="Sort peers" bind:value={sortBy}>
        <option value="handshake">{app.t('col_handshake')}</option>
        <option value="traffic">{app.t('col_traffic')}</option>
        <option value="name">{app.t('col_name')}</option>
        <option value="user">{app.t('nav_users')}</option>
        <option value="ip">{app.t('col_ip')}</option>
        <option value="status">{app.t('col_status')}</option>
        {#if multiNode}<option value="node">{app.t('col_node')}</option>{/if}
      </select>
      <button
        type="button"
        class="btn mono"
        onclick={() => (sortDir = sortDir === 'asc' ? 'desc' : 'asc')}
        aria-label="Toggle sort direction"
      >
        {sortDir === 'asc' ? '↑' : '↓'}
      </button>
    </div>

    {#if filteredPeers.length === 0}
      <p class="muted" style="margin:18px 0;text-align:center">{app.t('no_peers')}</p>
    {:else}
      <div class="desktop-peers table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('name')}>{app.t('col_name')}{sortIndicator('name')}</button></th>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('user')}>{app.lang === 'ru' ? 'Пользователь' : 'User'}{sortIndicator('user')}</button></th>
              {#if multiNode}<th><button type="button" class="th-sort" onclick={() => toggleSort('node')}>{app.t('col_node')}{sortIndicator('node')}</button></th>{/if}
              <th><button type="button" class="th-sort" onclick={() => toggleSort('ip')}>{app.t('col_ip')}{sortIndicator('ip')}</button></th>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('status')}>{app.t('col_status')}{sortIndicator('status')}</button></th>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('traffic')}>{app.t('col_traffic')}{sortIndicator('traffic')}</button></th>
              <th><button type="button" class="th-sort" onclick={() => toggleSort('handshake')}>{app.t('col_handshake')}{sortIndicator('handshake')}</button></th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {#each filteredPeers as p (p.id)}
              {const online = $derived(isPeerOnline(p))}
              {const expDays = $derived(daysUntilExpiry(p))}
              <tr class="clickable" onclick={() => openPeer(p.id)}>
                <td>
                  <div class="row" style="gap:8px">
                    <span class={['status-dot', { ok: online }]} title={online ? 'Online' : 'Idle'}></span>
                    <strong>{p.name}</strong>
                  </div>
                </td>
                <td>
                  <button
                    type="button"
                    class="user-link mono"
                    onclick={(e) => {
                      e.stopPropagation();
                      jumpToUser(p.user_id);
                    }}
                  >
                    {ownerLabel(p.user_id)}
                  </button>
                </td>
                {#if multiNode}
                  <td class="mono muted">{nodeById.get(p.node_id)?.name ?? '—'}</td>
                {/if}
                <td class="mono">{p.allowed_ips || '—'}</td>
                <td>
                  <div class="row" style="gap:6px;flex-wrap:wrap">
                    <span
                      class={['badge', { 'badge-ok': p.status === 'active', 'badge-warn': p.status === 'provisioning', 'badge-err': p.status === 'expired' }]}
                    >
                      {p.status}
                    </span>
                    {#if expDays !== null && expDays <= 7}
                      <span class={['badge mono', { 'badge-err': expDays <= 0, 'badge-warn': expDays > 0 }]}>
                        {expDays <= 0 ? (app.lang === 'ru' ? 'истёк' : 'exp') : `${expDays}d`}
                      </span>
                    {/if}
                    {#if p.config_stale}
                      <span class="badge badge-warn" title={app.t('stale_config_banner')}>
                        {app.t('stale_config_badge')}
                      </span>
                    {/if}
                  </div>
                </td>
                <td
                  class="mono"
                  title={`${app.t('traffic_all_time')}: ↓${formatBytes(p.traffic_rx)} / ↑${formatBytes(p.traffic_tx)}`}
                >
                  <span class="tone-rx">↓{formatBytes(p.month_rx ?? 0)}</span>
                  <span class="subtle"> / </span>
                  <span class="tone-tx">↑{formatBytes(p.month_tx ?? 0)}</span>
                </td>
                <td class="mono muted">{formatRelativeTime(p.last_handshake_at, app.lang)}</td>
                <td>
                  <div class="row" style="justify-content:flex-end;gap:4px">
                    <button
                      type="button"
                      class="btn btn-ghost btn-sm"
                      title={app.t('copy_uri')}
                      aria-label={app.t('copy_uri')}
                      onclick={(e) => quickCopyPeerKey(e, p)}
                    >
                      <Icon name="copy" size={13} />
                    </button>
                    <button
                      type="button"
                      class="btn btn-ghost btn-sm"
                      title={p.status === 'disabled' ? app.t('resume_peer') : app.t('pause_peer')}
                      aria-label={p.status === 'disabled' ? app.t('resume_peer') : app.t('pause_peer')}
                      onclick={(e) => quickTogglePeer(e, p)}
                    >
                      <Icon name={p.status === 'disabled' ? 'play' : 'pause'} size={13} />
                    </button>
                  </div>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>

      <!-- Mobile-first Peer Cards (< 768px) -->
      <div class="mobile-peers">
        {#each filteredPeers as p (p.id)}
          {const online = $derived(isPeerOnline(p))}
          <div class="peer-mcard" role="button" tabindex="0" onclick={() => openPeer(p.id)} onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') openPeer(p.id); }}>
            <div class="row-between">
              <div class="row" style="gap:8px;min-width:0">
                <span class={['status-dot', { ok: online }]}></span>
                <strong class="truncate">{p.name}</strong>
              </div>
              <div class="row" style="gap:6px;flex-shrink:0">
                <span
                  class={['badge', { 'badge-ok': p.status === 'active', 'badge-warn': p.status === 'provisioning', 'badge-err': p.status === 'expired' }]}
                >
                  {p.status}
                </span>
                {#if p.config_stale}
                  <span class="badge badge-warn" title={app.t('stale_config_banner')}>
                    {app.t('stale_config_badge')}
                  </span>
                {/if}
              </div>
            </div>
            <div class="row-between mono muted" style="font-size:12px">
              <button
                type="button"
                class="user-link mono"
                onclick={(e) => {
                  e.stopPropagation();
                  jumpToUser(p.user_id);
                }}
              >
                <Icon name="users" size={12} />
                {ownerLabel(p.user_id)}
              </button>
              <span>{formatRelativeTime(p.last_handshake_at, app.lang)}</span>
            </div>
            <div class="row-between mono" style="font-size:12px">
              <span class="muted">{p.allowed_ips || '—'}{#if multiNode} · {nodeById.get(p.node_id)?.name ?? ''}{/if}</span>
              <span>
                <span class="tone-rx">↓{formatBytes(p.month_rx ?? 0)}</span>
                <span class="subtle"> · </span>
                <span class="tone-tx">↑{formatBytes(p.month_tx ?? 0)}</span>
              </span>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</div>

<CreatePeerModal
  open={createOpen}
  {nodes}
  {users}
  onclose={() => (createOpen = false)}
  oncreated={(detail) => {
    createOpen = false;
    createdDetail = detail;
    selectedPeerId = detail.peer.id;
    void loadAll();
  }}
/>

<ClientAppsModal open={appsOpen} onclose={() => (appsOpen = false)} />

<PeerDrawer
  peerId={selectedPeerId}
  initialDetail={createdDetail}
  {relays}
  {users}
  ownerLabel={selectedOwner?.label ?? ''}
  onopenuser={selectedOwner ? () => {
    const uid = selectedOwner.id;
    selectedPeerId = null;
    createdDetail = null;
    jumpToUser(uid);
  } : undefined}
  onclose={() => {
    selectedPeerId = null;
    createdDetail = null;
  }}
  onchanged={() => void loadAll()}
/>

<style>
  .kpi-card {
    text-align: left;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 14px 16px;
    cursor: pointer;
    transition: border-color 140ms ease, background 140ms ease;
    min-width: 0;
  }
  div.kpi-card { cursor: default; }
  button.kpi-card:hover { border-color: var(--border-strong); background: var(--bg-elevated); }
  .kpi-ok:hover { border-color: var(--ok); }
  .kpi-gold { border-color: rgba(245, 180, 0, 0.45); }
  .kpi-gold:hover { border-color: var(--accent); }
  .kpi-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .kpi-label { font-size: 12px; font-weight: 500; color: var(--fg-secondary); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .kpi-ico { color: var(--fg-secondary); display: inline-flex; }
  .kpi-val { font-size: 22px; font-weight: 700; letter-spacing: -0.025em; line-height: 1.2; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .kpi-sub { font-size: 11.5px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

  .tone-ok { color: var(--ok); }
  .tone-warn { color: var(--warn); }
  .tone-err { color: var(--err); }
  .tone-gold { color: var(--accent); }
  .tone-rx { color: var(--rx); }
  .tone-tx { color: var(--tx); }
  .tone-muted { color: var(--fg-secondary); }

  .search-wrap { position: relative; width: 100%; max-width: 300px; }
  .search-ico { position: absolute; left: 11px; top: 50%; transform: translateY(-50%); color: var(--fg-muted); pointer-events: none; display: inline-flex; }
  .search-input { padding-left: 34px; }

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
  .th-sort:hover { color: var(--fg-primary); }

  .user-link {
    border: none;
    background: transparent;
    padding: 2px 4px;
    margin: -2px -4px;
    border-radius: 5px;
    color: var(--accent);
    font-size: 12.5px;
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .user-link:hover { background: var(--accent-soft); text-decoration: underline; }

  .mobile-sort { display: flex; gap: 8px; }
  .desktop-peers { display: none; }
  .mobile-peers { display: flex; flex-direction: column; gap: 8px; }

  .peer-mcard {
    width: 100%;
    text-align: left;
    padding: 12px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    display: flex;
    flex-direction: column;
    gap: 6px;
    cursor: pointer;
  }
  .peer-mcard:hover { background: var(--bg-hover); }
  .truncate { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .legacy-alert {
    padding: 13px 16px;
    border-radius: 12px;
    border: 1px solid rgba(239, 68, 68, 0.55);
    background: rgba(239, 68, 68, 0.08);
  }
  .host-strip {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(175px, 1fr));
    gap: 8px;
  }
  .host-chip {
    text-align: left;
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-surface);
    color: var(--fg-primary);
    display: flex;
    flex-direction: column;
    gap: 5px;
    cursor: pointer;
    transition: border-color 140ms ease, background 140ms ease;
    min-width: 0;
  }
  .host-chip:hover { border-color: var(--border-strong); background: var(--bg-elevated); }
  .host-chip.active { border-color: var(--accent); background: var(--accent-soft); }
  .insights-grid { display: grid; grid-template-columns: 1fr; gap: 14px; }
  .top-row {
    width: 100%;
    text-align: left;
    border: 0;
    background: transparent;
    color: var(--fg-primary);
    padding: 3px 0;
    display: flex;
    flex-direction: column;
    gap: 4px;
    cursor: pointer;
  }
  .top-row:hover { opacity: 0.85; }
  .top-bar-track { height: 5px; border-radius: 999px; background: var(--bg-elevated); overflow: hidden; }
  .top-bar-fill { height: 100%; border-radius: 999px; background: var(--accent); }

  @media (min-width: 768px) {
    .mobile-sort, .mobile-peers { display: none; }
    .desktop-peers { display: block; }
  }
  @media (min-width: 1024px) {
    .insights-grid { grid-template-columns: 2fr 1fr; }
  }
</style>
