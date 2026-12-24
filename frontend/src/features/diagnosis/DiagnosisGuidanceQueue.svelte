<script lang="ts">
  import { FilePenLine, Send, Trash2 } from 'lucide-svelte';
  import type { DiagnosisMessage } from '../../lib/api';

  export let paused = false;
  export let messages: DiagnosisMessage[] = [];
  export let onGuide: (message: DiagnosisMessage) => void | Promise<void>;
  export let onEdit: (message: DiagnosisMessage) => void;
  export let onDelete: (message: DiagnosisMessage) => void | Promise<void>;
</script>

{#if messages.length}
  <div class="diagnosis-guidance-queue" aria-label="引导队列">
    {#each messages as message (message.id)}
      <div class="diagnosis-guidance-item">
        <div
          class="diagnosis-guidance-content"
          data-tooltip={message.content}
          aria-label={message.content}
        >
          {message.content}
        </div>
        <div class="diagnosis-guidance-actions">
          <button
            type="button"
            aria-label={paused ? '继续执行' : '立即引导'}
            data-tooltip={paused ? '继续执行' : '立即引导'}
            on:click={() => void onGuide(message)}
          >
            <Send size={14} />
          </button>
          <button
            type="button"
            aria-label="编辑引导消息"
            data-tooltip="编辑"
            on:click={() => onEdit(message)}
          >
            <FilePenLine size={14} />
          </button>
          <button
            type="button"
            aria-label="删除引导消息"
            data-tooltip="删除"
            on:click={() => void onDelete(message)}
          >
            <Trash2 size={14} />
          </button>
        </div>
      </div>
    {/each}
  </div>
{/if}
