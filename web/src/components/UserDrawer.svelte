<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText, formatBytes, formatRelativeTime } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { Peer, User } from '../lib/types';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    user: User | null;
    onclose: () => void;
    onchanged: () => void;
    oncreatepeer: (userId: string) => void;
    onopenpeer: (peerId: string) => void;
  }

  let { user, onclose, onchanged, oncreatepeer, onopenpeer }: Props = $props();

  let peers = $state<Peer[]>([]);
  let loadingPeers = $state(false);
  let editUsername = $state('');
  let editFirstName = $state('');
  let editTgId = $state('');
  let editMaxConfigs = $state('');
  let editLang = $state<'ru' | 'en'>('en');
  let editIsAdmin = $state(false);
  let busy = $state(false);
  let confirmDelete = $state(false);
  let revealedApiKey = $state('');

  const isRu = $derived(app.lang === 'ru');
  const title = $derived(
    user ? (user.username ? `@${user.username}` : user.first_name || user.id.slice(0, 8)) : ''
  );

  $effect(() => {
    if (!user) {
      peers = [];
      confirmDelete = false;
      revealedApiKey = '';
      return;
    }
    editUsername = user.username ?? '';
    editFirstName = user.first_name ?? '';
    editTgId = user.telegram_id ? String(user.telegram_id) : '';
    editMaxConfigs = user.max_configs ? String(user.max_configs) : '';
    editLang = user.language === 'ru' ? 'ru' : 'en';
    editIsAdmin = Boolean(user.is_admin);
    confirmDelete = false;
    revealedApiKey = '';
    void loadPeers(user.id);
  });

  async function loadPeers(userId: string): Promise<void> {
    loadingPeers = true;
    try {
      const res = await api.listPeers(`?user_id=${encodeURIComponent(userId)}&limit=100`);
      peers = res.peers ?? [];
    } catch {
      peers = [];
    } finally {
      loadingPeers = false;
    }
  }

  async function saveProfile(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!user) return;
    const tgTrim = editTgId.trim();
    let tgNum: number | undefined;
    let clearTg = false;
    if (tgTrim === '') {
      clearTg = true;
    } else {
      const parsed = Number(tgTrim);
      if (!Number.isSafeInteger(parsed) || parsed <= 0) {
        app.toast(isRu ? 'Некорректный Telegram ID' : 'Invalid Telegram ID', 'err');
        return;
      }
      tgNum = parsed;
    }

    const maxTrim = editMaxConfigs.trim();
    let maxNum: number | undefined;
    let clearMax = false;
    if (maxTrim === '' || maxTrim === '0') {
      clearMax = true;
    } else {
      const parsed = Number(maxTrim);
      if (!Number.isSafeInteger(parsed) || parsed < 0) {
        app.toast(isRu ? 'Некорректный лимит конфигов' : 'Invalid config limit', 'err');
        return;
      }
      maxNum = parsed;
    }

    busy = true;
    try {
      await api.patchUser(user.id, {
        username: editUsername.trim(),
        first_name: editFirstName.trim(),
        language: editLang,
        telegram_id: tgNum,
        clear_telegram_id: clearTg,
        max_configs: maxNum,
        clear_max_configs: clearMax,
        is_admin: editIsAdmin,
      });
      app.toast(app.t('saved'));
      onchanged();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Save failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function rotateKey(): Promise<void> {
    if (!user) return;
    busy = true;
    try {
      const res = await api.rotateUserApiKey(user.id);
      revealedApiKey = res.api_key;
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Failed', 'err');
    } finally {
      busy = false;
    }
  }

  async function doDelete(): Promise<void> {
    if (!user) return;
    busy = true;
    try {
      await api.deleteUser(user.id);
      app.toast(app.t('delete'));
      onchanged();
      onclose();
    } catch (err) {
      app.toast(err instanceof ApiError ? err.message : 'Delete failed', 'err');
    } finally {
      busy = false;
    }
  }
</script>

<ModalSheet open={user !== null} {title} drawer {onclose}>
  {#if user}
    <div class="stack" style="gap:14px">
      <div class="row-between surface" style="padding:10px 12px">
        <div class="stack" style="gap:2px">
          <span class="muted" style="font-size:11.5px">{isRu ? 'Трафик за месяц' : 'Monthly Traffic'}</span>
          <span class="mono" style="font-size:13px">
            <span style="color:var(--rx)">↓{formatBytes(user.month_rx ?? 0)}</span>
            <span class="subtle"> / </span>
            <span style="color:var(--tx)">↑{formatBytes(user.month_tx ?? 0)}</span>
          </span>
        </div>
        <div class="stack" style="gap:2px;text-align:right">
          <span class="muted" style="font-size:11.5px">{isRu ? 'Создан' : 'Joined'}</span>
          <span class="mono" style="font-size:12px">{formatRelativeTime(user.created_at, app.lang)}</span>
        </div>
      </div>

      <!-- User's VPN Configs -->
      <div class="card stack" style="gap:10px;background:var(--bg-elevated)">
        <div class="row-between">
          <strong style="font-size:13px">
            {isRu ? `Конфигурации (${peers.length})` : `VPN Configs (${peers.length})`}
          </strong>
          <button type="button" class="btn btn-sm btn-primary" onclick={() => oncreatepeer(user!.id)}>
            <Icon name="plus" size={13} />
            {isRu ? 'Выдать конфиг' : 'New Config'}
          </button>
        </div>

        {#if loadingPeers}
          <p class="muted" style="margin:4px 0;font-size:12px">...</p>
        {:else if peers.length === 0}
          <p class="muted" style="margin:4px 0;font-size:12px">
            {isRu ? 'У пользователя пока нет VPN-конфигураций.' : 'No VPN configurations yet.'}
          </p>
        {:else}
          <div class="stack" style="gap:6px">
            {#each peers as p (p.id)}
              <button type="button" class="peer-chip" onclick={() => onopenpeer(p.id)}>
                <div class="row" style="gap:8px;min-width:0">
                  <span class={['status-dot', { ok: p.status === 'active', warn: p.status === 'provisioning' }]}></span>
                  <strong class="truncate" style="font-size:13px">{p.name}</strong>
                </div>
                <div class="row" style="gap:6px;flex-shrink:0">
                  <span class="mono muted" style="font-size:11.5px">{p.allowed_ips || '—'}</span>
                  <Icon name="chevron" size={13} />
                </div>
              </button>
            {/each}
          </div>
        {/if}
      </div>

      <!-- Edit User Profile -->
      <form class="card stack" style="gap:10px" onsubmit={saveProfile}>
        <strong style="font-size:13px">{isRu ? 'Профиль и права' : 'Profile & Limits'}</strong>
        <div class="field">
          <label for="ud-username">{app.t('username')}</label>
          <input id="ud-username" class="input" bind:value={editUsername} placeholder="username" />
        </div>
        <div class="field">
          <label for="ud-first">{isRu ? 'Отображаемое имя' : 'Display Name'}</label>
          <input id="ud-first" class="input" bind:value={editFirstName} placeholder="Alice" />
        </div>
        <div class="grid-2">
          <div class="field">
            <label for="ud-tg">Telegram ID</label>
            <input id="ud-tg" class="input mono" inputmode="numeric" bind:value={editTgId} placeholder="123456789" />
          </div>
          <div class="field">
            <label for="ud-max">{isRu ? 'Лимит конфигов (0 = ∞)' : 'Max Configs (0 = ∞)'}</label>
            <input id="ud-max" class="input mono" inputmode="numeric" bind:value={editMaxConfigs} placeholder="0" />
          </div>
        </div>
        <div class="field">
          <label for="ud-lang">{isRu ? 'Язык бота' : 'Bot Language'}</label>
          <select id="ud-lang" class="select" bind:value={editLang}>
            <option value="ru">Русский (ru)</option>
            <option value="en">English (en)</option>
          </select>
        </div>
        <label class="switch-row">
          <span class="switch-meta">
            <span class="switch-title">{isRu ? 'Права администратора в Telegram-боте' : 'Telegram Bot Admin privileges'}</span>
          </span>
          <input class="switch" type="checkbox" bind:checked={editIsAdmin} />
        </label>
        <div class="row" style="justify-content:flex-end">
          <button type="submit" class="btn btn-primary" disabled={busy}>{app.t('save')}</button>
        </div>
      </form>

      <!-- Personal API Key -->
      <div class="card stack" style="gap:10px;background:var(--bg-elevated)">
        <div class="row-between">
          <strong style="font-size:13px">{isRu ? 'Персональный API-ключ' : 'Personal X-Api-Key'}</strong>
          <button type="button" class="btn btn-sm" disabled={busy} onclick={rotateKey}>
            <Icon name="key" size={13} />
            {app.t('rotate_key')}
          </button>
        </div>
        {#if revealedApiKey}
          <pre class="code-box">{revealedApiKey}</pre>
          <button
            type="button"
            class="btn btn-sm btn-primary"
            onclick={async () => {
              if (await copyText(revealedApiKey)) app.toast(app.t('copied'));
            }}
          >
            <Icon name="copy" size={13} />
            {app.t('copy')}
          </button>
        {/if}
      </div>

      <!-- Safe 2-Step Delete -->
      <div class="card stack" style="gap:10px;border-color:rgba(239, 68, 68, 0.35)">
        {#if !confirmDelete}
          <div class="row-between">
            <span class="muted" style="font-size:12px">
              {isRu ? 'Удаление пользователя удалит и все его конфиги.' : 'Deleting a user removes all of their VPN configs.'}
            </span>
            <button type="button" class="btn btn-sm btn-danger" disabled={busy} onclick={() => (confirmDelete = true)}>
              <Icon name="trash" size={13} />
              {app.t('delete')}
            </button>
          </div>
        {:else}
          <p style="margin:0;font-size:12.5px;color:var(--err)">
            {isRu
              ? `Удалить пользователя ${title} и его конфиги (${peers.length} шт.)? Это действие необратимо.`
              : `Delete user ${title} and ${peers.length} config(s)? This cannot be undone.`}
          </p>
          <div class="row" style="justify-content:flex-end">
            <button type="button" class="btn btn-sm" disabled={busy} onclick={() => (confirmDelete = false)}>
              {app.t('cancel')}
            </button>
            <button type="button" class="btn btn-sm btn-danger" disabled={busy} onclick={doDelete}>
              {isRu ? 'Да, удалить навсегда' : 'Yes, Delete Permanently'}
            </button>
          </div>
        {/if}
      </div>
    </div>
  {/if}
</ModalSheet>

<style>
  .grid-2 {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }

  .peer-chip {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    width: 100%;
    padding: 9px 11px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--border);
    background: var(--bg-card);
    color: var(--fg-primary);
    cursor: pointer;
    text-align: left;
  }

  .peer-chip:hover {
    border-color: var(--accent);
  }
</style>
