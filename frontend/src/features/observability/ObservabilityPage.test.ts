import { mount, unmount, tick } from 'svelte';
import { it, expect, vi, afterEach } from 'vitest';
import { api } from '../../lib/api';
import ObservabilityPage from './ObservabilityPage.svelte';

let page: ReturnType<typeof mount> | undefined;
afterEach(async () => {
  if (page) await unmount(page);
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('ignores stale detail errors and avoids live subscriptions for finished records', async () => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect() {}
    }
  );
  const close = vi.fn();
  vi.stubGlobal(
    'EventSource',
    class extends EventTarget {
      close = close;
    }
  );
  const items = ['first', 'second'].map((title) => ({
    id: 'diagnosis:' + title,
    kind: 'diagnosis',
    scope_id: 'test',
    title,
    status: 'succeeded',
    created_at: new Date().toISOString()
  }));
  vi.spyOn(api, 'observabilityExecutions').mockResolvedValue({
    items,
    total: 2,
    has_more: false,
    next: null,
    summary: {
      total: 2,
      succeeded: 2,
      failed: 0,
      active: 0,
      average_duration_ms: 1
    }
  });
  vi.spyOn(api, 'observabilityExecutionsStream').mockReturnValue('test');
  const live = vi.spyOn(api, 'observabilityExecutionStream');
  let rejectFirst!: (error: Error) => void;
  vi.spyOn(api, 'observabilityExecution')
    .mockImplementationOnce(
      () =>
        new Promise((_, reject) => {
          rejectFirst = reject;
        })
    )
    .mockResolvedValue({
      record: items[1],
      steps: [
        {
          id: 'skill',
          parent_id: 'parent',
          kind: 'skill',
          name: '数据库检查',
          status: 'succeeded',
          metadata: { source: 'expert' }
        },
        {
          id: 'expert',
          parent_id: 'parent',
          kind: 'expert',
          name: '数据库专家组',
          status: 'succeeded',
          metadata: { member_count: 2, resolution_us: 1250 }
        },
        {
          id: 'parent',
          kind: 'execution',
          name: '任务编排',
          status: 'succeeded',
          started_at: new Date().toISOString(),
          completed_at: new Date().toISOString()
        },
        {
          id: 'step',
          parent_id: 'parent',
          kind: 'tool',
          name: 'current step',
          status: 'succeeded',
          started_at: new Date().toISOString(),
          completed_at: new Date().toISOString()
        },
        {
          id: 'nested-step',
          parent_id: 'step',
          kind: 'evidence',
          name: 'nested evidence',
          status: 'succeeded',
          started_at: new Date().toISOString(),
          completed_at: new Date().toISOString()
        }
      ]
    });
  page = mount(ObservabilityPage, {
    target: document.body,
    props: { scopeId: 'test' }
  });
  await tick();
  await tick();
  document.querySelectorAll<HTMLButtonElement>('.trace-record')[1].click();
  await tick();
  rejectFirst(new Error('old error'));
  await tick();
  await tick();
  expect(document.querySelector('.trace-flow')?.textContent).toContain(
    'current step'
  );
  expect(document.querySelector('.trace-flow')?.textContent).not.toContain('>');
  expect(
    document.querySelector('.trace-node-kind-text-tool')?.textContent
  ).toBe('工具调用');
  expect(document.querySelector('.trace-node-icon-tool')).not.toBeNull();
  expect(
    document.querySelector('.trace-node-kind-text-skill')?.textContent
  ).toBe('技能加载');
  expect(
    document.querySelector('.trace-node-kind-text-expert')?.textContent
  ).toBe('专家调查');
  expect(document.querySelector('.flow-canvas')).not.toBeNull();
  expect(
    document.querySelector('.trace-record-title strong + .trace-kind')
      ?.textContent
  ).toBe('诊断');
  expect(
    document.querySelector('.trace-flow-heading .trace-kind + h4')?.textContent
  ).toBe('second');
  expect(
    document.querySelector('.trace-detail-heading .trace-node-icon svg')
  ).not.toBeNull();
  document
    .querySelector<HTMLButtonElement>('.trace-node-kind-expert .flow-select')!
    .click();
  await tick();
  expect(document.querySelector('.trace-detail-meta')?.textContent).toContain(
    '1.25 ms'
  );
  document
    .querySelectorAll<HTMLButtonElement>('.flow-switch button')[1]
    .click();
  await tick();
  expect(
    document.querySelector('.trace-nodes .trace-node-kind-expert.selected')
  ).not.toBeNull();
  await tick();
  expect(document.querySelector('.trace-detail-meta')?.textContent).toContain(
    '1.25 ms'
  );
  expect(document.querySelector('.trace-detail-meta')?.textContent).toContain(
    '2 人'
  );
  const toggle =
    document.querySelector<HTMLButtonElement>('.trace-node-toggle');
  expect(toggle).not.toBeNull();
  toggle!.click();
  await tick();
  expect(document.querySelector('.trace-flow')?.textContent).not.toContain(
    'current step'
  );
  expect(document.querySelector('.trace-flow')?.textContent).not.toContain(
    'nested evidence'
  );
  document.querySelector<HTMLButtonElement>('.trace-node-toggle')!.click();
  await tick();
  expect(document.querySelector('.trace-flow')?.textContent).toContain(
    'current step'
  );
  expect(document.querySelector('.trace-flow')?.textContent).toContain(
    'nested evidence'
  );
  expect(document.querySelector('[role=alert]')).toBeNull();
  expect(live).not.toHaveBeenCalled();
  await unmount(page);
  page = undefined;
  expect(close).toHaveBeenCalledOnce();
});

