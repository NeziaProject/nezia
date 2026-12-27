<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { NodeItem, SSHProbeResult } from '../lib/types';
  import CpsGeneratorBar from './CpsGeneratorBar.svelte';
  import Icon, { type IconName } from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  function pickRandomPort(): number {
    const buf = new Uint32Array(1);
    crypto.getRandomValues(buf);
    return 30000 + (buf[0]! % 30001);
  }

  interface Props {
    open: boolean;
    defaultControlPlaneUrl?: string;
    existingNodes?: NodeItem[];
    onclose: () => void;
    oncreated: () => void;
  }

  let { open, defaultControlPlaneUrl = '', existingNodes = [], onclose, oncreated }: Props = $props();

  type Mode = 'ssh' | 'manual';
  type Role = 'standalone' | 'relay' | 'entry' | 'exit';
  type Engine = 'auto' | 'kernel' | 'userspace' | 'docker';

  let mode = $state<Mode>('ssh');
  let sshAuthType = $state<'password' | 'key'>('password');
  let sshHost = $state('');
  let sshPort = $state(22);
  let sshUser = $state('root');
  let sshPassword = $state('');
  let sshPrivateKey = $state('');
  let probe = $state<SSHProbeResult | null>(null);
  let controlPlaneUrl = $state(typeof window !== 'undefined' ? window.location.origin : '');
  let cpUrlTouched = $state(false);
  let installStartedAt = $state(0);
  let nowMs = $state(Date.now());

  $effect(() => {
    if (!cpUrlTouched) {
      if (defaultControlPlaneUrl) {
        controlPlaneUrl = defaultControlPlaneUrl;
      } else if (typeof window !== 'undefined' && !controlPlaneUrl) {
        controlPlaneUrl = window.location.origin;
      }
    }
  });

  $effect(() => {
    if (!busy || !installStartedAt) return;
    nowMs = Date.now();
    const timer = setInterval(() => {
      nowMs = Date.now();
    }, 1000);
    return () => clearInterval(timer);
  });

  const installElapsedSec = $derived(
    installStartedAt > 0 ? Math.max(0, Math.floor((nowMs - installStartedAt) / 1000)) : 0
  );
  const cpUrlLooksPrivate = $derived(
    /^https?:\/\/(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|127\.|localhost)/i.test(controlPlaneUrl.trim())
  );

  let name = $state('');
  let role = $state<Role>('standalone');
  let engine = $state<Engine>('auto');
  let endpoint = $state('');
  let safeMerge = $state(false);
  let turnkeySetup = $state(true);
  let awgPort = $state(pickRandomPort());
  let awgI1 = $state('');
  let upgradeKernelAndReboot = $state(false);
  let targetExitNodeId = $state('');
  let revealedToken = $state('');
  let busy = $state(false);
  let enablingMTLS = $state(false);
  let errorMsg = $state('');

  async function enableFleetMTLSInline(): Promise<void> {
    enablingMTLS = true;
    errorMsg = '';
    try {
      await api.putMTLSSettings({ enabled: true, addr: ':8443' });
      app.toast(isRu ? 'Включаем Fleet mTLS (:8443) и перезапускаем CP…' : 'Enabling Fleet mTLS (:8443) and restarting CP…', 'info');
      for (let i = 0; i < 18; i++) {
        await new Promise((r) => setTimeout(r, 1000));
        try {
          const res = await api.getMTLSSettings();
          if (res.enabled && res.recommended_url) {
            controlPlaneUrl = res.recommended_url;
            cpUrlTouched = true;
            app.toast(isRu ? `Fleet mTLS активен: ${res.recommended_url}` : `Fleet mTLS active: ${res.recommended_url}`);
            return;
          }
        } catch {
          // restarting
        }
      }
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Failed to enable Fleet mTLS';
    } finally {
      enablingMTLS = false;
    }
  }

  const exitCandidates = $derived(
    existingNodes.filter((n) => n.role === 'exit' || n.role === 'standalone')
  );
  const isCleanHost = $derived(
    Boolean(probe && probe.amnezia_containers.length === 0 && probe.host_awg_interfaces.length === 0)
  );
  const probeHeadersMissing = $derived(
    Boolean(probe && probe.kernel_headers_available === false && !probe.has_awg_kmod)
  );
  const needsTurnkeyRebootConsent = $derived(
    Boolean(
      mode === 'ssh' &&
      turnkeySetup &&
      role !== 'relay' &&
      isCleanHost &&
      engine !== 'docker' &&
      engine !== 'userspace' &&
      probeHeadersMissing
    )
  );

  const roles: Array<{ id: Role; icon: IconName }> = [
    { id: 'standalone', icon: 'server' },
    { id: 'relay', icon: 'network' },
    { id: 'entry', icon: 'router' },
    { id: 'exit', icon: 'shield' },
  ];

  // Allowed engines depend strictly on the selected role and (when probed) server state
  const allowedEngines = $derived.by((): Engine[] => {
    if (role === 'relay') return [];
    if (role === 'entry' || role === 'exit') return ['auto', 'kernel', 'userspace'];
    if (mode === 'ssh' && probe) {
      return probe.has_docker || probe.amnezia_containers.length > 0
        ? ['docker', 'auto', 'kernel', 'userspace']
        : ['auto', 'kernel', 'userspace'];
    }
    return ['auto', 'kernel', 'userspace', 'docker'];
  });

  // Safe-Merge only applies when adopting existing VPN containers/interfaces (never for relay or clean host)
  const canUseSafeMerge = $derived.by(() => {
    if (role === 'relay') return false;
    if (mode === 'ssh' && probe) {
      if (role === 'standalone') {
        return engine === 'docker' || probe.amnezia_containers.length > 0 || probe.host_awg_interfaces.length > 0;
      }
      return probe.host_awg_interfaces.length > 0;
    }
    return role === 'standalone' && engine === 'docker';
  });

  // Auto-correct engine & safeMerge whenever role changes
  $effect(() => {
    if (role === 'relay') {
      engine = 'kernel';
      safeMerge = false;
      return;
    }
    if (allowedEngines.length > 0 && !allowedEngines.includes(engine)) {
      engine = allowedEngines[0]!;
    }
    if (!canUseSafeMerge) {
      safeMerge = false;
    } else if (engine === 'docker') {
      safeMerge = true;
    }
  });

  function resetAndClose(): void {
    revealedToken = '';
    probe = null;
    sshPassword = '';
    sshPrivateKey = '';
    errorMsg = '';
    cpUrlTouched = false;
    installStartedAt = 0;
    turnkeySetup = true;
    awgPort = pickRandomPort();
    awgI1 = '';
    upgradeKernelAndReboot = false;
    targetExitNodeId = '';
    onclose();
  }

  async function runProbe(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    errorMsg = '';
    busy = true;
    try {
      const res = await api.sshProbeNode({
        host: sshHost.trim(),
        port: Number(sshPort) || 22,
        user: sshUser.trim() || 'root',
        password: sshAuthType === 'password' ? sshPassword : '',
        private_key_pem: sshAuthType === 'key' ? sshPrivateKey : '',
      });
      probe = res;
      if (!name.trim()) {
        name = sshHost.trim().replace(/[^a-zA-Z0-9-]/g, '-').slice(0, 24) || 'vds-node';
      }
      if (!endpoint.trim()) {
        endpoint = sshHost.trim();
      }
      role = 'standalone';
      engine = res.recommended_engine;
      safeMerge = res.recommended_safe_merge;
      awgPort = pickRandomPort();
      awgI1 = '';
      upgradeKernelAndReboot = false;
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'SSH probe failed';
    } finally {
      busy = false;
    }
  }

  async function submitBootstrap(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!probe) return;
    errorMsg = '';
    busy = true;
    installStartedAt = Date.now();
    try {
      await api.sshBootstrapNode({
        name: name.trim(),
        role,
        engine: role === 'relay' ? 'kernel' : engine,
        safe_merge: canUseSafeMerge ? safeMerge : false,
        endpoint: endpoint.trim() || sshHost.trim(),
        host: sshHost.trim(),
        port: Number(sshPort) || 22,
        user: sshUser.trim() || 'root',
        password: sshAuthType === 'password' ? sshPassword : '',
        private_key_pem: sshAuthType === 'key' ? sshPrivateKey : '',
        expected_host_key_sha256: probe.host_key_sha256,
        control_plane_url: controlPlaneUrl.trim(),
        auto_harden: turnkeySetup,
        auto_setup_awg: turnkeySetup && role !== 'relay' && engine !== 'docker' && isCleanHost,
        awg_engine: engine === 'userspace' ? 'userspace' : 'kernel',
        upgrade_kernel_and_reboot: needsTurnkeyRebootConsent && upgradeKernelAndReboot,
        awg_port: turnkeySetup && role !== 'relay' && engine !== 'docker' && isCleanHost ? Number(awgPort) || 0 : 0,
        awg_i1: turnkeySetup && role !== 'relay' && engine !== 'docker' && isCleanHost ? awgI1.trim() : '',
        target_exit_node_id: role === 'relay' ? targetExitNodeId : '',
      });
      app.toast(app.t('saved'));
      oncreated();
      resetAndClose();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'SSH bootstrap failed';
    } finally {
      busy = false;
      installStartedAt = 0;
    }
  }

  async function submitManual(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    errorMsg = '';
    busy = true;
    try {
      const res = await api.enrolNode({
        name: name.trim(),
        role,
        engine: role === 'relay' ? 'kernel' : engine,
        endpoint: endpoint.trim(),
        safe_merge: canUseSafeMerge ? safeMerge : false,
      });
      revealedToken = res.agent_token;
      name = '';
      endpoint = '';
      app.toast(app.t('saved'));
      oncreated();
    } catch (err) {
      errorMsg = err instanceof ApiError ? err.message : 'Enrol failed';
    } finally {
      busy = false;
    }
  }

  const isRu = $derived(app.lang === 'ru');
