<script lang="ts">
  import { copyText } from '../lib/format';
  import { app } from '../lib/store.svelte';
  import type { NodeItem } from '../lib/types';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    open: boolean;
    node: NodeItem | null;
    onclose: () => void;
  }

  let { open, node, onclose }: Props = $props();

  const migrateCmd = $derived(
    node
      ? `# 1. Backup current SQLite & WireGuard configs\nsudo cp -a /var/lib/nezia /var/lib/nezia.bak\n# 2. Switch from Docker Lite to Native Kernel/Userspace\nsudo nezia bootstrap --node-name ${node.name}`
      : ''
  );

  async function copyCmd(): Promise<void> {
    if (await copyText(migrateCmd)) {
      app.toast(app.t('copied'));
    }
  }
</script>

<ModalSheet {open} title={app.t('lite_modal_title')} {onclose}>
  <div class="stack" style="gap:14px">
    <div class="compare-box gain">
      <div class="box-head">
        <Icon name="check" size={15} />
        <strong>{app.t('lite_gain_title')}</strong>
      </div>
      <ul>
        <li>{app.t('lite_gain_1')}</li>
        <li>{app.t('lite_gain_2')}</li>
        <li>{app.t('lite_gain_3')}</li>
        <li>{app.t('lite_gain_4')}</li>
      </ul>
    </div>

    <div class="compare-box lose">
      <div class="box-head">
        <Icon name="warn" size={15} />
        <strong>{app.t('lite_lose_title')}</strong>
      </div>
      <ul>
        <li>{app.t('lite_lose_1')}</li>
        <li>{app.t('lite_lose_2')}</li>
      </ul>
    </div>

    <div class="surface" style="font-size:12.5px">
      <strong style="color:var(--accent)">AmneziaWG 3.1+:</strong> {app.t('lite_keep_note')}
    </div>

    {#if migrateCmd}
      <div class="stack" style="gap:6px">
        <span class="muted" style="font-size:12px;font-weight:500">{app.t('lite_steps_title')}</span>
        <pre class="code-box">{migrateCmd}</pre>
        <div class="row-between">
          <button type="button" class="btn btn-sm btn-primary" onclick={copyCmd}>
            <Icon name="copy" size={13} />
            {app.t('copy')}
          </button>
          <button type="button" class="btn btn-sm" onclick={onclose}>{app.t('cancel')}</button>
        </div>
      </div>
    {/if}
  </div>
</ModalSheet>

<style>
  .compare-box {
    padding: 12px 14px;
    border-radius: 10px;
    border: 1px solid var(--border);
    background: var(--bg-elevated);
  }
  .compare-box.gain {
    border-color: rgba(16, 185, 129, 0.3);
    background: var(--ok-soft);
  }
  .compare-box.lose {
    border-color: rgba(245, 158, 11, 0.3);
    background: var(--warn-soft);
  }
  .box-head {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 13px;
    margin-bottom: 8px;
  }
  .compare-box.gain .box-head {
    color: var(--ok);
  }
  .compare-box.lose .box-head {
    color: var(--warn);
  }
  ul {
    margin: 0;
    padding-left: 18px;
    display: flex;
    flex-direction: column;
    gap: 5px;
    font-size: 12.5px;
    color: var(--fg-primary);
  }
</style>
