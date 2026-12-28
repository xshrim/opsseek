export const periods = [
  '按分钟',
  '按小时',
  '每天',
  '每周',
  '每月',
  '自定义'
] as const;
export type Period = (typeof periods)[number];
export const weekdays = ['1', '2', '3', '4', '5'];
export const week = [...weekdays, '6', '0'];
export const dayNames = [
  '周日',
  '周一',
  '周二',
  '周三',
  '周四',
  '周五',
  '周六'
];
export const minuteSteps = [
  '1',
  '2',
  '3',
  '4',
  '5',
  '6',
  '10',
  '12',
  '15',
  '20',
  '30'
];
export const hourSteps = ['1', '2', '3', '4', '6', '8', '12'];

export function twoDigits(value: string) {
  return value.padStart(2, '0');
}

function defaults(period: Period) {
  return {
    period,
    minuteStep: '15',
    hourStep: '1',
    minute: '0',
    hour: '9',
    date: '1',
    days: [...weekdays]
  };
}

type Plan = ReturnType<typeof defaults>;

// Only recognise schedules the visual editor can reproduce. The server validates Cron.
export function readPlan(value: string): Plan {
  const fields = value.trim().split(/\s+/);
  const [minute, hour, date, month, days] = fields;
  const custom = defaults('自定义');
  if (fields.length !== 5 || month !== '*') return custom;
  if (date === '*' && days === '*') {
    if (hour === '*' && (minute === '*' || minute.startsWith('*/'))) {
      const step = minute === '*' ? '1' : minute.slice(2);
      if (minuteSteps.includes(step))
        return { ...defaults('按分钟'), minuteStep: step };
    }
    if (
      /^([0-9]|[1-5][0-9])$/.test(minute) &&
      (hour === '*' || hour.startsWith('*/'))
    ) {
      const step = hour === '*' ? '1' : hour.slice(2);
      if (hourSteps.includes(step))
        return { ...defaults('按小时'), hourStep: step, minute };
    }
  }
  if (
    !/^([0-9]|[1-5][0-9])$/.test(minute) ||
    !/^([0-9]|1[0-9]|2[0-3])$/.test(hour)
  )
    return custom;
  const base = { ...defaults('每天'), hour, minute };
  if (days === '*') {
    if (date === '*') return base;
    if (/^([1-9]|[12][0-9]|3[01])$/.test(date))
      return { ...base, period: '每月', date };
  }
  if (date === '*' && (days === '1-5' || /^[0-6](,[0-6])*$/.test(days))) {
    return {
      ...base,
      period: '每周',
      days: days === '1-5' ? [...weekdays] : days.split(',')
    };
  }
  return custom;
}

function step(value: string) {
  return value === '1' ? '*' : '*/' + value;
}

export function planCron(plan: Plan, custom: string) {
  const { period, minuteStep, hourStep, minute, hour, date, days } = plan;
  switch (period) {
    case '按分钟':
      return step(minuteStep) + ' * * * *';
    case '按小时':
      return minute + ' ' + step(hourStep) + ' * * *';
    case '每天':
      return minute + ' ' + hour + ' * * *';
    case '每月':
      return minute + ' ' + hour + ' ' + date + ' * *';
    case '每周': {
      const selected = week.filter((day) => days.includes(day)).join(',');
      if (!selected) return '';
      return (
        minute +
        ' ' +
        hour +
        ' * * ' +
        (selected === weekdays.join(',') ? '1-5' : selected)
      );
    }
    case '自定义':
      return custom.trim();
  }
}

export function describePlan(value: string) {
  const { period, minuteStep, hourStep, minute, hour, date, days } =
    readPlan(value);
  const time = twoDigits(hour) + ':' + twoDigits(minute);
  switch (period) {
    case '按分钟':
      return minuteStep === '1' ? '每分钟' : '每 ' + minuteStep + ' 分钟';
    case '按小时':
      return (
        (hourStep === '1' ? '每小时' : '每 ' + hourStep + ' 小时') +
        (minute === '0' ? '整点' : '第 ' + minute + ' 分')
      );
    case '每天':
      return '每天 ' + time;
    case '每月':
      return '每月 ' + date + ' 日 ' + time;
    case '每周':
      return (
        (days.join(',') === weekdays.join(',')
          ? '周一至周五'
          : days.map((day) => dayNames[Number(day)]).join('、')) +
        ' ' +
        time
      );
    case '自定义':
      return value || '设置定时计划';
  }
}
