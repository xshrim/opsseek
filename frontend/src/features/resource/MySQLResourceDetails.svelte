<script lang="ts">
  import ResourceUpdated from './ResourceUpdated.svelte';
  import type { ConnectionCheck, Resource } from '../../lib/api';
  import { resourceEndpointFor } from './resourceCatalog';
  export let resource: Resource;
  export let resourceCheck: ConnectionCheck | null | undefined;
  export let mcpServerEndpoint = '';
  export let formatDate: (value: string) => string;
  $: agent = String(resource.form ?? '').toLowerCase() === 'agent';
  $: endpoint = agent
    ? mcpServerEndpoint || '关联 MCP'
    : resourceEndpointFor(resource);
  $: status = resourceCheck
    ? resourceCheck.status === 'succeeded'
      ? `正常·${resourceCheck.latency_ms}ms`
      : '异常'
    : '尚未测试';
</script>

<div class="provider-resource-details postgres-resource-details">
  <div class="provider-resource-meta">
    <div>
      <span>接入方式</span><strong class:agent
        >{agent ? 'Agent · MCP 代理' : 'Direct'}</strong
      >
    </div>
    <div><span>连接端点</span><strong>{endpoint}</strong></div>
    <div>
      <span>数据库</span><strong
        >{String(resource.config?.database ?? '未设置')}</strong
      >
    </div>
    <ResourceUpdated {resource} {formatDate} />
    <div>
      <span>连接凭据</span><strong
        >{agent
          ? '由 MCP 管理'
          : resource.credential_configured
            ? '已配置'
            : '未配置'}</strong
      >
    </div>
    <div>
      <span>状态</span><strong>{status}</strong
      >{#if resourceCheck?.status === 'failed'}<small
          >{resourceCheck.message}</small
        >{/if}
    </div>
  </div>
</div>
