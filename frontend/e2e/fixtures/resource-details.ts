import { mount } from 'svelte';
import type { ConnectionCheck, Resource } from '../../src/lib/api';
import ResourceCatalogDetails from '../../src/features/resource/ResourceCatalogDetails.svelte';
import ConnectionTest from '../../src/components/ConnectionTest.svelte';

const root = document.getElementById('fixture')!;
for (const kind of [
  'Docker',
  'Kubernetes',
  'Host',
  'Prometheus',
  'PostgreSQL',
  'MySQL',
  'Oracle',
  'RabbitMQ',
  'NATS',
  'MinIO',
  'Redis',
  'Nacos',
  'Kafka',
  'RocketMQ',
  'Elasticsearch',
  'MCP'
]) {
  const target = document.createElement('section');
  target.dataset.kind = kind;
  root.append(target);
  const resource = {
    id: kind,
    kind,
    scope_id: 'scope',
    name: kind,
    form: 'Direct',
    schema_version: 1,
    config: {},
    labels: {},
    created_at: '',
    updated_at: 'saved-time',
    updated_by_name: '最后更新者'
  } as Resource;
  const check = {
    status: 'succeeded',
    latency_ms: 12,
    checked_at: new Date().toISOString()
  } as ConnectionCheck;
  mount(ResourceCatalogDetails, {
    target,
    props: {
      resource,
      resourceCheck: check,
      connectionCheck: check,
      selectedResourceId: kind,
      formatDate: () => '12月4日 10:30',
      resourceCanManage: () => true
    }
  });
}
const target = document.createElement('section');
target.id = 'list-status';
root.append(target);
mount(ConnectionTest, {
  target,
  props: { status: 'succeeded', latencyMs: 12 }
});
