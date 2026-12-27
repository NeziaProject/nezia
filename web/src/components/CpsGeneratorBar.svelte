<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';

  interface Props {
    ongenerated: (i1: string) => void;
    listenPort?: number;
    compact?: boolean;
  }

  let { ongenerated, listenPort, compact = false }: Props = $props();

  let preset = $state<'quic' | 'dtls' | 'dns' | 'stun'>('dtls');
  let presetTouched = $state(false);
  let sni = $state('');
  let busy = $state(false);
  let lastBytes = $state(0);
  let warning = $state('');

  const ru = $derived(app.lang === 'ru');
  const needsSNI = $derived(preset !== 'stun');

  $effect(() => {
    if (!presetTouched && listenPort !== undefined) {
      preset = listenPort === 443 ? 'quic' : 'dtls';
    }
  });

  const ruSniHint = $derived.by(() => {
    const h = sni.trim().toLowerCase().replace(/\.$/, '');
    if (!needsSNI || !h) return false;
    return (
      h.endsWith('.ru') ||
      h.endsWith('.рф') ||
      h.endsWith('.xn--p1ai') ||
      ['ya.ru', 'vk.com', 'dzen.ru', 'ok.ru', 'mail.ru', 'gosuslugi.ru', 'yandex.ru'].some(
        (d) => h === d || h.endsWith('.' + d)
      )
    );
  });

  const portMismatchHint = $derived(
    preset === 'quic' && listenPort !== undefined && listenPort > 0 && listenPort !== 443
  );

  async function generate(): Promise<void> {
    busy = true;
    warning = '';
    try {
      const res = await api.generateCPS(preset, needsSNI ? sni.trim() : '');
      lastBytes = res.bytes;
      warning = res.warning ?? '';
      if (res.sni && !sni.trim()) sni = res.sni;
      ongenerated(res.i1);
      app.toast(
        ru
          ? `CPS ${res.preset.toUpperCase()} сгенерирован (${res.bytes} Б)`
          : `CPS ${res.preset.toUpperCase()} generated (${res.bytes} B)`,
        res.warning ? 'info' : 'ok'
      );
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'CPS generation failed', 'err');
    } finally {
      busy = false;
    }
  }
</script>

<div class="cps-wrap">
  <div class={['cps-bar', { compact }]}>
    <select
      class="select cps-sel"
      aria-label="CPS preset"
      bind:value={preset}
      onchange={() => (presetTouched = true)}
    >
      <option value="quic">QUIC v1 (UDP 443, 1200+ B)</option>
      <option value="dtls">DTLS 1.2 (Random UDP)</option>
      <option value="stun">STUN Binding (Random UDP)</option>
      <option value="dns">DNS Query (RFC 1035)</option>
    </select>
    {#if needsSNI}
      <input
        class="input mono cps-sni"
        bind:value={sni}
        list="nezia-cps-sni-list"
        placeholder={ru ? 'Авто (случайный глобальный SNI)' : 'Auto (random neutral HTTP/3 SNI)'}
        aria-label="SNI hostname"
      />
      <datalist id="nezia-cps-sni-list">
        <option value="cloudflare.com"></option>
        <option value="www.microsoft.com"></option>
        <option value="www.apple.com"></option>
        <option value="cdn.jsdelivr.net"></option>
        <option value="www.mozilla.org"></option>
      </datalist>
    {/if}
    <button type="button" class="btn btn-sm" disabled={busy} onclick={() => void generate()}>
      🎲 {busy ? '…' : ru ? 'Сгенерировать CPS' : 'Generate CPS'}
    </button>
    {#if lastBytes > 0}
      <span class="mono subtle" style="font-size:11px">{lastBytes} B</span>
    {/if}
  </div>
  {#if ruSniHint || warning}
    <div class="cps-warn">
      ⚠ {warning ||
        (ru
          ? 'Не используйте российские домены (.ru/vk.com/yandex.ru) в качестве SNI на зарубежных VDS — выберите нейтральный глобальный HTTP/3 домен.'
          : 'Avoid Russian domestic domains (.ru/vk.com/yandex.ru) as SNI on foreign VDS nodes — use a neutral global HTTP/3 domain.')}
    </div>
  {:else if portMismatchHint}
    <div class="cps-warn">
      ⚠ {ru
        ? `QUIC на нестандартном порту :${listenPort} — DPI-признак. Используйте UDP 443 для QUIC либо DTLS/STUN для случайного порта.`
        : `QUIC on non-443 port :${listenPort} is a DPI red flag. Use UDP 443 for QUIC or DTLS/STUN for random high ports.`}
    </div>
  {/if}
</div>

<style>
  .cps-wrap {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .cps-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .cps-sel {
    width: auto;
    min-width: 170px;
    font-size: 12px;
    padding: 5px 8px;
  }
  .cps-sni {
    flex: 1;
    min-width: 140px;
    font-size: 12px;
    padding: 5px 8px;
  }
  .compact .cps-sel {
    min-width: 145px;
  }
  .cps-warn {
    font-size: 11.5px;
    line-height: 1.4;
    color: var(--warn);
    background: var(--warn-soft);
    border: 1px solid rgba(245, 158, 11, 0.3);
    border-radius: 7px;
    padding: 6px 9px;
  }
</style>
