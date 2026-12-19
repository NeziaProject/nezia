<script lang="ts">
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { PeerDetailResponse, RelayForward } from '../lib/types';
  import Icon from './Icon.svelte';

  interface Props {
    detail: PeerDetailResponse;
    relays: RelayForward[];
    shareUrl: string;
    cidrs: string;
    busy: boolean;
    onchangecidrs: (val: string) => void;
    onsavecidrs: () => void;
    onissuelink: () => void;
  }

  let { detail, relays, shareUrl, cidrs, busy, onchangecidrs, onsavecidrs, onissuelink }: Props = $props();

  const nodeRelays = $derived(
    relays.filter((r) => r.enabled && r.target_node_id === detail.peer.node_id)
  );
  const primaryRelay = $derived(
    nodeRelays.find((r) => r.is_default) ?? nodeRelays[0] ?? null
  );
  const primaryRelayEndpoint = $derived(
    primaryRelay ? `${primaryRelay.listen_host}:${primaryRelay.listen_port}` : ''
  );

  const setCmd = $derived.by(() => {
    if (!detail.vpn_uri) return '';
    return primaryRelayEndpoint
      ? `amnis vpn set '${detail.vpn_uri}' --relay ${primaryRelayEndpoint}`
      : `amnis vpn set '${detail.vpn_uri}'`;
  });

  const subCmd = $derived(shareUrl ? `amnis vpn add '${shareUrl}'` : '');

  const failoverCmd = $derived(
    primaryRelayEndpoint
      ? `amnis vpn relay set ${primaryRelayEndpoint}\namnis vpn failover set --mode relay_fallback --auto-failback`
      : ''
  );

  const s2sCommands = $derived.by(() => {
    const parts = cidrs
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);
    return parts.map((c) => `amnis route add ${c} --comment "nezia-s2s"`);
  });

  async function copy(text: string): Promise<void> {
    if (text && (await copyText(text))) {
      app.toast(app.t('copied'));
    }
  }
</script>

<div class="stack" style="gap:12px">
  <div class="surface row-between" style="font-size:12px">
    <span class="muted">{app.t('amnis_hint')}</span>
    <span class="badge badge-accent mono">
      MTU {detail.peer.device_type === 'router' ? 1340 : 1380} · KA 25s
    </span>
  </div>

  {#if setCmd}
    <div class="card stack" style="background:var(--bg-elevated);gap:8px">
      <div class="row-between">
        <strong style="font-size:12.5px">{app.t('amnis_set_title')}</strong>
        <button type="button" class="btn btn-sm" onclick={() => copy(setCmd)}>
          <Icon name="copy" size={13} />
          {app.t('copy')}
        </button>
      </div>
      <pre class="code-box">{setCmd}</pre>
    </div>
  {/if}

  <div class="card stack" style="background:var(--bg-elevated);gap:8px">
    <div class="row-between">
      <strong style="font-size:12.5px">{app.t('amnis_sub_title')}</strong>
      {#if subCmd}
        <button type="button" class="btn btn-sm" onclick={() => copy(subCmd)}>
          <Icon name="copy" size={13} />
          {app.t('copy')}
        </button>
      {:else}
        <button type="button" class="btn btn-sm btn-primary" disabled={busy} onclick={onissuelink}>
          {app.t('issue_link')}
        </button>
      {/if}
    </div>
    {#if subCmd}
      <pre class="code-box">{subCmd}</pre>
    {:else}
      <span class="field-hint">
        {app.lang === 'ru'
          ? 'Выпустите /sub-ссылку, чтобы роутер мог автоматически подтягивать новые релеи и маршруты по ETag.'
          : 'Issue a /sub link so your Amnis router can sync relay failover endpoints & routes via ETag.'}
      </span>
    {/if}
  </div>

  {#if failoverCmd}
    <div class="card stack" style="background:var(--bg-elevated);gap:8px">
      <div class="row-between">
        <strong style="font-size:12.5px">{app.t('amnis_failover_title')}</strong>
        <button type="button" class="btn btn-sm" onclick={() => copy(failoverCmd)}>
          <Icon name="copy" size={13} />
          {app.t('copy')}
        </button>
      </div>
      <pre class="code-box">{failoverCmd}</pre>
    </div>
  {/if}

  <div class="card stack" style="background:var(--bg-elevated);gap:8px">
    <strong style="font-size:12.5px">{app.t('amnis_s2s_title')}</strong>
    <span class="field-hint">{app.t('amnis_s2s_hint')}</span>
    <div class="row">
      <input
        class="input mono"
        value={cidrs}
        oninput={(e) => onchangecidrs((e.currentTarget as HTMLInputElement).value)}
        placeholder="192.168.1.0/24, 10.50.0.0/16"
      />
      <button type="button" class="btn btn-primary btn-sm" disabled={busy} onclick={onsavecidrs}>
        {app.t('save')}
      </button>
    </div>
    {#if s2sCommands.length > 0}
      <div class="row-between">
        <span class="field-hint">AMNIS_S2S CLI:</span>
        <button type="button" class="btn btn-sm" onclick={() => copy(s2sCommands.join('\n'))}>
          <Icon name="copy" size={13} />
          {app.t('copy')}
        </button>
      </div>
      <pre class="code-box">{s2sCommands.join('\n')}</pre>
    {/if}
  </div>
</div>
