import type {
  Group,
  Project,
  ResourceRoleDefinition,
  Resource,
  RoleBinding,
  RoleDefinition,
  Team,
  User
} from '../../lib/api';
import { scopeContains, type ScopeChoice } from '../../lib/scope';

export function organizationScopeVisible(
  scopeChoices: ScopeChoice[],
  scopeID: string,
  readableScopeIDs: string[]
) {
  return readableScopeIDs.some((readableScopeID) =>
    scopeContains(scopeChoices, scopeID, readableScopeID)
  );
}

export function userRoleBindings(
  userId: string,
  groups: Group[],
  groupMembers: Record<string, string[]>,
  bindings: RoleBinding[]
) {
  const groupIds = groups
    .filter(
      (group) =>
        group.status === 'active' && groupMembers[group.id]?.includes(userId)
    )
    .map((group) => group.id);
  return bindings.filter(
    (binding) =>
      (binding.subject_type === 'user' && binding.subject_id === userId) ||
      (binding.subject_type === 'group' &&
        groupIds.includes(binding.subject_id))
  );
}

export function userRoleBindingsAtSelection(
  userId: string,
  selection: { kind: 'platform' | 'team' | 'project'; id: string },
  teams: Team[],
  projects: Project[],
  scopeChoices: ScopeChoice[],
  groups: Group[],
  groupMembers: Record<string, string[]>,
  bindings: RoleBinding[]
) {
  const scopeIDs = new Set<string>();
  if (selection.kind === 'platform') {
    scopeChoices.forEach((scope) => scopeIDs.add(scope.id));
  } else if (selection.kind === 'team') {
    const team = teams.find((item) => item.id === selection.id);
    if (team) {
      scopeIDs.add(team.scope.id);
      projects
        .filter((project) => project.team_id === team.id)
        .forEach((project) => scopeIDs.add(project.scope.id));
    }
  } else {
    const project = projects.find((item) => item.id === selection.id);
    if (project) scopeIDs.add(project.scope.id);
  }

  return userRoleBindings(userId, groups, groupMembers, bindings).filter(
    (binding) => scopeIDs.has(binding.scope_id)
  );
}

export function usersAtScopes(
  scopeIds: Array<string | undefined>,
  users: User[],
  bindings: RoleBinding[],
  groups: Group[],
  groupMembers: Record<string, string[]>
) {
  const visibleIds = memberIDsAtScopes(
    scopeIds,
    bindings,
    groups,
    groupMembers
  );
  return users.filter((user) => visibleIds.has(user.id));
}

export function memberIDsAtScopes(
  scopeIds: Array<string | undefined>,
  bindings: RoleBinding[],
  groups: Group[],
  groupMembers: Record<string, string[]>
) {
  const scopes = new Set(scopeIds.filter((id): id is string => Boolean(id)));
  const activeGroups = groups.filter((group) => group.status === 'active');
  const memberIds = activeGroups
    .filter((group) => scopes.has(group.scope_id))
    .flatMap((group) => groupMembers[group.id] ?? []);
  const groupIds = new Set(activeGroups.map((group) => group.id));
  const boundIds = bindings
    .filter((binding) => scopes.has(binding.scope_id))
    .flatMap((binding) =>
      binding.subject_type === 'user'
        ? [binding.subject_id]
        : groupIds.has(binding.subject_id)
          ? (groupMembers[binding.subject_id] ?? [])
          : []
    );
  return new Set([...memberIds, ...boundIds]);
}

export function actorPermissionsAtScope(
  scopeId: string,
  currentUserId: string | undefined,
  isPlatformAdmin: boolean,
  roles: RoleDefinition[],
  groups: Group[],
  groupMembers: Record<string, string[]>,
  bindings: RoleBinding[],
  scopeChoices: ScopeChoice[]
) {
  if (!currentUserId || !scopeId) return [];
  if (isPlatformAdmin) {
    return [...new Set(roles.flatMap((role) => role.permissions.map(String)))];
  }
  const roleIds = new Set(
    userRoleBindings(currentUserId, groups, groupMembers, bindings)
      .filter((binding) =>
        scopeContains(scopeChoices, binding.scope_id, scopeId)
      )
      .map((binding) => binding.role_id)
  );
  return [
    ...new Set(
      roles
        .filter((role) => roleIds.has(role.id))
        .flatMap((role) => role.permissions.map(String))
    )
  ];
}

export function resourceVisibleToScope(
  scopeChoices: ScopeChoice[],
  viewerScopeId: string,
  resourceScopeId: string
) {
  if (!viewerScopeId || !resourceScopeId) return false;
  if (viewerScopeId === resourceScopeId) return true;
  return (
    scopeContains(scopeChoices, viewerScopeId, resourceScopeId) ||
    scopeContains(scopeChoices, resourceScopeId, viewerScopeId)
  );
}

export function viewerResourceRoleAllowed(
  resourceRole: ResourceRoleDefinition
) {
  return !resourceRole.permissions.some((permission) =>
    ['resource:create', 'resource:update', 'resource:delete'].includes(
      String(permission)
    )
  );
}

export function hasResourcePermission(
  resource: Pick<Resource, 'permissions'>,
  permission: 'resource:use' | 'resource:update' | 'resource:delete'
) {
  return resource.permissions?.includes(permission) ?? false;
}

export function resourcePermissionLabel(
  resource: Pick<Resource, 'permissions'>
) {
  if (
    hasResourcePermission(resource, 'resource:update') ||
    hasResourcePermission(resource, 'resource:delete')
  )
    return '可管理';
  return hasResourcePermission(resource, 'resource:use') ? '可使用' : '可查看';
}
