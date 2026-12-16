<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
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
  import PostgreSQLConnectionStep from './PostgreSQLConnectionStep.svelte';
  import PostgreSQLReviewStep from './PostgreSQLReviewStep.svelte';
  import MySQLConnectionStep from './MySQLConnectionStep.svelte';
  import MySQLReviewStep from './MySQLReviewStep.svelte';
  import OracleConnectionStep from './OracleConnectionStep.svelte';
  import OracleReviewStep from './OracleReviewStep.svelte';
  import OceanBaseConnectionStep from './OceanBaseConnectionStep.svelte';
  import OceanBaseReviewStep from './OceanBaseReviewStep.svelte';
  import RedisConnectionStep from './RedisConnectionStep.svelte';
  import RedisReviewStep from './RedisReviewStep.svelte';
  import NacosConnectionStep from './NacosConnectionStep.svelte';
  import NacosReviewStep from './NacosReviewStep.svelte';
  import KafkaConnectionStep from './KafkaConnectionStep.svelte';
  import KafkaReviewStep from './KafkaReviewStep.svelte';
  import RocketMQConnectionStep from './RocketMQConnectionStep.svelte';
  import RocketMQReviewStep from './RocketMQReviewStep.svelte';
  import ElasticsearchConnectionStep from './ElasticsearchConnectionStep.svelte';
  import ElasticsearchReviewStep from './ElasticsearchReviewStep.svelte';
  import RabbitMQConnectionStep from './RabbitMQConnectionStep.svelte';
  import RabbitMQReviewStep from './RabbitMQReviewStep.svelte';
  import NATSConnectionStep from './NATSConnectionStep.svelte';
  import NATSReviewStep from './NATSReviewStep.svelte';
  import MinIOConnectionStep from './MinIOConnectionStep.svelte';
  import MinIOReviewStep from './MinIOReviewStep.svelte';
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
    testDraftPostgreSQL,
    testDraftMySQL,
    testDraftOracle,
    testDraftOceanBase,
    testDraftRedis,
    testDraftTongRDS,
    testDraftNacos,
    testDraftKafka,
    testDraftRocketMQ,
    testDraftElasticsearch,
    testDraftRabbitMQ,
    testDraftNATS,
    testDraftMinIO,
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
  import { api, request, uploadWithProgressEvents } from '../../lib/api';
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

  type BundleUploadPayload = {
    commit_id?: string;
    default_branch?: string;
    storage_key?: string;
    storage_backend?: string;
    preview?: RepositoryPreviewPayload;
  };

  type ResourceDraftTestState = {
    busy?: boolean;
    status?: string;
    message?: string;
    latency?: number;
    error?: string;
    signature?: string;
    result?: MCPSnapshot;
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
  let autoSummaryTestKey = '';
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
  let editingDockerResourceId = '';
  let editingKubernetesResourceId = '';
  let editingHostResourceId = '';
  let mcpTransport = 'streamable_http';
  let mcpURL = '';
  let mcpToken = '';
  let mcpRequestHeaders = '';
  let mcpToolAllowlist = '';
  let mcpTimeoutSeconds = 120;
  let mcpMaxResponseBytes = 4 * 1024 * 1024;
  let mcpTLSCA = '';
  let mcpTLSCert = '';
  let mcpTLSKey = '';
  let mcpTLSSkipVerify = false;
  let mcpDraftTest: ResourceDraftTestState | null = null;
  let mcpDraftTestBusy = false;
  let mcpConfigurationAttempted = false;
  let resourceTypeSelectionAttempted = false;
  let resourceBasicConfigurationAttempted = false;
  let dockerAccessMode: DockerAccessMode = 'direct';
  let dockerDaemonType: 'dockerd' | 'containerd' = 'dockerd';
  let dockerNamespace = 'k8s.io';
  let dockerHost = '';
  let dockerTimeoutSeconds = 10;
  let dockerCABase64 = '';
  let dockerCertBase64 = '';
  let dockerKeyBase64 = '';
  let dockerSkipTLSVerify = false;
  let dockerMCPResourceId = '';
  let dockerAgentConnectionOverride = false;
  let dockerConfigurationAttempted = false;
  let dockerCredentialLoading = false;
  let dockerDraftTestBusy = false;
  let dockerDraftTest: {
    status?: string;
    message?: string;
    error?: string;
    latency?: number;
    toolCount?: number;
  } | null = null;
  let kubernetesConnectionMode: KubernetesConnectionMode = 'kubeconfig';
  let kubernetesServer = '';
  let kubernetesCABase64 = '';
  let kubernetesToken = '';
  let kubernetesCertBase64 = '';
  let kubernetesKeyBase64 = '';
  let kubernetesKubeconfig = '';
  let kubernetesSkipTLSVerify = false;
  let kubernetesMCPResourceId = '';
  let kubernetesConnectionOverride = false;
  let kubernetesConfigurationAttempted = false;
  let kubernetesCredentialLoading = false;
  let kubernetesDraftTestBusy = false;
  let kubernetesDraftTest: ResourceDraftTestState | null = null;
  let hostAccessMode: HostAccessMode = 'direct';
  let hostHost = '';
  let hostPort = 22;
  let hostUsername = '';
  let hostAuthMethod: 'password' | 'key' = 'password';
  let hostPassword = '';
  let hostPrivateKey = '';
  let hostPassphrase = '';
  let hostKnownHosts = '';
  let hostTimeoutSeconds = 30;
  let hostMCPResourceId = '';
  let hostConnectionOverride = false;
  let hostConfigurationAttempted = false;
  let hostCredentialLoading = false;
  let hostDraftTestBusy = false;
  let hostDraftTest: ResourceDraftTestState | null = null;
  let postgresqlAccessMode: 'direct' | 'agent' = 'direct';
  let postgresqlHost = '';
  let postgresqlPort = 5432;
  let postgresqlDatabase = '';
  let postgresqlUsername = '';
  let postgresqlPassword = '';
  let postgresqlTimeoutSeconds = 10;
  let postgresqlMCPResourceId = '';
  let postgresqlConfigurationAttempted = false;
  let postgresqlDraftTest: ResourceDraftTestState | null = null;
  let editingPostgreSQLResourceId = '';
  let mysqlAccessMode: 'direct' | 'agent' = 'direct';
  let mysqlHost = '';
  let mysqlPort = 3306;
  let mysqlDatabase = '';
  let mysqlUsername = '';
  let mysqlPassword = '';
  let mysqlTimeoutSeconds = 10;
  let mysqlMCPResourceId = '';
  let mysqlConfigurationAttempted = false;
  let mysqlDraftTest: ResourceDraftTestState | null = null;
  let editingMySQLResourceId = '';
  let oracleAccessMode: 'direct' | 'agent' = 'direct';
  let oracleHost = '';
  let oraclePort = 1521;
  let oracleServiceName = '';
  let oracleSID = '';
  let oracleUsername = '';
  let oraclePassword = '';
  let oracleTimeoutSeconds = 10;
  let oracleTLS = false;
  let oracleMCPResourceId = '';
  let oracleConfigurationAttempted = false;
  let oracleDraftTest: ResourceDraftTestState | null = null;
  let editingOracleResourceId = '';
  let oceanBaseAccessMode: 'direct' | 'agent' = 'direct';
  let oceanBaseMode: 'mysql' | 'oracle' = 'mysql';
  let oceanBaseHost = '';
  let oceanBasePort = 2883;
  let oceanBaseDatabase = '';
  let oceanBaseServiceName = '';
  let oceanBaseUsername = '';
  let oceanBasePassword = '';
  let oceanBaseTimeoutSeconds = 10;
  let oceanBaseMCPResourceId = '';
  let oceanBaseConfigurationAttempted = false;
  let oceanBaseDraftTest: ResourceDraftTestState | null = null;
  let editingOceanBaseResourceId = '';
  let redisAccessMode: 'direct' | 'agent' = 'direct';
  let redisHost = '';
  let redisPort = 6379;
  let redisDatabase = 0;
  let redisUsername = '';
  let redisPassword = '';
  let redisTimeoutSeconds = 10;
  let redisMCPResourceId = '';
  let redisConfigurationAttempted = false;
  let redisDraftTest: ResourceDraftTestState | null = null;
  let editingRedisResourceId = '';
  let nacosAccessMode: 'direct' | 'agent' = 'direct';
  let nacosHost = '';
  let nacosPort = 8848;
  let nacosScheme = 'http';
  let nacosContextPath = '/nacos';
  let nacosUsername = '';
  let nacosPassword = '';
  let nacosAccessToken = '';
  let nacosTimeoutSeconds = 10;
  let nacosMCPResourceId = '';
  let nacosConfigurationAttempted = false;
  let nacosDraftTest: ResourceDraftTestState | null = null;
  let editingNacosResourceId = '';
  let kafkaAccessMode: 'direct' | 'agent' = 'direct';
  let kafkaBrokers = '';
  let kafkaTLS = false;
  let kafkaTLSServerName = '';
  let kafkaUsername = '';
  let kafkaPassword = '';
  let kafkaTimeoutSeconds = 10;
  let kafkaMCPResourceId = '';
  let kafkaConfigurationAttempted = false;
  let kafkaDraftTest: ResourceDraftTestState | null = null;
  let editingKafkaResourceId = '';
  let rocketMQAccessMode: 'direct' | 'agent' = 'direct';
  let rocketMQNameServers = '';
  let rocketMQBrokerAddress = '';
  let rocketMQNamespace = '';
  let rocketMQAccessKey = '';
  let rocketMQSecretKey = '';
  let rocketMQTimeoutSeconds = 10;
  let rocketMQMCPResourceId = '';
  let rocketMQConfigurationAttempted = false;
  let rocketMQDraftTest: ResourceDraftTestState | null = null;
  let editingRocketMQResourceId = '';
  let elasticsearchAccessMode: 'direct' | 'agent' = 'direct';
  let elasticsearchURL = '';
  let elasticsearchUsername = '';
  let elasticsearchPassword = '';
  let elasticsearchTLSInsecure = false;
  let elasticsearchTimeoutSeconds = 10;
  let elasticsearchMCPResourceId = '';
  let elasticsearchConfigurationAttempted = false;
  let elasticsearchDraftTest: ResourceDraftTestState | null = null;
  let editingElasticsearchResourceId = '';
  let rabbitMQAccessMode: 'direct' | 'agent' = 'direct';
  let rabbitMQURL = '';
  let rabbitMQUsername = '';
  let rabbitMQPassword = '';
  let rabbitMQTimeoutSeconds = 10;
  let rabbitMQTLSInsecure = false;
  let rabbitMQMCPResourceId = '';
  let rabbitMQConfigurationAttempted = false;
  let rabbitMQDraftTest: ResourceDraftTestState | null = null;
  let editingRabbitMQResourceId = '';
  let natsAccessMode: 'direct' | 'agent' = 'direct';
  let natsURL = '';
  let natsMonitoringURL = '';
  let natsUsername = '';
  let natsPassword = '';
  let natsToken = '';
  let natsTLSInsecure = false;
  let natsTimeoutSeconds = 10;
  let natsMCPResourceId = '';
  let natsConfigurationAttempted = false;
  let natsDraftTest: ResourceDraftTestState | null = null;
  let editingNATSResourceId = '';
  let minIOAccessMode: 'direct' | 'agent' = 'direct';
  let minIOEndpoint = '';
  let minIOAccessKey = '';
  let minIOSecretKey = '';
  let minIOSessionToken = '';
  let minIORegion = '';
  let minIOSecure = false;
  let minIOTimeoutSeconds = 10;
  let minIOMCPResourceId = '';
  let minIOConfigurationAttempted = false;
  let minIODraftTest: ResourceDraftTestState | null = null;
  let editingMinIOResourceId = '';
  let repositoryURL = '';
  let repositoryUsername = '';
  let repositoryPassword = '';
  let repositoryDefaultBranch = 'main';
  let repositoryBundleFile: File | null = null;
  let repositoryBundleUploading = false;
  let repositoryBundleUploadProgress: number | null = null;
  let repositoryBundleUploadStatus = '';
  let repositoryBundleUploaded = false;
  let repositoryBundleUploadedResourceId = '';
  let repositoryConfigurationAttempted = false;
  let editingRepositoryResourceId = '';
  let repositoryPreviewEntries: Array<{
    path: string;
    type: string;
    size?: number;
  }> = [];
  let repositoryPreviewBranches: RepositoryBranchRevision[] = [];
  let repositoryPreviewDirectories: string[] = [];
  const repositoryPreviewController = createRepositoryPreviewController();
  let repositoryRevisionLoading = false;
  let repositorySelectedBranch = '';
  let repositorySelectedCommit = '';
  let repositoryPreviewVisible = false;
  let repositoryPreviewBusy = false;
  let repositoryPreviewMessage = '';
  let repositoryWorkflowError = '';
  let repositoryDraftTest: {
    status?: string;
    message?: string;
    error?: string;
    busy?: boolean;
    latency?: number;
  } | null = null;
  let repositoryActiveResourceId = '';
  let repositoryExistingResource: Resource | null = null;
  let repositoryBundleConfigured = false;
  let repositoryConnectionCheck: ConnectionCheck | null = null;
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
  $: repositoryActiveResourceId =
    repositoryBundleUploadedResourceId || editingRepositoryResourceId;
  $: repositoryExistingResource =
    resources.find((item) => item.id === repositoryActiveResourceId) ?? null;
  $: repositoryBundleConfigured = Boolean(
    repositoryBundleUploadedResourceId ||
    repositoryExistingResource?.config?.storage_key
  );
  $: repositoryConnectionCheck = repositoryActiveResourceId
    ? (resourceConnectionChecks[repositoryActiveResourceId] ?? null)
    : null;
  $: childSurfaceActive = resourceAddMenuOpen || resourceEditorOpen;
  $: if (!resourceAddMenuOpen || resourceKind !== 'Repository') {
    repositoryPreviewController.cancel();
    repositoryRevisionLoading = false;
    repositoryPreviewBusy = false;
  }
  $: if (workflowRequest && workflowRequest.id !== handledWorkflowRequestId) {
    handledWorkflowRequestId = workflowRequest.id;
    openRequestedResourceWorkflow(workflowRequest);
  }
  $: if (
    !resourceAddMenuOpen ||
    !(
      (resourceKind === 'MCP' && resourceAddStep === 3) ||
      (resourceKind === 'Docker' && resourceAddStep === 3) ||
      (resourceKind === 'Kubernetes' && resourceAddStep === 3) ||
      (resourceKind === 'Host' && resourceAddStep === 3) ||
      (resourceKind === 'PostgreSQL' && resourceAddStep === 3) ||
      (resourceKind === 'MySQL' && resourceAddStep === 3) ||
      (resourceKind === 'Oracle' && resourceAddStep === 3) ||
      (resourceKind === 'OceanBase' && resourceAddStep === 3) ||
      (isRedisCompatibleKind() && resourceAddStep === 3) ||
      (resourceKind === 'Kafka' && resourceAddStep === 3) ||
      (resourceKind === 'RocketMQ' && resourceAddStep === 3) ||
      (resourceKind === 'Nacos' && resourceAddStep === 3) ||
      (resourceKind === 'Elasticsearch' && resourceAddStep === 3) ||
      (resourceKind === 'RabbitMQ' && resourceAddStep === 3) ||
      (resourceKind === 'NATS' && resourceAddStep === 3) ||
      (resourceKind === 'MinIO' && resourceAddStep === 3)
    )
  )
    autoSummaryTestKey = '';
  $: if (
    resourceAddMenuOpen &&
    resourceKind !== 'MinIO' &&
    ((resourceKind === 'MCP' && resourceAddStep === 3) ||
      (resourceKind === 'Docker' && resourceAddStep === 3) ||
      (resourceKind === 'Kubernetes' && resourceAddStep === 3) ||
      (resourceKind === 'Host' && resourceAddStep === 3) ||
      (resourceKind === 'PostgreSQL' && resourceAddStep === 3) ||
      (resourceKind === 'MySQL' && resourceAddStep === 3) ||
      (resourceKind === 'Oracle' && resourceAddStep === 3) ||
      (resourceKind === 'OceanBase' && resourceAddStep === 3) ||
      (isRedisCompatibleKind() && resourceAddStep === 3) ||
      (resourceKind === 'Kafka' && resourceAddStep === 3) ||
      (resourceKind === 'RocketMQ' && resourceAddStep === 3) ||
      (resourceKind === 'Nacos' && resourceAddStep === 3) ||
      (resourceKind === 'Elasticsearch' && resourceAddStep === 3) ||
      (resourceKind === 'RabbitMQ' && resourceAddStep === 3) ||
      (resourceKind === 'NATS' && resourceAddStep === 3) ||
      (resourceKind === 'MinIO' && resourceAddStep === 3))
  ) {
    const key = `${resourceKind}:${resourceAddStep}:${
      resourceKind === 'MCP'
        ? mcpDraftSignature()
        : resourceKind === 'Docker'
          ? JSON.stringify(dockerDraft())
          : resourceKind === 'Kubernetes'
            ? JSON.stringify(kubernetesDraft())
            : resourceKind === 'Host'
              ? JSON.stringify(hostDraft())
              : resourceKind === 'PostgreSQL'
                ? JSON.stringify(postgresqlDraft())
                : resourceKind === 'MySQL'
                  ? JSON.stringify({
                      accessMode: mysqlAccessMode,
                      host: mysqlHost,
                      port: mysqlPort,
                      database: mysqlDatabase,
                      username: mysqlUsername,
                      password: mysqlPassword,
                      timeoutSeconds: mysqlTimeoutSeconds,
                      mcpServerResourceId: mysqlMCPResourceId
                    })
                  : resourceKind === 'Oracle'
                    ? JSON.stringify({
                        accessMode: oracleAccessMode,
                        host: oracleHost,
                        port: oraclePort,
                        serviceName: oracleServiceName,
                        sid: oracleSID,
                        username: oracleUsername,
                        password: oraclePassword,
                        timeoutSeconds: oracleTimeoutSeconds,
                        tls: oracleTLS,
                        mcpServerResourceId: oracleMCPResourceId
                      })
                    : resourceKind === 'OceanBase'
                      ? JSON.stringify(oceanBaseDraft())
                      : isRedisCompatibleKind()
                        ? JSON.stringify(redisDraft())
                        : resourceKind === 'Kafka'
                          ? JSON.stringify({
                              accessMode: kafkaAccessMode,
                              brokers: kafkaBrokers,
                              tls: kafkaTLS,
                              tlsServerName: kafkaTLSServerName,
                              username: kafkaUsername,
                              password: kafkaPassword,
                              timeoutSeconds: kafkaTimeoutSeconds,
                              mcpServerResourceId: kafkaMCPResourceId
                            })
                          : resourceKind === 'RocketMQ'
                            ? JSON.stringify(rocketMQDraft())
                            : resourceKind === 'Elasticsearch'
                              ? JSON.stringify({
                                  accessMode: elasticsearchAccessMode,
                                  url: elasticsearchURL,
                                  username: elasticsearchUsername,
                                  password: elasticsearchPassword,
                                  tlsInsecure: elasticsearchTLSInsecure,
                                  timeoutSeconds: elasticsearchTimeoutSeconds,
                                  mcpServerResourceId:
                                    elasticsearchMCPResourceId
                                })
                              : resourceKind === 'RabbitMQ'
                                ? JSON.stringify({
                                    accessMode: rabbitMQAccessMode,
                                    url: rabbitMQURL,
                                    username: rabbitMQUsername,
                                    password: rabbitMQPassword,
                                    timeoutSeconds: rabbitMQTimeoutSeconds,
                                    tlsInsecure: rabbitMQTLSInsecure,
                                    mcpServerResourceId: rabbitMQMCPResourceId
                                  })
                                : resourceKind === 'NATS'
                                  ? JSON.stringify({
                                      accessMode: natsAccessMode,
                                      url: natsURL,
                                      monitoringURL: natsMonitoringURL,
                                      username: natsUsername,
                                      password: natsPassword,
                                      token: natsToken,
                                      tlsInsecure: natsTLSInsecure,
                                      timeoutSeconds: natsTimeoutSeconds,
                                      mcpServerResourceId: natsMCPResourceId
                                    })
                                  : JSON.stringify(nacosDraft())
    }`;
    if (autoSummaryTestKey !== key) {
      autoSummaryTestKey = key;
      void (resourceKind === 'MCP'
        ? testMCPDraftConnection()
        : resourceKind === 'Docker'
          ? testDockerDraftConnection()
          : resourceKind === 'Kubernetes'
            ? testKubernetesDraftConnection()
            : resourceKind === 'Host'
              ? testHostDraftConnection()
              : resourceKind === 'PostgreSQL'
                ? testPostgreSQLDraftConnection()
                : resourceKind === 'MySQL'
                  ? testMySQLDraftConnection()
                  : resourceKind === 'Oracle'
                    ? testOracleDraftConnection()
                    : resourceKind === 'OceanBase'
                      ? testOceanBaseDraftConnection()
                      : isRedisCompatibleKind()
                        ? testRedisDraftConnection()
                        : resourceKind === 'Kafka'
                          ? testKafkaDraftConnection()
                          : resourceKind === 'RocketMQ'
                            ? testRocketMQDraftConnection()
                            : resourceKind === 'Elasticsearch'
                              ? testElasticsearchDraftConnection()
                              : resourceKind === 'RabbitMQ'
                                ? testRabbitMQDraftConnection()
                                : resourceKind === 'NATS'
                                  ? testNATSDraftConnection()
                                  : testNacosDraftConnection());
    }
  }

  $: if (
    resourceAddMenuOpen &&
    resourceKind === 'MinIO' &&
    resourceAddStep === 3
  ) {
    void testMinIODraftConnection();
  }

  onMount(() => {
    if (selectedResourceId) void loadResourceDetails(selectedResourceId);
  });

  onDestroy(() => repositoryPreviewController.cancel());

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
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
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

  async function loadResourceDetails(id: string) {
    selectedResourceId = id;
    connectionCheck = null;
    try {
      const details = await loadResourceRelations(id);
      relations = details.relations;
      topology = details.topology;
    } catch (error) {
      onError(describeError(error, '资源关系加载失败'));
    }
    try {
      applicationReferences = {
        ...applicationReferences,
        [id]: await api.resourceApplications(id)
      };
    } catch (error) {
      onError(describeError(error, '资源应用引用加载失败'));
    }
    await loadConnectionCheck(id);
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
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(', ');
    editResourceLabels = resourceLabels;
    dockerAccessMode =
      String(resource.subtype ?? 'direct').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    dockerDaemonType =
      config.daemon_type === 'containerd' ? 'containerd' : 'dockerd';
    dockerNamespace = String(config.namespace ?? 'k8s.io');
    dockerHost = String(config.host ?? '');
    dockerTimeoutSeconds = Number(config.timeout ?? 10);
    dockerSkipTLSVerify =
      config.skip_tls_verify === true ||
      String(config.skip_tls_verify ?? '').toLowerCase() === 'true';
    dockerMCPResourceId = String(resource.agent_ref ?? '');
    dockerAgentConnectionOverride = Boolean(config.host);
    dockerCABase64 = '';
    dockerCertBase64 = '';
    dockerKeyBase64 = '';
    dockerCredentialLoading = false;
  }

  function syncKubernetesEditor(resource: Resource) {
    const config = resource.config ?? {};
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(', ');
    editResourceLabels = resourceLabels;
    kubernetesConnectionMode =
      String(
        config.connection_mode ?? (config.server ? 'endpoint' : 'kubeconfig')
      ) === 'endpoint'
        ? 'endpoint'
        : 'kubeconfig';
    kubernetesServer = String(config.server ?? '');
    kubernetesCABase64 = '';
    kubernetesCertBase64 = '';
    kubernetesKeyBase64 = '';
    kubernetesSkipTLSVerify = config.skip_tls_verify === true;
    kubernetesMCPResourceId = String(resource.agent_ref ?? '');
    kubernetesKubeconfig = '';
    kubernetesToken = '';
    kubernetesConnectionOverride =
      Boolean(resource.credential_configured) ||
      Object.keys(config).some((key) => key !== 'connection_mode');
    kubernetesCredentialLoading = false;
  }

  function syncHostEditor(resource: Resource) {
    const config = resource.config ?? {};
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(', ');
    editResourceLabels = resourceLabels;
    hostAccessMode =
      String(resource.subtype ?? 'direct').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    hostHost = String(config.host ?? '');
    hostPort = Number(config.port ?? 22);
    hostUsername = String(config.username ?? '');
    hostAuthMethod =
      String(config.auth_method ?? 'password') === 'key' ? 'key' : 'password';
    hostTimeoutSeconds = Number(config.timeout_seconds ?? 30);
    hostMCPResourceId = String(resource.agent_ref ?? '');
    hostConnectionOverride =
      Object.keys(config).length > 0 || Boolean(resource.credential_configured);
    hostPassword = '';
    hostPrivateKey = '';
    hostPassphrase = '';
    hostKnownHosts = '';
    hostCredentialLoading = false;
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
      mcpTransport = mcpTransportForSubtype(
        resource.subtype || String(config.subtype ?? '')
      );
      mcpURL = String(config.url ?? '');
      mcpToken = '';
      mcpRequestHeaders = Object.entries(
        (config.request_headers ?? {}) as Record<string, unknown>
      )
        .map(([key, value]) => `${key}: ${String(value)}`)
        .join('\n');
      mcpToolAllowlist = Array.isArray(config.tool_allowlist)
        ? config.tool_allowlist.map(String).join('\n')
        : String(config.tool_allowlist ?? '');
      mcpTimeoutSeconds = Number(config.timeout_seconds ?? 120);
      mcpMaxResponseBytes = Number(
        config.max_response_bytes ?? 4 * 1024 * 1024
      );
      mcpTLSCA = '';
      mcpTLSCert = '';
      mcpTLSKey = '';
      mcpTLSSkipVerify = false;
      mcpDraftTest = null;
      mcpConfigurationAttempted = false;
      // Existing MCP secrets are write-only and are not revealed on edit.
    }
  }

  function openMCPWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'MCP';
    resourceAddCategory = 'MCP';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingResourceId = resource.id;
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingRepositoryResourceId = '';
    editingHostResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(', ');
    syncResourceEditor(resource);
    mcpDraftTest = null;
    mcpConfigurationAttempted = false;
    resourceAddStep = 1;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    resourceEditorOpen = false;
    resourceAddMenuOpen = true;
  }

  function openDockerWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'Docker';
    resourceAddCategory = 'Docker';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingResourceId = '';
    editingDockerResourceId = resource.id;
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    editingOceanBaseResourceId = '';
    syncDockerEditor(resource);
    resourceAddStep = 1;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    dockerConfigurationAttempted = false;
    resourceEditorOpen = false;
    resourceAddMenuOpen = true;
  }

  function openRepositoryWorkflowForEdit(resource: Resource) {
    resetRepositoryDraft();
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'Repository';
    resourceAddCategory = 'Repository';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingRepositoryResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    repositoryURL = String(resource.config?.url ?? '');
    repositoryUsername = '';
    repositoryPassword = '';
    repositoryDefaultBranch = String(resource.config?.default_branch ?? 'main');
    const savedRevision = repositoryRevisionFromEndpoint(
      String(resource.subtype ?? ''),
      repositoryURL,
      String(resource.config?.endpoint ?? '')
    );
    repositorySelectedBranch = savedRevision.branch || repositoryDefaultBranch;
    repositorySelectedCommit = savedRevision.commitID;
    repositoryBundleFile = null;
    repositoryBundleUploading = false;
    repositoryBundleUploadProgress = null;
    repositoryBundleUploadStatus = '';
    repositoryBundleUploaded = false;
    repositoryBundleUploadedResourceId = '';
    repositoryPreviewEntries = [];
    repositoryPreviewBranches = [];
    repositoryPreviewDirectories = [];
    repositoryPreviewVisible = false;
    repositoryPreviewMessage = '';
    repositoryPreviewBusy = false;
    repositoryWorkflowError = '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
    if (resourceAddSubtype === 'Bundle') void previewRepository(resource.id);
  }
  function openOracleWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'Oracle';
    resourceAddCategory = 'Oracle';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingOracleResourceId = resource.id;
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    oracleAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    oracleHost = String(resource.config?.host ?? '');
    oraclePort = Number(resource.config?.port ?? 1521);
    oracleServiceName = String(resource.config?.service_name ?? '');
    oracleSID = String(resource.config?.sid ?? '');
    oracleTLS = Boolean(resource.config?.tls);
    oracleTimeoutSeconds = Number(resource.config?.timeout_seconds ?? 10);
    oracleMCPResourceId = resource.agent_ref ?? '';
    oracleUsername = '';
    oraclePassword = '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openOceanBaseWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'OceanBase';
    resourceAddCategory = 'OceanBase';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingOceanBaseResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    editingPostgreSQLResourceId = '';
    editingMySQLResourceId = '';
    editingOracleResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    oceanBaseAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    oceanBaseMode =
      String(resource.config?.mode ?? 'mysql').toLowerCase() === 'oracle'
        ? 'oracle'
        : 'mysql';
    oceanBaseHost = String(resource.config?.host ?? '');
    oceanBasePort = Number(resource.config?.port ?? 2883);
    oceanBaseDatabase = String(resource.config?.database ?? '');
    oceanBaseServiceName = String(resource.config?.service_name ?? '');
    oceanBaseTimeoutSeconds = Number(resource.config?.timeout_seconds ?? 10);
    oceanBaseMCPResourceId = resource.agent_ref ?? '';
    oceanBaseUsername = '';
    oceanBasePassword = '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openResourceEditor(resource: Resource) {
    clearResourceWorkflowEditingState();
    if (resource.kind === 'Repository') {
      openRepositoryWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'Nacos') {
      openNacosWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'PostgreSQL') {
      openPostgreSQLWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'MySQL') {
      openMySQLWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'Oracle') {
      openOracleWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'OceanBase') {
      openOceanBaseWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'Kafka') {
      openKafkaWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'RocketMQ') {
      openRocketMQWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'Elasticsearch') {
      openElasticsearchWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'RabbitMQ') {
      openRabbitMQWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'NATS') {
      openNATSWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'MinIO') {
      openMinIOWorkflowForEdit(resource);
      return;
    }
    if (isRedisCompatibleKind(resource.kind)) {
      openRedisWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'MCP') {
      openMCPWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'Docker') {
      openDockerWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'Kubernetes') {
      openKubernetesWorkflowForEdit(resource);
      return;
    }
    if (resource.kind === 'Host') {
      openHostWorkflowForEdit(resource);
      return;
    }
    selectedResourceId = resource.id;
    syncResourceEditor(resource);
    resourceEditorOpen = true;
    void loadResourceDetails(resource.id);
  }

  function openKubernetesWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'Kubernetes';
    resourceAddCategory = 'Kubernetes';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = resource.id;
    editingHostResourceId = '';
    syncKubernetesEditor(resource);
    resourceAddStep = 1;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    kubernetesConfigurationAttempted = false;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }

  function openHostWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'Host';
    resourceAddCategory = 'Host';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingOceanBaseResourceId = '';
    editingHostResourceId = resource.id;
    syncHostEditor(resource);
    resourceAddStep = 1;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    hostConfigurationAttempted = false;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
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
        accessMode: dockerAccessMode,
        host: dockerHost,
        timeoutSeconds: dockerTimeoutSeconds,
        caBase64: dockerCABase64,
        certBase64: dockerCertBase64,
        keyBase64: dockerKeyBase64,
        skipTLSVerify: dockerSkipTLSVerify,
        mcpServerResourceId: dockerMCPResourceId,
        connectionOverride: dockerAgentConnectionOverride
      },
      kubernetes: {
        connectionMode: kubernetesConnectionMode,
        server: kubernetesServer,
        caBase64: kubernetesCABase64,
        token: kubernetesToken,
        certBase64: kubernetesCertBase64,
        keyBase64: kubernetesKeyBase64,
        kubeconfig: kubernetesKubeconfig,
        skipTLSVerify: kubernetesSkipTLSVerify,
        mcpServerResourceId: kubernetesMCPResourceId,
        connectionOverride: kubernetesConnectionOverride
      },
      host: {
        accessMode: hostAccessMode,
        host: hostHost,
        port: hostPort,
        username: hostUsername,
        authMethod: hostAuthMethod,
        password: hostPassword,
        privateKey: hostPrivateKey,
        passphrase: hostPassphrase,
        knownHosts: hostKnownHosts,
        timeoutSeconds: hostTimeoutSeconds,
        mcpServerResourceId: hostMCPResourceId,
        connectionOverride: hostConnectionOverride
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
    mcpTransport = 'streamable_http';
    mcpURL = '';
    mcpToken = '';
    mcpRequestHeaders = '';
    mcpToolAllowlist = '';
    mcpTimeoutSeconds = 120;
    mcpMaxResponseBytes = 4 * 1024 * 1024;
    mcpTLSCA = '';
    mcpTLSCert = '';
    mcpTLSKey = '';
    mcpTLSSkipVerify = false;
    mcpDraftTest = null;
    mcpConfigurationAttempted = false;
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
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    if (context.kind === 'Docker') {
      dockerAccessMode = context.docker.accessMode;
      dockerHost = context.docker.host;
      dockerTimeoutSeconds = context.docker.timeoutSeconds;
      dockerCABase64 = context.docker.caBase64;
      dockerCertBase64 = context.docker.certBase64;
      dockerKeyBase64 = context.docker.keyBase64;
      dockerSkipTLSVerify = context.docker.skipTLSVerify;
      dockerMCPResourceId = serverId || context.docker.mcpServerResourceId;
      dockerAgentConnectionOverride = context.docker.connectionOverride;
      dockerConfigurationAttempted = false;
      dockerCredentialLoading = false;
      dockerDraftTestBusy = false;
      dockerDraftTest = null;
    } else if (context.kind === 'Kubernetes') {
      kubernetesConnectionMode = context.kubernetes.connectionMode;
      kubernetesServer = context.kubernetes.server;
      kubernetesCABase64 = context.kubernetes.caBase64;
      kubernetesToken = context.kubernetes.token;
      kubernetesCertBase64 = context.kubernetes.certBase64;
      kubernetesKeyBase64 = context.kubernetes.keyBase64;
      kubernetesKubeconfig = context.kubernetes.kubeconfig;
      kubernetesSkipTLSVerify = context.kubernetes.skipTLSVerify;
      kubernetesMCPResourceId =
        serverId || context.kubernetes.mcpServerResourceId;
      kubernetesConnectionOverride = context.kubernetes.connectionOverride;
      kubernetesConfigurationAttempted = false;
      kubernetesCredentialLoading = false;
      kubernetesDraftTestBusy = false;
      kubernetesDraftTest = null;
    } else {
      hostAccessMode = context.host.accessMode;
      hostHost = context.host.host;
      hostPort = context.host.port;
      hostUsername = context.host.username;
      hostAuthMethod = context.host.authMethod;
      hostPassword = context.host.password;
      hostPrivateKey = context.host.privateKey;
      hostPassphrase = context.host.passphrase;
      hostKnownHosts = context.host.knownHosts;
      hostTimeoutSeconds = context.host.timeoutSeconds;
      hostMCPResourceId = serverId || context.host.mcpServerResourceId;
      hostConnectionOverride = context.host.connectionOverride;
      hostConfigurationAttempted = false;
      hostCredentialLoading = false;
      hostDraftTestBusy = false;
      hostDraftTest = null;
    }
    resourceAddStep = 2;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    resourceEditorOpen = false;
    resourceAddMenuOpen = true;
    autoSummaryTestKey = '';
  }

  function cancelResourceWorkflow() {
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
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    editingPostgreSQLResourceId = '';
    editingMySQLResourceId = '';
    editingOracleResourceId = '';
    editingOceanBaseResourceId = '';
    editingRedisResourceId = '';
    editingNacosResourceId = '';
    editingKafkaResourceId = '';
    editingRocketMQResourceId = '';
    editingElasticsearchResourceId = '';
    editingRabbitMQResourceId = '';
    editingNATSResourceId = '';
    editingMinIOResourceId = '';
    editingRepositoryResourceId = '';
  }

  function resourceWorkflowEditing() {
    return Boolean(
      editingResourceId ||
      editingDockerResourceId ||
      editingKubernetesResourceId ||
      editingHostResourceId ||
      editingPostgreSQLResourceId ||
      editingMySQLResourceId ||
      editingOracleResourceId ||
      editingOceanBaseResourceId ||
      editingRedisResourceId ||
      editingNacosResourceId ||
      editingKafkaResourceId ||
      editingRocketMQResourceId ||
      editingElasticsearchResourceId ||
      editingRabbitMQResourceId ||
      editingNATSResourceId ||
      editingMinIOResourceId ||
      editingRepositoryResourceId
    );
  }

  function resourceWorkflowNeedsReview() {
    return [
      'MCP',
      'Docker',
      'Kubernetes',
      'Host',
      'PostgreSQL',
      'MySQL',
      'Oracle',
      'OceanBase',
      'Redis',
      'Nacos',
      'Kafka',
      'RocketMQ',
      'Elasticsearch',
      'RabbitMQ',
      'NATS',
      'MinIO',
      'Repository'
    ].includes(resourceKind);
  }

  function confirmResourceWorkflow() {
    if (resourceAddStep === 1) {
      continueResourceAdd();
      return;
    }
    if (resourceAddStep === 2) {
      switch (resourceKind) {
        case 'MCP':
          onContinueMcpWorkflow();
          return;
        case 'Docker':
          continueDockerAdd();
          return;
        case 'Kubernetes':
          continueKubernetesAdd();
          return;
        case 'Host':
          continueHostAdd();
          return;
        case 'PostgreSQL':
          postgresqlConfigurationAttempted = true;
          if (postgresqlConfigurationComplete()) {
            postgresqlConfigurationAttempted = false;
            resourceAddStep = 3;
          }
          return;
        case 'MySQL':
          continueMySQLAdd();
          return;
        case 'Oracle':
          continueOracleAdd();
          return;
        case 'OceanBase':
          continueOceanBaseAdd();
          return;
        case 'Redis':
        case 'TongRDS':
          continueRedisAdd();
          return;
        case 'Nacos':
          continueNacosAdd();
          return;
        case 'Kafka':
          continueKafkaAdd();
          return;
        case 'RocketMQ':
          continueRocketMQAdd();
          return;
        case 'Elasticsearch':
          continueElasticsearchAdd();
          return;
        case 'RabbitMQ':
          continueRabbitMQAdd();
          return;
        case 'NATS':
          continueNATSAdd();
          return;
        case 'MinIO':
          continueMinIOAdd();
          return;
        case 'Repository':
          void continueRepositoryWorkflow();
          return;
        default:
          void createResource();
          return;
      }
    }
    switch (resourceKind) {
      case 'MCP':
        void (editingResourceId ? updateMCPFromWorkflow() : createResource());
        return;
      case 'Docker':
      case 'Kubernetes':
        void (editingDockerResourceId
          ? updateDockerFromWorkflow()
          : editingKubernetesResourceId
            ? updateKubernetesFromWorkflow()
            : resourceKind === 'Kubernetes'
              ? createKubernetesFromWorkflow()
              : createDockerFromWorkflow());
        return;
      case 'Host':
        void (editingHostResourceId
          ? updateHostFromWorkflow()
          : createHostFromWorkflow());
        return;
      case 'PostgreSQL':
        void runResourceAction(savePostgreSQLWorkflow);
        return;
      case 'MySQL':
        void runResourceAction(saveMySQLWorkflow);
        return;
      case 'Oracle':
        void runResourceAction(saveOracleWorkflow);
        return;
      case 'OceanBase':
        void runResourceAction(saveOceanBaseWorkflow);
        return;
      case 'Redis':
      case 'TongRDS':
        void runResourceAction(saveRedisWorkflow);
        return;
      case 'Nacos':
        void runResourceAction(saveNacosWorkflow);
        return;
      case 'Kafka':
        void runResourceAction(saveKafkaWorkflow);
        return;
      case 'RocketMQ':
        void runResourceAction(saveRocketMQWorkflow);
        return;
      case 'Elasticsearch':
        void runResourceAction(saveElasticsearchWorkflow);
        return;
      case 'RabbitMQ':
        void runResourceAction(saveRabbitMQWorkflow);
        return;
      case 'NATS':
        void runResourceAction(saveNATSWorkflow);
        return;
      case 'MinIO':
        void runResourceAction(saveMinIOWorkflow);
        return;
      case 'Repository':
        void runResourceAction(saveRepositoryWorkflow);
        return;
    }
  }

  function onContinueMcpWorkflow() {
    mcpConfigurationAttempted = true;
    if (mcpConfigurationValid()) {
      mcpConfigurationAttempted = false;
      resourceAddStep = 3;
    }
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
      mcpTransport = mcpTransportForSubtype(firstSubtype);
    resourceAddStep = 1;
    autoSummaryTestKey = '';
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
      resetResourceConfig();
      resetDockerDraft();
      resetKubernetesDraft();
      resetHostDraft();
      resetPostgreSQLDraft();
      resetMySQLDraft();
      resetOracleDraft();
      resetOceanBaseDraft();
      resetRedisDraft();
      resetNacosDraft();
      resetKafkaDraft();
      resetRocketMQDraft();
      resetElasticsearchDraft();
      resetRabbitMQDraft();
      resetNATSDraft();
      resetMinIODraft();
      resetRepositoryDraft();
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
    if (resourceKind === 'MCP') mcpTransport = mcpTransportForSubtype(subtype);
    resourceCategory = category;
    resourceSubtype = subtype;
    if (resetDraft) {
      resetResourceConfig();
      resetDockerDraft();
      resetKubernetesDraft();
      resetHostDraft();
      resetMySQLDraft();
      resetOracleDraft();
      resetOceanBaseDraft();
      resetKafkaDraft();
      resetRocketMQDraft();
      resetElasticsearchDraft();
      resetRabbitMQDraft();
      resetNATSDraft();
      resetMinIODraft();
    }
    if (resourceKind === 'Docker') {
      dockerAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    }
    if (resourceKind === 'Host') {
      hostAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    }
    if (resourceKind === 'PostgreSQL')
      postgresqlAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'MySQL')
      mysqlAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'Oracle')
      oracleAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'OceanBase')
      oceanBaseAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'Kafka')
      kafkaAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'RocketMQ')
      rocketMQAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'Elasticsearch')
      elasticsearchAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'RabbitMQ')
      rabbitMQAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'NATS')
      natsAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    if (resourceKind === 'MinIO')
      minIOAccessMode =
        subtype.trim().toLowerCase() === 'agent' ? 'agent' : 'direct';
    resourceAddStep = 1;
    resourceTypeSelectionAttempted = false;
    resourceBasicConfigurationAttempted = false;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }

  function resetResourceConfig() {
    resourceConfigValues = {};
    resourceSensitiveValues = {};
    resourceConfig = '{}';
    genericTimeoutSeconds = 60;
    mcpTransport = 'streamable_http';
    mcpURL = '';
    mcpToken = '';
    mcpRequestHeaders = '';
    mcpToolAllowlist = '';
    mcpTimeoutSeconds = 120;
    mcpMaxResponseBytes = 4 * 1024 * 1024;
    mcpDraftTest = null;
    mcpConfigurationAttempted = false;
  }

  function resetDockerDraft() {
    dockerAccessMode = 'direct';
    dockerDaemonType = 'dockerd';
    dockerNamespace = 'k8s.io';
    dockerHost = '';
    dockerTimeoutSeconds = 10;
    dockerCABase64 = '';
    dockerCertBase64 = '';
    dockerKeyBase64 = '';
    dockerSkipTLSVerify = false;
    dockerMCPResourceId = '';
    dockerAgentConnectionOverride = false;
    dockerConfigurationAttempted = false;
    dockerCredentialLoading = false;
    dockerDraftTestBusy = false;
    dockerDraftTest = null;
    editingDockerResourceId = '';
  }

  function resetKubernetesDraft() {
    kubernetesConnectionMode = 'kubeconfig';
    kubernetesServer = '';
    kubernetesCABase64 = '';
    kubernetesToken = '';
    kubernetesCertBase64 = '';
    kubernetesKeyBase64 = '';
    kubernetesKubeconfig = '';
    kubernetesSkipTLSVerify = false;
    kubernetesMCPResourceId = '';
    kubernetesConnectionOverride = false;
    kubernetesConfigurationAttempted = false;
    kubernetesCredentialLoading = false;
    kubernetesDraftTestBusy = false;
    kubernetesDraftTest = null;
    editingKubernetesResourceId = '';
  }

  function resetHostDraft() {
    hostAccessMode = 'direct';
    hostHost = '';
    hostPort = 22;
    hostUsername = '';
    hostAuthMethod = 'password';
    hostPassword = '';
    hostPrivateKey = '';
    hostPassphrase = '';
    hostKnownHosts = '';
    hostTimeoutSeconds = 30;
    hostMCPResourceId = '';
    hostConnectionOverride = false;
    hostConfigurationAttempted = false;
    hostCredentialLoading = false;
    hostDraftTestBusy = false;
    hostDraftTest = null;
    editingHostResourceId = '';
  }
  function resetPostgreSQLDraft() {
    postgresqlAccessMode = 'direct';
    postgresqlHost = '';
    postgresqlPort = 5432;
    postgresqlDatabase = '';
    postgresqlUsername = '';
    postgresqlPassword = '';
    postgresqlTimeoutSeconds = 10;
    postgresqlMCPResourceId = '';
    postgresqlConfigurationAttempted = false;
    postgresqlDraftTest = null;
    editingPostgreSQLResourceId = '';
  }
  function resetMySQLDraft() {
    mysqlAccessMode = 'direct';
    mysqlHost = '';
    mysqlPort = 3306;
    mysqlDatabase = '';
    mysqlUsername = '';
    mysqlPassword = '';
    mysqlTimeoutSeconds = 10;
    mysqlMCPResourceId = '';
    mysqlConfigurationAttempted = false;
    mysqlDraftTest = null;
    editingMySQLResourceId = '';
  }
  function resetOracleDraft() {
    oracleAccessMode = 'direct';
    oracleHost = '';
    oraclePort = 1521;
    oracleServiceName = '';
    oracleSID = '';
    oracleUsername = '';
    oraclePassword = '';
    oracleTimeoutSeconds = 10;
    oracleTLS = false;
    oracleMCPResourceId = '';
    oracleConfigurationAttempted = false;
    oracleDraftTest = null;
    editingOracleResourceId = '';
  }
  function resetOceanBaseDraft() {
    oceanBaseAccessMode = 'direct';
    oceanBaseMode = 'mysql';
    oceanBaseHost = '';
    oceanBasePort = 2883;
    oceanBaseDatabase = '';
    oceanBaseServiceName = '';
    oceanBaseUsername = '';
    oceanBasePassword = '';
    oceanBaseTimeoutSeconds = 10;
    oceanBaseMCPResourceId = '';
    oceanBaseConfigurationAttempted = false;
    oceanBaseDraftTest = null;
    editingOceanBaseResourceId = '';
  }
  function resetRedisDraft() {
    redisAccessMode = 'direct';
    redisHost = '';
    redisPort = 6379;
    redisDatabase = 0;
    redisUsername = '';
    redisPassword = '';
    redisTimeoutSeconds = 10;
    redisMCPResourceId = '';
    redisConfigurationAttempted = false;
    redisDraftTest = null;
    editingRedisResourceId = '';
  }
  function resetNacosDraft() {
    nacosAccessMode = 'direct';
    nacosHost = '';
    nacosPort = 8848;
    nacosScheme = 'http';
    nacosContextPath = '/nacos';
    nacosUsername = '';
    nacosPassword = '';
    nacosAccessToken = '';
    nacosTimeoutSeconds = 10;
    nacosMCPResourceId = '';
    nacosConfigurationAttempted = false;
    nacosDraftTest = null;
    editingNacosResourceId = '';
  }
  function resetKafkaDraft() {
    kafkaAccessMode = 'direct';
    kafkaBrokers = '';
    kafkaTLS = false;
    kafkaTLSServerName = '';
    kafkaUsername = '';
    kafkaPassword = '';
    kafkaTimeoutSeconds = 10;
    kafkaMCPResourceId = '';
    kafkaConfigurationAttempted = false;
    kafkaDraftTest = null;
    editingKafkaResourceId = '';
  }
  function resetRocketMQDraft() {
    rocketMQAccessMode = 'direct';
    rocketMQNameServers = '';
    rocketMQBrokerAddress = '';
    rocketMQNamespace = '';
    rocketMQAccessKey = '';
    rocketMQSecretKey = '';
    rocketMQTimeoutSeconds = 10;
    rocketMQMCPResourceId = '';
    rocketMQConfigurationAttempted = false;
    rocketMQDraftTest = null;
    editingRocketMQResourceId = '';
  }
  function resetElasticsearchDraft() {
    elasticsearchAccessMode = 'direct';
    elasticsearchURL = '';
    elasticsearchUsername = '';
    elasticsearchPassword = '';
    elasticsearchTLSInsecure = false;
    elasticsearchTimeoutSeconds = 10;
    elasticsearchMCPResourceId = '';
    elasticsearchConfigurationAttempted = false;
    elasticsearchDraftTest = null;
    editingElasticsearchResourceId = '';
  }
  function resetRabbitMQDraft() {
    rabbitMQAccessMode = 'direct';
    rabbitMQURL = '';
    rabbitMQUsername = '';
    rabbitMQPassword = '';
    rabbitMQTimeoutSeconds = 10;
    rabbitMQTLSInsecure = false;
    rabbitMQMCPResourceId = '';
    rabbitMQConfigurationAttempted = false;
    rabbitMQDraftTest = null;
    editingRabbitMQResourceId = '';
  }
  function resetNATSDraft() {
    natsAccessMode = 'direct';
    natsURL = '';
    natsMonitoringURL = '';
    natsUsername = '';
    natsPassword = '';
    natsToken = '';
    natsTLSInsecure = false;
    natsTimeoutSeconds = 10;
    natsMCPResourceId = '';
    natsConfigurationAttempted = false;
    natsDraftTest = null;
    editingNATSResourceId = '';
  }
  function resetMinIODraft() {
    minIOAccessMode = 'direct';
    minIOEndpoint = '';
    minIOAccessKey = '';
    minIOSecretKey = '';
    minIOSessionToken = '';
    minIORegion = '';
    minIOSecure = false;
    minIOTimeoutSeconds = 10;
    minIOMCPResourceId = '';
    minIOConfigurationAttempted = false;
    minIODraftTest = null;
    editingMinIOResourceId = '';
  }
  function resetRepositoryDraft() {
    repositoryPreviewController.cancel();
    repositoryRevisionLoading = false;
    repositoryURL = '';
    repositoryUsername = '';
    repositoryPassword = '';
    repositoryDefaultBranch = 'main';
    repositoryBundleFile = null;
    repositoryBundleUploading = false;
    repositoryBundleUploadProgress = null;
    repositoryBundleUploadStatus = '';
    repositoryBundleUploaded = false;
    repositoryBundleUploadedResourceId = '';
    repositoryConfigurationAttempted = false;
    editingRepositoryResourceId = '';
    repositoryPreviewEntries = [];
    repositoryPreviewBranches = [];
    repositoryPreviewDirectories = [];
    repositorySelectedBranch = '';
    repositorySelectedCommit = '';
    repositoryPreviewVisible = false;
    repositoryPreviewBusy = false;
    repositoryPreviewMessage = '';
    repositoryDraftTest = null;
    repositoryWorkflowError = '';
  }

  function mcpConfigurationValid() {
    return validateMCPConfiguration(mcpTransport, mcpURL, mcpRequestHeaders);
  }

  function mcpHeadersError() {
    if (!mcpConfigurationAttempted) return '';
    try {
      parseMCPHeaders(mcpRequestHeaders);
      return '';
    } catch (error) {
      return error instanceof Error ? error.message : '请求 Header 格式无效。';
    }
  }

  function mcpConfigForSave(): Record<string, unknown> {
    return buildMCPConfig({
      transport: mcpTransport,
      url: mcpURL,
      toolAllowlist: mcpToolAllowlist,
      timeoutSeconds: mcpTimeoutSeconds,
      maxResponseBytes: mcpMaxResponseBytes
    });
  }

  async function createMCPCredential() {
    const token = mcpToken.trim();
    const headers = parseMCPHeaders(mcpRequestHeaders);
    const tls = {
      tls_ca: mcpTLSCA.trim() ? dockerTLSValueForSave(mcpTLSCA) : '',
      tls_cert: mcpTLSCert.trim() ? dockerTLSValueForSave(mcpTLSCert) : '',
      tls_key: mcpTLSKey.trim() ? dockerTLSValueForSave(mcpTLSKey) : '',
      tls_skip_verify: mcpTLSSkipVerify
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
    const headers = parseMCPHeaders(mcpRequestHeaders);
    return mcpSecret(mcpToken, headers, {
      tls_ca: mcpTLSCA.trim() ? dockerTLSValueForSave(mcpTLSCA) : '',
      tls_cert: mcpTLSCert.trim() ? dockerTLSValueForSave(mcpTLSCert) : '',
      tls_key: mcpTLSKey.trim() ? dockerTLSValueForSave(mcpTLSKey) : '',
      tls_skip_verify: mcpTLSSkipVerify
    });
  }

  async function createDockerCredential() {
    return dockerSecret(dockerCredentialForSave(dockerDraft()));
  }

  async function saveDockerCredential(existing: Resource) {
    return dockerSecret(dockerCredentialForSave(dockerDraft()));
  }

  function mcpDraftSignature() {
    return JSON.stringify({
      transport: mcpTransport,
      url: mcpURL.trim(),
      token: mcpToken,
      headers: mcpRequestHeaders,
      tools: mcpToolAllowlist,
      timeout: mcpTimeoutSeconds,
      max: mcpMaxResponseBytes,
      tlsCA: mcpTLSCA,
      tlsCert: mcpTLSCert,
      tlsKey: mcpTLSKey,
      tlsSkipVerify: mcpTLSSkipVerify
    });
  }

  function mcpHeaderCount() {
    try {
      return Object.keys(parseMCPHeaders(mcpRequestHeaders)).length;
    } catch {
      return 0;
    }
  }

  async function testMCPDraftConnection() {
    const signature = mcpDraftSignature();
    mcpDraftTestBusy = true;
    mcpDraftTest = { signature };
    try {
      if (!mcpConfigurationValid())
        throw new Error('请填写有效的 Server 地址和请求 Header。');
      const result = await testDraftMCPConnection({
        transport: mcpTransport,
        url: mcpURL.trim(),
        token: mcpToken.trim(),
        request_headers: parseMCPHeaders(mcpRequestHeaders),
        tool_allowlist: mcpToolAllowlist
          .split(/[\n,]/)
          .map((item) => item.trim())
          .filter(Boolean),
        timeout_seconds: Number(mcpTimeoutSeconds),
        max_response_bytes: Number(mcpMaxResponseBytes),
        tls_ca: mcpTLSCA.trim() ? dockerTLSValueForSave(mcpTLSCA) : '',
        tls_cert: mcpTLSCert.trim() ? dockerTLSValueForSave(mcpTLSCert) : '',
        tls_key: mcpTLSKey.trim() ? dockerTLSValueForSave(mcpTLSKey) : '',
        tls_skip_verify: mcpTLSSkipVerify
      });
      mcpDraftTest =
        result.status === 'succeeded'
          ? { signature, result }
          : {
              signature,
              result,
              error: result.error_message || 'MCP Server 不可用。'
            };
    } catch (error) {
      mcpDraftTest = {
        signature,
        error: describeError(error, 'MCP Server 验证失败')
      };
    } finally {
      mcpDraftTestBusy = false;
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
    const tlsSupported = dockerHostSupportsTLS(dockerHost);
    return {
      accessMode: dockerAccessMode,
      daemonType: dockerDaemonType,
      namespace: dockerNamespace,
      host: dockerHost,
      timeoutSeconds: dockerTimeoutSeconds,
      caBase64: tlsSupported ? dockerCABase64 : '',
      certBase64: tlsSupported ? dockerCertBase64 : '',
      keyBase64: tlsSupported ? dockerKeyBase64 : '',
      skipTLSVerify: tlsSupported && dockerSkipTLSVerify,
      mcpServerResourceId: dockerMCPResourceId,
      connectionOverride: dockerAgentConnectionOverride
    } as const;
  }

  function kubernetesIsAgent() {
    return resourceAddSubtype.trim().toLowerCase() === 'agent';
  }

  function kubernetesDraft() {
    const existing = resources.find(
      (item) => item.id === editingKubernetesResourceId
    );
    const configuredMode = String(
      existing?.config?.connection_mode ??
        (existing?.config?.server ? 'endpoint' : 'kubeconfig')
    );
    return {
      isAgent: kubernetesIsAgent(),
      connectionOverride: kubernetesConnectionOverride,
      connectionMode: kubernetesConnectionMode,
      server: kubernetesServer,
      caBase64: kubernetesCABase64,
      token: kubernetesToken,
      certBase64: kubernetesCertBase64,
      keyBase64: kubernetesKeyBase64,
      kubeconfig: kubernetesKubeconfig,
      skipTLSVerify: kubernetesSkipTLSVerify,
      credentialConfigured: Boolean(
        existing?.credential_configured &&
        configuredMode === 'kubeconfig' &&
        kubernetesConnectionMode === 'kubeconfig'
      )
    } as const;
  }
  function hostDraft() {
    const existing = resources.find(
      (item) => item.id === editingHostResourceId
    );
    return {
      accessMode: hostAccessMode,
      host: hostHost,
      port: hostPort,
      username: hostUsername,
      authMethod: hostAuthMethod,
      password: hostPassword,
      privateKey: hostPrivateKey,
      passphrase: hostPassphrase,
      knownHosts: hostKnownHosts,
      timeoutSeconds: hostTimeoutSeconds,
      mcpServerResourceId: hostMCPResourceId,
      connectionOverride: hostConnectionOverride,
      credentialConfigured: Boolean(
        existing?.credential_configured &&
        String(existing.config?.auth_method ?? 'password') === hostAuthMethod
      )
    } as const;
  }
  function postgresqlDraft(): DatabaseResourceDraft {
    return {
      kind: 'PostgreSQL',
      accessMode: postgresqlAccessMode,
      host: postgresqlHost,
      port: postgresqlPort,
      database: postgresqlDatabase,
      username: postgresqlUsername,
      password: postgresqlPassword,
      timeoutSeconds: postgresqlTimeoutSeconds,
      mcpServerResourceId: postgresqlMCPResourceId
    };
  }
  function mysqlDraft(): DatabaseResourceDraft {
    return {
      kind: 'MySQL',
      accessMode: mysqlAccessMode,
      host: mysqlHost,
      port: mysqlPort,
      database: mysqlDatabase,
      username: mysqlUsername,
      password: mysqlPassword,
      timeoutSeconds: mysqlTimeoutSeconds,
      mcpServerResourceId: mysqlMCPResourceId
    };
  }
  function oracleDraft(): DatabaseResourceDraft {
    return {
      kind: 'Oracle',
      accessMode: oracleAccessMode,
      host: oracleHost,
      port: oraclePort,
      serviceName: oracleServiceName,
      sid: oracleSID,
      tls: oracleTLS,
      username: oracleUsername,
      password: oraclePassword,
      timeoutSeconds: oracleTimeoutSeconds,
      mcpServerResourceId: oracleMCPResourceId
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
    if (!resource) return null;
    const { check } = await testResourceConnector(resource, selectedScopeId);
    return {
      status: check.status,
      message: check.message,
      latency: check.latency_ms,
      error: check.status === 'succeeded' ? '' : check.message
    };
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
  function agentTargetConfig(
    configured: boolean,
    config: Record<string, unknown>
  ) {
    return configured ? config : {};
  }
  function agentHealthDraftResourceID(kind: string) {
    switch (kind) {
      case 'Host':
        return editingHostResourceId;
      case 'Docker':
        return editingDockerResourceId;
      case 'Kubernetes':
        return editingKubernetesResourceId;
      case 'PostgreSQL':
        return editingPostgreSQLResourceId;
      case 'MySQL':
        return editingMySQLResourceId;
      case 'Oracle':
        return editingOracleResourceId;
      case 'OceanBase':
        return editingOceanBaseResourceId;
      case 'Redis':
      case 'TongRDS':
        return editingRedisResourceId;
      case 'Nacos':
        return editingNacosResourceId;
      case 'Kafka':
        return editingKafkaResourceId;
      case 'RocketMQ':
        return editingRocketMQResourceId;
      case 'Elasticsearch':
        return editingElasticsearchResourceId;
      case 'RabbitMQ':
        return editingRabbitMQResourceId;
      case 'NATS':
        return editingNATSResourceId;
      case 'MinIO':
        return editingMinIOResourceId;
      default:
        return '';
    }
  }
  function postgresqlConfigurationComplete() {
    return databaseDraftComplete(
      postgresqlDraft(),
      hasSavedResourceCredential(editingPostgreSQLResourceId),
      Boolean(editingPostgreSQLResourceId)
    );
  }
  function resetPostgreSQLDraftTest() {
    postgresqlDraftTest = null;
  }
  async function testPostgreSQLDraftConnection() {
    postgresqlDraftTest = { busy: true };
    if (postgresqlAccessMode === 'agent') {
      postgresqlDraftTest = await testAgentDraftConnection(
        'PostgreSQL',
        postgresqlMCPResourceId,
        'PostgreSQL 连接测试失败',
        agentTargetConfig(Boolean(postgresqlHost.trim()), {
          host: postgresqlHost.trim(),
          port: Number(postgresqlPort),
          database: postgresqlDatabase.trim(),
          timeout_seconds: Number(postgresqlTimeoutSeconds)
        }),
        { username: postgresqlUsername.trim(), password: postgresqlPassword }
      );
      return;
    }
    try {
      const saved =
        editingPostgreSQLResourceId &&
        !postgresqlUsername.trim() &&
        !postgresqlPassword
          ? await testSavedDatabaseResource(editingPostgreSQLResourceId)
          : null;
      if (saved) {
        postgresqlDraftTest = saved;
        return;
      }
      const result = await testDraftPostgreSQL({
        host: postgresqlHost.trim(),
        port: Number(postgresqlPort),
        database: postgresqlDatabase.trim(),
        username: postgresqlUsername.trim(),
        password: postgresqlPassword,
        timeout_seconds: Number(postgresqlTimeoutSeconds)
      });
      postgresqlDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      postgresqlDraftTest = {
        error: describeError(error, 'PostgreSQL 连接测试失败')
      };
    }
  }
  function mysqlConfigurationComplete() {
    return databaseDraftComplete(
      mysqlDraft(),
      hasSavedResourceCredential(editingMySQLResourceId),
      Boolean(editingMySQLResourceId)
    );
  }
  function resetMySQLDraftTest() {
    mysqlDraftTest = null;
  }
  async function testMySQLDraftConnection() {
    mysqlDraftTest = { busy: true };
    if (mysqlAccessMode === 'agent') {
      mysqlDraftTest = await testAgentDraftConnection(
        'MySQL',
        mysqlMCPResourceId,
        'MySQL 连接测试失败',
        agentTargetConfig(Boolean(mysqlHost.trim()), {
          host: mysqlHost.trim(),
          port: Number(mysqlPort),
          database: mysqlDatabase.trim(),
          timeout_seconds: Number(mysqlTimeoutSeconds)
        }),
        { username: mysqlUsername.trim(), password: mysqlPassword }
      );
      return;
    }
    try {
      const saved =
        editingMySQLResourceId && !mysqlUsername.trim() && !mysqlPassword
          ? await testSavedDatabaseResource(editingMySQLResourceId)
          : null;
      if (saved) {
        mysqlDraftTest = saved;
        return;
      }
      const result = await testDraftMySQL({
        host: mysqlHost.trim(),
        port: Number(mysqlPort),
        database: mysqlDatabase.trim(),
        username: mysqlUsername.trim(),
        password: mysqlPassword,
        timeout_seconds: Number(mysqlTimeoutSeconds)
      });
      mysqlDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      mysqlDraftTest = { error: describeError(error, 'MySQL 连接测试失败') };
    }
  }
  function oracleConfigurationComplete() {
    return databaseDraftComplete(
      oracleDraft(),
      hasSavedResourceCredential(editingOracleResourceId),
      Boolean(editingOracleResourceId)
    );
  }
  function resetOracleDraftTest() {
    oracleDraftTest = null;
  }
  async function testOracleDraftConnection() {
    oracleDraftTest = { busy: true };
    if (oracleAccessMode === 'agent') {
      oracleDraftTest = await testAgentDraftConnection(
        'Oracle',
        oracleMCPResourceId,
        'Oracle 连接测试失败',
        agentTargetConfig(Boolean(oracleHost.trim()), {
          host: oracleHost.trim(),
          port: Number(oraclePort),
          service_name: oracleServiceName.trim(),
          sid: oracleSID.trim(),
          tls: oracleTLS,
          timeout_seconds: Number(oracleTimeoutSeconds)
        }),
        { username: oracleUsername.trim(), password: oraclePassword }
      );
      return;
    }
    try {
      const saved =
        editingOracleResourceId && !oracleUsername.trim() && !oraclePassword
          ? await testSavedDatabaseResource(editingOracleResourceId)
          : null;
      if (saved) {
        oracleDraftTest = saved;
        return;
      }
      const result = await testDraftOracle({
        host: oracleHost.trim(),
        port: Number(oraclePort),
        service_name: oracleServiceName.trim() || undefined,
        sid: oracleSID.trim() || undefined,
        username: oracleUsername.trim(),
        password: oraclePassword,
        timeout_seconds: Number(oracleTimeoutSeconds),
        tls: oracleTLS
      });
      oracleDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      oracleDraftTest = { error: describeError(error, 'Oracle 连接测试失败') };
    }
  }
  function continueOracleAdd() {
    oracleConfigurationAttempted = true;
    if (!oracleConfigurationComplete()) return;
    oracleConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function oceanBaseDraft(): DatabaseResourceDraft {
    return {
      kind: 'OceanBase',
      accessMode: oceanBaseAccessMode,
      mode: oceanBaseMode,
      host: oceanBaseHost,
      port: oceanBasePort,
      database: oceanBaseDatabase,
      serviceName: oceanBaseServiceName,
      username: oceanBaseUsername,
      password: oceanBasePassword,
      timeoutSeconds: oceanBaseTimeoutSeconds,
      mcpServerResourceId: oceanBaseMCPResourceId
    };
  }
  function oceanBaseConfigurationComplete() {
    return databaseDraftComplete(
      oceanBaseDraft(),
      hasSavedResourceCredential(editingOceanBaseResourceId),
      Boolean(editingOceanBaseResourceId)
    );
  }
  function resetOceanBaseDraftTest() {
    oceanBaseDraftTest = null;
  }
  async function testOceanBaseDraftConnection() {
    oceanBaseDraftTest = { busy: true };
    if (oceanBaseAccessMode === 'agent') {
      oceanBaseDraftTest = await testAgentDraftConnection(
        'OceanBase',
        oceanBaseMCPResourceId,
        'OceanBase 连接测试失败',
        agentTargetConfig(Boolean(oceanBaseHost.trim()), {
          host: oceanBaseHost.trim(),
          port: Number(oceanBasePort),
          mode: oceanBaseMode,
          database: oceanBaseDatabase.trim(),
          service_name: oceanBaseServiceName.trim(),
          timeout_seconds: Number(oceanBaseTimeoutSeconds)
        }),
        { username: oceanBaseUsername.trim(), password: oceanBasePassword }
      );
      return;
    }
    try {
      const saved =
        editingOceanBaseResourceId &&
        !oceanBaseUsername.trim() &&
        !oceanBasePassword
          ? await testSavedDatabaseResource(editingOceanBaseResourceId)
          : null;
      if (saved) {
        oceanBaseDraftTest = saved;
        return;
      }
      const result = await testDraftOceanBase({
        host: oceanBaseHost.trim(),
        port: Number(oceanBasePort),
        mode: oceanBaseMode,
        database: oceanBaseDatabase.trim() || undefined,
        service_name: oceanBaseServiceName.trim() || undefined,
        username: oceanBaseUsername.trim(),
        password: oceanBasePassword,
        timeout_seconds: Number(oceanBaseTimeoutSeconds)
      });
      oceanBaseDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      oceanBaseDraftTest = {
        error: describeError(error, 'OceanBase 连接测试失败')
      };
    }
  }
  function continueOceanBaseAdd() {
    oceanBaseConfigurationAttempted = true;
    if (!oceanBaseConfigurationComplete()) return;
    oceanBaseConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function redisDraft() {
    return {
      accessMode: redisAccessMode,
      host: redisHost,
      port: redisPort,
      database: redisDatabase,
      username: redisUsername,
      password: redisPassword,
      timeoutSeconds: redisTimeoutSeconds,
      mcpServerResourceId: redisMCPResourceId
    };
  }
  function isRedisCompatibleKind(kind = resourceKind) {
    return kind === 'Redis' || kind === 'TongRDS';
  }
  function redisCompatibleResourceLabel() {
    return resourceKind === 'TongRDS' ? 'TongRDS' : 'Redis';
  }
  function resetRedisDraftTest() {
    redisDraftTest = null;
  }
  function redisConfigurationComplete() {
    if (redisAccessMode === 'agent' && !redisMCPResourceId) return false;
    if (redisAccessMode === 'agent' && !redisHost.trim()) return true;
    return Boolean(redisHost.trim());
  }
  async function testRedisDraftConnection() {
    redisDraftTest = { busy: true };
    if (redisAccessMode === 'agent') {
      redisDraftTest = await testAgentDraftConnection(
        resourceKind,
        redisMCPResourceId,
        `${redisCompatibleResourceLabel()} 连接测试失败`,
        agentTargetConfig(Boolean(redisHost.trim()), {
          host: redisHost.trim(),
          port: Number(redisPort),
          database: Number(redisDatabase),
          timeout_seconds: Number(redisTimeoutSeconds)
        }),
        { username: redisUsername.trim(), password: redisPassword }
      );
      return;
    }
    try {
      const test =
        resourceKind === 'TongRDS' ? testDraftTongRDS : testDraftRedis;
      const result = await test({
        host: redisHost.trim(),
        port: Number(redisPort),
        database: Number(redisDatabase),
        username: redisUsername.trim(),
        password: redisPassword,
        timeout_seconds: Number(redisTimeoutSeconds)
      });
      redisDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      redisDraftTest = {
        error: describeError(
          error,
          `${redisCompatibleResourceLabel()} 连接测试失败`
        )
      };
    }
  }
  function nacosDraft() {
    return {
      accessMode: nacosAccessMode,
      host: nacosHost,
      port: nacosPort,
      scheme: nacosScheme,
      contextPath: nacosContextPath,
      username: nacosUsername,
      password: nacosPassword,
      accessToken: nacosAccessToken,
      timeoutSeconds: nacosTimeoutSeconds,
      mcpServerResourceId: nacosMCPResourceId
    };
  }
  function nacosConfigurationComplete() {
    if (nacosAccessMode === 'agent' && !nacosMCPResourceId) return false;
    if (nacosAccessMode === 'agent' && !nacosHost.trim()) return true;
    return Boolean(nacosHost.trim());
  }
  function repositoryConfigurationComplete() {
    return resourceAddSubtype === 'Git'
      ? Boolean(
          repositoryURL.trim() &&
          repositorySelectedBranch &&
          repositorySelectedCommit &&
          repositoryPreviewVisible
        )
      : Boolean(
          repositoryBundleConfigured &&
          repositoryPreviewVisible &&
          (!repositoryBundleFile || repositoryBundleUploaded)
        );
  }
  function applyRepositoryPreview(
    data: RepositoryPreviewPayload,
    directory = ''
  ) {
    const entries = Array.isArray(data.entries) ? data.entries : [];
    if (directory) {
      const existing = new Set(
        repositoryPreviewEntries.map((entry) => entry.path)
      );
      repositoryPreviewEntries = [
        ...repositoryPreviewEntries,
        ...entries.filter(
          (entry: RepositoryPreviewEntry) => !existing.has(entry.path)
        )
      ];
      repositoryPreviewDirectories = [
        ...repositoryPreviewDirectories,
        directory
      ];
    } else {
      repositoryPreviewEntries = entries;
      repositoryPreviewDirectories = [''];
    }
    repositoryPreviewBranches = Array.isArray(data.branches)
      ? data.branches
      : [];
    repositorySelectedBranch = String(data.default_branch ?? '');
    repositorySelectedCommit = String(data.commit_id ?? '');
    if (repositorySelectedBranch)
      repositoryDefaultBranch = repositorySelectedBranch;
    repositoryPreviewVisible = true;
  }
  function invalidateRepositoryPreview() {
    repositoryPreviewController.cancelPreview();
    repositoryPreviewBusy = false;
    repositoryPreviewVisible = false;
    repositoryPreviewMessage = '';
    repositoryPreviewEntries = [];
    repositoryPreviewDirectories = [];
    repositoryDraftTest = null;
  }

  function queueRepositoryRevisions() {
    repositoryPreviewController.cancelRevisions();
    repositoryPreviewBranches = [];
    const url = repositoryURL.trim();
    if (!url) {
      repositoryRevisionLoading = false;
      return;
    }
    const savedResourceID =
      editingRepositoryResourceId &&
      repositoryExistingResource?.config?.url === url &&
      !repositoryUsername.trim() &&
      !repositoryPassword
        ? editingRepositoryResourceId
        : '';
    const body = JSON.stringify({
      subtype: 'Git',
      url,
      username: repositoryUsername.trim(),
      password: repositoryPassword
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
          repositoryRevisionLoading = true;
        },
        onSuccess: (revisions) => {
          repositoryPreviewBranches = revisions;
          const branch =
            revisions.find(
              (item) => item.branch === repositorySelectedBranch
            ) ??
            revisions.find((item) => item.is_default) ??
            revisions[0];
          if (branch) {
            repositorySelectedBranch = branch.branch;
            if (!branch.commits.includes(repositorySelectedCommit))
              repositorySelectedCommit = branch.commits[0] ?? '';
            repositoryDefaultBranch = branch.branch;
          }
        },
        onError: () => {
          repositoryPreviewBranches = [];
        },
        onFinish: () => {
          repositoryRevisionLoading = false;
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
        repositoryPreviewBusy = true;
        repositoryPreviewMessage = '';
        if (!path) {
          repositoryPreviewVisible = false;
          repositoryPreviewEntries = [];
          repositoryPreviewDirectories = [];
        }
        repositoryDraftTest = { busy: true };
      },
      onSuccess: (preview, path) => {
        applyRepositoryPreview(preview, path);
        repositoryDraftTest = {
          status: 'succeeded',
          message: '仓库内容读取通过'
        };
      },
      onError: (error) => {
        repositoryPreviewMessage = describeError(error, '仓库预览失败');
        repositoryDraftTest = {
          status: 'failed',
          error: repositoryPreviewMessage
        };
      },
      onFinish: () => {
        repositoryPreviewBusy = false;
      }
    });
  }

  async function previewRepositoryDraft(
    branch = repositorySelectedBranch || repositoryDefaultBranch,
    commitID = repositorySelectedCommit,
    directory = ''
  ) {
    if (
      editingRepositoryResourceId &&
      repositoryExistingResource?.config?.url === repositoryURL.trim() &&
      !repositoryUsername.trim() &&
      !repositoryPassword
    ) {
      await previewRepository(
        editingRepositoryResourceId,
        branch,
        commitID,
        directory
      );
      return;
    }
    const body = JSON.stringify({
      subtype: resourceAddSubtype,
      url: repositoryURL.trim(),
      branch: branch.trim() || 'main',
      commit_id: commitID,
      username: repositoryUsername.trim(),
      password: repositoryPassword,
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
  function resetNacosDraftTest() {
    nacosDraftTest = null;
  }
  async function testNacosDraftConnection() {
    nacosDraftTest = { busy: true };
    if (nacosAccessMode === 'agent') {
      nacosDraftTest = await testAgentDraftConnection(
        'Nacos',
        nacosMCPResourceId,
        'Nacos 连接测试失败',
        agentTargetConfig(Boolean(nacosHost.trim()), {
          host: nacosHost.trim(),
          port: Number(nacosPort),
          scheme: nacosScheme,
          context_path: nacosContextPath,
          timeout_seconds: Number(nacosTimeoutSeconds)
        }),
        {
          username: nacosUsername.trim(),
          password: nacosPassword,
          access_token: nacosAccessToken
        }
      );
      return;
    }
    try {
      const result = await testDraftNacos({
        host: nacosHost.trim(),
        port: Number(nacosPort),
        scheme: nacosScheme,
        context_path: nacosContextPath,
        username: nacosUsername,
        password: nacosPassword,
        access_token: nacosAccessToken,
        timeout_seconds: Number(nacosTimeoutSeconds)
      });
      nacosDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      nacosDraftTest = { error: describeError(error, 'Nacos 连接测试失败') };
    }
  }
  function kafkaConfigurationComplete() {
    if (kafkaAccessMode === 'agent' && !kafkaMCPResourceId) return false;
    if (kafkaAccessMode === 'agent' && !kafkaBrokers.trim()) return true;
    return Boolean(
      kafkaBrokers
        .split(/[\n,]+/)
        .map((v) => v.trim())
        .filter(Boolean).length
    );
  }
  function resetKafkaDraftTest() {
    kafkaDraftTest = null;
  }
  async function testKafkaDraftConnection() {
    kafkaDraftTest = { busy: true };
    if (kafkaAccessMode === 'agent') {
      kafkaDraftTest = await testAgentDraftConnection(
        'Kafka',
        kafkaMCPResourceId,
        'Kafka 连接测试失败',
        agentTargetConfig(Boolean(kafkaBrokers.trim()), {
          brokers: kafkaBrokers
            .split(/[\n,]+/)
            .map((value) => value.trim())
            .filter(Boolean),
          tls: kafkaTLS,
          tls_server_name: kafkaTLSServerName.trim(),
          timeout_seconds: Number(kafkaTimeoutSeconds)
        }),
        { username: kafkaUsername.trim(), password: kafkaPassword }
      );
      return;
    }
    try {
      const result = await testDraftKafka({
        brokers: kafkaBrokers
          .split(/[\n,]+/)
          .map((v) => v.trim())
          .filter(Boolean),
        username: kafkaUsername.trim(),
        password: kafkaPassword,
        tls: kafkaTLS,
        tls_server_name: kafkaTLSServerName.trim(),
        timeout_seconds: Number(kafkaTimeoutSeconds)
      });
      kafkaDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      kafkaDraftTest = { error: describeError(error, 'Kafka 连接测试失败') };
    }
  }
  function rocketMQDraft() {
    return {
      accessMode: rocketMQAccessMode,
      namesrvAddrs: parseRocketMQNameServers(rocketMQNameServers),
      brokerAddr: rocketMQBrokerAddress.trim(),
      namespace: rocketMQNamespace.trim(),
      accessKey: rocketMQAccessKey.trim(),
      secretKey: rocketMQSecretKey,
      timeoutSeconds: Number(rocketMQTimeoutSeconds),
      mcpServerResourceId: rocketMQMCPResourceId
    };
  }
  function rocketMQConfigurationComplete() {
    if (rocketMQAccessMode === 'agent' && !rocketMQMCPResourceId) return false;
    if (rocketMQAccessMode === 'agent' && !rocketMQNameServers.trim())
      return true;
    return parseRocketMQNameServers(rocketMQNameServers).length > 0;
  }
  function resetRocketMQDraftTest() {
    rocketMQDraftTest = null;
  }
  async function testRocketMQDraftConnection() {
    rocketMQDraftTest = { busy: true };
    const draft = rocketMQDraft();
    if (rocketMQAccessMode === 'agent') {
      rocketMQDraftTest = await testAgentDraftConnection(
        'RocketMQ',
        rocketMQMCPResourceId,
        'RocketMQ 连接测试失败',
        agentTargetConfig(draft.namesrvAddrs.length > 0, {
          namesrv_addrs: draft.namesrvAddrs,
          broker_addr: draft.brokerAddr,
          namespace: draft.namespace,
          timeout_seconds: draft.timeoutSeconds
        }),
        { access_key: draft.accessKey, secret_key: draft.secretKey }
      );
      return;
    }
    try {
      const result = await testDraftRocketMQ({
        namesrv_addrs: draft.namesrvAddrs,
        broker_addr: draft.brokerAddr,
        namespace: draft.namespace,
        access_key: draft.accessKey,
        secret_key: draft.secretKey,
        timeout_seconds: draft.timeoutSeconds
      });
      rocketMQDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      rocketMQDraftTest = {
        error: describeError(error, 'RocketMQ 连接测试失败')
      };
    }
  }
  function elasticsearchConfigurationComplete() {
    if (elasticsearchAccessMode === 'agent' && !elasticsearchMCPResourceId)
      return false;
    if (elasticsearchAccessMode === 'agent' && !elasticsearchURL.trim())
      return true;
    return Boolean(elasticsearchURL.trim());
  }
  function rabbitMQConfigurationComplete() {
    if (rabbitMQAccessMode === 'agent' && !rabbitMQMCPResourceId) return false;
    if (rabbitMQAccessMode === 'agent' && !rabbitMQURL.trim()) return true;
    return Boolean(rabbitMQURL.trim());
  }
  function natsConfigurationComplete() {
    if (natsAccessMode === 'agent' && !natsMCPResourceId) return false;
    if (natsAccessMode === 'agent' && !natsURL.trim()) return true;
    return Boolean(natsURL.trim());
  }
  function minIOConfigurationComplete() {
    if (minIOAccessMode === 'agent' && !minIOMCPResourceId) return false;
    if (minIOAccessMode === 'agent' && !minIOEndpoint.trim()) return true;
    return Boolean(minIOEndpoint.trim());
  }
  function resetElasticsearchDraftTest() {
    elasticsearchDraftTest = null;
  }
  async function testElasticsearchDraftConnection() {
    elasticsearchDraftTest = { busy: true };
    if (elasticsearchAccessMode === 'agent') {
      elasticsearchDraftTest = await testAgentDraftConnection(
        'Elasticsearch',
        elasticsearchMCPResourceId,
        'Elasticsearch 连接测试失败',
        agentTargetConfig(Boolean(elasticsearchURL.trim()), {
          url: elasticsearchURL.trim(),
          tls_insecure: elasticsearchTLSInsecure,
          timeout_seconds: Number(elasticsearchTimeoutSeconds)
        }),
        {
          username: elasticsearchUsername.trim(),
          password: elasticsearchPassword
        }
      );
      return;
    }
    try {
      const result = await testDraftElasticsearch({
        url: elasticsearchURL.trim(),
        username: elasticsearchUsername.trim(),
        password: elasticsearchPassword,
        tls_insecure: elasticsearchTLSInsecure,
        timeout_seconds: Number(elasticsearchTimeoutSeconds)
      });
      elasticsearchDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      elasticsearchDraftTest = {
        error: describeError(error, 'Elasticsearch 连接测试失败')
      };
    }
  }
  function resetRabbitMQDraftTest() {
    rabbitMQDraftTest = null;
  }
  async function testRabbitMQDraftConnection() {
    rabbitMQDraftTest = { busy: true };
    if (rabbitMQAccessMode === 'agent') {
      rabbitMQDraftTest = await testAgentDraftConnection(
        'RabbitMQ',
        rabbitMQMCPResourceId,
        'RabbitMQ 连接测试失败',
        agentTargetConfig(Boolean(rabbitMQURL.trim()), {
          url: rabbitMQURL.trim(),
          tls_insecure: rabbitMQTLSInsecure,
          timeout_seconds: Number(rabbitMQTimeoutSeconds)
        }),
        { username: rabbitMQUsername.trim(), password: rabbitMQPassword }
      );
      return;
    }
    try {
      const result = await testDraftRabbitMQ({
        url: rabbitMQURL.trim(),
        username: rabbitMQUsername.trim(),
        password: rabbitMQPassword,
        tls_insecure: rabbitMQTLSInsecure,
        timeout_seconds: Number(rabbitMQTimeoutSeconds)
      });
      rabbitMQDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      rabbitMQDraftTest = {
        error: describeError(error, 'RabbitMQ 连接测试失败')
      };
    }
  }
  function resetNATSDraftTest() {
    natsDraftTest = null;
  }
  async function testNATSDraftConnection() {
    natsDraftTest = { busy: true };
    if (natsAccessMode === 'agent') {
      natsDraftTest = await testAgentDraftConnection(
        'NATS',
        natsMCPResourceId,
        'NATS 连接测试失败',
        agentTargetConfig(Boolean(natsURL.trim()), {
          url: natsURL.trim(),
          monitoring_url: natsMonitoringURL.trim(),
          tls_insecure: natsTLSInsecure,
          timeout_seconds: Number(natsTimeoutSeconds)
        }),
        {
          username: natsUsername.trim(),
          password: natsPassword,
          token: natsToken
        }
      );
      return;
    }
    try {
      const result = await testDraftNATS({
        url: natsURL.trim(),
        monitoring_url: natsMonitoringURL.trim(),
        username: natsUsername.trim(),
        password: natsPassword,
        token: natsToken,
        tls_insecure: natsTLSInsecure,
        timeout_seconds: Number(natsTimeoutSeconds)
      });
      natsDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      natsDraftTest = { error: describeError(error, 'NATS 连接测试失败') };
    }
  }
  function resetMinIODraftTest() {
    minIODraftTest = null;
  }
  async function testMinIODraftConnection() {
    minIODraftTest = { busy: true };
    if (minIOAccessMode === 'agent') {
      minIODraftTest = await testAgentDraftConnection(
        'MinIO',
        minIOMCPResourceId,
        'MinIO 连接测试失败',
        agentTargetConfig(Boolean(minIOEndpoint.trim()), {
          endpoint: minIOEndpoint.trim(),
          region: minIORegion.trim(),
          secure: minIOSecure,
          timeout_seconds: Number(minIOTimeoutSeconds)
        }),
        {
          access_key: minIOAccessKey.trim(),
          secret_key: minIOSecretKey,
          session_token: minIOSessionToken
        }
      );
      return;
    }
    try {
      const result = await testDraftMinIO({
        endpoint: minIOEndpoint.trim(),
        access_key: minIOAccessKey.trim(),
        secret_key: minIOSecretKey,
        session_token: minIOSessionToken,
        region: minIORegion.trim(),
        secure: minIOSecure,
        timeout_seconds: Number(minIOTimeoutSeconds)
      });
      minIODraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      minIODraftTest = { error: describeError(error, 'MinIO 连接测试失败') };
    }
  }
  function openElasticsearchWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'Elasticsearch';
    resourceAddCategory = 'ElasticSearch';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingElasticsearchResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    elasticsearchAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    elasticsearchURL = String(resource.config?.url ?? '');
    elasticsearchTLSInsecure = Boolean(resource.config?.tls_insecure);
    elasticsearchTimeoutSeconds = Number(
      resource.config?.timeout_seconds ?? 10
    );
    elasticsearchUsername = '';
    elasticsearchPassword = '';
    elasticsearchMCPResourceId = resource.agent_ref ?? '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openRabbitMQWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'RabbitMQ';
    resourceAddCategory = 'RabbitMQ';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingRabbitMQResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    rabbitMQAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    rabbitMQURL = String(resource.config?.url ?? '');
    rabbitMQTimeoutSeconds = Number(resource.config?.timeout_seconds ?? 10);
    rabbitMQTLSInsecure = Boolean(resource.config?.tls_insecure);
    rabbitMQMCPResourceId = resource.agent_ref ?? '';
    rabbitMQUsername = '';
    rabbitMQPassword = '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openNATSWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'NATS';
    resourceAddCategory = 'NATS';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingNATSResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(', ');
    natsAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    natsURL = String(resource.config?.url ?? '');
    natsMonitoringURL = String(resource.config?.monitoring_url ?? '');
    natsTLSInsecure = Boolean(resource.config?.tls_insecure);
    natsTimeoutSeconds = Number(resource.config?.timeout_seconds ?? 10);
    natsMCPResourceId = resource.agent_ref ?? '';
    natsUsername = '';
    natsPassword = '';
    natsToken = '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openMinIOWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'MinIO';
    resourceAddCategory = 'MinIO';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingMinIOResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    minIOAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    minIOEndpoint = String(resource.config?.endpoint ?? '');
    minIORegion = String(resource.config?.region ?? '');
    minIOSecure = Boolean(resource.config?.secure);
    minIOTimeoutSeconds = Number(resource.config?.timeout_seconds ?? 10);
    minIOMCPResourceId = resource.agent_ref ?? '';
    minIOAccessKey = '';
    minIOSecretKey = '';
    minIOSessionToken = '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openKafkaWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'Kafka';
    resourceAddCategory = 'Kafka';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingKafkaResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    kafkaAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    kafkaBrokers = Array.isArray(resource.config?.brokers)
      ? resource.config.brokers.join('\n')
      : '';
    kafkaTLS = Boolean(resource.config?.tls);
    kafkaTLSServerName = String(resource.config?.tls_server_name ?? '');
    kafkaUsername = '';
    kafkaPassword = '';
    kafkaMCPResourceId = resource.agent_ref ?? '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openRocketMQWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'RocketMQ';
    resourceAddCategory = 'RocketMQ';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingRocketMQResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([key, value]) => `${key}=${value}`)
      .join(', ');
    rocketMQAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    rocketMQNameServers = Array.isArray(resource.config?.namesrv_addrs)
      ? resource.config.namesrv_addrs.join(', ')
      : '';
    rocketMQBrokerAddress = String(resource.config?.broker_addr ?? '');
    rocketMQNamespace = String(resource.config?.namespace ?? '');
    rocketMQTimeoutSeconds = Number(resource.config?.timeout_seconds ?? 10);
    rocketMQMCPResourceId = resource.agent_ref ?? '';
    rocketMQAccessKey = '';
    rocketMQSecretKey = '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function syncPostgreSQLEditor(resource: Resource) {
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    postgresqlAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    postgresqlHost = String(resource.config?.host ?? '');
    postgresqlPort = Number(resource.config?.port ?? 5432);
    postgresqlDatabase = String(resource.config?.database ?? '');
    postgresqlUsername = '';
    postgresqlPassword = '';
    postgresqlMCPResourceId = resource.agent_ref ?? '';
  }
  function openMySQLWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'MySQL';
    resourceAddCategory = 'MySQL';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingMySQLResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    resourceName = resource.name;
    resourceLabels = Object.entries(resource.labels ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join(', ');
    mysqlAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    mysqlHost = String(resource.config?.host ?? '');
    mysqlPort = Number(resource.config?.port ?? 3306);
    mysqlDatabase = String(resource.config?.database ?? '');
    mysqlUsername = '';
    mysqlPassword = '';
    mysqlMCPResourceId = resource.agent_ref ?? '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openPostgreSQLWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'PostgreSQL';
    resourceAddCategory = 'PostgreSQL';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingPostgreSQLResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    syncPostgreSQLEditor(resource);
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openRedisWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = resource.kind;
    resourceAddCategory = resource.kind;
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingRedisResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    redisAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    redisHost = String(resource.config?.host ?? '');
    redisPort = Number(resource.config?.port ?? 6379);
    redisDatabase = Number(resource.config?.database ?? 0);
    redisUsername = '';
    redisPassword = '';
    redisMCPResourceId = resource.agent_ref ?? '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function openNacosWorkflowForEdit(resource: Resource) {
    onSelectResourceScope(resource.scope_id);
    selectedScopeId = resource.scope_id;
    resourceCreateScopeId = resource.scope_id;
    selectedResourceId = resource.id;
    resourceKind = 'Nacos';
    resourceAddCategory = 'Nacos';
    resourceAddSubtype = resourceSubtypeFor(resource);
    editingNacosResourceId = resource.id;
    editingResourceId = '';
    editingDockerResourceId = '';
    editingKubernetesResourceId = '';
    editingHostResourceId = '';
    nacosAccessMode =
      String(resource.subtype ?? '').toLowerCase() === 'agent'
        ? 'agent'
        : 'direct';
    nacosHost = String(resource.config?.host ?? '');
    nacosPort = Number(resource.config?.port ?? 8848);
    nacosScheme = String(resource.config?.scheme ?? 'http');
    nacosContextPath = String(resource.config?.context_path ?? '/nacos');
    nacosUsername = '';
    nacosPassword = '';
    nacosAccessToken = '';
    nacosMCPResourceId = resource.agent_ref ?? '';
    resourceAddStep = 1;
    resourceAddMenuOpen = true;
    resourceEditorOpen = false;
  }
  function hostConfigurationIssues() {
    const issues: string[] = [];
    if (hostCredentialLoading) issues.push('正在读取 Host 凭据');
    if (hostAccessMode === 'agent' && !hostMCPResourceId)
      issues.push('关联 MCP');
    if (hostAccessMode === 'agent' && !hostConnectionOverride) return issues;
    if (hostHost.trim() && !hostUsername.trim()) issues.push('SSH 用户');
    if (
      hostHost.trim() &&
      hostAuthMethod === 'password' &&
      !hostPassword.trim() &&
      !hostDraft().credentialConfigured
    )
      issues.push('SSH 密码');
    if (
      hostHost.trim() &&
      hostAuthMethod === 'key' &&
      !hostPrivateKey.trim() &&
      !hostDraft().credentialConfigured
    )
      issues.push('SSH 私钥');
    if (!Number.isFinite(hostPort) || hostPort < 1 || hostPort > 65535)
      issues.push('SSH 端口');
    if (
      !Number.isFinite(hostTimeoutSeconds) ||
      hostTimeoutSeconds < 1 ||
      hostTimeoutSeconds > 300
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
      resources.find((resource) => resource.id === hostMCPResourceId)?.name ??
      ''
    );
  }
  function resetHostDraftTest() {
    if (!hostDraftTestBusy) hostDraftTest = null;
  }
  async function testHostDraftConnection() {
    hostDraftTestBusy = true;
    hostDraftTest = { error: '正在测试 Host 连接，请稍候…' };
    try {
      if (!hostConfigurationComplete())
        throw new Error(
          `请检查：${hostConfigurationIssues().join('、') || 'Host 配置'}。`
        );
      if (hostAccessMode === 'agent') {
        const draft = hostDraft();
        hostDraftTest = await testAgentDraftConnection(
          'Host',
          hostMCPResourceId,
          'Host 连接测试失败',
          hostConfigForSave(draft),
          hostCredentialForSave(draft)
        );
        return;
      }
      const credential = hostCredentialForSave(hostDraft());
      const result = await api.testDraftHost({
        host: hostHost.trim(),
        port: hostPort,
        username: hostUsername.trim(),
        auth_method: hostAuthMethod,
        password: credential.password,
        private_key: credential.private_key,
        passphrase: credential.passphrase,
        known_hosts: credential.known_hosts,
        timeout_seconds: hostTimeoutSeconds
      });
      hostDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      hostDraftTest = { error: describeError(error, 'Host 连接测试失败') };
    } finally {
      hostDraftTestBusy = false;
    }
  }
  function kubernetesConfigurationIssues() {
    if (kubernetesCredentialLoading) return ['正在读取 Kubernetes 凭据'];
    if (kubernetesIsAgent() && !kubernetesMCPResourceId.trim())
      return ['关联 MCP'];
    if (
      kubernetesIsAgent() &&
      !kubernetesMCPs.some(
        (server) =>
          server.id === kubernetesMCPResourceId && server.kind === 'MCP'
      )
    )
      return ['活动的 MCP'];
    if (kubernetesIsAgent() && !kubernetesConnectionOverride) return [];
    if (
      kubernetesConnectionMode === 'kubeconfig' &&
      !kubernetesKubeconfig.trim() &&
      !kubernetesDraft().credentialConfigured
    )
      return ['Kubeconfig'];
    if (kubernetesConnectionMode === 'endpoint' && !kubernetesServer.trim())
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
    kubernetesDraftTestBusy = true;
    const draft = kubernetesDraft();
    kubernetesDraftTest = { error: '正在测试 Kubernetes 连接，请稍候…' };
    try {
      if (!kubernetesConfigurationComplete()) {
        throw new Error('请检查 Kubernetes 配置。');
      }
      if (draft.isAgent) {
        kubernetesDraftTest = await testAgentDraftConnection(
          'Kubernetes',
          kubernetesMCPResourceId,
          'Kubernetes 连接测试失败',
          kubernetesConfigForSave(draft),
          kubernetesCredentialForSave(draft)
        );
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
      kubernetesDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      kubernetesDraftTest = {
        error: describeError(error, 'Kubernetes 连接测试失败')
      };
    } finally {
      kubernetesDraftTestBusy = false;
    }
  }

  function dockerConfigurationComplete() {
    if (dockerCredentialLoading) return false;
    if (!dockerConnectionConfigurationValid(dockerDraft())) return false;
    if (dockerAccessMode === 'agent' && !dockerAgentConnectionOverride) {
      const server = resources.find(
        (resource) => resource.id === dockerMCPResourceId
      );
      return Boolean(server && server.kind === 'MCP');
    }
    return true;
  }

  function dockerConfigurationIssues() {
    const issues: string[] = [];
    if (dockerCredentialLoading) issues.push('正在读取 TLS 凭据');
    if (dockerAccessMode === 'agent' && !dockerAgentConnectionOverride) {
      if (!dockerMCPResourceId) issues.push('关联 MCP');
      else if (
        !dockerMCPs.some(
          (server) => server.id === dockerMCPResourceId && server.kind === 'MCP'
        )
      )
        issues.push('活动的 MCP');
      return issues;
    }
    if (!dockerHost.trim() || !dockerHostValidForDraft())
      issues.push('Docker Host URL');
    if (Boolean(dockerCertBase64.trim()) !== Boolean(dockerKeyBase64.trim()))
      issues.push('客户端证书和私钥');
    if (dockerCABase64.trim() && !dockerTLSValueValid(dockerCABase64))
      issues.push('CA 证书 Base64 内容');
    if (dockerCertBase64.trim() && !dockerTLSValueValid(dockerCertBase64))
      issues.push('客户端证书 Base64 内容');
    if (dockerKeyBase64.trim() && !dockerTLSValueValid(dockerKeyBase64))
      issues.push('客户端私钥 Base64 内容');
    if (
      (dockerCABase64.trim() ||
        dockerCertBase64.trim() ||
        dockerKeyBase64.trim() ||
        dockerSkipTLSVerify) &&
      !dockerHost.trim()
    )
      issues.push('启用 TLS 时填写 Docker Host URL');
    return issues;
  }

  function dockerHostValidForDraft() {
    return dockerHostValid(dockerHost);
  }

  function selectDockerAccessMode(mode: DockerAccessMode) {
    dockerAccessMode = mode;
    resourceAddSubtype = mode === 'agent' ? 'Agent' : 'Direct';
    if (mode === 'agent') {
      dockerAgentConnectionOverride = false;
      dockerHost = '';
      dockerCABase64 = '';
      dockerCertBase64 = '';
      dockerKeyBase64 = '';
      dockerSkipTLSVerify = false;
    } else {
      dockerMCPResourceId = '';
    }
    dockerConfigurationAttempted = false;
    dockerDraftTest = null;
  }

  function dockerMCPName() {
    return (
      resources.find((resource) => resource.id === dockerMCPResourceId)?.name ??
      ''
    );
  }

  function resetDockerDraftTest() {
    if (!dockerDraftTestBusy) {
      dockerDraftTest = null;
    }
  }

  async function testDockerDraftConnection() {
    dockerDraftTestBusy = true;
    dockerDraftTest = { error: '正在测试 Docker 连接，请稍候…' };
    try {
      if (!dockerConfigurationComplete()) {
        throw new Error(
          `请检查：${dockerConfigurationIssues().join('、') || 'Docker 配置'}。`
        );
      }
      if (dockerAccessMode === 'agent') {
        const draft = dockerDraft();
        dockerDraftTest = await testAgentDraftConnection(
          'Docker',
          dockerMCPResourceId,
          'Docker 连接测试失败',
          dockerConfigForSave(draft),
          dockerCredentialForSave(draft)
        );
        return;
      }
      const credential = dockerCredentialForSave(dockerDraft());
      const result = await api.testDraftDocker({
        daemon_type: dockerDaemonType,
        namespace: dockerNamespace,
        host: dockerHost.trim(),
        timeout: dockerTimeoutSeconds,
        tls_ca: credential.tls_ca,
        tls_cert: credential.tls_cert,
        tls_key: credential.tls_key,
        skip_tls_verify: dockerSkipTLSVerify
      });
      dockerDraftTest = {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    } catch (error) {
      dockerDraftTest = { error: describeError(error, 'Docker 连接测试失败') };
    } finally {
      dockerDraftTestBusy = false;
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

  function continueDockerAdd() {
    dockerConfigurationAttempted = true;
    if (dockerConfigurationComplete()) {
      dockerConfigurationAttempted = false;
      autoSummaryTestKey = '';
      resourceAddStep = 3;
    }
  }
  function continueKubernetesAdd() {
    kubernetesConfigurationAttempted = true;
    if (!kubernetesConfigurationComplete()) return;
    kubernetesConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueHostAdd() {
    hostConfigurationAttempted = true;
    if (!hostConfigurationComplete()) return;
    hostConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueRedisAdd() {
    redisConfigurationAttempted = true;
    if (!redisConfigurationComplete()) return;
    redisConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueNacosAdd() {
    nacosConfigurationAttempted = true;
    if (!nacosConfigurationComplete()) return;
    nacosConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueKafkaAdd() {
    kafkaConfigurationAttempted = true;
    if (!kafkaConfigurationComplete()) return;
    kafkaConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueRocketMQAdd() {
    rocketMQConfigurationAttempted = true;
    if (!rocketMQConfigurationComplete()) return;
    rocketMQConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueElasticsearchAdd() {
    elasticsearchConfigurationAttempted = true;
    if (!elasticsearchConfigurationComplete()) return;
    elasticsearchConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueRabbitMQAdd() {
    rabbitMQConfigurationAttempted = true;
    if (!rabbitMQConfigurationComplete()) return;
    rabbitMQConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueNATSAdd() {
    natsConfigurationAttempted = true;
    if (!natsConfigurationComplete()) return;
    natsConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueMinIOAdd() {
    minIOConfigurationAttempted = true;
    if (!minIOConfigurationComplete()) return;
    minIOConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
  }
  function continueMySQLAdd() {
    mysqlConfigurationAttempted = true;
    if (!mysqlConfigurationComplete()) return;
    mysqlConfigurationAttempted = false;
    autoSummaryTestKey = '';
    resourceAddStep = 3;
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

  async function createResource() {
    if (resourceKind === 'MCP') {
      await createSpecialResource();
      return;
    }
    if (resourceKind === 'Docker') {
      await createDockerFromWorkflow();
      return;
    }
    if (resourceKind === 'Kubernetes') {
      await createKubernetesFromWorkflow();
      return;
    }
    if (resourceKind === 'Host') {
      await createHostFromWorkflow();
      return;
    }
    if (resourceKind === 'PostgreSQL') {
      await runResourceAction(savePostgreSQLWorkflow);
      return;
    }
    if (resourceKind === 'MySQL') {
      await runResourceAction(saveMySQLWorkflow);
      return;
    }
    if (resourceKind === 'Oracle') {
      await runResourceAction(saveOracleWorkflow);
      return;
    }
    if (resourceKind === 'OceanBase') {
      await runResourceAction(saveOceanBaseWorkflow);
      return;
    }
    if (isRedisCompatibleKind()) {
      await runResourceAction(saveRedisWorkflow);
      return;
    }
    if (resourceKind === 'Nacos') {
      await runResourceAction(saveNacosWorkflow);
      return;
    }
    if (resourceKind === 'Kafka') {
      await runResourceAction(saveKafkaWorkflow);
      return;
    }
    if (resourceKind === 'RocketMQ') {
      await runResourceAction(saveRocketMQWorkflow);
      return;
    }
    if (resourceKind === 'Elasticsearch') {
      await runResourceAction(saveElasticsearchWorkflow);
      return;
    }
    if (resourceKind === 'RabbitMQ') {
      await runResourceAction(saveRabbitMQWorkflow);
      return;
    }
    if (resourceKind === 'MinIO') {
      await runResourceAction(saveMinIOWorkflow);
      return;
    }
    if (resourceKind === 'Repository') {
      await runResourceAction(saveRepositoryWorkflow);
      return;
    }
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
        kubernetesConfigurationAttempted = true;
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
        agent_ref: draft.isAgent ? kubernetesMCPResourceId : undefined,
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
        dockerConfigurationAttempted = true;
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
        hostConfigurationAttempted = true;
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
    if (resourceKind === 'Repository') repositoryWorkflowError = '';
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
        repositoryWorkflowError = message;
      else onError(message);
    } finally {
      busy = false;
    }
  }

  async function createSpecialResource() {
    await runResourceAction(async () => {
      const returnToConnection =
        resourceKind === 'MCP' && mcpServerReturnContext !== null;
      if (!resourceAddCategory || !resourceAddSubtype || !resourceName.trim()) {
        throw new Error('请先完成基础配置中的资源类型、资源子类型和资源名称。');
      }
      if (resourceKind === 'MCP' && !mcpConfigurationValid()) {
        throw new Error('请填写有效的 MCP Server 地址和配置。');
      }
      const config =
        resourceKind === 'MCP'
          ? mcpConfigForSave()
          : buildSchemaConfig(
              createSchema,
              resourceConfigValues,
              resourceConfig
            );
      if (
        resourceKind !== 'MCP' &&
        resourceSupportsEndpointTimeout(resourceKind)
      )
        config.timeout_seconds = genericTimeoutSeconds;
      const credentialDraft =
        resourceKind === 'MCP'
          ? await createMCPCredential()
          : await createResourceCredential(
              createSchema,
              resourceSensitiveValues
            );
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
      (resource) => resource.id === editingDockerResourceId
    );
    if (!docker) return;
    await runResourceAction(async () => {
      if (!dockerConfigurationComplete()) {
        dockerConfigurationAttempted = true;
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
      editingDockerResourceId = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`Docker 资源“${updated.name}”已更新`);
      await loadResourceDetails(updated.id);
    });
  }
  async function updateKubernetesFromWorkflow() {
    const resource = resources.find(
      (item) => item.id === editingKubernetesResourceId
    );
    if (!resource) return;
    await runResourceAction(async () => {
      if (!kubernetesConfigurationComplete()) {
        kubernetesConfigurationAttempted = true;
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
        agent_ref: draft.isAgent ? kubernetesMCPResourceId : null,
        labels: parseLabels(resourceLabels),
        config: kubernetesConfigForSave(draft),
        credential: credentialDraft
      });
      resources = resources.map((item) =>
        item.id === updated.id ? updated : item
      );
      selectedResourceId = updated.id;
      editingKubernetesResourceId = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`Kubernetes 资源“${updated.name}”已更新`);
      await loadResourceDetails(updated.id);
    });
  }

  async function updateHostFromWorkflow() {
    const existing = resources.find(
      (item) => item.id === editingHostResourceId
    );
    if (!existing) return;
    await runResourceAction(async () => {
      if (!hostConfigurationComplete()) {
        hostConfigurationAttempted = true;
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
      editingHostResourceId = '';
      resourceAddMenuOpen = false;
      resourceAddStep = 1;
      onNotice(`Host 资源“${updated.name}”已更新`);
      await loadResourceDetails(updated.id);
    });
  }

  function editingDatabaseResourceID(kind: DatabaseResourceDraft['kind']) {
    switch (kind) {
      case 'PostgreSQL':
        return editingPostgreSQLResourceId;
      case 'MySQL':
        return editingMySQLResourceId;
      case 'Oracle':
        return editingOracleResourceId;
      case 'OceanBase':
        return editingOceanBaseResourceId;
    }
  }

  function markDatabaseConfigurationAttempted(
    kind: DatabaseResourceDraft['kind']
  ) {
    switch (kind) {
      case 'PostgreSQL':
        postgresqlConfigurationAttempted = true;
        break;
      case 'MySQL':
        mysqlConfigurationAttempted = true;
        break;
      case 'Oracle':
        oracleConfigurationAttempted = true;
        break;
      case 'OceanBase':
        oceanBaseConfigurationAttempted = true;
        break;
    }
  }

  function clearEditingDatabaseResource(kind: DatabaseResourceDraft['kind']) {
    switch (kind) {
      case 'PostgreSQL':
        editingPostgreSQLResourceId = '';
        break;
      case 'MySQL':
        editingMySQLResourceId = '';
        break;
      case 'Oracle':
        editingOracleResourceId = '';
        break;
      case 'OceanBase':
        editingOceanBaseResourceId = '';
        break;
    }
  }

  async function saveDatabaseWorkflow(draft: DatabaseResourceDraft) {
    const editingResourceID = editingDatabaseResourceID(draft.kind);
    if (
      !databaseDraftComplete(
        draft,
        hasSavedResourceCredential(editingResourceID),
        Boolean(editingResourceID)
      )
    ) {
      markDatabaseConfigurationAttempted(draft.kind);
      throw new Error(`请检查 ${draft.kind} 配置。`);
    }

    const existing = resources.find((item) => item.id === editingResourceID);
    const body = buildDatabaseResourceBody(
      draft,
      resourceName.trim(),
      parseLabels(resourceLabels),
      stageCredential
    );
    const saved = existing
      ? await updateWorkflowResourceRecord(existing.id, body)
      : await createResourceRecord({
          scope_id: resourceCreateScopeId,
          kind: draft.kind,
          ...body
        });

    resources = existing
      ? resources.map((item) => (item.id === saved.id ? saved : item))
      : [saved, ...resources];
    selectedResourceId = saved.id;
    resourceAddMenuOpen = false;
    resourceAddStep = 1;
    clearEditingDatabaseResource(draft.kind);
    onNotice(
      `${draft.kind} 资源“${saved.name}”${existing ? '已更新' : '已创建'}`
    );
  }

  async function savePostgreSQLWorkflow() {
    await saveDatabaseWorkflow(postgresqlDraft());
  }

  async function saveMySQLWorkflow() {
    await saveDatabaseWorkflow(mysqlDraft());
  }

  async function saveOracleWorkflow() {
    await saveDatabaseWorkflow(oracleDraft());
  }

  async function saveOceanBaseWorkflow() {
    await saveDatabaseWorkflow(oceanBaseDraft());
  }

  async function saveKafkaWorkflow() {
    if (!kafkaConfigurationComplete()) {
      kafkaConfigurationAttempted = true;
      throw new Error('请检查 Kafka 配置。');
    }
    const existing = resources.find((r) => r.id === editingKafkaResourceId);
    let credentialDraft: Record<string, unknown> | null | undefined = undefined;
    if (kafkaUsername.trim() || kafkaPassword) {
      const secret = JSON.stringify({
        username: kafkaUsername.trim(),
        password: kafkaPassword
      });
      credentialDraft = stageCredential('Kafka 凭据', secret);
    }
    const brokers = kafkaBrokers
      .split(/[\n,]+/)
      .map((v) => v.trim())
      .filter(Boolean);
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: kafkaAccessMode === 'agent' ? 'Agent' : 'Direct',
      agent_ref: kafkaAccessMode === 'agent' ? kafkaMCPResourceId : null,
      labels: parseLabels(resourceLabels),
      credential: credentialDraft,
      config:
        kafkaAccessMode === 'agent' && brokers.length === 0
          ? {}
          : {
              brokers,
              tls: kafkaTLS,
              tls_server_name: kafkaTLSServerName.trim(),
              timeout_seconds: Number(kafkaTimeoutSeconds)
            }
    };
    if (!existing) {
      const c = await createResourceRecord({
        scope_id: selectedScopeId,
        kind: 'Kafka',
        subtype: body.subtype as string,
        agent_ref: body.agent_ref as string | null,
        credential: credentialDraft,
        name: body.name as string,
        labels: body.labels as Record<string, string>,
        config: body.config as Record<string, unknown>
      });
      resources = [c, ...resources];
      selectedResourceId = c.id;
      onNotice(`Kafka 资源“${c.name}”已创建`);
    } else {
      const u = await updateWorkflowResourceRecord(existing.id, body);
      resources = resources.map((r) => (r.id === u.id ? u : r));
      selectedResourceId = u.id;
      onNotice(`Kafka 资源“${u.name}”已更新`);
    }
    resourceAddMenuOpen = false;
    editingKafkaResourceId = '';
    resourceAddStep = 1;
  }
  async function saveRocketMQWorkflow() {
    if (!rocketMQConfigurationComplete()) {
      rocketMQConfigurationAttempted = true;
      throw new Error('请检查 RocketMQ 配置。');
    }
    const existing = resources.find(
      (resource) => resource.id === editingRocketMQResourceId
    );
    const draft = rocketMQDraft();
    let credentialDraft: Record<string, unknown> | null | undefined = undefined;
    if (draft.accessKey || draft.secretKey) {
      credentialDraft = stageCredential(
        'RocketMQ 凭据',
        JSON.stringify({
          access_key: draft.accessKey,
          secret_key: draft.secretKey
        })
      );
    }
    const config =
      draft.namesrvAddrs.length === 0 && rocketMQAccessMode === 'agent'
        ? {}
        : {
            namesrv_addrs: draft.namesrvAddrs,
            broker_addr: draft.brokerAddr,
            namespace: draft.namespace,
            timeout_seconds: draft.timeoutSeconds
          };
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: rocketMQAccessMode === 'agent' ? 'Agent' : 'Direct',
      agent_ref: rocketMQAccessMode === 'agent' ? rocketMQMCPResourceId : null,
      labels: parseLabels(resourceLabels),
      credential: credentialDraft,
      config
    };
    if (!existing) {
      const created = await createResourceRecord({
        scope_id: selectedScopeId,
        kind: 'RocketMQ',
        subtype: body.subtype as string,
        agent_ref: body.agent_ref as string | null,
        credential: credentialDraft,
        name: body.name as string,
        labels: body.labels as Record<string, string>,
        config
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      onNotice(`RocketMQ 资源“${created.name}”已创建`);
    } else {
      const updated = await updateWorkflowResourceRecord(existing.id, body);
      resources = resources.map((resource) =>
        resource.id === updated.id ? updated : resource
      );
      selectedResourceId = updated.id;
      onNotice(`RocketMQ 资源“${updated.name}”已更新`);
    }
    resourceAddMenuOpen = false;
    editingRocketMQResourceId = '';
    resourceAddStep = 1;
  }
  async function saveElasticsearchWorkflow() {
    if (!elasticsearchConfigurationComplete()) {
      elasticsearchConfigurationAttempted = true;
      throw new Error('请检查 Elasticsearch 配置。');
    }
    const existing = resources.find(
      (r) => r.id === editingElasticsearchResourceId
    );
    let credentialDraft: Record<string, unknown> | null | undefined = undefined;
    if (elasticsearchUsername.trim() || elasticsearchPassword) {
      const secret = JSON.stringify({
        username: elasticsearchUsername.trim(),
        password: elasticsearchPassword
      });
      credentialDraft = stageCredential('Elasticsearch API 凭据', secret);
    }
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: elasticsearchAccessMode === 'agent' ? 'Agent' : 'Direct',
      agent_ref:
        elasticsearchAccessMode === 'agent' ? elasticsearchMCPResourceId : null,
      labels: parseLabels(resourceLabels),
      credential: credentialDraft,
      config:
        elasticsearchAccessMode === 'agent' && !elasticsearchURL.trim()
          ? {}
          : {
              url: elasticsearchURL.trim(),
              tls_insecure: elasticsearchTLSInsecure,
              timeout_seconds: Number(elasticsearchTimeoutSeconds)
            }
    };
    if (!existing) {
      const c = await createResourceRecord({
        scope_id: selectedScopeId,
        kind: 'Elasticsearch',
        subtype: body.subtype as string,
        agent_ref: body.agent_ref as string | null,
        credential: credentialDraft,
        name: body.name as string,
        labels: body.labels as Record<string, string>,
        config: body.config as Record<string, unknown>
      });
      resources = [c, ...resources];
      selectedResourceId = c.id;
      onNotice(`Elasticsearch 资源“${c.name}”已创建`);
    } else {
      const u = await updateWorkflowResourceRecord(existing.id, body);
      resources = resources.map((r) => (r.id === u.id ? u : r));
      selectedResourceId = u.id;
      onNotice(`Elasticsearch 资源“${u.name}”已更新`);
    }
    resourceAddMenuOpen = false;
    editingElasticsearchResourceId = '';
    resourceAddStep = 1;
  }
  async function saveRabbitMQWorkflow() {
    if (!rabbitMQConfigurationComplete()) {
      rabbitMQConfigurationAttempted = true;
      throw new Error('请检查 RabbitMQ 配置。');
    }
    const existing = resources.find((r) => r.id === editingRabbitMQResourceId);
    let credentialDraft: Record<string, unknown> | null | undefined = undefined;
    if (rabbitMQUsername.trim() || rabbitMQPassword) {
      const secret = JSON.stringify({
        username: rabbitMQUsername.trim(),
        password: rabbitMQPassword
      });
      credentialDraft = stageCredential('RabbitMQ Management API 凭据', secret);
    }
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: rabbitMQAccessMode === 'agent' ? 'Agent' : 'Direct',
      agent_ref: rabbitMQAccessMode === 'agent' ? rabbitMQMCPResourceId : null,
      labels: parseLabels(resourceLabels),
      credential: credentialDraft,
      config:
        rabbitMQAccessMode === 'agent' && !rabbitMQURL.trim()
          ? {}
          : {
              url: rabbitMQURL.trim(),
              timeout_seconds: Number(rabbitMQTimeoutSeconds),
              tls_insecure: rabbitMQTLSInsecure
            }
    };
    if (!existing) {
      const c = await createResourceRecord({
        scope_id: selectedScopeId,
        kind: 'RabbitMQ',
        subtype: body.subtype as string,
        agent_ref: body.agent_ref as string | null,
        credential: credentialDraft,
        name: body.name as string,
        labels: body.labels as Record<string, string>,
        config: body.config as Record<string, unknown>
      });
      resources = [c, ...resources];
      selectedResourceId = c.id;
      onNotice(`RabbitMQ 资源“${c.name}”已创建`);
    } else {
      const u = await updateWorkflowResourceRecord(existing.id, body);
      resources = resources.map((r) => (r.id === u.id ? u : r));
      selectedResourceId = u.id;
      onNotice(`RabbitMQ 资源“${u.name}”已更新`);
    }
    resourceAddMenuOpen = false;
    editingRabbitMQResourceId = '';
    resourceAddStep = 1;
  }
  async function saveNATSWorkflow() {
    if (!natsConfigurationComplete()) {
      natsConfigurationAttempted = true;
      throw new Error('请检查 NATS 配置。');
    }
    const existing = resources.find(
      (resource) => resource.id === editingNATSResourceId
    );
    let credentialDraft: Record<string, unknown> | null | undefined = undefined;
    if (natsUsername.trim() || natsPassword || natsToken) {
      credentialDraft = stageCredential(
        'NATS 凭据',
        JSON.stringify({
          username: natsUsername.trim(),
          password: natsPassword,
          token: natsToken
        })
      );
    }
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: natsAccessMode === 'agent' ? 'Agent' : 'Direct',
      agent_ref: natsAccessMode === 'agent' ? natsMCPResourceId : null,
      labels: parseLabels(resourceLabels),
      credential: credentialDraft,
      config:
        natsAccessMode === 'agent' && !natsURL.trim()
          ? {}
          : {
              url: natsURL.trim(),
              monitoring_url: natsMonitoringURL.trim(),
              tls_insecure: natsTLSInsecure,
              timeout_seconds: Number(natsTimeoutSeconds)
            }
    };
    if (!existing) {
      const created = await createResourceRecord({
        scope_id: selectedScopeId,
        kind: 'NATS',
        subtype: body.subtype as string,
        agent_ref: body.agent_ref as string | null,
        credential: credentialDraft,
        name: body.name as string,
        labels: body.labels as Record<string, string>,
        config: body.config as Record<string, unknown>
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      onNotice(`NATS 资源“${created.name}”已创建`);
    } else {
      const updated = await updateWorkflowResourceRecord(existing.id, body);
      resources = resources.map((resource) =>
        resource.id === updated.id ? updated : resource
      );
      selectedResourceId = updated.id;
      onNotice(`NATS 资源“${updated.name}”已更新`);
    }
    resourceAddMenuOpen = false;
    editingNATSResourceId = '';
    resourceAddStep = 1;
  }
  async function saveMinIOWorkflow() {
    if (!minIOConfigurationComplete()) {
      minIOConfigurationAttempted = true;
      throw new Error('请检查 MinIO 配置。');
    }
    const existing = resources.find((r) => r.id === editingMinIOResourceId);
    let credentialDraft: Record<string, unknown> | null | undefined = undefined;
    if (minIOAccessKey.trim() || minIOSecretKey || minIOSessionToken) {
      const secret = JSON.stringify({
        access_key: minIOAccessKey.trim(),
        secret_key: minIOSecretKey,
        session_token: minIOSessionToken
      });
      credentialDraft = stageCredential('MinIO S3 凭据', secret);
    }
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: minIOAccessMode === 'agent' ? 'Agent' : 'Direct',
      agent_ref: minIOAccessMode === 'agent' ? minIOMCPResourceId : null,
      labels: parseLabels(resourceLabels),
      credential: credentialDraft,
      config:
        minIOAccessMode === 'agent' && !minIOEndpoint.trim()
          ? {}
          : {
              endpoint: minIOEndpoint.trim(),
              region: minIORegion.trim(),
              secure: minIOSecure,
              timeout_seconds: Number(minIOTimeoutSeconds)
            }
    };
    if (!existing) {
      const created = await createResourceRecord({
        scope_id: resourceCreateScopeId,
        kind: 'MinIO',
        subtype: body.subtype as string,
        agent_ref: body.agent_ref as string | null,
        credential: credentialDraft,
        name: body.name as string,
        labels: body.labels as Record<string, string>,
        config: body.config as Record<string, unknown>
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      onNotice(`MinIO 资源“${created.name}”已创建`);
    } else {
      const updated = await updateWorkflowResourceRecord(existing.id, body);
      resources = resources.map((r) => (r.id === updated.id ? updated : r));
      selectedResourceId = updated.id;
      onNotice(`MinIO 资源“${updated.name}”已更新`);
    }
    resourceAddMenuOpen = false;
    editingMinIOResourceId = '';
    resourceAddStep = 1;
  }
  async function saveRedisWorkflow() {
    if (!redisConfigurationComplete()) {
      redisConfigurationAttempted = true;
      throw new Error(`请检查 ${redisCompatibleResourceLabel()} 配置。`);
    }
    const existing = resources.find((r) => r.id === editingRedisResourceId);
    let credentialDraft: Record<string, unknown> | null | undefined = undefined;
    if (redisPassword.trim()) {
      const secret = JSON.stringify({
        username: redisUsername.trim(),
        password: redisPassword
      });
      credentialDraft = stageCredential(
        `${redisCompatibleResourceLabel()} 数据库凭据`,
        secret
      );
    }
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: redisAccessMode === 'agent' ? 'Agent' : 'Direct',
      agent_ref: redisAccessMode === 'agent' ? redisMCPResourceId : null,
      labels: parseLabels(resourceLabels),
      credential: credentialDraft,
      config:
        redisAccessMode === 'agent' && !redisHost.trim()
          ? {}
          : {
              host: redisHost.trim(),
              port: Number(redisPort),
              database: Number(redisDatabase),
              timeout_seconds: Number(redisTimeoutSeconds)
            }
    };
    if (!existing) {
      const c = await createResourceRecord({
        scope_id: selectedScopeId,
        kind: resourceKind,
        subtype: body.subtype as string,
        agent_ref: body.agent_ref as string | null,
        credential: credentialDraft,
        name: body.name as string,
        labels: body.labels as Record<string, string>,
        config: body.config as Record<string, unknown>
      });
      resources = [c, ...resources];
      selectedResourceId = c.id;
      onNotice(`${redisCompatibleResourceLabel()} 资源“${c.name}”已创建`);
    } else {
      const u = await updateWorkflowResourceRecord(existing.id, body);
      resources = resources.map((r) => (r.id === u.id ? u : r));
      selectedResourceId = u.id;
      onNotice(`${redisCompatibleResourceLabel()} 资源“${u.name}”已更新`);
    }
    resourceAddMenuOpen = false;
    editingRedisResourceId = '';
    resourceAddStep = 1;
  }
  async function saveNacosWorkflow() {
    if (!nacosConfigurationComplete()) {
      nacosConfigurationAttempted = true;
      throw new Error('请检查 Nacos 配置。');
    }
    const existing = resources.find((r) => r.id === editingNacosResourceId);
    let credentialDraft: Record<string, unknown> | null | undefined = undefined;
    if (nacosUsername.trim() || nacosPassword || nacosAccessToken) {
      const secret = JSON.stringify({
        username: nacosUsername.trim(),
        password: nacosPassword,
        access_token: nacosAccessToken
      });
      credentialDraft = stageCredential('Nacos API 凭据', secret);
    }
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: nacosAccessMode === 'agent' ? 'Agent' : 'Direct',
      agent_ref: nacosAccessMode === 'agent' ? nacosMCPResourceId : null,
      labels: parseLabels(resourceLabels),
      credential: credentialDraft,
      config:
        nacosAccessMode === 'agent' && !nacosHost.trim()
          ? {}
          : {
              host: nacosHost.trim(),
              port: Number(nacosPort),
              scheme: nacosScheme,
              context_path: nacosContextPath,
              timeout_seconds: Number(nacosTimeoutSeconds)
            }
    };
    if (!existing) {
      const c = await createResourceRecord({
        scope_id: selectedScopeId,
        kind: 'Nacos',
        subtype: body.subtype as string,
        agent_ref: body.agent_ref as string | null,
        credential: credentialDraft,
        name: body.name as string,
        labels: body.labels as Record<string, string>,
        config: body.config as Record<string, unknown>
      });
      resources = [c, ...resources];
      selectedResourceId = c.id;
      onNotice(`Nacos 资源“${c.name}”已创建`);
    } else {
      const u = await updateWorkflowResourceRecord(existing.id, body);
      resources = resources.map((r) => (r.id === u.id ? u : r));
      selectedResourceId = u.id;
      onNotice(`Nacos 资源“${u.name}”已更新`);
    }
    resourceAddMenuOpen = false;
    editingNacosResourceId = '';
    resourceAddStep = 1;
  }
  function validateRepositoryWorkflow(
    saveSelection = false,
    showValidation = true
  ) {
    if (showValidation) repositoryConfigurationAttempted = true;
    if (saveSelection && !repositoryConfigurationComplete())
      throw new Error('请先完成仓库预览。');
    if (resourceAddSubtype === 'Git' && !repositoryConfigurationComplete())
      throw new Error('请检查 Git 配置。');
    if (
      resourceAddSubtype === 'Git' &&
      /^https?:\/\//i.test(repositoryURL.trim())
    ) {
      let parsed: URL;
      try {
        parsed = new URL(repositoryURL.trim());
      } catch {
        throw new Error('Git 仓库 URL 格式无效。');
      }
      if (parsed.username || parsed.password)
        throw new Error('Git 凭据不得写入 URL，请使用凭据字段。');
    }
  }

  function repositoryWorkflowInput(
    saveSelection = false,
    includeBundleConfig = true
  ) {
    const existingID =
      repositoryBundleUploadedResourceId || editingRepositoryResourceId;
    const existing = existingID
      ? resources.find((resource) => resource.id === existingID)
      : undefined;
    const config =
      resourceAddSubtype === 'Git'
        ? {
            url: repositoryURL.trim(),
            default_branch: repositoryDefaultBranch.trim() || 'main',
            ...(repositorySelectedBranch && repositorySelectedCommit
              ? {
                  endpoint:
                    repositoryURL.trim() +
                    ' [' +
                    repositorySelectedBranch +
                    '·' +
                    repositorySelectedCommit +
                    ']'
                }
              : {})
          }
        : {
            ...(existing?.config ?? {}),
            ...(saveSelection &&
            repositorySelectedBranch &&
            repositorySelectedCommit
              ? {
                  default_branch: repositorySelectedBranch,
                  endpoint:
                    existingID +
                    ' [' +
                    repositorySelectedBranch +
                    '·' +
                    repositorySelectedCommit +
                    ']'
                }
              : {})
          };
    const credential =
      repositoryUsername.trim() || repositoryPassword
        ? stageCredential(
            'Git HTTPS 凭据',
            JSON.stringify({
              username: repositoryUsername.trim(),
              password: repositoryPassword
            })
          )
        : undefined;
    const body: Record<string, unknown> = {
      name: resourceName.trim(),
      subtype: resourceAddSubtype,
      labels: parseLabels(resourceLabels),
      ...(saveSelection ||
      resourceAddSubtype === 'Git' ||
      !existing ||
      (repositoryBundleFile && includeBundleConfig)
        ? { config }
        : {}),
      ...(credential ? { credential } : {})
    };
    return { existing, config, credential, body };
  }

  async function persistRepositoryWorkflow(
    saveSelection = false,
    showValidation = true,
    announce = true,
    includeBundleConfig = true
  ) {
    validateRepositoryWorkflow(saveSelection, showValidation);
    const { existing, config, credential, body } = repositoryWorkflowInput(
      saveSelection,
      includeBundleConfig
    );
    if (!existing) {
      const created = await createResourceRecord({
        scope_id: resourceCreateScopeId,
        kind: 'Repository',
        subtype: resourceAddSubtype,
        name: resourceName.trim(),
        labels: body.labels as Record<string, string>,
        config,
        credential
      });
      resources = [created, ...resources];
      selectedResourceId = created.id;
      if (resourceAddSubtype === 'Bundle')
        editingRepositoryResourceId = created.id;
      if (announce) onNotice(`Repository“${created.name}”已创建`);
      return created;
    }
    const updated = await updateWorkflowResourceRecord(existing.id, body);
    resources = resources.map((resource) =>
      resource.id === updated.id ? updated : resource
    );
    selectedResourceId = updated.id;
    if (announce) onNotice(`Repository“${updated.name}”已更新`);
    return updated;
  }

  function bundleUploadResult(data: {
    commit_id?: string;
    default_branch?: string;
    storage_key?: string;
    storage_backend?: string;
  }) {
    const commitID = String(data.commit_id ?? '');
    if (!commitID) throw new Error('Bundle 上传成功，但未返回 commit ID。');
    const branch = String(data.default_branch ?? '');
    if (!branch) throw new Error('Bundle 上传成功，但未返回默认分支。');
    const storageKey = String(data.storage_key ?? '');
    const storageBackend = String(data.storage_backend ?? '');
    if (!storageKey || !storageBackend)
      throw new Error('Bundle 上传成功，但未返回存储元数据。');
    return { branch, commitID, storageKey, storageBackend };
  }

  function applyBundleUpload(resourceID: string, data: BundleUploadPayload) {
    const uploaded = bundleUploadResult(data);
    repositoryBundleUploaded = true;
    resources = resources.map((resource) =>
      resource.id === resourceID
        ? {
            ...resource,
            config: {
              ...resource.config,
              storage_key: uploaded.storageKey,
              storage_backend: uploaded.storageBackend,
              default_branch: uploaded.branch,
              endpoint: `${resourceID} [${uploaded.branch}·${uploaded.commitID}]`
            }
          }
        : resource
    );
    return { ...uploaded, preview: data.preview };
  }

  function updateBundleUploadProgress(progress: number) {
    repositoryBundleUploadProgress = progress;
    repositoryBundleUploadStatus = `上传 ${Math.round(progress)}%`;
  }

  function updateBundleUploadPhase(phase: string) {
    repositoryBundleUploadStatus =
      {
        validating: '正在校验 Bundle…',
        merging: '正在合并 Bundle…',
        previewing: '正在生成仓库预览…'
      }[phase] ?? '正在处理 Bundle…';
  }

  async function uploadRepositoryBundle(resourceID: string) {
    if (!repositoryBundleFile) throw new Error('请先选择 Bundle 文件。');
    const body = new FormData();
    body.append('bundle', repositoryBundleFile);
    const data = await uploadWithProgressEvents<BundleUploadPayload>(
      `api/v1/resources/${resourceID}/bundle`,
      body,
      updateBundleUploadProgress,
      updateBundleUploadPhase
    );
    return applyBundleUpload(resourceID, data);
  }

  async function createAndUploadRepositoryBundle(
    resource: Record<string, unknown>
  ) {
    if (!repositoryBundleFile) throw new Error('请先选择 Bundle 文件。');
    const body = new FormData();
    body.append('resource', JSON.stringify(resource));
    body.append('bundle', repositoryBundleFile);
    const data = await uploadWithProgressEvents<{
      resource?: Resource;
      upload?: BundleUploadPayload;
    }>(
      'api/v1/repository/bundles',
      body,
      updateBundleUploadProgress,
      updateBundleUploadPhase
    );
    if (!data.resource?.id || !data.upload)
      throw new Error('Bundle 上传成功，但未返回资源信息。');
    resources = [data.resource, ...resources];
    const uploaded = applyBundleUpload(data.resource.id, data.upload);
    selectedResourceId = data.resource.id;
    editingRepositoryResourceId = data.resource.id;
    repositoryBundleUploadedResourceId = data.resource.id;
    return { resource: data.resource, ...uploaded };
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
    if (!repositoryBundleFile || repositoryBundleUploading) return;
    repositoryBundleUploading = true;
    repositoryBundleUploadProgress = 0;
    repositoryBundleUploadStatus = '准备上传…';
    repositoryConfigurationAttempted = false;
    repositoryWorkflowError = '';
    let bundleUploaded = false;
    let bundleUploadCompleted = false;
    try {
      validateRepositoryWorkflow(false, false);
      const workflow = repositoryWorkflowInput(false);
      let resourceID: string;
      let name: string;
      let uploaded: {
        branch: string;
        commitID: string;
        preview?: RepositoryPreviewPayload;
      };
      if (!workflow.existing) {
        const created = await createAndUploadRepositoryBundle({
          scope_id: resourceCreateScopeId,
          kind: 'Repository',
          subtype: resourceAddSubtype,
          name: resourceName.trim(),
          labels: workflow.body.labels,
          config: workflow.config,
          ...(workflow.credential ? { credential: workflow.credential } : {})
        });
        bundleUploaded = true;
        resourceID = created.resource.id;
        name = created.resource.name;
        uploaded = created;
      } else {
        resourceID = workflow.existing.id;
        name = workflow.existing.name;
        uploaded = await uploadRepositoryBundle(resourceID);
        bundleUploaded = true;
        const saved = await persistRepositoryWorkflow(
          false,
          false,
          false,
          false
        );
        name = saved.name;
      }
      repositoryBundleUploadedResourceId = resourceID;
      if (uploaded.preview) {
        applyRepositoryPreview(uploaded.preview);
        repositoryDraftTest = {
          status: 'succeeded',
          message: 'Bundle 已校验、合并并生成仓库预览'
        };
      } else {
        repositoryBundleUploadStatus = '正在预览仓库内容…';
        await previewRepository(resourceID, uploaded.branch, uploaded.commitID);
      }
      repositoryBundleUploadStatus = '完成';
      bundleUploadCompleted = true;
      onNotice(`Repository“${name}”Bundle 上传并预览完成`);
    } catch (error) {
      repositoryWorkflowError = describeError(
        error,
        bundleUploaded ? 'Bundle 已上传，但资源信息保存失败' : 'Bundle 上传失败'
      );
    } finally {
      repositoryBundleUploading = false;
      repositoryBundleUploadProgress = null;
      if (!bundleUploadCompleted) repositoryBundleUploadStatus = '';
    }
  }

  async function selectRepositoryRevision(
    event: CustomEvent<{ branch: string; commitID: string }>
  ) {
    const { branch, commitID } = event.detail;
    if (!branch || !commitID || repositoryPreviewBusy) return;
    if (resourceAddSubtype === 'Git') {
      invalidateRepositoryPreview();
      repositorySelectedBranch = branch;
      repositorySelectedCommit = commitID;
      repositoryDefaultBranch = branch;
      return;
    }
    const resourceID =
      repositoryBundleUploadedResourceId || editingRepositoryResourceId;
    if (!resourceID) return;
    await previewRepository(resourceID, branch, commitID);
  }

  async function loadRepositoryDirectory(path: string) {
    if (
      !path ||
      repositoryPreviewBusy ||
      repositoryPreviewDirectories.includes(path)
    )
      return;
    if (resourceAddSubtype === 'Git') {
      await previewRepositoryDraft(
        repositorySelectedBranch,
        repositorySelectedCommit,
        path
      );
      return;
    }
    const resourceID =
      repositoryBundleUploadedResourceId || editingRepositoryResourceId;
    if (resourceID)
      await previewRepository(
        resourceID,
        repositorySelectedBranch,
        repositorySelectedCommit,
        path
      );
  }

  async function continueRepositoryWorkflow() {
    repositoryConfigurationAttempted = true;
    if (!repositoryConfigurationComplete()) return;
    repositoryConfigurationAttempted = false;
    repositoryWorkflowError = '';
    if (!repositoryPreviewVisible) {
      repositoryWorkflowError =
        resourceAddSubtype === 'Git'
          ? '请先点击“预览”并确认仓库内容。'
          : '请先上传 Bundle 并等待预览完成。';
      return;
    }
    if (repositoryBundleFile && !repositoryBundleUploaded) {
      repositoryWorkflowError = '请先点击上传按钮完成 Bundle 上传。';
      return;
    }
    resourceAddStep = 3;
  }

  async function saveRepositoryWorkflow() {
    await persistRepositoryWorkflow(true);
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
  const resourcePageSize = 20;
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
  $: resourceRequestSignature = `${resourceListScopeIDs.join(',')}|${resourceCategory}|${resourceSubtype}|${resourcePage}|${resourceFilterQuery}|${JSON.stringify(resourceFieldValues)}`;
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
          pageSize={resourcePageSize}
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
        (resourceAddStep === 2 && resourceWorkflowNeedsReview())
          ? '下一步'
          : resourceWorkflowEditing()
            ? '保存'
            : '创建'}
        busyLabel={resourceWorkflowEditing() ? '保存中…' : '创建中…'}
        confirmDisabled={resourceAddStep === 3 && !selectedScopeId}
        {busy}
        message={resourceKind === 'Repository' &&
        (repositoryWorkflowError || repositoryPreviewMessage)
          ? repositoryWorkflowError || repositoryPreviewMessage
          : activeMessage}
        messageTone={resourceKind === 'Repository' &&
        (repositoryWorkflowError || repositoryPreviewMessage)
          ? 'error'
          : activeMessageTone}
        onCancel={cancelResourceWorkflow}
        onBack={() => {
          resourceAddStep -= 1;
          autoSummaryTestKey = '';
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
          editingResource={Boolean(editingResourceId)}
          editingDocker={Boolean(editingDockerResourceId)}
          editingKubernetes={Boolean(editingKubernetesResourceId)}
          editingHost={Boolean(editingHostResourceId)}
          editingPostgreSQL={Boolean(editingPostgreSQLResourceId)}
          editingMySQL={Boolean(editingMySQLResourceId)}
          editingOracle={Boolean(editingOracleResourceId)}
          editingOceanBase={Boolean(editingOceanBaseResourceId)}
          editingRedis={Boolean(editingRedisResourceId)}
          editingNacos={Boolean(editingNacosResourceId)}
          editingKafka={Boolean(editingKafkaResourceId)}
          editingRocketMQ={Boolean(editingRocketMQResourceId)}
          editingElasticsearch={Boolean(editingElasticsearchResourceId)}
          editingRabbitMQ={Boolean(editingRabbitMQResourceId)}
          editingNATS={Boolean(editingNATSResourceId)}
          editingMinIO={Boolean(editingMinIOResourceId)}
          editingRepository={Boolean(editingRepositoryResourceId)}
          basicConfigurationComplete={resourceBasicConfigurationComplete()}
          mcpConfigurationComplete={mcpConfigurationValid()}
          dockerConfigurationComplete={dockerConfigurationComplete()}
          kubernetesConfigurationComplete={kubernetesConfigurationComplete()}
          hostConfigurationComplete={hostConfigurationComplete()}
          postgresqlConfigurationComplete={postgresqlConfigurationComplete()}
          mysqlConfigurationComplete={mysqlConfigurationComplete()}
          oracleConfigurationComplete={oracleConfigurationComplete()}
          oceanBaseConfigurationComplete={oceanBaseConfigurationComplete()}
          redisConfigurationComplete={redisConfigurationComplete()}
          nacosConfigurationComplete={nacosConfigurationComplete()}
          kafkaConfigurationComplete={kafkaConfigurationComplete()}
          rocketMQConfigurationComplete={rocketMQConfigurationComplete()}
          elasticsearchConfigurationComplete={elasticsearchConfigurationComplete()}
          rabbitMQConfigurationComplete={rabbitMQConfigurationComplete()}
          natsConfigurationComplete={natsConfigurationComplete()}
          minIOConfigurationComplete={minIOConfigurationComplete()}
          repositoryConfigurationComplete={repositoryConfigurationComplete()}
          {busy}
          scopeSelected={Boolean(selectedScopeId)}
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
            resourceAddStep = step;
            autoSummaryTestKey = '';
          }}
          onContinueBasic={continueResourceAdd}
          onContinueMcp={() => {
            mcpConfigurationAttempted = true;
            if (mcpConfigurationValid()) {
              mcpConfigurationAttempted = false;
              resourceAddStep = 3;
            }
          }}
          onContinueDocker={continueDockerAdd}
          onContinueKubernetes={continueKubernetesAdd}
          onContinueHost={continueHostAdd}
          onContinuePostgreSQL={() => {
            postgresqlConfigurationAttempted = true;
            if (postgresqlConfigurationComplete()) {
              postgresqlConfigurationAttempted = false;
              resourceAddStep = 3;
            }
          }}
          onContinueMySQL={continueMySQLAdd}
          onContinueOracle={continueOracleAdd}
          onContinueOceanBase={continueOceanBaseAdd}
          onContinueRedis={continueRedisAdd}
          onContinueNacos={continueNacosAdd}
          onContinueKafka={continueKafkaAdd}
          onContinueRocketMQ={continueRocketMQAdd}
          onContinueElasticsearch={continueElasticsearchAdd}
          onContinueRabbitMQ={continueRabbitMQAdd}
          onContinueNATS={continueNATSAdd}
          onContinueMinIO={continueMinIOAdd}
          onContinueRepository={() => void continueRepositoryWorkflow()}
          onSubmitMcp={() =>
            void (editingResourceId
              ? updateMCPFromWorkflow()
              : createResource())}
          onSubmitDocker={() =>
            void (editingDockerResourceId
              ? updateDockerFromWorkflow()
              : editingKubernetesResourceId
                ? updateKubernetesFromWorkflow()
                : resourceKind === 'Kubernetes'
                  ? createKubernetesFromWorkflow()
                  : createDockerFromWorkflow())}
          onSubmitHost={() =>
            void (editingHostResourceId
              ? updateHostFromWorkflow()
              : createHostFromWorkflow())}
          onSubmitPostgreSQL={() =>
            void runResourceAction(savePostgreSQLWorkflow)}
          onSubmitMySQL={() => void runResourceAction(saveMySQLWorkflow)}
          onSubmitOracle={() => void runResourceAction(saveOracleWorkflow)}
          onSubmitOceanBase={() =>
            void runResourceAction(saveOceanBaseWorkflow)}
          onSubmitRedis={() => void runResourceAction(saveRedisWorkflow)}
          onSubmitNacos={() => void runResourceAction(saveNacosWorkflow)}
          onSubmitKafka={() => void runResourceAction(saveKafkaWorkflow)}
          onSubmitRocketMQ={() => void runResourceAction(saveRocketMQWorkflow)}
          onSubmitElasticsearch={() =>
            void runResourceAction(saveElasticsearchWorkflow)}
          onSubmitRabbitMQ={() => void runResourceAction(saveRabbitMQWorkflow)}
          onSubmitNATS={() => void runResourceAction(saveNATSWorkflow)}
          onSubmitMinIO={() => void runResourceAction(saveMinIOWorkflow)}
          onSubmitRepository={() =>
            void runResourceAction(saveRepositoryWorkflow)}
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
                  kubernetesConnectionOverride = false;
                if (resourceKind === 'Host')
                  hostAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'PostgreSQL')
                  postgresqlAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'MySQL')
                  mysqlAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'Oracle')
                  oracleAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'OceanBase')
                  oceanBaseAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (isRedisCompatibleKind())
                  redisAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'Nacos')
                  nacosAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'Kafka')
                  kafkaAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'RocketMQ')
                  rocketMQAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'Elasticsearch')
                  elasticsearchAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'RabbitMQ')
                  rabbitMQAccessMode =
                    subtype.trim().toLowerCase() === 'agent'
                      ? 'agent'
                      : 'direct';
                if (resourceKind === 'MinIO')
                  minIOAccessMode =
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
              on:submit|preventDefault={createResource}
            >
              <McpConnectionFields
                bind:url={mcpURL}
                bind:token={mcpToken}
                bind:requestHeaders={mcpRequestHeaders}
                bind:toolAllowlist={mcpToolAllowlist}
                bind:timeoutSeconds={mcpTimeoutSeconds}
                bind:maxResponseBytes={mcpMaxResponseBytes}
                bind:tlsCA={mcpTLSCA}
                bind:tlsCert={mcpTLSCert}
                bind:tlsKey={mcpTLSKey}
                bind:skipTLSVerify={mcpTLSSkipVerify}
                configurationAttempted={mcpConfigurationAttempted}
                headersError={mcpHeadersError()}
              />
            </form>
          {:else if resourceKind === 'MCP' && resourceAddStep === 3}
            <McpReviewStep
              transport={mcpTransport}
              url={mcpURL}
              tokenConfigured={Boolean(mcpToken.trim())}
              headerCount={mcpHeaderCount()}
              toolAllowlist={mcpToolAllowlist}
              timeoutSeconds={mcpTimeoutSeconds}
              maxResponseBytes={mcpMaxResponseBytes}
              testStatus={mcpDraftTest?.result?.status ?? ''}
              testError={mcpDraftTest?.error ?? ''}
              toolCount={mcpDraftTest?.result?.tools.length ?? 0}
              latency={mcpDraftTest?.result?.latency_ms}
            />
          {:else if resourceKind === 'Docker' && resourceAddStep === 2}
            <DockerConnectionStep
              bind:accessMode={dockerAccessMode}
              bind:daemonType={dockerDaemonType}
              bind:namespace={dockerNamespace}
              bind:host={dockerHost}
              bind:timeoutSeconds={dockerTimeoutSeconds}
              bind:caBase64={dockerCABase64}
              bind:certBase64={dockerCertBase64}
              bind:keyBase64={dockerKeyBase64}
              bind:skipTLSVerify={dockerSkipTLSVerify}
              bind:connectionOverride={dockerAgentConnectionOverride}
              bind:mcpServerResourceId={dockerMCPResourceId}
              mcpServers={dockerMCPs}
              allowAddMCP={!editingDockerResourceId}
              configurationAttempted={dockerConfigurationAttempted}
              credentialLoading={dockerCredentialLoading}
              credentialConfigured={Boolean(
                resources.find((item) => item.id === editingDockerResourceId)
                  ?.credential_configured
              )}
              onConfigurationChange={resetDockerDraftTest}
              onAddMCP={openMCPWorkflowFromConnection}
            />
          {:else if resourceKind === 'Docker' && resourceAddStep === 3}
            <DockerReviewStep
              accessMode={dockerAccessMode}
              connectionOverride={dockerAgentConnectionOverride}
              host={dockerHost}
              skipTLSVerify={dockerSkipTLSVerify}
              mcpServerName={dockerMCPName()}
              credentialConfigured={Boolean(
                dockerCABase64.trim() ||
                dockerCertBase64.trim() ||
                dockerKeyBase64.trim()
              )}
              scopeSummary={activeScopeSummary()}
              labelsConfigured={Boolean(resourceLabels.trim())}
              testBusy={dockerDraftTestBusy}
              testStatus={dockerDraftTest?.status ?? ''}
              testMessage={dockerDraftTest?.message ?? ''}
              testError={dockerDraftTest?.error ?? ''}
              testLatency={dockerDraftTest?.latency}
              testToolCount={dockerDraftTest?.toolCount ?? 0}
              onSubmit={() =>
                void (editingDockerResourceId
                  ? updateDockerFromWorkflow()
                  : createDockerFromWorkflow())}
            />
          {:else if resourceKind === 'Kubernetes' && resourceAddStep === 2}
            <KubernetesConnectionStep
              isAgent={kubernetesIsAgent()}
              bind:connectionOverride={kubernetesConnectionOverride}
              bind:connectionMode={kubernetesConnectionMode}
              bind:server={kubernetesServer}
              bind:caBase64={kubernetesCABase64}
              bind:token={kubernetesToken}
              bind:certBase64={kubernetesCertBase64}
              bind:keyBase64={kubernetesKeyBase64}
              bind:kubeconfig={kubernetesKubeconfig}
              bind:skipTLSVerify={kubernetesSkipTLSVerify}
              bind:mcpServerResourceId={kubernetesMCPResourceId}
              mcpServers={kubernetesMCPs}
              allowAddMCP={!editingKubernetesResourceId}
              configurationAttempted={kubernetesConfigurationAttempted}
              credentialLoading={kubernetesCredentialLoading}
              credentialConfigured={Boolean(
                resources.find(
                  (item) => item.id === editingKubernetesResourceId
                )?.credential_configured
              )}
              onConfigurationChange={() => (kubernetesDraftTest = null)}
              onAddMCP={openMCPWorkflowFromConnection}
            />
          {:else if resourceKind === 'Kubernetes' && resourceAddStep === 3}
            <KubernetesReviewStep
              {resourceName}
              isAgent={kubernetesIsAgent()}
              connectionOverride={kubernetesConnectionOverride}
              connectionMode={kubernetesConnectionMode}
              server={kubernetesServer}
              mcpServerName={resources.find(
                (r) => r.id === kubernetesMCPResourceId
              )?.name ?? ''}
              credentialConfigured={Boolean(
                kubernetesKubeconfig.trim() ||
                kubernetesToken.trim() ||
                kubernetesCABase64.trim() ||
                kubernetesCertBase64.trim() ||
                kubernetesKeyBase64.trim()
              )}
              scopeSummary={activeScopeSummary()}
              labelsConfigured={Boolean(resourceLabels.trim())}
              testBusy={kubernetesDraftTestBusy}
              testStatus={kubernetesDraftTest?.status ?? ''}
              testMessage={kubernetesDraftTest?.message ?? ''}
              testError={kubernetesDraftTest?.error ?? ''}
              testLatency={kubernetesDraftTest?.latency}
              onSubmit={() =>
                void (editingKubernetesResourceId
                  ? updateKubernetesFromWorkflow()
                  : createKubernetesFromWorkflow())}
            />
          {:else if resourceKind === 'Host' && resourceAddStep === 2}
            <HostConnectionStep
              accessMode={hostAccessMode}
              bind:host={hostHost}
              bind:port={hostPort}
              bind:username={hostUsername}
              bind:authMethod={hostAuthMethod}
              bind:password={hostPassword}
              bind:privateKey={hostPrivateKey}
              bind:passphrase={hostPassphrase}
              bind:knownHosts={hostKnownHosts}
              bind:timeoutSeconds={hostTimeoutSeconds}
              bind:mcpServerResourceId={hostMCPResourceId}
              bind:connectionOverride={hostConnectionOverride}
              mcpServers={dockerMCPs}
              allowAddMCP={!editingHostResourceId}
              configurationAttempted={hostConfigurationAttempted}
              credentialLoading={hostCredentialLoading}
              credentialConfigured={Boolean(
                resources.find((item) => item.id === editingHostResourceId)
                  ?.credential_configured
              )}
              onConfigurationChange={resetHostDraftTest}
              onAddMCP={openMCPWorkflowFromConnection}
            />
          {:else if resourceKind === 'Host' && resourceAddStep === 3}
            <HostReviewStep
              {resourceName}
              accessMode={hostAccessMode}
              connectionOverride={hostConnectionOverride}
              host={hostHost}
              authMethod={hostAuthMethod}
              credentialConfigured={Boolean(
                hostPassword.trim() ||
                hostPrivateKey.trim() ||
                hostKnownHosts.trim()
              )}
              mcpServerName={hostMCPName()}
              scopeSummary={activeScopeSummary()}
              labelsConfigured={Boolean(resourceLabels.trim())}
              testBusy={hostDraftTestBusy}
              testStatus={hostDraftTest?.status ?? ''}
              testMessage={hostDraftTest?.message ?? ''}
              testError={hostDraftTest?.error ?? ''}
              testLatency={hostDraftTest?.latency}
              onSubmit={() =>
                void (editingHostResourceId
                  ? updateHostFromWorkflow()
                  : createHostFromWorkflow())}
            />
          {:else if resourceKind === 'PostgreSQL' && resourceAddStep === 2}
            <PostgreSQLConnectionStep
              accessMode={postgresqlAccessMode}
              bind:host={postgresqlHost}
              bind:port={postgresqlPort}
              bind:database={postgresqlDatabase}
              bind:username={postgresqlUsername}
              bind:password={postgresqlPassword}
              bind:timeoutSeconds={postgresqlTimeoutSeconds}
              bind:mcpServerResourceId={postgresqlMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={postgresqlConfigurationAttempted}
              editing={Boolean(editingPostgreSQLResourceId)}
              credentialConfigured={hasSavedResourceCredential(
                editingPostgreSQLResourceId
              )}
              onConfigurationChange={resetPostgreSQLDraftTest}
            />
          {:else if resourceKind === 'PostgreSQL' && resourceAddStep === 3}
            <PostgreSQLReviewStep
              {resourceName}
              accessMode={postgresqlAccessMode}
              host={postgresqlHost}
              database={postgresqlDatabase}
              mcpServerName={resources.find(
                (r) => r.id === postgresqlMCPResourceId
              )?.name ?? ''}
              credentialConfigured={Boolean(
                postgresqlUsername.trim() && postgresqlPassword
              ) || hasSavedResourceCredential(editingPostgreSQLResourceId)}
              testBusy={Boolean(postgresqlDraftTest?.busy)}
              testStatus={postgresqlDraftTest?.status ?? ''}
              testMessage={postgresqlDraftTest?.message ?? ''}
              testError={postgresqlDraftTest?.error ?? ''}
              testLatency={postgresqlDraftTest?.latency ?? 0}
              onSubmit={() => void runResourceAction(savePostgreSQLWorkflow)}
            />
          {:else if resourceKind === 'MySQL' && resourceAddStep === 2}
            <MySQLConnectionStep
              accessMode={mysqlAccessMode}
              bind:host={mysqlHost}
              bind:port={mysqlPort}
              bind:database={mysqlDatabase}
              bind:username={mysqlUsername}
              bind:password={mysqlPassword}
              bind:timeoutSeconds={mysqlTimeoutSeconds}
              bind:mcpServerResourceId={mysqlMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={mysqlConfigurationAttempted}
              editing={Boolean(editingMySQLResourceId)}
              credentialConfigured={hasSavedResourceCredential(
                editingMySQLResourceId
              )}
              onConfigurationChange={resetMySQLDraftTest}
            />
          {:else if resourceKind === 'MySQL' && resourceAddStep === 3}
            <MySQLReviewStep
              {resourceName}
              accessMode={mysqlAccessMode}
              host={mysqlHost}
              database={mysqlDatabase}
              mcpServerName={resources.find((r) => r.id === mysqlMCPResourceId)
                ?.name ?? ''}
              credentialConfigured={Boolean(
                mysqlUsername.trim() && mysqlPassword
              ) || hasSavedResourceCredential(editingMySQLResourceId)}
              testBusy={Boolean(mysqlDraftTest?.busy)}
              testStatus={mysqlDraftTest?.status ?? ''}
              testMessage={mysqlDraftTest?.message ?? ''}
              testError={mysqlDraftTest?.error ?? ''}
              testLatency={Number(mysqlDraftTest?.latency ?? 0)}
              onSubmit={() => void runResourceAction(saveMySQLWorkflow)}
            />
          {:else if resourceKind === 'Oracle' && resourceAddStep === 2}
            <OracleConnectionStep
              accessMode={oracleAccessMode}
              bind:host={oracleHost}
              bind:port={oraclePort}
              bind:serviceName={oracleServiceName}
              bind:sid={oracleSID}
              bind:username={oracleUsername}
              bind:password={oraclePassword}
              bind:timeoutSeconds={oracleTimeoutSeconds}
              bind:tls={oracleTLS}
              bind:mcpServerResourceId={oracleMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={oracleConfigurationAttempted}
              editing={Boolean(editingOracleResourceId)}
              credentialConfigured={hasSavedResourceCredential(
                editingOracleResourceId
              )}
              onConfigurationChange={resetOracleDraftTest}
            />
          {:else if resourceKind === 'Oracle' && resourceAddStep === 3}
            <OracleReviewStep
              {resourceName}
              accessMode={oracleAccessMode}
              host={oracleHost}
              serviceName={oracleServiceName}
              sid={oracleSID}
              mcpServerName={resources.find((r) => r.id === oracleMCPResourceId)
                ?.name ?? ''}
              credentialConfigured={Boolean(
                oracleUsername.trim() && oraclePassword
              ) || hasSavedResourceCredential(editingOracleResourceId)}
              testBusy={Boolean(oracleDraftTest?.busy)}
              testStatus={oracleDraftTest?.status ?? ''}
              testMessage={oracleDraftTest?.message ?? ''}
              testError={oracleDraftTest?.error ?? ''}
              testLatency={Number(oracleDraftTest?.latency ?? 0)}
              onSubmit={() => void runResourceAction(saveOracleWorkflow)}
            />
          {:else if resourceKind === 'OceanBase' && resourceAddStep === 2}
            <OceanBaseConnectionStep
              accessMode={oceanBaseAccessMode}
              bind:mode={oceanBaseMode}
              bind:host={oceanBaseHost}
              bind:port={oceanBasePort}
              bind:database={oceanBaseDatabase}
              bind:serviceName={oceanBaseServiceName}
              bind:username={oceanBaseUsername}
              bind:password={oceanBasePassword}
              bind:timeoutSeconds={oceanBaseTimeoutSeconds}
              bind:mcpServerResourceId={oceanBaseMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={oceanBaseConfigurationAttempted}
              editing={Boolean(editingOceanBaseResourceId)}
              credentialConfigured={hasSavedResourceCredential(
                editingOceanBaseResourceId
              )}
              onConfigurationChange={resetOceanBaseDraftTest}
            />
          {:else if resourceKind === 'OceanBase' && resourceAddStep === 3}
            <OceanBaseReviewStep
              {resourceName}
              accessMode={oceanBaseAccessMode}
              mode={oceanBaseMode}
              host={oceanBaseHost}
              database={oceanBaseDatabase}
              serviceName={oceanBaseServiceName}
              mcpServerName={resources.find(
                (r) => r.id === oceanBaseMCPResourceId
              )?.name ?? ''}
              credentialConfigured={Boolean(
                oceanBaseUsername.trim() && oceanBasePassword
              ) || hasSavedResourceCredential(editingOceanBaseResourceId)}
              testBusy={Boolean(oceanBaseDraftTest?.busy)}
              testStatus={oceanBaseDraftTest?.status ?? ''}
              testMessage={oceanBaseDraftTest?.message ?? ''}
              testError={oceanBaseDraftTest?.error ?? ''}
              testLatency={Number(oceanBaseDraftTest?.latency ?? 0)}
              onSubmit={() => void runResourceAction(saveOceanBaseWorkflow)}
            />
          {:else if isRedisCompatibleKind() && resourceAddStep === 2}
            <RedisConnectionStep
              accessMode={redisAccessMode}
              bind:host={redisHost}
              bind:port={redisPort}
              bind:database={redisDatabase}
              bind:username={redisUsername}
              bind:password={redisPassword}
              bind:timeoutSeconds={redisTimeoutSeconds}
              bind:mcpServerResourceId={redisMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={redisConfigurationAttempted}
              resourceLabel={redisCompatibleResourceLabel()}
              onConfigurationChange={resetRedisDraftTest}
            />
          {:else if isRedisCompatibleKind() && resourceAddStep === 3}
            <RedisReviewStep
              {resourceName}
              accessMode={redisAccessMode}
              host={redisHost}
              database={redisDatabase}
              mcpServerName={resources.find((r) => r.id === redisMCPResourceId)
                ?.name ?? ''}
              credentialConfigured={Boolean(
                redisUsername.trim() && redisPassword.trim()
              )}
              resourceLabel={redisCompatibleResourceLabel()}
              testBusy={Boolean(redisDraftTest?.busy)}
              testStatus={redisDraftTest?.status ?? ''}
              testMessage={redisDraftTest?.message ?? ''}
              testError={redisDraftTest?.error ?? ''}
              testLatency={redisDraftTest?.latency ?? 0}
              onSubmit={() => void runResourceAction(saveRedisWorkflow)}
            />
          {:else if resourceKind === 'Nacos' && resourceAddStep === 2}
            <NacosConnectionStep
              accessMode={nacosAccessMode}
              bind:host={nacosHost}
              bind:port={nacosPort}
              bind:scheme={nacosScheme}
              bind:contextPath={nacosContextPath}
              bind:username={nacosUsername}
              bind:password={nacosPassword}
              bind:accessToken={nacosAccessToken}
              bind:timeoutSeconds={nacosTimeoutSeconds}
              bind:mcpServerResourceId={nacosMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={nacosConfigurationAttempted}
              onConfigurationChange={resetNacosDraftTest}
            />
          {:else if resourceKind === 'Nacos' && resourceAddStep === 3}
            <NacosReviewStep
              {resourceName}
              accessMode={nacosAccessMode}
              host={nacosHost}
              port={nacosPort}
              mcpServerName={resources.find((r) => r.id === nacosMCPResourceId)
                ?.name ?? ''}
              credentialConfigured={Boolean(
                nacosUsername.trim() || nacosPassword || nacosAccessToken
              )}
              testBusy={Boolean(nacosDraftTest?.busy)}
              testStatus={nacosDraftTest?.status ?? ''}
              testMessage={nacosDraftTest?.message ?? ''}
              testError={nacosDraftTest?.error ?? ''}
              testLatency={nacosDraftTest?.latency ?? 0}
              onSubmit={() => void runResourceAction(saveNacosWorkflow)}
            />
          {:else if resourceKind === 'Kafka' && resourceAddStep === 2}
            <KafkaConnectionStep
              accessMode={kafkaAccessMode}
              bind:brokers={kafkaBrokers}
              bind:tls={kafkaTLS}
              bind:tlsServerName={kafkaTLSServerName}
              bind:username={kafkaUsername}
              bind:password={kafkaPassword}
              bind:timeoutSeconds={kafkaTimeoutSeconds}
              bind:mcpServerResourceId={kafkaMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={kafkaConfigurationAttempted}
              onConfigurationChange={resetKafkaDraftTest}
            />
          {:else if resourceKind === 'Kafka' && resourceAddStep === 3}
            <KafkaReviewStep
              {resourceName}
              accessMode={kafkaAccessMode}
              brokers={kafkaBrokers}
              mcpServerName={resources.find((r) => r.id === kafkaMCPResourceId)
                ?.name ?? ''}
              testBusy={Boolean(kafkaDraftTest?.busy)}
              testStatus={kafkaDraftTest?.status ?? ''}
              testMessage={kafkaDraftTest?.message ?? ''}
              testError={kafkaDraftTest?.error ?? ''}
              testLatency={Number(kafkaDraftTest?.latency ?? 0)}
            />
          {:else if resourceKind === 'RocketMQ' && resourceAddStep === 2}
            <RocketMQConnectionStep
              accessMode={rocketMQAccessMode}
              bind:nameServers={rocketMQNameServers}
              bind:brokerAddress={rocketMQBrokerAddress}
              bind:namespace={rocketMQNamespace}
              bind:accessKey={rocketMQAccessKey}
              bind:secretKey={rocketMQSecretKey}
              bind:timeoutSeconds={rocketMQTimeoutSeconds}
              bind:mcpServerResourceId={rocketMQMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={rocketMQConfigurationAttempted}
              onConfigurationChange={resetRocketMQDraftTest}
            />
          {:else if resourceKind === 'RocketMQ' && resourceAddStep === 3}
            <RocketMQReviewStep
              {resourceName}
              accessMode={rocketMQAccessMode}
              nameServers={parseRocketMQNameServers(rocketMQNameServers).join(
                ', '
              )}
              mcpServerName={resources.find(
                (r) => r.id === rocketMQMCPResourceId
              )?.name ?? ''}
              testBusy={Boolean(rocketMQDraftTest?.busy)}
              testStatus={rocketMQDraftTest?.status ?? ''}
              testMessage={rocketMQDraftTest?.message ?? ''}
              testError={rocketMQDraftTest?.error ?? ''}
              testLatency={Number(rocketMQDraftTest?.latency ?? 0)}
            />
          {:else if resourceKind === 'Elasticsearch' && resourceAddStep === 2}
            <ElasticsearchConnectionStep
              accessMode={elasticsearchAccessMode}
              bind:url={elasticsearchURL}
              bind:username={elasticsearchUsername}
              bind:password={elasticsearchPassword}
              bind:tlsInsecure={elasticsearchTLSInsecure}
              bind:timeoutSeconds={elasticsearchTimeoutSeconds}
              bind:mcpServerResourceId={elasticsearchMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={elasticsearchConfigurationAttempted}
              onConfigurationChange={resetElasticsearchDraftTest}
            />
          {:else if resourceKind === 'Elasticsearch' && resourceAddStep === 3}
            <ElasticsearchReviewStep
              {resourceName}
              accessMode={elasticsearchAccessMode}
              url={elasticsearchURL}
              mcpServerName={resources.find(
                (r) => r.id === elasticsearchMCPResourceId
              )?.name ?? ''}
              testBusy={Boolean(elasticsearchDraftTest?.busy)}
              testStatus={elasticsearchDraftTest?.status ?? ''}
              testMessage={elasticsearchDraftTest?.message ?? ''}
              testError={elasticsearchDraftTest?.error ?? ''}
              testLatency={Number(elasticsearchDraftTest?.latency ?? 0)}
            />
          {:else if resourceKind === 'RabbitMQ' && resourceAddStep === 2}
            <RabbitMQConnectionStep
              accessMode={rabbitMQAccessMode}
              bind:url={rabbitMQURL}
              bind:username={rabbitMQUsername}
              bind:password={rabbitMQPassword}
              bind:timeoutSeconds={rabbitMQTimeoutSeconds}
              bind:tlsInsecure={rabbitMQTLSInsecure}
              bind:mcpServerResourceId={rabbitMQMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={rabbitMQConfigurationAttempted}
              onConfigurationChange={resetRabbitMQDraftTest}
            />
          {:else if resourceKind === 'RabbitMQ' && resourceAddStep === 3}
            <RabbitMQReviewStep
              {resourceName}
              accessMode={rabbitMQAccessMode}
              url={rabbitMQURL}
              mcpServerName={resources.find(
                (r) => r.id === rabbitMQMCPResourceId
              )?.name ?? ''}
              testBusy={Boolean(rabbitMQDraftTest?.busy)}
              testStatus={rabbitMQDraftTest?.status ?? ''}
              testMessage={rabbitMQDraftTest?.message ?? ''}
              testError={rabbitMQDraftTest?.error ?? ''}
              testLatency={Number(rabbitMQDraftTest?.latency ?? 0)}
            />
          {:else if resourceKind === 'NATS' && resourceAddStep === 2}
            <NATSConnectionStep
              accessMode={natsAccessMode}
              bind:url={natsURL}
              bind:monitoringURL={natsMonitoringURL}
              bind:username={natsUsername}
              bind:password={natsPassword}
              bind:token={natsToken}
              bind:tlsInsecure={natsTLSInsecure}
              bind:timeoutSeconds={natsTimeoutSeconds}
              bind:mcpServerResourceId={natsMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={natsConfigurationAttempted}
              onConfigurationChange={resetNATSDraftTest}
            />
          {:else if resourceKind === 'NATS' && resourceAddStep === 3}
            <NATSReviewStep
              {resourceName}
              accessMode={natsAccessMode}
              url={natsURL}
              mcpServerName={resources.find(
                (resource) => resource.id === natsMCPResourceId
              )?.name ?? ''}
              testBusy={Boolean(natsDraftTest?.busy)}
              testStatus={natsDraftTest?.status ?? ''}
              testMessage={natsDraftTest?.message ?? ''}
              testError={natsDraftTest?.error ?? ''}
              testLatency={Number(natsDraftTest?.latency ?? 0)}
            />
          {:else if resourceKind === 'MinIO' && resourceAddStep === 2}
            <MinIOConnectionStep
              accessMode={minIOAccessMode}
              bind:endpoint={minIOEndpoint}
              bind:accessKey={minIOAccessKey}
              bind:secretKey={minIOSecretKey}
              bind:sessionToken={minIOSessionToken}
              bind:region={minIORegion}
              bind:secure={minIOSecure}
              bind:timeoutSeconds={minIOTimeoutSeconds}
              bind:mcpServerResourceId={minIOMCPResourceId}
              mcpServers={dockerMCPs}
              configurationAttempted={minIOConfigurationAttempted}
              onConfigurationChange={resetMinIODraftTest}
            />
          {:else if resourceKind === 'MinIO' && resourceAddStep === 3}
            <MinIOReviewStep
              {resourceName}
              accessMode={minIOAccessMode}
              endpoint={minIOEndpoint}
              mcpServerName={resources.find((r) => r.id === minIOMCPResourceId)
                ?.name ?? ''}
              testBusy={Boolean(minIODraftTest?.busy)}
              testStatus={minIODraftTest?.status ?? ''}
              testMessage={minIODraftTest?.message ?? ''}
              testError={minIODraftTest?.error ?? ''}
              testLatency={Number(minIODraftTest?.latency ?? 0)}
              onSubmit={() => void runResourceAction(saveMinIOWorkflow)}
            />
          {:else if resourceKind === 'Repository' && resourceAddStep === 2}
            <RepositoryConnectionStep
              subtype={resourceAddSubtype}
              bind:url={repositoryURL}
              bind:username={repositoryUsername}
              bind:password={repositoryPassword}
              credentialConfigured={Boolean(
                repositoryExistingResource?.credential_configured
              )}
              editing={Boolean(editingRepositoryResourceId)}
              bundleConfigured={repositoryBundleConfigured ||
                repositoryBundleUploaded}
              bind:defaultBranch={repositoryDefaultBranch}
              branches={repositoryPreviewBranches}
              selectedBranch={repositorySelectedBranch}
              selectedCommit={repositorySelectedCommit}
              loadingRevisions={repositoryRevisionLoading}
              previewBusy={repositoryPreviewBusy}
              configurationAttempted={repositoryConfigurationAttempted}
              on:revisionsneeded={queueRepositoryRevisions}
              on:revisionchange={(event) => {
                invalidateRepositoryPreview();
                repositorySelectedBranch = event.detail.branch;
                repositorySelectedCommit = event.detail.commitID;
                repositoryDefaultBranch = event.detail.branch;
              }}
              on:preview={() => void previewRepositoryDraft()}
              on:input={() => {
                invalidateRepositoryPreview();
                repositorySelectedBranch = '';
                repositorySelectedCommit = '';
                queueRepositoryRevisions();
              }}
            />
            {#if resourceAddSubtype === 'Bundle'}
              <section
                class="repository-upload-section"
                class:invalid={repositoryConfigurationAttempted &&
                  !repositoryBundleConfigured &&
                  !repositoryBundleUploaded}
                data-error={repositoryConfigurationAttempted &&
                !repositoryBundleConfigured &&
                !repositoryBundleUploaded
                  ? '请上传 Bundle 文件。'
                  : undefined}
              >
                <header>
                  <strong
                    >上传 Bundle<i class="required-mark" aria-hidden="true">*</i
                    ></strong
                  >
                  <span class="repository-upload-note"
                    >{repositoryBundleUploading ||
                    repositoryBundleUploadStatus === '完成'
                      ? repositoryBundleUploadStatus
                      : repositoryPreviewBusy
                        ? '正在预览仓库内容。'
                        : repositoryBundleConfigured && !repositoryBundleFile
                          ? '已有 Bundle，可上传新文件替换。'
                          : repositoryBundleUploaded
                            ? 'Bundle 已上传。'
                            : '选择或拖入 Bundle 文件。'}
                    <RepositoryBundleGuide /></span
                  >
                </header>
                <FileUpload
                  bind:file={repositoryBundleFile}
                  accept=".bundle,application/octet-stream"
                  ariaLabel="选择 Git Bundle 文件"
                  placeholder={repositoryBundleFile?.name ??
                    '选择或拖入 Bundle 文件'}
                  showUploadButton
                  uploading={repositoryBundleUploading}
                  uploadProgress={repositoryBundleUploadProgress}
                  uploadStatus={repositoryBundleUploadStatus}
                  disabled={repositoryPreviewBusy}
                  on:upload={() => void uploadRepositoryFromWorkflow()}
                  on:change={() => {
                    repositoryBundleUploaded = false;
                    repositoryBundleUploadProgress = null;
                    repositoryBundleUploadStatus = '';
                    repositoryPreviewVisible = false;
                    repositoryPreviewEntries = [];
                    repositoryPreviewDirectories = [];
                    repositorySelectedBranch = '';
                    repositorySelectedCommit = '';
                    repositoryWorkflowError = '';
                  }}
                />
              </section>
            {/if}
            <RepositoryPreviewContent
              title="仓库预览"
              subtitle={resourceAddSubtype === 'Bundle'
                ? '可在右侧选择分支和 commit'
                : '选择分支和 commit 后将即时更新目录'}
              entries={repositoryPreviewEntries}
              loadedDirectories={repositoryPreviewDirectories}
              branches={repositoryPreviewBranches}
              bind:selectedBranch={repositorySelectedBranch}
              bind:selectedCommit={repositorySelectedCommit}
              revisionEditable={repositoryPreviewVisible}
              showRefresh
              refreshLabel="刷新"
              showRevisionSelector={resourceAddSubtype !== 'Git'}
              showPreviewArea={repositoryPreviewVisible ||
                repositoryPreviewBusy ||
                repositoryBundleUploading ||
                Boolean(repositoryPreviewMessage)}
              busy={repositoryPreviewBusy || repositoryBundleUploading}
              busyMessage={repositoryBundleUploading
                ? repositoryBundleUploadStatus || '正在处理 Bundle…'
                : '正在预览仓库内容…'}
              failed={Boolean(repositoryPreviewMessage)}
              on:refresh={() =>
                resourceAddSubtype === 'Git'
                  ? void previewRepositoryDraft()
                  : void previewRepository(
                      repositoryActiveResourceId,
                      repositorySelectedBranch,
                      repositorySelectedCommit
                    )}
              on:revisionchange={selectRepositoryRevision}
              on:directoryopen={(event) =>
                void loadRepositoryDirectory(event.detail.path)}
            />
          {:else if resourceKind === 'Repository' && resourceAddStep === 3}
            <RepositoryReviewStep
              {resourceName}
              subtype={resourceAddSubtype}
              url={repositoryURL}
              defaultBranch={repositoryDefaultBranch}
              commitID={repositorySelectedCommit}
              credentialConfigured={Boolean(
                repositoryUsername.trim() ||
                repositoryPassword ||
                repositoryExistingResource?.credential_configured
              )}
              scopeSummary={activeScopeSummary()}
              labelsConfigured={Boolean(
                Object.keys(parseLabels(resourceLabels)).length
              )}
              bundleConfigured={repositoryBundleConfigured}
              storageBackend={repositoryConnectionCheck?.endpoint ?? ''}
              testBusy={resourceAddSubtype === 'Git'
                ? Boolean(repositoryDraftTest?.busy)
                : connectionBusyResourceIds.includes(
                    repositoryActiveResourceId
                  )}
              testStatus={resourceAddSubtype === 'Git'
                ? (repositoryDraftTest?.status ?? '')
                : (repositoryConnectionCheck?.status ?? '')}
              testMessage={resourceAddSubtype === 'Git'
                ? (repositoryDraftTest?.message ?? '')
                : (repositoryConnectionCheck?.message ?? '')}
              testError={resourceAddSubtype === 'Git'
                ? (repositoryDraftTest?.error ?? repositoryPreviewMessage)
                : repositoryConnectionCheck?.status === 'failed'
                  ? repositoryConnectionCheck.message
                  : ''}
              testLatency={resourceAddSubtype === 'Git'
                ? (repositoryDraftTest?.latency ?? 0)
                : (repositoryConnectionCheck?.latency_ms ?? 0)}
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
                bind:url={mcpURL}
                bind:token={mcpToken}
                bind:requestHeaders={mcpRequestHeaders}
                bind:toolAllowlist={mcpToolAllowlist}
                bind:timeoutSeconds={mcpTimeoutSeconds}
                bind:maxResponseBytes={mcpMaxResponseBytes}
                bind:tlsCA={mcpTLSCA}
                bind:tlsCert={mcpTLSCert}
                bind:tlsKey={mcpTLSKey}
                bind:skipTLSVerify={mcpTLSSkipVerify}
                tokenPlaceholder="留空保持原凭据"
              />
            </div>
          {:else}
            <form
              id="resource-create-form"
              class="stack-form resource-create-form"
              on:submit|preventDefault={createResource}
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
      bind:mcpURL
      bind:mcpToken
      bind:mcpRequestHeaders
      bind:mcpToolAllowlist
      bind:mcpTimeoutSeconds
      bind:mcpMaxResponseBytes
      bind:mcpTLSCA
      bind:mcpTLSCert
      bind:mcpTLSKey
      bind:mcpTLSSkipVerify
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
