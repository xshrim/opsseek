<script lang="ts">
  import { changedFields } from '../../lib/changes';
  import EmptyState from '../../components/EmptyState.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import { deleteSelected } from '../../lib/deleteSelected';
  import NotificationChannelFields from './NotificationChannelFields.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import LoadMore from '../../components/LoadMore.svelte';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import {
    AlertTriangle,
    Bell,
    ChevronDown,
    ChevronRight,
    Pencil,
    Power,
    PowerOff,
    Plus,
    RefreshCw,
    Send,
    Trash2,
    X
  } from 'lucide-svelte';
  import {
    api,
    type InspectionNotificationRule,
    type InspectionRuleCondition,
    type NotificationChannel,
    type NotificationRecord,
    type NotificationProvider
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';

  export let scopeId = '';
  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void = () => {};

  let channels: NotificationChannel[] = [];
  let availableChannels: NotificationChannel[] = [];
  let providers: NotificationProvider[] = [];
  let loadedScopeId = '';
  let loading = false;
  let refreshing = false;
  let busyAction = '';
  let loadError = '';
  let channelName = '';
  let channelKind = '';
  let channelRateLimit = 30;
  let channelConfig: Record<string, string> = {};
  let rules: InspectionNotificationRule[] = [];
  let channelQuery = '';
  let ruleQuery = '';
  let editingRuleId = '';
  let ruleName = '';
  let ruleConditions: InspectionRuleCondition[] = [];
  let ruleConditionMatch: 'all' | 'any' = 'all';
  let ruleActiveStart = '';
  let ruleActiveEnd = '';
  let ruleActiveDays: InspectionNotificationRule['active_days'] = [
    'workday',
    'non_workday',
    'holiday',
    'specific_date'
  ];
  let ruleActiveDatesText = '';
  let rulePriority = 0;
  let ruleSubjectTemplate =
    'OpsSeek 巡检 · {{ .Task.Name }} · {{ .Result.LevelLabel }}';
  let ruleBodyTemplate =
    '# {{ .Task.Name }}\n\n结果级别：{{ .Result.LevelLabel }}\n\n{{ .Result.Reason }}\n\n{{ .Result.Content }}';
  let ruleChannelIds: string[] = [];
  let ruleChannelTemplates: InspectionNotificationRule['channel_templates'] =
    [];
  const notificationTemplateHelp = `支持 Go 模板语法：变量、条件和循环。模板在保存时校验，运行后会渲染为投递快照。
根变量：.Task、.Scope、.Run、.Result、.Targets、.Events。
常用字段：{{ .Task.Name }}、{{ .Scope.Type }}、{{ .Run.WindowStart }}、{{ .Result.Content }}、{{ .Result.LevelLabel }}。
示例：{{ if eq .Result.Level "critical" }}立即处理{{ end }}；{{ range .Events }}- [{{ .Level }}] {{ .Title }}{{ end }}`;
  let notificationRecords: NotificationRecord[] = [];
  let recordsLoading = false;
  let recordsLoadingMore = false;
  let recordsHasMore = false;
  let recordsCursor: string | undefined;
  let recordsRuleID = '';
  let recordsError = '';
  let recordsRequestGeneration = 0;
  let channelPage = 1;
  let rulePage = 1;
  let channelTotal = 0;
  let ruleTotal = 0;
  let channelPageGeneration = 0;
  let rulePageGeneration = 0;
  let availableChannelGeneration = 0;
  let channelPageLoading = false;
  let rulePageLoading = false;
  let channelPageError = '';
  let rulePageError = '';
  $: notificationPageSize = $pageSizePreference;
  const notificationRecordPageSize = 50;
  let channelDialogOpen = false;
  let ruleDialogOpen = false;
  let expandedRuleId = '';
  let selectedChannelIds: string[] = [];
  let selectedRuleIds: string[] = [];
  let channelDeleteTargets: NotificationChannel[] = [];
  let ruleDeleteTargets: InspectionNotificationRule[] = [];
  $: activeChannelCount = channels.filter(
    (channel) => channel.status === 'active'
  ).length;
  $: activeRuleCount = rules.filter((rule) => rule.status === 'active').length;

  $: if (scopeId && scopeId !== loadedScopeId) {
    loadedScopeId = scopeId;
    selectedChannelIds = [];
    selectedRuleIds = [];
    channelDeleteTargets = [];
    ruleDeleteTargets = [];
    recordsRequestGeneration += 1;
    expandedRuleId = '';
    recordsRuleID = '';
    notificationRecords = [];
    recordsHasMore = false;
    recordsCursor = undefined;
    recordsError = '';
    recordsLoading = false;
    recordsLoadingMore = false;
    void loadData(scopeId);
    void loadAvailableChannels(scopeId);
  }
  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前范围没有通知管理权限。',
      unauthorized: '会话已过期，请重新登录。'
    });
  }

  async function loadData(targetScopeId = scopeId, silent = false) {
    if (!targetScopeId) return;
    if (silent) refreshing = true;
    else loading = true;
    loadError = '';
    try {
      const nextProviders = await api.notificationProviders(targetScopeId);
      if (targetScopeId !== scopeId) return;
      providers = nextProviders;
      if (silent)
        await Promise.all([
          loadChannelPage(),
          loadRulePage(),
          loadAvailableChannels(targetScopeId)
        ]);
      if (!channelKind)
        channelKind =
          nextProviders.find((provider) => provider.supported)?.kind ?? '';
    } catch (error) {
      if (targetScopeId === scopeId)
        loadError = describeError(error, '通知通道加载失败');
    } finally {
      loading = false;
      refreshing = false;
    }
  }

  async function loadAvailableChannels(targetScopeId: string) {
    const generation = ++availableChannelGeneration;
    availableChannels = [];
    try {
      const result = await api.notificationChannelOptions(targetScopeId);
      if (
        generation === availableChannelGeneration &&
        targetScopeId === scopeId
      )
        availableChannels = result;
    } catch (error) {
      if (
        generation === availableChannelGeneration &&
        targetScopeId === scopeId
      )
        onError(describeError(error, '通知通道选项加载失败'));
    }
  }

  async function createChannel(status: 'active' | 'disabled' = 'active') {
    busyAction = 'create';
    try {
      const created = await api.createConfiguredNotificationChannel({
        scope_id: scopeId,
        name: channelName.trim(),
        kind: channelKind,
        config: channelConfig,
        status,
        rate_limit_per_minute: channelRateLimit
      });
      availableChannels = [created, ...availableChannels];
      void loadChannelPage();
      channelName = '';
      channelConfig = {};
      channelDialogOpen = false;
      onNotice(
        status === 'disabled' ? '通知通道已暂存并停用。' : '通知通道已创建。'
      );
    } catch (error) {
      onError(describeError(error, '创建通知通道失败'));
    } finally {
      busyAction = '';
    }
  }

  async function toggleChannel(channel: NotificationChannel) {
    const status = channel.status === 'active' ? 'disabled' : 'active';
    busyAction = `status-${channel.id}`;
    try {
      const updated = await api.updateConfiguredNotificationChannel(
        channel.id,
        {
          scope_id: scopeId,
          status
        }
      );
      channels = channels.map((item) =>
        item.id === updated.id ? updated : item
      );
      availableChannels = availableChannels.map((item) =>
        item.id === updated.id ? updated : item
      );
      void loadChannelPage();
      onNotice(status === 'active' ? '通知通道已启用。' : '通知通道已停用。');
    } catch (error) {
      onError(describeError(error, '更新通知通道状态失败'));
    } finally {
      busyAction = '';
    }
  }

  async function testChannel(channel: NotificationChannel) {
    busyAction = `test-${channel.id}`;
    try {
      await api.testConfiguredNotificationChannel(channel.id, scopeId);
      onNotice(`已向「${channel.name}」发送测试通知。`);
    } catch (error) {
      onError(describeError(error, '测试通知通道失败'));
    } finally {
      busyAction = '';
    }
  }

  async function deleteChannel(channel: NotificationChannel) {
    busyAction = `delete-${channel.id}`;
    try {
      await api.deleteConfiguredNotificationChannel(channel.id, scopeId);
      channels = channels.filter((item) => item.id !== channel.id);
      availableChannels = availableChannels.filter(
        (item) => item.id !== channel.id
      );
      void loadChannelPage();
      onNotice(`通知通道「${channel.name}」已删除。`);
    } catch (error) {
      onError(describeError(error, '删除通知通道失败'));
    } finally {
      busyAction = '';
    }
  }
  function requestSelectedChannelsDelete() {
    channelDeleteTargets = selectedChannelIds
      .map((id) => channels.find((channel) => channel.id === id))
      .filter((channel): channel is NotificationChannel =>
        Boolean(channel && !channel.inherited)
      );
  }
  async function deleteSelectedChannels() {
    const targets = channelDeleteTargets;
    if (!targets.length || busyAction) return;
    busyAction = 'delete-channels';
    try {
      const { removed, failedIds, failure } = await deleteSelected(
        targets,
        (channel) =>
          api.deleteConfiguredNotificationChannel(channel.id, scopeId),
        describeError
      );
      if (targets !== channelDeleteTargets) return;
      channels = channels.filter((channel) => !removed.has(channel.id));
      availableChannels = availableChannels.filter(
        (channel) => !removed.has(channel.id)
      );
      selectedChannelIds = failedIds;
      channelDeleteTargets = [];
      await Promise.all([loadChannelPage(), loadAvailableChannels(scopeId)]);
      if (failure) onError(failure);
      else onNotice(`已删除 ${targets.length} 个通知通道。`);
    } catch (error) {
      await loadChannelPage();
      onError(describeError(error, '批量删除通知通道失败'));
    } finally {
      busyAction = '';
    }
  }

  function toggle(values: string[], value: string) {
    return values.includes(value)
      ? values.filter((item) => item !== value)
      : [...values, value];
  }
  function newCondition(): InspectionRuleCondition {
    return {
      join_with_previous: 'all',
      field: 'result_level',
      operator: 'equals',
      values: ['warning'],
      value_match: 'any'
    };
  }
  function updateCondition(
    index: number,
    patch: Partial<InspectionRuleCondition>
  ) {
    ruleConditions = ruleConditions.map((condition, current) =>
      current === index ? { ...condition, ...patch } : condition
    );
  }
  function eventValue(event: Event) {
    return (event.currentTarget as HTMLInputElement | HTMLSelectElement).value;
  }
  function setConditionOperator(
    index: number,
    operator: InspectionRuleCondition['operator']
  ) {
    updateCondition(index, {
      operator,
      value_match:
        operator === 'not_equals' || operator === 'not_contains'
          ? 'all'
          : ruleConditions[index].value_match
    });
  }
  function resetRule() {
    editingRuleId = '';
    ruleName = '';
    ruleConditions = [];
    ruleConditionMatch = 'all';
    ruleActiveStart = '';
    ruleActiveEnd = '';
    ruleActiveDays = ['workday', 'non_workday', 'holiday', 'specific_date'];
    ruleActiveDatesText = '';
    rulePriority = 0;
    ruleSubjectTemplate =
      'OpsSeek 巡检 · {{ .Task.Name }} · {{ .Result.LevelLabel }}';
    ruleBodyTemplate =
      '# {{ .Task.Name }}\n\n结果级别：{{ .Result.LevelLabel }}\n\n{{ .Result.Reason }}\n\n{{ .Result.Content }}';
    ruleChannelIds = [];
    ruleChannelTemplates = [];
  }
  function editRule(rule: InspectionNotificationRule) {
    editingRuleId = rule.id;
    ruleName = rule.name;
    ruleConditions = rule.conditions.map((condition) => ({
      ...condition,
      values: [...condition.values]
    }));
    ruleConditionMatch = rule.condition_match;
    ruleActiveStart = rule.active_start ?? '';
    ruleActiveEnd = rule.active_end ?? '';
    ruleActiveDays = [...(rule.active_days ?? [])];
    ruleActiveDatesText = (rule.active_dates ?? []).join(', ');
    rulePriority = rule.priority;
    ruleSubjectTemplate = rule.subject_template;
    ruleBodyTemplate = rule.body_template;
    ruleChannelIds = [...rule.channel_ids];
    ruleChannelTemplates = rule.channel_templates.map((item) => ({ ...item }));
    ruleDialogOpen = true;
  }
  function conditionText(condition: InspectionRuleCondition) {
    const field =
      condition.field === 'scope_type'
        ? '任务层级'
        : condition.field === 'result_level'
          ? '结果级别'
          : `任务标签 ${condition.label_key || ''}`;
    return `${field} ${condition.operator} ${condition.values.join('、')}`;
  }
  function updateRuleChannels(nextIDs: string[]) {
    ruleChannelIds = nextIDs;
    ruleChannelTemplates = nextIDs.map(
      (channelID) =>
        ruleChannelTemplates.find((item) => item.channel_id === channelID) ?? {
          channel_id: channelID,
          subject_template: ruleSubjectTemplate,
          body_template: ruleBodyTemplate,
          body_format: 'markdown'
        }
    );
  }
  function updateChannelTemplate(
    channelID: string,
    patch: Partial<InspectionNotificationRule['channel_templates'][number]>
  ) {
    ruleChannelTemplates = ruleChannelTemplates.map((item) =>
      item.channel_id === channelID ? { ...item, ...patch } : item
    );
  }
  async function toggleRuleRecords(rule: InspectionNotificationRule) {
    if (expandedRuleId === rule.id) {
      recordsRequestGeneration += 1;
      expandedRuleId = '';
      recordsRuleID = '';
      notificationRecords = [];
      recordsHasMore = false;
      recordsCursor = undefined;
      recordsError = '';
      recordsLoading = false;
      recordsLoadingMore = false;
      return;
    }
    recordsRequestGeneration += 1;
    recordsLoading = false;
    recordsLoadingMore = false;
    expandedRuleId = rule.id;
    recordsRuleID = rule.id;
    notificationRecords = [];
    recordsHasMore = false;
    recordsCursor = undefined;
    recordsError = '';
    await loadRuleRecords(rule.id);
  }
  async function loadRuleRecords(ruleID: string, append = false) {
    if (recordsLoading || (append && recordsLoadingMore)) return;
    const generation = ++recordsRequestGeneration;
    const requestedScopeID = scopeId;
    const cursor = append ? recordsCursor : undefined;
    recordsError = '';
    if (append) recordsLoadingMore = true;
    else {
      notificationRecords = [];
      recordsHasMore = false;
      recordsCursor = undefined;
      recordsLoading = true;
    }
    try {
      const page = await api.inspectionNotificationRecords(
        ruleID,
        requestedScopeID,
        cursor,
        notificationRecordPageSize
      );
      if (
        generation !== recordsRequestGeneration ||
        recordsRuleID !== ruleID ||
        scopeId !== requestedScopeID
      )
        return;
      notificationRecords = append
        ? [...notificationRecords, ...page.items]
        : page.items;
      recordsHasMore = page.has_more;
      recordsCursor = page.next ?? undefined;
    } catch (error) {
      if (
        generation !== recordsRequestGeneration ||
        recordsRuleID !== ruleID ||
        scopeId !== requestedScopeID
      )
        return;
      recordsError = describeError(
        error,
        append ? '加载更多通知记录失败' : '读取通知记录失败'
      );
      onError(recordsError);
    } finally {
      if (generation === recordsRequestGeneration) {
        recordsLoading = false;
        recordsLoadingMore = false;
      }
    }
  }
  async function loadMoreRecords() {
    if (
      recordsLoading ||
      recordsLoadingMore ||
      !recordsHasMore ||
      !recordsRuleID
    )
      return;
    await loadRuleRecords(recordsRuleID, true);
  }

  $: filteredChannels = channels;
  $: filteredRules = rules;
  $: pagedChannels = channels;
  $: pagedRules = rules;
  $: selectableChannelIds = pagedChannels
    .filter((channel) => !channel.inherited)
    .map((channel) => channel.id);
  $: selectableRuleIds = pagedRules
    .filter((rule) => !rule.inherited)
    .map((rule) => rule.id);
  $: allChannelsSelected =
    selectableChannelIds.length > 0 &&
    selectableChannelIds.every((id) => selectedChannelIds.includes(id));
  $: allRulesSelected =
    selectableRuleIds.length > 0 &&
    selectableRuleIds.every((id) => selectedRuleIds.includes(id));
  $: if (
    channelPage > Math.max(1, Math.ceil(channelTotal / notificationPageSize))
  )
    channelPage = Math.max(1, Math.ceil(channelTotal / notificationPageSize));
  $: if (rulePage > Math.max(1, Math.ceil(ruleTotal / notificationPageSize)))
    rulePage = Math.max(1, Math.ceil(ruleTotal / notificationPageSize));
  let previousChannelQuery = '';
  let previousRuleQuery = '';
  $: if (`${scopeId}|${channelQuery}` !== previousChannelQuery) {
    previousChannelQuery = `${scopeId}|${channelQuery}`;
    channelPage = 1;
  }
  $: if (`${scopeId}|${ruleQuery}` !== previousRuleQuery) {
    previousRuleQuery = `${scopeId}|${ruleQuery}`;
    rulePage = 1;
  }
  $: channelPageSignature = `${scopeId}|${channelQuery}|${channelPage}|${notificationPageSize}`;
  $: rulePageSignature = `${scopeId}|${ruleQuery}|${rulePage}|${notificationPageSize}`;
  let previousChannelPageSignature = '';
  let previousRulePageSignature = '';
  $: if (scopeId && channelPageSignature !== previousChannelPageSignature) {
    previousChannelPageSignature = channelPageSignature;
    void loadChannelPage();
  }
  $: if (scopeId && rulePageSignature !== previousRulePageSignature) {
    previousRulePageSignature = rulePageSignature;
    void loadRulePage();
  }
  async function loadChannelPage() {
    const generation = ++channelPageGeneration;
    const requestedScopeID = scopeId;
    channelPageLoading = true;
    channelPageError = '';
    channels = [];
    try {
      const result = await api.notificationChannels(
        requestedScopeID,
        channelQuery,
        channelPage,
        notificationPageSize
      );
      if (
        generation !== channelPageGeneration ||
        requestedScopeID !== scopeId ||
        requestedScopeID !== loadedScopeId
      )
        return;
      channels = result.items;
      selectedChannelIds = selectedChannelIds.filter((id) =>
        result.items.some((item) => item.id === id && !item.inherited)
      );
      channelTotal = result.total ?? result.items.length;
    } catch (error) {
      if (generation === channelPageGeneration) {
        channelPageError = describeError(error, '通知通道列表加载失败');
        onError(channelPageError);
      }
    } finally {
      if (generation === channelPageGeneration) channelPageLoading = false;
    }
  }
  async function loadRulePage() {
    const generation = ++rulePageGeneration;
    const requestedScopeID = scopeId;
    rulePageLoading = true;
    rulePageError = '';
    rules = [];
    try {
      const result = await api.inspectionNotificationRules(
        requestedScopeID,
        ruleQuery,
        rulePage,
        notificationPageSize
      );
      if (
        generation !== rulePageGeneration ||
        requestedScopeID !== scopeId ||
        requestedScopeID !== loadedScopeId
      )
        return;
      rules = result.items;
      selectedRuleIds = selectedRuleIds.filter((id) =>
        result.items.some((item) => item.id === id && !item.inherited)
      );
      ruleTotal = result.total ?? result.items.length;
    } catch (error) {
      if (generation === rulePageGeneration) {
        rulePageError = describeError(error, '通知规则列表加载失败');
        onError(rulePageError);
      }
    } finally {
      if (generation === rulePageGeneration) rulePageLoading = false;
    }
  }
  async function saveRule(
    status = rules.find((r) => r.id === editingRuleId)?.status ?? 'active'
  ) {
    busyAction = 'rule';
    try {
      const body = {
        scope_id: scopeId,
        name: ruleName.trim(),
        status,
        conditions: ruleConditions,
        condition_match: ruleConditionMatch,
        active_days: ruleActiveDays,
        active_dates: ruleActiveDatesText
          .split(',')
          .map((value) => value.trim())
          .filter(Boolean),
        active_start: ruleActiveStart,
        active_end: ruleActiveEnd,
        priority: Number(rulePriority),
        subject_template: ruleSubjectTemplate,
        body_template: ruleBodyTemplate,
        channel_ids: ruleChannelIds,
        channel_templates: ruleChannelTemplates
      };
      const saved = editingRuleId
        ? await api.updateInspectionNotificationRule(editingRuleId, {
            ...changedFields(
              rules.find((r) => r.id === editingRuleId) ?? {},
              body
            ),
            scope_id: scopeId
          })
        : await api.createInspectionNotificationRule(body);
      rules = [saved, ...rules.filter((rule) => rule.id !== saved.id)];
      void loadRulePage();
      resetRule();
      ruleDialogOpen = false;
      onNotice(
        status === 'disabled' ? '通知规则已暂存并停用。' : '通知规则已保存。'
      );
    } catch (error) {
      onError(describeError(error, '保存通知规则失败'));
    } finally {
      busyAction = '';
    }
  }

  async function toggleRule(rule: InspectionNotificationRule) {
    const status = rule.status === 'active' ? 'disabled' : 'active';
    busyAction = `rule-status-${rule.id}`;
    try {
      const updated = await api.updateInspectionNotificationRule(rule.id, {
        scope_id: scopeId,
        status
      });
      rules = rules.map((item) => (item.id === updated.id ? updated : item));
      void loadRulePage();
      onNotice(status === 'active' ? '通知规则已启用。' : '通知规则已停用。');
    } catch (error) {
      onError(describeError(error, '更新通知规则状态失败'));
    } finally {
      busyAction = '';
    }
  }
  async function deleteRule(rule: InspectionNotificationRule) {
    busyAction = `rule-${rule.id}`;
    try {
      await api.deleteInspectionNotificationRule(rule.id, scopeId);
      rules = rules.filter((item) => item.id !== rule.id);
      void loadRulePage();
      if (editingRuleId === rule.id) resetRule();
      onNotice(`通知规则「${rule.name}」已删除。`);
    } catch (error) {
      onError(describeError(error, '删除通知规则失败'));
    } finally {
      busyAction = '';
    }
  }
  function requestSelectedRulesDelete() {
    ruleDeleteTargets = selectedRuleIds
      .map((id) => rules.find((rule) => rule.id === id))
      .filter(
        (rule): rule is InspectionNotificationRule =>
          Boolean(rule && !rule.inherited)
      );
  }
  async function deleteSelectedRules() {
    const targets = ruleDeleteTargets;
    if (!targets.length || busyAction) return;
    busyAction = 'delete-rules';
    try {
      const { removed, failedIds, failure } = await deleteSelected(
        targets,
        (rule) => api.deleteInspectionNotificationRule(rule.id, scopeId),
        describeError
      );
      if (targets !== ruleDeleteTargets) return;
      rules = rules.filter((rule) => !removed.has(rule.id));
      selectedRuleIds = failedIds;
      ruleDeleteTargets = [];
      if (editingRuleId && removed.has(editingRuleId)) resetRule();
      if (expandedRuleId && removed.has(expandedRuleId)) expandedRuleId = '';
      await loadRulePage();
      if (failure) onError(failure);
      else onNotice(`已删除 ${targets.length} 个通知规则。`);
    } catch (error) {
      await loadRulePage();
      onError(describeError(error, '批量删除通知规则失败'));
    } finally {
      busyAction = '';
    }
  }
