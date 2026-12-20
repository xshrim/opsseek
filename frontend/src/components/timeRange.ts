export const unitSeconds = { 秒: 1, 分钟: 60, 小时: 3600, 天: 86400 };
export type TimeUnit = keyof typeof unitSeconds;
export type RecentRange = { mode: 'recent'; count: number; unit: TimeUnit };
export type FixedRange = { mode: 'fixed'; from: string; to: string };
export type TimeRange = RecentRange | FixedRange | null;

export const presets: RecentRange[] = [
  ...[5, 10, 15, 30].map((count) => recent(count, '分钟')),
  ...[1, 3, 6, 12].map((count) => recent(count, '小时')),
  ...[1, 7, 10, 30].map((count) => recent(count, '天'))
];

function recent(count: number, unit: TimeUnit): RecentRange {
  return { mode: 'recent', count, unit };
}

export function rangeError(range: Exclude<TimeRange, null>) {
  if (range.mode === 'recent') {
    const limit = Math.floor(0xffffffff / unitSeconds[range.unit]);
    return Number.isInteger(range.count) &&
      range.count >= 1 &&
      range.count <= limit
      ? ''
      : `请输入 1 到 ${limit} 的整数`;
  }
  for (const time of [range.from, range.to]) {
    const date = new Date(time);
    if (Number.isNaN(date.getTime()) || localTimestamp(date) !== time)
      return '请选择有效的起止日期和时间';
  }
  return range.from > range.to ? '结束时间不能早于开始时间' : '';
}

export function localTimestamp(date: Date) {
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 19);
}

export function timeRangeParams(range: TimeRange) {
  if (!range) return {};
  if (range.mode === 'recent')
    return { recentSeconds: range.count * unitSeconds[range.unit] };
  return {
    from: new Date(range.from).toISOString(),
    to: new Date(range.to).toISOString()
  };
}

export function rangeLabel(range: TimeRange) {
  if (!range) return '选择时间范围';
  if (range.mode === 'recent') return `近 ${range.count} ${range.unit}`;
  const end =
    range.from.slice(0, 10) === range.to.slice(0, 10)
      ? range.to.slice(11)
      : range.to.replace('T', ' ');
  return `${range.from.replace('T', ' ')} 至 ${end}`;
}
