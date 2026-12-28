<script lang="ts">
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import type {
    BlueprintApplyResult,
    BlueprintPlanResult,
    BlueprintPreset,
    NodeItem,
  } from '../lib/types';
  import HelpTip from './HelpTip.svelte';
  import Icon from './Icon.svelte';
  import ModalSheet from './ModalSheet.svelte';

  interface Props {
    open: boolean;
    nodes: NodeItem[];
    onclose: () => void;
    onapplied: () => void;
  }

  let { open, nodes, onclose, onapplied }: Props = $props();

  let presets = $state<BlueprintPreset[]>([]);
  let mode = $state<'preset' | 'yaml'>('preset');
  let presetId = $state('home-gateway');
  let nodeName = $state('');
  let exitNodeName = $state('');
  let lanCidr = $state('192.168.1.0/24');
  let homeIp = $state('');
  let rawYaml = $state(`version: 1\nscenario: custom\nnodes:\n  - name: nl-home\n    harden: true\n`);

  let planRes = $state<BlueprintPlanResult | null>(null);
  let applyRes = $state<BlueprintApplyResult | null>(null);
  let busy = $state(false);
  let error = $state('');

  const ru = $derived(app.lang === 'ru');
  const exitCandidates = $derived(nodes.filter((n) => n.name !== nodeName && (n.role === 'exit' || n.role === 'standalone')));

  $effect(() => {
    if (!open) {
      planRes = null;
      applyRes = null;
      error = '';
      return;
    }
    if (!nodeName && nodes[0]) nodeName = nodes[0].name;
    if (!exitNodeName && exitCandidates[0]) exitNodeName = exitCandidates[0].name;
    if (presets.length === 0) {
      void api.blueprintPresets().then((r) => {
        presets = r.presets ?? [];
      }).catch(() => {});
    }
  });

  function buildPayload(): Record<string, unknown> {
    if (mode === 'yaml') {
      return { yaml: rawYaml };
    }
    return {
      preset: presetId,
      node: nodeName,
      exit_node: presetId === 'ru-entry-smart' ? exitNodeName : '',
      lan_cidr: presetId === 'roam-lan-mesh' ? lanCidr.trim() : '',
      home_ip: presetId === 'home-gateway' ? homeIp.trim() : '',
    };
  }

  async function runPlan(e?: SubmitEvent): Promise<void> {
    e?.preventDefault();
    busy = true;
    error = '';
    applyRes = null;
    try {
      planRes = await api.blueprintPlan(buildPayload());
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Plan failed';
      planRes = null;
    } finally {
      busy = false;
    }
  }

  async function runApply(): Promise<void> {
    busy = true;
    error = '';
    try {
      applyRes = await api.blueprintApply(buildPayload());
      app.toast(
        ru ? `Сценарий применён: ${applyRes.applied} изм.` : `Scenario applied: ${applyRes.applied} changes`,
        applyRes.failed > 0 ? 'err' : 'ok'
      );
      onapplied();
    } catch (err) {
      error = err instanceof ApiError ? err.message : 'Apply failed';
    } finally {
      busy = false;
    }
  }

  function stepBadge(act: string): string {
    if (act === 'create') return 'badge-ok';
    if (act === 'update') return 'badge-accent';
    if (act === 'warn') return 'badge-warn';
    return '';
  }
</script>

<ModalSheet
  {open}
  title={ru ? 'Развернуть сценарий (Blueprint Plan → Apply)' : 'Deploy Scenario (Blueprint Plan → Apply)'}
  {onclose}
