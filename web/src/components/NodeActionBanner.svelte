<script lang="ts">
  import { app } from '../lib/store.svelte';
  import type { NodeItem } from '../lib/types';
  import Icon from './Icon.svelte';

  export interface PendingNodeOp {
    kind: 'harden' | 'reconcile' | 'awg_setup' | 'ssh_harden';
    targetGen: number;
    startedAt: number;
    profile?: string;
    detail?: string;
  }

  export interface NodeOpResult {
    ok: boolean;
    kind: 'harden' | 'reconcile' | 'awg_setup' | 'ssh_harden';
    targetGen: number;
    detail: string;
    at: number;
  }

  interface Props {
    node: NodeItem;
    pending: PendingNodeOp | null;
    result: NodeOpResult | null;
    nowMs: number;
    ondismiss: () => void;
  }

  let { node, pending, result, nowMs, ondismiss }: Props = $props();

  const synced = $derived(node.reported_generation >= node.desired_generation);
  const showPending = $derived(Boolean(pending) || !synced);

  const elapsedSec = $derived.by(() => {
    if (!pending) return 0;
    return Math.max(0, Math.floor((nowMs - pending.startedAt) / 1000));
  });

  function formatElapsed(sec: number): string {
    const m = Math.floor(sec / 60);
    const s = sec % 60;
    return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
  }

  function parseDetailChips(raw: string): string[] {
    if (!raw) return [];
    const tokens = raw
      .split(/[;,]/)
      .map((s) => s.trim())
      .filter(Boolean);
    const labels: string[] = [];
    for (const tok of tokens) {
      const cleaned = tok.replace(/^d47:/, '');
      switch (cleaned) {
        case 'net.ipv4.tcp_congestion_control=bbr':
          labels.push('TCP BBR');
          break;
        case 'net.core.default_qdisc=fq':
          labels.push('FQ qdisc');
          break;
        case 'net.ipv4.ip_forward=1':
          labels.push('IP Forwarding');
          break;
        case 'nft:d47-cve-2026-98432':
          labels.push('nftables CVE-2026-98432');
          break;
        case 'nft:d47-docker-safe':
          labels.push('nftables Docker-safe');
          break;
        case 'nft:default-deny-input':
          labels.push('Default-Deny Firewall');
          break;
        case 'journald:200M':
          labels.push('Journald 200M');
          break;
        case 'swap:1G':
          labels.push('Swap 1 GB');
          break;
        case 'fail2ban:active':
          labels.push('Fail2Ban');
          break;
        case 'ssh-harden:password_auth:off':
        case 'password_auth:off':
          labels.push('SSH Key-Only');
          break;
        case 'ssh-harden:key:added':
        case 'key:added':
          labels.push('SSH Key Installed');
          break;
        default:
          labels.push(cleaned.replace(/^awg-setup:/, 'AWG: ').replace(/^ssh-harden:/, 'SSH: '));
          break;
      }
    }
    return labels;
  }

  const targetGen = $derived(pending?.targetGen ?? node.desired_generation);
  const isHarden = $derived(pending?.kind === 'harden' || result?.kind === 'harden');
  const isAWGSetup = $derived(pending?.kind === 'awg_setup');
  const isSSHHarden = $derived(pending?.kind === 'ssh_harden');
  const resultChips = $derived(result?.ok ? parseDetailChips(result.detail) : []);
</script>

