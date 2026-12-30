<script lang="ts">
  import { formatBytes } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { NodeItem } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon, { type IconName } from './Icon.svelte';

  interface Props {
    node: NodeItem;
    onHardenSSH?: () => void;
  }

  let { node, onHardenSSH }: Props = $props();

  const audit = $derived(node.last_audit);
  const sys = $derived(audit?.system);
  const instances = $derived(audit?.instances ?? []);

  function barTone(pct: number): string {
    if (pct >= 90) return 'var(--err)';
    if (pct >= 75) return 'var(--warn)';
    return 'var(--ok)';
  }

  function formatUptime(sec: number | undefined): string {
    if (!sec || sec <= 0) return '—';
    const d = Math.floor(sec / 86400);
    const h = Math.floor((sec % 86400) / 3600);
    const m = Math.floor((sec % 3600) / 60);
    if (app.lang === 'ru') {
      if (d > 0) return `${d}д ${h}ч`;
      if (h > 0) return `${h}ч ${m}м`;
      return `${m}м`;
    }
    if (d > 0) return `${d}d ${h}h`;
    if (h > 0) return `${h}h ${m}m`;
    return `${m}m`;
  }

  function scoreLabel(score: string | number | undefined): { text: string; cls: string } {
    if (score === 'optimal' || (typeof score === 'number' && score >= 85)) {
      return { text: app.t('audit_optimal'), cls: 'badge-ok' };
    }
    if (score === 'warning' || (typeof score === 'number' && score >= 60)) {
      return { text: app.t('audit_warning'), cls: 'badge-warn' };
    }
    if (score === 'critical' || (typeof score === 'number' && score < 60)) {
      return { text: app.t('audit_critical'), cls: 'badge-err' };
    }
    return { text: '—', cls: '' };
  }

  const gauges = $derived.by(() => {
    if (!sys) return [] as Array<{ label: string; value: string; pct: number; icon: IconName }>;
    const out: Array<{ label: string; value: string; pct: number; icon: IconName }> = [];
    if (sys.cpu_percent !== undefined) {
      out.push({
        label: 'CPU',
        value: `${Math.round(sys.cpu_percent)}%${sys.load_avg_1 !== undefined ? ` (${sys.load_avg_1.toFixed(2)})` : ''}`,
        pct: sys.cpu_percent,
        icon: 'cpu',
      });
    } else if (sys.load_avg_1 !== undefined) {
      out.push({
        label: 'CPU Load',
        value: sys.load_avg_1.toFixed(2),
        pct: Math.min(100, sys.load_avg_1 * 50),
        icon: 'cpu',
      });
    }
    if (sys.ram_total_mb !== undefined && sys.ram_used_mb !== undefined) {
      const pct = sys.ram_percent ?? (sys.ram_total_mb > 0 ? (sys.ram_used_mb / sys.ram_total_mb) * 100 : 0);
      out.push({
        label: 'RAM',
        value: `${sys.ram_used_mb} / ${sys.ram_total_mb} MB`,
        pct,
        icon: 'ram',
      });
    }
    if (sys.disk_total_gb !== undefined && sys.disk_free_gb !== undefined) {
      const used = Math.max(0, sys.disk_total_gb - sys.disk_free_gb);
      const pct = sys.disk_percent ?? (sys.disk_total_gb > 0 ? (used / sys.disk_total_gb) * 100 : 0);
      out.push({
        label: 'Disk',
        value: `${sys.disk_free_gb.toFixed(1)} GB free / ${sys.disk_total_gb.toFixed(0)} GB`,
        pct,
        icon: 'disk',
      });
    }
    return out;
  });

  const resolvedInstances = $derived.by(() => {
    const ifaces = node.interfaces ?? [];
    const byPort = new Map<number, (typeof ifaces)[number]>();
    const byName = new Map<string, (typeof ifaces)[number]>();
    for (const ifc of ifaces) {
      if (ifc.listen_port) byPort.set(ifc.listen_port, ifc);
      byName.set(ifc.name.replace(/^host:/, ''), ifc);
    }
    return instances.map((inst, idx) => {
      const rawName = (inst.name ?? '').replace(/^host:/, '');
      const matched =
        (rawName && rawName !== 'host' ? byName.get(rawName) : undefined) ??
        (inst.listen_port ? byPort.get(inst.listen_port) : undefined);
      const displayName =
        rawName && rawName !== 'host'
          ? rawName
          : (matched?.name?.replace(/^host:/, '') || `iface-${idx + 1}`);
      const rxBytes = (inst.rx_bytes ?? 0) > 0 ? (inst.rx_bytes ?? 0) : (matched?.rx_bytes ?? 0);
      const txBytes = (inst.tx_bytes ?? 0) > 0 ? (inst.tx_bytes ?? 0) : (matched?.tx_bytes ?? 0);
      return {
        ...inst,
        key: `${displayName}:${inst.listen_port ?? 0}:${idx}`,
        displayName,
        rxBytes,
        txBytes,
      };
    });
  });

  const checks = $derived.by(() => {
    if (!sys) return [] as Array<{ id: string; label: string; detail?: string; ok: boolean }>;
    const list: Array<{ id: string; label: string; detail?: string; ok: boolean }> = [];
    if (node.role !== 'relay' && node.engine !== 'userspace') {
      list.push({
        id: 'kmod',
        label: app.t('sec_kmod'),
        detail: sys.awg_kmod_version ? `v${sys.awg_kmod_version}` : undefined,
        ok: Boolean(sys.awg_kmod_loaded),
      });
    }
    list.push(
      { id: 'bbr', label: app.t('sec_bbr'), ok: Boolean(sys.bbr_enabled) },
      {
        id: 'cve',
        label: app.t('sec_kernel_net'),
        detail: 'CVE-2026-98432',
        ok: Boolean(sys.cve_2026_98432_protected),
      },
      {
        id: 'ssh',
        label: app.t('sec_ssh_keys'),
        detail: `:${sys.ssh_port ?? 22}`,
        ok: Boolean(sys.ssh_password_auth_off),
      },
      { id: 'f2b', label: app.t('sec_fail2ban'), ok: Boolean(sys.fail2ban_active) },
      { id: 'dpkg', label: app.t('sec_dpkg'), ok: Boolean(sys.dpkg_clean) }
    );
    return list;
  });

  const instanceAlerts = $derived.by(() => {
    const out: Array<{ key: string; iface: string; severity: 'err' | 'warn'; msg: string }> = [];
    let seq = 0;
    for (const inst of resolvedInstances) {
      for (const e of inst.errors ?? []) {
        out.push({ key: `e:${inst.key}:${seq++}`, iface: inst.displayName, severity: 'err', msg: e });
      }
      for (const w of inst.warnings ?? []) {
        out.push({ key: `w:${inst.key}:${seq++}`, iface: inst.displayName, severity: 'warn', msg: w });
      }
    }
    return out;
  });

  const scoreInfo = $derived(scoreLabel(audit?.score));
