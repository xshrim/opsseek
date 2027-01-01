<script lang="ts">
  import { collaborationOption } from '../../lib/collaboration';
  import LoadMore from '../../components/LoadMore.svelte';
  import InspectionAttemptDetails from './InspectionAttemptDetails.svelte';

  import { onMount, onDestroy } from 'svelte';
  import {
    api,
    type InspectionTask,
    type InspectionRun,
    type Resource
  } from '../../lib/api';
  import { mergeRuns, readActiveRuns, activeRun } from './inspectionHistory';
  export let task: InspectionTask;
  export let onReport: (id: string) => void;
  export let onEvents: () => void;
  let history: InspectionRun[] = [];
  export let executableTargets: Resource[];
  export let historyTick: number;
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
        summary: true,
        signal
      });
      if (signal.aborted) return;
      history = mergeRuns(history, page.items);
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
  let detailsLoading = new Set<string>();
  async function loadDetails(id: string) {
    if (detailsLoading.has(id)) return;
    detailsLoading = new Set(detailsLoading).add(id);
    errorMessage = '';
    try {
      const { items } = await api.inspectionRuns(task.scope_id, {
        runIds: [id],
        limit: 1,
        signal
      });
      if (signal.aborted || !history.some((item) => item.id === id)) return;
      const detail = items.find((item) => item.id === id);
      if (!detail) throw new Error('执行记录已不可用');
      history = mergeRuns(history, [detail]);
    } catch (error) {
      if (!signal.aborted)
        errorMessage = describeError(error, '读取执行详情失败，请重试');
    } finally {
      detailsLoading.delete(id);
      detailsLoading = new Set(detailsLoading);
    }
  }

  let seenTick = historyTick;
  $: if (loaded && !loading && historyTick !== seenTick) {
    seenTick = historyTick;
    void refreshHistory();
  }

  async function refreshHistory() {
    const newest = task.last_run;
    const unseen = newest && !history.some((run) => run.id === newest.id);
    if (!unseen && !history.some(activeRun)) return;
    loading = true;
    try {
      if (unseen) {
        const page = await api.inspectionRuns(task.scope_id, {
          taskId: task.id,
          summary: true,
          signal
        });
        if (signal.aborted) return;
        history = mergeRuns(history, page.items);
        if (page.next && !cursor) cursor = page.next;
      }
      const { updates, removed } = await readActiveRuns(
        task.scope_id,
        history,
        signal
      );
      if (!signal.aborted) history = mergeRuns(history, updates, removed);
      errorMessage = '';
    } catch (error) {
      if (!signal.aborted)
        errorMessage = describeError(error, '刷新执行历史失败');
    } finally {
      loading = false;
    }
  }
</script>

<div class="task-history-list">
  <h3>
    {loaded ? `执行历史（已加载 ${history.length} 条）` : '执行历史'}
    <button class="quiet-button" type="button" on:click={onEvents}
      >查看全部事件</button
    >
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
  {#each history as run (run.id)}
    {@const origin = run.attempts?.find(
      (item) => item.attempt === run.report_attempt
    )}
    <article class="history-run">
      <div>
        <strong
          >{statusLabel(run.status)}{run.partial ? ' · 部分报告' : ''}</strong
        >
        {#if run.status === 'succeeded'}<button
            type="button"
            class="quiet-button"
            on:click={() => onReport(run.id)}>查看报告</button
          >{/if}
        <p>
          {run.trigger === 'schedule' ? '自动巡检' : '手动触发'} · 执行人 {run.executor_name ||
            run.triggered_by ||
            '未知'}
          {#if run.collaboration}
            · {collaborationOption(run.collaboration).label}{/if}
        </p>
        <p>
          {new Date(run.window_start).toLocaleString()} · 工具调用 {run.tool_call_count ??
            0} 次 · {run.estimated ? '约 ' : ''}{run.total_tokens ?? 0} Tokens
          {#if run.status === 'succeeded'}
            · {levelLabel(run.result_level)}{/if}
        </p>
        {#if run.summary}
          <button
            class="quiet-button"
            type="button"
            disabled={detailsLoading.has(run.id)}
            on:click={() => void loadDetails(run.id)}
            >{detailsLoading.has(run.id) ? '正在读取…' : '查看执行详情'}</button
          >
        {/if}
        {#if run.attempts?.length}<details>
            <summary>执行尝试 · {run.attempts.length}</summary>
            <ul>
              {#each run.attempts as attempt (attempt.attempt)}<li>
                  第 {attempt.attempt} 次 · {new Date(
                    attempt.completed_at
                  ).toLocaleString()} · {attempt.error_code === 'lease_expired'
                    ? '租约过期'
                    : attempt.error_code || '成功'} · 工具调用 {attempt.tool_call_count}
                  次 · {attempt.estimated ? '约 ' : ''}{attempt.total_tokens} Tokens
                  {#if attempt.attempt === run.report_attempt}
                    · 报告来源
                  {:else}
                    <InspectionAttemptDetails
                      run={attempt}
                      {statusLabel}
                      {executableTargets}
                    />
                  {/if}
                </li>{/each}
            </ul>
          </details>{/if}
        {#if run.report_attempt}<p>
            报告来自第 {run.report_attempt} 次尝试
          </p>{/if}
        {#if run.report_attempt || !run.attempts?.length || activeRun(run)}
          {#key run.report_attempt ?? run.execution_ids?.join(',')}
            <InspectionAttemptDetails
              run={{
                ...run,
                target_states: origin?.target_states ?? run.target_states
              }}
              {statusLabel}
              {executableTargets}
            />
          {/key}
        {/if}
        {#if run.error_message}<p class="danger-text">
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
    width: min(100%, 100cqi - 12px);
    position: sticky;
    left: 0;
    overflow-wrap: anywhere;
    padding: 0.7rem 0;
  }
  .task-history-list h3 {
    display: flex;
    align-items: center;
    justify-content: space-between;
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
  .danger-text {
    color: var(--theme-danger);
  }
</style>
