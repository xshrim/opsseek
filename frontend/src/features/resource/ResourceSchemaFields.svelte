<script lang="ts">
  import {
    resourceFieldTitle,
    visibleSchemaFields
  } from './resourceWorkflow';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import type { ResourceSchema } from '../../lib/api';

  export let schema: ResourceSchema | null = null;
  export let values: Record<string, string> = {};
  export let sensitiveValues: Record<string, string> = {};
  export let rawConfig = '{}';
  export let editMode = false;
  export let credentialConfigured = false;
  export let showTimeout = false;
  export let timeoutSeconds = 60;
  export let isRequired: (key: string) => boolean = () => false;
  export let configurationAttempted = false;

  $: visibleProperties = visibleSchemaFields(schema, values);
</script>

{#if schema?.schema.properties && Object.keys(schema.schema.properties).length > 0}
  <div class="schema-inputs">
    <p class="eyebrow">配置字段</p>
    {#each visibleProperties.filter(([key]) => key !== 'timeout_seconds') as [key, field]}
      {@const fieldTitle = resourceFieldTitle(field.title, key)}
      {@const fieldInvalid =
        configurationAttempted &&
        isRequired(key) &&
        !(
          field.sensitive ? (sensitiveValues[key] ?? '') : (values[key] ?? '')
        ).trim()}
      {#if field.sensitive}
        <FormField
          label={fieldTitle}
          required={isRequired(key)}
          invalid={fieldInvalid}
          ><PasswordInput
            bind:value={sensitiveValues[key]}
            required={isRequired(key) && !(editMode && credentialConfigured)}
            ariaInvalid={fieldInvalid}
            placeholder={editMode && credentialConfigured
              ? '已有资源密文，留空保持不变'
              : '敏感信息将加密保存'}
            autocomplete="new-password"
            secretLabel={fieldTitle}
          /></FormField
        >
      {:else if field.enum}
        <FormField
          label={fieldTitle}
          required={isRequired(key)}
          invalid={fieldInvalid}
          ><DropdownSelect
            bind:value={values[key]}
            options={field.enum.map((option) => ({
              value: option,
              label: option
            }))}
            placeholder="未设置"
            ariaLabel={fieldTitle}
            invalid={fieldInvalid}
          /></FormField
        >
      {:else if field.type === 'array'}
        <FormField
          label={fieldTitle}
          required={isRequired(key)}
          invalid={fieldInvalid}
          ><TextArea
            bind:value={values[key]}
            required={isRequired(key)}
            rows={4}
            placeholder={'JSON 数组，例如 [{"name":"model","context_window":8192}]'}
            spellcheck={false}
          /></FormField
        >
      {:else}
        <FormField
          label={fieldTitle}
          required={isRequired(key)}
          invalid={fieldInvalid}
          ><TextInput
            bind:value={values[key]}
            required={isRequired(key)}
            invalid={fieldInvalid}
            type={field.type === 'number' || field.type === 'integer'
              ? 'number'
              : 'text'}
            placeholder={editMode
              ? undefined
              : field.type === 'url' || field.format === 'uri'
                ? '例如 http://service.example.com'
                : field.description || key}
            autocomplete="off"
          /></FormField
        >
      {/if}
    {/each}
    {#if showTimeout}
      <FormField label="超时时间（秒）"
        ><TextInput
          bind:value={timeoutSeconds}
          type="number"
          min="1"
          max="600"
        /></FormField
      >
    {/if}
  </div>
{:else}
  {#if showTimeout}
    <div class="schema-inputs">
      <p class="eyebrow">配置字段</p>
      <FormField label="超时时间（秒）"
        ><TextInput
          bind:value={timeoutSeconds}
          type="number"
          min="1"
          max="600"
        /></FormField
      >
    </div>
  {/if}
  <FormField label="配置 JSON"
    ><TextArea bind:value={rawConfig} rows={4} spellcheck={false} /></FormField
  >
{/if}
