import { api, type Resource } from '../../lib/api';
import * as drafts from './resourceDrafts';
import * as edit from './resourceEdit';
import * as checks from './draftConnection';
import * as connectors from './connectorResourceWorkflow';
import {
  buildDatabaseResourceBody,
  databaseConfigurationComplete,
  type DatabaseResourceDraft
} from './databaseResourceWorkflow';
import {
  parseRocketMQNameServers,
  mcpTransportForForm,
  nacosServiceAddressValid
} from './resourceWorkflow';
import {
  createMcpCredential,
  saveMcpCredential,
  mcpDraftConfig,
  mcpDraftConfigurationValid,
  testMcpDraft
} from './mcpWorkflow';
import { describeResourceError } from './resourceActions';
import { managedEditors } from './managedEditors';
import {
  repositoryBody,
  repositoryConfigurationError,
  repositoryDraft
} from './repositoryWorkflow';
import type { ManagedConnectionOperations } from './managedConnectionWorkflow';

export type EditorMetadata = {
  name: string;
  labels: Record<string, string>;
  scopeId: string;
  form: string;
};
export type EditorInput = { form: string; resource?: Resource };
type AccessState = { accessMode: 'direct' | 'agent'; mcpResourceId: string };
type Check = Parameters<typeof checks.runDraftCheck>[0];

function connectionState<S extends AccessState>(
  input: EditorInput,
  create: () => S,
  load: (resource: Resource) => S
) {
  if (input.resource) return load(input.resource);
  const state = create();
  state.accessMode = input.form.toLowerCase() === 'agent' ? 'agent' : 'direct';
  return state;
}

function checked(check: Check, kind: string) {
  return () =>
    checks.runDraftCheck(check, (error) =>
      describeResourceError(error, kind + ' 连接测试失败')
    );
}

function record<
  K extends string,
  G extends 'database' | 'connector' | 'mcp' | 'repository',
  S extends { editingResourceId: string }
>(
  kind: K,
  group: G,
  state: S,
  valid: () => boolean,
  body: (
    metadata: EditorMetadata
  ) => Record<string, unknown> | Promise<Record<string, unknown>>,
  check: (metadata: EditorMetadata) => Promise<drafts.ResourceDraftTestState>
) {
  return {
    kind,
    group,
    state,
    valid,
    check,
    async save(metadata: EditorMetadata, actions: ManagedConnectionOperations) {
      const { scopeId: scope_id, name, labels } = metadata;
      const id = state.editingResourceId;
      const fields = { scope_id, name, labels, ...(await body(metadata)) };
      return id
        ? actions.update(id, fields)
        : actions.create({ kind, ...fields });
    }
  };
}

function database<
  K extends DatabaseResourceDraft['kind'],
  S extends AccessState & { editingResourceId: string }
>(
  kind: K,
  create: () => S,
  load: (resource: Resource) => S,
  draft: (state: S) => DatabaseResourceDraft,
  check: (state: S) => ReturnType<Check>
) {
  return (input: EditorInput) => {
    const state = connectionState(input, create, load);
    const existing = input.resource;
    const body = () =>
      buildDatabaseResourceBody(draft(state), '', {}, (purpose, secret) => ({
        purpose,
        secret
      }));
    return record(
      kind,
      'database',
      state,
      () =>
        databaseConfigurationComplete(
          draft(state),
          Boolean(existing?.credential_configured),
          Boolean(existing)
        ),
      ({ name, labels }) =>
        buildDatabaseResourceBody(
          draft(state),
          name,
          labels,
          (purpose, secret) => ({ purpose, secret })
        ),
      checked(
        () =>
          state.accessMode === 'direct' && existing
            ? api.testResourceDraft(kind, existing.id, body())
            : check(state),
        kind
      )
    );
  };
}

function connector<
  K extends string,
  S extends AccessState & { editingResourceId: string }