>
  <form class="stack" style="gap:12px" onsubmit={runPlan}>
    <div class="row-between" style="flex-wrap:wrap;gap:8px">
      <div class="pills">
        <button type="button" class={['pill', { active: mode === 'preset' }]} onclick={() => { mode = 'preset'; planRes = null; }}>
          {ru ? 'Готовый сценарий' : 'Scenario Preset'}
        </button>
        <button type="button" class={['pill', { active: mode === 'yaml' }]} onclick={() => { mode = 'yaml'; planRes = null; }}>
          YAML Blueprint
        </button>
      </div>
      <HelpTip topic="scenario_blueprints" />
    </div>

    {#if mode === 'preset'}
      <div class="stack" style="gap:6px">
        {#each presets as pr (pr.id)}
          <button
            type="button"
            class={['surface preset-opt', { active: presetId === pr.id }]}
            onclick={() => { presetId = pr.id; planRes = null; }}
          >
            <strong style="font-size:13px">{ru ? pr.name_ru : pr.name}</strong>
            <span class="muted" style="font-size:11.5px">{ru ? pr.description_ru : pr.description}</span>
          </button>
        {/each}
      </div>

      <div class="grid-2">
        <div class="field">
          <label for="sc-node">{ru ? 'Целевой сервер' : 'Target Node'}</label>
          <select id="sc-node" class="select" bind:value={nodeName} onchange={() => (planRes = null)}>
            {#each nodes as n (n.id)}
              <option value={n.name}>{n.name} ({n.role})</option>
            {/each}
          </select>
        </div>

        {#if presetId === 'home-gateway'}
          <div class="field">
            <label for="sc-homeip">{ru ? 'Домашний IP для Stealth ACL (опц.)' : 'Home IP for Stealth ACL (opt.)'}</label>
            <input id="sc-homeip" class="input mono" bind:value={homeIp} placeholder="198.51.100.10/32" />
          </div>
        {:else if presetId === 'roam-lan-mesh'}
          <div class="field">
            <label for="sc-lan">{ru ? 'Подсеть домашней LAN (CIDR)' : 'Home LAN Subnet (CIDR)'}</label>
            <input id="sc-lan" class="input mono" bind:value={lanCidr} placeholder="192.168.1.0/24" />
          </div>
        {:else if presetId === 'ru-entry-smart'}
          <div class="field">
            <label for="sc-exit">{ru ? 'Exit-нода для магистрали (опц.)' : 'Exit Node to Link (opt.)'}</label>
            <select id="sc-exit" class="select" bind:value={exitNodeName}>
              <option value="">{ru ? 'Только Smart Entry (без линка)' : 'Smart Entry only (no link)'}</option>
              {#each exitCandidates as ex (ex.id)}
                <option value={ex.name}>{ex.name} ({ex.role})</option>
              {/each}
            </select>
          </div>
        {/if}
      </div>
    {:else}
      <div class="field">
        <label for="sc-yaml">YAML / JSON Blueprint</label>
        <textarea id="sc-yaml" class="textarea mono" rows="7" bind:value={rawYaml}></textarea>
      </div>
    {/if}

    {#if error}
      <div class="surface" style="color:var(--err);font-size:12.5px">{error}</div>
    {/if}

    {#if planRes}
      <div class="surface stack" style="gap:7px;padding:10px 12px">
        <div class="row-between">
          <strong style="font-size:12.5px">{ru ? 'План изменений (Diff)' : 'Planned Diff'}</strong>
          <span class="mono muted" style="font-size:11.5px">
            +{planRes.summary.create} create · ~{planRes.summary.update} update · ={planRes.summary.noop} noop · !{planRes.summary.warn} warn
          </span>
        </div>
        {#each planRes.steps as st, idx (`${st.target}-${st.kind}-${idx}`)}
          <div class="row" style="gap:7px;font-size:12px;align-items:flex-start">
            <span class={['badge mono', stepBadge(st.action)]} style="font-size:10px;text-transform:uppercase">{st.action}</span>
            <span><strong class="mono">{st.target}</strong> ({st.kind}): {st.detail}</span>
          </div>
        {/each}
      </div>
    {/if}

    {#if applyRes}
      <div class="surface stack" style="gap:5px;padding:10px 12px;border-color:var(--ok)">
        <strong style="font-size:12.5px;color:var(--ok)">
          {ru ? `Применено: ${applyRes.applied}, ошибок: ${applyRes.failed}` : `Applied: ${applyRes.applied}, failed: ${applyRes.failed}`}
        </strong>
        {#each applyRes.results as r, idx (`${r.target}-${idx}`)}
          <div class="mono" style="font-size:11.5px;color:{r.ok ? 'var(--fg-secondary)' : 'var(--err)'}">
            {r.ok ? '✓' : '✕'} {r.target} ({r.kind}): {r.detail}
          </div>
        {/each}
      </div>
    {/if}

    <div class="row" style="justify-content:flex-end;gap:8px;flex-wrap:wrap">
      <button type="button" class="btn" onclick={onclose}>{app.t('cancel')}</button>
      <button type="submit" class="btn" disabled={busy}>
        <Icon name="search" size={13} />
        {busy ? (ru ? 'Расчёт…' : 'Planning…') : ru ? 'Предпросмотр (Plan)' : 'Preview Plan'}
      </button>
      {#if planRes && (planRes.summary.create > 0 || planRes.summary.update > 0)}
        <button type="button" class="btn btn-primary" disabled={busy} onclick={() => void runApply()}>
          <Icon name="check" size={13} />
          {ru ? 'Применить (Apply)' : 'Apply Changes'}
        </button>
      {/if}
    </div>
  </form>
</ModalSheet>

<style>
  .preset-opt {
    display: flex;
    flex-direction: column;
    gap: 3px;
    text-align: left;
    cursor: pointer;
    padding: 9px 11px;
    border: 1px solid var(--border);
  }
  .preset-opt.active {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
</style>
