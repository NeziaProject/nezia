<script lang="ts">
  import type { Snippet } from 'svelte';
  import { getHelpTopic, type HelpTopicId } from '../lib/help';
  import { app } from '../lib/store.svelte';

  interface Props {
    topic: HelpTopicId;
    label?: string;
    alwaysShow?: boolean;
    children?: Snippet;
  }

  let { topic, label, alwaysShow = false, children }: Props = $props();

  let triggerEl = $state<HTMLElement | null>(null);
  let popoverEl = $state<HTMLElement | null>(null);
  let open = $state(false);
  let pinned = $state(false);
  let posTop = $state(0);
  let posLeft = $state(0);
  let placedAbove = $state(false);

  let openTimer: ReturnType<typeof setTimeout> | null = null;
  let closeTimer: ReturnType<typeof setTimeout> | null = null;

  const entry = $derived(getHelpTopic(topic));
  const lang = $derived(app.lang);
  const visible = $derived(alwaysShow || Boolean(children) || app.showHints);
  const titleText = $derived(entry.title[lang]);
  const summaryText = $derived(entry.summary[lang]);
  const tipText = $derived(entry.tip ? entry.tip[lang] : '');
  const ariaLabel = $derived(label || (lang === 'ru' ? `Справка: ${titleText}` : `Help: ${titleText}`));

  function clearTimers(): void {
    if (openTimer) {
      clearTimeout(openTimer);
      openTimer = null;
    }
    if (closeTimer) {
      clearTimeout(closeTimer);
      closeTimer = null;
    }
  }

  function updatePosition(): void {
    if (!triggerEl || typeof window === 'undefined') return;
    const rect = triggerEl.getBoundingClientRect();
    const popW = Math.min(316, window.innerWidth - 24);
    const popH = popoverEl?.offsetHeight || 156;
    const gap = 8;

    const spaceBelow = window.innerHeight - rect.bottom;
    const spaceAbove = rect.top;
    const above = spaceBelow < popH + gap + 12 && spaceAbove > spaceBelow;
    placedAbove = above;

    const rawTop = above ? rect.top - popH - gap : rect.bottom + gap;
    posTop = Math.max(10, Math.min(window.innerHeight - popH - 10, rawTop));

    const centerX = rect.left + rect.width / 2 - popW / 2;
    posLeft = Math.max(12, Math.min(window.innerWidth - popW - 12, centerX));
  }

  function openNow(): void {
    clearTimers();
    open = true;
    queueMicrotask(() => updatePosition());
  }

  function scheduleOpen(): void {
    if (pinned) return;
    clearTimers();
    openTimer = setTimeout(() => {
      open = true;
      queueMicrotask(() => updatePosition());
    }, 135);
  }

  function scheduleClose(): void {
    if (pinned) return;
    clearTimers();
    closeTimer = setTimeout(() => {
      open = false;
    }, 175);
  }

  function closeAll(): void {
    clearTimers();
    pinned = false;
    open = false;
  }

  function togglePin(e: MouseEvent): void {
    e.stopPropagation();
    clearTimers();
    if (open && pinned) {
      closeAll();
    } else {
      pinned = true;
      open = true;
      queueMicrotask(() => updatePosition());
    }
  }

  function openFullGuide(e: MouseEvent): void {
    e.stopPropagation();
    closeAll();
    app.openHelp(topic);
  }

  $effect(() => {
    if (!open) return;
    updatePosition();
    const onResizeOrScroll = () => updatePosition();
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') closeAll();
    };
    const onDocDown = (ev: PointerEvent) => {
      const target = ev.target as Node | null;
      if (!target) return;
      if (triggerEl?.contains(target) || popoverEl?.contains(target)) return;
      closeAll();
    };
    window.addEventListener('resize', onResizeOrScroll, { passive: true });
    window.addEventListener('scroll', onResizeOrScroll, { passive: true, capture: true });
    window.addEventListener('keydown', onKey);
    document.addEventListener('pointerdown', onDocDown, true);
    return () => {
      window.removeEventListener('resize', onResizeOrScroll);
      window.removeEventListener('scroll', onResizeOrScroll, true);
      window.removeEventListener('keydown', onKey);
      document.removeEventListener('pointerdown', onDocDown, true);
    };
  });
</script>

