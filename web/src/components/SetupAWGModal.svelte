<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { AWG31UpgradePlan, NodeItem } from '../lib/types';
  import CpsGeneratorBar from './CpsGeneratorBar.svelte';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    node: NodeItem | null;
    open: boolean;
    onclose: () => void;
    onstarted: (info: { targetGen: number; ifaceName: string; port: number }) => void;
  }

  let { node, open, onclose, onstarted }: Props = $props();

  function pickRandomPort(used: number[]): number {
    const blocked = new Set(used);
    const buf = new Uint32Array(1);
    for (let i = 0; i < 64; i++) {
      crypto.getRandomValues(buf);
      const p = 30000 + (buf[0]! % 30001);
      if (!blocked.has(p)) return p;
    }
    return 30000;
  }

  let ifaceName = $state('awg0');
  let listenPort = $state(pickRandomPort([]));
  let subnetPrefix = $state('10.9.31');
  let i1 = $state('');
  let allowedSourcesInput = $state('');
  let selectedEngine = $state<'kernel' | 'userspace'>('kernel');
  let confirmKernelReboot = $state(false);
  let plan = $state<AWG31UpgradePlan | null>(null);
  let busyAgent = $state(false);
  let busyScript = $state(false);
  let error = $state('');

  const ru = $derived(app.lang === 'ru');
  const hasExistingIfaces = $derived(
    Boolean((node?.interfaces && node.interfaces.length > 0) || (node?.last_audit?.instances && node.last_audit.instances.length > 0))
  );
  const headersMissing = $derived(
    node?.last_audit?.system?.kernel_headers_available === false && !node?.last_audit?.system?.awg_kmod_loaded
  );
  const runningKernel = $derived(
    node?.last_audit?.system?.running_kernel || node?.last_audit?.system?.kernel_version || ''
  );
  const candidateKernel = $derived(node?.last_audit?.system?.candidate_kernel || '');
  const needsRebootConsent = $derived(headersMissing && selectedEngine === 'kernel');

  function parseSemVerTuple(raw: string | undefined): [number, number, number] {
    const m = (raw ?? '').trim().replace(/^v/, '').match(/^(\d+)\.(\d+)\.(\d+)/);
    if (!m) return [0, 0, 0];
    return [Number(m[1]), Number(m[2]), Number(m[3])];
  }

  const agentSupportsPullSetup = $derived.by(() => {
    const [maj, min] = parseSemVerTuple(node?.agent_version);
    return maj > 1 || (maj === 1 && min >= 4);
  });

  const usedPorts = $derived(
    (node?.interfaces ?? []).map((x) => x.listen_port).filter((p) => p > 0)
  );

  $effect(() => {
    if (!open || !node) {
      plan = null;
      error = '';
      return;
    }
    ifaceName = hasExistingIfaces ? 'awg-31' : 'awg0';
    listenPort = pickRandomPort(usedPorts);
    subnetPrefix = hasExistingIfaces ? '10.9.31' : '10.8.1';
    i1 = '';
    allowedSourcesInput = '';
    selectedEngine = headersMissing || node.engine === 'userspace' ? 'userspace' : 'kernel';
    confirmKernelReboot = false;
    plan = null;
    error = '';
  });

  async function deployViaAgent(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!node) return;
    busyAgent = true;
    error = '';
    try {
      const allowedSources = allowedSourcesInput
        .split(/[\s,]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      const res = await api.setupNodeAWG(node.id, {
        mode: 'parallel',
        engine: selectedEngine,
        upgrade_kernel_and_reboot: needsRebootConsent && confirmKernelReboot,
        interface_name: ifaceName.trim() || 'awg0',
        listen_port: Number(listenPort) || 0,
        subnet_prefix: subnetPrefix.trim() || '10.8.1',
        i1: i1.trim(),
        allowed_sources: allowedSources.length > 0 ? allowedSources : undefined,
      });
      app.toast(
        ru
          ? `Установка AmneziaWG 3.1+ (${res.interface_name} :${res.listen_port}/udp) запущена на сервере`
          : `AmneziaWG 3.1+ setup (${res.interface_name} :${res.listen_port}/udp) queued on server`,
        'info'
      );
      onstarted({ targetGen: res.desired_generation, ifaceName: res.interface_name, port: res.listen_port });
      onclose();
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Failed to queue AWG setup';
    } finally {
      busyAgent = false;
    }
  }

  async function generateScript(): Promise<void> {
    if (!node) return;
    busyScript = true;
    error = '';
    try {
      plan = await api.awg31UpgradeScript(node.id, {
        mode: 'parallel',
        engine: selectedEngine,
        upgrade_kernel_and_reboot: needsRebootConsent && confirmKernelReboot,
        interface_name: ifaceName.trim() || 'awg0',
        listen_port: Number(listenPort) || 0,
        subnet_prefix: subnetPrefix.trim() || '10.8.1',
        i1: i1.trim(),
      });
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Failed to generate script';
    } finally {
      busyScript = false;
    }
  }

  async function copy(text: string): Promise<void> {
    if (await copyText(text)) app.toast(app.t('copied'));
  }
