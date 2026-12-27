import { mount, tick, unmount } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { api, type InspectionRun } from '../../lib/api';
import {
  mergeRuns,
  readActiveRuns,
  readEvidenceDirectory
} from './inspectionHistory';
import InspectionPage from './InspectionPage.svelte';

afterEach(() => vi.restoreAllMocks());

function run(id: string, status = 'running'): InspectionRun {
  return {
    id,
    status,
    scope_id: 'scope',
    task_id: 'task',
    window_start: '2026-01-01',
    window_end: '2026-01-02',
    trigger: 'manual',
    notification_requested: false,
    result_level: 'normal'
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
                execution_ids: ['a'],
                report_markdown: '**report**'
              },
              {
                ...run('2', 'succeeded'),
                execution_ids: ['b'],
                report_markdown: 'second'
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
    target
      .querySelector<HTMLButtonElement>('[aria-label="展开 Demo"]')
      ?.click();
    await vi.waitFor(() => expect(target.textContent).toContain('已加载 2 条'));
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
    expect(calls).toHaveLength(1);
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
