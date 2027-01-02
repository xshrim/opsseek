<script lang="ts" generics="Row extends object">
  import { ChevronDown, ChevronRight } from 'lucide-svelte';
  import SearchInput from './SearchInput.svelte';
  import type { ReadonlyTableColumn } from './ReadonlyTable.svelte';

  export let columns: ReadonlyTableColumn[] = [];
  export let rows: Row[] = [];
  export let rowKey: (row: Row) => string = (row) =>
    String((row as { id?: unknown }).id);
  export let expandable = false;
  export let canExpandRow: (row: Row) => boolean = () => true;
  export let singleExpand = false;
  export let selectable = false;
  export let selectedIds: string[] = [];
  export let canSelectRow: (row: Row) => boolean = () => true;
  export let onSelectionChange: (ids: string[]) => void = () => {};
  export let onRowToggle: (row: Row, expanded: boolean) => void = () => {};
  export let onRowClick: (row: Row) => void = () => {};
  export let filterable = false;
  export let filterValue = '';
  export let filterPlaceholder = '筛选';
  export let filterLabel = '';
  export let filterFn: (row: Row, query: string) => boolean = (row, query) =>
    JSON.stringify(row).toLowerCase().includes(query.toLowerCase());
  export let onFilterChange: (value: string) => void = () => {};
  export let rowClass: (row: Row) => string = () => '';
  export let className = '';
  export let fillPanel = false;
  export let togglePlacement: 'column' | 'cell' = 'column';
  export let emptyText = '';
  export let emptyRowBorder = true;

  export let initialExpandedId = '';
  export let rowLabel: (row: Row) => string = (row) =>
    String((row as { name?: unknown }).name ?? rowKey(row));
  let expandedIds = new Set<string>(
    initialExpandedId ? [initialExpandedId] : []
  );
  let selectAllInput: HTMLInputElement;

  $: filteredRows =
    filterable && filterValue.trim()
      ? rows.filter((row) => filterFn(row, filterValue.trim()))
      : rows;
  $: selectableRows = selectable ? filteredRows.filter(canSelectRow) : [];
  $: allSelected =
    selectableRows.length > 0 &&
    selectableRows.every((row) => selectedIds.includes(rowKey(row)));
  $: someSelected = selectableRows.some((row) =>
    selectedIds.includes(rowKey(row))
  );
  $: if (selectAllInput)
    selectAllInput.indeterminate = someSelected && !allSelected;

  function toggleExpanded(row: Row) {
    if (!canExpandRow(row)) return;
    const id = rowKey(row);
    const next = new Set(expandedIds);
    const expanded = !next.has(id);
    if (expanded) {
      if (singleExpand) next.clear();
      next.add(id);
    } else next.delete(id);
    expandedIds = next;
    onRowToggle(row, expanded);
  }

  function setRowSelected(row: Row, checked: boolean) {
    const id = rowKey(row);
    const next = checked
      ? [...new Set([...selectedIds, id])]
      : selectedIds.filter((selectedId) => selectedId !== id);
    selectedIds = next;
    onSelectionChange(next);
  }

  function setAllSelected(checked: boolean) {
    const visibleIDs = new Set(selectableRows.map(rowKey));
    const ids = checked
      ? [...new Set([...selectedIds, ...visibleIDs])]
      : selectedIds.filter((id) => !visibleIDs.has(id));
    selectedIds = ids;
    onSelectionChange(ids);
  }
</script>

<div
  class={`expandable-table-container ${className}`}
  class:fill-panel={fillPanel}
