<script lang="ts">
  import { ChevronLeft, ChevronRight, Plus, Trash2, X } from 'lucide-svelte';

  type ScheduleTimeRange = { start: string; end: string };
  type DateMode = 'everyday' | 'workday' | 'non_workday' | 'specific_date';
  type TimeMode = 'all' | 'day' | 'night' | 'custom';

  export let activeDays: DateMode[] = ['everyday'];
  export let activeDates: string[] = [];
  export let activeRanges: ScheduleTimeRange[] = [];

  const dateModes: { value: DateMode; label: string }[] = [
    { value: 'everyday', label: '每日' },
    { value: 'workday', label: '工作日' },
    { value: 'non_workday', label: '周末' },
    { value: 'specific_date', label: '自定义' }
  ];
  const timeModes: { value: TimeMode; label: string }[] = [
    { value: 'all', label: '全天' },
    { value: 'day', label: '日间' },
    { value: 'night', label: '夜间' },
    { value: 'custom', label: '自定义' }
  ];
  const dayRange = [{ start: '06:00', end: '18:00' }];
  const nightRange = [{ start: '18:00', end: '06:00' }];

  let calendarOpen = false;
  let timePickerOpen = false;
  let calendarMonth = monthStart(new Date());
  let rangeAnchor = '';
  let timeMode: TimeMode = 'all';
  let lastRangeSignature = '';

  $: dateMode = (activeDays[0] ?? 'everyday') as DateMode;
  $: selectedDateSet = new Set(activeDates);
  $: calendarCells = buildCalendar(calendarMonth);
  $: dateSummary = formatDateSummary(activeDates);
  $: rangeSignature = JSON.stringify(activeRanges);
  $: if (rangeSignature !== lastRangeSignature) {
    lastRangeSignature = rangeSignature;
    const detected = detectTimeMode(activeRanges);
    if (detected !== 'custom' || timeMode === 'all' || timeMode === 'day' || timeMode === 'night') {
      timeMode = detected;
    }
  }

  function monthStart(date: Date) {
    return new Date(date.getFullYear(), date.getMonth(), 1);
  }

  function dateKey(date: Date) {
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
  }

  function parseDate(value: string) {
    const [year, month, day] = value.split('-').map(Number);
    return new Date(year, month - 1, day);
  }

  function buildCalendar(month: Date) {
    const first = monthStart(month);
    const start = new Date(first);
    start.setDate(first.getDate() - first.getDay());
    return Array.from({ length: 42 }, (_, index) => {
      const date = new Date(start);
      date.setDate(start.getDate() + index);
      return date;
    });
  }

  function setDateMode(mode: DateMode) {
    activeDays = [mode];
    if (mode !== 'specific_date') {
      activeDates = [];
      calendarOpen = false;
    }
  }

  function selectDate(date: Date, event: MouseEvent) {
    const key = dateKey(date);
    const next = new Set(activeDates);
    if (event.shiftKey && rangeAnchor) {
      const anchor = parseDate(rangeAnchor);
      const direction = anchor <= date ? 1 : -1;
      const cursor = new Date(anchor);
      while (true) {
        next.add(dateKey(cursor));
        if (dateKey(cursor) === key) break;
        cursor.setDate(cursor.getDate() + direction);
      }
    } else if (next.has(key)) {
      next.delete(key);
      rangeAnchor = '';
    } else {
      next.add(key);
      rangeAnchor = key;
    }
    activeDates = [...next].sort();
  }

  function changeMonth(offset: number) {
    calendarMonth = new Date(
      calendarMonth.getFullYear(),
      calendarMonth.getMonth() + offset,
      1
    );
  }

  function formatDateSummary(values: string[]) {
    if (!values.length) return '';
    const dates = [...values].sort().map(parseDate);
    const groups: string[][] = [];
    let group: string[] = [];
    dates.forEach((date, index) => {
      const key = dateKey(date);
      const previous = dates[index - 1];
      const consecutive = previous
        ? (date.getTime() - previous.getTime()) / 86400000 === 1
        : false;
      if (!group.length || consecutive) group.push(key);
      else {
        groups.push(group);
        group = [key];
      }
    });
    if (group.length) groups.push(group);
    return groups
      .map((item) => (item.length > 1 ? `${item[0]} ~ ${item[item.length - 1]}` : item[0]))
      .join(', ');
  }

  function detectTimeMode(ranges: ScheduleTimeRange[]): TimeMode {
    if (!ranges.length) return 'all';
    if (JSON.stringify(ranges) === JSON.stringify(dayRange)) return 'day';
    if (JSON.stringify(ranges) === JSON.stringify(nightRange)) return 'night';
    return 'custom';
  }

  function chooseTimeMode(mode: TimeMode) {
    timeMode = mode;
    if (mode === 'all') activeRanges = [];
    if (mode === 'day') activeRanges = dayRange.map((item) => ({ ...item }));
    if (mode === 'night') activeRanges = nightRange.map((item) => ({ ...item }));
    if (mode === 'custom') {
      activeRanges = activeRanges.filter(
        (item) => item.start !== item.end || item.start !== ''
      );
      timePickerOpen = true;
    } else timePickerOpen = false;
  }

  function updateRange(index: number, key: 'start' | 'end', value: string) {
    activeRanges = activeRanges.map((item, current) =>
      current === index ? { ...item, [key]: value } : item
    );
  }

  function addRange() {
    activeRanges = [...activeRanges, { start: '00:00', end: '01:00' }];
    timeMode = 'custom';
  }

  function removeRange(index: number) {
    activeRanges = activeRanges.filter((_, current) => current !== index);
  }

  function closePickers(event: MouseEvent) {
    const target = event.target as Node;
    if (!(target instanceof Node)) return;
    if (!document.querySelector('.notification-schedule-fields')?.contains(target)) {
      calendarOpen = false;
      timePickerOpen = false;
    }
  }
