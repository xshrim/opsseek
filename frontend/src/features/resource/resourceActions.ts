import { errorMessage } from '../../lib/errorMessage';
import { api } from '../../lib/api';
import type {
  ConnectionCheck,
  MCPSnapshot,
  Relation,
  Resource,
  ResourceSchema
} from '../../lib/api';

export type ResourceSecret = { purpose: string; secret: string };

function secretPayload(purpose: string, secret: string): ResourceSecret | null {
  const value = secret.trim();
  return value ? { purpose, secret: value } : null;
}

export function createResourceRelation(
  resourceId: string,
  targetResourceId: string,
  relationType: string
) {
  return api.createRelation(resourceId, {
    target_resource_id: targetResourceId,
    relation_type: relationType,
    attributes: {},
    confirmed: true
  });
}

export function removeResourceRelation(resourceId: string, relation: Relation) {
  return api.deleteRelation(resourceId, relation.id);
}

export function removeResource(resourceId: string) {
  return api.deleteResource(resourceId);
}

export function removeResources(resourceIDs: string[]) {
  return api.deleteResources(resourceIDs);
}

export function schemaSecret(
  schema: ResourceSchema | null | undefined,
  values: Record<string, string>
) {
  const secret = Object.fromEntries(
    Object.entries(values).filter(([, value]) => value.trim() !== '')
  );
  if (!schema || Object.keys(secret).length === 0) return null;
  return secretPayload(`${schema.name} 敏感连接信息`, JSON.stringify(secret));
}

export function mcpSecret(
  token: string,
  headers: Record<string, string>,
  tls: Record<string, string | boolean> = {}
) {
  const tlsSecret = Object.fromEntries(
    Object.entries(tls).filter(([, value]) =>
      typeof value === 'boolean' ? value : String(value).trim() !== ''
    )
  );
  const secret = { token: token.trim(), headers, ...tlsSecret };
  if (
    !token.trim() &&
    Object.keys(headers).length === 0 &&
    Object.keys(tlsSecret).length === 0
  )
    return null;
  return secretPayload('MCP Server 访问与 TLS 凭据', JSON.stringify(secret));
}

export function dockerSecret(values: Record<string, string>) {
  const secret = Object.fromEntries(
    Object.entries(values).filter(([, value]) => value.trim() !== '')
  );
  if (Object.keys(secret).length === 0) return null;
  return secretPayload('Docker TLS Base64 凭据', JSON.stringify(secret));
}

export function kubernetesSecret(values: Record<string, string>) {
  const secret = Object.fromEntries(
    Object.entries(values).filter(([, value]) => value.trim())
  );
  if (!Object.keys(secret).length) return null;
  return secretPayload(
    'Kubernetes kubeconfig 与 Bearer Token',
    JSON.stringify(secret)
  );
}

export function hostSecret(values: Record<string, string>) {
  const secret = Object.fromEntries(
    Object.entries(values).filter(([, value]) => value.trim() !== '')
  );
  if (Object.keys(secret).length === 0) return null;
  return secretPayload(
    'Host SSH 密码、私钥与 known_hosts',
    JSON.stringify(secret)
  );
}

export async function testResourceConnector(
  resource: Resource
): Promise<{ check: ConnectionCheck; snapshot?: MCPSnapshot }> {
  if (resource.kind === 'MCP') {
    const snapshot = await api.discoverMCP(resource.id);
    return {
      snapshot,
      check: {
        id: `mcp-server-${resource.id}`,
        resource_id: resource.id,
        status: snapshot.status === 'succeeded' ? 'succeeded' : 'failed',
        message:
          snapshot.error_message ||
          (snapshot.status === 'succeeded'
            ? 'MCP Server 连接正常'
            : 'MCP Server 连接失败'),
        latency_ms: snapshot.latency_ms ?? 0,
        capabilities: [],
        checked_at: new Date().toISOString()
      }
    };
  }

  return { check: await api.testResourceConnection(resource.id) };
}

export function testDraftMCPConnection(body: {
  transport: string;
  url: string;
  token: string;
  request_headers: Record<string, string>;
  tool_allowlist: string[];
  timeout_seconds: number;
  max_response_bytes: number;
  tls_ca?: string;
  tls_cert?: string;
  tls_key?: string;
  tls_skip_verify?: boolean;
}) {
  return api.testDraftMCP(body);
}
export function testDraftAgentResourceHealth(
  kind: string,
  mcpResourceId: string,
  config: Record<string, unknown> = {},
  credential: Record<string, unknown> = {},
  resourceId = ''
) {
  return api.testDraftAgentResourceHealth({
    kind,
    mcp_resource_id: mcpResourceId,
    resource_id: resourceId || undefined,
    config,
    credential
  });
}

export function createResourceRecord(body: Record<string, unknown>) {
  const { credential, ...resource } = body;
  if (credential === undefined || credential === '')
    return api.createResource(resource);
  return api.createResource(body);
}

export function updateResourceRecord(
  resourceId: string,
  body: Record<string, unknown>
) {
  const { credential, ...resource } = body;
  // Encrypted credentials are write-only; an empty edit form means keep the saved secret.
  if (credential === undefined || credential === '' || credential === null)
    return api.updateResource(resourceId, resource);
  return api.updateResource(resourceId, body);
}

export function describeResourceError(error: unknown, fallback: string) {
  return errorMessage(error, fallback, {
    forbidden: '当前账号没有执行此操作的权限。',
    unauthorized: '会话已过期，请重新登录。'
  });
}
