<script lang="ts">
  import ResourceUpdated from './ResourceUpdated.svelte';
  import type { ConnectionCheck, Resource } from '../../lib/api';
  import ConnectionTest from '../../components/ConnectionTest.svelte';
  import TagList from '../../components/TagList.svelte';
  import { labelTags } from '../../lib/labels';
  import { resourceEndpointFor } from './resourceCatalog';
  import { hostAccessSummary } from './resourceWorkflow';

  export let resource: Resource;
  export let resourceCheck: ConnectionCheck | null | undefined;
  export let mcpServerEndpoint = '';
  export let formatDate: (value: string) => string;

  $: config = resource.config ?? {};
  $: form = String(resource.form ?? 'Direct');
  $: accessMode = form.toLowerCase() === 'agent' ? 'agent' : 'direct';
  $: accessSummary = hostAccessSummary(form, config);
  $: connectionEndpoint =
    accessMode === 'agent'
      ? mcpServerEndpoint || '关联 MCP'
      : resourceEndpointFor(resource);
  $: tags = labelTags(resource.labels);
</script>

<div class="provider-resource-details host-resource-details">
  <div class="provider-resource-meta">
    <div>
      <span>接入方式</span><strong>{accessSummary}</strong>
    </div>
    <div><span>连接端点</span><strong>{connectionEndpoint}</strong></div>
    <div><span>工具数量</span><strong>5 个</strong></div>
    <ResourceUpdated {resource} {formatDate} />
    <div>
      <span>连接凭据</span><strong
        >{resource.credential_configured ? '已配置' : '未配置'}</strong
      >
    </div>
    <div>
      <span>超时时间</span><strong
        >{Number(config.timeout_seconds ?? 30)} 秒</strong
      >
    </div>
    <div>
      <span>标签</span><TagList {tags} emptyText="未设置标签" />
    </div>
    <div class="provider-resource-connection">
      <span>状态</span><ConnectionTest
        status={resourceCheck?.status ?? ''}
        latencyMs={resourceCheck?.latency_ms ?? 0}
        message={resourceCheck?.message ?? ''}
        disabled
        showTime={false}
        showTooltip={false}
      />
    </div>
  </div>
</div>
