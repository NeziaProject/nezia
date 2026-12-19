<script lang="ts">
  import { app } from '../lib/store.svelte';
</script>

<div class="toast-stack" aria-live="polite">
  {#each app.toasts as item (item.id)}
    <div class="toast toast-{item.kind}">
      {item.text}
    </div>
  {/each}
</div>

<style>
  .toast-stack {
    position: fixed;
    right: 16px;
    bottom: 76px;
    z-index: 80;
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-width: 340px;
    pointer-events: none;
  }

  @media (min-width: 768px) {
    .toast-stack {
      bottom: 20px;
    }
  }

  .toast {
    padding: 10px 14px;
    border-radius: var(--radius-sm);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--fg-primary);
    font-size: 13px;
    box-shadow: var(--shadow-sheet);
    pointer-events: auto;
  }

  .toast-ok {
    border-color: var(--ok);
  }

  .toast-err {
    border-color: var(--err);
    color: var(--err);
  }
</style>
