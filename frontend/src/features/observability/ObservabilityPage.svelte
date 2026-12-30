<script lang="ts">
  import ClearFilters from '../../components/ClearFilters.svelte';
  import CountFilter from '../../components/CountFilter.svelte';
  import { executionStatusColor } from '../../lib/executionStatus';
  import { resourceContextDisplay } from '../../lib/resourceContextDisplay';
  import { onDestroy, tick } from 'svelte';
  import {
    Activity,
    AlertCircle,
    BookOpenCheck,
    BrainCircuit,
    ChevronDown,
    Clock3,
    FileCheck2,
    GitBranch,
    ListTree,
    Link2,
    MessageSquareText,
    Network,
    RefreshCw,
    Search,
    UserSearch,
    Workflow,
    Wrench,
    X,
    ZoomIn,
    ZoomOut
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
  import {
    diagramBlocks,
    groupSavedEvidence,
    formatElapsed,
    type FlowBlock,
    flattenObservabilitySteps
  } from './observabilityPresentation';
  export let scopeId = '';
  const controller = createObservationController();
  $: ({
    records,
    selected,
    steps: rawSteps,
    summary,
    next,
    full,
    loading,
    detailLoading,
    error,
    detailError
  } = $controller);
  $: ({ steps, savedEvidence } = groupSavedEvidence(rawSteps));
  let stepID = '';
  let diagram = true;
  let flowViewport: HTMLDivElement | undefined;
  const minZoom = 50;
  const maxZoom = 200;
  let zoomLevels = { diagram: 100, waterfall: 100 };
  let view: keyof typeof zoomLevels;
  $: view = diagram ? 'diagram' : 'waterfall';
  $: zoom = zoomLevels[view];
  $: selectedStep = stepID ? steps.find((step) => step.id === stepID) : null;
  let query = '';
  let searchFields: Record<string, string> = {};
  let selectedKinds: string[] = [];
  let timeRange: TimeRange = null;
  $: hasFilters = Boolean(query || selectedKinds.length || timeRange);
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
    skipped: '已跳过',
    unavailable: '不可用',
    waiting_approval: '等待审批'
  };
  const stepKindLabels: Record<string, string> = {
    user_input: '用户输入',
    skill: '技能加载',
    expert: '专家调查',
    model: '模型决策',
    tool: '工具调用',
    knowledge: '知识检索',
    workflow: '工作流节点',
    evidence: '证据处理',
    causal_chain: '因果分析',
    execution: '任务编排'
  };
  const stepIconMap = {
    user_input: MessageSquareText,
    skill: BookOpenCheck,
    expert: UserSearch,
    model: BrainCircuit,
    tool: Wrench,
    knowledge: Search,
    workflow: Workflow,
    evidence: FileCheck2,
    causal_chain: Link2,
    execution: GitBranch
  };
  $: if ((selected?.id ?? '') !== collapsedRecordID) {
    collapsedRecordID = selected?.id ?? '';
    zoomLevels = { diagram: 100, waterfall: 100 };
    stepID = '';
    collapsedStepIDs = new Set<string>();
  }
  const kindOptions = Object.keys(kindLabels);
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
  function formatRecordDuration(record: {
    started_at?: string;
    completed_at?: string;
  }) {
    if (!record?.started_at || !record.completed_at) return '进行中';
    return formatElapsed(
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
    const resource = resourceContextDisplay(step.name, step.metadata ?? {});
    if (resource) return resource.purpose;
    return step.name || stepLabel(step.kind);
  }
  function showStepName(step: (typeof steps)[number]) {
    return step.kind !== 'model' || stepName(step) !== stepLabel(step.kind);
  }
  function parallelLabel(kind: string) {
    if (kind === 'execution') return 'subagent 并行';
    if (kind === 'tool' || kind === 'knowledge') return '工具并行';
    return '并行分支';
  }
  function parallelIcon(kind: string, marker: string) {
    return marker === 'end' ? GitBranch : stepIcon(kind);
  }
  $: flowSteps = flattenObservabilitySteps(steps, collapsedStepIDs);
  function toggleStepCollapsed(id: string) {
    const next = new Set(collapsedStepIDs);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    collapsedStepIDs = next;
  }
  function centerDiagram(canvas: HTMLElement) {
    const viewport = canvas.parentElement!;
    let previousCenter = 0;
    const observer = new ResizeObserver(() => {
      const center = Math.max(
        0,
        (canvas.getBoundingClientRect().width - viewport.clientWidth) / 2
      );
      if (Math.abs(viewport.scrollLeft - previousCenter) < 2)
        viewport.scrollLeft = center;
      previousCenter = center;
    });
    observer.observe(canvas);
    observer.observe(viewport);
    return { destroy: () => observer.disconnect() };
  }
  async function setZoom(value: number, event?: WheelEvent) {
    const viewport = flowViewport;
    const canvas = viewport?.firstElementChild;
    const next = Math.min(maxZoom, Math.max(minZoom, value));
    if (!viewport || !canvas || !steps.length || next === zoom) return;

    // Anchor the cursor for wheel zoom and the visible content for buttons.
    const bounds = viewport.getBoundingClientRect();
    const before = canvas.getBoundingClientRect();
    const x = event?.clientX ?? bounds.left + viewport.clientWidth / 2;
    const y =
      event?.clientY ??
      (viewport.scrollTop
        ? bounds.top + viewport.clientHeight / 2
        : before.top);
    const ratio = next / zoom;
    zoomLevels[view] = next;
    await tick();
    if (viewport !== flowViewport) return;
    const after = canvas.getBoundingClientRect();
    viewport.scrollLeft +=
      after.left +
      after.width / 2 +
      (x - before.left - before.width / 2) * ratio -
      x;
    viewport.scrollTop += after.top + (y - before.top) * ratio - y;
  }
  function zoomWithWheel(event: WheelEvent) {
    if (!(event.ctrlKey || event.metaKey) || !event.deltaY || !steps.length)
      return;
    event.preventDefault();
    void setZoom(zoom - Math.sign(event.deltaY) * 10, event);
  }
  function childCount(id: string) {
    return steps.filter((step) => step.parent_id === id).length;
  }
  function selectFlowStep(step: { id: string } | null) {
    if (step) stepID = step.id;
  }
  function closeStepDetail() {
    stepID = '';
  }
  function closeOnBlankClick(event: MouseEvent) {
    const target = event.target;
    if (!selectedStep || !(target instanceof Element)) return;
    if (
      target.closest(
        '.trace-detail, .flow-card, button, [role="button"], a, input, select, textarea, label, [contenteditable]'
      )
    )
      return;
    closeStepDetail();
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
    timeRange = null;
    void load();
  }
  function changeKinds(values: string[]) {
    selectedKinds = values;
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

<svelte:window
  on:click={closeOnBlankClick}
  on:keydown={(event) => {
    if (event.key === 'Escape' && selectedStep) closeStepDetail();
  }}
/>

{#snippet sequence(blocks: FlowBlock[])}
  <div class="flow-sequence">
    {#each blocks as block}
      {#if 'branches' in block}
        <div class="flow-fork">
          {#each block.branches as branch}
            <div class="flow-branch">{@render sequence(branch)}</div>
          {/each}
        </div>
      {:else}
        {@const step = block.step}
        <div
          class={`flow-card trace-node-kind-${step.kind}`}
          class:selected={selectedStep?.id === step.id}
        >
          <button
            type="button"
            class="flow-select"
            aria-pressed={selectedStep?.id === step.id}
            on:click={() => selectFlowStep(step)}
            data-tooltip={stepName(step)}
          >
            <span class={`trace-node-icon trace-node-icon-${step.kind}`}
              ><svelte:component this={stepIcon(step.kind)} size={15} /></span
            >
            {#if showStepName(step)}<strong>{stepName(step)}</strong>{/if}
            <span
              class={`trace-node-kind-label trace-node-kind-text-${step.kind}`}
              >{stepLabel(step.kind)}</span
            >
            <span class="flow-result"
              ><span style:color={executionStatusColor(step.status)}
                >{label(step.status, statusLabels)}</span
              >{step.kind === 'user_input'
                ? formatTime(step.started_at)
                : formatDuration(step)}</span
            >
          </button>
          {#if block.children}
            {@const collapsed = collapsedStepIDs.has(step.id)}
            <button
              class="trace-node-toggle"
              type="button"
              aria-label={collapsed ? '展开子步骤' : '折叠子步骤'}
              aria-expanded={!collapsed}
              data-tooltip={collapsed ? '展开子步骤' : '折叠子步骤'}
              on:click={() => toggleStepCollapsed(step.id)}
            >
              <ChevronDown
                size={14}
                style={collapsed ? 'transform:rotate(-90deg)' : ''}
              />
            </button>
          {/if}
        </div>
      {/if}
    {/each}
  </div>
{/snippet}

<section class="observability-section">
  <div class="observability-heading-row">
    <div class="observability-title">
      <h2>
        观测 <small class="observability-heading-code">OBSERVABILITY</small>
      </h2>
      <p>查看当前范围内诊断、巡检和工作流的模型调用、工具调用与知识检索。</p>
    </div>
    <div class="observability-toolbar">
      <ClearFilters active={hasFilters} onClear={clearFilters} />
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
      <CountFilter
        ariaLabel="执行类型"
        options={kindOptions}
        labels={kindLabels}
        counts={summary.kind_counts}
        selected={selectedKinds}
        onChange={changeKinds}
      />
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

  <section
    class="observability-summary summary-grid"
    aria-label="当前筛选执行概况"
  >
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
        >{summary.average_duration_ms > 0
          ? formatElapsed(summary.average_duration_ms, 'seconds')
          : '—'}</strong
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
            <span class="trace-record-title">
              <strong data-tooltip={record.title}
                >{record.title || '未命名执行'}</strong
              >
              <span class={`trace-kind ${kindClass(record.kind)}`}
                >{label(record.kind, kindLabels)}</span
              >
            </span>
            <span class="trace-record-meta"
              ><span style:color={executionStatusColor(record.status)}
                >{label(record.status, statusLabels)}</span
              ><time>{formatTime(record.created_at)}</time></span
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
        <div class="flow-zoom" role="group" aria-label="画布缩放">
          <button
            type="button"
            class="icon-action"
            aria-label="缩小画布"
            data-tooltip="缩小"
            disabled={!steps.length || zoom <= minZoom}
            on:click={() => setZoom(zoom - 10)}
          >
            <ZoomOut size={14} />
          </button>
          <button
            type="button"
            class="icon-action zoom-value"
            aria-label="重置画布缩放"
            data-tooltip="重置为 100%"
            disabled={!steps.length}
            on:click={() => setZoom(100)}>{zoom}%</button
          >
          <button
            type="button"
            class="icon-action"
            aria-label="放大画布"
            data-tooltip="放大"
            disabled={!steps.length || zoom >= maxZoom}
            on:click={() => setZoom(zoom + 10)}
          >
            <ZoomIn size={14} />
          </button>
        </div>
        <div class="flow-switch" role="group" aria-label="运行流程视图">
          <button
            type="button"
            aria-pressed={diagram}
            on:click={() => (diagram = true)}
            ><Network size={13} />流程图</button
          >
          <button
            type="button"
            aria-pressed={!diagram}
            on:click={() => (diagram = false)}
            ><ListTree size={13} />瀑布图</button
          >
        </div>
        <button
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
        <div class="trace-flow-summary">
          <div class="trace-flow-heading">
            <div>
              <span class={`trace-kind ${kindClass(selected.kind)}`}
                >{label(selected.kind, kindLabels)}</span
              >
              <h4 data-tooltip={selected.title}>
                {selected.title || '未命名执行'}
              </h4>
            </div>
            <span
              class="trace-status"
              style:color={executionStatusColor(selected.status)}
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
        </div>
        {#key selected.id + diagram}
          <div
            class="trace-flow-scroll compact-scrollbar"
            class:diagram
            bind:this={flowViewport}
            on:wheel|nonpassive={zoomWithWheel}
            style:--flow-zoom={zoom / 100}
          >
            {#if detailLoading && steps.length === 0}<div class="trace-loading">
                <Activity size={18} class="spin" />正在读取执行步骤…
              </div>
            {:else if steps.length === 0}<EmptyState
                >该执行尚未记录可展示的步骤。</EmptyState
              >
            {:else if diagram}
              <div class="flow-canvas" use:centerDiagram>
                {@render sequence(diagramBlocks(flowSteps))}
              </div>
            {:else}<div
                class:trace-updating={detailLoading}
                class="trace-nodes"
              >
                {#each flowSteps as item, index (item.step?.id ?? `${item.marker}-${index}`)}
                  {#if item.marker}<div
                      class={`trace-parallel-marker trace-parallel-${item.marker}`}
                      style={`--trace-depth: ${item.depth}`}
                    >
                      <svelte:component
                        this={parallelIcon(
                          item.parallelKind || '',
                          item.marker
                        )}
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
                      on:keydown={(event) =>
                        activateFlowStep(event, item.step!)}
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
                        >{#if showStepName(item.step)}<strong
                            >{stepName(item.step)}</strong
                          >{/if}<small
                          ><span
                            class={`trace-node-kind-label trace-node-kind-text-${item.step.kind}`}
                            >{stepLabel(item.step.kind)}</span
                          >
                          {#if item.children}<span
                              >{collapsedStepIDs.has(item.step.id)
                                ? `${item.children} 个子步骤已折叠`
                                : `${item.children} 个子步骤`}</span
                            >{/if}
                          <span>开始 {formatTime(item.step.started_at)}</span
                          ></small
                        ></span
                      ><span class="trace-node-side">
                        <span class="step-duration"
                          >{item.step.kind === 'user_input'
                            ? ''
                            : formatDuration(item.step)}</span
                        >
                        <span class={`node-state status-${item.step.status}`}>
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
        {/key}
      {:else}<EmptyState>从左侧选择一条执行记录。</EmptyState>{/if}
    </section>

    {#if selectedStep}
      <aside class="trace-detail panel" aria-label="节点详情">
        <div class="trace-panel-heading">
          <h3>节点详情</h3>
          <span>{stepLabel(selectedStep.kind)}</span><button
            class="icon-action"
            type="button"
            aria-label="刷新节点详情"
            data-tooltip="刷新详情"
            on:click={refreshSelected}
            disabled={!selected || detailLoading}
            ><RefreshCw size={14} class={detailLoading ? 'spin' : ''} /></button
          >
          <button
            type="button"
            class="icon-action"
            aria-label="关闭节点详情"
            data-tooltip="关闭详情"
            on:click={closeStepDetail}><X size={15} /></button
          >
        </div>
        {#key selectedStep.id}
          <div class="trace-detail-scroll">
            <div class="trace-detail-heading">
              <div class={`trace-node-kind-${selectedStep.kind}`}>
                <span class="trace-node-icon"
                  ><svelte:component
                    this={stepIcon(selectedStep.kind)}
                    size={15}
                    aria-hidden="true"
                  /></span
                >
                <strong data-tooltip={stepName(selectedStep)}
                  >{stepName(selectedStep)}</strong
                >
              </div>
              <span class={`trace-status status-${selectedStep.status}`}
                >{label(selectedStep.status, statusLabels)}</span
              >
            </div>
            <dl class="trace-detail-meta">
              <div>
                <dt>类型</dt>
                <dd>{stepLabel(selectedStep.kind)}</dd>
              </div>
              {#if selectedStep.kind === 'user_input'}
                <div>
                  <dt>输入来源</dt>
                  <dd>{stepName(selectedStep)}</dd>
                </div>
                {#if selectedStep.metadata?.trigger}
                  <div>
                    <dt>触发方式</dt>
                    <dd>
                      {label(String(selectedStep.metadata.trigger), {
                        manual: '手动触发',
                        schedule: '定时触发',
                        retry: '重试'
                      })}
                    </dd>
                  </div>
                {/if}
              {:else}
                <div>
                  <dt>耗时</dt>
                  <dd>{formatDuration(selectedStep)}</dd>
                </div>
              {/if}
              <div>
                <dt>
                  {selectedStep.kind === 'user_input' ? '输入时间' : '开始'}
                </dt>
                <dd>{formatTime(selectedStep.started_at)}</dd>
              </div>
              {#if selectedStep.kind !== 'user_input'}
                {#if selectedStep.kind === 'skill' || selectedStep.kind === 'expert'}
                  {@const meta = selectedStep.metadata ?? {}}
                  <div>
                    <dt>版本</dt>
                    <dd>
                      {meta.version ??
                        meta.skill_version_id ??
                        meta.source_version_id ??
                        meta.expert_version_id ??
                        meta.expert_group_version_id ??
                        '—'}
                    </dd>
                  </div>
                  {#if selectedStep.kind === 'skill'}
                    <div>
                      <dt>来源</dt>
                      <dd>
                        {meta.activation === 'on_demand'
                          ? '按需加载'
                          : label(String(meta.source ?? 'user'), {
                              user: '任务指定',
                              context: '上下文匹配',
                              expert: '专家绑定'
                            })}
                      </dd>
                    </div>
                    {#if meta.reason}
                      <div>
                        <dt>原因</dt>
                        <dd>{meta.reason}</dd>
                      </div>
                    {/if}
                  {:else}
                    {#if typeof meta.resolution_us === 'number'}<div>
                        <dt>配置解析</dt>
                        <dd>{formatElapsed(meta.resolution_us / 1000)}</dd>
                      </div>{/if}
                    {#if meta.member_count != null}
                      <div>
                        <dt>专家组成员</dt>
                        <dd>{meta.member_count} 人</dd>
                      </div>{/if}
                  {/if}
                {/if}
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
                {#each savedEvidence.get(selectedStep.id) ?? [] as evidence (evidence.id)}
                  <div>
                    <dt>证据编号</dt>
                    <dd>{evidence.evidence_id || '—'}</dd>
                  </div>
                  <div>
                    <dt>证据保存耗时</dt>
                    <dd>{formatDuration(evidence)}</dd>
                  </div>
                {:else}
                  {#if selectedStep.evidence_id}
                    <div>
                      <dt>证据编号</dt>
                      <dd>{selectedStep.evidence_id}</dd>
                    </div>
                  {/if}
                {/each}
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
              {/if}
            </dl>
            {#if selectedStep.error}<div class="trace-detail-error">
                <AlertCircle size={14} />{selectedStep.error}
              </div>{/if}
            <section class="trace-payload">
              <h4>输入</h4>
              <pre>{pretty(
                  resourceContextDisplay(
                    selectedStep.name,
                    selectedStep.metadata ?? {}
                  )?.input ?? selectedStep.input
                )}</pre>
            </section>
            {#if selectedStep.kind !== 'user_input'}<section
                class="trace-payload"
              >
                <h4>输出</h4>
                <pre>{pretty(selectedStep.output)}</pre>
              </section>{/if}
            <details class="trace-payload">
              <summary>元数据</summary>
              <pre>{pretty(selectedStep.metadata)}</pre>
            </details>
          </div>
        {/key}
      </aside>
    {/if}
  </div>
</section>

<style>
  .observability-section {
    display: flex;
    flex-direction: column;
    flex: 1 0 auto;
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
    flex: 1 1 0;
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
  .observability-workspace {
    position: relative;
    display: grid;
    flex: 1 0 320px;
    min-height: 320px;
    grid-template-rows: minmax(0, 1fr);
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 10px;
  }
  .observability-summary {
    margin: 0 0 14px;
  }
  .observability-toolbar {
    display: flex;
    min-width: 0;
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
  .trace-flow {
    grid-column: 2 / -1;
    container-type: inline-size;
  }
  .trace-flow > .trace-panel-heading {
    display: flex;
    flex-wrap: wrap;
  }
  .flow-zoom {
    display: flex;
    margin-right: auto;
    align-items: center;
  }
  .flow-zoom .zoom-value {
    width: 44px;
    font-size: 11px;
    font-variant-numeric: tabular-nums;
  }
  @container (max-width: 395px) {
    .trace-flow > .trace-panel-heading {
      gap: 4px;
      padding-inline: 8px;
    }
    .flow-zoom .icon-action:not(.zoom-value) {
      width: 26px;
    }
    .flow-switch button :global(svg) {
      display: none;
    }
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
  }
  .trace-record,
  .trace-flow-summary,
  .trace-detail-heading {
    height: 66px;
    flex-shrink: 0;
    padding: 12px 14px;
    border: 0;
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
  .trace-record,
  .trace-flow-summary {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    row-gap: 6px;
  }
  .trace-record {
    width: 100%;
    text-align: left;
    background: transparent;
    color: var(--theme-fg);
  }
  .trace-record:hover,
  .trace-record.selected {
    background: var(--theme-bg-raised);
  }
  .trace-record-title,
  .trace-flow-heading > div,
  .trace-detail-heading > div {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    flex: 1;
  }
  .trace-record-title {
    justify-content: space-between;
  }
  .trace-detail-heading .trace-node-icon,
  .trace-kind,
  .trace-status {
    flex: none;
    white-space: nowrap;
  }
  .trace-record strong {
    display: block;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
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
  .trace-kind {
    color: var(--theme-accent-contrast);
    background: var(--theme-trace-diagnosis);
  }
  .trace-kind-inspection {
    background: var(--theme-trace-inspection);
  }
  .trace-kind-workflow {
    background: var(--theme-trace-workflow);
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
    margin: 0;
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
    white-space: nowrap;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .trace-flow-meta span {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .trace-flow-scroll {
    flex: 1;
    overflow-anchor: none;
    padding: 20px 26px;
  }
  .flow-canvas,
  .trace-nodes {
    zoom: var(--flow-zoom);
  }
  .flow-switch {
    display: flex;
    justify-self: end;
    padding: 2px;
    border-radius: 6px;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border);
  }
  .flow-switch button {
    display: flex;
    gap: 5px;
    align-items: center;
    color: var(--theme-fg-muted);
    border: 0;
    background: transparent;
    padding: 4px 8px;
    font-size: 11px;
    border-radius: 4px;
    white-space: nowrap;
  }
  .flow-switch button[aria-pressed='true'] {
    color: var(--theme-fg);
    background: var(--theme-bg-selected);
    font-weight: 600;
  }
  .flow-switch button:hover {
    color: var(--theme-fg);
  }
  .trace-flow-scroll.diagram {
    padding: 0;
    overflow: auto;
    scrollbar-gutter: auto;
  }
  .flow-canvas {
    --wire: var(--theme-flow-wire);
    width: max-content;
    min-width: 100%;
    box-sizing: border-box;
    padding: 16px 6px;
    background: radial-gradient(var(--theme-border) 0.75px, transparent 0.85px)
      center / 16px 16px;
  }
  .flow-sequence {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 24px;
    position: relative;
  }
  .flow-card {
    position: relative;
    width: 208px;
    border: 1px solid var(--theme-border);
    border-left: 3px solid var(--trace-kind-color, var(--theme-border));
    border-radius: 7px;
    background: var(--theme-bg-surface);
    box-sizing: border-box;
  }
  .flow-card.selected,
  .flow-card:hover,
  .flow-card:focus-within {
    border-color: var(--theme-action);
    border-left-color: var(--trace-kind-color);
    box-shadow: 0 0 0 2px var(--theme-border-icon-soft);
  }
  .flow-select {
    display: grid;
    grid-template-columns: 28px minmax(0, 1fr);
    gap: 2px 8px;
    align-items: center;
    text-align: left;
    width: 100%;
    padding: 8px 10px;
    color: var(--theme-fg);
    font-size: 11px;
    background: transparent;
    border: 0;
  }
  .flow-select .trace-node-icon {
    grid-row: span 2;
  }
  .flow-select .trace-node-icon + .trace-node-kind-label {
    grid-row: span 2;
    min-height: 35px;
    display: flex;
    align-items: center;
    font-size: 12px;
  }
  .flow-select strong {
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
    font-size: 12px;
  }
  .flow-select:has(+ button) strong {
    padding-right: 20px;
  }
  .flow-card .trace-node-toggle {
    position: absolute;
    right: 3px;
    top: 3px;
  }
  .flow-result {
    grid-column: 1/-1;
    display: flex;
    justify-content: space-between;
    color: var(--theme-fg-muted);
    font-size: 10px;
    margin-top: 3px;
  }
  .flow-fork {
    display: flex;
    position: relative;
  }
  .flow-branch {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
    padding: 22px 8px;
  }
  .flow-branch::before,
  .flow-branch::after {
    content: '';
    position: absolute;
    inset: 0 0 auto;
    height: 1px;
    background: var(--wire);
  }
  .flow-branch::after {
    top: auto;
    bottom: 0;
  }
  .flow-branch:first-child::before,
  .flow-branch:first-child::after {
    left: 50%;
  }
  .flow-branch:last-child::before,
  .flow-branch:last-child::after {
    right: 50%;
  }
  .flow-branch::before {
    z-index: 1;
  }
  .flow-branch > .flow-sequence {
    flex: 1;
  }
  .flow-branch > .flow-sequence::after {
    content: '';
    flex: 1 0 22px;
    width: 1px;
    background: var(--wire);
    margin: -24px 0 -22px;
  }
  .flow-sequence > * + *::before,
  .flow-branch > .flow-sequence > :first-child::before {
    content: '';
    position: absolute;
    left: 50%;
    bottom: 100%;
    width: 1px;
    height: 24px;
    background: var(--wire);
  }
  .flow-sequence > .flow-card + .flow-card::after,
  .flow-sequence > .flow-fork + .flow-card::after,
  .flow-branch > .flow-sequence > .flow-card:first-child::after {
    content: '';
    position: absolute;
    left: 50%;
    bottom: 100%;
    transform: translateX(-50%);
    border: 5px solid transparent;
    border-top: 7px solid var(--wire);
    border-bottom: 0;
  }
  .trace-detail-scroll {
    flex: 1;
    min-height: 0;
    padding: 0 0 16px;
  }
  .trace-nodes {
    position: relative;
    width: calc(100% * var(--flow-zoom));
    margin-inline: auto;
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
  .trace-node-kind-user_input {
    --trace-kind-color: var(--theme-trace-input);
  }
  .trace-node-kind-skill {
    --trace-kind-color: var(--theme-trace-skill);
  }
  .trace-node-kind-expert {
    --trace-kind-color: var(--theme-trace-expert);
  }
  .trace-node-kind-model {
    --trace-kind-color: var(--theme-trace-model);
  }
  .trace-node-kind-causal_chain {
    --trace-kind-color: var(--theme-trace-analysis);
  }
  .trace-node-kind-tool {
    --trace-kind-color: var(--theme-trace-tool);
  }
  .trace-node-kind-knowledge {
    --trace-kind-color: var(--theme-trace-knowledge);
  }
  .trace-node-kind-workflow {
    --trace-kind-color: var(--theme-trace-workflow-node);
  }
  .trace-node-kind-evidence {
    --trace-kind-color: var(--theme-trace-evidence);
  }
  .trace-node-kind-execution {
    --trace-kind-color: var(--theme-trace-execution);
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
  .trace-node-icon,
  .trace-node-kind-label {
    color: var(--trace-kind-color);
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
  .step-duration {
    font-size: 11px;
    color: var(--theme-fg-muted);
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
    position: absolute;
    grid-column: 4 / -1;
    grid-row: 1 / -1;
    inset: 0;
    z-index: 2;
    box-shadow: var(--theme-shadow);
    padding-bottom: 16px;
  }
  .trace-detail .trace-panel-heading {
    grid-template-columns: auto minmax(0, 1fr) auto auto;
  }
  .trace-detail-meta {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(110px, 1fr));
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
  @container (max-width: 950px) {
    .observability-title {
      flex: none;
    }
    .observability-heading-row {
      flex-direction: column;
      align-items: stretch;
    }
    .observability-toolbar {
      width: 100%;
    }
  }
  @media (max-width: 1100px) {
    .observability-summary,
    .observability-workspace {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .trace-list,
    .trace-flow {
      grid-row: 1 / -1;
    }
    .observability-workspace {
      grid-template-rows: repeat(2, minmax(0, 1fr));
      flex-basis: 420px;
      min-height: 420px;
    }
    .trace-detail {
      grid-column: 1 / -1;
      grid-row: -2 / -1;
    }
  }
  @container (max-width: 790px) {
    .observability-toolbar {
      flex-wrap: wrap;
    }
    .observability-toolbar > :global(.search-input-shell) {
      flex-basis: min(235px, calc(100% - 58px));
      min-width: 0;
    }
  }
  @media (max-width: 760px) {
    .observability-workspace {
      grid-template-columns: 1fr;
      grid-template-rows: repeat(3, minmax(0, 1fr));
      flex-basis: 720px;
      min-height: 720px;
    }
    .trace-list {
      grid-row: 1 / 2;
    }
    .trace-flow {
      grid-column: 1 / -1;
      grid-row: 2 / -1;
    }
  }
</style>
