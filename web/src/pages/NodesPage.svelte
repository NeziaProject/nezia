<script lang="ts">
  import EnrolNodeModal from '../components/EnrolNodeModal.svelte';
  import Icon from '../components/Icon.svelte';
  import LiteMigrateModal from '../components/LiteMigrateModal.svelte';
  import NodeTelemetryCard from '../components/NodeTelemetryCard.svelte';
  import RelayModal from '../components/RelayModal.svelte';
  import TopologySvg from '../components/TopologySvg.svelte';
  import { api, ApiError } from '../lib/api';
  import { formatBytes, formatRelativeTime } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { FleetEvent, NodeItem, RelayForward } from '../lib/types';

  let nodes = $state<NodeItem[]>([]);
  let relays = $state<RelayForward[]>([]);
  let events = $state<FleetEvent[]>([]);
  let selectedId = $state('');
  let enrolOpen = $state(false);
  let relayOpen = $state(false);
  let liteModalOpen = $state(false);

  const selectedNode = $derived(nodes.find((n) => n.id === selectedId) ?? nodes[0] ?? null);

  function roleLabel(role: NodeItem['role']): string {
    return app.t(`role_${role}`);
  }

  function engineLabel(engine: NodeItem['engine']): string {
    return app.t(`eng_${engine}`);
  }

  function nodeRelationText(n: NodeItem): string {
    const isRu = app.lang === 'ru';
    if (n.role === 'entry') {
      const exits = nodes.filter((x) => x.role === 'exit').map((x) => x.name);
      if (exits.length > 0) {
        return isRu
          ? `Принимает клиентов → локальный трафик напрямую, зарубежный через ${exits.join(', ')}`
          : `Accepts clients → local traffic direct, foreign traffic via ${exits.join(', ')}`;
      }
      return app.t('role_entry_desc');
    }
    if (n.role === 'exit') {
      const entries = nodes.filter((x) => x.role === 'entry').map((x) => x.name);
      if (entries.length > 0) {
        return isRu
          ? `Принимает зашифрованную магистраль от ${entries.join(', ')} → выход в интернет`
          : `Terminates encrypted backbone from ${entries.join(', ')} → internet exit`;
      }
      return app.t('role_exit_desc');
    }
    if (n.role === 'relay') {
      const attached = relays.filter((r) => r.relay_node_id === n.id && r.enabled);
      if (attached.length > 0) {
        const targets = attached
          .map((r) => nodes.find((x) => x.id === r.target_node_id)?.name ?? 'target')
          .join(', ');
        return isRu
          ? `Прозрачный L4-проброс на ${targets} (${attached.length} правил)`
          : `Transparent L4 forwarding to ${targets} (${attached.length} rules)`;
      }
      return app.t('role_relay_desc');
    }
    return app.t('role_standalone_desc');
  }

  async function load(): Promise<void> {
    try {
      const [nRes, rRes, evRes] = await Promise.all([api.listNodes(), api.listRelays(), api.listEvents(12)]);
      nodes = nRes.nodes ?? [];
      relays = rRes.relays ?? [];
      events = evRes.events ?? [];
      app.nodeCount = nodes.length;
      if (!selectedId && nodes[0]) {
        selectedId = nodes[0].id;
      }
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  $effect(() => {
    void load();
  });

  async function harden(id: string): Promise<void> {
    await api.hardenNode(id);
    app.toast(app.t('harden_queued'));
    void load();
  }

  async function reconcile(id: string): Promise<void> {
    await api.reconcileNode(id);
    app.toast(app.t('sync_pending'));
    void load();
  }

  async function toggleSafeMerge(n: NodeItem): Promise<void> {
    await api.patchNode(n.id, { safe_merge: !n.safe_merge });
    app.toast(app.t('saved'));
    void load();
  }

  async function removeNode(id: string): Promise<void> {
    await api.deleteNode(id);
    selectedId = '';
    app.toast(app.t('delete'));
    void load();
  }

  async function toggleRelay(r: RelayForward): Promise<void> {
    await api.patchRelay(r.id, { enabled: !r.enabled });
    void load();
  }

  async function removeRelay(id: string): Promise<void> {
    await api.deleteRelay(id);
    void load();
  }
</script>

<div class="stack" style="gap:16px">
  <div class="row-between">
    <h1 class="page-title">
      {nodes.length >= 2 ? `${app.t('nav_nodes')} (${nodes.length})` : app.t('nav_server')}
    </h1>
    <div class="row">
      <button type="button" class="btn" onclick={() => (relayOpen = true)}>
        <Icon name="plus" size={14} />
        {app.t('add_relay')}
      </button>
      <button type="button" class="btn btn-primary" onclick={() => (enrolOpen = true)}>
        <Icon name="plus" size={14} />
        {app.t('enrol_node')}
      </button>
    </div>
  </div>

  {#if nodes.length >= 2 || relays.length > 0}
    <div class="card">
      <TopologySvg {nodes} {relays} onselectnode={(id) => (selectedId = id)} />
    </div>
  {/if}

  <!-- Grouped Node Selector Tabs -->
  {#if nodes.length >= 2}
    <div class="node-tabs">
      {#each nodes as n (n.id)}
        <button
          type="button"
          class="node-tab"
          class:active={selectedNode?.id === n.id}
          onclick={() => (selectedId = n.id)}
        >
          <span class="status-dot" class:ok={n.status === 'active'} class:err={n.status === 'offline'} class:warn={n.status === 'draining'}></span>
          <span class="tab-name">{n.name}</span>
          <span class="badge" class:badge-accent={n.role === 'entry' || n.role === 'relay'}>
            {roleLabel(n.role)}
          </span>
        </button>
      {/each}
    </div>
  {/if}

  <!-- Selected Node Detail Card + Nezia Lite Guide + Telemetry & Security -->
  {#if selectedNode}
    {@const n = selectedNode}
    {@const synced = n.reported_generation >= n.desired_generation}
    <div class="card stack">
      <div class="row-between">
        <div class="row" style="flex-wrap:wrap;gap:8px">
          <span class="status-dot" class:ok={n.status === 'active'} class:err={n.status === 'offline'} class:warn={n.status === 'draining'}></span>
          <strong style="font-size:16px">{n.name}</strong>
          <span class="badge badge-accent">{roleLabel(n.role)}</span>
          {#if n.engine === 'docker'}
            <span class="badge badge-warn">Nezia Lite · Docker</span>
          {:else}
            <span class="badge">{engineLabel(n.engine)}</span>
          {/if}
        </div>
        <div class="row" style="gap:8px">
          <span
            class="badge"
            class:badge-ok={synced}
            class:badge-warn={!synced}
            title={`Generation ${n.reported_generation}/${n.desired_generation}`}
          >
            {synced ? app.t('sync_synced') : app.t('sync_pending')}
          </span>
          <span class="mono muted" style="font-size:12px">{formatRelativeTime(n.last_seen_at, app.lang)}</span>
        </div>
      </div>

      <p class="relation-text">{nodeRelationText(n)}</p>

      {#if n.engine === 'docker' || n.safe_merge}
        <div class="lite-banner">
          <div class="stack" style="gap:4px">
            <strong style="font-size:13px;color:var(--accent)">{app.t('lite_banner_title')}</strong>
            <span class="muted" style="font-size:12px">{app.t('lite_banner_desc')}</span>
          </div>
          <button type="button" class="btn btn-sm" onclick={() => (liteModalOpen = true)}>
            {app.t('lite_compare_btn')}
            <Icon name="chevron" size={13} />
          </button>
        </div>
      {/if}

      <div class="mono subtle" style="font-size:11.5px">
        {n.endpoint || 'local'} · agent v{n.agent_version || '—'} · rev {n.reported_generation}/{n.desired_generation}
      </div>

      <div class="row-between" style="padding-top:8px;border-top:1px solid var(--border)">
        <div class="row" style="flex-wrap:wrap">
          <button type="button" class="btn btn-sm" onclick={() => harden(n.id)}>
            <Icon name="shield" size={13} />
            {app.t('harden')}
          </button>
          <button type="button" class="btn btn-sm" onclick={() => reconcile(n.id)}>
            <Icon name="refresh" size={13} />
            {app.t('reconcile')}
          </button>
          <button type="button" class="btn btn-sm" onclick={() => toggleSafeMerge(n)}>
            Safe-Merge: {n.safe_merge ? 'ON' : 'OFF'}
          </button>
        </div>
        <button type="button" class="btn btn-sm btn-danger" onclick={() => removeNode(n.id)}>
          <Icon name="trash" size={13} />
          {app.t('delete')}
        </button>
      </div>
    </div>

    <NodeTelemetryCard node={n} />
  {/if}

  <!-- L4 Transit Relays -->
  <div class="card stack">
    <div class="row-between">
      <h2 class="section-title">
        <span class="gold-ico"><Icon name="network" size={15} /></span>
        {app.t('relays_title')}
      </h2>
      <button type="button" class="btn btn-sm" onclick={() => (relayOpen = true)}>
        <Icon name="plus" size={13} />
        {app.t('add_relay')}
      </button>
    </div>
    <p class="muted" style="margin:0;font-size:12.5px">{app.t('relay_explainer')}</p>
    {#if relays.length === 0}
      <p class="subtle" style="margin:2px 0;font-size:12px">{app.t('relays_empty')}</p>
    {:else}
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Label</th>
              <th>Route</th>
              <th>Traffic</th>
              <th>Status</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {#each relays as r (r.id)}
              <tr>
                <td><strong>{r.label}</strong> <span class="muted">{r.region}</span></td>
                <td class="mono">
                  {r.protocol.toUpperCase()} {r.listen_host}:{r.listen_port} → {nodes.find((x) => x.id === r.target_node_id)?.name ?? ''}:{r.target_port}
                </td>
                <td class="mono muted">↓{formatBytes(r.rx_bytes)} / ↑{formatBytes(r.tx_bytes)}</td>
                <td><span class="badge" class:badge-ok={r.enabled}>{r.enabled ? 'on' : 'off'}</span></td>
                <td class="row">
                  <button type="button" class="btn btn-sm" onclick={() => toggleRelay(r)}>
                    {r.enabled ? 'Disable' : 'Enable'}
                  </button>
                  <button type="button" class="btn btn-sm btn-danger" onclick={() => removeRelay(r.id)}>
                    <Icon name="x" size={12} />
                  </button>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </div>

  <!-- Fleet Events -->
  <div class="card stack">
    <h2 class="section-title">
      <span class="gold-ico"><Icon name="terminal" size={15} /></span>
      {app.t('events_title')}
    </h2>
    {#if events.length === 0}
      <p class="muted" style="margin:4px 0;font-size:12.5px">{app.t('events_empty')}</p>
    {:else}
      <div class="stack" style="gap:6px">
        {#each events as ev (ev.id)}
          <div class="surface event-row">
            <div class="row" style="gap:8px;min-width:0">
              <span class="badge" class:badge-err={ev.severity === 'crit'} class:badge-warn={ev.severity === 'warn'} class:badge-ok={ev.severity === 'info'}>
                {ev.kind}
              </span>
              <span class="event-msg">{ev.message}</span>
            </div>
            <span class="mono subtle" style="font-size:11px">{formatRelativeTime(ev.created_at, app.lang)}</span>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</div>

<EnrolNodeModal open={enrolOpen} onclose={() => (enrolOpen = false)} oncreated={() => void load()} />
<RelayModal open={relayOpen} {nodes} onclose={() => (relayOpen = false)} oncreated={() => void load()} />
<LiteMigrateModal open={liteModalOpen} node={selectedNode} onclose={() => (liteModalOpen = false)} />

<style>
  .gold-ico {
    color: var(--accent);
    display: inline-flex;
  }

  .node-tabs {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  .node-tab {
    display: inline-flex;
    align-items: center;
    gap: 8px;
    padding: 8px 13px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-card);
    color: var(--fg-secondary);
    font-size: 13px;
    font-weight: 500;
    cursor: pointer;
    transition: border-color 130ms ease, background 130ms ease, color 130ms ease;
  }
  .node-tab:hover {
    border-color: var(--border-strong);
    color: var(--fg-primary);
  }
  .node-tab.active {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--fg-primary);
    font-weight: 600;
  }

  .relation-text {
    margin: 0;
    font-size: 13px;
    color: var(--fg-secondary);
    line-height: 1.45;
  }

  .lite-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
    padding: 12px 14px;
    border-radius: 10px;
    border: 1px solid rgba(245, 180, 0, 0.3);
    background: var(--accent-soft);
  }

  .event-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 8px 11px;
    font-size: 12.5px;
  }

  .event-msg {
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