it('keeps clear before search, applies exactly one time mode and clears every filter immediately', async () => {
  vi.stubGlobal(
    'EventSource',
    class extends EventTarget {
      close() {}
    }
  );
  const list = vi.spyOn(api, 'observabilityExecutions').mockResolvedValue({
    items: [],
    total: 0,
    has_more: false,
    next: null,
    summary: {
      total: 0,
      succeeded: 0,
      failed: 0,
      active: 0,
      average_duration_ms: 0
    }
  });
  const stream = vi
    .spyOn(api, 'observabilityExecutionsStream')
    .mockReturnValue('test');
  page = mount(ObservabilityPage, {
    target: document.body,
    props: { scopeId: 'test' }
  });
  await tick();
  const button = (selector: string) =>
    document.querySelector<HTMLButtonElement>(selector);
  const click = async (selector: string) => {
    const target = button(selector);
    expect(target).toBeTruthy();
    target?.click();
    await tick();
  };
  const fill = async (label: string, value: string) => {
    const input = document.querySelector<HTMLInputElement>(
      `input[aria-label="${label}"]`
    );
    if (!input) throw Error(label);
    input.focus();
    input.value = value;
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await tick();
  };
  expect(
    document.querySelector('.clear-filter + .search-input-shell')
  ).toBeTruthy();
  await fill('搜索观测记录', 'slow provider:acme');
  await click('.date-range-trigger');
  await click('.presets button');
  expect(list.mock.lastCall?.[1]).toMatchObject({
    q: 'slow',
    channel: 'acme',
    recentSeconds: 300
  });
  expect(stream.mock.lastCall?.[1]).toMatchObject({ recentSeconds: 300 });
  await click('.date-range-trigger');
  await fill('最近时长', '0');
  expect(button('.date-range-apply')?.disabled).toBe(true);
  await fill('最近时长', '19');
  await click('.date-range-apply');
  expect(list.mock.lastCall?.[1]?.recentSeconds).toBe(1140);
  await click('.date-range-trigger');
  await fill('开始日期', '2026-01-02');
  await fill('结束日期', '2026-01-02');
  await fill('开始时间', '12:10:23');
  await fill('结束时间', '12:10:22');
  expect(button('.date-range-apply')?.disabled).toBe(true);
  await fill('结束时间', '12:10:23');
  await click('.date-range-apply');
  const instant = new Date(2026, 0, 2, 12, 10, 23).toISOString();
  expect(list.mock.lastCall?.[1]).toMatchObject({ from: instant, to: instant });
  expect(stream.mock.lastCall?.[1]?.recentSeconds).toBeUndefined();
  await click('.clear-filter');
  expect(list.mock.lastCall?.[1]).toEqual({
    q: '',
    kinds: [],
    status: ''
  });
  expect(button('.clear-filter')?.disabled).toBe(true);
});
