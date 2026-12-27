<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type { ExternalListSpec, ULMPreviewResult } from '../lib/types';
  import Icon from './Icon.svelte';

  interface Props {
    onadd: (item: ExternalListSpec) => void;
    oncancel: () => void;
  }

  let { onadd, oncancel }: Props = $props();

  let name = $state('');
  let url = $state('');
  let routeId = $state(1);
  let preview = $state<ULMPreviewResult | null>(null);
  let busyPreview = $state(false);
  let previewErr = $state('');

  const ru = $derived(app.lang === 'ru');

  async function runPreview(): Promise<void> {
    if (!url.trim()) return;
    busyPreview = true;
    previewErr = '';
    preview = null;
    try {
      const res = await api.previewULMList(url.trim());
      preview = res;
      if (res.normalized_url) url = res.normalized_url;
    } catch (err) {
      previewErr = err instanceof ApiError ? err.message : 'Preview failed';
    } finally {
      busyPreview = false;
    }
  }

  function submit(e: SubmitEvent): void {
    e.preventDefault();
    if (!url.trim()) return;
    const slug = (name.trim() || 'custom')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-|-$/g, '')
      .slice(0, 24);
    onadd({
      id: `${slug || 'list'}-${Date.now().toString(36).slice(-4)}`,
      name: name.trim() || url.trim().split('/').pop() || 'External List',
      url: url.trim(),
      route_id: routeId,
      enabled: true,
    });
  }
</script>

<form class="surface stack" style="gap:10px;padding:12px" onsubmit={submit}>
  <div class="grid-2">
    <div class="field">
      <label for="ext-name">{ru ? 'Название списка' : 'List Name'}</label>
      <input id="ext-name" class="input" bind:value={name} placeholder="My Community List" />
    </div>
    <div class="field">
      <label for="ext-route">{ru ? 'Маршрут' : 'Route'}</label>
      <select id="ext-route" class="select" bind:value={routeId}>
        <option value={1}>{ru ? 'Через VPN (Exit Backbone)' : 'Through VPN (Exit Backbone)'}</option>
        <option value={0}>{ru ? 'Напрямую (Direct Bypass)' : 'Direct Bypass (WAN)'}</option>
      </select>
    </div>
  </div>

  <div class="field">
    <label for="ext-url">HTTPS URL (plain, hosts, AdBlock, dnsmasq, v2fly, Clash, JSON, GitHub blob)</label>
    <div class="row" style="gap:6px;flex-wrap:wrap">
      <input
        id="ext-url"
        class="input mono"
        style="flex:1 1 200px;min-width:0"
        bind:value={url}
        required
        placeholder="https://raw.githubusercontent.com/..."
      />
      <button type="button" class="btn btn-sm" disabled={busyPreview || !url.trim()} onclick={() => void runPreview()}>
        <Icon name="search" size={12} />
        {busyPreview ? (ru ? 'Проверка…' : 'Checking…') : ru ? 'Превью' : 'Preview'}
      </button>
    </div>
  </div>

  {#if previewErr}
    <div class="alert-warn" style="color:var(--err);background:var(--err-soft);border-color:rgba(239,68,68,0.3)">
      <Icon name="warn" size={13} />
      <span>{previewErr}</span>
    </div>
  {/if}

  {#if preview}
    <div class="preview-box stack" style="gap:6px">
      <div class="row" style="gap:8px;flex-wrap:wrap">
        <span class="badge badge-ok mono">{preview.domains_count} {ru ? 'доменов' : 'domains'}</span>
        <span class="badge badge-accent mono">{preview.cidrs_count} CIDR</span>
      </div>
      {#if preview.sample_domains.length > 0}
        <div class="mono muted" style="font-size:11.5px">
          {preview.sample_domains.slice(0, 6).join(', ')}
        </div>
      {/if}
      {#if preview.sample_cidrs.length > 0}
        <div class="mono subtle" style="font-size:11px">
          CIDR: {preview.sample_cidrs.slice(0, 5).join(', ')}
        </div>
      {/if}
      {#if preview.warnings?.length}
        <div style="font-size:11.5px;color:var(--warn)">{preview.warnings.join(' ')}</div>
      {/if}
    </div>
  {/if}

  <div class="row" style="justify-content:flex-end;gap:6px">
    <button type="button" class="btn btn-sm" onclick={oncancel}>{app.t('cancel')}</button>
    <button type="submit" class="btn btn-sm btn-primary" disabled={!url.trim()}>
      <Icon name="plus" size={12} />
      {ru ? 'Добавить список' : 'Add List'}
    </button>
  </div>
</form>

<style>
  .preview-box {
    padding: 8px 10px;
    border-radius: 8px;
    background: var(--bg-card);
    border: 1px solid rgba(16, 185, 129, 0.35);
  }
</style>
