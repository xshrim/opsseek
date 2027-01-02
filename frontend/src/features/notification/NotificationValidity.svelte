<script lang="ts">
  import { tick } from 'svelte';
  import { CalendarDays, X } from 'lucide-svelte';
  import Switch from '../../components/Switch.svelte';
  import NotificationCalendar from './NotificationCalendar.svelte';
  import { dateKey, validityLabel } from './notificationSchedule';

  export let from = '';
  export let until = '';

  let root: HTMLDivElement;
  let trigger: HTMLButtonElement;
  let panel: HTMLDivElement;
  let open = false;
  let focusDate = new Date();
  let start = '';
  let end = '';

  let openEnded = false;
  $: cutoff = openEnded ? '' : end || start;
  $: draft =
    openEnded && !start ? '请选择开始日期' : validityLabel(start, cutoff);
  $: label = open ? draft : validityLabel(from, until);

  async function toggle() {
    if (!open) {
      start = from;
      end = until;
      openEnded = Boolean(from && !until);
      focusDate =
        from || until ? new Date((from || until) + 'T12:00') : new Date();
    }
    open = !open;
    if (open) {
      await tick();
      panel?.scrollIntoView({ block: 'nearest' });
    }
  }

  function selectDate(date: Date) {
    const day = dateKey(date);
    if (openEnded || !start || end) {
      start = day;
      end = '';
    } else if (day < start) {
      end = start;
      start = day;
    } else {
      end = day;
    }
  }

  function outside(event: Event) {
    if (open && event.target instanceof Node && !root.contains(event.target))
      open = false;
  }

  function close() {
    open = false;
    trigger.focus();
  }

  function apply() {
    from = start;
    until = cutoff;
    close();
  }

  function onKey(event: KeyboardEvent) {
    if (open && event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      close();
    }
  }
</script>

<svelte:window
  on:pointerdown={outside}
  on:focusin={outside}
  on:keydown={onKey}
/>
<div class="validity" bind:this={root} role="group" aria-label="规则有效期限">
  <button
    bind:this={trigger}
    type="button"
    class="trigger"
    aria-label="有效期限"
    aria-expanded={open}
    title={label}
    on:click={toggle}
  >
    <CalendarDays size={14} />
    <span class:empty={open ? !start && !cutoff : !from && !until}>{label}</span
    >
  </button>
  {#if from || until}
    <button
      type="button"
      class="icon-button clear"
      aria-label="清除有效期限"
      data-tooltip="恢复长期有效"
      on:click={() => {
        from = '';
        until = '';
        close();
      }}
    >
      <X size={14} />
    </button>
  {/if}
  {#if open}
    <div
      class="period"
      bind:this={panel}
      role="group"
      aria-label="选择有效期限"
    >
      <label class="open-ended">
        不设截止日
        <Switch ariaLabel="不设截止日" bind:checked={openEnded} />
      </label>
      <NotificationCalendar
        bind:focusDate
        period={{ start, end: openEnded ? start : end }}
        onSelect={selectDate}
      />
      <div class="draft" aria-live="polite">
        <strong>{draft}</strong>
        <span
          >{openEnded
            ? '从所选日期当天起生效，之后持续有效'
            : start && !end
              ? '可直接确定，或再选一天组成区间'
              : start && end
                ? '再次点选日期可重新选择'
                : '点选一天设为单日，点选两天设为区间'}</span
        >
      </div>
      <div class="actions">
        <button
          type="button"
          class="quiet-button"
          on:click={() => (focusDate = new Date())}>回到今天</button
        >
        <button type="button" class="secondary" on:click={close}>取消</button>
        <button
          type="button"
          class="primary"
          disabled={!start && !cutoff}
          on:click={apply}>确定</button
        >
      </div>
    </div>
  {/if}
</div>

<style>
  .validity {
    position: relative;
    display: flex;
    align-items: center;
    min-width: 0;
    color: var(--theme-fg);
    background: var(--theme-bg-input);
    border: 1px solid var(--theme-border);
    border-radius: 4px;
  }
  .validity:hover,
  .validity:focus-within {
    border-color: var(--theme-border-focus);
  }
  .trigger {
    flex: 1;
    min-width: 0;
    min-height: 34px;
    display: flex;
    gap: 6px;
    align-items: center;
    padding: 2px 0 2px 8px;
    background: transparent;
    color: inherit;
    text-align: left;
    border: 0;
    font-size: 12px;
    line-height: 15px;
    font-variant-numeric: tabular-nums;
  }
  .trigger :global(svg) {
    flex: none;
  }
  .trigger :global(svg),
  .empty {
    color: var(--theme-fg-muted);
  }
  .trigger span {
    text-wrap: balance;
    word-break: keep-all;
  }
  .clear {
    width: 24px;
    height: 24px;
    margin-right: 2px;
  }
  .period {
    position: absolute;
    z-index: 6;
    top: calc(100% + 5px);
    left: 50%;
    transform: translateX(-50%);
    width: min(300px, 100cqi);
    max-height: calc(100dvh - 100px);
    overflow-y: auto;
    scroll-margin-block: 6px;
    font-variant-numeric: tabular-nums;
    display: grid;
    gap: 6px;
    padding: 10px;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border);
    box-shadow: var(--theme-shadow-soft);
    border-radius: 7px;
  }
  .open-ended {
    display: flex;
    justify-content: space-between;
    align-items: center;
    padding: 2px 0 8px;
    border-bottom: 1px solid var(--theme-divider);
    font-size: 12px;
    cursor: pointer;
  }
  .draft {
    display: grid;
    gap: 3px;
    padding: 8px 0;
    border-top: 1px solid var(--theme-divider);
    text-align: center;
    line-height: 1.5;
  }
  .draft span {
    color: var(--theme-fg-muted);
  }
  .actions .quiet-button {
    margin-right: auto;
    padding-inline: 4px;
    border-radius: 4px;
  }
  .actions {
    display: flex;
    gap: 8px;
    justify-content: flex-end;
  }
  .actions button {
    min-height: 28px;
    height: 28px;
    padding: 0 12px;
    font-size: 12px;
  }
</style>