</script>

<ModalSheet {open} title={app.t('enrol_node')} onclose={resetAndClose}>
  {#if revealedToken}
    <div class="stack">
      <p class="muted" style="margin:0;font-size:12.5px">
        {isRu ? 'Одноразовый токен агента NEZIA_AGENT_TOKEN (скопируйте сейчас):' : 'One-time NEZIA_AGENT_TOKEN (copy now):'}
      </p>
      <pre class="code-box">{revealedToken}</pre>
      <button
        type="button"
        class="btn btn-primary"
        onclick={async () => {
          if (await copyText(revealedToken)) app.toast(app.t('copied'));
        }}
      >
        <Icon name="copy" size={14} />
        {app.t('copy')}
      </button>
    </div>
  {:else}
    <div class="stack" style="gap:14px">
      <div class="seg-tabs">
        <button type="button" class={['seg-btn', { active: mode === 'ssh' }]} onclick={() => { mode = 'ssh'; errorMsg = ''; }}>
          <Icon name="terminal" size={14} />
          {isRu ? 'По SSH (с разведкой)' : 'SSH Auto (Probe First)'}
        </button>
        <button type="button" class={['seg-btn', { active: mode === 'manual' }]} onclick={() => { mode = 'manual'; errorMsg = ''; }}>
          <Icon name="key" size={14} />
          {isRu ? 'Вручную (токен)' : 'Manual Token'}
        </button>
      </div>

      {#if errorMsg}
        <div class="alert-warn" style="color:var(--err);background:var(--err-soft);border-color:rgba(239,68,68,0.3)">
          <Icon name="warn" size={14} />
          <span>{errorMsg}</span>
        </div>
      {/if}

      {#if mode === 'ssh' && !probe}
        <!-- STEP 1: Read-Only SSH Probe -->
        <form class="stack" onsubmit={runProbe}>
          <p class="muted" style="margin:0;font-size:12.5px">
            {isRu
              ? 'Шаг 1 из 2: подключимся в режиме чтения, определим ОС, Docker/Amnezia и покажем подходящие варианты установки.'
              : 'Step 1 of 2: read-only inspection of OS, kernel, and existing Docker/Amnezia before choosing setup mode.'}
          </p>
          <div class="row">
            <div class="field" style="flex:2">
              <label for="ssh-host">Host / IP</label>
              <input id="ssh-host" class="input mono" bind:value={sshHost} required placeholder="198.51.100.20" />
            </div>
            <div class="field" style="flex:1">
              <label for="ssh-port">{isRu ? 'Порт' : 'Port'}</label>
              <input id="ssh-port" class="input mono" type="number" bind:value={sshPort} min="1" max="65535" />
            </div>
          </div>

          <div class="row">
            <div class="field" style="flex:1">
              <label for="ssh-user">{isRu ? 'Логин SSH' : 'SSH User'}</label>
              <input id="ssh-user" class="input mono" bind:value={sshUser} required />
            </div>
            <div class="field" style="flex:1">
              <label for="ssh-auth-sel">{isRu ? 'Авторизация' : 'Auth Method'}</label>
              <select id="ssh-auth-sel" class="select" bind:value={sshAuthType}>
                <option value="password">{isRu ? 'Пароль' : 'Password'}</option>
                <option value="key">{isRu ? 'Приватный SSH-ключ' : 'SSH Private Key'}</option>
              </select>
            </div>
          </div>

          {#if sshAuthType === 'password'}
            <div class="field">
              <label for="ssh-pass">{app.t('password')}</label>
              <input id="ssh-pass" class="input" type="password" bind:value={sshPassword} required autocomplete="off" />
            </div>
          {:else}
            <div class="field">
              <label for="ssh-key">{isRu ? 'Приватный ключ (PEM / OpenSSH)' : 'Private Key (PEM / OpenSSH)'}</label>
              <textarea id="ssh-key" class="textarea mono" rows="4" bind:value={sshPrivateKey} required placeholder={isRu ? 'Вставьте приватный OpenSSH / PEM ключ' : 'Paste OpenSSH / PEM private key'}></textarea>
            </div>
          {/if}

          <div class="surface muted" style="font-size:11.5px;padding:8px 10px">
            <Icon name="lock" size={12} />
            {isRu
              ? ' Логин и пароль/ключ используются разово в памяти и никогда не сохраняются на сервере.'
              : ' Credentials are used once in memory and never stored in SQLite or logs.'}
          </div>

          <div class="row-between">
            <button type="button" class="btn" onclick={resetAndClose}>{app.t('cancel')}</button>
            <button type="submit" class="btn btn-primary" disabled={busy}>
              <Icon name="search" size={14} />
              {busy ? (isRu ? 'Разведка…' : 'Probing…') : isRu ? 'Разведать сервер' : 'Probe Server'}
            </button>
          </div>
        </form>
      {:else}
        <!-- STEP 2 (after SSH probe) OR Manual Token Mode -->
        <form class="stack" onsubmit={mode === 'ssh' ? submitBootstrap : submitManual}>
          {#if mode === 'ssh' && probe}
            <div class="probe-card stack" style="gap:6px">
              <div class="row-between">
                <strong style="font-size:12.5px;color:var(--ok)">
                  <Icon name="check" size={13} />
                  {isRu ? 'Разведка завершена' : 'Server Probed'}
                </strong>
                <span class="mono muted" style="font-size:11px">{probe.arch} · {probe.ram_mb} MB RAM</span>
              </div>
              <div class="mono" style="font-size:11.5px">{probe.os} · Linux {probe.kernel}</div>
              <div class="pills">
                {#if probe.amnezia_containers.length > 0}
                  <span class="badge badge-accent">Amnezia Docker: {probe.amnezia_containers.join(', ')}</span>
                {:else if probe.host_awg_interfaces.length > 0}
                  <span class="badge badge-ok">Host AWG: {probe.host_awg_interfaces.join(', ')}</span>
                {:else}
                  <span class="badge">{isRu ? 'Чистый сервер' : 'Clean server'}</span>
                {/if}
                {#if probe.has_awg_kmod}<span class="badge badge-ok">AWG kmod</span>{/if}
                {#if probeHeadersMissing}
                  <span class="badge badge-warn">
                    {isRu ? 'Нет заголовков ядра (реком. Userspace)' : 'No kernel headers (Userspace rec.)'}
                  </span>
                {/if}
                {#if probe.has_agent}<span class="badge badge-warn">nezia-agent active</span>{/if}
              </div>
              <div class="fp-box mono">
                <span class="subtle">SSH TOFU:</span> {probe.host_key_sha256}
              </div>
            </div>
          {/if}

          <div class="field">
            <label for="enr-name">{app.t('col_name')}</label>
            <input id="enr-name" class="input" bind:value={name} required placeholder="eu-exit-1" />
          </div>

          <div class="field">
            <span class="role-label">{isRu ? 'Роль узла в сети' : 'Node Role in Fleet'}</span>
            <div class="role-grid">
              {#each roles as r (r.id)}
                <button type="button" class={['role-card', { active: role === r.id }]} onclick={() => (role = r.id)}>
                  <div class="row" style="gap:7px">
                    <span class="role-ico"><Icon name={r.icon} size={15} /></span>
                    <strong>{app.t(`role_${r.id}`)}</strong>
                  </div>
                  <p class="role-desc">{app.t(`role_${r.id}_desc`)}</p>
                </button>
              {/each}
            </div>
          </div>

          {#if role === 'relay'}
            <div class="surface stack" style="gap:8px;padding:10px 12px">
              <div class="muted" style="font-size:12px">
                <Icon name="network" size={13} />
                {isRu
                  ? ' L4-релей работает напрямую через nftables на хосте — VPN-движок и Safe-Merge не требуются.'
                  : ' L4 Relay runs directly via host nftables — no VPN engine or Safe-Merge needed.'}
              </div>
              {#if mode === 'ssh' && exitCandidates.length > 0}
                <div class="field">
                  <label for="enr-exit">{isRu ? 'Сразу пробрасывать на ноду (опционально)' : 'Auto-forward to Exit node (optional)'}</label>
                  <select id="enr-exit" class="select" bind:value={targetExitNodeId}>
                    <option value="">{isRu ? 'Настрою правила позже' : 'Configure relay rules later'}</option>
                    {#each exitCandidates as ex (ex.id)}
                      <option value={ex.id}>{ex.name} ({ex.endpoint || ex.role})</option>
                    {/each}
                  </select>
                </div>
              {/if}
            </div>
          {:else}
            <div class="field">
              <label for="enr-eng">{isRu ? 'Режим работы (движок)' : 'Dataplane Engine'}</label>
              <select id="enr-eng" class="select" bind:value={engine}>
                {#each allowedEngines as eng (eng)}
                  <option value={eng}>{app.t(`eng_${eng}`)}</option>
                {/each}
              </select>
            </div>
          {/if}

          {#if canUseSafeMerge}
            <label class="row" style="font-size:12.5px">
              <input type="checkbox" bind:checked={safeMerge} />
              {isRu ? 'Safe-Merge: сохранить существующих клиентов (Nezia Lite)' : 'Safe-Merge: preserve existing peers (Nezia Lite)'}
            </label>
          {/if}

          {#if mode === 'ssh'}
            <label class="turnkey-box">
              <input type="checkbox" bind:checked={turnkeySetup} />
              <div class="stack" style="gap:2px">
                <strong style="font-size:12.5px">
                  {#if role === 'relay'}
                    {isRu ? 'Сразу применить защиту сети (BBR, CVE, Swap, Fail2Ban)' : 'Auto-harden host (BBR, CVE, Swap, Fail2Ban)'}
                  {:else if isCleanHost && engine !== 'docker'}
                    {isRu ? 'Настроить под ключ: защита хоста + AmneziaWG 3.1+' : 'Turnkey setup: host hardening + AmneziaWG 3.1+'}
                  {:else}
                    {isRu ? 'Сразу применить защиту (docker-safe) и импортировать пиров' : 'Auto-harden (docker-safe) & adopt existing peers'}
                  {/if}
                </strong>
                <span class="muted" style="font-size:11.5px;line-height:1.35">
                  {#if role !== 'relay' && isCleanHost && engine !== 'docker'}
                    {isRu
                      ? 'После установки агента сервер сам включит D-47, Swap, Fail2Ban и развернёт AWG 3.1+ Mode A (awg0) — без лишних кликов.'
                      : 'Right after agent install, the host applies D-47, Swap, Fail2Ban and deploys AWG 3.1+ Mode A (awg0) automatically.'}
                  {:else}
                    {isRu
                      ? 'Агент сразу применит безопасный профиль защиты при первом подключении.'
                      : 'The agent applies the baseline security profile on its first heartbeat.'}
                  {/if}
                </span>
              </div>
            </label>

            {#if turnkeySetup && role !== 'relay' && isCleanHost && engine !== 'docker'}
              <div class="surface stack" style="gap:8px;padding:10px 12px">
                <div class="row" style="gap:8px;align-items:flex-end">
                  <div class="field" style="flex:1">
                    <label for="enr-awg-port">{isRu ? 'UDP-порт AWG 3.1+' : 'AWG 3.1+ UDP Port'}</label>
                    <div class="row" style="gap:6px">
                      <input id="enr-awg-port" class="input mono" type="number" min="443" max="65535" bind:value={awgPort} />
                      <button
                        type="button"
                        class="btn btn-sm"
                        title={isRu ? 'UDP 443 + QUIC 1200+ Б' : 'UDP 443 + QUIC 1200+ B'}
                        onclick={() => (awgPort = 443)}
                      >
                        443
                      </button>
                      <button
                        type="button"
                        class="btn btn-sm"
                        title={isRu ? 'Случайный порт (30000–60000)' : 'Random port (30000–60000)'}
                        onclick={() => (awgPort = pickRandomPort())}
                      >
                        🎲
                      </button>
                    </div>
                  </div>
                </div>
                <div class="stack" style="gap:6px">
                  <span class="muted" style="font-size:11.5px">{isRu ? 'I1 (CPS-мимикрия — авто если пусто):' : 'I1 (CPS mimicry — auto if empty):'}</span>
                  <CpsGeneratorBar compact listenPort={awgPort} ongenerated={(val) => (awgI1 = val)} />
                  <input class="input mono" bind:value={awgI1} placeholder={isRu ? 'Авто (под выбранный порт)' : 'Auto (matched to port)'} />
                </div>
                {#if needsTurnkeyRebootConsent}
                  <div class="alert-warn" style="flex-direction:column;gap:8px;align-items:stretch">
                    <span style="font-size:11.5px;line-height:1.4">
                      {isRu
                        ? `На сервере нет linux-headers для ядра ${probe?.kernel}. Переключитесь на Userspace (без перезагрузки) или подтвердите обновление ядра и перезагрузку VDS.`
                        : `linux-headers for kernel ${probe?.kernel} are unavailable. Switch to Userspace (no reboot) or confirm kernel upgrade & reboot.`}
                    </span>
                    <div class="row" style="gap:8px;flex-wrap:wrap">
                      <button type="button" class="btn btn-sm btn-primary" onclick={() => { engine = 'userspace'; upgradeKernelAndReboot = false; }}>
                        ⚡ {isRu ? 'Выбрать Userspace (без ребута)' : 'Use Userspace (no reboot)'}
                      </button>
                    </div>
                    <label class="row" style="gap:7px;font-size:11.5px;cursor:pointer">
                      <input type="checkbox" bind:checked={upgradeKernelAndReboot} />
                      <span>
                        {isRu
                          ? 'Или подтверждаю обновление ядра + перезагрузку (~30–60с простоя)'
                          : 'Or confirm kernel upgrade + reboot (~30–60s downtime)'}
                      </span>
                    </label>
                  </div>
                {/if}
              </div>
            {/if}
          {/if}

          <div class="field">
            <label for="enr-ep">Endpoint (IP:Port)</label>
            <input id="enr-ep" class="input mono" bind:value={endpoint} placeholder="198.51.100.10:51820" />
          </div>

          {#if mode === 'ssh'}
            <details class="cp-details" open={!defaultControlPlaneUrl || cpUrlLooksPrivate}>
              <summary class="cp-summary">
                <span>{isRu ? 'Адрес Control Plane для агента' : 'Control Plane URL for Agent'}</span>
                <span class="mono muted" style="font-size:11px">{controlPlaneUrl || '—'}</span>
              </summary>
              <div class="field" style="margin-top:8px">
                <input
                  id="enr-cp"
                  class="input mono"
                  bind:value={controlPlaneUrl}
                  oninput={() => (cpUrlTouched = true)}
                  required
                  placeholder="https://198.51.100.1:8443"
                />
                {#if cpUrlLooksPrivate}
                  <div class="alert-warn" style="margin-top:6px;flex-direction:column;align-items:stretch;gap:8px">
                    <span style="font-size:11.5px;line-height:1.4">
                      {isRu
                        ? 'Указан приватный/локальный IP: внешняя VDS не достучится до него. Включите выделенный Fleet mTLS (:8443) в 1 клик.'
                        : 'Private/local IP detected: external VDS cannot reach it. Enable dedicated Fleet mTLS (:8443) in 1 click.'}
                    </span>
                    <div>
                      <button type="button" class="btn btn-sm btn-primary" disabled={enablingMTLS} onclick={() => void enableFleetMTLSInline()}>
                        <Icon name="shield" size={12} />
                        {enablingMTLS
                          ? isRu ? 'Включаем :8443…' : 'Enabling :8443…'
                          : isRu ? 'Включить Fleet mTLS (:8443)' : 'Enable Fleet mTLS (:8443)'}
                      </button>
                    </div>
                  </div>
                {:else if defaultControlPlaneUrl && controlPlaneUrl.trim() === defaultControlPlaneUrl}
                  <span class="field-hint">
                    {isRu
                      ? 'Рекомендуемый mTLS-адрес флота — клиентские сертификаты загрузятся автоматически.'
                      : 'Recommended Fleet mTLS endpoint — client certificates will be provisioned automatically.'}
                  </span>
                {/if}
              </div>
            </details>

            {#if busy}
              <div class="install-progress" role="status" aria-live="polite">
                <div class="install-bar" aria-hidden="true"></div>
                <div class="row-between" style="gap:8px">
                  <div class="row" style="gap:8px">
                    <span class="install-dot" aria-hidden="true"></span>
                    <strong style="font-size:12.5px">
                      {isRu ? 'Устанавливаем nezia-agent по SSH…' : 'Installing nezia-agent over SSH…'}
                    </strong>
                  </div>
                  <span class="mono" style="font-size:11.5px;color:var(--accent)">{installElapsedSec}s</span>
                </div>
                <span class="muted" style="font-size:11.5px;line-height:1.45">
                  {isRu
                    ? 'Загружаем mTLS-сертификаты и systemd-юнит, ставим curl (если нет) и бинарь nezia-agent. На чистой VDS может занять до 1–2 минут.'
                    : 'Streaming mTLS certs & systemd unit, installing curl (if missing) and nezia-agent binary. May take 1–2 min on a fresh VDS.'}
                </span>
              </div>
            {/if}
          {/if}

          <div class="row-between">
            {#if mode === 'ssh'}
              <button type="button" class="btn" onclick={() => { probe = null; errorMsg = ''; }}>
                ← {isRu ? 'Назад' : 'Back'}
              </button>
              <button type="submit" class="btn btn-primary" disabled={busy || (needsTurnkeyRebootConsent && !upgradeKernelAndReboot)}>
                {busy ? (isRu ? 'Установка…' : 'Installing…') : isRu ? 'Подтвердить и установить' : 'Confirm & Install'}
              </button>
            {:else}
              <button type="button" class="btn" onclick={resetAndClose}>{app.t('cancel')}</button>
              <button type="submit" class="btn btn-primary" disabled={busy}>{app.t('create')}</button>
            {/if}
          </div>
        </form>
      {/if}
    </div>
  {/if}
</ModalSheet>

<style>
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
  }
  .seg-btn.active {
    background: var(--bg-card);
    color: var(--accent);
    font-weight: 600;
  }
  .probe-card {
    padding: 11px 12px;
    border-radius: 10px;
    border: 1px solid rgba(16, 185, 129, 0.35);
    background: var(--ok-soft);
  }
  .fp-box {
    font-size: 11px;
    word-break: break-all;
    padding: 5px 8px;
    border-radius: 6px;
    background: var(--bg-card);
    border: 1px solid var(--border);
  }
  .role-label { font-size: 12px; color: var(--fg-secondary); font-weight: 500; }
  .role-grid { display: grid; grid-template-columns: 1fr; gap: 8px; }
  @media (min-width: 480px) { .role-grid { grid-template-columns: 1fr 1fr; } }
  .role-card {
    text-align: left;
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    cursor: pointer;
    display: flex;
    flex-direction: column;
    gap: 5px;
  }
  .role-card:hover { border-color: var(--border-strong); background: var(--bg-hover); }
  .role-card.active { border-color: var(--accent); background: var(--accent-soft); }
  .role-ico { color: var(--accent); display: inline-flex; }
  .role-desc { margin: 0; font-size: 11.5px; line-height: 1.4; color: var(--fg-secondary); }
  .turnkey-box {
    display: flex;
    align-items: flex-start;
    gap: 9px;
    padding: 10px 12px;
    border-radius: 10px;
    border: 1px solid rgba(16, 185, 129, 0.35);
    background: var(--ok-soft);
    cursor: pointer;
  }
  .cp-details {
    padding: 8px 11px;
    border-radius: 9px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
  }
  .cp-summary {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 12px;
    color: var(--fg-secondary);
    cursor: pointer;
  }
  .install-progress {
    position: relative;
    overflow: hidden;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 11px 12px;
    border-radius: 10px;
    border: 1px solid rgba(245, 180, 0, 0.38);
    background: var(--accent-soft);
  }
  .install-bar {
    position: absolute;
    inset: 0 0 auto 0;
    height: 2px;
    background: linear-gradient(90deg, transparent, var(--accent), transparent);
    background-size: 50% 100%;
    animation: enr-slide 1.4s ease-in-out infinite;
  }
  .install-dot {
    width: 8px;
    height: 8px;
    border-radius: 999px;
    background: var(--accent);
    animation: enr-pulse 1.5s ease-in-out infinite;
  }
  @keyframes enr-slide {
    0% { transform: translateX(-100%); }
    100% { transform: translateX(200%); }
  }
  @keyframes enr-pulse {
    0%, 100% { box-shadow: 0 0 0 0 rgba(245, 180, 0, 0.55); }
    50% { box-shadow: 0 0 0 6px rgba(245, 180, 0, 0); }
  }
</style>
