<script lang="ts">
  import { onDestroy } from 'svelte';
  import { RefreshCw } from 'lucide-svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import { api, type KnowledgeIndexState } from '../../lib/api';
  import {
    resourceCategoryFor,
    resourceSubtypeFor,
    connectorCapabilityName as capabilityName
  } from './resourceCatalog';
  import {
    describeResourceError,
    updateResourceRecord,
    schemaSecret
  } from './resourceActions';
  import { formatLabels, parseLabels } from '../../lib/labels';
  import { buildResourceSchemaConfig } from './resourceWorkflow';
  import ResourceBasicEditFields from './ResourceBasicEditFields.svelte';
  import ResourceSchemaFields from './ResourceSchemaFields.svelte';
  import { resourceSupportsEndpointTimeout } from '../../lib/resources';
  import ResourceConnectionStatus from './ResourceConnectionStatus.svelte';
  import ResourceConfigPreview from './ResourceConfigPreview.svelte';
  import ResourceRelationsSection from './ResourceRelationsSection.svelte';
  import type {
    ConnectionCheck,
    Resource,
    ResourceSchema
  } from '../../lib/api';
  export let selectedResource: Resource;
  export let selectedSchema: ResourceSchema | null = null;

  export let selectedResourceCanDelete = false;
  export let selectedResourceHasConnector = false;
  export let selectedResourceCanUpdate = false;
  export let busy = false;
  export let resourceActionBusy = false;
  export let connectionBusy = false;
  export let connectionCheck: ConnectionCheck | null = null;
  export let resources: Resource[] = [];
  export let onSaved: (resource: Resource) => void;
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;
  export let onClose: () => void;
  export let formatDate: (value: string) => string;
  export let scopeName: (id: string) => string;
  let editScopeId = selectedResource.scope_id;
  export let scopeOptions: Array<{ id: string; type: string; name: string }> =
    [];
  export let onDelete: () => void = () => {};
  export let onTestConnection: () => void = () => {};
  let editResourceName = selectedResource.name;
  let editResourceLabels = formatLabels(selectedResource.labels);
  let editResourceConfig = JSON.stringify(selectedResource.config, null, 2);
  let resourceConfigValues = Object.fromEntries(
    Object.entries(selectedResource.config).map(([key, value]) => [
      key,
      Array.isArray(value) ? JSON.stringify(value, null, 2) : String(value)
    ])
  );
  let editResourceSensitiveValues: Record<string, string> = {};
  let knowledgeSubtype = resourceSubtypeFor(selectedResource);
  let knowledgeMCPResourceID = selectedResource.agent_ref ?? '';
  let genericTimeoutSeconds = Number(
    selectedResource.config.timeout_seconds ?? 60
  );
  let saving = false;
  async function onUpdate() {
    if (saving || busy || !selectedResourceCanUpdate) return;
    saving = true;
    try {
      const config = buildResourceSchemaConfig(
        selectedSchema,
        resourceConfigValues,
        editResourceConfig
      );
      if (resourceSupportsEndpointTimeout(selectedResource.kind))
        config.timeout_seconds = genericTimeoutSeconds;
      const credential = schemaSecret(
        selectedSchema,
        editResourceSensitiveValues
      );
      const saved = await updateResourceRecord(selectedResource.id, {
        scope_id: editScopeId,
        name: editResourceName.trim(),
        labels: parseLabels(editResourceLabels),
        config,
        subtype: knowledgeSubtype,
        ...(selectedResource.kind === 'KnowledgeBase'
          ? {
              agent_ref:
                knowledgeSubtype === 'Agent' ? knowledgeMCPResourceID : null
            }
          : {}),
        ...(credential ? { credential } : {})
      });
      onSaved(saved);
      onNotice(`资源“${saved.name}”已更新`);
      if (!disposed) onClose();
    } catch (error) {
      onError(describeResourceError(error, '更新资源失败'));
    } finally {
      saving = false;
    }
  }
  let disposed = false;
  let knowledgeIndex: KnowledgeIndexState | null = null;
  let knowledgeIndexError = '';
  $: knowledgeMCPOptions = resources
    .filter((resource) => resource.kind === 'MCP')
    .map((resource) => ({
      value: resource.id,
      label: resource.name,
      icon: 'lucide:Waypoints'
    }));
  let knowledgeIndexBusy = false;
  let loadedKnowledgeBaseID = '';
  let indexPollTimer: ReturnType<typeof setTimeout> | null = null;

  onDestroy(() => {
    disposed = true;
    if (indexPollTimer) clearTimeout(indexPollTimer);
  });

  $: if (selectedResource?.kind !== 'KnowledgeBase') {
    loadedKnowledgeBaseID = '';
    knowledgeIndex = null;
    if (indexPollTimer) clearTimeout(indexPollTimer);
  } else if (selectedResource.id !== loadedKnowledgeBaseID) {
    loadedKnowledgeBaseID = selectedResource.id;
    knowledgeIndex = null;
    knowledgeIndexError = '';
    if (indexPollTimer) clearTimeout(indexPollTimer);
    void refreshKnowledgeIndex(selectedResource.id);
  }

  async function refreshKnowledgeIndex(id: string) {
    knowledgeIndexError = '';
    try {
      const result = await api.knowledgeIndex(id);
      if (!disposed && selectedResource?.id === id) {
        knowledgeIndex = result;
        if (result.status === 'pending' || result.status === 'indexing') {
          if (indexPollTimer) clearTimeout(indexPollTimer);
          indexPollTimer = setTimeout(
            () => void refreshKnowledgeIndex(id),
            2500
          );
        }
      }
    } catch (error) {
      if (!disposed && selectedResource?.id === id)
        knowledgeIndexError =
          error instanceof Error ? error.message : '读取索引状态失败';
    }
  }

  async function rebuildKnowledgeIndex() {
    if (!selectedResource || knowledgeIndexBusy) return;
    const id = selectedResource.id;
    knowledgeIndexBusy = true;
    knowledgeIndexError = '';
    try {
      knowledgeIndex = await api.rebuildKnowledgeIndex(id);
      if (disposed) return;
      if (indexPollTimer) clearTimeout(indexPollTimer);
      indexPollTimer = setTimeout(() => void refreshKnowledgeIndex(id), 1500);
    } catch (error) {
      knowledgeIndexError =
        error instanceof Error ? error.message : '提交索引任务失败';
    } finally {
      knowledgeIndexBusy = false;
    }
  }

  function indexStatusLabel(status?: KnowledgeIndexState['status']) {
    switch (status) {
      case 'pending':
        return '等待处理';
      case 'indexing':
        return '正在构建';
      case 'ready':
        return '可检索';
      case 'failed':
        return '失败';
      default:
        return '读取中';
    }
  }
