<script lang="ts">
  import { onDestroy } from 'svelte';
  import MarkdownEditor from '../../components/MarkdownEditor.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import EmptyState from '../../components/EmptyState.svelte';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import type { ReadonlyTableColumn } from '../../components/ReadonlyTable.svelte';
  import {
    api,
    type Application,
    type ExpertCatalogItem,
    type ExpertGroupCatalogItem,
    type InspectionAlert,
    type InspectionRun,
    type InspectionSummary,
    type InspectionTask,
    type Project,
    type Resource,
    type SkillCatalogItem,
    type Team
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import { renderDiagnosisMarkdown } from '../diagnosis/diagnosisMarkdown';
  import { Power, PowerOff } from 'lucide-svelte';

  export let scopeId = '';
  export let executableTargets: Resource[] = [];
  export let teams: Team[] = [];
  export let projects: Project[] = [];
  export let experts: ExpertCatalogItem[] = [];
  export let expertGroups: ExpertGroupCatalogItem[] = [];
  export let skills: SkillCatalogItem[] = [];
  export let scopeName: (id: string) => string;
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;

  let tasks: InspectionTask[] = [];
  let runs: InspectionRun[] = [];
  let alerts: InspectionAlert[] = [];
  let summary: InspectionSummary = {
    task_count: 0,
    active_task_count: 0,
    today_queued_runs: 0,
    today_run_count: 0,
    today_succeeded_runs: 0,
    today_failed_runs: 0,
    today_alert_count: 0
  };
  let alertSeverity = 'all';
  let applications: Application[] = [];
  let name = '';
  let description = '';
  let cron = '0 * * * *';
  let targetScopeIds: string[] = [];
  let targetIds: string[] = [];
  let applicationIds: string[] = [];
  let selectedTargets: string[] = [];
  let expertId = '';
  let expertGroupId = '';
  let expertChoice = '';
  let skillId = '';
  let taskLabels: string[] = [];
  let timeoutSeconds = 120;
  let retries = 1;
  let maxToolCalls = 12;
  let maxTokens = 1000000;
  let busy = false;
  let editingId = '';
  let editingTask: InspectionTask | undefined;
  let taskDialogOpen = false;
  let deletingTask: InspectionTask | null = null;
  let deleteError = '';
  let poll: ReturnType<typeof setInterval> | undefined;
  onDestroy(() => clearInterval(poll));
  $: if (
    runs.some((run) => run.status === 'queued' || run.status === 'running')
  ) {
    if (!poll) poll = setInterval(() => void load(), 3000);
  } else {
    clearInterval(poll);
    poll = undefined;
  }
  $: filteredAlerts =
    alertSeverity === 'all'
      ? alerts
      : alerts.filter((alert) => alert.severity === alertSeverity);
  const descriptionTemplate = `## 业务目标
了解所选对象当前的运行状态，生成一份有证据支撑的状态报告。

## 调查重点
根据对象类型选择可用只读工具，检查可用性、负载、容量、错误及近期变化；数据库可按需要执行只读查询。优先调查与业务目标相关的事项，不必机械遍历所有工具。

## 判断口径
以实际采集结果和已知业务约束判断；没有明确阈值时不要自造阈值或将猜测当成故障。区分已核实、推测和未覆盖；权限不足或工具失败需说明原因。

## 报告格式
使用中文 Markdown：先给状态摘要，再用表格或列表列出关键指标、证据与采集时间，最后列出异常、未覆盖项和建议。仅需状态汇报时，不必强行寻找故障。

## 结果标记
在报告最后单独添加 \`<!-- inspection-result: normal|reminder|warning|critical; notify|skip; 原因 -->\`。正常表示未发现需关注问题，提醒表示低风险关注或后续检查建议，警告表示需要处理的问题，严重仅用于服务不可用、数据丢失或安全等高影响风险。结果级别与是否请求通知独立，通知由平台规则统一路由。`;
  let loadedScopeId = '';
  let loading = false;
  const taskColumns: ReadonlyTableColumn[] = [
    { key: 'name', label: '任务', width: '30%' },
    { key: 'schedule', label: '计划', width: '19%' },
    { key: 'targets', label: '目标', width: '10%' },
    { key: 'status', label: '状态', width: '10%' },
    { key: 'actions', label: '操作', width: '31%' }
  ];

  $: expertOptions = experts
    .filter((item) => item.status === 'active')
    .map((item) => ({
      value: item.id,
      label: item.name,
      description: scopeName(item.scope_id)
    }));
  $: expertGroupOptions = expertGroups
    .filter((item) => item.status === 'active')
    .map((item) => ({
      value: item.id,
      label: item.name,
      description: scopeName(item.scope_id)
    }));
  $: skillOptions = skills
    .filter((item) => item.default_version_id)
    .map((item) => ({
      value: item.id,
      label: item.name,
      description: item.description
    }));
  $: targetOptions = [
    ...selectableTeams.map((team) => ({
      value: `scope:${team.scope.id}`,
      label: team.name,
      description: '团队',
      searchFields: {
        name: team.name,
        type: '团队',
        level: '团队',
        label: Object.entries(team.labels ?? {})
          .map(([key, value]) => `${key}=${value}`)
          .join(' ')
      }
    })),
    ...selectableProjects.map((project) => ({
      value: `scope:${project.scope.id}`,
      label: project.name,
      description: '项目',
      searchFields: {
        name: project.name,
        type: '项目',
        level: '项目',
        label: Object.entries(project.labels ?? {})
          .map(([key, value]) => `${key}=${value}`)
          .join(' ')
      }
    })),
    ...executableTargets.map((target) => ({
      value: `resource:${target.id}`,
      label: target.name,
      description: `资源 · ${target.kind}`,
      searchFields: {
        name: target.name,
        type: `资源 ${target.kind} ${target.subtype ?? ''}`,
        level: scopeName(target.scope_id),
        endpoint: [
          target.config.endpoint,
          target.config.url,
          target.config.host,
          ...(Array.isArray(target.config.brokers) ? target.config.brokers : [])
        ]
          .filter((item) => typeof item === 'string')
          .join(' '),
        label: Object.entries(target.labels ?? {})
          .map(([key, value]) => `${key}=${value}`)
          .join(' ')
      }
    })),
    ...applications.map((application) => ({
      value: `application:${application.id}`,
      label: application.name,
      description: `应用 · ${application.runtime_kind}`,
      searchFields: {
        name: application.name,
        type: `应用 ${application.runtime_kind}`,
        level: '应用',
        endpoint: application.instances
          .flatMap((instance) => instance.endpoints ?? [])
          .join(' '),
        label: Object.entries(application.labels ?? {})
          .map(([key, value]) => `${key}=${value}`)
          .join(' ')
      }
    }))
  ];
  const targetSearchFields = [
    { key: 'name', label: '名称', placeholder: '输入名称' },
    { key: 'type', label: '类型', placeholder: '团队、项目、资源或应用类型' },
    { key: 'endpoint', label: '端点', placeholder: '输入端点' },
    { key: 'label', label: '标签', placeholder: '输入标签或 key=value' },
    { key: 'level', label: '级别', placeholder: '输入平台、团队、项目或应用' }
  ];
  $: expertChoiceOptions = [
    ...expertOptions.map((item) => ({
      ...item,
      value: `expert:${item.value}`,
      description: `专家 · ${item.description}`
    })),
    ...expertGroupOptions.map((item) => ({
      ...item,
      value: `group:${item.value}`,
      description: `专家组 · ${item.description}`
    }))
  ];
  $: selectableTeams = teams.filter(
    (team) => team.scope.id === scopeId || team.scope.parent_id === scopeId
  );
  $: selectableTeamScopeIds = new Set(
    selectableTeams.map((team) => team.scope.id)
  );
  $: selectableProjects = projects.filter(
    (project) =>
      project.scope.id === scopeId ||
      project.scope.parent_id === scopeId ||
      selectableTeamScopeIds.has(project.scope.parent_id ?? '')
  );
  $: if (scopeId && scopeId !== loadedScopeId) {
    loadedScopeId = scopeId;
    resetEditor();
    tasks = [];
    runs = [];
    alerts = [];
    void load(scopeId);
  }

  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前账号没有执行此操作的权限。',
      unauthorized: '会话已过期，请重新登录。',
      invalidJson: '标签选择器必须是 JSON 对象。'
    });
  }
  function statusLabel(status: string) {
    return (
      (
        {
          draft: '草稿',
          active: '启用',
          disabled: '停用',
          queued: '待执行',
          running: '执行中',
          succeeded: '已完成',
          failed: '失败',
          cancelled: '已取消'
        } as Record<string, string>
      )[status] ?? status
    );
  }
  function severityLabel(severity: string) {
    return (
      (
        {
          critical: '严重',
          warning: '警告',
          reminder: '提醒',
          info: '提醒'
        } as Record<string, string>
      )[severity] ?? severity
    );
  }
  function successRate() {
    return summary.today_run_count
      ? Math.round(
          (summary.today_succeeded_runs / summary.today_run_count) * 100
        )
      : 0;
  }
  function taskRuns(taskId: string) {
    return runs.filter((run) => run.task_id === taskId);
  }

  async function load(targetScopeId = scopeId) {
    if (loading) return;
    loading = true;
    try {
      const [nextTasks, nextRuns, nextApplications, nextSummary, nextAlerts] =
        await Promise.all([
          api.inspectionTasks(targetScopeId),
          api.inspectionRuns(targetScopeId),
          api.inspectionApplications(targetScopeId),
          api.inspectionSummary(targetScopeId),
          api.inspectionAlerts(targetScopeId)
        ]);
      if (targetScopeId !== scopeId) return;
      tasks = nextTasks;
      runs = nextRuns;
      applications = nextApplications;
      summary = nextSummary;
      alerts = nextAlerts;
    } catch (error) {
      if (targetScopeId === scopeId)
        onError(describeError(error, '巡检数据加载失败'));
    } finally {
      loading = false;
      if (targetScopeId !== scopeId) void load(scopeId);
    }
  }

  function editTask(task: InspectionTask) {
    editingTask = task;
    editingId = task.id;
    name = task.name;
    description = task.description ?? '';
    cron = task.cron;
    targetScopeIds = [...task.target_scope_ids];
    targetIds = [...task.target_resource_ids];
    applicationIds = [...task.target_application_ids];
    selectedTargets = [
      ...targetScopeIds.map((id) => `scope:${id}`),
      ...targetIds.map((id) => `resource:${id}`),
      ...applicationIds.map((id) => `application:${id}`)
    ];
    taskLabels = Object.entries(task.labels ?? {}).map(([key, value]) =>
      value ? `${key}=${value}` : key
    );
    skillId = task.skill_id ?? '';
    expertId = task.expert_id ?? '';
    expertGroupId = task.expert_group_id ?? '';
    expertChoice = expertId
      ? `expert:${expertId}`
      : expertGroupId
        ? `group:${expertGroupId}`
        : '';
    timeoutSeconds = task.timeout_seconds ?? task.timeout / 1e9;
    retries = task.retries;
    maxToolCalls = task.max_tool_calls;
    maxTokens = task.max_tokens;
    taskDialogOpen = true;
  }
  function resetEditor() {
    editingId = '';
    editingTask = undefined;
    name = '';
    description = '';
    targetScopeIds = [];
    targetIds = [];
    applicationIds = [];
    selectedTargets = [];
    taskLabels = [];
    skillId = '';
    expertId = '';
    expertGroupId = '';
    expertChoice = '';
    timeoutSeconds = 120;
    retries = 1;
    maxToolCalls = 12;
    maxTokens = 1000000;
    taskDialogOpen = false;
  }
  function addTask() {
    resetEditor();
    taskDialogOpen = true;
  }
  function updateTargets(values: string[]) {
    selectedTargets = values;
    targetScopeIds = values
      .filter((value) => value.startsWith('scope:'))
      .map((value) => value.slice(6));
    targetIds = values
      .filter((value) => value.startsWith('resource:'))
      .map((value) => value.slice(9));
    applicationIds = values
      .filter((value) => value.startsWith('application:'))
      .map((value) => value.slice(12));
  }
  function updateExpertChoice(value: string) {
    expertChoice = value;
    expertId = value.startsWith('expert:') ? value.slice(7) : '';
    expertGroupId = value.startsWith('group:') ? value.slice(6) : '';
  }
  function taskLabelsObject(values: string[]) {
    return Object.fromEntries(
      values.map((item) => {
        const separator = item.indexOf('=');
        return separator < 0
          ? [item, '']
          : [item.slice(0, separator).trim(), item.slice(separator + 1).trim()];
      })
    );
  }
  async function createTask(status = 'active', debug = false) {
    busy = true;
    onError('');
    const submittedScope = scopeId;
    try {
      const body = {
        scope_id: scopeId,
        status,
        name,
        description: description || undefined,
        cron,
        target_scope_ids: targetScopeIds,
        target_resource_ids: targetIds,
        target_application_ids: applicationIds,
        target_labels: {},
        labels: taskLabelsObject(taskLabels),
        expert_id: expertId || undefined,
        expert_group_id: expertGroupId || undefined,
        skill_id: skillId || undefined,
        skill_version_id:
          editingTask?.skill_id === skillId
            ? editingTask.skill_version_id
            : undefined,
        expert_version_id:
          editingTask?.expert_id === expertId
            ? editingTask.expert_version_id
            : undefined,
        expert_group_version_id:
          editingTask?.expert_group_id === expertGroupId
            ? editingTask.expert_group_version_id
            : undefined,
        timeout_seconds: timeoutSeconds,
        retries,
        max_tool_calls: maxToolCalls,
        max_tokens: maxTokens
      };
      if (debug) {
        await api.debugInspectionTask(body);
        onNotice('已忽略定时计划并立即启动调试，不保存任务、不发送通知。');
      } else {
        const created = editingId
          ? await api.updateInspectionTask(editingId, body)
          : await api.createInspectionTask(body);
        if (submittedScope !== scopeId) return;
        tasks = [created, ...tasks.filter((task) => task.id !== created.id)];
        resetEditor();
        onNotice(status === 'disabled' ? '巡检任务已暂存并停用。' : '巡检任务已保存。');
        return;
      }
      await load();
    } catch (error) {
      onError(describeError(error, '创建巡检任务失败'));
    } finally {
      busy = false;
    }
  }
  async function runTask(task: InspectionTask) {
    busy = true;
    try {
      await api.startInspectionRun(task.id, scopeId);
      onNotice('已创建手动巡检运行。');
      await load();
    } catch (error) {
      onError(describeError(error, '创建巡检运行失败'));
    } finally {
      busy = false;
    }
  }
  async function setStatus(task: InspectionTask) {
    busy = true;
    try {
      const status = task.status === 'active' ? 'disabled' : 'active';
      await api.setInspectionTaskStatus(task.id, scopeId, status);
      await load();
      onNotice(status === 'active' ? '已启用巡检任务。' : '已停用巡检任务。');
    } catch (error) {
      onError(describeError(error, '更新巡检任务失败'));
    } finally {
      busy = false;
    }
  }
  async function deleteTask() {
    if (!deletingTask || busy) return;
    busy = true;
    deleteError = '';
    try {
      await api.deleteInspectionTask(deletingTask.id, scopeId);
      if (editingId === deletingTask.id) resetEditor();
      deletingTask = null;
      await load();
      onNotice('巡检任务已删除，历史报告保留。');
    } catch (error) {
      deleteError = describeError(error, '删除巡检任务失败');
    } finally {
      busy = false;
    }
  }
