<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type { NodeItem } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';

  let nodes = $state<NodeItem[]>([]);
  let selectedIds = $state<Record<string, boolean>>({});
  let newUrl = $state('');
  let recommendedSelfUrl = $state('');
  let caCertPem = $state('');
  let busy = $state(false);
  let lastSummary = $state('');

  const ru = $derived(app.lang === 'ru');
  const remoteNodes = $derived(nodes.filter((n) => !n.is_control_plane));

  async function loadNodes(): Promise<void> {
    try {
      const [res, mtls] = await Promise.all([
        api.listNodes(),
        api.getMTLSSettings().catch(() => null),
      ]);
      nodes = res.nodes ?? [];
      if (mtls?.recommended_url) {
        recommendedSelfUrl = mtls.recommended_url;
      }
      const next: Record<string, boolean> = {};
      for (const n of nodes) {
        if (!n.is_control_plane) next[n.id] = true;
      }
      selectedIds = next;
    } catch {
      // ignore
    }
  }

  function selectAllToThisCP(): void {
    if (recommendedSelfUrl) newUrl = recommendedSelfUrl;
    const next: Record<string, boolean> = {};
    for (const n of remoteNodes) next[n.id] = true;
    selectedIds = next;
  }

  $effect(() => {
    void loadNodes();
  });

  async function submitRebind(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    const ids = remoteNodes.filter((n) => selectedIds[n.id]).map((n) => n.id);
    if (ids.length === 0) {
      app.toast(ru ? 'Выберите хотя бы одну удалённую ноду' : 'Select at least one remote node', 'err');
      return;
    }
    busy = true;
    lastSummary = '';
    try {
      const res = await api.rebindFleetCP({
        new_url: newUrl.trim(),
        ca_cert_pem: caCertPem.trim() || undefined,
        node_ids: ids,
      });
      lastSummary = ru
        ? `Поставлено в очередь: ${res.queued.map((q) => q.name).join(', ')} → ${res.new_url}`
        : `Queued: ${res.queued.map((q) => q.name).join(', ')} → ${res.new_url}`;
      app.toast(ru ? 'Команда Zero-SSH перепривязки отправлена агентам' : 'Zero-SSH rebind queued on agents', 'info');
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Rebind failed', 'err');
    } finally {
      busy = false;
    }
  }
</script>

<form class="card stack" style="gap:14px" onsubmit={submitRebind}>
  <div>
    <h2 class="section-title">
      <span class="accent-ico"><Icon name="network" size={15} /></span>
      {ru ? 'Перенос Control Plane (Zero-SSH Agent Rebind)' : 'Control Plane Migration (Zero-SSH Agent Rebind)'}
      <HelpTip topic="rebind_cp" />
    </h2>
    <p class="card-desc">
      {ru
        ? 'Переключает удалённые агенты на новый Control Plane без SSH. Каждый агент сначала проверяет доступность нового URL (fail-closed), делает бэкап agent.env, отчитывается и только затем перезапускается.'
        : 'Migrates remote agents to a new Control Plane without SSH. Each agent probes the target URL first (fail-closed), backs up agent.env, reports back, and only then restarts.'}
    </p>
  </div>

  <div class="field" style="max-width:520px">
    <div class="row-between" style="gap:8px;flex-wrap:wrap">
      <label for="rebind-url">{ru ? 'Новый URL Control Plane (mTLS :8443)' : 'New Control Plane URL (mTLS :8443)'}</label>
      {#if recommendedSelfUrl && remoteNodes.length > 0}
        <button type="button" class="btn btn-sm" onclick={selectAllToThisCP}>
          {ru ? 'Подставить этот CP и выбрать все' : 'Use This CP & Select All'}
        </button>
      {/if}
    </div>
    <input
      id="rebind-url"
      class="input mono"
      bind:value={newUrl}
      required
      placeholder="https://203.0.113.5:8443"
    />
  </div>

  {#if remoteNodes.length > 0}
    <div class="stack" style="gap:6px">
      <span class="muted" style="font-size:12px">{ru ? 'Целевые удалённые узлы (локальный CP исключён автоматически):' : 'Target remote nodes (local CP excluded automatically):'}</span>
      <div class="pills">
        {#each remoteNodes as n (n.id)}
          <label class="pill" style="cursor:pointer">
            <input type="checkbox" bind:checked={selectedIds[n.id]} />
            <span class="mono">{n.name}</span>
          </label>
        {/each}
      </div>
    </div>
  {:else}
    <p class="muted" style="margin:0;font-size:12.5px">
      {ru ? 'Удалённых узлов пока нет.' : 'No remote fleet nodes enrolled yet.'}
    </p>
  {/if}

  <details class="surface" style="padding:8px 11px">
    <summary class="muted" style="font-size:12px;cursor:pointer">
      {ru ? 'Опционально: новый Root CA PEM (не нужен после nezia promote-cp)' : 'Optional: new Root CA PEM (not needed after nezia promote-cp)'}
    </summary>
    <textarea
      class="textarea mono"
      rows="3"
      style="margin-top:8px"
      bind:value={caCertPem}
      placeholder="-----BEGIN CERTIFICATE-----"
    ></textarea>
  </details>

  {#if lastSummary}
    <div class="surface mono" style="padding:8px 11px;font-size:12px;color:var(--ok)">{lastSummary}</div>
  {/if}

  <div class="card-footer">
    <button type="submit" class="btn btn-primary btn-sm" disabled={busy || remoteNodes.length === 0 || !newUrl.trim()}>
      <Icon name="refresh" size={13} />
      {busy ? (ru ? 'Отправка…' : 'Queueing…') : ru ? 'Перепривязать агентов' : 'Rebind Selected Agents'}
    </button>
  </div>
</form>

<style>
  .accent-ico {
    color: var(--accent);
    display: inline-flex;
  }
</style>
