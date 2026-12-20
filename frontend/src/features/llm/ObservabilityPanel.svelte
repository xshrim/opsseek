<script lang="ts">
  import { onMount } from 'svelte';
  import { Activity, AlertCircle, Clock3, RefreshCw, Search, X } from 'lucide-svelte';
  import EmptyState from '../../components/EmptyState.svelte';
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
  let kind = '';
  let status = '';
  let page = 1;
  let total = 0;
  let loading = false;
  let detailLoading = false;
  let error = '';
  let requestVersion = 0;
  let loadedScope = '';
  let searchTimer: ReturnType<typeof setTimeout> | null = null;
  let listStream: EventSource | null = null;
  let detailStream: EventSource | null = null;
  let realtimeConnected = false;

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

  function label(value: string | undefined, labels: Record<string, string>) {
    return (value && labels[value]) || value || '未知';
  }
  function formatTime(value?: string) {
    if (!value) return '未记录';
    return new Intl.DateTimeFormat('zh-CN', { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' }).format(new Date(value));
  }
  function formatDuration(step: ObservabilityStep) {
    if (step.duration_ms) return `${step.duration_ms} ms`;
    if (step.started_at && step.completed_at) return `${Math.max(0, new Date(step.completed_at).getTime() - new Date(step.started_at).getTime())} ms`;
    return '进行中';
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
    realtimeConnected = false;
  }
  function closeDetailStream() {
    detailStream?.close();
    detailStream = null;
  }
  function applyListSnapshot(result: ObservabilityExecutionPage) {
    const firstPageIDs = new Set(result.items.map((item) => item.id));
    const retained = records.filter((item) => !firstPageIDs.has(item.id));
    records = [...result.items, ...retained];
    total = result.total;
    if (selected) {
      const current = result.items.find((item) => item.id === selected?.id);
      if (current) selected = current;
    }
  }
  function openListStream() {
    closeListStream();
    if (!scopeId) return;
    const stream = new EventSource(
      api.observabilityExecutionsStream(scopeId, {
        q: query,
        kind,
        status,
        page: 1,
        pageSize: Math.min(Math.max(records.length, 30), 100)
      })
    );
    listStream = stream;
    stream.onopen = () => {
      if (listStream === stream) realtimeConnected = true;
    };
    stream.onerror = () => {
      if (listStream === stream) realtimeConnected = false;
    };
    stream.addEventListener('snapshot', (event) => {
      if (listStream !== stream) return;
      try {
        applyListSnapshot(JSON.parse((event as MessageEvent).data) as ObservabilityExecutionPage);
        error = '';
        realtimeConnected = true;
      } catch {
        error = '观测实时数据格式无效';
      }
    });
  }
  function applyDetailSnapshot(record: ObservabilityRecord, detail: ObservabilityDetail) {
    if (selected?.id !== record.id) return;
    selected = detail.record;
    steps = detail.steps;
    const selectedID = selectedStep?.id;
    selectedStep =
      steps.find((step) => step.id === selectedID) ?? steps[0] ?? null;
    error = '';
  }
  function openDetailStream(record: ObservabilityRecord) {
    closeDetailStream();
    const stream = new EventSource(
      api.observabilityExecutionStream(record.kind, record.id.replace(`${record.kind}:`, ''))
    );
    detailStream = stream;
    stream.addEventListener('snapshot', (event) => {
      if (detailStream !== stream) return;
      try {
        const detail = JSON.parse((event as MessageEvent).data) as ObservabilityDetail;
        applyDetailSnapshot(record, detail);
        if (terminalStatus(detail.record.status)) {
          stream.close();
          if (detailStream === stream) detailStream = null;
        }
      } catch {
        error = '执行实时数据格式无效';
      }
    });
  }
  function terminalStatus(value: string) {
    return value === 'succeeded' || value === 'failed' || value === 'cancelled';
  }
  async function load(reset = true) {
    const version = ++requestVersion;
    if (reset) page = 1;
    if (reset) closeListStream();
    loading = true;
    error = '';
    try {
      const result = await api.observabilityExecutions(scopeId, { q: query, kind, status, page });
      if (version !== requestVersion) return;
      records = reset ? result.items : [...records, ...result.items];
      total = result.total;
      if (reset) {
        selected = records[0] ?? null;
        if (selected) await loadDetail(selected);
        else {
          steps = [];
          selectedStep = null;
        }
        if (version !== requestVersion) return;
        openListStream();
      } else {
        openListStream();
      }
    } catch (cause) {
      if (version === requestVersion) error = cause instanceof Error ? cause.message : '观测记录加载失败';
    } finally {
      if (version === requestVersion) loading = false;
    }
  }
  async function loadDetail(record: ObservabilityRecord) {
    selected = record;
    selectedStep = null;
    closeDetailStream();
    detailLoading = true;
    try {
      const detail = await api.observabilityExecution(record.kind, record.id.replace(`${record.kind}:`, ''));
      if (selected?.id === record.id) {
        steps = detail.steps;
        selectedStep = steps[0] ?? null;
        openDetailStream(detail.record);
      }
    } catch (cause) {
      error = cause instanceof Error ? cause.message : '执行详情加载失败';
      steps = [];
    } finally {
      detailLoading = false;
    }
  }
  function clearFilters() {
    query = '';
    kind = '';
    status = '';
    void load();
  }
  $: if (scopeId && scopeId !== loadedScope) {
    loadedScope = scopeId;
    void load();
  }
  onMount(() => {
    return () => {
      if (searchTimer) clearTimeout(searchTimer);
      closeListStream();
      closeDetailStream();
    };
  });
</script>

<section class="observability-section">
  <div class="section-heading">
    <div>
      <h2>观测 <small class="heading-code">OBSERVABILITY</small></h2>
      <p>查看当前范围内诊断、巡检和工作流的模型调用、工具调用与检索步骤。</p>
    </div>
    <div class="observability-actions">
      <span class="live-state" class:connecting={!realtimeConnected}><span class="live-dot"></span>{realtimeConnected ? '实时同步' : '实时连接中'}</span>
      <button class="icon-action" type="button" aria-label="刷新观测记录" data-tooltip="刷新" on:click={() => void load()} disabled={loading}>
        <RefreshCw size={15} class={loading ? 'spin' : ''} />
      </button>
    </div>
  </div>

  <div class="observability-toolbar">
    <label class="observability-search"><Search size={15} /><input bind:value={query} on:input={scheduleLoad} placeholder="搜索标题、编号或状态" aria-label="搜索观测记录" /></label>
    <div class="trace-filter-group" aria-label="执行类型">
      <button class:active={!kind} type="button" on:click={() => { kind = ''; void load(); }}>全部</button>
      {#each Object.entries(kindLabels) as [value, text]}<button class:active={kind === value} type="button" on:click={() => { kind = value; void load(); }}>{text}</button>{/each}
    </div>
    <select bind:value={status} on:change={() => void load()} aria-label="状态筛选">
      <option value="">全部状态</option>
      {#each Object.entries(statusLabels) as [value, text]}<option value={value}>{text}</option>{/each}
    </select>
    {#if query || kind || status}<button class="clear-filter" type="button" on:click={clearFilters}><X size={13} />清除筛选</button>{/if}
  </div>

  {#if error}<div class="observability-error" role="alert"><AlertCircle size={15} />{error}</div>{/if}
  <div class="observability-workspace">
    <aside class="trace-list panel">
      <div class="trace-list-heading"><strong>执行记录</strong><span>{total} 条</span></div>
      <div class="trace-list-scroll">
        {#each records as record (record.id)}
          <button class="trace-record" class:selected={selected?.id === record.id} type="button" on:click={() => void loadDetail(record)}>
            <span class={`trace-kind ${kindClass(record.kind)}`}>{label(record.kind, kindLabels)}</span>
            <strong>{record.title || '未命名执行'}</strong>
            <span class="trace-record-meta"><span>{label(record.status, statusLabels)}</span><time>{formatTime(record.created_at)}</time></span>
          </button>
        {:else}
          <EmptyState>{loading ? '正在加载观测记录…' : '当前范围暂无执行记录。'}</EmptyState>
        {/each}
      </div>
      {#if records.length < total}<button class="trace-load-more" type="button" on:click={() => { page += 1; void load(false); }} disabled={loading}>{loading ? '加载中…' : '加载更多'}</button>{/if}
    </aside>

    <section class="trace-flow panel" aria-label="执行流程">
      {#if selected}
        <div class="trace-flow-heading"><div><span class={`trace-kind ${kindClass(selected.kind)}`}>{label(selected.kind, kindLabels)}</span><h3>{selected.title || '未命名执行'}</h3></div><span class={`trace-status status-${selected.status}`}>{label(selected.status, statusLabels)}</span></div>
        <div class="trace-flow-meta"><span><Clock3 size={13} />{formatTime(selected.created_at)}</span><span>{steps.length} 个步骤</span></div>
        <div class="trace-flow-scroll">
          {#if detailLoading}<div class="trace-loading"><Activity size={18} class="spin" />正在读取执行步骤…</div>
          {:else if steps.length === 0}<EmptyState>该执行尚未记录可展示的步骤。</EmptyState>
          {:else}<div class="trace-nodes">{#each steps as step, index (step.id)}<button class="trace-node" class:selected={selectedStep?.id === step.id} type="button" on:click={() => (selectedStep = step)}><span class="trace-node-index">{index + 1}</span><span class="trace-node-copy"><strong>{step.name}</strong><small>{step.kind} · {formatDuration(step)}</small></span><span class={`node-state status-${step.status}`}>{label(step.status, statusLabels)}</span></button>{/each}</div>{/if}
        </div>
      {:else}<EmptyState>从左侧选择一条执行记录。</EmptyState>{/if}
    </section>

    <aside class="trace-detail panel">
      {#if selectedStep}
        <div class="trace-detail-heading"><div><span class="eyebrow">STEP DETAIL</span><h3>{selectedStep.name}</h3></div><span class={`trace-status status-${selectedStep.status}`}>{label(selectedStep.status, statusLabels)}</span></div>
        <dl class="trace-detail-meta"><div><dt>类型</dt><dd>{selectedStep.kind}</dd></div><div><dt>耗时</dt><dd>{formatDuration(selectedStep)}</dd></div><div><dt>开始</dt><dd>{formatTime(selectedStep.started_at)}</dd></div></dl>
        {#if selectedStep.error}<div class="trace-detail-error"><AlertCircle size={14} />{selectedStep.error}</div>{/if}
        <section class="trace-payload"><h4>输入</h4><pre>{pretty(selectedStep.input)}</pre></section>
        <section class="trace-payload"><h4>输出</h4><pre>{pretty(selectedStep.output)}</pre></section>
        <details class="trace-payload"><summary>元数据</summary><pre>{pretty(selectedStep.metadata)}</pre></details>
      {:else}<EmptyState>选择流程步骤查看输入、输出和元数据。</EmptyState>{/if}
    </aside>
  </div>
</section>

<style>
  .observability-section { margin-top: 28px; padding-top: 24px; border-top: 1px solid var(--theme-border); }
  .observability-actions { display: flex; align-items: center; gap: 10px; }
  .live-state { display: inline-flex; align-items: center; gap: 5px; color: var(--theme-success); font-size: 11px; white-space: nowrap; }
  .live-state.connecting { color: var(--theme-fg-muted); }
  .live-dot { width: 6px; height: 6px; border-radius: 50%; background: currentColor; box-shadow: 0 0 0 3px var(--theme-bg-success-soft); }
  .observability-toolbar { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin: 16px 0 12px; }
  .observability-search { display: flex; align-items: center; gap: 8px; min-width: 260px; flex: 1; max-width: 420px; color: var(--theme-fg-muted); }
  .observability-search input { width: 100%; }
  .trace-filter-group { display: inline-flex; border: 1px solid var(--theme-border); border-radius: 7px; overflow: hidden; }
  .trace-filter-group button { border: 0; border-right: 1px solid var(--theme-border); background: var(--theme-bg-surface); color: var(--theme-fg-muted); padding: 7px 11px; font-size: 12px; }
  .trace-filter-group button:last-child { border-right: 0; }
  .trace-filter-group button.active { background: var(--theme-bg-raised); color: var(--theme-fg); font-weight: 600; }
  .observability-toolbar select { min-height: 32px; }
  .clear-filter { display: inline-flex; align-items: center; gap: 4px; border: 0; background: transparent; color: var(--theme-fg-muted); font-size: 12px; }
  .observability-error, .trace-detail-error { display: flex; align-items: center; gap: 7px; color: var(--theme-danger); background: var(--theme-bg-danger-soft); border: 1px solid var(--theme-danger); padding: 8px 10px; border-radius: 6px; font-size: 12px; }
  .observability-workspace { display: grid; grid-template-columns: minmax(220px, 0.8fr) minmax(360px, 1.35fr) minmax(280px, 1fr); gap: 12px; min-height: 560px; }
  .trace-list, .trace-flow, .trace-detail { min-width: 0; display: flex; flex-direction: column; overflow: hidden; }
  .trace-list-heading, .trace-flow-heading, .trace-detail-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; padding: 14px 15px; border-bottom: 1px solid var(--theme-border); }
  .trace-list-heading span, .trace-flow-meta, .trace-record-meta, .trace-node small, .trace-detail-meta { color: var(--theme-fg-muted); font-size: 11px; }
  .trace-list-scroll, .trace-flow-scroll, .trace-detail { overflow: auto; }
  .trace-list-scroll { flex: 1; }
  .trace-record { width: 100%; display: block; text-align: left; border: 0; border-bottom: 1px solid var(--theme-border); background: transparent; padding: 12px 14px; color: var(--theme-fg); }
  .trace-record:hover, .trace-record.selected { background: var(--theme-bg-raised); }
  .trace-record strong { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin: 6px 0; font-size: 13px; }
  .trace-record-meta { display: flex; justify-content: space-between; gap: 8px; }
  .trace-kind, .trace-status { display: inline-flex; width: fit-content; align-items: center; border-radius: 4px; padding: 2px 6px; font-size: 10px; font-weight: 600; }
  .trace-kind-diagnosis { color: var(--theme-action); background: var(--theme-bg-info-soft); } .trace-kind-inspection { color: var(--theme-success); background: var(--theme-bg-success-soft); } .trace-kind-workflow { color: var(--theme-fg); background: var(--theme-bg-warning-soft); }
  .trace-status { background: var(--theme-bg-raised); color: var(--theme-fg-muted); } .status-succeeded { color: var(--theme-success); } .status-failed { color: var(--theme-danger); } .status-running, .status-queued, .status-planning { color: var(--theme-action); }
  .trace-load-more { margin: 10px 12px; border: 0; border-bottom: 1px solid currentColor; background: transparent; color: var(--theme-fg-muted); align-self: center; font-size: 12px; }
  .trace-flow-heading h3, .trace-detail-heading h3 { margin: 6px 0 0; font-size: 15px; }
  .trace-flow-meta { display: flex; align-items: center; gap: 14px; padding: 9px 15px; border-bottom: 1px solid var(--theme-border); } .trace-flow-meta span { display: inline-flex; align-items: center; gap: 5px; }
  .trace-flow-scroll { flex: 1; padding: 20px 26px; }
  .trace-nodes { position: relative; display: flex; flex-direction: column; gap: 10px; } .trace-nodes::before { content: ''; position: absolute; left: 17px; top: 19px; bottom: 19px; width: 1px; background: var(--theme-border); }
  .trace-node { position: relative; z-index: 1; width: 100%; display: grid; grid-template-columns: 34px 1fr auto; align-items: center; gap: 10px; border: 1px solid var(--theme-border); background: var(--theme-bg-surface); color: var(--theme-fg); border-radius: 7px; padding: 10px 12px 10px 8px; text-align: left; }
  .trace-node:hover, .trace-node.selected { border-color: var(--theme-action); box-shadow: 0 0 0 2px var(--theme-border-icon-soft); }
  .trace-node-index { width: 20px; height: 20px; border-radius: 50%; display: grid; place-items: center; background: var(--theme-bg-raised); border: 1px solid var(--theme-border); font-size: 10px; font-weight: 700; }
  .trace-node-copy { min-width: 0; } .trace-node-copy strong { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; } .trace-node-copy small { display: block; margin-top: 3px; }
  .node-state { font-size: 10px; }
  .trace-loading { min-height: 180px; display: grid; place-items: center; align-content: center; gap: 8px; color: var(--theme-fg-muted); font-size: 12px; }
  .trace-detail { padding-bottom: 16px; } .trace-detail-heading { flex-shrink: 0; } .trace-detail-meta { display: grid; grid-template-columns: repeat(3, 1fr); gap: 8px; margin: 0; padding: 14px 15px; } .trace-detail-meta div { min-width: 0; } .trace-detail-meta dt { margin-bottom: 4px; } .trace-detail-meta dd { margin: 0; color: var(--theme-fg); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .trace-detail-error { margin: 0 15px 12px; } .trace-payload { margin: 0 15px 14px; } .trace-payload h4, .trace-payload summary { margin: 0 0 7px; font-size: 12px; font-weight: 600; } .trace-payload pre { max-height: 180px; overflow: auto; margin: 0; padding: 10px; border: 1px solid var(--theme-border); border-radius: 5px; background: var(--theme-bg-raised); white-space: pre-wrap; word-break: break-word; font: 11px/1.55 ui-monospace, SFMono-Regular, Menlo, monospace; }
  .spin { animation: observability-spin .9s linear infinite; } @keyframes observability-spin { to { transform: rotate(360deg); } }
  @media (max-width: 1100px) { .observability-workspace { grid-template-columns: minmax(200px, 0.8fr) minmax(300px, 1.2fr); } .trace-detail { grid-column: 1 / -1; min-height: 300px; } }
  @media (max-width: 760px) { .observability-workspace { grid-template-columns: 1fr; min-height: 0; } .trace-list, .trace-flow, .trace-detail { min-height: 280px; } .observability-search { max-width: none; } }
</style>
