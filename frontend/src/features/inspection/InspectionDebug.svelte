<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import {
    Play,
    RefreshCw,
    CheckCircle2,
    AlertCircle,
    Wrench,
    Bot
  } from 'lucide-svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import { api, ApiError, type InspectionDebugProgress } from '../../lib/api';
  import { errorMessage } from '../../lib/errorMessage';
  import { renderDiagnosisMarkdown } from '../diagnosis/diagnosisMarkdown';

  export let scopeId: string;
  export let disabled: boolean;
  export let debugging = false;
  export let submit: () => Promise<{ run_id: string }>;
  export let onFinished: () => void;

  const labels = {
    queued: '排队中',
    running: '巡检中',
    succeeded: '巡检完成',
    failed: '巡检失败',
    cancelled: '已取消'
  };
  let progress: InspectionDebugProgress | undefined;
  let visible = false;
  let error = '';
  let reconnecting = false;
  let stream: HTMLDivElement | undefined;
  let follow = true;
  let timer: ReturnType<typeof setTimeout>;
  const requests = new AbortController();
  const { signal } = requests;

  onDestroy(() => {
    requests.abort();
    clearTimeout(timer);
  });

  $: status = error
    ? '调试异常'
    : progress
      ? labels[progress.status]
      : '提交中';
  $: failed =
    !!error ||
    progress?.status === 'failed' ||
    progress?.status === 'cancelled';

  async function scrollToLatest() {
    await tick();
    if (stream && follow) stream.scrollTop = stream.scrollHeight;
  }
  function open() {
    visible = true;
    follow = true;
    void scrollToLatest();
  }

  async function start() {
    if (debugging || disabled) return;
    debugging = true;
    progress = undefined;
    error = '';
    reconnecting = false;
    open();
    try {
      const { run_id } = await submit();
      if (signal.aborted) return;
      progress = { status: 'queued', steps: [] };
      await refresh(run_id);
    } catch (e) {
      if (signal.aborted) return;
      error = errorMessage(e, '调试提交失败');
      debugging = false;
    }
  }

  async function refresh(id: string) {
    try {
      const next = await api.inspectionDebugProgress(
        scopeId,
        id,
        AbortSignal.any([signal, AbortSignal.timeout(15000)])
      );
      if (signal.aborted) return;
      reconnecting = false;
      progress = next;
      void scrollToLatest();
      if (next.status !== 'queued' && next.status !== 'running') {
        debugging = false;
        onFinished();
        return;
      }
    } catch (e) {
      if (signal.aborted) return;
      if (e instanceof ApiError && [400, 401, 403, 404].includes(e.status)) {
        error =
          errorMessage(e, '无法读取调试进度') +
          '。巡检可能仍在执行，请在观测页面核实。';
        debugging = false;
        return;
      }
      reconnecting = true;
    }
    timer = setTimeout(
      () => void refresh(id),
      reconnecting ? 2000 : visible ? 600 : 1500
    );
  }
</script>

<div class="debug-actions">
  {#if progress || debugging || error}
    <div class="debug-result">
      {#if !debugging}<span class:failed role="status">{status}</span>{/if}
      <button class="detail-link" type="button" on:click={open}>查看详情</button
      >
    </div>
  {/if}
  <button
    class="secondary modal-action inspection-debug-button"
    type="button"
    disabled={disabled || debugging}
    on:click={start}
  >
    {#if debugging}<RefreshCw size={14} class="spin" />巡检中{:else}<Play
        size={14}
      />调试执行（立即运行）{/if}
  </button>
</div>

{#if visible}
  <ModalDialog
    title="巡检调试详情"
    description="本次调试不保存任务、不发送通知"
    size="large"
    dialogClass="inspection-debug-dialog"
    autoHeight={false}
    overflowMode="clip"
    contentClass="modal-dialog-content-fill"
    showConfirm={false}
    cancelLabel="关闭"
    closeOnBackdrop
    onCancel={() => (visible = false)}
  >
    <strong class="debug-status" class:failed role="status">
      {#if debugging}<RefreshCw
          class="spin"
          size={16}
        />{:else if failed}<AlertCircle size={16} />{:else}<CheckCircle2
          size={16}
        />{/if}
      {status}
      {#if reconnecting}<small>进度连接中断，正在重连</small>{/if}
    </strong>
    <div
      class="debug-stream"
      bind:this={stream}
      on:scroll={(event) => {
        const el = event.currentTarget;
        follow = el.scrollHeight - el.scrollTop - el.clientHeight < 48;
      }}
    >
      {#if progress?.status === 'queued' && !error}<p>
          等待巡检执行器接收任务
        </p>{/if}
      {#if progress?.status === 'running' && !progress.steps.length && !error}<p
        >
          正在准备巡检目标
        </p>{/if}
      {#each progress?.steps ?? [] as step}
        {#if step.type === 'report'}
          <h3>{step.batch ?? ''} 报告草稿</h3>
          <div class="diagnosis-markdown">
            {@html renderDiagnosisMarkdown(step.text)}
          </div>
        {:else if step.type === 'assistant.progress'}
          <p>{step.batch ?? ''} {step.text}</p>
        {:else}
          <div class="debug-step" class:failed={step.type.endsWith('.failed')}>
            {#if step.type === 'model.started'}
              <Bot size={15} />{step.batch ?? ''} 模型分析 {step.text}
            {:else}
              <Wrench size={14} />{step.batch ?? ''}
              {step.type.endsWith('.failed')
                ? '调用失败'
                : step.type.endsWith('.completed')
                  ? '调用完成'
                  : '调用工具'}
              {step.tool ?? ''}
              {step.text}
            {/if}
          </div>
        {/if}
      {/each}
      {#if failed}
        <p class="failed" role="alert">
          {error ||
            (progress?.error_code === 'timeout'
              ? '巡检超时，请检查目标响应或调整超时时间。'
              : progress?.error_message || status)}
        </p>
      {/if}
      {#if progress?.report_markdown}
        <h3>{failed ? '部分报告' : '巡检报告'}</h3>
        <div class="diagnosis-markdown">
          {@html renderDiagnosisMarkdown(progress.report_markdown)}
        </div>
      {/if}
    </div>
  </ModalDialog>
{/if}

<style>
  :global(.dialog.inspection-debug-dialog) {
    height: min(660px, calc(100dvh - 40px));
  }
  .debug-actions,
  .debug-result,
  .debug-status,
  .debug-step {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .debug-actions {
    justify-content: flex-end;
    gap: 12px;
    font-size: 12px;
  }
  @media (max-width: 480px) {
    .debug-result {
      flex-direction: column;
      gap: 2px;
    }
  }
  .detail-link {
    color: var(--theme-action);
    text-decoration: underline;
    text-underline-offset: 3px;
    background: transparent;
    border: 0;
    padding: 0;
    font-size: inherit;
  }
  .debug-status {
    font-size: 14px;
    padding: 4px 0 12px;
    border-bottom: 1px solid var(--theme-border);
    color: var(--theme-accent);
  }
  .debug-stream {
    min-height: 0;
    overflow: auto;
    overflow-wrap: anywhere;
    font-size: 14px;
    line-height: 1.6;
    padding: 8px 8px 8px 0;
  }
  .debug-step {
    font-size: 12px;
    color: var(--theme-fg-muted);
    padding: 4px 0;
  }
  .debug-step :global(svg) {
    flex: none;
  }
  .failed {
    color: var(--theme-danger);
  }
  h3 {
    font-size: 15px;
    margin: 14px 0 6px;
  }
  p {
    margin: 8px 0;
    white-space: pre-wrap;
  }
</style>
