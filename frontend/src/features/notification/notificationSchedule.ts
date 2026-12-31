import type {
  InspectionNotificationRule,
  NotificationSchedule
} from '../../lib/api';

type Rule = InspectionNotificationRule;
export type DateMode = Rule['active_days'][number];
export type TimeRange = Rule['active_ranges'][number];
export const maxRanges = 32;

export const dateModes: { value: DateMode; label: string }[] = [
  { value: 'everyday', label: '每日' },
  { value: 'weekly', label: '每周' },
  { value: 'monthly', label: '每月' },
  { value: 'specific_date', label: '自定义' }
];

export const weekdays = [
  '周一',
  '周二',
  '周三',
  '周四',
  '周五',
  '周六',
  '周日'
];
export const workdays = [1, 2, 3, 4, 5];
export const weekend = [6, 7];

export function scheduleDraft(
  source: Partial<NotificationSchedule> = {}
): NotificationSchedule {
  return {
    days: source.days?.length ? [...source.days] : ['everyday'],
    dates: [...(source.dates ?? [])],
    day_numbers: [...(source.day_numbers ?? [])],
    ranges: (source.ranges ?? []).map((range) => ({ ...range }))
  };
}

export function activeSchedule(rule: Rule) {
  return scheduleDraft({
    days: rule.active_days,
    dates: rule.active_dates,
    day_numbers: rule.active_day_numbers,
    ranges: effectiveRanges(rule)
  });
}

export function exceptionDraft(source?: Partial<NotificationSchedule>) {
  return scheduleDraft(
    source?.days?.length
      ? source
      : { days: ['specific_date'], ranges: presets.night }
  );
}

export function exceptionPayload(schedule: NotificationSchedule) {
  return {
    days: schedule.days,
    ...(schedule.dates.length ? { dates: schedule.dates } : {}),
    ...(schedule.day_numbers.length
      ? { day_numbers: schedule.day_numbers }
      : {}),
    ...(schedule.ranges.length ? { ranges: schedule.ranges } : {})
  };
}

export function numberedDays(days: DateMode[], numbers: number[]) {
  if (days.includes('weekly') || days.includes('monthly')) return numbers;
  return [
    ...(days.includes('workday') ? workdays : []),
    ...(days.includes('non_workday') ? weekend : [])
  ];
}

export function toggleDay(numbers: number[], day: number) {
  return numbers.includes(day)
    ? numbers.filter((n) => n !== day)
    : [...numbers, day].sort((a, b) => a - b);
}

export const presets = {
  all: [],
  day: [{ start: '06:00', end: '18:00' }],
  night: [{ start: '18:00', end: '06:00' }]
};
export type TimeMode = keyof typeof presets | 'custom';

export function timeModeFor(ranges: TimeRange[]): TimeMode {
  if (!ranges.length) return 'all';
  if (ranges.length === 1) {
    const [range] = ranges;
    for (const mode of ['day', 'night'] as const) {
      const [preset] = presets[mode];
      if (range.start === preset.start && range.end === preset.end) return mode;
    }
  }
  return 'custom';
}

// The matcher falls back to the original single interval on pre-0023 rules.
export function effectiveRanges(
  rule: Pick<Rule, 'active_ranges' | 'active_start' | 'active_end'>
): TimeRange[] {
  if (rule.active_ranges?.length) return rule.active_ranges;
  return rule.active_start && rule.active_end
    ? [{ start: rule.active_start, end: rule.active_end }]
    : [];
}

export function rangeError({ start, end }: TimeRange) {
  if (!start || !end || start.includes('_') || end.includes('_'))
    return '请补全开始和结束时间';
  const clock = /^(?:[01]\d|2[0-3]):[0-5]\d$/;
  if (!clock.test(start) || !clock.test(end))
    return '请使用 24 小时制，时间范围为 00:00 到 23:59';
  if (start === end) return '起止时间不能相同，如需全天请选“全天”';
  return '';
}

