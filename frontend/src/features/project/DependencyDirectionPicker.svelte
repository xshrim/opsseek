<script lang="ts">
  import { ArrowLeft, ArrowRight, ArrowLeftRight } from 'lucide-svelte';
  import type { DependencyDirection } from '../../lib/api';

  export let source: string;
  export let target: string;
  export let value: DependencyDirection;
  export let disabled = false;

  const choices = [
    { value: 'reverse', label: '左箭头', icon: ArrowLeft },
    { value: 'forward', label: '右箭头', icon: ArrowRight },
    { value: 'both', label: '双向箭头', icon: ArrowLeftRight }
  ] as const;
</script>

<div class="direction-picker" role="group" aria-label="依赖方向">
  <span data-tooltip={source}>{source}</span>
  <div class="directions">
    {#each choices as choice}
      <button
        type="button"
        {disabled}
        aria-label={choice.label}
        aria-pressed={value === choice.value}
        data-tooltip={choice.value === 'both'
          ? '双方相互依赖'
          : choice.value === 'forward'
            ? `${source} 依赖 ${target}`
            : `${target} 依赖 ${source}`}
        on:click={() => (value = choice.value)}
      >
        <svelte:component this={choice.icon} size={16} />
      </button>
    {/each}
  </div>
  <span data-tooltip={target}>{target}</span>
</div>

<style>
  .direction-picker {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
    gap: 8px;
    align-items: center;
    font-size: 12px;
  }
  span {
    overflow-wrap: anywhere;
  }
  span:first-child {
    text-align: right;
  }
  .directions {
    display: flex;
    border: 1px solid var(--theme-border-strong);
    border-radius: 4px;
    overflow: hidden;
  }
  button {
    display: grid;
    place-items: center;
    width: 30px;
    height: 30px;
    padding: 0;
    background: transparent;
    border: 0;
    color: var(--theme-fg-muted);
  }
  button:hover,
  button[aria-pressed='true'] {
    color: var(--theme-action);
    background: var(--theme-bg-selected);
  }
  button[aria-pressed='true'] {
    box-shadow: inset 0 -2px currentColor;
  }
</style>
