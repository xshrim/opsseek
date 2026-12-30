<script lang="ts">
  import { freeSearchQuery } from './searchInput';
  import { ChevronDown, X } from 'lucide-svelte';
  import { createEventDispatcher, tick } from 'svelte';
  import IconValue from './IconValue.svelte';
  import SearchInput from './SearchInput.svelte';

  type SearchField = {
    key: string;
    label: string;
    placeholder?: string;
    values?: { value: string; label: string }[];
  };

  type DropdownOption = {
    value: string;
    label: string;
    icon?: string;
    monochromeIcon?: boolean;
    meta?: string;
    description?: string;
    tooltip?: string;
    disabled?: boolean;
    searchFields?: Record<string, string>;
  };

  export let options: DropdownOption[] = [];
  export let value: string | string[] = '';
  export let placeholder = '请选择';
  export let ariaLabel = '选择';
  export let disabled = false;
  export let invalid = false;
  export let invalidMode: 'border' | 'bubble' = 'border';
  export let invalidMessage = '请选择一项';
  export let searchable = false;
  export let fieldSearchable = false;
  export let fieldOptions: SearchField[] = [];
  export let showIcons = false;
  export let allowCustom = false;
  export let allowAll = false;
  export let allLabel = '全部';
  export let allValue = '__all__';
  export let multiple = false;
  export let selectionBehavior: 'toggle' | 'add-only' = 'toggle';
  export let taggedSelection = false;
  export let compactTags = false;
  export let reorderableSelection = false;
  export let variant: 'standard' | 'underline' | 'pill' | 'soft' = 'standard';
  export let iconTone: 'default' | 'scope' | 'resource' = 'default';
  export let menuClass = '';
  export let tooltip = '';
  export let placement: 'top' | 'bottom' = 'bottom';
  // Menus are rendered in the popover top layer so they cannot be clipped by
  // modal content overflow or contribute to the dialog's measured height.
  // Keep the prop for callers that need to opt out in non-modal layouts.
  export let floating = true;
  export let menuWidth = '';
  export let groups: {
    value: string;
    label: string;
    icon?: string;
    options: DropdownOption[];
  }[] = [];
  export let group = '';

  const dispatch = createEventDispatcher<{
    value: string | string[];
    change: string | string[];
    groupedchange: { group: string; value: string };
  }>();

  let open = false;
  let query = '';
  let queryFields: Record<string, string> = {};
  let root: HTMLDivElement;
  let trigger: HTMLDivElement;
  let customValue = '';
  let menuStyle = '';
  let draggedValue = '';
  let selectedValues: string[] = [];
  let activeGroup = '';
  let menuAbove = false;

  $: allOptions = groups.length
    ? groups.flatMap((item) => item.options)
    : options;

  $: selectedValues = multiple
    ? Array.isArray(value)
      ? value
      : typeof value === 'string' && value
        ? [value]
        : []
    : typeof value === 'string' && value
      ? [value]
      : [];
  $: selectedOptions = selectedValues
    .map((selectedValue) =>
      allOptions.find((option) => option.value === selectedValue)
    )
    .filter((option): option is DropdownOption => Boolean(option));
  $: selected = Array.isArray(value)
    ? selectedOptions[0]
    : (allOptions.find((option) => option.value === value) ?? null);
  $: selectedGroup =
    groups.find((item) => item.value === group) ??
    groups.find((item) =>
      item.options.some((option) => option.value === value)
    );
  $: if (trigger) {
    (trigger as unknown as { disabled?: boolean }).disabled = disabled;
  }
  $: displayValue = selectedValues.includes(allValue)
    ? allLabel
    : multiple
      ? selectedOptions.map((option) => option.label).join('、')
      : selectedGroup && selected
        ? `${selectedGroup.label} · ${selected.label}`
        : (selected?.label ??
          (allowCustom && typeof value === 'string' && value ? value : ''));
  $: freeQuery = freeSearchQuery(
    query,
    fieldSearchable ? fieldOptions : []
  ).toLocaleLowerCase();
  $: filteredOptions = allOptions.filter((option) => {
    if (
      multiple &&
      selectionBehavior === 'add-only' &&
      selectedValues.includes(option.value)
    )
      return false;
    const searchableText = [
      option.label,
      option.value,
      option.description,
      ...Object.values(option.searchFields ?? {})
    ]
      .join(' ')
      .toLocaleLowerCase();
    if (freeQuery && !searchableText.includes(freeQuery)) return false;
    return Object.entries(queryFields).every(([key, filterValue]) =>
      (option.searchFields?.[key] ?? '')
        .toLocaleLowerCase()
        .includes(filterValue.toLocaleLowerCase())
    );
  });
  $: activeGroupOptions = (
    groups.find((item) => item.value === activeGroup)?.options ?? []
  ).filter((option) =>
    filteredOptions.some((filtered) => filtered.value === option.value)
  );

  function emit(next: string) {
    if (multiple) {
      const current = Array.isArray(value) ? value : [];
      if (selectionBehavior === 'add-only' && current.includes(next)) return;
      value = current.includes(next)
        ? current.filter((item) => item !== next)
        : [...current.filter((item) => item !== allValue), next];
      dispatch('value', value);
      dispatch('change', value);
      return;
    }
    value = next;
    customValue = next;
    dispatch('value', value);
    dispatch('change', value);
  }

  function select(next: string) {
    if (multiple && next === allValue) {
      value = selectedValues.includes(allValue) ? [] : [allValue];
      dispatch('value', value);
      dispatch('change', value);
      query = '';
      queryFields = {};
      return;
    }
    emit(next);
    if (!multiple) {
      open = false;
      menuStyle = '';
    }
    if (!multiple) query = '';
  }

  function toggle() {
    if (disabled) return;
    open = !open;
    if (open) {
      query = '';
      queryFields = {};
      activeGroup = group || groups[0]?.value || '';
      positionMenu();
    } else {
      menuStyle = '';
      menuAbove = false;
    }
  }

  async function positionMenu() {
    await tick();
    if (!open || !root) return;
    if (selectedValues.length > 0) {
      const selectedOption = root.querySelector<HTMLElement>(
        '.dropdown-select-option[aria-selected="true"], .option-list button.selected'
      );
      if (
        selectedOption &&
        typeof selectedOption.scrollIntoView === 'function'
      ) {
        selectedOption.scrollIntoView({ block: 'nearest' });
      }
    }
    const rect = (trigger ?? root).getBoundingClientRect();
    const padding = 8;
    const gap = 5;
    const above = rect.top - gap - padding;
    const below = window.innerHeight - rect.bottom - gap - padding;
    const overhead = 12 + (searchable ? 35 : 0);
    const preferred = placement === 'top' ? above : below;
    const upward = floating
      ? preferred < 240 + overhead
        ? above > below
        : placement === 'top'
      : placement === 'top';
    menuAbove = upward;
    const availableHeight = Math.max(0, upward ? above : below);
    const optionsHeight = Math.max(0, availableHeight - overhead);
    menuStyle = `max-height: ${Math.round(availableHeight)}px; --dropdown-select-options-height: ${Math.round(optionsHeight)}px;${menuWidth ? ` --dropdown-select-menu-width: ${menuWidth};` : ''}`;
    if (floating) {
      const edge = upward
        ? `bottom:${window.innerHeight - rect.top + gap}px`
        : `top:${rect.bottom + gap}px`;
      const width =
        groups.length && menuWidth
          ? `min(${menuWidth}, calc(100vw - 16px))`
          : `${rect.width}px`;
      menuStyle += `position:fixed;inset:auto;margin:0;left:clamp(8px, ${rect.left}px, calc(100vw - ${width} - 8px));width:${width};${edge};`;
    } else {
      menuStyle += `position:absolute;top:${upward ? 'auto' : 'calc(100% + 5px)'};bottom:${upward ? 'calc(100% + 5px)' : 'auto'};left:0;width:100%;`;
    }
  }

  function mountMenu(menu: HTMLElement) {
    if (!floating) return;
    try {
      menu.showPopover?.();
    } catch {
      menu.removeAttribute('popover');
    }
    function dismissOnMove(event: Event) {
      if (!root.contains(event.target as Node)) {
        open = false;
        menuStyle = '';
        menuAbove = false;
      }
    }
    document.addEventListener('pointerdown', dismissOnMove, true);
    return {
      destroy() {
        document.removeEventListener('pointerdown', dismissOnMove, true);
      }
    };
  }

  function handleViewportChange() {
    if (open) positionMenu();
  }

  function close(event: MouseEvent) {
    if (root && !root.contains(event.target as Node)) {
      open = false;
      menuStyle = '';
      menuAbove = false;
    }
  }

  function handleCustomInput(event: Event) {
    customValue = (event.currentTarget as HTMLInputElement).value;
    if (!multiple) emit(customValue);
  }

  function clearCustom() {
    if (multiple) {
      customValue = '';
      return;
    }
    value = '';
    customValue = '';
    dispatch('value', value);
    dispatch('change', value);
  }

  function commitCustom() {
    const next = customValue.trim();
    if (!multiple || !next) return;
    if (!selectedValues.includes(next)) {
      value = [...selectedValues.filter((item) => item !== allValue), next];
      dispatch('value', value);
      dispatch('change', value);
    }
    customValue = '';
  }

  function handleCustomKeydown(event: KeyboardEvent) {
    if (!multiple || (event.key !== 'Enter' && event.key !== ',')) return;
    event.preventDefault();
    commitCustom();
  }

  function removeSelected(selectedValue: string) {
    if (!multiple) return;
    value = selectedValues.filter((item) => item !== selectedValue);
    dispatch('value', value);
    dispatch('change', value);
  }

  function dragStart(event: DragEvent, selectedValue: string) {
    if (!reorderableSelection || disabled) return;
    draggedValue = selectedValue;
    event.dataTransfer?.setData('text/plain', selectedValue);
    if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move';
  }

  function reorderSelected(targetValue: string, after = false) {
    if (!reorderableSelection || !draggedValue || draggedValue === targetValue)
      return;
    const next = [...selectedValues];
    const from = next.indexOf(draggedValue);
    if (from < 0) return;
    next.splice(from, 1);
    const target = next.indexOf(targetValue);
    if (target < 0) return;
    next.splice(target + (after ? 1 : 0), 0, draggedValue);
    value = next;
    dispatch('value', value);
    dispatch('change', value);
  }

  function dragOverTag(event: DragEvent, targetValue: string) {
    if (!reorderableSelection || !draggedValue || draggedValue === targetValue)
      return;
    const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
    reorderSelected(targetValue, event.clientX >= rect.left + rect.width / 2);
    if (event.dataTransfer) event.dataTransfer.dropEffect = 'move';
  }

  function appendDragged() {
    if (!reorderableSelection || !draggedValue) return;
    const next = selectedValues.filter((item) => item !== draggedValue);
    next.push(draggedValue);
    if (next.every((item, index) => item === selectedValues[index])) return;
    value = next;
    dispatch('value', value);
    dispatch('change', value);
  }

  function finishDrag() {
    draggedValue = '';
  }
