<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type { NodeItem } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    node: NodeItem | null;
    open: boolean;
    onclose: () => void;
    onstarted: (info: { targetGen: number; detail: string }) => void;
  }

  let { node, open, onclose, onstarted }: Props = $props();

  let disablePasswordAuth = $state(true);
  let changePort = $state(false);
  let sshPort = $state(22);
  let authorizedKey = $state('');
  let busy = $state(false);
  let error = $state('');

  const ru = $derived(app.lang === 'ru');
  const sys = $derived(node?.last_audit?.system);
  const currentPort = $derived(sys?.ssh_port ?? 22);
  const keysCount = $derived(sys?.ssh_authorized_keys_count ?? 0);

  function parseSemVerTuple(raw: string | undefined): [number, number, number] {
    const m = (raw ?? '').trim().replace(/^v/, '').match(/^(\d+)\.(\d+)\.(\d+)/);
    if (!m) return [0, 0, 0];
    return [Number(m[1]), Number(m[2]), Number(m[3])];
  }

  const agentSupportsSSHHarden = $derived.by(() => {
    const [maj, min] = parseSemVerTuple(node?.agent_version);
    return maj > 1 || (maj === 1 && min >= 5);
  });

  const keyInputTrimmed = $derived(authorizedKey.trim());
  const needsKeyFirst = $derived(disablePasswordAuth && keysCount === 0 && keyInputTrimmed === '');

  $effect(() => {
    if (!open || !node) {
      error = '';
      return;
    }
    disablePasswordAuth = !sys?.ssh_password_auth_off;
    changePort = false;
    sshPort = currentPort;
    authorizedKey = '';
    error = '';
  });

  async function submit(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!node) return;
    error = '';
    busy = true;
    try {
      const targetPort = changePort && Number(sshPort) !== currentPort ? Number(sshPort) : 0;
      const res = await api.hardenNodeSSH(node.id, {
        disable_password_auth: disablePasswordAuth,
        ssh_port: targetPort,
        authorized_key: keyInputTrimmed,
      });
      const detail = [
        disablePasswordAuth ? (ru ? 'SSH только по ключам' : 'SSH key-only') : '',
        targetPort ? `:${targetPort}` : '',
      ]
        .filter(Boolean)
        .join(' · ');
      app.toast(
        ru ? 'Настройка SSH поставлена в очередь агенту' : 'SSH hardening queued on agent',
        'info'
      );
      onstarted({ targetGen: res.desired_generation, detail });
      onclose();
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Failed to queue SSH hardening';
    } finally {
      busy = false;
    }
  }
</script>

<ModalSheet
  {open}
  title={`${node?.name ?? ''} · ${ru ? 'Защита SSH (Zero-SSH)' : 'SSH Hardening (Zero-SSH)'}`}
  {onclose}
