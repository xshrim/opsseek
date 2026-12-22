<script lang="ts">
  import { onDestroy } from 'svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import FormField from '../../components/FormField.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import ResourceBasicConfigStep from './ResourceBasicConfigStep.svelte';
  import ResourceWorkflowPanel from './ResourceWorkflowPanel.svelte';
  import ResourceSchemaFields from './ResourceSchemaFields.svelte';
  import DatabaseSteps from './DatabaseSteps.svelte';
  import ConnectorSteps from './ConnectorSteps.svelte';
  import ManagedSteps from './ManagedSteps.svelte';
  import RepositoryWorkflowEditor from './RepositoryWorkflowEditor.svelte';
  import McpConnectionFields from './McpConnectionFields.svelte';
  import McpReviewStep from './McpReviewStep.svelte';
  import type { Resource, ResourceSchema } from '../../lib/api';
  import { formatLabels, parseLabels } from '../../lib/labels';
  import { resourceSupportsEndpointTimeout } from '../../lib/resources';
  import {
    resourceEditorFor,
    type ResourceEditor,
    type EditorGroup
  } from './resourceEditorRegistry';
  import {
    resourceCategoryOptions,
    resourceSchemaForSelection
  } from './resourceCatalog';
  import { buildResourceSchemaConfig } from './resourceWorkflow';
  import { repositoryConfigurationError } from './repositoryWorkflow';
  import { mcpHeadersError, mcpHeaderCount } from './mcpWorkflow';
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
  export let scopeName: (id: string) => string;
  export let scopeType: (id: string) => string;
  export let activeMessage = '';
  export let activeMessageTone: 'error' | 'success' = 'success';
  export let onNotice: (message: string) => void;
  export let onError: (message: string) => void;
  export let onCancel: () => void;
  export let onUploaded: (resource: Resource) => void;
  export let onSaved: (resource: Resource, nested: boolean) => void;

  let category = initial.category;
  let form =
    initial.form || resourceCategoryOptions[initial.category]?.[0] || '';
  let scopeId = initial.scopeId;
  let resourceName = initial.resource?.name ?? '';
  let labels = formatLabels(initial.resource?.labels);
  let resourceAddStep = 1;
  let resourceTypeSelectionAttempted = false;
  let resourceBasicConfigurationAttempted = false;
  let editor: ResourceEditor | undefined = resourceEditorFor(category)?.({
    resource: initial.resource,
    form
  });
  let parent: {
    editor: EditorGroup<'managed'>;
    scopeId: string;
    category: string;
    form: string;
    resourceName: string;
    labels: string;
  } | null = null;
  let resourceConfigValues: Record<string, string> = {};
  let resourceSensitiveValues: Record<string, string> = {};
  let resourceConfig = '{}';
  let genericTimeoutSeconds = 60;
  let knowledgeMCPResourceID = '';
  let generation = 0;
  let disposed = false;
  onDestroy(() => {
    generation++;
    disposed = true;
  });

  $: editing = Boolean(editor?.state.editingResourceId);
  $: createSchema = resourceSchemaForSelection(schemas, category, form);
  $: resourceKind = editor?.kind ?? createSchema?.kind ?? category;
  $: if (resourceKind === 'KnowledgeBase' && !resourceConfigValues.source_type)
    resourceConfigValues = { ...resourceConfigValues, source_type: 'local' };
  $: mcpServers = resources
    .filter((r) => r.kind === 'MCP')
    .sort((a, b) => a.name.localeCompare(b.name));
  $: basicComplete = Boolean(
    category && form && resourceName.trim() && scopeId
  );
  $: configurationComplete = Boolean(
    resourceAddStep > 1 && editor?.valid(mcpServers)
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
  const scopeLabels: Record<string, string> = {
    platform: '平台',
    team: '团队',
    project: '项目'
  };
  $: scopeSummary = `${scopeLabels[scopeType(scopeId)] ?? '当前级别'} · ${scopeName(scopeId) || '平台'}`;
  $: savedCredential = Boolean(initial.resource?.credential_configured);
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
    category = nextCategory;
    form = nextForm || resourceCategoryOptions[nextCategory]?.[0] || '';
    editor = resourceEditorFor(category)?.({ form });
    resourceConfigValues = {};
    resourceSensitiveValues = {};
    resourceConfig = '{}';
    genericTimeoutSeconds = 60;
    knowledgeMCPResourceID = '';
    if (editor?.group !== 'mcp') parent = null;
  }
  function addMCP() {
    if (editor?.group !== 'managed') return;
    parent = { editor, scopeId, category, form, resourceName, labels };
    selectType('MCP', resourceCategoryOptions.MCP[0]);
    resourceName = labels = '';
    selectStep(1);
  }
  function restoreParent(id?: string) {
    if (!parent) return;
    const previous = parent;
    parent = null;
    ({ scopeId, category, form, resourceName, labels } = previous);
    if (id) previous.editor.state.mcpResourceId = id;
    previous.editor.state.draftTest = null;
    editor = previous.editor;
    selectStep(2);
  }
  function cancel() {
    if (busy) return;
    if (parent) restoreParent();
    else onCancel();
  }
  function selectStep(step: number) {
    if (busy || uploading) return;
    if (step === 3) {
      if (resourceAddStep === 2) confirmResourceWorkflow();
      return;
    }
    generation++;
    resourceTypeSelectionAttempted =
      resourceBasicConfigurationAttempted = false;
    resourceAddStep = step;
  }
  async function review(current: ResourceEditor) {
    const token = ++generation;
    resourceAddStep = 3;
    if (!current.check) return;
    current.state.draftTest = { busy: true };
    editor = current;
    try {
      const result = await current.check();
      if (token === generation && editor === current)
        editor.state.draftTest = result;
    } catch (error) {
      if (token === generation && editor === current)
        editor.state.draftTest = {
          error: describeResourceError(error, current.kind + ' 连接测试失败')
        };
    }
  }
  function confirmResourceWorkflow(status: 'active' | 'disabled' = 'active') {
    if (busy || uploading) return;
    if (resourceAddStep === 1) {
      resourceTypeSelectionAttempted =
        resourceBasicConfigurationAttempted = true;
      if (basicComplete) selectStep(2);
      return;
    }
    if (editor) {
      if (!editor.valid(mcpServers)) {
        editor.state.configurationAttempted = true;
        if (editor.group === 'repository')
          editor.state.workflowError = repositoryConfigurationError(
            editor.state,
            form
          );
        resourceAddStep = 2;
        return;
      }
      if (resourceAddStep === 2) {
        void review(editor);
        return;
      }
    }
    void save(status);
  }
  async function save(status: 'active' | 'disabled') {
    busy = true;
    onError('');
    const nested = Boolean(parent);
    const updating = editing;
    const create = (body: Record<string, unknown>) =>
      createResourceRecord({ ...body, status });
    try {
      if (editor?.group === 'repository') editor.state.workflowError = '';
      const saved = editor
        ? await editor.save(metadata, { create, update: updateResourceRecord })
        : await create(schemaBody());
      if (disposed) return;
      busy = false;
      onSaved(saved, nested);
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
    const config = buildResourceSchemaConfig(
      createSchema,
      resourceConfigValues,
      resourceConfig
    );
    if (resourceSupportsEndpointTimeout(resourceKind))
      config.timeout_seconds = genericTimeoutSeconds;
    const credential = schemaSecret(createSchema, resourceSensitiveValues);
    return {
      kind: resourceKind,
      scope_id: scopeId,
      form,
      name: metadata.name,
      labels: metadata.labels,
      config,
      ...(credential ? { credential } : {}),
      ...(resourceKind === 'KnowledgeBase'
        ? { agent_ref: form === 'Agent' ? knowledgeMCPResourceID : null }
        : {})
    };
  }
  function resourceSchemaConfigurationComplete() {
    if (resourceKind === 'KnowledgeBase') {
      const sourceType = resourceConfigValues.source_type || 'local';
      if (form === 'Agent' && !knowledgeMCPResourceID) return false;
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
          (form === 'Agent' || resourceSensitiveValues.api_key?.trim())
        );
    }
    if (!createSchema?.schema.required?.length) return true;
    return createSchema.schema.required.every((key) => {
      const field = createSchema?.schema.properties?.[key];
      const value = field?.sensitive
        ? resourceSensitiveValues[key]
        : resourceConfigValues[key];
      return Boolean(String(value ?? '').trim());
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
  backLabel={resourceAddStep > 1 ? '上一步' : ''}
  confirmLabel={resourceAddStep === 1 || (resourceAddStep === 2 && editor)
    ? '下一步'
    : editing
      ? '保存'
      : '创建'}
  busyLabel={editing ? '保存中…' : '创建中…'}
  confirmDisabled={uploading || (resourceAddStep === 3 && !scopeId)}
  {busy}
  backDisabled={uploading}
  message={repositoryError || activeMessage}
  messageTone={repositoryError ? 'error' : activeMessageTone}
  onCancel={cancel}
  onBack={() => selectStep(resourceAddStep - 1)}
  onConfirm={() => confirmResourceWorkflow()}
>
  <svelte:fragment slot="actions">
    {#if !editing && resourceAddStep === 3}
      <button
        class="secondary"
        type="button"
        disabled={busy}
        on:click={() => confirmResourceWorkflow('disabled')}>暂存</button
      >
    {/if}
  </svelte:fragment>
  <ResourceWorkflowPanel
    step={resourceAddStep}
    kind={resourceKind}
    {form}
    hasReviewStep={Boolean(editor)}
    {configurationComplete}
    basicConfigurationComplete={basicComplete}
    onSelectStep={selectStep}
  >
    {#if resourceAddStep === 1}
      <ResourceBasicConfigStep
        bind:category
        bind:form
        bind:name={resourceName}
        bind:labels
        {scopeId}
        {scopeOptions}
        categoryOptions={resourceCategoryOptions}
        formOptions={resourceCategoryOptions[category] ?? []}
        bind:typeSelectionAttempted={resourceTypeSelectionAttempted}
        basicConfigurationAttempted={resourceBasicConfigurationAttempted}
        {editing}
        onSelectCategory={(value) => selectType(value, '')}
        onSelectForm={(value) => selectType(category, value)}
        onSelectScope={(value) => (scopeId = value)}
      />
    {:else if editor?.group === 'database'}
      <DatabaseSteps
        bind:editor
        {resourceAddStep}
        {resourceName}
        {mcpServers}
        {savedCredential}
        confirmResourceWorkflow={() => confirmResourceWorkflow()}
      />
    {:else if editor?.group === 'connector'}
      <ConnectorSteps
        bind:editor
        {resourceAddStep}
        {resourceName}
        {mcpServers}
        {savedCredential}
        confirmResourceWorkflow={() => confirmResourceWorkflow()}
      />
    {:else if editor?.group === 'managed'}
      <ManagedSteps
        bind:editor
        {resourceAddStep}
        {resourceName}
        {mcpServers}
        {savedCredential}
        confirmResourceWorkflow={() => confirmResourceWorkflow()}
        {form}
        {scopeSummary}
        labelsConfigured={Boolean(labels.trim())}
        onAddMCP={addMCP}
      />
    {:else if editor?.group === 'repository'}
      <RepositoryWorkflowEditor
        bind:state={editor.state}
        {metadata}
        {scopeSummary}
        review={resourceAddStep === 3}
        {onUploaded}
        {onNotice}
      />
    {:else if editor?.group === 'mcp' && resourceAddStep === 2}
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
    {:else if editor?.group === 'mcp' && resourceAddStep === 3}
      <McpReviewStep
        transport={editor.state.transport}
        url={editor.state.url}
        tokenConfigured={Boolean(editor.state.token.trim())}
        headerCount={mcpHeaderCount(editor.state)}
        toolAllowlist={editor.state.toolAllowlist}
        timeoutSeconds={editor.state.timeoutSeconds}
        maxResponseBytes={editor.state.maxResponseBytes}
        testStatus={editor.state.draftTest?.result?.status ?? ''}
        testError={editor.state.draftTest?.error ?? ''}
        toolCount={editor.state.draftTest?.result?.tools.length ?? 0}
        latency={editor.state.draftTest?.result?.latency_ms}
      />
    {:else}
      <form
        id="resource-create-form"
        class="stack-form resource-create-form"
        on:submit|preventDefault={() => confirmResourceWorkflow()}
      >
        <ResourceSchemaFields
          schema={createSchema}
          showTimeout={resourceSupportsEndpointTimeout(resourceKind)}
          bind:timeoutSeconds={genericTimeoutSeconds}
          bind:values={resourceConfigValues}
          bind:sensitiveValues={resourceSensitiveValues}
          bind:rawConfig={resourceConfig}
          isRequired={(key) =>
            createSchema?.schema.required?.includes(key) ?? false}
          configurationAttempted={resourceBasicConfigurationAttempted}
        />
        {#if resourceKind === 'KnowledgeBase' && form === 'Agent'}
          <FormField label="知识检索 MCP 服务" required>
            <DropdownSelect
              bind:value={knowledgeMCPResourceID}
              options={mcpServers.map((item) => ({
                value: item.id,
                label: item.name,
                icon: 'lucide:Waypoints'
              }))}
              placeholder="选择 MCP 服务"
              ariaLabel="知识检索 MCP 服务"
            />
          </FormField>
        {/if}
      </form>
    {/if}
  </ResourceWorkflowPanel>
</ModalDialog>
