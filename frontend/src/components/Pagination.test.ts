import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import Pagination from './Pagination.svelte';
import { pageSizePreference } from '../lib/paginationPreferences';

let component: ReturnType<typeof mount>;

afterEach(async () => {
  if (component) await unmount(component);
  pageSizePreference.set(20);
  document.body.innerHTML = '';
});

it('shows the full pagination control and disables navigation when a list fits on one page', () => {
  component = mount(Pagination, {
    target: document.body,
    props: { page: 1, total: 10 }
  });
  flushSync();

  expect(document.querySelector('nav[aria-label="分页"]')).not.toBeNull();
  expect(document.body.textContent).toContain('第 1 / 1 页 · 共 10 项');
  expect(
    [...document.querySelectorAll<HTMLButtonElement>('nav button')].every(
      (button) => button.disabled
    )
  ).toBe(true);
});

it('calls page change and disables navigation at the boundaries', async () => {
  const onPageChange = vi.fn();
  component = mount(Pagination, {
    target: document.body,
    props: { page: 2, total: 45, onPageChange }
  });
  flushSync();

  const buttons = [...document.querySelectorAll('nav button')];
  expect(buttons).toHaveLength(2);
  expect(document.body.textContent).toContain('第 2 / 3 页 · 共 45 项');
  buttons[0].dispatchEvent(new MouseEvent('click', { bubbles: true }));
  flushSync();
  expect(onPageChange).toHaveBeenCalledWith(1);

  await unmount(component);
  component = mount(Pagination, {
    target: document.body,
    props: { page: 3, total: 45 }
  });
  flushSync();
  expect(
    (document.querySelectorAll('nav button')[1] as HTMLButtonElement).disabled
  ).toBe(true);
});
