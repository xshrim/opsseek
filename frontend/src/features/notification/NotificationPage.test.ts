import { mount, tick, unmount } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import NotificationPage from './NotificationPage.svelte';

afterEach(() => {
  vi.restoreAllMocks();
});

it('loads all visible channels once and selects only manageable rules in the table header', async () => {
  const channels = Array.from({ length: 51 }, (_, index) => ({
    id: String(index),
    name: `通道${index + 1}`,
    kind: 'DingTalk',
    status: 'active'
  }));
  const rules = [false, true].map((inherited, index) => ({
    id: String(index),
    scope_id: inherited ? 'parent' : 'test',
    name: `规则${index}`,
    inherited,
    conditions: [],
    targets: [
      {
        channel_id: '0',
        subject_template: '{{.task}}',
        body_template: '{{.content}}',
        body_format: 'plain',
        enabled: true,
        recipients: []
      }
    ],
    status: 'active'
  }));
  const queries: string[] = [];
  vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
    const url = new URL(String(input), document.baseURI);
    const list = url.pathname.split('/').pop();
    if (list === 'notification-summary')
      return Response.json({
        channels: channels.length,
        active_channels: channels.length,
        tested_channels: 0,
        healthy_channels: 0,
        rules: rules.length,
        active_rules: rules.length,
        deliveries: { completed: 1, succeeded: 0 }
      });
    if (list === 'notification-channels') queries.push(url.search);
    const items =
      list === 'notification-channels'
        ? channels
        : list === 'inspection-notification-rules'
          ? rules
          : [];
    return Response.json({
      items,
      total: items.length,
      has_more: false,
      next: null
    });
  });
  const target = document.createElement('div');
  document.body.append(target);
  const page = mount(NotificationPage, {
    target,
    props: {
      scopeId: 'test',
      access: {
        'notification:read': ['test'],
        'notification:rule:manage': ['test'],
        'notification:channel:use': ['test'],
        'notification:delivery:read': ['test']
      }
    }
  });
  try {
    await vi.waitFor(() =>
      expect(target.querySelectorAll('.channel-row')).toHaveLength(51)
    );
    expect(
      target.querySelector('.notification-channel-panel .pagination')
    ).toBeNull();
    const search = target.querySelector<HTMLInputElement>(
      '[aria-label="搜索通知通道"]'
    )!;
    search.value = '通道51';
    search.dispatchEvent(new Event('input'));
    await tick();
    expect(target.querySelectorAll('.channel-row')).toHaveLength(1);
    expect(
      Array.from(
        target.querySelectorAll('[aria-label="通知统计"] strong'),
        (item) => item.textContent
      )
    ).toEqual(['51', '2', '0%', '0.04 次/小时']);
    expect(queries).toEqual(['?scope_id=test']);

    const panel = target.querySelector('.notification-rule-panel')!;
    expect(panel.lastElementChild?.classList.contains('pagination')).toBe(true);
    panel
      .querySelector<HTMLInputElement>(
        'thead .expandable-table-toggle-cell + .expandable-table-select-cell input'
      )!
      .click();
    await tick();
    const boxes = panel.querySelectorAll<HTMLInputElement>('tbody input');
    expect(boxes[0].checked).toBe(true);
    expect(boxes[1].disabled).toBe(true);
    expect(boxes[1].checked).toBe(false);
    panel
      .querySelector<HTMLButtonElement>('[aria-label="展开 规则0"]')!
      .click();
    await vi.waitFor(() =>
      expect(panel.textContent).toContain('该规则暂无通知记录。')
    );
  } finally {
    await unmount(page);
    target.remove();
  }
});
