<script lang="ts">
  import { formatBytes } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { NodeItem, RelayForward } from '../lib/types';
  import Icon from './Icon.svelte';

  interface Props {
    nodes: NodeItem[];
    relays: RelayForward[];
    compact?: boolean;
    onselectnode?: (nodeId: string) => void;
  }

  let { nodes, relays, compact = false, onselectnode }: Props = $props();

  function statusColor(status: NodeItem['status']): string {
    if (status === 'active') return 'var(--ok)';
    if (status === 'offline') return 'var(--err)';
    return 'var(--warn)';
  }

  function roleLabel(role: NodeItem['role']): string {
    return app.t(`role_${role}`);
  }

  function nodeTraffic(n: NodeItem): number {
    const auditInsts = n.last_audit?.instances ?? [];
    if (auditInsts.length > 0) {
      return auditInsts.reduce((acc, i) => acc + (i.rx_bytes ?? 0) + (i.tx_bytes ?? 0), 0);
    }
    return (n.interfaces ?? []).reduce((acc, i) => acc + i.rx_bytes + i.tx_bytes, 0);
  }

  function nodePeersCount(n: NodeItem): number {
    const auditInsts = n.last_audit?.instances ?? [];
    if (auditInsts.length > 0) {
      return auditInsts.reduce((acc, i) => acc + (i.peers_count ?? 0), 0);
    }
    return (n.interfaces ?? []).reduce((acc, i) => acc + i.peer_count, 0);
  }

  const nodeById = $derived(new Map(nodes.map((n) => [n.id, n])));
  const entryNodes = $derived(nodes.filter((n) => n.role === 'entry'));
  const exitNodes = $derived(nodes.filter((n) => n.role === 'exit'));
  const standaloneNodes = $derived(nodes.filter((n) => n.role === 'standalone'));
  const relayNodes = $derived(nodes.filter((n) => n.role === 'relay'));
  const activeRelays = $derived(relays.filter((r) => r.enabled));
  const hasCascade = $derived(entryNodes.length > 0 && exitNodes.length > 0);
</script>

