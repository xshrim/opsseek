<script lang="ts">
  import { freeSearchQuery } from '../../components/searchInput';
  import { onDestroy, onMount } from 'svelte';
  import { Plus, RefreshCw, Trash2 } from 'lucide-svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import ResourceCatalogRail from './ResourceCatalogRail.svelte';
  import ResourceCatalogList from './ResourceCatalogList.svelte';
  import ResourceCatalogDetails from './ResourceCatalogDetails.svelte';
  import ResourceDetailPanel from './ResourceDetailPanel.svelte';
  import ResourceWorkflowDialog from './ResourceWorkflowDialog.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import { resourceHasConnector } from '../../lib/resources';
  import { hasResourcePermission } from '../access/accessUtils';
  import {
    removeResource,
    removeResources,
    testResourceConnector,
    updateResourceRecord,
    describeResourceError as describeError
  } from './resourceActions';
  import { loadResourceConnection, prependMCPSnapshot } from './resourceData';
  import {
    resourceCategoryFor,
    resourceEndpointFor,
    resourceFormFor
  } from './resourceCatalog';
  import { resourceEditorFor } from './resourceEditorRegistry';
  import {
    api,
    type ConnectionCheck,
    type MCPSnapshot,
    type Resource,
    type ApplicationReference,
    type ResourceSchema
  } from '../../lib/api';
  import type { ApplicationResourceCreationRequest } from '../project/projectTypes';

  export let workflowOnly = false;
  export let workflowRequest: ApplicationResourceCreationRequest | null = null;
  export let workflowPositionTarget = '';
  export let onWorkflowComplete: (
    requestId: string,
    resource: Resource | null
  ) => void = () => {};
  export let selectedResourceId = '';
  export let initialResourceName = '';
  export let resourceConnectionChecks: Record<string, ConnectionCheck | null> =
    {};
  export let operationSnapshots: Record<string, MCPSnapshot[]> = {};
  export let busy = false;
  export let connectionBusy = false;
  export let resourceCreateScopeOptions: Array<{
    id: string;
    type: string;
    name: string;
  }> = [];
  export let resourceUpdateScopeOptions: Array<{
    id: string;
    type: string;
    name: string;
  }> = [];
  export let onSelectResourceScope: (scopeId: string) => void = () => {};
  export let onWorkspaceReload: () => void | Promise<void> = () => {};
  export let scopeType: (id: string) => string;
  export let formatDate: (value: string) => string;
  export let resourceIcon: (kind: string) => string;
  export let selectedScopeId = '';
  export let scopeName: (id: string) => string;
  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void = () => {};
  export let resources: Resource[] = [];
  export let schemas: ResourceSchema[] = [];
  export let childSurfaceActive = false;
  let applicationReferences: Record<string, ApplicationReference[]> = {};
  let connectionBusyResourceIds: string[] = [];
  export let activeMessage = '';
  export let activeMessageTone: 'success' | 'error' = 'success';
  let resourceActionBusy = false;
  let selectedResourceIds: string[] = [];
  let resourceDeleteTargets: Resource[] = [];

  let resourceRefreshBusy = false;
  let handledWorkflowRequestId = '';
  let session: {
    category: string;
    form: string;
    scopeId: string;
    resource?: Resource;
  } | null = null;
  let detailId = '';
  let detailRequest: AbortController | undefined;
  $: selectedResource =
    serverResourceItems.find((item) => item.id === selectedResourceId) ??
    resources.find((item) => item.id === selectedResourceId);
  $: selectedResourceHasConnector = Boolean(
    selectedResource &&
    hasResourcePermission(selectedResource, 'resource:use') &&
    resourceHasConnector(selectedResource)
  );
  $: connectionCheck = resourceConnectionChecks[selectedResourceId] ?? null;
  $: childSurfaceActive = Boolean(session || detailId);
  $: if (detailId && selectedResourceId !== detailId) detailId = '';
  $: if (workflowRequest && workflowRequest.id !== handledWorkflowRequestId) {
    handledWorkflowRequestId = workflowRequest.id;
    onSelectResourceScope(workflowRequest.scopeId);
    session = {
      category: workflowRequest.kind,
      form: 'Direct',
      scopeId: workflowRequest.scopeId
    };
  }
  onMount(() => {
    if (selectedResourceId && !workflowOnly)
      void loadResourceDetails(selectedResourceId);
  });
  onDestroy(() => {
    detailRequest?.abort();
    resourceRequestGeneration++;
  });

  function openCreate() {
    detailId = '';
    session = {
      category: resourceCategory === '全部' ? '' : resourceCategory,
      form: resourceForm === '全部' ? '' : resourceForm,
      scopeId: selectedScopeId
    };
  }
  function editScopeOptions(
    resource: Resource | undefined,
    options: typeof resourceUpdateScopeOptions
  ) {
    if (!resource || options.some((scope) => scope.id === resource.scope_id))
      return options;
    const id = resource.scope_id;
    return [{ id, type: scopeType(id), name: scopeName(id) }, ...options];
  }
  function openResourceEditor(resource: Resource) {
    if (!hasResourcePermission(resource, 'resource:update')) return;
    selectedResourceId = resource.id;
    if (!resourceEditorFor(resource.kind)) {
      detailId = resource.id;
      void loadResourceDetails(resource.id);
      return;
    }
    detailId = '';
    session = {
      category: resourceCategoryFor(resource),
      form: resourceFormFor(resource),
      scopeId: resource.scope_id,
      resource
    };
  }
  function closeWorkflow(resource: Resource | null = null) {
    session = null;
    if (workflowRequest) onWorkflowComplete(workflowRequest.id, resource);
  }
  function upsertResource(saved: Resource) {
    const previous =
      serverResourceItems.find((item) => item.id === saved.id) ??
      resources.find((item) => item.id === saved.id);
    if (previous && previous.scope_id !== saved.scope_id) {
      if (!workflowOnly) void onWorkspaceReload();
    } else if (!saved.permissions && previous?.permissions) {
      saved = { ...saved, permissions: previous.permissions };
    }
    resources = resources.some((item) => item.id === saved.id)
      ? resources.map((item) => (item.id === saved.id ? saved : item))
      : [saved, ...resources];
    serverResourceItems = serverResourceItems.map((item) =>
      item.id === saved.id ? saved : item
    );
  }
  function workflowSaved(saved: Resource, nested: boolean) {
    upsertResource(saved);
    if (!nested) {
      selectedResourceId = saved.id;
      closeWorkflow(saved);
    }
    if (!workflowOnly && !nested) void loadResourceCatalogPage();
    void testResourceConnection(saved, false);
  }
  async function loadResourceDetails(id: string) {
    selectedResourceId = id;
    detailRequest?.abort();
    const request = new AbortController();
    detailRequest = request;
    void loadConnectionCheck(id, request.signal);
    try {
      const applications = await api.resourceApplications(id, request.signal);
      if (!request.signal.aborted && selectedResourceId === id)
        applicationReferences = {
          ...applicationReferences,
          [id]: applications
        };
    } catch (error) {
      if (!request.signal.aborted && selectedResourceId === id)
        onError(describeError(error, '资源应用引用加载失败'));
    }
  }
  async function toggleResourceStatus(resource: Resource) {
    if (busy || !hasResourcePermission(resource, 'resource:update')) return;
    const status = resource.status === 'active' ? 'disabled' : 'active';
    busy = true;
    try {
      upsertResource(await updateResourceRecord(resource.id, { status }));
      onNotice(status === 'active' ? '资源已启用。' : '资源已停用。');
    } catch (error) {
      onError(describeError(error, '更新资源状态失败'));
    } finally {
      busy = false;
    }
  }
  async function loadConnectionCheck(id: string, signal: AbortSignal) {
    const current =
      serverResourceItems.find((item) => item.id === id) ??
      resources.find((item) => item.id === id);
    if (!current || connectionBusyResourceIds.includes(id)) return;
    const previous = resourceConnectionChecks[id];
    try {
      const { check, snapshots } = await loadResourceConnection(
        current,
        signal
      );
      if (signal.aborted || resourceConnectionChecks[id] !== previous) return;
      if (snapshots)
        operationSnapshots = { ...operationSnapshots, [id]: snapshots };
      if (check || !previous)
        resourceConnectionChecks = { ...resourceConnectionChecks, [id]: check };
    } catch (error) {
      if (!signal.aborted && selectedResourceId === id)
        onError(describeError(error, '连接状态加载失败'));
    }
  }
  function resourceScopeLabel(resource: Resource) {
    const labels: Record<string, string> = {
      platform: '平台',
      team: '团队',
      project: '项目'
    };
    return labels[scopeType(resource.scope_id)] ?? '资源';
  }

  function mcpServerEndpointFor(resource: Resource) {
    const id = resource.agent_ref;
    if (!id) return '';
    const server = resources.find((item) => item.id === id);
    return server ? resourceEndpointFor(server) : '关联 MCP';
  }

  async function testResourceConnection(resource: Resource, notify = true) {
    if (!resourceHasConnector(resource)) return;
    if (connectionBusyResourceIds.includes(resource.id)) return;
    connectionBusyResourceIds = [...connectionBusyResourceIds, resource.id];
    connectionBusy = true;
    onError('');
    try {
      const result = await testResourceConnector(resource);
      const check = result.check;
      if (result.snapshot)
        operationSnapshots = prependMCPSnapshot(
          operationSnapshots,
          resource.id,
          result.snapshot
        );

      resourceConnectionChecks = {
        ...resourceConnectionChecks,
        [resource.id]: check
      };
      if (notify)
        onNotice(
          check.status === 'succeeded'
            ? `资源“${resource.name}”连接测试通过`
            : `资源“${resource.name}”连接测试失败`
        );
    } catch (error) {
      const message = describeError(error, '连接测试失败');
      const failedCheck: ConnectionCheck = {
        id: `connection-${resource.id}`,
        resource_id: resource.id,
        status: 'failed',
        message,
        latency_ms: 0,
        capabilities: [],
        checked_at: new Date().toISOString()
      };

      resourceConnectionChecks = {
        ...resourceConnectionChecks,
        [resource.id]: failedCheck
      };
      onError(message);
    } finally {
      connectionBusyResourceIds = connectionBusyResourceIds.filter(
        (id) => id !== resource.id
      );
      connectionBusy = connectionBusyResourceIds.length > 0;
    }
  }

  async function testSelectedResourceConnection() {
    if (selectedResource && selectedResourceHasConnector)
      await testResourceConnection(selectedResource);
  }

  async function testResourceRowConnection(resource: Resource) {
    if (!hasResourcePermission(resource, 'resource:use')) return;
    selectedResourceId = resource.id;
    await testResourceConnection(resource);
  }

  async function deleteSelectedResource(resource = selectedResource) {
    if (!resource || !hasResourcePermission(resource, 'resource:delete'))
      return;
    resourceActionBusy = true;
    onError('');
    try {
      await removeResource(resource.id);
      resources = resources.filter((item) => item.id !== resource.id);
      selectedResourceIds = selectedResourceIds.filter(
        (id) => id !== resource.id
      );
      if (selectedResourceId === resource.id) {
        selectedResourceId = '';
      }
      onNotice('资源已删除');
      await loadResourceCatalogPage();
    } catch (error) {
      onError(describeError(error, '删除资源失败'));
    } finally {
      resourceActionBusy = false;
    }
  }

  async function deleteSelectedResources(requestedIds = selectedResourceIds) {
    const ids = requestedIds.filter((id) =>
      resources.some(
        (resource) =>
          resource.id === id &&
          hasResourcePermission(resource, 'resource:delete')
      )
    );
    if (ids.length === 0) return;
    resourceActionBusy = true;
    onError('');
    try {
      await removeResources(ids);
      const removed = new Set(ids);
      resources = resources.filter((resource) => !removed.has(resource.id));
      selectedResourceIds = [];
      if (selectedResourceId && removed.has(selectedResourceId)) {
        selectedResourceId = '';
      }
      await loadResourceCatalogPage();
      onNotice(`已删除 ${ids.length} 个资源`);
    } catch (error) {
      onError(describeError(error, '批量删除资源失败'));
    } finally {
      resourceActionBusy = false;
    }
  }

  function requestResourceDelete(resource: Resource) {
    if (hasResourcePermission(resource, 'resource:delete'))
      resourceDeleteTargets = [resource];
  }

  function requestSelectedResourcesDelete() {
    resourceDeleteTargets = selectedResourceIds
      .map((id) => resources.find((resource) => resource.id === id))
      .filter((resource): resource is Resource =>
        Boolean(resource && hasResourcePermission(resource, 'resource:delete'))
      );
  }

  async function confirmResourceDelete() {
    const targets = resourceDeleteTargets;
    if (targets.length === 1) await deleteSelectedResource(targets[0]);
    else if (targets.length > 1)
      await deleteSelectedResources(targets.map((resource) => resource.id));
    resourceDeleteTargets = [];
  }

  let resourceCategory = '全部';
  let resourceForm = '全部';
  let resourceSearch = '';
  let selectedCatalogTags: string[] = [];
  let resourceFilterQuery = initialResourceName
    ? `name:"${initialResourceName.replaceAll('"', '\\"')}"`
    : '';
  let resourcePage = 1;
  $: resourcePageSize = $pageSizePreference;
  let previousResourceFilterSignature = '';
  let serverResourceItems: Resource[] = [];
  let resourceCatalogTotal = 0;
  let resourcePageLoading = false;
  let resourcePageError = '';
  let resourceRequestGeneration = 0;
  let resourceFieldValues: Record<string, string> = initialResourceName
    ? { name: initialResourceName }
    : {};
  const resourceSearchFields = [
    { key: 'name', label: '名称', placeholder: '输入资源名称' },
    { key: 'kind', label: '类型', placeholder: '输入资源类型' },
    { key: 'form', label: '资源形态', placeholder: '输入资源形态' },
    { key: 'endpoint', label: '端点', placeholder: '输入连接端点' },
    { key: 'label', label: '标签', placeholder: '输入标签或 key=value' },
    {
      key: 'level',
      label: '级别',
      values: [
        { value: 'platform', label: '平台' },
        { value: 'team', label: '团队' },
        { value: 'project', label: '项目' }
      ]
    }
  ];
  $: resourceFreeQuery = freeSearchQuery(
    resourceFilterQuery,
    resourceSearchFields
  ).toLocaleLowerCase();
  $: resourceFilterSignature = `${selectedScopeId}|${resourceCategory}|${resourceForm}|${resourceFilterQuery}|${JSON.stringify(resourceFieldValues)}`;
  $: if (resourceFilterSignature !== previousResourceFilterSignature) {
    previousResourceFilterSignature = resourceFilterSignature;
    resourcePage = 1;
  }
  $: resourcePageCount = Math.max(
    1,
    Math.ceil(resourceCatalogTotal / resourcePageSize)
  );
  $: if (resourcePage > resourcePageCount) resourcePage = resourcePageCount;
  $: resourceRequestSignature = `${resourceFilterSignature}|${resourcePage}|${resourcePageSize}`;
  let previousResourceRequestSignature = '';
  $: if (
    !workflowOnly &&
    selectedScopeId &&
    resourceRequestSignature !== previousResourceRequestSignature
  ) {
    previousResourceRequestSignature = resourceRequestSignature;
    void loadResourceCatalogPage();
  }

  async function loadResourceCatalogPage() {
    const generation = ++resourceRequestGeneration;
    const query = resourceFreeQuery;
    resourcePageLoading = true;
    resourcePageError = '';
    serverResourceItems = [];
    try {
      const result = await api.resources(
        selectedScopeId,
        resourcePage,
        resourcePageSize,
        {
          kind: resourceCategory === '全部' ? '' : resourceCategory,
          form: resourceForm === '全部' ? '' : resourceForm,
          query,
          search: resourceFieldValues
        }
      );
      if (generation !== resourceRequestGeneration) return;
      serverResourceItems = result.items;
      const currentPage = new Map(result.items.map((item) => [item.id, item]));
      resources = resources.map((item) => currentPage.get(item.id) ?? item);
      selectedResourceIds = selectedResourceIds.filter((id) => {
        const row = currentPage.get(id);
        return !row || hasResourcePermission(row, 'resource:delete');
      });
      resourceCatalogTotal = result.total ?? result.items.length;
    } catch (error) {
      if (generation === resourceRequestGeneration) {
        resourcePageError = describeError(error, '资源列表加载失败');
        onError(describeError(error, '资源列表加载失败'));
      }
    } finally {
      if (generation === resourceRequestGeneration) resourcePageLoading = false;
    }
  }
  function selectResourceCategory(category: string, form = '全部') {
    resourceCategory = category;
    resourceForm = form;
    if (
      category === '全部' &&
      initialResourceName &&
      resourceFieldValues.name === initialResourceName
    ) {
      resourceFilterQuery = '';
      resourceFieldValues = {};
    }
  }

  function toggleCatalogTag(tag: string) {
    selectedCatalogTags = selectedCatalogTags.includes(tag)
      ? selectedCatalogTags.filter((item) => item !== tag)
      : [...selectedCatalogTags, tag];
  }

  async function refreshResources() {
    if (resourceRefreshBusy) return;
    resourceRefreshBusy = true;
    try {
      await Promise.all([onWorkspaceReload(), loadResourceCatalogPage()]);
    } finally {
      resourceRefreshBusy = false;
    }
  }
