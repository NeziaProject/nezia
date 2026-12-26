<script lang="ts">
  import type { Snippet } from 'svelte';
  import Icon from './Icon.svelte';

  interface Props {
    open: boolean;
    title: string;
    drawer?: boolean;
    onclose: () => void;
    children: Snippet;
  }

  let { open, title, drawer = false, onclose, children }: Props = $props();

  function handleKeydown(e: KeyboardEvent): void {
    if (open && e.key === 'Escape') {
      onclose();
    }
  }
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
  <div class="backdrop" role="presentation">
    <button
      type="button"
      class="backdrop-dismiss"
      aria-label="Close dialog"
      onclick={onclose}
    ></button>
    <div class={['sheet', { drawer }]} role="dialog" aria-modal="true" aria-label={title}>
      <header class="sheet-head">
        <h2>{title}</h2>
        <button type="button" class="btn btn-ghost btn-icon" onclick={onclose} aria-label="Close">
          <Icon name="x" size={16} />
        </button>
      </header>
      <div class="sheet-body">
        {@render children()}
      </div>
    </div>
  </div>
{/if}

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 60;
    background: rgba(0, 0, 0, 0.68);
    backdrop-filter: blur(4px);
    display: flex;
    align-items: flex-end;
    justify-content: center;
    animation: fade-in 140ms ease;
  }

  @keyframes fade-in {
    from { opacity: 0; }
    to { opacity: 1; }
  }

  .backdrop-dismiss {
    position: fixed;
    inset: 0;
    border: none;
    background: transparent;
    cursor: default;
  }

  .sheet {
    position: relative;
    z-index: 1;
    width: 100%;
    max-height: calc(92dvh - env(safe-area-inset-top, 0px));
    background: var(--bg-card);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg) var(--radius-lg) 0 0;
    display: flex;
    flex-direction: column;
    box-shadow: var(--shadow-sheet);
    overflow: hidden;
  }

  .sheet-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 14px 18px;
    border-bottom: 1px solid var(--border);
  }

  .sheet-head h2 {
    margin: 0;
    font-size: 16px;
  }

  .sheet-body {
    padding: 16px 18px calc(24px + env(safe-area-inset-bottom, 0px));
    overflow-y: auto;
    overflow-x: hidden;
  }

  @media (min-width: 768px) {
    .backdrop {
      align-items: center;
      padding: 20px;
    }

    .sheet {
      max-width: 520px;
      border-radius: var(--radius-lg);
    }

    .sheet.drawer {
      position: fixed;
      top: 0;
      right: 0;
      bottom: 0;
      max-height: 100dvh;
      max-width: 480px;
      border-radius: var(--radius-lg) 0 0 var(--radius-lg);
    }
  }
</style>