</script>

{#if deletingTask}<ModalDialog
    title="删除巡检任务"
    message={deleteError}
    {busy}
    confirmLabel="删除"
    confirmVariant="danger"
    onConfirm={deleteTask}
    onCancel={() => (deletingTask = null)}
    ><p>
      删除“{deletingTask.name}”后停止调度，取消尚未开始的执行；已运行的执行继续完成，历史报告和执行配置保留。
    </p></ModalDialog
  >{/if}

<section class="inspection-metrics" aria-label="巡检统计">
  <article class="inspection-metric">
    <span>巡检任务</span>
    <strong>{summary.task_count}</strong>
    <small>{summary.active_task_count} 个启用</small>
  </article>
  <article class="inspection-metric">
    <span>今日执行</span>
    <strong>{summary.today_run_count}</strong>
    <small>{summary.today_queued_runs} 个待执行</small>
  </article>
  <article class="inspection-metric">
    <span>执行失败</span>
    <strong class:danger={summary.today_failed_runs > 0}
      >{summary.today_failed_runs}</strong
    >
    <small>今日失败运行</small>
  </article>
  <article class="inspection-metric">
    <span>巡检告警</span>
    <strong class:danger={summary.today_alert_count > 0}
      >{summary.today_alert_count}</strong
    >
    <small>今日新增告警</small>
  </article>
  <article class="inspection-metric">
    <span>今日成功率</span>
    <strong>{summary.today_run_count ? `${successRate()}%` : '—'}</strong>
    <small>{summary.today_succeeded_runs} 次成功执行</small>
  </article>
</section>

{#if taskDialogOpen}<ModalDialog
    title={editingId ? '编辑巡检任务' : '新增巡检'}
    description="任务按运行环境时区执行；调试会立即运行，不使用定时计划。"
    confirmLabel={editingId ? '保存' : '创建'}
    confirmForm="inspection-task-form"
    dialogClass="inspection-task-dialog"
    size="wide"
    autoHeight={false}
    {busy}
    confirmDisabled={!name.trim() ||
      !cron.trim() ||
      selectedTargets.length === 0 ||
      (!description.trim() && !skillId && !expertChoice)}
    onCancel={resetEditor}
    ><svelte:fragment slot="actions">
      <button
        class="secondary"
        type="button"
        disabled={busy}
        on:click={() => createTask('disabled')}>暂存</button
      >
    </svelte:fragment>
    <form
      id="inspection-task-form"
      class="stack-form inspection-task-form"
      on:submit|preventDefault={() => createTask()}
    >
      <div class="form-grid inspection-primary-fields">
        <FormField label="任务名称" required
          ><TextInput bind:value={name} required maxlength={200} /></FormField
        >
        <FormField label="定时计划（Cron）" required
          ><TextInput
            bind:value={cron}
            required
            placeholder="0 * * * *"
          /></FormField
        >
        <FormField className="inspection-task-label-field" label="任务标签（通知规则匹配）">
          <DropdownSelect
            value={taskLabels}
            options={taskLabels.map((value) => ({ value, label: value }))}
            multiple
            allowCustom
            taggedSelection
            compactTags
            placeholder="输入标签或 key=value 后按回车"
            ariaLabel="任务标签"
            on:change={(event) => (taskLabels = event.detail as string[])}
          />
        </FormField>
      </div>
      <FormField label="巡检目标" required
        ><DropdownSelect
          value={selectedTargets}
          options={targetOptions}
          multiple
          selectionBehavior="add-only"
          searchable
          fieldSearchable
          fieldOptions={targetSearchFields}
          taggedSelection
          placeholder="选择团队、项目、资源或应用，可多选"
          ariaLabel="巡检目标"
          on:change={(event) => updateTargets(event.detail as string[])}
        /></FormField
      >
      <div class="form-grid inspection-assignment-fields">
        <FormField label="使用技能"
          ><DropdownSelect
            bind:value={skillId}
            options={skillOptions}
            searchable
            placeholder="选择技能（可选）"
            ariaLabel="使用技能"
          /></FormField
        >
        <FormField label="使用专家（组）"
          ><DropdownSelect
            value={expertChoice}
            options={expertChoiceOptions}
            searchable
            placeholder="选择专家或专家组（可选）"
            ariaLabel="使用专家或专家组"
            on:change={(event) => updateExpertChoice(String(event.detail))}
          /></FormField
        >
      </div>
      <FormField label="任务描述（可选）" asLabel={false}
        ><MarkdownEditor
          rows={12}
          bind:value={description}
          ariaLabel="任务描述"
          disabled={busy}
        /></FormField
      >
      <div class="inspection-description-actions">
        <small class="muted">描述、技能、专家或专家组至少填写一项。</small>
        <button
          type="button"
          class="inspection-template-link"
          disabled={busy}
          on:click={() =>
            (description = description
              ? `${description}\n\n${descriptionTemplate}`
              : descriptionTemplate)}>插入描述模板</button
        >
      </div>
      <details>
        <summary>高级设置</summary>
        <div class="form-grid advanced-fields">
          <FormField label="超时（秒）"
            ><TextInput
              type="number"
              min="1000"
              max="3600"
              bind:value={timeoutSeconds}
            /></FormField
          ><FormField label="重试次数"
            ><TextInput
              type="number"
              min="0"
              max="10"
              bind:value={retries}
            /></FormField
          ><FormField label="工具预算"
            ><TextInput
              type="number"
              min="1"
              max="100"
              bind:value={maxToolCalls}
            /></FormField
          ><FormField label="Token 预算"
            ><TextInput
              type="number"
              min="1000"
              max="1000000"
              bind:value={maxTokens}
            />
          </FormField>
        </div>
      </details>
      <button
        class="secondary inspection-debug-button"
        type="button"
        disabled={busy || !name.trim() || selectedTargets.length === 0}
        on:click={() => createTask('active', true)}>调试执行（立即运行）</button
      >
    </form></ModalDialog
  >{/if}

<section class="content-grid">
  <section class="inspection-list-grid wide-panel">
    <section class="panel">
      <div class="panel-heading">
        <div>
          <p class="eyebrow">TASKS</p>
          <h2>巡检任务</h2>
        </div>
        <div class="inspection-task-heading-actions">
          <span class="count">{tasks.length}</span>
          <button class="primary" type="button" on:click={addTask}
            >新增巡检</button
          >
        </div>
      </div>
      <ExpandableTable
        columns={taskColumns}
        rows={tasks}
        rowKey={(task) => task.id}
        expandable
        emptyText="当前作用域还没有巡检任务。"
      >
        <svelte:fragment slot="cell" let:row={task} let:column>
          {#if column.key === 'name'}<span class="task-name-cell"
              ><strong>{task.name}</strong><small
                >{task.description || '未填写任务描述'}</small
              ></span
            >{:else if column.key === 'schedule'}<span class="task-table-value"
              >{task.cron}</span
            >{:else if column.key === 'targets'}{task.target_scope_ids.length +
              task.target_resource_ids.length +
              task.target_application_ids.length} 个
          {:else if column.key === 'status'}<span
              class="task-status {task.status}">{statusLabel(task.status)}</span
            >{:else if column.key === 'actions'}<span class="task-table-actions"
              ><button
                class="quiet-button"
                disabled={busy}
                on:click|stopPropagation={() => editTask(task)}>编辑</button
              ><button
                class="quiet-button"
                disabled={busy || task.status !== 'active'}
                on:click|stopPropagation={() => runTask(task)}>立即运行</button
              ><button
                class="icon-button"
                disabled={busy}
                on:click|stopPropagation={() => setStatus(task)}
                data-tooltip={task.status === 'active' ? '停用任务' : '启用任务'}
                aria-label={task.status === 'active' ? '停用任务' : '启用任务'}
                ><svelte:component
                  this={task.status === 'active' ? PowerOff : Power}
                  size={15}
                /></button
              ><button
                class="secondary"
                disabled={busy}
                on:click|stopPropagation={() => {
                  deleteError = '';
                  deletingTask = task;
                }}>删除</button
              ></span
            >{/if}
        </svelte:fragment>
        <svelte:fragment slot="details" let:row={task}>
          <div class="task-history-list">
            <h3>执行历史（{taskRuns(task.id).length}）</h3>
            {#each taskRuns(task.id) as run}<article class="history-run">
                <div>
                  <strong
                    >{statusLabel(run.status)}{run.partial
                      ? ' · 部分报告'
                      : ''}</strong
                  >
                  <p>
                    {new Date(run.window_start).toLocaleString()} · 工具 {run.tool_call_count ??
                      0} 次 · {severityLabel(
                      run.result_level
                    )}{run.notification_requested ? ' · 已请求通知' : ''}
                  </p>
                  {#if run.report_markdown}<div
                      class="inspection-report diagnosis-markdown"
                    >
                      {@html renderDiagnosisMarkdown(run.report_markdown)}
                    </div>{/if}{#if run.error_message}<p class="danger-text">
                      {run.error_message}
                    </p>{/if}
                </div>
              </article>{:else}<p class="task-history-empty">
                尚无执行记录。
              </p>{/each}
          </div>
        </svelte:fragment>
      </ExpandableTable>
    </section>
    <section class="panel">
      <div class="panel-heading">
        <div>
          <p class="eyebrow">ALERTS</p>
          <h2>巡检告警</h2>
        </div>
        <DropdownSelect
          bind:value={alertSeverity}
          options={[
            { value: 'all', label: '全部级别' },
            { value: 'critical', label: '严重' },
            { value: 'warning', label: '警告' },
            { value: 'info', label: '提示' }
          ]}
          ariaLabel="告警级别"
        />
      </div>
      <div class="table-list alert-list">
        {#each filteredAlerts as alert}<article class="list-row alert-row">
            <div>
              <strong>{alert.title}</strong>
              <p>
                {alert.task_name} · {new Date(
                  alert.created_at
                ).toLocaleString()}
              </p>
            </div>
            <span class="alert-severity {alert.severity}"
              >{severityLabel(alert.severity)}</span
            >
          </article>{:else}<EmptyState className="empty-state"
            >当前范围暂无{alertSeverity === 'all'
              ? ''
              : severityLabel(alertSeverity)}告警。</EmptyState
          >{/each}
      </div>
    </section>
  </section>
</section>

<style>
  .inspection-metrics {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 12px;
    margin-top: 18px;
  }
  .inspection-metric {
    min-width: 0;
    padding: 14px 16px;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-divider);
    border-radius: 6px;
  }
  .inspection-metric span,
  .inspection-metric small {
    display: block;
    color: var(--theme-fg-muted);
    font-size: 0.78rem;
  }
  .inspection-metric strong {
    display: block;
    margin: 0.3rem 0;
    font-size: 1.45rem;
    font-variant-numeric: tabular-nums;
  }
  .inspection-metric strong.danger,
  .alert-severity.critical {
    color: var(--theme-danger);
  }
  .inspection-list-grid {
    display: grid;
    grid-template-columns: minmax(0, 3fr) minmax(0, 2fr);
    gap: 18px;
  }
  .task-name-cell,
  .task-table-value {
    display: grid;
    gap: 0.16rem;
  }
  .task-name-cell small {
    color: var(--theme-fg-muted);
    font-size: 0.76rem;
  }
  .task-status {
    color: var(--theme-success);
    font-size: 0.8rem;
    font-weight: 700;
  }
  .task-status.draft,
  .task-status.disabled {
    color: var(--theme-fg-muted);
  }
  .task-table-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
  }
  .task-history-list {
    padding: 0.7rem 0;
  }
  .task-history-list h3 {
    margin: 0 1.25rem 0.55rem;
    font-size: 0.88rem;
  }
  .history-run {
    padding: 0.8rem 1.25rem;
    border-top: 1px solid var(--theme-divider);
  }
  .history-run:first-child {
    border-top: 0;
  }
  .history-run strong,
  .history-run p,
  .alert-row p {
    margin: 0;
  }
  .history-run p,
  .alert-row p,
  .task-history-empty {
    margin: 0.3rem 0 0;
    color: var(--theme-fg-muted);
    font-size: 0.82rem;
  }
  .task-history-empty {
    padding: 0.8rem 1.25rem;
    margin: 0;
  }
  .alert-severity {
    flex: 0 0 auto;
    color: var(--theme-warning);
    font-size: 0.78rem;
    font-weight: 700;
  }
  .alert-severity.info {
    color: var(--theme-fg-muted);
  }
  .advanced-fields {
    margin-top: 0.75rem;
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  .inspection-task-form {
    gap: 14px;
  }
  .inspection-primary-fields {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  .inspection-task-label-field {
    grid-column: span 2;
  }
  .inspection-assignment-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .inspection-description-actions,
  .inspection-task-heading-actions {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
  }
  .inspection-template-link {
    padding: 0;
    border: 0;
    color: var(--theme-accent);
    background: transparent;
    text-decoration: underline;
    text-underline-offset: 2px;
  }
  .inspection-debug-button {
    justify-self: start;
  }
  :global(.dialog.inspection-task-dialog) {
    width: min(960px, calc(100vw - 32px));
    height: min(800px, calc(100vh - 32px));
    max-height: min(800px, calc(100vh - 32px));
  }
  @media (max-width: 760px) {
    .inspection-primary-fields {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .inspection-assignment-fields {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .advanced-fields {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  .inspection-report {
    max-height: 16rem;
    overflow: auto;
    white-space: pre-wrap;
    margin: 0.55rem 0 0;
    color: var(--theme-fg-muted);
    font: inherit;
  }
  .danger-text {
    color: var(--theme-danger);
  }
  @media (max-width: 980px) {
    .inspection-metrics {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
    .inspection-list-grid {
      grid-template-columns: 1fr;
    }
  }
  @media (max-width: 640px) {
    .inspection-primary-fields {
      grid-template-columns: 1fr;
    }
    .inspection-task-label-field {
      grid-column: auto;
    }
    .inspection-assignment-fields {
      grid-template-columns: 1fr;
    }
    .inspection-metrics {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .advanced-fields {
      grid-template-columns: 1fr;
    }
  }
</style>
