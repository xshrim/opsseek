<script lang="ts">
  import { ChevronDown, Plus } from 'lucide-svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import type { Resource } from '../../lib/api';

  export let value = '';
  export let label = '关联 MCP';
  export let resources: Resource[];
  export let invalid = false;
  export let labelNote = '';
  export let onAdd: (() => void) | undefined = undefined;
  export let expanded: boolean | undefined = undefined;
  export let onToggle: () => void = () => {};

  $: options = resources.map((server) => ({
    value: server.id,
    label: server.name,
    meta: String(server.config?.url ?? ''),
    disabled: server.status !== 'active'
  }));
</script>

<div class="agent-connection-row">
  <FormField {label} {labelNote} asLabel={false} required {invalid}>
    <DropdownSelect
      floating
      bind:value
      {options}
      ariaLabel={label}
      placeholder="请选择活动的 MCP"
      {invalid}
    >
      <svelte:fragment slot="footer">
        {#if onAdd}
          <button
            class="add-mcp"
            class:separated={options.length > 0}
            type="button"
            on:click={onAdd}
          >
            <Plus size={14} aria-hidden="true" />新增 MCP
          </button>
        {:else if !options.length}
          <span class="dropdown-select-empty">暂无可用 MCP</span>
        {/if}
      </svelte:fragment>
    </DropdownSelect>
  </FormField>
  {#if expanded !== undefined}
    <button
      class="agent-advanced-link"
      type="button"
      aria-expanded={expanded}
      on:click={onToggle}
    >
      高级选项<ChevronDown size={12} aria-hidden="true" />
    </button>
  {/if}
</div>

<style>
  .agent-connection-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: end;
    gap: 12px;
    width: 100%;
    max-width: none;
    margin-bottom: 12px;
  }
  .agent-advanced-link,
  .add-mcp {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 4px;
    padding: 0;
    border: 0;
    color: var(--theme-action);
    background: transparent;
    cursor: pointer;
  }
  .agent-advanced-link {
    height: 36px;
    font-size: 11px;
  }
  .agent-advanced-link[aria-expanded='true'] :global(svg) {
    transform: rotate(180deg);
  }
  .add-mcp {
    flex: none;
    width: 100%;
    height: 32px;
    font-size: 12px;
  }
  .add-mcp.separated {
    margin-top: 4px;
    border-top: 1px solid var(--theme-divider);
  }
  .add-mcp:hover,
  .add-mcp:focus-visible {
    background: var(--theme-bg-selected);
  }
  .agent-advanced-link:hover,
  .add-mcp:hover {
    color: var(--theme-action-hover);
  }
</style>
