<script lang="ts">
  import { getContext } from 'svelte';
  import {
    pageSizeOptions,
    pageSizePreference,
    paginationPreferencesContext,
    type PaginationPreferencesContext
  } from '../lib/paginationPreferences';

  export let page = 1;
  export let total = 0;
  export let hasMore: boolean | undefined = undefined;
  export let busy = false;
  export let onPageChange: (page: number) => void = () => {};
  const preferences = getContext<PaginationPreferencesContext | undefined>(
    paginationPreferencesContext
  );
  $: pageSize = $pageSizePreference;
  $: pageCount = Math.max(1, Math.ceil(total / pageSize));
  $: currentPage =
    hasMore !== undefined ? page : Math.min(Math.max(1, page), pageCount);

  async function changePageSize(event: Event) {
    const input = event.currentTarget as HTMLSelectElement;
    const nextSize = Number(input.value);
    const saved = preferences
      ? await preferences.savePageSize(nextSize)
      : (pageSizePreference.set(nextSize), true);
    if (saved) onPageChange(1);
    else input.value = String(pageSize);
  }
</script>

<nav class="pagination" aria-label="分页">
  <button
    type="button"
    disabled={busy || currentPage <= 1}
    on:click={() => onPageChange(currentPage - 1)}>上一页</button
  >
  {#if hasMore === undefined}<span
      >第 {currentPage} / {pageCount} 页 · 共 {total} 项</span
    >{:else}<span>第 {currentPage} 页</span>{/if}
  <label class="page-size-control">
    <span>每页</span>
    <select
      aria-label="每页显示条目数"
      disabled={busy}
      value={pageSize}
      on:change={changePageSize}
    >
      {#each pageSizeOptions as size}
        <option value={size}>{size} 条</option>
      {/each}
    </select>
  </label>
  <button
    type="button"
    disabled={busy || !(hasMore ?? currentPage < pageCount)}
    on:click={() => onPageChange(currentPage + 1)}>下一页</button
  >
</nav>

<style>
  .pagination {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 10px;
    min-height: 46px;
    padding: 8px 14px;
    color: var(--theme-fg-muted);
    font-size: 11px;
    border-top: 1px solid var(--theme-divider);
    background: var(--theme-bg-surface);
  }
  .pagination button,
  .page-size-control select {
    min-height: 28px;
    padding: 0 8px;
    color: var(--theme-fg);
    background: var(--theme-bg-surface);
    border: 1px solid var(--theme-border);
    border-radius: 4px;
    font-size: 11px;
  }
  .pagination button:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
  .page-size-control {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
  }
  .page-size-control select {
    padding: 0 6px;
  }
  .page-size-control select,
  .page-size-control option {
    color: var(--theme-fg-muted);
  }
  @media (max-width: 520px) {
    .pagination {
      gap: 6px;
      padding-inline: 8px;
    }
    .pagination > span {
      text-align: center;
    }
    .page-size-control {
      gap: 3px;
    }
  }
  @container pagination-panel (max-width: 360px) {
    .pagination {
      gap: 5px;
      padding-inline: 5px;
      text-align: center;
    }
    .pagination button,
    .page-size-control select {
      padding-inline: 4px;
      white-space: nowrap;
    }
  }
</style>
