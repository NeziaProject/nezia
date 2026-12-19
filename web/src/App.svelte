<script lang="ts">
  import AppShell from './components/AppShell.svelte';
  import ToastHost from './components/ToastHost.svelte';
  import { app } from './lib/store.svelte';
  import DashboardPage from './pages/DashboardPage.svelte';
  import InboxPage from './pages/InboxPage.svelte';
  import LoginPage from './pages/LoginPage.svelte';
  import NodesPage from './pages/NodesPage.svelte';
  import SettingsPage from './pages/SettingsPage.svelte';
  import SetupPage from './pages/SetupPage.svelte';
  import UsersPage from './pages/UsersPage.svelte';

  $effect(() => {
    void app.bootstrap();
  });
</script>

{#if !app.ready}
  <div class="boot-loader muted">Loading Nezia...</div>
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
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 14px;
  }
</style>