<div class="topo-card stack" style="gap:14px">
  <div class="row-between">
    <h2 class="section-title">
      <span class="gold-ico"><Icon name="network" size={16} /></span>
      {app.t('topology_title')}
    </h2>
    {#if compact}
      <button type="button" class="link-btn mono" onclick={() => (app.route = 'nodes')}>
        {app.t('topology_inspect')}
        <Icon name="chevron" size={14} />
      </button>
    {/if}
  </div>

  <!-- 1. Smart Entry -> Exit Cascade Pair -->
  {#if hasCascade}
    <div class="group-block">
      <div class="group-head">{app.t('topo_group_cascade')}</div>
      <div class="chain-grid">
        <div class="tier">
          {#each entryNodes as n (n.id)}
            <button
              type="button"
              class="node-tile"
              style={`border-color:color-mix(in srgb, ${statusColor(n.status)} 45%, var(--border))`}
              onclick={() => onselectnode?.(n.id)}
            >
              <div class="row-between">
                <span class="row" style="gap:7px">
                  <span class="status-dot" class:ok={n.status === 'active'} class:err={n.status === 'offline'} class:warn={n.status === 'draining'}></span>
                  <strong class="tile-name">{n.name}</strong>
                </span>
                <span class="badge badge-accent">{roleLabel(n.role)}</span>
              </div>
              <div class="tile-meta mono">
                <span>{app.t('topo_clients')} →</span>
                <span>{nodePeersCount(n)} peers</span>
                {#if nodeTraffic(n) > 0}
                  <span>·</span>
                  <span>{formatBytes(nodeTraffic(n))}</span>
                {/if}
              </div>
            </button>
          {/each}
        </div>

        <div class="connector" aria-hidden="true">
          <div class="conn-line"></div>
          <span class="conn-label mono">AWG tunnel →</span>
          <div class="conn-line"></div>
        </div>

        <div class="tier">
          {#each exitNodes as n (n.id)}
            <button
              type="button"
              class="node-tile"
              style={`border-color:color-mix(in srgb, ${statusColor(n.status)} 45%, var(--border))`}
              onclick={() => onselectnode?.(n.id)}
            >
              <div class="row-between">
                <span class="row" style="gap:7px">
                  <span class="status-dot" class:ok={n.status === 'active'} class:err={n.status === 'offline'} class:warn={n.status === 'draining'}></span>
                  <strong class="tile-name">{n.name}</strong>
                </span>
                <span class="badge">{roleLabel(n.role)}</span>
              </div>
              <div class="tile-meta mono">
                <span>{n.last_audit?.system?.kernel_version ? `Linux ${n.last_audit.system.kernel_version.split('-')[0]}` : n.engine}</span>
                {#if n.last_audit?.system?.ram_percent !== undefined}
                  <span>·</span>
                  <span>RAM {Math.round(n.last_audit.system.ram_percent)}%</span>
                {/if}
              </div>
            </button>
          {/each}
          <div class="split-tile">
            <div class="row" style="gap:6px">
              <span class="status-dot ok"></span>
              <span class="tile-name" style="font-size:12.5px">{app.t('topology_direct_ru')}</span>
            </div>
            <span class="mono subtle" style="font-size:11px">SmartDNS</span>
          </div>
        </div>
      </div>
    </div>
  {/if}

  <!-- 2. Standalone VPN Servers -->
  {#if standaloneNodes.length > 0 || (!hasCascade && nodes.length > 0)}
    <div class="group-block" class:bordered={hasCascade}>
      <div class="group-head">{app.t('topo_group_standalone')} · <span class="subtle">{app.t('topo_direct_clients')}</span></div>
      <div class="standalone-grid">
        {#each (hasCascade ? standaloneNodes : nodes) as n (n.id)}
          <button
            type="button"
            class="node-tile"
            style={`border-color:color-mix(in srgb, ${statusColor(n.status)} 40%, var(--border))`}
            onclick={() => onselectnode?.(n.id)}
          >
            <div class="row-between">
              <span class="row" style="gap:7px">
                <span class="status-dot" class:ok={n.status === 'active'} class:err={n.status === 'offline'} class:warn={n.status === 'draining'}></span>
                <strong class="tile-name">{n.name}</strong>
              </span>
              <div class="row" style="gap:5px">
                {#if n.engine === 'docker'}
                  <span class="badge badge-warn">Nezia Lite</span>
                {/if}
                <span class="badge">{roleLabel(n.role)}</span>
              </div>
            </div>
            <div class="tile-meta mono">
              <span>{n.last_audit?.instances?.length ?? n.interfaces?.length ?? 0} ifaces</span>
              <span>·</span>
              <span>{nodePeersCount(n)} peers</span>
              {#if nodeTraffic(n) > 0}
                <span>·</span>
                <span>{formatBytes(nodeTraffic(n))}</span>
              {/if}
            </div>
          </button>
        {/each}
      </div>
    </div>
  {/if}

  <!-- 3. L4 Transit Relays -->
  {#if activeRelays.length > 0 || relayNodes.length > 0}
    <div class="group-block bordered">
      <div class="group-head">{app.t('topo_group_relays')}</div>
      <div class="relay-strip">
        {#each activeRelays as r (r.id)}
          <span class="badge badge-accent mono">
            {r.label} ({r.listen_host}:{r.listen_port}) → {nodeById.get(r.target_node_id)?.name ?? 'target'}:{r.target_port}
          </span>
        {/each}
        {#each relayNodes as rn (rn.id)}
          <button type="button" class="badge mono" style="cursor:pointer" onclick={() => onselectnode?.(rn.id)}>
            <span class="status-dot" class:ok={rn.status === 'active'} class:err={rn.status === 'offline'}></span>
            {rn.name} ({roleLabel(rn.role)})
          </button>
        {/each}
      </div>
    </div>
  {/if}
</div>

<style>
  .gold-ico {
    color: var(--accent);
    display: inline-flex;
  }

  .link-btn {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    border: none;
    background: transparent;
    color: var(--accent);
    font-size: 12px;
    cursor: pointer;
    padding: 2px 4px;
  }
  .link-btn:hover {
    text-decoration: underline;
  }

  .group-block {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .group-block.bordered {
    padding-top: 12px;
    border-top: 1px solid var(--border);
  }

  .group-head {
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--fg-secondary);
  }

  .chain-grid {
    display: grid;
    grid-template-columns: 1fr;
    gap: 10px;
    align-items: center;
  }

  @media (min-width: 720px) {
    .chain-grid {
      grid-template-columns: 1fr auto 1fr;
      gap: 14px;
    }
  }

  .tier {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .connector {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 8px;
    padding: 2px 0;
  }

  .conn-line {
    height: 1px;
    width: 24px;
    border-top: 1.5px dashed var(--accent);
    opacity: 0.7;
  }

  .conn-label {
    font-size: 10.5px;
    color: var(--accent);
    background: var(--accent-soft);
    padding: 2px 8px;
    border-radius: 999px;
    white-space: nowrap;
  }

  .node-tile {
    width: 100%;
    text-align: left;
    padding: 11px 13px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    cursor: pointer;
    display: flex;
    flex-direction: column;
    gap: 5px;
    transition: background 120ms ease;
  }
  .node-tile:hover {
    background: var(--bg-hover);
  }

  .tile-name {
    font-size: 13.5px;
    font-weight: 600;
    color: var(--fg-primary);
  }

  .tile-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    font-size: 11.5px;
    color: var(--fg-secondary);
  }

  .split-tile {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 12px;
    border-radius: 9px;
    border: 1px dashed var(--border-strong);
    background: var(--bg-canvas);
  }

  .standalone-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
    gap: 10px;
  }

  .relay-strip {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
  }
</style>
