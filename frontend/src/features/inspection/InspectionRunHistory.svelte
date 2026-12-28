<script lang="ts">
  import LoadMore from '../../components/LoadMore.svelte';
  import { renderDiagnosisMarkdown } from '../diagnosis/diagnosisMarkdown';

  import { onMount, onDestroy } from 'svelte';
  import {
    api,
    type ExecutionEvidence,
    type InspectionTask,
    type InspectionRun,
    type Resource
  } from '../../lib/api';
  import { readEvidenceDirectory } from './inspectionHistory';
  export let task: InspectionTask;
  export let history: InspectionRun[];
  export let executableTargets: Resource[];
  export let updateRuns: (items: InspectionRun[]) => void;
  export let describeError: (error: unknown, fallback: string) => string;
  export let statusLabel: (status: string) => string;
  export let levelLabel: (level: string) => string;
  const requests = new AbortController();
  const { signal } = requests;
  onDestroy(() => requests.abort());
  onMount(() => {
    void loadHistory();
  });
  let cursor: string | undefined;
  let loading = false;
  let loaded = false;
  let errorMessage = '';
  async function loadHistory() {
    if (loading) return;
    loading = true;
    errorMessage = '';
    try {
      const page = await api.inspectionRuns(task.scope_id, {
        cursor,
        taskId: task.id,
        signal
      });
      if (signal.aborted) return;
      updateRuns(page.items);
      cursor = page.next ?? undefined;
      loaded = true;
    } catch (error) {
      if (!signal.aborted)
        errorMessage = describeError(
          error,
          loaded ? '加载更多执行历史失败' : '读取任务执行历史失败'
        );
    } finally {
      loading = false;
    }
  }
  let evidenceDetails: Record<string, string> = {};
  let evidenceBusy = new Set<string>();
  let runEvidence: Record<string, ExecutionEvidence[]> = {};
  let evidenceErrors: Record<string, string> = {};

  async function loadRunEvidence(run: InspectionRun) {
    if (
      evidenceBusy.has(run.id) ||
      runEvidence[run.id] ||
      !run.execution_ids?.length
    )
      return;

    evidenceBusy = new Set([...evidenceBusy, run.id]);
    try {
      const entries = await readEvidenceDirectory(run, signal);
      if (signal.aborted) return;
      runEvidence = { ...runEvidence, [run.id]: entries };
      evidenceErrors = { ...evidenceErrors, [run.id]: '' };
    } catch {
      if (!signal.aborted) {
        evidenceErrors = { ...evidenceErrors, [run.id]: '读取证据目录失败' };
      }
    } finally {
      if (!signal.aborted) {
        const next = new Set(evidenceBusy);
        next.delete(run.id);
        evidenceBusy = next;
      }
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
  let openReports = new Set<string>();
  function toggleReport(run: InspectionRun, open: boolean) {
    const next = new Set(openReports);
    if (open) {
      next.add(run.id);
      void loadRunEvidence(run);
    } else next.delete(run.id);
    openReports = next;
  }
</script>

<div class="task-history-list">
  <h3>
    {loaded ? `执行历史（已加载 ${history.length} 条）` : '执行历史'}
  </h3>
  {#if errorMessage}<p class="danger-text">
      {errorMessage}
      {#if !loaded}<button
          class="quiet-button"
          type="button"
          disabled={loading}
          on:click={() => void loadHistory()}>重试</button
        >{/if}
    </p>{/if}
  {#each history as run (run.id)}<article class="history-run">
      <div>
        <strong
          >{statusLabel(run.status)}{run.partial ? ' · 部分报告' : ''}</strong
        >
        <p>
          {run.trigger === 'schedule' ? '自动巡检' : '手动触发'} · 执行人 {run.executor_name ||
            run.triggered_by ||
            '未知'}
        </p>
        <p>
          {new Date(run.window_start).toLocaleString()} · 工具调用 {run.tool_call_count ??
            0} 次 · {levelLabel(run.result_level)}{run.notification_requested
            ? ' · 已请求通知'
            : ''}
        </p>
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
                      {#if evidenceDetails[id]}<pre>{evidenceDetails[
                            id
                          ]}</pre>{/if}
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
              if (event.currentTarget.open) void loadRunEvidence(run);
            }}
          >
            <summary>执行证据</summary>
            {#if runEvidence[run.id]}
              <ul>
                {#each runEvidence[run.id] as item (item.id)}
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
              {#if evidenceBusy.has(run.id)}<p>
                  正在加载证据目录…
                </p>{:else}<button
                  type="button"
                  class="secondary"
                  on:click={() => loadRunEvidence(run)}
                  >{evidenceErrors[run.id]
                    ? '重试加载证据目录'
                    : '加载证据目录'}</button
                >{/if}
              {#if evidenceErrors[run.id]}<p class="danger-text">
                  {evidenceErrors[run.id]}
                </p>{/if}
            {/if}
          </details>
        {/if}
        {#if run.report_markdown}
          <details
            on:toggle={(event) => toggleReport(run, event.currentTarget.open)}
          >
            <summary>巡检报告</summary>
            {#if openReports.has(run.id)}
              <div class="inspection-report diagnosis-markdown">
                {@html renderDiagnosisMarkdown(run.report_markdown, {
                  citations: inspectionCitationSources(runEvidence[run.id])
                })}
              </div>{/if}
          </details>
        {/if}{#if run.error_message}<p class="danger-text">
            {run.error_message}
          </p>{/if}
      </div>
    </article>{:else}{#if !errorMessage}<p class="task-history-empty">
        {loaded ? '尚无执行记录。' : '正在读取执行历史…'}
      </p>{/if}{/each}
  {#if cursor}<div class="history-load-more">
      <LoadMore
        label="加载更多执行历史"
        {loading}
        loadingLabel="正在加载执行历史"
        shownCount={history.length}
        failed={!!errorMessage}
        onClick={() => void loadHistory()}
      />
    </div>{/if}
</div>

<style>
  .task-history-list {
    padding: 0.7rem 0;
  }
  .task-history-list h3 {
    margin: 0 1.25rem 0.55rem;
    font-size: 0.88rem;
  }
  .history-run {
    padding: 0.8rem 1.25rem;
    border-top: 1px solid var(--theme-divider);
  }
  .history-run:first-of-type {
    border-top: 0;
  }
  .history-run strong,
  .history-run p {
    margin: 0;
  }
  .history-run p,
  .task-history-empty {
    margin: 0.3rem 0 0;
    color: var(--theme-fg-muted);
    font-size: 0.82rem;
  }
  .history-load-more {
    margin: 8px 1.25rem 0;
  }
  .task-history-empty {
    padding: 0.8rem 1.25rem;
    margin: 0;
  }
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
