<script lang="ts">
  import { changedFields } from '../../lib/changes';
  import { scopeContains, type ScopeChoice } from '../../lib/scope';
  import { tick } from 'svelte';
  import { providerModelGroups } from '../../lib/workspace';
  import { applicationRuntimeLabel } from '../../lib/applicationRuntime';
  import { freeSearchQuery } from '../../components/searchInput';
  import {
    activeRun,
    mergeRuns,
    readActiveRuns,
    readEvidenceDirectory
  } from './inspectionHistory';
  import { onDestroy } from 'svelte';
  import InspectionDebug from './InspectionDebug.svelte';
  import MarkdownEditor from '../../components/MarkdownEditor.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import { deleteSelected } from '../../lib/deleteSelected';
  import EmptyState from '../../components/EmptyState.svelte';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import LoadMore from '../../components/LoadMore.svelte';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import type { ReadonlyTableColumn } from '../../components/ReadonlyTable.svelte';
  import {
    api,
    type Application,
    type ExecutionEvidence,
    type ExpertCatalogItem,
    type ExpertGroupCatalogItem,
    type InspectionEvent,
    type InspectionRun,
    type ListResult,
    type InspectionSummary,
    type InspectionTask,
    type InspectionTargetPreview,
    type Project,
    type Resource,
    type SkillCatalogItem,
    type Team
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import { renderDiagnosisMarkdown } from '../diagnosis/diagnosisMarkdown';
  import {
    ChevronRight,
    Plus,
    Power,
    PowerOff,
    RefreshCw,
    Trash2
  } from 'lucide-svelte';

  export let scopeId = '';
  export let scopes: ScopeChoice[] = [];
  export let manageScopes: ScopeChoice[] = [];
  let currentOnly = false;
  let owner = '';
  let scopeMessage = '';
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
  let taskRunHasMore: Record<string, boolean> = {};
  let taskRunCursor: Record<string, string | undefined> = {};
  let taskRunLoading: Record<string, boolean> = {};
  let taskRunErrors: Record<string, string> = {};
  let loadedTaskRunIDs = new Set<string>();
  let evidenceDetails: Record<string, string> = {};
  let evidenceBusy = new Set<string>();
  let runEvidence: Record<string, ExecutionEvidence[]> = {};
  let evidenceErrors: Record<string, string> = {};

  async function loadRunEvidence(run: InspectionRun) {
    if (
      evidenceBusy.has(run.id) ||
      runEvidence[run.id] ||
      !run.execution_ids?.length
    )
      return;
    const { signal } = scopeRequests;
    evidenceBusy = new Set([...evidenceBusy, run.id]);
    try {
      const entries = await readEvidenceDirectory(run, signal);
      if (signal.aborted) return;
      runEvidence = { ...runEvidence, [run.id]: entries };
      evidenceErrors = { ...evidenceErrors, [run.id]: '' };
    } catch {
      if (!signal.aborted) {
        evidenceErrors = { ...evidenceErrors, [run.id]: '读取证据目录失败' };
      }
    } finally {
      if (!signal.aborted) {
        const next = new Set(evidenceBusy);
        next.delete(run.id);
        evidenceBusy = next;
      }
    }
  }

  async function readInspectionEvidence(
    executionId: string,
    evidenceId: string
  ) {
    if (evidenceBusy.has(evidenceId)) return;
    const requestedScope = scopeId;
    evidenceBusy = new Set([...evidenceBusy, evidenceId]);
    try {
      const [item] = await api.executionEvidence(executionId, evidenceId);
      if (scopeId !== requestedScope) return;
      evidenceDetails = {
        ...evidenceDetails,
        [evidenceId]: item
          ? JSON.stringify(item.content ?? item.summary, null, 2)
          : '证据不可用'
      };
    } catch {
      if (scopeId === requestedScope) {
        evidenceDetails = { ...evidenceDetails, [evidenceId]: '读取证据失败' };
      }
    } finally {
      const next = new Set(evidenceBusy);
      next.delete(evidenceId);
      evidenceBusy = next;
    }
  }
  function inspectionCitationSources(entries: ExecutionEvidence[] = []) {
    const citations: Record<string, { title: string; href?: string }> = {};
    for (const item of entries) {
      citations[item.id] = {
        title:
          item.document_title || item.source || `证据 ${item.id.slice(0, 8)}`,
        href: item.source_uri
      };
    }
    return citations;
  }
  let events: InspectionEvent[] = [];
  let eventCursor: string | undefined;
  let eventHasMore = false;
  let eventLoading = false;
  let eventError = '';
  let eventPageGeneration = 0;
  const eventPageSize = 50;
  let summary: InspectionSummary = {
    task_count: 0,
    active_task_count: 0,
    today_queued_runs: 0,
    today_run_count: 0,
    today_succeeded_runs: 0,
    today_failed_runs: 0,
    today_event_count: 0
  };
  let eventLevel = 'all';
  let taskQuery = '';
  let taskSearchFields: Record<string, string> = {};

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
  let providerId = '';
  let modelName = '';
  let providers: ReturnType<typeof providerModelGroups> = [];
  let modelsLoading = false;
  let modelsError = false;
  let modelGeneration = 0;
  $: modelGroups = providers;
  $: unavailableModel =
    Boolean(providerId) &&
    !providers.some(
      (p) =>
        p.value === providerId && p.options.some((m) => m.value === modelName)
    );

  let localSkills: SkillCatalogItem[] = [];
  let localExperts: ExpertCatalogItem[] = [];
  let localGroups: ExpertGroupCatalogItem[] = [];
  let localApps: Application[] = [];
  $: missingRequired =
    !name.trim() ||
    !cron.trim() ||
    !owner ||
    !modelName ||
    !providerId ||
    modelsLoading ||
    unavailableModel;
  async function loadModels(changed = false) {
    const generation = ++modelGeneration;
    modelsLoading = true;
    modelsError = false;
    scopeMessage = '';
    providers = [];
    const id = owner;
    const [models, apps, availableSkills, availableExperts, availableGroups] =
      await Promise.allSettled([
        api.availableProviders(id, 'inspection'),
        api.inspectionApplications(id),
        api.skillOptions(id),
        api.expertOptions(id),
        api.expertGroupOptions(id)
      ]);
    if (generation !== modelGeneration) return;
    if (models.status === 'fulfilled')
      providers = providerModelGroups(models.value);
    else modelsError = true;
    localApps = apps.status === 'fulfilled' ? apps.value : [];
    localSkills =
      availableSkills.status === 'fulfilled' ? availableSkills.value : [];
    localExperts =
      availableExperts.status === 'fulfilled' ? availableExperts.value : [];
    localGroups =
      availableGroups.status === 'fulfilled' ? availableGroups.value : [];
    if (
      [apps, availableSkills, availableExperts, availableGroups].some(
        (r) => r.status === 'rejected'
      )
    )
      scopeMessage = '部分选项加载失败，请检查权限或重试。';
    await tick();
    if (generation !== modelGeneration) return;
    if (changed) {
      const removed: string[] = [];
      if (unavailableModel) {
        providerId = '';
        modelName = '';
        removed.push('巡检模型');
      }
      const valid = selectedTargets.filter((v) =>
        targetOptions.some((t) => t.value === v)
      );
      if (valid.length !== selectedTargets.length) {
        updateTargets(valid);
        removed.push('巡检目标');
      }
      if (skillId && !skillOptions.some((o) => o.value === skillId)) {
        skillId = '';
        removed.push('技能');
      }
      if (
        expertChoice &&
        !expertChoiceOptions.some((o) => o.value === expertChoice)
      ) {
        updateExpertChoice('');
        removed.push('专家（组）');
      }
      if (removed.length)
        scopeMessage +=
          '新范围内已移除不可用的' + removed.join('、') + '，请重新确认。';
    }
    modelsLoading = false;
  }
  let skillId = '';
  let taskLabels: string[] = [];
  const defaultTimeoutSeconds = 300;
  let timeoutSeconds = defaultTimeoutSeconds;
  let retries = 1;
  const defaultMaxToolCalls = 24;
  let maxToolCalls = defaultMaxToolCalls;
  let maxTokens = 1000000;
  let busy = false;
  let editingId = '';
  let editingTask: InspectionTask | undefined;
  let taskDialogOpen = false;
  let debugging = false;
  let advancedOpen = false;
  let deletingTask: InspectionTask | null = null;
  let selectedTaskIds: string[] = [];
  let taskDeleteTargets: InspectionTask[] = [];
  let deleteError = '';
  let poll: ReturnType<typeof setInterval> | undefined;
  let scopeRequests = new AbortController();
  let polling = false;
  let preview: InspectionTargetPreview | undefined;
  let previewError = false;
  let previewTimer: ReturnType<typeof setTimeout> | undefined;
  let previewRequest: AbortController | undefined;

  $: schedulePreview(
    taskDialogOpen ? owner : '',
    targetScopeIds,
    targetIds,
    applicationIds
  );
  function schedulePreview(
    scope: string,
    scopes: string[],
    resources: string[],
    apps: string[]
  ) {
    clearTimeout(previewTimer);
    previewRequest?.abort();
    preview = undefined;
    previewError = false;
    if (!scope || !(scopes.length + resources.length + apps.length)) return;
    const controller = new AbortController();
    previewRequest = controller;
    previewTimer = setTimeout(async () => {
      try {
        const result = await api.previewInspectionTargets(
          {
            scope_id: scope,
            target_scope_ids: scopes,
            target_resource_ids: resources,
            target_application_ids: apps
          },
          controller.signal
        );
        if (!controller.signal.aborted) preview = result;
      } catch {
        if (!controller.signal.aborted) previewError = true;
      }
    }, 250);
  }
  onDestroy(() => {
    clearTimeout(previewTimer);
    previewRequest?.abort();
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
      const { updates, removed } = await readActiveRuns(
        scopeId,
        runs,
        signal,
        currentOnly
      );
      if (signal.aborted) return;
      const finished =
        updates.some((run) => !activeRun(run)) || removed.length > 0;
      runs = mergeRuns(runs, updates, removed);
      if (finished) {
        void loadEventPage(false, true);
        const next = await api.inspectionSummary(scopeId, currentOnly);
        if (!signal.aborted) summary = next;
      }
    } catch (error) {
      if (!signal.aborted) onError(describeError(error, '巡检状态加载失败'));
    } finally {
      if (!signal.aborted) polling = false;
    }
  }
  $: filteredEvents = events;
  $: eventRequestSignature = `${scopeId}|${currentOnly}|${eventLevel}`;
  let previousEventRequestSignature = '';
  $: if (scopeId && eventRequestSignature !== previousEventRequestSignature) {
    previousEventRequestSignature = eventRequestSignature;
    void loadEventPage();
  }
  const descriptionTemplate = `## 业务目标
了解所选对象当前的运行状态，生成一份有证据支撑的状态报告。

## 调查重点
根据对象类型选择可用只读工具，检查可用性、负载、容量、错误及近期变化；数据库可按需要执行只读查询。优先调查与业务目标相关的事项，不必机械遍历所有工具。

## 判断口径
以实际采集结果和已知业务约束判断；没有明确阈值时不要自造阈值或将猜测当成故障。区分已核实、推测和未覆盖；权限不足或工具失败需说明原因。

## 报告格式
使用简洁的中文 Markdown，按需列出状态、统计、采集窗口及未核实项。来源标记可选。

## 通知策略
根据整体结果决定是否通知、通知级别及内容。仅需报告时不发送通知。`;
  let loadedScopeId = '';
  let loading = false;
  const taskColumns: ReadonlyTableColumn[] = [
    { key: 'name', label: '任务', width: '22%' },
    { key: 'scope', label: '任务级别', width: '15%' },
    { key: 'schedule', label: '计划', width: '15%' },
    { key: 'targets', label: '目标', width: '10%' },
    { key: 'status', label: '状态', width: '10%' },
    { key: 'actions', label: '操作', width: '28%' }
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
  $: filteredTasks = tasks;
  let taskPage = 1;
  $: taskPageSize = $pageSizePreference;
  let previousTaskFilterSignature = '';
  $: taskFilterSignature = `${scopeId}|${currentOnly}|${taskQuery}|${JSON.stringify(taskSearchFields)}`;
  $: if (taskFilterSignature !== previousTaskFilterSignature) {
    previousTaskFilterSignature = taskFilterSignature;
    taskPage = 1;
  }
  $: taskPageCount = Math.max(1, Math.ceil(taskPageTotal / taskPageSize));
  $: if (taskPage > taskPageCount) taskPage = taskPageCount;
  $: pagedTasks = tasks;
  $: taskRequestQuery = [freeTaskQuery, ...Object.values(taskSearchFields)]
    .filter(Boolean)
    .join(' ');
  $: taskRequestSignature = `${scopeId}|${currentOnly}|${taskPage}|${taskPageSize}|${taskRequestQuery}`;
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
        taskRequestQuery,
        taskPage,
        taskPageSize,
        currentOnly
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

  $: expertOptions = localExperts
    .filter((item) => item.status === 'active')
    .map((item) => ({
      value: item.id,
      label: item.name,
      description: scopeName(item.scope_id)
    }));
  $: expertGroupOptions = localGroups
    .filter((item) => item.status === 'active')
    .map((item) => ({
      value: item.id,
      label: item.name,
      description: scopeName(item.scope_id)
    }));
  $: skillOptions = localSkills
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
    ...executableTargets
      .filter((target) => scopeContains(scopes, owner, target.scope_id))
      .map((target) => ({
        value: `resource:${target.id}`,
        label: target.name,
        description: `资源 · ${target.kind}`,
        searchFields: {
          name: target.name,
          type: `资源 ${target.kind} ${target.form ?? ''}`,
          level: scopeName(target.scope_id),
          endpoint: [
            target.config.endpoint,
            target.config.url,
            target.config.host,
            ...(Array.isArray(target.config.brokers)
              ? target.config.brokers
              : [])
          ]
            .filter((item) => typeof item === 'string')
            .join(' '),
          label: Object.entries(target.labels ?? {})
            .map(([key, value]) => `${key}=${value}`)
            .join(' ')
        }
      })),
    ...localApps.map((application) => ({
      value: `application:${application.id}`,
      label: application.name,
      description: `应用 · ${applicationRuntimeLabel(application.runtime_kind)}`,
      searchFields: {
        name: application.name,
        type: `应用 ${applicationRuntimeLabel(application.runtime_kind)} ${application.runtime_kind}`,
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
  $: selectableTeams = teams.filter((t) =>
    scopeContains(scopes, owner, t.scope.id)
  );
  $: selectableProjects = projects.filter((p) =>
    scopeContains(scopes, owner, p.scope.id)
  );
  let loadedOnly = false;
  $: if (scopeId && (scopeId !== loadedScopeId || loadedOnly !== currentOnly)) {
    loadedOnly = currentOnly;
    scopeRequests.abort();
    scopeRequests = new AbortController();
    polling = false;
    evidenceBusy = new Set();

    loadedScopeId = scopeId;
    selectedTaskIds = [];
    taskDeleteTargets = [];
    resetEditor();
    tasks = [];
    runs = [];
    taskRunHasMore = {};
    taskRunCursor = {};
    taskRunLoading = {};
    taskRunErrors = {};
    loadedTaskRunIDs = new Set();
    evidenceDetails = {};
    runEvidence = {};
    openReports = new Set();
    evidenceErrors = {};
    events = [];
    eventCursor = undefined;
    eventHasMore = false;
    taskQuery = '';
    taskSearchFields = {};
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
          cancelled: '已取消',
          pending: '待检查',
          not_checked: '未检查',
          forbidden: '无权限'
        } as Record<string, string>
      )[status] ?? status
    );
  }
  function levelLabel(level: string) {
    return (
      (
        {
          critical: '严重',
          warning: '警告',
          notice: '提示',
          info: '信息'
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
  let openReports = new Set<string>();
  function toggleReport(run: InspectionRun, open: boolean) {
    const next = new Set(openReports);
    if (open) {
      next.add(run.id);
      void loadRunEvidence(run);
    } else next.delete(run.id);
    openReports = next;
  }

  function handleTaskRowToggle(task: InspectionTask, expanded: boolean) {
    if (expanded && !loadedTaskRunIDs.has(task.id)) void loadTaskRuns(task);
  }

  async function load(targetScopeId = scopeId) {
    if (loading) return;
    const only = currentOnly;
    loading = true;
    try {
      const [nextRuns, nextSummary] = await Promise.all([
        api.inspectionRuns(targetScopeId, {
          signal: scopeRequests.signal,
          currentOnly: only
        }),

        api.inspectionSummary(targetScopeId, only)
      ]);
      if (targetScopeId !== scopeId || only !== currentOnly) return;
      const activeIDs = new Set(runs.filter(activeRun).map((run) => run.id));
      runs = mergeRuns(runs, nextRuns.items);
      if (
        nextRuns.items.some((run) => activeIDs.has(run.id) && !activeRun(run))
      )
        void loadEventPage(false, true);

      summary = nextSummary;
    } catch (error) {
      if (targetScopeId === scopeId)
        onError(describeError(error, '巡检数据加载失败'));
    } finally {
      loading = false;
      if (targetScopeId !== scopeId || only !== currentOnly) void load(scopeId);
    }
  }

  async function loadEventPage(append = false, background = false) {
    if (append && eventLoading) return;
    const generation = ++eventPageGeneration;
    const requestedScope = scopeId;
    const requestedLevel = eventLevel;
    const cursor = append ? eventCursor : undefined;
    eventLoading = true;
    eventError = '';
    if (!append && !background) {
      events = [];
      eventCursor = undefined;
      eventHasMore = false;
    }
    try {
      const page: ListResult<InspectionEvent> = await api.inspectionEvents(
        requestedScope,
        requestedLevel,
        cursor,
        eventPageSize,
        currentOnly
      );
      if (
        generation !== eventPageGeneration ||
        scopeId !== requestedScope ||
        eventLevel !== requestedLevel
      )
        return;
      const merged = append
        ? new Map(events.map((event) => [event.id, event]))
        : new Map<string, InspectionEvent>();
      for (const event of page.items) merged.set(event.id, event);
      events = [...merged.values()];
      eventCursor = page.next ?? undefined;
      eventHasMore = page.has_more;
    } catch (error) {
      if (generation === eventPageGeneration) {
        eventError = describeError(error, '巡检事件加载失败');
        onError(eventError);
      }
    } finally {
      if (generation === eventPageGeneration) eventLoading = false;
    }
  }

  async function loadTaskRuns(task: InspectionTask, append = false) {
    if (taskRunLoading[task.id]) return;
    const requestedScope = task.scope_id;
    const { signal } = scopeRequests;
    taskRunLoading = { ...taskRunLoading, [task.id]: true };
    taskRunErrors = { ...taskRunErrors, [task.id]: '' };
    try {
      const cursor = append ? taskRunCursor[task.id] : undefined;
      const page = await api.inspectionRuns(requestedScope, {
        cursor,
        taskId: task.id,
        signal
      });
      if (signal.aborted) return;
      runs = mergeRuns(runs, page.items);
      taskRunHasMore = { ...taskRunHasMore, [task.id]: page.has_more };
      taskRunCursor = {
        ...taskRunCursor,
        [task.id]: page.next ?? undefined
      };
      loadedTaskRunIDs = new Set([...loadedTaskRunIDs, task.id]);
    } catch (error) {
      if (signal.aborted) return;
      const message = describeError(
        error,
        append ? '加载更多执行历史失败' : '读取任务执行历史失败'
      );
      taskRunErrors = { ...taskRunErrors, [task.id]: message };
      onError(message);
    } finally {
      if (!signal.aborted)
        taskRunLoading = { ...taskRunLoading, [task.id]: false };
    }
  }

  async function loadMoreRuns(task: InspectionTask) {
    await loadTaskRuns(task, true);
  }

  function editTask(task: InspectionTask) {
    owner = task.scope_id;
    providerId = task.provider_id ?? '';
    modelName = task.model_name ?? '';
    void loadModels();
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
    timeoutSeconds = task.timeout_seconds;
    retries = task.retries;
    maxToolCalls = task.max_tool_calls;
    maxTokens = task.max_tokens;
    taskDialogOpen = true;
  }
  function resetEditor() {
    owner = '';
    cron = '0 * * * *';
    modelGeneration++;
    providerId = '';
    modelName = '';
    advancedOpen = false;
    debugging = false;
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
    timeoutSeconds = defaultTimeoutSeconds;
    retries = 1;
    maxToolCalls = defaultMaxToolCalls;
    maxTokens = 1000000;
    taskDialogOpen = false;
  }
  function addTask() {
    resetEditor();
    owner =
      ownerOptions.find((o) => o.value === scopeId)?.value ??
      ownerOptions[0]?.value ??
      '';
    void loadModels();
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
  function taskBody(status: string) {
    return {
      scope_id: owner,
      provider_id: providerId,
      model_name: modelName,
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
      timeout_seconds: timeoutSeconds,
      retries,
      max_tool_calls: maxToolCalls,
      max_tokens: maxTokens
    };
  }
  async function createTask(status = editingTask?.status ?? 'active') {
    if (debugging || busy || missingRequired) return;
    busy = true;
    onError('');
    const submittedScope = scopeId;
    try {
      const body = taskBody(status);
      if (editingId)
        await api.updateInspectionTask(editingId, {
          ...changedFields(editingTask ?? {}, {
            ...body,
            description,
            skill_id: skillId,
            expert_id: expertId,
            expert_group_id: expertGroupId,
            target_labels: editingTask?.target_labels ?? {}
          }),
          scope_id: owner
        });
      else await api.createInspectionTask(body);
      if (submittedScope !== scopeId) return;
      await Promise.all([loadTaskPage(), load()]);
      resetEditor();
      onNotice(
        status === 'disabled' ? '巡检任务已暂存并停用。' : '巡检任务已保存。'
      );
    } catch (error) {
      onError(describeError(error, '创建巡检任务失败'));
    } finally {
      busy = false;
    }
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
      if (page.items.some((run) => !activeRun(run)))
        void loadEventPage(false, true);
      const currentSummary = await api.inspectionSummary(scopeId, currentOnly);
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
      const { removed, failedIds, failure } = await deleteSelected(
        targets,
        (task) => api.deleteInspectionTask(task.id, task.scope_id),
        describeError
      );
      if (targets !== taskDeleteTargets) return;
      if (editingId && removed.has(editingId)) resetEditor();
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

{#if taskDialogOpen}<ModalDialog
    title={editingId ? '编辑巡检任务' : '新增巡检'}
    description="任务按运行环境时区执行；调试会立即运行，不使用定时计划。"
    confirmLabel={editingId ? '保存' : '创建'}
    confirmForm="inspection-task-form"
    dialogClass="inspection-task-dialog"
    size="wide"
    autoHeight={false}
    {busy}
    confirmDisabled={debugging ||
      missingRequired ||
      selectedTargets.length === 0 ||
      (!description.trim() && !skillId && !expertChoice)}
    onCancel={resetEditor}
    ><svelte:fragment slot="actions">
      <button
        class="secondary"
        type="button"
        disabled={busy || debugging || missingRequired}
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
        <FormField label="巡检模型" required>
          <DropdownSelect
            groups={modelGroups}
            group={providerId}
            value={unavailableModel ? '__unavailable__' : modelName}
            ariaLabel="巡检模型"
            disabled={busy || modelsLoading || !providers.length}
            placeholder={modelsLoading
              ? '正在加载可用模型'
              : modelName
                ? modelName + '（不可用）'
                : providers.length
                  ? '请选择巡检模型'
                  : '暂无可用模型'}
            menuWidth="380px"
            on:groupedchange={({ detail }) => {
              providerId = detail.group;
              modelName = detail.value;
            }}
          />
          {#if modelsError}<span role="alert">可用模型加载失败</span>{/if}
        </FormField>
        <FormField label="任务级别" required asLabel={false}>
          <DropdownSelect
            options={ownerOptions}
            value={owner}
            ariaLabel="任务级别"
            placeholder="请选择任务级别"
            disabled={busy ||
              debugging ||
              Boolean(editingId) ||
              ownerOptions.length < 2}
            searchable
            on:change={({ detail }) => {
              if (owner !== detail) {
                owner = String(detail);
                void loadModels(true);
              }
            }}
          />
        </FormField>
      </div>
      <div
        class="form-grid inspection-assignment-fields inspection-target-fields"
      >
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

        <FormField label="任务标签（通知规则匹配）">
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
      {#if preview}
        <small class="target-preview" role="status">
          预计覆盖 {preview.applications} 个应用、{preview.resources} 个资源，至少需要
          {preview.minimum_tool_calls} 次采集。
          {#if preview.minimum_tool_calls > maxToolCalls}
            <strong
              >当前工具预算为 {maxToolCalls} 次，{preview.minimum_tool_calls >
              100
                ? '请缩小巡检范围。'
                : '请提高预算或缩小范围。'}</strong
            >
          {/if}
          {#if preview.unbound_applications}
            <strong
              >{preview.unbound_applications} 个应用无可采集资源，将标记为未核实。</strong
            >
          {:else if !preview.resources}
            <strong>当前范围内没有可采集的资源。</strong>
          {/if}
        </small>
      {:else if previewError}
        <small role="status">暂时无法预估巡检范围，执行时将重新计算。</small>
      {/if}
      {#if scopeMessage}<span role="status">{scopeMessage}</span>{/if}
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
      <FormField
        label="任务描述（可选）"
        labelNote="描述、技能、专家或专家组至少填写一项。"
        asLabel={false}
      >
        <button
          slot="headingAction"
          type="button"
          class="inspection-template-link"
          disabled={busy}
          on:click={() =>
            (description = description
              ? `${description}\n\n${descriptionTemplate}`
              : descriptionTemplate)}>插入描述模板</button
        >
        <MarkdownEditor
          rows={12}
          bind:value={description}
          ariaLabel="任务描述"
          disabled={busy}
        />
      </FormField>
      <div class="inspection-advanced-heading">
        <button
          type="button"
          class="advanced-toggle"
          aria-expanded={advancedOpen}
          aria-controls="inspection-advanced-fields"
          on:click={() => (advancedOpen = !advancedOpen)}
        >
          <ChevronRight size={14} />高级设置
        </button>
        <InspectionDebug
          bind:debugging
          scopeId={owner}
          disabled={busy || missingRequired || selectedTargets.length === 0}
          submit={() => api.debugInspectionTask(taskBody('active'))}
          onFinished={() => {
            void load();
            void loadEventPage(false, true);
          }}
        />
      </div>
      <div id="inspection-advanced-fields" hidden={!advancedOpen}>
        <div class="form-grid advanced-fields">
          <FormField label="超时（秒）"
            ><TextInput
              type="number"
              min="1"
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
      </div>
    </form></ModalDialog
  >{/if}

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
          <label class="current-only"
            ><input
              type="checkbox"
              bind:checked={currentOnly}
            />仅当前范围</label
          >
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
            on:click={addTask}
            aria-label="新增巡检"
            data-tooltip="新增巡检"
            ><Plus size={16} /><span>新增巡检</span></button
          >
        </div>
      </div>
      <ExpandableTable
        columns={taskColumns}
        rows={pagedTasks}
        rowKey={(task) => task.id}
        expandable
        selectable
        selectedIds={selectedTaskIds}
        onSelectionChange={(ids) => (selectedTaskIds = ids)}
        emptyRowBorder={false}
        onRowToggle={handleTaskRowToggle}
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
          {@const history = runs.filter((run) => run.task_id === task.id)}
          <div class="task-history-list">
            <h3>
              {loadedTaskRunIDs.has(task.id)
                ? `执行历史（已加载 ${history.length} 条）`
                : '执行历史'}
            </h3>
            {#if taskRunErrors[task.id]}<p class="danger-text">
                {taskRunErrors[task.id]}
                {#if !loadedTaskRunIDs.has(task.id)}<button
                    class="quiet-button"
                    type="button"
                    disabled={taskRunLoading[task.id]}
                    on:click={() => void loadTaskRuns(task)}>重试</button
                  >{/if}
              </p>{/if}
            {#each history as run (run.id)}<article class="history-run">
                <div>
                  <strong
                    >{statusLabel(run.status)}{run.partial
                      ? ' · 部分报告'
                      : ''}</strong
                  >
                  <p>
                    {new Date(run.window_start).toLocaleString()} · 工具调用 {run.tool_call_count ??
                      0} 次 · {levelLabel(
                      run.result_level
                    )}{run.notification_requested ? ' · 已请求通知' : ''}
                  </p>
                  {#if run.notification_level || run.notification_content}
                    <details>
                      <summary
                        >通知内容{run.notification_level
                          ? ' · ' + levelLabel(run.notification_level)
                          : ''}</summary
                      >
                      <p>{run.notification_content || run.report_markdown}</p>
                    </details>
                  {/if}
                  {#if run.target_states?.length}
                    <p>
                      {run.target_states.filter(
                        (target) => target.status === 'succeeded'
                      ).length}
                      / {run.target_states.length} 个目标完成
                    </p>
                    <details>
                      <summary>目标与证据</summary>
                      <ul>
                        {#each run.target_states as target (target.resource_id)}
                          <li>
                            {executableTargets.find(
                              (resource) => resource.id === target.resource_id
                            )?.name ?? target.resource_id}
                            · {statusLabel(target.status)}
                            {#if target.execution_id}
                              {#each target.evidence_ids ?? [] as id}
                                <button
                                  type="button"
                                  class="secondary"
                                  disabled={evidenceBusy.has(id)}
                                  on:click={() =>
                                    readInspectionEvidence(
                                      target.execution_id ?? '',
                                      id
                                    )}>查看证据</button
                                >
                                {#if evidenceDetails[id]}<pre>{evidenceDetails[
                                      id
                                    ]}</pre>{/if}
                              {/each}
                            {/if}
                          </li>
                        {/each}
                      </ul>
                    </details>
                  {/if}
                  {#if run.execution_ids?.length}
                    <details
                      on:toggle={(event) => {
                        if (event.currentTarget.open) void loadRunEvidence(run);
                      }}
                    >
                      <summary>执行证据</summary>
                      {#if runEvidence[run.id]}
                        <ul>
                          {#each runEvidence[run.id] as item (item.id)}
                            <li>
                              <button
                                type="button"
                                class="secondary"
                                disabled={evidenceBusy.has(item.id)}
                                on:click={() =>
                                  readInspectionEvidence(
                                    item.execution_id,
                                    item.id
                                  )}
                                >{item.evidence_type === 'knowledge'
                                  ? '知识检索'
                                  : `调用工具 ${item.source}`} · {item.document_title ||
                                  statusLabel(item.status)}</button
                              >
                              <small>{item.id}</small>
                              {#if evidenceDetails[item.id]}<pre>{evidenceDetails[
                                    item.id
                                  ]}</pre>{/if}
                            </li>
                          {:else}
                            <li>没有可读取的证据。</li>
                          {/each}
                        </ul>
                      {:else}
                        {#if evidenceBusy.has(run.id)}<p>
                            正在加载证据目录…
                          </p>{:else}<button
                            type="button"
                            class="secondary"
                            on:click={() => loadRunEvidence(run)}
                            >{evidenceErrors[run.id]
                              ? '重试加载证据目录'
                              : '加载证据目录'}</button
                          >{/if}
                        {#if evidenceErrors[run.id]}<p class="danger-text">
                            {evidenceErrors[run.id]}
                          </p>{/if}
                      {/if}
                    </details>
                  {/if}
                  {#if run.report_markdown}
                    <details
                      on:toggle={(event) =>
                        toggleReport(run, event.currentTarget.open)}
                    >
                      <summary>巡检报告</summary>
                      {#if openReports.has(run.id)}
                        <div class="inspection-report diagnosis-markdown">
                          {@html renderDiagnosisMarkdown(run.report_markdown, {
                            citations: inspectionCitationSources(
                              runEvidence[run.id]
                            )
                          })}
                        </div>{/if}
                    </details>
                  {/if}{#if run.error_message}<p class="danger-text">
                      {run.error_message}
                    </p>{/if}
                </div>
              </article>{:else}<p class="task-history-empty">
                {loadedTaskRunIDs.has(task.id)
                  ? '尚无执行记录。'
                  : '正在读取执行历史…'}
              </p>{/each}
            {#if taskRunHasMore[task.id]}<div class="history-load-more">
                <LoadMore
                  label="加载更多执行历史"
                  loading={taskRunLoading[task.id]}
                  loadingLabel="正在加载执行历史"
                  shownCount={history.length}
                  failed={!!taskRunErrors[task.id]}
                  onClick={() => void loadMoreRuns(task)}
                />
              </div>{/if}
          </div>
        </svelte:fragment>
      </ExpandableTable>
      <Pagination
        page={taskPage}
        total={taskPageTotal}
        onPageChange={(page) => (taskPage = page)}
      />
    </section>
    <section class="panel">
      <div class="panel-heading inspection-event-heading">
        <div class="inspection-heading-copy">
          <h2>巡检事件 <small>EVENTS</small></h2>
          <p>已加载 {filteredEvents.length} 条巡检事件</p>
        </div>
        <div class="inspection-event-filter">
          <DropdownSelect
            bind:value={eventLevel}
            options={[
              { value: 'all', label: '全部级别' },
              { value: 'critical', label: '严重' },
              { value: 'warning', label: '警告' },
              { value: 'notice', label: '提示' },
              { value: 'info', label: '信息' }
            ]}
            ariaLabel="事件级别"
          />
        </div>
      </div>
      <div class="table-list event-list">
        {#if filteredEvents.length}
          {#each filteredEvents as event}<article class="list-row event-row">
              <div>
                <strong>{event.title}</strong>
                <p>
                  {event.task_name} · {new Date(
                    event.created_at
                  ).toLocaleString()}
                </p>
              </div>
              <span class="event-level {event.level}"
                >{levelLabel(event.level)}</span
              >
            </article>{/each}
        {:else if eventLoading}
          <p class="event-list-state" role="status">正在加载巡检事件…</p>
        {:else if eventError}
          <p class="event-list-state event-list-error" role="alert">
            {eventError}
          </p>
        {:else}
          <EmptyState className="empty-state">
            当前范围暂无{eventLevel === 'all'
              ? ''
              : levelLabel(eventLevel)}事件。
          </EmptyState>
        {/if}
        {#if eventHasMore || eventError}<div class="event-list-footer">
            {#if eventError && events.length}<span role="alert"
                >{eventError}</span
              >{/if}
            <LoadMore
              label={eventError ? '重试加载' : '加载更多事件'}
              loading={eventLoading}
              failed={!!eventError}
              loadingLabel="正在加载事件"
              shownCount={events.length}
              onClick={() => void loadEventPage(true)}
            />
          </div>{/if}
      </div>
    </section>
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
  .target-preview strong {
    color: var(--theme-warning);
  }
  .inspection-task-panel {
    display: flex;
    flex-direction: column;
  }
  .inspection-task-panel :global(.pagination) {
    margin-top: auto;
  }
  .inspection-event-heading {
    align-items: center;
    height: 60px;
    min-height: 60px;
    padding: 10px 15px;
    border-bottom: 1px solid var(--theme-divider);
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
  .inspection-event-filter {
    width: 126px;
    flex: 0 0 126px;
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
  .inspection-metric strong.danger,
  .event-level.critical {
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
  .event-row p {
    margin: 0;
  }
  .history-run p,
  .event-row p,
  .task-history-empty {
    margin: 0.3rem 0 0;
    color: var(--theme-fg-muted);
    font-size: 0.82rem;
  }
  .history-load-more {
    margin: 8px 1.25rem 0;
  }
  .event-list {
    max-height: min(560px, calc(100vh - 250px));
    overflow-y: auto;
  }
  .event-list-state {
    padding: 12px 1.25rem;
    margin: 0;
    color: var(--theme-fg-muted);
  }
  .event-list-error,
  .event-list-footer [role='alert'] {
    color: var(--theme-danger);
  }
  .event-list-footer {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    justify-content: center;
    gap: 12px;
    padding: 10px 1.25rem;
    border-top: 1px solid var(--theme-divider);
  }
  .task-history-empty {
    padding: 0.8rem 1.25rem;
    margin: 0;
  }
  .event-level {
    flex: 0 0 auto;
    color: var(--theme-warning);
    font-size: 0.78rem;
    font-weight: 700;
  }
  .event-level.info {
    color: var(--theme-fg-muted);
  }
  .advanced-fields {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  .inspection-task-form {
    gap: 14px;
  }
  .current-only {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    white-space: nowrap;
    font-size: 12px;
  }
  .inspection-primary-fields {
    grid-template-columns: repeat(4, minmax(0, 1fr));
  }
  .inspection-assignment-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .inspection-advanced-heading {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }
  .advanced-toggle {
    display: flex;
    align-items: center;
    gap: 4px;
    flex-shrink: 0;
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    font-size: 13px;
  }
  .advanced-toggle[aria-expanded='true'] :global(svg) {
    transform: rotate(90deg);
  }
  .inspection-template-link {
    margin-left: auto;
    font-size: inherit;
    line-height: 1.4;
    padding: 0;
    border: 0;
    color: var(--theme-action);
    background: transparent;
    text-decoration: underline;
    text-underline-offset: 3px;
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
