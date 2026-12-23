<script lang="ts">
  import { onDestroy } from 'svelte';
  import { RefreshCw } from 'lucide-svelte';
  import { api, type Resource, type KnowledgeIndexState } from '../../lib/api';
  export let selectedResource: Resource;
  export let busy = false;
  let disposed = false;
  let knowledgeIndex: KnowledgeIndexState | null = null;
  let knowledgeIndexError = '';
  let knowledgeIndexBusy = false;
  let loadedKnowledgeBaseID = '';
  let indexPollTimer: ReturnType<typeof setTimeout> | null = null;

  onDestroy(() => {
    disposed = true;
    if (indexPollTimer) clearTimeout(indexPollTimer);
  });

  $: if (selectedResource?.kind !== 'KnowledgeBase') {
    loadedKnowledgeBaseID = '';
    knowledgeIndex = null;
    if (indexPollTimer) clearTimeout(indexPollTimer);
  } else if (selectedResource.id !== loadedKnowledgeBaseID) {
    loadedKnowledgeBaseID = selectedResource.id;
    knowledgeIndex = null;
    knowledgeIndexError = '';
    if (indexPollTimer) clearTimeout(indexPollTimer);
    void refreshKnowledgeIndex(selectedResource.id);
  }

  async function refreshKnowledgeIndex(id: string) {
    knowledgeIndexError = '';
    try {
      const result = await api.knowledgeIndex(id);
      if (!disposed && selectedResource?.id === id) {
        knowledgeIndex = result;
        if (result.status === 'pending' || result.status === 'indexing') {
          if (indexPollTimer) clearTimeout(indexPollTimer);
          indexPollTimer = setTimeout(
            () => void refreshKnowledgeIndex(id),
            2500
          );
        }
      }
    } catch (error) {
      if (!disposed && selectedResource?.id === id)
        knowledgeIndexError =
          error instanceof Error ? error.message : '读取索引状态失败';
    }
  }

  async function rebuildKnowledgeIndex() {
    if (!selectedResource || knowledgeIndexBusy) return;
    const id = selectedResource.id;
    knowledgeIndexBusy = true;
    knowledgeIndexError = '';
    try {
      knowledgeIndex = await api.rebuildKnowledgeIndex(id);
      if (disposed) return;
      if (indexPollTimer) clearTimeout(indexPollTimer);
      indexPollTimer = setTimeout(() => void refreshKnowledgeIndex(id), 1500);
    } catch (error) {
      knowledgeIndexError =
        error instanceof Error ? error.message : '提交索引任务失败';
    } finally {
      knowledgeIndexBusy = false;
    }
  }

  function indexStatusLabel(status?: KnowledgeIndexState['status']) {
    switch (status) {
      case 'pending':
        return '等待处理';
      case 'indexing':
        return '正在构建';
      case 'ready':
        return '可检索';
      case 'failed':
        return '失败';
      default:
        return '读取中';
    }
  }
</script>

<section class="knowledge-index" aria-live="polite">
  <div>
    <strong
      >{selectedResource.config?.source_type === 'dify'
        ? '外部知识库'
        : '本地索引状态'}</strong
    >
    <span
      >{selectedResource.config?.source_type === 'dify'
        ? '由 Dify 管理'
        : indexStatusLabel(knowledgeIndex?.status)}</span
    >
    {#if knowledgeIndex && selectedResource.config?.source_type !== 'dify'}
      <small
        >{knowledgeIndex.document_count} 个文档 · {knowledgeIndex.chunk_count}
        个片段</small
      >
    {/if}
    {#if knowledgeIndex?.error}
      <small class="knowledge-index-error">{knowledgeIndex.error}</small>
    {/if}
    {#if knowledgeIndexError}<small class="knowledge-index-error"
        >{knowledgeIndexError}</small
      >{/if}
  </div>
  {#if selectedResource.config?.source_type !== 'dify'}<button
      type="button"
      class="secondary knowledge-index-action"
      on:click={rebuildKnowledgeIndex}
      disabled={knowledgeIndexBusy || busy}
      aria-label="重建知识库索引"
      data-tooltip="重建知识库索引"><RefreshCw size={15} />重建</button
    >{/if}
</section>

<style>
  .knowledge-index {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 12px 0;
    border-bottom: 1px solid var(--theme-border);
  }

  .knowledge-index > div {
    display: grid;
    grid-template-columns: auto auto;
    gap: 4px 10px;
    align-items: baseline;
  }

  .knowledge-index small {
    grid-column: 1 / -1;
    color: var(--theme-fg-muted);
  }

  .knowledge-index .knowledge-index-error {
    color: var(--theme-danger);
  }

  .knowledge-index-action {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: 0 0 auto;
  }
</style>
