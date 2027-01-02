<script lang="ts">
  import {
    createNotificationSummary,
    deliveryMetrics
  } from './notificationSummary';
  import { createStatusUpdates, withStatus } from '../../lib/statusUpdates';
  import { changedFields } from '../../lib/changes';
  import ScopeLevelCell from '../../components/ScopeLevelCell.svelte';
  import TagList from '../../components/TagList.svelte';
  import { formatLabels, labelTags, parseLabels } from '../../lib/labels';
  import EmptyState from '../../components/EmptyState.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import { deleteSelected } from '../../lib/deleteSelected';
  import { fieldLabels } from '../inspection/inspectionEvent';
  import {
    channelTLS,
    channelPairIncomplete,
    supportsTLS,
    tlsError,
    providerConfig
  } from './channelTLS';
  import { onDestroy } from 'svelte';
  import NotificationChannelRow from './NotificationChannelRow.svelte';
  import NotificationChannelFields from './NotificationChannelFields.svelte';
  import {
    activeSchedule,
    scheduleDraft,
    exceptionDraft,
    exceptionPayload,
    scheduleInvalid,
    scheduleSummary,
    validityLabel
  } from './notificationSchedule';
  import NotificationValidity from './NotificationValidity.svelte';
  import NotificationScheduleFields from './NotificationScheduleFields.svelte';
  import {
    parseNotificationTags,
    targetDraft,
    type TargetDraft
  } from './notificationTags';
  import NotificationTargetEditor from './NotificationTargetEditor.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import LoadMore from '../../components/LoadMore.svelte';
  import Switch from '../../components/Switch.svelte';
  import type { ReadonlyTableColumn } from '../../components/ReadonlyTable.svelte';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import {
    AlertTriangle,
    Copy,
    Pencil,
    Plus,
    RefreshCw,
    Trash2,
    X
  } from 'lucide-svelte';
  import {
    api,
    ApiError,
    type InspectionNotificationRule,
    type InspectionRuleCondition,
    type NotificationAccess,
    type NotificationChannel,
    type NotificationRecord,
    type NotificationProvider
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import {
    scopeContains,
    scopeName,
    scopeType,
    type ScopeChoice
  } from '../../lib/scope';

  export let scopeId = '';
  const channelUpdates = createStatusUpdates(() => scopeId);
  const ruleUpdates = createStatusUpdates(() => scopeId);
  export let scopes: ScopeChoice[] = [];
  export let access: NotificationAccess = {};
  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void = () => {};

  let channels: NotificationChannel[] = [];
  $: canRead = access['notification:read']?.includes(scopeId) ?? false;
  $: canManageChannels =
    access['notification:channel:manage']?.includes(scopeId) ?? false;
  $: canManageRule = (rule: InspectionNotificationRule) =>
    !rule.inherited &&
    Boolean(access['notification:rule:manage']?.includes(rule.scope_id));
  $: canEditRule = (rule: InspectionNotificationRule) =>
    canManageRule(rule) &&
    Boolean(access['notification:channel:use']?.includes(rule.scope_id));
  $: canManageRules =
    Boolean(access['notification:rule:manage']?.includes(scopeId)) ||
    rules.some(canManageRule);
  $: canEditHere = Boolean(
    access['notification:rule:manage']?.includes(scopeId) &&
    access['notification:channel:use']?.includes(scopeId)
  );
  $: deliveryScope = (rule: InspectionNotificationRule) =>
    rule.inherited ? scopeId : rule.scope_id;
  $: canReadRecords = (rule: InspectionNotificationRule) =>
    Boolean(
      access['notification:delivery:read']?.includes(deliveryScope(rule))
    );
  $: canReadDelivery =
    Boolean(access['notification:delivery:read']?.includes(scopeId)) ||
    rules.some(canReadRecords);
  let retryTarget: NotificationRecord | undefined;
  let targetChannels: NotificationChannel[] = [];
  let targetGeneration = 0;
  let targetLoading = false;
  let targetError = '';
  $: void loadTargetChannels(
    ruleDialogOpen ? ruleScopeId : '',
    scopeId,
    channels
  );

  async function loadTargetChannels(
    owner: string,
    workspace: string,
    available: NotificationChannel[]
  ) {
    const generation = ++targetGeneration;
    // Management lists include descendants. Rules can only use local or inherited channels.
    const usable = (channel: NotificationChannel) =>
      channel.scope_id === owner || channel.inherited;
    if (!owner || owner === workspace) {
      targetChannels = owner ? available.filter(usable) : [];
      targetLoading = false;
      targetError = '';
      return;
    }
    targetLoading = true;
    targetError = '';
    targetChannels = [];
    try {
      const items = await api.notificationChannels(owner);
      if (generation === targetGeneration)
        targetChannels = items.filter(usable);
    } catch (error) {
      if (generation === targetGeneration)
        targetError = describeError(
          error,
          '读取目标范围通道失败',
          '查看通知配置'
        );
    } finally {
      if (generation === targetGeneration) targetLoading = false;
    }
  }
  let channelQuery = '';
  let providers: NotificationProvider[] = [];
  let channelGeneration = 0;
  $: channelTerms = channelQuery
    .trim()
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean);
  $: visibleChannels = channels.filter((channel) =>
    channelTerms.every((term) =>
      [
        channel.name,
        channel.kind,
        channel.status,
        ...labelTags(channel.labels)
      ].some((value) => value.toLowerCase().includes(term))
    )
  );
  let loadedScopeId = '';
  let loading = false;
  let busyAction = '';
  let loadError = '';
  let channelName = '';
  let channelKind = '';
  let channelLabels = '';
  let channelRate = 1000;
  let tls = channelTLS();
  $: tlsEnabled = supportsTLS(
    providers.find((p) => p.kind === channelKind),
    channelConfig,
    tls
  );
  let channelConfig: Record<string, string> = {};
  let channelScopeId = '';
  let rules: InspectionNotificationRule[] = [];
  let ruleQuery = '';
  let editingRule: InspectionNotificationRule | undefined;
  $: editingRuleId = editingRule?.id ?? '';
  let ruleScopeId = '';
  let ruleName = '';
  let ruleValidFrom = '';
  let ruleValidUntil = '';
  let ruleLabels = '';
  let ruleConditions: InspectionRuleCondition[] = [];

  let active = scheduleDraft();
  let exception = exceptionDraft();
  let exceptionEnabled = false;

  let ruleTargets: TargetDraft[] = [];
  $: targetTags = ruleTargets.map((target) =>
    parseNotificationTags(target.tagsText)
  );
  $: invalidSchedule =
    scheduleInvalid(active) || (exceptionEnabled && scheduleInvalid(exception));
  $: ruleIncomplete =
    !ruleName.trim() ||
    !ruleOwnerOptions.some(({ value }) => value === ruleScopeId) ||
    targetLoading ||
    Boolean(targetError) ||
    !ruleTargets.length ||
    ruleTargets.some((target) => !target.channel_id) ||
    targetTags.some(({ error }) => error) ||
    invalidSchedule;

  const defaultSubject = 'OpsSeek 巡检 · {{.task}} · {{.level}}';
  const defaultBody =
    '# {{.task}} · {{.level}}\n\n{{.content}}\n\n未核实项\n{{.unchecked}}';
  const fieldOptions = Object.entries(fieldLabels).map(([value, label]) => ({
    value,
    label
  }));
  const examples: Partial<Record<InspectionRuleCondition['field'], string>> = {
    level: 'warning, critical',
    scope: 'platform, team, project',
    trigger: 'schedule, manual',
    status: 'succeeded',
    duration: '毫秒，例如 30000',
    ctime: '2026-12-29'
  };
  const opLabels: Record<InspectionRuleCondition['operator'], string> = {
    equals: '等于',
    not_equals: '不等于',
    contains: '包含',
    not_contains: '不包含',
    prefix: '前缀',
    suffix: '后缀',
    gt: '大于',
    gte: '大于等于',
    lt: '小于',
    lte: '小于等于'
  };
  const operators = Object.entries(opLabels).map(([value, label]) => ({
    value,
    label
  }));
  const textOperators = operators.slice(0, 6);
  const durationOperators = operators.filter(({ value }) =>
    ['equals', 'not_equals', 'gt', 'gte', 'lt', 'lte'].includes(value)
  );
  let notificationRecords: NotificationRecord[] = [];
  let recordsLoading = false;
  let recordsLoadingMore = false;
  let recordsHasMore = false;
  let recordsCursor: string | undefined;
  let recordsRuleID = '';
  let recordsError = '';
  let recordsRequestGeneration = 0;
  let rulePage = 1;
  let ruleTotal = 0;
  let rulePageGeneration = 0;
  let rulePageLoading = false;
  let rulePageError = '';
  $: notificationPageSize = $pageSizePreference;
  const notificationRecordPageSize = 50;
  let channelDialogOpen = false;
  let testingChannel = false;
  let ruleDialogOpen = false;
  let selectedRuleIds: string[] = [];
  let ruleDeleteTargets: InspectionNotificationRule[] = [];
  const summary = createNotificationSummary();
  $: void summary.load(canRead ? scopeId : '');
  $: metrics = deliveryMetrics($summary);
  $: summaryPlaceholder = $summary === null ? '统计暂不可用' : '正在读取…';
  function refreshSummary() {
    if (canRead) void summary.load(scopeId);
  }
  $: ownerOptions = scopes
    .filter(({ id }) => scopeContains(scopes, scopeId, id))
    .map(({ id }) => {
      const path = scopePath(id);
      return {
        value: id,
        label: scopeLabel(id),
        tooltip: path,
        searchFields: { path }
      };
    });

  $: channelOwnerOptions = ownerOptions.filter(({ value }) =>
    access['notification:channel:manage']?.includes(value)
  );
  $: ruleOwnerOptions = ownerOptions.filter(
    ({ value }) =>
      access['notification:rule:manage']?.includes(value) &&
      access['notification:channel:use']?.includes(value) &&
      access['notification:read']?.includes(value)
  );
  $: channelIncomplete =
    !Number.isInteger(channelRate) ||
    channelRate < 1 ||
    channelRate > 2147483647 ||
    channelPairIncomplete(tls, tlsEnabled) ||
    !!tlsError(tls, tlsEnabled) ||
    !channelName.trim() ||
    !channelKind ||
    !channelOwnerOptions.some(({ value }) => value === channelScopeId);

  function scopePath(id: string) {
    const path: string[] = [];
    for (
      let item = scopes.find((scope) => scope.id === id);
      item;
      item = scopes.find((scope) => scope.id === item?.parentId)
    )
      path.unshift(item.name);
    return path.join(' / ');
  }

  function scopeLabel(id: string | undefined) {
    if (!id) return '未指定级别';
    const type = scopeType(scopes, id);
    const label =
      type === 'platform' ? '平台' : type === 'team' ? '团队' : '项目';
    return `${label} · ${scopeName(scopes, id)}`;
  }

  $: if (!canRead) {
    loadedScopeId = '';
  } else if (scopeId && scopeId !== loadedScopeId) {
    loadedScopeId = scopeId;
    channelDialogOpen = false;
    ruleDialogOpen = false;
    selectedRuleIds = [];
    ruleDeleteTargets = [];
    retryTarget = undefined;
    channels = [];
    providers = [];
    void loadChannels();
  }
  function describeError(
    error: unknown,
    fallback: string,
    action = '管理通知规则'
  ) {
    return formatErrorMessage(error, fallback, {
      forbidden: `当前范围没有权限执行此操作（${action}），请联系管理员。`,
      unauthorized: '会话已过期，请重新登录。'
    });
  }

  async function loadChannels() {
    const generation = ++channelGeneration;
    const targetScopeId = scopeId;
    loading = true;
    loadError = '';
    try {
      const [items, options] = await Promise.all([
        api.notificationChannels(targetScopeId),
        api.notificationProviders(targetScopeId)
      ]);
      if (generation !== channelGeneration || targetScopeId !== scopeId) return;
      channels = items;
      providers = options;
      if (!channelKind)
        channelKind =
          options.find((provider) => provider.supported)?.kind ?? '';
    } catch (error) {
      if (generation === channelGeneration)
        loadError = describeError(error, '通知通道加载失败', '查看通知配置');
    } finally {
      if (generation === channelGeneration) loading = false;
    }
  }

  let editingChannelId = '';
  let editingRevision = 0;
  function openChannel(channel?: NotificationChannel) {
    testingChannel = false;
    editingChannelId = channel?.id ?? '';
    editingRevision = channel?.revision ?? 0;
    channelScopeId =
      channel?.scope_id ??
      (canManageChannels ? scopeId : (channelOwnerOptions[0]?.value ?? ''));
    channelName = channel?.name ?? '';
    channelKind =
      channel?.kind ?? providers.find((p) => p.supported)?.kind ?? '';
    channelLabels = formatLabels(channel?.labels);
    channelRate = channel?.rate_limit_per_minute ?? 1000;
    tls = channelTLS(channel?.config);
    channelConfig = { ...channel?.config };
    for (const key of [
      'tls_ca',
      'tls_cert',
      'tls_key',
      'tls_https',
      'tls_insecure'
    ])
      delete channelConfig[key];
    for (const f of providers.find((p) => p.kind === channelKind)?.fields ?? [])
      if (f.secret) delete channelConfig[f.name];
    channelDialogOpen = true;
  }
  function copyChannel(channel: NotificationChannel) {
    openChannel(channel);
    editingChannelId = '';
    tls = channelTLS();
    if (channel.inherited) channelScopeId = scopeId;
    channelName = `${channel.name}（副本）`;
  }
  async function saveChannel(status: 'active' | 'disabled' = 'active') {
    if (busyAction || testingChannel || channelIncomplete) return;
    busyAction = 'create';
    try {
      const body = {
        scope_id: channelScopeId,
        name: channelName.trim(),
        labels: parseLabels(channelLabels),
        rate_limit_per_minute: channelRate,
        config: providerConfig(channelConfig, tls, tlsEnabled)
      };
      if (editingChannelId) {
        await api.updateConfiguredNotificationChannel(editingChannelId, {
          ...body,
          revision: editingRevision,
          clear_tls: tls.clear
        });
      } else {
        await api.createConfiguredNotificationChannel({
          ...body,
          kind: channelKind,
          status
        });
      }
      refreshSummary();
      void loadChannels();
      channelName = '';
      channelConfig = {};
      channelDialogOpen = false;
      onNotice(
        editingChannelId
          ? '通道已保存。'
          : status === 'disabled'
            ? '通知通道已暂存并停用。'
            : '通知通道已创建。'
      );
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        void loadChannels();
        onError('通道已被其他操作修改，请重新打开通道后保存。');
      } else onError(describeError(error, '保存通道失败', '管理通知通道'));
    } finally {
      busyAction = '';
    }
  }

  function toggleChannel(channel: NotificationChannel) {
    void channelUpdates.toggle(
      channel,
      (status) =>
        api.updateConfiguredNotificationChannel(channel.id, {
          scope_id: channel.scope_id,
          revision: channel.revision,
          status
        }),
      (updated, status) => {
        channels = channels.map((item) =>
          item.id === updated.id
            ? {
                ...item,
                ...updated,
                last_connection_test: updated.last_connection_test
              }
            : item
        );
        refreshSummary();
        if (loading) void loadChannels();
        onNotice(status === 'active' ? '通知通道已启用。' : '通知通道已停用。');
      },
      (error) => {
        if (error instanceof ApiError && error.status === 409) {
          void loadChannels();
          onError('通道已变更，请核对最新状态后重试。');
        } else
          onError(describeError(error, '更新通知通道状态失败', '管理通知通道'));
      }
    );
  }

  let testingIds = new Set<string>();
  let disposed = false;
  onDestroy(() => {
    disposed = true;
    channelGeneration++;
  });

  async function testChannel(channel: NotificationChannel) {
    if (
      testingIds.has(channel.id) ||
      channel.inherited ||
      !access['notification:test']?.includes(channel.scope_id) ||
      channel.status !== 'active'
    )
      return;
    testingIds = new Set(testingIds).add(channel.id);
    const workspace = scopeId;
    const current = () => !disposed && scopeId === workspace;
    try {
      await api.testConfiguredNotificationChannel(channel.id, channel.scope_id);
      if (current()) onNotice(`已向「${channel.name}」发送测试通知。`);
    } catch (error) {
      if (current())
        onError(describeError(error, '测试通知通道失败', '测试通知通道'));
    } finally {
      if (current()) await loadChannels();
      testingIds.delete(channel.id);
      testingIds = new Set(testingIds);
    }
  }

  async function deleteChannel(channel: NotificationChannel) {
    busyAction = `delete-${channel.id}`;
    try {
      await api.deleteConfiguredNotificationChannel(
        channel.id,
        channel.scope_id
      );
      refreshSummary();
      channels = channels.filter((item) => item.id !== channel.id);
      onNotice(`通知通道「${channel.name}」已删除。`);
    } catch (error) {
      onError(describeError(error, '删除通知通道失败', '管理通知通道'));
    } finally {
      busyAction = '';
    }
  }

  async function retryDelivery() {
    const target = retryTarget;
    if (
      busyAction ||
      !target?.retry_attempt ||
      !access['notification:retry']?.includes(target.scope_id)
    )
      return;
    busyAction = 'retry';
    try {
      await api.retryNotification(
        target.id,
        target.scope_id,
        target.retry_attempt
      );
      if (retryTarget !== target) return;
      retryTarget = undefined;
      refreshSummary();
      onNotice('已重新加入投递队列。');
      if (recordsRuleID) await loadRuleRecords(recordsRuleID);
    } catch (error) {
      if (retryTarget !== target) return;
      retryTarget = undefined;
      onError(
        describeError(error, '重新投递失败，请刷新记录后重试', '重试投递')
      );
    } finally {
      busyAction = '';
    }
  }
  function newCondition(): InspectionRuleCondition {
    return {
      join_with_previous: 'all',
      field: 'level',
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
    editingRule = undefined;
    ruleScopeId = canEditHere ? scopeId : (ruleOwnerOptions[0]?.value ?? '');
    ruleName = '';
    ruleValidFrom = '';
    ruleValidUntil = '';
    ruleLabels = '';
    ruleConditions = [];

    active = scheduleDraft();
    exception = exceptionDraft();
    exceptionEnabled = false;
    ruleTargets = [];
  }
  function editRule(rule: InspectionNotificationRule) {
    editingRule = rule;
    ruleScopeId = rule.scope_id;
    ruleName = rule.name;
    ruleValidFrom = rule.valid_from ?? '';
    ruleValidUntil = rule.valid_until ?? '';
    ruleLabels = formatLabels(rule.labels);
    ruleConditions = rule.conditions.map((condition) => ({
      ...condition,
      values: [...condition.values]
    }));

    active = activeSchedule(rule);
    exceptionEnabled = Boolean(rule.exception_schedule?.days?.length);
    exception = exceptionDraft(rule.exception_schedule);
    ruleTargets = rule.targets.map(targetDraft);
    ruleDialogOpen = true;
  }

  function copyRule(rule: InspectionNotificationRule) {
    editRule(rule);
    editingRule = undefined;
    ruleScopeId = scopeId;
    ruleName = `${rule.name}（副本）`;
  }
  const ruleColumns: ReadonlyTableColumn[] = [
    { key: 'name', label: '规则名称' },
    { key: 'scope', label: '规则级别', width: '114px' },
    { key: 'conditions', label: '匹配条件' },
    { key: 'time', label: '生效时段' },
    { key: 'channels', label: '通知目标' },
    { key: 'status', label: '状态', width: '72px', align: 'center' },
    { key: 'actions', label: '操作', width: '116px', align: 'center' }
  ];
  $: visibleRuleColumns = canManageRules
    ? ruleColumns
    : ruleColumns.filter((column) => column.key !== 'actions');
  function conditionText(condition: InspectionRuleCondition) {
    const field =
      fieldLabels[condition.field] +
      (condition.label_key ? ' ' + condition.label_key : '');
    return `${field} ${opLabels[condition.operator]} ${condition.values.join('、')}`;
  }
  function addRuleTarget(channelID = '') {
    ruleTargets = [
      ...ruleTargets,
      {
        enabled: true,
        channel_id: channelID,
        recipients: [],
        tagsText: '',
        subject_template: defaultSubject,
        body_template: defaultBody,
        body_format: 'markdown'
      }
    ];
  }
  function removeRuleTarget(index: number) {
    ruleTargets = ruleTargets.filter((_, i) => i !== index);
  }
  function toggleRuleRecords(
    rule: InspectionNotificationRule,
    expanded: boolean
  ) {
    if (!canReadRecords(rule)) return;
    resetRecords();
    if (expanded) {
      recordsRuleID = rule.id;
      void loadRuleRecords(rule.id);
    }
  }
  function resetRecords() {
    recordsRequestGeneration += 1;
    recordsLoading = false;
    recordsLoadingMore = false;
    recordsRuleID = '';
    notificationRecords = [];
    recordsHasMore = false;
    recordsCursor = undefined;
    recordsError = '';
  }
  async function loadRuleRecords(ruleID: string, append = false) {
    const rule = rules.find((item) => item.id === ruleID);
    if (
      !rule ||
      !canReadRecords(rule) ||
      recordsLoading ||
      (append && recordsLoadingMore)
    )
      return;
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
        deliveryScope(rule),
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
        append ? '加载更多通知记录失败' : '读取通知记录失败',
        '查看投递记录'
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

  $: if (rulePage > Math.max(1, Math.ceil(ruleTotal / notificationPageSize)))
    rulePage = Math.max(1, Math.ceil(ruleTotal / notificationPageSize));
  let previousRuleQuery = '';
  $: if (`${scopeId}|${ruleQuery}` !== previousRuleQuery) {
    previousRuleQuery = `${scopeId}|${ruleQuery}`;
    rulePage = 1;
  }
  $: rulePageSignature = `${scopeId}|${ruleQuery}|${rulePage}|${notificationPageSize}`;
  let previousRulePageSignature = '';
  $: if (!canRead) previousRulePageSignature = '';
  else if (scopeId && rulePageSignature !== previousRulePageSignature) {
    previousRulePageSignature = rulePageSignature;
    void loadRulePage();
  }
  async function loadRulePage(background = false) {
    if (!background) {
      resetRecords();
      rulePageLoading = true;
      rulePageError = '';
      rules = [];
    }
    const generation = ++rulePageGeneration;
    const requestedScopeID = scopeId;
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
      if (recordsRuleID && !rules.some((item) => item.id === recordsRuleID))
        resetRecords();
      selectedRuleIds = selectedRuleIds.filter((id) =>
        result.items.some((item) => item.id === id && canManageRule(item))
      );
      ruleTotal = result.total ?? result.items.length;
    } catch (error) {
      if (generation === rulePageGeneration) {
        const message = describeError(
          error,
          '通知规则列表加载失败',
          '查看通知配置'
        );
        if (!background) rulePageError = message;
        onError(message);
      }
    } finally {
      if (generation === rulePageGeneration) rulePageLoading = false;
    }
  }
  async function saveRule(status = editingRule?.status ?? 'active') {
    if (busyAction || ruleIncomplete) return;
    const previous = editingRule;
    busyAction = 'rule';
    try {
      const body = {
        scope_id: ruleScopeId,
        name: ruleName.trim(),
        ...(ruleValidFrom || previous?.valid_from
          ? { valid_from: ruleValidFrom }
          : {}),
        ...(ruleValidUntil || previous?.valid_until
          ? { valid_until: ruleValidUntil }
          : {}),
        labels: parseLabels(ruleLabels),
        status,
        conditions: ruleConditions,
        active_days: active.days,
        active_dates: active.dates,
        active_ranges: active.ranges,
        ...(active.day_numbers.length || previous?.active_day_numbers?.length
          ? { active_day_numbers: active.day_numbers }
          : {}),
        ...(exceptionEnabled || previous?.exception_schedule?.days?.length
          ? {
              exception_schedule: exceptionEnabled
                ? exceptionPayload(exception)
                : {}
            }
          : {}),
        targets: ruleTargets.map(({ tagsText, ...target }, index) => ({
          ...target,
          tags: targetTags[index].tags
        }))
      };
      if (previous)
        await api.updateInspectionNotificationRule(previous.id, {
          revision: previous.revision,
          ...changedFields(
            {
              labels: {},
              ...previous,
              targets: previous.targets.map((target) => ({
                ...target,
                tags: target.tags ?? {}
              }))
            },
            body
          ),
          scope_id: ruleScopeId
        });
      else await api.createInspectionNotificationRule(body);
      refreshSummary();
      void loadRulePage();
      resetRule();
      ruleDialogOpen = false;
      onNotice(
        status === 'disabled' ? '通知规则已暂存并停用。' : '通知规则已保存。'
      );
    } catch (error) {
      onError(describeError(error, '保存通知规则失败', '管理规则并使用通道'));
    } finally {
      busyAction = '';
    }
  }

  function toggleRule(rule: InspectionNotificationRule) {
    void ruleUpdates.toggle(
      rule,
      (status) =>
        api.updateInspectionNotificationRule(rule.id, {
          revision: rule.revision,
          scope_id: rule.scope_id,
          status
        }),
      (updated, status) => {
        rules = rules.map((rule) =>
          rule.id === updated.id
            ? { ...rule, status: updated.status, revision: updated.revision }
            : rule
        );
        refreshSummary();
        // Server-side searches can match the status as well as rule metadata.
        if (rulePageLoading || ruleQuery.trim())
          void loadRulePage(!rulePageLoading);
        onNotice(status === 'active' ? '通知规则已启用。' : '通知规则已停用。');
      },
      (error) => onError(describeError(error, '更新通知规则状态失败'))
    );
  }
  async function deleteRule(rule: InspectionNotificationRule) {
    busyAction = `rule-${rule.id}`;
    try {
      await api.deleteInspectionNotificationRule(rule.id, rule.scope_id);
      refreshSummary();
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
      .filter((rule): rule is InspectionNotificationRule =>
        Boolean(rule && canManageRule(rule))
      );
  }
  async function deleteSelectedRules() {
    const targets = ruleDeleteTargets;
    if (!canManageRules || !targets.length || busyAction) return;
    busyAction = 'delete-rules';
    try {
      const { removed, failedIds, failure } = await deleteSelected(
        targets,
        (rule) => api.deleteInspectionNotificationRule(rule.id, rule.scope_id),
        describeError
      );
      if (targets !== ruleDeleteTargets) return;
      refreshSummary();
      rules = rules.filter((rule) => !removed.has(rule.id));
      selectedRuleIds = failedIds;
      ruleDeleteTargets = [];
      if (editingRuleId && removed.has(editingRuleId)) resetRule();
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
  {#if canRead}
    <section class="notification-summary summary-grid" aria-label="通知统计">
      <article>
        <span>通知通道</span>
        <strong>{$summary?.channels ?? '—'}</strong>
        <small
          >{$summary
            ? `${$summary.active_channels} 个启用`
            : summaryPlaceholder}</small
        >
      </article>
      <article>
        <span>通知规则</span>
        <strong>{$summary?.rules ?? '—'}</strong>
        <small data-tooltip="按规则启用状态统计，不受列表筛选和分页影响"
          >{$summary
            ? `${$summary.active_rules} 个生效`
            : summaryPlaceholder}</small
        >
      </article>
      <article
        data-tooltip="近 24 小时投递成功数 ÷ 已完成投递数，不含跳过、排队和投递中的记录"
      >
        <span>通知成功率</span>
        <strong>{metrics.success}</strong>
        <small>{metrics.successNote}</small>
      </article>
      <article
        data-tooltip="近 24 小时已完成投递数 ÷ 24，同一条投递重试只计一次"
      >
        <span>通知频率</span>
        <strong>{metrics.frequency}</strong>
        <small>{metrics.frequencyNote}</small>
      </article>
    </section>
    <div class="notification-workspace">
      <section class="panel notification-channel-panel">
        <div class="panel-heading notification-heading">
          <div class="notification-heading-copy">
            <h2>通道 <small>CHANNELS</small></h2>
            <p>{visibleChannels.length} 个通道</p>
          </div>
          <SearchInput
            className="notification-list-search"
            bind:value={channelQuery}
            width="100%"
            height="32px"
            placeholder="搜索"
            ariaLabel="搜索通知通道"
          />
          <div class="notification-heading-actions">
            <button
              class="icon-button list-action"
              type="button"
              disabled={loading}
              on:click={() => {
                refreshSummary();
                void loadChannels();
              }}
              aria-label="刷新通知通道"
              data-tooltip="刷新通知通道"
              ><RefreshCw size={15} class={loading ? 'spin' : ''} /></button
            >
            {#if channelOwnerOptions.length}<button
                class="icon-button list-action"
                type="button"
                disabled={!!busyAction}
                on:click={() => openChannel()}
                aria-label="新增通道"
                data-tooltip="新增通道"><Plus size={16} /></button
              >{/if}
          </div>
        </div>
        {#if loadError}
          <div class="notification-error" role="alert">
            <AlertTriangle size={15} />{loadError}<button
              class="quiet-button"
              type="button"
              on:click={() => void loadChannels()}>重试</button
            >
          </div>
        {:else if loading && !channels.length}
          <div class="notification-state">
            <RefreshCw class="spin" size={22} /><span>正在读取通知通道。</span>
          </div>
        {:else}
          <div class="channel-list compact-scrollbar">
            {#each visibleChannels as channel (channel.id)}
              <NotificationChannelRow
                {channel}
                level={scopeType(scopes, channel.scope_id)}
                owner={scopeLabel(channel.scope_id)}
                providerName={providers.find(
                  (provider) => provider.kind === channel.kind
                )?.name ?? channel.kind}
                canManage={channel.inherited
                  ? canManageChannels
                  : Boolean(
                      access['notification:channel:manage']?.includes(
                        channel.scope_id
                      )
                    )}
                canTest={Boolean(
                  access['notification:test']?.includes(channel.scope_id)
                )}
                busy={!!busyAction}
                testing={testingIds.has(channel.id)}
                pending={$channelUpdates.get(channel.id)}
                onTest={() => void testChannel(channel)}
                onToggle={() => toggleChannel(channel)}
                onEdit={() => openChannel(channel)}
                onCopy={() => copyChannel(channel)}
                onDelete={() => void deleteChannel(channel)}
              />
            {:else}
              <EmptyState className="empty-state"
                >{channelTerms.length
                  ? '没有匹配的通知通道。'
                  : '当前范围还没有通知通道。'}</EmptyState
              >
            {/each}
          </div>
        {/if}
      </section>

      {#if ruleDialogOpen}<ModalDialog
          title={editingRuleId ? '编辑规则' : '新增规则'}
          description="配置匹配条件、生效时段与通知目标。"
          confirmLabel={editingRuleId ? '保存' : '创建'}
          confirmForm="notification-rule-form"
          coverage="target"
          inertTarget=".notification-rule-panel"
          positionTarget=".notification-rule-panel"
          widthTargetRatio={0.9}
          dialogClass="notification-rule-dialog"
          size="wide"
          busy={busyAction !== ''}
          confirmDisabled={ruleIncomplete}
          onCancel={() => {
            resetRule();
            ruleDialogOpen = false;
          }}
          ><svelte:fragment slot="actions"
            ><button
              class="secondary"
              type="button"
              disabled={busyAction !== '' || ruleIncomplete}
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
              <FormField
                label="有效期限"
                asLabel={false}
                labelNoteTone="muted"
                labelNote="可选单日或起止日期。开启「不设截止日」后，从所选日期起长期有效。留空则始终有效。"
              >
                <NotificationValidity
                  bind:from={ruleValidFrom}
                  bind:until={ruleValidUntil}
                />
              </FormField>
              <FormField
                label="所属级别"
                labelNoteTone="muted"
                labelNote={editingRuleId
                  ? '已有规则的所属级别不可修改。'
                  : '规则会在所属级别及其下级范围生效。'}
                ><DropdownSelect
                  bind:value={ruleScopeId}
                  options={ruleOwnerOptions}
                  on:change={() => {
                    ruleTargets = ruleTargets.map((target) => ({
                      ...target,
                      channel_id: '',
                      recipients: []
                    }));
                  }}
                  disabled={Boolean(editingRuleId)}
                  ariaLabel="规则所属级别"
                  placeholder="选择所属级别"
                /></FormField
              >
            </div>
            <FormField
              label="规则标签"
              labelNoteTone="muted"
              labelNote="用于分类和搜索，不参与任务匹配。输入 key=value 或单个标签后按回车。"
            >
              <TextInput
                tagged
                bind:value={ruleLabels}
                ariaLabel="规则标签"
                placeholder={ruleLabels ? '' : '输入标签后回车'}
                autocomplete="off"
              />
            </FormField>
            <fieldset>
              <legend class="notification-condition-legend">
                匹配条件
                <small
                  class="notification-legend-note"
                  aria-label="不添加条件时，规则会匹配当前范围及其子范围内所有成功的定时巡检事件。"
                  data-tooltip="不添加条件时，规则会匹配当前范围及其子范围内所有成功的定时巡检事件。"
                ></small>
              </legend>
              <div class="rule-conditions">
                {#each ruleConditions as condition, index}
                  <div
                    class="rule-condition"
                    class:with-label={condition.field === 'labels'}
                  >
                    {#if index > 0}<DropdownSelect
                        value={condition.join_with_previous ?? 'all'}
                        on:change={(event) =>
                          updateCondition(index, {
                            join_with_previous: eventValue(event) as
                              'all' | 'any'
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
                          label_key: '',
                          values: [],
                          operator: 'equals',
                          value_match: 'any'
                        })}
                      options={fieldOptions.filter(
                        ({ value }) => !['status', 'trigger'].includes(value)
                      )}
                      ariaLabel="条件字段"
                    />
                    {#if condition.field === 'labels'}<TextInput
                        value={condition.label_key ?? ''}
                        on:input={(event) =>
                          updateCondition(index, {
                            label_key: eventValue(event)
                          })}
                        placeholder="标签键（可选）"
                        ariaLabel="标签键"
                      />{/if}
                    <DropdownSelect
                      value={condition.operator}
                      on:change={(event) =>
                        setConditionOperator(
                          index,
                          eventValue(
                            event
                          ) as InspectionRuleCondition['operator']
                        )}
                      options={condition.field === 'duration'
                        ? durationOperators
                        : textOperators}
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
                      placeholder={examples[condition.field] ??
                        '多个值以逗号分隔'}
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
                      class="icon-button delete-action"
                      type="button"
                      aria-label="移除条件"
                      on:click={() =>
                        (ruleConditions = ruleConditions.filter(
                          (_, current) => current !== index
                        ))}><X size={15} /></button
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
              <legend>生效时段</legend>
              <NotificationScheduleFields bind:schedule={active} />
            </fieldset>
            <fieldset>
              <legend>例外时段</legend>
              <div class="exception-heading">
                <Switch
                  checked={exceptionEnabled}
                  ariaLabel="启用例外时段"
                  on:change={(event) => (exceptionEnabled = event.detail)}
                />
                <span>启用后，即使在生效时段内，以下时段也不发送通知。</span>
              </div>
              {#if exceptionEnabled}
                <NotificationScheduleFields
                  bind:schedule={exception}
                  exception
                />
                {#if exception.days.includes('everyday') && !exception.ranges.length}
                  <small role="status" class="exception-warning"
                    >例外时段覆盖每日全天，此规则将不会发送通知。</small
                  >
                {/if}
              {/if}
            </fieldset>
            <fieldset>
              <legend>通知目标</legend>
              {#if targetLoading}
                <p class="muted">正在读取可用通道…</p>
              {:else if targetError}
                <p class="notification-error" role="alert">
                  {targetError}
                  <button
                    type="button"
                    class="quiet-button"
                    on:click={() =>
                      loadTargetChannels(ruleScopeId, scopeId, channels)}
                    >重试</button
                  >
                </p>
              {/if}
              {#each ruleTargets as target, index (target)}
                <NotificationTargetEditor
                  bind:target
                  tagError={targetTags[index].error}
                  channels={targetChannels}
                  {providers}
                  {scopes}
                  {index}
                  remove={() => removeRuleTarget(index)}
                />
              {:else}<p class="muted">请至少添加一个通知目标。</p>{/each}
              <button
                type="button"
                class="quiet-button add-target"
                disabled={targetLoading || !!targetError}
                on:click={() => addRuleTarget()}
                ><span>添加通知目标</span><svg
                  width="12"
                  height="6"
                  viewBox="0 0 12 6"
                  aria-hidden="true"
                  ><path
                    d="m1 1 5 4 5-4"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="1.5"
                    stroke-linejoin="round"
                  /></svg
                ></button
              >
            </fieldset>
          </form></ModalDialog
        >{/if}

      <section class="panel notification-rule-panel">
        <div class="panel-heading searchable-heading">
          <div class="notification-heading-copy">
            <h2>规则 <small>RULES</small></h2>
            <p>{ruleTotal} 个规则</p>
          </div>
          <SearchInput
            bind:value={ruleQuery}
            width="100%"
            height="32px"
            placeholder="搜索通知规则"
            ariaLabel="搜索通知规则"
          />
          <div class="searchable-heading-actions">
            <button
              class="secondary"
              type="button"
              disabled={rulePageLoading}
              on:click={() => {
                refreshSummary();
                void loadRulePage();
              }}
              aria-label="刷新通知规则"
              data-tooltip="刷新通知规则"
              ><RefreshCw
                size={15}
                class={rulePageLoading ? 'spin' : ''}
              /><span>刷新</span></button
            >
            {#if canManageRules}<button
                class="danger-button"
                type="button"
                disabled={busyAction !== '' || selectedRuleIds.length === 0}
                on:click={requestSelectedRulesDelete}
                aria-label="删除规则"
                data-tooltip="删除规则"
                ><Trash2 size={15} /><span>删除规则</span></button
              >
            {/if}
            {#if ruleOwnerOptions.length}<button
                class="primary"
                type="button"
                disabled={!!busyAction}
                aria-label="新增规则"
                data-tooltip="新增规则"
                on:click={() => {
                  resetRule();
                  ruleDialogOpen = true;
                }}><Plus size={16} /><span>新增规则</span></button
              >{/if}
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
          </div>{:else}<ExpandableTable
            columns={visibleRuleColumns}
            fillPanel
            rows={rules}
            selectable={canManageRules}
            expandable={canReadDelivery}
            canExpandRow={canReadRecords}
            singleExpand
            bind:selectedIds={selectedRuleIds}
            canSelectRow={(rule) => canManageRule(rule) && !busyAction}
            onRowToggle={toggleRuleRecords}
            emptyText={ruleQuery.trim()
              ? '没有匹配的通知规则。'
              : '当前范围还没有通知规则。'}
            emptyRowBorder={false}
          >
            <svelte:fragment slot="cell" let:row let:column>
              {@const rule = row as InspectionNotificationRule}
              {#if column.key === 'name'}
                <strong class="rule-name" data-tooltip={rule.name}
                  >{rule.name}</strong
                >
                {@const validity = validityLabel(
                  rule.valid_from,
                  rule.valid_until
                )}
                <small
                  class="rule-validity"
                  data-tooltip={`有效期限 · ${validity}`}>{validity}</small
                >
                {#if Object.keys(rule.labels ?? {}).length}
                  <div class="rule-labels table-secondary">
                    <TagList
                      tags={labelTags(rule.labels)}
                      fit
                      wrap={false}
                      maxItems={3}
                      ariaLabel="规则标签"
                    />
                  </div>
                {/if}
              {:else if column.key === 'scope'}
                <ScopeLevelCell
                  level={scopeType(scopes, rule.scope_id)}
                  name={scopeName(scopes, rule.scope_id)}
                  inherited={rule.inherited}
                />
              {:else if column.key === 'conditions'}
                <span class="rule-conditions-text"
                  >{rule.conditions.length
                    ? rule.conditions
                        .map(
                          (condition, index) =>
                            `${index ? (condition.join_with_previous === 'any' ? ' 或 ' : ' 且 ') : ''}${conditionText(condition)}`
                        )
                        .join('')
                    : '匹配所有成功的定时巡检事件'}</span
                >
              {:else if column.key === 'time'}
                {@const summary = scheduleSummary(activeSchedule(rule))}
                <span data-tooltip={`${summary}（运行环境时区）`}
                  >{summary}</span
                >
                {#if rule.exception_schedule?.days?.length}
                  {@const excluded = scheduleSummary(
                    scheduleDraft(rule.exception_schedule)
                  )}
                  <small
                    class="exception-summary"
                    data-tooltip={`例外：${excluded}（运行环境时区）`}
                    >例外 · {excluded}</small
                  >
                {/if}
              {:else if column.key === 'channels'}
                {rule.target_count ?? rule.targets?.length ?? 0} 个目标
              {:else if column.key === 'status'}
                <Switch
                  checked={$ruleUpdates.get(rule.id) ??
                    rule.status === 'active'}
                  pending={$ruleUpdates.has(rule.id)}
                  disabled={busyAction !== '' ||
                    !canManageRule(rule) ||
                    (rule.status !== 'active' && !canEditRule(rule))}
                  ariaLabel={rule.status === 'active'
                    ? `停用 ${rule.name}`
                    : `启用 ${rule.name}`}
                  tooltip={rule.status === 'active' ? '停用规则' : '启用规则'}
                  on:change={() => void toggleRule(rule)}
                />
              {:else if column.key === 'actions'}
                <div class="inline-actions">
                  <button
                    class="icon-button edit-action"
                    type="button"
                    disabled={busyAction !== '' || !canEditRule(rule)}
                    on:click={() => editRule(rule)}
                    data-tooltip="编辑规则"
                    aria-label={`编辑 ${rule.name}`}
                    ><Pencil size={15} /></button
                  >{#if rule.inherited}<button
                      class="icon-button list-action"
                      type="button"
                      disabled={!canEditHere || busyAction !== ''}
                      on:click={() => copyRule(rule)}
                      data-tooltip="复制匹配条件和时段，需重新选择通知目标"
                      aria-label={`复制规则 ${rule.name} 到当前级别`}
                      ><Copy size={15} /></button
                    >{:else}<button
                      class="icon-button delete-action"
                      type="button"
                      disabled={!canManageRule(rule) || busyAction !== ''}
                      on:click={() => deleteRule(rule)}
                      data-tooltip="删除规则"
                      aria-label={`删除 ${rule.name}`}
                      ><Trash2 size={15} /></button
                    >{/if}
                </div>
              {/if}
            </svelte:fragment>
            <svelte:fragment slot="details" let:row>
              {@const rule = row as InspectionNotificationRule}
              <div class="notification-records">
                {#if recordsLoading}<p class="muted">
                    正在读取通知记录…
                  </p>{:else if notificationRecords.length}
                  {#each notificationRecords as record}<div
                      class="notification-record-row"
                    >
                      <div>
                        <strong>{record.channel_name}</strong><span
                          >{record.subject ||
                            '标题和正文需对应范围的巡检管理权限'}</span
                        >
                      </div>
                      <span class="notification-record-status"
                        >{record.status}</span
                      >
                      <time>{new Date(record.created_at).toLocaleString()}</time
                      >
                      {#if record.retry_attempt && access['notification:retry']?.includes(record.scope_id)}
                        <button
                          type="button"
                          class="secondary"
                          disabled={!!busyAction}
                          on:click={() => (retryTarget = record)}
                          >重新投递</button
                        >
                      {/if}
                      {#if record.message}
                        <details>
                          <summary>通知正文</summary>
                          <p>{record.message}</p>
                        </details>
                      {/if}
                      {#if record.error_message}<small
                          class="notification-record-error"
                          >{record.error_message}</small
                        >{/if}
                    </div>{/each}
                {:else if !recordsError}
                  <p class="muted">该规则暂无通知记录。</p>
                {/if}
                {#if recordsError}
                  <p class="notification-error" role="alert">
                    <span>{recordsError}</span>
                    <button
                      class="quiet-button"
                      type="button"
                      on:click={() =>
                        void loadRuleRecords(
                          rule.id,
                          notificationRecords.length > 0
                        )}>重试</button
                    >
                  </p>
                {/if}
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
              </div>
            </svelte:fragment>
          </ExpandableTable>
          <Pagination
            page={rulePage}
            total={ruleTotal}
            onPageChange={(page) => (rulePage = page)}
          />
        {/if}
      </section>
    </div>

    {#if retryTarget}
      <ModalDialog
        title="重新投递通知"
        confirmLabel="确认投递"
        busy={!!busyAction}
        onCancel={() => (retryTarget = undefined)}
        onConfirm={retryDelivery}
        size="small"
      >
        将通过「{retryTarget.channel_name}」向原接收对象再次发送同一条通知。若对方已收到，可能产生重复通知。
      </ModalDialog>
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
        title={editingChannelId ? '编辑通道' : '新增通道'}
        description="本级及全部下级可用"
        confirmLabel={editingChannelId ? '保存' : '创建'}
        confirmForm="notification-channel-form"
        dialogClass="notification-channel-dialog"
        busy={busyAction !== ''}
        confirmDisabled={channelIncomplete || testingChannel}
        onCancel={() => (channelDialogOpen = false)}
        ><svelte:fragment slot="actions"
          >{#if !editingChannelId}<button
              class="secondary"
              type="button"
              disabled={busyAction !== '' ||
                testingChannel ||
                channelIncomplete}
              on:click={() => void saveChannel('disabled')}>暂存</button
            >{/if}</svelte:fragment
        >
        <form
          id="notification-channel-form"
          class="stack-form"
          on:submit|preventDefault={() => saveChannel()}
        >
          <NotificationChannelFields
            {editingChannelId}
            {editingRevision}
            {providers}
            ownerOptions={channelOwnerOptions}
            canTest={access['notification:test']?.includes(channelScopeId) ??
              false}
            busy={!!busyAction}
            bind:testing={testingChannel}
            bind:channelName
            bind:channelKind
            bind:channelScopeId
            bind:channelLabels
            bind:channelRate
            bind:tls
            {tlsEnabled}
            bind:channelConfig
          />
        </form></ModalDialog
      >{/if}
  {:else}
    <EmptyState>当前范围没有通知查看权限，请切换范围或联系管理员。</EmptyState>
  {/if}
</section>

<style>
  .notification-page {
    display: flex;
    flex-direction: column;
    flex: 1 0 auto;
    gap: var(--summary-content-gap);
    min-width: 0;
    padding-top: var(--page-content-top-gap);
  }

  .notification-workspace {
    min-width: 0;
    flex: 1 0 180px;
    min-height: 180px;
    display: grid;
    grid-template-rows: minmax(0, 1fr);
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 10px;
  }
  .notification-rule-panel,
  .notification-channel-panel {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  .notification-rule-panel {
    grid-column: span 3;
  }
  .notification-channel-panel {
    container-type: inline-size;
  }
  .notification-channel-panel .panel-heading {
    display: grid;
    grid-template-columns: max-content minmax(0, 1fr) auto;
    gap: 8px;
    align-items: center;
    padding-inline: 12px;
  }
  @container (width < 300px) {
    .notification-channel-panel .panel-heading {
      gap: 4px;
      padding-inline: 6px;
    }
    .notification-channel-panel .notification-heading-copy h2 small {
      margin-left: 0;
      font-size: 11px;
    }
  }
  @container (width < 250px) {
    .notification-channel-panel .panel-heading {
      grid-template-columns: minmax(0, 1fr) auto;
      padding-block: 5px;
    }
    .notification-channel-panel .notification-heading-copy {
      grid-column: 1 / -1;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 4px;
    }
    .notification-channel-panel .notification-heading-copy p {
      margin: 0;
      font-size: 11px;
    }
  }
  .channel-list {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 9px;
    padding: 10px;
    overflow-y: auto;
  }
  .notification-rule-panel .inline-actions {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 2px;
  }
  .notification-rule-panel :global(.pagination) {
    margin-top: auto;
    flex: none;
  }
  .notification-rule-panel :global(.expandable-table thead th) {
    position: sticky;
    top: 0;
    border-top: 0;
  }
  .exception-heading {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 12px;
    color: var(--theme-fg-muted);
  }
  .exception-summary {
    display: block;
    margin-top: 4px;
    color: var(--theme-fg-muted);
  }
  .exception-warning {
    color: var(--theme-danger);
  }
  .rule-validity {
    display: block;
    margin-top: 3px;
    color: var(--theme-fg-muted);
    white-space: nowrap;
  }
  .rule-labels {
    margin-top: 4px;
    max-width: 220px;
    min-width: 0;
  }
  .rule-conditions-text {
    overflow-wrap: anywhere;
  }
  .notification-heading {
    flex: none;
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
    gap: 5px;
  }
  .notification-error {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    color: var(--theme-danger);
    margin-bottom: 0.75rem;
    overflow-wrap: anywhere;
  }
  .notification-error .quiet-button {
    flex: none;
    white-space: nowrap;
  }
  .notification-state {
    display: flex;
    min-height: 9rem;
    align-items: center;
    justify-content: center;
    gap: 0.55rem;
    color: var(--theme-fg-muted);
  }
  .rule-conditions {
    display: grid;
    gap: 0.45rem;
  }
  .notification-rule-panel :global(.expandable-table-toggle) {
    margin-inline: auto;
  }
  .rule-name {
    display: block;
    max-width: 240px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .notification-records {
    padding: 8px 16px 8px 36px;
  }
  .notification-records-load-more {
    margin-top: 8px;
  }
  .notification-record-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto auto;
    align-items: center;
    gap: 0.65rem;
    padding: 0.55rem 0;
    border-top: 1px solid var(--theme-border);
  }
  .notification-record-row details {
    grid-column: 1 / -1;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }
  .notification-record-row summary {
    cursor: pointer;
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
  .notification-record-row .notification-record-error {
    grid-column: 1 / -1;
    color: var(--theme-danger);
  }
  .notification-legend-note {
    display: inline-grid;
    flex: 0 0 10px;
    width: 10px;
    height: 10px;
    margin: 0;
    color: var(--theme-fg-muted);
    cursor: help;
    opacity: 0.72;
  }
  .notification-condition-legend {
    display: flex;
    align-items: center;
    gap: 5px;
  }
  .notification-legend-note::before {
    display: grid;
    width: 100%;
    height: 100%;
    border: 1px solid currentColor;
    border-radius: 50%;
    content: 'i';
    font-size: 7px;
    font-weight: 700;
    line-height: 8px;
    place-items: center;
  }
  .condition-first-spacer {
    display: block;
  }
  #notification-rule-form {
    container-type: inline-size;
    min-width: 0;
    grid-template-columns: minmax(0, 1fr);
  }
  #notification-rule-form .form-grid {
    grid-template-columns: minmax(0, 1.3fr) minmax(152px, 1fr) minmax(0, 1fr);
    align-items: start;
  }
  .add-target {
    position: relative;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 0;
    width: 100%;
    height: 18px;
    margin-top: 10px;
    padding: 0;
    border: 0;
    border-radius: 3px;
    background: var(--theme-bg-subtle);
    color: var(--theme-fg-muted);
    font-size: 12px;
    line-height: 12px;
    text-align: center;
  }
  .add-target::before {
    content: '';
    position: absolute;
    inset: -3px 0;
  }
  .notification-error .quiet-button:enabled:is(:hover, :focus-visible, :active),
  #notification-rule-form
    :global(.quiet-button:enabled:is(:hover, :focus-visible, :active)) {
    background: var(--theme-bg-accent-soft);
    color: var(--theme-fg-strong);
  }
  #notification-rule-form :global(.quiet-button:focus-visible) {
    outline: 2px solid var(--theme-action);
    outline-offset: 2px;
  }
  #notification-rule-form :global(.quiet-button:disabled) {
    color: var(--theme-fg-muted);
    background: transparent;
  }
  .rule-condition {
    display: grid;
    grid-template-columns:
      62px minmax(0, 1fr) minmax(0, 0.9fr) minmax(0, 1.6fr)
      minmax(0, 0.85fr) auto;
    gap: 0.45rem;
    align-items: center;
  }
  :global(.dialog.modal-dialog.notification-channel-dialog) {
    width: min(780px, calc(100vw - 40px));
  }
  .rule-condition.with-label {
    grid-template-columns:
      62px minmax(0, 1fr) minmax(0, 1fr) minmax(0, 0.9fr)
      minmax(0, 1.4fr) minmax(0, 0.85fr) auto;
  }
  @container (max-width: 730px) {
    .rule-condition,
    .rule-condition.with-label {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .condition-first-spacer {
      display: none;
    }
  }
  @container (max-width: 460px) {
    #notification-rule-form .form-grid {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  @media (max-width: 520px) {
    :global(.notification-rule-dialog .modal-dialog-title p) {
      display: none;
    }
    :global(.notification-rule-dialog .modal-dialog-actions button) {
      padding-inline: 8px;
    }
  }
  @media (max-width: 960px) {
    .notification-summary {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .notification-rule-panel {
      grid-column: auto;
    }
    .notification-workspace {
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: repeat(2, minmax(0, 1fr));
      flex-basis: 390px;
      min-height: 390px;
    }
  }
  @media (720px < width <= 960px) and (height < 760px) {
    .notification-summary {
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }
  }
  @container (width < 420px) {
    .notification-rule-panel .notification-heading-copy {
      flex-basis: auto;
    }
    .notification-rule-panel .notification-heading-copy h2 small {
      display: none;
    }
  }
  @media (max-width: 720px) {
    .notification-records {
      padding-inline: 12px;
    }
    .notification-record-row {
      grid-template-columns: 1fr auto;
    }
    .notification-record-row time {
      grid-column: 1 / -1;
    }
  }
</style>
