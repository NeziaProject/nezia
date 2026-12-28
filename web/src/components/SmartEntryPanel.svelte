<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { formatRelativeTime } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { ExternalListSpec, NodeItem, SmartEntryPolicy, SmartEntryStatus, ULMCatalogItem } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import SmartEntryListEditor from './SmartEntryListEditor.svelte';

  interface Props {
    node: NodeItem;
    onUpdated: (info: { targetGen: number; detail: string }) => void;
  }

  let { node, onUpdated }: Props = $props();

  let catalog = $state<ULMCatalogItem[]>([]);
  let policy = $state<SmartEntryPolicy>({
    enabled: false,
    dns_port: 5353,
    block_dot: true,
    block_vpn_aaaa: true,
    enabled_lists: [],
    external_lists: [],
    custom_vpn: [],
    custom_bypass: [],
    sync_interval_hours: 24,
  });
  let status = $state<SmartEntryStatus | null>(null);
  let loadedNodeId = $state('');
  let loading = $state(true);
  let saving = $state(false);
  let syncing = $state(false);

  let search = $state('');
  let activeCat = $state('all');
  let showExtEditor = $state(false);

  // Custom entry form
  let newCustom = $state('');
  let newCustomRoute = $state<'vpn' | 'bypass'>('vpn');
  let customFilter = $state('');

  // Domain probe
  let probeDomain = $state('');
  let probeRes = $state<{ input: string; route: string; list: string } | null>(null);
  let probing = $state(false);

  let saveTimer: ReturnType<typeof setTimeout> | null = null;

  const ru = $derived(app.lang === 'ru');
  const enabledSet = $derived(new Set(policy.enabled_lists ?? []));
  const categories = $derived.by(() => {
    const cats = new Set<string>(['all']);
    for (const c of catalog) cats.add(c.category);
    return Array.from(cats);
  });
  const filteredCatalog = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return catalog.filter((item) => {
      if (activeCat !== 'all' && item.category !== activeCat) return false;
      if (!q) return true;
      return (
        item.name.toLowerCase().includes(q) ||
        item.id.toLowerCase().includes(q) ||
        item.description.toLowerCase().includes(q) ||
        item.description_ru.toLowerCase().includes(q)
      );
    });
  });
  const filteredCustomVPN = $derived(
    (policy.custom_vpn ?? []).filter((d) => !customFilter.trim() || d.toLowerCase().includes(customFilter.trim().toLowerCase()))
  );
  const filteredCustomBypass = $derived(
    (policy.custom_bypass ?? []).filter((d) => !customFilter.trim() || d.toLowerCase().includes(customFilter.trim().toLowerCase()))
  );

  function emptyPolicy(): SmartEntryPolicy {
    return {
      enabled: false,
      dns_port: 5353,
      block_dot: true,
      block_vpn_aaaa: true,
      enabled_lists: [],
      external_lists: [],
      custom_vpn: [],
      custom_bypass: [],
      sync_interval_hours: 24,
    };
  }

  $effect(() => {
    const id = node.id;
    if (saveTimer) {
      clearTimeout(saveTimer);
      saveTimer = null;
    }
    if (!id) return;
    if (id !== loadedNodeId) {
      loadedNodeId = id;
      policy = emptyPolicy();
      status = null;
      probeRes = null;
      void load(id);
    }
    return () => {
      if (saveTimer) {
        clearTimeout(saveTimer);
        saveTimer = null;
      }
    };
  });

  async function load(nodeId: string): Promise<void> {
    loading = true;
    try {
      const [catRes, seRes] = await Promise.all([api.getSmartEntryCatalog(), api.getNodeSmartEntry(nodeId)]);
      if (nodeId !== node.id) return;
      catalog = catRes.catalog ?? [];
      policy = {
        ...seRes.policy,
        enabled_lists: seRes.policy.enabled_lists ?? [],
        external_lists: seRes.policy.external_lists ?? [],
        custom_vpn: seRes.policy.custom_vpn ?? [],
        custom_bypass: seRes.policy.custom_bypass ?? [],
      };
      status = seRes.status;
    } catch (err) {
      if (nodeId !== node.id) return;
      app.toast(err instanceof ApiError ? err.message : 'Failed to load Smart Entry', 'err');
    } finally {
      if (nodeId === node.id) loading = false;
    }
  }

  function scheduleSave(detail = 'Smart Entry ULM'): void {
    if (saveTimer) clearTimeout(saveTimer);
    const targetNodeId = node.id;
    const snapshot: SmartEntryPolicy = {
      ...policy,
      enabled_lists: [...(policy.enabled_lists ?? [])],
      external_lists: [...(policy.external_lists ?? [])],
      custom_vpn: [...(policy.custom_vpn ?? [])],
      custom_bypass: [...(policy.custom_bypass ?? [])],
    };
    saveTimer = setTimeout(() => {
      saveTimer = null;
      void persistPolicy(detail, targetNodeId, snapshot);
    }, 450);
  }

  async function persistPolicy(detail: string, targetNodeId = node.id, payload: SmartEntryPolicy = policy): Promise<void> {
    saving = true;
    try {
      const res = await api.putNodeSmartEntry(targetNodeId, payload);
      if (targetNodeId === node.id) {
        policy = res.policy;
      }
      app.toast(ru ? 'Конфигурация Smart Entry поставлена в очередь' : 'Smart Entry config queued', 'info');
      onUpdated({ targetGen: res.desired_generation, detail });
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Save failed', 'err');
    } finally {
      saving = false;
    }
  }

  function toggleCatalog(id: string, checked: boolean): void {
    const next = new Set(policy.enabled_lists ?? []);
    if (checked) next.add(id);
    else next.delete(id);
    policy = { ...policy, enabled_lists: Array.from(next) };
    scheduleSave(`ULM list ${id}`);
  }

  function addExternalList(item: ExternalListSpec): void {
    policy = { ...policy, external_lists: [...(policy.external_lists ?? []), item] };
    showExtEditor = false;
    void persistPolicy(`External list ${item.name}`);
  }

  function removeExternalList(id: string): void {
    policy = { ...policy, external_lists: (policy.external_lists ?? []).filter((x) => x.id !== id) };
    void persistPolicy('Remove external list');
  }

  function addCustomEntry(e: SubmitEvent): void {
    e.preventDefault();
    const items = newCustom
      .split(/[\s,]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    if (items.length === 0) return;
    if (newCustomRoute === 'vpn') {
      const next = Array.from(new Set([...(policy.custom_vpn ?? []), ...items]));
      policy = { ...policy, custom_vpn: next };
    } else {
      const next = Array.from(new Set([...(policy.custom_bypass ?? []), ...items]));
      policy = { ...policy, custom_bypass: next };
    }
    newCustom = '';
    scheduleSave('Custom routing rule');
  }

  function removeCustomEntry(val: string, kind: 'vpn' | 'bypass'): void {
    if (kind === 'vpn') {
      policy = { ...policy, custom_vpn: (policy.custom_vpn ?? []).filter((x) => x !== val) };
    } else {
      policy = { ...policy, custom_bypass: (policy.custom_bypass ?? []).filter((x) => x !== val) };
    }
    scheduleSave('Remove custom rule');
  }

  async function syncNow(): Promise<void> {
    syncing = true;
    try {
      const res = await api.syncNodeSmartEntry(node.id);
      app.toast(ru ? 'Синхронизация ULM-списков запущена на агенте' : 'ULM sync triggered on agent', 'info');
      onUpdated({ targetGen: res.desired_generation, detail: 'Smart Entry ULM Sync' });
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Sync failed', 'err');
    } finally {
      syncing = false;
    }
  }

  async function runProbe(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!probeDomain.trim()) return;
    probing = true;
    try {
      probeRes = await api.probeNodeSmartEntry(node.id, probeDomain.trim());
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Probe failed', 'err');
    } finally {
      probing = false;
    }
  }

  function formatCat(cat: string): string {
    const map: Record<string, [string, string]> = {
      all: ['Все', 'All'],
      ai: ['AI', 'AI'],
      dev: ['Dev', 'Dev'],
      media: ['Медиа', 'Media'],
      messengers: ['Мессенджеры', 'Messengers'],
      social: ['Соцсети', 'Social'],
      gaming: ['Игры', 'Gaming'],
      community: ['Сообщество', 'Community'],
      bypass: ['Bypass', 'Bypass'],
    };
    const pair = map[cat];
    return pair ? (ru ? pair[0] : pair[1]) : cat;
  }
