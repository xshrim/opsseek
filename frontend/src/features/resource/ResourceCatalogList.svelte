<script lang="ts">
  import {
    hasResourcePermission,
    resourcePermissionLabel
  } from '../access/accessUtils';
  import ExpandableTable from '../../components/ExpandableTable.svelte';
  import type { ReadonlyTableColumn } from '../../components/ReadonlyTable.svelte';
  import ConnectionTest from '../../components/ConnectionTest.svelte';
  import { Pencil, Trash2 } from 'lucide-svelte';
  import Switch from '../../components/Switch.svelte';
  import ResourceBrandIcon from '../../components/ResourceBrandIcon.svelte';
  import TagList from '../../components/TagList.svelte';
  import ScopeLevelBadge from '../../components/ScopeLevelBadge.svelte';
  import { labelTags } from '../../lib/labels';
  import { resourceHasConnector } from '../../lib/resources';
  import type { ConnectionCheck, Resource } from '../../lib/api';
  import {
    resourceCategoryFor,
    resourceCategoryIcon,
    resourceEndpointFor,
    resourceFormFor
  } from './resourceCatalog';

  export let resources: Resource[] = [];
  export let selectedResourceId = '';
  export let selectedResourceIds: string[] = [];
  export let resourceConnectionChecks: Record<string, ConnectionCheck | null> =
    {};
  export let busy = false;
  export let connectionBusyResourceIds: string[] = [];
  export let scopeType: (id: string) => string;
  export let resourceScopeLabel: (resource: Resource) => string;
  export let resourceIcon: (kind: string) => string;
  export let mcpServerEndpointFor: (resource: Resource) => string = () => '';
  export let onSelect: (resource: Resource) => void = () => {};
  export let onTestConnection: (resource: Resource) => void = () => {};
  export let onEdit: (resource: Resource) => void = () => {};
  export let onDelete: (resource: Resource) => void = () => {};
  export let pendingStatuses: ReadonlyMap<string, boolean> = new Map();
  export let onToggleStatus: (resource: Resource) => void = () => {};

  const columns: ReadonlyTableColumn[] = [
    { key: 'resource', label: '资源', width: '300px' },
    { key: 'category', label: '类型', width: '75px' },
    { key: 'scope', label: '级别', width: '58px' },
    { key: 'labels', label: '标签' },
    { key: 'application', label: '引用', width: '56px' },
    {
      key: 'connection',
      label: '连接',
      width: '80px',
      className: 'resource-centered-column'
    },
    {
      key: 'status',
      label: '状态',
      width: '68px',
      className: 'resource-centered-column'
    },
    {
      key: 'actions',
      label: '操作',
      width: '64px',
      className: 'resource-centered-column'
    }
  ];

  function endpointLabel(
    resource: Resource,
    resourceCheck: ConnectionCheck | null | undefined
  ) {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return mcpServerEndpointFor(resource) || '关联 MCP';
    if (resource.kind === 'Repository')
      return (
        String(resource.config?.endpoint ?? '').trim() ||
        '尚未选择分支和 Commit ID'
      );
    if (resource.kind === 'Kubernetes') {
      const mode = String(
        resource.config?.connection_mode ??
          (resource.config?.server ? 'endpoint' : 'kubeconfig')
      ).toLowerCase();
      if (mode === 'kubeconfig')
        return (
          String(resourceCheck?.endpoint ?? '').trim() ||
          '尚未获取 Kubernetes API Server'
        );
    }
    return resourceEndpointFor(resource);
  }
</script>

<ExpandableTable
  {columns}
  rows={resources}
  rowKey={(resource) => resource.id}
  expandable
  selectable
  selectedIds={selectedResourceIds}
  canSelectRow={(resource) =>
    hasResourcePermission(resource, 'resource:delete')}
  onSelectionChange={(ids) => (selectedResourceIds = ids)}
  className="resource-expandable-table"
  fillPanel
  rowClass={(resource) =>
    `resource-catalog-row ${selectedResourceId === resource.id ? 'selected' : ''} ${resource.kind === 'MCP' ? 'mcp-resource-row' : ''} ${resource.kind === 'Docker' ? 'docker-resource-row' : ''}`}
  emptyText="没有匹配的资源。"
  onRowToggle={onSelect}
