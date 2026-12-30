<script lang="ts">
  import { onMount } from 'svelte';
  import EditNodeModal from '../components/EditNodeModal.svelte';
  import EnrolNodeModal from '../components/EnrolNodeModal.svelte';
  import FleetHealthModal from '../components/FleetHealthModal.svelte';
  import HardenSSHModal from '../components/HardenSSHModal.svelte';
  import HelpTip from '../components/HelpTip.svelte';
  import Icon from '../components/Icon.svelte';
  import LiteMigrateModal from '../components/LiteMigrateModal.svelte';
  import ModalSheet from '../components/ModalSheet.svelte';
  import NodeActionBanner, { type NodeOpResult, type PendingNodeOp } from '../components/NodeActionBanner.svelte';
  import NodeMeshPanel from '../components/NodeMeshPanel.svelte';
  import NodeTelemetryCard from '../components/NodeTelemetryCard.svelte';
  import NodeUplinksCard from '../components/NodeUplinksCard.svelte';
  import RelayModal from '../components/RelayModal.svelte';
  import ScenarioWizardModal from '../components/ScenarioWizardModal.svelte';
  import SetupAWGModal from '../components/SetupAWGModal.svelte';
  import SmartEntryPanel from '../components/SmartEntryPanel.svelte';
  import TopologySvg from '../components/TopologySvg.svelte';
  import { api, ApiError } from '../lib/api';
  import { formatBytes, formatRelativeTime } from '../lib/format';
  import { sseClient } from '../lib/sse';
  import { app } from '../lib/store.svelte';
  import type { FleetEvent, NodeItem, RelayForward } from '../lib/types';

  let nodes = $state<NodeItem[]>([]);
  let defaultAgentUrl = $state('');
  let relays = $state<RelayForward[]>([]);
  let events = $state<FleetEvent[]>([]);
  let selectedId = $state('');
  let nodeTab = $state<'overview' | 'networks' | 'smart-entry'>('overview');
  let enrolOpen = $state(false);
  let relayOpen = $state(false);
  let healthOpen = $state(false);
  let scenarioOpen = $state(false);
  let liteModalOpen = $state(false);
  let setupAWGOpen = $state(false);
  let hardenSSHOpen = $state(false);
  let editNodeOpen = $state(false);
  let confirmRelayDeleteId = $state<string | null>(null);
  let deleteTarget = $state<NodeItem | null>(null);
  let deleteConfirmText = $state('');
  let deletingNode = $state(false);
  let pendingOps = $state<Record<string, PendingNodeOp>>({});
  let opResults = $state<Record<string, NodeOpResult>>({});
  let nowMs = $state(Date.now());

  const selectedNode = $derived(nodes.find((n) => n.id === selectedId) ?? nodes[0] ?? null);
  const showSmartEntryTab = $derived(selectedNode?.role === 'entry');
  $effect(() => {
    if (nodeTab === 'smart-entry' && !showSmartEntryTab) {
      nodeTab = 'overview';
    }
  });
  const hasActiveSync = $derived(
    Object.keys(pendingOps).length > 0 || nodes.some((n) => n.reported_generation < n.desired_generation)
  );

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

  function extractReconcileDetail(nodeId: string, gen: number, evList: FleetEvent[]): { ok: boolean; detail: string } {
    const revNeedle = `rev ${gen} `;
    for (const ev of evList) {
      if (ev.node_id !== nodeId) continue;
      if (ev.kind !== 'node_reconcile' && ev.kind !== 'node_reconcile_error') continue;
      if (!ev.message.includes(revNeedle)) continue;
      const idx = ev.message.indexOf(': ');
      return {
        ok: ev.kind !== 'node_reconcile_error',
        detail: idx >= 0 ? ev.message.slice(idx + 2) : ev.message,
      };
    }
    return { ok: true, detail: '' };
  }

  async function load(silent = false): Promise<void> {
    try {
      const [nRes, rRes, evRes] = await Promise.all([api.listNodes(), api.listRelays(), api.listEvents(16)]);
      nodes = nRes.nodes ?? [];
      if (nRes.default_agent_url) {
        defaultAgentUrl = nRes.default_agent_url;
      }
      relays = rRes.relays ?? [];
      events = evRes.events ?? [];
      app.nodeCount = nodes.length;
      if (!selectedId && nodes[0]) {
        selectedId = nodes[0].id;
      }

      // Resolve any completed pending operations once the agent reports >= targetGen.
      let changedPending = false;
      const nextPending = { ...pendingOps };
      const nextResults = { ...opResults };
      for (const n of nodes) {
        const op = nextPending[n.id];
        if (!op || n.reported_generation < op.targetGen) continue;
        const outcome = extractReconcileDetail(n.id, op.targetGen, events);
        delete nextPending[n.id];
        changedPending = true;
        nextResults[n.id] = {
          ok: outcome.ok,
          kind: op.kind,
          targetGen: op.targetGen,
          detail: outcome.detail,
          at: Date.now(),
        };
        app.toast(
          outcome.ok ? `${n.name}: ${app.t('op_done_title')}` : `${n.name}: ${app.t('op_error_title')}`,
          outcome.ok ? 'ok' : 'err'
        );
      }
      if (changedPending) {
        pendingOps = nextPending;
        opResults = nextResults;
      }
    } catch (err) {
      if (!silent) {
        app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
      }
    }
  }

  $effect(() => {
    if (app.selectedNodeId) {
      selectedId = app.selectedNodeId;
      app.selectedNodeId = '';
    }
  });

  onMount(() => {
    void load();
    const unsub = sseClient.subscribe((ev) => {
      if (
        ev.type === 'node.report' ||
        ev.type === 'node.registered' ||
        ev.type === 'node.online' ||
        ev.type === 'node.offline' ||
        ev.type === 'node.reconcile_error' ||
        ev.type === 'node.reconcile_recovered' ||
        ev.type === 'node.adopted'
      ) {
        void load(true);
      }
    });
    return unsub;
  });

  $effect(() => {
    if (!hasActiveSync) return;
    nowMs = Date.now();
    const tick = setInterval(() => {
      nowMs = Date.now();
    }, 1000);
    const poll = setInterval(() => {
      void load(true);
    }, 4000);
    return () => {
      clearInterval(tick);
      clearInterval(poll);
    };
  });

  async function harden(id: string): Promise<void> {
    try {
      const res = await api.hardenNode(id);
      const nextResults = { ...opResults };
      delete nextResults[id];
      opResults = nextResults;
      pendingOps = {
        ...pendingOps,
        [id]: {
          kind: 'harden',
          targetGen: res.desired_generation,
          startedAt: Date.now(),
          profile: res.hardening_profile,
        },
      };
      app.toast(app.t('harden_queued'), 'info');
      void load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  async function reconcile(id: string): Promise<void> {
    try {
      const res = await api.reconcileNode(id);
      const nextResults = { ...opResults };
      delete nextResults[id];
      opResults = nextResults;
      pendingOps = {
        ...pendingOps,
        [id]: {
          kind: 'reconcile',
          targetGen: res.desired_generation,
          startedAt: Date.now(),
        },
      };
      app.toast(app.t('sync_pending'), 'info');
      void load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }

  function dismissOpResult(id: string): void {
    const next = { ...opResults };
    delete next[id];
    opResults = next;
  }

  function handleAWGSetupStarted(nodeId: string, info: { targetGen: number; ifaceName: string; port: number }): void {
    const nextResults = { ...opResults };
    delete nextResults[nodeId];
    opResults = nextResults;
    pendingOps = {
      ...pendingOps,
      [nodeId]: {
        kind: 'awg_setup',
        targetGen: info.targetGen,
        startedAt: Date.now(),
        profile: `${info.ifaceName} :${info.port}/udp`,
      },
    };
    void load();
  }

  function handleSSHHardenStarted(nodeId: string, info: { targetGen: number; detail: string }): void {
    const nextResults = { ...opResults };
    delete nextResults[nodeId];
    opResults = nextResults;
    pendingOps = {
      ...pendingOps,
      [nodeId]: {
        kind: 'ssh_harden',
        targetGen: info.targetGen,
        startedAt: Date.now(),
        profile: info.detail || 'SSH Key-Only',
      },
    };
    void load();
  }

  async function toggleSafeMerge(n: NodeItem): Promise<void> {
    await api.patchNode(n.id, { safe_merge: !n.safe_merge });
    app.toast(app.t('saved'));
    void load();
  }

  function openDeleteNodeModal(n: NodeItem): void {
    if (n.is_control_plane) return;
    deleteTarget = n;
    deleteConfirmText = '';
  }

  function closeDeleteNodeModal(): void {
    if (deletingNode) return;
    deleteTarget = null;
    deleteConfirmText = '';
  }

  async function confirmRemoveNode(): Promise<void> {
    if (!deleteTarget || deleteConfirmText.trim() !== deleteTarget.name) return;
    deletingNode = true;
    try {
      await api.deleteNode(deleteTarget.id);
      if (selectedId === deleteTarget.id) {
        selectedId = '';
      }
      deleteTarget = null;
      deleteConfirmText = '';
      app.toast(app.t('node_deleted'));
      void load();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      deletingNode = false;
    }
  }

  async function toggleRelay(r: RelayForward): Promise<void> {
    await api.patchRelay(r.id, { enabled: !r.enabled });
    void load();
  }

  async function removeRelay(id: string): Promise<void> {
    await api.deleteRelay(id);
    confirmRelayDeleteId = null;
    app.toast(app.t('delete'));
    void load();
  }
</script>

<div class="stack" style="gap:16px">
  <div class="row-between">
    <h1 class="page-title">
      {nodes.length >= 2 ? `${app.t('nav_nodes')} (${nodes.length})` : app.t('nav_server')}
    </h1>
    <div class="row" style="flex-wrap:wrap">
      <button type="button" class="btn" onclick={() => (healthOpen = true)}>
        <Icon name="activity" size={14} />
        {app.lang === 'ru' ? 'Healthcheck' : 'Healthcheck'}
      </button>
      <button type="button" class="btn" onclick={() => (scenarioOpen = true)}>
        <Icon name="network" size={14} />
        {app.lang === 'ru' ? 'Сценарии' : 'Scenarios'}
      </button>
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
          class={['node-tab', { active: selectedNode?.id === n.id }]}
          onclick={() => (selectedId = n.id)}
        >
          <span class={['status-dot', { ok: n.status === 'active', err: n.status === 'offline', warn: n.status === 'draining' }]}></span>
          <span class="tab-name">{n.name}</span>
          <span class={['badge', { 'badge-accent': n.role === 'entry' || n.role === 'relay' }]}>
            {roleLabel(n.role)}
          </span>
        </button>
      {/each}
    </div>
  {/if}

  <!-- Selected Node Detail Card + Nezia Lite Guide + Telemetry & Security -->
  {#if selectedNode}
    {const n = $derived(selectedNode)}
    {const synced = $derived(n.reported_generation >= n.desired_generation)}
    {const hasVPNIfaces = $derived(Boolean((n.interfaces && n.interfaces.length > 0) || (n.last_audit?.instances && n.last_audit.instances.length > 0)))}
    <div class="card stack">
      <div class="row-between">
        <div class="row" style="flex-wrap:wrap;gap:8px">
          <span class={['status-dot', { ok: n.status === 'active', err: n.status === 'offline', warn: n.status === 'draining' }]}></span>
          <strong style="font-size:16px">{n.name}</strong>
          {#if n.is_control_plane}
            <span class="badge badge-ok">{app.t('node_cp_badge')}</span>
          {/if}
          <HelpTip topic="node_roles" alwaysShow>
            <span class="badge badge-accent">{roleLabel(n.role)}</span>
          </HelpTip>
          {#if n.engine === 'docker'}
            <HelpTip topic="awg_engine" alwaysShow>
              <span class="badge badge-warn">Nezia Lite · Docker</span>
            </HelpTip>
          {:else}
            <HelpTip topic="awg_engine" alwaysShow>
              <span class="badge">{engineLabel(n.engine)}</span>
            </HelpTip>
          {/if}
        </div>
        <div class="row" style="gap:8px">
          <span
            class={['badge', { 'badge-ok': synced, 'badge-warn': !synced }]}
            title={`Generation ${n.reported_generation}/${n.desired_generation}`}
          >
            {synced ? app.t('sync_synced') : app.t('sync_pending')}
          </span>
          <span class="mono muted" style="font-size:12px">{formatRelativeTime(n.last_seen_at, app.lang)}</span>
        </div>
      </div>

      <p class="relation-text">{nodeRelationText(n)}</p>

      {#if n.role !== 'relay' && !hasVPNIfaces}
        <div class="setup-vpn-banner">
          <div class="stack" style="gap:4px">
            <strong style="font-size:13.5px;color:var(--accent)">
              {app.lang === 'ru' ? 'VPN-протокол ещё не развёрнут на этом сервере' : 'VPN Protocol Not Deployed on This Server Yet'}
            </strong>
            <span class="muted" style="font-size:12px">
              {app.lang === 'ru'
                ? 'Агент подключён. Нажмите кнопку справа, чтобы развернуть AmneziaWG 3.1+ Mode A (DKMS + конфиг + ключи прямо на VDS) без SSH.'
                : 'Agent is online. Click to deploy AmneziaWG 3.1+ Mode A (kernel DKMS + config + on-host keys) directly without SSH.'}
            </span>
          </div>
          <button type="button" class="btn btn-primary btn-sm" disabled={Boolean(pendingOps[n.id])} onclick={() => (setupAWGOpen = true)}>
            <Icon name="plus" size={13} />
            {app.lang === 'ru' ? 'Развернуть AmneziaWG 3.1+' : 'Deploy AmneziaWG 3.1+'}
          </button>
        </div>
      {/if}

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

      <NodeActionBanner
        node={n}
        pending={pendingOps[n.id] ?? null}
        result={opResults[n.id] ?? null}
        {nowMs}
        ondismiss={() => dismissOpResult(n.id)}
      />

      <div class="row-between" style="padding-top:8px;border-top:1px solid var(--border)">
        <div class="row" style="flex-wrap:wrap">
          {#if n.role !== 'relay'}
            <button type="button" class="btn btn-sm" disabled={Boolean(pendingOps[n.id])} onclick={() => (setupAWGOpen = true)}>
              <Icon name="plus" size={13} />
              AWG 3.1+
            </button>
          {/if}
          <button type="button" class="btn btn-sm" disabled={Boolean(pendingOps[n.id])} onclick={() => harden(n.id)}>
            {#if pendingOps[n.id]?.kind === 'harden'}
              <span class="btn-spin" aria-hidden="true"></span>
              {app.t('harden_running')}
            {:else}
              <Icon name="shield" size={13} />
              {app.t('harden')}
            {/if}
          </button>
          <button type="button" class="btn btn-sm" disabled={Boolean(pendingOps[n.id])} onclick={() => reconcile(n.id)}>
            {#if pendingOps[n.id]?.kind === 'reconcile'}
              <span class="btn-spin" aria-hidden="true"></span>
              {app.t('reconcile_running')}
            {:else}
              <Icon name="refresh" size={13} />
              {app.t('reconcile')}
            {/if}
          </button>
          <button type="button" class="btn btn-sm" onclick={() => (editNodeOpen = true)}>
            <Icon name="settings" size={13} />
            {app.lang === 'ru' ? 'Настроить' : 'Configure'}
          </button>
          <button type="button" class="btn btn-sm" onclick={() => toggleSafeMerge(n)}>
            Safe-Merge: {n.safe_merge ? 'ON' : 'OFF'}
          </button>
        </div>
        <button
          type="button"
          class="btn btn-sm btn-danger"
          disabled={Boolean(n.is_control_plane)}
          title={n.is_control_plane ? app.t('node_cp_delete_protected') : app.t('node_delete_title')}
          onclick={() => openDeleteNodeModal(n)}
        >
          <Icon name={n.is_control_plane ? 'shield' : 'trash'} size={13} />
          {app.t('delete')}
        </button>
      </div>
    </div>

    <!-- Selected Node Sub-Tabs (Progressive Disclosure) -->
    <div class="node-subtabs" role="tablist">
      <button type="button" role="tab" aria-selected={nodeTab === 'overview'} class={['subtab-btn', { active: nodeTab === 'overview' }]} onclick={() => (nodeTab = 'overview')}>
        <Icon name="activity" size={14} />
        {app.lang === 'ru' ? 'Обзор и аудит' : 'Overview & Audit'}
      </button>
      {#if n.role !== 'relay'}
        <button type="button" role="tab" aria-selected={nodeTab === 'networks'} class={['subtab-btn', { active: nodeTab === 'networks' }]} onclick={() => (nodeTab = 'networks')}>
          <Icon name="shield" size={14} />
          {app.lang === 'ru' ? 'Сети и Stealth ACL' : 'Networks & Stealth ACL'}
          {#if (n.interfaces?.length ?? 0) > 0}
            <span class="badge mono">{n.interfaces?.length}</span>
          {/if}
        </button>
      {/if}
      {#if showSmartEntryTab}
        <button type="button" role="tab" aria-selected={nodeTab === 'smart-entry'} class={['subtab-btn', { active: nodeTab === 'smart-entry' }]} onclick={() => (nodeTab = 'smart-entry')}>
          <Icon name="router" size={14} />
          {app.lang === 'ru' ? 'Smart Entry и аплинки' : 'Smart Entry & Uplinks'}
        </button>
      {/if}
    </div>

    {#if nodeTab === 'overview'}
      {#key n.id}
        <NodeTelemetryCard node={n} onHardenSSH={() => (hardenSSHOpen = true)} />
      {/key}
    {:else if nodeTab === 'networks'}
      <NodeMeshPanel
        node={n}
        fleetNodes={nodes}
        onAddNetwork={() => (setupAWGOpen = true)}
        onUpdated={(info) => {
          pendingOps = {
            ...pendingOps,
            [n.id]: { kind: 'reconcile', targetGen: info.targetGen, startedAt: Date.now(), profile: info.detail },
          };
          void load();
        }}
      />
    {:else if nodeTab === 'smart-entry'}
      <NodeUplinksCard
        node={n}
        fleetNodes={nodes}
        onUpdated={(info) => {
          pendingOps = {
            ...pendingOps,
            [n.id]: { kind: 'reconcile', targetGen: info.targetGen, startedAt: Date.now(), profile: info.detail },
          };
          void load();
        }}
      />
      <SmartEntryPanel
        node={n}
        onUpdated={(info) => {
          pendingOps = {
            ...pendingOps,
            [n.id]: { kind: 'reconcile', targetGen: info.targetGen, startedAt: Date.now(), profile: info.detail },
          };
          void load();
        }}
      />
    {/if}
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
                <td><span class={['badge', { 'badge-ok': r.enabled }]}>{r.enabled ? 'on' : 'off'}</span></td>
                <td class="row">
                  <button type="button" class="btn btn-sm" onclick={() => toggleRelay(r)}>
                    {r.enabled ? 'Disable' : 'Enable'}
                  </button>
                  {#if confirmRelayDeleteId === r.id}
                    <button type="button" class="btn btn-sm btn-danger" onclick={() => removeRelay(r.id)}>
                      {app.lang === 'ru' ? 'Да, удалить' : 'Confirm'}
                    </button>
                    <button type="button" class="btn btn-sm" onclick={() => (confirmRelayDeleteId = null)}>
                      {app.t('cancel')}
                    </button>
                  {:else}
                    <button type="button" class="btn btn-sm btn-danger" onclick={() => (confirmRelayDeleteId = r.id)}>
                      <Icon name="x" size={12} />
                    </button>
                  {/if}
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
              <span class={['badge', { 'badge-err': ev.severity === 'crit', 'badge-warn': ev.severity === 'warn', 'badge-ok': ev.severity === 'info' }]}>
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

<EnrolNodeModal
  open={enrolOpen}
  defaultControlPlaneUrl={defaultAgentUrl}
  existingNodes={nodes}
  onclose={() => (enrolOpen = false)}
  oncreated={() => void load()}
/>
<EditNodeModal
  node={selectedNode}
  open={editNodeOpen}
  onclose={() => (editNodeOpen = false)}
  onsaved={() => void load()}
/>
<RelayModal open={relayOpen} {nodes} onclose={() => (relayOpen = false)} oncreated={() => void load()} />
<LiteMigrateModal open={liteModalOpen} node={selectedNode} onclose={() => (liteModalOpen = false)} />
<SetupAWGModal
  node={selectedNode}
  open={setupAWGOpen}
  onclose={() => (setupAWGOpen = false)}
  onstarted={(info) => {
    if (selectedNode) handleAWGSetupStarted(selectedNode.id, info);
  }}
/>
<HardenSSHModal
  node={selectedNode}
  open={hardenSSHOpen}
  onclose={() => (hardenSSHOpen = false)}
  onstarted={(info) => {
    if (selectedNode) handleSSHHardenStarted(selectedNode.id, info);
  }}
/>

<ModalSheet
  open={Boolean(deleteTarget)}
  title={deleteTarget ? `${app.t('node_delete_title')}: ${deleteTarget.name}` : app.t('node_delete_title')}
  onclose={closeDeleteNodeModal}
>
  {#if deleteTarget}
    {const attachedRelays = $derived(relays.filter((r) => r.relay_node_id === deleteTarget?.id || r.target_node_id === deleteTarget?.id).length)}
    <div class="stack" style="gap:12px">
      <p class="muted" style="margin:0;font-size:13px;line-height:1.45">
        {app.t('node_delete_warn')}
      </p>
      <div class="surface" style="padding:10px 12px;font-size:12.5px">
        <div class="row-between">
          <span class="muted">{app.t('col_node')}</span>
          <strong class="mono">{deleteTarget.name}</strong>
        </div>
        <div class="row-between" style="margin-top:6px">
          <span class="muted">{app.t('kpi_active_peers')}</span>
          <strong class="mono">{deleteTarget.peer_count ?? 0}</strong>
        </div>
        <div class="row-between" style="margin-top:6px">
          <span class="muted">{app.t('relays_title')}</span>
          <strong class="mono">{attachedRelays}</strong>
        </div>
      </div>
      <label class="stack" style="gap:6px">
        <span class="muted" style="font-size:12.5px">
          {app.t('node_delete_type_label')}: <strong class="mono">{deleteTarget.name}</strong>
        </span>
        <input
          type="text"
          class="input mono"
          placeholder={deleteTarget.name}
          autocomplete="off"
          bind:value={deleteConfirmText}
        />
      </label>
      <div class="row" style="justify-content:flex-end;gap:8px">
        <button type="button" class="btn" disabled={deletingNode} onclick={closeDeleteNodeModal}>
          {app.t('cancel')}
        </button>
        <button
          type="button"
          class="btn btn-danger"
          disabled={deletingNode || deleteConfirmText.trim() !== deleteTarget.name}
          onclick={() => void confirmRemoveNode()}
        >
          <Icon name="trash" size={13} />
          {app.t('node_delete_confirm')}
        </button>
      </div>
    </div>
  {/if}
</ModalSheet>

<FleetHealthModal open={healthOpen} onclose={() => (healthOpen = false)} />
<ScenarioWizardModal open={scenarioOpen} {nodes} onclose={() => (scenarioOpen = false)} onapplied={() => void load()} />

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

  .node-subtabs {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    padding: 4px;
    border-radius: 11px;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
  }

  .subtab-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: 1 1 auto;
    min-height: 36px;
    gap: 7px;
    padding: 7px 12px;
    border-radius: 8px;
    border: 1px solid transparent;
    background: transparent;
    color: var(--fg-secondary);
    font-size: 12.5px;
    font-weight: 500;
    cursor: pointer;
    transition: background 130ms ease, color 130ms ease, border-color 130ms ease;
  }
  @media (min-width: 640px) {
    .subtab-btn {
      flex: 0 0 auto;
    }
  }

  .subtab-btn:hover {
    color: var(--fg-primary);
  }

  .subtab-btn.active {
    background: var(--bg-card);
    border-color: color-mix(in srgb, var(--accent) 45%, var(--border));
    color: var(--accent);
    font-weight: 600;
  }

  .relation-text {
    margin: 0;
    font-size: 13px;
    color: var(--fg-secondary);
    line-height: 1.45;
  }

  .lite-banner,
  .setup-vpn-banner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
    padding: 12px 14px;
    border-radius: 10px;
    border: 1px solid rgba(245, 180, 0, 0.35);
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

  .btn-spin {
    width: 12px;
    height: 12px;
    border-radius: 999px;
    border: 2px solid currentColor;
    border-top-color: transparent;
    display: inline-block;
    animation: btn-rot 0.75s linear infinite;
  }

  @keyframes btn-rot {
    to { transform: rotate(360deg); }
  }
</style>
