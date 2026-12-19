<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { ClientAppsResponse } from '../lib/types';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    open: boolean;
    onclose: () => void;
  }

  let { open, onclose }: Props = $props();

  let data = $state<ClientAppsResponse | null>(null);
  let loading = $state(false);

  $effect(() => {
    if (!open || data || loading) return;
    loading = true;
    void api
      .clientApps()
      .then((res) => {
        data = res;
      })
      .catch((err: unknown) => {
        app.toast(err instanceof ApiError ? err.message : 'Failed to load apps', 'err');
      })
      .finally(() => {
        loading = false;
      });
  });

  async function copyShareText(): Promise<void> {
    if (!data) return;
    const text = app.lang === 'ru' ? data.share_text_ru : data.share_text_en;
    if (await copyText(text)) {
      app.toast(app.t('copied'));
    }
  }
</script>

<ModalSheet {open} title={app.t('vpn_apps_title')} {onclose}>
  <div class="stack" style="gap:14px">
    <div class="row-between" style="gap:10px;flex-wrap:wrap">
      <p class="muted" style="margin:0;font-size:12.5px;flex:1;min-width:220px">{app.t('vpn_apps_desc')}</p>
      <button type="button" class="btn btn-primary btn-sm" disabled={!data} onclick={copyShareText}>
        <Icon name="copy" size={13} />
        {app.t('copy_apps_msg')}
      </button>
    </div>

    {#if loading}
      <p class="muted" style="margin:12px 0;text-align:center">...</p>
    {:else if data}
      <div class="stack" style="gap:10px">
        {#each data.apps as item (item.id)}
          <div class="app-card" class:recommended={item.recommended}>
            <div class="row-between" style="gap:8px;flex-wrap:wrap">
              <div class="row" style="gap:8px;flex-wrap:wrap">
                <span class="badge mono" class:badge-accent={item.recommended}>#{item.priority}</span>
                <strong>{item.name}</strong>
              </div>
              <span
                class="badge"
                class:badge-ok={item.recommended}
                class:badge-warn={item.id === 'amneziavpn' || item.id === 'amneziawg'}
              >
                {app.lang === 'ru' ? item.tag_ru : item.tag_en}
              </span>
            </div>
            <p class="muted" style="margin:0;font-size:12.5px;line-height:1.45">
              {app.lang === 'ru' ? item.note_ru : item.note_en}
            </p>
            <div class="row" style="gap:6px;flex-wrap:wrap">
              {#each item.links as link (link.url)}
                <a class="btn btn-sm" href={link.url} target="_blank" rel="noreferrer">
                  <Icon name="link" size={12} />
                  {link.platform}
                </a>
              {/each}
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</ModalSheet>

<style>
  .app-card {
    padding: 12px 14px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .app-card.recommended {
    border-color: rgba(245, 180, 0, 0.55);
    background: linear-gradient(180deg, rgba(245, 180, 0, 0.06), var(--bg-elevated));
  }
</style>
