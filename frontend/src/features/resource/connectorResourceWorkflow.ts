import type {
  KafkaState,
  RocketMQState,
  ElasticsearchState,
  RabbitMQState,
  NATSState,
  MinIOState,
  RedisState,
  NacosState,
  ObservabilityState
} from './resourceDrafts';
import type { ResourceSecret } from './resourceActions';
import {
  dockerTLSValueForSave,
  elasticsearchURLSupportsTLS,
  httpAddressSupportsTLS,
  minioEndpointSupportsTLS,
  normalizeHTTPAddress,
  nacosServiceAddressSupportsTLS,
  parseRocketMQNameServers,
  rabbitMQURLSupportsTLS
} from './resourceWorkflow';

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
    form: agent ? 'Agent' : 'Direct',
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
  if (
    state.username.trim() ||
    state.password ||
    state.caBase64.trim() ||
    state.certBase64.trim() ||
    state.keyBase64.trim()
  ) {
    const secret = JSON.stringify({
      username: state.username.trim(),
      password: state.password,
      ...(state.caBase64.trim()
        ? { tls_ca: dockerTLSValueForSave(state.caBase64) }
        : {}),
      ...(state.certBase64.trim()
        ? { tls_cert: dockerTLSValueForSave(state.certBase64) }
        : {}),
      ...(state.keyBase64.trim()
        ? { tls_key: dockerTLSValueForSave(state.keyBase64) }
        : {})
    });
    credentialDraft = credential('Kafka 凭据与 TLS 配置', secret);
  }
  const brokers = state.brokers
    .split(/[\s,]+/)
    .map((v) => v.trim())
    .filter(Boolean);

  return connectionBody(
    state,
    state.accessMode === 'agent' && brokers.length === 0
      ? {}
      : {
          brokers,
          tls_server_name: state.tlsServerName.trim(),
          tls_insecure: state.skipTLSVerify,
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
  const tlsEnabled = elasticsearchURLSupportsTLS(state.url);
  let credentialDraft: ResourceSecret | undefined;
  const credentials: Record<string, string> = {
    username: state.username.trim(),
    password: state.password
  };
  if (tlsEnabled) {
    Object.assign(credentials, {
      tls_ca: state.caBase64.trim()
        ? dockerTLSValueForSave(state.caBase64)
        : '',
      tls_cert: state.certBase64.trim()
        ? dockerTLSValueForSave(state.certBase64)
        : '',
      tls_key: state.keyBase64.trim()
        ? dockerTLSValueForSave(state.keyBase64)
        : ''
    });
  }
  if (Object.values(credentials).some((value) => value.trim())) {
    const secret = JSON.stringify(credentials);
    credentialDraft = credential('Elasticsearch API 与 TLS 凭据', secret);
  }

  const config = {
    url: normalizeHTTPAddress(state.url),
    timeout_seconds: Number(state.timeoutSeconds),
    ...(tlsEnabled ? { tls_insecure: state.skipTLSVerify } : {})
  };
  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.url.trim() ? {} : config,
    credentialDraft
  );
}

export function rabbitMQBody(state: RabbitMQState) {
  const tlsEnabled = rabbitMQURLSupportsTLS(state.url);
  let credentialDraft: ResourceSecret | undefined;
  const credentials: Record<string, string> = {
    username: state.username.trim(),
    password: state.password
  };
  if (tlsEnabled) {
    Object.assign(credentials, {
      tls_ca: state.caBase64.trim()
        ? dockerTLSValueForSave(state.caBase64)
        : '',
      tls_cert: state.certBase64.trim()
        ? dockerTLSValueForSave(state.certBase64)
        : '',
      tls_key: state.keyBase64.trim()
        ? dockerTLSValueForSave(state.keyBase64)
        : ''
    });
  }
  if (Object.values(credentials).some((value) => value.trim())) {
    const secret = JSON.stringify(credentials);
    credentialDraft = credential('RabbitMQ Management API 与 TLS 凭据', secret);
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.url.trim()
      ? {}
      : {
          url: normalizeHTTPAddress(state.url),
          timeout_seconds: Number(state.timeoutSeconds),
          ...(tlsEnabled ? { tls_insecure: state.skipTLSVerify } : {})
        },
    credentialDraft
  );
}

