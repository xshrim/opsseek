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