>
  {#if filterable}
    <div class="expandable-table-filter">
      {#if filterLabel}<span>{filterLabel}</span>{/if}
      <SearchInput
        literal
        width="min(260px, 100%)"
        height="30px"
        ariaLabel={filterLabel}
        bind:value={filterValue}
        placeholder={filterPlaceholder}
        on:value={(event) => onFilterChange(event.detail)}
      />
    </div>
  {/if}
  <div class="expandable-table-scroll" class:compact-scrollbar={fillPanel}>
    <table class="expandable-table">
      <colgroup>
        {#if expandable && togglePlacement === 'column'}<col
            class="expandable-table-toggle-column"
          />{/if}
        {#if selectable}<col class="expandable-table-select-column" />{/if}
        {#each columns as column (column.key)}
          <col style:width={column.width} />
        {/each}
      </colgroup>
      <thead>
        <tr>
          {#if expandable && togglePlacement === 'column'}<th
              class="expandable-table-toggle-cell"
              aria-label="展开"
            ></th>{/if}
          {#if selectable}
            <th class="expandable-table-select-cell">
              <input
                bind:this={selectAllInput}
                type="checkbox"
                aria-label="选择当前页可管理行"
                checked={allSelected}
                disabled={selectableRows.length === 0}
                on:change={(event) =>
                  setAllSelected(event.currentTarget.checked)}
              />
            </th>
          {/if}
          {#each columns as column (column.key)}
            <th
              class={column.className ?? ''}
              scope="col"
              style:text-align={column.align}>{column.label}</th
            >
          {/each}
        </tr>
      </thead>
      <tbody>
        {#each filteredRows as row (rowKey(row))}
          {@const id = rowKey(row)}
          {@const canExpand = expandable && canExpandRow(row)}
          {@const expanded = canExpand && expandedIds.has(id)}
          <tr
            class:selected={selectedIds.includes(id)}
            class={rowClass(row)}
            on:click={(event) => {
              const target = event.target as HTMLElement;
              onRowClick(row);
              if (
                canExpand &&
                !target.closest('button, input, a, select, textarea')
              )
                toggleExpanded(row);
            }}
          >
            {#if expandable && togglePlacement === 'column'}
              <td class="expandable-table-toggle-cell">
                {#if canExpand}<button
                    type="button"
                    class="expandable-table-toggle"
                    aria-label={`${expanded ? '折叠' : '展开'} ${rowLabel(row)}`}
                    aria-expanded={expanded}
                    on:click|stopPropagation={() => toggleExpanded(row)}
                  >
                    {#if expanded}<ChevronDown
                        size={15}
                        aria-hidden="true"
                      />{:else}<ChevronRight
                        size={15}
                        aria-hidden="true"
                      />{/if}
                  </button>{/if}
              </td>
            {/if}
            {#if selectable}
              <td class="expandable-table-select-cell">
                <input
                  type="checkbox"
                  aria-label={`选择 ${(row as { name?: unknown; display_name?: unknown }).name ?? (row as { display_name?: unknown }).display_name ?? id}`}
                  checked={selectedIds.includes(id)}
                  disabled={!canSelectRow(row)}
                  on:change={(event) =>
                    setRowSelected(row, event.currentTarget.checked)}
                />
              </td>
            {/if}
            {#each columns as column (column.key)}
              <td
                class="expandable-table-cell {column.className ?? ''}"
                style:text-align={column.align}
              >
                <slot
                  name="cell"
                  {row}
                  {column}
                  {expanded}
                  toggle={() => toggleExpanded(row)}
                >
                  {String((row as Record<string, unknown>)[column.key] ?? '')}
                </slot>
              </td>
            {/each}
          </tr>
          {#if expandable && expanded}
            <tr class="expandable-table-details-row">
              <td
                colspan={columns.length +
                  Number(selectable) +
                  Number(expandable && togglePlacement === 'column')}
              >
                <slot name="details" {row} toggle={() => toggleExpanded(row)} />
              </td>
            </tr>
          {/if}
        {:else}
          {#if emptyText}<tr
              ><td
                class="expandable-table-empty"
                class:no-border={!emptyRowBorder}
                colspan={Math.max(
                  columns.length +
                    Number(selectable) +
                    Number(expandable && togglePlacement === 'column'),
                  1
                )}>{emptyText}</td
              ></tr
            >{/if}
        {/each}
      </tbody>
    </table>
  </div>
</div>

<style>
  .expandable-table-scroll {
    min-width: 0;
    overflow-x: auto;
  }

  .expandable-table-container {
    min-width: 0;
  }

  .expandable-table-container.fill-panel {
    display: flex;
    flex-direction: column;
    flex: 1 1 0;
    min-height: 0;
  }

  .expandable-table-scroll.compact-scrollbar {
    overflow-y: auto;
  }

  .expandable-table-filter {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 8px;
    color: var(--theme-fg-muted);
    font-size: 11px;
  }

  .expandable-table {
    width: 100%;
    border-collapse: separate;
    border-spacing: 0;
    color: var(--theme-fg);
    font-size: 11px;
  }

  .expandable-table th,
  .expandable-table td {
    padding: 8px 12px;
    text-align: left;
    vertical-align: middle;
  }

  .expandable-table thead th {
    height: 36px;
    color: var(--theme-fg-muted);
    background: var(--theme-bg-subtle);
    border-top: 1px solid var(--theme-divider);
    border-bottom: 1px solid var(--theme-divider);
    font-size: 11px;
    font-weight: 650;
    white-space: nowrap;
  }

  .expandable-table-cell {
    font-size: 12px;
  }

  .expandable-table-cell :global(.tag),
  .expandable-table-cell :global(.scope-level-badge) {
    font-size: inherit;
  }

  .expandable-table-cell :global(:where(small)),
  .expandable-table-cell :global(.table-secondary) {
    font-size: 10px;
  }

  .expandable-table-cell :global(.table-placeholder),
  .expandable-table-cell :global(.tag-list-empty) {
    font-size: 11px;
  }

  .expandable-table tbody > tr:not(.expandable-table-details-row) > td {
    min-height: 56px;
    background: var(--theme-bg-surface);
    border-bottom: 1px solid var(--theme-divider);
  }

  .expandable-table tbody > tr:not(.expandable-table-details-row):hover > td,
  .expandable-table tbody > tr.selected > td,
  .expandable-table tbody > tr.expandable-table-details-row > td {
    background: var(--theme-bg-table-row-selected);
  }

  .expandable-table-details-row {
    --readonly-table-bg: var(--theme-bg-table-row-selected);
    --readonly-table-row-bg: var(--theme-bg-table-row-selected);
  }

  .expandable-table-toggle-column,
  .expandable-table-toggle-cell {
    width: 24px;
  }

  .expandable-table-select-column,
  .expandable-table-select-cell {
    width: 24px;
    text-align: center;
  }

  .expandable-table :is(th, td).expandable-table-toggle-cell,
  .expandable-table :is(th, td).expandable-table-select-cell {
    padding-right: 0;
    padding-left: 0;
    text-align: center;
  }

  .expandable-table-toggle {
    display: grid;
    place-items: center;
    width: 22px;
    height: 22px;
    padding: 0;
    color: var(--theme-fg-muted);
    background: transparent;
    border: 0;
    border-radius: 4px;
    cursor: pointer;
  }

  .expandable-table-toggle:hover {
    color: var(--theme-fg);
    background: var(--theme-bg-hover);
  }

  .expandable-table-toggle:focus-visible {
    outline: 2px solid var(--theme-border-focus);
    outline-offset: 1px;
  }

  .expandable-table-details-row > td {
    padding: 0;
    border-bottom: 1px solid var(--theme-divider);
  }

  .expandable-table td.expandable-table-empty {
    color: var(--theme-fg-muted);
    text-align: center;
  }

  .expandable-table td.expandable-table-empty.no-border {
    border-bottom: 0;
  }
</style>
