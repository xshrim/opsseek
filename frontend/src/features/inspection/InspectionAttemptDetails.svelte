<script lang="ts">
  import { onDestroy } from 'svelte';
  import { renderDiagnosisMarkdown } from '../diagnosis/diagnosisMarkdown';
  import {
    api,
    type ExecutionEvidence,
    type InspectionRun,
    type Resource
  } from '../../lib/api';
  import { readEvidenceDirectory } from './inspectionHistory';
  export let run: Pick<
    InspectionRun,
    'execution_ids' | 'target_states' | 'report_markdown' | 'unchecked'
  >;
  export let statusLabel: (status: string) => string;
  export let executableTargets: Resource[];
  const requests = new AbortController();
  const { signal } = requests;
  onDestroy(() => requests.abort());
  let evidenceDetails: Record<string, string> = {};
  let evidenceBusy = new Set<string>();
  let entries: ExecutionEvidence[] | undefined;
  let directoryError = false;
  let directoryLoading = false;
  let reportOpen = false;

  async function loadRunEvidence() {
    if (directoryLoading || entries || !run.execution_ids?.length) return;
    directoryLoading = true;
    directoryError = false;
    try {
      entries = await readEvidenceDirectory(run, signal);
    } catch {
      directoryError = !signal.aborted;
    } finally {
      directoryLoading = false;
    }
  }
  async function readInspectionEvidence(
    executionId: string,
    evidenceId: string
  ) {
    if (evidenceBusy.has(evidenceId)) return;

    evidenceBusy = new Set([...evidenceBusy, evidenceId]);
    try {
      const [item] = await api.executionEvidence(executionId, evidenceId);
      if (signal.aborted) return;
      evidenceDetails = {
        ...evidenceDetails,
        [evidenceId]: item
          ? JSON.stringify(item.content ?? item.summary, null, 2)
          : '证据不可用'
      };
    } catch {
      if (!signal.aborted) {
        evidenceDetails = { ...evidenceDetails, [evidenceId]: '读取证据失败' };
      }
    } finally {
      const next = new Set(evidenceBusy);
      next.delete(evidenceId);
      evidenceBusy = next;
    }
  }
  function inspectionCitationSources(entries: ExecutionEvidence[] = []) {
    const citations: Record<string, { title: string; href?: string }> = {};
    for (const item of entries) {
      citations[item.id] = {
        title:
          item.document_title || item.source || `证据 ${item.id.slice(0, 8)}`,
        href: item.source_uri
      };
    }
    return citations;
  }
</script>

{#if run.unchecked?.length}<details>
    <summary>未核实项 · {run.unchecked.length}</summary>
    <ul>
      {#each run.unchecked as item}<li>{item}</li>{/each}
    </ul>
  </details>{/if}
{#if run.target_states?.length}
  <details>
    <summary>候选目标与采集记录</summary>
    <ul>
      {#each run.target_states as target (target.resource_id)}
        <li>
          {executableTargets.find(
            (resource) => resource.id === target.resource_id
          )?.name ?? target.resource_id}
          · {statusLabel(target.status)}
          {#if target.execution_id}
            {#each target.evidence_ids ?? [] as id}
              <button
                type="button"
                class="secondary"
                disabled={evidenceBusy.has(id)}
                on:click={() =>
                  readInspectionEvidence(target.execution_id ?? '', id)}
                >查看证据</button
              >
              {#if evidenceDetails[id]}<pre>{evidenceDetails[id]}</pre>{/if}
            {/each}
          {/if}
        </li>
      {/each}
    </ul>
  </details>
{/if}
{#if run.execution_ids?.length}
  <details
    on:toggle={(event) => {
      if (event.currentTarget.open) void loadRunEvidence();
    }}
  >
    <summary>执行证据</summary>
    {#if entries}
      <ul>
        {#each entries as item (item.id)}
          <li>
            <button
              type="button"
              class="secondary"
              disabled={evidenceBusy.has(item.id)}
              on:click={() =>
                readInspectionEvidence(item.execution_id, item.id)}
              >{item.evidence_type === 'knowledge'
                ? '知识检索'
                : `调用工具 ${item.source}`} · {item.document_title ||
                statusLabel(item.status)}</button
            >
            <small>{item.id}</small>
            {#if evidenceDetails[item.id]}<pre>{evidenceDetails[
                  item.id
                ]}</pre>{/if}
          </li>
        {:else}
          <li>没有可读取的证据。</li>
        {/each}
      </ul>
    {:else}
      {#if directoryLoading}<p>正在加载证据目录…</p>{:else}<button
          type="button"
          class="secondary"
          on:click={() => loadRunEvidence()}
          >{directoryError ? '重试加载证据目录' : '加载证据目录'}</button
        >{/if}
      {#if directoryError}<p class="danger-text">读取证据目录失败</p>{/if}
    {/if}
  </details>
{/if}
{#if run.report_markdown}
  <details
    on:toggle={(event) => {
      reportOpen = event.currentTarget.open;
      if (reportOpen) void loadRunEvidence();
    }}
  >
    <summary>巡检报告</summary>
    {#if reportOpen}
      <div class="inspection-report diagnosis-markdown">
        {@html renderDiagnosisMarkdown(run.report_markdown, {
          citations: inspectionCitationSources(entries)
        })}
      </div>{/if}
  </details>
{/if}

<style>
  .inspection-report {
    max-height: 16rem;
    overflow: auto;
    white-space: pre-wrap;
    margin: 0.55rem 0 0;
    color: var(--theme-fg-muted);
    font: inherit;
  }
  .danger-text {
    color: var(--theme-danger);
  }
</style>
