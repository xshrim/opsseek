import { describe, expect, it } from 'vitest';
import * as drafts from './resourceDrafts';
import * as bodies from './connectorResourceWorkflow';

describe('connector form submission', () => {
  it('leaves saved credentials intact when no new secret was entered', () => {
    for (const body of [
      bodies.kafkaBody(drafts.createKafkaState()),
      bodies.rocketMQBody(drafts.createRocketMQState()),
      bodies.elasticsearchBody(drafts.createElasticsearchState()),
      bodies.rabbitMQBody(drafts.createRabbitMQState()),
      bodies.natsBody(drafts.createNATSState()),
      bodies.minIOBody(drafts.createMinIOState()),
      bodies.redisBody(drafts.createRedisState(), 'Redis'),
      bodies.nacosBody(drafts.createNacosState()),
      bodies.observabilityBody(drafts.createObservabilityState(), 'Prometheus')
    ])
      expect(body).not.toHaveProperty('credential');
  });

  it('stores observability authentication and TLS material separately', () => {
    const draft = drafts.createObservabilityState();
    draft.url = 'https://loki.example.test';
    draft.tenantId = 'tenant-a';
    draft.accessToken = 'access-token';
    draft.username = 'operator';
    draft.password = 'secret';
    draft.caBase64 = 'Y2E=';
    draft.skipTLSVerify = true;

    const body = bodies.observabilityBody(draft, 'Loki');

    expect(body.config).toEqual({
      url: 'https://loki.example.test',
      timeout_seconds: 10,
      tenant_id: 'tenant-a',
      tls_insecure: true
    });
    expect(JSON.parse(body.credential!.secret)).toEqual({
      username: 'operator',
      password: 'secret',
      token: 'access-token',
      tls_ca: 'Y2E=',
      tls_cert: '',
      tls_key: ''
    });
  });
  it('separates Kafka secrets from the direct connection configuration', () => {
    const draft = drafts.createKafkaState();
    draft.brokers = 'kafka1:9092 kafka2:9092, kafka3:9092';
    draft.username = 'operator';
    draft.password = 'credential-value';
    draft.tlsServerName = 'kafka.example.test';
    draft.caBase64 = 'Y2E=';
    draft.skipTLSVerify = true;
    const body = bodies.kafkaBody(draft);
    expect(body.form).toBe('Direct');
    expect(body.config.brokers).toEqual([
      'kafka1:9092',
      'kafka2:9092',
      'kafka3:9092'
    ]);
    expect(body.config).toMatchObject({
      tls_server_name: 'kafka.example.test',
      tls_insecure: true
    });
    expect(JSON.stringify(body.config)).not.toContain(draft.password);
    expect(JSON.parse(body.credential!.secret)).toEqual({
      username: 'operator',
      password: draft.password,
      tls_ca: 'Y2E='
    });
  });
  it('uses agent defaults for TongRDS without an override', () => {
    const draft = drafts.createRedisState();
    draft.accessMode = 'agent';
    draft.mcpResourceId = 'mcp-1';
    draft.host = '';
    expect(bodies.redisBody(draft, 'TongRDS')).toEqual({
      form: 'Agent',
      agent_ref: 'mcp-1',
      config: {}
    });
  });

  it('keeps Elasticsearch TLS material in the encrypted credential for HTTPS', () => {
    const draft = drafts.createElasticsearchState();
    draft.url = 'https://search.example.test:9200/';
    draft.username = 'operator';
    draft.password = 'secret';
    draft.caBase64 = 'Y2E=';
    draft.certBase64 = 'Y2VydA==';
    draft.keyBase64 = 'a2V5';
    draft.skipTLSVerify = true;

    const body = bodies.elasticsearchBody(draft);

    expect(body.config).toEqual({
      url: 'https://search.example.test:9200/',
      timeout_seconds: 10,
      tls_insecure: true
    });
    expect(JSON.parse(body.credential!.secret)).toEqual({
      username: 'operator',
      password: 'secret',
      tls_ca: 'Y2E=',
      tls_cert: 'Y2VydA==',
      tls_key: 'a2V5'
    });
  });

  it('uses the Nacos service address and keeps HTTPS TLS material encrypted', () => {
    const draft = drafts.createNacosState();
    draft.host = 'https://nacos.example.test/nacos';
    draft.caBase64 = 'Y2E=';
    draft.certBase64 = 'Y2VydA==';
    draft.keyBase64 = 'a2V5';
    draft.skipTLSVerify = true;

    const body = bodies.nacosBody(draft);

    expect(body.config).toEqual({
      host: 'https://nacos.example.test/nacos',
      tls_insecure: true,
      timeout_seconds: 10
    });
    expect(JSON.parse(body.credential!.secret)).toEqual({
      username: '',
      password: '',
      access_token: '',
      tls_ca: 'Y2E=',
      tls_cert: 'Y2VydA==',
      tls_key: 'a2V5'
    });
  });

  it('keeps NATS TLS material in the encrypted credential', () => {
    const draft = drafts.createNATSState();
    draft.url = 'tls://nats.example.test:4222';
    draft.monitoringURL = 'http://nats.example.test:8222';
    draft.username = 'operator';
    draft.password = 'secret';
    draft.token = 'token-value';
    draft.caBase64 = 'Y2E=';
    draft.certBase64 = 'Y2VydA==';
    draft.keyBase64 = 'a2V5';
    draft.skipTLSVerify = true;

    const body = bodies.natsBody(draft);

    expect(body.config).toEqual({
      url: 'tls://nats.example.test:4222',
      monitoring_url: 'http://nats.example.test:8222',
      tls_insecure: true,
      timeout_seconds: 10
    });
    expect(JSON.parse(body.credential!.secret)).toEqual({
      username: 'operator',
      password: 'secret',
      token: 'token-value',
      tls_ca: 'Y2E=',
      tls_cert: 'Y2VydA==',
      tls_key: 'a2V5'
    });
  });

  it('does not persist Elasticsearch TLS settings for an HTTP URL', () => {
    const draft = drafts.createElasticsearchState();
    draft.url = 'http://search.example.test:9200';
    draft.caBase64 = 'Y2E=';
    draft.certBase64 = 'Y2VydA==';
    draft.keyBase64 = 'a2V5';
    draft.skipTLSVerify = true;

    const body = bodies.elasticsearchBody(draft);

    expect(body.config).toEqual({
      url: 'http://search.example.test:9200',
      timeout_seconds: 10
    });
    expect(body).not.toHaveProperty('credential');
  });

  it('defaults HTTP connector addresses without a scheme', () => {
    const draft = drafts.createElasticsearchState();
    draft.url = 'search.example.test:9200';
    expect(bodies.elasticsearchBody(draft).config).toMatchObject({
      url: 'http://search.example.test:9200'
    });
  });

  it('keeps MinIO TLS material in the encrypted credential for HTTPS', () => {
    const draft = drafts.createMinIOState();
    draft.endpoint = 'https://minio.example.test:9000';
    draft.caBase64 = 'Y2E=';
    draft.certBase64 = 'Y2VydA==';
    draft.keyBase64 = 'a2V5';
    draft.skipTLSVerify = true;

    const body = bodies.minIOBody(draft);

    expect(body.config).toEqual({
      endpoint: 'https://minio.example.test:9000',
      region: '',
      tls_insecure: true,
      timeout_seconds: 10
    });
    expect(JSON.parse(body.credential!.secret)).toEqual({
      access_key: '',
      secret_key: '',
      session_token: '',
      tls_ca: 'Y2E=',
      tls_cert: 'Y2VydA==',
      tls_key: 'a2V5'
    });
  });

  it('does not persist MinIO TLS material for an HTTP endpoint', () => {
    const draft = drafts.createMinIOState();
    draft.endpoint = 'http://minio.example.test:9000';
    draft.caBase64 = 'Y2E=';
    draft.skipTLSVerify = true;

    const body = bodies.minIOBody(draft);

    expect(body.config).not.toHaveProperty('secure');
    expect(body.config).not.toHaveProperty('tls_insecure');
    expect(body).not.toHaveProperty('credential');
  });
});