</script>

<div class="stack" style="gap:14px">
  <!-- Header & Telemetry Bar -->
  <section class="card stack" style="gap:12px">
    <div class="row-between" style="flex-wrap:wrap;gap:10px">
      <div class="stack" style="gap:3px">
        <h3 class="section-title">
          <span class="gold-ico"><Icon name="router" size={15} /></span>
          {ru ? 'Smart Entry · Встроенный Go DNS + ULM 2.0' : 'Smart Entry · Native Go DNS + ULM 2.0'}
          <HelpTip topic="smart_entry_mode" />
        </h3>
        <span class="muted" style="font-size:12px">
          {ru
            ? 'Нулевые внешние зависимости: встроенный Go DoH/DoT (:5353 + SO_MARK 0x10), Amnis RadixEngine и неразрушающий table inet brain.'
            : 'Zero external binaries: embedded Go DoH/DoT (:5353 + SO_MARK 0x10), Amnis RadixEngine, and non-destructive table inet brain.'}
        </span>
      </div>
      <div class="row" style="gap:8px;flex-wrap:wrap">
        <label class="row" style="gap:7px;font-size:13px;cursor:pointer">
          <input
            type="checkbox"
            checked={policy.enabled}
            onchange={(e) => {
              policy = { ...policy, enabled: (e.currentTarget as HTMLInputElement).checked };
              void persistPolicy(policy.enabled ? 'Enable Smart Entry' : 'Disable Smart Entry');
            }}
          />
          <strong>{policy.enabled ? (ru ? 'Включён' : 'Enabled') : ru ? 'Выключен' : 'Disabled'}</strong>
        </label>
        <button type="button" class="btn btn-sm btn-primary" disabled={syncing || !policy.enabled} onclick={() => void syncNow()}>
          <Icon name="refresh" size={13} />
          {syncing ? (ru ? 'Синхронизация…' : 'Syncing…') : ru ? 'Синхронизировать' : 'Sync Now'}
        </button>
      </div>
    </div>

    <!-- 4 KPI tiles (shared .grid-kpi: 2x2 on mobile PWA, 4x1 on desktop) -->
    <div class="grid-kpi">
      <div class="surface kpi-tile">
        <span class="subtle kpi-lbl">Go DNS (:5353) <HelpTip topic="smart_entry_dns" /></span>
        <strong class="mono" style="font-size:13.5px;color:{status?.dns_running ? 'var(--ok)' : 'var(--fg-secondary)'}">
          {status?.dns_running ? `Active · ${Math.round(status.cache_hit_pct ?? 0)}% hit` : ru ? 'Ожидает' : 'Idle'}
        </strong>
      </div>
      <div class="surface kpi-tile">
        <span class="subtle kpi-lbl">{ru ? 'VPN-домены' : 'VPN Domains'}</span>
        <strong class="mono" style="font-size:13.5px">{status?.vpn_domains ?? 0}</strong>
      </div>
      <div class="surface kpi-tile">
        <span class="subtle kpi-lbl">CIDR + Live @vpn_dst</span>
        <strong class="mono" style="font-size:13.5px">
          {status?.vpn_cidrs ?? 0} + <span style="color:var(--accent)">{status?.vpn_dst_live_count ?? 0} live</span>
        </strong>
      </div>
      <div class="surface kpi-tile">
        <span class="subtle kpi-lbl">{ru ? 'Последний Sync' : 'Last Sync'}</span>
        <strong class="mono" style="font-size:12.5px">
          {status?.last_sync_at ? formatRelativeTime(status.last_sync_at, app.lang) : '—'}
        </strong>
      </div>
    </div>

    {#if status?.last_sync_error}
      <div class="alert-warn">
        <Icon name="warn" size={14} />
        <span class="mono" style="font-size:11.5px">{status.last_sync_error}</span>
      </div>
    {/if}

    <!-- Domain Probe (Amnis style) -->
    <form class="row" style="gap:8px;flex-wrap:wrap" onsubmit={runProbe}>
      <input
        class="input mono"
        style="flex:1 1 200px;min-width:0"
        bind:value={probeDomain}
        placeholder={ru ? 'Проверить домен (например chatgpt.com или gosuslugi.ru)…' : 'Probe domain (e.g. chatgpt.com or example.org)…'}
      />
      <button type="submit" class="btn btn-sm" disabled={probing || !probeDomain.trim()}>
        <Icon name="search" size={12} />
        {ru ? 'Проверить маршрут' : 'Probe Route'}
      </button>
      <HelpTip topic="smart_entry_probe" />
      {#if probeRes}
        <span class={['badge mono', { 'badge-accent': probeRes.route === 'vpn', 'badge-warn': probeRes.route === 'bypass' }]}>
          {probeRes.input} → {probeRes.route.toUpperCase()}{probeRes.list ? ` (${probeRes.list})` : ''}
        </span>
      {/if}
    </form>
  </section>

  <!-- Catalog Lists (Amnis Lists.svelte parity) -->
  <section class="card stack" style="gap:12px">
    <div class="row-between" style="flex-wrap:wrap;gap:8px">
      <div class="row" style="gap:8px">
        <h3 class="section-title">{ru ? 'Каталог списков (Amnis ULM 2.0)' : 'Routing Lists Catalog (Amnis ULM 2.0)'}</h3>
        <span class="badge mono">{policy.enabled_lists?.length ?? 0}/{catalog.length}</span>
        {#if saving}<span class="subtle" style="font-size:11.5px">{ru ? 'Сохранение…' : 'Saving…'}</span>{/if}
      </div>
      <input
        class="input search-input"
        bind:value={search}
        placeholder={ru ? 'Поиск списков…' : 'Search lists…'}
      />
    </div>

    <div class="pills">
      {#each categories as cat (cat)}
        <button type="button" class={['pill', { active: activeCat === cat }]} onclick={() => (activeCat = cat)}>
          {formatCat(cat)}
        </button>
      {/each}
    </div>

    {#if loading}
      <p class="muted" style="margin:4px 0;font-size:12.5px">{ru ? 'Загрузка каталога…' : 'Loading catalog…'}</p>
    {:else}
      <div class="grid-2">
        {#each filteredCatalog as item (item.id)}
          {const checked = $derived(enabledSet.has(item.id))}
          {const cnt = $derived(status?.list_counts?.[item.id])}
          <label class={['surface list-card', { checked }]}>
            <input
              type="checkbox"
              {checked}
              onchange={(e) => toggleCatalog(item.id, (e.currentTarget as HTMLInputElement).checked)}
            />
            <div class="stack" style="gap:3px;min-width:0;flex:1">
              <div class="row-between" style="gap:6px">
                <strong style="font-size:13px">{item.name}</strong>
                <div class="row" style="gap:4px">
                  {#if cnt}<span class="badge mono">{cnt}</span>{/if}
                  <span class={['badge', { 'badge-warn': item.route_id === 0 }]}>
                    {item.route_id === 0 ? 'bypass' : formatCat(item.category)}
                  </span>
                </div>
              </div>
              <span class="muted" style="font-size:11.5px;line-height:1.35">
                {ru ? item.description_ru : item.description}
              </span>
            </div>
          </label>
        {/each}
      </div>
    {/if}
  </section>

  <!-- External User URL Lists -->
  <section class="card stack" style="gap:10px">
    <div class="row-between">
      <h3 class="section-title">
        {ru ? 'Внешние URL-списки' : 'External URL Lists'}
        <span class="badge mono">{policy.external_lists?.length ?? 0}</span>
      </h3>
      <button type="button" class="btn btn-sm btn-primary" onclick={() => (showExtEditor = !showExtEditor)}>
        <Icon name="plus" size={12} />
        {ru ? 'Добавить URL' : 'Add URL'}
      </button>
    </div>

    {#if showExtEditor}
      <SmartEntryListEditor onadd={addExternalList} oncancel={() => (showExtEditor = false)} />
    {/if}

    {#if (policy.external_lists?.length ?? 0) > 0}
      <div class="grid-2">
        {#each policy.external_lists ?? [] as ext (ext.id)}
          <div class="surface stack" style="gap:5px;padding:10px 12px">
            <div class="row-between">
              <strong style="font-size:13px">{ext.name}</strong>
              <div class="row" style="gap:5px">
                <span class={['badge', { 'badge-warn': ext.route_id === 0, 'badge-accent': ext.route_id !== 0 }]}>
                  {ext.route_id === 0 ? 'bypass' : 'vpn'}
                </span>
                <button type="button" class="btn btn-sm btn-danger" onclick={() => removeExternalList(ext.id)}>
                  <Icon name="x" size={11} />
                </button>
              </div>
            </div>
            <span class="mono muted" style="font-size:11px;word-break:break-all">{ext.url}</span>
          </div>
        {/each}
      </div>
    {/if}
  </section>

  <!-- Custom Rules: VPN vs Direct Bypass -->
  <section class="card stack" style="gap:10px">
    <div class="row-between" style="flex-wrap:wrap;gap:8px">
      <h3 class="section-title">{ru ? 'Свои домены и IP/CIDR' : 'Custom Domains & IP/CIDR Rules'}</h3>
      {#if (policy.custom_vpn?.length ?? 0) + (policy.custom_bypass?.length ?? 0) > 6}
        <input class="input" style="max-width:220px" bind:value={customFilter} placeholder={ru ? 'Фильтр…' : 'Filter…'} />
      {/if}
    </div>
    <form class="row" style="gap:6px;flex-wrap:wrap" onsubmit={addCustomEntry}>
      <input
        class="input mono"
        style="flex:1 1 180px;min-width:0"
        bind:value={newCustom}
        placeholder="example.com, 198.51.100.0/24"
      />
      <select class="select" style="flex:0 1 auto;width:auto;min-width:130px" bind:value={newCustomRoute}>
        <option value="vpn">{ru ? 'Через VPN' : 'Via VPN'}</option>
        <option value="bypass">{ru ? 'Напрямую (Bypass)' : 'Direct Bypass'}</option>
      </select>
      <button type="submit" class="btn btn-sm btn-primary" disabled={!newCustom.trim()}>
        <Icon name="plus" size={12} />
        {ru ? 'Добавить' : 'Add'}
      </button>
    </form>

    <div class="grid-2">
      <div class="surface stack" style="gap:7px;padding:10px 12px">
        <strong style="font-size:12.5px">
          {ru ? 'Через VPN' : 'Route via VPN'} ({filteredCustomVPN.length})
        </strong>
        <div class="pills entries-scroll">
          {#each filteredCustomVPN as d (d)}
            <button type="button" class="pill mono active" onclick={() => removeCustomEntry(d, 'vpn')}>
              {d} ×
            </button>
          {/each}
        </div>
      </div>
      <div class="surface stack" style="gap:7px;padding:10px 12px">
        <strong style="font-size:12.5px">
          {ru ? 'Напрямую (Bypass)' : 'Direct Bypass'} ({filteredCustomBypass.length})
        </strong>
        <div class="pills entries-scroll">
          {#each filteredCustomBypass as d (d)}
            <button type="button" class="pill mono" onclick={() => removeCustomEntry(d, 'bypass')}>
              {d} ×
            </button>
          {/each}
        </div>
      </div>
    </div>
  </section>

  <!-- Advanced Go DNS & nftables Settings + Recent Queries -->
  <details class="card">
    <summary class="section-title" style="cursor:pointer">
      {ru ? 'Параметры встроенного Go DNS, DoT и Live Query Log' : 'Embedded Go DNS, DoT Settings & Live Query Log'}
    </summary>
    <div class="stack" style="gap:12px;margin-top:12px">
      <div class="row" style="gap:16px;flex-wrap:wrap">
        <label class="row" style="gap:7px;font-size:12.5px;cursor:pointer">
          <input
            type="checkbox"
            bind:checked={policy.block_dot}
            onchange={() => scheduleSave('DoT filter')}
          />
          <span>{ru ? 'Блокировать DoT/DoQ (:853) от клиентов' : 'Reject client DoT/DoQ (:853)'}</span>
        </label>
        <label class="row" style="gap:7px;font-size:12.5px;cursor:pointer">
          <input
            type="checkbox"
            bind:checked={policy.block_vpn_aaaa}
            onchange={() => scheduleSave('AAAA filter')}
          />
          <span>{ru ? 'Фильтровать AAAA для VPN-доменов (анти-утечка IPv6)' : 'Filter AAAA on VPN domains (anti-IPv6 leak)'}</span>
        </label>
        <HelpTip topic="smart_entry_dot_aaaa" />
      </div>

      {#if (status?.recent_queries?.length ?? 0) > 0}
        <div class="table-wrap">
          <table class="data-table">
            <thead>
              <tr>
                <th>Domain</th>
                <th>Route</th>
                <th>List</th>
                <th>Source</th>
                <th>IPs</th>
              </tr>
            </thead>
            <tbody>
              {#each (status?.recent_queries ?? []).slice(-12).reverse() as q, idx (`${q.time}-${idx}`)}
                <tr>
                  <td class="mono">{q.domain}</td>
                  <td><span class={['badge', { 'badge-accent': q.route === 'vpn', 'badge-warn': q.route === 'bypass' }]}>{q.route}</span></td>
                  <td class="mono muted">{q.list || '—'}</td>
                  <td class="mono subtle">{q.source} · {q.took_ms}ms</td>
                  <td class="mono subtle">{(q.ips ?? []).slice(0, 2).join(', ') || '—'}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </div>
  </details>
</div>

<style>
  .gold-ico { color: var(--accent); display: inline-flex; }
  .kpi-tile {
    display: flex;
    flex-direction: column;
    gap: 3px;
    padding: 9px 11px;
    min-width: 0;
  }
  .kpi-lbl { font-size: 11px; }
  .search-input {
    width: 100%;
    max-width: 100%;
  }
  @media (min-width: 640px) {
    .search-input { max-width: 260px; }
  }
  .entries-scroll {
    max-height: 185px;
    overflow-y: auto;
    align-content: flex-start;
  }
  .list-card {
    display: flex;
    align-items: flex-start;
    gap: 9px;
    padding: 10px 12px;
    cursor: pointer;
    transition: border-color 140ms ease;
    min-width: 0;
  }
  .list-card.checked {
    border-color: color-mix(in srgb, var(--accent) 55%, var(--border));
    background: var(--accent-soft);
  }
</style>
