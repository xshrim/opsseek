import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import DropdownSelect from './DropdownSelect.svelte';

let component: ReturnType<typeof mount> | undefined;

afterEach(async () => {
  if (component) await unmount(component);
  component = undefined;
  document.body.innerHTML = '';
  vi.restoreAllMocks();
});

it('uses a floating menu by default', async () => {
  component = mount(DropdownSelect, {
    target: document.body,
    props: {
      options: [{ value: 'first', label: 'First' }]
    }
  });
  flushSync();

  document.querySelector<HTMLElement>('.dropdown-select-trigger')?.click();
  flushSync();
  await tick();
  await tick();
  flushSync();

  const menu = document.querySelector<HTMLElement>('.dropdown-select-menu');
  expect(menu).not.toBeNull();
  expect(menu?.style.position).toBe('fixed');
});

it('keeps a floating menu open when the selected option scrolls into view', async () => {
  Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
    configurable: true,
    value: vi.fn(() => window.dispatchEvent(new Event('scroll')))
  });
  component = mount(DropdownSelect, {
    target: document.body,
    props: {
      floating: true,
      value: 'selected',
      options: [
        { value: 'first', label: 'First' },
        { value: 'selected', label: 'Selected' }
      ]
    }
  });
  flushSync();

  document.querySelector<HTMLElement>('.dropdown-select-trigger')?.click();
  flushSync();
  await tick();
  flushSync();

  expect(document.querySelector('.dropdown-select-menu')).not.toBeNull();
  expect(
    document.querySelector('.dropdown-select')?.classList.contains('open')
  ).toBe(true);
});
