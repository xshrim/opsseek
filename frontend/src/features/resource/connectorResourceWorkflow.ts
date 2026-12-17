import type {
  KafkaState,
  RocketMQState,
  ElasticsearchState,
  RabbitMQState,
  NATSState,
  MinIOState,
  RedisState,
  NacosState
} from './resourceDrafts';
import type { ResourceSecret } from './resourceActions';
import { parseRocketMQNameServers } from './resourceWorkflow';

function credential(purpose: string, secret: string): ResourceSecret {
  return { purpose, secret };
}

function connectionBody(
  state: { accessMode: string; mcpResourceId: string },
  config: Record<string, unknown>,
  credential?: ResourceSecret
) {
  const agent = state.accessMode === 'agent';
  return {
    subtype: agent ? 'Agent' : 'Direct',
    agent_ref: agent ? state.mcpResourceId : null,
    config,
    ...(credential ? { credential } : {})
  };
}
export function rocketMQDraft(state: RocketMQState) {
  return {
    accessMode: state.accessMode,
    namesrvAddrs: parseRocketMQNameServers(state.nameServers),
    brokerAddr: state.brokerAddress.trim(),
    namespace: state.namespace.trim(),
    accessKey: state.accessKey.trim(),
    secretKey: state.secretKey,
    timeoutSeconds: Number(state.timeoutSeconds),
    mcpServerResourceId: state.mcpResourceId
  };
}
export function kafkaBody(state: KafkaState) {
  let credentialDraft: ResourceSecret | undefined;
  if (state.username.trim() || state.password) {
    const secret = JSON.stringify({
      username: state.username.trim(),
      password: state.password
    });
    credentialDraft = credential('Kafka 凭据', secret);
  }
  const brokers = state.brokers
    .split(/[\n,]+/)
    .map((v) => v.trim())
    .filter(Boolean);

  return connectionBody(
    state,
    state.accessMode === 'agent' && brokers.length === 0
      ? {}
      : {
          brokers,
          tls: state.tls,
          tls_server_name: state.tlsServerName.trim(),
          timeout_seconds: Number(state.timeoutSeconds)
        },
    credentialDraft
  );
}

export function rocketMQBody(state: RocketMQState) {
  const draft = rocketMQDraft(state);
  let credentialDraft: ResourceSecret | undefined;
  if (draft.accessKey || draft.secretKey) {
    credentialDraft = credential(
      'RocketMQ 凭据',
      JSON.stringify({
        access_key: draft.accessKey,
        secret_key: draft.secretKey
      })
    );
  }
  const config =
    draft.namesrvAddrs.length === 0 && state.accessMode === 'agent'
      ? {}
      : {
          namesrv_addrs: draft.namesrvAddrs,
          broker_addr: draft.brokerAddr,
          namespace: draft.namespace,
          timeout_seconds: draft.timeoutSeconds
        };

  return connectionBody(state, config, credentialDraft);
}

export function elasticsearchBody(state: ElasticsearchState) {
  let credentialDraft: ResourceSecret | undefined;
  if (state.username.trim() || state.password) {
    const secret = JSON.stringify({
      username: state.username.trim(),
      password: state.password
    });
    credentialDraft = credential('Elasticsearch API 凭据', secret);
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.url.trim()
      ? {}
      : {
          url: state.url.trim(),
          tls_insecure: state.tlsInsecure,
          timeout_seconds: Number(state.timeoutSeconds)
        },
    credentialDraft
  );
}

export function rabbitMQBody(state: RabbitMQState) {
  let credentialDraft: ResourceSecret | undefined;
  if (state.username.trim() || state.password) {
    const secret = JSON.stringify({
      username: state.username.trim(),
      password: state.password
    });
    credentialDraft = credential('RabbitMQ Management API 凭据', secret);
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.url.trim()
      ? {}
      : {
          url: state.url.trim(),
          timeout_seconds: Number(state.timeoutSeconds),
          tls_insecure: state.tlsInsecure
        },
    credentialDraft
  );
}

export function natsBody(state: NATSState) {
  let credentialDraft: ResourceSecret | undefined;
  if (state.username.trim() || state.password || state.token) {
    credentialDraft = credential(
      'NATS 凭据',
      JSON.stringify({
        username: state.username.trim(),
        password: state.password,
        token: state.token
      })
    );
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.url.trim()
      ? {}
      : {
          url: state.url.trim(),
          monitoring_url: state.monitoringURL.trim(),
          tls_insecure: state.tlsInsecure,
          timeout_seconds: Number(state.timeoutSeconds)
        },
    credentialDraft
  );
}

export function minIOBody(state: MinIOState) {
  let credentialDraft: ResourceSecret | undefined;
  if (state.accessKey.trim() || state.secretKey || state.sessionToken) {
    const secret = JSON.stringify({
      access_key: state.accessKey.trim(),
      secret_key: state.secretKey,
      session_token: state.sessionToken
    });
    credentialDraft = credential('MinIO S3 凭据', secret);
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.endpoint.trim()
      ? {}
      : {
          endpoint: state.endpoint.trim(),
          region: state.region.trim(),
          secure: state.secure,
          timeout_seconds: Number(state.timeoutSeconds)
        },
    credentialDraft
  );
}

export function redisBody(state: RedisState, kind: string) {
  let credentialDraft: ResourceSecret | undefined;
  if (state.password.trim()) {
    const secret = JSON.stringify({
      username: state.username.trim(),
      password: state.password
    });
    credentialDraft = credential(`${kind} 数据库凭据`, secret);
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.host.trim()
      ? {}
      : {
          host: state.host.trim(),
          port: Number(state.port),
          database: Number(state.database),
          timeout_seconds: Number(state.timeoutSeconds)
        },
    credentialDraft
  );
}

export function nacosBody(state: NacosState) {
  let credentialDraft: ResourceSecret | undefined;
  if (state.username.trim() || state.password || state.accessToken) {
    const secret = JSON.stringify({
      username: state.username.trim(),
      password: state.password,
      access_token: state.accessToken
    });
    credentialDraft = credential('Nacos API 凭据', secret);
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.host.trim()
      ? {}
      : {
          host: state.host.trim(),
          port: Number(state.port),
          scheme: state.scheme,
          context_path: state.contextPath,
          timeout_seconds: Number(state.timeoutSeconds)
        },
    credentialDraft
  );
}
