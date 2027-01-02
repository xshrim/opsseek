<script lang="ts">
  import { createStatusUpdates, withStatus } from '../../lib/statusUpdates';
  import InspectionTaskEditor from './InspectionTaskEditor.svelte';
  import InspectionRunHistory from './InspectionRunHistory.svelte';
  import InspectionTaskDetails from './InspectionTaskDetails.svelte';
  import { scopeContains, type ScopeChoice } from '../../lib/scope';
  import { freeSearchQuery } from '../../components/searchInput';
  import { onDestroy } from 'svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import { deleteSelected } from '../../lib/deleteSelected';
  import InspectionEvents from './InspectionEvents.svelte';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import TagList from '../../components/TagList.svelte';
  import { labelEntries } from './inspectionTargets';
  import SearchInput from '../../components/SearchInput.svelte';
  import Switch from '../../components/Switch.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import type { ReadonlyTableColumn } from '../../components/ReadonlyTable.svelte';
  import {
    api,
    type InspectionSummary,
    type InspectionTask,
    type Project,
    type Resource,
    type Team
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import { formatHourlyAverage } from '../../lib/format';
  import { localTimestamp } from '../../components/timeRange';
  import {
    History,
    Pencil,
    Play,
    Plus,
    RefreshCw,
    Trash2
  } from 'lucide-svelte';

  export let deliveryScopes: string[] = [];
  export let scopeId = '';
  const taskUpdates = createStatusUpdates(() => scopeId);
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
  let historyTick = 0;
  let eventPanel: InspectionEvents | undefined;
  let tab: 'tasks' | 'events' = 'tasks';
  let pending = false;
  let linkedTaskId = '';
  let taskTableKey = 0;
  function switchTab(next: typeof tab) {
    tab = next;
    document
      .getElementById('inspection-' + next + '-tab')
      ?.focus({ preventScroll: true });
  }
  function tabKey(event: KeyboardEvent) {
    if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
    event.preventDefault();
    switchTab(
      event.key === 'Home'
        ? 'tasks'
        : event.key === 'End'
          ? 'events'
          : tab === 'tasks'
            ? 'events'
            : 'tasks'
    );
  }
  function locateTask(id?: string, name = '') {
    switchTab('tasks');
    linkedTaskId = id ?? '';
    taskQuery = name;
    taskSearchFields = {};
    taskPage = 1;
    selectedTaskIds = [];
    taskTableKey++;
  }
  function showEvents(task: InspectionTask, eventId?: string) {
    switchTab('events');
    eventPanel?.show({ id: task.id, name: task.name, eventId });
  }
  function todayEvents() {
    switchTab('events');
    const start = summary.today_start
      ? new Date(summary.today_start)
      : new Date(new Date().setHours(0, 0, 0, 0));
    const end = summary.tomorrow_start
      ? new Date(summary.tomorrow_start)
      : new Date(start.getFullYear(), start.getMonth(), start.getDate() + 1);
    eventPanel?.show(undefined, {
      mode: 'fixed',
      from: localTimestamp(start),
      to: localTimestamp(new Date(end.getTime() - 1000))
    });
  }
  const emptySummary: InspectionSummary = {
    task_count: 0,
    active_task_count: 0,
    today_queued_runs: 0,
    today_run_count: 0,
    today_succeeded_runs: 0,
    today_failed_runs: 0,
    today_event_count: 0,
    event_count_24h: 0
  };
  let summary = emptySummary;
  $: canManage = new Set(manageScopes.map((item) => item.id));
  let taskQuery = '';
  let taskSearchFields: Record<string, string> = {};

  $: canExecute = new Set(executeScopes.map((item) => item.id));
  let busy = false;
  let deletingTask: InspectionTask | null = null;
  let selectedTaskIds: string[] = [];
  let taskDeleteTargets: InspectionTask[] = [];
  let deleteError = '';
  let scopeRequests = new AbortController();
  let loadedScopeId = '';
  let loading = false;
  let summaryGeneration = 0;
  let polling = false;
  const poll = setInterval(() => {
    if (scopeId && !document.hidden && !polling && !taskPageLoading)
      void load(true);
  }, 3000);
  onDestroy(() => {
    clearInterval(poll);
    scopeRequests.abort();
    taskPageGeneration++;
  });
  const taskColumns: ReadonlyTableColumn[] = [
    { key: 'name', label: '任务名称', width: '21%' },
    { key: 'schedule', label: '定时计划', width: '14%' },
    { key: 'targets', label: '巡检目标', width: '10%' },
    { key: 'labels', label: '任务标签' },
    { key: 'latest', label: '最近执行', width: '165px' },
    { key: 'status', label: '任务状态', width: '80px', align: 'center' },
    { key: 'actions', label: '操作', width: '200px', align: 'center' }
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
  $: taskFilterSignature = `${scopeId}|${linkedTaskId}|${taskQuery}|${JSON.stringify(taskSearchFields)}`;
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

  async function loadTaskPage(background = false) {
    const generation = ++taskPageGeneration;
    if (!background) {
      taskPageLoading = true;
      taskPageError = '';
      tasks = [];
    }
    try {
      const result = await api.inspectionTasks(
        scopeId,
        linkedTaskId ? '' : freeTaskQuery,
        taskPage,
        taskPageSize,
        linkedTaskId ? { task_id: linkedTaskId } : taskSearchFields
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
        const message = describeError(error, '巡检任务列表加载失败');
        if (!background) taskPageError = message;
        onError(message);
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
    tab = 'tasks';
    pending = false;
    summary = emptySummary;
    linkedTaskId = '';
    deletingTask = null;
    taskTableKey++;
    taskPageTotal = 0;
    selectedTaskIds = [];
    taskDeleteTargets = [];
    resetEditor();
    tasks = [];
    taskQuery = '';
    taskSearchFields = {};
    void load();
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
          info: '信息',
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
  async function load(background = false) {
    const generation = ++summaryGeneration;
    const pageGeneration = taskPageGeneration;
    const { signal } = scopeRequests;
    polling = true;
    loading = !background;
    try {
      const next = await api.inspectionSummary(
        scopeId,
        tasks.map((task) => task.id),
        signal
      );
      if (signal.aborted || generation !== summaryGeneration) return;
      if (
        summary.latest_event_id !== undefined &&
        next.latest_event_id &&
        next.latest_event_id !== summary.latest_event_id
      )
        pending = true;
      summary = next;
      if (pageGeneration === taskPageGeneration && next.last_runs) {
        const latest = next.last_runs;
        tasks = tasks.map((task) => {
          if (!Object.hasOwn(latest, task.id)) return task;
          const last_run = latest[task.id] ?? undefined;
          return last_run?.id === task.last_run?.id &&
            last_run?.status === task.last_run?.status
            ? task
            : { ...task, last_run };
        });
      }
      historyTick++;
      if (tab === 'events') eventPanel?.refreshNotifications();
    } catch (error) {
      if (!signal.aborted && generation === summaryGeneration && !background)
        onError(describeError(error, '巡检数据加载失败'));
    } finally {
      if (generation === summaryGeneration) {
        polling = false;
        loading = false;
      }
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
    try {
      const scope = task.scope_id;
      await api.startInspectionRun(task.id, scope);
      if (signal.aborted) return;
      onNotice('已创建手动巡检运行。');
      await load();
    } catch (error) {
      if (!signal.aborted) onError(describeError(error, '创建巡检运行失败'));
    } finally {
      busy = false;
    }
  }
  function setStatus(task: InspectionTask) {
    if (busy || !canManage.has(task.scope_id)) return;
    void taskUpdates.toggle(
      task,
      (status) => api.setInspectionTaskStatus(task.id, task.scope_id, status),
      (_, status) => {
        tasks = withStatus(tasks, { id: task.id, status });
        // The status endpoint returns no task. Sync revision and scheduling in place.
        void loadTaskPage(!taskPageLoading);
        void load(true);
        onNotice(status === 'active' ? '已启用巡检任务。' : '已停用巡检任务。');
      },
      (error) => onError(describeError(error, '更新巡检任务失败'))
    );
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

<section class="inspection-metrics summary-grid" aria-label="巡检统计">
  <article>
    <span
      ><button
        class="metric-link"
        aria-label="查看全部巡检任务"
        on:click={() => locateTask()}
      ></button>巡检任务</span
    >
    <strong>{summary.task_count}</strong>
    <small>{summary.active_task_count} 个启用</small>
  </article>
  <article>
    <span>今日执行</span>
    <strong>{summary.today_run_count}</strong>
    <small
      >{summary.today_failed_runs} 次失败 · {summary.today_queued_runs} 个待执行</small
    >
  </article>
  <article>
    <span
      ><button
        class="metric-link"
        aria-label="查看今日巡检事件"
        on:click={todayEvents}
      ></button>巡检事件</span
    >
    <strong>{summary.today_event_count}</strong>
    <small>今日新增事件</small>
  </article>
  <article data-tooltip="近 24 小时新增巡检事件数 ÷ 24">
    <span>事件频率</span>
    <strong>{formatHourlyAverage(summary.event_count_24h)}</strong>
    <small>近24小时共 {summary.event_count_24h} 次</small>
  </article>
  <article>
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
<section class="panel inspection-content">
  <div class="inspection-tabs" role="tablist" aria-label="巡检视图">
    {#each ['tasks', 'events'] as key}
      <button
        type="button"
        role="tab"
        id={'inspection-' + key + '-tab'}
        aria-controls={'inspection-' + key}
        aria-selected={tab === key}
        tabindex={tab === key ? 0 : -1}
        on:click={() => {
          if (key === 'events') eventPanel?.revisit();
          switchTab(key === 'tasks' ? 'tasks' : 'events');
        }}
        data-tooltip={key === 'events' && pending
          ? '有新事件，点击查看'
          : undefined}
        on:keydown={tabKey}
      >
        {key === 'tasks'
          ? '巡检任务'
          : '巡检事件'}{#if key === 'events' && pending}<i></i>{/if}
      </button>
    {/each}
  </div>
  <div
    class="inspection-view inspection-task-panel"
    role="tabpanel"
    id="inspection-tasks"
    aria-labelledby="inspection-tasks-tab"
    hidden={tab !== 'tasks'}
  >
    <div class="inspection-tools">
      <SearchInput
        bind:value={taskQuery}
        fieldSearchable
        fieldOptions={taskSearchOptions}
        width="100%"
        height="34px"
        placeholder="搜索巡检任务或输入 name:"
        ariaLabel="搜索巡检任务"
        on:fields={(event) => {
          linkedTaskId = '';
          taskSearchFields = event.detail;
        }}
      />
      <div class="searchable-heading-actions">
        <button
          class="secondary"
          type="button"
          disabled={loading}
          on:click={() => {
            void load();
            void loadTaskPage();
          }}
          data-tooltip="刷新巡检任务"
          aria-label="刷新巡检任务"
          ><RefreshCw size={15} class={loading ? 'spin' : ''} /><span>刷新</span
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
    {#key taskTableKey}
      <ExpandableTable
        fillPanel
        singleExpand
        initialExpandedId={linkedTaskId}
        canSelectRow={(task) => canManage.has(task.scope_id)}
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
            (linkedTaskId
              ? '该任务已删除或当前不可见，仍可在巡检事件中查看历史报告。'
              : taskQuery.trim()
                ? '没有匹配的巡检任务。'
                : '当前作用域还没有巡检任务。')}
      >
        <svelte:fragment slot="cell" let:row={task} let:column>
          {#if column.key === 'name'}<span class="task-name-cell"
              ><strong data-tooltip={task.description}>{task.name}</strong>
              <small data-tooltip={ownerPath(task.scope_id, scopes)}
                >{ownerLabel(task.scope_id, scopes)}</small
              ></span
            >
          {:else if column.key === 'latest'}
            {@const latest = task.last_run}
            {#if latest}<span class="task-table-value"
                >{localTimestamp(new Date(latest.window_start)).replace(
                  'T',
                  ' '
                )}<small class:failed={latest.status === 'failed'}
                  >{statusLabel(latest.status)}</small
                ></span
              >{:else}尚未执行{/if}
          {:else if column.key === 'schedule'}<span class="task-table-value"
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
          {:else if column.key === 'status'}<Switch
              checked={$taskUpdates.get(task.id) ?? task.status === 'active'}
              pending={$taskUpdates.has(task.id)}
              disabled={busy || !canManage.has(task.scope_id)}
              ariaLabel={task.status === 'active' ? '停用任务' : '启用任务'}
              tooltip={task.status === 'active' ? '停用任务' : '启用任务'}
              on:change={() => void setStatus(task)}
            />{:else if column.key === 'actions'}<span
              class="task-table-actions"
            >
              <button
                class="icon-button list-action"
                aria-label="立即运行"
                data-tooltip="立即运行"
                disabled={busy ||
                  task.status !== 'active' ||
                  !canExecute.has(task.scope_id)}
                on:click={() => runTask(task)}><Play size={15} /></button
              >
              <button
                class="icon-button list-action"
                aria-label="查看事件"
                data-tooltip="查看事件"
                on:click={() => showEvents(task)}><History size={15} /></button
              >
              <button
                class="icon-button edit-action"
                aria-label="编辑"
                data-tooltip="编辑任务"
                disabled={busy || !canManage.has(task.scope_id)}
                on:click={() => openEditor(task)}><Pencil size={15} /></button
              >
              <button
                class="icon-button delete-action"
                aria-label="删除"
                data-tooltip="删除"
                disabled={busy || !canManage.has(task.scope_id)}
                on:click={() => {
                  deleteError = '';
                  deletingTask = task;
                }}><Trash2 size={15} /></button
              >
            </span>{/if}
        </svelte:fragment>
        <svelte:fragment slot="details" let:row={task}>
          <InspectionTaskDetails
            {task}
            scopeLabel={ownerPath(task.scope_id, scopes)}
            {statusLabel}
          />
          <InspectionRunHistory
            onEvents={() => showEvents(task)}
            onReport={(id) => showEvents(task, id)}
            {task}
            {historyTick}
            {executableTargets}
            {statusLabel}
            {levelLabel}
            {describeError}
          />
        </svelte:fragment>
      </ExpandableTable>{/key}
    <Pagination
      page={taskPage}
      total={taskPageTotal}
      onPageChange={(page) => (taskPage = page)}
    />
  </div>
  {#key scopeId}<InspectionEvents
      {onNotice}
      {deliveryScopes}
      active={tab === 'events'}
      bind:pending
      onTask={locateTask}
      bind:this={eventPanel}
      {scopeId}
      {onError}
      {levelLabel}
      {describeError}
    />{/key}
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
  .inspection-metrics {
    grid-template-columns: repeat(5, minmax(0, 1fr));
    margin-top: var(--page-content-top-gap);
    flex: none;
  }
  .inspection-metrics article {
    position: relative;
  }
  .metric-link {
    padding: 0;
    position: absolute;
    inset: 0;
    width: 100%;
    border: 0;
    background: transparent;
    cursor: pointer;
    border-radius: inherit;
  }
  .metric-link:hover {
    outline: 1px solid var(--theme-action);
  }
  .inspection-content {
    margin-top: var(--summary-content-gap);
    flex: 1 1 0;
    min-height: 260px;
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    grid-template-rows: auto auto minmax(0, 1fr) auto;
    container-type: inline-size;
  }
  .inspection-content :global(.inspection-view:not([hidden])) {
    display: contents;
  }
  .inspection-content :global(.inspection-view[hidden]) {
    display: none;
  }
  .inspection-tabs {
    display: flex;
    align-items: stretch;
    padding-left: 16px;
    gap: 20px;
  }
  .inspection-tabs button {
    position: relative;
    background: transparent;
    color: var(--theme-fg-muted);
    border: 0;
    padding: 0 2px;
    cursor: pointer;
    font-weight: 650;
    font-size: 14px;
    white-space: nowrap;
  }
  .inspection-tabs button[aria-selected='true'],
  .inspection-tabs button:hover {
    color: var(--theme-action);
  }
  .inspection-tabs button[aria-selected='true']::after {
    content: '';
    position: absolute;
    inset: auto 0 0;
    height: 2px;
    background: currentColor;
  }
  .inspection-tabs i {
    position: absolute;
    top: 25%;
    right: -6px;
    background: var(--theme-danger);
    width: 6px;
    height: 6px;
    border-radius: 50%;
  }
  .inspection-content :global(.inspection-tools) {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    min-height: 60px;
    padding: 10px 15px;
    flex-wrap: wrap;
    min-width: 0;
  }
  .inspection-content :global(.inspection-tools .search-input-shell) {
    flex: 1 1 145px;
    max-width: 330px;
    min-width: 0;
  }
  .inspection-content :global(.inspection-event-heading .search-input-shell) {
    flex-basis: 110px;
  }
  .inspection-content :global(.expandable-table-container) {
    grid-column: 1/-1;
    grid-row: 3;
  }
  .inspection-content :global(.expandable-table) {
    min-width: 960px;
    table-layout: fixed;
  }
  .inspection-content :global(.inspection-events .expandable-table) {
    min-width: 1080px;
  }
  .inspection-content :global(.expandable-table th) {
    position: sticky;
    top: 0;
    z-index: 1;
  }
  .inspection-content :global(.expandable-table td) {
    overflow-wrap: anywhere;
  }
  .inspection-content
    :global(.expandable-table tbody tr:not(.expandable-table-details-row) td) {
    height: 49px;
  }
  .inspection-content :global(.expandable-table-scroll) {
    scroll-padding-top: 36px;
  }
  .inspection-content :global(.pagination) {
    grid-column: 1/-1;
    grid-row: 4;
    border-radius: 0 0 6px 6px;
  }
  .task-table-value small {
    color: var(--theme-fg-muted);
  }
  .task-table-value small.failed {
    color: var(--theme-danger);
  }
  .task-name-cell > * {
    white-space: nowrap;
    text-overflow: ellipsis;
    overflow: hidden;
  }
  .task-name-cell,
  .task-table-value {
    display: grid;
    gap: 0.16rem;
  }
  .task-name-cell small {
    color: var(--theme-fg-muted);
  }
  .task-labels {
    min-width: 60px;
    contain: inline-size;
  }
  .task-table-actions {
    display: flex;
    justify-content: center;
    align-items: center;
    white-space: nowrap;
    flex-wrap: wrap;
    gap: 4px;
  }
  @media (max-width: 980px) {
    .inspection-metrics {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
  }
  @media (max-width: 640px) {
    .inspection-metrics {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  @container (max-width:720px) {
    .inspection-tabs {
      grid-column: 1/-1;
      grid-row: 1;
      height: 43px;
    }
    .inspection-content :global(.inspection-tools) {
      grid-column: 1/-1;
      grid-row: 2;
      justify-content: flex-start;
      min-height: 0;
    }

    .inspection-content :global(.inspection-tools .search-input-shell) {
      max-width: none;
    }
  }
  @container (max-width:540px) {
    .inspection-content :global(.searchable-heading-actions button span) {
      display: none;
    }
    .inspection-content :global(.searchable-heading-actions button) {
      padding: 0;
      width: 32px;
    }
    .inspection-content :global(.inspection-tools) {
      padding: 8px;
    }
  }
</style>
