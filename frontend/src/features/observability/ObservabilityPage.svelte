<script lang="ts">
  import { onDestroy } from 'svelte';
  import {
    Activity,
    AlertCircle,
    BrainCircuit,
    Braces,
    ChevronDown,
    Clock3,
    FileCheck2,
    GitBranch,
    RefreshCw,
    Search,
    Workflow,
    Wrench,
    X
  } from 'lucide-svelte';
  import TimeRangePicker from '../../components/TimeRangePicker.svelte';
  import { timeRangeParams, type TimeRange } from '../../components/timeRange';
  import EmptyState from '../../components/EmptyState.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import { freeSearchQuery } from '../../components/searchInput';
  import {
    createObservationController,
    formatDuration
  } from './observationController';
  export let scopeId = '';
  const controller = createObservationController();
  $: ({
    records,
    selected,
    steps,
    summary,
    next,
    full,
    loading,
    detailLoading,
    error,
    detailError
  } = $controller);
  let stepID = '';
  $: selectedStep =
    steps.find((step) => step.id === stepID) ?? steps[0] ?? null;
  let query = '';
  let searchFields: Record<string, string> = {};
  let selectedKinds: string[] = [];
  let status = '';
  let timeRange: TimeRange = null;
  $: hasFilters = Boolean(query || selectedKinds.length || status || timeRange);
  let loadedScope = '';
  let searchTimer: ReturnType<typeof setTimeout> | undefined;
  let collapsedStepIDs = new Set<string>();
  let collapsedRecordID = '';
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
  const stepKindLabels: Record<string, string> = {
    model: '模型推理',
    assistant: '模型输出',
    tool: '工具调用',
    knowledge: '知识检索',
    workflow: '工作流节点',
    evidence: '证据处理',
    execution: '任务编排'
  };
  const stepIconMap = {
    model: BrainCircuit,
    assistant: Braces,
    tool: Wrench,
    knowledge: Search,
    workflow: Workflow,
    evidence: FileCheck2,
    execution: GitBranch
  };
  $: if ((selected?.id ?? '') !== collapsedRecordID) {
    collapsedRecordID = selected?.id ?? '';
    collapsedStepIDs = new Set<string>();
  }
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
  function formatAverageDuration(value: number) {
    if (value <= 0) return '—';
    return value < 1000
      ? `${Math.round(value)} ms`
      : `${(value / 1000).toFixed(1)} s`;
  }
  function formatRecordDuration(record: {
    started_at?: string;
    completed_at?: string;
  }) {
    if (!record?.started_at || !record.completed_at) return '进行中';
    return formatAverageDuration(
      Math.max(
        0,
        Date.parse(record.completed_at) - Date.parse(record.started_at)
      )
    );
  }
  function pretty(value: unknown) {
    if (value === undefined || value === null || value === '') return '无';
    return typeof value === 'string' ? value : JSON.stringify(value, null, 2);
  }
  function kindClass(value: string) {
    return `trace-kind-${value}`;
  }
  function stepLabel(value: string) {
    return stepKindLabels[value] || value || '执行步骤';
  }
  function stepIcon(value: string) {
    return stepIconMap[value as keyof typeof stepIconMap] || Activity;
  }
  function stepName(step: (typeof steps)[number]) {
    return step.name || stepLabel(step.kind);
  }
  function parallelLabel(kind: string) {
    if (kind === 'execution') return 'subagent 并行';
    if (kind === 'tool' || kind === 'knowledge') return '工具并行';
    return '并行分支';
  }
  function parallelIcon(kind: string, marker: string) {
    return marker === 'end' ? GitBranch : stepIcon(kind);
  }
  function flattenSteps(
    items: typeof steps,
    collapsedIDs: Set<string> = collapsedStepIDs
  ) {
    const byParent = new Map<string, typeof steps>();
    const roots: typeof steps = [];
    for (const step of items) {
      if (step.parent_id) {
        const siblings = byParent.get(step.parent_id) ?? [];
        siblings.push(step);
        byParent.set(step.parent_id, siblings);
      } else roots.push(step);
    }
    const flat: {
      step: (typeof steps)[number];
      depth: number;
      children: number;
      group: string;
    }[] = [];
    const visited = new Set<string>();
    function visit(step: (typeof steps)[number], depth: number) {
      if (visited.has(step.id)) return;
      visited.add(step.id);
      const children = byParent.get(step.id) ?? [];
      const currentGroup = step.parallel
        ? step.parent_id || step.execution_id || ''
        : '';
      flat.push({
        step,
        depth,
        children: children.length,
        group: currentGroup
      });
      for (const child of children) visit(child, depth + 1);
    }
    for (const root of roots) visit(root, 0);
    for (const step of items) visit(step, 0);
    const byID = new Map(items.map((step) => [step.id, step]));
    const visible = flat.filter(({ step }) => {
      let parentID = step.parent_id;
      while (parentID) {
        if (collapsedIDs.has(parentID)) return false;
        parentID = byID.get(parentID)?.parent_id;
      }
      return true;
    });
    const result: {
      step: (typeof steps)[number] | null;
      depth: number;
      children: number;
      group?: string;
      parallelKind?: string;
      marker?: 'start' | 'end';
    }[] = [];
    for (let index = 0; index < visible.length; index += 1) {
      const item = visible[index];
      const previous = visible[index - 1];
      const next = visible[index + 1];
      const begins = item.group && (!previous || previous.group !== item.group);
      if (begins) {
        result.push({
          step: null,
          depth: item.depth,
          children: 0,
          group: item.group,
          parallelKind: item.step.kind,
          marker: 'start'
        });
      }
      result.push(item);
      const ends = item.group && (!next || next.group !== item.group);
      if (ends) {
        result.push({
          step: null,
          depth: item.depth,
          children: 0,
          group: item.group,
          parallelKind: item.step.kind,
          marker: 'end'
        });
      }
    }
    return result;
  }
  $: flowSteps = flattenSteps(steps, collapsedStepIDs);
  function toggleStepCollapsed(id: string) {
    const next = new Set(collapsedStepIDs);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    collapsedStepIDs = next;
  }
  function childCount(id: string) {
    return steps.filter((step) => step.parent_id === id).length;
  }
  function selectFlowStep(step: { id: string } | null) {
    if (step) stepID = step.id;
  }
  function activateFlowStep(
    event: KeyboardEvent,
    step: (typeof steps)[number]
  ) {
    if (event.key === 'Enter' || event.key === ' ') {
      event.preventDefault();
      selectFlowStep(step);
    }
  }
  function scheduleLoad() {
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => void load(), 240);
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
  function load() {
    clearTimeout(searchTimer);
    controller.load(scopeId, listFilters());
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
    if (selected) controller.select(selected);
    else void load();
  }
  $: if (scopeId !== loadedScope) {
    loadedScope = scopeId;
    void load();
  }
  onDestroy(() => {
    clearTimeout(searchTimer);
    controller.destroy();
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
        <span class="trace-list-count">{summary.total} 条</span><button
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
            on:click={() => controller.select(record)}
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
      {#if next}<button
          class="trace-load-more"
          type="button"
          on:click={() => controller.more()}
          disabled={loading}
          >{loading ? '加载中…' : full ? '查看更早记录' : '加载更多'}</button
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
          <span
            ><Clock3 size={13} />开始 {formatTime(
              selected.started_at || selected.created_at
            )}</span
          ><span>结束 {formatTime(selected.completed_at)}</span><span
            >总耗时 {formatRecordDuration(selected)}</span
          ><span>{steps.length} 个步骤</span>
        </div>
        <div class="trace-flow-scroll">
          {#if detailLoading && steps.length === 0}<div class="trace-loading">
              <Activity size={18} class="spin" />正在读取执行步骤…
            </div>
          {:else if steps.length === 0}<EmptyState
              >该执行尚未记录可展示的步骤。</EmptyState
            >
          {:else}<div class:trace-updating={detailLoading} class="trace-nodes">
              {#each flowSteps as item, index (item.step?.id ?? `${item.marker}-${index}`)}
                {#if item.marker}<div
                    class={`trace-parallel-marker trace-parallel-${item.marker}`}
                    style={`--trace-depth: ${item.depth}`}
                  >
                    <svelte:component
                      this={parallelIcon(item.parallelKind || '', item.marker)}
                      size={13}
                      aria-hidden="true"
                    /><strong
                      >{item.marker === 'start'
                        ? parallelLabel(item.parallelKind || '')
                        : '分支汇合'}</strong
                    ><small
                      >{item.marker === 'start'
                        ? '同时执行的分支'
                        : '分支结果已汇总'}</small
                    >
                  </div>{:else if item.step}<div
                    style={`--trace-depth: ${item.depth}`}
                    class={`trace-node trace-node-kind-${item.step.kind}`}
                    class:selected={selectedStep?.id === item.step.id}
                    class:collapsed={collapsedStepIDs.has(item.step.id)}
                    role="button"
                    tabindex="0"
                    aria-pressed={selectedStep?.id === item.step.id}
                    on:click={() => selectFlowStep(item.step)}
                    on:keydown={(event) => activateFlowStep(event, item.step!)}
                  >
                    <span
                      class={`trace-node-icon trace-node-icon-${item.step.kind}`}
                    >
                      <svelte:component
                        this={stepIcon(item.step.kind)}
                        size={15}
                        strokeWidth={2}
                        aria-hidden="true"
                      />
                    </span><span class="trace-node-copy"
                      ><strong>{stepName(item.step)}</strong><small
                        ><span
                          class={`trace-node-kind-label trace-node-kind-text-${item.step.kind}`}
                          >{stepLabel(item.step.kind)}</span
                        >
                        {#if item.children}<span
                            >{collapsedStepIDs.has(item.step.id)
                              ? `${item.children} 个子步骤已折叠`
                              : `${item.children} 个子步骤`}</span
                          >{/if}
                        <span>开始 {formatTime(item.step.started_at)}</span>
                        <span>耗时 {formatDuration(item.step)}</span></small
                      ></span
                    ><span class="trace-node-side"
                      ><span class={`node-state status-${item.step.status}`}>
                        {label(item.step.status, statusLabels)}</span
                      >
                      {#if item.children}<button
                          class="trace-node-toggle"
                          type="button"
                          aria-label={collapsedStepIDs.has(item.step.id)
                            ? '展开子步骤'
                            : '折叠子步骤'}
                          aria-expanded={!collapsedStepIDs.has(item.step.id)}
                          data-tooltip={collapsedStepIDs.has(item.step.id)
                            ? '展开子步骤'
                            : '折叠子步骤'}
                          on:click|stopPropagation={() =>
                            toggleStepCollapsed(item.step!.id)}
                          ><ChevronDown
                            size={14}
                            aria-hidden="true"
                            style={collapsedStepIDs.has(item.step.id)
                              ? 'transform: rotate(-90deg)'
                              : ''}
                          /></button
                        >{/if}</span
                    >
                  </div>{/if}{/each}
            </div>{/if}
        </div>
      {:else}<EmptyState>从左侧选择一条执行记录。</EmptyState>{/if}
    </section>

    <aside class="trace-detail panel">
      <div class="trace-panel-heading">
        <h3>节点详情</h3>
        <span>{selectedStep ? stepLabel(selectedStep.kind) : '未选择'}</span
        ><button
          class="icon-action"
          type="button"
          aria-label="刷新节点详情"
          data-tooltip="刷新详情"
          on:click={refreshSelected}
          disabled={!selected || detailLoading}
          ><RefreshCw size={14} class={detailLoading ? 'spin' : ''} /></button
        >
      </div>
      <div class="trace-detail-scroll">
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
              <dd>{stepLabel(selectedStep.kind)}</dd>
            </div>
            <div>
              <dt>耗时</dt>
              <dd>{formatDuration(selectedStep)}</dd>
            </div>
            <div>
              <dt>开始</dt>
              <dd>{formatTime(selectedStep.started_at)}</dd>
            </div>
            <div>
              <dt>父步骤</dt>
              <dd>{selectedStep.parent_id || '顶层步骤'}</dd>
            </div>
            <div>
              <dt>子步骤</dt>
              <dd>{childCount(selectedStep.id)} 个</dd>
            </div>
            <div>
              <dt>调用编号</dt>
              <dd>{selectedStep.call_id || '—'}</dd>
            </div>
            <div>
              <dt>证据编号</dt>
              <dd>{selectedStep.evidence_id || '—'}</dd>
            </div>
            <div>
              <dt>执行 ID</dt>
              <dd>
                {selectedStep.execution_id || selected?.execution_id || '—'}
              </dd>
            </div>
            <div>
              <dt>事件序号</dt>
              <dd>{selectedStep.sequence || '—'}</dd>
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
        {:else}<EmptyState>选择流程步骤查看输入、输出和元数据。</EmptyState
          >{/if}
      </div>
    </aside>
  </div>
</section>

<style>
  .observability-section {
    margin-top: var(--page-content-top-gap);
    min-height: 0;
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
    height: max(320px, min(760px, calc(100dvh - 380px)));
    min-height: 0;
  }
  .trace-list,
  .trace-flow,
  .trace-detail {
    min-width: 0;
    min-height: 0;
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
  .trace-detail-scroll {
    min-height: 0;
    overflow-y: auto;
    overscroll-behavior: contain;
    scrollbar-gutter: stable both-edges;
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
  .trace-detail-scroll {
    flex: 1;
    min-height: 0;
    padding: 0 0 16px;
  }
  .trace-nodes {
    position: relative;
    display: block;
    gap: 10px;
  }
  .trace-nodes.trace-updating {
    opacity: 0.78;
    transition: opacity 120ms ease;
  }
  .trace-parallel-marker {
    display: flex;
    align-items: center;
    gap: 8px;
    width: calc(100% - var(--trace-depth, 0) * 22px - 12px);
    margin: 2px 0 4px calc(var(--trace-depth, 0) * 22px + 6px);
    min-height: 30px;
    padding: 4px 10px;
    color: var(--theme-fg-muted);
    border-left: 2px solid var(--theme-border-strong);
    border-bottom: 1px dashed var(--theme-border);
    font-size: 10px;
    font-weight: 700;
  }
  .trace-parallel-start {
    border-top: 1px dashed var(--theme-border);
    border-radius: 6px 6px 0 0;
    color: var(--theme-action);
  }
  .trace-parallel-end {
    min-height: 24px;
    margin-bottom: 5px;
    border-bottom: 0;
    border-radius: 0 0 6px 6px;
    color: var(--theme-fg-muted);
  }
  .trace-parallel-marker strong {
    flex: 0 0 auto;
  }
  .trace-parallel-marker small {
    flex: 1 1 auto;
    color: var(--theme-fg-muted);
    font-size: 10px;
    font-weight: 400;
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
    --trace-kind-color: var(--theme-border);
    position: relative;
    z-index: 1;
    width: calc(100% - var(--trace-depth, 0) * 22px);
    margin-left: calc(var(--trace-depth, 0) * 22px);
    display: grid;
    grid-template-columns: 30px minmax(0, 1fr) auto;
    align-items: center;
    gap: 10px;
    flex: 0 0 64px;
    min-height: 64px;
    height: 64px;
    overflow: hidden;
    border: 1px solid var(--theme-border);
    background: var(--theme-bg-surface);
    color: var(--theme-fg);
    border-radius: 7px;
    padding: 10px 12px 10px 8px;
    text-align: left;
    border-left: 3px solid var(--trace-kind-color);
    box-sizing: border-box;
    margin-bottom: 10px;
  }
  .trace-node-kind-model {
    --trace-kind-color: var(--theme-action);
  }
  .trace-node-kind-assistant {
    --trace-kind-color: var(--theme-fg-muted);
  }
  .trace-node-kind-tool {
    --trace-kind-color: var(--theme-success);
  }
  .trace-node-kind-knowledge {
    --trace-kind-color: var(--theme-warning);
  }
  .trace-node-kind-workflow {
    --trace-kind-color: var(--theme-info, var(--theme-action));
  }
  .trace-node-kind-evidence {
    --trace-kind-color: var(--theme-accent);
  }
  .trace-node-kind-execution {
    --trace-kind-color: var(--theme-action);
  }
  .trace-node:hover,
  .trace-node.selected,
  .trace-node:focus-visible {
    border-color: var(--theme-action);
    border-left-color: var(--trace-kind-color);
    box-shadow: 0 0 0 2px var(--theme-border-icon-soft);
  }
  .trace-node-icon {
    display: grid;
    width: 28px;
    height: 28px;
    place-items: center;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border);
    border-radius: 6px;
  }
  .trace-node-icon-model,
  .trace-node-kind-text-model {
    color: var(--theme-action);
  }
  .trace-node-icon-assistant,
  .trace-node-kind-text-assistant {
    color: var(--theme-fg-muted);
  }
  .trace-node-icon-tool,
  .trace-node-kind-text-tool {
    color: var(--theme-success);
  }
  .trace-node-icon-knowledge,
  .trace-node-kind-text-knowledge {
    color: var(--theme-warning);
  }
  .trace-node-icon-workflow,
  .trace-node-kind-text-workflow {
    color: var(--theme-info, var(--theme-action));
  }
  .trace-node-icon-evidence,
  .trace-node-kind-text-evidence {
    color: var(--theme-accent);
  }
  .trace-node-icon-execution,
  .trace-node-kind-text-execution {
    color: var(--theme-action);
  }
  .trace-node-copy {
    min-width: 0;
    overflow: hidden;
  }
  .trace-node-copy strong {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
  }
  .trace-node-copy small {
    display: flex;
    align-items: center;
    min-width: 0;
    gap: 5px 9px;
    margin-top: 3px;
    overflow: hidden;
    white-space: nowrap;
  }
  .trace-node-copy small > span {
    flex: 0 0 auto;
  }
  .trace-node-kind-label {
    font-weight: 600;
  }
  .trace-node-side {
    display: flex;
    align-items: center;
    gap: 7px;
    white-space: nowrap;
  }
  .trace-node-toggle {
    display: grid;
    width: 24px;
    height: 24px;
    place-items: center;
    padding: 0;
    color: var(--theme-fg-muted);
    background: transparent;
    border: 1px solid transparent;
    border-radius: 4px;
    cursor: pointer;
  }
  .trace-node-toggle:hover {
    color: var(--theme-fg);
    background: var(--theme-bg-raised);
    border-color: var(--theme-border);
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
    grid-template-columns: repeat(4, minmax(0, 1fr));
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
      grid-template-rows: minmax(0, 1fr) minmax(200px, 0.65fr);
      height: max(420px, min(760px, calc(100dvh - 380px)));
      min-height: 0;
    }
    .trace-detail {
      grid-column: 1 / -1;
      min-height: 0;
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
      grid-template-rows: repeat(3, minmax(0, 1fr));
      height: max(720px, min(980px, calc(100dvh - 250px)));
    }
    .trace-list,
    .trace-flow,
    .trace-detail {
      min-height: 0;
    }
  }
</style>