</script>

<div class="telemetry-grid">
  <!-- Host Telemetry & Resource Gauges -->
  <section class="card stack">
    <div class="row-between">
      <div class="row" style="gap:8px;flex-wrap:wrap">
        <h3 class="section-title">
          <span class="gold-ico"><Icon name="activity" size={15} /></span>
          {app.t('telemetry_title')}
        </h3>
        {#if sys?.kernel_version}
          <span class="mono subtle" style="font-size:11.5px">Linux {sys.kernel_version}</span>
        {/if}
      </div>
      {#if sys?.uptime_sec}
        <span class="badge mono">
          <Icon name="clock" size={11} />
          {app.t('telemetry_uptime')}: {formatUptime(sys.uptime_sec)}
        </span>
      {/if}
    </div>

    {#if gauges.length > 0}
      <div class="gauge-grid">
        {#each gauges as g (g.label)}
          {const clamped = $derived(Math.max(0, Math.min(100, g.pct)))}
          <div class="surface gauge">
            <div class="row-between" style="font-size:11.5px">
              <span class="row muted" style="gap:5px">
                <Icon name={g.icon} size={13} />
                {g.label}
              </span>
              <span class="mono" style="font-weight:600">{g.value}</span>
            </div>
            <div class="bar-track">
              <div class="bar-fill" style={`width:${clamped}%;background:${barTone(clamped)}`}></div>
            </div>
          </div>
        {/each}
      </div>
    {/if}

    <!-- Interfaces Table -->
    {#if instances.length > 0 || (node.interfaces && node.interfaces.length > 0)}
      <div class="stack" style="gap:8px">
        <div class="sub-head">
          <Icon name="network" size={13} />
          {app.t('telemetry_interfaces')}
        </div>
        <div class="iface-list">
          {#if resolvedInstances.length > 0}
            {#each resolvedInstances as inst (inst.key)}
              <div class="surface iface-row">
                <div class="row" style="gap:8px;flex-wrap:wrap">
                  <strong class="mono">{inst.displayName}</strong>
                  <span class="badge badge-accent mono">{inst.protocol}</span>
                  <span class="badge mono">{inst.runtime}</span>
                  {#if inst.listen_port}
                    <span class="mono muted" style="font-size:11.5px">:{inst.listen_port}</span>
                  {/if}
                </div>
                <div class="row mono" style="gap:10px;font-size:12px">
                  <span class="muted">
                    {#if inst.online_peers !== undefined}
                      <span style="color:var(--ok)">{inst.online_peers}</span>/{inst.peers_count ?? 0} peers
                    {:else}
                      {inst.peers_count ?? 0} peers
                    {/if}
                  </span>
                  <span style="color:var(--rx)">↓{formatBytes(inst.rxBytes)}</span>
                  <span style="color:var(--tx)">↑{formatBytes(inst.txBytes)}</span>
                </div>
              </div>
            {/each}
          {:else if node.interfaces}
            {#each node.interfaces as iface (iface.id)}
              <div class="surface iface-row">
                <div class="row" style="gap:8px">
                  <strong class="mono">{iface.name.replace(/^host:/, '')}</strong>
                  <span class="badge badge-accent mono">{iface.protocol.toUpperCase()}</span>
                  {#if iface.listen_port}<span class="mono muted" style="font-size:11.5px">:{iface.listen_port}</span>{/if}
                </div>
                <div class="row mono" style="gap:10px;font-size:12px">
                  <span class="muted">{iface.peer_count} peers</span>
                  <span style="color:var(--rx)">↓{formatBytes(iface.rx_bytes)}</span>
                  <span style="color:var(--tx)">↑{formatBytes(iface.tx_bytes)}</span>
                </div>
              </div>
            {/each}
          {/if}
        </div>
      </div>
    {/if}
  </section>

  <!-- Server & Protocol Security Checklist -->
  <section class="card stack">
    <div class="row-between">
      <h3 class="section-title">
        <span class="gold-ico"><Icon name="shield" size={15} /></span>
        {app.t('audit_title')}
        <HelpTip topic="d47_hardening" />
      </h3>
      <span class={`badge mono ${scoreInfo.cls}`}>{scoreInfo.text}</span>
    </div>

    {#if checks.length > 0}
      <div class="checks-grid">
        {#each checks as c (c.id)}
          <div class={['check-chip', { pass: c.ok, fail: !c.ok }]} title={c.detail ?? c.label}>
            <Icon name={c.ok ? 'check' : 'warn'} size={13} />
            <span class="check-label">{c.label}</span>
            {#if c.detail && c.detail.startsWith(':')}
              <span class="mono" style="opacity:0.75;font-size:11px">{c.detail}</span>
            {/if}
            {#if c.id === 'ssh' && !c.ok && onHardenSSH}
              <button type="button" class="chip-action" onclick={onHardenSSH}>
                {app.lang === 'ru' ? 'Настроить →' : 'Configure →'}
              </button>
            {/if}
          </div>
        {/each}
      </div>
      {#if sys?.critical_issues && sys.critical_issues.length > 0}
        <div class="stack" style="gap:4px">
          {#each sys.critical_issues as crit (crit)}
            <div class="crit-row">
              <Icon name="warn" size={13} />
              <span>{crit}</span>
            </div>
          {/each}
        </div>
      {/if}
      {#if sys?.issues && sys.issues.length > 0}
        <div class="stack" style="gap:4px">
          {#each sys.issues as issue (issue)}
            <div class="issue-row">
              <Icon name="warn" size={13} />
              <span>{issue}</span>
            </div>
          {/each}
        </div>
      {/if}
      {#if instanceAlerts.length > 0}
        <div class="stack" style="gap:4px">
          {#each instanceAlerts as item (item.key)}
            <div class={item.severity === 'err' ? 'crit-row' : 'issue-row'}>
              <Icon name="warn" size={13} />
              <span><strong class="mono">{item.iface}:</strong> {item.msg}</span>
            </div>
          {/each}
        </div>
      {/if}
    {:else}
      <p class="muted" style="margin:6px 0;font-size:12.5px">{app.t('audit_awaiting')}</p>
    {/if}
  </section>
</div>

<style>
  .telemetry-grid {
    display: grid;
    grid-template-columns: 1fr;
    gap: 14px;
  }

  .gold-ico {
    color: var(--accent);
    display: inline-flex;
  }

  .gauge-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
    gap: 10px;
  }

  .gauge {
    display: flex;
    flex-direction: column;
    gap: 7px;
  }

  .bar-track {
    height: 6px;
    width: 100%;
    border-radius: 999px;
    background: var(--bg-canvas);
    overflow: hidden;
  }

  .bar-fill {
    height: 100%;
    border-radius: 999px;
    transition: width 260ms ease;
  }

  .sub-head {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--fg-muted);
  }

  .iface-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .iface-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
    padding: 9px 12px;
  }

  .checks-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(215px, 1fr));
    gap: 8px;
  }

  .check-label {
    font-size: 12px;
    font-weight: 500;
  }

  .check-chip {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    padding: 7px 10px;
    border-radius: 8px;
    font-size: 12px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
  }
  .check-chip.pass {
    color: var(--ok);
    border-color: rgba(16, 185, 129, 0.25);
    background: var(--ok-soft);
  }
  .check-chip.fail {
    color: var(--warn);
    border-color: rgba(245, 158, 11, 0.28);
    background: var(--warn-soft);
  }

  .chip-action {
    margin-left: auto;
    padding: 2px 7px;
    border-radius: 6px;
    border: 1px solid rgba(245, 158, 11, 0.45);
    background: rgba(245, 158, 11, 0.14);
    color: inherit;
    font-size: 11px;
    font-weight: 600;
    cursor: pointer;
    white-space: nowrap;
  }
  .chip-action:hover {
    background: rgba(245, 158, 11, 0.25);
  }

  .issue-row {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 7px 10px;
    border-radius: 8px;
    background: var(--warn-soft);
    color: var(--warn);
    font-size: 12px;
  }

  .crit-row {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 7px 10px;
    border-radius: 8px;
    background: var(--err-soft);
    border: 1px solid rgba(239, 68, 68, 0.32);
    color: var(--err);
    font-size: 12px;
  }
</style>
