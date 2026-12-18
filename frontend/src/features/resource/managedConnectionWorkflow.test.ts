import { describe, expect, it, vi } from 'vitest';
import {
  managedConnectionBody,
  saveManagedConnection
} from './managedConnectionWorkflow';

describe('managed connection workflow', () => {
  it('builds an Agent body without direct credentials', () => {
    expect(
      managedConnectionBody(
        {
          kind: 'Docker',
          resourceId: '',
          scopeId: 'scope-1',
          name: 'runner',
          labels: { env: 'test' },
          subtype: 'Agent',
          agentRef: 'mcp-1',
          config: {},
          credential: null
        },
        false
      )
    ).toEqual({
      name: 'runner',
      subtype: 'Agent',
      agent_ref: 'mcp-1',
      labels: { env: 'test' },
      config: {}
    });
  });

  it('uses update for an existing resource and clears credentials explicitly', async () => {
    const update = vi.fn().mockResolvedValue({ id: 'resource-1' });
    const create = vi.fn();
    await saveManagedConnection(
      {
        kind: 'Host',
        resourceId: 'resource-1',
        scopeId: 'scope-1',
        name: 'host',
        labels: {},
        subtype: 'Direct',
        agentRef: '',
        config: { host: 'ssh://host' },
        credential: null
      },
      { create, update }
    );
    expect(create).not.toHaveBeenCalled();
    expect(update).toHaveBeenCalledWith('resource-1', {
      scope_id: 'scope-1',
      name: 'host',
      subtype: 'Direct',
      agent_ref: null,
      labels: {},
      config: { host: 'ssh://host' },
      credential: null
    });
  });
});
