import type {
  ConnectorCapability,
  Resource,
  ResourceSchema
} from '../../lib/api';
export { brandNameFor } from '../../lib/resources';

export function relativeConnectionTime(value: string, now = Date.now()) {
  const timestamp = Date.parse(value);
  if (!Number.isFinite(timestamp)) return '未测试';
  const elapsed = Math.max(now - timestamp, 0);
  const minute = 60 * 1000;
  const hour = 60 * minute;
  const day = 24 * hour;
  const week = 7 * day;
  const month = 30 * day;
  const year = 365 * day;
  if (elapsed < minute) return '刚刚';
  if (elapsed < hour) return `${Math.floor(elapsed / minute)} 分前`;
  if (elapsed < day) return `${Math.floor(elapsed / hour)} 时前`;
  if (elapsed < week) return `${Math.floor(elapsed / day)} 天前`;
  if (elapsed < month) return `${Math.floor(elapsed / week)} 周前`;
  if (elapsed < year) return `${Math.floor(elapsed / month)} 月前`;
  return `${Math.floor(elapsed / year)} 年前`;
}

export const resourceCategoryOptions: Record<string, string[]> = {
  全部: [],
  Artifact: ['Generic', 'Docker', 'Helm'],
  Repository: ['Git', 'Bundle'],
  KnowledgeBase: ['Direct', 'Agent'],
  Host: ['Direct', 'Agent'],
  Docker: ['Direct', 'Agent'],
  Kubernetes: ['Direct', 'Agent'],
  Nacos: ['Direct', 'Agent'],
  Nginx: ['Direct', 'Agent'],
  TongHttpServer: ['Direct', 'Agent'],
  PostgreSQL: ['Direct', 'Agent'],
  Oracle: ['Direct', 'Agent'],
  MySQL: ['Direct', 'Agent'],
  OceanBase: ['Direct', 'Agent'],
  MongoDB: ['Direct', 'Agent'],
  Redis: ['Direct', 'Agent'],
  TongRDS: ['Direct', 'Agent'],
  Kafka: ['Direct', 'Agent'],
  RocketMQ: ['Direct', 'Agent'],
  RabbitMQ: ['Direct', 'Agent'],
  NATS: ['Direct', 'Agent'],
  ElasticSearch: ['Direct', 'Agent'],
  MinIO: ['Direct', 'Agent'],
  MCP: ['StreamHTTP', 'SSE'],
  Prometheus: ['Direct', 'Agent'],
  Loki: ['Direct', 'Agent'],
  Tempo: ['Direct', 'Agent'],
  Jaeger: ['Direct', 'Agent'],
  Skywalking: ['Direct', 'Agent'],
  Alertmanager: ['Direct', 'Agent']
};

export const resourceCatalogDomains: Record<string, string> = {
  Artifact: '物料仓',
  Repository: '物料仓',
  KnowledgeBase: '物料仓',
  Host: '运行时',
  Docker: '运行时',
  Kubernetes: '运行时',
  Nacos: '微服务',
  Nginx: '微服务',
  TongHttpServer: '微服务',
  PostgreSQL: '数据库',
  MySQL: '数据库',
  Oracle: '数据库',
  OceanBase: '数据库',
  MongoDB: '数据库',
  Redis: '数据库',
  Kafka: '微服务',
  RocketMQ: '微服务',
  RabbitMQ: '微服务',
  NATS: '微服务',
  TongRDS: '数据库',
  ElasticSearch: '数据库',
  MinIO: '存储池',
  MCP: '大模型',
  Prometheus: '可观测',
  Loki: '可观测',
  Tempo: '可观测',
  Jaeger: '可观测',
  Skywalking: '可观测',
  Alertmanager: '可观测'
};

export const resourceCatalogDomainOrder = [
  '运行时',
  '大模型',
  '物料仓',
  '数据库',
  '存储池',
  '微服务',
  '可观测'
];

