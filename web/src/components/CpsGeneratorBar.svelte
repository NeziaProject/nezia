<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';

  interface Props {
    ongenerated: (i1: string) => void;
    compact?: boolean;
  }

  let { ongenerated, compact = false }: Props = $props();

  let preset = $state<'quic' | 'dtls' | 'dns' | 'stun'>('quic');
  let sni = $state('www.google.com');
  let busy = $state(false);
  let lastBytes = $state(0);

  const ru = $derived(app.lang === 'ru');
  const needsSNI = $derived(preset !== 'stun');

  async function generate(): Promise<void> {
    busy = true;
    try {
      const res = await api.generateCPS(preset, needsSNI ? sni.trim() || 'www.google.com' : '');
      lastBytes = res.bytes;
      ongenerated(res.i1);
      app.toast(
        ru ? `CPS ${res.preset.toUpperCase()} сгенерирован (${res.bytes} Б)` : `CPS ${res.preset.toUpperCase()} generated (${res.bytes} B)`,
        'ok'
      );
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'CPS generation failed', 'err');
    } finally {
      busy = false;
    }
  }
</script>

<div class={['cps-bar', { compact }]}>
  <select class="select cps-sel" aria-label="CPS preset" bind:value={preset}>
    <option value="quic">QUIC v1 (RFC 9000/9001)</option>
    <option value="dtls">DTLS 1.2 (RFC 6347)</option>
    <option value="dns">DNS Query (RFC 1035)</option>
    <option value="stun">STUN Binding (RFC 5389)</option>
  </select>
  {#if needsSNI}
    <input
      class="input mono cps-sni"
      bind:value={sni}
      list="nezia-cps-sni-list"
      placeholder="www.google.com"
      aria-label="SNI hostname"
    />
    <datalist id="nezia-cps-sni-list">
      <option value="www.google.com"></option>
      <option value="cloudflare.com"></option>
      <option value="vk.com"></option>
      <option value="yandex.ru"></option>
    </datalist>
  {/if}
  <button type="button" class="btn btn-sm" disabled={busy} onclick={() => void generate()}>
    🎲 {busy ? '…' : ru ? 'Сгенерировать CPS' : 'Generate CPS'}
  </button>
  {#if lastBytes > 0}
    <span class="mono subtle" style="font-size:11px">{lastBytes} B</span>
  {/if}
</div>

<style>
  .cps-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .cps-sel {
    width: auto;
    min-width: 155px;
    font-size: 12px;
    padding: 5px 8px;
  }
  .cps-sni {
    flex: 1;
    min-width: 130px;
    font-size: 12px;
    padding: 5px 8px;
  }
  .compact .cps-sel {
    min-width: 130px;
  }
</style>
