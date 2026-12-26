<script lang="ts">
  import Icon from '../components/Icon.svelte';
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';

  let mode = $state<'pw' | 'otp'>('pw');
  let username = $state('admin');
  let password = $state('');
  let totp = $state('');
  let busy = $state(false);
  let error = $state('');

  let challengeId = $state('');
  let otpCode = $state('');
  let botUsername = $state('');
  let otpStatus = $state('');

  $effect(() => {
    if (!challengeId || otpStatus === 'rejected' || otpStatus === 'expired') return;
    const id = challengeId;
    const code = otpCode;
    const timer = setInterval(async () => {
      try {
        const st = await api.botOtpStatus(id);
        otpStatus = st.status;
        if (st.status === 'approved') {
          clearInterval(timer);
          const res = await api.botOtpExchange(id, code);
          app.setAuthenticated(res.admin, res.csrf_token);
        } else if (st.status === 'rejected' || st.status === 'expired') {
          clearInterval(timer);
          error = st.status === 'rejected' ? 'Login rejected in Telegram' : 'OTP expired';
        }
      } catch {
        // retry on next tick
      }
    }, 2000);
    return () => clearInterval(timer);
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
      otpStatus = 'pending';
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

<div class="auth-center">
  <div class="card auth-card stack">
    <div class="row-between">
      <div class="row" style="gap:12px">
        <div class="logo-box">
          <img src="/favicon.svg" alt="Nezia" width="26" height="26" />
        </div>
        <div>
          <h1 class="auth-title">{app.t('login_title')}</h1>
          <div class="mono subtle" style="font-size:11px">{app.version || 'Nezia 2.0'}</div>
        </div>
      </div>
      <button type="button" class="btn btn-ghost btn-sm mono" onclick={() => app.setLang(app.lang === 'ru' ? 'en' : 'ru')}>
        {app.lang.toUpperCase()}
      </button>
    </div>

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
      <div class="err-banner">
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
          <input id="login-pass" class="input" type="password" bind:value={password} required autocomplete="current-password" />
        </div>
        <div class="field">
          <label for="login-totp">{app.t('totp_optional')}</label>
          <input id="login-totp" class="input mono" bind:value={totp} inputmode="numeric" maxlength="6" placeholder="000000" autocomplete="one-time-code" />
        </div>
        <button type="submit" class="btn btn-primary submit-btn" disabled={busy}>{app.t('sign_in')}</button>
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
          <p class="muted" style="margin:0;font-size:12.5px">{app.t('otp_instructions')}</p>
          <div class="otp-box row-between">
            <span class="mono otp-code">{otpCode}</span>
            <button type="button" class="btn btn-sm" onclick={copyCode}>
              <Icon name="copy" size={13} />
              {app.t('copy')}
            </button>
          </div>
          {#if botUsername}
            <a
              class="btn btn-primary submit-btn"
              href={`https://t.me/${botUsername}?start=weblogin_${otpCode}`}
              target="_blank"
              rel="noreferrer"
            >
              {app.t('otp_open_tg')} (@{botUsername})
            </a>
          {/if}
          <div class="muted" style="font-size:12px">{app.t('otp_waiting')}</div>
        {/if}
      </form>
    {/if}
  </div>
</div>

<style>
  .auth-center {
    min-height: 100dvh;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 20px;
    background: radial-gradient(600px circle at 50% 18%, rgba(245, 180, 0, 0.08), transparent 65%), var(--bg-canvas);
  }

  .auth-card {
    width: 100%;
    max-width: 404px;
    padding: 24px;
    gap: 16px;
  }

  .logo-box {
    width: 40px;
    height: 40px;
    border-radius: 10px;
    background: var(--accent-soft);
    border: 1px solid rgba(245, 180, 0, 0.25);
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .auth-title {
    margin: 0;
    font-size: 17px;
    font-weight: 650;
    letter-spacing: -0.02em;
  }

  .seg-tabs {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 4px;
    padding: 4px;
    border-radius: 10px;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
  }

  .seg-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    padding: 7px 10px;
    border-radius: 7px;
    border: none;
    background: transparent;
    color: var(--fg-secondary);
    font-size: 12.5px;
    font-weight: 500;
    cursor: pointer;
    transition: background 120ms ease, color 120ms ease;
  }

  .seg-btn.active {
    background: var(--bg-card);
    color: var(--accent);
    font-weight: 600;
    box-shadow: 0 1px 2px rgba(0, 0, 0, 0.25);
  }

  .err-banner {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 9px 12px;
    border-radius: var(--radius-sm);
    background: var(--err-soft);
    color: var(--err);
    font-size: 12.5px;
    font-weight: 500;
  }

  .submit-btn {
    width: 100%;
    padding: 10px 14px;
  }

  .otp-box {
    padding: 12px 14px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border);
    background: var(--bg-canvas);
  }

  .otp-code {
    font-size: 24px;
    letter-spacing: 0.2em;
    font-weight: 700;
    color: var(--accent);
  }
</style>
