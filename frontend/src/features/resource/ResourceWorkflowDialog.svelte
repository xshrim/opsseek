<script lang="ts">
  import { Plus, Trash2 } from 'lucide-svelte';
  import type { ResourceDraftTestState } from './resourceDrafts';
  import { onDestroy, tick } from 'svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import McpServerSelect from './McpServerSelect.svelte';
  import ResourceBasicConfigStep from './ResourceBasicConfigStep.svelte';
  import KnowledgeBaseFields from './KnowledgeBaseFields.svelte';
  import ArtifactConnectionStep from './ArtifactConnectionStep.svelte';
  import KnowledgeIndexStatus from './KnowledgeIndexStatus.svelte';
  import ResourceRelationsSection from './ResourceRelationsSection.svelte';
  import ResourceConfigPreview from './ResourceConfigPreview.svelte';
  import { changedFields, configChanges } from '../../lib/changes';
  import DatabaseFields from './DatabaseFields.svelte';
  import ConnectorFields from './ConnectorFields.svelte';
  import ManagedFields from './ManagedFields.svelte';
  import RepositoryWorkflowEditor from './RepositoryWorkflowEditor.svelte';
  import McpConnectionFields from './McpConnectionFields.svelte';
  import { api } from '../../lib/api';
  import type { Resource, ResourceSchema } from '../../lib/api';
  import { formatLabels, parseLabels } from '../../lib/labels';
  import { resourceSupportsEndpointTimeout } from '../../lib/resources';
  import {
    resourceEditorFor,
    type ResourceEditor
  } from './resourceEditorRegistry';
  import {
    resourceCategoryOptions,
    resourceCategoryFor,
    resourceSchemaForSelection
  } from './resourceCatalog';
  import {
    visibleSchemaFields,
    buildResourceSchemaConfig,
    resourceConfigTitle,
    artifactURLSupportsTLS,
    dockerTLSValueForSave,
    normalizeHTTPAddress
  } from './resourceWorkflow';
  import {
    publishBundle,
    repositoryConfigurationError,
    repositoryProbeError
  } from './repositoryWorkflow';
  import { mcpHeadersError } from './mcpWorkflow';
  import {
    createResourceRecord,
    updateResourceRecord,
    schemaSecret,
    describeResourceError
  } from './resourceActions';

  export let initial: {
    category: string;
    form: string;
    scopeId: string;
    resource?: Resource;
  };
  export let resources: Resource[];
  export let schemas: ResourceSchema[];
  export let busy = false;
  export let workflowOnly = false;
  export let workflowPositionTarget = '';
  export let resourceCreateScopeOptions: Array<{
    id: string;
    type: string;
    name: string;
  }>;
  export let resourceUpdateScopeOptions: typeof resourceCreateScopeOptions;
  export let activeMessage = '';
  export let activeMessageTone: 'error' | 'success' = 'success';
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;
  export let onCancel: () => void;
  export let onSaved: (
    resource: Resource,
    nested: boolean,
    checkConnection: boolean
  ) => void;

  let category = initial.category;
  let form =
    initial.form || resourceCategoryOptions[initial.category]?.[0] || '';
  let scopeId = initial.scopeId;
  let resourceName = initial.resource?.name ?? '';
  let labels = formatLabels(initial.resource?.labels);
  let resourceTypeSelectionAttempted = false;
  let resourceBasicConfigurationAttempted = false;
  let editor: ResourceEditor | undefined = resourceEditorFor(category)?.({
    resource: initial.resource,
    form
  });
  let parent: {
    editor: ResourceEditor | undefined;
    attempted: boolean;
    scopeId: string;
    category: string;
    form: string;
    resourceName: string;
    labels: string;
  } | null = null;
  const original = initial.resource;
  let resourceConfigValues: Record<string, string> = Object.fromEntries(
    Object.entries(original?.config ?? {}).map(([key, value]) => [
      key,
      typeof value === 'object' ? JSON.stringify(value, null, 2) : String(value)
    ])
  );
  let resourceSensitiveValues: Record<string, string> = {};
  let resourceConfig = JSON.stringify(original?.config ?? {}, null, 2);
  let genericTimeoutSeconds = Number(original?.config.timeout_seconds ?? 60);
  let schemaMcpId = original?.agent_ref ?? '';
  let artifactTLSCA = '';
  let artifactTLSCert = '';
  let artifactTLSKey = '';
  let artifactSkipTLSVerify = Boolean(original?.config?.tls_insecure);
  let advanced = false;
  let generation = 0;
  let disposed = false;
  onDestroy(() => {
    generation++;
    disposed = true;
  });

  $: editing = Boolean(original && !parent);
  $: createSchema = resourceSchemaForSelection(schemas, category, form);
  $: resourceKind = editor?.kind ?? createSchema?.kind ?? category;
  $: isKnowledgeBase = resourceKind === 'KnowledgeBase';
  $: isArtifact = resourceKind === 'Artifact';
  $: if (editor && resourceCategoryFor({ kind: editor.kind }) !== category)
    editor = resourceEditorFor(category)?.({ form });
  $: if (isKnowledgeBase && !resourceConfigValues.source_type)
    resourceConfigValues = { ...resourceConfigValues, source_type: 'local' };
  $: mcpServers = resources
    .filter((r) => r.kind === 'MCP')
    .sort((a, b) => a.name.localeCompare(b.name));
  $: isAgent = form === 'Agent';
  $: expanded =
    editor?.group === 'managed' ? editor.state.connectionOverride : advanced;
  $: basicComplete = Boolean(
    category && form && resourceName.trim() && scopeId
  );
  $: metadata = {
    name: resourceName.trim(),
    labels: parseLabels(labels),
    scopeId,
    form
  };
  $: repositoryError =
    editor?.group === 'repository'
      ? editor.state.workflowError || editor.state.previewMessage
      : '';
  $: uploading = editor?.group === 'repository' && editor.state.bundleUploading;
  $: savedCredential = Boolean(
    editing &&
    original?.credential_configured &&
    (!isKnowledgeBase ||
      (original.config.source_type === resourceConfigValues.source_type &&
        original.config.base_url === resourceConfigValues.base_url?.trim()))
  );
  $: scopeOptions = editing
    ? resourceUpdateScopeOptions
    : resourceCreateScopeOptions;
  $: if (
    !editing &&
    scopeId &&
    !scopeOptions.some((scope) => scope.id === scopeId)
  )
    scopeId = '';

  function selectType(nextCategory: string, nextForm: string) {
    const selectedForm =
      nextForm || resourceCategoryOptions[nextCategory]?.[0] || '';
    category = nextCategory;
    form = selectedForm;
    editor = resourceEditorFor(nextCategory)?.({ form: selectedForm });
    if (parent) return;
    advanced = false;
    resourceConfigValues = {};
    resourceSensitiveValues = {};
    resourceConfig = '{}';
    genericTimeoutSeconds = 60;
    schemaMcpId = '';
    artifactTLSCA = '';
    artifactTLSCert = '';
    artifactTLSKey = '';
    artifactSkipTLSVerify = false;
  }
  function toggleAdvanced() {
    if (editor?.group === 'managed')
      editor.state.connectionOverride = !editor.state.connectionOverride;
    else advanced = !advanced;
  }
  function addMCP() {
    parent = {
      editor,
      scopeId,
      category,
      form,
      resourceName,
      labels,
      attempted: resourceBasicConfigurationAttempted
    };
    resourceBasicConfigurationAttempted = false;
    selectType('MCP', resourceCategoryOptions.MCP[0]);
    resourceName = labels = '';
    generation++;
  }
  function restoreParent(id?: string) {
    if (!parent) return;
    ({
      scopeId,
      category,
      form,
      resourceName,
      labels,
      editor,
      attempted: resourceBasicConfigurationAttempted
    } = parent);
    parent = null;
    if (editor && 'mcpResourceId' in editor.state) {
      if (id) editor.state.mcpResourceId = id;
      editor.state.draftTest = null;
    } else if (id) schemaMcpId = id;
    generation++;
  }
  function cancel() {
    if (busy) return;
    if (parent) restoreParent();
    else onCancel();
  }
  let formRoot: HTMLDivElement;
  async function showInvalid() {
    await tick();
    const field = formRoot.querySelector<HTMLElement>(
      '[aria-invalid=true],.invalid input,.invalid button'
    );
    field?.scrollIntoView?.({ block: 'nearest' });
    field?.focus();
  }
  let schemaResult: ResourceDraftTestState | null = null;
  $: if (
    !editor &&
    [
      scopeId,
      form,
      schemaMcpId,
      resourceConfigValues,
      resourceSensitiveValues,
      artifactTLSCA,
      artifactTLSCert,
      artifactTLSKey,
      artifactSkipTLSVerify
    ].length
  )
    schemaResult = null;
  async function checkSchema() {
    const local =
      isKnowledgeBase && resourceConfigValues.source_type === 'local';
    const discovery = local && isAgent && !editing;
    const valid = local
      ? isAgent
        ? !!schemaMcpId
        : resourceConfigValues.embedding_model?.trim() &&
          resourceConfigValues.embedding_provider_id?.trim()
      : resourceSchemaConfigurationComplete();
    if (!valid || !scopeId) {
      resourceBasicConfigurationAttempted = true;
      schemaResult = {
        error: !scopeId
          ? '请选择资源级别'
          : isAgent && !schemaMcpId
            ? '请选择关联 MCP'
            : '请补全必填连接配置'
      };
      await showInvalid();
      return;
    }
    const id = ++generation;
    schemaResult = { busy: true };
    try {
      const body = local
        ? {
            form,
            scope_id: scopeId,
            agent_ref: isAgent ? schemaMcpId : undefined,
            config: {
              source_type: 'local',
              embedding_model: resourceConfigValues.embedding_model,
              embedding_provider_id: resourceConfigValues.embedding_provider_id
            }
          }
        : schemaBody();
      const result = await api.testResourceDraft(
        resourceKind,
        editing ? (original?.id ?? '') : '',
        body
      );
      if (id === generation && schemaResult?.busy)
        schemaResult = {
          status: result.status,
          error: result.message,
          latency: result.latency_ms,
          discoveryOnly: discovery
        };
    } catch (error) {
      if (id === generation && schemaResult?.busy)
        schemaResult = { error: describeResourceError(error, '连接测试失败') };
    }
  }
  $: check = editor ? editor.state.draftTest : schemaResult;
  $: checkMessage = connectionMessage(check);
  function connectionMessage(result: ResourceDraftTestState | null) {
    if (!result || result.busy) return '';
    if (result.status !== 'succeeded')
      return (
        result.error?.trim() ||
        result.message?.trim() ||
        '连接失败，服务未返回异常原因'
      );
    const ms = result.latency;
    return `${result.discoveryOnly ? 'MCP 连接正常，检索工具可用' : '连接正常'} · ${ms !== undefined && ms >= 1000 ? ms / 1000 + 's' : ms + 'ms'}`;
  }
  async function testConnection(current: ResourceEditor) {
    if (current.state.draftTest?.busy || busy) return;
    const reason =
      current.group === 'repository'
        ? repositoryProbeError(current.state, form, scopeId)
        : current.valid(mcpServers)
          ? ''
          : '请补全必填项并检查连接配置';
    if (reason) {
      current.state.configurationAttempted = true;
      current.state.draftTest = { error: reason };
      editor = current;
      void showInvalid();
      return;
    }
    const token = ++generation;
    current.state.draftTest = { busy: true };
    editor = current;
    const started = performance.now();
    let result: ResourceDraftTestState;
    try {
      result = await current.check(metadata);
      if (result.status === 'succeeded' && result.latency == null)
        result.latency = Math.round(performance.now() - started);
    } catch (error) {
      result = {
        error: describeResourceError(error, current.kind + ' 连接测试失败')
      };
    }
    if (
      token === generation &&
      editor === current &&
      current.state.draftTest?.busy
    )
      editor.state.draftTest = result;
  }
  function connectionDraft(current: ResourceEditor | undefined) {
    if (!current) return {};
    const { configurationAttempted, draftTest, ...fields } = current.state;
    if (current.group === 'repository') {
      const {
        url,
        username,
        password,
        selectedBranch,
        selectedCommit,
        draftId,
        defaultBranch,
        bundleFile
      } = current.state;
      return {
        url,
        username,
        password,
        selectedBranch,
        selectedCommit,
        draftId,
        defaultBranch,
        bundleFile
      };
    }
    return fields;
  }
  let lastScope = scopeId;
  const initialConnection = structuredClone(connectionDraft(editor));
  let lastConnection = initialConnection;
  $: if (editor) {
    const current = connectionDraft(editor);
    if (
      lastScope !== scopeId ||
      Object.keys(changedFields(lastConnection, current)).length
    ) {
      lastScope = scopeId;
      lastConnection = structuredClone(current);
      if (editor.state.draftTest) editor.state.draftTest = null;
    }
  }
  const initialSchema = JSON.stringify([
    resourceConfigValues,
    resourceSensitiveValues,
    resourceConfig,
    genericTimeoutSeconds,
    schemaMcpId,
    artifactTLSCA,
    artifactTLSCert,
    artifactTLSKey,
    artifactSkipTLSVerify
  ]);
  $: connectionChanged =
    !editing ||
    (editor
      ? Object.keys(changedFields(initialConnection, connectionDraft(editor)))
          .length > 0
      : initialSchema !==
        JSON.stringify([
          resourceConfigValues,
          resourceSensitiveValues,
          resourceConfig,
          genericTimeoutSeconds,
          schemaMcpId,
          artifactTLSCA,
          artifactTLSCert,
          artifactTLSKey,
          artifactSkipTLSVerify
        ]));
  $: metadataChanges = changedFields(original ?? {}, {
    name: metadata.name,
    scope_id: scopeId,
    labels: metadata.labels
  });
  $: unchanged =
    editing && !connectionChanged && !Object.keys(metadataChanges).length;
  function confirmResourceWorkflow(status: 'active' | 'disabled' = 'active') {
    if (busy || uploading || unchanged) return;
    resourceTypeSelectionAttempted = resourceBasicConfigurationAttempted = true;
    if (editor && connectionChanged) editor.state.configurationAttempted = true;
    if (
      !basicComplete ||
      (editor && connectionChanged && !editor.valid(mcpServers))
    ) {
      if (editor?.group === 'repository')
        editor.state.workflowError = repositoryConfigurationError(
          editor.state,
          form
        );
      void showInvalid();
      return;
    }
    void save(status);
  }
  async function update(id: string, body: Record<string, unknown>) {
    const baseline =
      editor?.group === 'repository' ? editor.state.existingResource : original;
    if (!baseline) return updateResourceRecord(id, body);
    const { config, ...fields } = body;
    const patch = changedFields(baseline, fields);
    if (
      editor?.group === 'managed' &&
      isAgent &&
      !editor.state.connectionOverride &&
      baseline.credential_configured
    )
      patch.credential = null;
    if (!patch.agent_ref && !baseline.agent_ref) delete patch.agent_ref;
    if (config) {
      const next: Record<string, unknown> =
        editor?.group === 'repository' ? { ...baseline.config } : {};
      if (!editor) {
        const keys = createSchema?.schema.properties
          ? Object.keys(createSchema.schema.properties)
          : Object.keys(next);
        for (const key of keys) delete next[key];
      }
      const changes = configChanges(baseline.config, {
        ...next,
        ...(config as Record<string, unknown>)
      });
      if (Object.keys(changes).length) patch.config = changes;
    }
    return Object.keys(patch).length
      ? updateResourceRecord(id, patch)
      : baseline;
  }
  async function save(status: 'active' | 'disabled') {
    busy = true;
    onError('');
    const nested = Boolean(parent);
    const updating = editing;
    const create = (body: Record<string, unknown>) =>
      createResourceRecord({ ...body, status });
    try {
      if (editor?.group === 'repository') {
        editor.state.workflowError = '';
        if (editor.state.draftId)
          await publishBundle(editor.state, {
            name: metadata.name,
            scope_id: scopeId,
            labels: metadata.labels,
            status
          });
      }
      const saved =
        updating && original && !connectionChanged
          ? await updateResourceRecord(original.id, metadataChanges)
          : editor
            ? await editor.save(metadata, { create, update })
            : updating && original
              ? await update(original.id, schemaBody())
              : await create(schemaBody());
      if (disposed) return;
      busy = false;
      onSaved(saved, nested, status === 'active');
      if (nested) restoreParent(saved.id);
      onNotice(
        nested
          ? `MCP“${saved.name}”已创建，已返回原资源配置`
          : `${saved.kind} 资源“${saved.name}”${updating ? '已更新' : '已创建'}`
      );
    } catch (error) {
      const message = describeResourceError(error, '保存资源失败');
      if (editor?.group === 'repository') editor.state.workflowError = message;
      else onError(message);
    } finally {
      busy = false;
    }
  }
  function schemaBody() {
    if (!resourceSchemaConfigurationComplete()) {
      resourceBasicConfigurationAttempted = true;
      throw new Error('请填写所有必填配置项。');
    }
    const config = isArtifact
      ? {
          url: normalizeHTTPAddress(resourceConfigValues.url ?? ''),
          provider: resourceConfigValues.provider?.trim() ?? '',
          namespace: resourceConfigValues.namespace?.trim() ?? '',
          ...(artifactURLSupportsTLS(resourceConfigValues.url ?? '')
            ? { tls_insecure: artifactSkipTLSVerify }
            : {})
        }
      : buildResourceSchemaConfig(
          createSchema,
          resourceConfigValues,
          resourceConfig
        );
    if (resourceSupportsEndpointTimeout(resourceKind))
      config.timeout_seconds = genericTimeoutSeconds;
    const sensitive = isArtifact
      ? {
          username: resourceSensitiveValues.username ?? '',
          password: resourceSensitiveValues.password ?? '',
          token: resourceSensitiveValues.token ?? '',
          ...(artifactURLSupportsTLS(resourceConfigValues.url ?? '')
            ? {
                tls_ca: artifactTLSCA.trim()
                  ? dockerTLSValueForSave(artifactTLSCA)
                  : '',
                tls_cert: artifactTLSCert.trim()
                  ? dockerTLSValueForSave(artifactTLSCert)
                  : '',
                tls_key: artifactTLSKey.trim()
                  ? dockerTLSValueForSave(artifactTLSKey)
                  : ''
              }
            : {})
        }
      : Object.fromEntries(
          visibleSchemaFields(createSchema, resourceConfigValues).map(
            ([key]) => [key, resourceSensitiveValues[key] ?? '']
          )
        );
    const credential = schemaSecret(createSchema, sensitive);
    return {
      kind: resourceKind,
      scope_id: scopeId,
      form,
      name: metadata.name,
      labels: metadata.labels,
      config,
      ...(credential ? { credential } : {}),
      ...(isAgent ? { agent_ref: schemaMcpId } : {})
    };
  }
  function resourceSchemaConfigurationComplete() {
    if (!isKnowledgeBase && !isArtifact) return false;
    if (isArtifact && Boolean(artifactTLSCert) !== Boolean(artifactTLSKey))
      return false;
    if (isAgent && !schemaMcpId) return false;
    if (isArtifact)
      return Boolean(
        resourceConfigValues.url?.trim() &&
        resourceConfigValues.provider?.trim() &&
        resourceConfigValues.namespace?.trim()
      );
    if (resourceKind === 'KnowledgeBase') {
      const sourceType = resourceConfigValues.source_type || 'local';
      if (sourceType === 'local')
        return Boolean(
          resourceConfigValues.embedding_provider_id?.trim() &&
          resourceConfigValues.embedding_model?.trim() &&
          resourceConfigValues.documents?.trim()
        );
      if (sourceType === 'dify')
        return Boolean(
          resourceConfigValues.base_url?.trim() &&
          resourceConfigValues.dataset_id?.trim() &&
          (form === 'Agent' ||
            savedCredential ||
            resourceSensitiveValues.api_key?.trim())
        );
    }
    if (!createSchema?.schema.required?.length) return true;
    return createSchema.schema.required.every((key) => {
      const field = createSchema?.schema.properties?.[key];
      const value = field?.sensitive
        ? resourceSensitiveValues[key]
        : resourceConfigValues[key];
      return Boolean(
        (field?.sensitive && savedCredential) || String(value ?? '').trim()
      );
    });
  }
