<script lang="ts">
  import { executionStatusColor } from '../../lib/executionStatus';
  import { FilePenLine, Plus, Share2, Trash2 } from 'lucide-svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import type { DiagnosisSession } from '../../lib/api';

  export let sessions: DiagnosisSession[] = [];
  export let selectedId = '';
  export let currentStatus: string | undefined;
  export let currentInterruption: string;
  export let search = '';
  export let currentUserId = '';
  export let formatDate: (value: string) => string;
  export let statusLabel: (status: string) => string;
  export let interruptionReason: (
    status: string,
    error: string,
    fallback: string
  ) => string;
  export let onOpen: (id: string) => void | Promise<void>;
  export let onNew: () => void;
  export let onClear: () => void | Promise<void>;
  export let onShare: (session: DiagnosisSession) => void | Promise<void>;
  export let onRename: (session: DiagnosisSession) => void;
  export let onDelete: (session: DiagnosisSession) => void | Promise<void>;

  $: visibleSessions = sessions.filter(
    (session) =>
      !search.trim() ||
      (session.title || '').toLowerCase().includes(search.toLowerCase())
  );
</script>

<aside class="diagnosis-history-panel">
  <div class="diagnosis-panel-top">
    <div>
      <h2>会话历史 <small>HISTORY</small></h2>
      <small>{sessions.length} 个会话</small>
    </div>
    <div class="diagnosis-heading-actions">
      <button
        class="icon-button delete-action"
        aria-label="清空会话历史"
        data-tooltip="清空会话历史"
        on:click={() => void onClear()}><Trash2 size={15} /></button
      >
      <button
        class="icon-button list-action"
        aria-label="新建诊断会话"
        data-tooltip="新建诊断会话"
        on:click={onNew}><Plus size={16} /></button
      >
    </div>
  </div>
  <SearchInput
    className="diagnosis-session-search"
    bind:value={search}
    width="100%"
    height="31px"
    placeholder="搜索会话"
    ariaLabel="搜索会话"
  />
  <div class="diagnosis-session-list-f">
    {#each visibleSessions as session (session.id)}
      {@const selected = selectedId === session.id}
      {@const status = selected
        ? (currentStatus ?? session.status)
        : session.status}
      <div class="diagnosis-session-item">
        <button
          class:active={selected}
          class="diagnosis-session-row-f"
          on:click={() => void onOpen(session.id)}
        >
          <strong class="diagnosis-session-title-f"
            >{session.title || '未命名诊断'}</strong
          >
          <span class="diagnosis-session-meta-f"
            ><small>{formatDate(session.created_at)}</small><em
              class="diagnosis-session-status-f"
              style:color={executionStatusColor(status)}
              data-tooltip={(selected
                ? currentInterruption
                : interruptionReason(status, session.error_message, '')) ||
                undefined}>{statusLabel(status)}</em
            ></span
          >
        </button>
        {#if session.scope_shared}<span
            class="diagnosis-session-shared-corner"
            aria-label="已按当前范围共享"><Share2 size={10} /></span
          >{/if}
        <div class="diagnosis-session-actions">
          {#if currentUserId && session.actor_user_id === currentUserId}
            <button
              class="icon-button list-action share-action"
              aria-label={session.scope_shared
                ? '取消按当前范围共享'
                : '按当前范围共享'}
              data-tooltip={session.scope_shared
                ? '取消按当前范围共享'
                : '按当前范围共享'}
              on:click|stopPropagation={() => void onShare(session)}
              ><Share2 size={15} /></button
            >
          {/if}
          <button
            class="icon-button edit-action"
            aria-label="重命名会话"
            data-tooltip="重命名会话"
            on:click|stopPropagation={() => onRename(session)}
            ><FilePenLine size={15} /></button
          >
          <button
            class="icon-button delete-action"
            aria-label="删除会话"
            data-tooltip="删除会话"
            on:click|stopPropagation={() => void onDelete(session)}
            ><Trash2 size={15} /></button
          >
        </div>
      </div>
    {:else}
      <p class="diagnosis-empty">还没有诊断会话。</p>
    {/each}
  </div>
</aside>
