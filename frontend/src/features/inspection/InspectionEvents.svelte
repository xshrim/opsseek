<script lang="ts">
  import { onDestroy } from 'svelte';
  import { ArrowUpRight, RefreshCw, X } from 'lucide-svelte';
  import { renderDiagnosisMarkdown } from '../diagnosis/diagnosisMarkdown';
  import {
    api,
    ApiError,
    type InspectionEvent,
    type EventNotifications
  } from '../../lib/api';
  import ClearFilters from '../../components/ClearFilters.svelte';
  import CountFilter from '../../components/CountFilter.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import { freeSearchQuery } from '../../components/searchInput';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import TimeRangePicker from '../../components/TimeRangePicker.svelte';
  import {
    localTimestamp,
    timeRangeParams,
    type TimeRange
  } from '../../components/timeRange';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import type { ReadonlyTableColumn } from '../../components/ReadonlyTable.svelte';
  import { fieldLabels, eventKeys } from './inspectionEvent';
  export let deliveryScopes: string[] = [];
  export let scopeId: string;
  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void;
  export let levelLabel: (level: string) => string;
  export let describeError: (error: unknown, fallback: string) => string;
  export let onTask: (id: string, name: string) => void = () => {};
  export let pending = false;
  export let active = true;
  const columns: ReadonlyTableColumn[] = [
    { key: 'ctime', label: '完成时间 ↓', width: '164px' },
    { key: 'task', label: '任务名称' },
    { key: 'scope', label: '所属范围', width: '14%' },
    { key: 'trigger', label: '触发方式', width: '76px' },
    { key: 'actor', label: '执行人', width: '10%' },
    { key: 'level', label: '事件级别', width: '80px' },
    { key: 'duration', label: '执行耗时', width: '90px', align: 'right' },
    { key: 'unchecked', label: '未核实项', width: '80px', align: 'right' },
    { key: 'notification_status', label: '通知状态', width: '90px' },
    { key: 'actions', label: '操作', width: '100px', align: 'center' }
  ];
  const scopeLabels = { platform: '平台', team: '团队', project: '项目' };
  const levels = ['critical', 'warning', 'notice', 'info'];
  const notificationLabels: Record<
    InspectionEvent['notification_status'],
    string
  > = {
    unmatched: '未匹配',
    skipped: '不投递',
    pending: '待发送',
    sending: '发送中',
    sent: '已发送',
    partial_failed: '部分失败',
    failed: '已失败'
  };
  function deliveryLabel(status: string, attempts: number) {
    switch (status) {
      case 'queued':
        return attempts ? '等待重试' : '待发送';
      case 'leased':
        return '发送中';
      case 'succeeded':
        return '已发送';
      case 'skipped':
        return '已跳过';
      case 'failed':
        return '已失败';
      default:
        return '未知';
    }
  }
  function formatTime(value?: string) {
    return value ? localTimestamp(new Date(value)).replace('T', ' ') : '—';
  }
  $: levelLabels = Object.fromEntries(
    levels.map((level) => [level, levelLabel(level)])
  );
  const searchOptions = [
    { key: 'content', label: '结果内容', placeholder: '输入结果内容' },
    { key: 'task', label: '任务名称', placeholder: '输入任务名称' }
  ];
  let selectedLevels: string[] = [];
  let query = '';
  let fields: Record<string, string> = {};

  let events: InspectionEvent[] = [];
  let linked: { id: string; name: string; eventId?: string } | undefined;
  let range: TimeRange = null;
  let bounds: { from?: string; to?: string } = {};
  let timer: ReturnType<typeof setTimeout> | undefined;
  let generation = 0;
  let loading = false;
  let error = '';
  let cursors: (string | undefined)[] = [undefined];
  let next: string | undefined;
  let page = 1;
  let tableKey = 0;
  let detailTabs: Record<string, 'report' | 'notifications' | 'fields'> = {};
  let records: EventNotifications | undefined;
  let notificationRequest: AbortController | undefined;
  let redispatching = false;
  async function redispatch(item: InspectionEvent) {
    if (redispatching || !records?.can_redispatch) return;
    const current = generation;
    redispatching = true;
    try {
      await api.redispatchNotification(item.id, item.sid);
      if (current !== generation) return;
      onNotice('通知已重新加入分发队列。');
      if (detailTabs[item.id] === 'notifications')
        selectDetailTab(item, 'notifications');
    } catch (error) {
      if (current !== generation) return;
      onError(describeError(error, '重新分发失败，请刷新通知记录后重试。'));
      if (detailTabs[item.id] === 'notifications')
        selectDetailTab(item, 'notifications');
    } finally {
      redispatching = false;
    }
  }
  let notificationLoading = false;
  let notificationError = '';
  let notificationPage = 1;
  $: hasFilters = Boolean(linked || query || selectedLevels.length || range);
  $: if (scopeId && $pageSizePreference) restart();
  onDestroy(() => {
    clearTimeout(timer);
    generation++;
    notificationRequest?.abort();
  });
  export function revisit() {
    if (!loading && (pending || error)) restart();
  }
  function restart(debounce = false) {
    notificationRequest?.abort();
    clearTimeout(timer);
    generation++;
    loading = true;
    events = [];
    error = '';
    page = 1;
    next = undefined;
    cursors = [undefined];
    const params = timeRangeParams(range);
    // Keep the same window when paging back through a relative time range.
    if (params.recentSeconds) {
      const now = Math.floor(Date.now() / 1000) * 1000;
      bounds = {
        from: new Date(now - (params.recentSeconds - 1) * 1000).toISOString(),
        to: new Date(now).toISOString()
      };
    } else bounds = { from: params.from, to: params.to };
    if (debounce) timer = setTimeout(() => void loadPage(1), 240);
    else void loadPage(1);
  }
  export function show(filter?: typeof linked, time: TimeRange = null) {
    linked = filter;
    range = time;
    query = '';
    fields = {};
    selectedLevels = [];
    restart();
  }
  export function refreshNotifications() {
    if (
      !active ||
      loading ||
      notificationRequest ||
      !records ||
      !['pending', 'sending'].includes(records.notification_status)
    )
      return;
    const item = events.find((row) => detailTabs[row.id] === 'notifications');
    if (item && deliveryScopes.includes(item.sid))
      void readNotifications(item, notificationPage);
  }
  function selectDetailTab(
    item: InspectionEvent,
    tab: 'report' | 'notifications' | 'fields',
    targetPage = 1
  ) {
    detailTabs = { [item.id]: tab };
    notificationRequest?.abort();
    records = undefined;
    notificationError = '';
    if (tab === 'notifications') void readNotifications(item, targetPage);
  }
  async function readNotifications(item: InspectionEvent, targetPage: number) {
    notificationRequest = new AbortController();
    const { signal } = notificationRequest;
    notificationLoading = !records;
    try {
      const result = await api.inspectionEventNotifications(
        item.id,
        item.sid,
        targetPage,
        $pageSizePreference,
        signal
      );
      if (signal.aborted) return;
      notificationPage = targetPage;
      records = result;
      events = events.map((current) =>
        current.id === item.id
          ? { ...current, notification_status: result.notification_status }
          : current
      );
    } catch (cause) {
      if (!signal.aborted) {
        records = undefined;
        notificationError =
          cause instanceof ApiError && cause.status === 403
            ? '查看此记录需要对应范围的巡检管理和投递记录查看权限。'
            : describeError(cause, '通知记录加载失败');
      }
    } finally {
      if (!signal.aborted) {
        notificationLoading = false;
        notificationRequest = undefined;
      }
    }
  }
  async function loadPage(target: number) {
    const request = ++generation;
    loading = true;
    error = '';
    const cursor = target > page ? next : cursors[target - 1];
    const hadPending = pending;
    try {
      const result = await api.inspectionEvents(scopeId, {
        q: freeSearchQuery(query, searchOptions),
        task: fields.task,
        content: fields.content,
        taskId: linked?.id,
        eventId: linked?.eventId,
        levels: selectedLevels,
        ...bounds,
        cursor,
        limit: $pageSizePreference
      });
      if (request !== generation) return;
      events = result.items;
      notificationRequest?.abort();
      detailTabs = {};
      records = undefined;
      page = target;
      cursors[page - 1] = cursor;
      next = result.has_more ? (result.next ?? undefined) : undefined;
      tableKey++;
      if (target === 1 && hadPending) pending = false;
    } catch (cause) {
      if (request !== generation) return;
      error = describeError(cause, '巡检事件加载失败');
      onError(error);
    } finally {
      if (request === generation) loading = false;
    }
  }