</script>

<svelte:window
  on:click={close}
  on:resize={handleViewportChange}
  on:scroll={handleViewportChange}
/>

<div
  class={`dropdown-select variant-${variant}`}
  class:grouped-select={groups.length > 0}
  class:open
  class:disabled
  class:invalid
  class:bubble={invalid && invalidMode === 'bubble'}
  class:icon-tone-scope={iconTone === 'scope'}
  class:icon-tone-resource={iconTone === 'resource'}
  data-error={invalid && invalidMode === 'bubble' ? invalidMessage : undefined}
  bind:this={root}
>
  <div
    class="dropdown-select-trigger grouped-select-trigger"
    class:editable={allowCustom}
    data-tooltip={tooltip || undefined}
    bind:this={trigger}
    role="button"
    tabindex={disabled ? -1 : 0}
    aria-haspopup="listbox"
    aria-expanded={open}
    aria-disabled={disabled}
    on:click|preventDefault|stopPropagation={toggle}
    on:keydown={(event) => {
      if (event.key === 'Enter' || event.key === ' ') {
        event.preventDefault();
        toggle();
      }
    }}
  >
    {#if multiple && taggedSelection}
      <div
        class="dropdown-select-tags"
        class:compact-tags={compactTags}
        role="button"
        tabindex={disabled ? -1 : 0}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        on:click|preventDefault|stopPropagation={toggle}
        on:dragover|preventDefault={appendDragged}
        on:drop|preventDefault={finishDrag}
        on:keydown={(event) => {
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            toggle();
          }
        }}
      >
        {#each selectedOptions as option}
          <span
            class="dropdown-select-tag"
            class:dragging={draggedValue === option.value}
            role="listitem"
            draggable={reorderableSelection && !disabled}
            on:dragstart={(event) => dragStart(event, option.value)}
            on:dragend={finishDrag}
            on:dragover|preventDefault|stopPropagation={(event) =>
              dragOverTag(event, option.value)}
            on:drop|preventDefault|stopPropagation={finishDrag}
          >
            <span>{option.label}</span>
            <button
              class="dropdown-select-tag-remove"
              type="button"
              aria-label={`移除 ${option.label}`}
              on:click|preventDefault|stopPropagation={() =>
                removeSelected(option.value)}><X size={12} /></button
            >
          </span>
        {/each}
        {#if allowCustom}<input
            class="dropdown-select-tag-input"
            bind:value={customValue}
            {placeholder}
            {disabled}
            aria-label={`${ariaLabel}（输入后按回车添加）`}
            on:input={handleCustomInput}
            on:keydown|stopPropagation={handleCustomKeydown}
          />{:else if !selectedOptions.length}<span
            class="dropdown-select-value placeholder">{placeholder}</span
          >{/if}
      </div>
    {:else if allowCustom}
      <input
        class="dropdown-select-input"
        value={customValue || displayValue}
        {placeholder}
        {disabled}
        aria-label={ariaLabel}
        on:input={handleCustomInput}
      />
      {#if customValue}<button
          class="dropdown-select-clear"
          type="button"
          aria-label="清空"
          on:click|preventDefault|stopPropagation={clearCustom}
          ><X size={13} /></button
        >{/if}
    {:else}
      <button
        class="dropdown-select-button"
        type="button"
        {disabled}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={ariaLabel}
        on:click|preventDefault|stopPropagation={toggle}
      >
        {#if showIcons && selected && selectedGroup?.icon}
          <span class="dropdown-select-icon"
            ><IconValue value={selectedGroup.icon} size={15} /></span
          >
        {:else if showIcons && selected?.icon}<span class="dropdown-select-icon"
            ><span
              class="dropdown-select-icon-glyph"
              style:filter={selected.monochromeIcon
                ? 'brightness(0) invert(1)'
                : undefined}><IconValue value={selected.icon} size={14} /></span
            ></span
          >{/if}
        <span class:placeholder={!displayValue} class="dropdown-select-value"
          >{displayValue || placeholder}</span
        >
      </button>
    {/if}
    <button
      class="dropdown-select-chevron"
      type="button"
      aria-label={open ? '收起选项' : '展开选项'}
      {disabled}
      on:click|preventDefault|stopPropagation={toggle}
      ><ChevronDown size={14} /></button
    >
  </div>

  {#if open}
    <div
      class={`dropdown-select-menu ${menuClass}`.trim()}
      popover={floating ? 'manual' : undefined}
      use:mountMenu
      class:has-footer={Boolean($$slots.footer)}
      class:grouped-select-menu={groups.length > 0}
      class:above={menuAbove}
      class:field-searchable={fieldSearchable}
      style={menuStyle}
      role={$$slots.footer ? 'group' : 'listbox'}
      tabindex="-1"
      aria-label={ariaLabel}
    >
      {#if searchable}<SearchInput
          bind:value={query}
          width="100%"
          height="30px"
          placeholder="搜索"
          ariaLabel={`搜索${ariaLabel}`}
          {fieldSearchable}
          {fieldOptions}
          on:fields={(event) => (queryFields = event.detail)}
        />{/if}
      <div
        class="dropdown-select-options"
        role={$$slots.footer ? 'listbox' : undefined}
        aria-label={$$slots.footer ? ariaLabel : undefined}
      >
        {#if allowAll}<button
            class="dropdown-select-option all-option"
            type="button"
            role="option"
            aria-selected={selectedValues.includes(allValue)}
            on:click={() => select(allValue)}
            >{#if showIcons}<span class="dropdown-select-icon"
                ><span aria-hidden="true">✦</span></span
              >{/if}<span>{allLabel}</span></button
          >{/if}
        {#if groups.length}
          <div class="dropdown-select-grouped-options">
            <div
              class="dropdown-select-group-list group-list"
              role="group"
              aria-label="分组"
            >
              {#each groups as item (item.value)}
                <button
                  type="button"
                  class:active={activeGroup === item.value}
                  on:click={() => (activeGroup = item.value)}
                  >{#if showIcons && item.icon}<span
                      class="dropdown-select-icon"
                      ><IconValue value={item.icon} size={15} /></span
                    >{/if}
                  <span class="group-name">{item.label}</span><ChevronDown
                    size={12}
                  /></button
                >
              {/each}
            </div>
            <div
              class="dropdown-select-group-items option-list"
              role="group"
              aria-label="选项"
            >
              {#each activeGroupOptions as option (option.value)}
                <button
                  type="button"
                  data-tooltip={option.tooltip || option.value}
                  class:selected={selectedGroup?.value === activeGroup &&
                    value === option.value}
                  on:click={() => {
                    group = activeGroup;
                    dispatch('groupedchange', { group, value: option.value });
                    select(option.value);
                  }}
                  ><span>{option.label}</span>{#if option.description}<small
                      >{option.description}</small
                    >{/if}</button
                >
              {:else}<small>暂无选项</small>{/each}
            </div>
          </div>
        {:else}
          {#each filteredOptions as option}
            <button
              class:selected={multiple
                ? selectedValues.includes(option.value)
                : option.value === value}
              class="dropdown-select-option"
              type="button"
              role="option"
              aria-selected={multiple
                ? selectedValues.includes(option.value)
                : option.value === value}
              disabled={option.disabled}
              data-tooltip={option.tooltip || undefined}
              on:click={() => select(option.value)}
            >
              {#if showIcons && option.icon}<span class="dropdown-select-icon"
                  ><span
                    class="dropdown-select-icon-glyph"
                    style:filter={option.monochromeIcon
                      ? 'brightness(0) invert(1)'
                      : undefined}
                    ><IconValue value={option.icon} size={14} /></span
                  ></span
                >{/if}
              <span class="dropdown-select-option-copy"
                ><strong
                  >{option.label}{#if option.meta}<small
                      class="dropdown-select-option-meta">{option.meta}</small
                    >{/if}</strong
                >{#if option.description}<small>{option.description}</small
                  >{/if}</span
              >
            </button>
          {:else}{#if !$$slots.footer || freeQuery}<span
                class="dropdown-select-empty">没有匹配项</span
              >{/if}{/each}
        {/if}
      </div>
      <slot name="footer" />
    </div>
  {/if}
</div>

<style>
  .dropdown-select {
    position: relative;
    min-width: 0;
    width: 100%;
    color: var(--theme-fg);
  }
  .dropdown-select-trigger {
    display: flex;
    align-items: center;
    min-height: 36px;
    width: 100%;
    overflow: hidden;
    color: var(--theme-fg);
    background: var(--theme-bg-input);
    border: 1px solid var(--theme-border-strong);
    border-radius: 4px;
  }
  .dropdown-select-trigger:focus-within,
  .dropdown-select-trigger:hover,
  .dropdown-select.open .dropdown-select-trigger {
    border-color: var(--theme-border-focus);
  }
  .dropdown-select.invalid .dropdown-select-trigger {
    border-color: var(--theme-danger);
    box-shadow: 0 0 0 2px var(--theme-bg-danger-soft);
  }
  .dropdown-select.invalid.bubble .dropdown-select-trigger {
    border-color: var(--theme-danger);
    box-shadow: 0 0 0 1px var(--theme-danger);
  }
  .dropdown-select.bubble::after {
    position: absolute;
    z-index: 30;
    bottom: calc(100% + 7px);
    left: 0;
    max-width: min(280px, 90vw);
    padding: 6px 9px;
    color: var(--theme-danger);
    background: var(--theme-bg-danger-soft);
    border-radius: 4px;
    box-shadow: var(--theme-shadow-soft);
    content: attr(data-error);
    font-size: 11px;
    line-height: 1.35;
    white-space: normal;
  }
  .dropdown-select.bubble::before {
    position: absolute;
    z-index: 30;
    bottom: calc(100% + 1px);
    left: 12px;
    width: 0;
    height: 0;
    border: 6px solid transparent;
    border-top-color: var(--theme-bg-danger-soft);
    content: '';
  }
  .dropdown-select-button {
    display: flex;
    align-items: center;
    gap: 7px;
    min-width: 0;
    flex: 1;
    height: 34px;
    padding: 0 9px;
    color: inherit;
    background: transparent;
    border: 0;
    text-align: left;
  }
  .dropdown-select-tags {
    display: flex;
    align-items: center;
    flex: 1 1 0;
    flex-wrap: wrap;
    gap: 4px;
    min-width: 0;
    min-height: 34px;
    max-height: 88px;
    padding: 4px 7px;
    box-sizing: border-box;
    overflow-y: auto;
    scrollbar-width: thin;
    cursor: pointer;
  }
  .dropdown-select-tags.compact-tags {
    flex-wrap: nowrap;
    height: 34px;
    overflow-x: auto;
    scrollbar-width: none;
  }
  .dropdown-select-tags.compact-tags::-webkit-scrollbar {
    display: none;
  }
  .dropdown-select-tag {
    position: relative;
    display: inline-flex;
    align-items: center;
    max-width: 100%;
    min-height: 22px;
    padding: 0 8px;
    color: var(--theme-fg);
    background: var(--theme-bg-selected);
    border-radius: 3px;
    font-size: 11px;
    line-height: 1;
    cursor: grab;
  }
  .dropdown-select-tag > span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dropdown-select-tag.dragging {
    opacity: 0.45;
  }
  .dropdown-select-tag-input {
    min-width: 120px;
    flex: 1 1 140px;
    height: 22px;
    padding: 0 2px;
    color: inherit;
    background: transparent;
    border: 0;
    outline: 0;
    font-size: 12px;
  }
  .dropdown-select-tag-remove {
    position: absolute;
    top: -6px;
    right: -6px;
    z-index: 1;
    display: grid;
    place-items: center;
    width: 13px;
    height: 13px;
    padding: 0;
    color: var(--theme-fg-muted);
    background: transparent;
    border: 0;
    border-radius: 50%;
    opacity: 0;
    pointer-events: none;
    transition: opacity 120ms ease;
  }
  .dropdown-select-tag:hover .dropdown-select-tag-remove,
  .dropdown-select-tag:focus-within .dropdown-select-tag-remove {
    opacity: 1;
    pointer-events: auto;
  }
  .dropdown-select-tag-remove:hover,
  .dropdown-select-tag-remove:focus-visible {
    color: var(--theme-action);
    background: transparent;
  }
  .dropdown-select-value {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
  }
  .dropdown-select-value.placeholder,
  .dropdown-select-input::placeholder,
  .dropdown-select-empty {
    color: var(--theme-fg-muted);
  }
  .dropdown-select-input {
    min-width: 0;
    flex: 1;
    height: 34px;
    padding: 0 9px;
    color: inherit;
    background: transparent;
    border: 0;
    outline: 0;
    font-size: 12px;
  }
  .dropdown-select-chevron,
  .dropdown-select-clear {
    display: grid;
    place-items: center;
    flex: 0 0 30px;
    height: 34px;
    padding: 0;
    color: var(--theme-fg-muted);
    background: transparent;
    border: 0;
  }
  .dropdown-select.open .dropdown-select-chevron {
    color: var(--theme-fg);
    transform: rotate(180deg);
  }
  .dropdown-select.disabled {
    opacity: 0.6;
    pointer-events: none;
  }
  .dropdown-select-menu {
    box-sizing: border-box;
    position: fixed;
    inset: auto;
    z-index: 1000;
    width: 100%;
    max-width: min(var(--dropdown-select-menu-width, 100%), calc(100vw - 16px));
    padding: 5px;
    overflow: hidden;
    background: var(--theme-bg-raised);
    border: 1px solid var(--theme-border-strong);
    border-radius: 5px;
    box-shadow: var(--theme-shadow);
  }
  .dropdown-select-menu.has-footer {
    display: flex;
    flex-direction: column;
  }
  .dropdown-select-menu.above {
    top: auto;
    bottom: calc(100% + 5px);
  }
  .dropdown-select-menu.field-searchable {
    overflow: visible;
  }
  .dropdown-select-menu :global(.search-input) {
    margin-bottom: 5px;
    border-radius: 4px;
  }
  .dropdown-select-options {
    max-height: min(240px, var(--dropdown-select-options-height, 240px));
    overflow-y: auto;
    overscroll-behavior: contain;
  }
  .dropdown-select-grouped-options {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1.5fr);
    min-height: 120px;
    max-height: min(280px, var(--dropdown-select-options-height, 280px));
    overflow: hidden;
  }
  .dropdown-select-group-list,
  .dropdown-select-group-items {
    min-width: 0;
    overflow: auto;
    padding: 2px;
  }
  .dropdown-select-group-items {
    border-left: 1px solid var(--theme-border);
  }
  .dropdown-select-group-list button,
  .dropdown-select-group-items button {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 2px;
    width: 100%;
    min-height: 28px;
    padding: 5px 7px;
    color: var(--theme-fg-muted);
    background: transparent;
    border: 0;
    border-radius: 3px;
    text-align: left;
  }
  .dropdown-select-group-list button {
    flex-direction: row;
    justify-content: space-between;
    align-items: center;
    gap: 5px;
  }
  .dropdown-select-group-list .group-name {
    flex: 1;
  }
  .dropdown-select-group-list button:hover,
  .dropdown-select-group-list button.active,
  .dropdown-select-group-items button:hover,
  .dropdown-select-group-items button.selected {
    color: var(--theme-action);
    background: var(--theme-bg-selected);
  }
  .dropdown-select-group-list button span,
  .dropdown-select-group-items button span,
  .dropdown-select-group-items button small {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dropdown-select-group-items > small {
    display: block;
    padding: 8px;
    color: var(--theme-fg-muted);
  }
  .dropdown-select-option {
    display: flex;
    align-items: center;
    gap: 7px;
    width: 100%;
    min-height: 32px;
    padding: 5px 7px;
    color: var(--theme-fg);
    background: transparent;
    border: 0;
    border-radius: 3px;
    text-align: left;
  }
  .dropdown-select-option:hover,
  .dropdown-select-option:focus-visible,
  .dropdown-select-option.selected {
    color: var(--theme-fg-strong);
    background: var(--theme-bg-selected);
    outline: 0;
  }
  .dropdown-select-option:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
  .dropdown-select-option.all-option {
    color: var(--theme-accent);
    border-bottom: 1px solid var(--theme-divider);
    border-radius: 0;
  }
  .dropdown-select-icon {
    display: grid;
    place-items: center;
    width: 20px;
    height: 20px;
    flex: 0 0 20px;
    color: var(--theme-fg-muted);
  }
  .dropdown-select-icon-glyph {
    display: inline-flex;
    line-height: 0;
  }
  .dropdown-select.icon-tone-scope .dropdown-select-icon {
    color: var(--theme-icon-fg);
  }
  .dropdown-select.icon-tone-resource .dropdown-select-icon {
    color: var(--resource-catalog-icon-fg);
    background: var(--resource-catalog-icon-bg);
    border-radius: 4px;
  }
  .dropdown-select-option-copy {
    display: grid;
    min-width: 0;
    gap: 1px;
  }
  .dropdown-select-option-copy strong {
    overflow: hidden;
    font-size: 12px;
    font-weight: 500;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dropdown-select-option-meta {
    display: inline;
    margin-left: 6px;
    color: var(--theme-fg-muted);
    font-size: 10px;
    font-weight: 400;
  }
  .dropdown-select-option-copy small {
    overflow: hidden;
    color: var(--theme-fg-muted);
    font-size: 10px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dropdown-select-empty {
    display: block;
    padding: 9px 7px;
    font-size: 12px;
  }
  .dropdown-select.variant-underline .dropdown-select-trigger {
    border-width: 0 0 1px;
    border-radius: 0;
    background: transparent;
  }
  .dropdown-select.variant-pill .dropdown-select-trigger {
    border-radius: 18px;
    padding-left: 2px;
  }
  .dropdown-select.variant-pill .dropdown-select-button {
    padding-left: 12px;
  }
  .dropdown-select.variant-soft .dropdown-select-trigger {
    background: var(--theme-bg-selected);
    border-color: transparent;
  }
</style>
