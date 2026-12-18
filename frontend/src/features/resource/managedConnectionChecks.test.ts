import { beforeEach, describe, expect, it, vi } from 'vitest';

const { api } = vi.hoisted(() => ({
  api: {
    testDraftDocker: vi.fn(),
    testDraftHost: vi.fn(),
    testDraftKubernetes: vi.fn()
  }
}));

vi.mock('../../lib/api', () => ({ api }));

import {
  testDockerDraft,
  testHostDraft,
  testKubernetesDraft
} from './managedConnectionChecks';

describe('managed connection checks', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('maps a direct Docker draft to the connector test contract', async () => {
    api.testDraftDocker.mockResolvedValue({
      status: 'succeeded',
      message: 'connected',
      latency_ms: 12
    });
    const testAgent = vi.fn();

    const result = await testDockerDraft(
      {
        accessMode: 'direct',
        daemonType: 'dockerd',
        namespace: 'k8s.io',
        host: 'https://docker.example.test',
        timeoutSeconds: 20,
        caBase64: '',
        certBase64: '',
        keyBase64: '',
        skipTLSVerify: false,
        mcpServerResourceId: '',
        connectionOverride: false
      },
      testAgent
    );

    expect(testAgent).not.toHaveBeenCalled();
    expect(api.testDraftDocker).toHaveBeenCalledWith({
      daemon_type: 'dockerd',
      namespace: 'k8s.io',
      host: 'https://docker.example.test',
      timeout: 20,
      tls_ca: undefined,
      tls_cert: undefined,
      tls_key: undefined,
      skip_tls_verify: false
    });
    expect(result).toEqual({
      status: 'succeeded',
      message: 'connected',
      latency: 12,
      error: ''
    });
  });

  it('sends Kubernetes Agent drafts through the MCP draft checker', async () => {
    const testAgent = vi.fn().mockResolvedValue({
      status: 'succeeded',
      message: 'connected',
      latency: 8,
      error: ''
    });

    await testKubernetesDraft(
      {
        isAgent: true,
        connectionOverride: false,
        connectionMode: 'kubeconfig',
        server: '',
        caBase64: '',
        token: '',
        certBase64: '',
        keyBase64: '',
        kubeconfig: '',
        skipTLSVerify: false
      },
      'mcp-1',
      testAgent
    );

    expect(testAgent).toHaveBeenCalledWith(
      'Kubernetes',
      'mcp-1',
      'Kubernetes 连接测试失败',
      {},
      {}
    );
    expect(api.testDraftKubernetes).not.toHaveBeenCalled();
  });

  it('maps a direct Host draft and normalizes latency', async () => {
    api.testDraftHost.mockResolvedValue({
      status: 'failed',
      message: 'connection refused',
      latency_ms: 4
    });

    const result = await testHostDraft(
      {
        accessMode: 'direct',
        host: 'host.example.test',
        port: 22,
        username: 'ops',
        authMethod: 'password',
        password: 'secret',
        privateKey: '',
        passphrase: '',
        knownHosts: '',
        timeoutSeconds: 30,
        mcpServerResourceId: '',
        connectionOverride: false
      },
      vi.fn()
    );

    expect(api.testDraftHost).toHaveBeenCalledWith({
      host: 'host.example.test',
      port: 22,
      username: 'ops',
      auth_method: 'password',
      password: 'secret',
      private_key: undefined,
      passphrase: undefined,
      known_hosts: undefined,
      timeout_seconds: 30
    });
    expect(result).toEqual({
      status: 'failed',
      message: 'connection refused',
      latency: 4,
      error: 'connection refused'
    });
  });
});
