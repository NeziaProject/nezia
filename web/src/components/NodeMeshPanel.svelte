<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type { MeshPolicy, MeshRoutedHint, MeshRule, NodeInterface, NodeItem } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';

  interface Props {
    node: NodeItem;
    fleetNodes?: NodeItem[];
    onAddNetwork: () => void;
    onUpdated: (info: { targetGen: number; detail: string }) => void;
  }

  let { node, fleetNodes = [], onAddNetwork, onUpdated }: Props = $props();

  let policy = $state<MeshPolicy>({ mss_clamping: false, p2p_ifaces: [], bridges: [] });
  let hints = $state<MeshRoutedHint[]>([]);
  let loadedNodeId = $state('');
  let savingMesh = $state(false);
  let busyIface = $state('');
  let editingACLFor = $state('');
  let aclDraft = $state<string[]>([]);
  let aclNewInput = $state('');

  let newFrom = $state('');
  let newTo = $state('');
  let newCidrs = $state('');

  const ru = $derived(app.lang === 'ru');
  const ifaces = $derived(node.interfaces ?? []);
  const awgIfaces = $derived(ifaces.filter((i) => i.protocol === 'awg'));
  const shouldShow = $derived(ifaces.length >= 1 || hints.length > 0);
  const fleetQuickIPs = $derived.by(() => {
    const out: Array<{ label: string; cidr: string }> = [];
    for (const fn of fleetNodes) {
      if (fn.id === node.id || !fn.endpoint) continue;
      const host = fn.endpoint.replace(/^\[?([^\]]+)\]?(:\d+)?$/, '$1').trim();
      if (/^\d{1,3}(\.\d{1,3}){3}$/.test(host)) {
        out.push({ label: fn.name, cidr: `${host}/32` });
      }
    }
    return out;
  });

  function openACLEditor(iface: NodeInterface): void {
    if (editingACLFor === iface.name) {
      editingACLFor = '';
      return;
    }
    editingACLFor = iface.name;
    aclDraft = [...(iface.allowed_sources ?? [])];
    aclNewInput = '';
  }

  function addACLSource(raw: string): void {
    const items = raw
      .split(/[\s,]+/)
      .map((s) => s.trim())
      .filter(Boolean);
    const next = [...aclDraft];
    for (const it of items) {
      if (!next.includes(it)) next.push(it);
    }
    aclDraft = next;
    aclNewInput = '';
  }

  function removeACLSource(cidr: string): void {
    aclDraft = aclDraft.filter((x) => x !== cidr);
  }

  async function saveACL(iface: NodeInterface): Promise<void> {
    if (aclNewInput.trim()) addACLSource(aclNewInput);
    await updateIface(iface, { allowed_sources: aclDraft });
    editingACLFor = '';
  }

  $effect(() => {
    const id = node.id;
    if (!id || id === loadedNodeId) return;
    loadedNodeId = id;
    policy = { mss_clamping: false, p2p_ifaces: [], bridges: [] };
    hints = [];
    editingACLFor = '';
    aclDraft = [];
    aclNewInput = '';
    void loadMesh(id);
  });

  $effect(() => {
    if (awgIfaces.length >= 2) {
      if (!newFrom || !awgIfaces.some((i) => i.name === newFrom)) {
        newFrom = (awgIfaces.find((i) => i.client_params?.network_role === 'roam') ?? awgIfaces[0])?.name ?? '';
      }
      if (!newTo || newTo === newFrom || !awgIfaces.some((i) => i.name === newTo)) {
        newTo = (awgIfaces.find((i) => i.name !== newFrom) ?? awgIfaces[1])?.name ?? '';
      }
    }
  });

  async function loadMesh(nodeId: string): Promise<void> {
    try {
      const res = await api.getNodeMesh(nodeId);
      if (nodeId !== node.id) return;
      policy = {
        mss_clamping: Boolean(res.policy?.mss_clamping),
        p2p_ifaces: [...(res.policy?.p2p_ifaces ?? [])],
        bridges: [...(res.policy?.bridges ?? [])],
      };
      hints = res.routed_hints ?? [];
    } catch {
      // ignore if node has no mesh yet
    }
  }

  async function updateIface(
    iface: NodeInterface,
    patch: {
      manage_mode?: 'managed' | 'safe_merge' | 'readonly';
      network_role?: 'vpn' | 'home' | 'roam' | 'infra';
      allowed_sources?: string[];
    }
  ): Promise<void> {
    busyIface = iface.name;
    try {
      const res = await api.patchNodeInterface(node.id, iface.name, patch);
      app.toast(app.t('saved'));
      const label = patch.allowed_sources !== undefined
        ? `Stealth ACL (${patch.allowed_sources.length} IP)`
        : (patch.manage_mode ?? patch.network_role ?? 'updated');
      onUpdated({ targetGen: res.desired_generation, detail: `${iface.name}: ${label}` });
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busyIface = '';
    }
  }

  function toggleP2P(name: string): void {
    const list = policy.p2p_ifaces ?? [];
    policy = {
      ...policy,
      p2p_ifaces: list.includes(name) ? list.filter((x) => x !== name) : [...list, name],
    };
  }

  function addBridge(): void {
    if (!newFrom || !newTo || newFrom === newTo) return;
    const cidrs = newCidrs
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    const rule: MeshRule = { from_iface: newFrom, to_iface: newTo, dest_cidrs: cidrs.length > 0 ? cidrs : undefined };
    policy = { ...policy, bridges: [...(policy.bridges ?? []), rule] };
    newCidrs = '';
  }

  function applyHint(h: MeshRoutedHint): void {
    const roamIface =
      awgIfaces.find((i) => i.client_params?.network_role === 'roam' && i.name !== h.interface_name)?.name ??
      awgIfaces.find((i) => i.name !== h.interface_name)?.name ??
      '';
    if (!roamIface) return;
    const exists = (policy.bridges ?? []).some(
      (b) => b.from_iface === roamIface && b.to_iface === h.interface_name && (b.dest_cidrs ?? []).includes(h.cidr)
    );
    if (exists) return;
    policy = {
      ...policy,
      mss_clamping: true,
      p2p_ifaces: (policy.p2p_ifaces ?? []).includes(roamIface)
        ? policy.p2p_ifaces
        : [...(policy.p2p_ifaces ?? []), roamIface],
      bridges: [...(policy.bridges ?? []), { from_iface: roamIface, to_iface: h.interface_name, dest_cidrs: [h.cidr] }],
    };
  }

  function removeBridge(idx: number): void {
    policy = { ...policy, bridges: (policy.bridges ?? []).filter((_, i) => i !== idx) };
  }

  async function saveMesh(): Promise<void> {
    savingMesh = true;
    try {
      const res = await api.putNodeMesh(node.id, policy);
      app.toast(ru ? 'Политика сетей поставлена в очередь агенту' : 'Mesh policy queued on agent', 'info');
      onUpdated({ targetGen: res.desired_generation, detail: 'Roam / Mesh nftables' });
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed to save mesh policy', 'err');
    } finally {
      savingMesh = false;
    }
  }
