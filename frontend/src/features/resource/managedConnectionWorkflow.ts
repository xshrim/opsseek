import type { Resource } from '../../lib/api';

export type ManagedConnectionInput = {
  kind: 'Docker' | 'Kubernetes' | 'Host';
  resourceId: string;
  scopeId: string;
  name: string;
  labels: Record<string, string>;
  subtype: 'Direct' | 'Agent';
  agentRef: string;
  config: Record<string, unknown>;
  credential: Record<string, unknown> | null;
};

export type ManagedConnectionOperations = {
  create: (body: Record<string, unknown>) => Promise<Resource>;
  update: (
    resourceId: string,
    body: Record<string, unknown>
  ) => Promise<Resource>;
};

export function managedConnectionBody(
  input: ManagedConnectionInput,
  includeScope: boolean
) {
  return {
    ...(includeScope ? { scope_id: input.scopeId } : {}),
    name: input.name,
    subtype: input.subtype,
    agent_ref: input.subtype === 'Agent' ? input.agentRef : null,
    labels: input.labels,
    config: input.config,
    ...(input.resourceId || input.credential
      ? { credential: input.credential }
      : {})
  };
}

export function saveManagedConnection(
  input: ManagedConnectionInput,
  operations: ManagedConnectionOperations
) {
  return input.resourceId
    ? operations.update(input.resourceId, managedConnectionBody(input, true))
    : operations.create({
        scope_id: input.scopeId,
        kind: input.kind,
        ...managedConnectionBody(input, false)
      });
}