</script>

<ModalDialog
  title={editing ? '编辑资源' : '新增资源'}
  coverage={workflowOnly
    ? workflowPositionTarget
      ? 'target'
      : 'page'
    : 'target'}
  inertTarget={workflowOnly
    ? workflowPositionTarget
    : '.resource-catalog-panel'}
  maskTarget={workflowOnly ? workflowPositionTarget : ''}
  positionTarget={workflowOnly
    ? workflowPositionTarget
    : '.resource-catalog-panel'}
  widthTargetRatio={workflowOnly ? (workflowPositionTarget ? 1 : 0) : 0.9}
  stretchTarget={workflowOnly && Boolean(workflowPositionTarget)}
  description={editing
    ? '修改资源的连接配置、凭据和属性。'
    : '配置资源范围、连接信息和访问凭据。'}
  size="wide"
  dialogClass="resource-workflow-dialog"
  contentInset={false}
  autoHeight
  confirmLabel={editing ? '保存' : '创建'}
  busyLabel={editing ? '保存中…' : '创建中…'}
  confirmDisabled={uploading || unchanged}
  {busy}
  message={repositoryError || activeMessage}
  messageTone={repositoryError ? 'error' : activeMessageTone}
  onCancel={cancel}
  onConfirm={() => confirmResourceWorkflow()}