export const resourceCatalogTags: Record<string, string[]> = {
  Artifact: ['制品库'],
  Repository: ['代码库'],
  KnowledgeBase: ['知识库'],
  Host: ['运行时'],
  Docker: ['运行时'],
  Kubernetes: ['运行时'],
  Nacos: ['注册配置'],
  Nginx: ['前端代理'],
  TongHttpServer: ['前端代理'],
  PostgreSQL: ['关系库'],
  Oracle: ['关系库'],
  MySQL: ['关系库'],
  OceanBase: ['关系库'],
  MongoDB: ['文档库'],
  TongRDS: ['键值库'],
  Redis: ['键值库'],
  Kafka: ['消息队列'],
  RocketMQ: ['消息队列'],
  RabbitMQ: ['消息队列'],
  NATS: ['消息队列'],
  ElasticSearch: ['检索库'],
  Elasticsearch: ['检索库'],
  MinIO: ['对象存储'],
  MCP: ['模型工具'],
  Prometheus: ['指标度量'],
  Loki: ['日志检索'],
  Tempo: ['链路追踪'],
  Jaeger: ['链路追踪'],
  Skywalking: ['链路追踪'],
  Alertmanager: ['事件管理']
};

export function resourceCatalogTagsFor(resource: ResourceShape | string) {
  const kind = typeof resource === 'string' ? resource : resource.kind;
  const category = resourceCategoryFor(
    typeof resource === 'string' ? { kind: resource } : resource
  );
  return resourceCatalogTags[kind] ?? resourceCatalogTags[category] ?? [];
}

export const resourceCatalogTagOptions = [
  ...new Set(Object.values(resourceCatalogTags).flat())
];

export function resourceCatalogTagClass(tag: string) {
  const classes: Record<string, string> = {
    制品库: 'artifact',
    代码库: 'code',
    知识库: 'knowledge',
    运行时: 'runtime',
    注册配置: 'registry',
    前端代理: 'gateway',
    关系库: 'database',
    键值库: 'kv',
    消息队列: 'message',
    文档库: 'document',
    检索库: 'search',
    对象存储: 'storage',
    模型工具: 'ai',
    指标度量: 'metric',
    日志检索: 'log',
    链路追踪: 'trace',
    事件管理: 'event'
  };
  return classes[tag] ?? 'default';
}

type ResourceShape = {
  kind: string;
  subtype?: string;
  config?: Record<string, unknown>;
};

export function resourceDomainFor(resource: ResourceShape | string) {
  const kind = typeof resource === 'string' ? resource : resource.kind;
  const category = resourceCategoryFor(
    typeof resource === 'string' ? { kind: resource } : resource
  );
  return (
    resourceCatalogDomains[kind] ?? resourceCatalogDomains[category] ?? '其他类'
  );
}

export function connectorCapabilityName(capability: ConnectorCapability) {
  const names: Record<ConnectorCapability, string> = {
    kubernetes_read: '读取 Kubernetes',
    host_info: '读取主机信息',
    host_metrics: '读取主机指标',
    host_processes: '读取主机进程',
    host_file_logs: '读取主机文件日志',
    host_health: '检查主机健康',
    query_metrics: '查询指标',
    query_logs: '查询日志',
    query_traces: '查询链路',
    get_events: '读取事件'
  };
  return names[capability] ?? capability;
}

export function resourceCategoryFor(resource: ResourceShape) {
  return resource.kind === 'Elasticsearch' ? 'ElasticSearch' : resource.kind;
}

export function resourceSubtypeFor(resource: ResourceShape) {
  const fallback: Record<string, string> = {
    Artifact: 'Generic',
    Kubernetes: 'Direct',
    Nacos: 'Direct',
    Nginx: 'Direct',
    TongHttpServer: 'Direct',
    MongoDB: 'Direct',
    ElasticSearch: 'Direct',
    Host: 'Direct',
    Docker: 'Direct',
    Redis: 'Direct',
    Kafka: 'Direct',
    RocketMQ: 'Direct',
    Elasticsearch: 'Direct',
    RabbitMQ: 'Direct',
    NATS: 'Direct',
    MinIO: 'Direct',
    TongRDS: 'Direct',
    OceanBase: 'Direct',
    Oracle: 'Direct',
    MySQL: 'Direct',
    PostgreSQL: 'Direct',
    Repository: 'Git',
    MCP: 'StreamHTTP',
    Prometheus: 'Direct',
    Loki: 'Direct',
    Tempo: 'Direct',
    Jaeger: 'Direct',
    Skywalking: 'Direct',
    Alertmanager: 'Direct'
  };
  const explicit = String(resource.subtype || resource.config?.subtype || '');
  if (
    [
      'Host',
      'KnowledgeBase',
      'Docker',
      'Kubernetes',
      'Nacos',
      'Nginx',
      'TongHttpServer',
      'MongoDB',
      'Redis',
      'TongRDS',
      'Kafka',
      'RocketMQ',
      'RabbitMQ',
      'NATS',
      'Elasticsearch',
      'ElasticSearch',
      'OceanBase',
      'Oracle',
      'MySQL',
      'PostgreSQL',
      'MinIO',
      'Prometheus',
      'Loki',
      'Tempo',
      'Jaeger',
      'Skywalking',
      'Alertmanager'
    ].includes(resource.kind)
  )
    return explicit || 'Direct';
  return String(
    explicit ||
      resource.config?.provider ||
      fallback[resource.kind] ||
      resource.kind
  );
}

