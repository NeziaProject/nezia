<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { AWG31UpgradePlan, NodeItem } from '../lib/types';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    node: NodeItem | null;
    open: boolean;
    onclose: () => void;
    onstarted: (info: { targetGen: number; ifaceName: string; port: number }) => void;
  }

  let { node, open, onclose, onstarted }: Props = $props();

  let ifaceName = $state('awg0');
  let listenPort = $state(44820);
  let subnetPrefix = $state('10.9.31');
  let i1 = $state('');
  let plan = $state<AWG31UpgradePlan | null>(null);
  let busyAgent = $state(false);
  let busyScript = $state(false);
  let error = $state('');

  const ru = $derived(app.lang === 'ru');
  const hasExistingIfaces = $derived(
    Boolean((node?.interfaces && node.interfaces.length > 0) || (node?.last_audit?.instances && node.last_audit.instances.length > 0))
  );

  function parseSemVerTuple(raw: string | undefined): [number, number, number] {
    const m = (raw ?? '').trim().replace(/^v/, '').match(/^(\d+)\.(\d+)\.(\d+)/);
    if (!m) return [0, 0, 0];
    return [Number(m[1]), Number(m[2]), Number(m[3])];
  }

  const agentSupportsPullSetup = $derived.by(() => {
    const [maj, min] = parseSemVerTuple(node?.agent_version);
    return maj > 1 || (maj === 1 && min >= 4);
  });

  $effect(() => {
    if (!open || !node) {
      plan = null;
      error = '';
      return;
    }
    ifaceName = hasExistingIfaces ? 'awg-31' : 'awg0';
    listenPort = 44820;
    subnetPrefix = hasExistingIfaces ? '10.9.31' : '10.8.1';
    i1 = '';
    plan = null;
    error = '';
  });

  async function deployViaAgent(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!node) return;
    busyAgent = true;
    error = '';
    try {
      const res = await api.setupNodeAWG(node.id, {
        mode: 'parallel',
        interface_name: ifaceName.trim() || 'awg0',
        listen_port: Number(listenPort) || 44820,
        subnet_prefix: subnetPrefix.trim() || '10.8.1',
        i1: i1.trim(),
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
        interface_name: ifaceName.trim() || 'awg0',
        listen_port: Number(listenPort) || 44820,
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
          ? 'Nezia установит amneziawg-tools и DKMS-модуль ядра, создаст приватный ключ прямо на VDS (ключ не покидает сервер), включит безопасные параметры AWG 3.1+ Mode A (HeaderProtectionKey, S1–S4=12, RandomTrailers) и автоматически зарегистрирует интерфейс.'
          : 'Nezia installs amneziawg-tools and the kernel DKMS module, generates the server private key directly on the VDS (never leaving the host), applies AWG 3.1+ Mode A defaults (HeaderProtectionKey, S1–S4=12, RandomTrailers), and registers the interface automatically.'}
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
          <label for="awg-port">UDP Port</label>
          <input id="awg-port" class="input mono" type="number" min="1024" max="65535" bind:value={listenPort} required />
        </div>
        <div class="field">
          <label for="awg-sub">{ru ? 'Подсеть (10.x.y)' : 'Subnet (10.x.y)'}</label>
          <input id="awg-sub" class="input mono" bind:value={subnetPrefix} required />
        </div>
      </div>

      <div class="surface stack" style="gap:6px;padding:10px 12px">
        <div class="row-between" style="flex-wrap:wrap;gap:6px">
          <strong style="font-size:12.5px">
            {ru ? 'I1 (CPS-мимикрия, опционально)' : 'I1 (CPS protocol mimicry, optional)'}
          </strong>
          <a
            class="btn btn-sm"
            href="https://github.com/amnezia-vpn/amneziawg-tools#custom-protocol-signature-cps"
            target="_blank"
            rel="noreferrer"
          >
            <Icon name="link" size={12} />
            {ru ? 'Генератор CPS' : 'CPS Spec'}
          </a>
        </div>
        <p class="muted" style="margin:0;font-size:11.5px;line-height:1.45">
          {ru
            ? 'Можно оставить пустым для быстрого старта или вставить реальный QUIC/DNS CPS-пакет вида <b 0x...><r 32> (изменить можно позже в «Настройки → Обновления и протокол»).'
            : 'Leave empty for quick start or paste a real QUIC/DNS CPS packet like <b 0x...><r 32> (can be edited later in Settings → Updates & Protocol).'}
        </p>
        <input id="awg-i1" class="input mono" bind:value={i1} placeholder="<b 0xc000000001...><r 32>" />
      </div>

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
          <button type="submit" class="btn btn-primary" disabled={busyAgent || !agentSupportsPullSetup}>
            <Icon name="download" size={14} />
            {busyAgent
              ? ru ? 'Запускаем…' : 'Starting…'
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
</style>