</script>

<section class="notification-page">
  <div class="notification-summary" aria-label="通知统计">
    <div class="notification-summary-card">
      <span>通知通道</span>
      <strong>{channelTotal}</strong>
      <small>已配置通道</small>
    </div>
    <div class="notification-summary-card">
      <span>通知规则</span>
      <strong>{ruleTotal}</strong>
      <small>当前范围规则</small>
    </div>
    <div class="notification-summary-card notification-summary-success">
      <span>启用通道</span>
      <strong>{activeChannelCount}</strong>
      <small>当前页启用</small>
    </div>
    <div class="notification-summary-card notification-summary-accent">
      <span>生效规则</span>
      <strong>{activeRuleCount}</strong>
      <small>当前页生效</small>
    </div>
  </div>
  <div class="notification-workspace">
  <section class="panel notification-channel-panel">
    <div class="panel-heading notification-heading">
      <div class="notification-heading-copy">
        <h2>通知通道 <small>CHANNELS</small></h2>
        <p>{channelTotal} 条通知通道</p>
      </div>
      <SearchInput
        className="notification-list-search"
        bind:value={channelQuery}
        width="min(200px, 100%)"
        height="32px"
        placeholder="搜索通知通道"
        ariaLabel="搜索通知通道"
      />
      <div class="notification-heading-actions">
        <button
          class="secondary"
          type="button"
          disabled={refreshing}
          on:click={() => loadData(scopeId, true)}
          aria-label="刷新通知通道"
          data-tooltip="刷新通知通道"
          ><RefreshCw size={15} class={refreshing ? 'spin' : ''} />刷新</button
        >
        <label class="notification-select-all">
          <input
            type="checkbox"
            checked={allChannelsSelected}
            disabled={selectableChannelIds.length === 0 || busyAction !== ''}
            aria-label="选择当前页可删除通知通道"
            on:change={(event) => {
              const checked = event.currentTarget.checked;
              selectedChannelIds = checked
                ? [...new Set([...selectedChannelIds, ...selectableChannelIds])]
                : selectedChannelIds.filter(
                    (id) => !selectableChannelIds.includes(id)
                  );
            }}
          />
          <span>全选</span>
        </label>
        <button
          class="danger-button"
          type="button"
          disabled={busyAction !== '' || selectedChannelIds.length === 0}
          on:click={requestSelectedChannelsDelete}
          ><Trash2 size={15} />删除通道</button
        >
        <button
          class="primary"
          type="button"
          on:click={() => (channelDialogOpen = true)}
          ><Plus size={16} />新增通道</button
        >
      </div>
    </div>
    {#if loadError}<div class="notification-error">
        <AlertTriangle size={15} />{loadError}
      </div>{/if}
    {#if loading || channelPageLoading}
      <div class="notification-state">
        <RefreshCw class="spin" size={22} /><span>正在读取通知通道。</span>
      </div>
    {:else if channelPageError}
      <div class="notification-error" role="alert">
        <AlertTriangle size={15} />{channelPageError}<button
          class="quiet-button"
          type="button"
          on:click={() => void loadChannelPage()}>重试</button
        >
      </div>
    {:else}
      <div class="channel-list">
        {#each pagedChannels as channel}
          <article class="channel-row">
            <div class="notification-row-start">
              {#if !channel.inherited}<input
                  type="checkbox"
                  checked={selectedChannelIds.includes(channel.id)}
                  disabled={busyAction !== ''}
                  aria-label={`选择 ${channel.name}`}
                  on:change={(event) => {
                    selectedChannelIds = event.currentTarget.checked
                      ? [...new Set([...selectedChannelIds, channel.id])]
                      : selectedChannelIds.filter((id) => id !== channel.id);
                  }}
                />{/if}<span class="channel-icon"><Bell size={17} /></span>
            </div>
            <div class="channel-main">
              <strong>{channel.name}</strong><span
                >{channel.kind} · {channel.rate_limit_per_minute} / 分钟 · {channel.inherited
                  ? '继承通道'
                  : '当前范围及下级范围'}</span
              >
            </div>
            <span
              class:disabled={channel.status !== 'active'}
              class="channel-status"
              >{channel.status === 'active' ? '启用' : '停用'}</span
            >
            <div class="inline-actions">
              <button
                class="quiet-button"
                type="button"
                disabled={busyAction !== '' || channel.inherited}
                on:click={() => void toggleChannel(channel)}
                data-tooltip={channel.status === 'active'
                  ? '停用通道'
                  : '启用通道'}
                aria-label={channel.status === 'active'
                  ? '停用通道'
                  : '启用通道'}
                ><svelte:component
                  this={channel.status === 'active' ? PowerOff : Power}
                  size={14}
                /></button
              ><button
                class="quiet-button"
                type="button"
                disabled={busyAction !== '' || channel.status !== 'active'}
                on:click={() => testChannel(channel)}
                ><Send size={14} />测试</button
              >
              {#if !channel.inherited}<button
                  class="quiet-button danger"
                  type="button"
                  disabled={busyAction !== ''}
                  on:click={() => deleteChannel(channel)}
                  aria-label={`删除 ${channel.name}`}
                  ><Trash2 size={14} /></button
                >{/if}
            </div>
          </article>
        {:else}
          <EmptyState className="empty-state"
            >当前范围还没有通知通道。</EmptyState
          >
        {/each}
      </div>
      <Pagination
        page={channelPage}
        total={channelTotal}
        onPageChange={(page) => (channelPage = page)}
      />
    {/if}
  </section>

  {#if ruleDialogOpen}<ModalDialog
      title={editingRuleId ? '编辑通知规则' : '新增通知规则'}
      description="配置巡检结果匹配、通知时段、通道及每个通道的消息模板。"
      confirmLabel={editingRuleId ? '保存规则' : '新增规则'}
      confirmForm="notification-rule-form"
      size="wide"
      busy={busyAction !== ''}
      confirmDisabled={!ruleName.trim() || ruleChannelIds.length === 0}
      onCancel={() => {
        resetRule();
        ruleDialogOpen = false;
      }}
      ><svelte:fragment slot="actions"
        ><button
          class="secondary"
          type="button"
          disabled={busyAction !== '' ||
            !ruleName.trim() ||
            ruleChannelIds.length === 0}
          on:click={() => void saveRule('disabled')}>暂存</button
        ></svelte:fragment
      >
      <form
        id="notification-rule-form"
        class="stack-form"
        on:submit|preventDefault={() => saveRule()}
      >
        <div class="form-grid">
          <FormField label="规则名称" required
            ><TextInput
              bind:value={ruleName}
              required
              maxlength={120}
            /></FormField
          >
          <FormField label="优先级"
            ><TextInput
              type="number"
              bind:value={rulePriority}
              ariaLabel="规则优先级"
            /></FormField
          >
        </div>
        <fieldset>
          <legend>
            匹配条件
            <small
              class="notification-legend-note"
              aria-label="不添加条件时，规则会匹配当前范围及其子范围内的所有请求通知结果。"
              data-tooltip="不添加条件时，规则会匹配当前范围及其子范围内的所有请求通知结果。"
            ></small>
          </legend>
          <div class="rule-conditions">
            {#each ruleConditions as condition, index}
              <div class="rule-condition">
                {#if index > 0}<DropdownSelect
                    value={condition.join_with_previous ?? 'all'}
                    on:change={(event) =>
                      updateCondition(index, {
                        join_with_previous: eventValue(event) as 'all' | 'any'
                      })}
                    options={[
                      { value: 'all', label: '且' },
                      { value: 'any', label: '或' }
                    ]}
                    ariaLabel="与上一条件的关系"
                  />{:else}<span class="condition-first-spacer"></span>{/if}
                <DropdownSelect
                  value={condition.field}
                  on:change={(event) =>
                    updateCondition(index, {
                      field: eventValue(
                        event
                      ) as InspectionRuleCondition['field'],
                      label_key:
                        eventValue(event) === 'task_label'
                          ? condition.label_key
                          : ''
                    })}
                  options={[
                    { value: 'result_level', label: '结果级别' },
                    { value: 'scope_type', label: '任务层级' },
                    { value: 'task_label', label: '任务标签' }
                  ]}
                  ariaLabel="条件字段"
                />
                {#if condition.field === 'task_label'}<TextInput
                    value={condition.label_key ?? ''}
                    on:input={(event) =>
                      updateCondition(index, { label_key: eventValue(event) })}
                    placeholder="标签键，例如 env"
                    ariaLabel="标签键"
                  />{/if}
                <DropdownSelect
                  value={condition.operator}
                  on:change={(event) =>
                    setConditionOperator(
                      index,
                      eventValue(event) as InspectionRuleCondition['operator']
                    )}
                  options={[
                    { value: 'equals', label: '等于' },
                    { value: 'not_equals', label: '不等于' },
                    { value: 'contains', label: '包含' },
                    { value: 'not_contains', label: '不包含' },
                    { value: 'prefix', label: '前缀' },
                    { value: 'suffix', label: '后缀' }
                  ]}
                  ariaLabel="条件运算符"
                />
                <TextInput
                  value={condition.values.join(', ')}
                  on:input={(event) =>
                    updateCondition(index, {
                      values: eventValue(event)
                        .split(',')
                        .map((value: string) => value.trim())
                        .filter(Boolean)
                    })}
                  placeholder={condition.field === 'result_level'
                    ? 'warning, critical'
                    : '多个值以逗号分隔'}
                  ariaLabel="条件值"
                />
                <DropdownSelect
                  value={condition.value_match}
                  on:change={(event) =>
                    updateCondition(index, {
                      value_match: eventValue(event) as 'all' | 'any'
                    })}
                  options={[
                    { value: 'any', label: '任一值' },
                    { value: 'all', label: '全部值' }
                  ]}
                  ariaLabel="条件值关系"
                />
                <button
                  class="quiet-button danger"
                  type="button"
                  aria-label="移除条件"
                  on:click={() =>
                    (ruleConditions = ruleConditions.filter(
                      (_, current) => current !== index
                    ))}><X size={14} /></button
                >
              </div>
            {/each}
          </div>
          <button
            class="quiet-button"
            type="button"
            on:click={() =>
              (ruleConditions = [...ruleConditions, newCondition()])}
            ><Plus size={14} />添加条件</button
          >
        </fieldset>
        <fieldset>
          <legend>
            生效时段
            <small
              class="notification-legend-note"
              aria-label="按运行环境时区判断；工作日为周一至周五，非工作日为周末。节假日需填写日期；指定日期只在填写的日期生效。留空时间表示全天，结束早于开始时表示跨越午夜。"
              data-tooltip="按运行环境时区判断；工作日为周一至周五，非工作日为周末。节假日需填写日期；指定日期只在填写的日期生效。留空时间表示全天，结束早于开始时表示跨越午夜。"
            ></small>
          </legend>
          <div class="day-options">
            {#each [['workday', '工作日'], ['non_workday', '非工作日'], ['holiday', '节假日'], ['specific_date', '指定日期']] as [value, label]}<label
                class="check-row"
                ><input
                  type="checkbox"
                  checked={ruleActiveDays.includes(
                    value as (typeof ruleActiveDays)[number]
                  )}
                  on:change={() =>
                    (ruleActiveDays = ruleActiveDays.includes(
                      value as (typeof ruleActiveDays)[number]
                    )
                      ? ruleActiveDays.filter((item) => item !== value)
                      : [
                          ...ruleActiveDays,
                          value as (typeof ruleActiveDays)[number]
                        ])}
                />{label}</label
              >{/each}
          </div>
          <FormField label="节假日 / 指定日期（YYYY-MM-DD，逗号分隔）"
            ><TextInput
              bind:value={ruleActiveDatesText}
              placeholder="例如：2026-10-01, 2026-10-02"
            /></FormField
          >
          <div class="form-grid">
            <FormField label="开始时间"
              ><input
                type="time"
                bind:value={ruleActiveStart}
                aria-label="规则开始时间"
              /></FormField
            ><FormField label="结束时间"
              ><input
                type="time"
                bind:value={ruleActiveEnd}
                aria-label="规则结束时间"
              /></FormField
            >
          </div>
        </fieldset>
        <fieldset>
          <legend>通知通道</legend>
          <div class="check-grid">
            {#each availableChannels.filter((channel) => channel.status === 'active') as channel}<label
                class="check-row"
                ><input
                  type="checkbox"
                  checked={ruleChannelIds.includes(channel.id)}
                  on:change={() =>
                    updateRuleChannels(toggle(ruleChannelIds, channel.id))}
                />{channel.name} · {channel.kind}</label
              >{:else}<p class="muted">请先新增一个可用通知通道。</p>{/each}
          </div>
        </fieldset>
        {#each ruleChannelTemplates as channelTemplate (channelTemplate.channel_id)}
          {@const channel = availableChannels.find(
            (item) => item.id === channelTemplate.channel_id
          )}
          <fieldset class="channel-template-fieldset">
            <legend>{channel?.name ?? channelTemplate.channel_id} 模板</legend>
            <FormField label="通知标题"
              ><TextInput
                value={channelTemplate.subject_template}
                ariaLabel={`${channel?.name ?? '通知通道'}标题模板`}
                on:input={(event) =>
                  updateChannelTemplate(channelTemplate.channel_id, {
                    subject_template: eventValue(event)
                  })}
              /></FormField
            >
            <FormField label="正文格式"
              ><DropdownSelect
                value={channelTemplate.body_format}
                options={[
                  { value: 'plain', label: '平台文本' },
                  { value: 'markdown', label: 'Markdown' },
                  { value: 'html', label: 'HTML' }
                ]}
                ariaLabel={`${channel?.name ?? '通知通道'}正文格式`}
                on:change={(event) =>
                  updateChannelTemplate(channelTemplate.channel_id, {
                    body_format: eventValue(event) as
                      'plain' | 'markdown' | 'html'
                  })}
              /></FormField
            >
            <FormField label="通知正文模板" labelNote={notificationTemplateHelp}
              ><TextArea
                rows={5}
                value={channelTemplate.body_template}
                ariaLabel={`${channel?.name ?? '通知通道'}正文模板`}
                on:input={(event) =>
                  updateChannelTemplate(channelTemplate.channel_id, {
                    body_template: (event.currentTarget as HTMLTextAreaElement)
                      .value
                  })}
              /></FormField
            >
          </fieldset>
        {/each}
      </form></ModalDialog
    >{/if}

  <section class="panel notification-rule-panel">
    <div class="panel-heading notification-heading">
      <div class="notification-heading-copy">
        <h2>通知规则 <small>RULES</small></h2>
        <p>{ruleTotal} 条通知规则</p>
      </div>
      <SearchInput
        className="notification-list-search"
        bind:value={ruleQuery}
        width="min(200px, 100%)"
        height="32px"
        placeholder="搜索通知规则"
        ariaLabel="搜索通知规则"
      />
      <div class="notification-heading-actions">
        <button
          class="secondary"
          type="button"
          disabled={refreshing}
          on:click={() => loadData(scopeId, true)}
          aria-label="刷新通知规则"
          data-tooltip="刷新通知规则"
          ><RefreshCw size={15} class={refreshing ? 'spin' : ''} />刷新</button
        >
        <label class="notification-select-all">
          <input
            type="checkbox"
            checked={allRulesSelected}
            disabled={selectableRuleIds.length === 0 || busyAction !== ''}
            aria-label="选择当前页可删除通知规则"
            on:change={(event) => {
              const checked = event.currentTarget.checked;
              selectedRuleIds = checked
                ? [...new Set([...selectedRuleIds, ...selectableRuleIds])]
                : selectedRuleIds.filter(
                    (id) => !selectableRuleIds.includes(id)
                  );
            }}
          />
          <span>全选</span>
        </label>
        <button
          class="danger-button"
          type="button"
          disabled={busyAction !== '' || selectedRuleIds.length === 0}
          on:click={requestSelectedRulesDelete}
          ><Trash2 size={15} />删除规则</button
        >
        <button
          class="primary"
          type="button"
          on:click={() => {
            resetRule();
            ruleDialogOpen = true;
          }}><Plus size={16} />新增规则</button
        >
      </div>
    </div>
    {#if rulePageLoading}<div class="notification-state" role="status">
        <RefreshCw class="spin" size={22} /><span>正在读取通知规则。</span>
      </div>{:else if rulePageError}<div
        class="notification-error"
        role="alert"
      >
        <AlertTriangle size={15} />{rulePageError}<button
          class="quiet-button"
          type="button"
          on:click={() => void loadRulePage()}>重试</button
        >
      </div>{:else}<div class="rule-list">
        {#each pagedRules as rule}<article class="rule-row">
            <div class="notification-row-start">
              {#if !rule.inherited}<input
                  type="checkbox"
                  checked={selectedRuleIds.includes(rule.id)}
                  disabled={busyAction !== ''}
                  aria-label={`选择 ${rule.name}`}
                  on:change={(event) => {
                    selectedRuleIds = event.currentTarget.checked
                      ? [...new Set([...selectedRuleIds, rule.id])]
                      : selectedRuleIds.filter((id) => id !== rule.id);
                  }}
                />{/if}<span class="channel-icon"><Bell size={17} /></span>
            </div>
            <div class="channel-main">
              <button
                class="rule-expand-button"
                type="button"
                aria-expanded={expandedRuleId === rule.id}
                on:click={() => void toggleRuleRecords(rule)}
                >{#if expandedRuleId === rule.id}<ChevronDown
                    size={14}
                  />{:else}<ChevronRight size={14} />{/if}<strong
                  >{rule.name}</strong
                ></button
              ><span
                >{rule.conditions.length
                  ? rule.conditions
                      .map(
                        (condition, index) =>
                          `${index ? (condition.join_with_previous === 'any' ? ' 或 ' : ' 且 ') : ''}${conditionText(condition)}`
                      )
                      .join('')
                  : '匹配所有请求通知结果'} · {rule.active_start
                  ? `${rule.active_start}–${rule.active_end}（运行环境时区）`
                  : '全天生效'} · {rule.channel_ids.length} 个通道 · {rule.inherited
                  ? '继承规则'
                  : '当前范围及下级范围'}</span
              >
            </div>
            <div class="inline-actions">
              <button
                class="quiet-button"
                type="button"
                disabled={busyAction !== '' || rule.inherited}
                on:click={() => editRule(rule)}
                aria-label={`编辑 ${rule.name}`}><Pencil size={14} /></button
              ><button
                class="quiet-button"
                type="button"
                disabled={busyAction !== '' || rule.inherited}
                on:click={() => void toggleRule(rule)}
                data-tooltip={rule.status === 'active'
                  ? '停用规则'
                  : '启用规则'}
                aria-label={rule.status === 'active' ? '停用规则' : '启用规则'}
                ><svelte:component
                  this={rule.status === 'active' ? PowerOff : Power}
                  size={14}
                /></button
              >{#if !rule.inherited}<button
                class="quiet-button danger"
                type="button"
                disabled={busyAction !== ''}
                on:click={() => deleteRule(rule)}
                aria-label={`删除 ${rule.name}`}><Trash2 size={14} /></button>{/if}
            </div>
            {#if expandedRuleId === rule.id}<div class="notification-records">
                {#if recordsLoading}<p class="muted">
                    正在读取通知记录…
                  </p>{:else if notificationRecords.length}
                  {#each notificationRecords as record}<div
                      class="notification-record-row"
                    >
                      <div>
                        <strong>{record.channel_name}</strong><span
                          >{record.subject}</span
                        >
                      </div>
                      <span class="notification-record-status"
                        >{record.status}</span
                      >
                      <time>{new Date(record.created_at).toLocaleString()}</time
                      >
                      {#if record.error_message}<small
                          class="notification-record-error"
                          >{record.error_message}</small
                        >{/if}
                    </div>{/each}
                {:else if !recordsError}
                  <p class="muted">该规则暂无通知记录。</p>
                {/if}
                {#if recordsError && notificationRecords.length}<p
                    class="notification-record-error"
                    role="alert"
                  >
                    {recordsError}<button
                      class="quiet-button"
                      type="button"
                      on:click={() => void loadRuleRecords(rule.id, true)}
                      >重试</button
                    >
                  </p>{/if}
                {#if recordsError && !notificationRecords.length}<p
                    class="notification-record-error"
                    role="alert"
                  >
                    {recordsError}<button
                      class="quiet-button"
                      type="button"
                      on:click={() => void loadRuleRecords(rule.id)}
                      >重试</button
                    >
                  </p>{/if}
                {#if recordsHasMore && !recordsLoading}<div
                    class="notification-records-load-more"
                  >
                    <LoadMore
                      label="加载更多通知记录"
                      loading={recordsLoadingMore}
                      failed={!!recordsError}
                      loadingLabel="正在加载通知记录"
                      shownCount={notificationRecords.length}
                      onClick={() => void loadMoreRecords()}
                    />
                  </div>{/if}
              </div>{/if}
          </article>{:else}<EmptyState className="empty-state"
            >当前范围还没有通知规则。</EmptyState
          >{/each}
      </div>
      <Pagination
        page={rulePage}
        total={ruleTotal}
        onPageChange={(page) => (rulePage = page)}
      />
    {/if}
  </section>
  </div>

  {#if channelDeleteTargets.length}
    <DeleteConfirmationDialog
      title={channelDeleteTargets.length === 1
        ? `删除通知通道“${channelDeleteTargets[0].name}”？`
        : `删除 ${channelDeleteTargets.length} 个通知通道？`}
      name={channelDeleteTargets.length === 1
        ? channelDeleteTargets[0].name
        : `删除 ${channelDeleteTargets.length} 个通知通道`}
      description={channelDeleteTargets.length === 1
        ? '删除后该通知通道配置和凭据将一并移除。'
        : `即将删除所选的 ${channelDeleteTargets.length} 个通知通道，配置和凭据将一并移除。`}
      impact="此操作不可撤销。"
      busy={busyAction !== ''}
      onCancel={() => (channelDeleteTargets = [])}
      onConfirm={deleteSelectedChannels}
    />
  {/if}
  {#if ruleDeleteTargets.length}
    <DeleteConfirmationDialog
      title={ruleDeleteTargets.length === 1
        ? `删除通知规则“${ruleDeleteTargets[0].name}”？`
        : `删除 ${ruleDeleteTargets.length} 个通知规则？`}
      name={ruleDeleteTargets.length === 1
        ? ruleDeleteTargets[0].name
        : `删除 ${ruleDeleteTargets.length} 个通知规则`}
      description={ruleDeleteTargets.length === 1
        ? '删除后规则停止匹配，已有通知记录保留。'
        : `即将删除所选的 ${ruleDeleteTargets.length} 个通知规则，已有通知记录保留。`}
      impact="此操作不可撤销。"
      busy={busyAction !== ''}
      onCancel={() => (ruleDeleteTargets = [])}
      onConfirm={deleteSelectedRules}
    />
  {/if}
  {#if channelDialogOpen}<ModalDialog
      title="新增通知通道"
      description="配置通道 Provider 和发送参数。"
      confirmLabel="新增通道"
      confirmForm="notification-channel-form"
      size="wide"
      busy={busyAction !== ''}
      confirmDisabled={!channelName.trim() || !channelKind}
      onCancel={() => (channelDialogOpen = false)}
      ><svelte:fragment slot="actions"
        ><button
          class="secondary"
          type="button"
          disabled={busyAction !== '' || !channelName.trim() || !channelKind}
          on:click={() => void createChannel('disabled')}>暂存</button
        ></svelte:fragment
      >
      <form
        id="notification-channel-form"
        class="stack-form"
        on:submit|preventDefault={() => createChannel()}
      >
        <div class="form-grid">
          <NotificationChannelFields
            {providers}
            bind:channelName
            bind:channelKind
            bind:channelRateLimit
            bind:channelConfig
          />
        </div>
      </form></ModalDialog
    >{/if}
</section>

<style>
  .notification-page {
    display: grid;
    gap: 1rem;
    min-width: 0;
  }

  .notification-summary {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 0.8rem;
  }
  .notification-summary-card {
    display: grid;
    min-width: 0;
    min-height: 88px;
    padding: 0.8rem 1rem;
    border: 1px solid var(--theme-border);
    border-left: 3px solid var(--theme-accent);
    border-radius: 0.45rem;
    background: var(--theme-bg-raised);
  }
  .notification-summary-card span,
  .notification-summary-card small {
    color: var(--theme-fg-muted);
    font-size: 0.76rem;
  }
  .notification-summary-card strong {
    color: var(--theme-fg-strong);
    font-size: 1.7rem;
    line-height: 1.15;
  }
  .notification-summary-success {
    border-left-color: var(--theme-success);
  }
  .notification-summary-accent {
    border-left-color: var(--theme-info);
  }
  .notification-workspace {
    display: grid;
    grid-template-columns: minmax(220px, 0.27fr) minmax(0, 1fr);
    gap: 1rem;
    min-width: 0;
  }
  .notification-channel-panel,
  .notification-rule-panel {
    min-width: 0;
  }
  .notification-channel-panel .panel-heading {
    align-items: flex-start;
  }
  .notification-channel-panel .notification-heading-actions {
    width: 100%;
  }
  .notification-channel-panel .channel-list {
    gap: 0.6rem;
  }
  .notification-channel-panel .channel-row {
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: start;
    padding: 0.8rem;
    border: 1px solid var(--theme-border);
    border-radius: 0.45rem;
    background: var(--theme-bg-raised);
  }
  .notification-channel-panel .channel-main {
    gap: 0.25rem;
  }
  .notification-channel-panel .channel-status {
    grid-column: 3;
    grid-row: 1;
  }
  .notification-channel-panel .inline-actions {
    grid-column: 1 / -1;
    justify-content: flex-end;
    padding-top: 0.35rem;
    border-top: 1px solid var(--theme-border);
  }
  .notification-rule-panel .rule-list {
    gap: 0;
  }
  .notification-rule-panel .rule-row {
    padding: 0.85rem 0.75rem;
  }

  .notification-heading {
    align-items: center;
    flex-wrap: wrap;
    min-height: 60px;
    padding: 10px 15px;
    border-bottom: 1px solid var(--theme-divider);
  }
  .notification-heading-copy {
    min-width: 0;
  }
  .notification-heading-copy h2 {
    margin: 0;
    color: var(--theme-fg-strong);
    font-size: 16px;
    white-space: nowrap;
  }
  .notification-heading-copy h2 small {
    margin-left: 5px;
    color: var(--theme-fg-muted);
    font-size: 12px;
    font-weight: 600;
    letter-spacing: 0.04em;
    vertical-align: middle;
  }
  .notification-heading-copy p {
    margin: 5px 0 0;
    color: var(--theme-fg-muted);
    font-size: 12px;
    line-height: 1.2;
    white-space: nowrap;
  }
  .notification-heading-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
  }
  .notification-heading-actions button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    white-space: nowrap;
  }
  .notification-select-all {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    color: var(--theme-fg-muted);
    font-size: 11px;
    white-space: nowrap;
  }
  .notification-row-start {
    display: flex;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    width: calc(2rem + 21px);
  }
  .notification-row-start input[type='checkbox'] {
    width: 13px;
    height: 13px;
    margin: 0;
  }
  .notification-error {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    color: var(--theme-fg-muted);
  }
  .notification-error {
    color: var(--theme-danger);
    margin-bottom: 0.75rem;
  }
  .notification-state {
    display: flex;
    min-height: 9rem;
    align-items: center;
    justify-content: center;
    gap: 0.55rem;
    color: var(--theme-fg-muted);
  }
  .channel-list {
    display: grid;
    gap: 0.45rem;
  }
  .rule-list,
  .rule-conditions {
    display: grid;
    gap: 0.45rem;
  }
  .channel-row {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto auto;
    align-items: center;
    gap: 0.7rem;
    padding: 0.7rem;
    border-bottom: 1px solid var(--theme-border);
  }
  .rule-row {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: center;
    gap: 0.7rem;
    padding: 0.7rem;
    border-bottom: 1px solid var(--theme-border);
  }
  .rule-expand-button {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    width: max-content;
    max-width: 100%;
    padding: 0;
    color: var(--theme-fg);
    background: transparent;
    border: 0;
    text-align: left;
  }
  .rule-expand-button strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .notification-records {
    grid-column: 1 / -1;
    padding: 0.4rem 0.25rem 0.25rem 2.8rem;
  }
  .notification-records-load-more {
    margin-top: 8px;
  }
  .notification-record-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
    align-items: center;
    gap: 0.65rem;
    padding: 0.55rem 0;
    border-top: 1px solid var(--theme-border);
  }
  .notification-record-row > div {
    display: grid;
    min-width: 0;
    gap: 0.2rem;
  }
  .notification-record-row span,
  .notification-record-row time,
  .notification-record-row small {
    color: var(--theme-fg-muted);
    font-size: 0.75rem;
  }
  .notification-record-error {
    grid-column: 1 / -1;
    color: var(--theme-danger) !important;
  }
  .day-options {
    display: flex;
    flex-wrap: wrap;
    gap: 0.8rem;
    padding: 0.2rem 0 0.6rem;
  }
  .notification-legend-note {
    display: inline-grid;
    width: 7px;
    height: 7px;
    margin-left: 3px;
    color: var(--theme-fg-muted);
    vertical-align: -1px;
    cursor: help;
    opacity: 0.72;
  }
  .notification-legend-note::before {
    display: grid;
    width: 100%;
    height: 100%;
    border: 0.5px solid currentColor;
    border-radius: 50%;
    content: 'i';
    font-size: 5px;
    font-weight: 700;
    line-height: 6px;
    place-items: center;
  }
  .channel-template-fieldset {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 0.6rem;
  }
  .channel-template-fieldset > :global(.form-field:last-child) {
    grid-column: 1 / -1;
  }
  .condition-first-spacer {
    display: block;
  }
  .rule-condition {
    display: grid;
    grid-template-columns:
      3.5rem minmax(7rem, 1fr) minmax(8rem, 1fr) minmax(7rem, 0.8fr)
      minmax(12rem, 1.5fr) minmax(7rem, 0.8fr) auto;
    gap: 0.45rem;
    align-items: center;
  }
  .channel-icon {
    display: grid;
    place-items: center;
    width: 2rem;
    height: 2rem;
    color: var(--theme-icon-fg);
    background: var(--theme-icon-bg);
    border-radius: 0.4rem;
  }
  .channel-main {
    min-width: 0;
    display: grid;
    gap: 0.18rem;
  }
  .channel-main span {
    color: var(--theme-fg-muted);
    font-size: 0.78rem;
  }
  .channel-status {
    color: var(--theme-success);
    font-size: 0.8rem;
  }
  .channel-status.disabled {
    color: var(--theme-fg-muted);
  }
  @media (max-width: 900px) {
    .rule-condition {
      grid-template-columns: 1fr 1fr;
    }
    .channel-template-fieldset {
      grid-template-columns: 1fr;
    }
    .channel-template-fieldset > :global(.form-field:last-child) {
      grid-column: auto;
    }
  }
  @media (max-width: 720px) {
    .notification-workspace {
      grid-template-columns: minmax(0, 1fr);
    }

    .channel-row,
    .rule-row {
      grid-template-columns: auto minmax(0, 1fr);
    }
    .channel-status,
    .inline-actions {
      grid-column: 2;
    }
    .notification-records {
      padding-left: 0;
    }
    .notification-record-row {
      grid-template-columns: 1fr auto;
    }
    .notification-record-row time {
      grid-column: 1 / -1;
    }
  }
  @media (max-width: 640px) {
    .notification-summary {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .notification-heading {
      align-items: stretch;
      flex-direction: column;
      gap: 12px;
      height: auto;
      min-height: 60px;
    }
    .notification-heading-actions {
      justify-content: flex-end;
    }
  }
  @media (max-width: 420px) {
    .notification-summary-card {
      min-height: 76px;
      padding: 0.65rem 0.75rem;
    }
    .notification-summary-card strong {
      font-size: 1.35rem;
    }
  }
</style>
