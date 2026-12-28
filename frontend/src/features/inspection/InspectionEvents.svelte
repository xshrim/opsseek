<script lang="ts">
  import { renderDiagnosisMarkdown } from '../diagnosis/diagnosisMarkdown';
  let expanded = '';
  import { api, type InspectionEvent, type ListResult } from '../../lib/api';
  import { onDestroy } from 'svelte';
  import CountFilter from '../../components/CountFilter.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import { freeSearchQuery } from '../../components/searchInput';
  import LoadMore from '../../components/LoadMore.svelte';
  import EmptyState from '../../components/EmptyState.svelte';
  export let scopeId: string;
  export let onError: (message: string) => void;
  export let levelLabel: (level: string) => string;
  export let describeError: (error: unknown, fallback: string) => string;
  export function refresh() {
    if (!eventLoading) return loadEventPage(false, true);
  }
  let events: InspectionEvent[] = [];
  let eventCursor: string | undefined;
  let eventHasMore = false;
  let eventLoading = false;
  let eventError = '';
  let eventPageGeneration = 0;
  const levels = ['critical', 'warning', 'notice', 'normal'];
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
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => {
    clearTimeout(timer);
    eventPageGeneration++;
  });
  $: if (scopeId) void loadEventPage();
  function changeLevels(values: string[]) {
    selectedLevels = values;
    void loadEventPage();
  }
  function scheduleSearch(values: Record<string, string>) {
    fields = values;
    clearTimeout(timer);
    eventPageGeneration++;
    eventLoading = true;
    eventHasMore = false;
    eventCursor = undefined;
    eventError = '';
    timer = setTimeout(() => void loadEventPage(), 240);
  }
  async function loadEventPage(append = false, background = false) {
    if (append && eventLoading) return;
    const generation = ++eventPageGeneration;
    clearTimeout(timer);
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
        scopeId,
        {
          q: freeSearchQuery(query, searchOptions),
          content: fields.content,
          task: fields.task,
          levels: selectedLevels,
          cursor
        }
      );
      if (generation !== eventPageGeneration) return;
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
</script>

<section class="panel inspection-events">
  <div class="panel-heading inspection-event-heading">
    <div class="inspection-heading-copy">
      <h2>巡检事件 <small>EVENTS</small></h2>
      <p>已加载 {events.length} 条<span>巡检事件</span></p>
    </div>
    <SearchInput
      bind:value={query}
      width="100%"
      height="35px"
      placeholder="搜索事件"
      ariaLabel="搜索巡检事件"
      fieldSearchable
      fieldOptions={searchOptions}
      fieldValues={fields}
      on:fields={(event) => scheduleSearch(event.detail)}
    />
    <CountFilter
      ariaLabel="事件级别"
      options={levels}
      labels={levelLabels}
      selected={selectedLevels}
      onChange={changeLevels}
    />
  </div>
  <div class="table-list event-list">
    {#if events.length}
      {#each events as event (event.id)}
        <article class="list-row event-row">
          <button
            class="event-summary"
            aria-expanded={expanded === event.id}
            on:click={() => (expanded = expanded === event.id ? '' : event.id)}
          >
            <strong>{event.task}</strong>
            <span class="event-level {event.level}"
              >{levelLabel(event.level)}</span
            >
            <small
              >{new Date(event.ctime).toLocaleString()} · {event.trigger ===
              'manual'
                ? '手动'
                : '定时'}{event.unchecked.length
                ? ' · ' + event.unchecked.length + ' 项未核实'
                : ''}</small
            >
          </button>
          {#if expanded === event.id}
            <div class="diagnosis-markdown">
              {@html renderDiagnosisMarkdown(event.content)}
            </div>
            {#if event.unchecked.length}<strong>未核实项</strong>
              <ul>
                {#each event.unchecked as item}<li>{item}</li>{/each}
              </ul>{/if}
            <p>
              {{ platform: '平台', team: '团队', project: '项目' }[event.scope]} ·
              {event.sname} · {event.actor || event.uid}{event.actor &&
              event.uid
                ? ` (${event.uid})`
                : ''} · {event.duration} ms · {event.status === 'succeeded'
                ? '成功'
                : event.status} · {event.notify ? '已请求通知' : '未请求通知'} · {event.reason}
            </p>
          {/if}
        </article>{/each}
    {:else if eventLoading}
      <p class="event-list-state" role="status">正在加载巡检事件…</p>
    {:else if eventError}
      <p class="event-list-state event-list-error" role="alert">
        {eventError}
      </p>
    {:else}
      <EmptyState className="empty-state">
        {query.trim() || selectedLevels.length
          ? '没有匹配的巡检事件。'
          : '当前范围暂无巡检事件。'}
      </EmptyState>
    {/if}
    {#if eventHasMore || eventError}<div class="event-list-footer">
        {#if eventError && events.length}<span role="alert">{eventError}</span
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

<style>
  .inspection-events {
    container-type: inline-size;
  }
  .inspection-event-heading {
    display: grid;
    grid-template-columns: max-content minmax(88px, 1fr) minmax(0, max-content);
    gap: clamp(5px, 3cqi - 7px, 8px);
    --count-filter-padding: clamp(3px, 3cqi - 9px, 6px);
    align-items: center;
    height: 60px;
    min-height: 60px;
    padding: 10px clamp(8px, 7cqi - 20px, 15px);
    border-bottom: 1px solid var(--theme-divider);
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
  @container (max-width: 390px) {
    .inspection-heading-copy small,
    .inspection-heading-copy p span {
      display: none;
    }
  }
  @container (max-width: 340px) {
    .inspection-event-heading :global(.search-input) {
      padding-inline: 4px;
      gap: 2px;
    }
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
  .event-level {
    flex: 0 0 auto;
    color: var(--theme-warning);
    font-size: 0.78rem;
    font-weight: 700;
  }
  .event-level.normal {
    color: var(--theme-fg-muted);
  }

  .event-level.critical {
    color: var(--theme-danger);
  }
  .event-list .event-row {
    display: block;
    overflow-wrap: anywhere;
  }
  .event-summary {
    display: grid;
    width: 100%;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 4px 12px;
    text-align: left;
    background: none;
    color: inherit;
    border: none;
    cursor: pointer;
    padding: 0;
  }
  .event-summary:hover strong,
  .event-summary[aria-expanded='true'] strong {
    color: var(--theme-accent);
  }
  .event-summary small {
    grid-column: 1/-1;
    color: var(--theme-fg-muted);
  }
  .event-row .diagnosis-markdown {
    overflow: auto;
    margin: 10px 0;
  }
  .event-row p {
    margin: 0.3rem 0 0;
    color: var(--theme-fg-muted);
    font-size: 0.82rem;
  }
</style>
