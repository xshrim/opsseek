<script lang="ts">
  import { collaborationOption } from '../../lib/collaboration';
  import TagList from '../../components/TagList.svelte';
  import type { InspectionTask } from '../../lib/api';
  import { labelEntries } from './inspectionTargets';

  export let task: InspectionTask;
  export let scopeLabel = '';
  export let modelLabel = '';
  export let statusLabel: (status: string) => string = (status) => status;

  $: targets =
    task.target_scope_ids.length +
    task.target_resource_ids.length +
    task.target_application_ids.length;
  $: labels = labelEntries(task.labels);
  $: description = task.description?.trim() || '未填写任务描述';
  $: model =
    modelLabel ||
    [task.provider_id, task.model_name].filter(Boolean).join(' / ') ||
    '未配置';
</script>

<div class="inspection-task-details">
  <div class="inspection-task-detail description">
    <span>任务描述</span>
    <strong data-tooltip={description}>{description}</strong>
  </div>
  <div class="inspection-task-detail">
    <span>所属级别</span><strong>{scopeLabel || task.scope_id}</strong>
  </div>
  <div class="inspection-task-detail">
    <span>定时计划</span><strong>{task.cron || '未配置'}</strong>
  </div>
  <div class="inspection-task-detail">
    <span>巡检模型</span><strong>{model}</strong>
  </div>
  <div class="inspection-task-detail">
    <span>巡检目标</span>
    <strong
      >{targets} 个（范围 {task.target_scope_ids.length} · 资源 {task
        .target_resource_ids.length} · 应用 {task.target_application_ids
        .length}）</strong
    >
  </div>
  <div class="inspection-task-detail">
    <span>状态</span><strong>{statusLabel(task.status)}</strong>
  </div>
  <div class="inspection-task-detail">
    <span>使用技能</span><strong>{task.skill_id || '未配置'}</strong>
  </div>
  <div class="inspection-task-detail">
    <span>使用专家（组）</span>
    <strong>{task.expert_id || task.expert_group_id || '未配置'}</strong>
  </div>
  <div class="inspection-task-detail">
    <span>协同倾向</span><strong
      >{task.expert_group_id
        ? collaborationOption(task.collaboration).label
        : '未使用专家组'}</strong
    >
  </div>
  <div class="inspection-task-detail">
    <span>执行预算</span>
    <strong>{task.timeout_seconds} 秒 · 重试 {task.retries} 次</strong>
  </div>
  <div class="inspection-task-detail">
    <span>调用 / Token 预算</span>
    <strong>{task.max_tool_calls} 次 · {task.max_tokens} Tokens</strong>
  </div>
  <div class="inspection-task-detail tags">
    <span>任务标签</span>
    <TagList tags={labels} emptyText="未设置标签" />
  </div>
</div>

<style>
  .inspection-task-details {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 14px 18px;
    align-items: start;
    margin: 0;
    padding: 12px 20px 14px;
    border-bottom: 1px solid var(--theme-divider);
  }
  .inspection-task-detail {
    min-width: 0;
  }
  .inspection-task-detail > span {
    display: block;
    color: var(--theme-fg-subtle);
    font-size: 10px;
  }
  .inspection-task-detail > strong {
    display: block;
    overflow: hidden;
    margin-top: 4px;
    color: var(--theme-fg-muted);
    font-size: 11px;
    font-weight: 600;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .inspection-task-detail.description {
    grid-column: span 2;
  }
  .inspection-task-detail.tags :global(.tag-list) {
    margin-top: 4px;
  }
  @media (max-width: 900px) {
    .inspection-task-details {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @media (max-width: 540px) {
    .inspection-task-details {
      grid-template-columns: minmax(0, 1fr);
    }
    .inspection-task-detail.description {
      grid-column: auto;
    }
  }
</style>