{#if showPending}
  <div class="op-banner op-pending" role="status" aria-live="polite">
    <div class="op-progress-bar" aria-hidden="true"></div>
    <div class="op-head">
      <div class="row" style="gap:8px;min-width:0">
        <span class="live-dot" aria-hidden="true"></span>
        <strong class="op-title">
          {#if isAWGSetup}
            {app.lang === 'ru' ? 'Разворачиваем AmneziaWG 3.1+…' : 'Deploying AmneziaWG 3.1+…'}
          {:else if isSSHHarden}
            {app.lang === 'ru' ? 'Применяем защиту SSH…' : 'Applying SSH hardening…'}
          {:else if pending?.kind === 'harden'}
            {app.t('harden_running')}
          {:else}
            {app.t('op_waiting_agent')}
          {/if}
        </strong>
        <span class="badge badge-warn mono">rev {node.reported_generation} → {targetGen}</span>
        {#if pending?.profile}
          <span class="badge mono">{pending.profile}</span>
        {/if}
      </div>
      {#if pending}
        <span class="op-timer mono">{formatElapsed(elapsedSec)}</span>
      {/if}
    </div>
    <p class="op-desc">
      {#if pending?.detail}
        {pending.detail}
      {:else if isAWGSetup}
        {app.lang === 'ru'
          ? 'Агент устанавливает amneziawg-tools и собирает DKMS-модуль ядра (2–4 мин), затем поднимет интерфейс и сам зарегистрирует его в панели.'
          : 'Agent is installing amneziawg-tools and building the kernel DKMS module (2–4 min), then bringing up the interface and registering it automatically.'}
      {:else if isSSHHarden}
        {app.lang === 'ru'
          ? 'Агент обновляет OpenSSH drop-in, проверяет sshd -t и безопасно перезагружает sshd.'
          : 'Agent is writing the OpenSSH drop-in, validating with sshd -t, and reloading sshd safely.'}
      {:else if pending?.kind === 'harden'}
        {app.t('op_harden_hint')}
      {:else}
        {app.t('op_sync_hint')}
      {/if}
    </p>
    {#if pending?.kind === 'harden'}
      <p class="op-note">{app.t('op_scope_note')}</p>
    {/if}
  </div>
{:else if result}
  <div class={['op-banner', result.ok ? 'op-ok' : 'op-err']} role="status" aria-live="polite">
    <div class="op-head">
      <div class="row" style="gap:8px;min-width:0">
        <span class="op-ico">
          <Icon name={result.ok ? 'check' : 'warn'} size={14} />
        </span>
        <strong class="op-title">
          {result.ok ? app.t('op_done_title') : app.t('op_error_title')}
        </strong>
        <span class={['badge mono', result.ok ? 'badge-ok' : 'badge-err']}>rev {result.targetGen}</span>
      </div>
      <button type="button" class="op-close" aria-label="Dismiss" onclick={ondismiss}>
        <Icon name="x" size={13} />
      </button>
    </div>
    {#if result.ok && resultChips.length > 0}
      <div class="pills" style="gap:6px">
        {#each resultChips as chip (chip)}
          <span class="badge badge-ok mono">{chip}</span>
        {/each}
      </div>
    {:else if result.detail}
      <p class="op-desc mono">{result.detail}</p>
    {/if}
    {#if result.ok && isHarden}
      <p class="op-note">{app.t('op_scope_note')}</p>
    {/if}
  </div>
{:else if node.awg_setup_error}
  <div class="op-banner op-err" role="alert">
    <div class="op-head">
      <div class="row" style="gap:8px;min-width:0">
        <span class="op-ico">
          <Icon name="warn" size={14} />
        </span>
        <strong class="op-title">
          {app.lang === 'ru' ? 'Последняя установка AWG 3.1+ завершилась ошибкой' : 'Last AWG 3.1+ setup failed'}
        </strong>
      </div>
    </div>
    <p class="op-desc mono">{node.awg_setup_error}</p>
  </div>
{/if}

<style>
  .op-banner {
    position: relative;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    gap: 7px;
    padding: 11px 13px;
    border-radius: 10px;
    border: 1px solid var(--border);
  }

  .op-pending {
    border-color: rgba(245, 180, 0, 0.38);
    background: var(--accent-soft);
  }

  .op-ok {
    border-color: rgba(16, 185, 129, 0.35);
    background: var(--ok-soft);
  }

  .op-err {
    border-color: rgba(239, 68, 68, 0.38);
    background: var(--err-soft);
  }

  .op-progress-bar {
    position: absolute;
    inset: 0 0 auto 0;
    height: 2px;
    background: linear-gradient(90deg, transparent, var(--accent), transparent);
    background-size: 50% 100%;
    animation: op-slide 1.4s ease-in-out infinite;
  }

  @keyframes op-slide {
    0% { transform: translateX(-100%); }
    100% { transform: translateX(200%); }
  }

  .op-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    flex-wrap: wrap;
  }

  .op-title {
    font-size: 13px;
  }

  .op-ok .op-ico {
    color: var(--ok);
    display: inline-flex;
  }

  .op-err .op-ico,
  .op-err .op-title {
    color: var(--err);
    display: inline-flex;
  }

  .live-dot {
    width: 8px;
    height: 8px;
    border-radius: 999px;
    background: var(--accent);
    flex-shrink: 0;
    animation: op-pulse 1.5s ease-in-out infinite;
  }

  @keyframes op-pulse {
    0%, 100% { box-shadow: 0 0 0 0 rgba(245, 180, 0, 0.55); opacity: 1; }
    50% { box-shadow: 0 0 0 6px rgba(245, 180, 0, 0); opacity: 0.7; }
  }

  .op-timer {
    font-size: 11.5px;
    font-variant-numeric: tabular-nums;
    color: var(--accent);
    padding: 2px 7px;
    border-radius: 999px;
    background: var(--bg-card);
    border: 1px solid rgba(245, 180, 0, 0.25);
  }

  .op-desc {
    margin: 0;
    font-size: 12px;
    color: var(--fg-secondary);
    line-height: 1.45;
  }

  .op-note {
    margin: 0;
    font-size: 11.5px;
    color: var(--fg-muted);
    line-height: 1.4;
  }

  .op-close {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 24px;
    height: 24px;
    border-radius: 6px;
    border: 1px solid transparent;
    background: transparent;
    color: var(--fg-muted);
    cursor: pointer;
  }
  .op-close:hover {
    color: var(--fg-primary);
    border-color: var(--border);
    background: var(--bg-card);
  }
</style>
