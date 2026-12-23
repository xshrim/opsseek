import type { Application, ApplicationInstance, Resource } from '../../lib/api';

// PATCH replaces every submitted collection. Leave untouched bindings and endpoints alone.
export function applicationLinkPatch(
  application: Application,
  relations = application.relations,
  dependencies = application.dependencies,
  instances = application.instances
) {
  const changes: Record<string, unknown> = {};
  if (relations !== application.relations)
    changes.relations = relations.map(
      ({ target_application_id, relation_kind, status }) => ({
        target_application_id,
        relation_kind,
        status
      })
    );
  if (dependencies !== application.dependencies)
    changes.dependencies = dependencies.map(
      ({ target_resource_id, dependency_kind, binding, required, status }) => ({
        target_resource_id,
        dependency_kind,
        binding,
        required,
        status
      })
    );
  if (instances !== application.instances)
    changes.instances = instances.map(
      ({
        name,
        runtime_kind,
        target_resource_id,
        selector,
        log_binding,
        status
      }) => ({
        name,
        runtime_kind,
        target_resource_id,
        selector,
        log_binding,
        status
      })
    );
  return changes;
}

export function projectNodeStatus(status: string, eventCount = 0) {
  if (
    status &&
    !['active', 'healthy', 'up', 'normal', 'succeeded', 'warning'].includes(
      status
    )
  )
    return 'danger';
  return eventCount > 0 || status === 'warning' ? 'warning' : 'success';
}

export function projectNodeStatusLabel(status: string, eventCount = 0) {
  return { danger: '异常', warning: '事件', success: '正常' }[
    projectNodeStatus(status, eventCount)
  ];
}

type EndpointInstance = Pick<
  ApplicationInstance,
  'name' | 'endpoints' | 'endpoints_pending'
>;

export function preferredInstanceEndpoint(instances: EndpointInstance[]) {
  const endpoints = instances.find(
    (instance) => instance.endpoints?.length
  )?.endpoints;
  if (!endpoints)
    return instances.some((instance) => instance.endpoints_pending)
      ? '获取中…'
      : '—';
  return (
    endpoints.find((endpoint) => {
      try {
        return !new URL(
          endpoint.includes('://') ? endpoint : 'http://' + endpoint
        ).hostname.includes(':');
      } catch {
        return false;
      }
    }) ?? endpoints[0]
  );
}

export function instanceEndpointsTooltip(instances: EndpointInstance[]) {
  return (
    instances
      .map(
        (instance) =>
          instance.name +
          '\n  ' +
          (instance.endpoints.join('\n  ') ||
            (instance.endpoints_pending ? '正在获取端点' : '未发现端点'))
      )
      .join('\n') || '暂无实例'
  );
}

export type ApplicationRuntimeKind =
  'virtual_machine' | 'containerized' | 'cloud_native';

export type RuntimeResourceKind = 'Host' | 'Docker' | 'Kubernetes';

export const runtimeIcon = (kind: string) => {
  const icons: Record<string, string> = {
    virtual_machine: 'lucide:Server',
    containerized: 'lucide:Container',
    cloud_native: 'lucide:ShipWheel'
  };
  return icons[kind] ?? 'lucide:Server';
};

export type ApplicationResourceCreationRequest = {
  id: string;
  kind: string;
  scopeId: string;
  instanceId?: string;
  coverageTarget?: string;
};

export type ApplicationResourceCreationResult = {
  requestId: string;
  instanceId?: string;
  resource: Resource;
};

export type ApplicationInstanceDraft = {
  id: string;
  persistedId?: string;
  name: string;
  targetResourceId: string;
  selector: Record<string, unknown>;
  logBinding?: Record<string, unknown>;
  status?: string;
};

export type ApplicationDraft = {
  name: string;
  id: string;
  description: string;
  labels: Record<string, string>;
  runtimeKind: ApplicationRuntimeKind;
  externalUid?: string;
  critical: boolean;
  technicalOwnerIds: string[];
  operationsOwnerIds: string[];
  dependencies?: Array<{
    dependency_kind: string;
    target_resource_id: string;
    binding?: Record<string, string>;
    required?: boolean;
  }>;
  relations?: Array<{
    target_application_id: string;
    relation_kind: 'depends_on';
    status?: string;
  }>;
  externalDependencies?: Array<{
    projectName: string;
    applicationName: string;
    endpoint: string;
    description: string;
  }>;
  instances: ApplicationInstanceDraft[];
};

export const runtimeLabel = (kind: ApplicationRuntimeKind) =>
  kind === 'virtual_machine'
    ? 'Host'
    : kind === 'containerized'
      ? 'Docker'
      : 'Kubernetes';

export const runtimeResourceKind = (kind: ApplicationRuntimeKind) =>
  runtimeLabel(kind);

export const matchesSearchFields = (
  searchable: Record<string, string>,
  freeQuery: string,
  fields: Record<string, string>
) =>
  Object.entries(fields).every(
    ([key, value]) =>
      !value ||
      String(searchable[key] ?? '')
        .toLocaleLowerCase()
        .includes(value.toLocaleLowerCase())
  ) &&
  (!freeQuery ||
    Object.values(searchable)
      .join(' ')
      .toLocaleLowerCase()
      .includes(freeQuery.toLocaleLowerCase()));

export const applicationKeywordFromSelector = (
  kind: ApplicationRuntimeKind,
  selector: Record<string, unknown> | undefined
) => {
  if (kind === 'virtual_machine')
    return (
      String(selector?.process_command_line ?? '')
        .trim()
        .split(/\s+/)[0]
        ?.slice(0, 128) ?? ''
    );
  if (kind === 'containerized') return String(selector?.container_name ?? '');
  return '';
};

export const javaArtifactFromCommandLine = (commandLine: string) => {
  const match = commandLine.match(
    /(?:^|\s)-jar\s+(?:"([^"]+\.jar)"|'([^']+\.jar)'|([^\s]+\.jar))/i
  );
  const path = match?.[1] ?? match?.[2] ?? match?.[3] ?? '';
  return path.split(/[\\/]/).at(-1) ?? '';
};

export const preserveConfiguredValue = (current: string, fallback: string) =>
  current.trim() ? current : fallback;

export const normalizeRepositoryBinding = (binding: Record<string, string>) => {
  const result = { ...binding };
  const legacyRevision = result.revision?.trim() ?? '';
  delete result.revision;
  if (legacyRevision && !result.branch && !result.commit_id) {
    if (/^[\da-f]{4,64}$/i.test(legacyRevision))
      result.commit_id = legacyRevision;
    else result.branch = legacyRevision;
  }
  return result;
};

export const slugify = (value: string) => {
  const slug = value
    .trim()
    .toLocaleLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
  return slug || 'application';
};

export const resourcesForRuntime = (
  resources: Resource[],
  kind: ApplicationRuntimeKind
) =>
  resources.filter((resource) => resource.kind === runtimeResourceKind(kind));
