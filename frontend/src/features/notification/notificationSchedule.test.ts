import { expect, it } from 'vitest';
import {
  calendarDays,
  dateKey,
  effectiveRanges,
  exceptionDraft,
  scheduleDraft,
  toggleDay,
  maxRanges,
  presets,
  scheduleInvalid,
  scheduleSummary,
  scheduleTracks,
  timeModeFor,
  toggleDate
} from './notificationSchedule';

it('uses the matcher precedence for legacy and multi-range rules', () => {
  const legacy = {
    active_start: '18:00',
    active_end: '06:00',
    active_ranges: []
  };
  expect(timeModeFor(effectiveRanges(legacy))).toBe('night');
  const ranges = effectiveRanges({ ...legacy, active_ranges: presets.day });
  expect(timeModeFor(ranges)).toBe('day');
  expect(
    scheduleSummary(
      scheduleDraft({
        days: ['workday', 'specific_date'],
        dates: ['2026-10-03'],
        ranges
      })
    )
  ).toBe('周一至周五、2026-10-03 · 06:00–18:00');
  expect(timeModeFor([...ranges, ...presets.night])).toBe('custom');
  expect(timeModeFor([])).toBe('all');
});

it('draws midnight as an exclusive boundary and splits an overnight range', () => {
  expect(scheduleTracks(presets.night)).toEqual([
    { label: '当日', spans: [{ left: '75%', width: '25%' }] },
    { label: '次日', spans: [{ left: '0%', width: '25%' }] }
  ]);
  expect(scheduleTracks([{ start: '18:00', end: '00:00' }])).toHaveLength(1);
  expect(scheduleTracks([])[0].spans).toEqual([{ left: '0%', width: '100%' }]);
});

it('handles reverse range selection across leap day without duplicates', () => {
  const selected = toggleDate(
    ['2028-02-29'],
    new Date(2028, 1, 28),
    new Date(2028, 2, 1)
  );
  expect(selected).toEqual(['2028-02-28', '2028-02-29', '2028-03-01']);
  expect(toggleDate(selected, new Date(2028, 1, 29))).toEqual([
    '2028-02-28',
    '2028-03-01'
  ]);
});

it('rejects incomplete dates, empty endpoints, identical times and over 32 ranges', () => {
  const invalid = (start: string, end: string) =>
    scheduleInvalid(scheduleDraft({ ranges: [{ start, end }] }));
  expect(scheduleInvalid(scheduleDraft({ days: ['specific_date'] }))).toBe(
    true
  );
  expect(invalid('09:00', '')).toBe(true);
  expect(invalid('09:00', '1_:__')).toBe(true);
  expect(invalid('24:00', '01:00')).toBe(true);
  expect(invalid('01:60', '09:00')).toBe(true);
  expect(invalid('00:00', '23:59')).toBe(false);
  expect(invalid('09:00', '09:00')).toBe(true);
  expect(invalid('22:00', '02:00')).toBe(false);
  const ranges = Array.from({ length: maxRanges }, () => presets.day[0]);
  expect(scheduleInvalid(scheduleDraft({ days: ['workday'], ranges }))).toBe(
    false
  );
  expect(
    scheduleInvalid(
      scheduleDraft({
        days: ['workday'],
        ranges: [...ranges, ...presets.night]
      })
    )
  ).toBe(true);
});

it('validates and summarizes weekly and monthly selections', () => {
  const week = scheduleDraft({
    days: ['weekly'],
    day_numbers: [1, 2, 3, 4, 5]
  });
  expect(scheduleSummary(week)).toBe('周一至周五 · 全天');
  expect(scheduleInvalid({ ...week, day_numbers: [] })).toBe(true);
  expect(scheduleInvalid({ ...week, day_numbers: [8] })).toBe(true);
  const month = scheduleDraft({
    days: ['monthly'],
    day_numbers: toggleDay([31], 1)
  });
  expect(scheduleSummary(month)).toBe('每月 1、31 日 · 全天');
  expect(scheduleInvalid(month)).toBe(false);
  expect(scheduleInvalid({ ...month, day_numbers: [32] })).toBe(true);
});

it('defaults new exceptions to night and preserves saved all-day exceptions', () => {
  expect(timeModeFor(exceptionDraft().ranges)).toBe('night');
  expect(timeModeFor(exceptionDraft({}).ranges)).toBe('night');
  const saved = exceptionDraft({ days: ['weekly'], day_numbers: [3] });
  expect(scheduleSummary(saved)).toBe('周三 · 全天');
  expect(scheduleSummary(scheduleDraft())).toBe('每日 · 全天');
});

it('keeps calendar keys in date-only format across month and year boundaries', () => {
  const leap = calendarDays(new Date(2028, 1, 29)).map(dateKey);
  expect(leap).toHaveLength(42);
  expect(leap.slice(28, 31)).toEqual([
    '2028-02-28',
    '2028-02-29',
    '2028-03-01'
  ]);
  const boundary = calendarDays(new Date('0099-12-01T12:00')).map(dateKey);
  expect(boundary).toContain('0099-12-31');
  expect(boundary).toContain('0100-01-01');
});
