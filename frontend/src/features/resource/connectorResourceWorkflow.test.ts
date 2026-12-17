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
      bodies.nacosBody(drafts.createNacosState())
    ])
      expect(body).not.toHaveProperty('credential');
  });
  it('separates Kafka secrets from the direct connection configuration', () => {
    const draft = drafts.createKafkaState();
    draft.brokers = 'kafka1:9092, kafka2:9092';
    draft.username = 'operator';
    draft.password = 'credential-value';
    const body = bodies.kafkaBody(draft);
    expect(body.subtype).toBe('Direct');
    expect(body.config.brokers).toEqual(['kafka1:9092', 'kafka2:9092']);
    expect(JSON.stringify(body.config)).not.toContain(draft.password);
    expect(JSON.parse(body.credential!.secret)).toEqual({
      username: 'operator',
      password: draft.password
    });
  });
  it('uses agent defaults for TongRDS without an override', () => {
    const draft = drafts.createRedisState();
    draft.accessMode = 'agent';
    draft.mcpResourceId = 'mcp-1';
    draft.host = '';
    expect(bodies.redisBody(draft, 'TongRDS')).toEqual({
      subtype: 'Agent',
      agent_ref: 'mcp-1',
      config: {}
    });
  });
});
