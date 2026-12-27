import { get } from 'svelte/store';
import { it, expect, vi, afterEach } from 'vitest';
import { api } from '../../lib/api';
import {
  createObservationController,
  formatDuration
} from './observationController';
import {
  diagramBlocks,
  groupSavedEvidence,
  flattenObservabilitySteps
} from './observabilityPresentation';

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('groups multiple saved records only after their parent arrives', () => {
  const parent = { id: 'lookup', kind: 'knowledge', name: 'search' };
  const evidence = ['a', 'b'].map((id) => ({
    id,
    parent_id: parent.id,
    kind: 'evidence',
    name: id,
    status: 'succeeded'
  }));
  expect(groupSavedEvidence(evidence).steps).toEqual(evidence);
  const grouped = groupSavedEvidence([...evidence, parent]);
  expect(grouped.steps).toEqual([parent]);
  expect(grouped.savedEvidence.get(parent.id)).toEqual(evidence);
});

it('distinguishes zero duration from unrecorded and active events', () => {
  const step = {
    id: '1',
    name: 'tool.completed',
    kind: 'tool',
    status: 'succeeded'
  };
  expect(formatDuration({ ...step, duration_ms: 0 })).toBe('0 毫秒');
  expect(
    formatDuration({ ...step, duration_ms: 0, metadata: { duration_us: 325 } })
  ).toBe('325 微秒');
  expect(formatDuration({ ...step, duration_ms: 16 })).toBe('16 毫秒');
  expect(formatDuration({ ...step, duration_ms: 1456 })).toBe('1.46 秒');
  expect(formatDuration({ ...step, duration_ms: 59999 })).toBe('1 分');
  expect(formatDuration({ ...step, duration_ms: 74123 })).toBe('1 分 14 秒');
  expect(formatDuration({ ...step, duration_ms: 3723000 })).toBe(
    '1 小时 2 分 3 秒'
  );
  expect(formatDuration(step)).toBe('未记录');
  expect(
    formatDuration({ ...step, status: 'running', name: 'model.started' })
  ).toBe('进行中');
});

it('keeps evidence inside a single pair of parallel markers', () => {
  const steps = [
    { id: 'm', kind: 'model', name: 'm' },
    { id: 'a', parent_id: 'm', kind: 'tool', name: 'a', parallel: true },
    { id: 'b', parent_id: 'm', kind: 'knowledge', name: 'b', parallel: true },
    { id: 'c', parent_id: 'a', kind: 'evidence', name: 'c' },
    { id: 'd', parent_id: 'b', kind: 'evidence', name: 'd' }
  ];
  const ids = (collapsed: string[]) =>
    flattenObservabilitySteps(steps, new Set(collapsed)).map(
      (item) => item.marker ?? item.step?.id
    );
  expect(ids([])).toEqual(['m', 'start', 'a', 'c', 'b', 'd', 'end']);
  expect(ids(['a'])).toEqual(['m', 'start', 'a', 'b', 'd', 'end']);
  expect(ids(['m'])).toEqual(['m']);
  expect(diagramBlocks(flattenObservabilitySteps(steps))).toMatchObject([
    { step: { id: 'm' } },
    {
      branches: [
        [{ step: { id: 'a' } }, { step: { id: 'c' } }],
        [{ step: { id: 'b' } }, { step: { id: 'd' } }]
      ]
    }
  ]);
});

it('keeps serial steps between separate parallel groups', () => {
  const rows = flattenObservabilitySteps([
    { id: 'm', kind: 'model', name: 'model' },
    ...['a', 'b', 'serial', 'c', 'd'].map((id) => ({
      id,
      parent_id: 'm',
      kind: 'tool',
      name: id,
      parallel: id !== 'serial'
    }))
  ]);
  expect(
    diagramBlocks(rows).map((item) =>
      'branches' in item ? item.branches.length : item.step.id
    )
  ).toEqual(['m', 2, 'serial', 2]);
});

