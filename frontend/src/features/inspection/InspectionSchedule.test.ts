import { flushSync, mount, unmount } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { api, ApiError } from '../../lib/api';
import InspectionSchedule from './InspectionSchedule.svelte';
import { readPlan, planCron, describePlan } from './inspectionSchedule';

it.each([
  ['* * * * *', '每分钟'],
  ['*/15 * * * *', '每 15 分钟'],
  ['0 * * * *', '每小时整点'],
  ['5 */4 * * *', '每 4 小时第 5 分'],
  ['5 2 * * *', '每天 02:05'],
  ['30 9 * * 1-5', '周一至周五 09:30'],
  ['45 23 * * 6,0', '周六、周日 23:45'],
  ['0 8 31 * *', '每月 31 日 08:00'],
  ['*/7 * * * *', '*/7 * * * *'],
  ['5 9,15 * * MON-FRI', '5 9,15 * * MON-FRI']
])('round trips %s without guessing custom schedules', (cron, label) => {
  expect(planCron(readPlan(cron), cron)).toBe(cron);
  expect(describePlan(cron)).toBe(label);
});

let dialog: ReturnType<typeof mount> | undefined;
function open(value: string) {
  Object.defineProperty(HTMLDialogElement.prototype, 'showModal', {
    configurable: true,
    value: vi.fn()
  });
  const onApply = vi.fn();
  const onCancel = vi.fn();
  dialog = mount(InspectionSchedule, {
    target: document.body,
    props: { value, onApply, onCancel }
  });
  flushSync();
  return { onApply, onCancel };
}

function button(text: string) {
  const element = Array.from(document.querySelectorAll('button')).find(
    (item) => item.textContent?.trim() === text
  );
  if (!element) throw new Error('Missing ' + text);
  return element;
}
function click(text: string) {
  button(text).click();
  flushSync();
}
afterEach(async () => {
  if (dialog) await unmount(dialog);
  dialog = undefined;
  vi.restoreAllMocks();
});

it('only applies the last preview and keeps server time on screen', async () => {
  const preview = vi
    .spyOn(api, 'previewInspectionSchedule')
    .mockResolvedValue({ times: ['2026-01-31T09:30:00+08:00'] });
  const { onApply } = open('30 9 * * 1-5');
  expect(button('周一').getAttribute('aria-pressed')).toBe('true');
  click('周末');
  expect(button('应用').disabled).toBe(true);
  await vi.waitFor(() => expect(button('应用').disabled).toBe(false));
  expect(preview).toHaveBeenCalledTimes(1);
  expect(preview.mock.lastCall?.[0]).toBe('30 9 * * 6,0');
  expect(document.querySelector('time')?.textContent).toContain('09:30');
  expect(document.querySelector('time')?.textContent).toContain('UTC+08:00');
  click('应用');
  expect(onApply).toHaveBeenCalledWith('30 9 * * 6,0');
});

it('preserves a custom draft across tab changes and cancels without applying', () => {
  const { onApply, onCancel } = open('0 8,12 * * 1-5');
  const input = document.querySelector<HTMLInputElement>('input');
  if (!input) throw new Error('Missing Cron input');
  expect(input.value).toBe('0 8,12 * * 1-5');
  input.value = '15 8,12 * * 1-5';
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
  click('每周');
  click('自定义');
  expect(document.querySelector('input')?.value).toBe(input.value);
  click('取消');
  expect(onCancel).toHaveBeenCalledOnce();
  expect(onApply).not.toHaveBeenCalled();
});

it('blocks invalid expressions and displays the server error', async () => {
  vi.spyOn(api, 'previewInspectionSchedule').mockRejectedValue(
    new ApiError(400, { code: 'invalid_request', message: '没有可用日期' })
  );
  open('0 0 31 2 *');
  await vi.waitFor(() =>
    expect(document.body.textContent).toContain('没有可用日期')
  );
  expect(button('应用').disabled).toBe(true);
});