export function resourceSubtypeOptionsFor(resource: Resource) {
  const current = resourceSubtypeFor(resource);
  const options = resourceCategoryOptions[resourceCategoryFor(resource)] ?? [];
  return options.includes(current) ? options : [current, ...options];
}

export function resourceCategoryIcon(category: string) {
  const icons: Record<string, string> = {
    全部: 'lucide:Circle',
    Artifact: 'iconify:simple-icons:artifacthub',
    Repository: 'iconify:simple-icons:git',
    KnowledgeBase: 'lucide:BookOpen',
    Nacos: 'lucide:Infinity',
    Host: 'lucide:Server',
    Docker: 'iconify:simple-icons:docker',
    Kubernetes: 'iconify:simple-icons:kubernetes',
    Redis: 'iconify:simple-icons:redis',
    TongRDS: 'iconify:brand:circle-letter-r',
    Kafka: 'iconify:simple-icons:apache-kafka',
    RocketMQ: 'iconify:simple-icons:apache',
    RabbitMQ: 'iconify:simple-icons:rabbitmq',
    NATS: 'iconify:simple-icons:natsdotio',
    Elasticsearch: 'iconify:simple-icons:elasticsearch',
    ElasticSearch: 'iconify:simple-icons:elasticsearch',
    MongoDB: 'iconify:simple-icons:mongodb',
    OceanBase: 'iconify:brand:oceanbase',
    Oracle: 'iconify:brand:oracle',
    MySQL: 'iconify:simple-icons:mysql',
    PostgreSQL: 'iconify:simple-icons:postgresql',
    MinIO: 'iconify:simple-icons:minio',
    MCP: 'iconify:simple-icons:modelcontextprotocol',
    Prometheus: 'iconify:simple-icons:prometheus',
    Loki: 'iconify:brand:loki',
    Tempo: 'iconify:brand:tempo',
    Jaeger: 'iconify:simple-icons:jaeger',
    Skywalking: 'iconify:simple-icons:apache',
    Alertmanager: 'lucide:Siren',
    Nginx: 'iconify:simple-icons:nginx',
    TongHttpServer: 'iconify:brand:circle-letter-t'
  };
  return icons[category] ?? 'lucide:Circle';
}

export function resourceSchemaForSelection(
  schemas: ResourceSchema[],
  category: string,
  subtype: string
) {
  return (
    schemas.find(
      (schema) =>
        resourceCategoryFor(schema) === category &&
        resourceSubtypeFor(schema) === subtype
    ) ??
    schemas.find((schema) => resourceCategoryFor(schema) === category) ??
    schemas[0] ??
    null
  );
}

