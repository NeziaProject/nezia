<script lang="ts">
  import { onMount } from 'svelte';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { DomainCheckResult, DomainSettings } from '../lib/types';

  let { onPublicURLUpdated }: { onPublicURLUpdated?: (url: string) => void } = $props();

  let status = $state<DomainSettings | null>(null);
  let mode = $state<'zero' | 'domain'>('zero');
  let domainInput = $state('');
  let publicSubOnly = $state(true);
  let showGuide = $state(false);
  let checking = $state(false);
  let applying = $state(false);
  let checkRes = $state<DomainCheckResult | null>(null);

  const ru = $derived(app.lang === 'ru');

  async function load() {
    try {
      const s = await api.getDomainSettings();
      status = s;
      const d = s.configured_domain || s.active_domain || '';
      domainInput = d;
      mode = d ? 'domain' : 'zero';
      publicSubOnly = d ? s.public_sub_only : true;
    } catch {
      /* handled softly */
    }
  }

  onMount(load);

  async function copyVal(text: string) {
    if (!text) return;
    if (await copyText(text)) {
      app.toast(app.t('copied'));
    } else {
      app.toast(text);
    }
  }

  async function copyIP() {
    if (!status?.server_ip) return;
    await copyVal(status.server_ip);
  }

  async function runCheck() {
    const d = domainInput.trim();
    if (!d) return;
    checking = true;
    checkRes = null;
    try {
      checkRes = await api.checkDomain(d);
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Check failed', 'err');
    } finally {
      checking = false;
    }
  }

  async function applyChanges() {
    const targetDomain = mode === 'domain' ? domainInput.trim() : '';
    if (mode === 'domain' && !targetDomain) {
      app.toast(ru ? 'Укажите доменное имя' : 'Enter a domain name', 'err');
      return;
    }
    applying = true;
    try {
      const res = await api.applyDomain({
        domain: targetDomain,
        public_sub_only: mode === 'domain' ? publicSubOnly : false,
        update_public_url: mode === 'domain',
      });
      if (res.domain && onPublicURLUpdated) {
        onPublicURLUpdated(`https://${res.domain}`);
      }
      app.toast(
        res.restart_scheduled
          ? ru
            ? 'Сохранено. Сервис перезапустится через 2–3 сек для применения HTTPS…'
            : 'Saved. Control Plane is restarting (2–3s) to apply HTTPS…'
          : app.t('saved')
      );
      if (res.restart_scheduled) {
        setTimeout(() => void load(), 4000);
      } else {
        await load();
      }
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Apply failed', 'err');
    } finally {
      applying = false;
    }
  }
</script>