</script>

<svelte:window on:click={closePickers} />

<div class="notification-schedule-fields">
  <div class="schedule-row">
    <span class="schedule-label">日期</span>
    <select class="schedule-select" aria-label="日期模式" value={dateMode} on:change={(event) => setDateMode((event.currentTarget as HTMLSelectElement).value as DateMode)}>
      {#each dateModes as option}<option value={option.value}>{option.label}</option>{/each}
    </select>
    {#if dateMode === 'specific_date'}
      <div class="schedule-picker">
        <div class="schedule-input" role="button" tabindex="0" aria-label="选择日期" on:click|stopPropagation={() => (calendarOpen = !calendarOpen)} on:keydown={(event) => { if (event.key === 'Enter' || event.key === ' ') calendarOpen = !calendarOpen; }}>
          <span class:placeholder={!dateSummary}>{dateSummary || '选择日期'}</span>
          {#if dateSummary}<button class="schedule-clear" type="button" aria-label="清除日期" on:click|stopPropagation={() => (activeDates = [])}><X size={14} /></button>{/if}
        </div>
        {#if calendarOpen}<div class="schedule-popover calendar-popover" role="dialog" tabindex="-1" aria-label="日期选择器" on:click|stopPropagation on:keydown|stopPropagation>
          <div class="calendar-heading"><button type="button" aria-label="上个月" on:click={() => changeMonth(-1)}><ChevronLeft size={16} /></button><strong>{calendarMonth.getFullYear()}年 {calendarMonth.getMonth() + 1}月</strong><button type="button" aria-label="下个月" on:click={() => changeMonth(1)}><ChevronRight size={16} /></button></div>
          <div class="calendar-weekdays">{#each ['日', '一', '二', '三', '四', '五', '六'] as day}<span>{day}</span>{/each}</div>
          <div class="calendar-grid">{#each calendarCells as date}
            {@const key = dateKey(date)}
            <button class:outside={date.getMonth() !== calendarMonth.getMonth()} class:selected={selectedDateSet.has(key)} type="button" on:click={(event) => selectDate(date, event)}>{date.getDate()}</button>
          {/each}</div>
          <small class="schedule-help">点击选择日期，按住 Shift 点击可选连续日期。</small>
        </div>{/if}
      </div>
    {/if}
  </div>

  <div class="schedule-row">
    <span class="schedule-label">时间</span>
    <select class="schedule-select" aria-label="时间模式" value={timeMode} on:change={(event) => chooseTimeMode((event.currentTarget as HTMLSelectElement).value as TimeMode)}>
      {#each timeModes as option}<option value={option.value}>{option.label}</option>{/each}
    </select>
    {#if timeMode === 'custom'}
      <div class="schedule-picker">
        <button class="schedule-input" type="button" aria-label="选择时间段" on:click|stopPropagation={() => (timePickerOpen = !timePickerOpen)}>
          <span class:placeholder={!activeRanges.length}>{activeRanges.length ? activeRanges.map((item) => `${item.start} -- ${item.end}`).join(', ') : '00:00 -- 00:00'}</span>
        </button>
        {#if timePickerOpen}<div class="schedule-popover time-popover" role="dialog" tabindex="-1" aria-label="时间选择器" on:click|stopPropagation on:keydown|stopPropagation>
          <div class="time-heading"><strong>时间段</strong><button class="quiet-button" type="button" on:click={addRange}><Plus size={14} />添加</button></div>
          {#if !activeRanges.length}<p class="schedule-help">添加一个或多个起止时间段。</p>{/if}
          {#each activeRanges as range, index}
            <div class="time-range-row"><input type="time" aria-label={`第 ${index + 1} 个时间段开始`} value={range.start} on:input={(event) => updateRange(index, 'start', (event.currentTarget as HTMLInputElement).value)} /><span>--</span><input type="time" aria-label={`第 ${index + 1} 个时间段结束`} value={range.end} on:input={(event) => updateRange(index, 'end', (event.currentTarget as HTMLInputElement).value)} /><button class="quiet-button danger" type="button" aria-label={`移除第 ${index + 1} 个时间段`} on:click={() => removeRange(index)}><Trash2 size={14} /></button></div>
          {/each}
        </div>{/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .notification-schedule-fields { display: grid; gap: 10px; }
  .schedule-row { display: grid; grid-template-columns: 44px minmax(120px, 160px) minmax(0, 1fr); align-items: center; gap: 10px; min-width: 0; }
  .schedule-label { color: var(--theme-fg); font-size: 12px; font-weight: 600; }
  .schedule-select, .schedule-input { box-sizing: border-box; min-width: 0; height: 34px; border: 1px solid var(--theme-border); border-radius: 4px; background: var(--theme-bg); color: var(--theme-fg); font: inherit; }
  .schedule-select { padding: 0 9px; }
  .schedule-picker { position: relative; min-width: 0; }
  .schedule-input { display: flex; align-items: center; justify-content: space-between; width: 100%; padding: 0 9px; text-align: left; cursor: pointer; }
  .schedule-input span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .schedule-input .placeholder { color: var(--theme-fg-muted); }
  .schedule-clear { display: grid; flex: 0 0 auto; place-items: center; border: 0; background: transparent; color: var(--theme-fg-muted); cursor: pointer; }
  .schedule-popover { position: absolute; z-index: 30; top: calc(100% + 5px); left: 0; width: min(320px, calc(100vw - 48px)); padding: 12px; border: 1px solid var(--theme-border); border-radius: 6px; background: var(--theme-bg-elevated, var(--theme-bg)); box-shadow: var(--theme-shadow-soft); }
  .calendar-heading, .time-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; margin-bottom: 10px; }
  .calendar-heading button { display: grid; width: 28px; height: 28px; padding: 0; border: 1px solid var(--theme-border); border-radius: 4px; background: transparent; color: var(--theme-fg); place-items: center; cursor: pointer; }
  .calendar-weekdays, .calendar-grid { display: grid; grid-template-columns: repeat(7, 1fr); gap: 3px; text-align: center; }
  .calendar-weekdays { margin-bottom: 4px; color: var(--theme-fg-muted); font-size: 11px; }
  .calendar-grid button { aspect-ratio: 1; min-width: 0; padding: 0; border: 1px solid transparent; border-radius: 4px; background: transparent; color: var(--theme-fg); cursor: pointer; }
  .calendar-grid button:hover { border-color: var(--theme-accent); background: var(--theme-bg-hover); }
  .calendar-grid button.outside { color: var(--theme-fg-muted); opacity: .55; }
  .calendar-grid button.selected { border-color: var(--theme-accent); background: var(--theme-accent); color: var(--theme-accent-contrast, #fff); }
  .schedule-help { display: block; margin: 9px 0 0; color: var(--theme-fg-muted); font-size: 11px; line-height: 1.4; }
  .time-heading .quiet-button { display: inline-flex; align-items: center; gap: 4px; }
  .time-range-row { display: grid; grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr) 28px; align-items: center; gap: 6px; margin-top: 8px; }
  .time-range-row input { box-sizing: border-box; width: 100%; height: 32px; min-width: 0; padding: 0 6px; border: 1px solid var(--theme-border); border-radius: 4px; background: var(--theme-bg); color: var(--theme-fg); font: inherit; }
  .time-range-row .quiet-button { display: grid; width: 28px; height: 28px; padding: 0; place-items: center; }
  @media (max-width: 560px) { .schedule-row { grid-template-columns: 38px minmax(110px, 1fr); } .schedule-picker { grid-column: 2; } }
</style>