export function scheduleInvalid({
  days,
  dates,
  ranges,
  day_numbers
}: NotificationSchedule) {
  const limit = days.includes('weekly') ? 7 : days.includes('monthly') ? 31 : 0;
  return (
    !days.length ||
    (days.includes('specific_date') && !dates.length) ||
    (limit > 0 &&
      (!day_numbers.length ||
        day_numbers.some((n) => !Number.isInteger(n) || n < 1 || n > limit))) ||
    ranges.length > maxRanges ||
    ranges.some(rangeError)
  );
}

function selectedDayText(numbers: number[], weekly: boolean) {
  const format = (n: number) => (weekly ? weekdays[n - 1] : String(n));
  const parts: string[] = [];
  for (let start = 0; start < numbers.length; start++) {
    const first = numbers[start];
    while (numbers[start + 1] === numbers[start] + 1) start++;
    const last = numbers[start];
    parts.push(
      first === last
        ? format(first)
        : format(first) + (last === first + 1 ? '、' : '至') + format(last)
    );
  }
  const text = parts.join('、');
  return weekly ? text : `每月 ${text} 日`;
}

export function dateSummary({
  days,
  dates,
  day_numbers
}: NotificationSchedule) {
  return days
    .map((day) => {
      switch (day) {
        case 'workday':
          return '周一至周五';
        case 'non_workday':
          return '周六、周日';
        case 'weekly':
          return selectedDayText(day_numbers, true);
        case 'monthly':
          return selectedDayText(day_numbers, false);
        case 'specific_date':
          return dates.length === 1 ? dates[0] : `指定 ${dates.length} 天`;
        default:
          return '每日';
      }
    })
    .join('、');
}

export function scheduleSummary(schedule: NotificationSchedule) {
  const dateText = dateSummary(schedule);
  const times = schedule.ranges.map(
    ({ start, end }) => `${start}–${start > end ? '次日 ' : ''}${end}`
  );
  return `${dateText} · ${times.join('、') || '全天'}`;
}

export function dateKey(date: Date) {
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${String(date.getFullYear()).padStart(4, '0')}-${month}-${day}`;
}

export function moveDate(date: Date, days: number) {
  const result = new Date(date);
  result.setDate(result.getDate() + days);
  return result;
}

export function calendarDays(month: Date) {
  const first = new Date(month);
  first.setDate(1);
  const offset = (first.getDay() + 6) % 7;
  return Array.from({ length: 42 }, (_, i) => moveDate(first, i - offset));
}

export function toggleDate(dates: string[], date: Date, anchor?: Date) {
  const selected = new Set(dates);
  const key = dateKey(date);
  if (anchor) {
    const [start, end] = date < anchor ? [date, anchor] : [anchor, date];
    for (let cursor = start; cursor <= end; cursor = moveDate(cursor, 1)) {
      selected.add(dateKey(cursor));
    }
  } else if (selected.has(key)) {
    selected.delete(key);
  } else {
    selected.add(key);
  }
  return [...selected].sort();
}

function minutes(value: string) {
  const [hour, minute] = value.split(':').map(Number);
  return hour * 60 + minute;
}

export function scheduleTracks(ranges: TimeRange[]) {
  const day = 24 * 60;
  const current: { start: number; end: number }[] = [];
  const next: { start: number; end: number }[] = [];
  if (!ranges.length) current.push({ start: 0, end: day });
  for (const range of ranges) {
    if (rangeError(range)) continue;
    const start = minutes(range.start);
    const end = minutes(range.end);
    current.push({ start, end: start < end ? end : day });
    if (start > end && end > 0) next.push({ start: 0, end });
  }
  const tracks = [{ label: '当日', spans: current }];
  if (next.length) tracks.push({ label: '次日', spans: next });
  return tracks.map(({ label, spans }) => ({
    label,
    spans: spans.map(({ start, end }) => ({
      left: `${(start / day) * 100}%`,
      width: `${((end - start) / day) * 100}%`
    }))
  }));
}

export function validityLabel(from = '', until = '') {
  if (!until) return '长期有效';
  if (!from) return '有效至 ' + until;
  return from === until ? from : from + ' 至 ' + until;
}