export function resourceEndpointFor(resource: ResourceShape) {
  if (resource.kind === 'Repository') {
    return (
      String(resource.config?.endpoint ?? '').trim() ||
      String(resource.config?.url ?? '').trim() ||
      '未设置仓库地址'
    );
  }
  if (resource.kind === 'PostgreSQL') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 5432);
    const database = String(resource.config?.database ?? '').trim();
    return host ? `${host}:${port}/${database}` : '未设置 PostgreSQL 地址';
  }
  if (resource.kind === 'MySQL') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 3306);
    const database = String(resource.config?.database ?? '').trim();
    return host ? `${host}:${port}/${database}` : '未设置 MySQL 地址';
  }
  if (resource.kind === 'Oracle') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 1521);
    const service = String(
      resource.config?.service_name ?? resource.config?.sid ?? ''
    ).trim();
    return host
      ? `${host}:${port}/${service || '未设置服务'}`
      : '未设置 Oracle 地址';
  }
  if (resource.kind === 'OceanBase') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 2883);
    const isOracleMode =
      String(resource.config?.mode ?? 'mysql').toLowerCase() === 'oracle';
    const database = String(
      isOracleMode
        ? (resource.config?.service_name ?? '')
        : (resource.config?.database ?? '')
    ).trim();
    return host
      ? `${host}:${port}/${database || (isOracleMode ? '未设置服务' : '未设置数据库')}`
      : '未设置 OceanBase 地址';
  }
  if (resource.kind === 'RabbitMQ') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    return (
      String(resource.config?.url ?? '').trim() ||
      '未设置 RabbitMQ Management API'
    );
  }
  if (resource.kind === 'NATS') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    return String(resource.config?.url ?? '').trim() || '未设置 NATS 地址';
  }
  if (resource.kind === 'MinIO') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const endpoint = String(resource.config?.endpoint ?? '').trim();
    return endpoint || '未设置 MinIO Endpoint';
  }
  if (resource.kind === 'Redis') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 6379);
    const database = Number(resource.config?.database ?? 0);
    return host ? `${host}:${port}/db${database}` : '未设置 Redis 地址';
  }
  if (resource.kind === 'Nacos') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const scheme = String(resource.config?.scheme ?? 'http');
    const port = Number(resource.config?.port ?? 8848);
    const path = String(resource.config?.context_path ?? '/nacos').replace(
      /\/$/,
      ''
    );
    return host ? `${scheme}://${host}:${port}${path}` : '未设置 Nacos 地址';
  }
  if (resource.kind === 'Kafka') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const brokers = Array.isArray(resource.config?.brokers)
      ? resource.config.brokers.map(String).filter(Boolean)
      : [];
    return brokers.length ? brokers.join(', ') : '未设置 Kafka Broker';
  }
  if (resource.kind === 'RocketMQ') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const nameservers = Array.isArray(resource.config?.namesrv_addrs)
      ? resource.config.namesrv_addrs.map(String).filter(Boolean)
      : [];
    return nameservers.length
      ? nameservers.join(', ')
      : '未设置 RocketMQ NameServer';
  }
  if (resource.kind === 'MongoDB') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 27017);
    const database = String(resource.config?.database ?? '').trim();
    return host
      ? `${host}:${port}/${database || '未设置数据库'}`
      : '未设置 MongoDB 地址';
  }
  if (resource.kind === 'Elasticsearch' || resource.kind === 'ElasticSearch') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    return (
      String(resource.config?.url ?? '').trim() || '未设置 Elasticsearch URL'
    );
  }
  if (resource.kind === 'Host') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    if (!host) return '本机 Linux';
    const normalizedHost =
      host.includes(':') && !host.startsWith('[') ? `[${host}]` : host;
    const port = Number(resource.config?.port ?? 22);
    const suffix =
      Number.isFinite(port) && port > 0 && port !== 22 ? `:${port}` : '';
    return `ssh://${normalizedHost}${suffix}`;
  }
  if (resource.kind === 'Docker') {
    const mode = String(resource.subtype ?? '').toLowerCase();
    if (mode === 'agent') return 'MCP 代理';
    return String(resource.config?.host ?? '本机默认 Unix Socket');
  }
  if (resource.kind === 'Kubernetes') {
    if (String(resource.subtype ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const mode = String(
      resource.config?.connection_mode ??
        (resource.config?.server ? 'endpoint' : 'kubeconfig')
    ).toLowerCase();
    if (mode === 'kubeconfig') return '由 kubeconfig 提供 API Server';
    return (
      String(resource.config?.server ?? '').trim() ||
      '未设置 Kubernetes API Server'
    );
  }
  return String(
    resource.config?.url ??
      resource.config?.endpoint ??
      resource.config?.host ??
      '未设置端点'
  );
}
