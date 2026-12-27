<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { AWG31UpgradePlan, MigrateLegacySummary, NodeUpdateStatus } from '../lib/types';
  import CpsGeneratorBar from './CpsGeneratorBar.svelte';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    node: NodeUpdateStatus | null;
    onclose: () => void;
    onchanged: () => void;
  }

  let { node, onclose, onchanged }: Props = $props();

  function pickRandomPort(): number {
    const buf = new Uint32Array(1);
    crypto.getRandomValues(buf);
    return 30000 + (buf[0]! % 30001);
  }

  let mode = $state<'parallel' | 'inplace'>('parallel');
  let ifaceName = $state('awg-31');
  let listenPort = $state(pickRandomPort());
  let subnetPrefix = $state('10.9.31');
  let i1 = $state('');
  let plan = $state<AWG31UpgradePlan | null>(null);
  let notifyTg = $state(true);
  let migration = $state<MigrateLegacySummary | null>(null);
  let busy = $state(false);
  let error = $state('');

  const ru = $derived(app.lang === 'ru');
  const legacyList = $derived(node?.legacy_interfaces ?? []);
  const primaryLegacy = $derived(legacyList[0] ?? null);

  $effect(() => {
    if (!node) {
      plan = null;
      migration = null;
      error = '';
      return;
    }
    mode = 'parallel';
    ifaceName = 'awg-31';
    listenPort = pickRandomPort();
    plan = null;
    migration = null;
    error = '';
  });

  async function generateScript(e: SubmitEvent): Promise<void> {
    e.preventDefault();
    if (!node) return;
    busy = true;
    error = '';
    try {
      plan = await api.awg31UpgradeScript(node.node_id, {
        mode,
        interface_name: ifaceName.trim(),
        listen_port: Number(listenPort),
        subnet_prefix: subnetPrefix.trim(),
        i1: i1.trim(),
      });
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Failed to generate script';
    } finally {
      busy = false;
    }
  }

  async function runParallelMigrate(disableLegacy: boolean): Promise<void> {
    if (!node || !primaryLegacy) return;
    busy = true;
    error = '';
    try {
      migration = await api.migrateLegacy(node.node_id, {
        legacy_interface: primaryLegacy.name,
        disable_legacy: disableLegacy,
        notify_telegram: !disableLegacy && notifyTg,
      });
      app.toast(
        disableLegacy
          ? ru
            ? `Отключено legacy-пиров: ${migration.disabled_legacy}`
            : `Disabled legacy peers: ${migration.disabled_legacy}`
          : ru
            ? `Выпущено AWG 3.1+ конфигов: ${migration.migrated}`
            : `Issued AWG 3.1+ configs: ${migration.migrated}`
      );
      onchanged();
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Migration failed';
    } finally {
      busy = false;
    }
  }

  async function copy(text: string): Promise<void> {
    if (await copyText(text)) app.toast(app.t('copied'));
  }
</script>

<ModalSheet
  open={node !== null}
  title={`${node?.node_name ?? ''} · ${ru ? 'Переход с Legacy AWG (< 3.1) на 3.1+ Mode A' : 'Upgrade Legacy AWG (< 3.1) to 3.1+ Mode A'}`}
  {onclose}