</script>

<section class="panel detail-panel open">
  <div class="panel-heading">
    <div>
      <p class="eyebrow">RESOURCE DETAIL</p>
      <h2 class="resource-editor-title">
        <span>编辑资源</span>
        {#if resourceCategoryFor(selectedResource) && resourceSubtypeFor(selectedResource)}
          <small
            >{resourceCategoryFor(selectedResource)} · {resourceSubtypeFor(
              selectedResource
            )}</small
          >
        {/if}
      </h2>
      <p class="resource-editor-name">{selectedResource.name}</p>
      <p class="muted">
        {selectedResource.kind} · {scopeName(selectedResource.scope_id)}
      </p>
    </div>
    <button
      class="danger-button"
      on:click={onDelete}
      disabled={busy || resourceActionBusy || !selectedResourceCanDelete}
      data-tooltip={selectedResourceCanDelete ? '删除资源' : '继承资源仅可查看'}
      >删除</button
    >
  </div>
  <div class="detail-meta">
    <span>Schema v{selectedResource.schema_version}</span>
    <span>更新于 {formatDate(selectedResource.updated_at)}</span>
  </div>
  {#if selectedResource.kind === 'KnowledgeBase'}
    <section class="knowledge-index" aria-live="polite">
      <div>
        <strong
          >{selectedResource.config?.source_type === 'dify'
            ? '外部知识库'
            : '本地索引状态'}</strong
        >
        <span
          >{selectedResource.config?.source_type === 'dify'
            ? '由 Dify 管理'
            : indexStatusLabel(knowledgeIndex?.status)}</span
        >
        {#if knowledgeIndex && selectedResource.config?.source_type !== 'dify'}
          <small
            >{knowledgeIndex.document_count} 个文档 · {knowledgeIndex.chunk_count}
            个片段</small
          >
        {/if}
        {#if knowledgeIndex?.error}
          <small class="knowledge-index-error">{knowledgeIndex.error}</small>
        {/if}
        {#if knowledgeIndexError}<small class="knowledge-index-error"
            >{knowledgeIndexError}</small
          >{/if}
      </div>
      {#if selectedResource.config?.source_type !== 'dify'}<button
          type="button"
          class="secondary knowledge-index-action"
          on:click={rebuildKnowledgeIndex}
          disabled={knowledgeIndexBusy || busy || !selectedResourceCanUpdate}
          aria-label="重建知识库索引"
          data-tooltip="重建知识库索引"><RefreshCw size={15} />重建</button
        >{/if}
    </section>
  {/if}
  {#if selectedResourceHasConnector}
    <ResourceConnectionStatus
      check={connectionCheck}
      {busy}
      {connectionBusy}
      {capabilityName}
      onTest={onTestConnection}
    />
  {/if}
  <form class="stack-form editor-form" on:submit|preventDefault={onUpdate}>
    <ResourceBasicEditFields
      resource={selectedResource}
      bind:name={editResourceName}
      bind:labels={editResourceLabels}
      bind:knowledgeSubtype
      onKnowledgeSubtype={(subtype) => {
        knowledgeSubtype = subtype;
        if (subtype === 'Direct') knowledgeMCPResourceID = '';
      }}
      scopeId={editScopeId}
      {scopeOptions}
      onSelectScope={(id) => (editScopeId = id)}
    />
    {#if selectedResource.kind === 'KnowledgeBase' && knowledgeSubtype === 'Agent'}
      <FormField label="知识检索 MCP 服务" required>
        <DropdownSelect
          bind:value={knowledgeMCPResourceID}
          options={knowledgeMCPOptions}
          placeholder="选择 MCP 服务"
          ariaLabel="知识检索 MCP 服务"
        />
      </FormField>
    {/if}
    <ResourceSchemaFields
      schema={selectedSchema}
      bind:values={resourceConfigValues}
      bind:sensitiveValues={editResourceSensitiveValues}
      bind:rawConfig={editResourceConfig}
      bind:timeoutSeconds={genericTimeoutSeconds}
      showTimeout={resourceSupportsEndpointTimeout(selectedResource.kind)}
      editMode
      credentialConfigured={Boolean(selectedResource.credential_configured)}
      isRequired={(key) =>
        selectedSchema?.schema.required?.includes(key) ?? false}
    />
    <button type="button" class="secondary" disabled={saving} on:click={onClose}
      >取消</button
    >
    <button
      class="secondary"
      disabled={busy || saving || !selectedResourceCanUpdate}
      data-tooltip={selectedResourceCanUpdate
        ? '保存资源修改'
        : '继承资源仅可查看'}>保存</button
    >
  </form>
  <ResourceConfigPreview resource={selectedResource} schema={selectedSchema} />
  <ResourceRelationsSection
    resource={selectedResource}
    {resources}
    {busy}
    {onNotice}
    {onError}
  />
</section>

<style>
  .knowledge-index {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 12px 0;
    border-bottom: 1px solid var(--theme-border);
  }

  .knowledge-index > div {
    display: grid;
    grid-template-columns: auto auto;
    gap: 4px 10px;
    align-items: baseline;
  }

  .knowledge-index small {
    grid-column: 1 / -1;
    color: var(--theme-fg-muted);
  }

  .knowledge-index .knowledge-index-error {
    color: var(--theme-danger);
  }

  .knowledge-index-action {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    flex: 0 0 auto;
  }
</style>
