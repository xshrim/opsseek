import { describe, expect, it } from 'vitest';
import {
  resourceCatalogTagOptions,
  resourceCatalogTagClass,
  resourceCatalogTagsFor,
  resourceCategoryFor,
  resourceCategoryOptions,
  resourceCatalogDomains,
  resourceDomainFor,
  resourceEndpointFor,
  resourceCategoryIcon,
  brandNameFor,
  resourceSubtypeFor
} from './resourceCatalog';
import { resourceHasConnector } from '../../lib/resources';
import {
  iconifyIconForValue,
  iconifyValueForName
} from '../../lib/iconifyIcons';

describe('resource catalog types and tags', () => {
  it('registers MongoDB with its brand icon and database endpoint', () => {
    expect(resourceCategoryOptions.MongoDB).toEqual(['Direct', 'Agent']);
    expect(resourceSubtypeFor({ kind: 'MongoDB' })).toBe('Direct');
    expect(resourceCategoryIcon('MongoDB')).toBe(
      'iconify:simple-icons:mongodb'
    );
    expect(
      resourceEndpointFor({
        kind: 'MongoDB',
        config: { host: 'mongo', database: 'orders' }
      })
    ).toBe('mongo:27017/orders');
    expect(
      resourceEndpointFor({
        kind: 'MongoDB',
        config: { host: 'mongo', port: 27018, database: 'orders' }
      })
    ).toBe('mongo:27018/orders');
  });
  it('formats OceanBase endpoints by compatibility mode and supports connection tests', () => {
    expect(
      resourceEndpointFor({
        kind: 'OceanBase',
        config: { host: '10.0.0.8', database: 'opsseek' }
      })
    ).toBe('10.0.0.8:2883/opsseek');
    expect(
      resourceEndpointFor({
        kind: 'OceanBase',
        config: {
          host: 'ob.example.com',
          port: 2884,
          mode: 'oracle',
          service_name: 'app_service'
        }
      })
    ).toBe('ob.example.com:2884/app_service');
    expect(
      resourceHasConnector({ id: 'ob', kind: 'OceanBase' } as Parameters<
        typeof resourceHasConnector
      >[0])
    ).toBe(true);
  });

  it('uses the updated resource tags', () => {
    expect(resourceCatalogTagsFor('Artifact')).toEqual(['制品库']);
    expect(resourceCatalogTagsFor('Repository')).toEqual(['代码库']);
    expect(resourceCatalogTagsFor('KnowledgeBase')).toEqual(['知识库']);
    expect(resourceCatalogTagsFor('Nacos')).toEqual(['注册配置']);
    expect(resourceCatalogTagsFor('Nginx')).toEqual(['前端代理']);
    expect(resourceCatalogTagsFor('TongHttpServer')).toEqual(['前端代理']);
    expect(resourceCatalogTagsFor('RabbitMQ')).toEqual(['消息队列']);
    expect(resourceCatalogTagsFor('Kafka')).toEqual(['消息队列']);
    expect(resourceCatalogTagsFor('RocketMQ')).toEqual(['消息队列']);
    expect(resourceCatalogTagsFor('NATS')).toEqual(['消息队列']);
    expect(resourceDomainFor('NATS')).toBe('微服务');
    expect(resourceCategoryOptions.NATS).toEqual(['Direct', 'Agent']);
    expect(
      resourceEndpointFor({ kind: 'NATS', config: { url: 'nats://nats:4222' } })
    ).toBe('nats://nats:4222');
    for (const kind of ['PostgreSQL', 'MySQL', 'Oracle', 'OceanBase']) {
      expect(resourceCatalogTagsFor(kind)).toEqual(['关系库']);
      expect(resourceDomainFor(kind)).toBe('数据库');
    }
    expect(resourceCatalogTagsFor('Redis')).toEqual(['键值库']);
    expect(resourceCatalogTagsFor('TongRDS')).toEqual(['键值库']);
    expect(resourceCatalogTagsFor('ElasticSearch')).toEqual(['检索库']);
    expect(resourceCatalogTagsFor('Elasticsearch')).toEqual(['检索库']);
    expect(resourceCatalogTagsFor('MongoDB')).toEqual(['文档库']);
    expect(resourceCatalogTagsFor('MinIO')).toEqual(['对象存储']);
    expect(resourceCatalogTagsFor('MCP')).toEqual(['模型工具']);
    expect(resourceCatalogTagOptions).not.toContain('监控');
  });

  it('assigns a distinct color class to every catalog tag', () => {
    const classes = resourceCatalogTagOptions.map(resourceCatalogTagClass);
    expect(new Set(classes).size).toBe(resourceCatalogTagOptions.length);
    expect(classes).not.toContain('default');
  });

  it('offers concrete observability resource types with Direct and Agent modes', () => {
    expect(resourceCategoryOptions).not.toHaveProperty('Monitor');
    for (const kind of [
      'Prometheus',
      'Loki',
      'Tempo',
      'Jaeger',
      'Skywalking',
      'Alertmanager'
    ]) {
      expect(resourceCategoryOptions[kind]).toEqual(['Direct', 'Agent']);
      expect(resourceCategoryFor({ kind })).toBe(kind);
    }
    expect(resourceSubtypeFor({ kind: 'Tempo' })).toBe('Direct');
    expect(resourceCatalogTagsFor('Prometheus')).toEqual(['指标度量']);
    expect(resourceCatalogTagsFor('Loki')).toEqual(['日志检索']);
    expect(resourceCatalogTagsFor('Skywalking')).toEqual(['链路追踪']);
    expect(resourceCatalogTagsFor('Alertmanager')).toEqual(['事件管理']);
  });

  it('assigns every catalog resource type to one logical domain', () => {
    const kinds = Object.keys(resourceCategoryOptions).filter(
      (kind) => kind !== '全部'
    );
    expect(Object.keys(resourceCatalogDomains).sort()).toEqual(kinds.sort());
    expect(new Set(kinds.map((kind) => resourceDomainFor(kind))).size).toBe(7);
    expect(resourceDomainFor('Artifact')).toBe('物料仓');
    expect(resourceDomainFor('Repository')).toBe('物料仓');
    expect(resourceDomainFor('KnowledgeBase')).toBe('物料仓');
    expect(resourceDomainFor('ElasticSearch')).toBe('数据库');
    expect(resourceDomainFor('MongoDB')).toBe('数据库');
    expect(resourceDomainFor('MinIO')).toBe('存储池');
    expect(resourceDomainFor('Redis')).toBe('数据库');
    expect(resourceDomainFor('TongRDS')).toBe('数据库');
    expect(resourceDomainFor('Kafka')).toBe('微服务');
    expect(resourceDomainFor('RocketMQ')).toBe('微服务');
    expect(resourceDomainFor('RabbitMQ')).toBe('微服务');
    expect(resourceDomainFor('NATS')).toBe('微服务');
  });

  it('uses distinct group and brand icons for the resource rail', () => {
    expect(resourceCategoryIcon('Oracle')).toBe('iconify:brand:oracle');
    expect(resourceCategoryIcon('OceanBase')).toBe('iconify:brand:oceanbase');
    expect(resourceCategoryIcon('Nginx')).toBe('iconify:simple-icons:nginx');
    expect(resourceCategoryIcon('Loki')).toBe('iconify:brand:loki');
    expect(resourceCategoryIcon('Tempo')).toBe('iconify:brand:tempo');
    expect(resourceCategoryIcon('Jaeger')).toBe('iconify:simple-icons:jaeger');
    expect(resourceCategoryIcon('Alertmanager')).toBe('lucide:Siren');
    expect(resourceCategoryIcon('TongRDS')).toBe(
      'iconify:brand:circle-letter-r'
    );
    expect(resourceCategoryIcon('TongHttpServer')).toBe(
      'iconify:brand:circle-letter-t'
    );
    for (const kind of [
      'Oracle',
      'OceanBase',
      'Nginx',
      'Loki',
      'Tempo',
      'Jaeger',
      'Skywalking',
      'TongRDS',
      'TongHttpServer'
    ]) {
      expect(iconifyIconForValue(resourceCategoryIcon(kind))).toBeDefined();
    }
  });

  it('has a monochrome brand mapping for every resource kind', () => {
    expect(resourceCategoryIcon('Nacos')).toBe('lucide:Infinity');
    for (const kind of Object.keys(resourceCategoryOptions).filter(
      (item) =>
        item !== '全部' &&
        item !== 'Nacos' &&
        item !== 'Alertmanager' &&
        item !== 'KnowledgeBase'
    )) {
      expect(
        iconifyIconForValue(iconifyValueForName(brandNameFor({ kind }))),
        kind
      ).toBeDefined();
    }
  });
});
