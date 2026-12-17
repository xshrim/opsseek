import { api } from '../../lib/api';
import { testDraftAgentResourceHealth } from './resourceActions';
import type {
  PostgreSQLState,
  MySQLState,
  OracleState,
  OceanBaseState,
  KafkaState,
  RocketMQState,
  ElasticsearchState,
  RabbitMQState,
  NATSState,
  MinIOState,
  RedisState,
  NacosState,
  ResourceDraftTestState
} from './resourceDrafts';
import { rocketMQDraft } from './connectorResourceWorkflow';

type CheckResult = { status: string; message: string; latency_ms: number };
type SavedCheck = (id: string) => Promise<CheckResult>;

export async function runDraftCheck(
  check: () => Promise<CheckResult>,
  describeError: (error: unknown) => string
): Promise<ResourceDraftTestState> {
  try {
    const result = await check();
    return {
      status: result.status,
      message: result.message,
      latency: result.latency_ms,
      error: result.status === 'succeeded' ? '' : result.message
    };
  } catch (error) {
    return { error: describeError(error) };
  }
}
export function checkPostgreSQL(state: PostgreSQLState, saved: SavedCheck) {
  const kind = 'PostgreSQL';
  const config = {
    host: state.host.trim(),
    port: Number(state.port),
    database: state.database.trim(),
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.host.trim()) ? config : {},
      credential,
      state.editingResourceId
    );
  if (state.editingResourceId && !credential.username && !credential.password)
    return saved(state.editingResourceId);
  return api.testDraftPostgreSQL({ ...config, ...credential });
}
export function checkMySQL(state: MySQLState, saved: SavedCheck) {
  const kind = 'MySQL';
  const config = {
    host: state.host.trim(),
    port: Number(state.port),
    database: state.database.trim(),
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.host.trim()) ? config : {},
      credential,
      state.editingResourceId
    );
  if (state.editingResourceId && !credential.username && !credential.password)
    return saved(state.editingResourceId);
  return api.testDraftMySQL({ ...config, ...credential });
}
export function checkOracle(state: OracleState, saved: SavedCheck) {
  const kind = 'Oracle';
  const config = {
    host: state.host.trim(),
    port: Number(state.port),
    service_name: state.serviceName.trim(),
    sid: state.sid.trim(),
    tls: state.tls,
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.host.trim()) ? config : {},
      credential,
      state.editingResourceId
    );
  if (state.editingResourceId && !credential.username && !credential.password)
    return saved(state.editingResourceId);
  return api.testDraftOracle({ ...config, ...credential });
}
export function checkOceanBase(state: OceanBaseState, saved: SavedCheck) {
  const kind = 'OceanBase';
  const config = {
    host: state.host.trim(),
    port: Number(state.port),
    mode: state.mode,
    database: state.database.trim(),
    service_name: state.serviceName.trim(),
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.host.trim()) ? config : {},
      credential,
      state.editingResourceId
    );
  if (state.editingResourceId && !credential.username && !credential.password)
    return saved(state.editingResourceId);
  return api.testDraftOceanBase({ ...config, ...credential });
}
export function checkKafka(state: KafkaState) {
  const kind = 'Kafka';
  const config = {
    brokers: state.brokers
      .split(/[\n,]+/)
      .map((value) => value.trim())
      .filter(Boolean),
    tls: state.tls,
    tls_server_name: state.tlsServerName.trim(),
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.brokers.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftKafka({ ...config, ...credential });
}
export function checkRocketMQ(state: RocketMQState) {
  const draft = rocketMQDraft(state);
  const kind = 'RocketMQ';
  const config = {
    namesrv_addrs: draft.namesrvAddrs,
    broker_addr: draft.brokerAddr,
    namespace: draft.namespace,
    timeout_seconds: draft.timeoutSeconds
  };
  const credential = {
    access_key: draft.accessKey,
    secret_key: draft.secretKey
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      draft.namesrvAddrs.length > 0 ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftRocketMQ({ ...config, ...credential });
}
export function checkElasticsearch(state: ElasticsearchState) {
  const kind = 'Elasticsearch';
  const config = {
    url: state.url.trim(),
    tls_insecure: state.tlsInsecure,
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.url.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftElasticsearch({ ...config, ...credential });
}
export function checkRabbitMQ(state: RabbitMQState) {
  const kind = 'RabbitMQ';
  const config = {
    url: state.url.trim(),
    tls_insecure: state.tlsInsecure,
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.url.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftRabbitMQ({ ...config, ...credential });
}
export function checkNATS(state: NATSState) {
  const kind = 'NATS';
  const config = {
    url: state.url.trim(),
    monitoring_url: state.monitoringURL.trim(),
    tls_insecure: state.tlsInsecure,
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password,
    token: state.token
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.url.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftNATS({ ...config, ...credential });
}
export function checkMinIO(state: MinIOState) {
  const kind = 'MinIO';
  const config = {
    endpoint: state.endpoint.trim(),
    region: state.region.trim(),
    secure: state.secure,
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    access_key: state.accessKey.trim(),
    secret_key: state.secretKey,
    session_token: state.sessionToken
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.endpoint.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftMinIO({ ...config, ...credential });
}
export function checkRedis(state: RedisState, kind: string) {
  const direct = kind === 'TongRDS' ? api.testDraftTongRDS : api.testDraftRedis;
  const config = {
    host: state.host.trim(),
    port: Number(state.port),
    database: Number(state.database),
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.host.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return direct({ ...config, ...credential });
}
export function checkNacos(state: NacosState) {
  const kind = 'Nacos';
  const config = {
    host: state.host.trim(),
    port: Number(state.port),
    scheme: state.scheme,
    context_path: state.contextPath,
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password,
    access_token: state.accessToken
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.host.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftNacos({ ...config, ...credential });
}

export function reviewStatus(test: ResourceDraftTestState | null) {
  return {
    testBusy: Boolean(test?.busy),
    testStatus: test?.status ?? '',
    testMessage: test?.message ?? '',
    testError: test?.error ?? '',
    testLatency: test?.latency ?? 0
  };
}