</script>

<ModalSheet
  {open}
  title={`${node?.name ?? ''} · ${ru ? 'Развернуть AmneziaWG 3.1+ Mode A' : 'Deploy AmneziaWG 3.1+ Mode A'}`}
  {onclose}
>
  {#if node}
    <form class="stack" style="gap:14px" onsubmit={deployViaAgent}>
      <p class="muted" style="margin:0;font-size:12.5px;line-height:1.45">
        {ru
          ? 'Nezia установит AmneziaWG 3.1+ (Kernel DKMS или Userspace amneziawg-go), создаст приватный ключ прямо на VDS (ключ не покидает сервер), сгенерирует уникальные параметры AWG 3.1+ Mode A (HeaderProtectionKey, рандомизированные S1–S4, ContentPaddingAddition, I1–I5, MTU 1340, nftables + MSS) и автоматически зарегистрирует интерфейс.'
          : 'Nezia installs AmneziaWG 3.1+ (Kernel DKMS or Userspace amneziawg-go), generates the server private key directly on the VDS (never leaving the host), applies randomized AWG 3.1+ Mode A parameters (HeaderProtectionKey, per-node S1–S4, ContentPaddingAddition, I1–I5, MTU 1340, nftables + MSS), and registers the interface automatically.'}
      </p>

      {#if !agentSupportsPullSetup}
        <div class="alert-warn">
          <span style="display:inline-flex;margin-top:1px"><Icon name="warn" size={14} /></span>
          <span>
            {ru
              ? `На этом узле агент v${node.agent_version || '—'}. Автоустановка без SSH доступна начиная с nezia-agent v1.4.0 — обновите агента в «Настройки → Обновления» или используйте SSH-скрипт ниже.`
              : `This node runs agent v${node.agent_version || '—'}. Zero-SSH agent setup requires nezia-agent v1.4.0+ — upgrade the agent in Settings → Updates or use the SSH script below.`}
          </span>
        </div>
      {/if}

      {#if headersMissing}
        <div class="alert-warn" style="align-items:flex-start">
          <span style="display:inline-flex;margin-top:2px"><Icon name="warn" size={15} /></span>
          <div class="stack" style="gap:4px">
            <strong style="font-size:12.5px">
              {ru
                ? `Заголовки для текущего ядра (${runningKernel || 'текущего'}) отсутствуют в репозиториях ОС`
                : `Kernel headers for running kernel (${runningKernel || 'current'}) are not available in apt mirrors`}
            </strong>
            <span style="font-size:12px;line-height:1.45">
              {ru
                ? 'Сборка DKMS-модуля без обновления ядра невозможна. Выберите один из двух вариантов ниже: быстрый Userspace без перезагрузки (рекомендуется) или обновление ядра с перезагрузкой VDS.'
                : 'Building the DKMS kernel module requires matching headers. Choose either instant Userspace (no reboot, recommended) or an explicit kernel upgrade + VDS reboot below.'}
              {#if candidateKernel}
                {' '}({ru ? 'новое ядро' : 'candidate'}: <code class="mono">{candidateKernel}</code>)
              {/if}
            </span>
          </div>
        </div>
      {/if}

      <div class="row" style="gap:4px">
        <span class="muted" style="font-size:12px;font-weight:600">{ru ? 'Движок AmneziaWG' : 'AmneziaWG Engine'}</span>
        <HelpTip topic="awg_engine" />
      </div>
      <div class="eng-grid">
        <button
          type="button"
          class={['eng-card', { active: selectedEngine === 'userspace' }]}
          onclick={() => { selectedEngine = 'userspace'; confirmKernelReboot = false; }}
        >
          <strong style="font-size:12.5px">
            ⚡ {ru ? 'Userspace (amneziawg-go 3.1+)' : 'Userspace (amneziawg-go 3.1+)'}
          </strong>
          <span class="muted" style="font-size:11.5px;line-height:1.35">
            {ru
              ? 'Без заголовков ядра и без перезагрузки (~30с). Полный AWG 3.1+ Mode A, Split/Roam/Mesh/Amnis.'
              : 'Zero kernel headers, zero reboot (~30s). Full AWG 3.1+ Mode A, Split/Roam/Mesh/Amnis.'}
          </span>
        </button>
        <button
          type="button"
          class={['eng-card', { active: selectedEngine === 'kernel' }]}
          onclick={() => (selectedEngine = 'kernel')}
        >
          <strong style="font-size:12.5px">
            🛡 {ru ? 'Kernel DKMS (модуль ядра)' : 'Kernel DKMS (native module)'}
          </strong>
          <span class="muted" style="font-size:11.5px;line-height:1.35">
            {headersMissing
              ? ru
                ? 'Потребует обновления ядра и перезагрузки VDS (~30–60с простоя) перед сборкой DKMS.'
                : 'Requires kernel upgrade & VDS reboot (~30–60s downtime) before DKMS build.'
              : ru
                ? 'Максимальная пропускная способность в ядре Linux (сборка DKMS ~2–4 мин).'
                : 'Maximum in-kernel throughput (DKMS build takes ~2–4 min).'}
          </span>
        </button>
      </div>

      {#if needsRebootConsent}
        <label class="reboot-consent">
          <input type="checkbox" bind:checked={confirmKernelReboot} />
          <span style="font-size:12px;line-height:1.4">
            {ru
              ? 'Я подтверждаю установку нового ядра и автоматическую перезагрузку VDS (~30–60с простоя). После перезагрузки агент автоматически соберёт DKMS и поднимет интерфейс.'
              : 'I confirm installing the latest kernel and rebooting this VDS (~30–60s downtime). After reboot, the agent will automatically compile DKMS and bring up the interface.'}
          </span>
        </label>
      {/if}

      {#if error}
        <div class="alert-warn" style="color:var(--err);background:var(--err-soft);border-color:rgba(239,68,68,0.3)">
          <Icon name="warn" size={14} />
          <span>{error}</span>
        </div>
      {/if}

      <div class="grid-3">
        <div class="field">
          <label for="awg-iface">{ru ? 'Интерфейс' : 'Interface'}</label>
          <input id="awg-iface" class="input mono" bind:value={ifaceName} required />
        </div>
        <div class="field">
          <label for="awg-port">UDP Port <HelpTip topic="awg_port_cps" /></label>
          <div class="row" style="gap:6px">
            <input id="awg-port" class="input mono" type="number" min="443" max="65535" bind:value={listenPort} required />
            <button
              type="button"
              class="btn btn-sm"
              title={ru ? 'UDP 443 + QUIC 1200+ Б (если 443 свободен)' : 'UDP 443 + QUIC 1200+ B (when 443 is free)'}
              onclick={() => (listenPort = 443)}
            >
              443
            </button>
            <button
              type="button"
              class="btn btn-sm"
              title={ru ? 'Случайный свободный порт (30000–60000) + DTLS/STUN' : 'Random free port (30000–60000) + DTLS/STUN'}
              onclick={() => (listenPort = pickRandomPort(usedPorts))}
            >
              🎲
            </button>
          </div>
        </div>
        <div class="field">
          <label for="awg-sub">{ru ? 'Подсеть (10.x.y)' : 'Subnet (10.x.y)'}</label>
          <input id="awg-sub" class="input mono" bind:value={subnetPrefix} required />
        </div>
      </div>

      <div class="surface stack" style="gap:8px;padding:10px 12px">
        <strong style="font-size:12.5px">
          {ru ? 'I1 (CPS-мимикрия, офлайн-генератор RFC)' : 'I1 (CPS protocol mimicry, built-in RFC generator)'}
          <HelpTip topic="cps_sni" />
        </strong>
        <CpsGeneratorBar {listenPort} ongenerated={(val) => (i1 = val)} />
        <p class="muted" style="margin:0;font-size:11.5px;line-height:1.45">
          {ru
            ? 'UDP 443 → QUIC v1 (1200–1248 Б); случайный порт → DTLS/STUN. Если оставить поле пустым, Nezia автоматически сгенерирует оптимальный CPS под выбранный порт.'
            : 'UDP 443 → QUIC v1 (1200–1248 B); random port → DTLS/STUN. Leaving this empty auto-generates the optimal CPS packet for the selected port.'}
        </p>
        <input id="awg-i1" class="input mono" bind:value={i1} placeholder={ru ? 'Авто (под выбранный UDP-порт)' : 'Auto (matched to UDP port)'} />
      </div>

      <details class="surface" style="padding:9px 11px">
        <summary class="muted" style="font-size:12px;cursor:pointer">
          🛡 {ru ? 'Stealth Source-IP ACL (опционально — для Exit-узлов)' : 'Stealth Source-IP ACL (optional — for Exit nodes)'}
          <HelpTip topic="stealth_acl" />
        </summary>
        <div class="field" style="margin-top:8px">
          <input
            class="input mono"
            bind:value={allowedSourcesInput}
            placeholder="198.51.100.10/32, 203.0.113.0/24"
          />
          <span class="field-hint">
            {ru
              ? 'Если указать IP/CIDR, UDP-порт будет принимать пакеты ТОЛЬКО с них (все остальные дропаются в table inet nezia_input).'
              : 'When specified, the UDP port accepts packets ONLY from these IPs/CIDRs (all others dropped by table inet nezia_input).'}
          </span>
        </div>
      </details>

      <div class="surface muted" style="font-size:11.5px;padding:8px 10px">
        <Icon name="clock" size={12} />
        {ru
          ? ' На чистой VDS сборка DKMS-модуля ядра занимает 2–4 минуты (для хостов ≤ 1.5 ГБ RAM автоматически создастся 1 ГБ swap). Прогресс отобразится прямо на карточке узла.'
          : ' Building the kernel DKMS module on a fresh VDS takes 2–4 minutes (1 GB swap is auto-created on ≤ 1.5 GB RAM hosts). Live status will appear on the node card.'}
      </div>

      <div class="row-between" style="flex-wrap:wrap;gap:8px">
        <button type="button" class="btn btn-sm" disabled={busyScript || busyAgent} onclick={() => void generateScript()}>
          <Icon name="terminal" size={13} />
          {busyScript ? (ru ? 'Генерация…' : 'Generating…') : ru ? 'Показать SSH-скрипт' : 'Show SSH Script'}
        </button>
        <div class="row" style="gap:8px">
          <button type="button" class="btn" onclick={onclose}>{app.t('cancel')}</button>
          <button
            type="submit"
            class="btn btn-primary"
            disabled={busyAgent || !agentSupportsPullSetup || (needsRebootConsent && !confirmKernelReboot)}
          >
            <Icon name="download" size={14} />
            {busyAgent
              ? ru ? 'Запускаем…' : 'Starting…'
              : needsRebootConsent
                ? ru ? 'Обновить ядро, перезагрузить и развернуть' : 'Upgrade Kernel, Reboot & Deploy'
                : ru ? 'Развернуть через агента' : 'Deploy via Agent'}
          </button>
        </div>
      </div>

      {#if plan}
        <div class="stack" style="gap:8px;padding-top:8px;border-top:1px solid var(--border)">
          <div class="row-between">
            <strong style="font-size:12.5px">{ru ? 'Или выполните вручную по SSH:' : 'Or run manually over SSH:'}</strong>
            <button type="button" class="btn btn-sm btn-primary" onclick={() => copy(plan!.script)}>
              <Icon name="copy" size={12} />
              {app.t('copy')}
            </button>
          </div>
          <pre class="code-box" style="max-height:200px;overflow:auto">{plan.script}</pre>
        </div>
      {/if}
    </form>
  {/if}
</ModalSheet>

<style>
  .grid-3 {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
    gap: 10px;
  }
  .eng-grid {
    display: grid;
    grid-template-columns: 1fr;
    gap: 8px;
  }
  @media (min-width: 520px) {
    .eng-grid {
      grid-template-columns: 1fr 1fr;
    }
  }
  .eng-card {
    text-align: left;
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    cursor: pointer;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .eng-card:hover { border-color: var(--border-strong); background: var(--bg-hover); }
  .eng-card.active { border-color: var(--accent); background: var(--accent-soft); }
  .reboot-consent {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 9px 11px;
    border-radius: 9px;
    border: 1px solid rgba(245, 158, 11, 0.45);
    background: rgba(245, 158, 11, 0.1);
    cursor: pointer;
  }
</style>
