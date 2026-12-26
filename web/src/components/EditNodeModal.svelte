<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type { NodeItem } from '../lib/types';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    node: NodeItem | null;
    open: boolean;
    onclose: () => void;
    onsaved: () => void;
  }

  let { node, open, onclose, onsaved }: Props = $props();

  let name = $state('');
  let endpoint = $state('');
  let status = $state<'active' | 'draining'>('active');
  let pollInterval = $state(30);
  let safeMerge = $state(false);
  let busy = $state(false);
  let error = $state('');

  const isRu = $derived(app.lang === 'ru');

  $effect(() => {
    if (open && node) {
      name = node.name;
      endpoint = node.endpoint ?? '';
      status = node.status === 'draining' ? 'draining' : 'active';
      pollInterval = node.poll_interval_sec || 30;
      safeMerge = Boolean(node.safe_merge);
      error = '';
    }
  });

  async function submit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!node) return;
    if (!name.trim()) {
      error = isRu ? 'Укажите имя сервера' : 'Node name is required';
      return;
    }
    busy = true;
    error = '';
    try {
      await api.patchNode(node.id, {
        name: name.trim(),
        endpoint: endpoint.trim(),
        status,
        poll_interval_sec: Math.min(120, Math.max(10, Number(pollInterval) || 30)),
        safe_merge: safeMerge,
      });
      app.toast(app.t('saved'));
      onsaved();
      onclose();
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Save failed';
    } finally {
      busy = false;
    }
  }
</script>

<ModalSheet {open} title={isRu ? `Настройка сервера · ${node?.name ?? ''}` : `Configure Node · ${node?.name ?? ''}`} {onclose}>
  <form class="stack" onsubmit={submit}>
    {#if error}
      <div class="badge badge-err" style="padding:8px 10px;border-radius:8px">{error}</div>
    {/if}

    <div class="field">
      <label for="en-name">{isRu ? 'Имя сервера' : 'Node Name'}</label>
      <input id="en-name" class="input" bind:value={name} required />
    </div>

    <div class="field">
      <label for="en-ep">{isRu ? 'Внешний адрес (IP:port)' : 'Public Endpoint (host:port)'}</label>
      <input id="en-ep" class="input mono" bind:value={endpoint} placeholder="203.0.113.10:51820" />
    </div>

    <div class="en-grid">
      <div class="field">
        <label for="en-status">{isRu ? 'Режим узла' : 'Node Mode'}</label>
        <select id="en-status" class="select" bind:value={status}>
          <option value="active">{isRu ? 'Активный (active)' : 'Active'}</option>
          <option value="draining">{isRu ? 'Вывод из работы (draining)' : 'Draining'}</option>
        </select>
      </div>
      <div class="field">
        <label for="en-poll">{isRu ? 'Интервал опроса (10–120 сек)' : 'Poll Interval (10–120s)'}</label>
        <input id="en-poll" type="number" min="10" max="120" class="input mono" bind:value={pollInterval} />
      </div>
    </div>

    <label class="switch-row">
      <span class="switch-meta">
        <span class="switch-title">Safe-Merge</span>
        <span class="switch-desc">
          {isRu
            ? 'Сохранять сторонних пиров на сервере, не созданных в Nezia.'
            : 'Preserve unmanaged peers on the host during reconciliation.'}
        </span>
      </span>
      <input class="switch" type="checkbox" bind:checked={safeMerge} />
    </label>

    <div class="row" style="justify-content:flex-end">
      <button type="button" class="btn" onclick={onclose}>{app.t('cancel')}</button>
      <button type="submit" class="btn btn-primary" disabled={busy}>{app.t('save')}</button>
    </div>
  </form>
</ModalSheet>

<style>
  .en-grid {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
</style>