export function natsBody(state: NATSState) {
  const credentials: Record<string, string> = {
    username: state.username.trim(),
    password: state.password,
    token: state.token
  };
  Object.assign(credentials, {
    tls_ca: state.caBase64.trim() ? dockerTLSValueForSave(state.caBase64) : '',
    tls_cert: state.certBase64.trim()
      ? dockerTLSValueForSave(state.certBase64)
      : '',
    tls_key: state.keyBase64.trim()
      ? dockerTLSValueForSave(state.keyBase64)
      : ''
  });
  let credentialDraft: ResourceSecret | undefined;
  if (Object.values(credentials).some((value) => value.trim())) {
    credentialDraft = credential(
      'NATS 与 TLS 凭据',
      JSON.stringify(credentials)
    );
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.url.trim()
      ? {}
      : {
          url: state.url.trim(),
          monitoring_url: normalizeHTTPAddress(state.monitoringURL),
          tls_insecure: state.skipTLSVerify,
          timeout_seconds: Number(state.timeoutSeconds)
        },
    credentialDraft
  );
}

export function minIOBody(state: MinIOState) {
  let credentialDraft: ResourceSecret | undefined;
  const tlsEnabled = minioEndpointSupportsTLS(state.endpoint);
  if (
    state.accessKey.trim() ||
    state.secretKey ||
    state.sessionToken ||
    (tlsEnabled &&
      (state.skipTLSVerify ||
        state.caBase64.trim() ||
        state.certBase64.trim() ||
        state.keyBase64.trim()))
  ) {
    const secret = JSON.stringify({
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
    });
    credentialDraft = credential('MinIO S3 与 TLS 凭据', secret);
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.endpoint.trim()
      ? {}
      : {
          endpoint: normalizeHTTPAddress(state.endpoint),
          region: state.region.trim(),
          secure:
            tlsEnabled ||
            (!/^[a-z][a-z0-9+.-]*:\/\//i.test(state.endpoint.trim()) &&
              state.secure),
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
  if (
    state.username.trim() ||
    state.password ||
    state.accessToken ||
    (nacosServiceAddressSupportsTLS(state.host) &&
      (state.caBase64.trim() ||
        state.certBase64.trim() ||
        state.keyBase64.trim()))
  ) {
    const secret = JSON.stringify({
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
    });
    credentialDraft = credential('Nacos API 凭据', secret);
  }

  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.host.trim()
      ? {}
      : {
          host: normalizeHTTPAddress(state.host),
          port: Number(state.port),
          ...(nacosServiceAddressSupportsTLS(state.host)
            ? { tls_insecure: state.skipTLSVerify }
            : {}),
          timeout_seconds: Number(state.timeoutSeconds)
        },
    credentialDraft
  );
}

export function observabilityBody(
  state: ObservabilityState,
  kind: string
) {
  const tlsEnabled = httpAddressSupportsTLS(state.url);
  const credentials: Record<string, string> = {
    username: state.username.trim(),
    password: state.password,
    token: state.accessToken.trim()
  };
  if (tlsEnabled) {
    Object.assign(credentials, {
      tls_ca: state.caBase64.trim()
        ? dockerTLSValueForSave(state.caBase64)
        : '',
      tls_cert: state.certBase64.trim()
        ? dockerTLSValueForSave(state.certBase64)
        : '',
      tls_key: state.keyBase64.trim()
        ? dockerTLSValueForSave(state.keyBase64)
        : ''
    });
  }
  let credentialDraft: ResourceSecret | undefined;
  if (Object.values(credentials).some((value) => value.trim())) {
    credentialDraft = credential(
      `${kind} API 与 TLS 凭据`,
      JSON.stringify(credentials)
    );
  }
  const config = {
    url: normalizeHTTPAddress(state.url),
    timeout_seconds: Number(state.timeoutSeconds),
    ...(kind === 'Loki' && state.tenantId.trim()
      ? { tenant_id: state.tenantId.trim() }
      : {}),
    ...(tlsEnabled ? { tls_insecure: state.skipTLSVerify } : {})
  };
  return connectionBody(
    state,
    state.accessMode === 'agent' && !state.url.trim() ? {} : config,
    credentialDraft
  );
}
