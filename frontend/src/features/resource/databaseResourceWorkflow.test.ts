import { describe, expect, it, vi } from 'vitest';
import {
  buildDatabaseResourceBody,
  databaseConfigurationComplete,
  type DatabaseResourceDraft
} from './databaseResourceWorkflow';

const baseDraft = {
  accessMode: 'direct' as const,
  host: ' database.internal ',
  port: 5432,
  username: ' operator ',
  password: 'secret',
  timeoutSeconds: 12,
  mcpServerResourceId: ''
};

describe('database resource workflow', () => {
  it('validates common credentials and each database-specific selector', () => {
    expect(
      databaseConfigurationComplete(
        { ...baseDraft, kind: 'PostgreSQL', database: ' app ' },
        false,
        false
      )
    ).toBe(true);
    expect(
      databaseConfigurationComplete(
        { ...baseDraft, kind: 'PostgreSQL', database: '' },
        false,
        false
      )
    ).toBe(false);
    expect(
      databaseConfigurationComplete(
        {
          ...baseDraft,
          kind: 'Oracle',
          serviceName: 'service',
          sid: 'sid',
          tls: false
        },
        false,
        false
      )
    ).toBe(false);
    expect(
      databaseConfigurationComplete(
        {
          ...baseDraft,
          kind: 'Oracle',
          serviceName: 'service',
          sid: '',
          tls: false
        },
        false,
        false
      )
    ).toBe(true);
    expect(
      databaseConfigurationComplete(
        { ...baseDraft, kind: 'MongoDB', authSource: 'admin' },
        false,
        false
      )
    ).toBe(true);
    expect(
      databaseConfigurationComplete(
        {
          ...baseDraft,
          kind: 'OceanBase',
          mode: 'oracle',
          database: '',
          serviceName: ''
        },
        false,
        false
      )
    ).toBe(true);
  });

  it('accepts an MCP-backed database without a local host only when selected', () => {
    const draft: DatabaseResourceDraft = {
      ...baseDraft,
      kind: 'MySQL',
      accessMode: 'agent',
      host: '',
      database: '',
      mcpServerResourceId: 'mcp-1'
    };
    expect(databaseConfigurationComplete(draft, false, false)).toBe(true);
    expect(
      databaseConfigurationComplete(
        { ...draft, mcpServerResourceId: '' },
        false,
        false
      )
    ).toBe(false);
  });

  it('builds direct connection fields and stages credentials once', () => {
    const stageCredential = vi.fn((purpose: string, secret: string) => ({
      purpose,
      secret
    }));
    const body = buildDatabaseResourceBody(
      { ...baseDraft, kind: 'PostgreSQL', database: ' app ' },
      'production',
      { env: 'prod' },
      stageCredential
    );

    expect(body).toEqual({
      name: 'production',
      form: 'Direct',
      agent_ref: null,
      labels: { env: 'prod' },
      credential: {
        purpose: 'PostgreSQL 数据库凭据',
        secret: JSON.stringify({ username: 'operator', password: 'secret' })
      },
      config: {
        host: 'database.internal',
        port: 5432,
        database: 'app',
        timeout_seconds: 12
      }
    });
    expect(stageCredential).toHaveBeenCalledTimes(1);
  });

  it('keeps a hostless Agent configuration empty and does not create credentials', () => {
    const stageCredential = vi.fn(() => null);
    const body = buildDatabaseResourceBody(
      {
        ...baseDraft,
        kind: 'OceanBase',
        accessMode: 'agent',
        host: '',
        username: '',
        password: '',
        mode: 'mysql',
        database: '',
        serviceName: '',
        mcpServerResourceId: 'mcp-1'
      },
      'warehouse',
      {},
      stageCredential
    );

    expect(body.form).toBe('Agent');
    expect(body.agent_ref).toBe('mcp-1');
    expect(body.config).toEqual({});
    expect(body.credential).toBeUndefined();
    expect(stageCredential).not.toHaveBeenCalled();
  });

  it('builds MongoDB authentication source fields without a business database', () => {
    const body = buildDatabaseResourceBody(
      {
        ...baseDraft,
        kind: 'MongoDB',
        authSource: 'admin'
      },
      'mongo',
      {},
      () => null
    );
    expect(body.config).toEqual({
      host: 'database.internal',
      port: 5432,
      auth_source: 'admin',
      timeout_seconds: 12
    });
  });
});
