<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { NodeItem } from '../lib/types';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    open: boolean;
    nodes: NodeItem[];
    onclose: () => void;
    oncreated: () => void;
  }

  let { open, nodes, onclose, oncreated }: Props = $props();

  const ulmCatalog = [
    { id: 'amnis-ai-dev', label: 'AI & Dev' },
    { id: 'amnis-dev-tools', label: 'Cloud / DevTools' },
    { id: 'amnis-youtube', label: 'YouTube' },
    { id: 'amnis-telegram', label: 'Telegram' },
    { id: 'amnis-music', label: 'Music' },
  ];

  function pickRandomRelayPort(): number {
    const buf = new Uint32Array(1);
    crypto.getRandomValues(buf);
    return 30000 + (buf[0]! % 30001);
  }

  let mode = $state<'relay' | 'smart_entry'>('relay');
  let targetNodeId = $state('');
  let relayNodeId = $state('');
  let protocol = $state<'udp' | 'tcp'>('udp');
  let listenHost = $state('');
  let listenPort = $state(pickRandomRelayPort());
  let targetPort = $state(443);
  let label = $state('RU Relay');
  let region = $state('RU');
  let selectedLists = $state<string[]>(['amnis-ai-dev', 'amnis-dev-tools', 'amnis-youtube', 'amnis-telegram']);
  let scriptText = $state('');
  let ulmUrl = $state('');
  let busy = $state(false);

  $effect(() => {
    if (open && !targetNodeId && nodes.length > 0) {
      const target = nodes.find((n) => n.role === 'exit') ?? nodes.find((n) => n.role !== 'relay') ?? nodes[0];
      targetNodeId = target?.id ?? '';
      const epPort = Number((target?.endpoint ?? '').split(':')[1]);
      if (Number.isFinite(epPort) && epPort > 0 && epPort <= 65535) {
        targetPort = epPort;
        listenPort = epPort;
      }
    }
  });

  function toggleList(id: string): void {
    if (selectedLists.includes(id)) {
      selectedLists = selectedLists.filter((x) => x !== id);
    } else {
      selectedLists = [...selectedLists, id];
    }
  }

  function extractTargetEndpoint(): { host: string; port: number } {
    const target = nodes.find((n) => n.id === targetNodeId);
    const ep = (target?.endpoint ?? '').trim();
    const [host = '', portStr = ''] = ep.split(':');
    const parsedPort = Number(portStr);
    return {
      host,
      port: Number.isFinite(parsedPort) && parsedPort > 0 ? parsedPort : Number(targetPort),
    };
  }

  async function submit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    busy = true;
    try {
      await api.createRelay({
        target_node_id: targetNodeId,
        relay_node_id: relayNodeId || undefined,
        protocol,
        listen_host: listenHost.trim(),
        listen_port: Number(listenPort),
        target_port: Number(targetPort),
        label: label.trim(),
        region: region.trim(),
      });
      app.toast(app.t('saved'));
      oncreated();
      onclose();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function generateScript(): Promise<void> {
    const { host, port } = extractTargetEndpoint();
    if (!host) {
      app.toast('Target node endpoint is required', 'err');
      return;
    }
    try {
      if (mode === 'smart_entry') {
        const res = await api.smartEntryScript({
          exit_host: host,
          exit_port: port,
          list_ids: selectedLists,
        });
        scriptText = res.script;
        ulmUrl = res.ulm_feed_url;
      } else {
        const res = await api.relayScript({
          protocol,
          listen_port: Number(listenPort),
          target_host: host,
          target_port: Number(targetPort),
        });
        scriptText = res.script;
        ulmUrl = res.ulm_feed_url;
      }
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    }
  }
</script>

<ModalSheet {open} title={app.t('add_relay')} {onclose}>
  <div class="stack" style="gap:14px">
    <div class="seg-control">
      <button type="button" class={['seg-option', { active: mode === 'relay' }]} onclick={() => { mode = 'relay'; scriptText = ''; }}>
        {app.t('mode_l4_relay')}
      </button>
      <button type="button" class={['seg-option', { active: mode === 'smart_entry' }]} onclick={() => { mode = 'smart_entry'; scriptText = ''; }}>
        {app.t('mode_smart_entry')}
      </button>
    </div>

    {#if mode === 'relay'}
      <form class="stack" onsubmit={submit}>
        <div class="field">
          <label for="rel-label">Label</label>
          <input id="rel-label" class="input" bind:value={label} required />
        </div>
        <div class="field">
          <label for="rel-target">Target Exit/Standalone Node</label>
          <select id="rel-target" class="select" bind:value={targetNodeId} required>
            {#each nodes.filter((n) => n.role !== 'relay') as n (n.id)}
              <option value={n.id}>{n.name} ({n.endpoint || n.role})</option>
            {/each}
          </select>
        </div>
        <div class="field">
          <label for="rel-node">Managed Relay Node (optional)</label>
          <select id="rel-node" class="select" bind:value={relayNodeId}>
            <option value="">Unmanaged 1-liner</option>
            {#each nodes.filter((n) => n.role === 'relay' || n.role === 'entry') as n (n.id)}
              <option value={n.id}>{n.name}</option>
            {/each}
          </select>
        </div>
        <div class="row">
          <div class="field" style="flex:2">
            <label for="rel-host">Relay Public Host/IP</label>
            <input id="rel-host" class="input mono" bind:value={listenHost} required placeholder="198.51.100.20" />
          </div>
          <div class="field" style="flex:1">
            <label for="rel-proto">Proto</label>
            <select id="rel-proto" class="select" bind:value={protocol}>
              <option value="udp">UDP</option>
              <option value="tcp">TCP</option>
            </select>
          </div>
        </div>
        <div class="row">
          <div class="field" style="flex:1">
            <label for="rel-lp">Listen Port</label>
            <input id="rel-lp" class="input mono" type="number" bind:value={listenPort} min="1" max="65535" />
          </div>
          <div class="field" style="flex:1">
            <label for="rel-tp">Target Port</label>
            <input id="rel-tp" class="input mono" type="number" bind:value={targetPort} min="1" max="65535" />
          </div>
          <div class="field" style="flex:1">
            <label for="rel-reg">Region</label>
            <input id="rel-reg" class="input" bind:value={region} />
          </div>
        </div>

        <div class="row-between">
          <button type="button" class="btn btn-sm" onclick={generateScript}>{app.t('relay_script')}</button>
          <div class="row">
            <button type="button" class="btn" onclick={onclose}>{app.t('cancel')}</button>
            <button type="submit" class="btn btn-primary" disabled={busy}>{app.t('create')}</button>
          </div>
        </div>
      </form>
    {:else}
      <div class="stack" style="gap:12px">
        <div class="field">
          <label for="se-target">Target Exit Node</label>
          <select id="se-target" class="select" bind:value={targetNodeId} required>
            {#each nodes.filter((n) => n.role !== 'relay') as n (n.id)}
              <option value={n.id}>{n.name} ({n.endpoint || n.role})</option>
            {/each}
          </select>
        </div>

        <div class="field">
          <span>{app.t('ulm_lists_label')}</span>
          <div class="pills">
            {#each ulmCatalog as item (item.id)}
              <button
                type="button"
                class={['pill', { active: selectedLists.includes(item.id) }]}
                onclick={() => toggleList(item.id)}
              >
                {item.label}
              </button>
            {/each}
          </div>
        </div>

        <div class="row-between">
          <button type="button" class="btn btn-primary" onclick={generateScript}>
            <Icon name="terminal" size={14} />
            {app.t('ulm_generate')}
          </button>
          <button type="button" class="btn" onclick={onclose}>{app.t('cancel')}</button>
        </div>
      </div>
    {/if}

    {#if scriptText}
      <div class="stack">
        <pre class="code-box">{scriptText}</pre>
        <div class="row-between muted" style="font-size:11.5px">
          <span class="mono">ULM 2.0: {ulmUrl}</span>
          <button
            type="button"
            class="btn btn-sm"
            onclick={async () => {
              if (await copyText(scriptText)) app.toast(app.t('copied'));
            }}
          >
            <Icon name="copy" size={13} />
            {app.t('copy')}
          </button>
        </div>
      </div>
    {/if}
  </div>
</ModalSheet>
