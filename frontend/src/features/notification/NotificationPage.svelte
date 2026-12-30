<script lang="ts">
  import { changedFields } from '../../lib/changes';
  import EmptyState from '../../components/EmptyState.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import { deleteSelected } from '../../lib/deleteSelected';
  import NotificationChannelFields from './NotificationChannelFields.svelte';
  import NotificationScheduleFields from './NotificationScheduleFields.svelte';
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
    Bell,
    Copy,
    ChevronDown,
    ChevronRight,
    Pencil,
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
  import { scopeName, scopeType, type ScopeChoice } from '../../lib/scope';

  export let scopeId = '';
  export let scopes: ScopeChoice[] = [];
  export let manageScopes: ScopeChoice[] = [];
  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void = () => {};

  let channels: NotificationChannel[] = [];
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
      [channel.name, channel.kind, channel.status].some((value) =>
        value.toLowerCase().includes(term)
      )
    )
  );
  let loadedScopeId = '';
  let loading = false;
  let busyAction = '';
  let loadError = '';
  let channelName = '';
  let channelKind = '';
  let channelRateLimit = 30;
  let channelConfig: Record<string, string> = {};
  let channelScopeId = '';
  let rules: InspectionNotificationRule[] = [];
  let ruleQuery = '';
  let editingRuleId = '';
  let ruleScopeId = '';
  let ruleName = '';
  let ruleConditions: InspectionRuleCondition[] = [];

  let ruleActiveDays: InspectionNotificationRule['active_days'] = ['everyday'];
  let ruleActiveDates: string[] = [];
  let ruleActiveRanges: NonNullable<InspectionNotificationRule['active_ranges']> = [];

  const defaultSubject = 'OpsSeek 巡检 · {{.task}} · {{.level}}';
  const defaultBody =
    '# {{.task}} · {{.level}}\n\n{{.content}}\n\n未核实项\n{{.unchecked}}';
  let ruleTargets: InspectionNotificationRule['targets'] = [];
  $: ruleChannelIds = ruleTargets.map((route) => route.channel_id);
  import { fieldLabels } from '../inspection/inspectionEvent';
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
  let ruleDialogOpen = false;
  let selectedRuleIds: string[] = [];
  let ruleDeleteTargets: InspectionNotificationRule[] = [];
  $: activeChannelCount = channels.filter(
    (channel) => channel.status === 'active'
  ).length;
  $: activeRuleCount = rules.filter((rule) => rule.status === 'active').length;
  $: ownerOptions = manageScopes.map((item) => ({
    value: item.id,
    label: `${scopeType(scopes, item.id) === 'platform' ? '平台' : scopeType(scopes, item.id) === 'team' ? '团队' : '项目'} · ${item.name}`,
    description: scopePath(item.id)
  }));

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

  $: if (scopeId && scopeId !== loadedScopeId) {
    loadedScopeId = scopeId;
    channelDialogOpen = false;
    ruleDialogOpen = false;
    selectedRuleIds = [];
    ruleDeleteTargets = [];
    channels = [];
    providers = [];
    void loadChannels();
  }
  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前范围没有通知管理权限。',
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
        loadError = describeError(error, '通知通道加载失败');
    } finally {
      if (generation === channelGeneration) loading = false;
    }
  }

  let editingChannelId = '';
  function openChannel(channel?: NotificationChannel) {
    editingChannelId = channel?.id ?? '';
    channelScopeId = channel?.scope_id ?? scopeId;
    channelName = channel?.name ?? '';
    channelKind =
      channel?.kind ?? providers.find((p) => p.supported)?.kind ?? '';
    channelRateLimit = channel?.rate_limit_per_minute ?? 30;
    channelConfig = { ...channel?.config };
    for (const f of providers.find((p) => p.kind === channelKind)?.fields ?? [])
      if (f.secret) delete channelConfig[f.name];
    channelDialogOpen = true;
  }
  function copyChannel(channel: NotificationChannel) {
    openChannel(channel);
    editingChannelId = '';
    channelScopeId = scopeId;
    channelName = `${channel.name}（副本）`;
  }
  async function saveChannel(status: 'active' | 'disabled' = 'active') {
    busyAction = 'create';
    try {
      if (editingChannelId) {
        await api.updateConfiguredNotificationChannel(editingChannelId, {
          scope_id: channelScopeId,
          name: channelName.trim(),
          config: channelConfig,
          rate_limit_per_minute: channelRateLimit
        });
      } else
        await api.createConfiguredNotificationChannel({
          scope_id: channelScopeId,
          name: channelName.trim(),
          kind: channelKind,
          config: channelConfig,
          status,
          rate_limit_per_minute: channelRateLimit
        });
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
      onError(describeError(error, '保存通道失败'));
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
          scope_id: channel.scope_id,
          status
        }
      );
      channels = channels.map((item) =>
        item.id === updated.id ? updated : item
      );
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
      await api.testConfiguredNotificationChannel(channel.id, channel.scope_id);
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
      await api.deleteConfiguredNotificationChannel(
        channel.id,
        channel.scope_id
      );
      channels = channels.filter((item) => item.id !== channel.id);
      onNotice(`通知通道「${channel.name}」已删除。`);
    } catch (error) {
      onError(describeError(error, '删除通知通道失败'));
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
    editingRuleId = '';
    ruleScopeId = scopeId;
    ruleName = '';
    ruleConditions = [];

    ruleActiveDays = ['everyday'];
    ruleActiveDates = [];
    ruleActiveRanges = [];
    ruleTargets = [];
  }
  function editRule(rule: InspectionNotificationRule) {
    editingRuleId = rule.id;
    ruleScopeId = rule.scope_id;
    ruleName = rule.name;
    ruleConditions = rule.conditions.map((condition) => ({
      ...condition,
      values: [...condition.values]
    }));

    ruleActiveDays = [...(rule.active_days ?? [])];
    ruleActiveDates = [...(rule.active_dates ?? [])];
    ruleActiveRanges = (rule.active_ranges ?? []).map((item) => ({ ...item }));
    ruleTargets = rule.targets.map((item) => ({
      ...item,
      recipients: [...item.recipients]
    }));
    ruleDialogOpen = true;
  }

  function copyRule(rule: InspectionNotificationRule) {
    editRule(rule);
    editingRuleId = '';
    ruleScopeId = scopeId;
    ruleName = `${rule.name}（副本）`;
  }
  const ruleColumns: ReadonlyTableColumn[] = [
    { key: 'name', label: '规则名称' },
    { key: 'conditions', label: '匹配条件' },
    { key: 'time', label: '生效时段' },
    { key: 'channels', label: '通知通道' },
    { key: 'status', label: '状态', width: '72px', align: 'center' },
    { key: 'actions', label: '操作', width: '110px', align: 'center' }
  ];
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

  $: if (rulePage > Math.max(1, Math.ceil(ruleTotal / notificationPageSize)))
    rulePage = Math.max(1, Math.ceil(ruleTotal / notificationPageSize));
  let previousRuleQuery = '';
  $: if (`${scopeId}|${ruleQuery}` !== previousRuleQuery) {
    previousRuleQuery = `${scopeId}|${ruleQuery}`;
    rulePage = 1;
  }
  $: rulePageSignature = `${scopeId}|${ruleQuery}|${rulePage}|${notificationPageSize}`;
  let previousRulePageSignature = '';
  $: if (scopeId && rulePageSignature !== previousRulePageSignature) {
    previousRulePageSignature = rulePageSignature;
    void loadRulePage();
  }
  async function loadRulePage() {
    resetRecords();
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
        scope_id: ruleScopeId,
        name: ruleName.trim(),
        status,
        conditions: ruleConditions,

        active_days: ruleActiveDays,
        active_dates: ruleActiveDates,
        active_ranges: ruleActiveRanges,
        targets: ruleTargets
      };
      const saved = editingRuleId
        ? await api.updateInspectionNotificationRule(editingRuleId, {
            ...changedFields(
              rules.find((r) => r.id === editingRuleId) ?? {},
              body
            ),
            scope_id: ruleScopeId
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
        scope_id: rule.scope_id,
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
      await api.deleteInspectionNotificationRule(rule.id, rule.scope_id);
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
        (rule) => api.deleteInspectionNotificationRule(rule.id, rule.scope_id),
        describeError
      );
      if (targets !== ruleDeleteTargets) return;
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
    <section class="notification-summary summary-grid" aria-label="通知统计">
      <article>
        <span>通知通道</span>
        <strong>{channels.length}</strong>
        <small>已配置通道</small>
      </article>
      <article>
        <span>通知规则</span>
        <strong>{ruleTotal}</strong>
        <small>当前范围规则</small>
      </article>
      <article>
        <span>启用通道</span>
        <strong>{activeChannelCount}</strong>
        <small>当前范围启用</small>
      </article>
      <article>
        <span>生效规则</span>
        <strong>{activeRuleCount}</strong>
        <small>当前页生效</small>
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
              class="icon-button"
              type="button"
              disabled={loading}
              on:click={() => loadChannels()}
              aria-label="刷新通知通道"
              data-tooltip="刷新通知通道"
              ><RefreshCw size={15} class={loading ? 'spin' : ''} /></button
            >
            <button
              class="icon-button"
              type="button"
              on:click={() => openChannel()}
              aria-label="新增通道"
              data-tooltip="新增通道"><Plus size={17} /></button
            >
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
              <article class="channel-row">
                <span class="channel-icon"><Bell size={17} /></span>
                <div class="channel-main">
                  <strong>{channel.name}</strong><span
                    >{channel.kind} · {channel.rate_limit_per_minute} / 分钟 · {channel.inherited
                      ? '继承通道'
                      : '当前范围及下级范围'}</span
                  ><small
                    >{channel.inherited ? '继承自 ' : ''}{scopeLabel(
                      channel.scope_id
                    )}</small
                  >
                </div>
                <Switch
                  checked={channel.status === 'active'}
                  disabled={!!busyAction || channel.inherited}
                  ariaLabel={channel.status === 'active'
                    ? `停用通道 ${channel.name}`
                    : `启用通道 ${channel.name}`}
                  tooltip={channel.status === 'active'
                    ? '停用通道'
                    : '启用通道'}
                  on:change={() => void toggleChannel(channel)}
                />
                <div class="inline-actions">
                  {#if !channel.inherited}<button
                      type="button"
                      class="icon-button edit-action"
                      disabled={!!busyAction}
                      aria-label={`编辑通道 ${channel.name}`}
                      data-tooltip="编辑通道"
                      on:click={() => openChannel(channel)}
                      ><Pencil size={15} /></button
                    >{/if}
                  <button
                    class="icon-button"
                    type="button"
                    disabled={busyAction !== '' ||
                      channel.status !== 'active' ||
                      channel.inherited}
                    on:click={() => testChannel(channel)}
                    data-tooltip="测试通道"
                    aria-label={`测试通道 ${channel.name}`}
                    ><Send size={15} /></button
                  >
                  {#if channel.inherited}<button
                      class="icon-button"
                      type="button"
                      disabled={busyAction !== ''}
                      on:click={() => copyChannel(channel)}
                      data-tooltip="复制到当前级别"
                      aria-label={`复制通道 ${channel.name} 到当前级别`}
                      ><Copy size={15} /></button
                    >{/if}
                  {#if !channel.inherited}<button
                      class="icon-button danger-action delete-action"
                      type="button"
                      disabled={busyAction !== ''}
                      on:click={() => deleteChannel(channel)}
                      data-tooltip="删除通道"
                      aria-label={`删除 ${channel.name}`}
                      ><Trash2 size={15} /></button
                    >{/if}
                </div>
              </article>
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
          size="wide"
          busy={busyAction !== ''}
          confirmDisabled={!ruleName.trim() ||
            !ruleScopeId ||
            ruleChannelIds.length === 0}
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
                !ruleScopeId ||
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
              <FormField
                label="所属级别"
                help={editingRuleId
                  ? '已有规则的所属级别不可修改。'
                  : '规则会在所属级别及其下级范围生效。'}
                ><DropdownSelect
                  bind:value={ruleScopeId}
                  options={ownerOptions}
                  disabled={Boolean(editingRuleId)}
                  ariaLabel="规则所属级别"
                  placeholder="选择所属级别"
                /></FormField
              >
            </div>
            <fieldset>
              <legend>
                匹配条件
                <small
                  class="notification-legend-note"
                  aria-label="不添加条件时，规则会匹配当前范围及其子范围内所有成功的定时巡检事件。"
                  data-tooltip="不添加条件时，规则会匹配当前范围及其子范围内所有成功的定时巡检事件。"
                ></small>
              </legend>
              <div class="rule-conditions">
                {#each ruleConditions as condition, index}
                  <div class="rule-condition">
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
              </legend>
              <NotificationScheduleFields
                bind:activeDays={ruleActiveDays}
                bind:activeDates={ruleActiveDates}
                bind:activeRanges={ruleActiveRanges}
              />
            </fieldset>
            <fieldset>
              <legend>通知目标</legend>
              {#each ruleTargets as target, index (index)}
                <NotificationTargetEditor
                  {target}
                  {channels}
                  {scopes}
                  targetScopeId={ruleScopeId}
                  {index}
                  remove={() => removeRuleTarget(index)}
                />
              {:else}<p class="muted">请至少添加一个通知目标。</p>{/each}
              <button
                type="button"
                class="secondary"
                on:click={() => addRuleTarget()}>添加通知目标</button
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
              on:click={() => loadRulePage()}
              aria-label="刷新通知规则"
              data-tooltip="刷新通知规则"
              ><RefreshCw
                size={15}
                class={rulePageLoading ? 'spin' : ''}
              /><span>刷新</span></button
            >
            <button
              class="danger-button"
              type="button"
              disabled={busyAction !== '' || selectedRuleIds.length === 0}
              on:click={requestSelectedRulesDelete}
              aria-label="删除规则"
              data-tooltip="删除规则"
              ><Trash2 size={15} /><span>删除规则</span></button
            >
            <button
              class="primary"
              type="button"
              aria-label="新增规则"
              data-tooltip="新增规则"
              on:click={() => {
                resetRule();
                ruleDialogOpen = true;
              }}><Plus size={16} /><span>新增规则</span></button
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
          </div>{:else}<ExpandableTable
            columns={ruleColumns}
            fillPanel
            rows={rules}
            selectable
            expandable
            singleExpand
            togglePlacement="cell"
            bind:selectedIds={selectedRuleIds}
            canSelectRow={(rule) => !rule.inherited && !busyAction}
            onRowToggle={toggleRuleRecords}
            emptyText={ruleQuery.trim()
              ? '没有匹配的通知规则。'
              : '当前范围还没有通知规则。'}
            emptyRowBorder={false}
          >
            <svelte:fragment
              slot="cell"
              let:row
              let:column
              let:expanded
              let:toggle
            >
              {@const rule = row as InspectionNotificationRule}
              {#if column.key === 'name'}
                <button
                  class="rule-expand-button"
                  type="button"
                  aria-label={`${expanded ? '折叠' : '展开'} ${rule.name}`}
                  aria-expanded={expanded}
                  on:click|stopPropagation={toggle}
                >
                  {#if expanded}<ChevronDown size={14} />{:else}<ChevronRight
                      size={14}
                    />{/if}
                  <strong data-tooltip={rule.name}>{rule.name}</strong>
                </button>
                <small class="rule-scope"
                  >{rule.inherited ? '继承自 ' : ''}{scopeLabel(rule.scope_id)} ·
                  {rule.inherited
                    ? '下级范围生效'
                    : '当前级别及下级范围生效'}</small
                >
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
                {rule.active_ranges?.length
                  ? `${rule.active_ranges.map((range) => `${range.start}–${range.end}`).join('、')}（运行环境时区）`
                  : '全天生效'}
              {:else if column.key === 'channels'}
                {(rule.targets ?? []).length} 个通道
              {:else if column.key === 'status'}
                <Switch
                  checked={rule.status === 'active'}
                  disabled={busyAction !== '' || rule.inherited}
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
                    disabled={busyAction !== '' || rule.inherited}
                    on:click={() => editRule(rule)}
                    data-tooltip="编辑规则"
                    aria-label={`编辑 ${rule.name}`}
                    ><Pencil size={15} /></button
                  >{#if rule.inherited}<button
                      class="icon-button"
                      type="button"
                      disabled={busyAction !== ''}
                      on:click={() => copyRule(rule)}
                      data-tooltip="复制到当前级别"
                      aria-label={`复制规则 ${rule.name} 到当前级别`}
                      ><Copy size={15} /></button
                    >{:else}<button
                      class="icon-button danger-action delete-action"
                      type="button"
                      disabled={busyAction !== ''}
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
        description="配置通道 Provider 和发送参数。"
        confirmLabel={editingChannelId ? '保存' : '创建'}
        confirmForm="notification-channel-form"
        size="wide"
        busy={busyAction !== ''}
        confirmDisabled={!channelName.trim() || !channelKind || !channelScopeId}
        onCancel={() => (channelDialogOpen = false)}
        ><svelte:fragment slot="actions"
          >{#if !editingChannelId}<button
              class="secondary"
              type="button"
              disabled={busyAction !== '' ||
                !channelName.trim() ||
                !channelKind ||
                !channelScopeId}
              on:click={() => void saveChannel('disabled')}>暂存</button
            >{/if}</svelte:fragment
        >
        <form
          id="notification-channel-form"
          class="stack-form"
          on:submit|preventDefault={() => saveChannel()}
        >
          <div class="form-grid">
            <FormField
              label="所属级别"
              help={editingChannelId
                ? '已有通道的所属级别不可修改。'
                : '通道会被所属级别及其下级范围的规则使用。'}
              ><DropdownSelect
                bind:value={channelScopeId}
                options={ownerOptions}
                disabled={Boolean(editingChannelId)}
                ariaLabel="通道所属级别"
                placeholder="选择所属级别"
              /></FormField
            >
            <NotificationChannelFields
              editing={Boolean(editingChannelId)}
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
  .notification-channel-panel .notification-heading-actions {
    flex-wrap: nowrap;
    gap: 2px;
  }
  @container (max-width: 250px) {
    .notification-channel-panel .panel-heading {
      gap: 4px;
      padding-inline: 6px;
    }
  }
  .channel-list {
    display: grid;
    gap: 0.6rem;
    overflow-y: auto;
  }
  .channel-row {
    display: grid;
    gap: 0.7rem;
    overflow-wrap: anywhere;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: start;
    padding: 0.8rem;
    border: 1px solid var(--theme-border);
    border-radius: 0.45rem;
    background: var(--theme-bg-raised);
  }
  .notification-channel-panel .inline-actions {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 2px;
    grid-column: 1 / -1;
    padding-top: 0.35rem;
    border-top: 1px solid var(--theme-border);
  }
  .notification-rule-panel .inline-actions {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 2px;
  }
  :global(.notification-channel-panel .inline-actions .icon-button),
  :global(.notification-rule-panel .inline-actions .icon-button) {
    width: 28px;
    height: 28px;
    color: var(--action-icon-fg, var(--theme-fg-muted));
    font-size: 0;
  }
  :global(.notification-channel-panel .inline-actions .icon-button:hover),
  :global(.notification-rule-panel .inline-actions .icon-button:hover) {
    color: var(--action-icon-fg, var(--theme-icon-fg));
    background: var(--action-icon-bg, var(--theme-bg-hover));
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
  .rule-scope {
    display: block;
    margin: 3px 0 0 20px;
    color: var(--theme-fg-muted);
    font-size: 10px;
    white-space: nowrap;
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
    gap: 8px;
    flex-wrap: wrap;
  }
  .notification-heading-actions .icon-button:is(:hover, :active) {
    background: var(--action-icon-bg, var(--theme-bg-accent-soft));
  }
  .notification-heading-actions button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    white-space: nowrap;
  }
  .notification-error {
    display: flex;
    align-items: center;
    gap: 0.45rem;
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
  .rule-conditions {
    display: grid;
    gap: 0.45rem;
  }
  .rule-expand-button {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    max-width: 240px;
    padding: 0;
    color: var(--theme-fg);
    font: inherit;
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
    padding: 8px 16px 8px 36px;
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
    gap: 0.25rem;
  }
  .channel-main span {
    color: var(--theme-fg-muted);
    font-size: 0.78rem;
  }
  @media (max-width: 900px) {
    .rule-condition {
      grid-template-columns: 1fr 1fr;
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
    .notification-heading-copy h2 small {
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
