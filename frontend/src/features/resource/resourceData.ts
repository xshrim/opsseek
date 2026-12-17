import { api, ApiError } from '../../lib/api';
import { resourceHasConnector } from '../../lib/resources';
import type {
  ConnectionCheck,
  MCPSnapshot,
  Relation,
  Resource,
  TopologyNode
} from '../../lib/api';

export async function loadResourceRelations(resourceId: string, signal?: AbortSignal): Promise<{
  relations: Relation[];
  topology: TopologyNode[];
}> {
  const [relations, topology] = await Promise.all([
    api.relations(resourceId, signal),
    api.topology(resourceId, signal)
  ]);
  return { relations, topology: topology.items };
}

export async function loadResourceConnectionCheck(
  resource: Resource
): Promise<ConnectionCheck | null> {
  if (!resourceHasConnector(resource)) return null;
  if (resource.kind === 'MCP') {
    const [snapshot] = await api.mcpSnapshots(resource.id);
    if (!snapshot) return null;
    return {
      id: snapshot.id,
      resource_id: resource.id,
      status: snapshot.status === 'succeeded' ? 'succeeded' : 'failed',
      message:
        snapshot.error_message ||
        (snapshot.status === 'succeeded'
          ? 'MCP Server 连接正常'
          : 'MCP Server 连接失败'),
      latency_ms: snapshot.latency_ms ?? 0,
      capabilities: [],
      checked_at: snapshot.created_at
    };
  }
  if (
    String(resource.subtype ?? '').toLowerCase() === 'agent' &&
    resource.agent_ref
  ) {
    const [snapshot] = await api.mcpSnapshots(resource.agent_ref);
    if (!snapshot) return null;
    return {
      id: `mcp-agent-${resource.id}`,
      resource_id: resource.id,
      status: snapshot.status === 'succeeded' ? 'succeeded' : 'failed',
      message:
        snapshot.error_message ||
        (snapshot.status === 'succeeded' ? 'MCP 连接正常' : 'MCP 连接失败'),
      latency_ms: snapshot.latency_ms ?? 0,
      capabilities: [],
      checked_at: snapshot.created_at
    };
  }
  try {
    return await api.latestResourceConnectionCheck(resource.id);
  } catch (error) {
    if (error instanceof ApiError && error.status === 404) return null;
    throw error;
  }
}

export function prependMCPSnapshot(
  snapshots: Record<string, MCPSnapshot[]>,
  resourceId: string,
  snapshot: MCPSnapshot
) {
  return {
    ...snapshots,
    [resourceId]: [snapshot, ...(snapshots[resourceId] ?? [])]
  };
}
