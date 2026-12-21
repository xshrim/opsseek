import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import ConnectionTest from './ConnectionTest.svelte';

let component: ReturnType<typeof mount>;

afterEach(async () => {
  if (component) await unmount(component);
  vi.useRealTimers();
  document.body.innerHTML = '';
});

it('formats elapsed connection-test time without padded or trailing zeroes', () => {
  const now = new Date('2026-08-16T00:00:00Z');
  vi.useFakeTimers();
  vi.setSystemTime(now);
  component = mount(ConnectionTest, {
    target: document.body,
    props: {
      status: 'succeeded',
      checkedAt: new Date(now.getTime() - 90_000).toISOString(),
      showTooltip: false
    }
  });
  flushSync();

  expect(document.querySelector('small')?.textContent).toBe('1.5 分');
});

it('separates the status and latency with spaced punctuation', () => {
  component = mount(ConnectionTest, {
    target: document.body,
    props: { status: 'succeeded', latencyMs: 12, showTooltip: false }
  });
  flushSync();

  expect(document.querySelector('.connection-test-label')?.textContent).toBe(
    '正常 · 12ms'
  );
});
