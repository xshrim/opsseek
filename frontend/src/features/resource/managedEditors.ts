import type { Resource } from '../../lib/api';
import type { EditorInput, EditorMetadata } from './resourceEditorRegistry';
import {
  createDockerState,
  createKubernetesState,
  createHostState,
  type DockerState,
  type KubernetesState,
  type HostState
} from './resourceDrafts';
import {
  testDraftAgentResourceHealth,
  dockerSecret,
  hostSecret,
  kubernetesSecret,
  type ResourceSecret
} from './resourceActions';
import {
  dockerHostSupportsTLS,
  dockerConnectionConfigurationValid,
  dockerConfigForSave,
  dockerCredentialForSave,
  hostConnectionConfigurationValid,
  hostConfigForSave,
  hostCredentialForSave,
  kubernetesConfigurationValid,
  kubernetesConfigForSave,
  kubernetesCredentialForSave
} from './resourceWorkflow';
import {
  testDockerDraft,
  testHostDraft,
  testKubernetesDraft,
  type DraftConnectionResult
} from './managedConnectionChecks';
import {
  saveManagedConnection,
  type ManagedConnectionOperations
} from './managedConnectionWorkflow';

function managed<
  K extends 'Docker' | 'Kubernetes' | 'Host',
  S extends DockerState | KubernetesState | HostState
>(
  kind: K,
  state: S,
  agent: boolean,
  valid: (servers: Resource[]) => boolean,
  check: () => Promise<DraftConnectionResult>,
  fields: () => {
    config: Record<string, unknown>;
    credential: ResourceSecret | null;
  }
) {
  const group = 'managed' as const;
  return {
    kind,
    group,
    state,
    valid,
    check,
    save: (metadata: EditorMetadata, actions: ManagedConnectionOperations) =>
      saveManagedConnection(
        {
          ...metadata,
          kind,
          resourceId: state.editingResourceId,
          subtype: agent ? 'Agent' : 'Direct',
          agentRef: agent ? state.mcpResourceId : '',
          ...fields()
        },
        actions
      )
  };
}

function agentCheck(id: string) {
  return async (
    kind: string,
    mcpId: string,
    _fallback: string,
    config: Record<string, unknown>,
    credential: Record<string, unknown>
  ) => {
    const result = await testDraftAgentResourceHealth(
      kind,
      mcpId,
      config,
      credential,
      id
    );
    return {
      status: result.status,
      message: result.message,
      latency: result.latency_ms,
      error: result.status === 'succeeded' ? '' : result.message
    };
  };
}

function docker({ resource, subtype }: EditorInput) {
  const state = createDockerState();
  const agent = subtype.toLowerCase() === 'agent';
  state.accessMode = agent ? 'agent' : 'direct';
  if (resource) {
    const config = resource.config;
    state.editingResourceId = resource.id;
    state.daemonType =
      config.daemon_type === 'containerd' ? 'containerd' : 'dockerd';
    state.namespace = String(config.namespace ?? state.namespace);
    state.host = String(config.host ?? '');
    state.timeoutSeconds = Number(config.timeout ?? state.timeoutSeconds);
    state.skipTLSVerify =
      String(config.skip_tls_verify).toLowerCase() === 'true';
    state.mcpResourceId = resource.agent_ref ?? '';
    state.agentConnectionOverride = Boolean(config.host);
  }
  function draft() {
    const tls = dockerHostSupportsTLS(state.host);
    return {
      ...state,
      caBase64: tls ? state.caBase64 : '',
      certBase64: tls ? state.certBase64 : '',
      keyBase64: tls ? state.keyBase64 : '',
      skipTLSVerify: tls && state.skipTLSVerify,
      mcpServerResourceId: state.mcpResourceId,
      connectionOverride: state.agentConnectionOverride
    };
  }
  return managed(
    'Docker',
    state,
    agent,
    (servers) =>
      dockerConnectionConfigurationValid(draft()) &&
      (!agent ||
        state.agentConnectionOverride ||
        servers.some((s) => s.id === state.mcpResourceId)),
    () => testDockerDraft(draft(), agentCheck(state.editingResourceId)),
    () => ({
      config: dockerConfigForSave(draft()),
      credential: dockerSecret(dockerCredentialForSave(draft()))
    })
  );
}

function host({ resource, subtype }: EditorInput) {
  const state = createHostState();
  const agent = subtype.toLowerCase() === 'agent';
  state.accessMode = agent ? 'agent' : 'direct';
  if (resource) {
    const config = resource.config;
    state.editingResourceId = resource.id;
    state.host = String(config.host ?? '');
    state.port = Number(config.port ?? state.port);
    state.username = String(config.username ?? '');
    state.authMethod = config.auth_method === 'key' ? 'key' : 'password';
    state.timeoutSeconds = Number(
      config.timeout_seconds ?? state.timeoutSeconds
    );
    state.mcpResourceId = resource.agent_ref ?? '';
    state.connectionOverride =
      Object.keys(config).length > 0 || Boolean(resource.credential_configured);
  }
  const draft = () => ({
    ...state,
    mcpServerResourceId: state.mcpResourceId,
    credentialConfigured: Boolean(
      resource?.credential_configured &&
      (resource.config.auth_method ?? 'password') === state.authMethod
    )
  });
  return managed(
    'Host',
    state,
    agent,
    () =>
      hostConnectionConfigurationValid(draft()) &&
      ((agent && !state.connectionOverride) ||
        (Number.isFinite(state.port) &&
          state.port >= 1 &&
          state.port <= 65535)),
    () => testHostDraft(draft(), agentCheck(state.editingResourceId)),
    () => ({
      config: hostConfigForSave(draft()),
      credential: hostSecret(hostCredentialForSave(draft()))
    })
  );
}

function kubernetes({ resource, subtype }: EditorInput) {
  const state = createKubernetesState();
  const agent = subtype.toLowerCase() === 'agent';
  if (resource) {
    const config = resource.config;
    state.editingResourceId = resource.id;
    state.connectionMode =
      (config.connection_mode ??
        (config.server ? 'endpoint' : 'kubeconfig')) === 'endpoint'
        ? 'endpoint'
        : 'kubeconfig';
    state.server = String(config.server ?? '');
    state.skipTLSVerify = config.skip_tls_verify === true;
    state.mcpResourceId = resource.agent_ref ?? '';
    state.connectionOverride =
      Boolean(resource.credential_configured) ||
      Object.keys(config).some((key) => key !== 'connection_mode');
  }
  const savedMode = state.connectionMode;
  const draft = () => ({
    ...state,
    isAgent: agent,
    credentialConfigured: Boolean(
      resource?.credential_configured &&
      savedMode === 'kubeconfig' &&
      state.connectionMode === 'kubeconfig'
    )
  });
  return managed(
    'Kubernetes',
    state,
    agent,
    (servers) =>
      (!agent || servers.some((s) => s.id === state.mcpResourceId)) &&
      kubernetesConfigurationValid(draft()),
    () =>
      testKubernetesDraft(
        draft(),
        state.mcpResourceId,
        agentCheck(state.editingResourceId)
      ),
    () => ({
      config: kubernetesConfigForSave(draft()),
      credential: kubernetesSecret(kubernetesCredentialForSave(draft()))
    })
  );
}

export const managedEditors = {
  Docker: docker,
  Host: host,
  Kubernetes: kubernetes
};
