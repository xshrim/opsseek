import { api } from '../../lib/api';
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
  normalizeHTTPAddress,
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
  K extends 'Docker' | 'Kubernetes' | 'Host' | 'Nginx' | 'TongHttpServer',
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
    check: async () => {
      if (agent || !state.editingResourceId) return check();
      const result = await api.testResourceDraft(
        kind,
        state.editingResourceId,
        fields()
      );
      return {
        status: result.status,
        message: result.message,
        latency: result.latency_ms,
        error: result.status === 'succeeded' ? '' : result.message
      };
    },
    save: (metadata: EditorMetadata, actions: ManagedConnectionOperations) =>
      saveManagedConnection(
        {
          ...metadata,
          kind,
          resourceId: state.editingResourceId,
          form: agent ? 'Agent' : 'Direct',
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

function docker({ resource, form }: EditorInput) {
  const state = createDockerState();
  const agent = form.toLowerCase() === 'agent';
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
    state.connectionOverride = Boolean(config.host);
  }
  function draft() {
    const tls = dockerHostSupportsTLS(state.host);
    return {
      ...state,
      caBase64: tls ? state.caBase64 : '',
      certBase64: tls ? state.certBase64 : '',
      keyBase64: tls ? state.keyBase64 : '',
      skipTLSVerify: tls && state.skipTLSVerify,
      mcpServerResourceId: state.mcpResourceId
    };
  }
  return managed(
    'Docker',
    state,
    agent,
    (servers) =>
      dockerConnectionConfigurationValid(draft()) &&
      (!agent ||
        state.connectionOverride ||
        servers.some((s) => s.id === state.mcpResourceId)),
    () => testDockerDraft(draft(), agentCheck(state.editingResourceId)),
    () => ({
      config: dockerConfigForSave(draft()),
      credential: dockerSecret(dockerCredentialForSave(draft()))
    })
  );
}

function host({ resource, form }: EditorInput) {
  const state = createHostState();
  const agent = form.toLowerCase() === 'agent';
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

function proxy<K extends 'Nginx' | 'TongHttpServer'>(kind: K) {
  return ({ resource, form }: EditorInput) => {
    const agent = form === 'Agent';
    const c = resource?.config ?? {};
    const service = kind.toLowerCase();
    const state = {
      ...createHostState(),
      serviceName: String(
        c.service_name ?? (kind === 'Nginx' ? 'nginx' : 'tonghttpserver')
      ),
      configPath: String(c.config_path ?? `/etc/${service}/nginx.conf`),
      accessLog: String(c.access_log ?? `/var/log/${service}/access.log`),
      errorLog: String(c.error_log ?? `/var/log/${service}/error.log`),
      stubURL: String(c.stub_url ?? ''),
      replicas: Array.isArray(c.replica_refs)
        ? c.replica_refs.map(String)
        : ([] as string[])
    };
    state.accessMode = agent ? 'agent' : 'direct';
    state.host = Array.isArray(c.hosts) ? c.hosts.join(', ') : '';
    state.port = Number(c.port ?? 22);
    state.username = String(c.username ?? '');
    state.authMethod = c.auth_method === 'key' ? 'key' : 'password';
    state.timeoutSeconds = Number(c.timeout_seconds ?? 30);
    state.mcpResourceId = resource?.agent_ref ?? '';
    state.editingResourceId = resource?.id ?? '';
    const hosts = () =>
      state.host
        .trim()
        .split(/[\s,]+/)
        .filter(Boolean);
    const draft = () => ({
      ...state,
      mcpServerResourceId: state.mcpResourceId,
      credentialConfigured: Boolean(
        resource?.credential_configured &&
        c.auth_method === state.authMethod &&
        JSON.stringify(c.hosts) === JSON.stringify(hosts()) &&
        c.username === state.username &&
        c.port === state.port
      )
    });
    const fields = () => {
      if (agent)
        return { config: { replica_refs: state.replicas }, credential: null };
      const config = hostConfigForSave(draft());
      delete config.host;
      return {
        config: {
          ...config,
          hosts: hosts(),
          service_name: state.serviceName.trim(),
          config_path: state.configPath.trim(),
          access_log: state.accessLog.trim(),
          error_log: state.errorLog.trim(),
          stub_url: normalizeHTTPAddress(state.stubURL)
        },
        credential: hostSecret(hostCredentialForSave(draft()))
      };
    };
    return managed(
      kind,
      state,
      agent,
      (servers) => {
        if (agent) {
          const ids = [state.mcpResourceId, ...state.replicas];
          return (
            ids.length <= 16 &&
            ids.length === new Set(ids).size &&
            ids.every((id) =>
              servers.some((s) => s.id === id && s.status === 'active')
            )
          );
        }
        const nodes = hosts();
        return (
          nodes.length > 0 &&
          nodes.length <= 16 &&
          new Set(nodes).size === nodes.length &&
          hostConnectionConfigurationValid(draft()) &&
          Boolean(
            (draft().credentialConfigured || state.knownHosts.trim()) &&
            state.serviceName.trim() &&
            state.configPath.trim() &&
            state.accessLog.trim() &&
            state.errorLog.trim()
          )
        );
      },
      async () => {
        const result = agent
          ? await testDraftAgentResourceHealth(
              kind,
              state.mcpResourceId,
              fields().config,
              {},
              state.editingResourceId
            )
          : await api.testResourceDraft(
              kind,
              state.editingResourceId,
              fields()
            );
        return {
          status: result.status,
          latency: result.latency_ms,
          message: result.message,
          error: result.status === 'succeeded' ? '' : result.message
        };
      },
      fields
    );
  };
}
function kubernetes({ resource, form }: EditorInput) {
  const state = createKubernetesState();
  const agent = form.toLowerCase() === 'agent';
  if (resource) {
    const config = resource.config;
    state.editingResourceId = resource.id;
    state.connectionMode =
      config.connection_mode === 'endpoint' ? 'endpoint' : 'kubeconfig';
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
  Nginx: proxy('Nginx'),
  TongHttpServer: proxy('TongHttpServer'),
  Host: host,
  Kubernetes: kubernetes
};
