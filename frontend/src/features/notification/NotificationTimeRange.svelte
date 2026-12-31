<script lang="ts">
  import { Clock3 } from 'lucide-svelte';
  import type { TimeRange } from './notificationSchedule';

  export let range: TimeRange;
  export let index: number;
  export let errorPrefix: string;
  export let error: string;
  export let onChange: (range: TimeRange) => void;

  const mask = '__:__ -- __:__';
  const offsets = [...mask.matchAll(/__/g)].map((match) => match.index);
  const slots = offsets.flatMap((i) => [i, i + 1]);
  const parts = ['开始小时', '开始分钟', '结束小时', '结束分钟'];
  let input: HTMLInputElement;
  let open = false;

  $: label = `第 ${index + 1} 个时间段`;
  $: value = range.start || range.end ? `${range.start} -- ${range.end}` : '';
  $: digits = (value || mask).replace(/[^0-9_]/g, '');

  function update(next: string, caret?: number) {
    const [h1, m1, h2, m2] = [0, 2, 4, 6].map((i) => next.slice(i, i + 2));
    const start = /\d/.test(next) ? `${h1}:${m1}` : '';
    const end = start ? `${h2}:${m2}` : '';
    input.value = start ? `${start} -- ${end}` : '';
    if (caret !== undefined) {
      const offset = slots[caret] ?? mask.length;
      input.setSelectionRange(offset, offset);
    }
    onChange({ start, end });
  }

  // Overwrite digits in place so editing the start never shifts the end time.
  function edit(event: InputEvent) {
    if (!event.cancelable) return;
    const { inputType, data } = event;
    const backward = inputType === 'deleteContentBackward';
    const remove = backward || inputType === 'deleteContentForward';
    if (!remove && (inputType !== 'insertText' || data?.length !== 1)) return;
    event.preventDefault();
    if (!remove && (!data || !/^\d+$/.test(data))) return;
    let from = slots.filter((pos) => pos < (input.selectionStart ?? 0)).length;
    let to = slots.filter((pos) => pos < (input.selectionEnd ?? 0)).length;
    if (remove && from === to) {
      if (backward) from = Math.max(0, from - 1);
      else to = Math.min(slots.length, to + 1);
    }
    const text = remove ? '' : (data ?? '');
    if (from + text.length > slots.length) return;
    const replacement = text.padEnd(to - from, '_');
    update(
      digits.slice(0, from) +
        replacement +
        digits.slice(from + replacement.length),
      from + text.length
    );
  }

  function readInput() {
    const text = input.value.trim();
    const next = text.replace(/[:\s–-]/g, '');
    if (!/^[0-9_]{0,8}$/.test(next)) {
      input.value = value;
      return;
    }
    update(next.padEnd(8, '_'), next.length);
  }

  function selectDigits() {
    const cursor = input.selectionStart;
    if (!value || cursor === null || cursor !== input.selectionEnd) return;
    // Click a time part to replace it, or the separator to replace the range.
    for (const offset of offsets) {
      if (cursor >= offset && cursor <= offset + 2) {
        input.setSelectionRange(offset, offset + 2);
        return;
      }
    }
    input.select();
  }

  function selectPart(part: number, text: string) {
    const offset = part * 2;
    update(digits.slice(0, offset) + text + digits.slice(offset + 2));
  }

  function closePicker(event: KeyboardEvent) {
    if (open && event.key === 'Escape') {
      event.stopPropagation();
      event.preventDefault();
      open = false;
      input.focus();
    }
  }
</script>

<div
  class="time-range"
  role="group"
  aria-label={label}
  on:focusout={(event) => {
    if (!(
      event.relatedTarget instanceof Node &&
      event.currentTarget.contains(event.relatedTarget)
    ))
      open = false;
  }}
>
  <input
    bind:this={input}
    type="text"
    inputmode="numeric"
    autocomplete="off"
    aria-label={label}
    aria-invalid={Boolean(error)}
    aria-describedby={error
      ? `${errorPrefix}-time-range-error-${index}`
      : undefined}
    placeholder="00:00 -- 00:00"
    {value}
    on:keydown={closePicker}
    on:click={selectDigits}
    on:beforeinput={edit}
    on:input={readInput}
  />
  <button
    type="button"
    class="icon-button"
    aria-label={`选择${label}`}
    aria-expanded={open}
    on:keydown={closePicker}
    on:click={() => (open = !open)}
  >
    <Clock3 size={15} />
  </button>
  {#if open}
    <div class="picker">
      <span>开始</span><span>结束</span>
      {#each parts as part, i}
        <select
          class="compact-scrollbar"
          size={4}
          on:keydown={closePicker}
          aria-label={part}
          value={digits.slice(i * 2, i * 2 + 2)}
          on:change={(event) => selectPart(i, event.currentTarget.value)}
        >
          {#each Array(i % 2 ? 60 : 24) as _, n}
            {@const number = String(n).padStart(2, '0')}
            <option value={number}>{number}</option>
          {/each}
        </select>
      {/each}
    </div>
  {/if}
</div>

<style>
  .time-range {
    position: relative;
    min-width: 0;
  }
  .time-range input {
    min-height: 34px;
    padding: 4px 34px;
    text-align: center;
    font-size: 14px;
    font-variant-numeric: tabular-nums;
    letter-spacing: 0.06em;
  }
  .time-range input[aria-invalid='true'] {
    box-shadow: 0 0 0 1px var(--theme-danger);
  }
  .icon-button {
    position: absolute;
    right: 3px;
    top: 3px;
  }
  .icon-button[aria-expanded='true'] {
    background: var(--theme-bg-accent-soft);
    color: var(--theme-icon-fg);
  }
  .picker {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 4px;
    padding: 6px;
    margin-top: 4px;
    border: 1px solid var(--theme-border);
    border-radius: 6px;
    text-align: center;
    color: var(--theme-fg-muted);
  }
  .picker span {
    grid-column: span 2;
  }
  .picker select {
    padding: 0;
    font-size: 13px;
    text-align: center;
    overscroll-behavior: contain;
  }
  .picker option {
    padding: 5px 0;
  }
  .picker option:checked {
    color: var(--theme-accent-contrast);
    background: var(--theme-action);
  }
  @container (max-width: 300px) {
    .time-range input {
      padding-left: 6px;
      letter-spacing: normal;
    }
  }
  @container (max-width: 200px) {
    .picker {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      padding: 3px;
    }
    .picker span:nth-child(2) {
      grid-row: 3;
    }
    .time-range input {
      font-size: 12px;
      padding-inline: 2px 30px;
    }
  }
  @container (max-width: 138px) {
    .time-range input {
      padding-inline: 2px;
    }
    .time-range .icon-button {
      position: static;
      margin-left: auto;
    }
  }
</style>
