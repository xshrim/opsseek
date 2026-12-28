<script lang="ts">
  import InspectionTaskEditor from './InspectionTaskEditor.svelte';
  import InspectionRunHistory from './InspectionRunHistory.svelte';
  import { scopeContains, type ScopeChoice } from '../../lib/scope';
  import { freeSearchQuery } from '../../components/searchInput';
  import { activeRun, mergeRuns, readActiveRuns } from './inspectionHistory';
  import { onDestroy } from 'svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import { deleteSelected } from '../../lib/deleteSelected';
  import InspectionEvents from './InspectionEvents.svelte';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import TagList from '../../components/TagList.svelte';
  import { labelEntries } from './inspectionTargets';
  import SearchInput from '../../components/SearchInput.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import type { ReadonlyTableColumn } from '../../components/ReadonlyTable.svelte';
  import {
    api,
    type InspectionRun,
    type InspectionSummary,
    type InspectionTask,
    type Project,
    type Resource,
    type Team
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import { Plus, Power, PowerOff, RefreshCw, Trash2 } from 'lucide-svelte';

  export let scopeId = '';
  export let scopes: ScopeChoice[] = [];
  export let executeScopes: ScopeChoice[] = [];
  export let manageScopes: ScopeChoice[] = [];
  const levelNames: Record<string, string> = {
    platform: '平台',
    team: '团队',
    project: '项目'
  };
  function ownerLabel(id: string, choices: ScopeChoice[]) {
    const item = choices.find((s) => s.id === id);
    return item ? levelNames[item.type] + ' · ' + item.name : scopeName(id);
  }
  function ownerPath(id: string, choices: ScopeChoice[]) {
    const path: string[] = [];
    for (
      let item = choices.find((s) => s.id === id);
      item;
      item = choices.find((s) => s.id === item?.parentId)
    )
      path.unshift(item.name);
    return path.join(' / ');
  }
  $: ownerOptions = manageScopes
    .filter((s) => scopeContains(scopes, scopeId, s.id))
    .map((s) => ({
      value: s.id,
      label: ownerLabel(s.id, scopes),
      description: ownerPath(s.id, scopes)
    }));
  export let executableTargets: Resource[] = [];
  export let teams: Team[] = [];
  export let projects: Project[] = [];

  export let scopeName: (id: string) => string;
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;

  let tasks: InspectionTask[] = [];
  let taskPageTotal = 0;
  let taskPageGeneration = 0;
  let taskPageLoading = false;
  let taskPageError = '';
  let runs: InspectionRun[] = [];
  let eventPanel: InspectionEvents | undefined;
  let summary: InspectionSummary = {
    task_count: 0,
    active_task_count: 0,
    today_queued_runs: 0,
    today_run_count: 0,
    today_succeeded_runs: 0,
    today_failed_runs: 0,
    today_event_count: 0
  };
  let taskQuery = '';
  let taskSearchFields: Record<string, string> = {};

  $: canExecute = new Set(executeScopes.map((item) => item.id));
  let busy = false;
  let deletingTask: InspectionTask | null = null;
  let selectedTaskIds: string[] = [];
  let taskDeleteTargets: InspectionTask[] = [];
  let deleteError = '';
  let poll: ReturnType<typeof setInterval> | undefined;
  let scopeRequests = new AbortController();
  let polling = false;
  onDestroy(() => {
    clearInterval(poll);
    scopeRequests.abort();
  });
  $: if (runs.some(activeRun)) {
    if (!poll) poll = setInterval(() => void refreshActive(), 3000);
  } else {
    clearInterval(poll);
    poll = undefined;
  }
  async function refreshActive() {
    if (polling || loading) return;
    const { signal } = scopeRequests;
    polling = true;
    try {
      const { updates, removed } = await readActiveRuns(scopeId, runs, signal);
      if (signal.aborted) return;
      const finished =
        updates.some((run) => !activeRun(run)) || removed.length > 0;
      runs = mergeRuns(runs, updates, removed);
      if (finished) {
        void eventPanel?.refresh();
        const next = await api.inspectionSummary(scopeId);
        if (!signal.aborted) summary = next;
      }
    } catch (error) {
      if (!signal.aborted) onError(describeError(error, '巡检状态加载失败'));
    } finally {
      if (!signal.aborted) polling = false;
    }
  }

  let loadedScopeId = '';
  let loading = false;
  const taskColumns: ReadonlyTableColumn[] = [
    { key: 'name', label: '任务', width: '20%' },
    { key: 'scope', label: '级别', width: '13%' },
    { key: 'schedule', label: '计划', width: '12%' },
    { key: 'targets', label: '目标', width: '10%' },
    { key: 'labels', label: '标签' },
    { key: 'status', label: '状态', width: '56px', align: 'right' },
    { key: 'actions', label: '操作', width: '220px', align: 'right' }
  ];
  const taskSearchOptions = [
    { key: 'name', label: '名称', placeholder: '输入任务名称' },
    { key: 'schedule', label: '计划', placeholder: '输入 Cron 计划' },
    { key: 'target', label: '目标', placeholder: '输入目标 ID' },
    { key: 'status', label: '状态', placeholder: '输入任务状态' }
  ];

  $: freeTaskQuery = freeSearchQuery(
    taskQuery,
    taskSearchOptions
  ).toLocaleLowerCase();

  let taskPage = 1;
  $: taskPageSize = $pageSizePreference;
  let previousTaskFilterSignature = '';
  $: taskFilterSignature = `${scopeId}|${taskQuery}|${JSON.stringify(taskSearchFields)}`;
  $: if (taskFilterSignature !== previousTaskFilterSignature) {
    previousTaskFilterSignature = taskFilterSignature;
    taskPage = 1;
  }
  $: taskPageCount = Math.max(1, Math.ceil(taskPageTotal / taskPageSize));
  $: if (taskPage > taskPageCount) taskPage = taskPageCount;
  $: taskRequestSignature = `${taskFilterSignature}|${taskPage}|${taskPageSize}`;
  let previousTaskRequestSignature = '';
  $: if (scopeId && taskRequestSignature !== previousTaskRequestSignature) {
    previousTaskRequestSignature = taskRequestSignature;
    void loadTaskPage();
  }

  async function loadTaskPage() {
    const generation = ++taskPageGeneration;
    taskPageLoading = true;
    taskPageError = '';
    tasks = [];
    try {
      const result = await api.inspectionTasks(
        scopeId,
        freeTaskQuery,
        taskPage,
        taskPageSize,
        taskSearchFields
      );
      if (generation !== taskPageGeneration || scopeId !== loadedScopeId)
        return;
      tasks = result.items;
      selectedTaskIds = selectedTaskIds.filter((id) =>
        result.items.some((item) => item.id === id)
      );
      taskPageTotal = result.total ?? result.items.length;
    } catch (error) {
      if (generation === taskPageGeneration) {
        taskPageError = describeError(error, '巡检任务列表加载失败');
        onError(describeError(error, '巡检任务列表加载失败'));
      }
    } finally {
      if (generation === taskPageGeneration) taskPageLoading = false;
    }
  }

  $: if (scopeId && scopeId !== loadedScopeId) {
    scopeRequests.abort();
    scopeRequests = new AbortController();
    polling = false;
    loadedScopeId = scopeId;
    selectedTaskIds = [];
    taskDeleteTargets = [];
    resetEditor();
    tasks = [];
    runs = [];
    taskQuery = '';
    taskSearchFields = {};
    void load(scopeId);
  }

  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前账号没有执行此操作的权限。',
      unauthorized: '会话已过期，请重新登录。'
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
          cancelled: '已取消',
          pending: '待检查',
          not_checked: '未采集',
          forbidden: '无权限'
        } as Record<string, string>
      )[status] ?? status
    );
  }
  function levelLabel(level: string) {
    return (
      (
        {
          normal: '正常',
          critical: '严重',
          warning: '警告',
          notice: '提示'
        } as Record<string, string>
      )[level] ?? level
    );
  }
  function successRate() {
    return summary.today_run_count
      ? Math.round(
          (summary.today_succeeded_runs / summary.today_run_count) * 100
        )
      : 0;
  }
  async function load(targetScopeId = scopeId) {
    if (loading) return;
    loading = true;
    try {
      const [nextRuns, nextSummary] = await Promise.all([
        api.inspectionRuns(targetScopeId, { signal: scopeRequests.signal }),
        api.inspectionSummary(targetScopeId)
      ]);
      if (targetScopeId !== scopeId) return;
      const activeIDs = new Set(runs.filter(activeRun).map((run) => run.id));
      runs = mergeRuns(runs, nextRuns.items);
      if (
        nextRuns.items.some((run) => activeIDs.has(run.id) && !activeRun(run))
      )
        void eventPanel?.refresh();

      summary = nextSummary;
    } catch (error) {
      if (targetScopeId === scopeId)
        onError(describeError(error, '巡检数据加载失败'));
    } finally {
      loading = false;
      if (targetScopeId !== scopeId) void load(scopeId);
    }
  }

  let taskDialogOpen = false;
  let editingTask: InspectionTask | undefined;
  function resetEditor() {
    taskDialogOpen = false;
    editingTask = undefined;
  }
  function openEditor(task?: InspectionTask) {
    editingTask = task;
    taskDialogOpen = true;
  }
  function saved(status: string) {
    resetEditor();
    onNotice(status === 'draft' ? '巡检草稿已保存。' : '巡检任务已保存。');
    void loadTaskPage();
    void load();
  }
  async function runTask(task: InspectionTask) {
    busy = true;
    const { signal } = scopeRequests;
    let created = false;
    try {
      const scope = task.scope_id;
      const { run_id } = await api.startInspectionRun(task.id, scope);
      if (signal.aborted) return;
      created = true;
      onNotice('已创建手动巡检运行。');
      const page = await api.inspectionRuns(scope, {
        runIds: [run_id],
        signal
      });
      if (signal.aborted) return;
      runs = mergeRuns(runs, page.items);
      if (page.items.some((run) => !activeRun(run))) void eventPanel?.refresh();
      const currentSummary = await api.inspectionSummary(scopeId);
      if (!signal.aborted) summary = currentSummary;
    } catch (error) {
      if (!signal.aborted)
        onError(
          describeError(
            error,
            created ? '巡检已创建，刷新状态失败' : '创建巡检运行失败'
          )
        );
    } finally {
      busy = false;
    }
  }
  async function setStatus(task: InspectionTask) {
    busy = true;
    try {
      const status = task.status === 'active' ? 'disabled' : 'active';
      await api.setInspectionTaskStatus(task.id, task.scope_id, status);
      await loadTaskPage();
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
      await api.deleteInspectionTask(deletingTask.id, deletingTask.scope_id);
      await loadTaskPage();
      deletingTask = null;
      await load();
      onNotice('巡检任务已删除，历史报告保留。');
    } catch (error) {
      deleteError = describeError(error, '删除巡检任务失败');
    } finally {
      busy = false;
    }
  }
  function requestSelectedTasksDelete() {
    taskDeleteTargets = selectedTaskIds
      .map((id) => tasks.find((task) => task.id === id))
      .filter((task): task is InspectionTask => Boolean(task));
  }
  async function deleteSelectedTasks() {
    const targets = taskDeleteTargets;
    if (!targets.length || busy) return;
    busy = true;
    try {
      const { failedIds, failure } = await deleteSelected(
        targets,
        (task) => api.deleteInspectionTask(task.id, task.scope_id),
        describeError
      );
      if (targets !== taskDeleteTargets) return;
      selectedTaskIds = failedIds;
      taskDeleteTargets = [];
      await Promise.all([loadTaskPage(), load()]);
      if (failure) onError(failure);
      else onNotice(`已删除 ${targets.length} 个巡检任务，历史报告保留。`);
    } catch (error) {
      onError(describeError(error, '批量删除巡检任务失败'));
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
    <span>巡检事件</span>
    <strong class:danger={summary.today_event_count > 0}
      >{summary.today_event_count}</strong
    >
    <small>今日新增事件</small>
  </article>
  <article class="inspection-metric">
    <span>今日成功率</span>
    <strong>{summary.today_run_count ? `${successRate()}%` : '—'}</strong>
    <small>{summary.today_succeeded_runs} 次成功执行</small>
  </article>
</section>

{#if taskDialogOpen}
  <InspectionTaskEditor
    {editingTask}
    {scopeId}
    {scopes}
    {ownerOptions}
    {executableTargets}
    {teams}
    {projects}
    {scopeName}
    {canExecute}
    {onError}
    {describeError}
    onClose={resetEditor}
    onSaved={saved}
  />
{/if}
<section class="content-grid">
  <section class="inspection-list-grid wide-panel">
    <section class="panel inspection-task-panel">
      <div class="panel-heading searchable-heading">
        <div class="inspection-heading-copy">
          <h2>巡检任务 <small>TASKS</small></h2>
          <p>{taskPageTotal} 条巡检任务</p>
        </div>
        <SearchInput
          bind:value={taskQuery}
          fieldSearchable
          fieldOptions={taskSearchOptions}
          width="100%"
          height="34px"
          placeholder="搜索巡检任务或输入 name:"
          ariaLabel="搜索巡检任务"
          on:fields={(event) => (taskSearchFields = event.detail)}
        />
        <div class="searchable-heading-actions">
          <button
            class="secondary"
            type="button"
            disabled={loading}
            on:click={() => {
              void load(scopeId);
              void loadTaskPage();
            }}
            data-tooltip="刷新巡检任务"
            aria-label="刷新巡检任务"
            ><RefreshCw size={15} class={loading ? 'spin' : ''} /><span
              >刷新</span
            ></button
          ><button
            class="danger-button"
            type="button"
            disabled={busy || taskPageLoading || selectedTaskIds.length === 0}
            on:click={requestSelectedTasksDelete}
            aria-label="删除任务"
            data-tooltip="删除任务"
            ><Trash2 size={15} /><span>删除任务</span></button
          ><button
            class="primary"
            type="button"
            disabled={!ownerOptions.length}
            on:click={() => openEditor()}
            aria-label="新增巡检"
            data-tooltip="新增巡检"
            ><Plus size={16} /><span>新增巡检</span></button
          >
        </div>
      </div>
      <ExpandableTable
        columns={taskColumns}
        rows={tasks}
        rowKey={(task) => task.id}
        expandable
        selectable
        selectedIds={selectedTaskIds}
        onSelectionChange={(ids) => (selectedTaskIds = ids)}
        emptyRowBorder={false}
        emptyText={taskPageLoading
          ? '正在加载巡检任务…'
          : taskPageError ||
            (taskQuery.trim()
              ? '没有匹配的巡检任务。'
              : '当前作用域还没有巡检任务。')}
      >
        <svelte:fragment slot="cell" let:row={task} let:column>
          {#if column.key === 'name'}<span class="task-name-cell"
              ><strong>{task.name}</strong><small
                >{task.description || '未填写任务描述'}</small
              ></span
            >{:else if column.key === 'scope'}<span
              class="task-table-value"
              data-tooltip={ownerPath(task.scope_id, scopes)}
              >{ownerLabel(task.scope_id, scopes)}</span
            >{:else if column.key === 'schedule'}<span class="task-table-value"
              >{task.cron}</span
            >{:else if column.key === 'targets'}{task.target_scope_ids.length +
              task.target_resource_ids.length +
              task.target_application_ids.length} 个
          {:else if column.key === 'labels'}
            {@const tags = labelEntries(task.labels)}
            <div
              class="task-labels"
              data-tooltip={tags.join('\n') || undefined}
            >
              <TagList
                {tags}
                fit
                wrap={false}
                tooltipOnTruncate={false}
                emptyText="未设置标签"
              />
            </div>
          {:else if column.key === 'status'}<span
              class="task-status {task.status}">{statusLabel(task.status)}</span
            >{:else if column.key === 'actions'}<span class="task-table-actions"
              ><button
                class="quiet-button"
                disabled={busy}
                on:click|stopPropagation={() => openEditor(task)}>编辑</button
              ><button
                class="quiet-button"
                disabled={busy ||
                  task.status !== 'active' ||
                  !canExecute.has(task.scope_id)}
                on:click|stopPropagation={() => runTask(task)}>立即运行</button
              ><button
                class="icon-button"
                disabled={busy}
                on:click|stopPropagation={() => setStatus(task)}
                data-tooltip={task.status === 'active'
                  ? '停用任务'
                  : '启用任务'}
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
          <InspectionRunHistory
            {task}
            history={runs.filter((run) => run.task_id === task.id)}
            {executableTargets}
            {statusLabel}
            {levelLabel}
            {describeError}
            updateRuns={(items) => (runs = mergeRuns(runs, items))}
          />
        </svelte:fragment>
      </ExpandableTable>
      <Pagination
        page={taskPage}
        total={taskPageTotal}
        onPageChange={(page) => (taskPage = page)}
      />
    </section>
    <InspectionEvents
      bind:this={eventPanel}
      {scopeId}
      {onError}
      {levelLabel}
      {describeError}
    />
  </section>
</section>
{#if taskDeleteTargets.length}
  <DeleteConfirmationDialog
    title={taskDeleteTargets.length === 1
      ? `删除巡检任务“${taskDeleteTargets[0].name}”？`
      : `删除 ${taskDeleteTargets.length} 个巡检任务？`}
    name={taskDeleteTargets.length === 1
      ? taskDeleteTargets[0].name
      : `删除 ${taskDeleteTargets.length} 个巡检任务`}
    description={taskDeleteTargets.length === 1
      ? '删除后停止调度，历史报告和执行配置保留。'
      : `即将删除所选的 ${taskDeleteTargets.length} 个巡检任务，历史报告和执行配置保留。`}
    impact="此操作不可撤销。"
    {busy}
    onCancel={() => (taskDeleteTargets = [])}
    onConfirm={deleteSelectedTasks}
  />
{/if}

<style>
  .inspection-task-panel {
    display: flex;
    flex-direction: column;
  }
  .inspection-task-panel :global(.pagination) {
    margin-top: auto;
  }
  .inspection-heading-copy {
    min-width: 0;
  }
  .inspection-heading-copy h2 {
    margin: 0;
    color: var(--theme-fg-strong);
    font-size: 16px;
    white-space: nowrap;
  }
  .inspection-heading-copy h2 small {
    margin-left: 5px;
    color: var(--theme-fg-muted);
    font-size: 12px;
    font-weight: 600;
    letter-spacing: 0.04em;
    vertical-align: middle;
  }
  .inspection-heading-copy p {
    margin: 5px 0 0;
    color: var(--theme-fg-muted);
    font-size: 12px;
    line-height: 1.2;
    white-space: nowrap;
  }
  .inspection-metrics {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 12px;
    margin-top: var(--page-content-top-gap);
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
  .inspection-metric strong.danger {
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
  .task-labels {
    min-width: 60px;
    contain: inline-size;
  }
  .task-status {
    white-space: nowrap;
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
    justify-content: flex-end;
    align-items: center;
    white-space: nowrap;
    flex-wrap: wrap;
    gap: 0.35rem;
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
    .inspection-metrics {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