>
  {#if node}
    <div class="stack" style="gap:14px">
      <!-- Critical Security Warning -->
      <div class="danger-box">
        <div class="row" style="gap:8px;align-items:flex-start">
          <span style="color:var(--err);margin-top:2px;display:inline-flex"><Icon name="warn" size={16} /></span>
          <div class="stack" style="gap:4px">
            <strong style="color:var(--err);font-size:13px">
              {ru
                ? 'Небезопасный протокол (< 3.1): высокий риск блокировки IP и VDS'
                : 'Unsafe Legacy Protocol (< 3.1): High Risk of IP & VDS Blocking'}
            </strong>
            <p class="muted" style="margin:0;font-size:12.5px;line-height:1.45">
              {ru
                ? 'AmneziaWG 1.0 / 1.5 / 2.0 без HeaderProtectionKey детектируется современным ТСПУ/DPI. Переведите всех пользователей на AWG 3.1+ Mode A и обязательно остановите старый интерфейс, чтобы он не выдавал сервер.'
                : 'AmneziaWG 1.0 / 1.5 / 2.0 without HeaderProtectionKey is detectable by modern DPI. Migrate all users to AWG 3.1+ Mode A and shut down the legacy interface so its port stops exposing the VDS.'}
            </p>
          </div>
        </div>
      </div>

      {#if error}
        <div class="badge badge-err" style="padding:8px 10px;border-radius:8px">{error}</div>
      {/if}

      <!-- Parallel Cutover Section (when 3.1+ target already exists alongside legacy) -->
      {#if node.has_modern_target && primaryLegacy}
        <div class="card stack" style="gap:12px;background:var(--bg-elevated)">
          <div class="row-between" style="flex-wrap:wrap;gap:8px">
            <strong style="font-size:13.5px">
              {ru ? 'Параллельный переезд без обрыва (2 интерфейса)' : 'Zero-Downtime Parallel Cutover (2 Interfaces)'}
            </strong>
            <div class="row" style="gap:6px">
              <span class="badge badge-err mono">{primaryLegacy.name} ({primaryLegacy.mode})</span>
              <span class="muted">→</span>
              <span class="badge badge-ok mono">{node.modern_interface} (3.1+ Mode A)</span>
            </div>
          </div>

          <p class="muted" style="margin:0;font-size:12.5px">
            {ru
              ? `На старом интерфейсе ${primaryLegacy.name} активно пиров: ${primaryLegacy.peer_count}. Шаг 1 выпустит новые ключи AWG 3.1+ без отключения старых; после того как пользователи импортируют новые конфиги, выполните Шаг 2.`
              : `Legacy interface ${primaryLegacy.name} has ${primaryLegacy.peer_count} active peers. Step 1 issues new AWG 3.1+ configs while keeping legacy alive; once users switch over, run Step 2.`}
          </p>

          <label class="switch-row">
            <span class="switch-meta">
              <span class="switch-title" style="font-size:12.5px">
                {ru ? 'Автоматически разослать новые конфиги в Telegram' : 'Auto-deliver new configs via Telegram bot'}
              </span>
              <span class="switch-sub">
                {ru
                  ? 'Для пользователей без Telegram ниже появятся кнопки копирования готового сообщения.'
                  : 'Users without Telegram will get ready-to-copy delivery messages below.'}
              </span>
            </span>
            <input class="switch" type="checkbox" bind:checked={notifyTg} />
          </label>

          <div class="row" style="gap:8px;flex-wrap:wrap">
            <button type="button" class="btn btn-primary btn-sm" disabled={busy || primaryLegacy.peer_count === 0} onclick={() => void runParallelMigrate(false)}>
              <Icon name="refresh" size={13} />
              {ru ? '1. Выпустить AWG 3.1+ для всех legacy-пиров' : '1. Issue AWG 3.1+ for All Legacy Peers'}
            </button>
            <button type="button" class="btn btn-danger btn-sm" disabled={busy || primaryLegacy.peer_count === 0} onclick={() => void runParallelMigrate(true)}>
              <Icon name="pause" size={13} />
              {ru ? '2. Отключить legacy-пиры' : '2. Disable Legacy Peers'}
            </button>
          </div>

          {#if migration?.deliveries && migration.deliveries.length > 0}
            <div class="stack" style="gap:6px">
              <strong style="font-size:12.5px">
                {ru ? 'Новые конфиги для рассылки пользователям:' : 'New Configs Ready to Share with Users:'}
              </strong>
              {#each migration.deliveries as d (d.peer_id)}
                <div class="row-between surface" style="padding:8px 10px;gap:8px;flex-wrap:wrap">
                  <div class="row" style="gap:6px">
                    <strong style="font-size:12.5px">{d.name}</strong>
                    <span class="mono muted" style="font-size:11.5px">{d.allowed_ips}</span>
                    {#if d.notified}
                      <span class="badge badge-ok">Telegram</span>
                    {/if}
                  </div>
                  <button
                    type="button"
                    class="btn btn-sm"
                    onclick={() => copy(ru ? d.share_text_ru : d.share_text_en)}
                  >
                    <Icon name="copy" size={12} />
                    {ru ? 'Скопировать сообщение + ключ' : 'Copy Message + Key'}
                  </button>
                </div>
              {/each}
            </div>
          {/if}

          <div class="stack" style="gap:6px">
            <span class="muted" style="font-size:12px">
              {ru ? 'Команда полного выключения старого интерфейса на VDS (после перехода клиентов):' : 'Command to fully stop the legacy interface on the VDS (after clients migrate):'}
            </span>
            <div class="row" style="gap:6px">
              <pre class="code-box" style="flex:1">{primaryLegacy.disable_cmd}</pre>
              <button type="button" class="btn btn-sm" onclick={() => copy(primaryLegacy.disable_cmd)}>
                <Icon name="copy" size={12} />
                {app.t('copy')}
              </button>
            </div>
          </div>
        </div>
      {/if}

      <!-- Create / Recreate AWG 3.1+ Mode A Interface Wizard -->
      <form class="card stack" style="gap:12px" onsubmit={generateScript}>
        <div>
          <strong style="font-size:13.5px">
            {ru ? 'Создать / пересоздать интерфейс AWG 3.1+ Mode A' : 'Create / Recreate AWG 3.1+ Mode A Interface'}
          </strong>
          <p class="muted" style="margin:4px 0 0;font-size:12px">
            {ru
              ? 'Nezia сгенерирует уникальный HeaderProtectionKey, рандомизированные S1–S4, ContentPaddingAddition, I1–I5, RandomTrailers=on, MTU 1340 и таймеры Rekey. Приватный ключ сервера создаётся прямо на VDS.'
              : 'Nezia generates a fresh HeaderProtectionKey, per-node randomized S1–S4, ContentPaddingAddition, I1–I5, RandomTrailers=on, MTU 1340, and jittered Rekey timers. The server private key is generated directly on the VDS.'}
          </p>
        </div>

        <div class="pills">
          <button
            type="button"
            class={['pill', { active: mode === 'parallel' }]}
            onclick={() => { mode = 'parallel'; ifaceName = 'awg-31'; }}
          >
            {ru ? 'Параллельно без обрыва (Рекомендуется)' : 'Parallel Zero-Downtime (Recommended)'}
          </button>
          <button
            type="button"
            class={['pill', { active: mode === 'inplace' }]}
            onclick={() => { mode = 'inplace'; ifaceName = primaryLegacy?.name || 'awg0'; }}
          >
            {ru ? 'Заменить in-place (перерыв 10–30с)' : 'Replace In-Place (10–30s cutover)'}
          </button>
        </div>

        <div class="grid-3">
          <div class="field">
            <label for="u31-iface">{ru ? 'Интерфейс' : 'Interface'}</label>
            <input id="u31-iface" class="input mono" bind:value={ifaceName} required />
          </div>
          <div class="field">
            <label for="u31-port">UDP Port</label>
            <div class="row" style="gap:6px">
              <input id="u31-port" class="input mono" type="number" min="443" max="65535" bind:value={listenPort} required />
              <button
                type="button"
                class="btn btn-sm"
                title={ru ? 'UDP 443 + QUIC 1200+ Б' : 'UDP 443 + QUIC 1200+ B'}
                onclick={() => (listenPort = 443)}
              >
                443
              </button>
              <button
                type="button"
                class="btn btn-sm"
                title={ru ? 'Случайный порт (30000–60000)' : 'Random port (30000–60000)'}
                onclick={() => (listenPort = pickRandomPort())}
              >
                🎲
              </button>
            </div>
          </div>
          <div class="field">
            <label for="u31-sub">{ru ? 'Подсеть (10.x.y)' : 'Subnet (10.x.y)'}</label>
            <input id="u31-sub" class="input mono" bind:value={subnetPrefix} required />
          </div>
        </div>

        <!-- I1 CPS Built-In RFC Generator -->
        <div class="surface stack" style="gap:8px;padding:10px 12px">
          <strong style="font-size:12.5px">
            {ru ? 'I1 (CPS-пакет мимикрии — встроенный RFC-генератор)' : 'I1 (CPS Protocol Mimicry — Built-In RFC Generator)'}
          </strong>
          <CpsGeneratorBar {listenPort} ongenerated={(val) => (i1 = val)} />
          <p class="muted" style="margin:0;font-size:12px;line-height:1.45">
            {ru
              ? 'UDP 443 → QUIC Initial (1200–1248 Б); высокий порт → DTLS/STUN. Если оставить поле пустым, Nezia автоматически подберёт оптимальный CPS I1.'
              : 'UDP 443 → QUIC Initial (1200–1248 B); high port → DTLS/STUN. Leaving this empty auto-generates the matching CPS I1 packet.'}
          </p>
          <div class="field">
            <label for="u31-i1">I1 (auto if empty)</label>
            <input id="u31-i1" class="input mono" bind:value={i1} placeholder={ru ? 'Авто (под порт)' : 'Auto (matched to port)'} />
          </div>
        </div>

        <div class="row" style="justify-content:flex-end">
          <button type="submit" class="btn btn-primary btn-sm" disabled={busy}>
            <Icon name="terminal" size={13} />
            {ru ? 'Сгенерировать скрипт AWG 3.1+' : 'Generate AWG 3.1+ Script'}
          </button>
        </div>

        {#if plan}
          {#if plan.i1_warning}
            <div class="alert-warn">
              <span style="display:inline-flex;margin-top:1px"><Icon name="warn" size={14} /></span>
              <span>{plan.i1_warning}</span>
            </div>
          {/if}
          <div class="row-between">
            <strong style="font-size:12.5px">{ru ? 'Выполните на сервере по SSH:' : 'Run on the VDS over SSH:'}</strong>
            <button type="button" class="btn btn-sm btn-primary" onclick={() => copy(plan!.script)}>
              <Icon name="copy" size={12} />
              {app.t('copy')}
            </button>
          </div>
          <pre class="code-box" style="max-height:220px;overflow:auto">{plan.script}</pre>
          <p class="muted" style="margin:0;font-size:12px">
            {ru
              ? 'После запуска скрипта nezia-agent сам зарегистрирует новый AWG 3.1+ интерфейс — вернитесь сюда, выпустите и разошлите новые конфиги пользователям, а затем отключите legacy.'
              : 'After running the script, nezia-agent registers the new AWG 3.1+ interface — return here to issue & deliver new configs to users, then shut down legacy.'}
          </p>
        {/if}
      </form>
    </div>
  {/if}
</ModalSheet>

<style>
  .danger-box {
    padding: 12px 14px;
    border-radius: 10px;
    border: 1px solid rgba(239, 68, 68, 0.55);
    background: rgba(239, 68, 68, 0.08);
  }
  .grid-3 {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
    gap: 10px;
  }
</style>
