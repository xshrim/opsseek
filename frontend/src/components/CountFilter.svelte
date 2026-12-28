<script lang="ts">
  export let ariaLabel: string;
  export let options: string[];
  export let labels: Record<string, string> = {};
  export let counts: Record<string, number> | undefined = undefined;
  export let selected: string[];
  export let onChange: (values: string[]) => void;

  function toggle(value: string) {
    onChange(
      selected.includes(value)
        ? selected.filter((item) => item !== value)
        : [...selected, value]
    );
  }
</script>

<div class="count-filter" role="group" aria-label={ariaLabel}>
  {#each options as value (value)}
    <button
      type="button"
      class:active={selected.includes(value)}
      aria-pressed={selected.includes(value)}
      on:click={() => toggle(value)}
    >
      {labels[value] ?? value}{#if counts}<span>{counts[value] ?? 0}</span>{/if}
    </button>
  {/each}
</div>

<style>
  .count-filter {
    display: inline-flex;
    width: fit-content;
    max-width: 100%;
    overflow-x: auto;
    padding: 3px;
    gap: 3px;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
    background: var(--theme-bg-subtle);
    flex: 0 0 auto;
  }
  .count-filter button {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    min-height: 29px;
    padding: 0 var(--count-filter-padding, 9px);
    border: 0;
    border-radius: 3px;
    background: transparent;
    color: var(--theme-fg-muted);
    font-size: 11px;
    white-space: nowrap;
    cursor: pointer;
  }
  .count-filter button.active {
    color: var(--theme-accent-contrast);
    background: var(--color-primary);
  }
  .count-filter button span {
    color: var(--theme-fg-subtle);
    font-size: 10px;
  }
  .count-filter button.active span {
    color: inherit;
    opacity: 0.78;
  }
</style>
