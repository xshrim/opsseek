<script lang="ts">
  export let page = 1;
  export let total = 0;
  export let pageSize = 20;
  export let pageCountOverride = 0;
  export let onPageChange: (page: number) => void = () => {};

  $: pageCount = Math.max(1, pageCountOverride || Math.ceil(total / pageSize));
  $: currentPage = Math.min(Math.max(1, page), pageCount);
</script>

{#if pageCount > 1}
  <nav class="pagination" aria-label="分页">
    <button
      type="button"
      disabled={currentPage <= 1}
      on:click={() => onPageChange(currentPage - 1)}>上一页</button
    >
    <span>第 {currentPage} / {pageCount} 页 · 共 {total} 项</span>
    <button
      type="button"
      disabled={currentPage >= pageCount}
      on:click={() => onPageChange(currentPage + 1)}>下一页</button
    >
  </nav>
{/if}

<style>
  .pagination {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    padding: 9px 15px;
    color: var(--theme-fg-muted);
    font-size: 11px;
  }
  .pagination button {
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
</style>
