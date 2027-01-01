<script lang="ts">
  import Icon from '@iconify/svelte';
  import { icons as lucideIcons } from 'lucide-svelte';
  import { iconifyIconForValue } from '../lib/iconifyIcons';

  export let value = '';
  export let size = 18;

  let LucideIcon: typeof lucideIcons.AArrowDown | undefined;
  $: iconifyIcon = iconifyIconForValue(value);
  $: lucideName = value.startsWith('lucide:')
    ? value.slice('lucide:'.length)
    : '';
  $: LucideIcon = lucideIcons[
    lucideName as keyof typeof lucideIcons
  ] as typeof lucideIcons.AArrowDown;
</script>

{#if /^signal:[1-5]$/.test(value)}
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="currentColor"
    aria-hidden="true"
  >
    {#each [1, 2, 3, 4, 5] as bar}
      <rect
        x={1 + (bar - 1) * 4.75}
        y={21 - bar * 3.7}
        width="3"
        height={bar * 3.7}
        rx="1.25"
        opacity={bar <= Number(value.slice(-1)) ? 1 : 0.2}
      />
    {/each}
  </svg>
{:else if value.startsWith('data:image/')}
  <img src={value} alt="" width={size} height={size} />
{:else if iconifyIcon}
  <span class="iconify-icon" aria-hidden="true">
    {#if iconifyIcon.source === 'simple-icons'}
      <svg width={size} height={size} viewBox="0 0 24 24" fill="currentColor">
        <path d={iconifyIcon.icon.path} />
      </svg>
    {:else}
      <Icon icon={iconifyIcon.icon} width={size} height={size} />
    {/if}
  </span>
{:else if LucideIcon}
  <svelte:component
    this={LucideIcon}
    {size}
    strokeWidth={1.8}
    aria-hidden="true"
  />
{:else}
  <span aria-hidden="true">{value ? value.slice(0, 1) : '◇'}</span>
{/if}

<style>
  img,
  .iconify-icon {
    display: inline-flex;
    line-height: 0;
  }

  img {
    object-fit: contain;
    border-radius: 3px;
  }
</style>