>
  <svelte:fragment slot="cell" let:row let:column>
    {@const resource = row as Resource}
    {@const resourceCheck = resourceConnectionChecks[resource.id]}
    {#if column.key === 'resource'}
      <span class="entity-summary"
        ><span class="catalog-icon"
          ><ResourceBrandIcon
            {resource}
            fallback={resourceCategoryIcon(resource.kind) ||
              resourceIcon(resource.kind)}
            size={20}
            brandOnly
            monochrome
          /></span
        ><span
          ><strong>{resource.name}</strong><small
            data-tooltip={endpointLabel(resource, resourceCheck)}
            >{endpointLabel(resource, resourceCheck)}</small
          ></span
        ></span
      >
    {:else if column.key === 'category'}
      <span class="resource-cell resource-category-cell"
        >{#if resource.kind === 'MCP'}<strong>MCP</strong><small
            >{resourceFormFor(resource)}</small
          >{:else}<strong>{resourceCategoryFor(resource)}</strong><small
            >{resourceFormFor(resource)}</small
          >{/if}</span
      >
    {:else if column.key === 'scope'}
      <span class="resource-cell resource-scope-cell"
        ><ScopeLevelBadge
          className="resource-scope-badge"
          type={scopeType(resource.scope_id) as 'platform' | 'team' | 'project'}
          label={resourceScopeLabel(resource)}
        /><small>{resourcePermissionLabel(resource)}</small></span
      >
    {:else if column.key === 'labels'}
      <TagList
        tags={labelTags(resource.labels)}
        fit
        wrap={false}
        maxWidth="180px"
        emptyText="未设置标签"
      />
    {:else if column.key === 'application'}
      <span class="resource-cell resource-application-cell"
        >{resource.application_count ?? 0}</span
      >
    {:else if column.key === 'connection'}
      <span class="resource-cell resource-connection-cell"
        ><ConnectionTest
          status={resourceCheck?.status ?? ''}
          latencyMs={resourceCheck?.latency_ms ?? 0}
          message={resourceCheck?.message ?? ''}
          checkedAt={resourceCheck?.checked_at ?? ''}
          busy={connectionBusyResourceIds.includes(resource.id)}
          disabled={busy ||
            !resourceHasConnector(resource) ||
            !hasResourcePermission(resource, 'resource:use')}
          tooltipText={resourceHasConnector(resource)
            ? ''
            : '此资源暂不支持连接测试'}
          onTest={() => onTestConnection(resource)}
        /></span
      >
    {:else if column.key === 'status'}
      <Switch
        checked={pendingStatuses.get(resource.id) ??
          resource.status === 'active'}
        pending={pendingStatuses.has(resource.id)}
        disabled={busy || !hasResourcePermission(resource, 'resource:update')}
        ariaLabel={resource.status === 'active' ? '停用资源' : '启用资源'}
        tooltip={resource.status === 'active' ? '停用资源' : '启用资源'}
        on:change={() => onToggleStatus(resource)}
      />
    {:else if column.key === 'actions'}
      <span class="resource-row-actions" aria-label="资源操作"
        ><button
          class="icon-button edit-action"
          type="button"
          on:click|stopPropagation={() => onEdit(resource)}
          disabled={busy || !hasResourcePermission(resource, 'resource:update')}
          data-tooltip={hasResourcePermission(resource, 'resource:update')
            ? '编辑资源'
            : '无编辑权限'}
          aria-label="编辑资源"><Pencil size={15} aria-hidden="true" /></button
        ><button
          class="icon-button delete-action"
          type="button"
          on:click|stopPropagation={() => onDelete(resource)}
          disabled={busy || !hasResourcePermission(resource, 'resource:delete')}
          data-tooltip={hasResourcePermission(resource, 'resource:delete')
            ? '删除资源'
            : '无删除权限'}
          aria-label="删除资源"><Trash2 size={15} aria-hidden="true" /></button
        ></span
      >
    {/if}
  </svelte:fragment>
  <svelte:fragment slot="details" let:row>
    {@const resource = row as Resource}
    {@const resourceCheck = resourceConnectionChecks[resource.id]}
    <slot name="details" {resource} {resourceCheck}></slot>
  </svelte:fragment>
</ExpandableTable>
