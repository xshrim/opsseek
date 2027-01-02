import { expect, it } from 'vitest';
import { deliveryMetrics } from './notificationSummary';

it('distinguishes missing delivery access from zero completed deliveries and request failures', () => {
  const summary = {
    channels: 1,
    active_channels: 1,
    tested_channels: 0,
    healthy_channels: 0,
    rules: 0,
    active_rules: 0
  };
  expect(deliveryMetrics({ ...summary, deliveries: null })).toMatchObject({
    success: '—',
    frequency: '—',
    status: '无权限'
  });
  expect(
    deliveryMetrics({ ...summary, deliveries: { completed: 0, succeeded: 0 } })
  ).toMatchObject({ success: '—', frequency: '0 次/小时', status: '暂无数据' });
  expect(deliveryMetrics(null).status).toBe('暂不可用');
  expect(deliveryMetrics().status).toBe('读取中');
});
