<script lang="ts">
  import Icon, { type IconName } from '../components/Icon.svelte';
  import LogoMark from '../components/LogoMark.svelte';
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';

  const initialToken =
    typeof window !== 'undefined'
      ? new URLSearchParams(window.location.search).get('token') ?? ''
      : '';

  let token = $state(initialToken);
  let username = $state('admin');
  let password = $state('');
  let showPwd = $state(false);
  let busy = $state(false);
  let error = $state('');

  const themeIcon = $derived<IconName>(
    app.theme === 'dark' ? 'moon' : app.theme === 'light' ? 'sun' : 'auto'
  );

  function cycleTheme(): void {
    const order = ['dark', 'light', 'auto'] as const;
    app.setTheme(order[(order.indexOf(app.theme) + 1) % order.length] ?? 'dark');
  }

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

<main class="auth-center">
  <div class="top-actions row">
    <button type="button" class="btn btn-ghost btn-icon" onclick={cycleTheme} aria-label={app.t('theme')} title={app.t('theme')}>
      <Icon name={themeIcon} size={15} />
    </button>
    <button type="button" class="btn btn-ghost btn-sm mono" onclick={() => app.setLang(app.lang === 'ru' ? 'en' : 'ru')}>
      {app.lang.toUpperCase()}
    </button>
  </div>

  <div class="auth-stack">
    <header class="auth-hero">
      <LogoMark size={104} />
      <div class="row hero-title-row">
        <h1>{app.t('setup_title')}</h1>
        {#if app.version}<span class="badge badge-accent mono">{app.version}</span>{/if}
      </div>
      <p class="muted auth-sub">{app.t('setup_desc')}</p>
    </header>

    <form class="card auth-card stack" onsubmit={submit}>
      {#if error}
        <div class="err-banner" role="alert">
          <Icon name="warn" size={15} />
          <span>{error}</span>
        </div>
      {/if}

      <div class="field">
        <label for="setup-token">{app.t('setup_token')}</label>
        <input id="setup-token" class="input mono" bind:value={token} required autocomplete="off" />
      </div>
      <div class="field">
        <label for="setup-user">{app.t('username')}</label>
        <input id="setup-user" class="input" bind:value={username} required minlength="3" autocomplete="username" />
      </div>
      <div class="field">
        <label for="setup-pass">{app.t('password')}</label>
        <div class="pwd-box">
          <input id="setup-pass" class="input" type={showPwd ? 'text' : 'password'} bind:value={password} required minlength="10" autocomplete="new-password" />
          <button type="button" class="btn btn-ghost btn-icon pwd-toggle" aria-label={app.t('toggle_password')} onclick={() => (showPwd = !showPwd)}>
            <Icon name={showPwd ? 'eye-off' : 'eye'} size={15} />
          </button>
        </div>
      </div>

      <button type="submit" class="btn btn-primary submit-btn" disabled={busy}>
        <Icon name="shield" size={15} />
        {app.t('complete_setup')}
      </button>

      <div class="auth-foot mono subtle">{app.t('setup_hint')}</div>
    </form>
  </div>
</main>

<style>
  .auth-center {
    min-height: 100dvh;
    display: grid;
    place-items: center;
    padding: 24px 16px;
    position: relative;
    background: radial-gradient(620px circle at 50% 16%, rgba(245, 180, 0, 0.09), transparent 64%), var(--bg-canvas);
  }
  .top-actions { position: absolute; top: 14px; right: 16px; gap: 4px; }
  .auth-stack { width: 100%; max-width: 420px; display: flex; flex-direction: column; align-items: center; gap: 20px; }
  .auth-hero { display: flex; flex-direction: column; align-items: center; text-align: center; gap: 10px; }
  .hero-title-row { justify-content: center; gap: 8px; }
  .auth-hero h1 { margin: 0; font-size: 21px; font-weight: 700; letter-spacing: -0.02em; }
  .auth-sub { margin: -4px 0 0; font-size: 13px; max-width: 360px; }
  .auth-card { width: 100%; padding: 24px; gap: 14px; }
  .pwd-box { position: relative; display: flex; align-items: center; }
  .pwd-box .input { padding-right: 40px; }
  .pwd-toggle { position: absolute; right: 4px; }
  .err-banner { display: flex; align-items: center; gap: 8px; padding: 9px 12px; border-radius: var(--radius-sm); background: var(--err-soft); color: var(--err); font-size: 12.5px; font-weight: 500; }
  .submit-btn { width: 100%; padding: 10px 14px; }
  .auth-foot { font-size: 11px; text-align: center; opacity: 0.85; padding-top: 2px; }
</style>
