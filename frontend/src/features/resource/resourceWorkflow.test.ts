import { describe, expect, it } from 'vitest';
import {
  buildResourceSchemaConfig,
  databaseCredentialComplete,
  dockerConfigForSave,
  dockerConnectionConfigurationValid,
  dockerCredentialForSave,
  dockerHostValid,
  dockerAccessModeLabel,
  dockerTLSValueValid,
  hostAccessSummary,
  kubernetesConfigForSave,
  kubernetesConfigurationValid,
  kubernetesCredentialForSave,
  kubernetesKubeconfigText,
  mcpConfigForSave,
  mcpConfigurationValid,
  parseMCPHeaders,
  parseRocketMQNameServers,
  nacosServiceAddressSupportsTLS,
  nacosServiceAddressValid,
  normalizeHTTPAddress,
  resourceFieldTitle,
  resourceConfigTitle
} from './resourceWorkflow';

describe('resource workflow helpers', () => {
  it('defaults HTTP addresses without a scheme to http', () => {
    expect(normalizeHTTPAddress(' api.example.test/v1 ')).toBe(
      'http://api.example.test/v1'
    );
    expect(normalizeHTTPAddress('https://api.example.test/v1')).toBe(
      'https://api.example.test/v1'
    );
  });
  it('validates Nacos service addresses and detects HTTPS', () => {
    expect(nacosServiceAddressValid('https://nacos.example.test/nacos')).toBe(
      true
    );
    expect(nacosServiceAddressSupportsTLS('https://nacos.example.test')).toBe(
      true
    );
    expect(nacosServiceAddressValid('nacos.example.test')).toBe(true);
    expect(nacosServiceAddressValid('https://user@nacos.example.test')).toBe(
      false
    );
  });

  it.each([
    ['Access Token', 'Access Token'],
    ['服务地址', '服务地址'],
    ['Management API 地址', 'Management API 地址'],
    ['仓库地址', '仓库地址']
  ])('uses the schema field title %s', (title, expected) => {
    expect(resourceFieldTitle(title, 'fallback')).toBe(expected);
  });
  it('uses the fallback when a schema field has no title', () => {
    expect(resourceFieldTitle('  ', '字段')).toBe('字段');
  });

  it.each([
    ['ns1:9876,ns2:9876', ['ns1:9876', 'ns2:9876']],
    ['  ns1:9876   ns2:9876  ', ['ns1:9876', 'ns2:9876']],
    [' ns1:9876 ,  [::1]:9876, ', ['ns1:9876', '[::1]:9876']],
    ['ns1:9876 ns2:9876, ns3:9876', ['ns1:9876', 'ns2:9876', 'ns3:9876']],
    [' , , ', []]
  ])('parses RocketMQ NameServer input %s', (input, expected) => {
    expect(parseRocketMQNameServers(input)).toEqual(expected);
  });
  it('allows keeping existing database credentials or replacing them as a pair', () => {
    expect(databaseCredentialComplete('', '', true, true)).toBe(true);
    expect(databaseCredentialComplete('user', 'secret', true, true)).toBe(true);
    expect(databaseCredentialComplete('user', '', true, true)).toBe(false);
    expect(databaseCredentialComplete('', 'secret', true, true)).toBe(false);
    expect(databaseCredentialComplete('', '', false, true)).toBe(false);
    expect(databaseCredentialComplete('user', 'secret', false, false)).toBe(
      true
    );
  });

  it('keeps sensitive schema values out of the resource config', () => {
    expect(
      buildResourceSchemaConfig(
        {
          id: 'schema-example',
          kind: 'Example',
          version: 1,
          status: 'active',
          name: 'Example',
          description: 'Example schema',
          icon: 'lucide:Circle',
          schema: {
            properties: {
              host: { type: 'string' },
              password: { sensitive: true }
            }
          }
        },
        { host: 'db.example.com', password: 'secret' },
        '{}'
      )
    ).toEqual({ host: 'db.example.com' });
  });

  it('round-trips object arrays in resource schema fields', () => {
    const schema = {
      id: 'knowledge-base',
      kind: 'KnowledgeBase',
      version: 1,
      status: 'active',
      name: 'Knowledge Base',
      description: '',
      icon: 'lucide:BookOpen',
      schema: {
        properties: { documents: { type: 'array', items: { type: 'object' } } }
      }
    };
    const documents = [
      { id: 'runbook', title: 'Runbook', content: 'check the service' }
    ];
    expect(
      buildResourceSchemaConfig(
        schema,
        { documents: JSON.stringify(documents) },
        '{}'
      )
    ).toEqual({ documents });
    expect(() =>
      buildResourceSchemaConfig(schema, { documents: '[invalid]' }, '{}')
    ).toThrow('请输入有效的 JSON 数组');
  });

  it('parses MCP headers and rejects malformed input', () => {
    expect(
      parseMCPHeaders('X-Tenant: production\nAuthorization: Bearer token')
    ).toEqual({
      'X-Tenant': 'production',
      Authorization: 'Bearer token'
    });
    expect(() => parseMCPHeaders('missing separator')).toThrow(
      '请求 Header 格式'
    );
  });

  it('requires a safe MCP endpoint and serializes its allowlist', () => {
    expect(
      mcpConfigurationValid('sse', 'https://mcp.example.com/sse', '')
    ).toBe(true);
    expect(
      mcpConfigurationValid('sse', 'https://token@example.com/sse', '')
    ).toBe(false);
    expect(
      mcpConfigForSave({
        transport: 'sse',
        url: ' https://mcp.example.com/sse ',
        toolAllowlist: 'docker:*\n logs:read, deploy:*',
        timeoutSeconds: 120,
        maxResponseBytes: 1024
      })
    ).toMatchObject({
      url: 'https://mcp.example.com/sse',
      tool_allowlist: ['docker:*', 'logs:read', 'deploy:*']
    });
  });

  it('validates Docker connection modes and keeps TLS Base64 in credentials', () => {
    expect(dockerAccessModeLabel('direct')).toBe('Direct · 直接连接');
    expect(dockerHostValid('unix:///var/run/docker.sock')).toBe(true);
    expect(dockerHostValid('https://docker.example.com:2376')).toBe(true);
    expect(dockerHostValid('https://user:secret@docker.example.com')).toBe(
      false
    );
    const direct = {
      accessMode: 'direct' as const,
      daemonType: 'dockerd' as const,
      namespace: 'k8s.io',
      host: 'tcp://docker.example.com:2376',
      timeoutSeconds: 10,
      caBase64: 'Y2E=',
      certBase64: 'Y2VydA==',
      keyBase64: 'a2V5',
      skipTLSVerify: false,
      mcpServerResourceId: '',
      connectionOverride: false
    };
    expect(dockerConnectionConfigurationValid(direct)).toBe(true);
    expect(dockerConfigForSave(direct)).toEqual({
      daemon_type: 'dockerd',
      host: 'tcp://docker.example.com:2376',
      timeout: 10,
      skip_tls_verify: false
    });
    expect(dockerCredentialForSave(direct)).toEqual({
      tls_ca: 'Y2E=',
      tls_cert: 'Y2VydA==',
      tls_key: 'a2V5'
    });
    expect(
      dockerConfigForSave({
        ...direct,
        accessMode: 'agent',
        daemonType: 'containerd',
        namespace: 'k8s.io',
        connectionOverride: false
      })
    ).toEqual({});
    expect(
      dockerConfigForSave({
        ...direct,
        accessMode: 'agent',
        daemonType: 'containerd',
        namespace: 'k8s.io',
        connectionOverride: true
      })
    ).toEqual({
      daemon_type: 'containerd',
      namespace: 'k8s.io',
      host: 'tcp://docker.example.com:2376',
      timeout: 10,
      skip_tls_verify: false
    });
    expect(
      dockerCredentialForSave({
        ...direct,
        accessMode: 'agent',
        connectionOverride: false
      })
    ).toEqual({});
    expect(dockerTLSValueValid('Y2E=')).toBe(true);
    expect(dockerTLSValueValid('/etc/docker/ca.pem')).toBe(false);
    expect(
      dockerConnectionConfigurationValid({
        ...direct,
        accessMode: 'agent',
        mcpServerResourceId: ''
      })
    ).toBe(false);
    expect(
      dockerConnectionConfigurationValid({
        ...direct,
        certBase64: '',
        keyBase64: ''
      })
    ).toBe(true);
    expect(
      dockerConnectionConfigurationValid({
        ...direct,
        certBase64: '/etc/docker/cert.pem',
        keyBase64: ''
      })
    ).toBe(false);
    expect(
      dockerConnectionConfigurationValid({
        ...direct,
        host: 'http://docker.example.com:2375'
      })
    ).toBe(false);
    expect(
      dockerConnectionConfigurationValid({
        ...direct,
        daemonType: 'containerd',
        namespace: 'k8s.io',
        caBase64: '',
        certBase64: '',
        keyBase64: '',
        host: 'unix:///run/containerd/containerd.sock'
      })
    ).toBe(true);
  });

  it('summarizes Host form and configured SSH authentication', () => {
    expect(hostAccessSummary('Direct', { auth_method: 'password' })).toBe(
      'Direct · SSH 密码'
    );
    expect(hostAccessSummary('Agent', { auth_method: 'key' })).toBe(
      'Agent · SSH 私钥'
    );
    expect(hostAccessSummary('Agent', {})).toBe('Agent');
  });

  it('uses the repository form for configuration headings', () => {
    expect(resourceConfigTitle('Repository', 'Git')).toBe('Git 配置');
    expect(resourceConfigTitle('Repository', 'Bundle')).toBe('Bundle 上传');
  });

  it('uses the Redis-compatible workflow for TongRDS', () => {
    expect(resourceConfigTitle('TongRDS')).toBe('TongRDS 配置');
  });

  it('separates Kubernetes API connection modes and stores kubeconfig as Base64', () => {
    const kubeconfig = {
      connectionMode: 'kubeconfig' as const,
      kubeconfig: 'apiVersion: v1\nkind: Config',
      server: '',
      caBase64: '',
      token: '',
      certBase64: '',
      keyBase64: '',
      skipTLSVerify: false
    };
    expect(kubernetesConfigurationValid(kubeconfig)).toBe(true);
    expect(
      kubernetesConfigurationValid({
        ...kubeconfig,
        kubeconfig: '',
        credentialConfigured: true
      })
    ).toBe(true);
    expect(kubernetesConfigForSave(kubeconfig)).toEqual({
      connection_mode: 'kubeconfig'
    });
    expect(kubernetesCredentialForSave(kubeconfig)).toEqual({
      kubeconfig: 'YXBpVmVyc2lvbjogdjEKa2luZDogQ29uZmln'
    });
    expect(kubernetesKubeconfigText('YXBpVmVyc2lvbjogdjEK')).toBe(
      'apiVersion: v1'
    );
    const endpoint = {
      ...kubeconfig,
      connectionMode: 'endpoint' as const,
      server: 'https://cluster.example:6443',
      kubeconfig: '',
      token: 'token',
      caBase64: 'ca-value',
      certBase64: 'cert-value',
      keyBase64: 'key-value'
    };
    expect(kubernetesConfigurationValid(endpoint)).toBe(true);
    expect(kubernetesCredentialForSave(endpoint)).toEqual({
      token: 'token',
      ca: 'Y2EtdmFsdWU=',
      client_cert: 'Y2VydC12YWx1ZQ==',
      client_key: 'a2V5LXZhbHVl'
    });
    const agent = { ...kubeconfig, isAgent: true, connectionOverride: false };
    expect(kubernetesConfigurationValid(agent)).toBe(true);
    expect(kubernetesConfigForSave(agent)).toEqual({});
    expect(kubernetesCredentialForSave(agent)).toEqual({});
  });

  it('allows an edited Host to retain its encrypted SSH credential', async () => {
    const { hostConnectionConfigurationValid } =
      await import('./resourceWorkflow');
    expect(
      hostConnectionConfigurationValid({
        accessMode: 'direct',
        host: 'host.example',
        port: 22,
        username: 'ops',
        authMethod: 'password',
        password: '',
        privateKey: '',
        passphrase: '',
        knownHosts: '',
        timeoutSeconds: 30,
        mcpServerResourceId: '',
        connectionOverride: false,
        credentialConfigured: true
      })
    ).toBe(true);
  });
});
