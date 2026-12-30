<script lang="ts">
  import { formatBytes } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { TrafficSnapshot } from '../lib/types';
  import Icon from './Icon.svelte';

  interface Props {
    snapshots: TrafficSnapshot[];
    days: 7 | 30;
    scopeLabel?: string;
    onchangedays: (d: 7 | 30) => void;
  }

  let { snapshots, days, scopeLabel, onchangedays }: Props = $props();

  interface DayBar {
    date: string;
    label: string;
    rx: number;
    tx: number;
    total: number;
  }

  const CHART_W = 640;
  const CHART_H = 152;
  const PAD_TOP = 12;
  const PAD_BOTTOM = 24;
  const PLOT_H = CHART_H - PAD_TOP - PAD_BOTTOM;

  const series = $derived.by(() => {
    if (snapshots.length === 0) return { bars: [] as DayBar[], totalRx: 0, totalTx: 0, maxVal: 1 };

    // Group cumulative snapshots per node per day (keep max counter per node+day)
    const perDayNode = new Map<string, Map<string, { rx: number; tx: number }>>();
    const ordered = [...snapshots].sort((a, b) => a.captured_at.localeCompare(b.captured_at));

    for (const s of ordered) {
      const day = s.captured_at.slice(0, 10);
      let nodesMap = perDayNode.get(day);
      if (!nodesMap) {
        nodesMap = new Map();
        perDayNode.set(day, nodesMap);
      }
      const prev = nodesMap.get(s.node_id);
      nodesMap.set(s.node_id, {
        rx: Math.max(prev?.rx ?? 0, s.total_rx),
        tx: Math.max(prev?.tx ?? 0, s.total_tx),
      });
    }

    const dayKeys = [...perDayNode.keys()].sort();
    // Compute monotonic per-day deltas per node first so a single node counter reset/reboot
    // does not skew the fleet-wide sum.
    const lastByNode = new Map<string, { rx: number; tx: number }>();
    const bars: DayBar[] = [];

    for (let i = 0; i < dayKeys.length; i++) {
      const day = dayKeys[i]!;
      const nodesMap = perDayNode.get(day)!;
      let rx = 0;
      let tx = 0;
      for (const [nodeId, cur] of nodesMap.entries()) {
        const prev = lastByNode.get(nodeId);
        if (prev) {
          rx += cur.rx >= prev.rx ? cur.rx - prev.rx : cur.rx;
          tx += cur.tx >= prev.tx ? cur.tx - prev.tx : cur.tx;
        } else {
          rx += cur.rx;
          tx += cur.tx;
        }
        lastByNode.set(nodeId, cur);
      }
      if (dayKeys.length > 1 && i === 0) {
        // First day is the baseline for cumulative per-node deltas
        continue;
      }
      bars.push({
        date: day,
        label: day.slice(5),
        rx,
        tx,
        total: rx + tx,
      });
    }

    const sliced = bars.slice(-days);
    const totalRx = sliced.reduce((acc, b) => acc + b.rx, 0);
    const totalTx = sliced.reduce((acc, b) => acc + b.tx, 0);
    const maxVal = Math.max(1, ...sliced.map((b) => b.total));
    return { bars: sliced, totalRx, totalTx, maxVal };
  });

  const barStep = $derived(series.bars.length > 0 ? CHART_W / series.bars.length : CHART_W);
  const barW = $derived(Math.max(8, Math.min(30, barStep * 0.56)));
</script>

