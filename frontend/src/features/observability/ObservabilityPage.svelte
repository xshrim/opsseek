<script lang="ts">
  import { onDestroy } from 'svelte';
  import { Activity, AlertCircle, Clock3, RefreshCw, X } from 'lucide-svelte';
  import TimeRangePicker from '../../components/TimeRangePicker.svelte';
  import { timeRangeParams, type TimeRange } from '../../components/timeRange';
  import EmptyState from '../../components/EmptyState.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import { freeSearchQuery } from '../../components/searchInput';
  import {
    api,
    type ObservabilityDetail,
    type ObservabilityExecutionPage,
    type ObservabilityRecord,
    type ObservabilityStep
  } from '../../lib/api';

  export let scopeId = '';

  let records: ObservabilityRecord[] = [];
  let selected: ObservabilityRecord | null = null;
  let steps: ObservabilityStep[] = [];
  let selectedStep: ObservabilityStep | null = null;
  let query = '';
  let searchFields: Record<string, string> = {};
  let selectedKinds: string[] = [];
  let status = '';
  let timeRange: TimeRange = null;
  $: hasFilters = Boolean(query || selectedKinds.length || status || timeRange);
  let page = 1;
  let total = 0;
  const emptySummary: ObservabilityExecutionPage['summary'] = {
    total: 0,
    succeeded: 0,
    failed: 0,
    active: 0,
    average_duration_ms: 0
  };
  let summary = emptySummary;
  let loading = false;
  let detailVersion = 0;
  let detailError = '';
  let detailLoading = false;
  let error = '';
  let requestVersion = 0;
  let loadedScope = '';
  let searchTimer: ReturnType<typeof setTimeout> | null = null;
  let listStream: EventSource | null = null;
  let detailStream: EventSource | null = null;

  const kindLabels: Record<string, string> = {
    diagnosis: '诊断',
    inspection: '巡检',
    workflow: '工作流'
  };
  const statusLabels: Record<string, string> = {
    queued: '排队中',
    pending: '待执行',
    running: '运行中',
    planning: '规划中',
    collecting: '采集中',
    analyzing: '分析中',
    succeeded: '已完成',
    failed: '失败',
    cancelled: '已取消',
    waiting_approval: '等待审批'
  };
  const kindOptions = Object.entries(kindLabels);
  const searchOptions = [
    { key: 'provider', label: '渠道', placeholder: '输入渠道名称或编号' },
    { key: 'model', label: '模型', placeholder: '输入模型名称' },
    { key: 'engine', label: '引擎', placeholder: '输入引擎名称或编号' }
  ];

  function label(value: string | undefined, labels: Record<string, string>) {
    return (value && labels[value]) || value || '未知';
  }
  function formatTime(value?: string) {
    if (!value) return '未记录';
    return new Intl.DateTimeFormat('zh-CN', {
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit'
    }).format(new Date(value));
  }
  function formatDuration(step: ObservabilityStep) {
    if (step.duration_ms) return `${step.duration_ms} ms`;
    if (step.started_at && step.completed_at)
      return `${Math.max(0, new Date(step.completed_at).getTime() - new Date(step.started_at).getTime())} ms`;
    return '进行中';
  }
  function formatAverageDuration(value: number) {
    if (value <= 0) return '—';
    return value < 1000
      ? `${Math.round(value)} ms`
      : `${(value / 1000).toFixed(1)} s`;
  }
  function pretty(value: unknown) {
    if (value === undefined || value === null || value === '') return '无';
    return typeof value === 'string' ? value : JSON.stringify(value, null, 2);
  }
  function kindClass(value: string) {
    return `trace-kind-${value}`;
  }
  function scheduleLoad() {
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => void load(), 240);
  }
  function closeListStream() {
    listStream?.close();
    listStream = null;
  }
  function closeDetailStream() {
    detailStream?.close();
    detailStream = null;
  }
  function resetDetail() {
    detailVersion++;
    closeDetailStream();
    detailLoading = false;
    detailError = '';
    selected = null;
    selectedStep = null;
    steps = [];
  }
  function applyListSnapshot(result: ObservabilityExecutionPage) {
    // The live window is capped at 100. Keep older pages past the last
    // overlapping row when new executions push the previous boundary down.
    const boundary = result.items.at(-1)?.id;
    const index = records.findIndex((item) => item.id === boundary);
    const tail =
      page * 30 > 100 && result.has_more && index >= 0
        ? records.slice(index + 1)
        : [];
    records = [...result.items, ...tail].slice(0, page * 30);
    total = result.total;
    summary = result.summary;
    if (selected) {
      const current = result.items.find((item) => item.id === selected?.id);
      if (current) selected = current;
      else if (!records.some((item) => item.id === selected?.id)) {
        resetDetail();
      }
    }
  }
  function listFilters() {
    return {
      q: freeSearchQuery(query, searchOptions),
      channel: searchFields.provider,
      model: searchFields.model,
      engine: searchFields.engine,
      kinds: selectedKinds,
      status,
      ...timeRangeParams(timeRange)
    };
  }
  function openListStream() {
    closeListStream();
    if (!scopeId) return;
    const stream = new EventSource(
      api.observabilityExecutionsStream(scopeId, {
        ...listFilters(),
        pageSize: Math.min(page * 30, 100)
      })
    );
    listStream = stream;
    stream.addEventListener('snapshot', (event) => {
      if (listStream !== stream) return;
      try {
        applyListSnapshot(
          JSON.parse((event as MessageEvent).data) as ObservabilityExecutionPage
        );
        error = '';
      } catch {
        error = '观测实时数据格式无效';
      }
    });
  }
  function applyDetailSnapshot(
    record: ObservabilityRecord,
    detail: ObservabilityDetail
  ) {
    if (selected?.id !== record.id) return;
    selected = detail.record;
    steps = detail.steps;
    const selectedID = selectedStep?.id;
    selectedStep =
      steps.find((step) => step.id === selectedID) ?? steps[0] ?? null;
    detailError = '';
  }
  function openDetailStream(record: ObservabilityRecord) {
    closeDetailStream();
    const stream = new EventSource(
      api.observabilityExecutionStream(
        record.kind,
        record.id.replace(`${record.kind}:`, '')
      )
    );
    detailStream = stream;
    stream.addEventListener('snapshot', (event) => {
      if (detailStream !== stream) return;
      try {
        const detail = JSON.parse(
          (event as MessageEvent).data
        ) as ObservabilityDetail;
        applyDetailSnapshot(record, detail);
        if (terminalStatus(detail.record.status)) {
          stream.close();
          if (detailStream === stream) detailStream = null;
        }
      } catch {
        detailError = '执行实时数据格式无效';
      }
    });
  }
  function terminalStatus(value: string) {
    return value === 'succeeded' || value === 'failed' || value === 'cancelled';
  }
  async function load(reset = true) {
    const version = ++requestVersion;
    if (searchTimer) clearTimeout(searchTimer);
    closeListStream();
    if (reset) {
      resetDetail();
      records = [];
      total = 0;
      summary = emptySummary;
      page = 1;
    }
    if (!scopeId) {
      loading = false;
      error = '';
      return;
    }
    const nextPage = reset ? 1 : page + 1;
    loading = true;
    error = '';
    try {
      const result = await api.observabilityExecutions(scopeId, {
        ...listFilters(),
        page: nextPage
      });
      if (version !== requestVersion) return;
      page = nextPage;
      records = reset
        ? result.items
        : [
            ...new Map(
              [...records, ...result.items].map((item) => [item.id, item])
            ).values()
          ];
      total = result.total;
      summary = result.summary;
      if (reset && records.length) void loadDetail(records[0]);
      openListStream();
    } catch (cause) {
      if (version === requestVersion)
        error = cause instanceof Error ? cause.message : '观测记录加载失败';
    } finally {
      if (version === requestVersion) loading = false;
    }
  }
  async function loadDetail(record: ObservabilityRecord) {
    resetDetail();
    const version = detailVersion;
    selected = record;
    detailLoading = true;
    try {
      const detail = await api.observabilityExecution(
        record.kind,
        record.id.replace(`${record.kind}:`, '')
      );
      if (version !== detailVersion) return;
      applyDetailSnapshot(record, detail);
      if (!terminalStatus(detail.record.status))
        openDetailStream(detail.record);
    } catch (cause) {
      if (version === detailVersion)
        detailError =
          cause instanceof Error ? cause.message : '执行详情加载失败';
    } finally {
      if (version === detailVersion) detailLoading = false;
    }
  }
  function clearFilters() {
    query = '';
    searchFields = {};
    selectedKinds = [];
    status = '';
    timeRange = null;
    void load();
  }
  function toggleKind(value: string) {
    selectedKinds = selectedKinds.includes(value)
      ? selectedKinds.filter((kind) => kind !== value)
      : [...selectedKinds, value];
    void load();
  }
  function refreshSelected() {
    if (selected) void loadDetail(selected);
    else void load();
  }
  $: if (scopeId !== loadedScope) {
    loadedScope = scopeId;
    void load();
  }
  onDestroy(() => {
    requestVersion++;
    detailVersion++;
    if (searchTimer) clearTimeout(searchTimer);
    closeListStream();
    closeDetailStream();
  });
