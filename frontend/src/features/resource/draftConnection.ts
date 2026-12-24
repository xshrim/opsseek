import { api } from '../../lib/api';
import { testDraftAgentResourceHealth } from './resourceActions';
import type {
  PostgreSQLState,
  MySQLState,
  MongoDBState,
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
  ObservabilityState,
  ResourceDraftTestState
} from './resourceDrafts';
import { rocketMQDraft } from './connectorResourceWorkflow';
import {
  elasticsearchURLSupportsTLS,
  minioEndpointSupportsTLS,
  dockerTLSValueForSave,
  httpAddressSupportsTLS,
  nacosServiceAddressSupportsTLS,
  normalizeHTTPAddress,
  rabbitMQURLSupportsTLS
} from './resourceWorkflow';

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
  return api.testDraftConnection('postgresql', { ...config, ...credential });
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
  return api.testDraftConnection('mysql', { ...config, ...credential });
}
export function checkMongoDB(state: MongoDBState, saved: SavedCheck) {
  const kind = 'MongoDB';
  const config = {
    host: state.host.trim(),
    port: Number(state.port),
    auth_source: state.authSource.trim(),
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
  return api.testDraftConnection('mongodb', { ...config, ...credential });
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
  return api.testDraftConnection('oracle', { ...config, ...credential });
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
  return api.testDraftConnection('oceanbase', { ...config, ...credential });
}
export function checkKafka(state: KafkaState) {
  const kind = 'Kafka';
  const config = {
    brokers: state.brokers
      .split(/[\s,]+/)
      .map((value) => value.trim())
      .filter(Boolean),
    tls_server_name: state.tlsServerName.trim(),
    tls_insecure: state.skipTLSVerify,
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password,
    tls_ca: state.caBase64.trim() ? dockerTLSValueForSave(state.caBase64) : '',
    tls_cert: state.certBase64.trim()
      ? dockerTLSValueForSave(state.certBase64)
      : '',
    tls_key: state.keyBase64.trim()
      ? dockerTLSValueForSave(state.keyBase64)
      : ''
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.brokers.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftConnection('kafka', { ...config, ...credential });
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

  return api.testDraftConnection('rocketmq', { ...config, ...credential });
}
export function checkElasticsearch(state: ElasticsearchState) {
  const kind = 'Elasticsearch';
  const tlsEnabled = elasticsearchURLSupportsTLS(state.url);
  const config = {
    url: normalizeHTTPAddress(state.url),
    timeout_seconds: Number(state.timeoutSeconds),
    ...(tlsEnabled ? { tls_insecure: state.skipTLSVerify } : {})
  };
  const credential = {
    username: state.username.trim(),
    password: state.password,
    ...(tlsEnabled
      ? {
          tls_ca: state.caBase64.trim()
            ? dockerTLSValueForSave(state.caBase64)
            : '',
          tls_cert: state.certBase64.trim()
            ? dockerTLSValueForSave(state.certBase64)
            : '',
          tls_key: state.keyBase64.trim()
            ? dockerTLSValueForSave(state.keyBase64)
            : ''
        }
      : {})
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.url.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftConnection('elasticsearch', { ...config, ...credential });
}
export function checkRabbitMQ(state: RabbitMQState) {
  const kind = 'RabbitMQ';
  const tlsEnabled = rabbitMQURLSupportsTLS(state.url);
  const config = {
    url: normalizeHTTPAddress(state.url),
    ...(tlsEnabled ? { tls_insecure: state.skipTLSVerify } : {}),
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password,
    ...(tlsEnabled
      ? {
          tls_ca: state.caBase64.trim()
            ? dockerTLSValueForSave(state.caBase64)
            : '',
          tls_cert: state.certBase64.trim()
            ? dockerTLSValueForSave(state.certBase64)
            : '',
          tls_key: state.keyBase64.trim()
            ? dockerTLSValueForSave(state.keyBase64)
            : ''
        }
      : {})
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.url.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftConnection('rabbitmq', { ...config, ...credential });
}
export function checkNATS(state: NATSState) {
  const kind = 'NATS';
  const config = {
    url: state.url.trim(),
    monitoring_url: normalizeHTTPAddress(state.monitoringURL),
    tls_insecure: state.skipTLSVerify,
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    username: state.username.trim(),
    password: state.password,
    token: state.token,
    tls_ca: state.caBase64.trim() ? dockerTLSValueForSave(state.caBase64) : '',
    tls_cert: state.certBase64.trim()
      ? dockerTLSValueForSave(state.certBase64)
      : '',
    tls_key: state.keyBase64.trim()
      ? dockerTLSValueForSave(state.keyBase64)
      : ''
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.url.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftConnection('nats', { ...config, ...credential });
}
export function checkMinIO(state: MinIOState) {
  const kind = 'MinIO';
  const tlsEnabled = minioEndpointSupportsTLS(state.endpoint);
  const config = {
    endpoint: normalizeHTTPAddress(state.endpoint),
    region: state.region.trim(),
    secure:
      tlsEnabled ||
      (!/^[a-z][a-z0-9+.-]*:\/\//i.test(state.endpoint.trim()) && state.secure),
    timeout_seconds: Number(state.timeoutSeconds)
  };
  const credential = {
    access_key: state.accessKey.trim(),
    secret_key: state.secretKey,
    session_token: state.sessionToken,
    ...(tlsEnabled
      ? {
          tls_insecure: state.skipTLSVerify,
          tls_ca: state.caBase64.trim()
            ? dockerTLSValueForSave(state.caBase64)
            : '',
          tls_cert: state.certBase64.trim()
            ? dockerTLSValueForSave(state.certBase64)
            : '',
          tls_key: state.keyBase64.trim()
            ? dockerTLSValueForSave(state.keyBase64)
            : ''
        }
      : {})
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.endpoint.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftConnection('minio', { ...config, ...credential });
}
export function checkRedis(state: RedisState, kind: string) {
  const direct = kind === 'TongRDS' ? 'tongrds' : 'redis';
  const config = {
    host: normalizeHTTPAddress(state.host),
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

  return api.testDraftConnection(direct, { ...config, ...credential });
}
export function checkNacos(state: NacosState) {
  const kind = 'Nacos';
  const config = {
    host: normalizeHTTPAddress(state.host),
    port: Number(state.port),
    timeout_seconds: Number(state.timeoutSeconds),
    ...(nacosServiceAddressSupportsTLS(state.host)
      ? { tls_insecure: state.skipTLSVerify }
      : {})
  };
  const credential = {
    username: state.username.trim(),
    password: state.password,
    access_token: state.accessToken,
    ...(nacosServiceAddressSupportsTLS(state.host)
      ? {
          tls_ca: state.caBase64.trim()
            ? dockerTLSValueForSave(state.caBase64)
            : '',
          tls_cert: state.certBase64.trim()
            ? dockerTLSValueForSave(state.certBase64)
            : '',
          tls_key: state.keyBase64.trim()
            ? dockerTLSValueForSave(state.keyBase64)
            : ''
        }
      : {})
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.host.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftConnection('nacos', { ...config, ...credential });
}

export function checkObservability(
  state: ObservabilityState,
  kind: string
) {
  const config = {
    url: normalizeHTTPAddress(state.url),
    timeout_seconds: Number(state.timeoutSeconds),
    ...(kind === 'Loki' && state.tenantId.trim()
      ? { tenant_id: state.tenantId.trim() }
      : {}),
    ...(httpAddressSupportsTLS(state.url)
      ? { tls_insecure: state.skipTLSVerify }
      : {})
  };
  const credential = {
    username: state.username.trim(),
    password: state.password,
    token: state.accessToken.trim(),
    tls_ca: state.caBase64.trim() ? dockerTLSValueForSave(state.caBase64) : '',
    tls_cert: state.certBase64.trim()
      ? dockerTLSValueForSave(state.certBase64)
      : '',
    tls_key: state.keyBase64.trim()
      ? dockerTLSValueForSave(state.keyBase64)
      : ''
  };
  if (state.accessMode === 'agent')
    return testDraftAgentResourceHealth(
      kind,
      state.mcpResourceId,
      Boolean(state.url.trim()) ? config : {},
      credential,
      state.editingResourceId
    );

  return api.testDraftConnection(
    kind.toLowerCase() as 'prometheus',
    { ...config, ...credential }
  );
}