<div class="chart-card">
  <div class="row-between" style="margin-bottom:12px">
    <div class="row" style="flex-wrap:wrap;gap:10px">
      <h2 class="section-title">
        <span class="gold-ico"><Icon name="bar-chart" size={16} /></span>
        {app.t('traffic_title')} ({days}d)
        {#if scopeLabel}
          <span class="badge mono">{scopeLabel}</span>
        {/if}
      </h2>
      <span class="mono legend">
        <span class="rx-text">↓ RX {formatBytes(series.totalRx)}</span>
        <span class="subtle">·</span>
        <span class="tx-text">↑ TX {formatBytes(series.totalTx)}</span>
      </span>
    </div>

    <div class="day-switch">
      {#each ([7, 30] as const) as d (d)}
        <button
          type="button"
          class={['day-btn mono', { active: days === d }]}
          onclick={() => onchangedays(d)}
        >
          {d}d
        </button>
      {/each}
    </div>
  </div>

  {#if series.bars.length === 0}
    <div class="empty-chart muted">{app.t('traffic_empty')}</div>
  {:else}
    <svg viewBox={`0 0 ${CHART_W} ${CHART_H}`} class="svg-chart" role="img" aria-label="Daily RX and TX traffic">
      {#each [0.25, 0.5, 0.75] as frac (frac)}
        <line
          x1="0"
          y1={PAD_TOP + PLOT_H * (1 - frac)}
          x2={CHART_W}
          y2={PAD_TOP + PLOT_H * (1 - frac)}
          stroke="var(--border)"
          stroke-dasharray="3 4"
          stroke-width="1"
          opacity="0.65"
        />
      {/each}
      <line x1="0" y1={PAD_TOP + PLOT_H} x2={CHART_W} y2={PAD_TOP + PLOT_H} stroke="var(--border-strong)" stroke-width="1" />

      {#each series.bars as bar, idx (bar.date)}
        {const cx = $derived(idx * barStep + barStep / 2)}
        {const totalH = $derived(Math.max(bar.total > 0 ? 3 : 0, (bar.total / series.maxVal) * PLOT_H))}
        {const rxH = $derived(bar.total > 0 ? (bar.rx / bar.total) * totalH : 0)}
        {const txH = $derived(Math.max(0, totalH - rxH))}
        {const yBase = $derived(PAD_TOP + PLOT_H)}
        {const showLabel = $derived(series.bars.length <= 10 || idx % Math.ceil(series.bars.length / 7) === 0 || idx === series.bars.length - 1)}
        <g>
          <title>{bar.date}: RX {formatBytes(bar.rx)} / TX {formatBytes(bar.tx)}</title>
          {#if txH > 0}
            <rect
              x={cx - barW / 2}
              y={yBase - rxH - txH}
              width={barW}
              height={txH}
              rx="2.5"
              fill="var(--tx)"
              opacity="0.88"
            />
          {/if}
          {#if rxH > 0}
            <rect
              x={cx - barW / 2}
              y={yBase - rxH}
              width={barW}
              height={rxH}
              rx="2"
              fill="var(--rx)"
              opacity="0.92"
            />
          {/if}
          {#if showLabel}
            <text
              x={cx}
              y={CHART_H - 6}
              text-anchor="middle"
              fill="var(--fg-muted)"
              font-size="10"
              font-family="var(--font-mono)"
            >
              {bar.label}
            </text>
          {/if}
        </g>
      {/each}
    </svg>
  {/if}
</div>

<style>
  .gold-ico {
    color: var(--accent);
    display: inline-flex;
  }

  .legend {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
  }

  .rx-text {
    color: var(--rx);
  }

  .tx-text {
    color: var(--tx);
  }

  .day-switch {
    display: inline-flex;
    gap: 4px;
  }

  .day-btn {
    padding: 4px 10px;
    border-radius: 7px;
    border: 1px solid var(--border);
    background: transparent;
    color: var(--fg-secondary);
    font-size: 12px;
    cursor: pointer;
    transition: border-color 120ms ease, color 120ms ease, background 120ms ease;
  }

  .day-btn.active {
    background: var(--bg-elevated);
    border-color: var(--accent);
    color: var(--accent);
    font-weight: 600;
  }

  .svg-chart {
    width: 100%;
    height: 152px;
    display: block;
  }

  .empty-chart {
    height: 112px;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 12.5px;
    border: 1px dashed var(--border);
    border-radius: var(--radius-sm);
  }
</style>
