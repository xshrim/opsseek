<script lang="ts">
  import { tick } from 'svelte';
  import {
    ChevronLeft,
    ChevronRight,
    ChevronsLeft,
    ChevronsRight
  } from 'lucide-svelte';
  import { calendarDays, dateKey, moveDate } from './notificationSchedule';

  export let focusDate: Date;
  export let selected = new Set<string>();
  export let period: { start: string; end: string } | undefined = undefined;
  export let onSelect: (date: Date, shift: boolean) => void;

  const today = dateKey(new Date());
  const offsets: Record<string, number> = {
    ArrowLeft: -1,
    ArrowRight: 1,
    ArrowUp: -7,
    ArrowDown: 7
  };
  let calendar: HTMLDivElement;
  let preview = '';
  $: year = focusDate.getFullYear();
  $: month = focusDate.getMonth();
  $: first = period?.start || '';
  $: last = period?.end || preview;
  $: focusKey = dateKey(focusDate);
  $: dates = calendarDays(focusDate);

  function changeMonth(offset: number) {
    const date = new Date(focusDate);
    date.setMonth(date.getMonth() + offset, 1);
    focusDate = date;
    preview = '';
  }

  async function focusCell() {
    await tick();
    calendar?.querySelector<HTMLButtonElement>('[tabindex="0"]')?.focus();
  }

  async function navigateCalendar(event: KeyboardEvent, date: Date) {
    const offset = offsets[event.key];
    if (!offset) return;
    event.preventDefault();
    const next = moveDate(date, offset);
    if (next.getFullYear() < 1 || next.getFullYear() > 9999) return;
    focusDate = next;
    await focusCell();
    preview = dateKey(next);
  }
</script>

<div class="month">
  {#if period}
    <button
      type="button"
      class="icon-button"
      aria-label="上一年"
      disabled={year === 1}
      on:click={() => changeMonth(-12)}><ChevronsLeft size={15} /></button
    >
  {/if}
  <button
    type="button"
    class="icon-button"
    aria-label="上个月"
    disabled={year === 1 && month === 0}
    on:click={() => changeMonth(-1)}><ChevronLeft size={15} /></button
  >
  <strong aria-live="polite">{year} 年 {month + 1} 月</strong>
  <button
    type="button"
    class="icon-button"
    aria-label="下个月"
    disabled={year === 9999 && month === 11}
    on:click={() => changeMonth(1)}><ChevronRight size={15} /></button
  >
  {#if period}
    <button
      type="button"
      class="icon-button"
      aria-label="下一年"
      disabled={year === 9999}
      on:click={() => changeMonth(12)}><ChevronsRight size={15} /></button
    >
  {/if}
</div>
<div class="days" class:period={!!period} bind:this={calendar}>
  {#each ['一', '二', '三', '四', '五', '六', '日'] as day}<span>{day}</span
    >{/each}
  {#each dates as date}
    {@const key = dateKey(date)}
    {@const chosen = period
      ? key === first || key === period.end
      : selected.has(key)}
    {@const between =
      first &&
      last &&
      ((first < key && key < last) || (last < key && key < first))}
    <button
      type="button"
      class:outside={date.getMonth() !== month}
      class:chosen
      class:between={!!between}
      disabled={date.getFullYear() < 1 || date.getFullYear() > 9999}
      aria-label={key}
      aria-current={key === today ? 'date' : undefined}
      aria-pressed={chosen || Boolean(between && period?.end)}
      tabindex={key === focusKey ? 0 : -1}
      on:keydown={(event) => navigateCalendar(event, date)}
      on:pointerenter={() => (preview = key)}
      on:pointerleave={() => (preview = '')}
      on:blur={() => (preview = '')}
      on:click={(event) => {
        preview = '';
        focusDate = date;
        onSelect(date, event.shiftKey);
        if (date.getMonth() !== month) void focusCell();
      }}>{date.getDate()}</button
    >
  {/each}
</div>

<style>
  .month {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 4px;
    color: var(--theme-fg);
  }
  .month strong {
    flex: 1;
    text-align: center;
  }
  .month button:enabled:hover {
    color: var(--theme-fg-strong);
    background: var(--theme-bg-accent-soft);
  }
  .days {
    display: grid;
    grid-template-columns: repeat(7, minmax(0, 1fr));
    gap: 2px;
    text-align: center;
  }
  .days span {
    line-height: 26px;
    color: var(--theme-fg-muted);
  }
  .days button {
    background: transparent;
    color: var(--theme-fg);
    border: 1px solid transparent;
    border-radius: 4px;
    padding: 0;
    min-height: 28px;
  }
  .days button.outside {
    color: var(--theme-fg-subtle);
  }
  .days.period {
    column-gap: 0;
    row-gap: 3px;
  }
  .days.period button {
    min-height: 30px;
  }
  .days button.between {
    background: var(--theme-bg-selected);
    color: var(--theme-fg-strong);
    border-radius: 0;
  }
  .days button:enabled:hover {
    background: var(--theme-bg-accent-soft);
    color: var(--theme-fg-strong);
    border-color: var(--theme-border-focus);
  }
  .days button[aria-current] {
    border-color: var(--theme-border-focus);
    font-weight: 700;
  }
  .days button.chosen,
  .days button.chosen:enabled:hover {
    border-color: var(--theme-action);
    color: var(--theme-accent-contrast);
    background: var(--theme-action);
  }
  button:focus-visible {
    outline: 2px solid var(--theme-action);
    outline-offset: 1px;
  }
  @container (max-width:210px) {
    .days,
    .month {
      min-width: 174px;
    }
  }
</style>