<div class="card stack" style="gap:14px">
  <div class="row-between" style="flex-wrap:wrap;gap:10px">
    <div>
      <h2 class="section-title">
        <span class="accent-ico"><Icon name="lock" size={15} /></span>
        {ru ? 'Домен и авто-HTTPS (Let’s Encrypt)' : 'Domain & Auto-HTTPS (Let’s Encrypt)'}
        <HelpTip topic="zero_exposure_domain" />
      </h2>
      <p class="card-desc">
        {ru
          ? 'Выберите режим доступа: полная изоляция (Zero-Exposure) или свой/бесплатный домен с автоматическим сертификатом Let’s Encrypt.'
          : 'Choose access mode: strict Zero-Exposure (no public ports) or a custom/free domain with automatic Let’s Encrypt HTTPS.'}
      </p>
    </div>

    {#if status}
      {#if status.cert_status === 'active'}
        <span class="badge badge-ok mono">
          <Icon name="check" size={11} />
          HTTPS · {status.active_domain}
        </span>
      {:else if status.cert_status === 'pending'}
        <span class="badge badge-warn mono">
          <Icon name="clock" size={11} />
          {ru ? 'Ожидает сертификат' : 'Cert pending'} · {status.active_domain}
        </span>
      {:else}
        <span class="badge mono">
          <Icon name="shield" size={11} />
          Zero-Exposure
        </span>
      {/if}
    {/if}
  </div>

  {#if status?.managed_by_env}
    <div class="surface" style="font-size:12.5px;border-color:rgba(245,180,0,0.35)">
      <strong style="color:var(--accent)">NEZIA_DOMAIN={status.active_domain}</strong> —
      {ru
        ? 'домен закреплён в /etc/nezia/serve.env. Чтобы менять его из WebUI, уберите переменную NEZIA_DOMAIN там и перезапустите службу.'
        : 'domain is pinned via NEZIA_DOMAIN in /etc/nezia/serve.env. Remove it there to manage HTTPS from WebUI.'}
    </div>
  {/if}

  {#if status && (status.vpn_url || status.ssh_tunnel_cmd || status.active_domain)}
    <div class="surface access-box stack" style="gap:10px">
      <div class="row-between" style="gap:8px;flex-wrap:wrap">
        <strong style="font-size:12.5px;display:inline-flex;align-items:center;gap:6px">
          <Icon name="network" size={13} />
          {ru ? 'Как подключиться к панели управления' : 'How to Access Control Plane'}
        </strong>
        <span class="mono subtle" style="font-size:11px">CLI: nezia status</span>
      </div>

      {#if status.vpn_url}
        <div class="access-row">
          <div class="row" style="gap:6px;flex-wrap:wrap">
            <span class="access-label">{ru ? 'Через VPN:' : 'Via VPN:'}</span>
            <button type="button" class="ip-chip mono" style="margin-left:0" onclick={() => void copyVal(status?.vpn_url ?? '')} title={app.t('copy')}>
              {status.vpn_url}
              <Icon name="copy" size={11} />
            </button>
            {#each status.vpn_interfaces ?? [] as iface (iface)}
              <span class="badge mono">{iface}</span>
            {/each}
          </div>
          <div class="access-hint">
            {ru
              ? `Доступно при активном подключении к VPN (самоподписанный TLS). Если в приложении включён Split Tunneling — добавьте ${status.vpn_ip || status.vpn_url} в VPN.`
              : `Reachable while VPN is connected (self-signed TLS). If client Split Tunneling is enabled, add ${status.vpn_ip || status.vpn_url} to VPN.`}
          </div>
        </div>
      {/if}

      {#if status.ssh_tunnel_cmd}
        <div class="access-row">
          <div class="row" style="gap:6px;flex-wrap:wrap">
            <span class="access-label">{ru ? 'Без VPN (SSH):' : 'Without VPN (SSH):'}</span>
            <button type="button" class="ip-chip mono" style="margin-left:0" onclick={() => void copyVal(status?.ssh_tunnel_cmd ?? '')} title={app.t('copy')}>
              {status.ssh_tunnel_cmd}
              <Icon name="copy" size={11} />
            </button>
          </div>
          {#if status.loopback_addr}
            <div class="access-hint mono">
              {ru ? 'Затем откройте в браузере:' : 'Then open in browser:'} http://{status.loopback_addr}
            </div>
          {/if}
        </div>
      {/if}

      {#if status.active_domain}
        <div class="access-row">
          <div class="row" style="gap:6px;flex-wrap:wrap">
            <span class="access-label">{ru ? 'Публичный HTTPS:' : 'Public HTTPS:'}</span>
            <button type="button" class="ip-chip mono" style="margin-left:0" onclick={() => void copyVal(`https://${status?.active_domain ?? ''}`)} title={app.t('copy')}>
              https://{status.active_domain}
              <Icon name="copy" size={11} />
            </button>
            <span class="badge">
              {status.public_sub_only
                ? (ru ? 'Только /sub/*' : '/sub/* only')
                : (ru ? 'Панель + /sub/*' : 'Panel + /sub/*')}
            </span>
          </div>
        </div>
      {/if}

      {#if status.mtls_addr}
        <div class="access-hint">
          <strong class="mono">{status.mtls_addr}</strong> —
          {ru ? 'порт Fleet mTLS только для агентов (браузер туда не подключается).' : 'Fleet mTLS port for agents only (not for browser access).'}
        </div>
      {/if}
    </div>
  {/if}

  <div class="seg" role="group" aria-label="HTTPS mode">
    <button
      type="button"
      class={['seg-option', { active: mode === 'zero' }]}
      disabled={status?.managed_by_env}
      onclick={() => (mode = 'zero')}
    >
      <Icon name="shield" size={13} />
      {ru ? 'Zero-Exposure (без домена)' : 'Zero-Exposure (No Domain)'}
    </button>
    <button
      type="button"
      class={['seg-option', { active: mode === 'domain' }]}
      onclick={() => (mode = 'domain')}
    >
      <Icon name="lock" size={13} />
      {ru ? 'Домен + Let’s Encrypt HTTPS' : 'Domain + Let’s Encrypt HTTPS'}
    </button>
  </div>

  {#if mode === 'zero'}
    <div class="surface" style="font-size:12.5px;line-height:1.55">
      {ru
        ? 'Порты 80 и 443 закрыты от интернета. Панель открывается только внутри VPN или через защищённый SSH-туннель (Nezia Helper). Конфиги выдаются напрямую файлом .conf, QR-кодом или через Telegram-бота.'
        : 'TCP ports 80 and 443 stay closed to the internet. The panel is reachable only inside VPN or via an encrypted SSH tunnel (Nezia Helper). Configs are delivered via .conf, Multi-QR, or the Telegram Bot.'}
    </div>
  {:else}
    <div class="stack" style="gap:12px">
      <!-- Free Domain 2-Minute Guide -->
      <div class="surface stack" style="gap:8px;padding:12px">
        <button
          type="button"
          class="row-between guide-toggle"
          onclick={() => (showGuide = !showGuide)}
        >
          <span class="row" style="gap:7px;font-weight:600;font-size:12.5px">
            <Icon name="link" size={13} />
            {ru ? 'Нет домена? Бесплатный домен за 2 минуты (deSEC / DuckDNS)' : 'No domain yet? Get a free domain in 2 minutes (deSEC / DuckDNS)'}
          </span>
          <Icon name="chevron" size={13} />
        </button>

        {#if showGuide}
          <div class="stack" style="gap:8px;font-size:12.5px;line-height:1.5;padding-top:4px">
            <div class="row" style="gap:8px;flex-wrap:wrap">
              <a class="btn btn-sm" href="https://desec.io/" target="_blank" rel="noreferrer">
                1. deSEC (*.dedyn.io) — {ru ? 'рекомендуем' : 'recommended'}
              </a>
              <a class="btn btn-sm" href="https://www.duckdns.org/" target="_blank" rel="noreferrer">
                DuckDNS (*.duckdns.org)
              </a>
            </div>
            <ol style="margin:0;padding-left:18px;display:grid;gap:4px">
              <li>
                {ru
                  ? 'Создайте бесплатный поддомен (например, myvpn.dedyn.io). Оба сервиса в списке PSL — у вас свой отдельный лимит Let’s Encrypt. Не используйте nip.io / sslip.io.'
                  : 'Register a free subdomain (e.g. myvpn.dedyn.io). Both are PSL-listed with dedicated Let’s Encrypt rate limits. Avoid nip.io / sslip.io.'}
              </li>
              <li>
                {ru ? 'Направьте A-запись домена на IP этого сервера:' : 'Point the domain A record to this server IP:'}
                {#if status?.server_ip}
                  <button type="button" class="ip-chip mono" onclick={copyIP} title={app.t('copy')}>
                    {status.server_ip}
                    <Icon name="copy" size={11} />
                  </button>
                {/if}
              </li>
              <li>
                {ru
                  ? 'Убедитесь, что порт TCP 443 открыт в фаерволе VDS (порт 80 опционален для редиректа), нажмите «Проверить DNS» и затем «Применить».'
                  : 'Make sure TCP port 443 is open in your VDS firewall (port 80 is optional for redirect), click Check DNS, then Apply.'}
              </li>
            </ol>
          </div>
        {/if}
      </div>

      <!-- Domain input + DNS check -->
      <div class="field" style="max-width:560px">
        <label for="dom-input">{ru ? 'Доменное имя (FQDN)' : 'Domain Name (FQDN)'}</label>
        <div class="row" style="gap:8px;flex-wrap:wrap">
          <input
            id="dom-input"
            class="input mono"
            style="flex:1;min-width:220px"
            bind:value={domainInput}
            disabled={status?.managed_by_env}
            placeholder="myvpn.dedyn.io"
          />
          <button
            type="button"
            class="btn"
            disabled={checking || !domainInput.trim()}
            onclick={runCheck}
          >
            <Icon name="refresh" size={13} />
            {checking
              ? ru
                ? 'Проверяю…'
                : 'Checking…'
              : ru
                ? 'Проверить DNS'
                : 'Check DNS'}
          </button>
        </div>
      </div>

      {#if checkRes}
        <div class="surface stack" style="gap:6px;font-size:12.5px">
          <div class="row" style="gap:8px;flex-wrap:wrap">
            {#if checkRes.valid && checkRes.dns_matches}
              <span class="badge badge-ok">
                <Icon name="check" size={11} />
                {ru ? 'DNS указывает на этот сервер' : 'DNS points to this server'}
              </span>
            {:else if checkRes.valid && (checkRes.resolved_ips?.length ?? 0) > 0}
              <span class="badge badge-warn">
                <Icon name="warn" size={11} />
                {ru ? 'IP в DNS не совпадает' : 'DNS IP mismatch'}
              </span>
            {:else}
              <span class="badge badge-err">
                <Icon name="x" size={11} />
                {ru ? 'DNS не найден / неверный домен' : 'DNS not resolved / invalid domain'}
              </span>
            {/if}

            {#if checkRes.provider_hint}
              <span class="badge badge-ok">{checkRes.provider_hint}</span>
            {/if}

            {#if checkRes.can_bind_443}
              <span class="badge badge-ok">TCP :443 ready</span>
            {:else}
              <span class="badge badge-warn">CAP_NET_BIND_SERVICE missing</span>
            {/if}
          </div>

          {#if checkRes.resolved_ips && checkRes.resolved_ips.length > 0}
            <div class="mono subtle" style="font-size:11.5px">
              DNS: {checkRes.resolved_ips.join(', ')}
              {#if checkRes.expected_ip} · Server: {checkRes.expected_ip}{/if}
            </div>
          {/if}

          {#if checkRes.warnings && checkRes.warnings.length > 0}
            {#each checkRes.warnings as w (w)}
              <div style="color:var(--warn);font-size:12px">• {w}</div>
            {/each}
          {/if}
        </div>
      {/if}

      <!-- Zero-Exposure /sub-only toggle -->
      <label class="switch-row">
        <span class="switch-meta">
          <span class="switch-title">
            {ru
              ? 'Снаружи только /sub/* (админка только через VPN / SSH)'
              : 'Public /sub/* only (Admin panel stays VPN / SSH only)'}
          </span>
          <span class="switch-sub">
            {ru
              ? 'Рекомендуется: клиенты открывают ссылки /sub/<token> по HTTPS с зелёным замком, а админка снаружи отдаёт 404 и доступна только из VPN или Nezia Helper.'
              : 'Recommended: end users open /sub/<token> over public HTTPS, while the admin UI returns 404 on public IPs and stays reachable only over VPN or Nezia Helper.'}
          </span>
        </span>
        <input class="switch" type="checkbox" bind:checked={publicSubOnly} />
      </label>

      {#if status?.cert_expires_at}
        <div class="mono subtle" style="font-size:11.5px">
          {ru ? 'Сертификат' : 'Certificate'}: {status.cert_issuer || "Let's Encrypt"} ·
          {ru ? 'действует до' : 'valid until'} {new Date(status.cert_expires_at).toLocaleDateString()}
        </div>
      {/if}

      {#if status && !status.can_bind_443}
        <div class="surface" style="font-size:12px;border-color:rgba(245,180,0,0.35)">
          <strong>{ru ? 'Права на порт 443:' : 'Port 443 capability:'}</strong>
          {ru
            ? 'У службы nezia.service нет CAP_NET_BIND_SERVICE. Выполните на сервере:'
            : 'nezia.service lacks CAP_NET_BIND_SERVICE. Run on the host:'}
          <pre class="code-box" style="margin-top:6px">sudo systemctl edit nezia --force --stdin &lt;&lt;'EOF'
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
EOF
sudo systemctl daemon-reload && sudo systemctl restart nezia</pre>
        </div>
      {/if}
    </div>
  {/if}

  <div class="card-footer">
    <button
      type="button"
      class="btn btn-primary"
      disabled={applying || (status?.managed_by_env && mode === 'zero')}
      onclick={applyChanges}
    >
      {applying
        ? ru
          ? 'Применяю…'
          : 'Applying…'
        : mode === 'domain'
          ? ru
            ? 'Включить HTTPS и перезапустить'
            : 'Enable HTTPS & Restart'
          : ru
            ? 'Переключить на Zero-Exposure'
            : 'Switch to Zero-Exposure'}
    </button>
  </div>
</div>

<style>
  .guide-toggle {
    background: none;
    border: none;
    color: var(--text);
    cursor: pointer;
    padding: 0;
    width: 100%;
    text-align: left;
  }
  .ip-chip {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    margin-left: 4px;
    padding: 2px 7px;
    border-radius: 6px;
    border: 1px solid var(--border);
    background: var(--bg-soft);
    color: var(--accent);
    cursor: pointer;
    font-size: 12px;
  }
  .ip-chip:hover {
    border-color: var(--accent);
  }
  .access-box {
    padding: 12px;
    font-size: 12px;
  }
  .access-row {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .access-label {
    font-weight: 600;
    color: var(--fg-secondary);
  }
  .access-hint {
    font-size: 11.5px;
    color: var(--fg-muted);
    line-height: 1.45;
  }
  .switch-row {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: 14px;
    padding: 12px;
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    background: var(--bg-soft);
    cursor: pointer;
  }
  .switch-meta {
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .switch-title {
    font-weight: 600;
    font-size: 13px;
  }
  .switch-sub {
    font-size: 12px;
    color: var(--text-muted);
    line-height: 1.45;
  }
</style>
