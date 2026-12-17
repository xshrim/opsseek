<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import { createResourceDetailsController } from './resourceDetailsController';
  import {
    createMcpState,
    createDockerState,
    createKubernetesState,
    createHostState,
    createPostgreSQLState,
    createMySQLState,
    createOracleState,
    createOceanBaseState,
    createRedisState,
    createNacosState,
    createKafkaState,
    createRocketMQState,
    createElasticsearchState,
    createRabbitMQState,
    createNATSState,
    createMinIOState,
    createRepositoryState,
    type ResourceDraftTestState
  } from './resourceDrafts';
  import {
    kafkaBody,
    rocketMQBody,
    elasticsearchBody,
    rabbitMQBody,
    natsBody,
    minIOBody,
    redisBody,
    nacosBody
  } from './connectorResourceWorkflow';
  import * as checks from './draftConnection';
  import * as edit from './resourceEdit';
  let mcpState = createMcpState();
  let dockerState = createDockerState();
  let kubernetesState = createKubernetesState();
  let hostState = createHostState();
  let postgresqlState = createPostgreSQLState();
  let mysqlState = createMySQLState();
  let oracleState = createOracleState();
  let oceanBaseState = createOceanBaseState();
  let redisState = createRedisState();
  let nacosState = createNacosState();
  let kafkaState = createKafkaState();
  let rocketMQState = createRocketMQState();
  let elasticsearchState = createElasticsearchState();
  let rabbitMQState = createRabbitMQState();
  let natsState = createNATSState();
  let minIOState = createMinIOState();
  let repositoryState = createRepositoryState();

  import { Plus, RefreshCw, Trash2 } from 'lucide-svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import FormField from '../../components/FormField.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import ResourceCatalogRail from './ResourceCatalogRail.svelte';
  import ResourceCatalogList from './ResourceCatalogList.svelte';
  import ResourceCatalogDetails from './ResourceCatalogDetails.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import { pageSizePreference } from '../../lib/paginationPreferences';
  import ResourceWorkflowPanel from './ResourceWorkflowPanel.svelte';
  import ResourceBasicConfigStep from './ResourceBasicConfigStep.svelte';
  import McpConnectionFields from './McpConnectionFields.svelte';
  import McpReviewStep from './McpReviewStep.svelte';
  import DockerConnectionStep from './DockerConnectionStep.svelte';
  import DockerReviewStep from './DockerReviewStep.svelte';
  import KubernetesConnectionStep from './KubernetesConnectionStep.svelte';
  import KubernetesReviewStep from './KubernetesReviewStep.svelte';
  import HostConnectionStep from './HostConnectionStep.svelte';
  import HostReviewStep from './HostReviewStep.svelte';
  import DatabaseSteps from './DatabaseSteps.svelte';
  import ConnectorSteps from './ConnectorSteps.svelte';
  import RepositoryConnectionStep from './RepositoryConnectionStep.svelte';
  import FileUpload from '../../components/FileUpload.svelte';
  import RepositoryBundleGuide from './RepositoryBundleGuide.svelte';
  import RepositoryPreviewContent from './RepositoryPreviewContent.svelte';
  import RepositoryReviewStep from './RepositoryReviewStep.svelte';
  import {
    repositoryRevisionFromEndpoint,
    type RepositoryBranchRevision,
    type RepositoryPreviewEntry
  } from './repositoryPreview';
  import {
    createRepositoryPreviewController,
    type RepositoryPreviewPayload
  } from './repositoryPreviewController';
  import {
    buildDatabaseResourceBody,
    databaseConfigurationComplete as databaseDraftComplete,
    type DatabaseResourceDraft
  } from './databaseResourceWorkflow';
  import ResourceSchemaFields from './ResourceSchemaFields.svelte';
  import ResourceDetailPanel from './ResourceDetailPanel.svelte';
  import {
    resourceHasConnector,
    resourceSupportsEndpointTimeout
  } from '../../lib/resources';
  import {
    createResourceRelation,
    removeResourceRelation,
    removeResource,
    removeResources,
    testResourceConnector,
    schemaSecret,
    mcpSecret,
    dockerSecret,
    kubernetesSecret,
    hostSecret,
    testDraftMCPConnection,
    testDraftAgentResourceHealth,
    loadMCPSnapshots as loadMCPSnapshotsAction,
    createResourceRecord as createResourceRecordRequest,
    updateResourceRecord
  } from './resourceActions';
  import {
    loadResourceConnectionCheck,
    loadResourceRelations,
    prependMCPSnapshot
  } from './resourceData';
  import {
    resourceCategoryFor,
    resourceCategoryOptions,
    resourceCatalogTagsFor,
    resourceEndpointFor,
    resourceSchemaForSelection as findResourceSchemaForSelection,
    resourceSubtypeFor,
    connectorCapabilityName
  } from './resourceCatalog';
  import {
    buildResourceSchemaConfig as buildSchemaConfig,
    mcpConfigForSave as buildMCPConfig,
    mcpConfigurationValid as validateMCPConfiguration,
    mcpTransportForSubtype,
    parseMCPHeaders,
    dockerConfigForSave,
    dockerConnectionConfigurationValid,
    dockerCredentialForSave,
    dockerHostValid,
    dockerHostSupportsTLS,
    dockerTLSValueValid,
    dockerTLSValueForDisplay,
    dockerTLSValueForSave,
    type DockerAccessMode,
    type KubernetesConnectionMode,
    type HostAccessMode,
    hostConfigForSave,
    hostCredentialForSave,
    hostConnectionConfigurationValid,
    kubernetesConfigForSave,
    kubernetesCredentialForSave,
    kubernetesConfigurationValid,
    kubernetesKubeconfigText,
    parseRocketMQNameServers,
    resourceAddStepTitle,
    resourceAddStepDescription
  } from './resourceWorkflow';
  import { parseLabels } from '../../lib/labels';
  import { appURL } from '../../lib/health';
  import { repositoryBody, uploadBundle } from './repositoryWorkflow';
  import { api, request } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import type {
    ConnectionCheck,
    MCPSnapshot,
    Relation,
    Resource,
    ApplicationReference,
    ResourceSchema,
    TopologyNode
  } from '../../lib/api';
  import type { ApplicationResourceCreationRequest } from '../project/projectTypes';

  type MCPReturnContext = {
    kind: 'Docker' | 'Kubernetes' | 'Host';
    category: string;
    subtype: string;
    scopeId: string;
    name: string;
    labels: string;
    returnResourceId: string;
    docker: {
      accessMode: DockerAccessMode;
      host: string;
      timeoutSeconds: number;
      caBase64: string;
      certBase64: string;
      keyBase64: string;
      skipTLSVerify: boolean;
      mcpServerResourceId: string;
      connectionOverride: boolean;
    };
    kubernetes: {
      connectionMode: KubernetesConnectionMode;
      server: string;
      caBase64: string;
      token: string;
      certBase64: string;
      keyBase64: string;
      kubeconfig: string;
      skipTLSVerify: boolean;
      mcpServerResourceId: string;
      connectionOverride: boolean;
    };
    host: {
      accessMode: HostAccessMode;
      host: string;
      port: number;
      username: string;
      authMethod: 'password' | 'key';
      password: string;
      privateKey: string;
      passphrase: string;
      knownHosts: string;
      timeoutSeconds: number;
      mcpServerResourceId: string;
      connectionOverride: boolean;
    };
  };

  export let visibleResources: Resource[] = [];
  export let resourceScopeIDs: string[] = [];
  export let workflowOnly = false;
  export let workflowRequest: ApplicationResourceCreationRequest | null = null;
  export let workflowPositionTarget = '';
  export let onWorkflowComplete: (
    requestId: string,
    resource: Resource | null
  ) => void = () => {};
  export let selectedResourceId = '';
  export let resourceNavigationTarget: {
    id: string;
    name: string;
    token: number;
  } | null = null;
  export let resourceConnectionChecks: Record<string, ConnectionCheck | null> =
    {};
  export let operationSnapshots: Record<string, MCPSnapshot[]> = {};
  export let busy = false;
  export let connectionBusy = false;
  export let resourceCanManage: (
    resource: Resource,
    permission: string
  ) => boolean;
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
  export let resourcePermissionLabel: (resource: Resource) => string = () =>
    '可查看';
  export let onSelectResourceScope: (scopeId: string) => void = () => {};
  export let onWorkspaceReload: () => void | Promise<void> = () => {};
  export let scopeType: (id: string) => string;
  export let formatDate: (value: string) => string;
  export let resourceIcon: (kind: string) => string;
  export let selectedResource: Resource | null = null;
  export let selectedResourceCanDelete = false;
  export let selectedResourceHasConnector = false;
  export let selectedScopeId = '';
  export let selectedResourceCanUpdate = false;
  export let scopeName: (id: string) => string;
  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void = () => {};
  export let resources: Resource[] = [];
  export let schemas: ResourceSchema[] = [];
  export let childSurfaceActive = false;
  let applicationReferences: Record<string, ApplicationReference[]> = {};
  let connectionBusyResourceIds: string[] = [];
  let resourceAddMenuOpen = false;
  let handledWorkflowRequestId = '';
  let resourceRefreshBusy = false;
  let resourceEditorOpen = false;
  let resourceKind = '';
  let resourceAddStep = 1;
  let resourceAddCategory = '';
  let resourceAddSubtype = '';
  let resourceCreateScopeId = '';
  let resourceCreateStatus: 'active' | 'disabled' = 'active';
  let resourceName = '';
  let resourceLabels = '';
  let resourceConfig = '{}';
  let resourceConfigValues: Record<string, string> = {};
  let knowledgeMCPResourceID = '';
  let editKnowledgeSubtype = 'Direct';
  let resourceSensitiveValues: Record<string, string> = {};
  let editResourceName = '';
  let editResourceLabels = '';
  let editResourceScopeId = '';
  let editResourceConfig = '{}';
  let editResourceSensitiveValues: Record<string, string> = {};
  let genericTimeoutSeconds = 60;
  let editingResourceId = '';

  let resourceTypeSelectionAttempted = false;
  let resourceBasicConfigurationAttempted = false;

  const repositoryPreviewController = createRepositoryPreviewController();

  export let activeMessage = '';
  export let activeMessageTone: 'success' | 'error' = 'success';
  let selectedSchema: ResourceSchema | null = null;
  let createSchema: ResourceSchema | null = null;
  let resourceAddSubtypeOptions: string[] = [];
  let mcpServerReturnContext: MCPReturnContext | null = null;
  let connectionCheck: ConnectionCheck | null = null;
  let relations: Relation[] = [];
  let topology: TopologyNode[] = [];
  let relationTarget = '';
  let relationType = 'depends_on';

  let relationBusy = false;
  let resourceActionBusy = false;
  let selectedResourceIds: string[] = [];
  let resourceDeleteTargets: Resource[] = [];

  const capabilityName = connectorCapabilityName;
  $: selectedSchema =
    schemas.find((schema) => schema.kind === selectedResource?.kind) ?? null;
  $: createSchema =
    schemas.find((schema) => schema.kind === resourceKind) ?? null;
  $: if (
    resourceKind === 'KnowledgeBase' &&
    !resourceConfigValues.source_type
  ) {
    resourceConfigValues = { ...resourceConfigValues, source_type: 'local' };
  }
  $: resourceAddSubtypeOptions = resourceAddCategory
    ? (resourceCategoryOptions[resourceAddCategory] ?? [])
    : [];
  $: if (
    resourceAddMenuOpen &&
    !resourceWorkflowEditing() &&
    !resourceCreateScopeOptions.some(
      (scope) => scope.id === resourceCreateScopeId
    )
  ) {
    resourceCreateScopeId = resourceCreateScopeOptions.some(
      (scope) => scope.id === selectedScopeId
    )
      ? selectedScopeId
      : '';
  }
  $: dockerMCPs = resources
    .filter((resource) => resource.kind === 'MCP')
    .sort((left, right) => left.name.localeCompare(right.name));
  $: kubernetesMCPs = dockerMCPs;
  $: repositoryState.activeResourceId =
    repositoryState.bundleUploadedResourceId ||
    repositoryState.editingResourceId;
  $: repositoryState.existingResource =
    resources.find((item) => item.id === repositoryState.activeResourceId) ??
    null;
  $: repositoryState.bundleConfigured = Boolean(
    repositoryState.bundleUploadedResourceId ||
    repositoryState.existingResource?.config?.storage_key
  );
  $: repositoryState.connectionCheck = repositoryState.activeResourceId
    ? (resourceConnectionChecks[repositoryState.activeResourceId] ?? null)
    : null;
  $: childSurfaceActive = resourceAddMenuOpen || resourceEditorOpen;
  $: if (!resourceAddMenuOpen || resourceKind !== 'Repository') {
    repositoryPreviewController.cancel();
    repositoryState.revisionLoading = false;
    repositoryState.previewBusy = false;
  }
  $: if (workflowRequest && workflowRequest.id !== handledWorkflowRequestId) {
    handledWorkflowRequestId = workflowRequest.id;
    openRequestedResourceWorkflow(workflowRequest);
  }
  let reviewGeneration = 0;
  function currentReview(kind: string) {
    const generation = reviewGeneration;
    return () =>
      generation === reviewGeneration &&
      resourceAddMenuOpen &&
      resourceAddStep === 3 &&
      resourceKind === kind;
  }
  function startReview() {
    reviewGeneration++;
    resourceAddStep = 3;
    void workflow?.check?.();
  }

  onMount(() => {
    if (selectedResourceId) void loadResourceDetails(selectedResourceId);
  });

  onDestroy(() => {
    reviewGeneration++;
    resetRepositoryDraft();
    detailsController.cancel();
  });

  function resourceKindForSelection(category: string, subtype = '') {
    const schema = resourceSchemaForSelection(category, subtype);
    return schema && resourceCategoryFor(schema) === category
      ? schema.kind
      : category;
  }

  function openRequestedResourceWorkflow(
    request: ApplicationResourceCreationRequest
  ) {
    onSelectResourceScope(request.scopeId);
    selectedScopeId = request.scopeId;
    resourceCreateScopeId = resourceCreateScopeOptions.some(
      (scope) => scope.id === request.scopeId
    )
      ? request.scopeId
      : '';
    mcpServerReturnContext = null;
    editingResourceId = '';
    dockerState.editingResourceId = '';
    kubernetesState.editingResourceId = '';
    hostState.editingResourceId = '';
    resetResourceConfig();
    resetDockerDraft();
    resetKubernetesDraft();
    resetHostDraft();
    resourceName = '';
    resourceLabels = '';
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    chooseResourceAddSubtype(request.kind, 'Direct');
    resourceAddCategory = request.kind;
    resourceAddSubtype = 'Direct';
    resourceAddSubtypeOptions = resourceCategoryOptions[request.kind] ?? [
      'Direct',
      'Agent'
    ];
  }

  function completeRequestedWorkflow(resource: Resource | null = null) {
    if (workflowRequest) onWorkflowComplete(workflowRequest.id, resource);
  }

  const detailsController = createResourceDetailsController({
    selectedId: () => selectedResourceId,
    relations: loadResourceRelations,
    applications: api.resourceApplications,
    onRelations: (details) => {
      relations = details.relations;
      topology = details.topology;
    },
    onApplications: (id, applications) => {
      applicationReferences = { ...applicationReferences, [id]: applications };
    },
    onError: (error, message) => onError(describeError(error, message))
  });

  async function loadResourceDetails(id: string) {
    selectedResourceId = id;
    connectionCheck = null;
    relations = [];
    topology = [];
    await Promise.all([detailsController.load(id), loadConnectionCheck(id)]);
  }

  async function loadConnectionCheck(id: string) {
    const current = resources.find((item) => item.id === id);
    if (!current) {
      resourceConnectionChecks = { ...resourceConnectionChecks, [id]: null };
      return;
    }
    try {
      const check = await loadResourceConnectionCheck(current);
      if (
        check ||
        !Object.prototype.hasOwnProperty.call(resourceConnectionChecks, id)
      ) {
        resourceConnectionChecks = { ...resourceConnectionChecks, [id]: check };
      }
      if (selectedResourceId === id)
        connectionCheck = check ?? resourceConnectionChecks[id] ?? null;
    } catch (error) {
      if (selectedResourceId === id)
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

  function resourceSchemaForSelection(category: string, subtype: string) {
    return findResourceSchemaForSelection(schemas, category, subtype);
  }

  function resourceSchemaFieldRequired(key: string) {
    return createSchema?.schema.required?.includes(key) ?? false;
  }

  async function createResourceCredential(
    schema: ResourceSchema | null | undefined,
    values: Record<string, string>
  ) {
    return schemaSecret(schema, values);
  }

  function stageCredential(purpose: string, secret: string) {
    return secret.trim() ? { purpose, secret } : null;
  }

  function activeScopeSummary() {
    const labels: Record<string, string> = {
      platform: '平台',
      team: '团队',
      project: '项目'
    };
    const scopeId = resourceWorkflowEditing()
      ? selectedScopeId
      : resourceCreateScopeId || selectedScopeId;
    const type = scopeType(scopeId);
    return `${labels[type] ?? '当前级别'} · ${scopeName(scopeId) || '平台'}`;
  }

  function syncDockerEditor(resource: Resource) {
    const config = resource.config ?? {};
    dockerState.accessMode =
      String(resource.subtype ?? 'direct').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    dockerState.daemonType =
      config.daemon_type === 'containerd' ? 'containerd' : 'dockerd';
    dockerState.namespace = String(config.namespace ?? 'k8s.io');
    dockerState.host = String(config.host ?? '');
    dockerState.timeoutSeconds = Number(config.timeout ?? 10);
    dockerState.skipTLSVerify =
      config.skip_tls_verify === true ||
      String(config.skip_tls_verify ?? '').toLowerCase() === 'true';
    dockerState.mcpResourceId = String(resource.agent_ref ?? '');
    dockerState.agentConnectionOverride = Boolean(config.host);
    dockerState.caBase64 = '';
    dockerState.certBase64 = '';
    dockerState.keyBase64 = '';
    dockerState.credentialLoading = false;
  }

  function syncKubernetesEditor(resource: Resource) {
    const config = resource.config ?? {};
    kubernetesState.connectionMode =
      String(
        config.connection_mode ?? (config.server ? 'endpoint' : 'kubeconfig')
      ) === 'endpoint'
        ? 'endpoint'
        : 'kubeconfig';
    kubernetesState.server = String(config.server ?? '');
    kubernetesState.caBase64 = '';
    kubernetesState.certBase64 = '';
    kubernetesState.keyBase64 = '';
    kubernetesState.skipTLSVerify = config.skip_tls_verify === true;
    kubernetesState.mcpResourceId = String(resource.agent_ref ?? '');
    kubernetesState.kubeconfig = '';
    kubernetesState.token = '';
    kubernetesState.connectionOverride =
      Boolean(resource.credential_configured) ||
      Object.keys(config).some((key) => key !== 'connection_mode');
    kubernetesState.credentialLoading = false;
  }

  function syncHostEditor(resource: Resource) {
    const config = resource.config ?? {};
    hostState.accessMode =
      String(resource.subtype ?? 'direct').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    hostState.host = String(config.host ?? '');
    hostState.port = Number(config.port ?? 22);
    hostState.username = String(config.username ?? '');
    hostState.authMethod =
      String(config.auth_method ?? 'password') === 'key' ? 'key' : 'password';
    hostState.timeoutSeconds = Number(config.timeout_seconds ?? 30);
    hostState.mcpResourceId = String(resource.agent_ref ?? '');
    hostState.connectionOverride =
      Object.keys(config).length > 0 || Boolean(resource.credential_configured);
    hostState.password = '';
    hostState.privateKey = '';
    hostState.passphrase = '';
    hostState.knownHosts = '';
    hostState.credentialLoading = false;
  }

  function syncResourceEditor(resource: Resource) {
    editResourceName = resource.name;
    editResourceScopeId = resource.scope_id;
    editResourceLabels = Object.entries(resource.labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(', ');
    editResourceConfig = JSON.stringify(resource.config ?? {}, null, 2);
    if (resource.kind === 'KnowledgeBase') {
      editKnowledgeSubtype = String(resource.subtype ?? 'Direct');
      knowledgeMCPResourceID = resource.agent_ref ?? '';
    }
    resourceConfigValues = Object.fromEntries(
      Object.entries(resource.config ?? {}).map(([key, value]) => [
        key,
        Array.isArray(value) ? JSON.stringify(value, null, 2) : String(value)
      ])
    );
    editResourceSensitiveValues = {};
    genericTimeoutSeconds = Number(resource.config?.timeout_seconds ?? 60);
    if (resource.kind === 'MCP') {
      const config = resource.config ?? {};
      mcpState.transport = mcpTransportForSubtype(
        resource.subtype || String(config.subtype ?? '')
      );
      mcpState.url = String(config.url ?? '');
      mcpState.token = '';
      mcpState.requestHeaders = Object.entries(
        (config.request_headers ?? {}) as Record<string, unknown>
      )
        .map(([key, value]) => `${key}: ${String(value)}`)
        .join('\n');
      mcpState.toolAllowlist = Array.isArray(config.tool_allowlist)
        ? config.tool_allowlist.map(String).join('\n')
        : String(config.tool_allowlist ?? '');
      mcpState.timeoutSeconds = Number(config.timeout_seconds ?? 120);
      mcpState.maxResponseBytes = Number(
        config.max_response_bytes ?? 4 * 1024 * 1024
      );
      mcpState.tlsCA = '';
      mcpState.tlsCert = '';
      mcpState.tlsKey = '';
      mcpState.tlsSkipVerify = false;
      mcpState.draftTest = null;
      mcpState.configurationAttempted = false;
      // Existing MCP secrets are write-only and are not revealed on edit.
    }
  }

  function openResourceEditor(resource: Resource) {
    clearResourceWorkflowEditingState();
    selectedResourceId = resource.id;
    const kind =
      resource.kind === 'ElasticSearch' ? 'Elasticsearch' : resource.kind;
    if (!Object.hasOwn(workflows, kind)) {
      syncResourceEditor(resource);
      resourceEditorOpen = true;
      void loadResourceDetails(resource.id);
      return;
    }
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resourceCreateScopeId = resource.scope_id;
    resourceKind = kind;
    resourceAddCategory = kind === 'Elasticsearch' ? 'ElasticSearch' : kind;
    resourceAddSubtype = resourceSubtypeFor(resource);
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(', ');
    resourceAddStep = 1;
    resourceTypeSelectionAttempted =
      resourceBasicConfigurationAttempted = false;
    resourceEditorOpen = false;
    resourceAddMenuOpen = true;
    switch (kind) {
      case 'PostgreSQL':
        postgresqlState = edit.editPostgreSQL(resource);
        break;
      case 'MySQL':
        mysqlState = edit.editMySQL(resource);
        break;
      case 'Oracle':
        oracleState = edit.editOracle(resource);
        break;
      case 'OceanBase':
        oceanBaseState = edit.editOceanBase(resource);
        break;
      case 'Kafka':
        kafkaState = edit.editKafka(resource);
        break;
      case 'RocketMQ':
        rocketMQState = edit.editRocketMQ(resource);
        break;
      case 'Elasticsearch':
        elasticsearchState = edit.editElasticsearch(resource);
        break;
      case 'RabbitMQ':
        rabbitMQState = edit.editRabbitMQ(resource);
        break;
      case 'NATS':
        natsState = edit.editNATS(resource);
        break;
      case 'MinIO':
        minIOState = edit.editMinIO(resource);
        break;
      case 'TongRDS':
      case 'Redis':
        redisState = edit.editRedis(resource);
        break;
      case 'Nacos':
        nacosState = edit.editNacos(resource);
        break;
      case 'Host':
        hostState = createHostState();
        hostState.editingResourceId = resource.id;
        syncHostEditor(resource);
        break;
      case 'Docker':
        dockerState = createDockerState();
        dockerState.editingResourceId = resource.id;
        syncDockerEditor(resource);
        break;
      case 'Kubernetes':
        kubernetesState = createKubernetesState();
        kubernetesState.editingResourceId = resource.id;
        syncKubernetesEditor(resource);
        break;
      case 'MCP':
        editingResourceId = resource.id;
        mcpState = createMcpState();
        syncResourceEditor(resource);
        break;
      case 'Repository': {
        resetRepositoryDraft();
        repositoryState.editingResourceId = resource.id;
        repositoryState.url = String(resource.config?.url ?? '');
        repositoryState.username = '';
        repositoryState.password = '';
        repositoryState.defaultBranch = String(
          resource.config?.default_branch ?? 'main'
        );
        const savedRevision = repositoryRevisionFromEndpoint(
          String(resource.subtype ?? ''),
          repositoryState.url,
          String(resource.config?.endpoint ?? '')
        );
        repositoryState.selectedBranch =
          savedRevision.branch || repositoryState.defaultBranch;
        repositoryState.selectedCommit = savedRevision.commitID;

        break;
      }
    }
  }

  function captureMCPReturnContext(): MCPReturnContext | null {
    if (
      resourceKind !== 'Docker' &&
      resourceKind !== 'Kubernetes' &&
      resourceKind !== 'Host'
    )
      return null;
    return {
      kind: resourceKind,
      category: resourceAddCategory,
      subtype: resourceAddSubtype,
      scopeId: selectedScopeId,
      name: resourceName,
      labels: resourceLabels,
      returnResourceId: selectedResourceId,
      docker: {
        accessMode: dockerState.accessMode,
        host: dockerState.host,
        timeoutSeconds: dockerState.timeoutSeconds,
        caBase64: dockerState.caBase64,
        certBase64: dockerState.certBase64,
        keyBase64: dockerState.keyBase64,
        skipTLSVerify: dockerState.skipTLSVerify,
        mcpServerResourceId: dockerState.mcpResourceId,
        connectionOverride: dockerState.agentConnectionOverride
      },
      kubernetes: {
        connectionMode: kubernetesState.connectionMode,
        server: kubernetesState.server,
        caBase64: kubernetesState.caBase64,
        token: kubernetesState.token,
        certBase64: kubernetesState.certBase64,
        keyBase64: kubernetesState.keyBase64,
        kubeconfig: kubernetesState.kubeconfig,
        skipTLSVerify: kubernetesState.skipTLSVerify,
        mcpServerResourceId: kubernetesState.mcpResourceId,
        connectionOverride: kubernetesState.connectionOverride
      },
      host: {
        accessMode: hostState.accessMode,
        host: hostState.host,
        port: hostState.port,
        username: hostState.username,
        authMethod: hostState.authMethod,
        password: hostState.password,
        privateKey: hostState.privateKey,
        passphrase: hostState.passphrase,
        knownHosts: hostState.knownHosts,
        timeoutSeconds: hostState.timeoutSeconds,
        mcpServerResourceId: hostState.mcpResourceId,
        connectionOverride: hostState.connectionOverride
      }
    };
  }

  function openMCPWorkflowFromConnection() {
    const context = captureMCPReturnContext();
    if (!context) return;
    mcpServerReturnContext = context;
    chooseResourceAddSubtype(
      'MCP',
      resourceCategoryOptions.MCP?.[0] ?? 'StreamHTTP'
    );
    resourceName = '';
    resourceLabels = '';
    resourceAddStep = 1;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    resourceEditorOpen = false;
    resourceAddMenuOpen = true;
  }

  function restoreMCPReturnContext(serverId?: string) {
    const context = mcpServerReturnContext;
    if (!context) return;
    mcpServerReturnContext = null;
    selectedScopeId = context.scopeId;
    resourceKind = context.kind;
    resourceAddCategory = context.category;
    resourceAddSubtype = context.subtype;
    resourceCategory = context.category;
    resourceSubtype = context.subtype;
    resourceName = context.name;
    resourceLabels = context.labels;
    selectedResourceId = context.returnResourceId;
    editingResourceId = '';
    dockerState.editingResourceId = '';
    kubernetesState.editingResourceId = '';
    if (context.kind === 'Docker') {
      dockerState.accessMode = context.docker.accessMode;
      dockerState.host = context.docker.host;
      dockerState.timeoutSeconds = context.docker.timeoutSeconds;
      dockerState.caBase64 = context.docker.caBase64;
      dockerState.certBase64 = context.docker.certBase64;
      dockerState.keyBase64 = context.docker.keyBase64;
      dockerState.skipTLSVerify = context.docker.skipTLSVerify;
      dockerState.mcpResourceId =
        serverId || context.docker.mcpServerResourceId;
      dockerState.agentConnectionOverride = context.docker.connectionOverride;
      dockerState.configurationAttempted = false;
      dockerState.credentialLoading = false;
      dockerState.draftTestBusy = false;
      dockerState.draftTest = null;
    } else if (context.kind === 'Kubernetes') {
      kubernetesState.connectionMode = context.kubernetes.connectionMode;
      kubernetesState.server = context.kubernetes.server;
      kubernetesState.caBase64 = context.kubernetes.caBase64;
      kubernetesState.token = context.kubernetes.token;
      kubernetesState.certBase64 = context.kubernetes.certBase64;
      kubernetesState.keyBase64 = context.kubernetes.keyBase64;
      kubernetesState.kubeconfig = context.kubernetes.kubeconfig;
      kubernetesState.skipTLSVerify = context.kubernetes.skipTLSVerify;
      kubernetesState.mcpResourceId =
        serverId || context.kubernetes.mcpServerResourceId;
      kubernetesState.connectionOverride =
        context.kubernetes.connectionOverride;
      kubernetesState.configurationAttempted = false;
      kubernetesState.credentialLoading = false;
      kubernetesState.draftTestBusy = false;
      kubernetesState.draftTest = null;
    } else {
      hostState.accessMode = context.host.accessMode;
      hostState.host = context.host.host;
      hostState.port = context.host.port;
      hostState.username = context.host.username;
      hostState.authMethod = context.host.authMethod;
      hostState.password = context.host.password;
      hostState.privateKey = context.host.privateKey;
      hostState.passphrase = context.host.passphrase;
      hostState.knownHosts = context.host.knownHosts;
      hostState.timeoutSeconds = context.host.timeoutSeconds;
      hostState.mcpResourceId = serverId || context.host.mcpServerResourceId;
      hostState.connectionOverride = context.host.connectionOverride;
      hostState.configurationAttempted = false;
      hostState.credentialLoading = false;
      hostState.draftTestBusy = false;
      hostState.draftTest = null;
    }
    resourceAddStep = 2;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    resourceEditorOpen = false;
    resourceAddMenuOpen = true;
  }

  function cancelResourceWorkflow() {
    reviewGeneration++;
    if (resourceKind === 'Repository') resetRepositoryDraft();
    resourceCreateStatus = 'active';
    if (mcpServerReturnContext && resourceKind === 'MCP') {
      restoreMCPReturnContext();
      return;
    }
    mcpServerReturnContext = null;
    resourceAddMenuOpen = false;
    resourceAddStep = 1;
    clearResourceWorkflowEditingState();
    completeRequestedWorkflow();
  }

  async function createResourceRecord(body: Record<string, unknown>) {
    const status = resourceCreateStatus;
    const created = await createResourceRecordRequest({ ...body, status });
    resourceCreateStatus = 'active';
    return created;
  }

  async function toggleResourceStatus(resource: Resource) {
    const status = resource.status === 'active' ? 'disabled' : 'active';
    await runResourceAction(async () => {
      const updated = await updateResourceRecord(resource.id, { status });
      resources = resources.map((item) =>
        item.id === updated.id ? updated : item
      );
      if (selectedResourceId === updated.id) selectedResource = updated;
      onNotice(status === 'active' ? '资源已启用。' : '资源已停用。');
    });
  }

  function clearResourceWorkflowEditingState() {
    editingResourceId = '';
    dockerState.editingResourceId = '';
    kubernetesState.editingResourceId = '';
    hostState.editingResourceId = '';
    postgresqlState.editingResourceId = '';
    mysqlState.editingResourceId = '';
    oracleState.editingResourceId = '';
    oceanBaseState.editingResourceId = '';
    redisState.editingResourceId = '';
    nacosState.editingResourceId = '';
    kafkaState.editingResourceId = '';
    rocketMQState.editingResourceId = '';
    elasticsearchState.editingResourceId = '';
    rabbitMQState.editingResourceId = '';
    natsState.editingResourceId = '';
    minIOState.editingResourceId = '';
    repositoryState.editingResourceId = '';
  }

  function resourceWorkflowEditing() {
    return Boolean(
      editingResourceId ||
      dockerState.editingResourceId ||
      kubernetesState.editingResourceId ||
      hostState.editingResourceId ||
      postgresqlState.editingResourceId ||
      mysqlState.editingResourceId ||
      oracleState.editingResourceId ||
      oceanBaseState.editingResourceId ||
      redisState.editingResourceId ||
      nacosState.editingResourceId ||
      kafkaState.editingResourceId ||
      rocketMQState.editingResourceId ||
      elasticsearchState.editingResourceId ||
      rabbitMQState.editingResourceId ||
      natsState.editingResourceId ||
      minIOState.editingResourceId ||
      repositoryState.editingResourceId
    );
  }

  type Workflow = {
    valid: () => boolean;
    invalid: () => void;
    check?: () => Promise<void>;
    submit: () => Promise<void>;
  };

  function recordWorkflow(
    state: {
      editingResourceId: string;
      draftTest: ResourceDraftTestState | null;
    },
    valid: () => boolean,
    body: () => Record<string, unknown>,
    invalid: () => void,
    check: Parameters<typeof checks.runDraftCheck>[0],
    setTest: (value: ResourceDraftTestState) => void
  ): Workflow {
    return {
      valid,
      invalid,
      check: async () => {
        const kind = resourceKind;
        const generation = reviewGeneration;
        const pending = { busy: true };
        setTest(pending);
        const result = await checks.runDraftCheck(check, (error) =>
          describeError(error, kind + ' 连接测试失败')
        );
        if (
          generation === reviewGeneration &&
          state.draftTest === pending &&
          resourceKind === kind &&
          resourceAddStep === 3 &&
          resourceAddMenuOpen
        )
          setTest(result);
      },
      submit: () =>
        runResourceAction(async () => {
          const kind = resourceKind;
          const id = state.editingResourceId;
          const input = {
            name: resourceName.trim(),
            labels: parseLabels(resourceLabels),
            ...body()
          };
          const saved = id
            ? await updateWorkflowResourceRecord(id, input)
            : await createResourceRecord({
                scope_id: resourceCreateScopeId,
                kind,
                ...input
              });
          resources = id
            ? resources.map((item) => (item.id === saved.id ? saved : item))
            : [saved, ...resources];
          selectedResourceId = saved.id;
          resourceAddMenuOpen = false;
          resourceAddStep = 1;
          state.editingResourceId = '';
          onNotice(`${kind} 资源“${saved.name}”${id ? '已更新' : '已创建'}`);
        })
    };
  }

  let workflows: Record<string, Workflow>;
  $: workflows = {
    PostgreSQL: recordWorkflow(
      postgresqlState,
      postgresqlConfigurationComplete,
      () =>
        buildDatabaseResourceBody(
          postgresqlDraft(),
          resourceName.trim(),
          parseLabels(resourceLabels),
          stageCredential
        ),
      () => (postgresqlState.configurationAttempted = true),
      () => checks.checkPostgreSQL(postgresqlState, testSavedDatabaseResource),
      (value) => (postgresqlState.draftTest = value)
    ),
    MySQL: recordWorkflow(
      mysqlState,
      mysqlConfigurationComplete,
      () =>
        buildDatabaseResourceBody(
          mysqlDraft(),
          resourceName.trim(),
          parseLabels(resourceLabels),
          stageCredential
        ),
      () => (mysqlState.configurationAttempted = true),
      () => checks.checkMySQL(mysqlState, testSavedDatabaseResource),
      (value) => (mysqlState.draftTest = value)
    ),
    Oracle: recordWorkflow(
      oracleState,
      oracleConfigurationComplete,
      () =>
        buildDatabaseResourceBody(
          oracleDraft(),
          resourceName.trim(),
          parseLabels(resourceLabels),
          stageCredential
        ),
      () => (oracleState.configurationAttempted = true),
      () => checks.checkOracle(oracleState, testSavedDatabaseResource),
      (value) => (oracleState.draftTest = value)
    ),
    OceanBase: recordWorkflow(
      oceanBaseState,
      oceanBaseConfigurationComplete,
      () =>
        buildDatabaseResourceBody(
          oceanBaseDraft(),
          resourceName.trim(),
          parseLabels(resourceLabels),
          stageCredential
        ),
      () => (oceanBaseState.configurationAttempted = true),
      () => checks.checkOceanBase(oceanBaseState, testSavedDatabaseResource),
      (value) => (oceanBaseState.draftTest = value)
    ),
    Kafka: recordWorkflow(
      kafkaState,
      kafkaConfigurationComplete,
      () => kafkaBody(kafkaState),
      () => (kafkaState.configurationAttempted = true),
      () => checks.checkKafka(kafkaState),
      (value) => (kafkaState.draftTest = value)
    ),
    RocketMQ: recordWorkflow(
      rocketMQState,
      rocketMQConfigurationComplete,
      () => rocketMQBody(rocketMQState),
      () => (rocketMQState.configurationAttempted = true),
      () => checks.checkRocketMQ(rocketMQState),
      (value) => (rocketMQState.draftTest = value)
    ),
    Elasticsearch: recordWorkflow(
      elasticsearchState,
      elasticsearchConfigurationComplete,
      () => elasticsearchBody(elasticsearchState),
      () => (elasticsearchState.configurationAttempted = true),
      () => checks.checkElasticsearch(elasticsearchState),
      (value) => (elasticsearchState.draftTest = value)
    ),
    RabbitMQ: recordWorkflow(
      rabbitMQState,
      rabbitMQConfigurationComplete,
      () => rabbitMQBody(rabbitMQState),
      () => (rabbitMQState.configurationAttempted = true),
      () => checks.checkRabbitMQ(rabbitMQState),
      (value) => (rabbitMQState.draftTest = value)
    ),
    NATS: recordWorkflow(
      natsState,
      natsConfigurationComplete,
      () => natsBody(natsState),
      () => (natsState.configurationAttempted = true),
      () => checks.checkNATS(natsState),
      (value) => (natsState.draftTest = value)
    ),
    MinIO: recordWorkflow(
      minIOState,
      minIOConfigurationComplete,
      () => minIOBody(minIOState),
      () => (minIOState.configurationAttempted = true),
      () => checks.checkMinIO(minIOState),
      (value) => (minIOState.draftTest = value)
    ),
    Redis: recordWorkflow(
      redisState,
      redisConfigurationComplete,
      () => redisBody(redisState, resourceKind),
      () => (redisState.configurationAttempted = true),
      () => checks.checkRedis(redisState, resourceKind),
      (value) => (redisState.draftTest = value)
    ),
    Nacos: recordWorkflow(
      nacosState,
      nacosConfigurationComplete,
      () => nacosBody(nacosState),
      () => (nacosState.configurationAttempted = true),
      () => checks.checkNacos(nacosState),
      (value) => (nacosState.draftTest = value)
    ),
    TongRDS: recordWorkflow(
      redisState,
      redisConfigurationComplete,
      () => redisBody(redisState, resourceKind),
      () => (redisState.configurationAttempted = true),
      () => checks.checkRedis(redisState, resourceKind),
      (value) => (redisState.draftTest = value)
    ),
    Docker: {
      check: testDockerDraftConnection,
      valid: dockerConfigurationComplete,
      invalid: () => (dockerState.configurationAttempted = true),
      submit: () =>
        dockerState.editingResourceId
          ? updateDockerFromWorkflow()
          : createDockerFromWorkflow()
    },
    Kubernetes: {
      check: testKubernetesDraftConnection,
      valid: kubernetesConfigurationComplete,
      invalid: () => (kubernetesState.configurationAttempted = true),
      submit: () =>
        kubernetesState.editingResourceId
          ? updateKubernetesFromWorkflow()
          : createKubernetesFromWorkflow()
    },
    Host: {
      check: testHostDraftConnection,
      valid: hostConfigurationComplete,
      invalid: () => (hostState.configurationAttempted = true),
      submit: () =>
        hostState.editingResourceId
          ? updateHostFromWorkflow()
          : createHostFromWorkflow()
    },
    MCP: {
      check: testMCPDraftConnection,
      valid: mcpConfigurationValid,
      invalid: () => (mcpState.configurationAttempted = true),
      submit: () =>
        editingResourceId ? updateMCPFromWorkflow() : createMCPFromWorkflow()
    },
    Repository: {
      valid: repositoryConfigurationComplete,
      invalid: () => (repositoryState.configurationAttempted = true),
      submit: () => runResourceAction(saveRepositoryWorkflow)
    }
  };
  $: workflow = Object.hasOwn(workflows, resourceKind)
    ? workflows[resourceKind]
    : undefined;
  $: configurationComplete = Boolean(
    resourceAddMenuOpen && resourceAddStep > 1 && workflow?.valid()
  );

  function confirmResourceWorkflow() {
    if (busy) return;
    if (resourceAddStep === 1) return continueResourceAdd();
    if (!workflow) return void createSchemaResource();
    if (!workflow.valid()) {
      workflow.invalid();
      resourceAddStep = 2;
      return;
    }
    if (resourceAddStep === 2) {
      if (resourceKind === 'Repository')
        return void continueRepositoryWorkflow();
      startReview();
      return;
    }
    void workflow.submit();
  }

  function selectResourceAddCategory(category: string) {
    if (mcpServerReturnContext && category !== 'MCP')
      mcpServerReturnContext = null;
    resourceAddCategory = category;
    resourceAddSubtype = '';
    const firstSubtype = resourceCategoryOptions[category]?.[0] ?? '';
    resourceAddSubtypeOptions = resourceCategoryOptions[category] ?? [];
    resourceKind = resourceKindForSelection(category, firstSubtype);
    if (resourceKind === 'MCP')
      mcpState.transport = mcpTransportForSubtype(firstSubtype);
    resourceAddStep = 1;
  }

  function toggleResourceAddMenu() {
    mcpServerReturnContext = null;
    resourceAddMenuOpen = !resourceAddMenuOpen;
    resourceEditorOpen = false;
    clearResourceWorkflowEditingState();
    resourceAddStep = 1;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    if (resourceAddMenuOpen) {
      resetDrafts();
      resourceName = '';
      resourceLabels = '';
      resourceAddCategory = resourceCategory === '全部' ? '' : resourceCategory;
      resourceAddSubtype = resourceSubtype === '全部' ? '' : resourceSubtype;
      resourceKind = '';
      if (resourceAddCategory) {
        const firstSubtype =
          resourceCategoryOptions[resourceAddCategory]?.[0] ?? '';
        resourceKind = resourceKindForSelection(
          resourceAddCategory,
          resourceAddSubtype || firstSubtype
        );
      }
    }
  }

  function chooseResourceAddSubtype(
    category: string,
    subtype: string,
    resetDraft = true
  ) {
    if (mcpServerReturnContext && category !== 'MCP')
      mcpServerReturnContext = null;
    const schema = resourceSchemaForSelection(category, subtype);
    resourceAddCategory = category;
    resourceAddSubtype = subtype;
    resourceAddSubtypeOptions = resourceCategoryOptions[category] ?? [];
    resourceKind = schema?.kind ?? '';
    resourceCategory = category;
    resourceSubtype = subtype;
    if (resetDraft) resetDrafts();
    const mode = subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    switch (resourceKind) {
      case 'MCP':
        mcpState.transport = mcpTransportForSubtype(subtype);
        break;
      case 'PostgreSQL':
        postgresqlState.accessMode = mode;
        break;
      case 'MySQL':
        mysqlState.accessMode = mode;
        break;
      case 'Oracle':
        oracleState.accessMode = mode;
        break;
      case 'OceanBase':
        oceanBaseState.accessMode = mode;
        break;
      case 'Kafka':
        kafkaState.accessMode = mode;
        break;
      case 'RocketMQ':
        rocketMQState.accessMode = mode;
        break;
      case 'Elasticsearch':
        elasticsearchState.accessMode = mode;
        break;
      case 'RabbitMQ':
        rabbitMQState.accessMode = mode;
        break;
      case 'NATS':
        natsState.accessMode = mode;
        break;
      case 'MinIO':
        minIOState.accessMode = mode;
        break;
      case 'TongRDS':
      case 'Redis':
        redisState.accessMode = mode;
        break;
      case 'Nacos':
        nacosState.accessMode = mode;
        break;
      case 'Docker':
        dockerState.accessMode = mode;
        break;
      case 'Host':
        hostState.accessMode = mode;
        break;
    }
    resourceAddStep = 1;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }

  function resetDrafts() {
    resetResourceConfig();
    postgresqlState = createPostgreSQLState();
    mysqlState = createMySQLState();
    oracleState = createOracleState();
    oceanBaseState = createOceanBaseState();
    kafkaState = createKafkaState();
    rocketMQState = createRocketMQState();
    elasticsearchState = createElasticsearchState();
    rabbitMQState = createRabbitMQState();
    natsState = createNATSState();
    minIOState = createMinIOState();
    redisState = createRedisState();
    nacosState = createNacosState();
    resetDockerDraft();
    resetKubernetesDraft();
    resetHostDraft();
    resetRepositoryDraft();
  }
  function resetResourceConfig() {
    resourceConfigValues = {};
    resourceSensitiveValues = {};
    resourceConfig = '{}';
    genericTimeoutSeconds = 60;
    mcpState = createMcpState();
  }

  function resetDockerDraft() {
    dockerState = createDockerState();
  }

  function resetKubernetesDraft() {
    kubernetesState = createKubernetesState();
  }

  function resetHostDraft() {
    hostState = createHostState();
  }
  function resetRepositoryDraft() {
    repositoryPreviewController.cancel();
    repositoryState = createRepositoryState();
  }

  function mcpConfigurationValid() {
    return validateMCPConfiguration(
      mcpState.transport,
      mcpState.url,
      mcpState.requestHeaders
    );
  }

  function mcpHeadersError() {
    if (!mcpState.configurationAttempted) return '';
    try {
      parseMCPHeaders(mcpState.requestHeaders);
      return '';
    } catch (error) {
      return error instanceof Error ? error.message : '请求 Header 格式无效。';
    }
  }

  function mcpConfigForSave(): Record<string, unknown> {
    return buildMCPConfig({
      transport: mcpState.transport,
      url: mcpState.url,
      toolAllowlist: mcpState.toolAllowlist,
      timeoutSeconds: mcpState.timeoutSeconds,
      maxResponseBytes: mcpState.maxResponseBytes
    });
  }

  async function createMCPCredential() {
    const token = mcpState.token.trim();
    const headers = parseMCPHeaders(mcpState.requestHeaders);
    const tls = {
      tls_ca: mcpState.tlsCA.trim()
        ? dockerTLSValueForSave(mcpState.tlsCA)
        : '',
      tls_cert: mcpState.tlsCert.trim()
        ? dockerTLSValueForSave(mcpState.tlsCert)
        : '',
      tls_key: mcpState.tlsKey.trim()
        ? dockerTLSValueForSave(mcpState.tlsKey)
        : '',
      tls_skip_verify: mcpState.tlsSkipVerify
    };
    if (
      !selectedScopeId ||
      (!token &&
        Object.keys(headers).length === 0 &&
        !tls.tls_ca &&
        !tls.tls_cert &&
        !tls.tls_key &&
        !tls.tls_skip_verify)
    )
      return '';
    return mcpSecret(token, headers, tls);
  }

  async function saveMCPCredential(existing: Resource) {
    const headers = parseMCPHeaders(mcpState.requestHeaders);
    return mcpSecret(mcpState.token, headers, {
      tls_ca: mcpState.tlsCA.trim()
        ? dockerTLSValueForSave(mcpState.tlsCA)
        : '',
      tls_cert: mcpState.tlsCert.trim()
        ? dockerTLSValueForSave(mcpState.tlsCert)
        : '',
      tls_key: mcpState.tlsKey.trim()
        ? dockerTLSValueForSave(mcpState.tlsKey)
        : '',
      tls_skip_verify: mcpState.tlsSkipVerify
    });
  }

  async function createDockerCredential() {
    return dockerSecret(dockerCredentialForSave(dockerDraft()));
  }

  async function saveDockerCredential(existing: Resource) {
    return dockerSecret(dockerCredentialForSave(dockerDraft()));
  }

  function mcpHeaderCount() {
    try {
      return Object.keys(parseMCPHeaders(mcpState.requestHeaders)).length;
    } catch {
      return 0;
    }
  }

  async function testMCPDraftConnection() {
    const current = currentReview('MCP');
    mcpState.draftTestBusy = true;
    mcpState.draftTest = {};
    try {
      if (!mcpConfigurationValid())
        throw new Error('请填写有效的 Server 地址和请求 Header。');
      const result = await testDraftMCPConnection({
        transport: mcpState.transport,
        url: mcpState.url.trim(),
        token: mcpState.token.trim(),
        request_headers: parseMCPHeaders(mcpState.requestHeaders),
        tool_allowlist: mcpState.toolAllowlist
          .split(/[\n,]/)
          .map((item) => item.trim())
          .filter(Boolean),
        timeout_seconds: Number(mcpState.timeoutSeconds),
        max_response_bytes: Number(mcpState.maxResponseBytes),
        tls_ca: mcpState.tlsCA.trim()
          ? dockerTLSValueForSave(mcpState.tlsCA)
          : '',
        tls_cert: mcpState.tlsCert.trim()
          ? dockerTLSValueForSave(mcpState.tlsCert)
          : '',
        tls_key: mcpState.tlsKey.trim()
          ? dockerTLSValueForSave(mcpState.tlsKey)
          : '',
        tls_skip_verify: mcpState.tlsSkipVerify
      });
      if (!current()) return;
      mcpState.draftTest =
        result.status === 'succeeded'
          ? { result }
          : {
              result,
              error: result.error_message || 'MCP Server 不可用。'
            };
    } catch (error) {
      if (!current()) return;
      mcpState.draftTest = {
        error: describeError(error, 'MCP Server 验证失败')
      };
    } finally {
      if (current()) mcpState.draftTestBusy = false;
    }
  }

  function resourceBasicConfigurationComplete() {
    return Boolean(
      resourceAddCategory &&
      resourceAddSubtype &&
      resourceName.trim() &&
      (resourceWorkflowEditing() ? selectedScopeId : resourceCreateScopeId)
    );
  }

  function resourceSchemaConfigurationComplete() {
    if (resourceKind === 'KnowledgeBase') {
      const sourceType = resourceConfigValues.source_type || 'local';
      if (resourceAddSubtype === 'Agent' && !knowledgeMCPResourceID)
        return false;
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
          (resourceAddSubtype === 'Agent' ||
            resourceSensitiveValues.api_key?.trim())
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

  function dockerDraft() {
    const tlsSupported = dockerHostSupportsTLS(dockerState.host);
    return {
      accessMode: dockerState.accessMode,
      daemonType: dockerState.daemonType,
      namespace: dockerState.namespace,
      host: dockerState.host,
      timeoutSeconds: dockerState.timeoutSeconds,
      caBase64: tlsSupported ? dockerState.caBase64 : '',
      certBase64: tlsSupported ? dockerState.certBase64 : '',
      keyBase64: tlsSupported ? dockerState.keyBase64 : '',
      skipTLSVerify: tlsSupported && dockerState.skipTLSVerify,
      mcpServerResourceId: dockerState.mcpResourceId,
      connectionOverride: dockerState.agentConnectionOverride
    } as const;
  }

  function kubernetesIsAgent() {
    return resourceAddSubtype.trim().toLowerCase() === 'agent';
  }

  function kubernetesDraft() {
    const existing = resources.find(
      (item) => item.id === kubernetesState.editingResourceId
    );
    const configuredMode = String(
      existing?.config?.connection_mode ??
        (existing?.config?.server ? 'endpoint' : 'kubeconfig')
    );
    return {
      isAgent: kubernetesIsAgent(),
      connectionOverride: kubernetesState.connectionOverride,
      connectionMode: kubernetesState.connectionMode,
      server: kubernetesState.server,
      caBase64: kubernetesState.caBase64,
      token: kubernetesState.token,
      certBase64: kubernetesState.certBase64,
      keyBase64: kubernetesState.keyBase64,
      kubeconfig: kubernetesState.kubeconfig,
      skipTLSVerify: kubernetesState.skipTLSVerify,
      credentialConfigured: Boolean(
        existing?.credential_configured &&
        configuredMode === 'kubeconfig' &&
        kubernetesState.connectionMode === 'kubeconfig'
      )
    } as const;
  }
  function hostDraft() {
    const existing = resources.find(
      (item) => item.id === hostState.editingResourceId
    );
    return {
      accessMode: hostState.accessMode,
      host: hostState.host,
      port: hostState.port,
      username: hostState.username,
      authMethod: hostState.authMethod,
      password: hostState.password,
      privateKey: hostState.privateKey,
      passphrase: hostState.passphrase,
      knownHosts: hostState.knownHosts,
      timeoutSeconds: hostState.timeoutSeconds,
      mcpServerResourceId: hostState.mcpResourceId,
      connectionOverride: hostState.connectionOverride,
      credentialConfigured: Boolean(
        existing?.credential_configured &&
        String(existing.config?.auth_method ?? 'password') ===
          hostState.authMethod
      )
    } as const;
  }
  function postgresqlDraft(): DatabaseResourceDraft {
    return {
      kind: 'PostgreSQL',
      accessMode: postgresqlState.accessMode,
      host: postgresqlState.host,
      port: postgresqlState.port,
      database: postgresqlState.database,
      username: postgresqlState.username,
      password: postgresqlState.password,
      timeoutSeconds: postgresqlState.timeoutSeconds,
      mcpServerResourceId: postgresqlState.mcpResourceId
    };
  }
  function mysqlDraft(): DatabaseResourceDraft {
    return {
      kind: 'MySQL',
      accessMode: mysqlState.accessMode,
      host: mysqlState.host,
      port: mysqlState.port,
      database: mysqlState.database,
      username: mysqlState.username,
      password: mysqlState.password,
      timeoutSeconds: mysqlState.timeoutSeconds,
      mcpServerResourceId: mysqlState.mcpResourceId
    };
  }
  function oracleDraft(): DatabaseResourceDraft {
    return {
      kind: 'Oracle',
      accessMode: oracleState.accessMode,
      host: oracleState.host,
      port: oracleState.port,
      serviceName: oracleState.serviceName,
      sid: oracleState.sid,
      tls: oracleState.tls,
      username: oracleState.username,
      password: oracleState.password,
      timeoutSeconds: oracleState.timeoutSeconds,
      mcpServerResourceId: oracleState.mcpResourceId
    };
  }
  function hasSavedResourceCredential(resourceId: string) {
    return Boolean(
      resources.find((resource) => resource.id === resourceId)
        ?.credential_configured
    );
  }
  async function testSavedDatabaseResource(resourceId: string) {
    const resource = resources.find((item) => item.id === resourceId);
    if (!resource) throw new Error('找不到已保存的资源，请刷新列表。');
    const { check } = await testResourceConnector(resource, selectedScopeId);
    return check;
  }
  async function testAgentDraftConnection(
    kind: string,
    mcpResourceId: string,
    fallback: string,
    config: Record<string, unknown> = {},
    credential: Record<string, unknown> = {}
  ) {
    try {
      const result = await testDraftAgentResourceHealth(
        kind,
        mcpResourceId,
        config,
        credential,
        agentHealthDraftResourceID(kind)
      );
      return {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      return { error: describeError(error, fallback) };
    }
  }
  function agentHealthDraftResourceID(kind: string) {
    switch (kind) {
      case 'Host':
        return hostState.editingResourceId;
      case 'Docker':
        return dockerState.editingResourceId;
      case 'Kubernetes':
        return kubernetesState.editingResourceId;
      default:
        return '';
    }
  }
  function postgresqlConfigurationComplete() {
    return databaseDraftComplete(
      postgresqlDraft(),
      hasSavedResourceCredential(postgresqlState.editingResourceId),
      Boolean(postgresqlState.editingResourceId)
    );
  }
  function mysqlConfigurationComplete() {
    return databaseDraftComplete(
      mysqlDraft(),
      hasSavedResourceCredential(mysqlState.editingResourceId),
      Boolean(mysqlState.editingResourceId)
    );
  }
  function oracleConfigurationComplete() {
    return databaseDraftComplete(
      oracleDraft(),
      hasSavedResourceCredential(oracleState.editingResourceId),
      Boolean(oracleState.editingResourceId)
    );
  }
  function oceanBaseDraft(): DatabaseResourceDraft {
    return {
      kind: 'OceanBase',
      accessMode: oceanBaseState.accessMode,
      mode: oceanBaseState.mode,
      host: oceanBaseState.host,
      port: oceanBaseState.port,
      database: oceanBaseState.database,
      serviceName: oceanBaseState.serviceName,
      username: oceanBaseState.username,
      password: oceanBaseState.password,
      timeoutSeconds: oceanBaseState.timeoutSeconds,
      mcpServerResourceId: oceanBaseState.mcpResourceId
    };
  }
  function oceanBaseConfigurationComplete() {
    return databaseDraftComplete(
      oceanBaseDraft(),
      hasSavedResourceCredential(oceanBaseState.editingResourceId),
      Boolean(oceanBaseState.editingResourceId)
    );
  }
  function isRedisCompatibleKind(kind = resourceKind) {
    return kind === 'Redis' || kind === 'TongRDS';
  }
  function redisConfigurationComplete() {
    if (redisState.accessMode === 'agent' && !redisState.mcpResourceId)
      return false;
    if (redisState.accessMode === 'agent' && !redisState.host.trim())
      return true;
    return Boolean(redisState.host.trim());
  }
  function nacosConfigurationComplete() {
    if (nacosState.accessMode === 'agent' && !nacosState.mcpResourceId)
      return false;
    if (nacosState.accessMode === 'agent' && !nacosState.host.trim())
      return true;
    return Boolean(nacosState.host.trim());
  }
  function repositoryConfigurationComplete() {
    return resourceAddSubtype === 'Git'
      ? Boolean(
          repositoryState.url.trim() &&
          repositoryState.selectedBranch &&
          repositoryState.selectedCommit &&
          repositoryState.previewVisible
        )
      : Boolean(
          repositoryState.bundleConfigured &&
          repositoryState.previewVisible &&
          (!repositoryState.bundleFile || repositoryState.bundleUploaded)
        );
  }
  function applyRepositoryPreview(
    data: RepositoryPreviewPayload,
    directory = ''
  ) {
    const entries = Array.isArray(data.entries) ? data.entries : [];
    if (directory) {
      const existing = new Set(
        repositoryState.previewEntries.map((entry) => entry.path)
      );
      repositoryState.previewEntries = [
        ...repositoryState.previewEntries,
        ...entries.filter(
          (entry: RepositoryPreviewEntry) => !existing.has(entry.path)
        )
      ];
      repositoryState.previewDirectories = [
        ...repositoryState.previewDirectories,
        directory
      ];
    } else {
      repositoryState.previewEntries = entries;
      repositoryState.previewDirectories = [''];
    }
    repositoryState.previewBranches = Array.isArray(data.branches)
      ? data.branches
      : [];
    repositoryState.selectedBranch = String(data.default_branch ?? '');
    repositoryState.selectedCommit = String(data.commit_id ?? '');
    if (repositoryState.selectedBranch)
      repositoryState.defaultBranch = repositoryState.selectedBranch;
    repositoryState.previewVisible = true;
  }
  function invalidateRepositoryPreview() {
    repositoryPreviewController.cancelPreview();
    repositoryState.previewBusy = false;
    repositoryState.previewVisible = false;
    repositoryState.previewMessage = '';
    repositoryState.previewEntries = [];
    repositoryState.previewDirectories = [];
    repositoryState.draftTest = null;
  }

  function queueRepositoryRevisions() {
    repositoryPreviewController.cancelRevisions();
    repositoryState.previewBranches = [];
    const url = repositoryState.url.trim();
    if (!url) {
      repositoryState.revisionLoading = false;
      return;
    }
    const savedResourceID =
      repositoryState.editingResourceId &&
      repositoryState.existingResource?.config?.url === url &&
      !repositoryState.username.trim() &&
      !repositoryState.password
        ? repositoryState.editingResourceId
        : '';
    const body = JSON.stringify({
      subtype: 'Git',
      url,
      username: repositoryState.username.trim(),
      password: repositoryState.password
    });
    repositoryPreviewController.scheduleRevisions(
      (signal) =>
        savedResourceID
          ? request<RepositoryBranchRevision[]>(
              `api/v1/resources/${savedResourceID}/repository/revisions`,
              { signal }
            )
          : request<RepositoryBranchRevision[]>('api/v1/repository/revisions', {
              method: 'POST',
              body,
              signal
            }),
      {
        onStart: () => {
          repositoryState.revisionLoading = true;
        },
        onSuccess: (revisions) => {
          repositoryState.previewBranches = revisions;
          const branch =
            revisions.find(
              (item) => item.branch === repositoryState.selectedBranch
            ) ??
            revisions.find((item) => item.is_default) ??
            revisions[0];
          if (branch) {
            repositoryState.selectedBranch = branch.branch;
            if (!branch.commits.includes(repositoryState.selectedCommit))
              repositoryState.selectedCommit = branch.commits[0] ?? '';
            repositoryState.defaultBranch = branch.branch;
          }
        },
        onError: () => {
          repositoryState.previewBranches = [];
        },
        onFinish: () => {
          repositoryState.revisionLoading = false;
        }
      }
    );
  }

  function runRepositoryPreview(
    load: (signal: AbortSignal) => Promise<RepositoryPreviewPayload>,
    directory: string
  ) {
    return repositoryPreviewController.preview(load, directory, {
      onStart: (path) => {
        repositoryState.previewBusy = true;
        repositoryState.previewMessage = '';
        if (!path) {
          repositoryState.previewVisible = false;
          repositoryState.previewEntries = [];
          repositoryState.previewDirectories = [];
        }
        repositoryState.draftTest = { busy: true };
      },
      onSuccess: (preview, path) => {
        applyRepositoryPreview(preview, path);
        repositoryState.draftTest = {
          status: 'succeeded',
          message: '仓库内容读取通过'
        };
      },
      onError: (error) => {
        repositoryState.previewMessage = describeError(error, '仓库预览失败');
        repositoryState.draftTest = {
          status: 'failed',
          error: repositoryState.previewMessage
        };
      },
      onFinish: () => {
        repositoryState.previewBusy = false;
      }
    });
  }

  async function previewRepositoryDraft(
    branch = repositoryState.selectedBranch || repositoryState.defaultBranch,
    commitID = repositoryState.selectedCommit,
    directory = ''
  ) {
    if (
      repositoryState.editingResourceId &&
      repositoryState.existingResource?.config?.url ===
        repositoryState.url.trim() &&
      !repositoryState.username.trim() &&
      !repositoryState.password
    ) {
      await previewRepository(
        repositoryState.editingResourceId,
        branch,
        commitID,
        directory
      );
      return;
    }
    const body = JSON.stringify({
      subtype: resourceAddSubtype,
      url: repositoryState.url.trim(),
      branch: branch.trim() || 'main',
      commit_id: commitID,
      username: repositoryState.username.trim(),
      password: repositoryState.password,
      directory
    });
    await runRepositoryPreview(
      (signal) =>
        request<RepositoryPreviewPayload>('api/v1/repository/preview', {
          method: 'POST',
          body,
          signal
        }),
      directory
    );
  }
  function kafkaConfigurationComplete() {
    if (kafkaState.accessMode === 'agent' && !kafkaState.mcpResourceId)
      return false;
    if (kafkaState.accessMode === 'agent' && !kafkaState.brokers.trim())
      return true;
    return Boolean(
      kafkaState.brokers
        .split(/[\n,]+/)
        .map((v) => v.trim())
        .filter(Boolean).length
    );
  }
  function rocketMQConfigurationComplete() {
    if (rocketMQState.accessMode === 'agent' && !rocketMQState.mcpResourceId)
      return false;
    if (
      rocketMQState.accessMode === 'agent' &&
      !rocketMQState.nameServers.trim()
    )
      return true;
    return parseRocketMQNameServers(rocketMQState.nameServers).length > 0;
  }
  function elasticsearchConfigurationComplete() {
    if (
      elasticsearchState.accessMode === 'agent' &&
      !elasticsearchState.mcpResourceId
    )
      return false;
    if (
      elasticsearchState.accessMode === 'agent' &&
      !elasticsearchState.url.trim()
    )
      return true;
    return Boolean(elasticsearchState.url.trim());
  }
  function rabbitMQConfigurationComplete() {
    if (rabbitMQState.accessMode === 'agent' && !rabbitMQState.mcpResourceId)
      return false;
    if (rabbitMQState.accessMode === 'agent' && !rabbitMQState.url.trim())
      return true;
    return Boolean(rabbitMQState.url.trim());
  }
  function natsConfigurationComplete() {
    if (natsState.accessMode === 'agent' && !natsState.mcpResourceId)
      return false;
    if (natsState.accessMode === 'agent' && !natsState.url.trim()) return true;
    return Boolean(natsState.url.trim());
  }
  function minIOConfigurationComplete() {
    if (minIOState.accessMode === 'agent' && !minIOState.mcpResourceId)
      return false;
    if (minIOState.accessMode === 'agent' && !minIOState.endpoint.trim())
      return true;
    return Boolean(minIOState.endpoint.trim());
  }
  function hostConfigurationIssues() {
    const issues: string[] = [];
    if (hostState.credentialLoading) issues.push('正在读取 Host 凭据');
    if (hostState.accessMode === 'agent' && !hostState.mcpResourceId)
      issues.push('关联 MCP');
    if (hostState.accessMode === 'agent' && !hostState.connectionOverride)
      return issues;
    if (hostState.host.trim() && !hostState.username.trim())
      issues.push('SSH 用户');
    if (
      hostState.host.trim() &&
      hostState.authMethod === 'password' &&
      !hostState.password.trim() &&
      !hostDraft().credentialConfigured
    )
      issues.push('SSH 密码');
    if (
      hostState.host.trim() &&
      hostState.authMethod === 'key' &&
      !hostState.privateKey.trim() &&
      !hostDraft().credentialConfigured
    )
      issues.push('SSH 私钥');
    if (
      !Number.isFinite(hostState.port) ||
      hostState.port < 1 ||
      hostState.port > 65535
    )
      issues.push('SSH 端口');
    if (
      !Number.isFinite(hostState.timeoutSeconds) ||
      hostState.timeoutSeconds < 1 ||
      hostState.timeoutSeconds > 300
    )
      issues.push('超时时间');
    return issues;
  }
  function hostConfigurationComplete() {
    return (
      hostConfigurationIssues().length === 0 &&
      hostConnectionConfigurationValid(hostDraft())
    );
  }
  async function createHostCredential() {
    return hostSecret(hostCredentialForSave(hostDraft()));
  }
  async function saveHostCredential(existing: Resource) {
    return hostSecret(hostCredentialForSave(hostDraft()));
  }
  function hostMCPName() {
    return (
      resources.find((resource) => resource.id === hostState.mcpResourceId)
        ?.name ?? ''
    );
  }
  function resetHostDraftTest() {
    if (!hostState.draftTestBusy) hostState.draftTest = null;
  }
  async function testHostDraftConnection() {
    const current = currentReview('Host');
    hostState.draftTestBusy = true;
    hostState.draftTest = { error: '正在测试 Host 连接，请稍候…' };
    try {
      if (!hostConfigurationComplete())
        throw new Error(
          `请检查：${hostConfigurationIssues().join('、') || 'Host 配置'}。`
        );
      if (hostState.accessMode === 'agent') {
        const draft = hostDraft();
        const result = await testAgentDraftConnection(
          'Host',
          hostState.mcpResourceId,
          'Host 连接测试失败',
          hostConfigForSave(draft),
          hostCredentialForSave(draft)
        );
        if (current()) hostState.draftTest = result;
        return;
      }
      const credential = hostCredentialForSave(hostDraft());
      const result = await api.testDraftHost({
        host: hostState.host.trim(),
        port: hostState.port,
        username: hostState.username.trim(),
        auth_method: hostState.authMethod,
        password: credential.password,
        private_key: credential.private_key,
        passphrase: credential.passphrase,
        known_hosts: credential.known_hosts,
        timeout_seconds: hostState.timeoutSeconds
      });
      if (!current()) return;
      hostState.draftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      if (!current()) return;
      hostState.draftTest = {
        error: describeError(error, 'Host 连接测试失败')
      };
    } finally {
      if (current()) hostState.draftTestBusy = false;
    }
  }
  function kubernetesConfigurationIssues() {
    if (kubernetesState.credentialLoading) return ['正在读取 Kubernetes 凭据'];
    if (kubernetesIsAgent() && !kubernetesState.mcpResourceId.trim())
      return ['关联 MCP'];
    if (
      kubernetesIsAgent() &&
      !kubernetesMCPs.some(
        (server) =>
          server.id === kubernetesState.mcpResourceId && server.kind === 'MCP'
      )
    )
      return ['活动的 MCP'];
    if (kubernetesIsAgent() && !kubernetesState.connectionOverride) return [];
    if (
      kubernetesState.connectionMode === 'kubeconfig' &&
      !kubernetesState.kubeconfig.trim() &&
      !kubernetesDraft().credentialConfigured
    )
      return ['Kubeconfig'];
    if (
      kubernetesState.connectionMode === 'endpoint' &&
      !kubernetesState.server.trim()
    )
      return ['API Server URL'];
    return [];
  }
  function kubernetesConfigurationComplete() {
    return (
      kubernetesConfigurationIssues().length === 0 &&
      kubernetesConfigurationValid(kubernetesDraft())
    );
  }

  async function createKubernetesCredential() {
    return kubernetesSecret(kubernetesCredentialForSave(kubernetesDraft()));
  }

  async function saveKubernetesCredential(existing: Resource) {
    return kubernetesSecret(kubernetesCredentialForSave(kubernetesDraft()));
  }

  async function testKubernetesDraftConnection() {
    const current = currentReview('Kubernetes');
    kubernetesState.draftTestBusy = true;
    const draft = kubernetesDraft();
    kubernetesState.draftTest = { error: '正在测试 Kubernetes 连接，请稍候…' };
    try {
      if (!kubernetesConfigurationComplete()) {
        throw new Error('请检查 Kubernetes 配置。');
      }
      if (draft.isAgent) {
        const result = await testAgentDraftConnection(
          'Kubernetes',
          kubernetesState.mcpResourceId,
          'Kubernetes 连接测试失败',
          kubernetesConfigForSave(draft),
          kubernetesCredentialForSave(draft)
        );
        if (current()) kubernetesState.draftTest = result;
        return;
      }
      const result = await api.testDraftKubernetes({
        kubeconfig: kubernetesKubeconfigText(draft.kubeconfig),
        server: draft.server,
        ca: draft.caBase64,
        token: draft.token,
        client_cert: draft.certBase64,
        client_key: draft.keyBase64,
        skip_tls_verify: draft.skipTLSVerify
      });
      if (!current()) return;
      kubernetesState.draftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      if (!current()) return;
      kubernetesState.draftTest = {
        error: describeError(error, 'Kubernetes 连接测试失败')
      };
    } finally {
      if (current()) kubernetesState.draftTestBusy = false;
    }
  }

  function dockerConfigurationComplete() {
    if (dockerState.credentialLoading) return false;
    if (!dockerConnectionConfigurationValid(dockerDraft())) return false;
    if (
      dockerState.accessMode === 'agent' &&
      !dockerState.agentConnectionOverride
    ) {
      const server = resources.find(
        (resource) => resource.id === dockerState.mcpResourceId
      );
      return Boolean(server && server.kind === 'MCP');
    }
    return true;
  }

  function dockerConfigurationIssues() {
    const issues: string[] = [];
    if (dockerState.credentialLoading) issues.push('正在读取 TLS 凭据');
    if (
      dockerState.accessMode === 'agent' &&
      !dockerState.agentConnectionOverride
    ) {
      if (!dockerState.mcpResourceId) issues.push('关联 MCP');
      else if (
        !dockerMCPs.some(
          (server) =>
            server.id === dockerState.mcpResourceId && server.kind === 'MCP'
        )
      )
        issues.push('活动的 MCP');
      return issues;
    }
    if (!dockerState.host.trim() || !dockerHostValidForDraft())
      issues.push('Docker Host URL');
    if (
      Boolean(dockerState.certBase64.trim()) !==
      Boolean(dockerState.keyBase64.trim())
    )
      issues.push('客户端证书和私钥');
    if (
      dockerState.caBase64.trim() &&
      !dockerTLSValueValid(dockerState.caBase64)
    )
      issues.push('CA 证书 Base64 内容');
    if (
      dockerState.certBase64.trim() &&
      !dockerTLSValueValid(dockerState.certBase64)
    )
      issues.push('客户端证书 Base64 内容');
    if (
      dockerState.keyBase64.trim() &&
      !dockerTLSValueValid(dockerState.keyBase64)
    )
      issues.push('客户端私钥 Base64 内容');
    if (
      (dockerState.caBase64.trim() ||
        dockerState.certBase64.trim() ||
        dockerState.keyBase64.trim() ||
        dockerState.skipTLSVerify) &&
      !dockerState.host.trim()
    )
      issues.push('启用 TLS 时填写 Docker Host URL');
    return issues;
  }

  function dockerHostValidForDraft() {
    return dockerHostValid(dockerState.host);
  }

  function selectDockerAccessMode(mode: DockerAccessMode) {
    dockerState.accessMode = mode;
    resourceAddSubtype = mode === 'agent' ? 'Agent' : 'Direct';
    if (mode === 'agent') {
      dockerState.agentConnectionOverride = false;
      dockerState.host = '';
      dockerState.caBase64 = '';
      dockerState.certBase64 = '';
      dockerState.keyBase64 = '';
      dockerState.skipTLSVerify = false;
    } else {
      dockerState.mcpResourceId = '';
    }
    dockerState.configurationAttempted = false;
    dockerState.draftTest = null;
  }

  function dockerMCPName() {
    return (
      resources.find((resource) => resource.id === dockerState.mcpResourceId)
        ?.name ?? ''
    );
  }

  function resetDockerDraftTest() {
    if (!dockerState.draftTestBusy) {
      dockerState.draftTest = null;
    }
  }

  async function testDockerDraftConnection() {
    const current = currentReview('Docker');
    dockerState.draftTestBusy = true;
    dockerState.draftTest = { error: '正在测试 Docker 连接，请稍候…' };
    try {
      if (!dockerConfigurationComplete()) {
        throw new Error(
          `请检查：${dockerConfigurationIssues().join('、') || 'Docker 配置'}。`
        );
      }
      if (dockerState.accessMode === 'agent') {
        const draft = dockerDraft();
        const result = await testAgentDraftConnection(
          'Docker',
          dockerState.mcpResourceId,
          'Docker 连接测试失败',
          dockerConfigForSave(draft),
          dockerCredentialForSave(draft)
        );
        if (current()) dockerState.draftTest = result;
        return;
      }
      const credential = dockerCredentialForSave(dockerDraft());
      const result = await api.testDraftDocker({
        daemon_type: dockerState.daemonType,
        namespace: dockerState.namespace,
        host: dockerState.host.trim(),
        timeout: dockerState.timeoutSeconds,
        tls_ca: credential.tls_ca,
        tls_cert: credential.tls_cert,
        tls_key: credential.tls_key,
        skip_tls_verify: dockerState.skipTLSVerify
      });
      if (!current()) return;
      dockerState.draftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      if (!current()) return;
      dockerState.draftTest = {
        error: describeError(error, 'Docker 连接测试失败')
      };
    } finally {
      if (current()) dockerState.draftTestBusy = false;
    }
  }

  function continueResourceAdd() {
    resourceTypeSelectionAttempted = true;
    resourceBasicConfigurationAttempted = true;
    if (!resourceBasicConfigurationComplete()) return;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    const editingWorkflow = resourceWorkflowEditing();
    if (!editingWorkflow)
      chooseResourceAddSubtype(resourceAddCategory, resourceAddSubtype);
    resourceAddStep = 2;
  }

  async function updateSelectedResource() {
    if (!selectedResource) return;
    if (selectedResource.kind === 'MCP') {
      await updateMCPFromWorkflow();
      return;
    }
    try {
      const config = buildSchemaConfig(
        selectedSchema,
        resourceConfigValues,
        editResourceConfig
      );
      if (resourceSupportsEndpointTimeout(selectedResource.kind))
        config.timeout_seconds = genericTimeoutSeconds;
      const credentialDraft = await createResourceCredential(
        selectedSchema,
        editResourceSensitiveValues
      );
      const updated = await updateResourceRecord(selectedResource.id, {
        scope_id: editResourceScopeId,
        name: editResourceName,
        subtype:
          selectedResource.kind === 'KnowledgeBase'
            ? editKnowledgeSubtype
            : resourceSubtypeFor({ kind: selectedResource.kind, config }),
        ...(selectedResource.kind === 'KnowledgeBase'
          ? {
              agent_ref:
                editKnowledgeSubtype === 'Agent' ? knowledgeMCPResourceID : null
            }
          : {}),
        labels: parseLabels(editResourceLabels),
        config,
        ...(credentialDraft ? { credential: credentialDraft } : {})
      });
      resources = resources.map((resource) =>
        resource.id === updated.id ? updated : resource
      );
      syncResourceEditor(updated);
      onNotice(`资源“${updated.name}”已更新`);
    } catch (error) {
      onError(describeError(error, '更新资源失败'));
    }
  }

  function updateWorkflowResourceRecord(
    resourceId: string,
    body: Record<string, unknown>
  ) {
    return updateResourceRecord(resourceId, {
      ...body,
      scope_id: resourceCreateScopeId
    });
  }

  async function createSchemaResource() {
    try {
      if (!resourceSchemaConfigurationComplete()) {
        resourceBasicConfigurationAttempted = true;
        throw new Error('请填写所有必填配置项。');
      }
      if (!resourceAddCategory || !resourceAddSubtype || !resourceName.trim()) {
        throw new Error('请先完成基础配置中的资源类型、资源子类型和资源名称。');
      }
      const config = buildSchemaConfig(
        createSchema,
        resourceConfigValues,
        resourceConfig
      );
      if (resourceSupportsEndpointTimeout(resourceKind))
        config.timeout_seconds = genericTimeoutSeconds;
      const credentialDraft = await createResourceCredential(
        createSchema,
        resourceSensitiveValues
      );
      const created = await createResourceRecord({
        scope_id: resourceCreateScopeId,
        kind: resourceKind,
        subtype:
          resourceAddSubtype ||
          resourceSubtypeFor({ kind: resourceKind, config }),
        ...(resourceKind === 'KnowledgeBase'
          ? {
              agent_ref:
                resourceAddSubtype === 'Agent' ? knowledgeMCPResourceID : null
            }
          : {}),
        name: resourceName.trim(),
        labels: parseLabels(resourceLabels),
        config,
        ...(credentialDraft ? { credential: credentialDraft } : {})
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      resourceName = '';
      resourceLabels = '';
      resourceConfig = '{}';
      resourceConfigValues = {};
      resourceSensitiveValues = {};
      knowledgeMCPResourceID = '';
      resourceEditorOpen = false;
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`资源“${created.name}”已创建`);
      await testResourceConnection(created, false);
      await loadResourceDetails(created.id);
    } catch (error) {
      onError(describeError(error, '创建资源失败'));
    }
  }

  async function createKubernetesFromWorkflow() {
    let createdForWorkflow: Resource | null = null;
    await runResourceAction(async () => {
      if (!resourceBasicConfigurationComplete()) {
        throw new Error('请先完成基础配置中的资源类型、资源子类型和资源名称。');
      }
      if (!kubernetesConfigurationComplete()) {
        kubernetesState.configurationAttempted = true;
        throw new Error('请检查 Kubernetes 配置。');
      }
      const draft = kubernetesDraft();
      const credentialValues = kubernetesCredentialForSave(draft);
      const credentialDraft = Object.keys(credentialValues).length
        ? await createKubernetesCredential()
        : '';
      const created = await createResourceRecord({
        scope_id: resourceCreateScopeId,
        kind: 'Kubernetes',
        subtype: draft.isAgent ? 'Agent' : 'Direct',
        agent_ref: draft.isAgent ? kubernetesState.mcpResourceId : undefined,
        name: resourceName.trim(),
        labels: parseLabels(resourceLabels),
        config: kubernetesConfigForSave(draft),
        ...(credentialDraft ? { credential: credentialDraft } : {})
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      resetKubernetesDraft();
      resourceName = '';
      resourceLabels = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`资源“${created.name}”已创建`);
      await testResourceConnection(created, false);
      await loadResourceDetails(created.id);
      createdForWorkflow = created;
    });
    if (createdForWorkflow) completeRequestedWorkflow(createdForWorkflow);
  }

  async function createDockerFromWorkflow() {
    let createdForWorkflow: Resource | null = null;
    await runResourceAction(async () => {
      if (!resourceBasicConfigurationComplete())
        throw new Error('请先完成基础配置中的资源类型、资源子类型和资源名称。');
      if (!dockerConfigurationComplete()) {
        dockerState.configurationAttempted = true;
        throw new Error(
          `请检查：${dockerConfigurationIssues().join('、') || 'Docker 配置'}。`
        );
      }
      const draft = dockerDraft();
      const credentialDraft =
        draft.accessMode === 'direct' || draft.connectionOverride
          ? await createDockerCredential()
          : '';
      const created = await createResourceRecord({
        scope_id: resourceCreateScopeId,
        kind: 'Docker',
        subtype: draft.accessMode === 'agent' ? 'Agent' : 'Direct',
        agent_ref:
          draft.accessMode === 'agent' ? draft.mcpServerResourceId : undefined,
        name: resourceName.trim(),
        labels: parseLabels(resourceLabels),
        config: dockerConfigForSave(draft),
        ...(credentialDraft ? { credential: credentialDraft } : {})
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      resetDockerDraft();
      resourceName = '';
      resourceLabels = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`资源“${created.name}”已创建`);
      await testResourceConnection(created, false);
      await loadResourceDetails(created.id);
      createdForWorkflow = created;
    });
    if (createdForWorkflow) completeRequestedWorkflow(createdForWorkflow);
  }

  async function createHostFromWorkflow() {
    let createdForWorkflow: Resource | null = null;
    await runResourceAction(async () => {
      if (!resourceBasicConfigurationComplete())
        throw new Error('请先完成基础配置中的资源类型、资源子类型和资源名称。');
      if (!hostConfigurationComplete()) {
        hostState.configurationAttempted = true;
        throw new Error(
          `请检查：${hostConfigurationIssues().join('、') || 'Host 配置'}。`
        );
      }
      const draft = hostDraft();
      const credentialValues = hostCredentialForSave(draft);
      const credentialDraft = Object.keys(credentialValues).length
        ? await createHostCredential()
        : '';
      const created = await createResourceRecord({
        scope_id: resourceCreateScopeId,
        kind: 'Host',
        subtype: draft.accessMode === 'agent' ? 'Agent' : 'Direct',
        agent_ref:
          draft.accessMode === 'agent' ? draft.mcpServerResourceId : undefined,
        name: resourceName.trim(),
        labels: parseLabels(resourceLabels),
        config: hostConfigForSave(draft),
        ...(credentialDraft ? { credential: credentialDraft } : {})
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      resetHostDraft();
      resourceName = '';
      resourceLabels = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`Host 资源“${created.name}”已创建`);
      await testResourceConnection(created, false);
      await loadResourceDetails(created.id);
      createdForWorkflow = created;
    });
    if (createdForWorkflow) completeRequestedWorkflow(createdForWorkflow);
  }

  async function runResourceAction(operation: () => Promise<void>) {
    busy = true;
    onError('');
    if (resourceKind === 'Repository') repositoryState.workflowError = '';
    try {
      await operation();
      const saved = resources.find(
        (resource) => resource.id === selectedResourceId
      );
      if (saved && resourceHasConnector(saved)) {
        await testResourceConnection(saved, false);
      }
    } catch (error) {
      const message = describeError(error, '操作失败');
      if (resourceKind === 'Repository' && resourceAddMenuOpen)
        repositoryState.workflowError = message;
      else onError(message);
    } finally {
      busy = false;
    }
  }

  async function createMCPFromWorkflow() {
    await runResourceAction(async () => {
      const returnToConnection = mcpServerReturnContext !== null;
      const config = mcpConfigForSave();
      const credentialDraft = await createMCPCredential();
      const created = await createResourceRecord({
        scope_id: resourceCreateScopeId,
        kind: resourceKind,
        subtype:
          resourceAddSubtype ||
          resourceSubtypeFor({ kind: resourceKind, config }),
        name: resourceName.trim(),
        labels: parseLabels(resourceLabels),
        config,
        ...(credentialDraft ? { credential: credentialDraft } : {})
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      if (returnToConnection) {
        await loadMCPSnapshots(created.id);
        await loadResourceDetails(created.id);
        restoreMCPReturnContext(created.id);
        onNotice(`MCP“${created.name}”已创建，已返回原资源配置`);
        return;
      }
      resourceName = '';
      resourceLabels = '';
      resourceConfig = '{}';
      resourceConfigValues = {};
      resourceSensitiveValues = {};
      resourceEditorOpen = false;
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`资源“${created.name}”已创建`);
      await loadResourceDetails(created.id);
    });
  }

  async function updateMCPFromWorkflow() {
    const server = resources.find(
      (resource) => resource.id === editingResourceId
    );
    if (!server) return;
    await runResourceAction(async () => {
      if (!mcpConfigurationValid()) {
        throw new Error('请填写有效的 MCP Server 地址和配置。');
      }
      const config = mcpConfigForSave();
      const credentialDraft = await saveMCPCredential(server);
      const updated = await updateWorkflowResourceRecord(server.id, {
        name: resourceName.trim(),
        subtype: resourceSubtypeFor({
          kind: 'MCP',
          subtype: resourceAddSubtype,
          config
        }),
        labels: parseLabels(resourceLabels),
        config,
        ...(credentialDraft ? { credential: credentialDraft } : {})
      });
      resources = resources.map((resource) =>
        resource.id === updated.id ? updated : resource
      );
      selectedResourceId = updated.id;
      editingResourceId = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`MCP“${updated.name}”已更新`);
      await loadResourceDetails(updated.id);
    });
  }

  async function updateDockerFromWorkflow() {
    const docker = resources.find(
      (resource) => resource.id === dockerState.editingResourceId
    );
    if (!docker) return;
    await runResourceAction(async () => {
      if (!dockerConfigurationComplete()) {
        dockerState.configurationAttempted = true;
        throw new Error(
          `请检查：${dockerConfigurationIssues().join('、') || 'Docker 配置'}。`
        );
      }
      const draft = dockerDraft();
      const credentialDraft =
        draft.accessMode === 'direct' || draft.connectionOverride
          ? await saveDockerCredential(docker)
          : null;
      const updated = await updateWorkflowResourceRecord(docker.id, {
        name: resourceName.trim(),
        subtype: draft.accessMode === 'agent' ? 'Agent' : 'Direct',
        agent_ref:
          draft.accessMode === 'agent' ? draft.mcpServerResourceId : null,
        labels: parseLabels(resourceLabels),
        config: dockerConfigForSave(draft),
        credential: credentialDraft || null
      });
      resources = resources.map((resource) =>
        resource.id === updated.id ? updated : resource
      );
      selectedResourceId = updated.id;
      dockerState.editingResourceId = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`Docker 资源“${updated.name}”已更新`);
      await loadResourceDetails(updated.id);
    });
  }
  async function updateKubernetesFromWorkflow() {
    const resource = resources.find(
      (item) => item.id === kubernetesState.editingResourceId
    );
    if (!resource) return;
    await runResourceAction(async () => {
      if (!kubernetesConfigurationComplete()) {
        kubernetesState.configurationAttempted = true;
        throw new Error('请检查 Kubernetes 配置。');
      }
      const draft = kubernetesDraft();
      const credentialValues = kubernetesCredentialForSave(draft);
      const credentialDraft = Object.keys(credentialValues).length
        ? await saveKubernetesCredential(resource)
        : null;
      const updated = await updateWorkflowResourceRecord(resource.id, {
        name: resourceName.trim(),
        subtype: draft.isAgent ? 'Agent' : 'Direct',
        agent_ref: draft.isAgent ? kubernetesState.mcpResourceId : null,
        labels: parseLabels(resourceLabels),
        config: kubernetesConfigForSave(draft),
        credential: credentialDraft
      });
      resources = resources.map((item) =>
        item.id === updated.id ? updated : item
      );
      selectedResourceId = updated.id;
      kubernetesState.editingResourceId = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`Kubernetes 资源“${updated.name}”已更新`);
      await loadResourceDetails(updated.id);
    });
  }

  async function updateHostFromWorkflow() {
    const existing = resources.find(
      (item) => item.id === hostState.editingResourceId
    );
    if (!existing) return;
    await runResourceAction(async () => {
      if (!hostConfigurationComplete()) {
        hostState.configurationAttempted = true;
        throw new Error(
          `请检查：${hostConfigurationIssues().join('、') || 'Host 配置'}。`
        );
      }
      const draft = hostDraft();
      const credentialValues = hostCredentialForSave(draft);
      const credentialDraft = Object.keys(credentialValues).length
        ? await saveHostCredential(existing)
        : null;
      const updated = await updateWorkflowResourceRecord(existing.id, {
        name: resourceName.trim(),
        subtype: draft.accessMode === 'agent' ? 'Agent' : 'Direct',
        agent_ref:
          draft.accessMode === 'agent' ? draft.mcpServerResourceId : null,
        labels: parseLabels(resourceLabels),
        config: hostConfigForSave(draft),
        credential: credentialDraft
      });
      resources = resources.map((item) =>
        item.id === updated.id ? updated : item
      );
      selectedResourceId = updated.id;
      hostState.editingResourceId = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`Host 资源“${updated.name}”已更新`);
      await loadResourceDetails(updated.id);
    });
  }

  function repositoryMetadata() {
    return {
      name: resourceName.trim(),
      labels: parseLabels(resourceLabels),
      subtype: resourceAddSubtype
    };
  }
  function applyRepositoryResource(saved: Resource) {
    resources = resources.some((r) => r.id === saved.id)
      ? resources.map((r) => (r.id === saved.id ? saved : r))
      : [saved, ...resources];
    selectedResourceId = saved.id;
  }
  function updateBundleUploadProgress(progress: number) {
    repositoryState.bundleUploadProgress = progress;
    repositoryState.bundleUploadStatus = `上传 ${Math.round(progress)}%`;
  }

  function updateBundleUploadPhase(phase: string) {
    repositoryState.bundleUploadStatus =
      {
        validating: '正在校验 Bundle…',
        merging: '正在合并 Bundle…',
        previewing: '正在生成仓库预览…'
      }[phase] ?? '正在处理 Bundle…';
  }

  async function previewRepository(
    resourceID: string,
    branch = '',
    commitID = '',
    directory = ''
  ) {
    await runRepositoryPreview(
      (signal) =>
        request<RepositoryPreviewPayload>(
          `api/v1/resources/${resourceID}/repository/tree?${new URLSearchParams({ branch, commit_id: commitID, directory })}`,
          { signal }
        ),
      directory
    );
  }

  async function uploadRepositoryFromWorkflow() {
    if (!repositoryState.bundleFile || repositoryState.bundleUploading) return;
    repositoryState.bundleUploading = true;
    repositoryState.bundleUploadProgress = 0;
    repositoryState.bundleUploadStatus = '准备上传…';
    repositoryState.configurationAttempted = false;
    repositoryState.workflowError = '';
    const state = repositoryState;
    let bundleUploaded = false;
    let bundleUploadCompleted = false;
    try {
      const existingID =
        state.bundleUploadedResourceId || state.editingResourceId;
      const metadata = repositoryMetadata();
      const scope_id = resourceCreateScopeId;
      const uploaded = await uploadBundle(
        repositoryState.bundleFile,
        existingID
          ? { id: existingID }
          : {
              create: { scope_id, kind: 'Repository', ...metadata, config: {} }
            },
        (progress) => {
          if (state === repositoryState) updateBundleUploadProgress(progress);
        },
        (phase) => {
          if (state === repositoryState) updateBundleUploadPhase(phase);
        }
      );
      if (state !== repositoryState) return;
      bundleUploaded = true;
      const resourceID = uploaded.resource?.id || existingID;
      state.bundleUploadedResourceId = resourceID;
      state.editingResourceId = resourceID;
      state.bundleUploaded = true;
      const saved =
        uploaded.resource ??
        (await updateResourceRecord(resourceID, { ...metadata, scope_id }));
      if (state !== repositoryState) return;
      const name = saved.name;
      applyRepositoryResource({
        ...saved,
        config: {
          ...saved.config,
          storage_key: uploaded.storageKey,
          storage_backend: uploaded.storageBackend,
          default_branch: uploaded.branch,
          endpoint: `${resourceID} [${uploaded.branch}·${uploaded.commitID}]`
        }
      });
      repositoryState = state;
      if (uploaded.preview) {
        applyRepositoryPreview(uploaded.preview);
        repositoryState.draftTest = {
          status: 'succeeded',
          message: 'Bundle 已校验、合并并生成仓库预览'
        };
      } else {
        repositoryState.bundleUploadStatus = '正在预览仓库内容…';
        await previewRepository(resourceID, uploaded.branch, uploaded.commitID);
      }
      if (state !== repositoryState || !state.previewVisible) return;
      repositoryState.bundleUploadStatus = '完成';
      bundleUploadCompleted = true;
      onNotice(`Repository“${name}”Bundle 上传并预览完成`);
    } catch (error) {
      if (state !== repositoryState) return;
      repositoryState.workflowError = describeError(
        error,
        bundleUploaded ? 'Bundle 已上传，但资源信息保存失败' : 'Bundle 上传失败'
      );
    } finally {
      state.bundleUploading = false;
      state.bundleUploadProgress = null;
      if (!bundleUploadCompleted) state.bundleUploadStatus = '';
      if (state === repositoryState) repositoryState = state;
    }
  }

  async function selectRepositoryRevision(
    event: CustomEvent<{ branch: string; commitID: string }>
  ) {
    const { branch, commitID } = event.detail;
    if (!branch || !commitID || repositoryState.previewBusy) return;
    if (resourceAddSubtype === 'Git') {
      invalidateRepositoryPreview();
      repositoryState.selectedBranch = branch;
      repositoryState.selectedCommit = commitID;
      repositoryState.defaultBranch = branch;
      return;
    }
    const resourceID =
      repositoryState.bundleUploadedResourceId ||
      repositoryState.editingResourceId;
    if (!resourceID) return;
    await previewRepository(resourceID, branch, commitID);
  }

  async function loadRepositoryDirectory(path: string) {
    if (
      !path ||
      repositoryState.previewBusy ||
      repositoryState.previewDirectories.includes(path)
    )
      return;
    if (resourceAddSubtype === 'Git') {
      await previewRepositoryDraft(
        repositoryState.selectedBranch,
        repositoryState.selectedCommit,
        path
      );
      return;
    }
    const resourceID =
      repositoryState.bundleUploadedResourceId ||
      repositoryState.editingResourceId;
    if (resourceID)
      await previewRepository(
        resourceID,
        repositoryState.selectedBranch,
        repositoryState.selectedCommit,
        path
      );
  }

  async function continueRepositoryWorkflow() {
    repositoryState.configurationAttempted = true;
    if (!repositoryConfigurationComplete()) return;
    repositoryState.configurationAttempted = false;
    repositoryState.workflowError = '';
    if (!repositoryState.previewVisible) {
      repositoryState.workflowError =
        resourceAddSubtype === 'Git'
          ? '请先点击“预览”并确认仓库内容。'
          : '请先上传 Bundle 并等待预览完成。';
      return;
    }
    if (repositoryState.bundleFile && !repositoryState.bundleUploaded) {
      repositoryState.workflowError = '请先点击上传按钮完成 Bundle 上传。';
      return;
    }
    resourceAddStep = 3;
  }

  async function saveRepositoryWorkflow() {
    if (!repositoryConfigurationComplete())
      throw new Error('请先完成仓库预览。');
    const id =
      repositoryState.bundleUploadedResourceId ||
      repositoryState.editingResourceId;
    const body = {
      ...repositoryMetadata(),
      ...repositoryBody(
        repositoryState,
        resourceAddSubtype,
        resources.find((r) => r.id === id)
      )
    };
    const saved = id
      ? await updateWorkflowResourceRecord(id, body)
      : await createResourceRecord({
          scope_id: resourceCreateScopeId,
          kind: 'Repository',
          ...body
        });
    applyRepositoryResource(saved);
    onNotice(`Repository“${saved.name}”${id ? '已更新' : '已创建'}`);
    resourceAddMenuOpen = false;
    resourceAddStep = 1;
    resetRepositoryDraft();
  }

  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前账号没有执行此操作的权限。',
      unauthorized: '会话已过期，请重新登录。'
    });
  }

  async function loadMCPSnapshots(resourceId: string) {
    try {
      operationSnapshots = {
        ...operationSnapshots,
        [resourceId]: await loadMCPSnapshotsAction(resourceId)
      };
    } catch (error) {
      onError(describeError(error, 'MCP 工具快照加载失败'));
    }
  }

  async function testResourceConnection(resource: Resource, notify = true) {
    if (!resourceHasConnector(resource)) return;
    if (connectionBusyResourceIds.includes(resource.id)) return;
    connectionBusyResourceIds = [...connectionBusyResourceIds, resource.id];
    connectionBusy = true;
    onError('');
    try {
      const result = await testResourceConnector(resource, selectedScopeId);
      const check = result.check;
      if (result.snapshot)
        operationSnapshots = prependMCPSnapshot(
          operationSnapshots,
          resource.id,
          result.snapshot
        );
      if (selectedResourceId === resource.id) connectionCheck = check;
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
      if (selectedResourceId === resource.id) connectionCheck = failedCheck;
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
    selectedResourceId = resource.id;
    void loadResourceDetails(resource.id);
    await testResourceConnection(resource);
  }

  async function createRelation() {
    if (!selectedResource || !relationTarget) return;
    relationBusy = true;
    onError('');
    try {
      await createResourceRelation(
        selectedResource.id,
        relationTarget,
        relationType
      );
      relationTarget = '';
      onNotice('资源关系已建立');
      await loadResourceDetails(selectedResource.id);
    } catch (error) {
      onError(describeError(error, '建立资源关系失败'));
    } finally {
      relationBusy = false;
    }
  }

  async function deleteRelation(relation: Relation) {
    if (!selectedResource) return;
    relationBusy = true;
    onError('');
    try {
      await removeResourceRelation(selectedResource.id, relation);
      onNotice('资源关系已删除');
      await loadResourceDetails(selectedResource.id);
    } catch (error) {
      onError(describeError(error, '删除资源关系失败'));
    } finally {
      relationBusy = false;
    }
  }

  async function deleteSelectedResource(resource = selectedResource) {
    if (!resource || !resourceCanManage(resource, 'resource:delete')) return;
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
        relations = [];
        topology = [];
      }
      onNotice('资源已删除');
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
          resource.id === id && resourceCanManage(resource, 'resource:delete')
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
        relations = [];
        topology = [];
      }
      onNotice(`已删除 ${ids.length} 个资源`);
    } catch (error) {
      onError(describeError(error, '批量删除资源失败'));
    } finally {
      resourceActionBusy = false;
    }
  }

  function requestResourceDelete(resource: Resource) {
    if (resourceCanManage(resource, 'resource:delete'))
      resourceDeleteTargets = [resource];
  }

  function requestSelectedResourcesDelete() {
    resourceDeleteTargets = selectedResourceIds
      .map((id) => resources.find((resource) => resource.id === id))
      .filter((resource): resource is Resource =>
        Boolean(resource && resourceCanManage(resource, 'resource:delete'))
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
  let resourceSubtype = '全部';
  let resourceSearch = '';
  let selectedCatalogTags: string[] = [];
  let resourceFilterQuery = '';
  let resourcePage = 1;
  $: resourcePageSize = $pageSizePreference;
  let previousResourceFilterSignature = '';
  let serverResourceItems: Resource[] = [];
  let resourceCatalogTotal = 0;
  let resourcePageLoading = false;
  let resourcePageError = '';
  let resourceRequestGeneration = 0;
  let handledResourceNavigationToken = 0;
  let resourceFieldValues: Record<string, string> = {};
  const resourceSearchFields = [
    { key: 'name', label: '名称', placeholder: '输入资源名称' },
    { key: 'kind', label: '类型', placeholder: '输入资源类型' },
    { key: 'subtype', label: '子类型', placeholder: '输入资源子类型' },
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
  $: if (
    resourceNavigationTarget &&
    resourceNavigationTarget.token !== handledResourceNavigationToken
  ) {
    handledResourceNavigationToken = resourceNavigationTarget.token;
    selectedResourceId = resourceNavigationTarget.id;
    resourceFilterQuery = `name:"${resourceNavigationTarget.name.replaceAll('"', '\\"')}"`;
    resourceFieldValues = { name: resourceNavigationTarget.name };
  }
  $: resourceSearchFieldPattern = resourceSearchFields
    .map((field) => field.key)
    .join('|');
  $: resourceFreeQuery = resourceFilterQuery
    .replace(
      new RegExp(
        `(?:^|\\s)(?:${resourceSearchFieldPattern}):(?:"[^"]*"|'[^']*'|\\S*)`,
        'g'
      ),
      ' '
    )
    .trim()
    .toLocaleLowerCase();
  $: resourceCatalogItems = serverResourceItems;
  $: resourceFilterSignature = `${selectedScopeId}|${resourceCategory}|${resourceSubtype}|${resourceFilterQuery}|${JSON.stringify(resourceFieldValues)}`;
  $: if (resourceFilterSignature !== previousResourceFilterSignature) {
    previousResourceFilterSignature = resourceFilterSignature;
    resourcePage = 1;
  }
  $: resourcePageCount = Math.max(
    1,
    Math.ceil(resourceCatalogTotal / resourcePageSize)
  );
  $: if (resourcePage > resourcePageCount) resourcePage = resourcePageCount;
  $: resourceListScopeIDs =
    resourceScopeIDs.length > 0
      ? resourceScopeIDs
      : ['__no_visible_resource_scope__'];
  $: resourceRequestSignature = `${resourceListScopeIDs.join(',')}|${resourceCategory}|${resourceSubtype}|${resourcePage}|${resourcePageSize}|${resourceFilterQuery}|${JSON.stringify(resourceFieldValues)}`;
  let previousResourceRequestSignature = '';
  $: if (
    !workflowOnly &&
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
        resourceCategory === '全部' ? '' : resourceCategory,
        resourcePage,
        resourcePageSize,
        query,
        resourceSubtype === '全部' ? '' : resourceSubtype,
        resourceListScopeIDs,
        resourceFieldValues
      );
      if (generation !== resourceRequestGeneration) return;
      serverResourceItems = result.items;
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
  function selectResourceCategory(category: string, subtype = '全部') {
    resourceCategory = category;
    resourceSubtype = subtype;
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
      await onWorkspaceReload();
    } finally {
      resourceRefreshBusy = false;
    }
  }
</script>

<section class="resources-layout" class:workflow-only={workflowOnly}>
  <ResourceCatalogRail
    resources={visibleResources}
    category={resourceCategory}
    subtype={resourceSubtype}
    {selectedCatalogTags}
    catalogQuery={resourceSearch}
    onCatalogQuery={(value) => (resourceSearch = value)}
    onToggleCatalogTag={toggleCatalogTag}
    onSelect={selectResourceCategory}
  />
  <section class="resource-workspace">
    <section class="panel resource-catalog-panel">
      <div class="resource-catalog-toolbar">
        <div class="resource-catalog-title">
          <h2>资源列表 <small>RESOURES</small></h2>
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
            on:click={toggleResourceAddMenu}
            aria-expanded={resourceAddMenuOpen}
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
          resources={resourceCatalogItems}
          {selectedResourceId}
          bind:selectedResourceIds
          {resourceConnectionChecks}
          {busy}
          {connectionBusyResourceIds}
          {resourceCanManage}
          {resourcePermissionLabel}
          {scopeType}
          {resourceScopeLabel}
          {resourceIcon}
          {mcpServerEndpointFor}
          onSelect={(resource) => void loadResourceDetails(resource.id)}
          onLoadSnapshot={(resourceId) => void loadMCPSnapshots(resourceId)}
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
              {resourceCanManage}
              {mcpServerEndpointFor}
              applicationReferences={applicationReferences[resource.id] ?? []}
              on:resourceupdate={(event) => {
                resources = resources.map((item) =>
                  item.id === event.detail.id ? event.detail : item
                );
              }}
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
    {#if resourceAddMenuOpen}
      <ModalDialog
        title={resourceWorkflowEditing() ? '编辑资源' : '新增资源'}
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
        description={resourceWorkflowEditing()
          ? '修改资源的连接配置、凭据和属性。'
          : '配置资源范围、连接信息和访问凭据。'}
        size="wide"
        dialogClass="resource-workflow-dialog"
        contentInset={false}
        autoHeight
        backLabel={resourceAddStep > 1 ? '上一步' : ''}
        confirmLabel={resourceAddStep === 1 ||
        (resourceAddStep === 2 && workflow)
          ? '下一步'
          : resourceWorkflowEditing()
            ? '保存'
            : '创建'}
        busyLabel={resourceWorkflowEditing() ? '保存中…' : '创建中…'}
        confirmDisabled={resourceAddStep === 3 && !selectedScopeId}
        {busy}
        message={resourceKind === 'Repository' &&
        (repositoryState.workflowError || repositoryState.previewMessage)
          ? repositoryState.workflowError || repositoryState.previewMessage
          : activeMessage}
        messageTone={resourceKind === 'Repository' &&
        (repositoryState.workflowError || repositoryState.previewMessage)
          ? 'error'
          : activeMessageTone}
        onCancel={cancelResourceWorkflow}
        onBack={() => {
          resourceAddStep -= 1;
        }}
        onConfirm={confirmResourceWorkflow}
      >
        <svelte:fragment slot="actions">
          {#if !resourceWorkflowEditing() && resourceAddStep === 3}<button
              class="secondary"
              type="button"
              disabled={busy}
              on:click={() => {
                resourceCreateStatus = 'disabled';
                confirmResourceWorkflow();
              }}>暂存</button
            >{/if}
        </svelte:fragment>
        <ResourceWorkflowPanel
          step={resourceAddStep}
          kind={resourceKind}
          subtype={resourceAddSubtype}
          hasReviewStep={Boolean(workflow)}
          {configurationComplete}
          basicConfigurationComplete={resourceBasicConfigurationComplete()}
          stepTitle={resourceAddStepTitle(
            resourceAddStep,
            resourceKind,
            resourceAddSubtype
          )}
          stepDescription={resourceAddStepDescription(
            resourceAddStep,
            resourceKind,
            resourceAddSubtype
          )}
          onSelectStep={(step: number) => {
            if (step === 3 && resourceAddStep !== 3)
              return confirmResourceWorkflow();
            resourceAddStep = step;
          }}
        >
          {#if resourceAddStep === 1}
            <ResourceBasicConfigStep
              bind:category={resourceAddCategory}
              bind:subtype={resourceAddSubtype}
              bind:name={resourceName}
              bind:labels={resourceLabels}
              scopeId={resourceCreateScopeId}
              scopeOptions={resourceWorkflowEditing()
                ? resourceUpdateScopeOptions
                : resourceCreateScopeOptions}
              categoryOptions={resourceCategoryOptions}
              subtypeOptions={resourceAddSubtypeOptions}
              bind:typeSelectionAttempted={resourceTypeSelectionAttempted}
              basicConfigurationAttempted={resourceBasicConfigurationAttempted}
              editing={resourceWorkflowEditing()}
              onSelectCategory={selectResourceAddCategory}
              onSelectSubtype={(subtype) => {
                resourceKind = resourceKindForSelection(
                  resourceAddCategory,
                  subtype
                );
                if (resourceKind === 'Kubernetes')
                  kubernetesState.connectionOverride = false;
                if (resourceKind === 'Host')
                  hostState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'PostgreSQL')
                  postgresqlState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'MySQL')
                  mysqlState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'Oracle')
                  oracleState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'OceanBase')
                  oceanBaseState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (isRedisCompatibleKind())
                  redisState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'Nacos')
                  nacosState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'Kafka')
                  kafkaState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'RocketMQ')
                  rocketMQState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'Elasticsearch')
                  elasticsearchState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'RabbitMQ')
                  rabbitMQState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'MinIO')
                  minIOState.accessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
              }}
              onSelectScope={(scopeId) => (resourceCreateScopeId = scopeId)}
            />
          {:else if resourceKind === 'MCP' && resourceAddStep === 2}
            <form
              id="resource-create-form"
              class="stack-form resource-create-form"
              on:submit|preventDefault={confirmResourceWorkflow}
            >
              <McpConnectionFields
                bind:url={mcpState.url}
                bind:token={mcpState.token}
                bind:requestHeaders={mcpState.requestHeaders}
                bind:toolAllowlist={mcpState.toolAllowlist}
                bind:timeoutSeconds={mcpState.timeoutSeconds}
                bind:maxResponseBytes={mcpState.maxResponseBytes}
                bind:tlsCA={mcpState.tlsCA}
                bind:tlsCert={mcpState.tlsCert}
                bind:tlsKey={mcpState.tlsKey}
                bind:skipTLSVerify={mcpState.tlsSkipVerify}
                configurationAttempted={mcpState.configurationAttempted}
                headersError={mcpHeadersError()}
              />
            </form>
          {:else if resourceKind === 'MCP' && resourceAddStep === 3}
            <McpReviewStep
              transport={mcpState.transport}
              url={mcpState.url}
              tokenConfigured={Boolean(mcpState.token.trim())}
              headerCount={mcpHeaderCount()}
              toolAllowlist={mcpState.toolAllowlist}
              timeoutSeconds={mcpState.timeoutSeconds}
              maxResponseBytes={mcpState.maxResponseBytes}
              testStatus={mcpState.draftTest?.result?.status ?? ''}
              testError={mcpState.draftTest?.error ?? ''}
              toolCount={mcpState.draftTest?.result?.tools.length ?? 0}
              latency={mcpState.draftTest?.result?.latency_ms}
            />
          {:else if resourceKind === 'Docker' && resourceAddStep === 2}
            <DockerConnectionStep
              bind:accessMode={dockerState.accessMode}
              bind:daemonType={dockerState.daemonType}
              bind:namespace={dockerState.namespace}
              bind:host={dockerState.host}
              bind:timeoutSeconds={dockerState.timeoutSeconds}
              bind:caBase64={dockerState.caBase64}
              bind:certBase64={dockerState.certBase64}
              bind:keyBase64={dockerState.keyBase64}
              bind:skipTLSVerify={dockerState.skipTLSVerify}
              bind:connectionOverride={dockerState.agentConnectionOverride}
              bind:mcpServerResourceId={dockerState.mcpResourceId}
              mcpServers={dockerMCPs}
              allowAddMCP={!dockerState.editingResourceId}
              configurationAttempted={dockerState.configurationAttempted}
              credentialLoading={dockerState.credentialLoading}
              credentialConfigured={Boolean(
                resources.find(
                  (item) => item.id === dockerState.editingResourceId
                )?.credential_configured
              )}
              onConfigurationChange={resetDockerDraftTest}
              onAddMCP={openMCPWorkflowFromConnection}
            />
          {:else if resourceKind === 'Docker' && resourceAddStep === 3}
            <DockerReviewStep
              accessMode={dockerState.accessMode}
              connectionOverride={dockerState.agentConnectionOverride}
              host={dockerState.host}
              skipTLSVerify={dockerState.skipTLSVerify}
              mcpServerName={dockerMCPName()}
              credentialConfigured={Boolean(
                dockerState.caBase64.trim() ||
                dockerState.certBase64.trim() ||
                dockerState.keyBase64.trim()
              )}
              scopeSummary={activeScopeSummary()}
              labelsConfigured={Boolean(resourceLabels.trim())}
              testBusy={dockerState.draftTestBusy}
              testStatus={dockerState.draftTest?.status ?? ''}
              testMessage={dockerState.draftTest?.message ?? ''}
              testError={dockerState.draftTest?.error ?? ''}
              testLatency={dockerState.draftTest?.latency}
              testToolCount={dockerState.draftTest?.toolCount ?? 0}
              onSubmit={confirmResourceWorkflow}
            />
          {:else if resourceKind === 'Kubernetes' && resourceAddStep === 2}
            <KubernetesConnectionStep
              isAgent={kubernetesIsAgent()}
              bind:connectionOverride={kubernetesState.connectionOverride}
              bind:connectionMode={kubernetesState.connectionMode}
              bind:server={kubernetesState.server}
              bind:caBase64={kubernetesState.caBase64}
              bind:token={kubernetesState.token}
              bind:certBase64={kubernetesState.certBase64}
              bind:keyBase64={kubernetesState.keyBase64}
              bind:kubeconfig={kubernetesState.kubeconfig}
              bind:skipTLSVerify={kubernetesState.skipTLSVerify}
              bind:mcpServerResourceId={kubernetesState.mcpResourceId}
              mcpServers={kubernetesMCPs}
              allowAddMCP={!kubernetesState.editingResourceId}
              configurationAttempted={kubernetesState.configurationAttempted}
              credentialLoading={kubernetesState.credentialLoading}
              credentialConfigured={Boolean(
                resources.find(
                  (item) => item.id === kubernetesState.editingResourceId
                )?.credential_configured
              )}
              onConfigurationChange={() => (kubernetesState.draftTest = null)}
              onAddMCP={openMCPWorkflowFromConnection}
            />
          {:else if resourceKind === 'Kubernetes' && resourceAddStep === 3}
            <KubernetesReviewStep
              {resourceName}
              isAgent={kubernetesIsAgent()}
              connectionOverride={kubernetesState.connectionOverride}
              connectionMode={kubernetesState.connectionMode}
              server={kubernetesState.server}
              mcpServerName={resources.find(
                (r) => r.id === kubernetesState.mcpResourceId
              )?.name ?? ''}
              credentialConfigured={Boolean(
                kubernetesState.kubeconfig.trim() ||
                kubernetesState.token.trim() ||
                kubernetesState.caBase64.trim() ||
                kubernetesState.certBase64.trim() ||
                kubernetesState.keyBase64.trim()
              )}
              scopeSummary={activeScopeSummary()}
              labelsConfigured={Boolean(resourceLabels.trim())}
              testBusy={kubernetesState.draftTestBusy}
              testStatus={kubernetesState.draftTest?.status ?? ''}
              testMessage={kubernetesState.draftTest?.message ?? ''}
              testError={kubernetesState.draftTest?.error ?? ''}
              testLatency={kubernetesState.draftTest?.latency}
              onSubmit={confirmResourceWorkflow}
            />
          {:else if resourceKind === 'Host' && resourceAddStep === 2}
            <HostConnectionStep
              accessMode={hostState.accessMode}
              bind:host={hostState.host}
              bind:port={hostState.port}
              bind:username={hostState.username}
              bind:authMethod={hostState.authMethod}
              bind:password={hostState.password}
              bind:privateKey={hostState.privateKey}
              bind:passphrase={hostState.passphrase}
              bind:knownHosts={hostState.knownHosts}
              bind:timeoutSeconds={hostState.timeoutSeconds}
              bind:mcpServerResourceId={hostState.mcpResourceId}
              bind:connectionOverride={hostState.connectionOverride}
              mcpServers={dockerMCPs}
              allowAddMCP={!hostState.editingResourceId}
              configurationAttempted={hostState.configurationAttempted}
              credentialLoading={hostState.credentialLoading}
              credentialConfigured={Boolean(
                resources.find(
                  (item) => item.id === hostState.editingResourceId
                )?.credential_configured
              )}
              onConfigurationChange={resetHostDraftTest}
              onAddMCP={openMCPWorkflowFromConnection}
            />
          {:else if resourceKind === 'Host' && resourceAddStep === 3}
            <HostReviewStep
              {resourceName}
              accessMode={hostState.accessMode}
              connectionOverride={hostState.connectionOverride}
              host={hostState.host}
              authMethod={hostState.authMethod}
              credentialConfigured={Boolean(
                hostState.password.trim() ||
                hostState.privateKey.trim() ||
                hostState.knownHosts.trim()
              )}
              mcpServerName={hostMCPName()}
              scopeSummary={activeScopeSummary()}
              labelsConfigured={Boolean(resourceLabels.trim())}
              testBusy={hostState.draftTestBusy}
              testStatus={hostState.draftTest?.status ?? ''}
              testMessage={hostState.draftTest?.message ?? ''}
              testError={hostState.draftTest?.error ?? ''}
              testLatency={hostState.draftTest?.latency}
              onSubmit={confirmResourceWorkflow}
            />
          {:else if ['PostgreSQL', 'MySQL', 'Oracle', 'OceanBase'].includes(resourceKind)}
            <DatabaseSteps
              {resourceKind}
              {resourceAddStep}
              {resourceName}
              {resources}
              {dockerMCPs}
              {confirmResourceWorkflow}
              {hasSavedResourceCredential}
              bind:postgresqlState
              bind:mysqlState
              bind:oracleState
              bind:oceanBaseState
            />
          {:else if ['Kafka', 'RocketMQ', 'Elasticsearch', 'RabbitMQ', 'NATS', 'MinIO', 'Redis', 'Nacos', 'TongRDS'].includes(resourceKind)}
            <ConnectorSteps
              {resourceKind}
              {resourceAddStep}
              {resourceName}
              {resources}
              {dockerMCPs}
              {confirmResourceWorkflow}
              {hasSavedResourceCredential}
              bind:kafkaState
              bind:rocketMQState
              bind:elasticsearchState
              bind:rabbitMQState
              bind:natsState
              bind:minIOState
              bind:redisState
              bind:nacosState
            />
          {:else if resourceKind === 'Repository' && resourceAddStep === 2}
            <RepositoryConnectionStep
              subtype={resourceAddSubtype}
              bind:url={repositoryState.url}
              bind:username={repositoryState.username}
              bind:password={repositoryState.password}
              credentialConfigured={Boolean(
                repositoryState.existingResource?.credential_configured
              )}
              editing={Boolean(repositoryState.editingResourceId)}
              bundleConfigured={repositoryState.bundleConfigured ||
                repositoryState.bundleUploaded}
              bind:defaultBranch={repositoryState.defaultBranch}
              branches={repositoryState.previewBranches}
              selectedBranch={repositoryState.selectedBranch}
              selectedCommit={repositoryState.selectedCommit}
              loadingRevisions={repositoryState.revisionLoading}
              previewBusy={repositoryState.previewBusy}
              configurationAttempted={repositoryState.configurationAttempted}
              on:revisionsneeded={queueRepositoryRevisions}
              on:revisionchange={(event) => {
                invalidateRepositoryPreview();
                repositoryState.selectedBranch = event.detail.branch;
                repositoryState.selectedCommit = event.detail.commitID;
                repositoryState.defaultBranch = event.detail.branch;
              }}
              on:preview={() => void previewRepositoryDraft()}
              on:input={() => {
                invalidateRepositoryPreview();
                repositoryState.selectedBranch = '';
                repositoryState.selectedCommit = '';
                queueRepositoryRevisions();
              }}
            />
            {#if resourceAddSubtype === 'Bundle'}
              <section
                class="repository-upload-section"
                class:invalid={repositoryState.configurationAttempted &&
                  !repositoryState.bundleConfigured &&
                  !repositoryState.bundleUploaded}
                data-error={repositoryState.configurationAttempted &&
                !repositoryState.bundleConfigured &&
                !repositoryState.bundleUploaded
                  ? '请上传 Bundle 文件。'
                  : undefined}
              >
                <header>
                  <strong
                    >上传 Bundle<i class="required-mark" aria-hidden="true">*</i
                    ></strong
                  >
                  <span class="repository-upload-note"
                    >{repositoryState.bundleUploading ||
                    repositoryState.bundleUploadStatus === '完成'
                      ? repositoryState.bundleUploadStatus
                      : repositoryState.previewBusy
                        ? '正在预览仓库内容。'
                        : repositoryState.bundleConfigured &&
                            !repositoryState.bundleFile
                          ? '已有 Bundle，可上传新文件替换。'
                          : repositoryState.bundleUploaded
                            ? 'Bundle 已上传。'
                            : '选择或拖入 Bundle 文件。'}
                    <RepositoryBundleGuide /></span
                  >
                </header>
                <FileUpload
                  bind:file={repositoryState.bundleFile}
                  accept=".bundle,application/octet-stream"
                  ariaLabel="选择 Git Bundle 文件"
                  placeholder={repositoryState.bundleFile?.name ??
                    '选择或拖入 Bundle 文件'}
                  showUploadButton
                  uploading={repositoryState.bundleUploading}
                  uploadProgress={repositoryState.bundleUploadProgress}
                  uploadStatus={repositoryState.bundleUploadStatus}
                  disabled={repositoryState.previewBusy}
                  on:upload={() => void uploadRepositoryFromWorkflow()}
                  on:change={() => {
                    repositoryState.bundleUploaded = false;
                    repositoryState.bundleUploadProgress = null;
                    repositoryState.bundleUploadStatus = '';
                    repositoryState.previewVisible = false;
                    repositoryState.previewEntries = [];
                    repositoryState.previewDirectories = [];
                    repositoryState.selectedBranch = '';
                    repositoryState.selectedCommit = '';
                    repositoryState.workflowError = '';
                  }}
                />
              </section>
            {/if}
            <RepositoryPreviewContent
              title="仓库预览"
              subtitle={resourceAddSubtype === 'Bundle'
                ? '可在右侧选择分支和 commit'
                : '选择分支和 commit 后将即时更新目录'}
              entries={repositoryState.previewEntries}
              loadedDirectories={repositoryState.previewDirectories}
              branches={repositoryState.previewBranches}
              bind:selectedBranch={repositoryState.selectedBranch}
              bind:selectedCommit={repositoryState.selectedCommit}
              revisionEditable={repositoryState.previewVisible}
              showRefresh
              refreshLabel="刷新"
              showRevisionSelector={resourceAddSubtype !== 'Git'}
              showPreviewArea={repositoryState.previewVisible ||
                repositoryState.previewBusy ||
                repositoryState.bundleUploading ||
                Boolean(repositoryState.previewMessage)}
              busy={repositoryState.previewBusy ||
                repositoryState.bundleUploading}
              busyMessage={repositoryState.bundleUploading
                ? repositoryState.bundleUploadStatus || '正在处理 Bundle…'
                : '正在预览仓库内容…'}
              failed={Boolean(repositoryState.previewMessage)}
              on:refresh={() =>
                resourceAddSubtype === 'Git'
                  ? void previewRepositoryDraft()
                  : void previewRepository(
                      repositoryState.activeResourceId,
                      repositoryState.selectedBranch,
                      repositoryState.selectedCommit
                    )}
              on:revisionchange={selectRepositoryRevision}
              on:directoryopen={(event) =>
                void loadRepositoryDirectory(event.detail.path)}
            />
          {:else if resourceKind === 'Repository' && resourceAddStep === 3}
            <RepositoryReviewStep
              {resourceName}
              subtype={resourceAddSubtype}
              url={repositoryState.url}
              defaultBranch={repositoryState.defaultBranch}
              commitID={repositoryState.selectedCommit}
              credentialConfigured={Boolean(
                repositoryState.username.trim() ||
                repositoryState.password ||
                repositoryState.existingResource?.credential_configured
              )}
              scopeSummary={activeScopeSummary()}
              labelsConfigured={Boolean(
                Object.keys(parseLabels(resourceLabels)).length
              )}
              bundleConfigured={repositoryState.bundleConfigured}
              storageBackend={repositoryState.connectionCheck?.endpoint ?? ''}
              testBusy={resourceAddSubtype === 'Git'
                ? Boolean(repositoryState.draftTest?.busy)
                : connectionBusyResourceIds.includes(
                    repositoryState.activeResourceId
                  )}
              testStatus={resourceAddSubtype === 'Git'
                ? (repositoryState.draftTest?.status ?? '')
                : (repositoryState.connectionCheck?.status ?? '')}
              testMessage={resourceAddSubtype === 'Git'
                ? (repositoryState.draftTest?.message ?? '')
                : (repositoryState.connectionCheck?.message ?? '')}
              testError={resourceAddSubtype === 'Git'
                ? (repositoryState.draftTest?.error ??
                  repositoryState.previewMessage)
                : repositoryState.connectionCheck?.status === 'failed'
                  ? repositoryState.connectionCheck.message
                  : ''}
              testLatency={resourceAddSubtype === 'Git'
                ? (repositoryState.draftTest?.latency ?? 0)
                : (repositoryState.connectionCheck?.latency_ms ?? 0)}
            />
          {:else if selectedResource?.kind === 'MCP'}
            <div class="mcp-resource-form editor-mcp-form">
              <div class="form-row">
                <FormField label="资源名称" required
                  ><TextInput
                    bind:value={editResourceName}
                    required
                    ariaLabel="资源名称"
                  /></FormField
                >
              </div>
              <FormField label="标签" asLabel={false}
                ><TextInput
                  bind:value={editResourceLabels}
                  tagged
                  placeholder="填写 key=value、key:value 或 key，按回车确认"
                  ariaLabel="资源标签"
                /></FormField
              >
              <McpConnectionFields
                bind:url={mcpState.url}
                bind:token={mcpState.token}
                bind:requestHeaders={mcpState.requestHeaders}
                bind:toolAllowlist={mcpState.toolAllowlist}
                bind:timeoutSeconds={mcpState.timeoutSeconds}
                bind:maxResponseBytes={mcpState.maxResponseBytes}
                bind:tlsCA={mcpState.tlsCA}
                bind:tlsCert={mcpState.tlsCert}
                bind:tlsKey={mcpState.tlsKey}
                bind:skipTLSVerify={mcpState.tlsSkipVerify}
                tokenPlaceholder="留空保持原凭据"
              />
            </div>
          {:else}
            <form
              id="resource-create-form"
              class="stack-form resource-create-form"
              on:submit|preventDefault={confirmResourceWorkflow}
            >
              <ResourceSchemaFields
                schema={createSchema}
                showTimeout={resourceSupportsEndpointTimeout(resourceKind)}
                bind:timeoutSeconds={genericTimeoutSeconds}
                bind:values={resourceConfigValues}
                bind:sensitiveValues={resourceSensitiveValues}
                bind:rawConfig={resourceConfig}
                isRequired={resourceSchemaFieldRequired}
                configurationAttempted={resourceBasicConfigurationAttempted}
              />
              {#if resourceKind === 'KnowledgeBase' && resourceAddSubtype === 'Agent'}
                <FormField label="知识检索 MCP 服务" required>
                  <DropdownSelect
                    bind:value={knowledgeMCPResourceID}
                    options={dockerMCPs.map((item) => ({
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
    {/if}
    <ResourceDetailPanel
      {selectedResource}
      {selectedSchema}
      {resourceEditorOpen}
      {selectedResourceCanDelete}
      {selectedResourceHasConnector}
      {selectedResourceCanUpdate}
      {busy}
      {resourceActionBusy}
      {connectionBusy}
      {connectionCheck}
      {relationBusy}
      {relations}
      {topology}
      {resources}
      bind:relationTarget
      bind:relationType
      bind:knowledgeSubtype={editKnowledgeSubtype}
      bind:knowledgeMCPResourceID
      bind:mcpURL={mcpState.url}
      bind:mcpToken={mcpState.token}
      bind:mcpRequestHeaders={mcpState.requestHeaders}
      bind:mcpToolAllowlist={mcpState.toolAllowlist}
      bind:mcpTimeoutSeconds={mcpState.timeoutSeconds}
      bind:mcpMaxResponseBytes={mcpState.maxResponseBytes}
      bind:mcpTLSCA={mcpState.tlsCA}
      bind:mcpTLSCert={mcpState.tlsCert}
      bind:mcpTLSKey={mcpState.tlsKey}
      bind:mcpTLSSkipVerify={mcpState.tlsSkipVerify}
      bind:editResourceName
      bind:editResourceLabels
      editScopeId={editResourceScopeId}
      scopeOptions={resourceUpdateScopeOptions}
      onSelectScope={(scopeId) => (editResourceScopeId = scopeId)}
      bind:editResourceConfig
      bind:resourceConfigValues
      bind:editResourceSensitiveValues
      bind:genericTimeoutSeconds
      {capabilityName}
      {formatDate}
      {scopeName}
      {resourceCategoryFor}
      {resourceSubtypeFor}
      {resourceSchemaFieldRequired}
      onDelete={() =>
        selectedResource && requestResourceDelete(selectedResource)}
      onTestConnection={testSelectedResourceConnection}
      onUpdate={updateSelectedResource}
      onCreateRelation={createRelation}
      onDeleteRelation={deleteRelation}
    />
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
