<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type { FleetDoctorReport } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    open: boolean;
    onclose: () => void;
  }

  let { open, onclose }: Props = $props();

  let report = $state<FleetDoctorReport | null>(null);
  let loading = $state(false);
  let error = $state('');

  const ru = $derived(app.lang === 'ru');

  async function runDoctor(): Promise<void> {
    loading = true;
    error = '';
    try {
      report = await api.fleetDoctor();
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Fleet healthcheck failed';
    } finally {
      loading = false;
    }
  }

  $effect(() => {
    if (open) {
      void runDoctor();
    }
  });

  function badgeClass(status: string): string {
    if (status === 'pass') return 'badge-ok';
    if (status === 'warn') return 'badge-warn';
    if (status === 'fail') return 'badge-err';
    return '';
  }
</script>

<ModalSheet
  {open}
  title={ru ? 'Диагностика флота (6 стадий, без SSH)' : 'Unified Fleet Healthcheck (6-Stage, Zero-SSH)'}
  {onclose}
>
  <div class="stack" style="gap:12px">
    <div class="row-between" style="flex-wrap:wrap;gap:8px">
      <div class="row" style="gap:8px;flex-wrap:wrap">
        {#if report}
          <span class={['badge mono', badgeClass(report.status)]}>{report.status.toUpperCase()}</span>
          <span class="mono muted" style="font-size:12px">
            ✓ {report.summary.pass} · ⚠ {report.summary.warn} · ✕ {report.summary.fail}
          </span>
        {/if}
        <HelpTip topic="fleet_doctor" />
      </div>
      <button type="button" class="btn btn-sm" disabled={loading} onclick={() => void runDoctor()}>
        <Icon name="refresh" size={13} />
        {loading ? (ru ? 'Проверка…' : 'Checking…') : ru ? 'Перепроверить' : 'Re-run'}
      </button>
    </div>

    {#if error}
      <div class="surface" style="color:var(--err);font-size:12.5px">{error}</div>
    {:else if loading && !report}
      <div class="surface muted" style="font-size:12.5px">
        {ru ? 'Опрашиваем состояние узлов, фаервола, туннелей и Smart Entry…' : 'Inspecting fleet heartbeats, firewalls, tunnels, and Smart Entry…'}
      </div>
    {:else if report}
      {#each report.nodes as nr (nr.node_id)}
        <div class="surface stack" style="gap:8px;padding:11px 12px">
          <div class="row-between">
            <div class="row" style="gap:8px">
              <strong>{nr.node_name}</strong>
              <span class="badge">{nr.role}</span>
              {#if nr.agent_version}
                <span class="mono subtle" style="font-size:11.5px">{nr.agent_version}</span>
              {/if}
            </div>
            <span class={['badge mono', badgeClass(nr.status)]}>{nr.status.toUpperCase()}</span>
          </div>

          <div class="stack" style="gap:5px">
            {#each nr.checks as ch (ch.stage)}
              {#if ch.status !== 'skip'}
                <div class="chk-row">
                  <span class={['badge mono chk-st', badgeClass(ch.status)]}>{ch.status}</span>
                  <div class="stack" style="gap:2px;min-width:0;flex:1">
                    <div style="font-size:12.5px;font-weight:600">{ch.title}</div>
                    <div class="muted" style="font-size:12px;overflow-wrap:anywhere">{ch.detail}</div>
                    {#if ch.hint}
                      <div class="mono" style="font-size:11.5px;color:var(--accent)">→ {ch.hint}</div>
                    {/if}
                  </div>
                </div>
              {/if}
            {/each}
          </div>
        </div>
      {/each}
    {/if}
  </div>
</ModalSheet>

<style>
  .chk-row {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding-top: 5px;
    border-top: 1px solid var(--border);
  }
  .chk-st {
    min-width: 44px;
    justify-content: center;
    text-transform: uppercase;
    font-size: 10px;
    margin-top: 1px;
  }
</style>