>
  <svelte:fragment slot="actions">
    {#if !editing && !parent && editor}
      <button
        class="secondary"
        type="button"
        disabled={busy || uploading}
        on:click={() => confirmResourceWorkflow('disabled')}>暂存</button
      >
    {/if}
  </svelte:fragment>
  <div class="resource-add-workflow" bind:this={formRoot}>
    <section class="resource-add-content type-selection-content">
      <div class="resource-section-heading"><h3>基础配置</h3></div>
      <ResourceBasicConfigStep
        bind:category
        bind:form
        bind:name={resourceName}
        bind:labels
        {scopeId}
        {scopeOptions}
        formOptions={resourceCategoryOptions[category] ?? []}
        bind:typeSelectionAttempted={resourceTypeSelectionAttempted}
        basicConfigurationAttempted={resourceBasicConfigurationAttempted}
        {editing}
        lockCategory={Boolean(parent)}
        onSelectCategory={(value) => selectType(value, '')}
        onSelectForm={(value) => selectType(category, value)}
        onSelectScope={(value) => (scopeId = value)}
      />
    </section>
    {#if category && form}
      <section class="resource-add-content resource-configuration">
        <div class="resource-section-heading">
          <h3>{resourceConfigTitle(resourceKind, form)}</h3>
          <output
            class="resource-check-result"
            class:failed={check?.status !== 'succeeded'}
            data-tooltip={checkMessage || undefined}
            aria-live="polite">{checkMessage}</output
          >
          <button
            class="primary modal-action"
            type="button"
            disabled={busy || check?.busy}
            on:click={() => (editor ? testConnection(editor) : checkSchema())}
            >{check?.busy ? '测试中…' : '连接测试'}</button
          >
        </div>
        {#if isKnowledgeBase}
          <div class="resource-config-mode" role="group" aria-label="知识来源">
            {#each [['local', 'Local 知识库', '由平台托管文档并建立向量索引。'], ['dify', 'Dify 知识库', '连接 Dify 数据集，检索已有文档。']] as [source, title, description]}
              <button
                type="button"
                class:active={resourceConfigValues.source_type === source}
                aria-pressed={resourceConfigValues.source_type === source}
                on:click={() => (resourceConfigValues.source_type = source)}
              >
                <strong>{title}</strong><small>{description}</small>
              </button>
            {/each}
          </div>
        {/if}
        {#if isAgent}
          {@const onAdd = resourceCreateScopeOptions.length
            ? addMCP
            : undefined}
          {#if editor && 'mcpResourceId' in editor.state}
            <McpServerSelect
              bind:value={editor.state.mcpResourceId}
              resources={mcpServers}
              invalid={editor.state.configurationAttempted &&
                !editor.state.mcpResourceId}
              labelNote={editor.kind === 'Host'
                ? '未指定目标时，MCP Agent 使用 HOST_MCP_* 环境变量；未配置时采集 Agent 所在主机。'
                : ''}
              {onAdd}
              expanded={editor.kind === 'Nginx' ||
              editor.kind === 'TongHttpServer'
                ? undefined
                : expanded}
              onToggle={toggleAdvanced}
            />
            {#if editor.kind === 'Nginx' || editor.kind === 'TongHttpServer'}
              {@const proxy = editor.state}
              {#each proxy.replicas as ref, i}
                <div class="proxy-node">
                  <McpServerSelect
                    bind:value={proxy.replicas[i]}
                    resources={mcpServers}
                    label={'副本 ' + (i + 2) + ' MCP'}
                    invalid={proxy.configurationAttempted &&
                      (!ref ||
                        ref === proxy.mcpResourceId ||
                        proxy.replicas.indexOf(ref) !== i)}
                  />
                  <button
                    type="button"
                    data-tooltip="移除副本"
                    aria-label={'移除副本 ' + (i + 2)}
                    on:click={() => {
                      proxy.replicas.splice(i, 1);
                      editor = editor;
                    }}><Trash2 size={14} /></button
                  >
                </div>
              {/each}
              {#if proxy.replicas.length < 15}<button
                  class="add-replica"
                  type="button"
                  on:click={() => {
                    proxy.replicas.push('');
                    editor = editor;
                  }}><Plus size={14} />添加副本</button
                >{/if}
            {/if}
          {:else}
            <McpServerSelect
              bind:value={schemaMcpId}
              resources={mcpServers}
              invalid={resourceBasicConfigurationAttempted && !schemaMcpId}
              {onAdd}
            />
          {/if}
        {/if}
        {#if editor?.group === 'database' || editor?.group === 'connector' || editor?.group === 'managed'}
          {#if !isAgent || expanded}
            {#if editor.group === 'database'}
              <DatabaseFields bind:editor {savedCredential} />
            {:else if editor.group === 'connector'}
              <ConnectorFields
                bind:editor
                credentialConfigured={savedCredential}
              />
            {:else}
              <ManagedFields bind:editor {savedCredential} />
            {/if}
          {/if}
        {:else if editor?.group === 'repository'}
          <RepositoryWorkflowEditor bind:state={editor.state} {metadata} />
        {:else if editor?.group === 'mcp'}
          <form
            id="resource-create-form"
            class="stack-form resource-create-form"
            on:submit|preventDefault={() => confirmResourceWorkflow()}
          >
            <McpConnectionFields
              bind:url={editor.state.url}
              bind:token={editor.state.token}
              bind:requestHeaders={editor.state.requestHeaders}
              bind:toolAllowlist={editor.state.toolAllowlist}
              bind:timeoutSeconds={editor.state.timeoutSeconds}
              bind:maxResponseBytes={editor.state.maxResponseBytes}
              bind:tlsCA={editor.state.tlsCA}
              bind:tlsCert={editor.state.tlsCert}
              bind:tlsKey={editor.state.tlsKey}
              bind:skipTLSVerify={editor.state.tlsSkipVerify}
              configurationAttempted={editor.state.configurationAttempted}
              headersError={editor.state.configurationAttempted
                ? mcpHeadersError(editor.state)
                : ''}
            />
          </form>
        {:else}
          <form
            id="resource-create-form"
            class="stack-form resource-create-form"
            on:submit|preventDefault={() => confirmResourceWorkflow()}
          >
            {#if isKnowledgeBase}
              <KnowledgeBaseFields
                bind:values={resourceConfigValues}
                bind:apiKey={resourceSensitiveValues.api_key}
                credentialConfigured={savedCredential}
                {isAgent}
                attempted={resourceBasicConfigurationAttempted}
                methods={createSchema?.schema.properties?.search_method?.enum ??
                  []}
              />
            {:else if isArtifact}
              <ArtifactConnectionStep
                bind:values={resourceConfigValues}
                bind:sensitiveValues={resourceSensitiveValues}
                bind:caBase64={artifactTLSCA}
                bind:certBase64={artifactTLSCert}
                bind:keyBase64={artifactTLSKey}
                bind:skipTLSVerify={artifactSkipTLSVerify}
                credentialConfigured={savedCredential}
                configurationAttempted={resourceBasicConfigurationAttempted}
              />
            {:else}
              <span role="alert">该类型尚未配置资源编辑器。</span>
            {/if}
          </form>
        {/if}
        {#if editing && original && !editor}
          {#if isKnowledgeBase}
            {#if resourceConfigValues.source_type === 'local' && original.config.source_type !== 'dify'}
              <KnowledgeIndexStatus selectedResource={original} {busy} />
            {/if}
          {:else}
            <ResourceConfigPreview resource={original} schema={createSchema} />
          {/if}
          <ResourceRelationsSection
            resource={original}
            {resources}
            {busy}
            {onNotice}
            {onError}
          />
        {/if}
      </section>
    {/if}
  </div>
</ModalDialog>

<style>
  .proxy-node {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: 10px;
    align-items: center;
  }
  .proxy-node button,
  .add-replica {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    color: var(--theme-action);
    cursor: pointer;
    background: none;
    border: 0;
  }
</style>
