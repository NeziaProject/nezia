<script lang="ts">
  import { onMount } from 'svelte';
  import AppShell from './components/AppShell.svelte';
  import LogoMark from './components/LogoMark.svelte';
  import ToastHost from './components/ToastHost.svelte';
  import { app } from './lib/store.svelte';
  import DashboardPage from './pages/DashboardPage.svelte';
  import InboxPage from './pages/InboxPage.svelte';
  import LoginPage from './pages/LoginPage.svelte';
  import NodesPage from './pages/NodesPage.svelte';
  import SettingsPage from './pages/SettingsPage.svelte';
  import SetupPage from './pages/SetupPage.svelte';
  import UsersPage from './pages/UsersPage.svelte';

  onMount(() => {
    void app.bootstrap();
  });
</script>

{#if !app.ready}
  <main class="boot-loader">
    <div class="boot-stack">
      <LogoMark size={72} />
      <span class="boot-title">{app.t('brand')}</span>
      <span class="muted mono boot-sub">{app.t('loading_nezia')}</span>
    </div>
  </main>
{:else if app.needsSetup}
  <SetupPage />
{:else if !app.admin}
  <LoginPage />
{:else}
  <AppShell>
    {#if app.route === 'dashboard'}
      <DashboardPage />
    {:else if app.route === 'nodes'}
      <NodesPage />
    {:else if app.route === 'inbox'}
      <InboxPage />
    {:else if app.route === 'users'}
      <UsersPage />
    {:else}
      <SettingsPage />
    {/if}
  </AppShell>
{/if}

<ToastHost />

<style>
  .boot-loader {
    min-height: 100dvh;
    display: grid;
    place-items: center;
    padding: 24px;
    background: radial-gradient(560px circle at 50% 42%, rgba(245, 180, 0, 0.08), transparent 64%), var(--bg-canvas);
  }
  .boot-stack {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    text-align: center;
  }
  .boot-title {
    font-size: 16px;
    font-weight: 700;
    letter-spacing: -0.02em;
  }
  .boot-sub {
    font-size: 12px;
  }
</style>
