<script lang="ts">
  import type { ComponentProps } from 'svelte';

  import FormField from '../../components/FormField.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';

  export let taskLabelError: string;

  export let targetOptions: ComponentProps<typeof DropdownSelect>['options'];
  export let selectedTargets: string[];

  export let taskLabels: string[];
  export let updateTargets: (targets: string[]) => void;

  const targetSearchFields = [
    { key: 'name', label: '名称', placeholder: '输入名称' },
    { key: 'type', label: '类型', placeholder: '团队、项目、资源或应用类型' },
    { key: 'endpoint', label: '端点', placeholder: '输入端点' },
    { key: 'label', label: '标签', placeholder: '输入标签或 key=value' },
    { key: 'level', label: '级别', placeholder: '输入平台、团队、项目或应用' }
  ];
</script>

<div class="form-grid inspection-target-fields">
  <FormField label="巡检目标"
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
      on:change={({ detail }) => {
        if (Array.isArray(detail)) updateTargets(detail);
      }}
    /></FormField
  >

  <FormField label="任务标签（通知规则匹配）" error={taskLabelError}>
    <DropdownSelect
      options={taskLabels.map((value) => ({ value, label: value }))}
      multiple
      allowCustom
      taggedSelection
      compactTags
      placeholder="输入 key=value 后按回车"
      ariaLabel="任务标签"
      bind:value={taskLabels}
    />
  </FormField>
</div>

<style>
  .inspection-target-fields {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  @media (max-width: 760px) {
    .inspection-target-fields {
      grid-template-columns: 1fr;
    }
  }
</style>
