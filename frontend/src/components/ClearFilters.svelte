<script lang="ts">
  import { X } from 'lucide-svelte';
  export let active: boolean;
  export let onClear: () => void;
</script>

<button
  class="clear-filter"
  class:inactive={!active}
  type="button"
  disabled={!active}
  aria-hidden={!active}
  on:click={onClear}><X size={13} />清除</button
>

<style>
  .clear-filter {
    display: inline-flex;
    flex: 0 0 52px;
    justify-content: center;
    align-items: center;
    gap: 4px;
    min-height: 29px;
    padding: 0 5px;
    border: 0;
    background: transparent;
    color: var(--theme-fg-muted);
    font-size: 11px;
    white-space: nowrap;
  }
  .clear-filter.inactive {
    visibility: hidden;
  }
</style>
