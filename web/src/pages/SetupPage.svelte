<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';

  const initialToken =
    typeof window !== 'undefined'
      ? new URLSearchParams(window.location.search).get('token') ?? ''
      : '';

  let token = $state(initialToken);
  let username = $state('admin');
  let password = $state('');
  let busy = $state(false);
  let error = $state('');

  async function submit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    error = '';
    busy = true;
    try {
      const res = await api.setupComplete(token.trim(), username.trim(), password);
      app.setAuthenticated(res.admin, res.csrf_token);
      if (typeof window !== 'undefined' && window.location.search) {
        window.history.replaceState({}, '', '/');
      }
      app.toast(app.t('saved'));
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Setup failed';
    } finally {
      busy = false;
    }
  }
</script>

<div class="auth-center">
  <form class="card auth-card stack" onsubmit={submit}>
    <div class="row">
      <img src="/favicon.svg" alt="Nezia" width="32" height="32" />
      <div>
        <h1 style="margin:0;font-size:18px">{app.t('setup_title')}</h1>
        <p class="muted" style="margin:2px 0 0;font-size:12.5px">{app.t('setup_desc')}</p>
      </div>
    </div>

    {#if error}
      <div class="badge badge-err" style="padding:8px 10px;border-radius:8px">{error}</div>
    {/if}

    <div class="field">
      <label for="setup-token">{app.t('setup_token')}</label>
      <input id="setup-token" class="input mono" bind:value={token} required autocomplete="off" />
    </div>
    <div class="field">
      <label for="setup-user">{app.t('username')}</label>
      <input id="setup-user" class="input" bind:value={username} required minlength="3" />
    </div>
    <div class="field">
      <label for="setup-pass">{app.t('password')}</label>
      <input id="setup-pass" class="input" type="password" bind:value={password} required minlength="10" />
    </div>

    <button type="submit" class="btn btn-primary" disabled={busy}>
      {app.t('complete_setup')}
    </button>
  </form>
</div>

<style>
  .auth-center {
    min-height: 100dvh;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 20px;
  }

  .auth-card {
    width: 100%;
    max-width: 420px;
    padding: 24px;
  }
</style>
