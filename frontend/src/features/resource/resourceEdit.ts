import type { Resource } from '../../lib/api';
import {
  createPostgreSQLState,
  createMySQLState,
  createMongoDBState,
  createOracleState,
  createOceanBaseState,
  createKafkaState,
  createRocketMQState,
  createElasticsearchState,
  createRabbitMQState,
  createNATSState,
  createMinIOState,
  createRedisState,
  createNacosState,
  createObservabilityState
} from './resourceDrafts';

type Source = Pick<Resource, 'id' | 'config' | 'form' | 'agent_ref'>;
function connection(resource: Source) {
  const accessMode: 'agent' | 'direct' =
    resource.form?.toLowerCase() === 'agent' ? 'agent' : 'direct';
  return {
    accessMode,
    editingResourceId: resource.id,
    mcpResourceId: resource.agent_ref ?? '',
    timeoutSeconds: Number(resource.config.timeout_seconds ?? 10)
  };
}
export function editPostgreSQL(resource: Source) {
  const state = { ...createPostgreSQLState(), ...connection(resource) };
  state.host = String(resource.config?.host ?? '');
  state.port = Number(resource.config?.port ?? 5432);
  state.database = String(resource.config?.database ?? '');
  return state;
}
export function editMySQL(resource: Source) {
  const state = { ...createMySQLState(), ...connection(resource) };
  state.host = String(resource.config?.host ?? '');
  state.port = Number(resource.config?.port ?? 3306);
  state.database = String(resource.config?.database ?? '');
  return state;
}
export function editMongoDB(resource: Source) {
  const state = { ...createMongoDBState(), ...connection(resource) };
  state.host = String(resource.config?.host ?? '');
  state.port = Number(resource.config?.port ?? 27017);
  state.authSource = String(resource.config?.auth_source ?? 'admin');
  return state;
}
export function editOracle(resource: Source) {
  const state = { ...createOracleState(), ...connection(resource) };
  state.host = String(resource.config?.host ?? '');
  state.port = Number(resource.config?.port ?? 1521);
  state.serviceName = String(resource.config?.service_name ?? '');
  state.sid = String(resource.config?.sid ?? '');
  state.tls = Boolean(resource.config?.tls);
  return state;
}
export function editOceanBase(resource: Source) {
  const state = { ...createOceanBaseState(), ...connection(resource) };
  state.host = String(resource.config?.host ?? '');
  state.port = Number(resource.config?.port ?? 2883);
  state.mode =
    String(resource.config.mode).toLowerCase() === 'oracle'
      ? 'oracle'
      : 'mysql';
  state.database = String(resource.config?.database ?? '');
  state.serviceName = String(resource.config?.service_name ?? '');
  return state;
}
export function editKafka(resource: Source) {
  const state = { ...createKafkaState(), ...connection(resource) };
  state.brokers = Array.isArray(resource.config?.brokers)
    ? resource.config.brokers.join(', ')
    : '';
  state.tlsServerName = String(resource.config?.tls_server_name ?? '');
  state.skipTLSVerify = Boolean(resource.config?.tls_insecure);
  return state;
}
export function editRocketMQ(resource: Source) {
  const state = { ...createRocketMQState(), ...connection(resource) };
  state.nameServers = Array.isArray(resource.config?.namesrv_addrs)
    ? resource.config.namesrv_addrs.join(', ')
    : '';
  state.brokerAddress = String(resource.config?.broker_addr ?? '');
  state.namespace = String(resource.config?.namespace ?? '');
  return state;
}
export function editElasticsearch(resource: Source) {
  const state = { ...createElasticsearchState(), ...connection(resource) };
  state.url = String(resource.config?.url ?? '');
  state.skipTLSVerify = Boolean(resource.config?.tls_insecure);
  return state;
}
export function editRabbitMQ(resource: Source) {
  const state = { ...createRabbitMQState(), ...connection(resource) };
  state.url = String(resource.config?.url ?? '');
  state.skipTLSVerify = Boolean(resource.config?.tls_insecure);
  return state;
}
export function editNATS(resource: Source) {
  const state = { ...createNATSState(), ...connection(resource) };
  state.url = String(resource.config?.url ?? '');
  state.monitoringURL = String(resource.config?.monitoring_url ?? '');
  state.skipTLSVerify = Boolean(resource.config?.tls_insecure);
  return state;
}
export function editMinIO(resource: Source) {
  const state = { ...createMinIOState(), ...connection(resource) };
  state.endpoint = String(resource.config?.endpoint ?? '');
  state.region = String(resource.config?.region ?? '');
  state.secure = Boolean(resource.config?.secure);
  state.skipTLSVerify = Boolean(resource.config?.tls_insecure);
  return state;
}
export function editRedis(resource: Source) {
  const state = { ...createRedisState(), ...connection(resource) };
  state.host = String(resource.config?.host ?? '');
  state.port = Number(resource.config?.port ?? 6379);
  state.database = Number(resource.config?.database ?? 0);
  return state;
}
export function editNacos(resource: Source) {
  const state = { ...createNacosState(), ...connection(resource) };
  state.host = String(resource.config?.host ?? '');
  state.port = Number(resource.config?.port ?? 8848);
  state.skipTLSVerify = Boolean(resource.config?.tls_insecure);
  return state;
}

export function editObservability(resource: Source) {
  const state = { ...createObservabilityState(), ...connection(resource) };
  state.url = String(resource.config?.url ?? '');
  state.tenantId = String(resource.config?.tenant_id ?? '');
  state.skipTLSVerify = Boolean(resource.config?.tls_insecure);
  return state;
}
