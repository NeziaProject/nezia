<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { formatRelativeTime } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { NodeItem, UplinksPolicy, UplinksReport } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    node: NodeItem;
    fleetNodes: NodeItem[];
    onUpdated: (info: { targetGen: number; detail: string }) => void;
  }

  let { node, fleetNodes, onUpdated }: Props = $props();

  let policy = $state<UplinksPolicy>({
    enabled: false,
    mode: 'auto',
    routing_table: 100,
    fwmark: '0x10',
    kill_switch: true,
    check_interval_sec: 10,
    fail_threshold: 3,
    recover_threshold: 2,
    uplinks: [],
  });
  let status = $state<UplinksReport | null>(null);
  let loadedNodeId = $state('');
  let busy = $state(false);
  let linkModalOpen = $state(false);
  let adoptModalOpen = $state(false);

  // 1-click Link Exit form (v1.12 One-Step Fleet Link)
  let linkExitNodeId = $state('');
  let linkExitIface = $state('');
  let linkName = $state('');
  let linkPrio = $state(1);
  let linkRole = $state<'primary-exit' | 'backup-exit'>('primary-exit');
  let linkCreateInfra = $state(false);

  // Adopt existing unmanaged uplink (Safe-Merge e.g. awg-nl)
  let adoptName = $state('awg-nl');
  let adoptPrio = $state(1);
  let adoptTarget = $state('1.1.1.1:443');

  const ru = $derived(app.lang === 'ru');
  const exitCandidates = $derived(
    fleetNodes.filter((n) => n.id !== node.id && (n.role === 'exit' || n.role === 'standalone'))
  );
  const selectedExitNode = $derived(exitCandidates.find((n) => n.id === linkExitNodeId) ?? null);
  const selectedExitIfaces = $derived((selectedExitNode?.interfaces ?? []).filter((i) => i.protocol === 'awg'));
  const statusByName = $derived(new Map((status?.uplinks ?? []).map((u) => [u.name, u])));

  function emptyUplinksPolicy(): UplinksPolicy {
    return {
      enabled: false,
      mode: 'auto',
      routing_table: 100,
      fwmark: '0x10',
      kill_switch: true,
      check_interval_sec: 10,
      fail_threshold: 3,
      recover_threshold: 2,
      uplinks: [],
    };
  }

  $effect(() => {
    const id = node.id;
    if (!id || id === loadedNodeId) return;
    loadedNodeId = id;
    policy = emptyUplinksPolicy();
    status = null;
    void load(id);
  });

  async function load(nodeId: string): Promise<void> {
    try {
      const res = await api.getNodeUplinks(nodeId);
      if (nodeId !== node.id) return;
      policy = res.policy;
      status = res.status;
    } catch {
      // ignore initial error
    }
  }

  function openLinkModal(): void {
    linkExitNodeId = exitCandidates[0]?.id ?? '';
    linkExitIface = '';
    linkName = '';
    linkPrio = (policy.uplinks?.length ?? 0) + 1;
    linkRole = (policy.uplinks?.length ?? 0) === 0 ? 'primary-exit' : 'backup-exit';
    linkCreateInfra = false;
    linkModalOpen = true;
  }

  async function submitLinkExit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!linkExitNodeId) return;
    busy = true;
    try {
      const res = await api.createFleetLink({
        from_node: node.id,
        to_node: linkExitNodeId,
        role: linkRole,
        preset: 'dtls',
        priority: Number(linkPrio) || undefined,
        exit_iface_name: linkExitIface || undefined,
        uplink_name: linkName.trim() || undefined,
        auto_stealth_acl: true,
        create_infra_iface: linkCreateInfra,
      });
      app.toast(res.message, res.status === 'linked' ? 'ok' : 'info');
      const targetGen = res.entry_desired_generation || res.target_desired_generation || 0;
      if (targetGen > 0) {
        onUpdated({ targetGen, detail: res.message });
      }
      linkModalOpen = false;
      await load(node.id);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Link failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function submitAdoptUplink(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    const cleanName = adoptName.trim();
    if (!cleanName) return;
    busy = true;
    try {
      const next: UplinksPolicy = {
        ...policy,
        enabled: true,
        uplinks: [
          ...(policy.uplinks ?? []),
          {
            name: cleanName,
            priority: Number(adoptPrio) || (policy.uplinks?.length ?? 0) + 1,
            managed: false,
            enabled: true,
            health_target: adoptTarget.trim() || '1.1.1.1:443',
          },
        ],
      };
      const res = await api.putNodeUplinks(node.id, next);
      policy = res.policy;
      app.toast(app.t('saved'));
      onUpdated({ targetGen: res.desired_generation, detail: `Adopt uplink ${cleanName}` });
      adoptModalOpen = false;
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Save failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function switchMode(mode: 'auto' | 'manual', active?: string): Promise<void> {
    busy = true;
    try {
      const res = await api.switchNodeUplink(node.id, { mode, active });
      policy = res.policy;
      app.toast(ru ? 'Режим переключения аплинков обновлён' : 'Uplink switch queued', 'info');
      onUpdated({ targetGen: res.desired_generation, detail: `Uplink ${mode}${active ? ':' + active : ''}` });
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Switch failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function removeUplink(name: string): Promise<void> {
    busy = true;
    try {
      const remaining = (policy.uplinks ?? []).filter((u) => u.name !== name);
      const next: UplinksPolicy = {
        ...policy,
        enabled: remaining.length > 0 ? policy.enabled : false,
        uplinks: remaining,
      };
      const res = await api.putNodeUplinks(node.id, next);
      policy = res.policy;
      app.toast(app.t('saved'));
      onUpdated({ targetGen: res.desired_generation, detail: `Removed uplink ${name}` });
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Remove failed', 'err');
    } finally {
      busy = false;
    }
  }

  function stateBadgeClass(st?: string): string {
    if (st === 'up') return 'badge-ok';
    if (st === 'down') return 'badge-err';
    if (st === 'provisioning') return 'badge-accent';
    return '';
  }
</script>

<section class="card stack" style="gap:12px">
  <div class="row-between" style="flex-wrap:wrap;gap:8px">
    <div class="row" style="gap:8px;flex-wrap:wrap">
      <h3 class="section-title">
        <span class="gold-ico"><Icon name="network" size={15} /></span>
        {ru ? 'Магистральные аплинки и Failover (table 100)' : 'Backbone Uplinks & Failover (table 100)'}
        <HelpTip topic="uplinks_zerotrust" />
      </h3>
      {#if status?.kill_switch_active}
        <HelpTip topic="uplinks_killswitch" alwaysShow>
          <span class="badge badge-err">🛡 Kill-Switch (Blackhole)</span>
        </HelpTip>
      {:else if policy.kill_switch && policy.enabled}
        <HelpTip topic="uplinks_killswitch" alwaysShow>
          <span class="badge badge-ok">🛡 Blackhole Kill-Switch</span>
        </HelpTip>
      {/if}
    </div>
    <div class="row" style="gap:6px;flex-wrap:wrap">
      {#if (policy.uplinks?.length ?? 0) > 0}
        <button
          type="button"
          class={['btn btn-sm', { 'btn-primary': policy.mode === 'auto' }]}
          disabled={busy || policy.mode === 'auto'}
          onclick={() => void switchMode('auto')}
        >
          Auto Failover
        </button>
      {/if}
      <span class="row" style="gap:2px">
        <button type="button" class="btn btn-sm" disabled={busy} onclick={() => (adoptModalOpen = true)}>
          {ru ? '+ Существующий' : '+ Adopt Existing'}
        </button>
        <HelpTip topic="uplinks_adopt" />
      </span>
      <button type="button" class="btn btn-sm btn-primary" disabled={busy || exitCandidates.length === 0} onclick={openLinkModal}>
        <Icon name="plus" size={13} />
        {ru ? 'Подключить Exit-ноду' : 'Link Exit Node'}
      </button>
    </div>
  </div>

  {#if (policy.uplinks?.length ?? 0) === 0}
    <p class="muted" style="margin:0;font-size:12.5px;line-height:1.45">
      {ru
        ? 'Подключите одну или несколько Exit-нод (Primary + Backup). Ключи генерируются на самой Entry-ноде (Zero-Trust ADR-0005), а Stealth ACL на Exit обновляется автоматически. При падении всех каналов сработает blackhole kill-switch.'
        : 'Link one or more Exit nodes (Primary + Backup). Keys are generated on-host on the Entry node (Zero-Trust ADR-0005) and Exit Stealth ACLs update automatically. Blackhole kill-switch prevents leaks if all uplinks go down.'}
    </p>
  {:else}
    <div class="stack" style="gap:8px">
      {#each policy.uplinks ?? [] as u (u.name)}
        {const st = $derived(statusByName.get(u.name))}
        {const exitNode = $derived(fleetNodes.find((n) => n.id === u.exit_node_id))}
        <div class={['surface uplink-row', { active: st?.active }]}>
          <div class="stack" style="gap:3px;min-width:0">
            <div class="row" style="gap:7px;flex-wrap:wrap">
              <span class="badge mono">#{u.priority}</span>
              <strong class="mono">{u.name}</strong>
              {#if exitNode}
                <span class="muted" style="font-size:12px">→ {exitNode.name}</span>
              {:else if !u.managed}
                <span class="badge">{ru ? 'Safe-Merge (хост)' : 'Safe-Merge (host)'}</span>
              {/if}
              {#if st?.active}
                <span class="badge badge-accent">★ Active</span>
              {/if}
              <span class={['badge', stateBadgeClass(st?.state)]}>
                {st?.state ?? (u.managed && !u.exit_peer_id ? 'provisioning' : 'pending')}
              </span>
            </div>
            <div class="mono subtle" style="font-size:11.5px;overflow-wrap:anywhere">
              {#if st?.rtt_ms}<span>{st.rtt_ms} ms</span> · {/if}
              {#if u.exit_endpoint}<span>{u.exit_endpoint}</span> · {/if}
              {#if u.assigned_ip}<span>{u.assigned_ip}</span>{/if}
              {#if st?.last_error}<span style="color:var(--err)"> · {st.last_error}</span>{/if}
            </div>
          </div>
          <div class="row" style="gap:6px">
            <button
              type="button"
              class="btn btn-sm"
              disabled={busy || (policy.mode === 'manual' && policy.manual_active === u.name)}
              onclick={() => void switchMode('manual', u.name)}
            >
              {policy.mode === 'manual' && policy.manual_active === u.name
                ? ru ? 'Pinned' : 'Pinned'
                : ru ? 'Переключить' : 'Use'}
            </button>
            <button type="button" class="btn btn-sm btn-danger" disabled={busy} onclick={() => void removeUplink(u.name)}>
              <Icon name="trash" size={12} />
            </button>
          </div>
        </div>
      {/each}
    </div>

    {#if status?.last_switch_at}
      <div class="mono subtle" style="font-size:11.5px">
        {ru ? 'Последнее переключение:' : 'Last switch:'} {formatRelativeTime(status.last_switch_at, app.lang)}
        {#if status.failovers_24h} · 24h failovers: {status.failovers_24h}{/if}
      </div>
    {/if}
  {/if}
</section>

<ModalSheet open={linkModalOpen} title={ru ? 'Подключить Exit-ноду (Zero-Trust)' : 'Link Exit Node (Zero-Trust)'} onclose={() => (linkModalOpen = false)}>
  <form class="stack" style="gap:12px" onsubmit={submitLinkExit}>
    <p class="muted" style="margin:0;font-size:12.5px;line-height:1.45">
      {ru
        ? 'Entry сгенерирует собственный Curve25519-ключ локально (Table = off), Control Plane автоматически зарегистрирует infra-пир на Exit и добавит IP этой ноды в Stealth ACL Exit.'
        : 'Entry generates its Curve25519 key locally (Table = off); Control Plane auto-registers the infra peer on Exit and adds Entry IP to Exit Stealth ACL.'}
    </p>
    <div class="field">
      <label for="lnk-exit">{ru ? 'Exit-нода' : 'Exit Node'}</label>
      <select id="lnk-exit" class="select" bind:value={linkExitNodeId} required>
        {#each exitCandidates as ex (ex.id)}
          <option value={ex.id}>{ex.name} ({ex.endpoint || ex.role})</option>
        {/each}
      </select>
    </div>
    {#if selectedExitIfaces.length > 1}
      <div class="field">
        <label for="lnk-iface">{ru ? 'Интерфейс на Exit' : 'Exit Interface'}</label>
        <select id="lnk-iface" class="select mono" bind:value={linkExitIface}>
          <option value="">{ru ? 'Основной (auto)' : 'Primary (auto)'}</option>
          {#each selectedExitIfaces as iface (iface.name)}
            <option value={iface.name}>{iface.name} (:{iface.listen_port})</option>
          {/each}
        </select>
      </div>
    {/if}
    <div class="grid-2">
      <div class="field">
        <label for="lnk-role">{ru ? 'Роль аплинка' : 'Link Role'} <HelpTip topic="fleet_link" /></label>
        <select id="lnk-role" class="select" bind:value={linkRole}>
          <option value="primary-exit">{ru ? 'Основной выход (Primary Exit)' : 'Primary Exit'}</option>
          <option value="backup-exit">{ru ? 'Резервный выход (Backup Exit)' : 'Backup Exit'}</option>
        </select>
      </div>
      <div class="field">
        <label for="lnk-prio">{ru ? 'Приоритет (1 = Primary)' : 'Priority (1 = Primary)'}</label>
        <input id="lnk-prio" class="input mono" type="number" min="1" max="99" bind:value={linkPrio} />
      </div>
    </div>
    <div class="field">
      <label for="lnk-name">{ru ? 'Имя интерфейса на Entry (опц.)' : 'Entry Interface Name (opt.)'}</label>
      <input id="lnk-name" class="input mono" bind:value={linkName} placeholder="awg-nl-1 (auto)" />
    </div>
    <label class="row" style="gap:8px;font-size:12.5px;cursor:pointer">
      <input type="checkbox" bind:checked={linkCreateInfra} />
      <span>{ru ? 'Автосоздать изолированную infra-сеть (DTLS + Stealth ACL), если на Exit только клиентская сеть' : 'Auto-create isolated infra interface (DTLS + Stealth ACL) if target only has a client network'}</span>
    </label>
    <div class="row" style="justify-content:flex-end;gap:8px">
      <button type="button" class="btn" onclick={() => (linkModalOpen = false)}>{app.t('cancel')}</button>
      <button type="submit" class="btn btn-primary" disabled={busy || !linkExitNodeId}>
        <Icon name="check" size={13} />
        {busy ? (ru ? 'Подключаем…' : 'Linking…') : ru ? 'Подключить' : 'Link Exit'}
      </button>
    </div>
  </form>
</ModalSheet>

<ModalSheet open={adoptModalOpen} title={ru ? 'Подхватить существующий аплинк (Safe-Merge)' : 'Adopt Existing Host Uplink'} onclose={() => (adoptModalOpen = false)}>
  <form class="stack" style="gap:12px" onsubmit={submitAdoptUplink}>
    <p class="muted" style="margin:0;font-size:12.5px">
      {ru
        ? 'Добавляет существующий AWG-интерфейс (например awg-nl) в watchdog и table 100 без перезаписи его конфига на хосте.'
        : 'Registers an existing host AWG interface (e.g. awg-nl) into the table 100 failover watchdog without modifying its config file.'}
    </p>
    <div class="grid-2">
      <div class="field">
        <label for="adp-name">{ru ? 'Интерфейс на хосте' : 'Host Interface'}</label>
        <input id="adp-name" class="input mono" bind:value={adoptName} required placeholder="awg-nl" />
      </div>
      <div class="field">
        <label for="adp-prio">{ru ? 'Приоритет' : 'Priority'}</label>
        <input id="adp-prio" class="input mono" type="number" min="1" max="99" bind:value={adoptPrio} />
      </div>
    </div>
    <div class="field">
      <label for="adp-tgt">Health Target (IP:Port)</label>
      <input id="adp-tgt" class="input mono" bind:value={adoptTarget} placeholder="1.1.1.1:443" />
    </div>
    <div class="row" style="justify-content:flex-end;gap:8px">
      <button type="button" class="btn" onclick={() => (adoptModalOpen = false)}>{app.t('cancel')}</button>
      <button type="submit" class="btn btn-primary" disabled={busy}>{app.t('save')}</button>
    </div>
  </form>
</ModalSheet>

<style>
  .gold-ico { color: var(--accent); display: inline-flex; }
  .uplink-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding: 10px 12px;
  }
  .uplink-row.active {
    border-color: color-mix(in srgb, var(--accent) 60%, var(--border));
    background: var(--accent-soft);
  }
</style>
