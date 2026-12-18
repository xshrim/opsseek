<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import type { Resource } from '../../lib/api';

  export let value = '';
  export let resources: Resource[] = [];
  export let invalid = false;
  export let allowAdd = true;
  export let ariaLabel = '关联 MCP';
  const dispatch = createEventDispatcher<{ change: string; add: void }>();

  $: options = [
    { value: '', label: '请选择活动的 MCP' },
    ...resources.map((resource) => ({
      value: resource.id,
      label: `${resource.name} · ${String(resource.config?.url ?? '未设置地址')}`
    })),
    ...(allowAdd ? [{ value: '__add_mcp_server__', label: '新增 MCP' }] : [])
  ];
</script>

<FormField label="关联 MCP" required {invalid}>
  <DropdownSelect
    {value}
    {options}
    {ariaLabel}
    {invalid}
    on:change={(event) => {
      if (event.detail === '__add_mcp_server__') return dispatch('add');
      value = String(event.detail);
      dispatch('change', value);
    }}
  />
</FormField>
