<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { ClientApp, ClientAppLink, ClientAppsResponse } from '../lib/types';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  type PlatformTab = 'ios' | 'android' | 'desktop' | 'router';

  interface Props {
    open: boolean;
    onclose: () => void;
  }

  let { open, onclose }: Props = $props();

  let data = $state<ClientAppsResponse | null>(null);
  let loading = $state(false);
  let tab = $state<PlatformTab>('ios');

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

  const tabs = $derived<Array<{ id: PlatformTab; label: string }>>([
    { id: 'ios', label: 'iPhone / iPad' },
    { id: 'android', label: 'Android' },
    { id: 'desktop', label: 'Windows / macOS / Linux' },
    { id: 'router', label: app.lang === 'ru' ? 'Роутер' : 'Router' },
  ]);

  const visibleApps = $derived.by(() => {
    if (!data) return [];
    return data.apps.filter((item) => !item.platforms || item.platforms.includes(tab));
  });

  function linksForTab(item: ClientApp): ClientAppLink[] {
    const filtered = item.links.filter((l) => !l.os || l.os === tab);
    return filtered.length > 0 ? filtered : item.links;
  }

  function linkLabel(link: ClientAppLink): string {
    return app.lang === 'ru' && link.platform_ru ? link.platform_ru : link.platform;
  }

  function linkUrl(link: ClientAppLink): string {
    return app.lang === 'ru' && link.url_ru ? link.url_ru : link.url;
  }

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
      <p class="muted" style="margin:0;font-size:12.5px;flex:1;min-width:220px">
        {app.lang === 'ru'
          ? 'Официальные магазины и зеркало Amnezia без GitHub и блокировок. Выберите устройство:'
          : 'Verified app stores and the official Amnezia mirror (no GitHub links). Pick your device:'}
      </p>
      <button type="button" class="btn btn-primary btn-sm" disabled={!data} onclick={copyShareText}>
        <Icon name="copy" size={13} />
        {app.t('copy_apps_msg')}
      </button>
    </div>

    <div class="pills" role="tablist">
      {#each tabs as t (t.id)}
        <button
          type="button"
          role="tab"
          aria-selected={tab === t.id}
          class={['pill', { active: tab === t.id }]}
          onclick={() => (tab = t.id)}
        >
          {t.label}
        </button>
      {/each}
    </div>

    {#if loading}
      <p class="muted" style="margin:12px 0;text-align:center">...</p>
    {:else if data}
      <div class="stack" style="gap:10px">
        {#each visibleApps as item, idx (item.id)}
          {const isTop = $derived(idx === 0 && Boolean(item.recommended))}
          {const tabLinks = $derived(linksForTab(item))}
          <div class={['app-card', { recommended: isTop }]}>
            <div class="row-between" style="gap:8px;flex-wrap:wrap">
              <div class="row" style="gap:8px;flex-wrap:wrap">
                {#if isTop}
                  <span class="badge badge-accent">{app.lang === 'ru' ? 'Рекомендуем' : 'Recommended'}</span>
                {/if}
                <strong>{item.name}</strong>
              </div>
              <span class={['badge', { 'badge-ok': isTop, 'badge-warn': item.id === 'amneziawg' }]}>
                {app.lang === 'ru' ? item.tag_ru : item.tag_en}
              </span>
            </div>
            <p class="muted" style="margin:0;font-size:12.5px;line-height:1.45">
              {app.lang === 'ru' ? item.note_ru : item.note_en}
            </p>
            {#if tabLinks.length > 0}
              <div class="row" style="gap:6px;flex-wrap:wrap">
                {#each tabLinks as link (link.platform + link.url)}
                  <a
                    class={['btn btn-sm', { 'btn-primary': isTop }]}
                    href={linkUrl(link)}
                    target="_blank"
                    rel="noreferrer"
                  >
                    <Icon name="download" size={12} />
                    {linkLabel(link)}
                  </a>
                {/each}
              </div>
            {:else if item.id === 'amnis'}
              <div class="surface" style="padding:8px 10px;font-size:12px">
                {app.lang === 'ru'
                  ? 'Создайте конфиг с типом «Роутер Amnis» — в его карточке появятся готовые команды и ссылка автообновления /sub.'
                  : 'Create a peer with device type "Amnis Router" to get ready-to-paste router commands and /sub sync.'}
              </div>
            {/if}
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
    background: linear-gradient(180deg, rgba(245, 180, 0, 0.07), var(--bg-elevated));
  }
</style>
