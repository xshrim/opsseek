import { mount, tick, unmount } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { api, type InspectionRun } from '../../lib/api';
import {
  mergeDebugSteps,
  mergeRuns,
  readActiveRuns,
  readEvidenceDirectory
} from './inspectionHistory';
import InspectionPage from './InspectionPage.svelte';

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('keeps the current draft until a new turn or completion', () => {
  const a = { type: 'report', text: 'one' },
    start = { type: 'model.started', text: 'model' },
    b = { ...a, text: 'two' };
  expect(mergeDebugSteps([a], { status: 'running', steps: [] })).toEqual([a]);
  expect(mergeDebugSteps([a], { status: 'running', steps: [start] })).toEqual([
    start
  ]);
  expect(mergeDebugSteps([a], { status: 'running', steps: [b] })).toEqual([b]);
  expect(mergeDebugSteps([a], { status: 'succeeded', steps: [] })).toEqual([]);
});

it('pairs parallel calls by ID in request order and keeps incomplete calls distinct', () => {
  const start = {
    sequence: 1,
    type: 'tool.requested',
    call_id: 'a',
    text: 'orders',
    tool: 'db',
    input: 'one'
  };
  const steps = mergeDebugSteps(
    [
      start,
      { ...start, sequence: 2, call_id: 'b', text: 'payments' },
      { type: 'model.started', text: 'model', iteration: 3, sequence: 3 }
    ],
    {
      status: 'running',
      steps: [
        {
          type: 'tool.failed',
          call_id: 'b',
          tool: 'db',
          sequence: 4,
          text: '',
          output: 'timeout',
          duration_ms: 0
        }
      ]
    }
  );
  expect(steps).toHaveLength(3);
  expect(steps[0]).toEqual(start);
  expect(steps[1]).toMatchObject({
    sequence: 2,
    type: 'tool.failed',
    text: 'payments',
    output: 'timeout',
    duration_ms: 0
  });
  const done = mergeDebugSteps(steps, {
    status: 'succeeded',
    steps: [
      {
        type: 'tool.completed',
        call_id: 'a',
        sequence: 5,
        text: '',
        duration_ms: 12,
        output: 'ok'
      }
    ]
  });
  expect(done[0]).toMatchObject({
    sequence: 1,
    text: 'orders',
    input: 'one',
    duration_ms: 12,
    output: 'ok'
  });
  expect(done[2].type).toBe('model.interrupted');
});
function run(id: string, status = 'running'): InspectionRun {
  return {
    id,
    status,
    scope_id: 'scope',
    task_id: 'task',
    window_start: '2026-01-01',
    trigger: 'manual',
    result_level: 'info'
  };
}

it('tracks older active runs outside the recent page and ignores late nonterminal updates', async () => {
  const current = Array.from({ length: 51 }, (_, i) => run(String(i)));
  current.push(run('done', 'succeeded'));
  const fetch = vi
    .spyOn(api, 'inspectionRuns')
    .mockImplementation(async (_, options) => ({
      items: (options?.runIds ?? [])
        .filter((id) => id !== '0')
        .map((id) => run(id, 'succeeded')),
      next: null,
      total: null,
      has_more: false
    }));
  const { updates, removed } = await readActiveRuns(
    'scope',
    current,
    new AbortController().signal
  );
  expect(fetch.mock.calls.map((call) => call[1]?.runIds?.length)).toEqual([
    50, 1
  ]);
  expect(removed).toEqual(['0']);
  const merged = mergeRuns(current, updates, removed);
  expect(merged).toHaveLength(51);
  expect(
    mergeRuns(merged, [run('50')]).every((item) => item.status === 'succeeded')
  ).toBe(true);
});

it('stops paging evidence when the scope changes', async () => {
  const controller = new AbortController();
  const page = vi
    .spyOn(api, 'executionEvidencePage')
    .mockImplementation(async () => {
      controller.abort();
      return { items: [], next: 'next', has_more: true, total: null };
    });
  await expect(
    readEvidenceDirectory(
      { ...run('1'), execution_ids: ['a', 'b'] },
      controller.signal
    )
  ).rejects.toMatchObject({ name: 'AbortError' });
  expect(page).toHaveBeenCalledTimes(1);
});

