<script lang="ts">
  import { onMount } from 'svelte';
  import { api, ApiError } from '../lib/api';
  import { copyText, formatRelativeTime } from '../lib/format';
  import { sseClient } from '../lib/sse';
  import { app } from '../lib/store.svelte';
  import type { NodeUpdateStatus, SystemUpdatesResponse } from '../lib/types';
  import CpsGeneratorBar from './CpsGeneratorBar.svelte';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import LegacyUpgradeModal from './LegacyUpgradeModal.svelte';
  import ModalSheet from './ModalSheet.svelte';

  let data = $state<SystemUpdatesResponse | null>(null);
  let checkEnabled = $state(true);
  let busy = $state(false);
  let editingNode = $state<NodeUpdateStatus | null>(null);
  let legacyNode = $state<NodeUpdateStatus | null>(null);
  let extraLines = $state('');
  let savingProto = $state(false);
  let migratingNodeId = $state<string | null>(null);
  let upgradingNodeIds = $state<Record<string, boolean>>({});
  let upgradingAll = $state(false);
  let upgradingCP = $state(false);
  let cpTargetVersion = $state<string | null>(null);
  let cpPollFailures = $state(0);

  const hasPendingAgentUpgrades = $derived(
    Boolean(data?.nodes.some((n) => Boolean(n.agent_upgrade_pending)))
  );
  const hasPendingCPUpgrade = $derived(
    Boolean(data?.control_plane.upgrade_pending || cpTargetVersion)
  );
  const otaOutdatedNodes = $derived(
    (data?.nodes ?? []).filter((n) => n.agent_outdated && n.agent_can_ota && !n.agent_upgrade_pending)
  );

  async function load(force = false, silent = false): Promise<void> {
    if (!silent) busy = true;
    try {
      const res = force ? await api.checkSystemUpdates() : await api.systemUpdates();
      const prevTarget = cpTargetVersion || data?.control_plane.upgrade_pending;
      cpPollFailures = 0;
      data = res;
      checkEnabled = res.check_enabled;
      app.updateHasAction = Boolean(res.has_action);
      if (prevTarget && !res.control_plane.upgrade_pending && !res.control_plane.upgrade_error && !res.control_plane.update_available) {
        cpTargetVersion = null;
        app.toast(
          app.lang === 'ru'
            ? `Control Plane обновлён до ${res.control_plane.current_version}! Перезагрузка интерфейса…`
            : `Control Plane upgraded to ${res.control_plane.current_version}! Reloading UI…`,
          'ok'
        );
        setTimeout(() => window.location.reload(), 1200);
      } else if (res.control_plane.upgrade_error) {
        cpTargetVersion = null;
      }
    } catch (err) {
      if (hasPendingCPUpgrade) {
        cpPollFailures += 1;
      }
      if (!silent && !(hasPendingCPUpgrade && !(err instanceof ApiError))) {
        app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
      }
    } finally {
      if (!silent) busy = false;
    }
  }

  onMount(() => {
    void load(false);
    const unsub = sseClient.subscribe((ev) => {
      if (
        ev.type === 'node.registered' ||
        ev.type === 'node.report' ||
        ev.type === 'cp.upgraded' ||
        ev.type === 'agent.upgraded' ||
        ev.type === 'agent.upgrade_failed' ||
        ev.type === 'update.available'
      ) {
        void load(false, true);
      }
    });
    return unsub;
  });

  $effect(() => {
    if (!hasPendingAgentUpgrades && !hasPendingCPUpgrade) return;
    const poll = setInterval(() => {
      void load(false, true);
    }, 4000);
    return () => clearInterval(poll);
  });

  async function upgradeControlPlane(): Promise<void> {
    const latest = data?.control_plane.latest_version ?? '';
    upgradingCP = true;
    try {
      const res = await api.upgradeControlPlane(latest);
      cpTargetVersion = res.target_version;
      app.toast(
        app.lang === 'ru'
          ? `Обновление Control Plane до ${res.target_version} передано агенту ${res.node_name} (~30с)`
          : `Control Plane OTA to ${res.target_version} queued via ${res.node_name} (~30s)`,
        'info'
      );
      await load(false, true);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Upgrade failed', 'err');
    } finally {
      upgradingCP = false;
    }
  }

  async function upgradeAgent(n: NodeUpdateStatus): Promise<void> {
    upgradingNodeIds = { ...upgradingNodeIds, [n.node_id]: true };
    try {
      const res = await api.upgradeNodeAgent(n.node_id, n.target_agent_version);
      app.toast(
        app.lang === 'ru'
          ? `${n.node_name}: обновление агента до ${res.target_version} поставлено в очередь`
          : `${n.node_name}: agent upgrade to ${res.target_version} queued`,
        'info'
      );
      await load(false);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Upgrade failed', 'err');
    } finally {
      const next = { ...upgradingNodeIds };
      delete next[n.node_id];
      upgradingNodeIds = next;
    }
  }

  async function upgradeAllAgents(): Promise<void> {
    if (otaOutdatedNodes.length === 0) return;
    upgradingAll = true;
    try {
      for (const n of otaOutdatedNodes) {
        await api.upgradeNodeAgent(n.node_id, n.target_agent_version);
      }
      app.toast(
        app.lang === 'ru'
          ? `Запущено обновление агентов: ${otaOutdatedNodes.length}`
          : `Queued agent upgrades: ${otaOutdatedNodes.length}`,
        'info'
      );
      await load(false);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Upgrade failed', 'err');
    } finally {
      upgradingAll = false;
    }
  }

  async function toggleAutoCheck(): Promise<void> {
    try {
      await api.updateSettings({ update_check_enabled: checkEnabled ? 'true' : 'false' });
      app.toast(app.t('saved'));
      await load(false);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Save failed', 'err');
    }
  }

  function openProtoEditor(node: NodeUpdateStatus): void {
    editingNode = node;
    const entries = Object.entries(node.extra_params ?? {});
    extraLines = entries.map(([k, v]) => `${k} = ${v}`).join('\n');
  }

  function applyGeneratedI1ToExtra(val: string): void {
    const lines = extraLines
      .split('\n')
      .map((l) => l.trim())
      .filter((l) => l && !/^I1\s*=/i.test(l));
    lines.push(`I1 = ${val}`);
    extraLines = lines.join('\n');
  }

  async function saveProto(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!editingNode) return;
    const parsed: Record<string, string> = {};
    for (const rawLine of extraLines.split('\n')) {
      const line = rawLine.trim();
      if (!line || line.startsWith('#')) continue;
      const eq = line.indexOf('=');
      if (eq <= 0) {
        app.toast(`Invalid line: ${line}`, 'err');
        return;
      }
      parsed[line.slice(0, eq).trim()] = line.slice(eq + 1).trim();
    }
    savingProto = true;
    try {
      await api.patchNodeProtocol(editingNode.node_id, { extra_params: parsed });
      app.toast(app.t('saved'));
      editingNode = null;
      await load(false);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Invalid parameters', 'err');
    } finally {
      savingProto = false;
    }
  }

  async function copy(text: string): Promise<void> {
    if (await copyText(text)) app.toast(app.t('copied'));
  }

  async function migrateNode(nodeId: string): Promise<void> {
    migratingNodeId = nodeId;
    try {
      const res = await api.migrateNodeConfigs(nodeId, 'rerender');
      app.toast(
        app.lang === 'ru'
          ? `Обновлено конфигов: ${res.migrated} (пропущено: ${res.skipped})`
          : `Migrated configs: ${res.migrated} (skipped: ${res.skipped})`
      );
      await load(false);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Migration failed', 'err');
    } finally {
      migratingNodeId = null;
    }
  }

  function isSafeHttpsUrl(raw?: string): boolean {
    if (!raw) return false;
    try {
      const parsed = new URL(raw);
      return parsed.protocol === 'https:';
    } catch {
      return false;
    }
  }

  function protoBadge(status: NodeUpdateStatus['protocol_status']): { text: string; cls: string } {
    if (status === 'current') return { text: app.lang === 'ru' ? 'Актуален' : 'Current', cls: 'badge-ok' };
    if (status === 'upgrade_recommended') return { text: app.lang === 'ru' ? 'Рекоменд. обновление' : 'Upgrade', cls: 'badge-warn' };
    if (status === 'legacy') return { text: 'Legacy', cls: 'badge-err' };
    return { text: '—', cls: '' };
  }