</script>

<div
  class="inspection-view inspection-events"
  id="inspection-events"
  role="tabpanel"
  aria-labelledby="inspection-events-tab"
  hidden={!active}
>
  <div class="inspection-tools inspection-event-heading">
    <ClearFilters active={hasFilters} onClear={() => show()} />
    <SearchInput
      bind:value={query}
      width="100%"
      height="35px"
      placeholder="搜索任务或结果内容"
      ariaLabel="搜索巡检事件"
      fieldSearchable
      fieldOptions={searchOptions}
      fieldValues={fields}
      on:fields={(event) => {
        fields = event.detail;
        restart(true);
      }}
    >
      <svelte:fragment slot="prefix">
        {#if linked}
          <button
            type="button"
            class="linked-event"
            aria-label="取消关联筛选"
            data-tooltip={linked.name}
            on:click|preventDefault={() => {
              linked = undefined;
              restart();
            }}
          >
            <span>{linked.eventId ? '报告' : '任务'} · {linked.name}</span><X
              size={12}
            />
          </button>
        {/if}
      </svelte:fragment>
    </SearchInput>
    <div class="searchable-heading-actions">
      <button
        class="secondary"
        type="button"
        disabled={loading}
        on:click={() => restart()}
        data-tooltip="刷新巡检事件"
        aria-label="刷新巡检事件"
        ><RefreshCw size={15} class={loading ? 'spin' : ''} /><span>刷新</span
        ></button
      >
    </div>
    <CountFilter
      ariaLabel="事件级别"
      options={levels}
      labels={levelLabels}
      selected={selectedLevels}
      onChange={(values) => {
        selectedLevels = values;
        restart();
      }}
    />
    <TimeRangePicker
      value={range}
      ariaLabel="选择事件完成时间范围"
      on:change={(event) => {
        range = event.detail;
        restart();
      }}
    />
  </div>
  {#key tableKey}
    <ExpandableTable
      {columns}
      rows={events}
      rowLabel={(row) => row.task + ' 的事件'}
      initialExpandedId={linked?.eventId}
      expandable
      singleExpand
      onRowToggle={() => {
        detailTabs = {};
        records = undefined;
        notificationRequest?.abort();
      }}
      fillPanel
      emptyRowBorder={false}
      emptyText={loading
        ? '正在加载巡检事件…'
        : error ||
          (hasFilters ? '没有匹配的巡检事件。' : '当前范围暂无巡检事件。')}
    >
      <svelte:fragment slot="cell" let:row={item} let:column>
        {#if column.key === 'ctime'}{localTimestamp(
            new Date(item.ctime)
          ).replace('T', ' ')}
        {:else if column.key === 'task'}<strong>{item.task}</strong>
        {:else if column.key === 'scope'}{scopeLabels[item.scope]} · {item.sname ||
            item.sid}
        {:else if column.key === 'trigger'}{item.trigger === 'manual'
            ? '手动'
            : '定时'}
        {:else if column.key === 'actor'}{item.actor || item.uid || '未知'}
        {:else if column.key === 'level'}<span
            class="inspection-severity {item.level}"
            >{levelLabel(item.level)}</span
          >
        {:else if column.key === 'duration'}{item.duration >= 1000
            ? (item.duration / 1000).toFixed(1) + ' s'
            : item.duration + ' ms'}
        {:else if column.key === 'unchecked'}{item.unchecked.length}
        {:else if column.key === 'notification_status'}<span
            class="delivery-state {item.notification_status}"
            >{notificationLabels[item.notification_status] ?? '—'}</span
          >
        {:else if column.key === 'actions'}
          {#if item.tid}<button
              class="icon-button list-action locate-task"
              aria-label={`查看任务 ${item.task}`}
              data-tooltip="查看任务"
              on:click={() => onTask(item.tid, item.task)}
              ><ArrowUpRight size={15} /></button
            >{:else}任务已删除{/if}
        {/if}
      </svelte:fragment>
      <svelte:fragment slot="details" let:row={item}>
        {@const activeTab =
          detailTabs[item.id] === 'notifications' &&
          !deliveryScopes.includes(item.sid)
            ? 'report'
            : (detailTabs[item.id] ?? 'report')}
        <div class="event-report">
          <div class="event-detail-tabs" role="tablist" aria-label="事件详情">
            <button
              class:active={activeTab === 'report'}
              type="button"
              role="tab"
              aria-selected={activeTab === 'report'}
              on:click={() => selectDetailTab(item, 'report')}>巡检报告</button
            >
            {#if deliveryScopes.includes(item.sid)}<button
                class:active={activeTab === 'notifications'}
                type="button"
                role="tab"
                aria-selected={activeTab === 'notifications'}
                on:click={() => selectDetailTab(item, 'notifications')}
                >通知记录{#if activeTab === 'notifications' && records?.total}
                  <small>{records.total}</small>{/if}</button
              >
            {/if}
            <button
              class:active={activeTab === 'fields'}
              type="button"
              role="tab"
              aria-selected={activeTab === 'fields'}
              on:click={() => selectDetailTab(item, 'fields')}>事件字段</button
            >
          </div>
          {#if activeTab === 'report'}
            <strong>巡检报告</strong>
            <p>
              {scopeLabels[item.scope]} · {item.sname || item.sid} · 执行人 {item.actor ||
                item.uid ||
                '未知'}{item.actor && item.uid ? ' (' + item.uid + ')' : ''} · {item.duration}
              ms
            </p>
            <div class="diagnosis-markdown">
              {@html renderDiagnosisMarkdown(item.content)}
            </div>
            {#each [['分级依据', item.reason], ['证据摘要', item.evidence], ['知识摘要', item.knowledge]] as [title, value]}
              {#if value}<details>
                  <summary>{title}</summary>{value}
                </details>{/if}
            {/each}
            {#if item.unchecked.length}<strong>未核实项</strong>
              <ul>
                {#each item.unchecked as entry}<li>{entry}</li>{/each}
              </ul>{/if}
          {:else if activeTab === 'notifications'}
            {#if notificationLoading}<p>正在加载通知记录…</p>
            {:else if notificationError}<p role="alert">{notificationError}</p>
            {:else if records?.items.length}
              <div class="notification-scroll">
                <table class="event-notifications">
                  <thead
                    ><tr
                      ><th>入队时间</th><th>通知规则</th><th>通道</th><th
                        >接收人</th
                      ><th>发送时间</th><th>投递结果</th></tr
                    ></thead
                  >
                  <tbody>
                    {#each records.items as record (record.id)}
                      <tr>
                        <td>{formatTime(record.created_at)}</td>
                        <td>{record.rule_name || '—'}</td>
                        <td
                          >{record.channel_name || '—'}<small
                            >{record.channel_kind}</small
                          ></td
                        >
                        <td
                          >{record.attempts.at(-1)?.targets?.join('、') ||
                            '—'}</td
                        >
                        <td>{formatTime(record.attempts.at(-1)?.started_at)}</td
                        >
                        <td
                          >{deliveryLabel(
                            record.status,
                            record.attempts.length
                          )}
                          {#if record.error_message && !record.attempts.length}<small
                              >{record.error_message}</small
                            >{/if}
                          {#if record.attempts.length > 1}<small
                              >尝试 {record.attempts.length} 次</small
                            >{/if}
                        </td>
                      </tr>
                      {#if record.attempts.length}
                        <tr
                          ><td colspan="6">
                            <details>
                              <summary>投递详情</summary>
                              {#each record.attempts as attempt}
                                <p>
                                  第 {attempt.number} 次 · {attempt.channel_name ||
                                    record.channel_name} · {attempt.targets?.join(
                                    '、'
                                  ) || '—'} · {attempt.started_at
                                    ? formatTime(attempt.started_at)
                                    : '未开始发送'} → {formatTime(
                                    attempt.completed_at
                                  )} · {attempt.error ||
                                    (attempt.completed_at
                                      ? '已发送'
                                      : record.status === 'leased' &&
                                          attempt === record.attempts.at(-1)
                                        ? '发送中'
                                        : '未取得回执')}
                                </p>
                              {/each}
                            </details>
                          </td></tr
                        >
                      {/if}
                    {/each}
                  </tbody>
                </table>
              </div>
              {#if records.total > $pageSizePreference}
                <Pagination
                  page={notificationPage}
                  total={records.total}
                  onPageChange={(target) =>
                    selectDetailTab(item, 'notifications', target)}
                />
              {/if}
            {:else if records?.notification_status === 'pending'}<p>
                正在分发通知…
              </p>
            {:else}<p>{records?.skip_reason || '暂无通知记录。'}</p>
              {#if records?.can_redispatch}
                <button
                  type="button"
                  class="secondary"
                  disabled={redispatching}
                  on:click={() => redispatch(item)}
                  ><RefreshCw size={14} />{redispatching
                    ? '正在入队…'
                    : '重新分发'}</button
                >
              {/if}{/if}
          {:else}
            <table class="event-fields">
              <thead
                ><tr><th>字段中文名</th><th>字段名</th><th>字段值</th></tr
                ></thead
              ><tbody
                >{#each eventKeys as key}<tr
                    ><td>{fieldLabels[key]}</td><td><code>{key}</code></td><td
                      class="event-field-value"
                      >{#if key === 'labels'}{Object.entries(item.labels)
                          .map(([k, v]) => `${k}=${v}`)
                          .join(' · ') ||
                          '无'}{:else if key === 'unchecked'}{item.unchecked.join(
                          '、'
                        ) || '无'}{:else if key === 'ctime'}{localTimestamp(
                          new Date(item.ctime)
                        ).replace('T', ' ')}{:else}{String(
                          item[key] ?? '—'
                        )}{/if}</td
                    ></tr
                  >{/each}</tbody
              >
            </table>
          {/if}
        </div>
      </svelte:fragment>
    </ExpandableTable>
  {/key}
  <Pagination
    {page}
    hasMore={!!next}
    busy={loading}
    onPageChange={(target) => {
      if (!loading) void loadPage(target);
    }}
  />
</div>

<style>
  .inspection-event-heading :global(.date-range-control) {
    flex: 1 1 140px;
    max-width: 265px;
    min-width: 140px;
  }
  .linked-event {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    max-width: min(120px, 12cqi);
    min-width: 28px;
    padding: 2px 4px;
    background: var(--theme-bg-subtle);
    color: var(--theme-fg-muted);
    border: 0;
    border-radius: 4px;
    font-size: 11px;
    cursor: pointer;
  }
  .linked-event span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .inspection-severity {
    font-weight: 700;
    color: var(--severity-color);
  }
  .inspection-severity.info {
    --severity-color: var(--theme-success);
  }
  .inspection-severity.notice {
    --severity-color: var(--theme-info);
  }
  .inspection-severity.warning {
    --severity-color: var(--theme-warning);
  }
  .inspection-severity.critical {
    --severity-color: var(--theme-danger);
  }
  .delivery-state {
    white-space: nowrap;
    color: var(--state-color, var(--theme-fg-muted));
    font-weight: 600;
  }
  .delivery-state.pending,
  .delivery-state.sending {
    --state-color: var(--theme-info);
  }
  .delivery-state.sent {
    --state-color: var(--theme-success);
  }
  .delivery-state.partial_failed {
    --state-color: var(--theme-warning);
  }
  .delivery-state.failed {
    --state-color: var(--theme-danger);
  }
  .notification-scroll {
    overflow-x: auto;
  }
  .event-notifications {
    min-width: 740px;
  }
  .event-notifications small {
    display: block;
    color: var(--theme-fg-muted);
    margin-top: 4px;
  }
  .event-report {
    width: min(100%, 100cqi - 12px);
    position: sticky;
    left: 0;
    padding: 16px 20px;
    overflow-wrap: anywhere;
    font-size: 13px;
  }
  .event-report p {
    color: var(--theme-fg-muted);
    margin: 6px 0;
    font-size: 12px;
  }
  .event-detail-tabs {
    display: flex;
    gap: 4px;
    margin-bottom: 14px;
    border-bottom: 1px solid var(--theme-divider);
  }
  .event-detail-tabs button {
    border: 0;
    border-bottom: 2px solid transparent;
    padding: 6px 10px;
    background: transparent;
    color: var(--theme-fg-muted);
    cursor: pointer;
    font-size: 12px;
  }
  .event-detail-tabs button.active {
    color: var(--theme-action);
    border-bottom-color: var(--theme-action);
    font-weight: 650;
  }
  .event-detail-tabs small {
    opacity: 0.75;
  }
  .event-notifications,
  .event-fields {
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
  }
  .event-notifications th,
  .event-notifications td,
  .event-fields th,
  .event-fields td {
    padding: 7px 8px;
    text-align: left;
    border-bottom: 1px solid var(--theme-divider);
    vertical-align: top;
  }
  .event-notifications th,
  .event-fields th {
    color: var(--theme-fg-muted);
    font-weight: 650;
  }
  .event-field-value {
    overflow-wrap: anywhere;
    white-space: pre-wrap;
  }
  .event-report .diagnosis-markdown {
    margin: 14px 0;
    overflow: auto;
  }
  @container (max-width:600px) {
    .inspection-event-heading :global(.date-range-control) {
      flex: 1 1 145px;
    }
  }
</style>
