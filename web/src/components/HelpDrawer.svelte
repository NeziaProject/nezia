<script lang="ts">
  import {
    getHelpTopic,
    getRouteHelpTopics,
    HELP_CATEGORIES,
    searchHelpTopics,
    type HelpCategory,
    type HelpTopic,
  } from '../lib/help';
  import { app } from '../lib/store.svelte';
  import Icon from './Icon.svelte';

  let query = $state('');
  let category = $state<HelpCategory | 'all'>('all');

  const lang = $derived(app.lang);
  const ru = $derived(lang === 'ru');
  const focusedTopic = $derived<HelpTopic | null>(
    app.helpTopicId ? getHelpTopic(app.helpTopicId) : null
  );
  const routeTopics = $derived(getRouteHelpTopics(app.route));
  const filteredTopics = $derived(searchHelpTopics(query, lang, category));

  function handleKeydown(e: KeyboardEvent): void {
    if (e.key === 'Escape' && app.helpOpen) {
      app.closeHelp();
    }
  }

  function selectTopic(topic: HelpTopic): void {
    app.helpTopicId = topic.id;
  }

  function backToList(): void {
    app.helpTopicId = null;
  }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if app.helpOpen}
  <div
    class="help-backdrop"
    role="presentation"
    onclick={() => app.closeHelp()}
  >
    <div
      class="help-drawer"
      role="dialog"
      aria-modal="true"
      aria-label={ru ? 'Справочник Nezia' : 'Nezia Quick Guide'}
      tabindex="-1"
      onclick={(e) => e.stopPropagation()}
      onkeydown={(e) => {
        if (e.key === 'Escape') app.closeHelp();
      }}
    >
      <header class="hd-head">
        <div class="row" style="gap:8px">
          <span class="hd-ico"><Icon name="help" size={17} /></span>
          <div>
            <h2 class="hd-title">{ru ? 'Справочник Nezia' : 'Nezia Quick Guide'}</h2>
            <div class="subtle" style="font-size:11.5px">
              {ru ? 'Контекстные подсказки · клавиша ?' : 'Contextual guide · press ? anytime'}
            </div>
          </div>
        </div>
        <button
          type="button"
          class="btn btn-ghost btn-icon"
          aria-label={ru ? 'Закрыть' : 'Close'}
          onclick={() => app.closeHelp()}
        >
          <Icon name="x" size={16} />
        </button>
      </header>

      <div class="hd-controls">
        <label class="hd-toggle">
          <input
            type="checkbox"
            checked={app.showHints}
            onchange={(e) => app.setShowHints((e.currentTarget as HTMLInputElement).checked)}
          />
          <span>{ru ? 'Показывать иконки подсказок (?) в интерфейсе' : 'Show inline (?) help tooltips in forms'}</span>
        </label>

        {#if !focusedTopic}
          <div class="hd-search-wrap">
            <Icon name="search" size={14} class="hd-search-ico" />
            <input
              type="search"
              class="input hd-search"
              bind:value={query}
              placeholder={ru ? 'Поиск: Stealth ACL, CPS, mTLS, Kill-Switch, Amnis...' : 'Search: Stealth ACL, CPS, mTLS, Kill-Switch, Amnis...'}
              aria-label={ru ? 'Поиск по справке' : 'Search guide'}
            />
          </div>

          <div class="hd-cats">
            {#each HELP_CATEGORIES as cat (cat.id)}
              <button
                type="button"
                class={['hd-cat', { active: category === cat.id }]}
                onclick={() => (category = cat.id)}
              >
                {cat.label[lang]}
              </button>
            {/each}
          </div>
        {/if}
      </div>

      <div class="hd-body">
        {#if focusedTopic}
          <button type="button" class="hd-back" onclick={backToList}>
            ← {ru ? 'Все темы справочника' : 'All guide topics'}
          </button>

          <article class="hd-detail card stack" style="gap:10px">
            <h3 class="hd-detail-title">{focusedTopic.title[lang]}</h3>
            <p class="hd-detail-summary">{focusedTopic.summary[lang]}</p>
            <p class="hd-detail-text">{focusedTopic.details[lang]}</p>
            {#if focusedTopic.tip}
              <div class="hd-tip-box">
                <strong class="hd-tip-label">💡 {ru ? 'Рекомендация' : 'Best practice'}</strong>
                <span>{focusedTopic.tip[lang]}</span>
              </div>
            {/if}
          </article>
        {:else}
          {#if !query.trim() && category === 'all' && routeTopics.length > 0}
            <section class="hd-sec">
              <div class="hd-sec-title">{ru ? 'Актуально для этого раздела' : 'Relevant to this page'}</div>
              <div class="hd-list">
                {#each routeTopics.slice(0, 6) as t (t.id)}
                  <button type="button" class="hd-item featured" onclick={() => selectTopic(t)}>
                    <div class="hd-item-title">{t.title[lang]}</div>
                    <div class="hd-item-sub">{t.summary[lang]}</div>
                  </button>
                {/each}
              </div>
            </section>
          {/if}

          <section class="hd-sec">
            <div class="hd-sec-title">
              {query.trim()
                ? (ru ? `Найдено: ${filteredTopics.length}` : `Matches: ${filteredTopics.length}`)
                : (ru ? `Все темы (${filteredTopics.length})` : `All topics (${filteredTopics.length})`)}
            </div>
            {#if filteredTopics.length === 0}
              <div class="surface muted" style="font-size:12.5px">
                {ru ? 'Ничего не найдено. Попробуйте: ACL, CPS, DNS, mTLS, S3, Amnis.' : 'No matches. Try: ACL, CPS, DNS, mTLS, S3, Amnis.'}
              </div>
            {:else}
              <div class="hd-list">
                {#each filteredTopics as t (t.id)}
                  <button type="button" class="hd-item" onclick={() => selectTopic(t)}>
                    <div class="hd-item-title">{t.title[lang]}</div>
                    <div class="hd-item-sub">{t.summary[lang]}</div>
                  </button>
                {/each}
              </div>
            {/if}
          </section>
        {/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .help-backdrop {
    position: fixed;
    inset: 0;
    z-index: 240;
    background: rgba(0, 0, 0, 0.52);
    display: flex;
    justify-content: flex-end;
    backdrop-filter: blur(2px);
  }

  .help-drawer {
    width: min(440px, 100vw);
    height: 100dvh;
    background: var(--bg-card);
    border-left: 1px solid var(--border);
    box-shadow: var(--shadow-sheet);
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .hd-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 16px;
    border-bottom: 1px solid var(--border);
  }

  .hd-ico {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 30px;
    height: 30px;
    border-radius: 8px;
    background: var(--accent-soft);
    color: var(--accent);
  }

  .hd-title {
    margin: 0;
    font-size: 15px;
    font-weight: 650;
  }

  .hd-controls {
    display: flex;
    flex-direction: column;
    gap: 10px;
    padding: 12px 16px;
    border-bottom: 1px solid var(--border);
    background: var(--bg-elevated);
  }

  .hd-toggle {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12.5px;
    color: var(--fg-secondary);
    cursor: pointer;
    user-select: none;
  }

  .hd-toggle input {
    accent-color: var(--accent);
    width: 15px;
    height: 15px;
    cursor: pointer;
  }

  .hd-search-wrap {
    position: relative;
    display: flex;
    align-items: center;
  }

  .hd-search-wrap :global(.hd-search-ico) {
    position: absolute;
    left: 10px;
    color: var(--fg-muted);
    pointer-events: none;
  }

  .hd-search {
    width: 100%;
    padding-left: 30px;
    font-size: 13px;
  }

  .hd-cats {
    display: flex;
    flex-wrap: wrap;
    gap: 5px;
  }

  .hd-cat {
    border: 1px solid var(--border);
    background: var(--bg-card);
    color: var(--fg-secondary);
    border-radius: 999px;
    padding: 3px 9px;
    font-size: 11.5px;
    font-weight: 500;
    cursor: pointer;
    transition: border-color 120ms ease, color 120ms ease, background 120ms ease;
  }

  .hd-cat:hover {
    color: var(--fg-primary);
    border-color: var(--border-strong);
  }

  .hd-cat.active {
    background: var(--accent-soft);
    border-color: var(--accent);
    color: var(--accent);
    font-weight: 600;
  }

  .hd-body {
    flex: 1;
    overflow-y: auto;
    padding: 14px 16px 24px;
    display: flex;
    flex-direction: column;
    gap: 16px;
  }

  .hd-sec {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .hd-sec-title {
    font-size: 11px;
    font-weight: 700;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--fg-muted);
  }

  .hd-list {
    display: flex;
    flex-direction: column;
    gap: 7px;
  }

  .hd-item {
    display: flex;
    flex-direction: column;
    gap: 3px;
    width: 100%;
    text-align: left;
    padding: 10px 12px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    cursor: pointer;
    transition: border-color 120ms ease, background 120ms ease;
  }

  .hd-item:hover {
    border-color: var(--accent);
    background: var(--bg-hover);
  }

  .hd-item.featured {
    border-left: 3px solid var(--accent);
  }

  .hd-item-title {
    font-size: 13px;
    font-weight: 600;
    color: var(--fg-primary);
  }

  .hd-item-sub {
    font-size: 12px;
    color: var(--fg-secondary);
    line-height: 1.42;
  }

  .hd-back {
    align-self: flex-start;
    border: none;
    background: transparent;
    color: var(--accent);
    font-size: 12.5px;
    font-weight: 600;
    padding: 2px 0;
    cursor: pointer;
  }

  .hd-back:hover {
    text-decoration: underline;
  }

  .hd-detail-title {
    margin: 0;
    font-size: 15px;
    font-weight: 650;
  }

  .hd-detail-summary {
    margin: 0;
    font-size: 13px;
    color: var(--fg-primary);
    line-height: 1.5;
  }

  .hd-detail-text {
    margin: 0;
    font-size: 12.5px;
    color: var(--fg-secondary);
    line-height: 1.55;
  }

  .hd-tip-box {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 10px 12px;
    border-radius: var(--radius-sm);
    background: var(--accent-soft);
    border: 1px solid rgba(245, 180, 0, 0.25);
    font-size: 12.5px;
    color: var(--fg-primary);
    line-height: 1.45;
  }

  .hd-tip-label {
    font-size: 12px;
    color: var(--accent);
  }
</style>