</script>

{#if shouldShow}
  <section class="card stack" style="gap:12px">
    <div class="row-between" style="flex-wrap:wrap;gap:8px">
      <div class="row" style="gap:8px">
        <h3 class="section-title">
          <span class="gold-ico"><Icon name="network" size={15} /></span>
          {ru ? 'Сети и доступ (Roam / Home LAN)' : 'Networks & Access (Roam / Home LAN)'}
          <HelpTip topic="roam_mesh" />
        </h3>
        <span class="badge mono">{ifaces.length}</span>
      </div>
      {#if node.role !== 'relay'}
        <button type="button" class="btn btn-sm" onclick={onAddNetwork}>
          <Icon name="plus" size={13} />
          {ru ? 'Добавить сеть' : 'Add Network'}
        </button>
      {/if}
    </div>

    <!-- Per-interface manage mode, role & Stealth Source-IP ACL (F-02) -->
    <div class="stack" style="gap:6px">
      {#each ifaces as iface (iface.id)}
        {const mode = $derived(iface.client_params?.manage_mode ?? (iface.is_primary ? 'managed' : 'safe_merge'))}
        {const role = $derived(iface.client_params?.network_role ?? 'vpn')}
        {const aclCount = $derived((iface.allowed_sources ?? []).length)}
        <div class="surface stack" style="gap:8px;padding:8px 11px">
          <div class="iface-ctrl-inner">
            <div class="row" style="gap:8px;flex-wrap:wrap">
              <strong class="mono">{iface.name}</strong>
              {#if iface.subnet_prefix}
                <span class="mono muted" style="font-size:11.5px">{iface.subnet_prefix}.0/24</span>
              {/if}
              {#if iface.listen_port}
                <span class="mono subtle" style="font-size:11.5px">:{iface.listen_port}</span>
              {/if}
              {#if aclCount > 0}
                <HelpTip topic="stealth_acl" alwaysShow>
                  <span class="badge badge-ok">🛡 Stealth ACL ({aclCount})</span>
                </HelpTip>
              {:else}
                <span class="badge">{ru ? 'Публичный' : 'Public'}</span>
              {/if}
              {#if mode === 'readonly'}
                <span class="badge">{ru ? 'Только мониторинг' : 'Read-Only'}</span>
              {/if}
            </div>
            <div class="row" style="gap:6px;flex-wrap:wrap">
              <button
                type="button"
                class={['btn btn-sm', { 'btn-primary': editingACLFor === iface.name }]}
                disabled={busyIface === iface.name}
                onclick={() => openACLEditor(iface)}
              >
                <Icon name="shield" size={12} />
                ACL
              </button>
              <span class="row" style="gap:2px">
                <select
                  class="select select-xs"
                  aria-label="Manage mode"
                  disabled={busyIface === iface.name}
                  value={mode}
                  onchange={(e) =>
                    updateIface(iface, {
                      manage_mode: (e.currentTarget as HTMLSelectElement).value as 'managed' | 'safe_merge' | 'readonly',
                    })
                  }
                >
                  <option value="managed">{ru ? 'Управляемый (Managed)' : 'Managed'}</option>
                  <option value="safe_merge">{ru ? 'Бережный (Safe-Merge)' : 'Safe-Merge'}</option>
                  <option value="readonly">{ru ? 'Только чтение (Read-Only)' : 'Read-Only'}</option>
                </select>
                <HelpTip topic="manage_mode" />
              </span>
              <span class="row" style="gap:2px">
                <select
                  class="select select-xs"
                  aria-label="Network role"
                  disabled={busyIface === iface.name}
                  value={role}
                  onchange={(e) =>
                    updateIface(iface, {
                      network_role: (e.currentTarget as HTMLSelectElement).value as 'vpn' | 'home' | 'roam' | 'infra',
                    })
                  }
                >
                  <option value="vpn">{ru ? 'Интернет VPN' : 'Internet VPN'}</option>
                  <option value="home">{ru ? 'Домашняя сеть (Home)' : 'Home Router (LAN)'}</option>
                  <option value="roam">{ru ? 'Личные устройства (Roam)' : 'Personal Roam'}</option>
                  <option value="infra">{ru ? 'Инфраструктура (Изолир.)' : 'Infra (Isolated)'}</option>
                </select>
                <HelpTip topic="network_role" />
              </span>
            </div>
          </div>

          {#if editingACLFor === iface.name}
            <div class="acl-box stack" style="gap:8px">
              <span class="muted" style="font-size:11.5px">
                {ru
                  ? 'Stealth Source-IP ACL: если список не пуст, порт принимает пакеты ТОЛЬКО с этих IP/CIDR (остальные дропаются в table inet nezia_input).'
                  : 'Stealth Source-IP ACL: when non-empty, this port accepts packets ONLY from these IPs/CIDRs (all others dropped by table inet nezia_input).'}
              </span>
              {#if aclDraft.length > 0}
                <div class="pills">
                  {#each aclDraft as cidr (cidr)}
                    <button type="button" class="pill mono active" onclick={() => removeACLSource(cidr)}>
                      {cidr} ×
                    </button>
                  {/each}
                </div>
              {/if}
              <div class="row" style="gap:6px;flex-wrap:wrap">
                <input
                  class="input select-xs mono"
                  style="flex:1;min-width:180px"
                  bind:value={aclNewInput}
                  placeholder="198.51.100.10/32"
                  onkeydown={(e) => {
                    if (e.key === 'Enter') {
                      e.preventDefault();
                      addACLSource(aclNewInput);
                    }
                  }}
                />
                <button type="button" class="btn btn-sm" onclick={() => addACLSource(aclNewInput)}>
                  <Icon name="plus" size={12} />
                  {ru ? 'Добавить' : 'Add'}
                </button>
              </div>
              {#if fleetQuickIPs.length > 0}
                <div class="pills">
                  <span class="subtle" style="font-size:11px">{ru ? 'Узлы флота:' : 'Fleet IPs:'}</span>
                  {#each fleetQuickIPs as fp (fp.cidr)}
                    <button type="button" class="btn btn-sm mono" onclick={() => addACLSource(fp.cidr)}>
                      + {fp.label} ({fp.cidr})
                    </button>
                  {/each}
                </div>
              {/if}
              <div class="row" style="justify-content:flex-end;gap:6px">
                {#if aclDraft.length > 0}
                  <button type="button" class="btn btn-sm btn-danger" onclick={() => (aclDraft = [])}>
                    {ru ? 'Сделать публичным' : 'Clear (Public)'}
                  </button>
                {/if}
                <button type="button" class="btn btn-sm" onclick={() => (editingACLFor = '')}>{app.t('cancel')}</button>
                <button type="button" class="btn btn-sm btn-primary" disabled={busyIface === iface.name} onclick={() => void saveACL(iface)}>
                  <Icon name="check" size={12} />
                  {ru ? 'Сохранить ACL' : 'Save ACL'}
                </button>
              </div>
            </div>
          {/if}
        </div>
      {/each}
    </div>

    {#if awgIfaces.length >= 1}
      <div class="surface stack" style="gap:10px;padding:11px 12px">
        <div class="row-between" style="flex-wrap:wrap;gap:8px">
          <label class="row" style="gap:8px;font-size:12.5px;cursor:pointer">
            <input type="checkbox" bind:checked={policy.mss_clamping} />
            <span>
              <strong>TCP MSS Clamping</strong>
              <HelpTip topic="mss_clamping" />
              <span class="muted"> — {ru ? 'защита от фрагментации пакетов для Roam/роутеров' : 'prevents PMTU blackholes for Roam & routers'}</span>
            </span>
          </label>
        </div>

        <div class="stack" style="gap:5px">
          <span class="sub-lbl">{ru ? 'Устройства видят друг друга (P2P внутри сети):' : 'Client-to-Client P2P within network:'}</span>
          <div class="pills">
            {#each awgIfaces as iface (iface.name)}
              {const active = $derived((policy.p2p_ifaces ?? []).includes(iface.name))}
              <button type="button" class={['pill mono', { active }]} onclick={() => toggleP2P(iface.name)}>
                {active ? '✓ ' : ''}{iface.name}
              </button>
            {/each}
          </div>
        </div>

        {#if awgIfaces.length >= 2}
          <div class="stack" style="gap:7px">
            <span class="sub-lbl">{ru ? 'Мосты между сетями (например Roam → Домашняя LAN):' : 'Cross-network bridges (e.g. Roam → Home LAN):'}</span>

            {#if hints.length > 0}
              <div class="pills">
                {#each hints as h (`${h.interface_name}:${h.cidr}`)}
                  <button type="button" class="btn btn-sm" onclick={() => applyHint(h)}>
                    <Icon name="plus" size={12} />
                    {ru ? `Доступ в ${h.cidr} (${h.interface_name})` : `Allow ${h.cidr} (${h.interface_name})`}
                  </button>
                {/each}
              </div>
            {/if}

            {#if (policy.bridges ?? []).length > 0}
              <div class="stack" style="gap:5px">
                {#each policy.bridges ?? [] as br, idx (`${br.from_iface}-${br.to_iface}-${idx}`)}
                  <div class="bridge-row mono">
                    <span>
                      <strong>{br.from_iface}</strong> → <strong>{br.to_iface}</strong>
                      <span class="muted">
                        {br.dest_cidrs && br.dest_cidrs.length > 0 ? `(${br.dest_cidrs.join(', ')})` : '(all)'}
                      </span>
                    </span>
                    <button type="button" class="btn btn-sm btn-danger" onclick={() => removeBridge(idx)}>
                      <Icon name="x" size={12} />
                    </button>
                  </div>
                {/each}
              </div>
            {/if}

            <div class="bridge-add">
              <select class="select select-xs mono" bind:value={newFrom}>
                {#each awgIfaces as i (i.name)}<option value={i.name}>{i.name}</option>{/each}
              </select>
              <span class="muted">→</span>
              <select class="select select-xs mono" bind:value={newTo}>
                {#each awgIfaces.filter((i) => i.name !== newFrom) as i (i.name)}<option value={i.name}>{i.name}</option>{/each}
              </select>
              <input class="input select-xs mono" style="flex:1;min-width:150px" bind:value={newCidrs} placeholder="192.168.1.0/24 (optional)" />
              <button type="button" class="btn btn-sm" onclick={addBridge}>
                <Icon name="plus" size={12} />
                {ru ? 'Добавить' : 'Add'}
              </button>
            </div>
          </div>
        {/if}

        <div class="row" style="justify-content:flex-end">
          <button type="button" class="btn btn-sm btn-primary" disabled={savingMesh} onclick={saveMesh}>
            <Icon name="check" size={13} />
            {savingMesh
              ? ru ? 'Применяем…' : 'Applying…'
              : ru ? 'Применить правила сетей' : 'Apply Mesh Rules'}
          </button>
        </div>
      </div>
    {/if}
  </section>
{/if}

<style>
  .gold-ico { color: var(--accent); display: inline-flex; }
  .iface-ctrl-inner {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
  }
  .acl-box {
    padding-top: 8px;
    border-top: 1px solid var(--border);
  }
  .select-xs {
    padding: 4px 8px;
    font-size: 11.5px;
    height: auto;
  }
  .sub-lbl {
    font-size: 11.5px;
    color: var(--fg-muted);
    font-weight: 500;
  }
  .bridge-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 6px 9px;
    border-radius: 7px;
    background: var(--bg-card);
    border: 1px solid var(--border);
    font-size: 12px;
  }
  .bridge-add {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-wrap: wrap;
  }
</style>
