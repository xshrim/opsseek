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

function category(
  domain: string,
  tag: string,
  icon: string,
  forms = ['Direct', 'Agent']
) {
  return { domain, tag, icon, forms };
}
const categories: Record<string, ReturnType<typeof category>> = {
  Artifact: category('物料仓', '制品库', 'iconify:simple-icons:artifacthub', [
    'Generic',
    'Docker',
    'Helm'
  ]),
  Repository: category('物料仓', '代码库', 'iconify:simple-icons:git', [
    'Git',
    'Bundle'
  ]),
  KnowledgeBase: category('物料仓', '知识库', 'lucide:BookOpen'),
  Host: category('运行时', '运行时', 'lucide:Server'),
  Docker: category('运行时', '运行时', 'iconify:simple-icons:docker'),
  Kubernetes: category('运行时', '运行时', 'iconify:simple-icons:kubernetes'),
  Nacos: category('微服务', '注册配置', 'lucide:Infinity'),
  Nginx: category('微服务', '前端代理', 'iconify:simple-icons:nginx'),
  TongHttpServer: category(
    '微服务',
    '前端代理',
    'iconify:brand:circle-letter-t'
  ),
  PostgreSQL: category('数据库', '关系库', 'iconify:simple-icons:postgresql'),
  Oracle: category('数据库', '关系库', 'iconify:brand:oracle'),
  MySQL: category('数据库', '关系库', 'iconify:simple-icons:mysql'),
  OceanBase: category('数据库', '关系库', 'iconify:brand:oceanbase'),
  MongoDB: category('数据库', '文档库', 'iconify:simple-icons:mongodb'),
  Redis: category('数据库', '键值库', 'iconify:simple-icons:redis'),
  TongRDS: category('数据库', '键值库', 'iconify:brand:circle-letter-r'),
  Kafka: category('微服务', '消息队列', 'iconify:simple-icons:apache-kafka'),
  RocketMQ: category('微服务', '消息队列', 'iconify:simple-icons:apache'),
  RabbitMQ: category('微服务', '消息队列', 'iconify:simple-icons:rabbitmq'),
  NATS: category('微服务', '消息队列', 'iconify:simple-icons:natsdotio'),
  ElasticSearch: category(
    '数据库',
    '检索库',
    'iconify:simple-icons:elasticsearch'
  ),
  MinIO: category('存储池', '对象存储', 'iconify:simple-icons:minio'),
  MCP: category(
    '大模型',
    '模型工具',
    'iconify:simple-icons:modelcontextprotocol',
    ['StreamHTTP', 'SSE']
  ),
  Prometheus: category('可观测', '指标度量', 'iconify:simple-icons:prometheus'),
  Loki: category('可观测', '日志检索', 'iconify:brand:loki'),
  Tempo: category('可观测', '链路追踪', 'iconify:brand:tempo'),
  Jaeger: category('可观测', '链路追踪', 'iconify:simple-icons:jaeger'),
  Skywalking: category('可观测', '链路追踪', 'iconify:simple-icons:apache'),
  Alertmanager: category('可观测', '事件管理', 'lucide:Siren')
};
const entries = Object.entries(categories);
export const resourceCategoryOptions: Record<string, string[]> = {
  全部: [],
  ...Object.fromEntries(entries.map(([key, value]) => [key, value.forms]))
};
export const resourceCatalogDomains = Object.fromEntries(
  entries.map(([key, value]) => [key, value.domain])
);
export const resourceCatalogDomainOrder = [
  '运行时',
  '大模型',
  '物料仓',
  '数据库',
  '存储池',
  '微服务',
  '可观测'
];
export const resourceCatalogGroups = resourceCatalogDomainOrder.map(
  (domain) => ({
    domain,
    categories: entries.filter(([, item]) => item.domain === domain)
  })
);

function categoryDefinition(resource: ResourceShape | string) {
  const key = resourceCategoryFor(
    typeof resource === 'string' ? { kind: resource } : resource
  );
  return Object.hasOwn(categories, key) ? categories[key] : undefined;
}
export function resourceCatalogTagsFor(resource: ResourceShape | string) {
  const tag = categoryDefinition(resource)?.tag;
  return tag ? [tag] : [];
}

