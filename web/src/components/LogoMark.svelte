<script lang="ts">
  interface Props {
    size?: number;
  }

  let { size = 30 }: Props = $props();
</script>

{#if size < 48}
  <svg
    xmlns="http://www.w3.org/2000/svg"
    width={size}
    height={size}
    viewBox="0 0 64 64"
    fill="none"
    role="img"
    aria-label="Nezia"
    class="nezia-logo-mark"
  >
    <rect width="64" height="64" rx="16" fill="#09090B" />
    <path
      d="M32 10L50 17.5V31.5C50 43.2 42.3 51.4 32 55C21.7 51.4 14 43.2 14 31.5V17.5L32 10Z"
      fill="#111114"
      stroke="#F5B400"
      stroke-width="3"
    />
    <path
      d="M24 39V25L40 39V25"
      stroke="#F5B400"
      stroke-width="3.2"
      stroke-linecap="round"
      stroke-linejoin="round"
    />
  </svg>
{:else}
  <img
    src="/icon-192.png"
    alt="Nezia"
    width={size}
    height={size}
    decoding="async"
    class={['nezia-logo-mark', { hero: size >= 88 }]}
  />
{/if}

<style>
  .nezia-logo-mark {
    display: block;
    flex: 0 0 auto;
    border-radius: 22%;
    object-fit: cover;
    box-shadow: 0 0 0 1px var(--border);
  }

  .nezia-logo-mark.hero {
    box-shadow: 0 14px 36px rgba(0, 0, 0, 0.42), 0 0 0 1px var(--border);
  }
</style>
