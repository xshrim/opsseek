import { mount, unmount, tick } from 'svelte';
import { it, expect, vi } from 'vitest';
import InspectionEvents from './InspectionEvents.svelte';
import { api } from '../../lib/api';

it('combines event search and multiple levels across pages, resetting the cursor when filters change', async () => {
  const list = vi.spyOn(api, 'inspectionEvents').mockResolvedValue({
    items: [],
    total: null,
    next: 'next-page',
    has_more: true
  });
  const target = document.createElement('div');
  document.body.append(target);
  const component = mount(InspectionEvents, {
    target,
    props: {
      scopeId: 'team',
      onError: vi.fn(),
      levelLabel: (key: string) => key,
      describeError: () => 'error'
    }
  });
  try {
    await tick();
    const input = target.querySelector<HTMLInputElement>(
      'input[aria-label="搜索巡检事件"]'
    )!;
    input.value = 'slow task:orders content:timeout';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await vi.waitFor(() =>
      expect(list.mock.lastCall?.[1]).toMatchObject({
        q: 'slow',
        task: 'orders',
        content: 'timeout',
        levels: []
      })
    );
    const levels = target.querySelectorAll<HTMLButtonElement>(
      '[aria-label="事件级别"] button'
    );
    levels[0].click();
    await tick();
    levels[1].click();
    await tick();
    const filters = {
      q: 'slow',
      task: 'orders',
      content: 'timeout',
      levels: ['critical', 'warning']
    };
    expect(list.mock.lastCall).toMatchObject([
      'team',
      { ...filters, cursor: undefined }
    ]);
    const more = await vi.waitFor(() => {
      const button = target.querySelector<HTMLButtonElement>(
        '.pagination button:last-child'
      );
      expect(button?.disabled).toBe(false);
      return button!;
    });
    more.click();
    await tick();
    expect(list.mock.lastCall).toMatchObject([
      'team',
      { ...filters, cursor: 'next-page' }
    ]);
    const prev = target.querySelector<HTMLButtonElement>(
      '.pagination button:first-child'
    )!;
    await vi.waitFor(() => expect(prev.disabled).toBe(false));
    prev.click();
    await tick();
    expect(list.mock.lastCall?.[1]?.cursor).toBeUndefined();
    await vi.waitFor(() => expect(more.disabled).toBe(false));
    more.click();
    await tick();
    levels[0].click();
    await tick();
    levels[1].click();
    await tick();
    expect(list.mock.lastCall).toMatchObject([
      'team',
      { ...filters, levels: [], cursor: undefined }
    ]);
  } finally {
    await unmount(component);
    target.remove();
    list.mockRestore();
  }
});

it('follows pending dispatch in the open tab and shows a skipped target without a provider attempt', async () => {
  const list = vi.spyOn(api, 'inspectionEvents').mockResolvedValue({
    items: [
      {
        id: 'ev',
        tid: 't',
        task: '检查',
        sid: 'team',
        scope: 'team',
        sname: '团队',
        pid: '',
        project: '',
        gid: 'team',
        team: '团队',
        labels: {},
        trigger: 'schedule',
        uid: '',
        actor: '',
        ctime: '2026-01-01T12:00:00Z',
        duration: 10,
        status: 'succeeded',
        level: 'info',
        unchecked: [],
        content: '报告',
        evidence: '',
        knowledge: '',
        reason: '',
        notification_status: 'pending'
      }
    ],
    next: null,
    total: null,
    has_more: false
  });
  const redispatch = vi
    .spyOn(api, 'redispatchNotification')
    .mockResolvedValue({ status: 'queued' });
  const notices = vi
    .spyOn(api, 'inspectionEventNotifications')
    .mockResolvedValueOnce({
      notification_status: 'failed',
      can_redispatch: true,
      skip_reason: '分发失败',
      total: 0,
      failed: 0,
      items: []
    })
    .mockResolvedValueOnce({
      notification_status: 'pending',
      skip_reason: '',
      total: 0,
      failed: 0,
      items: []
    })
    .mockResolvedValue({
      notification_status: 'failed',
      skip_reason: '',
      total: 1,
      failed: 1,
      items: [
        {
          id: 'n',
          run_id: 'ev',
          scope_id: 'team',
          channel_id: 'c',
          channel_name: '测试',
          channel_kind: 'webhook',
          config_version: 1,
          target_position: 1,
          interruptions: 0,
          rule_id: 'rule',
          rule_name: '规则',
          conditions: [],
          attempts: [],
          created_at: '2026-01-01T12:00:01Z',
          status: 'skipped',
          error_message: '通道配置已变更'
        }
      ]
    });
  const target = document.createElement('div');
  document.body.append(target);
  const page = mount(InspectionEvents, {
    target,
    props: {
      scopeId: 'team',
      deliveryScopes: ['team'],
      onError: vi.fn(),
      levelLabel: (key) => key,
      describeError: () => 'error'
    }
  });
  try {
    await vi.waitFor(() =>
      expect(
        target.querySelector('[aria-label="展开 检查 的事件"]')
      ).toBeTruthy()
    );
    target
      .querySelector<HTMLButtonElement>('[aria-label="展开 检查 的事件"]')
      ?.click();
    await tick();
    Array.from(target.querySelectorAll<HTMLButtonElement>('[role=tab]'))
      .find((button) => button.textContent?.includes('通知记录'))
      ?.click();
    await tick();
    await tick();
    const action = Array.from(target.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('重新分发')
    );
    action?.click();
    action?.click();
    expect(redispatch).toHaveBeenCalledTimes(1);
    await vi.waitFor(() =>
      expect(target.textContent).toContain('正在分发通知')
    );
    page.refreshNotifications();
    page.refreshNotifications();
    await vi.waitFor(() =>
      expect(target.textContent).toContain('通道配置已变更')
    );
    page.refreshNotifications();
    expect(notices).toHaveBeenCalledTimes(3);
    expect(list).toHaveBeenCalledTimes(1);
  } finally {
    await unmount(page);
    target.remove();
    notices.mockRestore();
    redispatch.mockRestore();
    list.mockRestore();
  }
});
