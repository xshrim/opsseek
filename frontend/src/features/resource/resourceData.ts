import { api, ApiError } from '../../lib/api';
import { resourceHasConnector } from '../../lib/resources';
import type {
  ConnectionCheck,
  MCPSnapshot,
  Relation,
  Resource,
  TopologyNode
} from '../../lib/api';

export async function loadResourceRelations(
  resourceId: string,
  signal?: AbortSignal
): Promise<{
  relations: Relation[];
  topology: TopologyNode[];
}> {
  const [relations, topology] = await Promise.all([
    api.relations(resourceId, signal),
    api.topology(resourceId, signal)
  ]);
  return { relations, topology: topology.items };
}

export async function loadResourceConnection(
  resource: Resource,
  signal: AbortSignal
): Promise<{ check: ConnectionCheck | null; snapshots?: MCPSnapshot[] }> {
  if (!resourceHasConnector(resource)) return { check: null };
  const isServer = resource.kind === 'MCP';
  const mcpId = isServer
    ? resource.id
    : resource.subtype?.toLowerCase() === 'agent'
      ? resource.agent_ref
      : undefined;
  if (mcpId) {
    const snapshots = await api.mcpSnapshots(mcpId, signal);
    const [snapshot] = snapshots;
    const label = isServer ? 'MCP Server' : 'MCP';
    const check: ConnectionCheck | null = snapshot
      ? {
          id: isServer ? snapshot.id : `mcp-agent-${resource.id}`,
          resource_id: resource.id,
          status: snapshot.status === 'succeeded' ? 'succeeded' : 'failed',
          message:
            snapshot.error_message ||
            `${label} 连接${snapshot.status === 'succeeded' ? '正常' : '失败'}`,
          latency_ms: snapshot.latency_ms ?? 0,
          capabilities: [],
          checked_at: snapshot.created_at
        }
      : null;
    return isServer ? { check, snapshots } : { check };
  }
  try {
    return {
      check: await api.latestResourceConnectionCheck(resource.id, signal)
    };
  } catch (error) {
    if (error instanceof ApiError && error.status === 404)
      return { check: null };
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
