<script lang="ts">
  import { tick } from 'svelte';
  import type { NotificationSchedule } from '../../lib/api';
  import NotificationCalendar from './NotificationCalendar.svelte';
  import NotificationTimeRange from './NotificationTimeRange.svelte';
  import {
    CalendarDays,
    Check,
    Clock3,
    Globe2,
    Moon,
    Plus,
    Trash2,
    X
  } from 'lucide-svelte';
  import {
    dateKey,
    dateModes,
    dateSummary,
    maxRanges,
    numberedDays,
    toggleDay,
    weekdays,
    weekend,
    workdays,
    presets,
    rangeError,
    scheduleInvalid,
    scheduleSummary,
    scheduleTracks,
    timeModeFor,
    toggleDate,
    type DateMode,
    type TimeMode,
    type TimeRange
  } from './notificationSchedule';

  export let schedule: NotificationSchedule;
  export let exception = false;

  const timeModes: { value: TimeMode; label: string }[] = [
    { value: 'all', label: '全天' },
    { value: 'day', label: '日间' },
    { value: 'night', label: '夜间' },
    { value: 'custom', label: '自定义' }
  ];
  const today = dateKey(new Date());
  let focusDate = new Date((schedule.dates[0] || today) + 'T00:00');
  let anchor: Date | undefined;
  let dateDraft = schedule.dates;
  let weekDraft = exception ? weekend : workdays;
  let monthDraft: number[] = [];
  $: specific = schedule.days.includes('specific_date');
  $: weekly =
    !specific &&
    schedule.days.some((day) =>
      ['weekly', 'workday', 'non_workday'].includes(day)
    );
  $: monthly = schedule.days.includes('monthly');
  $: selectedNumbers = numberedDays(schedule.days, schedule.day_numbers);
  $: dateMode = specific
    ? 'specific_date'
    : weekly
      ? 'weekly'
      : monthly
        ? 'monthly'
        : 'everyday';
  $: errorPrefix = exception ? 'exception' : 'active';
  let timeMode = timeModeFor(schedule.ranges);
  let rangeList: HTMLDivElement;
  let customDraft: TimeRange[] = [];

  $: selected = new Set(schedule.dates);
  $: invalid = scheduleInvalid(schedule);
  $: overnight = schedule.ranges.some(
    (range) => !rangeError(range) && range.start > range.end
  );

  function chooseDate(mode: DateMode) {
    if (specific) dateDraft = schedule.dates;
    if (weekly) weekDraft = selectedNumbers;
    if (monthly) monthDraft = selectedNumbers;
    schedule.days = [mode];
    schedule.dates = mode === 'specific_date' ? dateDraft : [];
    schedule.day_numbers =
      mode === 'weekly' ? weekDraft : mode === 'monthly' ? monthDraft : [];
    anchor = undefined;
  }

  function setNumbers(numbers: number[]) {
    schedule.days = [weekly ? 'weekly' : 'monthly'];
    schedule.day_numbers = numbers;
  }

  function selectDate(date: Date, shift: boolean) {
    schedule.dates = toggleDate(
      schedule.dates,
      date,
      shift ? anchor : undefined
    );
    if (!shift || !anchor)
      anchor = schedule.dates.includes(dateKey(date)) ? date : undefined;
  }

  function chooseTime(mode: TimeMode) {
    if (timeMode === mode) return;
    if (timeMode === 'custom') customDraft = schedule.ranges;
    timeMode = mode;
    if (mode !== 'custom') {
      schedule.ranges = presets[mode];
    } else if (customDraft.length) {
      schedule.ranges = customDraft;
    } else if (!schedule.ranges.length) {
      schedule.ranges = [{ start: '09:00', end: '18:00' }];
    }
  }

  async function addRange() {
    schedule.ranges = [...schedule.ranges, { start: '', end: '' }];
    await tick();
    rangeList
      .querySelector<HTMLInputElement>('.range:last-of-type input')
      ?.focus();
  }
</script>

