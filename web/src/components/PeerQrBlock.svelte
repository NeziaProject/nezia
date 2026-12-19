<script lang="ts">
  import { buildAmneziaQrSeries, renderQrSvgDataUrl } from '../lib/amneziaQr';
  import { app } from '../lib/store.svelte';

  interface Props {
    vpnUri: string;
  }

  let { vpnUri }: Props = $props();

  let activeIdx = $state(0);
  let qrImages = $state<string[]>([]);

  const series = $derived(buildAmneziaQrSeries(vpnUri));

  $effect(() => {
    const chunks = series.chunks;
    activeIdx = 0;
    if (chunks.length === 0) {
      qrImages = [];
      return;
    }
    let cancelled = false;
    Promise.all(chunks.map((c) => renderQrSvgDataUrl(c)))
      .then((urls) => {
        if (!cancelled) qrImages = urls;
      })
      .catch(() => {
        if (!cancelled) qrImages = [];
      });
    return () => {
      cancelled = true;
    };
  });
</script>

{#if qrImages.length > 0}
  <div class="qr-card">
    <div class="qr-box">
      <img src={qrImages[activeIdx]} alt="AmneziaVPN QR code" width="220" height="220" />
    </div>
    {#if series.isMultipart}
      <div class="pills" style="justify-content:center">
        {#each series.chunks as _, i (i)}
          <button
            type="button"
            class="pill"
            class:active={activeIdx === i}
            onclick={() => (activeIdx = i)}
          >
            {app.t('qr_part')} {i + 1}/{series.chunks.length}
          </button>
        {/each}
      </div>
      <p class="muted" style="margin:0;font-size:12px;text-align:center">
        {app.t('qr_multi_hint')}
      </p>
    {/if}
  </div>
{/if}

<style>
  .qr-card {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
  }

  .qr-box {
    background: #ffffff;
    padding: 12px;
    border-radius: var(--radius-md);
    border: 1px solid var(--border);
    line-height: 0;
  }

  .qr-box img {
    display: block;
    border-radius: 4px;
  }
</style>
