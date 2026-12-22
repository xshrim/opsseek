<script lang="ts">
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FieldLabel from '../../components/FieldLabel.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import { resourceCategoryIcon } from './resourceCatalog';
  export let category = '';
  export let form = '';
  export let name = '';
  export let labels = '';
  export let scopeId = '';
  export let scopeOptions: Array<{ id: string; type: string; name: string }> =
    [];
  export let categoryOptions: Record<string, string[]> = {};
  export let formOptions: string[] = [];
  export let typeSelectionAttempted = false;
  export let basicConfigurationAttempted = false;
  export let editing = false;
  export let onSelectCategory: (category: string) => void = () => {};
  export let onSelectForm: (form: string) => void = () => {};
  export let onSelectScope: (scopeId: string) => void = () => {};

  $: categoryDropdownOptions = Object.keys(categoryOptions)
    .filter((option) => option !== '全部')
    .map((option) => ({
      value: option,
      label: option,
      icon: resourceCategoryIcon(option),
      monochromeIcon: true
    }));
  $: formDropdownOptions = formOptions.map((option) => ({
    value: option,
    label: option,
    icon: resourceCategoryIcon(category),
    monochromeIcon: true
  }));
  $: scopeDropdownOptions = scopeOptions.map((scope) => ({
    value: scope.id,
    label: `${scope.type === 'platform' ? '平台' : scope.type === 'team' ? '团队' : '项目'} · ${scope.name}`,
    icon:
      scope.type === 'platform'
        ? 'lucide:PanelsTopLeft'
        : scope.type === 'team'
          ? 'lucide:Building'
          : 'lucide:Boxes'
  }));

  function selectCategory(value: string) {
    typeSelectionAttempted = false;
    onSelectCategory(value);
  }

  function selectForm(value: string) {
    typeSelectionAttempted = false;
    onSelectForm(value);
  }
</script>

<div class="resource-type-selection">
  <div class="resource-basic-type-row">
    <label>
      <FieldLabel
        text="资源类型"
        required
        invalid={typeSelectionAttempted && !category}
      />
      <DropdownSelect
        bind:value={category}
        options={categoryDropdownOptions}
        showIcons
        iconTone="resource"
        disabled={editing}
        placeholder="请选择资源类型"
        ariaLabel="资源类型"
        invalid={typeSelectionAttempted && !category}
        invalidMode="bubble"
        invalidMessage="请选择资源类型"
        on:change={(event) => selectCategory(String(event.detail))}
      />
    </label>
    <label>
      <FieldLabel
        text="资源形态"
        required
        invalid={typeSelectionAttempted && !form}
      />
      <DropdownSelect
        bind:value={form}
        options={formDropdownOptions}
        showIcons
        iconTone="resource"
        disabled={!category || editing}
        placeholder="请选择资源形态"
        ariaLabel="资源形态"
        invalid={typeSelectionAttempted && !form}
        invalidMode="bubble"
        invalidMessage="请选择资源形态"
        on:change={(event) => selectForm(String(event.detail))}
      />
    </label>
  </div>
  <div class="resource-basic-identity-row">
    <label class="resource-basic-name">
      <FieldLabel
        text="资源名称"
        required
        invalid={basicConfigurationAttempted && !name.trim()}
      /><TextInput
        bind:value={name}
        required
        invalid={basicConfigurationAttempted && !name.trim()}
        invalidMode="bubble"
        invalidMessage="请填写资源名称"
        placeholder="例如 production-resource"
        autocomplete="off"
      />
    </label>
    <label class="resource-basic-level"
      ><FieldLabel
        text="资源级别"
        required
        invalid={basicConfigurationAttempted && !scopeId}
      /><DropdownSelect
        value={scopeId}
        options={scopeDropdownOptions}
        showIcons
        iconTone="scope"
        placeholder="请选择资源级别"
        ariaLabel="资源级别"
        invalid={basicConfigurationAttempted && !scopeId}
        invalidMode="bubble"
        invalidMessage="请选择资源级别"
        on:change={(event) => onSelectScope(String(event.detail))}
      />{#if !scopeOptions.length}<small
          >当前工作区下没有可管理资源的范围。</small
        >{/if}</label
    >
  </div>
  <div class="resource-basic-labels">
    <FieldLabel text="资源标签" /><TextInput
      bind:value={labels}
      tagged
      placeholder="填写 key=value、key:value 或 key，按回车确认"
      autocomplete="off"
    />
  </div>
</div>
