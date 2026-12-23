import type { Resource, ResourceSchema } from './api';
import { iconGlyph } from './icons';

type ResourceShape = {
  kind: string;
  form?: string;
  config?: Record<string, unknown>;
};

export const endpointResourceKinds = [
  'Kubernetes',
  'Nacos',
  'Prometheus',
  'Loki',
  'Tempo',
  'Jaeger',
  'Skywalking',
  'Alertmanager',
  'PostgreSQL',
  'Oracle',
  'RabbitMQ',
  'RocketMQ',
  'NATS',
  'MinIO',
  'MySQL',
  'Redis',
  'Kafka'
] as const;

// Resource kinds with diagnostic context providers. Keep this list aligned with
// the connector and MCP engine providers so Expert domain suggestions are usable.
export const resourceDomainKinds = [
  'Host',
  'Docker',
  'Kubernetes',
  'Nacos',
  'Repository',
  'Prometheus',
  'Loki',
  'Tempo',
  'Jaeger',
  'Skywalking',
  'Alertmanager',
  'PostgreSQL',
  'MySQL',
  'Oracle',
  'OceanBase',
  'Redis',
  'Kafka',
  'RocketMQ',
  'RabbitMQ',
  'NATS',
  'Elasticsearch',
  'MinIO'
] as const;

export function resourceSupportsEndpointTimeout(kind: string) {
  return (endpointResourceKinds as readonly string[]).includes(kind);
}

export function resourceHasConnector(resource: Resource) {
  if (resource.kind === 'MCP') return true;
  if (resource.kind === 'Repository')
    return String(resource.form ?? '').toLowerCase() === 'bundle';
  if (String(resource.form ?? '').toLowerCase() === 'agent')
    return Boolean(resource.agent_ref);
  return [
    'Host',
    'Docker',
    'Kubernetes',
    'Nacos',
    'Prometheus',
    'Loki',
    'Tempo',
    'Jaeger',
    'Skywalking',
    'Alertmanager',
    'PostgreSQL',
    'Oracle',
    'OceanBase',
    'RabbitMQ',
    'RocketMQ',
    'NATS',
    'MinIO',
    'MySQL',
    'MongoDB',
    'Redis',
    'TongRDS',
    'Kafka'
  ].includes(resource.kind);
}

export function resourceSchemaName(kind: string, schemas: ResourceSchema[]) {
  const schema = schemas.find((item) => item.kind === kind);
  return schema?.name || schema?.kind || kind;
}

export function resourceIcon(kind: string, schemas: ResourceSchema[]) {
  return iconGlyph(schemas.find((item) => item.kind === kind)?.icon);
}

export function brandNameFor(resource: ResourceShape) {
  const normalizedNames: Record<string, string> = {
    artifact: 'Artifact Hub',
    repository: 'Git',
    host: 'LinuxServer',
    mcp: 'Model Context Protocol',
    redis: 'Redis',
    oracle: 'Oracle',
    oceanbase: 'OceanBase',
    kafka: 'Kafka',
    apachekafka: 'Kafka',
    rocketmq: 'RocketMQ',
    apacherocketmq: 'RocketMQ',
    rabbitmq: 'RabbitMQ',
    nats: 'NATS',
    elastic: 'Elastic',
    elasticsearch: 'ElasticSearch',
    elasticstack: 'Elastic',
    datadog: 'Datadog',
    jaeger: 'Jaeger',
    loki: 'Loki',
    grafanaloki: 'Loki',
    tempo: 'Tempo',
    grafanatempos: 'Tempo',
    skywalking: 'Skywalking',
    nginx: 'Nginx',
    tongrds: 'TongRDS',
    tonghttpserver: 'TongHttpServer',
    postgresql: 'PostgreSQL',
    postgres: 'PostgreSQL',
    mysql: 'MySQL',
    docker: 'Docker',
    kubernetes: 'Kubernetes',
    kubernetescluster: 'Kubernetes',
    k8s: 'Kubernetes',
    git: 'Git',
    github: 'GitHub',
    gitlab: 'GitLab',
    helm: 'Helm',
    prometheus: 'Prometheus',
    grafana: 'Grafana',
    minio: 'MinIO',
    mongodb: 'MongoDB',
    gitea: 'Gitea',
    bitbucket: 'Bitbucket',
    harbor: 'Harbor'
  };
  const candidates = [
    resource.form,
    resource.config?.form,
    resource.config?.provider,
    resource.config?.provider_type,
    resource.kind
  ];
  for (const candidate of candidates) {
    const normalized = String(candidate ?? '')
      .toLowerCase()
      .replace(/[^a-z0-9]/g, '');
    const brand = normalizedNames[normalized];
    if (brand) return brand;
  }
  return '';
}