</script>

<section class="observability-section">
  <div class="observability-heading-row">
    <div class="observability-title">
      <h2>
        观测 <small class="observability-heading-code">OBSERVABILITY</small>
      </h2>
      <p>查看当前范围内诊断、巡检和工作流的模型调用、工具调用与知识检索。</p>
    </div>
    <div class="observability-toolbar">
      <button
        class="clear-filter"
        class:inactive={!hasFilters}
        type="button"
        disabled={!hasFilters}
        aria-hidden={!hasFilters}
        on:click={clearFilters}><X size={13} />清除</button
      >
      <SearchInput
        className="observability-search"
        bind:value={query}
        fieldSearchable
        fieldOptions={searchOptions}
        fieldValues={searchFields}
        width="235px"
        height="34px"
        placeholder="搜索执行，或输入 provider:"
        ariaLabel="搜索观测记录"
        on:fields={(event) => {
          searchFields = event.detail;
          scheduleLoad();
        }}
      />
      <div class="trace-filter-group" role="group" aria-label="执行类型">
        {#each kindOptions as [value, text]}
          <button
            class:active={selectedKinds.length === 0 ||
              selectedKinds.includes(value)}
            type="button"
            aria-pressed={selectedKinds.length === 0 ||
              selectedKinds.includes(value)}
            on:click={() => toggleKind(value)}>{text}</button
          >
        {/each}
      </div>
      <select
        bind:value={status}
        on:change={() => void load()}
        aria-label="状态筛选"
      >
        <option value="">全部状态</option>
        {#each Object.entries(statusLabels) as [value, text]}<option {value}
            >{text}</option
          >{/each}
      </select>
      <TimeRangePicker
        value={timeRange}
        ariaLabel="选择执行时间范围"
        on:change={(event) => {
          timeRange = event.detail;
          void load();
        }}
      />
    </div>
  </div>

  <section class="observability-summary" aria-label="当前筛选执行概况">
    <article>
      <span>执行记录</span><strong>{summary.total}</strong>
      <small>{summary.active} 项正在运行</small>
    </article>
    <article>
      <span>成功率</span><strong
        >{summary.succeeded + summary.failed > 0
          ? `${Math.round((summary.succeeded / (summary.succeeded + summary.failed)) * 100)}%`
          : '—'}</strong
      ><small>{summary.succeeded} 项已完成</small>
    </article>
    <article>
      <span>失败记录</span><strong>{summary.failed}</strong>
      <small>当前筛选范围内</small>
    </article>
    <article>
      <span>平均耗时</span><strong
        >{formatAverageDuration(summary.average_duration_ms)}</strong
      ><small>已结束的执行</small>
    </article>
  </section>

  {#if error || detailError}<div class="observability-error" role="alert">
      <AlertCircle size={15} />{error || detailError}
    </div>{/if}
  <div class="observability-workspace">
    <aside class="trace-list panel">
      <div class="trace-list-heading">
        <h3>执行记录</h3>
        <span class="trace-list-count">{total} 条</span><button
          class="icon-action"
          type="button"
          aria-label="刷新执行记录"
          data-tooltip="刷新记录"
          on:click={() => void load()}
          disabled={loading}
          ><RefreshCw size={14} class={loading ? 'spin' : ''} /></button
        >
      </div>
      <div class="trace-list-scroll">
        {#each records as record (record.id)}
          <button
            class="trace-record"
            class:selected={selected?.id === record.id}
            type="button"
            on:click={() => void loadDetail(record)}
          >
            <span class={`trace-kind ${kindClass(record.kind)}`}
              >{label(record.kind, kindLabels)}</span
            >
            <strong>{record.title || '未命名执行'}</strong>
            <span class="trace-record-meta"
              ><span>{label(record.status, statusLabels)}</span><time
                >{formatTime(record.created_at)}</time
              ></span
            >
          </button>
        {:else}
          <EmptyState
            >{loading
              ? '正在加载观测记录…'
              : '当前范围暂无执行记录。'}</EmptyState
          >
        {/each}
      </div>
      {#if records.length < total}<button
          class="trace-load-more"
          type="button"
          on:click={() => void load(false)}
          disabled={loading}>{loading ? '加载中…' : '加载更多'}</button
        >{/if}
    </aside>

    <section class="trace-flow panel" aria-label="运行流程">
      <div class="trace-panel-heading">
        <h3>运行流程</h3>
        <span>{steps.length} 个步骤</span><button
          class="icon-action"
          type="button"
          aria-label="刷新运行流程"
          data-tooltip="刷新流程"
          on:click={refreshSelected}
          disabled={!selected || detailLoading}
          ><RefreshCw size={14} class={detailLoading ? 'spin' : ''} /></button
        >
      </div>
      {#if selected}
        <div class="trace-flow-heading">
          <div>
            <span class={`trace-kind ${kindClass(selected.kind)}`}
              >{label(selected.kind, kindLabels)}</span
            >
            <h4>{selected.title || '未命名执行'}</h4>
          </div>
          <span class={`trace-status status-${selected.status}`}
            >{label(selected.status, statusLabels)}</span
          >
        </div>
        <div class="trace-flow-meta">
          <span><Clock3 size={13} />{formatTime(selected.created_at)}</span
          ><span>{steps.length} 个步骤</span>
        </div>
        <div class="trace-flow-scroll">
          {#if detailLoading}<div class="trace-loading">
              <Activity size={18} class="spin" />正在读取执行步骤…
            </div>
          {:else if steps.length === 0}<EmptyState
              >该执行尚未记录可展示的步骤。</EmptyState
            >
          {:else}<div class="trace-nodes">
              {#each steps as step, index (step.id)}<button
                  class="trace-node"
                  class:selected={selectedStep?.id === step.id}
                  type="button"
                  on:click={() => (selectedStep = step)}
                  ><span class="trace-node-index">{index + 1}</span><span
                    class="trace-node-copy"
                    ><strong>{step.name}</strong><small
                      >{step.kind} · {formatDuration(step)}</small
                    ></span
                  ><span class={`node-state status-${step.status}`}
                    >{label(step.status, statusLabels)}</span
                  ></button
                >{/each}
            </div>{/if}
        </div>
      {:else}<EmptyState>从左侧选择一条执行记录。</EmptyState>{/if}
    </section>

    <aside class="trace-detail panel">
      <div class="trace-panel-heading">
        <h3>节点详情</h3>
        <span>{selectedStep?.kind ?? '未选择'}</span><button
          class="icon-action"
          type="button"
          aria-label="刷新节点详情"
          data-tooltip="刷新详情"
          on:click={refreshSelected}
          disabled={!selected || detailLoading}
          ><RefreshCw size={14} class={detailLoading ? 'spin' : ''} /></button
        >
      </div>
      {#if selectedStep}
        <div class="trace-detail-heading">
          <div><strong>{selectedStep.name}</strong></div>
          <span class={`trace-status status-${selectedStep.status}`}
            >{label(selectedStep.status, statusLabels)}</span
          >
        </div>
        <dl class="trace-detail-meta">
          <div>
            <dt>类型</dt>
            <dd>{selectedStep.kind}</dd>
          </div>
          <div>
            <dt>耗时</dt>
            <dd>{formatDuration(selectedStep)}</dd>
          </div>
          <div>
            <dt>开始</dt>
            <dd>{formatTime(selectedStep.started_at)}</dd>
          </div>
        </dl>
        {#if selectedStep.error}<div class="trace-detail-error">
            <AlertCircle size={14} />{selectedStep.error}
          </div>{/if}
        <section class="trace-payload">
          <h4>输入</h4>
          <pre>{pretty(selectedStep.input)}</pre>
        </section>
        <section class="trace-payload">
          <h4>输出</h4>
          <pre>{pretty(selectedStep.output)}</pre>
        </section>
        <details class="trace-payload">
          <summary>元数据</summary>
          <pre>{pretty(selectedStep.metadata)}</pre>
        </details>
      {:else}<EmptyState>选择流程步骤查看输入、输出和元数据。</EmptyState>{/if}
    </aside>
  </div>
</section>

<style>
  .observability-section {
    margin-top: var(--page-content-top-gap);
    container-type: inline-size;
  }
  .observability-heading-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    min-width: 0;
    margin-bottom: 12px;
  }
  .observability-title {
    flex: 0 1 auto;
    min-width: 160px;
  }
  .observability-title h2 {
    margin: 0;
    color: var(--theme-fg-strong);
    font-size: 16px;
    white-space: nowrap;
  }
  .observability-title p {
    text-overflow: ellipsis;
    overflow: hidden;
    margin: 4px 0 0;
    color: var(--theme-fg-muted);
    font-size: 11px;
    line-height: 1.35;
    white-space: nowrap;
  }
  .observability-heading-code {
    margin-left: 5px;
    color: var(--theme-fg-muted);
    font-size: 12px;
    font-weight: 600;
    letter-spacing: 0.04em;
    vertical-align: middle;
  }
  .observability-summary {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 10px;
    margin: 0 0 14px;
  }
  .observability-summary article {
    display: grid;
    min-width: 0;
    gap: 5px;
    padding: 11px 13px;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border);
    border-radius: 6px;
  }
  .observability-summary span,
  .observability-summary small {
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .observability-summary strong {
    color: var(--theme-fg-strong);
    font-size: 19px;
    font-variant-numeric: tabular-nums;
    line-height: 1.1;
  }
  .observability-toolbar {
    display: flex;
    min-width: 760px;
    margin-left: auto;
    flex: 0 1 auto;
    align-items: center;
    justify-content: flex-end;
    gap: 6px;
    overflow: visible;
    flex-wrap: nowrap;
  }
  .observability-toolbar > :global(.search-input-shell) {
    flex: 0 1 235px;
    width: 235px;
    max-width: 235px;
    min-width: 160px;
  }
  .trace-filter-group {
    display: inline-flex;
    flex: 0 0 auto;
    border: 1px solid var(--theme-border);
    border-radius: 7px;
    overflow: hidden;
  }
  .trace-filter-group button {
    min-height: 29px;
    padding: 0 7px;
    border: 0;
    border-right: 1px solid var(--theme-border);
    background: var(--theme-bg-surface);
    color: var(--theme-fg-muted);
    font-size: 10px;
    white-space: nowrap;
  }
  .trace-filter-group button:last-child {
    border-right: 0;
  }
  .trace-filter-group button.active {
    background: var(--theme-bg-raised);
    color: var(--theme-fg);
    font-weight: 600;
  }
  .observability-toolbar select {
    width: 110px;
    min-width: 110px;
    height: 29px;
    min-height: 29px;
    padding: 0 20px 0 7px;
    font-size: 10px;
  }
  .clear-filter {
    display: inline-flex;
    flex: 0 0 52px;
    justify-content: center;
    align-items: center;
    gap: 4px;
    min-height: 29px;
    padding: 0 5px;
    border: 0;
    background: transparent;
    color: var(--theme-fg-muted);
    font-size: 11px;
    white-space: nowrap;
  }
  .clear-filter.inactive {
    visibility: hidden;
  }
  .icon-action {
    display: inline-grid;
    width: 30px;
    height: 30px;
    flex: 0 0 auto;
    place-items: center;
    padding: 0;
    color: var(--theme-fg-muted);
    background: transparent;
    border: 1px solid transparent;
    border-radius: 6px;
    cursor: pointer;
  }
  .icon-action:hover:not(:disabled) {
    color: var(--theme-fg);
    background: var(--theme-bg-raised);
    border-color: var(--theme-border);
  }
  .icon-action:disabled {
    opacity: 0.45;
    cursor: default;
  }
  .observability-error,
  .trace-detail-error {
    display: flex;
    align-items: center;
    gap: 7px;
    color: var(--theme-danger);
    background: var(--theme-bg-danger-soft);
    border: 1px solid var(--theme-danger);
    padding: 8px 10px;
    border-radius: 6px;
    font-size: 12px;
  }
  .observability-workspace {
    display: grid;
    grid-template-columns: minmax(220px, 0.8fr) minmax(360px, 1.35fr) minmax(
        280px,
        1fr
      );
    gap: 12px;
    min-height: 560px;
  }
  .trace-list,
  .trace-flow,
  .trace-detail {
    min-width: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }
  .trace-list-heading,
  .trace-panel-heading {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: 8px;
    padding: 10px 12px;
    border-bottom: 1px solid var(--theme-border);
  }
  .trace-list-heading h3,
  .trace-panel-heading h3 {
    margin: 0;
    color: var(--theme-fg);
    font-size: 12px;
    font-weight: 700;
  }
  .trace-list-count,
  .trace-panel-heading > span {
    justify-self: end;
    color: var(--theme-fg-muted);
    font-size: 10px;
  }
  .trace-flow-heading,
  .trace-detail-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 12px 14px;
    border-bottom: 1px solid var(--theme-border);
  }
  .trace-list-heading span,
  .trace-flow-meta,
  .trace-record-meta,
  .trace-node small,
  .trace-detail-meta {
    color: var(--theme-fg-muted);
    font-size: 11px;
  }
  .trace-list-scroll,
  .trace-flow-scroll,
  .trace-detail {
    overflow: auto;
  }
  .trace-list-scroll {
    flex: 1;
  }
  .trace-record {
    width: 100%;
    display: block;
    text-align: left;
    border: 0;
    border-bottom: 1px solid var(--theme-border);
    background: transparent;
    padding: 12px 14px;
    color: var(--theme-fg);
  }
  .trace-record:hover,
  .trace-record.selected {
    background: var(--theme-bg-raised);
  }
  .trace-record strong {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    margin: 6px 0;
    font-size: 13px;
  }
  .trace-record-meta {
    display: flex;
    justify-content: space-between;
    gap: 8px;
  }
  .trace-kind,
  .trace-status {
    display: inline-flex;
    width: fit-content;
    align-items: center;
    border-radius: 4px;
    padding: 2px 6px;
    font-size: 10px;
    font-weight: 600;
  }
  .trace-kind-diagnosis {
    color: var(--theme-action);
    background: var(--theme-bg-info-soft);
  }
  .trace-kind-inspection {
    color: var(--theme-success);
    background: var(--theme-bg-success-soft);
  }
  .trace-kind-workflow {
    color: var(--theme-fg);
    background: var(--theme-bg-warning-soft);
  }
  .trace-status {
    background: var(--theme-bg-raised);
    color: var(--theme-fg-muted);
  }
  .status-succeeded {
    color: var(--theme-success);
  }
  .status-failed {
    color: var(--theme-danger);
  }
  .status-running,
  .status-queued,
  .status-planning {
    color: var(--theme-action);
  }
  .trace-load-more {
    margin: 10px 12px;
    border: 0;
    border-bottom: 1px solid currentColor;
    background: transparent;
    color: var(--theme-fg-muted);
    align-self: center;
    font-size: 12px;
  }
  .trace-flow-heading h4 {
    margin: 4px 0 0;
    overflow: hidden;
    font-size: 13px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .trace-detail-heading strong {
    overflow: hidden;
    font-size: 12px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .trace-flow-meta {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 9px 15px;
    border-bottom: 1px solid var(--theme-border);
  }
  .trace-flow-meta span {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .trace-flow-scroll {
    flex: 1;
    padding: 20px 26px;
  }
  .trace-nodes {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }
  .trace-nodes::before {
    content: '';
    position: absolute;
    left: 17px;
    top: 19px;
    bottom: 19px;
    width: 1px;
    background: var(--theme-border);
  }
  .trace-node {
    position: relative;
    z-index: 1;
    width: 100%;
    display: grid;
    grid-template-columns: 34px 1fr auto;
    align-items: center;
    gap: 10px;
    border: 1px solid var(--theme-border);
    background: var(--theme-bg-surface);
    color: var(--theme-fg);
    border-radius: 7px;
    padding: 10px 12px 10px 8px;
    text-align: left;
  }
  .trace-node:hover,
  .trace-node.selected {
    border-color: var(--theme-action);
    box-shadow: 0 0 0 2px var(--theme-border-icon-soft);
  }
  .trace-node-index {
    width: 20px;
    height: 20px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border);
    font-size: 10px;
    font-weight: 700;
  }
  .trace-node-copy {
    min-width: 0;
  }
  .trace-node-copy strong {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
  }
  .trace-node-copy small {
    display: block;
    margin-top: 3px;
  }
  .node-state {
    font-size: 10px;
  }
  .trace-loading {
    min-height: 180px;
    display: grid;
    place-items: center;
    align-content: center;
    gap: 8px;
    color: var(--theme-fg-muted);
    font-size: 12px;
  }
  .trace-detail {
    padding-bottom: 16px;
  }
  .trace-detail-heading {
    flex-shrink: 0;
  }
  .trace-detail-meta {
    display: grid;
    grid-template-columns: repeat(3, 1fr);
    gap: 8px;
    margin: 0;
    padding: 14px 15px;
  }
  .trace-detail-meta div {
    min-width: 0;
  }
  .trace-detail-meta dt {
    margin-bottom: 4px;
  }
  .trace-detail-meta dd {
    margin: 0;
    color: var(--theme-fg);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .trace-detail-error {
    margin: 0 15px 12px;
  }
  .trace-payload {
    margin: 0 15px 14px;
  }
  .trace-payload h4,
  .trace-payload summary {
    margin: 0 0 7px;
    font-size: 12px;
    font-weight: 600;
  }
  .trace-payload pre {
    max-height: 180px;
    overflow: auto;
    margin: 0;
    padding: 10px;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    background: var(--theme-bg-raised);
    white-space: pre-wrap;
    word-break: break-word;
    font:
      11px/1.55 ui-monospace,
      SFMono-Regular,
      Menlo,
      monospace;
  }
  .spin {
    animation: observability-spin 0.9s linear infinite;
  }
  @keyframes observability-spin {
    to {
      transform: rotate(360deg);
    }
  }
  @container (max-width: 945px) {
    .observability-heading-row {
      flex-direction: column;
      align-items: stretch;
    }
    .observability-toolbar {
      width: 100%;
    }
  }
  @media (max-width: 1100px) {
    .observability-summary {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .observability-workspace {
      grid-template-columns: minmax(200px, 0.8fr) minmax(300px, 1.2fr);
    }
    .trace-detail {
      grid-column: 1 / -1;
      min-height: 300px;
    }
  }
  @container (max-width: 770px) {
    .observability-toolbar {
      min-width: 0;
      flex-wrap: wrap;
    }
    .observability-toolbar > :global(.search-input-shell) {
      flex-basis: min(235px, calc(100% - 58px));
      min-width: 0;
    }
  }
  @media (max-width: 760px) {
    .observability-summary {
      gap: 7px;
    }
    .observability-summary article {
      padding: 9px;
    }
    .observability-workspace {
      grid-template-columns: 1fr;
      min-height: 0;
    }
    .trace-list,
    .trace-flow,
    .trace-detail {
      min-height: 280px;
    }
  }
</style>
