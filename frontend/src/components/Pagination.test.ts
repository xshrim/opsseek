import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import Pagination from './Pagination.svelte';

let component: ReturnType<typeof mount>;

afterEach(async () => {
  if (component) await unmount(component);
  document.body.innerHTML = '';
});

it('hides controls when a list fits on one page', () => {
  component = mount(Pagination, {
    target: document.body,
    props: { page: 1, total: 10, pageSize: 20 }
  });
  flushSync();

  expect(document.querySelector('nav[aria-label="分页"]')).toBeNull();
});

it('calls page change and disables navigation at the boundaries', async () => {
  const onPageChange = vi.fn();
  component = mount(Pagination, {
    target: document.body,
    props: { page: 2, total: 45, pageSize: 20, onPageChange }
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
    props: { page: 3, total: 45, pageSize: 20 }
  });
  flushSync();
  expect(
    (document.querySelectorAll('nav button')[1] as HTMLButtonElement).disabled
  ).toBe(true);
});