>(
  kind: K,
  create: () => S,
  load: (resource: Resource) => S,
  endpoint: (state: S) => string,
  body: (state: S, kind: K) => Record<string, unknown>,
  check: (state: S, kind: K) => ReturnType<Check>,
  isValid = (value: string) => Boolean(value)
) {
  return (input: EditorInput) => {
    const state = connectionState(input, create, load);
    return record(
      kind,
      'connector',
      state,
      () => {
        const value = endpoint(state).trim();
        if (
          'certBase64' in state &&
          'keyBase64' in state &&
          Boolean(state.certBase64) !== Boolean(state.keyBase64)
        )
          return false;
        if (state.accessMode === 'agent')
          return Boolean(state.mcpResourceId && (!value || isValid(value)));
        return isValid(value);
      },
      () => body(state, kind),
      checked(
        () =>
          state.accessMode === 'direct' && input.resource
            ? api.testResourceDraft(kind, input.resource.id, body(state, kind))
            : check(state, kind),
        kind
      )
    );
  };
}

function redis<K extends 'Redis' | 'TongRDS'>(kind: K) {
  return connector(
    kind,
    drafts.createRedisState,
    edit.editRedis,
    (s) => s.host,
    connectors.redisBody,
    checks.checkRedis
  );
}

function mcp({ form, resource }: EditorInput) {
  const state = {
    ...drafts.createMcpState(),
    editingResourceId: resource?.id ?? '',
    transport: mcpTransportForForm(form)
  };
  if (resource) {
    const config = resource.config;
    state.url = String(config.url ?? '');
    state.requestHeaders = Object.entries(config.request_headers ?? {})
      .map(([key, value]) => `${key}: ${String(value)}`)
      .join('\n');
    state.toolAllowlist = Array.isArray(config.tool_allowlist)
      ? config.tool_allowlist.map(String).join('\n')
      : String(config.tool_allowlist ?? '');
    state.timeoutSeconds = Number(
      config.timeout_seconds ?? state.timeoutSeconds
    );
    state.maxResponseBytes = Number(
      config.max_response_bytes ?? state.maxResponseBytes
    );
  }
  return record(
    'MCP',
    'mcp',
    state,
    () => mcpDraftConfigurationValid(state),
    async (metadata) => {
      const credential = resource
        ? await saveMcpCredential(state)
        : await createMcpCredential(state, Boolean(metadata.scopeId));
      return {
        form,
        config: mcpDraftConfig(state),
        ...(credential ? { credential } : {})
      };
    },
    async () => {
      const result = await testMcpDraft(state);
      return {
        status: result.status,
        latency: result.latency_ms,
        error:
          result.status === 'succeeded'
            ? ''
            : result.error_message || 'MCP Server 不可用。'
      };
    }
  );
}

function repository({ form, resource }: EditorInput) {
  const state = repositoryDraft(resource);
  return record(
    'Repository',
    'repository',
    state,
    () => !repositoryConfigurationError(state, form),
    () => ({
      form,
      ...repositoryBody(state, form, state.existingResource ?? undefined)
    }),
    ({ scopeId }) =>
      checks.runDraftCheck(
        () => {
          const body =
            form === 'Git'
              ? repositoryBody(state, form, resource)
              : { config: {} };
          const branch =
            state.selectedBranch || (form === 'Git' ? '' : state.defaultBranch);
          return api.testResourceDraft('Repository', state.editingResourceId, {
            ...body,
            form,
            scope_id: scopeId,
            draft_id: state.draftId,
            config: { ...(body.config ?? {}), default_branch: branch }
          });
        },
        (error) => describeResourceError(error, '仓库连接失败')
      )
  );
}

