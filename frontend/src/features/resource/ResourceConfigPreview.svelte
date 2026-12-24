<script lang="ts">
  import type { Resource, ResourceSchema } from '../../lib/api';
  import { resourceFieldTitle } from './resourceWorkflow';
  export let resource: Resource;
  export let schema: ResourceSchema | null = null;
</script>

{#if schema?.schema.properties}
  <div class="schema-fields">
    <p class="eyebrow">配置字段</p>
    {#each Object.entries(schema.schema.properties) as [key, field]}
      {@const fieldTitle = resourceFieldTitle(field.title, key)}
      <div>
        <span>{fieldTitle}</span><code
          >{field.sensitive
            ? resource.credential_configured
              ? '已由资源加密保存'
              : '未设置'
            : String(resource.config[key] ?? '未设置')}</code
        >
      </div>
    {/each}
  </div>
{:else}
  <pre class="config-preview">{JSON.stringify(resource.config, null, 2)}</pre>
{/if}