>
  {#if node}
    <form class="stack" style="gap:14px" onsubmit={submit}>
      <p class="muted" style="margin:0;font-size:12.5px;line-height:1.45">
        {ru
          ? 'Агент безопасно настроит /etc/ssh/sshd_config.d/00-nezia-hardening.conf, проверит конфигурацию через sshd -t и откатит файл при любой ошибке. Блокировка доступа исключена: вход по паролю не отключится без хотя бы одного SSH-ключа.'
          : 'The agent safely writes /etc/ssh/sshd_config.d/00-nezia-hardening.conf, validates it with sshd -t, and rolls back automatically on any syntax error. Password auth is never disabled unless at least one root SSH key is present.'}
      </p>

      {#if !agentSupportsSSHHarden}
        <div class="alert-warn">
          <span style="display:inline-flex;margin-top:1px"><Icon name="warn" size={14} /></span>
          <span>
            {ru
              ? `На узле агент v${node.agent_version || '—'}. Настройка SSH из UI требует nezia-agent v1.5.0+ — обновите агента в «Настройки → Обновления».`
              : `This node runs agent v${node.agent_version || '—'}. Zero-SSH hardening requires nezia-agent v1.5.0+ — upgrade the agent in Settings → Updates.`}
          </span>
        </div>
      {/if}

      <div class="surface status-row">
        <span class="muted">{ru ? 'Текущий порт' : 'Current port'}: <strong class="mono">:{currentPort}</strong></span>
        <span class="muted">
          {ru ? 'Ключи root' : 'Root SSH keys'}:
          <strong class="mono" style={`color:${keysCount > 0 ? 'var(--ok)' : 'var(--warn)'}`}>
            {keysCount > 0 ? keysCount : ru ? '0 (добавьте ключ)' : '0 (add key)'}
          </strong>
        </span>
      </div>

      {#if error}
        <div class="alert-err">
          <Icon name="warn" size={14} />
          <span>{error}</span>
        </div>
      {/if}

      <label class="toggle-line">
        <input type="checkbox" bind:checked={disablePasswordAuth} />
        <span>
          {ru
            ? 'Отключить вход по паролю (только SSH-ключи, PermitRootLogin prohibit-password)'
            : 'Disable password authentication (key-only, PermitRootLogin prohibit-password)'}
          <HelpTip topic="zero_ssh_harden" />
        </span>
      </label>

      <div class="field">
        <label for="ssh-pubkey">
          {ru
            ? keysCount === 0
              ? 'Публичный SSH-ключ для root (обязательно)'
              : 'Добавить дополнительный публичный SSH-ключ (опционально)'
            : keysCount === 0
              ? 'Root SSH public key (required)'
              : 'Add extra root SSH public key (optional)'}
        </label>
        <textarea
          id="ssh-pubkey"
          class="input mono"
          rows="2"
          bind:value={authorizedKey}
          placeholder="ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAI... admin@laptop"
          required={needsKeyFirst}
        ></textarea>
      </div>

      <div class="surface stack" style="gap:8px;padding:10px 12px">
        <label class="toggle-line">
          <input type="checkbox" bind:checked={changePort} />
          <span>{ru ? 'Изменить порт SSH (опционально)' : 'Change SSH port (optional)'}</span>
        </label>
        {#if changePort}
          <div class="field" style="max-width:160px">
            <label for="ssh-port">{ru ? 'Новый порт (22–65535)' : 'New port (22–65535)'}</label>
            <input id="ssh-port" class="input mono" type="number" min="22" max="65535" bind:value={sshPort} required />
          </div>
          <p class="muted" style="margin:0;font-size:11.5px">
            {ru
              ? 'Агент сначала откроет порт в nftables / UFW (fail-closed) и обновит Fail2Ban + ssh.socket. Убедитесь, что внешний файрвол хостера не блокирует этот порт.'
              : 'The agent opens the port in nftables / UFW first (fail-closed) and syncs Fail2Ban + ssh.socket. Make sure your VPS provider firewall allows this port.'}
          </p>
        {/if}
      </div>

      <div class="row-between" style="flex-wrap:wrap;gap:8px;padding-top:4px">
        <button type="button" class="btn" onclick={onclose}>{app.t('cancel')}</button>
        <button
          type="submit"
          class="btn btn-primary"
          disabled={busy || !agentSupportsSSHHarden || needsKeyFirst || (!disablePasswordAuth && !changePort && !keyInputTrimmed)}
        >
          <Icon name="shield" size={14} />
          {busy
            ? ru ? 'Отправляем…' : 'Queueing…'
            : ru ? 'Применить защиту SSH' : 'Apply SSH Hardening'}
        </button>
      </div>
    </form>
  {/if}
</ModalSheet>

<style>
  .alert-warn {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 9px 11px;
    border-radius: 8px;
    font-size: 12px;
    line-height: 1.4;
    background: var(--warn-soft);
    color: var(--warn);
    border: 1px solid rgba(245, 158, 11, 0.3);
  }
  .alert-err {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 9px 11px;
    border-radius: 8px;
    font-size: 12px;
    background: var(--err-soft);
    color: var(--err);
    border: 1px solid rgba(239, 68, 68, 0.3);
  }
  .status-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
    padding: 8px 12px;
    font-size: 12.5px;
  }
  .toggle-line {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    font-size: 12.5px;
    cursor: pointer;
    line-height: 1.4;
  }
</style>