it('defers evidence and Markdown until a report is opened and reuses its directory', async () => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
    }
  );
  const target = document.createElement('div');
  document.body.append(target);
  const calls: string[] = [];
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = new URL(String(input), document.baseURI);
    const endpoint = url.pathname.split('/').pop();
    if (endpoint === 'evidence') calls.push(url.pathname);
    const items =
      endpoint === 'inspection-tasks'
        ? [
            {
              id: 'task',
              name: 'Demo',
              labels: { env: 'prod' },
              scope_id: 'scope',
              status: 'active',
              target_scope_ids: [],
              target_resource_ids: [],
              target_application_ids: []
            }
          ]
        : endpoint === 'inspection-runs'
          ? [
              {
                ...run('1', 'succeeded'),
                trigger: 'schedule',
                executor_name: '任务编辑者',
                execution_ids: ['a'],
                content: '**report**'
              },
              {
                ...run('2', 'succeeded'),
                executor_name: '手动操作人',
                execution_ids: ['b'],
                content: 'second'
              }
            ]
          : [];
    return Response.json({
      items,
      total: items.length,
      has_more: false,
      next: null
    });
  });
  const onError = vi.fn();
  const page = mount(InspectionPage, {
    target,
    props: {
      scopeId: 'scope',
      scopeName: (id: string) => id,
      onNotice: vi.fn(),
      onError
    }
  });
  try {
    await vi.waitFor(() =>
      expect(target.querySelector('[aria-label="展开 Demo"]')).toBeTruthy()
    );
    const headers = Array.from(
      target.querySelectorAll('.inspection-task-panel thead th')
    ).slice(-7);
    expect(headers.map((item) => item.textContent?.trim())).toEqual([
      '任务名称',
      '定时计划',
      '巡检目标',
      '任务标签',
      '最近执行',
      '任务状态',
      '操作'
    ]);
    const cells = Array.from(
      target.querySelectorAll('.inspection-task-panel tbody tr:first-child td')
    );
    expect(cells.at(-4)?.querySelector('.tag-list')?.textContent?.trim()).toBe(
      'env=prod'
    );
    for (const row of [headers, cells]) {
      expect(row.at(-2)?.getAttribute('style')).toContain('text-align: center');
      expect(row.at(-1)?.getAttribute('style')).toContain('text-align: center');
    }
    target
      .querySelector<HTMLButtonElement>('[aria-label="展开 Demo"]')
      ?.click();
    await vi.waitFor(() => expect(target.textContent).toContain('已加载 2 条'));
    expect(target.textContent).toContain('任务描述');
    expect(target.textContent).toContain('所属级别');
    expect(target.textContent).toContain('执行预算');
    expect(target.textContent!.indexOf('任务描述')).toBeLessThan(
      target.textContent!.indexOf('执行历史')
    );
    expect(target.textContent).toContain('自动巡检 · 执行人 任务编辑者');
    expect(target.textContent).toContain('手动触发 · 执行人 手动操作人');
    expect(calls).toEqual([]);
    expect(target.querySelector('.inspection-report')).toBeNull();
    const summaries = [
      ...target.querySelectorAll<HTMLElement>(
        '.history-run:first-of-type summary'
      )
    ];
    summaries.find((el) => el.textContent === '巡检报告')?.click();
    await vi.waitFor(() =>
      expect(
        target.querySelector('.inspection-report strong')?.textContent
      ).toBe('report')
    );
    expect(calls).toHaveLength(0);
    summaries.find((el) => el.textContent === '执行证据')?.click();
    await tick();
    await vi.waitFor(() =>
      expect(target.textContent).toContain('没有可读取的证据')
    );
    expect(calls).toHaveLength(1);
    expect(onError).not.toHaveBeenCalled();
  } finally {
    await unmount(page);
    target.remove();
  }
});

it('keeps opened details when an older summary poll returns and refreshes only requested details', async () => {
  const detail = { ...run('opened'), content: 'partial' };
  const summary = { ...run('other'), summary: true };
  const merged = mergeRuns(
    [detail, summary],
    [{ ...run('opened'), summary: true }]
  );
  expect(merged[0]).toEqual(detail);
  const fetch = vi
    .spyOn(api, 'inspectionRuns')
    .mockImplementation(async (_, opts) => ({
      items: (opts?.runIds ?? []).map((id) => ({
        ...run(id, 'succeeded'),
        ...(opts?.summary ? { summary: true } : { content: 'report' })
      })),
      next: null,
      total: null,
      has_more: false
    }));
  const { updates, removed } = await readActiveRuns(
    'scope',
    merged,
    new AbortController().signal
  );
  expect(fetch.mock.calls.map(([, opts]) => opts)).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ runIds: ['opened'] }),
      expect.objectContaining({ runIds: ['other'], summary: true })
    ])
  );
  expect(mergeRuns(merged, updates, removed)).toMatchObject([
    { id: 'opened', status: 'succeeded', content: 'report' },
    { id: 'other', status: 'succeeded', summary: true }
  ]);
});

it('merges parallel expert steps by task reference independently from the report', () => {
  const steps = mergeDebugSteps(
    [
      { type: 'investigation.requested', text: '锁', call_id: 'i1' },
      { type: 'investigation.requested', text: '日志', call_id: 'i2' },
      { type: 'report', text: '草稿' }
    ],
    {
      status: 'running',
      steps: [
        {
          type: 'investigation.completed',
          text: '',
          call_id: 'i2',
          output: '无异常'
        },
        { type: 'investigation.cancelled', text: '', call_id: 'i1' }
      ]
    }
  );
  expect(steps.map((s) => [s.type, s.text])).toEqual([
    ['investigation.cancelled', '锁'],
    ['investigation.completed', '日志'],
    ['report', '草稿']
  ]);
});