</script>

<section class="resources-layout">
  {#if !workflowOnly}
    <ResourceCatalogRail
      {resources}
      category={resourceCategory}
      form={resourceForm}
      {selectedCatalogTags}
      catalogQuery={resourceSearch}
      onCatalogQuery={(value) => (resourceSearch = value)}
      onToggleCatalogTag={toggleCatalogTag}
      onSelect={selectResourceCategory}
    />
  {/if}
  <section class="resource-workspace">
    {#if !workflowOnly}
      <section class="panel resource-catalog-panel">
        <div class="resource-catalog-toolbar">
          <div class="resource-catalog-title">
            <h2>资源列表 <small>RESOURCES</small></h2>
            <small>
              {resourceCategory === '全部'
                ? `${resourceCatalogTotal} 个资源`
                : `${resourceCatalogTotal} 个 ${resourceCategory} 资源`}
            </small>
          </div>
          <div class="resource-catalog-filters">
            <SearchInput
              className="resource-filter-search"
              bind:value={resourceFilterQuery}
              fieldSearchable
              fieldOptions={resourceSearchFields}
              width="min(320px, 100%)"
              height="34px"
              ariaLabel="搜索资源"
              placeholder="搜索资源或输入 level:project"
              on:fields={(event) => (resourceFieldValues = event.detail)}
            />
            <button
              class="secondary"
              type="button"
              disabled={busy || resourceRefreshBusy}
              data-tooltip="刷新资源列表"
              aria-label="刷新资源列表"
              on:click={() => void refreshResources()}
              ><RefreshCw size={15} aria-hidden="true" />刷新</button
            >
            <button
              class="danger-button resource-delete-selected"
              type="button"
              disabled={busy ||
                resourceActionBusy ||
                selectedResourceIds.length === 0}
              on:click={requestSelectedResourcesDelete}
              ><Trash2 size={15} aria-hidden="true" />删除资源</button
            >
            <button
              class="primary resource-add-menu-trigger"
              type="button"
              on:click={openCreate}
              aria-expanded={Boolean(session)}
              ><Plus
                size={15}
                strokeWidth={2}
                aria-hidden="true"
              />新增资源</button
            >
          </div>
        </div>
        {#if resourcePageLoading}<p class="resource-page-state" role="status">
            正在加载资源…
          </p>{:else if resourcePageError}<div
            class="resource-page-state resource-page-error"
            role="alert"
          >
            <span>{resourcePageError}</span>
            <button
              class="secondary"
              type="button"
              on:click={() => void loadResourceCatalogPage()}
            >
              重试
            </button>
          </div>{:else}<ResourceCatalogList
            resources={serverResourceItems}
            {selectedResourceId}
            bind:selectedResourceIds
            {resourceConnectionChecks}
            {busy}
            {connectionBusyResourceIds}
            {scopeType}
            {resourceScopeLabel}
            {resourceIcon}
            {mcpServerEndpointFor}
            onSelect={(resource) => void loadResourceDetails(resource.id)}
            onTestConnection={(resource) =>
              void testResourceRowConnection(resource)}
            onEdit={openResourceEditor}
            onDelete={requestResourceDelete}
            onToggleStatus={toggleResourceStatus}
          >
            <svelte:fragment slot="details" let:resource let:resourceCheck>
              <ResourceCatalogDetails
                {resource}
                {resourceCheck}
                {operationSnapshots}
                {selectedResourceId}
                {connectionCheck}
                {formatDate}
                {mcpServerEndpointFor}
                applicationReferences={applicationReferences[resource.id] ?? []}
                on:resourceupdate={(event) => upsertResource(event.detail)}
              />
            </svelte:fragment>
          </ResourceCatalogList>
          <Pagination
            page={resourcePage}
            total={resourceCatalogTotal}
            onPageChange={(page) => (resourcePage = page)}
          />
        {/if}
      </section>
    {/if}
    {#if session}
      {#key session}
        <ResourceWorkflowDialog
          initial={session}
          {resources}
          {schemas}
          bind:busy
          {workflowOnly}
          {workflowPositionTarget}
          {resourceCreateScopeOptions}
          resourceUpdateScopeOptions={editScopeOptions(
            session.resource,
            resourceUpdateScopeOptions
          )}
          {scopeName}
          {scopeType}
          {activeMessage}
          {activeMessageTone}
          {onError}
          {onNotice}
          onCancel={() => closeWorkflow()}
          onUploaded={upsertResource}
          onSaved={workflowSaved}
        />
      {/key}
    {/if}
    {#if selectedResource && detailId === selectedResource.id}
      {#key detailId}
        <ResourceDetailPanel
          {selectedResource}
          selectedSchema={schemas.find(
            (schema) => schema.kind === selectedResource?.kind
          ) ?? null}
          selectedResourceCanDelete={hasResourcePermission(
            selectedResource,
            'resource:delete'
          )}
          {selectedResourceHasConnector}
          selectedResourceCanUpdate={hasResourcePermission(
            selectedResource,
            'resource:update'
          )}
          {busy}
          {resourceActionBusy}
          {connectionBusy}
          {connectionCheck}
          {resources}
          scopeOptions={editScopeOptions(
            selectedResource,
            resourceUpdateScopeOptions
          )}
          {formatDate}
          {scopeName}
          {onError}
          {onNotice}
          onSaved={(saved) => {
            upsertResource(saved);
            void loadResourceCatalogPage();
          }}
          onClose={() => (detailId = '')}
          onDelete={() =>
            selectedResource && requestResourceDelete(selectedResource)}
          onTestConnection={testSelectedResourceConnection}
        />
      {/key}
    {/if}
    {#if resourceDeleteTargets.length}
      <DeleteConfirmationDialog
        title={resourceDeleteTargets.length === 1
          ? `删除资源“${resourceDeleteTargets[0].name}”？`
          : `删除 ${resourceDeleteTargets.length} 个资源？`}
        name={resourceDeleteTargets.length === 1
          ? resourceDeleteTargets[0].name
          : `删除 ${resourceDeleteTargets.length} 个资源`}
        description={resourceDeleteTargets.length === 1
          ? '删除后资源配置和凭据将一并移除。'
          : `即将删除所选的 ${resourceDeleteTargets.length} 个资源，配置和凭据将一并移除。`}
        impact="此操作不可撤销。"
        busy={resourceActionBusy}
        onCancel={() => (resourceDeleteTargets = [])}
        onConfirm={confirmResourceDelete}
      />
    {/if}
  </section>
</section>
