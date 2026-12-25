<script lang="ts">
  import { createEventDispatcher, tick } from 'svelte';
  import { CalendarDays, ChevronLeft, ChevronRight } from 'lucide-svelte';
  import {
    presets,
    unitSeconds,
    rangeLabel,
    rangeError,
    type TimeRange,
    type TimeUnit
  } from './timeRange';
  export let value: TimeRange = null;
  export let ariaLabel = '选择时间范围';
  const dispatch = createEventDispatcher<{ change: TimeRange }>();
  let root: HTMLDivElement;
  let trigger: HTMLButtonElement;
  let open = false;
  let popoverStyle = '';
  let mode: 'recent' | 'fixed' = 'recent';
  let count = 1;
  let unit: TimeUnit = '小时';
  let startDay = '',
    endDay = '',
    startTime = '',
    endTime = '';
  let calendarMonth = new Date();
  $: months = [
    calendarMonthData(calendarMonth, 0),
    calendarMonthData(calendarMonth, 1)
  ];
  $: draft =
    mode === 'recent'
      ? ({ mode, count, unit } as const)
      : ({
          mode,
          from: stamp(startDay, startTime),
          to: stamp(endDay, endTime)
        } as const);
  $: error = rangeError(draft);
  $: label = rangeLabel(value);
  function stamp(day: string, time: string) {
    return day + 'T' + (time.length === 5 ? time + ':00' : time);
  }
  function toggle() {
    open = !open;
    if (!open) {
      popoverStyle = '';
      return;
    }
    mode = value?.mode ?? 'recent';
    count = value?.mode === 'recent' ? value.count : 1;
    unit = value?.mode === 'recent' ? value.unit : '小时';
    const today = dateValue(new Date());
    [startDay, startTime] = (
      value?.mode === 'fixed' ? value.from : today + 'T00:00:00'
    ).split('T');
    [endDay, endTime] = (
      value?.mode === 'fixed' ? value.to : today + 'T23:59:59'
    ).split('T');
    showMonth(startDay);
    void positionPopover();
  }
  function showMonth(day: string) {
    if (day) calendarMonth = new Date(day.slice(0, 7) + '-01T12:00:00');
  }
  function close() {
    open = false;
    popoverStyle = '';
    trigger.focus();
  }
  function apply(range: TimeRange) {
    if (range && rangeError(range)) return;
    close();
    dispatch('change', range);
  }
  function outside(event: Event) {
    if (open && !event.composedPath().includes(root)) {
      open = false;
      popoverStyle = '';
    }
  }

  async function positionPopover() {
    await tick();
    if (!open || !root) return;
    const rect = root.getBoundingClientRect();
    const margin = 8;
    const gap = 5;
    const width = Math.min(540, window.innerWidth - margin * 2);
    const left = Math.max(
      margin,
      Math.min(rect.right - width, window.innerWidth - width - margin)
    );
    const below = window.innerHeight - rect.bottom - gap - margin;
    const above = rect.top - gap - margin;
    const openAbove = below < 420 && above > below;
    const vertical = openAbove
      ? `bottom:${Math.round(window.innerHeight - rect.top + gap)}px`
      : `top:${Math.round(rect.bottom + gap)}px`;
    const maxHeight = Math.max(0, Math.min(640, openAbove ? above : below));
    popoverStyle = `position:fixed;inset:auto;${vertical};left:${Math.round(left)}px;width:${Math.round(width)}px;max-height:${Math.round(maxHeight)}px`;
  }

  function handleViewportChange() {
    if (open) void positionPopover();
  }
  function chooseCalendarDate(day: string) {
    mode = 'fixed';
    if (!startDay || endDay) {
      startDay = day;
      endDay = '';
    } else {
      [startDay, endDay] = [startDay, day].sort();
    }
  }
  function dateValue(date: Date) {
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
  }
  function calendarMonthData(calendarMonth: Date, offset: number) {
    const month = new Date(
      calendarMonth.getFullYear(),
      calendarMonth.getMonth() + offset,
      1
    );
    const firstDay = (month.getDay() + 6) % 7;
    const dayCount = new Date(
      month.getFullYear(),
      month.getMonth() + 1,
      0
    ).getDate();
    const days = [
      ...Array.from({ length: firstDay }, () => ''),
      ...Array.from({ length: dayCount }, (_, index) =>
        dateValue(new Date(month.getFullYear(), month.getMonth(), index + 1))
      )
    ];
    while (days.length < 42) days.push('');
    return {
      title: new Intl.DateTimeFormat('zh-CN', {
        year: 'numeric',
        month: 'long'
      }).format(month),
      days
    };
  }
  function shiftCalendarMonth(amount: number) {
    calendarMonth = new Date(
      calendarMonth.getFullYear(),
      calendarMonth.getMonth() + amount,
      1
    );
  }
