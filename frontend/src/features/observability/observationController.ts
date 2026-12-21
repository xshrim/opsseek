import { writable } from 'svelte/store';
import {
  api,
  type ExecutionFilters,
  type ObservabilityRecord,
  type ObservabilityDetail,
  type ObservabilityExecutionPage,
  type ObservabilityStep
} from '../../lib/api';

function emptyState() {
  return {
    records: [] as ObservabilityRecord[],
    selected: null as ObservabilityRecord | null,
    steps: [] as ObservabilityStep[],
    summary: {
      total: 0,
      succeeded: 0,
      failed: 0,
      active: 0,
      average_duration_ms: 0
    },
    next: null as string | null,
    full: false,
    loading: false,
    detailLoading: false,
    error: '',
    detailError: ''
  };
}

function terminal(status: string) {
  return ['succeeded', 'failed', 'cancelled'].includes(status);
}

function mergeSteps(
  current: ObservabilityStep[],
  incoming: ObservabilityStep[],
  replace: boolean
) {
  if (replace) return incoming;
  const steps = new Map(current.map((step) => [step.id, step]));
  for (const step of incoming) steps.set(step.id, step);
  return [...steps.values()].sort((left, right) => {
    const leftTime = left.started_at ? Date.parse(left.started_at) : 0;
    const rightTime = right.started_at ? Date.parse(right.started_at) : 0;
    return leftTime - rightTime || (left.sequence ?? 0) - (right.sequence ?? 0);
  });
}

export function formatDuration(step: ObservabilityStep) {
  if (step.duration_ms != null) return step.duration_ms + ' ms';
  if (step.started_at && step.completed_at)
    return (
      Math.max(0, Date.parse(step.completed_at) - Date.parse(step.started_at)) +
      ' ms'
    );
  return step.status === 'running' && !step.name.endsWith('.completed')
    ? '进行中'
    : '未记录';
}

function subscribe<T>(
  url: string,
  signal: AbortSignal,
  apply: (value: T, delta: boolean) => void,
  fail: (message: string) => void
) {
  const source = new EventSource(url);
  signal.addEventListener('abort', () => source.close(), { once: true });
  for (const name of ['snapshot', 'delta']) {
    source.addEventListener(name, (event) => {
      if (signal.aborted || !(event instanceof MessageEvent)) return;
      try {
        apply(JSON.parse(event.data), name === 'delta');
      } catch {
        fail('观测数据格式无效，请刷新');
      }
    });
  }
  source.onerror = () => {
    if (!signal.aborted)
      fail(
        source.readyState === EventSource.CLOSED
          ? '订阅已关闭，请刷新'
          : '连接中断，正在重连…'
      );
  };
}

export function createObservationController() {
  let state = emptyState();
  const store = writable(state);
  function publish() {
    store.set({ ...state });
  }
  let list: AbortController | undefined;
  let pending: AbortController | undefined;
  let detail: AbortController | undefined;
  let scope = '';
  let start: string | undefined;
  let filters: ExecutionFilters = {};
  function destroy() {
    pending?.abort();
    list?.abort();
    detail?.abort();
  }

  function select(record: ObservabilityRecord | null) {
    detail?.abort();
    const sameRecord = state.selected?.id === record?.id;
    state.selected = record;
    if (!sameRecord) state.steps = [];
    state.detailError = '';
    state.detailLoading = !!record;
    publish();
    if (!record) return;
    const controller = new AbortController();
    detail = controller;
    const { signal } = controller;
    const id = record.id.slice(record.kind.length + 1);
    function fail(message: string) {
      state.detailLoading = false;
      state.detailError = message;
      publish();
    }
    function apply(value: ObservabilityDetail, delta: boolean) {
      if (signal.aborted || value.record.id !== record?.id) return;
      state.steps = mergeSteps(state.steps, value.steps, !delta);
      state.selected = value.record;
      state.detailLoading = false;
      state.detailError = '';
      if (terminal(value.record.status)) controller.abort();
      publish();
    }
    if (!terminal(record.status)) {
      subscribe<ObservabilityDetail>(
        api.observabilityExecutionStream(record.kind, id),
        signal,
        apply,
        fail
      );
    } else {
      void api
        .observabilityExecution(record.kind, id, signal)
        .then((value) => {
          if (signal.aborted) return;
          if (!terminal(value.record.status)) select(value.record);
          else apply(value, false);
        })
        .catch((cause) => {
          if (!signal.aborted)
            fail(cause instanceof Error ? cause.message : '执行详情加载失败');
        });
    }
  }

  function reconcile() {
    const current = state.selected;
    const row = state.records.find((item) => item.id === current?.id);
    if (!row) {
      if (current || state.records.length) select(state.records[0] ?? null);
    } else if (
      current &&
      (terminal(current.status) !== terminal(row.status) ||
        current.execution_id !== row.execution_id)
    ) {
      select(row);
    } else state.selected = row;
  }

  type LivePage = ObservabilityExecutionPage & { order?: string[] };
  function applyPage(page: LivePage, append: boolean) {
    const rows = new Map(state.records.map((row) => [row.id, row]));
    for (const item of page.items) rows.set(item.id, item);
    state.records = page.order
      ? page.order.map((id) => {
          const row = rows.get(id);
          if (!row) throw Error('missing execution');
          return row;
        })
      : append
        ? [...rows.values()]
        : page.items;
    state.summary = page.summary;
    state.next = page.next;
    state.full = state.records.length >= 200;
    state.error = '';
    reconcile();
    publish();
  }

  async function read(append: boolean) {
    const request = new AbortController();
    pending = request;
    const { signal } = request;
    const cursor = append ? (state.next ?? undefined) : undefined;
    const shift = append && state.full;
    state.loading = true;
    state.error = '';
    publish();
    function fail(message: string) {
      state.error = message;
      publish();
    }
    try {
      const page = await api.observabilityExecutions(
        scope,
        append ? { ...filters, cursor } : filters,
        signal
      );
      if (signal.aborted) return;
      if (append && !page.items.length) {
        state.next = null;
        state.summary = page.summary;
        return;
      }
      list?.abort();
      list = request;
      if (shift) start = cursor;
      applyPage(page, append && !shift);
      const options = append
        ? { ...filters, cursor: start, through: page.boundary }
        : filters;
      subscribe<LivePage>(
        api.observabilityExecutionsStream(scope, options),
        signal,
        (value, delta) => {
          if (delta && !Array.isArray(value.order))
            throw Error('missing order');
          applyPage(value, false);
        },
        fail
      );
    } catch (cause) {
      if (!signal.aborted)
        fail(cause instanceof Error ? cause.message : '观测记录加载失败');
    } finally {
      if (!signal.aborted) {
        pending = undefined;
        state.loading = false;
        publish();
      }
    }
  }
  function load(scopeID: string, options: ExecutionFilters) {
    pending?.abort();
    list?.abort();
    const scopeChanged = scope !== scopeID;
    if (scopeChanged) detail?.abort();
    start = undefined;
    scope = scopeID;
    filters = options;
    if (scopeChanged) state = emptyState();
    else {
      state.loading = false;
      state.error = '';
    }
    if (scope) void read(false);
    else publish();
  }
  function more() {
    if (state.next && !state.loading) void read(true);
  }
  return { subscribe: store.subscribe, load, more, select, destroy };
}