const editors = {
  PostgreSQL: database(
    'PostgreSQL',
    drafts.createPostgreSQLState,
    edit.editPostgreSQL,
    (s) => ({ ...s, kind: 'PostgreSQL', mcpServerResourceId: s.mcpResourceId }),
    checks.checkPostgreSQL
  ),
  MySQL: database(
    'MySQL',
    drafts.createMySQLState,
    edit.editMySQL,
    (s) => ({ ...s, kind: 'MySQL', mcpServerResourceId: s.mcpResourceId }),
    checks.checkMySQL
  ),
  MongoDB: database(
    'MongoDB',
    drafts.createMongoDBState,
    edit.editMongoDB,
    (s) => ({ ...s, kind: 'MongoDB', mcpServerResourceId: s.mcpResourceId }),
    checks.checkMongoDB
  ),
  Oracle: database(
    'Oracle',
    drafts.createOracleState,
    edit.editOracle,
    (s) => ({ ...s, kind: 'Oracle', mcpServerResourceId: s.mcpResourceId }),
    checks.checkOracle
  ),
  OceanBase: database(
    'OceanBase',
    drafts.createOceanBaseState,
    edit.editOceanBase,
    (s) => ({ ...s, kind: 'OceanBase', mcpServerResourceId: s.mcpResourceId }),
    checks.checkOceanBase
  ),
  Kafka: connector(
    'Kafka',
    drafts.createKafkaState,
    edit.editKafka,
    (s) => s.brokers,
    connectors.kafkaBody,
    checks.checkKafka,
    (value) => value.split(/[\n,]+/).some((item) => item.trim())
  ),
  RocketMQ: connector(
    'RocketMQ',
    drafts.createRocketMQState,
    edit.editRocketMQ,
    (s) => s.nameServers,
    connectors.rocketMQBody,
    checks.checkRocketMQ,
    (value) => parseRocketMQNameServers(value).length > 0
  ),
  Elasticsearch: connector(
    'Elasticsearch',
    drafts.createElasticsearchState,
    edit.editElasticsearch,
    (s) => s.url,
    connectors.elasticsearchBody,
    checks.checkElasticsearch
  ),
  RabbitMQ: connector(
    'RabbitMQ',
    drafts.createRabbitMQState,
    edit.editRabbitMQ,
    (s) => s.url,
    connectors.rabbitMQBody,
    checks.checkRabbitMQ
  ),
  NATS: connector(
    'NATS',
    drafts.createNATSState,
    edit.editNATS,
    (s) => s.url,
    connectors.natsBody,
    checks.checkNATS
  ),
  MinIO: connector(
    'MinIO',
    drafts.createMinIOState,
    edit.editMinIO,
    (s) => s.endpoint,
    connectors.minIOBody,
    checks.checkMinIO
  ),
  Nacos: connector(
    'Nacos',
    drafts.createNacosState,
    edit.editNacos,
    (s) => s.host,
    connectors.nacosBody,
    checks.checkNacos,
    nacosServiceAddressValid
  ),
  Redis: redis('Redis'),
  TongRDS: redis('TongRDS'),
  Prometheus: connector(
    'Prometheus',
    drafts.createObservabilityState,
    edit.editObservability,
    (s) => s.url,
    connectors.observabilityBody,
    checks.checkObservability
  ),
  Loki: connector(
    'Loki',
    drafts.createObservabilityState,
    edit.editObservability,
    (s) => s.url,
    connectors.observabilityBody,
    checks.checkObservability
  ),
  Tempo: connector(
    'Tempo',
    drafts.createObservabilityState,
    edit.editObservability,
    (s) => s.url,
    connectors.observabilityBody,
    checks.checkObservability
  ),
  Jaeger: connector(
    'Jaeger',
    drafts.createObservabilityState,
    edit.editObservability,
    (s) => s.url,
    connectors.observabilityBody,
    checks.checkObservability
  ),
  Skywalking: connector(
    'Skywalking',
    drafts.createObservabilityState,
    edit.editObservability,
    (s) => s.url,
    connectors.observabilityBody,
    checks.checkObservability
  ),
  Alertmanager: connector(
    'Alertmanager',
    drafts.createObservabilityState,
    edit.editObservability,
    (s) => s.url,
    connectors.observabilityBody,
    checks.checkObservability
  ),
  MCP: mcp,
  Repository: repository,
  ...managedEditors
};

export type ResourceEditor = ReturnType<(typeof editors)[keyof typeof editors]>;
export type EditorGroup<G extends ResourceEditor['group']> = Extract<
  ResourceEditor,
  { group: G }
>;
const registry = new Map<string, (input: EditorInput) => ResourceEditor>(
  Object.entries(editors)
);
export function resourceEditorFor(kind: string) {
  return registry.get(kind);
}
