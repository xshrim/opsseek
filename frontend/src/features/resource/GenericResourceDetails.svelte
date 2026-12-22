<script lang="ts">
  import ResourceUpdated from './ResourceUpdated.svelte';
  import type { ConnectionCheck, Resource } from '../../lib/api';
  import ConnectionTest from '../../components/ConnectionTest.svelte';
  import TagList from '../../components/TagList.svelte';
  import { labelTags } from '../../lib/labels';
  import { resourceEndpointFor } from './resourceCatalog';
  export let resource: Resource;
  export let selectedResourceId = '';
  export let connectionCheck: ConnectionCheck | null = null;
  export let mcpServerEndpoint = '';
  export let formatDate: (value: string) => string;
  export let resourceCanManage: (
    resource: Resource,
    permission: string
  ) => boolean;

  $: isAgent = String(resource.form ?? '').toLowerCase() === 'agent';
  $: tags = labelTags(resource.labels);
</script>

<div class="resource-row-details">
  <div>
    <span>资源地址</span><strong
      >{isAgent
        ? mcpServerEndpoint || '关联 MCP'
        : resourceEndpointFor(resource)}</strong
    >
  </div>
  <ResourceUpdated {resource} {formatDate} />
  <div>
    <span>接入方式</span><strong
      >{isAgent ? 'Agent · MCP 代理' : 'Direct'}</strong
    >
  </div>
  <div>
    <span>管理范围</span><strong
      >{resourceCanManage(resource, 'resource:update')
        ? '当前 Scope 可管理'
        : '继承资源，仅限查看'}</strong
    >
  </div>
  <div>
    <span>连接凭据</span><strong
      >{resource.credential_configured ? '已配置' : '未配置'}</strong
    >
  </div>
  <div><span>传输凭据</span><strong>未配置</strong></div>
  <div><span>标签</span><TagList {tags} emptyText="未设置标签" /></div>
  <div>
    <span>状态</span>
    <ConnectionTest
      status={selectedResourceId === resource.id
        ? (connectionCheck?.status ?? '')
        : ''}
      latencyMs={connectionCheck?.latency_ms ?? 0}
      message={connectionCheck?.message ?? ''}
      checkedAt={selectedResourceId === resource.id
        ? (connectionCheck?.checked_at ?? '')
        : ''}
      disabled
      showTooltip={false}
    />
  </div>
</div>