</script>

<svelte:window
  on:pointerdown={outside}
  on:focusin={outside}
  on:resize={handleViewportChange}
  on:scroll={handleViewportChange}
  on:keydown={(event) => {
    if (open && event.key === 'Escape') close();
  }}
/>
<div class="date-range-control" bind:this={root}>
  <button
    type="button"
    bind:this={trigger}
    class="date-range-trigger"
    class:active={open || value !== null}
    aria-label={ariaLabel}
    aria-expanded={open}
    aria-haspopup="dialog"
    data-tooltip={label}
    on:click={toggle}
  >
    <CalendarDays size={14} /><span>{label}</span>
  </button>
  {#if open}
    <div
      class="date-range-popover"
      role="dialog"
      aria-label={ariaLabel}
      style={popoverStyle}
    >
      <label class="section"
        ><input type="radio" bind:group={mode} value="recent" />最近时间</label
      >
      <div class="presets">
        {#each presets as preset}
          <button
            type="button"
            aria-pressed={mode === 'recent' &&
              unit === preset.unit &&
              count === preset.count}
            on:click={() => apply(preset)}>{rangeLabel(preset)}</button
          >
        {/each}
      </div>
      <div class="custom">
        近
        <input
          aria-label="最近时长"
          type="number"
          min="1"
          step="1"
          bind:value={count}
          on:focus={() => (mode = 'recent')}
          on:input={() => (mode = 'recent')}
          aria-invalid={mode === 'recent' && !!error}
        />
        <select
          aria-label="时间粒度"
          bind:value={unit}
          on:focus={() => (mode = 'recent')}
          on:change={() => (mode = 'recent')}
        >
          {#each Object.keys(unitSeconds) as name}<option value={name}
              >{name}</option
            >{/each}
        </select>
      </div>
      <label class="section fixed"
        ><input type="radio" bind:group={mode} value="fixed" />起止时间
        <small>本地时间</small></label
      >
      <div class="endpoints" on:focusin={() => (mode = 'fixed')}>
        <div>
          <input
            aria-label="开始日期"
            type="date"
            bind:value={startDay}
            on:change={() => showMonth(startDay)}
          /><input
            aria-label="开始时间"
            type="time"
            step="1"
            bind:value={startTime}
          />
        </div>
        至
        <div>
          <input aria-label="结束日期" type="date" bind:value={endDay} /><input
            aria-label="结束时间"
            type="time"
            step="1"
            bind:value={endTime}
          />
        </div>
      </div>
      <div class="date-range-calendars">
        {#each months as month, monthOffset (month.title)}
          <section class="date-range-month" aria-label={month.title}>
            <header>
              {#if monthOffset === 0}
                <button
                  class="date-range-month-nav"
                  type="button"
                  aria-label="上个月"
                  on:click={() => shiftCalendarMonth(-1)}
                  ><ChevronLeft size={14} /></button
                >
              {:else}<span class="date-range-month-nav-spacer"></span>{/if}
              <strong>{month.title}</strong>
              {#if monthOffset === 1}
                <button
                  class="date-range-month-nav"
                  type="button"
                  aria-label="下个月"
                  on:click={() => shiftCalendarMonth(1)}
                  ><ChevronRight size={14} /></button
                >
              {:else}<span class="date-range-month-nav-spacer"></span>{/if}
            </header>
            <div class="date-range-weekdays" aria-hidden="true">
              {#each ['一', '二', '三', '四', '五', '六', '日'] as weekday}
                <span>{weekday}</span>
              {/each}
            </div>
            <div class="date-range-days">
              {#each month.days as day, dayIndex (`${monthOffset}-${dayIndex}`)}
                {#if day}
                  <button
                    type="button"
                    class:range={mode === 'fixed' &&
                      day >= startDay &&
                      day <= endDay}
                    class:selected={mode === 'fixed' &&
                      (day === startDay || day === endDay)}
                    aria-pressed={mode === 'fixed' &&
                      (day === startDay || day === endDay)}
                    aria-label={day}
                    on:click={() => chooseCalendarDate(day)}
                    >{day.slice(-2)}</button
                  >
                {:else}<span></span>{/if}
              {/each}
            </div>
          </section>
        {/each}
      </div>

      <div class="date-range-actions">
        <button
          type="button"
          class="date-range-clear"
          on:click={() => apply(null)}>清除范围</button
        >
        <span role="status">{error}</span>
        <button type="button" class="date-range-clear" on:click={close}
          >取消</button
        >
        <button
          type="button"
          class="date-range-apply"
          disabled={!!error}
          on:click={() => apply(draft)}>应用</button
        >
      </div>
    </div>
  {/if}
</div>

<style>
  .date-range-control {
    position: relative;
    flex: 0 0 288px;
    max-width: 100%;
  }
  .date-range-trigger {
    display: inline-flex;
    width: 100%;
    height: 29px;
    align-items: center;
    gap: 6px;
    padding: 0 7px;
    color: var(--theme-fg-muted);
    background: var(--theme-bg-surface);
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    cursor: pointer;
    font-size: 11px;
    white-space: nowrap;
  }
  .date-range-trigger:hover,
  .date-range-trigger.active {
    color: var(--theme-fg);
    border-color: var(--theme-action);
  }
  .date-range-trigger span {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .date-range-popover {
    position: fixed;
    z-index: 20;
    top: calc(100% + 5px);
    right: 0;
    display: grid;
    width: min(540px, calc(100vw - 48px));
    max-height: min(640px, 70dvh);
    overflow: auto;
    box-sizing: border-box;
    gap: 9px;
    padding: 13px;
    background: var(--theme-bg-surface);
    border: 1px solid var(--theme-border);
    border-radius: 7px;
    box-shadow: var(--theme-shadow);
  }
  .date-range-calendars {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 15px;
  }
  .date-range-month {
    min-width: 0;
  }
  .date-range-month > header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    min-height: 24px;
    margin-bottom: 5px;
    color: var(--theme-fg);
    font-size: 11px;
  }
  .date-range-month-nav,
  .date-range-month-nav-spacer {
    display: grid;
    width: 26px;
    height: 26px;
    flex: 0 0 26px;
    place-items: center;
  }
  .date-range-month-nav {
    color: var(--theme-fg-muted);
    background: transparent;
    border: 0;
    border-radius: 4px;
    cursor: pointer;
  }
  .date-range-month-nav:hover {
    color: var(--theme-fg);
    background: var(--theme-bg-hover);
  }
  .date-range-weekdays,
  .date-range-days {
    display: grid;
    grid-template-columns: repeat(7, minmax(0, 1fr));
    gap: 2px;
  }
  .date-range-weekdays {
    margin-bottom: 3px;
  }
  .date-range-weekdays span {
    display: grid;
    height: 18px;
    place-items: center;
    color: var(--theme-fg-subtle);
    font-size: 9px;
  }
  .date-range-days button,
  .date-range-days > span {
    display: grid;
    min-width: 0;
    height: 25px;
    place-items: center;
    border: 0;
    border-radius: 4px;
    font-size: 10px;
    font-variant-numeric: tabular-nums;
  }
  .date-range-days button {
    color: var(--theme-fg);
    background: transparent;
    cursor: pointer;
  }
  .date-range-days button:hover,
  .date-range-days button.range {
    background: var(--theme-bg-selected);
  }
  .date-range-days button.selected {
    color: var(--theme-accent-contrast);
    background: var(--theme-action);
    font-weight: 650;
  }
  .date-range-days button:focus-visible {
    outline: 2px solid var(--theme-border-focus);
    outline-offset: 1px;
  }
  .date-range-actions {
    display: flex;
    justify-content: flex-end;
    gap: 6px;
    padding-top: 2px;
  }
  .date-range-actions button {
    min-height: 27px;
    padding: 0 9px;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    font-size: 10px;
    cursor: pointer;
  }
  .date-range-clear {
    color: var(--theme-fg-muted);
    background: var(--theme-bg-surface);
  }
  .date-range-apply {
    color: var(--theme-accent-contrast);
    background: var(--theme-action);
    border-color: var(--theme-action);
  }

  .date-range-trigger span {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    text-align: left;
    line-height: 1.1;
  }
  .date-range-trigger :global(svg) {
    flex-shrink: 0;
  }
  .date-range-popover {
    font-size: 12px;
    color: var(--theme-fg);
  }
  .section,
  .custom,
  .endpoints,
  .endpoints div {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .section {
    font-weight: 600;
    cursor: pointer;
    width: max-content;
  }
  .section input {
    width: 14px;
    height: 14px;
    min-height: 0;
    margin: 0;
    accent-color: var(--theme-action);
  }
  .fixed {
    width: 100%;
    border-top: 1px solid var(--theme-border);
    padding-top: 10px;
  }
  .fixed small {
    margin-left: auto;
    color: var(--theme-fg-muted);
    font-weight: 400;
  }
  .presets {
    display: grid;
    grid-template-columns: repeat(6, 1fr);
    gap: 5px;
  }
  .presets button,
  .custom input,
  .custom select,
  .endpoints div {
    min-width: 0;
    min-height: 28px;
    height: 28px;
    background: var(--theme-bg-input);
    color: var(--theme-fg);
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    font-size: 11px;
    padding: 0 5px;
  }
  .presets button {
    cursor: pointer;
    white-space: nowrap;
  }
  .presets button:hover,
  .presets button[aria-pressed='true'] {
    background: var(--theme-bg-selected);
    color: var(--theme-action);
    border-color: var(--theme-action);
  }
  .custom input,
  .custom select {
    width: 85px;
  }
  .endpoints div {
    flex: 1;
    gap: 2px;
  }
  .endpoints input {
    padding: 0;
    min-width: 0;
    min-height: 0;
    height: 24px;
    width: 50%;
    font-size: 11px;
    color: var(--theme-fg);
    background: transparent;
    border: 0;
  }
  .endpoints div:focus-within,
  .custom input:focus,
  .custom select:focus {
    border-color: var(--theme-action);
  }
  .date-range-actions {
    align-items: center;
    border-top: 1px solid var(--theme-border);
    padding-top: 10px;
  }
  .date-range-actions span {
    margin-right: auto;
    font-size: 11px;
    color: var(--theme-danger);
  }
  .date-range-apply:disabled {
    opacity: 0.5;
    cursor: default;
  }
  @media (max-width: 600px) {
    .date-range-trigger span {
      white-space: normal;
      text-wrap: balance;
    }
    .presets {
      grid-template-columns: repeat(3, 1fr);
    }
    .endpoints {
      display: grid;
      grid-template-columns: 1fr;
      text-align: center;
    }
    .date-range-calendars {
      grid-template-columns: 1fr;
    }
  }
</style>
