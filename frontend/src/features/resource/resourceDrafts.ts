import type { Resource } from '../../lib/api';
import type {
  DockerAccessMode,
  KubernetesConnectionMode,
  HostAccessMode
} from './resourceWorkflow';
import type { RepositoryBranchRevision } from './repositoryPreview';

export type ResourceDraftTestState = {
  busy?: boolean;
  status?: string;
  message?: string;
  latency?: number;
  error?: string;
};

export type McpState = {
  transport: string;
  url: string;
  token: string;
  requestHeaders: string;
  toolAllowlist: string;
  timeoutSeconds: number;
  maxResponseBytes: number;
  tlsCA: string;
  tlsCert: string;
  tlsKey: string;
  tlsSkipVerify: boolean;
  draftTest: ResourceDraftTestState | null;
  configurationAttempted: boolean;
};
export function createMcpState(): McpState {
  return {
    transport: 'streamable_http',
    url: '',
    token: '',
    requestHeaders: '',
    toolAllowlist: '',
    timeoutSeconds: 120,
    maxResponseBytes: 4 * 1024 * 1024,
    tlsCA: '',
    tlsCert: '',
    tlsKey: '',
    tlsSkipVerify: false,
    draftTest: null,
    configurationAttempted: false
  };
}

export type DockerState = {
  accessMode: DockerAccessMode;
  daemonType: 'dockerd' | 'containerd';
  namespace: string;
  host: string;
  timeoutSeconds: number;
  caBase64: string;
  certBase64: string;
  keyBase64: string;
  skipTLSVerify: boolean;
  mcpResourceId: string;
  connectionOverride: boolean;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createDockerState(): DockerState {
  return {
    accessMode: 'direct',
    daemonType: 'dockerd',
    namespace: 'k8s.io',
    host: '',
    timeoutSeconds: 10,
    caBase64: '',
    certBase64: '',
    keyBase64: '',
    skipTLSVerify: false,
    mcpResourceId: '',
    connectionOverride: false,
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type KubernetesState = {
  connectionMode: KubernetesConnectionMode;
  server: string;
  caBase64: string;
  token: string;
  certBase64: string;
  keyBase64: string;
  kubeconfig: string;
  skipTLSVerify: boolean;
  mcpResourceId: string;
  connectionOverride: boolean;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createKubernetesState(): KubernetesState {
  return {
    connectionMode: 'kubeconfig',
    server: '',
    caBase64: '',
    token: '',
    certBase64: '',
    keyBase64: '',
    kubeconfig: '',
    skipTLSVerify: false,
    mcpResourceId: '',
    connectionOverride: false,
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type HostState = {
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
  mcpResourceId: string;
  connectionOverride: boolean;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createHostState(): HostState {
  return {
    accessMode: 'direct',
    host: '',
    port: 22,
    username: '',
    authMethod: 'password',
    password: '',
    privateKey: '',
    passphrase: '',
    knownHosts: '',
    timeoutSeconds: 30,
    mcpResourceId: '',
    connectionOverride: false,
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type PostgreSQLState = {
  accessMode: 'direct' | 'agent';
  host: string;
  port: number;
  database: string;
  username: string;
  password: string;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createPostgreSQLState(): PostgreSQLState {
  return {
    accessMode: 'direct',
    host: '',
    port: 5432,
    database: '',
    username: '',
    password: '',
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type MySQLState = {
  accessMode: 'direct' | 'agent';
  host: string;
  port: number;
  database: string;
  username: string;
  password: string;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createMySQLState(): MySQLState {
  return {
    accessMode: 'direct',
    host: '',
    port: 3306,
    database: '',
    username: '',
    password: '',
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type MongoDBState = {
  accessMode: 'direct' | 'agent';
  host: string;
  port: number;
  authSource: string;
  username: string;
  password: string;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createMongoDBState(): MongoDBState {
  return {
    accessMode: 'direct',
    host: '',
    port: 27017,
    authSource: 'admin',
    username: '',
    password: '',
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type OracleState = {
  accessMode: 'direct' | 'agent';
  host: string;
  port: number;
  serviceName: string;
  sid: string;
  username: string;
  password: string;
  timeoutSeconds: number;
  tls: boolean;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createOracleState(): OracleState {
  return {
    accessMode: 'direct',
    host: '',
    port: 1521,
    serviceName: '',
    sid: '',
    username: '',
    password: '',
    timeoutSeconds: 10,
    tls: false,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type OceanBaseState = {
  accessMode: 'direct' | 'agent';
  mode: 'mysql' | 'oracle';
  host: string;
  port: number;
  database: string;
  serviceName: string;
  username: string;
  password: string;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createOceanBaseState(): OceanBaseState {
  return {
    accessMode: 'direct',
    mode: 'mysql',
    host: '',
    port: 2883,
    database: '',
    serviceName: '',
    username: '',
    password: '',
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type RedisState = {
  accessMode: 'direct' | 'agent';
  host: string;
  port: number;
  database: number;
  username: string;
  password: string;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createRedisState(): RedisState {
  return {
    accessMode: 'direct',
    host: '',
    port: 6379,
    database: 0,
    username: '',
    password: '',
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type NacosState = {
  accessMode: 'direct' | 'agent';
  host: string;
  port: number;
  username: string;
  password: string;
  accessToken: string;
  caBase64: string;
  certBase64: string;
  keyBase64: string;
  skipTLSVerify: boolean;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createNacosState(): NacosState {
  return {
    accessMode: 'direct',
    host: '',
    port: 8848,
    username: '',
    password: '',
    accessToken: '',
    caBase64: '',
    certBase64: '',
    keyBase64: '',
    skipTLSVerify: false,
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type ObservabilityKind =
  | 'Prometheus'
  | 'Loki'
  | 'Tempo'
  | 'Jaeger'
  | 'Skywalking'
  | 'Alertmanager';

export type ObservabilityState = {
  accessMode: 'direct' | 'agent';
  url: string;
  tenantId: string;
  accessToken: string;
  username: string;
  password: string;
  caBase64: string;
  certBase64: string;
  keyBase64: string;
  skipTLSVerify: boolean;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createObservabilityState(): ObservabilityState {
  return {
    accessMode: 'direct',
    url: '',
    tenantId: '',
    accessToken: '',
    username: '',
    password: '',
    caBase64: '',
    certBase64: '',
    keyBase64: '',
    skipTLSVerify: false,
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type KafkaState = {
  accessMode: 'direct' | 'agent';
  brokers: string;
  tlsServerName: string;
  username: string;
  password: string;
  caBase64: string;
  certBase64: string;
  keyBase64: string;
  skipTLSVerify: boolean;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createKafkaState(): KafkaState {
  return {
    accessMode: 'direct',
    brokers: '',
    tlsServerName: '',
    username: '',
    password: '',
    caBase64: '',
    certBase64: '',
    keyBase64: '',
    skipTLSVerify: false,
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type RocketMQState = {
  accessMode: 'direct' | 'agent';
  nameServers: string;
  brokerAddress: string;
  namespace: string;
  accessKey: string;
  secretKey: string;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createRocketMQState(): RocketMQState {
  return {
    accessMode: 'direct',
    nameServers: '',
    brokerAddress: '',
    namespace: '',
    accessKey: '',
    secretKey: '',
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type ElasticsearchState = {
  accessMode: 'direct' | 'agent';
  url: string;
  username: string;
  password: string;
  caBase64: string;
  certBase64: string;
  keyBase64: string;
  skipTLSVerify: boolean;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createElasticsearchState(): ElasticsearchState {
  return {
    accessMode: 'direct',
    url: '',
    username: '',
    password: '',
    caBase64: '',
    certBase64: '',
    keyBase64: '',
    skipTLSVerify: false,
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type RabbitMQState = {
  accessMode: 'direct' | 'agent';
  url: string;
  username: string;
  password: string;
  timeoutSeconds: number;
  caBase64: string;
  certBase64: string;
  keyBase64: string;
  skipTLSVerify: boolean;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createRabbitMQState(): RabbitMQState {
  return {
    accessMode: 'direct',
    url: '',
    username: '',
    password: '',
    timeoutSeconds: 10,
    caBase64: '',
    certBase64: '',
    keyBase64: '',
    skipTLSVerify: false,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type NATSState = {
  accessMode: 'direct' | 'agent';
  url: string;
  monitoringURL: string;
  username: string;
  password: string;
  token: string;
  caBase64: string;
  certBase64: string;
  keyBase64: string;
  skipTLSVerify: boolean;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createNATSState(): NATSState {
  return {
    accessMode: 'direct',
    url: '',
    monitoringURL: '',
    username: '',
    password: '',
    token: '',
    caBase64: '',
    certBase64: '',
    keyBase64: '',
    skipTLSVerify: false,
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type MinIOState = {
  accessMode: 'direct' | 'agent';
  endpoint: string;
  accessKey: string;
  secretKey: string;
  sessionToken: string;
  region: string;
  secure: boolean;
  caBase64: string;
  certBase64: string;
  keyBase64: string;
  skipTLSVerify: boolean;
  timeoutSeconds: number;
  mcpResourceId: string;
  configurationAttempted: boolean;
  draftTest: ResourceDraftTestState | null;
  editingResourceId: string;
};
export function createMinIOState(): MinIOState {
  return {
    accessMode: 'direct',
    endpoint: '',
    accessKey: '',
    secretKey: '',
    sessionToken: '',
    region: '',
    secure: false,
    caBase64: '',
    certBase64: '',
    keyBase64: '',
    skipTLSVerify: false,
    timeoutSeconds: 10,
    mcpResourceId: '',
    configurationAttempted: false,
    draftTest: null,
    editingResourceId: ''
  };
}

export type RepositoryState = {
  url: string;
  username: string;
  password: string;
  defaultBranch: string;
  bundleFile: File | null;
  bundleUploading: boolean;
  bundleUploadProgress: number | null;
  bundleUploadStatus: string;
  draftId: string;
  configurationAttempted: boolean;
  previewEntries: Array<{
    path: string;
    type: string;
    size?: number;
  }>;
  previewBranches: RepositoryBranchRevision[];
  previewDirectories: string[];
  revisionLoading: boolean;
  selectedBranch: string;
  selectedCommit: string;
  previewVisible: boolean;
  previewBusy: boolean;
  previewMessage: string;
  workflowError: string;
  draftTest: ResourceDraftTestState | null;
  existingResource: Resource | null;
  editingResourceId: string;
};
export function createRepositoryState(): RepositoryState {
  return {
    url: '',
    username: '',
    password: '',
    defaultBranch: 'main',
    bundleFile: null,
    bundleUploading: false,
    bundleUploadProgress: null,
    bundleUploadStatus: '',
    draftId: '',
    configurationAttempted: false,
    previewEntries: [],
    previewBranches: [],
    previewDirectories: [],
    revisionLoading: false,
    selectedBranch: '',
    selectedCommit: '',
    previewVisible: false,
    previewBusy: false,
    previewMessage: '',
    workflowError: '',
    draftTest: null,
    existingResource: null,
    editingResourceId: ''
  };
}
