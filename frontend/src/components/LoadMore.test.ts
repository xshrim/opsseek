import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount, tick } from 'svelte';
import { get } from 'svelte/store';
import LoadMore from './LoadMore.svelte';
import {
  autoLoadMorePreference,
  paginationPreferencesContext
} from '../lib/paginationPreferences';

let component: ReturnType<typeof mount>;

afterEach(async () => {
  if (component) await unmount(component);
  autoLoadMorePreference.set(false);
  document.body.innerHTML = '';
});

it('shows the loaded count and updates the shared automatic loading toggle', () => {
  component = mount(LoadMore, {
    target: document.body,
    props: { shownCount: 40, onClick: vi.fn() }
  });
  flushSync();

  expect(document.body.textContent).toContain('已显示 40');
  const toggle = document.querySelector<HTMLButtonElement>(
    '[aria-label="自动滚动加载更多"]'
  );
  expect(toggle?.getAttribute('aria-checked')).toBe('false');
  toggle?.click();
  flushSync();
  expect(get(autoLoadMorePreference)).toBe(true);
  expect(toggle?.getAttribute('aria-checked')).toBe('true');
});

it('keeps manual loading available when saving the preference fails', async () => {
  const saveAutoLoadMore = vi.fn().mockResolvedValue(false);
  const onClick = vi.fn();
  component = mount(LoadMore, {
    target: document.body,
    context: new Map([[paginationPreferencesContext, { saveAutoLoadMore }]]),
    props: { shownCount: 10, onClick }
  });
  flushSync();
  const toggle = document.querySelector<HTMLButtonElement>('[role="switch"]');
  toggle?.click();
  await tick();
  expect(saveAutoLoadMore).toHaveBeenCalledWith(true);
  expect(toggle?.getAttribute('aria-checked')).toBe('false');
  document.querySelector<HTMLButtonElement>('.load-more-link')?.click();
  expect(onClick).toHaveBeenCalledTimes(1);
});

it('shows an animated loading indicator while loading', () => {
  component = mount(LoadMore, {
    target: document.body,
    props: { loading: true, loadingLabel: '正在续载' }
  });
  flushSync();

  expect(document.body.textContent).toContain('正在续载');
  expect(document.querySelector('.loading-spinner')).not.toBeNull();
  expect(
    document.querySelector<HTMLButtonElement>('.load-more-link')?.disabled
  ).toBe(true);
});
