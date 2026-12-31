<script lang="ts">
  import { FilePenLine, GripVertical, Send, Trash2 } from 'lucide-svelte';
  import type { DiagnosisMessage } from '../../lib/api';

  export let paused = false;
  export let messages: DiagnosisMessage[] = [];
  export let onGuide: (message: DiagnosisMessage) => void | Promise<void>;
  export let onEdit: (message: DiagnosisMessage) => void;
  export let onDelete: (message: DiagnosisMessage) => void | Promise<void>;
  export let onReorder: (
    messageIDs: string[]
  ) => void | Promise<void> = () => {};

  let draggedID = '';

  function startDrag(event: DragEvent, messageID: string) {
    if (!event.dataTransfer) return;
    draggedID = messageID;
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', messageID);
  }

  function dropOn(event: DragEvent, targetID: string) {
    event.preventDefault();
    if (!draggedID || draggedID === targetID) return;
    const target = event.currentTarget as HTMLElement;
    const after =
      event.clientY >
      target.getBoundingClientRect().top + target.offsetHeight / 2;
    const ordered = messages
      .map((message) => message.id)
      .filter((id) => id !== draggedID);
    const targetIndex = ordered.indexOf(targetID);
    ordered.splice(targetIndex + (after ? 1 : 0), 0, draggedID);
    draggedID = '';
    void onReorder(ordered);
  }
</script>

{#if messages.length}
  <div class="diagnosis-guidance-queue" role="list" aria-label="引导队列">
    {#each messages as message (message.id)}
      <div
        class="diagnosis-guidance-item"
        role="listitem"
        class:dragging={draggedID === message.id}
        on:dragover|preventDefault
        on:drop={(event) => dropOn(event, message.id)}
      >
        <button
          class="diagnosis-guidance-drag-handle"
          type="button"
          draggable="true"
          aria-label="拖动以调整队列顺序"
          data-tooltip="拖动以调整顺序"
          on:dragstart={(event) => startDrag(event, message.id)}
          on:dragend={() => (draggedID = '')}
        >
          <GripVertical size={14} />
        </button>
        <div
          class="diagnosis-guidance-content"
          data-tooltip={message.content}
          aria-label={message.content}
        >
          {message.content}
        </div>
        <div class="diagnosis-guidance-actions">
          <button
            class="icon-button list-action"
            type="button"
            aria-label={paused ? '继续执行' : '立即引导'}
            data-tooltip={paused ? '继续执行' : '立即引导'}
            on:click={() => void onGuide(message)}
          >
            <Send size={15} />
          </button>
          <button
            class="icon-button edit-action"
            type="button"
            aria-label="编辑引导消息"
            data-tooltip="编辑"
            on:click={() => onEdit(message)}
          >
            <FilePenLine size={15} />
          </button>
          <button
            class="icon-button delete-action"
            type="button"
            aria-label="删除引导消息"
            data-tooltip="删除"
            on:click={() => void onDelete(message)}
          >
            <Trash2 size={15} />
          </button>
        </div>
      </div>
    {/each}
  </div>
{/if}
