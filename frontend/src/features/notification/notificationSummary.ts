import { onDestroy } from 'svelte';
import { writable } from 'svelte/store';
import { api, type NotificationSummary } from '../../lib/api';
import { formatHourlyAverage } from '../../lib/format';

export function deliveryMetrics(summary?: NotificationSummary | null) {
  const counts = summary?.deliveries;
  if (!counts) {
    const note = summary
      ? '无投递查看权限'
      : summary === null
        ? '统计暂不可用'
        : '正在读取…';
    return {
      success: '—',
      frequency: '—',
      successNote: note,
      frequencyNote: note,
      status: summary ? '无权限' : summary === null ? '暂不可用' : '读取中'
    };
  }
  const { succeeded, completed } = counts;
  const rate = completed ? (succeeded / completed) * 100 : 0;
  return {
    success: completed ? `${Number(rate.toFixed(1))}%` : '—',
    frequency: formatHourlyAverage(completed),
    successNote: `近24小时成功 ${succeeded} / ${completed}`,
    frequencyNote: `近24小时共 ${completed} 次`,
    status: !completed ? '暂无数据' : rate >= 90 ? '稳定' : '关注'
  };
}

export function createNotificationSummary() {
  const { subscribe, set } = writable<NotificationSummary | undefined | null>();
  let request: AbortController | undefined;
  let selected = '';
  let disposed = false;
  onDestroy(() => {
    disposed = true;
    request?.abort();
  });
  async function load(scopeId: string) {
    if (disposed) return;
    request?.abort();
    if (selected !== scopeId) set(undefined);
    selected = scopeId;
    if (!scopeId) return;
    request = new AbortController();
    const { signal } = request;
    try {
      const summary = await api.notificationSummary(scopeId, signal);
      if (!signal.aborted) set(summary);
    } catch {
      if (!signal.aborted) set(null);
    }
  }
  return { subscribe, load };
}