export const resourceCatalogTagOptions = [
  ...new Set(Object.values(categories).map((value) => value.tag))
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
  form?: string;
  config?: Record<string, unknown>;
};

export function resourceDomainFor(resource: ResourceShape | string) {
  return categoryDefinition(resource)?.domain ?? '其他类';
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

export function resourceFormFor(resource: ResourceShape) {
  const explicit = resource.form || resource.config?.form;
  if (explicit) return String(explicit);
  const first = categoryDefinition(resource)?.forms[0];
  if (first === 'Direct') return first;
  return String(resource.config?.provider || first || resource.kind);
}

export function resourceFormOptionsFor(resource: Resource) {
  const current = resourceFormFor(resource);
  const options = resourceCategoryOptions[resourceCategoryFor(resource)] ?? [];
  return options.includes(current) ? options : [current, ...options];
}

export function resourceCategoryIcon(category: string) {
  return categoryDefinition(category)?.icon ?? 'lucide:Circle';
}

export function resourceSchemaForSelection(
  schemas: ResourceSchema[],
  category: string,
  form: string
) {
  return (
    schemas.find(
      (schema) =>
        resourceCategoryFor(schema) === category &&
        resourceFormFor(schema) === form
    ) ??
    schemas.find((schema) => resourceCategoryFor(schema) === category) ??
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
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 5432);
    const database = String(resource.config?.database ?? '').trim();
    return host ? `${host}:${port}/${database}` : '未设置 PostgreSQL 地址';
  }
  if (resource.kind === 'MySQL') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 3306);
    const database = String(resource.config?.database ?? '').trim();
    return host ? `${host}:${port}/${database}` : '未设置 MySQL 地址';
  }
  if (resource.kind === 'Oracle') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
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
    if (String(resource.form ?? '').toLowerCase() === 'agent')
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
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    return (
      String(resource.config?.url ?? '').trim() ||
      '未设置 RabbitMQ Management API'
    );
  }
  if (resource.kind === 'NATS') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    return String(resource.config?.url ?? '').trim() || '未设置 NATS 地址';
  }
  if (resource.kind === 'MinIO') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const endpoint = String(resource.config?.endpoint ?? '').trim();
    return endpoint || '未设置 MinIO Endpoint';
  }
  if (resource.kind === 'Redis') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 6379);
    const database = Number(resource.config?.database ?? 0);
    return host ? `${host}:${port}/db${database}` : '未设置 Redis 地址';
  }
  if (resource.kind === 'Nacos') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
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
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const brokers = Array.isArray(resource.config?.brokers)
      ? resource.config.brokers.map(String).filter(Boolean)
      : [];
    return brokers.length ? brokers.join(', ') : '未设置 Kafka Broker';
  }
  if (resource.kind === 'RocketMQ') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const nameservers = Array.isArray(resource.config?.namesrv_addrs)
      ? resource.config.namesrv_addrs.map(String).filter(Boolean)
      : [];
    return nameservers.length
      ? nameservers.join(', ')
      : '未设置 RocketMQ NameServer';
  }
  if (resource.kind === 'MongoDB') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    const host = String(resource.config?.host ?? '').trim();
    const port = Number(resource.config?.port ?? 27017);
    const database = String(resource.config?.database ?? '').trim();
    return host
      ? `${host}:${port}/${database || '未设置数据库'}`
      : '未设置 MongoDB 地址';
  }
  if (resource.kind === 'Elasticsearch' || resource.kind === 'ElasticSearch') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
      return 'MCP 代理';
    return (
      String(resource.config?.url ?? '').trim() || '未设置 Elasticsearch URL'
    );
  }
  if (resource.kind === 'Host') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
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
    const mode = String(resource.form ?? '').toLowerCase();
    if (mode === 'agent') return 'MCP 代理';
    return String(resource.config?.host ?? '本机默认 Unix Socket');
  }
  if (resource.kind === 'Kubernetes') {
    if (String(resource.form ?? '').toLowerCase() === 'agent')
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