{#if visible}
  <span class="helptip-anchor">
    {#if children}
      <span
        bind:this={triggerEl}
        class="helptip-wrap"
        role="button"
        tabindex="0"
        aria-label={ariaLabel}
        aria-expanded={open}
        onmouseenter={scheduleOpen}
        onmouseleave={scheduleClose}
        onfocus={openNow}
        onblur={scheduleClose}
        onclick={togglePin}
        onkeydown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            pinned = !pinned;
            open = pinned;
          }
        }}
      >
        {@render children()}
      </span>
    {:else}
      <button
        bind:this={triggerEl}
        type="button"
        class={['helptip-btn', { active: open }]}
        aria-label={ariaLabel}
        aria-expanded={open}
        onmouseenter={scheduleOpen}
        onmouseleave={scheduleClose}
        onfocus={openNow}
        onblur={scheduleClose}
        onclick={togglePin}
      >
        ?
      </button>
    {/if}

    {#if open}
      <div
        bind:this={popoverEl}
        class={['helptip-pop', { above: placedAbove }]}
        style={`top:${posTop}px;left:${posLeft}px;`}
        role="dialog"
        aria-label={titleText}
        tabindex="-1"
        onmouseenter={clearTimers}
        onmouseleave={scheduleClose}
      >
        <div class="ht-head">
          <strong class="ht-title">{titleText}</strong>
          {#if pinned}
            <button
              type="button"
              class="ht-close"
              aria-label={lang === 'ru' ? 'Закрыть' : 'Close'}
              onclick={(e) => {
                e.stopPropagation();
                closeAll();
              }}
            >
              ×
            </button>
          {/if}
        </div>
        <p class="ht-body">{summaryText}</p>
        {#if tipText}
          <div class="ht-tip">
            <span class="ht-tip-ico">💡</span>
            <span>{tipText}</span>
          </div>
        {/if}
        <div class="ht-foot">
          <button type="button" class="ht-more" onclick={openFullGuide}>
            {lang === 'ru' ? 'Подробнее в справке →' : 'Read more in guide →'}
          </button>
        </div>
      </div>
    {/if}
  </span>
{/if}

<style>
  .helptip-anchor {
    display: inline-flex;
    align-items: center;
    vertical-align: middle;
  }

  .helptip-wrap {
    display: inline-flex;
    align-items: center;
    cursor: help;
  }

  .helptip-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 17px;
    height: 17px;
    margin-left: 4px;
    padding: 0;
    border-radius: 999px;
    border: 1px solid var(--border-strong);
    background: var(--bg-elevated);
    color: var(--fg-muted);
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 700;
    line-height: 1;
    cursor: pointer;
    flex-shrink: 0;
    transition: border-color 120ms ease, color 120ms ease, background 120ms ease;
  }

  .helptip-btn:hover,
  .helptip-btn.active {
    border-color: var(--accent);
    color: var(--accent);
    background: var(--accent-soft);
  }

  .helptip-pop {
    position: fixed;
    z-index: 220;
    width: min(316px, calc(100vw - 24px));
    padding: 12px 13px 10px;
    border-radius: var(--radius-md);
    background: var(--bg-elevated);
    border: 1px solid rgba(245, 180, 0, 0.34);
    box-shadow: var(--shadow-sheet);
    color: var(--fg-primary);
    text-align: left;
    font-weight: 400;
    letter-spacing: 0;
    line-height: 1.45;
    animation: ht-fade 120ms ease-out;
  }

  @keyframes ht-fade {
    from {
      opacity: 0;
      transform: translateY(3px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  .ht-head {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 8px;
    margin-bottom: 5px;
  }

  .ht-title {
    font-size: 12.5px;
    font-weight: 650;
    color: var(--fg-primary);
    line-height: 1.3;
  }

  .ht-close {
    border: none;
    background: transparent;
    color: var(--fg-muted);
    font-size: 16px;
    line-height: 1;
    padding: 0 2px;
    cursor: pointer;
  }

  .ht-close:hover {
    color: var(--fg-primary);
  }

  .ht-body {
    margin: 0;
    font-size: 12px;
    color: var(--fg-secondary);
    line-height: 1.48;
  }

  .ht-tip {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    margin-top: 8px;
    padding: 6px 8px;
    border-radius: 7px;
    background: var(--accent-soft);
    border: 1px solid rgba(245, 180, 0, 0.2);
    font-size: 11.5px;
    color: var(--fg-primary);
    line-height: 1.4;
  }

  .ht-tip-ico {
    flex-shrink: 0;
    font-size: 12px;
    line-height: 1.3;
  }

  .ht-foot {
    display: flex;
    justify-content: flex-end;
    margin-top: 8px;
    padding-top: 6px;
    border-top: 1px solid var(--border);
  }

  .ht-more {
    border: none;
    background: transparent;
    color: var(--accent);
    font-size: 11.5px;
    font-weight: 600;
    padding: 2px 0;
    cursor: pointer;
  }

  .ht-more:hover {
    text-decoration: underline;
  }
</style>