<div class="schedule" class:exception>
  <div class="choices">
    <div class="selection">
      <div class="mode">
        <span class="label"><CalendarDays size={15} />日期</span>
        <div class="segmented-control" role="group" aria-label="日期模式">
          {#each dateModes as option}
            <button
              type="button"
              class:active={dateMode === option.value}
              aria-pressed={dateMode === option.value}
              on:click={() => chooseDate(option.value)}>{option.label}</button
            >
          {/each}
        </div>
      </div>
      {#if weekly || monthly}
        <div class="recurrence">
          <div
            class="recurrence-days"
            role="group"
            aria-label={weekly ? '选择星期' : '选择每月日期'}
          >
            {#each Array(weekly ? 7 : 31) as _, i}
              {@const day = i + 1}
              <button
                type="button"
                class:chosen={selectedNumbers.includes(day)}
                aria-label={weekly ? weekdays[i] : `${day} 日`}
                aria-pressed={selectedNumbers.includes(day)}
                on:click={() => setNumbers(toggleDay(selectedNumbers, day))}
                >{weekly ? weekdays[i] : day}</button
              >
            {/each}
          </div>
          <div class="shortcuts">
            {#if weekly}
              <button
                type="button"
                class="quiet-button"
                on:click={() => setNumbers(workdays)}>工作日</button
              >
              <button
                type="button"
                class="quiet-button"
                on:click={() => setNumbers(weekend)}>周末</button
              >
            {:else}
              <small>当月没有的日期自动跳过</small>
            {/if}
            <button
              type="button"
              class="quiet-button"
              on:click={() =>
                setNumbers(
                  Array.from({ length: weekly ? 7 : 31 }, (_, i) => i + 1)
                )}>全选</button
            >
            <button
              type="button"
              class="quiet-button"
              disabled={!selectedNumbers.length}
              on:click={() => setNumbers([])}>清空</button
            >
          </div>
        </div>
      {:else if specific}
        {#if schedule.days.length > 1}
          <small
            >此旧规则同时包含{dateSummary({
              ...schedule,
              days: schedule.days.filter((d) => d !== 'specific_date')
            })}。重新选择日期模式可替换原组合。</small
          >
        {/if}
        <div class="calendar-panel">
          <div class="calendar">
            <NotificationCalendar
              bind:focusDate
              {selected}
              onSelect={selectDate}
            />
          </div>
          <div class="dates">
            <div class="date-count">
              <strong>已选 {schedule.dates.length} 天</strong>
              <button
                class="quiet-button"
                type="button"
                disabled={!schedule.dates.length}
                on:click={() => {
                  schedule.dates = [];
                  anchor = undefined;
                }}>清空</button
              >
            </div>
            <small>单击可多选，按住 Shift 再单击可连续选择。</small>
            <div class="date-list compact-scrollbar">
              {#each schedule.dates as key (key)}
                <button
                  type="button"
                  class="theme-selected"
                  aria-label={`移除日期 ${key}`}
                  on:click={() => {
                    schedule.dates = schedule.dates.filter(
                      (value) => value !== key
                    );
                    anchor = undefined;
                  }}
                >
                  {key}<X size={12} />
                </button>
              {/each}
            </div>
          </div>
        </div>
      {/if}
    </div>
    <div class="selection">
      <div class="mode">
        <span class="label"><Clock3 size={15} />时间</span>
        <div class="segmented-control" role="group" aria-label="时间模式">
          {#each timeModes as option}
            <button
              type="button"
              class:active={timeMode === option.value}
              aria-pressed={timeMode === option.value}
              on:click={() => chooseTime(option.value)}>{option.label}</button
            >
          {/each}
        </div>
      </div>
      {#if timeMode === 'custom'}
        <div class="ranges" bind:this={rangeList}>
          {#each schedule.ranges as range, index}
            {@const error = rangeError(range)}
            <div class="range">
              <NotificationTimeRange
                {index}
                {errorPrefix}
                {range}
                {error}
                onChange={(next) =>
                  (schedule.ranges = schedule.ranges.map((item, i) =>
                    i === index ? next : item
                  ))}
              />
              {#if schedule.ranges.length > 1}
                <button
                  class="icon-button delete-action"
                  type="button"
                  aria-label={`移除第 ${index + 1} 个时间段`}
                  on:click={() =>
                    (schedule.ranges = schedule.ranges.filter(
                      (_, i) => i !== index
                    ))}><Trash2 size={15} /></button
                >
              {/if}
              {#if error}<small
                  id={`${errorPrefix}-time-range-error-${index}`}
                  role="alert">{error}</small
                >{/if}
            </div>
          {/each}
          <button
            type="button"
            class="quiet-button add"
            disabled={schedule.ranges.length >= maxRanges ||
              schedule.ranges.some(rangeError)}
            on:click={addRange}
          >
            <Plus size={14} />添加时段
          </button>
        </div>
      {/if}
      {#if (dateMode !== 'everyday' || timeMode !== 'all') && !schedule.ranges.some(rangeError)}
        <div class="timeline" aria-hidden="true">
          {#each scheduleTracks(schedule.ranges) as track}
            <span>{track.label}</span>
            <div class="track">
              {#each track.spans as span}
                <i style:left={span.left} style:width={span.width}></i>
              {/each}
            </div>
          {/each}
          <div class="hours">
            {#each ['00', '06', '12', '18', '24'] as hour}<span>{hour}</span
              >{/each}
          </div>
        </div>
      {/if}
      {#if overnight}
        <small class="overnight"
          ><Moon size={13} />跨夜时段按开始日期生效，延续至次日。</small
        >
      {/if}
    </div>
  </div>
  <div class="summary">
    <span role="status" class:invalid>
      {#if specific && !schedule.dates.length}
        请在日历中选择至少一天
      {:else if (weekly || monthly) && !selectedNumbers.length}
        请至少选择一天
      {:else if invalid}
        请检查自定义时段
      {:else}
        <Check size={15} />{exception ? '不发送 · ' : ''}{scheduleSummary(
          schedule
        )}
      {/if}
    </span>
    <span><Globe2 size={13} />运行环境时区</span>
  </div>
</div>

<style>
  .schedule {
    container-type: inline-size;
    font-size: 12px;
    color: var(--theme-fg);
    font-variant-numeric: tabular-nums;
  }
  .schedule.exception {
    margin-top: 12px;
  }
  .choices {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: clamp(8px, 3cqi, 24px);
    align-items: start;
  }
  .selection {
    container-type: inline-size;
  }
  .selection,
  .ranges,
  .recurrence {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 10px;
    min-width: 0;
  }
  .mode,
  .label,
  .summary,
  .summary span,
  .date-count,
  .overnight,
  .add,
  .date-list button {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .mode {
    gap: 12px;
  }
  .label {
    font-weight: 600;
  }
  .mode .segmented-control {
    margin: 0;
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr)) minmax(max-content, 1.2fr);
    flex: 1;
  }
  .mode button {
    justify-content: center;
    padding: 0 6px;
    min-height: 30px;
  }
  .mode button:hover,
  .overnight :global(svg),
  .summary span:first-child :global(svg) {
    color: var(--theme-icon-fg);
  }
  .schedule button:focus-visible {
    outline: 2px solid var(--theme-focus);
    outline-offset: 1px;
  }
  .summary,
  .date-count {
    justify-content: space-between;
  }
  .summary {
    border-top: 1px solid var(--theme-divider);
    padding-top: 10px;
    margin-top: 12px;
    flex-wrap: wrap;
    color: var(--theme-fg-muted);
  }
  .summary span:first-child {
    overflow-wrap: anywhere;
    color: var(--theme-fg);
    font-weight: 500;
  }
  .summary span:first-child.invalid,
  .range small {
    color: var(--theme-danger);
  }
  .summary :global(svg) {
    flex-shrink: 0;
  }
  small {
    color: var(--theme-fg-muted);
    font-size: 12px;
    line-height: 1.5;
  }
  .timeline {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 4px 10px;
    align-items: center;
    color: var(--theme-fg-muted);
    font-size: 11px;
  }
  .track {
    position: relative;
    height: 7px;
    border-radius: 3px;
    background: var(--theme-border);
    overflow: hidden;
  }
  .track i {
    position: absolute;
    height: 100%;
    background: var(--theme-action);
    min-width: 1px;
  }
  .hours {
    grid-column: 2;
    display: flex;
    justify-content: space-between;
  }
  .recurrence {
    gap: 6px;
  }
  .shortcuts {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 4px;
  }
  .shortcuts small {
    margin-right: auto;
  }
  .calendar-panel {
    display: grid;
    grid-template-columns: minmax(220px, 1.65fr) minmax(120px, 1fr);
    gap: 14px;
  }
  .calendar {
    padding: 6px;
    border-radius: 6px;
    border: 1px solid var(--theme-border);
  }
  .recurrence-days {
    display: grid;
    grid-template-columns: repeat(7, minmax(0, 1fr));
    gap: 5px;
  }
  .recurrence-days button {
    color: var(--theme-fg);
    border: 1px solid var(--theme-border);
    border-radius: 4px;
    padding: 0;
    min-height: 32px;
    font-size: 12px;
    background: var(--theme-bg-raised);
  }
  .recurrence-days button:hover {
    background: var(--theme-bg-hover);
    border-color: var(--theme-border-focus);
  }
  .recurrence-days button.chosen {
    border-color: var(--theme-action);
    color: var(--theme-accent-contrast);
    background: var(--theme-action);
  }
  .date-list {
    display: flex;
    flex-wrap: wrap;
    margin-top: 8px;
    gap: 6px;
    max-height: 166px;
    overflow: auto;
  }
  .date-list button {
    border: 0;
    padding: 5px 8px;
    border-radius: 4px;
  }
  .range {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 8px;
    align-items: start;
  }
  .range .icon-button {
    margin-top: 3px;
  }
  .range small {
    grid-column: 1/-1;
    justify-self: start;
    background: var(--theme-bg-danger-soft);
    border-radius: 4px;
    padding: 3px 8px;
  }
  .add {
    justify-self: start;
  }
  @container (max-width: 375px) {
    .mode {
      flex-direction: column;
      align-items: stretch;
      gap: 6px;
    }
    .calendar-panel {
      grid-template-columns: minmax(0, 1fr);
      gap: 6px;
    }
    .range {
      gap: 4px;
    }
  }
  @container (max-width: 260px) {
    .recurrence-days {
      gap: 3px;
    }
  }
  @container (max-width: 210px) {
    .mode .segmented-control {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .mode button {
      padding-inline: 0;
    }
    .recurrence-days {
      grid-template-columns: repeat(auto-fit, minmax(32px, 1fr));
    }
    .calendar {
      padding: 3px;
      overflow-x: auto;
    }
    .range {
      grid-template-columns: minmax(0, 1fr);
    }
    .range .icon-button {
      justify-self: end;
      margin: 0;
    }
    .date-count {
      flex-wrap: wrap;
    }
    .timeline {
      gap: 4px;
    }
  }
</style>
