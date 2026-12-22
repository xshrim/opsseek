<script lang="ts">
  import type { Resource } from '../../lib/api';
  import ResourceUpdated from './ResourceUpdated.svelte';
  export let resource: Resource;
  export let formatDate: (value: string) => string;
</script>

<div class="provider-resource-details resource-tool-only-details">
  <div class="resource-tool-summary">
    <strong>RabbitMQ</strong>
    <span>{String(resource.form ?? 'Direct')} · Management API 只读工具</span>
  </div>
  <div class="provider-resource-meta">
    <ResourceUpdated {resource} {formatDate} />
  </div>
</div>
