<script lang="ts">
  import { onDestroy, tick } from 'svelte';
  import {
    Play,
    RefreshCw,
    CheckCircle2,
    AlertCircle,
    UsersRound,
    Wrench,
    BookOpen,
    ChevronRight,
    Bot
  } from 'lucide-svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import {
    api,
    ApiError,
    type InspectionDebugStep,
    type InspectionDebugProgress
  } from '../../lib/api';
  import { errorMessage } from '../../lib/errorMessage';
  import { renderDiagnosisMarkdown } from '../diagnosis/diagnosisMarkdown';

  export let scopeId: string;
  export let disabled: boolean;
  export let debugging = false;
  export let submit: () => Promise<{ run_id: string }>;

  import { fieldLabels, eventKeys } from './inspectionEvent';
  import { mergeDebugSteps } from './inspectionHistory';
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
  let clock = Date.now();
  let ticker: ReturnType<typeof setInterval> | undefined;
  $: if (visible && debugging) {
    if (!ticker) ticker = setInterval(() => (clock = Date.now()), 250);
  } else {
    clearInterval(ticker);
    ticker = undefined;
  }
  function elapsed(step: InspectionDebugStep, now: number) {
    const ms =
      step.duration_ms ??
      (step.at && /\.(requested|started)$/.test(step.type)
        ? Math.max(0, now - Date.parse(step.at))
        : undefined);
    if (ms == null || !Number.isFinite(ms)) return '—';
    return ms < 1000 ? ms + ' ms' : Number((ms / 1000).toFixed(2)) + ' s';
  }
  function stateLabel(type: string) {
    if (type.endsWith('.completed')) return '已完成';
    if (type.endsWith('.failed')) return '失败';
    if (type.endsWith('.cancelled')) return '已取消';
    if (type.endsWith('.interrupted')) return '未完成';
    return '执行中';
  }

  let timer: ReturnType<typeof setTimeout>;
  const requests = new AbortController();
  const { signal } = requests;

  onDestroy(() => {
    clearInterval(ticker);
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
        AbortSignal.any([signal, AbortSignal.timeout(15000)]),
        progress?.cursor
      );
      if (signal.aborted) return;
      reconnecting = false;
      progress = {
        ...next,
        steps: mergeDebugSteps(progress?.steps ?? [], next)
      };
      void scrollToLatest();
      if (next.status !== 'queued' && next.status !== 'running') {
        debugging = false;

        return;
      }
    } catch (e) {
      if (signal.aborted) return;
      if (e instanceof ApiError && [400, 401, 403, 404].includes(e.status)) {
        error =
          errorMessage(e, '无法读取调试进度') +
          '。调试可能仍在执行，请检查当前权限。';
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
    size="wide"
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
      {#if progress?.executor_name}<small>执行人 {progress.executor_name}</small
        >{/if}
      {#if reconnecting}<small>进度连接中断，正在重连</small>{/if}
    </strong>
    <div class="debug-body" class:complete={!!progress?.event}>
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
        {#each progress?.steps ?? [] as step, index (step.sequence ?? step.type + index)}
          {#if step.type === 'report'}
            <h3>报告草稿</h3>
            <div class="diagnosis-markdown">
              {@html renderDiagnosisMarkdown(step.text)}
            </div>
          {:else if step.type === 'assistant.progress'}
            <p>{step.text}</p>
          {:else}
            {@const model = step.type.startsWith('model.')}
            {@const knowledge = step.type.startsWith('knowledge.')}
            {@const delegated = step.type.startsWith('investigation.')}
            <details
              class="debug-step"
              on:toggle={(e) => {
                if (e.currentTarget.open) follow = false;
              }}
            >
              <summary>
                <ChevronRight size={13} class="chevron" />
                {#if delegated}<UsersRound size={15} />{:else if model}<Bot
                    size={15}
                  />{:else if knowledge}<BookOpen size={14} />{:else}<Wrench
                    size={14}
                  />{/if}
                <span class="action"
                  >{model
                    ? '模型分析'
                    : delegated
                      ? '专家委派'
                      : knowledge
                        ? '检索知识'
                        : '调用工具'}</span
                >
                <span
                  class="purpose"
                  data-tooltip={[step.tool, step.text]
                    .filter(Boolean)
                    .join(' · ')}
                  >{[step.tool, step.text].filter(Boolean).join(' · ')}</span
                >
                <span
                  class:done={step.type.endsWith('.completed')}
                  class:failed={step.type.endsWith('.failed')}
                  >{stateLabel(step.type)}</span
                >
                <small>{elapsed(step, clock)}</small>
              </summary>
              <div class="debug-detail">
                {#if model}
                  <div>
                    <small>模型信息</small>
                    <pre>{[
                        step.provider,
                        step.text,
                        step.iteration ? '第 ' + step.iteration + ' 轮' : ''
                      ]
                        .filter(Boolean)
                        .join(' · ')}</pre>
                  </div>
                  <div>
                    <small>分析结果</small>
                    <pre>{step.output ??
                        (step.has_tool_calls == null
                          ? stateLabel(step.type)
                          : step.has_tool_calls
                            ? '发起调用'
                            : '生成回答')}{step.input_tokens != null
                        ? '\n输入 ' + step.input_tokens + ' tokens'
                        : ''}{step.output_tokens != null
                        ? ' · 输出 ' + step.output_tokens + ' tokens'
                        : ''}</pre>
                  </div>
                {:else}
                  <div>
                    <small>入参</small>
                    <pre>{step.input ?? '暂无入参'}</pre>
                  </div>
                  <div>
                    <small>出参</small>
                    <pre>{step.output ??
                        (step.type.endsWith('.requested')
                          ? '等待返回'
                          : '暂无出参')}</pre>
                  </div>
                {/if}
              </div>
            </details>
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
        {#if progress?.content}
          <h3>{failed ? '部分报告' : '巡检报告'}</h3>
          <div class="diagnosis-markdown">
            {@html renderDiagnosisMarkdown(progress.content)}
          </div>
        {/if}
      </div>
      {#if progress?.event}
        {@const result = progress.event}
        <aside aria-label="巡检事件预览">
          <h3>巡检事件 <small>调试预览</small></h3>
          <dl>
            {#each eventKeys as key}
              <dt>{fieldLabels[key]} <code>{key}</code></dt>
              <dd>
                {#if key === 'content'}<div class="diagnosis-markdown">
                    {@html renderDiagnosisMarkdown(result.content)}
                  </div>
                {:else if key === 'unchecked'}{result.unchecked.join('\n') ||
                    '无'}
                {:else if key === 'labels'}{Object.entries(result.labels)
                    .map(([k, v]) => k + '=' + v)
                    .join(' · ') || '无'}
                {:else if key === 'tid' && !result.tid}尚未保存
                {:else if key === 'ctime'}{new Date(
                    result.ctime
                  ).toLocaleString()}
                {:else}{result[key] || (result[key] === 0 ? '0' : '—')}{/if}
              </dd>
            {/each}
          </dl>
        </aside>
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
  .debug-status {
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
  }
  .debug-stream {
    min-height: 0;
    overflow: auto;
    overflow-wrap: anywhere;
    font-size: 14px;
    line-height: 1.6;
    padding: 8px 8px 8px 0;
  }
  .debug-body {
    flex: 1;
    min-height: 0;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr);
    container-type: inline-size;
  }
  .debug-body.complete {
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  }
  .debug-stream,
  aside {
    min-width: 0;
    scrollbar-width: thin;
  }
  .debug-step {
    font-size: 12px;
    color: var(--theme-fg-muted);
    border-bottom: 1px solid var(--theme-divider);
  }
  summary {
    display: flex;
    align-items: center;
    gap: 6px;
    cursor: pointer;
    padding: 7px 3px;
    white-space: nowrap;
    list-style: none;
  }
  summary::-webkit-details-marker {
    display: none;
  }
  summary :global(svg) {
    flex: none;
    color: var(--theme-action);
  }
  details[open] :global(.chevron) {
    transform: rotate(90deg);
  }
  .purpose {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  summary small {
    min-width: 48px;
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .action {
    color: var(--theme-fg);
    font-weight: 600;
  }
  .done {
    color: var(--theme-accent);
  }
  .debug-detail {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
    padding: 0 4px 8px 20px;
  }
  pre {
    background: var(--theme-bg-surface);
    padding: 8px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-height: 210px;
    overflow: auto;
    margin: 3px 0;
    color: var(--theme-fg);
    font-size: 11px;
    border: 1px solid var(--theme-border);
    border-radius: 5px;
  }
  aside {
    overflow: auto;
    border-left: 1px solid var(--theme-border);
    padding: 0 12px 12px 16px;
    font-size: 12px;
  }
  aside h3 {
    margin: 8px 0;
  }
  aside small,
  dt code {
    font-size: 11px;
    color: var(--theme-fg-muted);
    font-weight: 400;
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    margin: 0;
    align-items: baseline;
  }
  dt,
  dd {
    padding: 6px 0;
    overflow-wrap: anywhere;
  }
  dt {
    padding-right: 12px;
    font-weight: 600;
  }
  dd {
    margin: 0;
    white-space: pre-wrap;
    min-width: 0;
  }
  dd .diagnosis-markdown {
    white-space: normal;
    overflow: auto;
  }
  @container (max-width:850px) {
    .debug-detail {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  @media (max-width: 800px) {
    .debug-body.complete {
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: minmax(0, 2fr) minmax(0, 3fr);
    }
    aside {
      border-left: none;
      border-top: 1px solid var(--theme-border);
      padding: 0 4px;
    }
    dt code {
      display: block;
    }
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
