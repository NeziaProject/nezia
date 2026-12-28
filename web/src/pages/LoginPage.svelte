<script lang="ts">
  import Icon, { type IconName } from '../components/Icon.svelte';
  import LogoMark from '../components/LogoMark.svelte';
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';

  let mode = $state<'pw' | 'otp'>('pw');
  let username = $state('admin');
  let password = $state('');
  let showPwd = $state(false);
  let totp = $state('');
  let busy = $state(false);
  let error = $state('');

  let challengeId = $state('');
  let otpCode = $state('');
  let botUsername = $state('');

  const themeIcon = $derived<IconName>(
    app.theme === 'dark' ? 'moon' : app.theme === 'light' ? 'sun' : 'auto'
  );

  function cycleTheme(): void {
    const order = ['dark', 'light', 'auto'] as const;
    app.setTheme(order[(order.indexOf(app.theme) + 1) % order.length] ?? 'dark');
  }

  $effect(() => {
    const id = challengeId;
    const code = otpCode;
    if (!id) return;
    let active = true;
    let inFlight = false;
    const timer = setInterval(async () => {
      if (!active || inFlight) return;
      inFlight = true;
      try {
        const st = await api.botOtpStatus(id);
        if (!active) return;
        if (st.status === 'approved') {
          active = false;
          clearInterval(timer);
          const res = await api.botOtpExchange(id, code);
          app.setAuthenticated(res.admin, res.csrf_token);
        } else if (st.status === 'rejected' || st.status === 'expired') {
          active = false;
          clearInterval(timer);
          challengeId = '';
          otpCode = '';
          error = st.status === 'rejected' ? 'Login rejected in Telegram' : 'OTP expired';
        }
      } catch {
        // retry on next tick
      } finally {
        inFlight = false;
      }
    }, 2000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  });

  async function loginPassword(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    error = '';
    busy = true;
    try {
      const res = await api.login(username.trim(), password, totp.trim());
      app.setAuthenticated(res.admin, res.csrf_token);
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Login failed';
    } finally {
      busy = false;
    }
  }

  async function startOtp(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    error = '';
    busy = true;
    try {
      const res = await api.botOtpStart(username.trim());
      challengeId = res.challenge_id;
      otpCode = res.code;
      botUsername = res.bot_username ?? '';
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'OTP unavailable';
    } finally {
      busy = false;
    }
  }

  async function copyCode(): Promise<void> {
    if (await copyText(otpCode)) app.toast(app.t('copied'));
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
      <LogoMark size={112} />
      <div class="row hero-title-row">
        <h1>{app.t('login_title')}</h1>
        {#if app.version}<span class="badge badge-accent mono">{app.version}</span>{/if}
      </div>
      <p class="muted auth-sub">{app.t('login_sub')}</p>
    </header>

    <section class="card auth-card stack">
      <div class="seg-tabs">
        <button type="button" class={['seg-btn', { active: mode === 'pw' }]} onclick={() => (mode = 'pw')}>
          <Icon name="lock" size={14} />
          {app.t('login_tab_pw')}
        </button>
        <button type="button" class={['seg-btn', { active: mode === 'otp' }]} onclick={() => (mode = 'otp')}>
          <Icon name="bot" size={14} />
          {app.t('login_tab_otp')}
        </button>
      </div>

      {#if error}
        <div class="err-banner" role="alert">
          <Icon name="warn" size={15} />
          <span>{error}</span>
        </div>
      {/if}

      {#if mode === 'pw'}
        <form class="stack" onsubmit={loginPassword}>
          <div class="field">
            <label for="login-user">{app.t('username')}</label>
            <input id="login-user" class="input" bind:value={username} required autocomplete="username" />
          </div>
          <div class="field">
            <label for="login-pass">{app.t('password')}</label>
            <div class="pwd-box">
              <input id="login-pass" class="input" type={showPwd ? 'text' : 'password'} bind:value={password} required autocomplete="current-password" />
              <button type="button" class="btn btn-ghost btn-icon pwd-toggle" aria-label={app.t('toggle_password')} onclick={() => (showPwd = !showPwd)}>
                <Icon name={showPwd ? 'eye-off' : 'eye'} size={15} />
              </button>
            </div>
          </div>
          <div class="field">
            <label for="login-totp">{app.t('totp_optional')}</label>
            <input id="login-totp" class="input mono" bind:value={totp} inputmode="numeric" maxlength="6" placeholder="000000" autocomplete="one-time-code" />
          </div>
          <button type="submit" class="btn btn-primary submit-btn" disabled={busy}>
            <Icon name="lock" size={15} />
            {app.t('sign_in')}
          </button>
        </form>
      {:else}
        <form class="stack" onsubmit={startOtp}>
          <div class="field">
            <label for="otp-user">{app.t('username')}</label>
            <input id="otp-user" class="input" bind:value={username} required />
          </div>
          {#if !challengeId}
            <button type="submit" class="btn btn-primary submit-btn" disabled={busy}>{app.t('otp_request')}</button>
          {:else}
            <p class="muted otp-note">{app.t('otp_instructions')}</p>
            <div class="otp-box row-between">
              <span class="mono otp-code">{otpCode}</span>
              <button type="button" class="btn btn-sm" onclick={copyCode}>
                <Icon name="copy" size={13} />
                {app.t('copy')}
              </button>
            </div>
            {#if botUsername}
              <a class="btn btn-primary submit-btn" href={`https://t.me/${botUsername}?start=weblogin_${otpCode}`} target="_blank" rel="noreferrer">
                {app.t('otp_open_tg')} (@{botUsername})
              </a>
            {/if}
            <div class="muted otp-wait">{app.t('otp_waiting')}</div>
          {/if}
        </form>
      {/if}

      <div class="auth-foot mono subtle">GNU AGPL-3.0-only · Zero-Exposure</div>
    </section>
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
  .auth-stack { width: 100%; max-width: 404px; display: flex; flex-direction: column; align-items: center; gap: 20px; }
  .auth-hero { display: flex; flex-direction: column; align-items: center; text-align: center; gap: 10px; }
  .hero-title-row { justify-content: center; gap: 8px; }
  .auth-hero h1 { margin: 0; font-size: 22px; font-weight: 700; letter-spacing: -0.02em; }
  .auth-sub { margin: -4px 0 0; font-size: 13px; }
  .auth-card { width: 100%; padding: 24px; gap: 16px; }
  .seg-tabs { display: grid; grid-template-columns: 1fr 1fr; gap: 4px; padding: 4px; border-radius: 10px; background: var(--bg-elevated); border: 1px solid var(--border); }
  .seg-btn { display: inline-flex; align-items: center; justify-content: center; gap: 6px; padding: 7px 10px; border-radius: 7px; border: none; background: transparent; color: var(--fg-secondary); font-size: 12.5px; font-weight: 500; cursor: pointer; transition: background 120ms ease, color 120ms ease; }
  .seg-btn.active { background: var(--bg-card); color: var(--accent); font-weight: 600; box-shadow: 0 1px 2px rgba(0, 0, 0, 0.25); }
  .pwd-box { position: relative; display: flex; align-items: center; }
  .pwd-box .input { padding-right: 40px; }
  .pwd-toggle { position: absolute; right: 4px; }
  .err-banner { display: flex; align-items: center; gap: 8px; padding: 9px 12px; border-radius: var(--radius-sm); background: var(--err-soft); color: var(--err); font-size: 12.5px; font-weight: 500; }
  .submit-btn { width: 100%; padding: 10px 14px; }
  .otp-note { margin: 0; font-size: 12.5px; }
  .otp-wait { font-size: 12px; }
  .otp-box { padding: 12px 14px; border-radius: var(--radius-sm); border: 1px solid var(--border); background: var(--bg-canvas); }
  .otp-code { font-size: 24px; letter-spacing: 0.2em; font-weight: 700; color: var(--accent); }
  .auth-foot { font-size: 11px; text-align: center; opacity: 0.85; padding-top: 2px; }
</style>