</script>

<div class="stack" style="gap:16px">
  {#if data?.has_legacy}
    <div class="legacy-banner">
      <div class="row-between" style="gap:10px;flex-wrap:wrap">
        <div class="row" style="gap:10px;align-items:flex-start;flex:1;min-width:240px">
          <span style="color:var(--err);margin-top:2px;display:inline-flex"><Icon name="warn" size={18} /></span>
          <div>
            <strong style="color:var(--err);font-size:13.5px">
              {app.lang === 'ru'
                ? 'Обнаружен небезопасный AmneziaWG < 3.1 — риск блокировки IP и VDS!'
                : 'Unsafe Legacy AmneziaWG < 3.1 Detected — High Risk of IP & VDS Blocking!'}
            </strong>
            <p class="muted" style="margin:3px 0 0;font-size:12.5px">
              {app.lang === 'ru'
                ? 'Протоколы младше AWG 3.1 детектируются DPI/ТСПУ. Переведите пользователей на AWG 3.1+ Mode A и отключите старый интерфейс.'
                : 'Protocols older than AWG 3.1 are detectable by DPI. Migrate all peers to AWG 3.1+ Mode A and shut down legacy interfaces.'}
            </p>
          </div>
        </div>
        {#if data.nodes.find((x) => x.has_legacy || x.protocol_status === 'legacy')}
          <button
            type="button"
            class="btn btn-danger btn-sm"
            onclick={() => (legacyNode = data!.nodes.find((x) => x.has_legacy || x.protocol_status === 'legacy') ?? null)}
          >
            {app.lang === 'ru' ? 'Перевести на AWG 3.1+' : 'Migrate to AWG 3.1+'}
          </button>
        {/if}
      </div>
    </div>
  {/if}

  <!-- Control Plane Updates -->
  <div class="card stack" style="gap:14px">
    <div class="card-head">
      <div>
        <h2 class="section-title">
          <span class="accent-ico"><Icon name="download" size={15} /></span>
          {app.t('upd_cp_title')}
          <HelpTip topic="ota_updates" />
        </h2>
        <div class="row" style="margin-top:6px;flex-wrap:wrap">
          <span class="badge badge-accent mono">{data?.control_plane.current_version || app.version || 'v2'}</span>
          {#if data?.control_plane.update_available}
            <span class="badge badge-warn">
              {app.t('upd_available')}: {data.control_plane.latest_version}
            </span>
          {:else if data?.check_status === 'ok'}
            <span class="badge badge-ok">{app.t('upd_up_to_date')}</span>
          {:else if data?.check_status === 'disabled'}
            <span class="badge">{app.t('upd_disabled')}</span>
          {:else if data}
            <span class="badge">{app.t('upd_unreachable')}</span>
          {/if}
          {#if data?.checked_at && data.check_status !== 'disabled'}
            <span class="mono subtle" style="font-size:11.5px">{formatRelativeTime(data.checked_at, app.lang)}</span>
          {/if}
        </div>
      </div>
      <button type="button" class="btn btn-sm" disabled={busy} onclick={() => void load(true)}>
        <Icon name="refresh" size={13} />
        {app.t('upd_check_now')}
      </button>
    </div>

    {#if data?.control_plane.update_available || data?.control_plane.upgrade_pending || data?.control_plane.upgrade_error}
      <div class="surface stack" style="gap:10px">
        <div class="row-between" style="gap:8px;flex-wrap:wrap">
          <div class="row" style="gap:8px;flex-wrap:wrap">
            <strong>{data.control_plane.latest_version || data.control_plane.upgrade_pending}</strong>
            {#if data.control_plane.upgrade_pending || cpTargetVersion}
              <span class="badge badge-warn mono upg-live">
                <span class="upg-dot" aria-hidden="true"></span>
                {app.lang === 'ru'
                  ? `Обновляется → ${data.control_plane.upgrade_pending || cpTargetVersion}…`
                  : `Upgrading → ${data.control_plane.upgrade_pending || cpTargetVersion}…`}
              </span>
            {:else if data.control_plane.can_ota && data.control_plane.update_available}
              <button
                type="button"
                class="btn btn-primary btn-sm"
                disabled={upgradingCP}
                onclick={() => void upgradeControlPlane()}
              >
                <Icon name="download" size={13} />
                {app.lang === 'ru' ? 'Обновить в 1 клик (OTA)' : '1-Click Upgrade (OTA)'}
              </button>
            {/if}
          </div>
          {#if isSafeHttpsUrl(data.control_plane.release_url)}
            <a class="btn btn-sm" href={data.control_plane.release_url} target="_blank" rel="noopener noreferrer">Release Notes</a>
          {/if}
        </div>
        {#if data.control_plane.upgrade_pending || cpTargetVersion}
          <p class="muted" style="margin:0;font-size:12px">
            {app.lang === 'ru'
              ? `Локальный агент ${data.control_plane.ota_node_name || ''} скачивает SHA-256 релиз, проверяет бинарь и перезапустит nezia.service (~30с). Страница обновится автоматически.`
              : `Local agent ${data.control_plane.ota_node_name || ''} is downloading the SHA-256 release, verifying the binary, and restarting nezia.service (~30s). This page will reload automatically.`}
          </p>
          {#if cpPollFailures >= 3}
            <div class="row-between" style="gap:8px;flex-wrap:wrap;padding-top:4px">
              <span style="font-size:12px;color:var(--warn)">
                {app.lang === 'ru'
                  ? 'Сервер перезапустился, но браузер не смог переподключиться в фоне (возможно, обновился TLS-сертификат).'
                  : 'Server may have restarted, but the browser could not reconnect in the background (e.g. TLS certificate changed).'}
              </span>
              <button type="button" class="btn btn-sm btn-primary" onclick={() => window.location.reload()}>
                <Icon name="refresh" size={12} />
                {app.lang === 'ru' ? 'Обновить страницу' : 'Reload Page'}
              </button>
            </div>
          {/if}
        {:else if data.control_plane.upgrade_error}
          <p style="margin:0;font-size:12px;color:var(--err)">
            {data.control_plane.upgrade_error}
          </p>
        {/if}
        {#if data.control_plane.notes}
          <p class="muted" style="margin:0;font-size:12.5px;white-space:pre-line">{data.control_plane.notes}</p>
        {/if}
        <div class="row-between">
          <pre class="code-box" style="flex:1">{data.control_plane.upgrade_cmd}</pre>
          <button type="button" class="btn btn-sm" onclick={() => copy(data!.control_plane.upgrade_cmd)}>
            <Icon name="copy" size={13} />
            {app.t('copy')}
          </button>
        </div>
      </div>
    {/if}

    <label class="switch-row">
      <span class="switch-meta">
        <span class="switch-title">{app.t('upd_auto_label')}</span>
        <span class="switch-sub">{app.t('upd_auto_desc')}</span>
      </span>
      <input class="switch" type="checkbox" bind:checked={checkEnabled} onchange={toggleAutoCheck} />
    </label>
  </div>

  <!-- Fleet Agents & Protocol Evolution -->
  <div class="card stack" style="gap:14px">
    <div class="card-head">
      <div>
        <h2 class="section-title">
          <span class="accent-ico"><Icon name="shield" size={15} /></span>
          {app.t('upd_fleet_title')}
        </h2>
        <p class="card-desc">{app.t('upd_fleet_desc')}</p>
      </div>
      <div class="row" style="gap:8px;flex-wrap:wrap">
        {#if otaOutdatedNodes.length >= 2}
          <button type="button" class="btn btn-primary btn-sm" disabled={upgradingAll} onclick={() => void upgradeAllAgents()}>
            <Icon name="download" size={13} />
            {app.lang === 'ru'
              ? `Обновить всех (${otaOutdatedNodes.length})`
              : `Upgrade All (${otaOutdatedNodes.length})`}
          </button>
        {/if}
        {#if data?.protocol_standard}
          <span class="badge badge-ok mono">{data.protocol_standard.target_label}</span>
        {/if}
      </div>
    </div>

    {#if data && data.nodes.length > 0}
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>{app.t('col_node')}</th>
              <th>{app.lang === 'ru' ? 'Агент' : 'Agent'}</th>
              <th>{app.lang === 'ru' ? 'Протокол / kmod' : 'Protocol / kmod'}</th>
              <th>{app.t('col_status')}</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {#each data.nodes as n (n.node_id)}
              <tr>
                <td>
                  <strong>{n.node_name}</strong>
                  <div class="mono subtle" style="font-size:11px">{n.role} · {n.engine}</div>
                </td>
                <td class="mono">
                  <div class="stack" style="gap:4px">
                    <div class="row" style="gap:6px;flex-wrap:wrap">
                      <span>{n.agent_version || '—'}</span>
                      {#if n.agent_upgrade_pending}
                        <span class="badge badge-warn mono upg-live">
                          <span class="upg-dot" aria-hidden="true"></span>
                          {app.lang === 'ru' ? `→ ${n.agent_upgrade_pending}…` : `→ ${n.agent_upgrade_pending}…`}
                        </span>
                      {:else if n.agent_outdated && n.agent_can_ota}
                        <button
                          type="button"
                          class="btn btn-primary btn-sm"
                          disabled={Boolean(upgradingNodeIds[n.node_id])}
                          onclick={() => void upgradeAgent(n)}
                        >
                          <Icon name="download" size={12} />
                          {app.lang === 'ru' ? 'Обновить' : 'Upgrade'}
                        </button>
                      {:else if n.agent_outdated}
                        <button
                          type="button"
                          class="btn btn-sm"
                          title={n.agent_upgrade_cmd}
                          onclick={() => copy(n.agent_upgrade_cmd)}
                        >
                          <Icon name="copy" size={12} />
                          {app.lang === 'ru' ? 'Команда SSH' : 'SSH Cmd'}
                        </button>
                      {/if}
                    </div>
                    {#if n.agent_upgrade_pending}
                      <span class="subtle" style="font-size:10.5px;font-family:inherit">
                        {app.lang === 'ru'
                          ? 'Скачивает SHA-256 релиз и перезапустится (~30с)'
                          : 'Downloading SHA-256 release & restarting (~30s)'}
                      </span>
                    {:else if n.agent_upgrade_error}
                      <span style="font-size:10.5px;font-family:inherit;color:var(--err);max-width:260px;line-height:1.35">
                        {n.agent_upgrade_error}
                        {#if n.agent_upgrade_error.includes('read-only file system')}
                          {app.lang === 'ru'
                            ? ' — уберите ProtectSystem=full или добавьте ReadWritePaths=-/usr/bin в nezia-agent.service'
                            : ' — remove ProtectSystem=full or add ReadWritePaths=-/usr/bin to nezia-agent.service'}
                        {/if}
                      </span>
                    {:else if n.agent_outdated && !n.agent_can_ota}
                      <span class="subtle" style="font-size:10.5px;font-family:inherit">
                        {app.lang === 'ru'
                          ? 'Обновите 1 раз по SSH — далее в 1 клик'
                          : 'Upgrade once via SSH — 1-click OTA afterwards'}
                      </span>
                    {/if}
                  </div>
                </td>
                <td class="mono">
                  <div>{n.protocol_mode}</div>
                  {#if n.kmod_version}
                    <div class="subtle" style="font-size:11px">kmod v{n.kmod_version}</div>
                  {/if}
                </td>
                <td>
                  <div class="row" style="gap:6px;flex-wrap:wrap">
                    <span class={`badge ${protoBadge(n.protocol_status).cls}`}>{protoBadge(n.protocol_status).text}</span>
                    {#if (n.stale_peers_count ?? 0) > 0}
                      <span class="badge badge-warn mono">{n.stale_peers_count} {app.t('stale_count_label')}</span>
                    {/if}
                  </div>
                  {#if n.protocol_advice && n.protocol_advice.length > 0}
                    <div class="muted" style="font-size:11.5px;margin-top:4px">{n.protocol_advice[0]}</div>
                  {/if}
                </td>
                <td style="text-align:right">
                  {#if n.role !== 'relay'}
                    <div class="row" style="gap:6px;justify-content:flex-end;flex-wrap:wrap">
                      {#if n.has_legacy || n.protocol_status === 'legacy'}
                        <button type="button" class="btn btn-sm btn-danger" onclick={() => (legacyNode = n)}>
                          <Icon name="warn" size={12} />
                          {app.lang === 'ru' ? 'На AWG 3.1+' : 'Upgrade 3.1+'}
                        </button>
                      {/if}
                      {#if (n.stale_peers_count ?? 0) > 0}
                        <button
                          type="button"
                          class="btn btn-sm btn-primary"
                          disabled={migratingNodeId === n.node_id}
                          onclick={() => void migrateNode(n.node_id)}
                        >
                          <Icon name="refresh" size={12} />
                          {app.t('migrate_stale_btn')}
                        </button>
                      {/if}
                      <button type="button" class="btn btn-sm" onclick={() => openProtoEditor(n)}>
                        {app.t('upd_proto_params')}
                      </button>
                    </div>
                  {/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else}
      <p class="muted" style="margin:6px 0;font-size:13px">—</p>
    {/if}
  </div>

  {#if data?.protocol_profiles && data.protocol_profiles.length > 0}
    <div class="card stack" style="gap:12px">
      <div>
        <h2 class="section-title">
          <span class="accent-ico"><Icon name="network" size={15} /></span>
          {app.t('protocol_profiles_title')}
        </h2>
        <p class="card-desc">{app.t('protocol_profiles_desc')}</p>
      </div>
      <div class="table-wrap">
        <table class="data-table">
          <thead>
            <tr>
              <th>Profile</th>
              <th>{app.lang === 'ru' ? 'Миграция' : 'Migration'}</th>
              <th>{app.lang === 'ru' ? 'Мин. клиент' : 'Min Client'}</th>
              <th>{app.lang === 'ru' ? 'Описание' : 'Notes'}</th>
            </tr>
          </thead>
          <tbody>
            {#each data.protocol_profiles as pr (pr.id)}
              <tr>
                <td>
                  <div class="row" style="gap:6px;flex-wrap:wrap">
                    <strong>{pr.label}</strong>
                    <span class="badge mono">{pr.id}</span>
                    {#if pr.deprecated}
                      <span class="badge badge-warn">legacy</span>
                    {/if}
                  </div>
                </td>
                <td class="mono">{pr.migration_strategy}</td>
                <td class="mono muted" style="font-size:12px">{pr.min_client_version}</td>
                <td class="muted" style="font-size:12px">{pr.notes}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  {/if}
</div>

<ModalSheet open={editingNode !== null} title={`${editingNode?.node_name ?? ''} · ${app.t('upd_proto_params')}`} onclose={() => (editingNode = null)}>
  <form class="stack" onsubmit={saveProto}>
    <p class="muted" style="margin:0;font-size:12.5px">{app.t('upd_proto_modal_desc')}</p>
    <div class="surface stack" style="gap:6px;padding:10px 12px">
      <strong style="font-size:12px">
        {app.lang === 'ru' ? 'Встроить RFC-валидный CPS I1:' : 'Insert RFC-valid CPS I1:'}
      </strong>
      <CpsGeneratorBar compact ongenerated={applyGeneratedI1ToExtra} />
    </div>
    <div class="field">
      <label for="proto-extra">Extra AWG Parameters (Key = Value)</label>
      <textarea
        id="proto-extra"
        class="textarea mono"
        rows="5"
        bind:value={extraLines}
        placeholder="MagicPaddingV4 = 64-128"
      ></textarea>
    </div>
    {#if editingNode?.protocol_upgrade_hint}
      <div class="surface" style="font-size:12px">{editingNode.protocol_upgrade_hint}</div>
    {/if}
    <div class="row" style="justify-content:flex-end">
      <button type="button" class="btn" onclick={() => (editingNode = null)}>{app.t('cancel')}</button>
      <button type="submit" class="btn btn-primary" disabled={savingProto}>{app.t('save')}</button>
    </div>
  </form>
</ModalSheet>

<LegacyUpgradeModal
  node={legacyNode}
  onclose={() => (legacyNode = null)}
  onchanged={() => void load(false)}
/>

<style>
  .accent-ico {
    color: var(--accent);
    display: inline-flex;
  }
  .legacy-banner {
    padding: 14px 16px;
    border-radius: 12px;
    border: 1px solid rgba(239, 68, 68, 0.55);
    background: rgba(239, 68, 68, 0.08);
  }
  .upg-live {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .upg-dot {
    width: 6px;
    height: 6px;
    border-radius: 999px;
    background: var(--warn);
    animation: upg-pulse 1.4s ease-in-out infinite;
  }
  @keyframes upg-pulse {
    0%, 100% { opacity: 1; transform: scale(1); }
    50% { opacity: 0.45; transform: scale(0.8); }
  }
</style>
