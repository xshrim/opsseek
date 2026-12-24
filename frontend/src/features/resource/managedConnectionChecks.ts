import { api } from '../../lib/api';
import type {
  DockerConnectionDraft,
  HostConnectionDraft,
  KubernetesConnectionDraft
} from './resourceWorkflow';
import {
  dockerCredentialForSave,
  dockerConfigForSave,
  hostConfigForSave,
  hostCredentialForSave,
  kubernetesConfigForSave,
  kubernetesCredentialForSave,
  kubernetesKubeconfigText,
  normalizeHTTPAddress
} from './resourceWorkflow';

export type DraftConnectionResult = {
  status?: string;
  message?: string;
  latency?: number;
  error?: string;
};

type AgentDraftCheck = (
  kind: string,
  mcpResourceId: string,
  fallback: string,
  config: Record<string, unknown>,
  credential: Record<string, unknown>
) => Promise<DraftConnectionResult>;

function connectionResult(result: {
  status: string;
  message: string;
  latency_ms: number;
}): DraftConnectionResult {
  return {
    status: result.status,
    message: result.message,
    latency: result.latency_ms,
    error: result.status === 'succeeded' ? '' : result.message
  };
}

export async function testHostDraft(
  draft: HostConnectionDraft,
  testAgent: AgentDraftCheck
) {
  if (draft.accessMode === 'agent') {
    return testAgent(
      'Host',
      draft.mcpServerResourceId,
      'Host 连接测试失败',
      hostConfigForSave(draft),
      hostCredentialForSave(draft)
    );
  }
  const credential = hostCredentialForSave(draft);
  const result = await api.testDraftConnection('host', {
    host: draft.host.trim(),
    port: draft.port,
    username: draft.username.trim(),
    auth_method: draft.authMethod,
    password: credential.password,
    private_key: credential.private_key,
    passphrase: credential.passphrase,
    known_hosts: credential.known_hosts,
    timeout_seconds: draft.timeoutSeconds
  });
  return connectionResult(result);
}

export async function testKubernetesDraft(
  draft: KubernetesConnectionDraft,
  mcpResourceId: string,
  testAgent: AgentDraftCheck
) {
  if (draft.isAgent) {
    return testAgent(
      'Kubernetes',
      mcpResourceId,
      'Kubernetes 连接测试失败',
      kubernetesConfigForSave(draft),
      kubernetesCredentialForSave(draft)
    );
  }
  const result = await api.testDraftConnection('kubernetes', {
    kubeconfig: kubernetesKubeconfigText(draft.kubeconfig),
    server: normalizeHTTPAddress(draft.server),
    ca: draft.caBase64,
    token: draft.token,
    client_cert: draft.certBase64,
    client_key: draft.keyBase64,
    skip_tls_verify: draft.skipTLSVerify
  });
  return connectionResult(result);
}

export async function testDockerDraft(
  draft: DockerConnectionDraft,
  testAgent: AgentDraftCheck
) {
  if (draft.accessMode === 'agent') {
    return testAgent(
      'Docker',
      draft.mcpServerResourceId,
      'Docker 连接测试失败',
      dockerConfigForSave(draft),
      dockerCredentialForSave(draft)
    );
  }
  const credential = dockerCredentialForSave(draft);
  const result = await api.testDraftConnection('docker', {
    daemon_type: draft.daemonType,
    namespace: draft.namespace,
    host: draft.host.trim(),
    timeout: draft.timeoutSeconds,
    tls_ca: credential.tls_ca,
    tls_cert: credential.tls_cert,
    tls_key: credential.tls_key,
    skip_tls_verify: draft.skipTLSVerify
  });
  return connectionResult(result);
}