it('keeps cyclic parent data renderable', () => {
  const steps = [
    { id: 'a', parent_id: 'b', kind: 'tool', name: 'a' },
    { id: 'b', parent_id: 'a', kind: 'tool', name: 'b' }
  ];
  expect(flattenObservabilitySteps(steps).map((item) => item.step?.id)).toEqual(
    ['a', 'b']
  );
});

it('keeps the current stream live when continuation fails', async () => {
  const stream = new EventTarget();
  vi.stubGlobal(
    'EventSource',
    class {
      constructor() {
        return stream;
      }
    }
  );
  const page = {
    items: [],
    total: 2,
    next: 'cursor-1',
    has_more: true,
    summary: {
      total: 2,
      kind_counts: { diagnosis: 2, inspection: 0, workflow: 0 },
      active: 1,
      failed: 0,
      succeeded: 1,
      average_duration_ms: 0
    }
  };
  const list = vi
    .spyOn(api, 'observabilityExecutions')
    .mockResolvedValueOnce(page)
    .mockRejectedValueOnce(new Error('retry'));
  vi.spyOn(api, 'observabilityExecutionsStream').mockReturnValue('list');
  const c = createObservationController();
  c.load('s', {});
  await vi.waitFor(() => expect(get(c).next).toBe('cursor-1'));
  c.more();
  await vi.waitFor(() => expect(get(c).error).toBe('retry'));
  expect(list.mock.lastCall?.[1]?.cursor).toBe('cursor-1');
  stream.dispatchEvent(
    new MessageEvent('delta', {
      data: JSON.stringify({ ...page, order: [], next: 'cursor-2' })
    })
  );
  expect(get(c).next).toBe('cursor-2');
  expect(get(c).loading).toBe(false);
  c.destroy();
});

it('resumes detail on follow-up and replaces steps on reconnect', async () => {
  const streams: EventTarget[] = [];
  class Source extends EventTarget {
    constructor() {
      super();
      streams.push(this);
    }
    close() {}
  }
  vi.stubGlobal('EventSource', Source);
  const record = {
    id: 'diagnosis:a',
    scope_id: 's',
    kind: 'diagnosis',
    title: 'a',
    created_at: '2026-01-01',
    status: 'succeeded'
  };
  const page = {
    items: [record],
    total: 1,
    next: null,
    has_more: false,
    summary: {
      total: 1,
      kind_counts: { diagnosis: 1, inspection: 0, workflow: 0 },
      active: 0,
      succeeded: 1,
      failed: 0,
      average_duration_ms: 1
    }
  };
  vi.spyOn(api, 'observabilityExecutions').mockResolvedValue(page);
  vi.spyOn(api, 'observabilityExecution').mockResolvedValue({
    record,
    steps: []
  });
  vi.spyOn(api, 'observabilityExecutionsStream').mockReturnValue('list');
  vi.spyOn(api, 'observabilityExecutionStream').mockReturnValue('detail');
  const c = createObservationController();
  c.load('s', {});
  await vi.waitFor(() => expect(get(c).selected?.status).toBe('succeeded'));
  const updated = { ...record, status: 'collecting' };
  const send = (i: number, name: string, value: unknown) =>
    streams[i].dispatchEvent(
      new MessageEvent(name, { data: JSON.stringify(value) })
    );
  send(0, 'delta', { ...page, items: [updated], order: [updated.id] });
  expect(streams.length).toBe(2);
  const steps = [{ id: 'a', name: 'model.started', kind: 'model' }];
  send(1, 'snapshot', { record: updated, steps });
  vi.mocked(api.observabilityExecutions).mockResolvedValue({
    ...page,
    items: [updated]
  });
  c.load('s', {});
  await vi.waitFor(() => expect(streams).toHaveLength(3));
  send(1, 'delta', { record: updated, steps: [{ ...steps[0], id: 'b' }] });
  expect(get(c).steps.map((s) => s.id)).toEqual(['a', 'b']);
  send(1, 'snapshot', { record: updated, steps });
  expect(get(c).steps).toEqual(steps);
  send(2, 'delta', { ...page, items: [], order: [] });
  expect(get(c).selected).toBeNull();
  c.destroy();
});
