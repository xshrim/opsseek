<script lang="ts">
  import { changedFields } from '../../lib/changes';
  import ModalDialog from '../../components/ModalDialog.svelte';
  import DeleteConfirmationDialog from '../../components/DeleteConfirmationDialog.svelte';
  import { onDestroy, onMount } from 'svelte';
  import {
    ClipboardCheck,
    Copy,
    Pencil,
    Plus,
    Search,
    ShieldCheck,
    Trash2,
    ChevronDown,
    RefreshCw
  } from 'lucide-svelte';
  import EntityBrandIcon from '../../components/EntityBrandIcon.svelte';
  import LoadMore from '../../components/LoadMore.svelte';
  import IconPicker from '../../components/IconPicker.svelte';
  import PasswordInput from '../../components/PasswordInput.svelte';
  import FormField from '../../components/FormField.svelte';
  import FieldLabel from '../../components/FieldLabel.svelte';
  import StatusBadge from '../../components/StatusBadge.svelte';
  import TextInput from '../../components/TextInput.svelte';
  import TextArea from '../../components/TextArea.svelte';
  import DropdownSelect from '../../components/DropdownSelect.svelte';
  import { formatLabels, parseLabels } from '../../lib/labels';
  import AccessManagementWorkbench from './AccessManagementWorkbench.svelte';
  import {
    api,
    type AuditEvent,
    type Group,
    type Project,
    type Resource,
    type ResourceRoleBinding,
    type ResourceRoleDefinition,
    type RoleBinding,
    type RoleDefinition,
    type Team,
    type User
  } from '../../lib/api';
  import { errorMessage as formatErrorMessage } from '../../lib/errorMessage';
  import {
    actorPermissionsAtScope as getActorPermissionsAtScope,
    organizationScopeVisible,
    resourceVisibleToScope as isResourceVisibleToScope,
    userRoleBindings as getUserRoleBindings,
    userRoleBindingsAtSelection as getUserRoleBindingsAtSelection,
    usersAtScopes,
    viewerResourceRoleAllowed as isViewerResourceRoleAllowed
  } from './accessUtils';

  type AccessTab = 'teams' | 'users' | 'roles';
  type DisableTarget = { ids: string[] };
  type NewUserResourceGrant = { resourceID: string; roleID: string };
  type NewUserGrant = {
    scopeType: 'platform' | 'team' | 'project';
    scopeID: string;
    roleID: string;
    resourceGrants: NewUserResourceGrant[];
  };
  type MemberScopeRole = {
    scopeID: string;
    scopeType: 'platform' | 'team' | 'project';
    scopeName: string;
    roleName: string;
  };

  export let accessTab: AccessTab = 'teams';
  export let openCreateTeamRequest = 0;
  export let onCreateTeamRequestHandled: () => void = () => {};
  export let accessSearch = '';
  export let visibleAccessTeams: Team[] = [];
  export let visibleAccessUsers: User[] = [];
  export let accessLoading = false;
  export let accessLoadError = '';
  export let accessCanCreateTeam = false;
  export let accessCanCreateUser = false;
  export let accessCanManageUsers = false;
  export let teams: Team[] = [];
  export let projects: Project[] = [];
  export let selectedTeamId = '';
  export let selectedProjectId = '';
  export let platformName = '平台';
  export let users: User[] = [];
  export let roles: RoleDefinition[] = [];
  export let bindings: RoleBinding[] = [];
  export let groups: Group[] = [];
  export let groupMembers: Record<string, string[]> = {};
  export let resources: Resource[] = [];
  export let resourceRoles: ResourceRoleDefinition[] = [];
  export let resourceBindings: ResourceRoleBinding[] = [];
  export let accessTeamUsers: Record<string, User[]> = {};
  export let accessProjectUsers: Record<string, User[]> = {};
  export let teamAccessExpanded: Record<string, boolean> = {};
  export let onTeamDeleted: (team: Team) => void = () => {};
  export let selectedAccessTeamIds: string[] = [];
  export let selectedAccessUserIds: string[] = [];
  export let teamDialogOpen = false;
  export let teamName = '';
  export let teamDescription = '';
  export let teamIcon = 'lucide:Building';
  export let teamLabels = '';
  export let teamOwnerIds: string[] = [];
  export let userDialogOpen = false;
  export let editingTeam: Team | null = null;
  export let editTeamName = '';
  export let editTeamDescription = '';
  export let editTeamIcon = '';
  export let editTeamLabels = '';
  export let editTeamOwnerIds: string[] = [];
  export let editingUser: User | null = null;
  export let disableTarget: DisableTarget | null = null;
  let deletingTeam: Team | null = null;
  export let newUserID = '';
  export let newUserEmail = '';
  export let newUserPhone = '';
  export let newUserDisplayName = '';
  export let newUserPassword = '';
  export let newUserPasswordMode: 'manual' | 'generated' = 'generated';
  export let createdUserCredentials: {
    id: string;
    password: string;
  } | null = null;
  export let passwordResetCredentials: {
    id: string;
    password: string;
  } | null = null;
  export let newUserGrants: NewUserGrant[] = [];
  export let manageableScopeChoices: Array<{
    id: string;
    type: string;
    name: string;
  }> = [];
  export let scopeChoices: Array<{
    id: string;
    type: string;
    name: string;
    parentId?: string;
  }> = [];
  export let preferredScopeId = '';
  export let currentUser: User | null = null;
  export let isPlatformAdmin = false;
  export let busy = false;
  export let copiedControl:
    'created-password' | 'reset-username' | 'reset-credentials' | null = null;

  let accessSearchQuery = '';
  let expandedAccessSection: 'organization' | 'audit' | 'roles' | '' =
    'organization';
  let auditEvents: AuditEvent[] = [];
  let auditLoading = false;
  let auditLoadError = '';
  let auditLoaded = false;
  let auditCursor: string | null = null;
  let auditLoadingMore = false;
  let auditLoadMoreError = '';
  let teamNameError = '';
  let editTeamNameError = '';
  let newUserIDError = '';
  let newUserPasswordError = '';
  let editUserDisplayNameError = '';
  let userDialogMessage = '';
  let copyFeedbackTimer: number | null = null;

  onDestroy(() => {
    if (copyFeedbackTimer !== null) window.clearTimeout(copyFeedbackTimer);
  });

  function showCopied(control: NonNullable<typeof copiedControl>) {
    copiedControl = control;
    if (copyFeedbackTimer !== null) window.clearTimeout(copyFeedbackTimer);
    copyFeedbackTimer = window.setTimeout(() => {
      if (copiedControl === control) copiedControl = null;
      copyFeedbackTimer = null;
    }, 1800);
  }

  $: ownerOptions = users
    .filter((user) => user.status === 'active')
    .map((user) => ({
      value: user.id,
      label: user.name,
      description: user.id
    }));

  $: organizationReadScopeIDs = scopeChoices
    .filter((scope) =>
      getActorPermissionsAtScope(
        scope.id,
        currentUser?.id,
        isPlatformAdmin,
        roles,
        groups,
        groupMembers,
        bindings,
        scopeChoices
      ).includes('organization:read')
    )
    .map((scope) => scope.id);
  $: platformScope = scopeChoices.find((scope) => scope.type === 'platform');
  $: accessCanViewPlatform =
    isPlatformAdmin ||
    Boolean(
      platformScope &&
      organizationScopeVisible(
        scopeChoices,
        platformScope.id,
        organizationReadScopeIDs
      )
    );
  $: manageableScopeChoices = isPlatformAdmin
    ? scopeChoices
    : scopeChoices.filter((scope) =>
        actorPermissionsAtScope(scope.id).includes('member:grant')
      );
  $: accessSearchQuery = accessSearch.trim().toLowerCase();
  $: visibleAccessUsers = users.filter((user) => {
    if (!accessSearchQuery) return true;
    return [user.name, user.id, user.email, user.phone]
      .filter(Boolean)
      .some((value) => value.toLowerCase().includes(accessSearchQuery));
  });
  $: scopedTeamID =
    selectedTeamId ||
    projects.find((project) => project.id === selectedProjectId)?.team_id ||
    '';
  $: visibleAccessTeams = teams.filter((team) => {
    if (scopedTeamID && team.id !== scopedTeamID) return false;
    if (
      !isPlatformAdmin &&
      !organizationScopeVisible(
        scopeChoices,
        team.scope.id,
        organizationReadScopeIDs
      )
    )
      return false;
    if (!accessSearchQuery) return true;
    return [team.name, team.description, team.status].some((value) =>
      value.toLowerCase().includes(accessSearchQuery)
    );
  });
  $: accessVisibleProjects = projects.filter(
    (project) =>
      visibleAccessTeams.some((team) => team.id === project.team_id) &&
      (!selectedProjectId || project.id === selectedProjectId) &&
      (isPlatformAdmin ||
        organizationScopeVisible(
          scopeChoices,
          project.scope.id,
          organizationReadScopeIDs
        ))
  );
  $: accessCanManageUsers = manageableScopeChoices.length > 0;
  $: accessCanCreateUser =
    isPlatformAdmin ||
    accessCanManageUsers ||
    userRoleBindings(currentUser?.id ?? '').some((binding) =>
      ['PlatformAdmin', 'TeamAdmin', 'ProjectAdmin'].includes(binding.role_name)
    );
  $: accessCanCreateTeam = isPlatformAdmin;
  $: accessProjectUsers = Object.fromEntries(
    projects.map((project) => [
      project.id,
      usersAtScopes(
        [
          teams.find((team) => team.id === project.team_id)?.scope.id,
          project.scope.id
        ],
        users,
        bindings,
        groups,
        groupMembers
      )
    ])
  );
  $: accessTeamUsers = Object.fromEntries(
    teams.map((team) => [
      team.id,
      usersAtScopes(
        [
          team.scope.id,
          ...projects
            .filter((project) => project.team_id === team.id)
            .map((project) => project.scope.id)
        ],
        users,
        bindings,
        groups,
        groupMembers
      )
    ])
  );

  function describeError(error: unknown, fallback: string) {
    return formatErrorMessage(error, fallback, {
      forbidden: '当前账号没有执行此操作的权限。',
      unauthorized: '会话已过期，请重新登录。'
    });
  }
  async function action(operation: () => Promise<void>) {
    busy = true;
    onError('');
    try {
      await operation();
    } catch (error) {
      onError(describeError(error, '操作失败'));
    } finally {
      busy = false;
    }
  }
  async function loadAccess() {
    accessLoading = true;
    accessLoadError = '';
    try {
      const result = await Promise.allSettled([
        api.userOptions(),
        api.groups(),
        api.roles(),
        api.bindings(),
        api.resourceRoles(),
        api.resourceBindings()
      ]);
      users = result[0].status === 'fulfilled' ? result[0].value : [];
      groups = result[1].status === 'fulfilled' ? result[1].value : [];
      roles = result[2].status === 'fulfilled' ? result[2].value : [];
      bindings = result[3].status === 'fulfilled' ? result[3].value : [];
      resourceRoles = result[4].status === 'fulfilled' ? result[4].value : [];
      resourceBindings =
        result[5].status === 'fulfilled' ? result[5].value : [];
      groupMembers = Object.fromEntries(
        groups.map((group) => [group.id, group.member_ids ?? []])
      );
      const rejectedItems = result
        .map((item, index) => (item.status === 'rejected' ? index : -1))
        .filter((index) => index >= 0);
      if (rejectedItems.length > 0) {
        const names = [
          '用户',
          '成员组',
          '角色',
          '角色授权',
          '资源角色',
          '资源授权'
        ];
        accessLoadError = `管理数据加载不完整：${rejectedItems.map((index) => names[index]).join('、')}。`;
      }
      if (newUserGrants.length === 0) resetUserDialog();
    } catch {
      accessLoadError = '成员和角色数据加载失败，请重试。';
    } finally {
      accessLoading = false;
    }
  }
  onMount(() => {
    void loadAccess();
  });

  function toggleAccessSection(section: 'organization' | 'audit' | 'roles') {
    expandedAccessSection = expandedAccessSection === section ? '' : section;
    if (
      section === 'audit' &&
      expandedAccessSection === 'audit' &&
      !auditLoaded
    )
      void loadAuditLogs();
  }

  async function loadAuditLogs() {
    auditLoading = true;
    auditLoadError = '';
    auditLoadMoreError = '';
    try {
      const result = await api.auditLogs();
      auditEvents = result.items;
      auditCursor = result.next;
      auditLoaded = true;
    } catch (error) {
      auditLoadError = describeError(error, '审计记录加载失败');
    } finally {
      auditLoading = false;
    }
  }

  async function loadMoreAuditLogs() {
    if (auditLoadingMore || !auditCursor) return;
    auditLoadingMore = true;
    auditLoadMoreError = '';
    try {
      const result = await api.auditLogs(auditCursor);
      auditEvents = [...auditEvents, ...result.items];
      auditCursor = result.next;
    } catch (error) {
      auditLoadMoreError = describeError(error, '更多审计记录加载失败');
    } finally {
      auditLoadingMore = false;
    }
  }

  function auditActorName(userID: string) {
    const user = users.find((item) => item.id === userID);
    return user?.name || userID || '系统';
  }

  function auditTime(value: string) {
    return value ? new Date(value).toLocaleString() : '—';
  }
  function auditDetailValue(value: unknown) {
    if (typeof value === 'string') return value;
    if (value === null) return 'null';
    if (value === undefined) return '—';
    return JSON.stringify(value, null, 2) ?? String(value);
  }
  // The parent clears the request after it is consumed, so remounting this
  // page cannot replay a dialog that was already opened and closed.
  let handledCreateTeamRequest = 0;
  $: if (openCreateTeamRequest > handledCreateTeamRequest) {
    handledCreateTeamRequest = openCreateTeamRequest;
    accessTab = 'teams';
    openTeamDialog();
    onCreateTeamRequestHandled();
  }
  function scopeType(id: string) {
    return scopeChoices.find((scope) => scope.id === id)?.type ?? 'scope';
  }
  function scopeName(id: string) {
    return (
      scopeChoices.find((scope) => scope.id === id)?.name ?? id.slice(0, 8)
    );
  }
  function userRoleBindings(userID: string) {
    return getUserRoleBindings(userID, groups, groupMembers, bindings);
  }
  function userRoles(userID: string) {
    return [
      ...new Set(userRoleBindings(userID).map((binding) => binding.role_name))
    ];
  }
  function roleLabel(name: string) {
    const labels: Record<string, string> = {
      PlatformAdmin: '平台管理员',
      PlatformOperator: '平台操作员',
      PlatformViewer: '平台观察员',
      TeamAdmin: '团队管理员',
      TeamOperator: '团队操作员',
      TeamViewer: '团队观察员',
      ProjectAdmin: '项目管理员',
      ProjectOperator: '项目操作员',
      ProjectViewer: '项目观察员',
      PlatformNotificationChannelManager: '平台通知通道管理员',
      TeamNotificationChannelManager: '团队通知通道管理员',
      ProjectNotificationChannelManager: '项目通知通道管理员',
      PlatformNotificationRuleManager: '平台通知规则管理员',
      TeamNotificationRuleManager: '团队通知规则管理员',
      ProjectNotificationRuleManager: '项目通知规则管理员',
      ResourceAdmin: '资源管理员',
      ResourceOperator: '资源操作员',
      ResourceViewer: '资源观察员'
    };
    return labels[name] ?? name;
  }
  function memberPermissionRoleLabel(name: string) {
    if (name.endsWith('Admin')) return '管理员';
    if (name.endsWith('Operator')) return '操作员';
    if (name.endsWith('Viewer')) return '观察员';
    return roleLabel(name);
  }
  function grantRoleLabel(name: string) {
    const labels: Record<string, string> = {
      PlatformAdmin: '管理员',
      PlatformOperator: '操作员',
      PlatformViewer: '观察员',
      TeamAdmin: '管理员',
      TeamOperator: '操作员',
      TeamViewer: '观察员',
      ProjectAdmin: '管理员',
      ProjectOperator: '操作员',
      ProjectViewer: '观察员'
    };
    return labels[name] ?? roleLabel(name);
  }
  function roleCatalogSortKey(role: RoleDefinition) {
    const scopeOrder: Record<string, number> = {
      platform: 0,
      team: 1,
      project: 2
    };
    const roleOrder = role.name.endsWith('Admin')
      ? 0
      : role.name.endsWith('Operator')
        ? 1
        : role.name.endsWith('Viewer')
          ? 2
          : 9;
    return `${String(scopeOrder[role.scope_type] ?? 9).padStart(2, '0')}:${String(roleOrder).padStart(2, '0')}:${role.name}`;
  }
  $: orderedRoles = [...roles].sort((left, right) =>
    roleCatalogSortKey(left).localeCompare(roleCatalogSortKey(right))
  );
  function grantScopeLabel(type: NewUserGrant['scopeType']) {
    return { platform: '平台', team: '团队', project: '项目' }[type];
  }
  function roleDominatesClient(
    stronger: RoleDefinition,
    weaker: RoleDefinition
  ) {
    return (
      stronger.scope_type === weaker.scope_type &&
      weaker.permissions.every((permission) =>
        stronger.permissions.includes(permission)
      )
    );
  }
  function strongerRole(
    first: RoleDefinition,
    second: RoleDefinition | undefined
  ) {
    if (!second || roleDominatesClient(first, second)) return first;
    if (roleDominatesClient(second, first)) return second;
    return first.permissions.length >= second.permissions.length
      ? first
      : second;
  }
  function resourceRoleDominatesClient(
    stronger: ResourceRoleDefinition,
    weaker: ResourceRoleDefinition
  ) {
    return weaker.permissions.every((permission) =>
      stronger.permissions.includes(permission)
    );
  }
  function strongerResourceRole(
    first: ResourceRoleDefinition,
    second: ResourceRoleDefinition | undefined
  ) {
    if (!second || resourceRoleDominatesClient(first, second)) return first;
    if (resourceRoleDominatesClient(second, first)) return second;
    return first.permissions.length >= second.permissions.length
      ? first
      : second;
  }
  function scopeAlreadyGranted(scopeID: string, currentIndex = -1) {
    return newUserGrants.some(
      (grant, index) => index !== currentIndex && grant.scopeID === scopeID
    );
  }
  function resourceGrantViewerRole(type: string) {
    return (
      (
        {
          platform: 'PlatformViewer',
          team: 'TeamViewer',
          project: 'ProjectViewer'
        } as Record<string, string>
      )[type] ?? ''
    );
  }
  function roleScopeLabel(type: string) {
    return (
      (
        {
          platform: '平台',
          team: '团队',
          project: '项目',
          resource: '资源级'
        } as Record<string, string>
      )[type] ?? type
    );
  }
  function userPermissions(userID: string) {
    const roleIDs = new Set(
      userRoleBindings(userID).map((binding) => binding.role_id)
    );
    return [
      ...new Set(
        roles
          .filter((role) => roleIDs.has(role.id))
          .flatMap((role) => role.permissions.map(String))
      )
    ];
  }
  function permissionDescription(permission: string) {
    const descriptions: Record<string, string> = {
      'organization:read': '查看组织、平台和级别信息',
      'team:manage': '创建、编辑和停用团队',
      'project:manage': '创建、编辑和停用项目',
      'member:grant': '管理用户、用户组和角色授权',
      'resource:read': '查看资源列表、配置和详情',
      'resource:create': '创建资源',
      'resource:update': '编辑资源配置',
      'resource:delete': '删除或停用资源',
      'resource:use': '使用资源执行连接测试或业务调用',
      'engine:manage': '管理 AI 引擎及其级别内的默认 Provider',
      'relation:manage': '管理资源之间的关联关系',
      'diagnosis:start': '启动 AI 诊断',
      'diagnosis:read': '查看诊断记录和结果',
      'inspection:manage': '管理自动巡检任务',
      'inspection:execute': '执行自动巡检',
      'notification:read': '查看通知通道和规则摘要',
      'notification:channel:manage': '管理通知通道和凭据',
      'notification:channel:use': '在规则中使用本级及继承的通道',
      'notification:rule:manage': '管理通知规则、时段和目标',
      'notification:delivery:read': '查看投递记录，正文另需巡检管理权限',
      'notification:test': '测试本级通知通道',
      'notification:retry': '重试本级失败投递',
      'audit:read': '查看审计日志'
    };
    return descriptions[permission] ?? '暂无权限说明';
  }
  function actorPermissionsAtScope(scopeID: string) {
    return getActorPermissionsAtScope(
      scopeID,
      currentUser?.id,
      isPlatformAdmin,
      roles,
      groups,
      groupMembers,
      bindings,
      scopeChoices
    );
  }
  function grantableRolesForScope(scopeID: string) {
    if (!scopeID) return [];
    const permissions = new Set(actorPermissionsAtScope(scopeID));
    return roles.filter(
      (role) =>
        role.scope_type === scopeType(scopeID) &&
        role.permissions.every((permission) => permissions.has(permission))
    );
  }
  function canManageTeam(_team: Team) {
    return isPlatformAdmin;
  }
  function canManageUser(user: User) {
    return (
      user.can_manage ?? (accessCanManageUsers && user.id !== currentUser?.id)
    );
  }
  function userScopeNames(userID: string) {
    return [
      ...new Set(
        userRoleBindings(userID).map((binding) => scopeName(binding.scope_id))
      )
    ];
  }
  function memberScopeRoles(
    userID: string,
    selection: { kind: 'platform' | 'team' | 'project'; id: string }
  ): MemberScopeRole[] {
    const seen = new Set<string>();
    const typeOrder: Record<string, number> = {
      platform: 0,
      team: 1,
      project: 2
    };
    return getUserRoleBindingsAtSelection(
      userID,
      selection,
      teams,
      projects,
      scopeChoices,
      groups,
      groupMembers,
      bindings
    )
      .filter((binding) => {
        const key = `${binding.scope_id}:${binding.role_id}`;
        if (seen.has(key)) return false;
        seen.add(key);
        return true;
      })
      .map((binding) => ({
        scopeID: binding.scope_id,
        scopeType: scopeType(binding.scope_id) as MemberScopeRole['scopeType'],
        scopeName: memberScopeName(binding.scope_id),
        roleName: memberPermissionRoleLabel(binding.role_name)
      }))
      .sort((left, right) => {
        const leftType =
          scopeChoices.find((scope) => scope.id === left.scopeID)?.type ?? '';
        const rightType =
          scopeChoices.find((scope) => scope.id === right.scopeID)?.type ?? '';
        return (
          (typeOrder[leftType] ?? 9) - (typeOrder[rightType] ?? 9) ||
          left.scopeName.localeCompare(right.scopeName) ||
          left.roleName.localeCompare(right.roleName)
        );
      });
  }
  function memberScopeName(scopeID: string) {
    const scope = scopeChoices.find((item) => item.id === scopeID);
    if (!scope) return scopeID;
    if (scope.type !== 'project')
      return scope.type === 'platform' ? platformName : scope.name;
    const project = projects.find((item) => item.scope.id === scopeID);
    const team = project && teams.find((item) => item.id === project.team_id);
    return team ? `${team.name} / ${project.name}` : scope.name;
  }
  function resourceVisibleToScope(
    viewerScopeID: string,
    resourceScopeID: string
  ) {
    return isResourceVisibleToScope(
      scopeChoices,
      viewerScopeID,
      resourceScopeID
    );
  }
  function viewerResourceRoleAllowed(resourceRole: ResourceRoleDefinition) {
    return isViewerResourceRoleAllowed(resourceRole);
  }

  export let onNotice: (message: string) => void = () => {};
  export let onError: (message: string) => void = () => {};

  function toggleTeamAccess(id: string) {
    teamAccessExpanded = {
      ...teamAccessExpanded,
      [id]: !teamAccessExpanded[id]
    };
  }
  function requestDisable(ids: string[]) {
    if (ids.length > 0) disableTarget = { ids: [...ids] };
  }
  async function confirmDisable() {
    if (!disableTarget) return;
    const target = disableTarget;
    await action(async () => {
      const updated = await Promise.all(
        target.ids.map((id) => api.updateUser(id, { status: 'disabled' }))
      );
      const byID = new Map(updated.map((user) => [user.id, user]));
      users = users.map((user) => byID.get(user.id) ?? user);
      selectedAccessUserIds = [];
      disableTarget = null;
      onNotice(`${target.ids.length} 个用户已禁用`);
    });
  }
  async function confirmTeamDelete() {
    if (!deletingTeam) return;
    const team = deletingTeam;
    await action(async () => {
      await api.deleteTeam(team.id, team.name);
      teams = teams.filter((item) => item.id !== team.id);
      selectedAccessTeamIds = selectedAccessTeamIds.filter(
        (id) => id !== team.id
      );
      onTeamDeleted(team);
      deletingTeam = null;
      onNotice(
        `团队“${team.name}”及其项目、应用和范围配置已删除；关联资源已保留至上级范围`
      );
    });
  }
  function resetUserDialog() {
    newUserID = '';
    newUserEmail = '';
    newUserPhone = '';
    newUserDisplayName = '';
    newUserPassword = '';
    newUserPasswordMode = 'generated';
    createdUserCredentials = null;
    userDialogMessage = '';
    newUserIDError = '';
    newUserPasswordError = '';
    const preferred =
      scopeChoices.find((scope) => scope.id === preferredScopeId) ??
      manageableScopeChoices[0];
    newUserGrants = preferred
      ? [
          {
            scopeType: preferred.type as NewUserGrant['scopeType'],
            scopeID: preferred.id,
            roleID: '',
            resourceGrants: []
          }
        ]
      : [];
  }
  function addNewUserGrant() {
    const scope = manageableScopeChoices.find(
      (item) => !scopeAlreadyGranted(item.id)
    );
    if (scope)
      newUserGrants = [
        ...newUserGrants,
        {
          scopeType: scope.type as NewUserGrant['scopeType'],
          scopeID: scope.id,
          roleID: '',
          resourceGrants: []
        }
      ];
  }
  function updateNewUserGrant(index: number, updates: Partial<NewUserGrant>) {
    newUserGrants = newUserGrants.map((grant, i) =>
      i === index ? { ...grant, ...updates } : grant
    );
  }
  function chooseNewUserGrantType(
    index: number,
    type: NewUserGrant['scopeType']
  ) {
    const scope = newUserGrantScopes(type, index)[0];
    updateNewUserGrant(index, {
      scopeType: type,
      scopeID: scope?.id ?? '',
      roleID: '',
      resourceGrants: []
    });
  }
  function removeNewUserGrant(index: number) {
    newUserGrants = newUserGrants.filter((_, i) => i !== index);
  }
  function newUserGrantScopes(
    type: NewUserGrant['scopeType'],
    currentIndex = -1
  ) {
    return manageableScopeChoices.filter(
      (scope) =>
        scope.type === type && !scopeAlreadyGranted(scope.id, currentIndex)
    );
  }
  function newUserGrantRoles(grant: NewUserGrant) {
    return grantableRolesForScope(grant.scopeID);
  }
  function newUserGrantIsScopeViewer(grant: NewUserGrant) {
    return (
      roles.find((role) => role.id === grant.roleID)?.name ===
      resourceGrantViewerRole(grant.scopeType)
    );
  }
  function resourceAlreadyGranted(
    grant: NewUserGrant,
    resourceID: string,
    currentIndex = -1
  ) {
    return grant.resourceGrants.some(
      (item, index) => index !== currentIndex && item.resourceID === resourceID
    );
  }
  function newUserGrantResources(grant: NewUserGrant, currentIndex = -1) {
    return resources.filter(
      (resource) =>
        resourceVisibleToScope(grant.scopeID, resource.scope_id) &&
        !resourceAlreadyGranted(grant, resource.id, currentIndex)
    );
  }
  function newUserGrantResourceRoles(grant: NewUserGrant) {
    return resourceRoles.filter(
      (role) =>
        viewerResourceRoleAllowed(role) &&
        role.permissions.every((permission) =>
          actorPermissionsAtScope(grant.scopeID).includes(String(permission))
        )
    );
  }
  function userResourceGrantsForScope(scopeID: string) {
    const strongestByResource = new Map<string, ResourceRoleBinding>();
    for (const binding of resourceBindings) {
      if (
        binding.subject_type !== 'user' ||
        binding.subject_id !== editingUser?.id
      )
        continue;
      const resource = resources.find(
        (item) => item.id === binding.resource_id
      );
      if (!resource || !resourceVisibleToScope(scopeID, resource.scope_id))
        continue;
      const current = strongestByResource.get(binding.resource_id);
      const nextRole = resourceRoles.find(
        (role) => role.id === binding.role_id
      );
      const currentRole =
        current && resourceRoles.find((role) => role.id === current.role_id);
      if (
        !current ||
        (nextRole && strongerResourceRole(nextRole, currentRole) === nextRole)
      ) {
        strongestByResource.set(binding.resource_id, binding);
      }
    }
    return [...strongestByResource.values()].map((binding) => ({
      resourceID: binding.resource_id,
      roleID: binding.role_id
    }));
  }
  function addNewUserResourceGrant(index: number) {
    const grant = newUserGrants[index];
    if (grant)
      updateNewUserGrant(index, {
        resourceGrants: [
          ...grant.resourceGrants,
          { resourceID: '', roleID: '' }
        ]
      });
  }
  function updateNewUserResourceGrant(
    gi: number,
    ri: number,
    updates: Partial<NewUserResourceGrant>
  ) {
    const grant = newUserGrants[gi];
    if (grant)
      updateNewUserGrant(gi, {
        resourceGrants: grant.resourceGrants.map((item, i) =>
          i === ri ? { ...item, ...updates } : item
        )
      });
  }
  function removeNewUserResourceGrant(gi: number, ri: number) {
    const grant = newUserGrants[gi];
    if (grant)
      updateNewUserGrant(gi, {
        resourceGrants: grant.resourceGrants.filter((_, i) => i !== ri)
      });
  }
  function updateNewUserID(value: string) {
    if (!newUserDisplayName || newUserDisplayName === newUserID)
      newUserDisplayName = value;
    newUserID = value;
    if (value.trim()) newUserIDError = '';
  }
  function openTeamDialog() {
    teamName = '';
    teamDescription = '';
    teamIcon = 'lucide:Building';
    teamLabels = '';
    teamOwnerIds = [];
    teamNameError = '';
    teamDialogOpen = true;
  }
  function openEditTeam(team: Team) {
    editingTeam = team;
    editTeamName = team.name;
    editTeamDescription = team.description;
    editTeamIcon = team.icon;
    editTeamLabels = formatLabels(team.labels);
    editTeamOwnerIds = [...(team.owner_ids ?? [])];
    editTeamNameError = '';
  }
  function openEditUser(user: User) {
    editingUser = user;
    newUserID = user.id;
    newUserEmail = user.email;
    newUserPhone = user.phone;
    newUserDisplayName = user.name;
    newUserPassword = '';
    newUserPasswordMode = 'generated';
    userDialogMessage = '';
    createdUserCredentials = null;
    passwordResetCredentials = null;
    newUserIDError = '';
    newUserPasswordError = '';
    const direct = bindings.filter(
      (binding) =>
        binding.subject_type === 'user' && binding.subject_id === user.id
    );
    const strongestByScope = new Map<string, RoleBinding>();
    for (const binding of direct) {
      if (
        !manageableScopeChoices.some((scope) => scope.id === binding.scope_id)
      )
        continue;
      const current = strongestByScope.get(binding.scope_id);
      const nextRole = roles.find((role) => role.id === binding.role_id);
      const currentRole =
        current && roles.find((role) => role.id === current.role_id);
      if (
        !current ||
        (nextRole && strongerRole(nextRole, currentRole) === nextRole)
      ) {
        strongestByScope.set(binding.scope_id, binding);
      }
    }
    newUserGrants = [...strongestByScope.values()].map((binding) => {
      const scope = manageableScopeChoices.find(
        (item) => item.id === binding.scope_id
      )!;
      const isViewer =
        roles.find((role) => role.id === binding.role_id)?.name ===
        resourceGrantViewerRole(scope.type);
      return {
        scopeType: scope.type as NewUserGrant['scopeType'],
        scopeID: scope.id,
        roleID: binding.role_id,
        resourceGrants: isViewer ? userResourceGrantsForScope(scope.id) : []
      };
    });
    if (newUserGrants.length === 0) {
      const preferred =
        manageableScopeChoices.find((scope) =>
          direct.some((binding) => binding.scope_id === scope.id)
        ) ?? manageableScopeChoices[0];
      newUserGrants = preferred
        ? [
            {
              scopeType: preferred.type as NewUserGrant['scopeType'],
              scopeID: preferred.id,
              roleID: '',
              resourceGrants: []
            }
          ]
        : [];
    }
  }
  async function createTeam() {
    if (busy) return;
    teamNameError = teamName.trim() ? '' : '请填写团队名称。';
    if (teamNameError) return;
    await action(async () => {
      const created = await api.createTeam({
        name: teamName,
        description: teamDescription,
        icon: teamIcon,
        labels: parseLabels(teamLabels),
        owner_ids: teamOwnerIds
      });
      teams = [...teams.filter((team) => team.id !== created.id), created];
      teamDialogOpen = false;
      onNotice(`团队“${created.name}”已创建`);
    });
  }
  async function createUser() {
    userDialogMessage = '';
    newUserIDError = newUserID.trim() ? '' : '请填写用户 ID。';
    newUserPasswordError =
      newUserPasswordMode === 'manual'
        ? newUserPassword.length >= 8
          ? ''
          : newUserPassword
            ? '密码至少需要 8 位。'
            : '请填写一次性密码。'
        : '';
    if (newUserIDError || newUserPasswordError) return;
    await action(async () => {
      const result = await api.createUser({
        id: newUserID,
        email: newUserEmail,
        phone: newUserPhone,
        name: newUserDisplayName,
        password: newUserPassword,
        password_mode: newUserPasswordMode,
        grants: newUserGrants.map((grant) => ({
          scope_id: grant.scopeID,
          role_id: grant.roleID,
          resource_grants: grant.resourceGrants.map((item) => ({
            resource_id: item.resourceID,
            role_id: item.roleID
          }))
        }))
      });
      users = [...users, result.user];
      bindings = [...bindings, ...result.bindings];
      createdUserCredentials = {
        id: result.user.id,
        password: result.one_time_password
      };
      userDialogMessage = `用户“${result.user.name}”创建成功，请复制一次性密码并妥善保存。`;
    });
  }
  async function saveTeam() {
    if (!editingTeam) return;
    editTeamNameError = editTeamName.trim() ? '' : '请填写团队名称。';
    if (editTeamNameError) return;
    await action(async () => {
      const editingTeamChanges = changedFields(editingTeam!, {
        name: editTeamName,
        description: editTeamDescription,
        icon: editTeamIcon,
        labels: parseLabels(editTeamLabels),
        owner_ids: editTeamOwnerIds
      });
      const updated = Object.keys(editingTeamChanges).length
        ? await api.updateTeam(editingTeam!.id, editingTeamChanges)
        : editingTeam!;
      teams = teams.map((team) => (team.id === updated.id ? updated : team));
      editingTeam = null;
      onNotice(`团队“${updated.name}”已更新`);
    });
  }
  async function saveUser() {
    editUserDisplayNameError = newUserDisplayName.trim()
      ? ''
      : '请填写显示名。';
    const grantsValid =
      newUserGrants.length > 0 &&
      newUserGrants.every(
        (grant) =>
          grant.scopeID &&
          grant.roleID &&
          grant.resourceGrants.every((item) => item.resourceID && item.roleID)
      );
    if (!editingUser || editUserDisplayNameError || !grantsValid) return;
    await action(async () => {
      const userID = editingUser!.id;
      const editingUserChanges = changedFields(editingUser!, {
        name: newUserDisplayName,
        email: newUserEmail,
        phone: newUserPhone
      });
      const updatedUser = Object.keys(editingUserChanges).length
        ? await api.updateUser(userID, editingUserChanges)
        : editingUser!;
      const manageableIDs = new Set(
        manageableScopeChoices.map((scope) => scope.id)
      );
      const existingBindings = bindings.filter(
        (binding) =>
          binding.subject_type === 'user' && binding.subject_id === userID
      );
      const desiredBindings = newUserGrants.flatMap((grant) =>
        grant.scopeID && grant.roleID
          ? [{ scopeID: grant.scopeID, roleID: grant.roleID }]
          : []
      );
      const desiredBindingKeys = new Set(
        desiredBindings.map((binding) => `${binding.scopeID}:${binding.roleID}`)
      );
      for (const binding of existingBindings) {
        if (
          manageableIDs.has(binding.scope_id) &&
          !desiredBindingKeys.has(`${binding.scope_id}:${binding.role_id}`)
        )
          await api.deleteBinding(binding.id);
      }
      const createdBindings: RoleBinding[] = [];
      for (const desired of desiredBindings) {
        const existing = existingBindings.find(
          (binding) =>
            binding.scope_id === desired.scopeID &&
            binding.role_id === desired.roleID
        );
        if (!existing)
          createdBindings.push(
            await api.createBinding({
              subject_type: 'user',
              subject_id: userID,
              role_id: desired.roleID,
              scope_id: desired.scopeID
            })
          );
      }
      const desiredResources = newUserGrants.flatMap((grant) =>
        grant.resourceGrants
          .filter((item) => item.resourceID && item.roleID)
          .map((item) => ({ resourceID: item.resourceID, roleID: item.roleID }))
      );
      const existingResources = resourceBindings.filter(
        (binding) =>
          binding.subject_type === 'user' && binding.subject_id === userID
      );
      const desiredResourceKeys = new Set(
        desiredResources.map((item) => `${item.resourceID}:${item.roleID}`)
      );
      for (const binding of existingResources) {
        const resource = resources.find(
          (item) => item.id === binding.resource_id
        );
        const manageableResource = resource
          ? [...manageableIDs].some((scopeID) =>
              resourceVisibleToScope(scopeID, resource.scope_id)
            )
          : false;
        if (
          manageableResource &&
          !desiredResourceKeys.has(`${binding.resource_id}:${binding.role_id}`)
        )
          await api.deleteResourceBinding(binding.id);
      }
      const createdResources: ResourceRoleBinding[] = [];
      for (const desired of desiredResources) {
        const existing = existingResources.find(
          (binding) =>
            binding.resource_id === desired.resourceID &&
            binding.role_id === desired.roleID
        );
        if (!existing)
          createdResources.push(
            await api.createResourceBinding({
              subject_type: 'user',
              subject_id: userID,
              role_id: desired.roleID,
              resource_id: desired.resourceID
            })
          );
      }
      users = users.map((user) =>
        user.id === updatedUser.id ? updatedUser : user
      );
      bindings = [
        ...bindings.filter(
          (binding) =>
            !existingBindings.some(
              (old) =>
                old.id === binding.id &&
                manageableIDs.has(old.scope_id) &&
                !desiredBindingKeys.has(`${old.scope_id}:${old.role_id}`)
            )
        ),
        ...createdBindings
      ];
      resourceBindings = [
        ...resourceBindings.filter(
          (binding) =>
            !existingResources.some(
              (old) =>
                old.id === binding.id &&
                !desiredResourceKeys.has(`${old.resource_id}:${old.role_id}`)
            )
        ),
        ...createdResources
      ];
      editingUser = null;
      onNotice('用户信息和授权已更新');
    });
  }
  async function resetManagedUserPassword() {
    if (!editingUser) return;
    await action(async () => {
      const result = await api.resetUserPassword(editingUser!.id);
      passwordResetCredentials = {
        id: editingUser!.id,
        password: result.one_time_password
      };
      userDialogMessage = '一次性密码已生成，请复制并妥善保存。';
    });
  }
  async function copyOneTimePassword() {
    if (!createdUserCredentials) return;
    try {
      await navigator.clipboard.writeText(createdUserCredentials.password);
      showCopied('created-password');
    } catch {
      onError('无法访问剪贴板，请手动复制。');
    }
  }
  async function copyPasswordResetCredentials(includePassword: boolean) {
    if (!passwordResetCredentials) return;
    try {
      await navigator.clipboard.writeText(
        includePassword
          ? `用户 ID：${passwordResetCredentials.id}\n一次性密码：${passwordResetCredentials.password}`
          : passwordResetCredentials.id
      );
      showCopied(includePassword ? 'reset-credentials' : 'reset-username');
    } catch {
      onError('无法访问剪贴板，请手动复制。');
    }
  }
</script>

<section class="access-page">
  <section class="access-accordion-panel panel">
    <button
      class="access-accordion-heading"
      type="button"
      aria-expanded={expandedAccessSection === 'organization'}
      on:click={() => toggleAccessSection('organization')}
    >
      <span
        ><strong
          >组织 <small class="access-heading-code">ORGANIZATION</small></strong
        ><small>团队、项目与成员管理</small></span
      >
      <ChevronDown
        size={17}
        class={expandedAccessSection === 'organization' ? 'expanded' : ''}
      />
    </button>
    {#if expandedAccessSection === 'organization'}
      <div class="access-accordion-content access-organization-content">
        <AccessManagementWorkbench
          bind:selectedAccessUserIds
          {visibleAccessTeams}
          {visibleAccessUsers}
          projects={accessVisibleProjects}
          {scopeChoices}
          {resourceBindings}
          {groups}
          {groupMembers}
          {selectedTeamId}
          {selectedProjectId}
          canViewPlatform={accessCanViewPlatform}
          {accessTeamUsers}
          {accessProjectUsers}
          {teamAccessExpanded}
          {accessLoading}
          {accessLoadError}
          {accessCanCreateTeam}
          {accessCanCreateUser}
          {busy}
          {currentUser}
          onAddTeam={openTeamDialog}
          onAddUser={() => {
            resetUserDialog();
            userDialogOpen = true;
          }}
          onEditTeam={openEditTeam}
          onDeleteTeam={(team) => (deletingTeam = team)}
          onEditUser={openEditUser}
          onDisable={requestDisable}
          onToggleTeam={toggleTeamAccess}
          onReload={loadAccess}
          {canManageTeam}
          {canManageUser}
          userScopeRoles={memberScopeRoles}
        />
      </div>
    {/if}
  </section>

  <section class="access-accordion-panel panel">
    <button
      class="access-accordion-heading"
      type="button"
      aria-expanded={expandedAccessSection === 'audit'}
      on:click={() => toggleAccessSection('audit')}
    >
      <span
        ><strong>审计 <small class="access-heading-code">AUDIT</small></strong
        ><small>查看最近的安全与管理操作记录</small></span
      >
      <ChevronDown
        size={17}
        class={expandedAccessSection === 'audit' ? 'expanded' : ''}
      />
    </button>
    {#if expandedAccessSection === 'audit'}
      <div class="access-accordion-content access-audit-content">
        <div class="access-audit-toolbar">
          <span
            >{auditLoaded
              ? `已显示最近 ${auditEvents.length} 条`
              : '最近操作记录'}</span
          ><button
            class="secondary"
            type="button"
            on:click={loadAuditLogs}
            disabled={auditLoading}><RefreshCw size={14} />刷新</button
          >
        </div>
        {#if auditLoading}<div class="access-state" aria-live="polite">
            正在加载审计记录...
          </div>
        {:else if auditLoadError}<div class="access-state access-error">
            {auditLoadError}<button
              class="secondary"
              type="button"
              on:click={loadAuditLogs}>重试</button
            >
          </div>
        {:else}<div class="access-audit-list compact-scrollbar">
            <div class="access-audit-row access-audit-head">
              <span>时间</span><span>操作者</span><span>操作</span><span
                >对象</span
              ><span>结果</span><span>详情</span>
            </div>
            {#each auditEvents as event}
              <article class="access-audit-row">
                <time>{auditTime(event.created_at)}</time><span
                  >{auditActorName(event.actor_user_id)}</span
                ><span
                  ><strong>{event.action}</strong><small
                    >{event.scope_id
                      ? scopeName(event.scope_id)
                      : '平台'}</small
                  ></span
                ><span
                  ><strong>{event.target_type || '—'}</strong><small
                    >{event.target_id || '—'}</small
                  ></span
                ><StatusBadge
                  className="status-label"
                  tone={event.result === 'success' ? 'active' : 'disabled'}
                  label={event.result || '—'}
                />
                {#if Object.keys(event.details ?? {}).length}<details
                    class="access-audit-details"
                  >
                    <summary
                      ><span>查看详情</span><small
                        >{Object.keys(event.details ?? {}).length} 项</small
                      ></summary
                    >
                    <div class="access-audit-detail-panel">
                      <h3>审计详情</h3>
                      <dl>
                        {#each Object.entries(event.details ?? {}) as [key, value]}
                          <div>
                            <dt>{key}</dt>
                            <dd>{auditDetailValue(value)}</dd>
                          </div>
                        {/each}
                      </dl>
                    </div>
                  </details>{:else}<span class="access-audit-no-details">—</span
                  >{/if}
              </article>
            {:else}<div class="access-state">暂无可查看的审计记录。</div>{/each}
            {#if auditLoadMoreError}<div class="access-state access-error">
                {auditLoadMoreError}
              </div>{/if}
            {#if auditCursor}<div class="access-audit-load-more">
                <LoadMore
                  label={auditLoadMoreError
                    ? '重试加载审计记录'
                    : '加载更多审计记录'}
                  loading={auditLoadingMore}
                  failed={!!auditLoadMoreError}
                  loadingLabel="正在加载审计记录"
                  shownCount={auditEvents.length}
                  onClick={() => void loadMoreAuditLogs()}
                />
              </div>{/if}
          </div>{/if}
      </div>
    {/if}
  </section>

  <section class="access-accordion-panel panel">
    <button
      class="access-accordion-heading"
      type="button"
      aria-expanded={expandedAccessSection === 'roles'}
      on:click={() => toggleAccessSection('roles')}
    >
      <span
        ><strong>角色 <small class="access-heading-code">ROLE</small></strong
        ><small>角色模板及其权限范围</small></span
      >
      <ChevronDown
        size={17}
        class={expandedAccessSection === 'roles' ? 'expanded' : ''}
      />
    </button>
    {#if expandedAccessSection === 'roles'}
      <div class="access-accordion-content">
        <div class="access-role-cards compact-scrollbar">
          {#each orderedRoles as role}
            <article class="role-catalog-item">
              <div class="role-card-heading">
                <div>
                  <strong>{roleLabel(role.name)}</strong><small
                    >{roleScopeLabel(role.scope_type)}{role.builtin
                      ? ' · 内置'
                      : ''}</small
                  >
                </div>
                <span class="role-permission-count"
                  >{role.permissions.length} 项权限</span
                >
              </div>
              <div class="permission-list">
                {#each role.permissions as permission}<span
                    data-tooltip={permissionDescription(String(permission))}
                    >{permission}</span
                  >{/each}
              </div>
            </article>
          {:else}<div class="access-state">
              当前账号没有角色目录查看权限。
            </div>{/each}
        </div>
      </div>
    {/if}
  </section>
</section>
{#if teamDialogOpen}
  <ModalDialog
    title="新增团队"
    description="设置团队的名称、图标、标签和描述。"
    confirmLabel="创建"
    confirmForm="create-team-form"
    {busy}
    onCancel={() => (teamDialogOpen = false)}
  >
    <form
      id="create-team-form"
      class="stack-form"
      novalidate
      on:submit|preventDefault={createTeam}
    >
      <div class="team-identity-field">
        <div class="team-icon-selection">
          <label
            ><FieldLabel text="图标" /><IconPicker
              value={teamIcon}
              onSelect={(icon) => (teamIcon = icon)}
              ariaLabel="选择团队图标"
            /></label
          >
        </div>
        <div class="team-name-owner-fields">
          <FormField
            label="名称"
            required
            invalid={Boolean(teamNameError)}
            error={teamNameError}
          >
            <TextInput
              bind:value={teamName}
              required
              maxlength={120}
              placeholder="例如：支付平台"
              ariaLabel="团队名称"
              on:input={() => {
                if (teamName.trim()) teamNameError = '';
              }}
            />
          </FormField>
          <FormField label="负责人" asLabel={false}
            ><DropdownSelect
              options={ownerOptions}
              bind:value={teamOwnerIds}
              multiple
              taggedSelection
              reorderableSelection
              searchable
              placeholder="选择负责人(主备排序)"
              ariaLabel="选择团队负责人"
            /></FormField
          >
        </div>
      </div>
      <FormField label="团队标签" asLabel={false}
        ><TextInput
          bind:value={teamLabels}
          tagged
          placeholder="填写 key=value、key:value 或 key，按回车确认"
          autocomplete="off"
        /></FormField
      >
      <FormField label="描述"
        ><TextArea
          bind:value={teamDescription}
          rows={3}
          maxlength={1000}
          placeholder="描述团队的职责或用途"
        /></FormField
      >
    </form>
  </ModalDialog>
{/if}
{#if deletingTeam}
  <DeleteConfirmationDialog
    title={`删除团队“${deletingTeam.name}”？`}
    name={deletingTeam.name}
    description="将删除该团队下的项目、应用、实例、授权和范围配置。用户账号、审计记录及关联资源不会被删除；资源将保留至平台范围。"
    impact="此操作不可撤销。"
    {busy}
    onCancel={() => (deletingTeam = null)}
    onConfirm={confirmTeamDelete}
  />
{/if}
{#if userDialogOpen || editingUser}
  <ModalDialog
    dialogClass="wide-dialog"
    size="large"
    title={editingUser ? '编辑用户' : '新增用户'}
    description={editingUser
      ? '更新用户资料、密码和授权范围。'
      : '填写用户资料、登录方式和授权范围。'}
    confirmLabel={editingUser ? '保存' : '创建'}
    confirmForm="user-dialog-form"
    confirmDisabled={newUserGrants.length === 0 ||
      newUserGrants.some(
        (grant) =>
          !grant.scopeID ||
          !grant.roleID ||
          grant.resourceGrants.some(
            (resourceGrant) =>
              !resourceGrant.resourceID || !resourceGrant.roleID
          )
      )}
    {busy}
    message={userDialogMessage}
    messageTone="success"
    onCancel={() => {
      userDialogOpen = false;
      editingUser = null;
    }}
  >
    <form
      id="user-dialog-form"
      class="stack-form"
      novalidate
      on:submit|preventDefault={editingUser ? saveUser : createUser}
    >
      <div class="form-row">
        <FormField
          label="用户 ID"
          required
          invalid={Boolean(newUserIDError)}
          error={newUserIDError}
        >
          <TextInput
            value={editingUser ? editingUser.id : newUserID}
            disabled={Boolean(editingUser)}
            on:value={(event) => updateNewUserID(String(event.detail ?? ''))}
            required
            placeholder="输入用户 ID"
            ariaLabel="用户 ID"
          />
        </FormField>
        <FormField
          label="名称"
          invalid={Boolean(editingUser && editUserDisplayNameError)}
          error={editingUser ? editUserDisplayNameError : ''}
        >
          <TextInput
            bind:value={newUserDisplayName}
            maxlength={120}
            placeholder="输入用户名称"
            ariaLabel="名称"
            on:input={() => {
              if (newUserDisplayName.trim()) editUserDisplayNameError = '';
            }}
          />
        </FormField>
      </div>
      <div class="form-row">
        <FormField label="邮箱"
          ><TextInput
            type="email"
            bind:value={newUserEmail}
            placeholder="name@example.com"
            ariaLabel="邮箱"
          /></FormField
        >
        <FormField label="手机号"
          ><TextInput
            type="tel"
            bind:value={newUserPhone}
            placeholder="+86 13800138000"
            ariaLabel="手机号"
          /></FormField
        >
      </div>
      <fieldset class="preference-group">
        <legend>{editingUser ? '重置密码' : '一次性密码'}</legend>
        {#if editingUser}
          <div class="user-password-row">
            <button
              class="secondary"
              type="button"
              disabled={busy}
              on:click={resetManagedUserPassword}>重置密码</button
            >
            {#if passwordResetCredentials}
              <div class="created-credentials-inline" aria-live="polite">
                <span class="user-password-label">一次性密码</span>
                <strong class="user-password-value"
                  >{passwordResetCredentials.password}</strong
                >
                <button
                  class="icon-button"
                  type="button"
                  aria-label="复制一次性密码"
                  data-tooltip={copiedControl === 'reset-credentials'
                    ? '已复制'
                    : '复制一次性密码'}
                  on:click={() => copyPasswordResetCredentials(true)}
                >
                  {#if copiedControl === 'reset-credentials'}<ClipboardCheck
                      size={15}
                      aria-hidden="true"
                    />{:else}<Copy size={15} aria-hidden="true" />{/if}
                </button>
              </div>
            {:else}
              <div class="created-credentials-inline">
                <span class="user-password-label">一次性密码</span>
                <small class="user-password-hint"
                  >点击后生成新密码，原密码立即失效</small
                >
              </div>
            {/if}
          </div>
        {:else}
          <div class="user-password-row">
            <div
              class="segmented-control"
              role="radiogroup"
              aria-label="一次性密码方式"
            >
              <button
                type="button"
                class:active={newUserPasswordMode === 'generated'}
                on:click={() => (newUserPasswordMode = 'generated')}
                >自动生成</button
              >
              <button
                type="button"
                class:active={newUserPasswordMode === 'manual'}
                on:click={() => (newUserPasswordMode = 'manual')}
                >手动设置</button
              >
            </div>
            {#if newUserPasswordMode === 'manual'}
              <div class="user-password-manual-row">
                <FieldLabel
                  text="一次性密码"
                  required
                  invalid={Boolean(newUserPasswordError)}
                />
                <FormField
                  className="user-password-input"
                  asLabel={false}
                  invalid={Boolean(newUserPasswordError)}
                  error={newUserPasswordError}
                  errorId="new-user-password-error"
                >
                  <PasswordInput
                    bind:value={newUserPassword}
                    required
                    minlength={8}
                    ariaInvalid={Boolean(newUserPasswordError)}
                    ariaDescribedby={newUserPasswordError
                      ? 'new-user-password-error'
                      : ''}
                    autocomplete="new-password"
                    placeholder="至少 8 位，建议包含字母、数字和特殊字符"
                    ariaLabel="一次性密码"
                    on:input={() => {
                      if (newUserPassword.length >= 8)
                        newUserPasswordError = '';
                    }}
                  />
                </FormField>
              </div>
            {:else if createdUserCredentials}
              <div class="created-credentials-inline" aria-live="polite">
                <span class="user-password-label">一次性密码</span>
                <strong class="user-password-value"
                  >{createdUserCredentials.password}</strong
                >
                <button
                  class="icon-button"
                  type="button"
                  aria-label={copiedControl === 'created-password'
                    ? '已复制一次性密码'
                    : '复制一次性密码'}
                  data-tooltip={copiedControl === 'created-password'
                    ? '已复制'
                    : '复制一次性密码'}
                  on:click={copyOneTimePassword}
                  >{#if copiedControl === 'created-password'}<ClipboardCheck
                      size={15}
                      aria-hidden="true"
                    />{:else}<Copy size={15} aria-hidden="true" />{/if}</button
                >
              </div>
            {:else}
              <div class="created-credentials-inline">
                <span class="user-password-label">一次性密码</span>
                <small class="user-password-hint"
                  >创建后显示，仅可查看和复制一次</small
                >
              </div>
            {/if}
          </div>
        {/if}
      </fieldset>
      <section class="new-user-grants" aria-label="用户授权">
        <div class="new-user-grants-heading">
          <div>
            <strong>授权配置</strong>
          </div>
          <button
            class="secondary"
            type="button"
            on:click={addNewUserGrant}
            disabled={busy ||
              manageableScopeChoices.length === 0 ||
              manageableScopeChoices.every((scope) =>
                scopeAlreadyGranted(scope.id)
              )}><Plus size={15} aria-hidden="true" />新增授权</button
          >
        </div>
        <div class="new-user-grant-header" aria-hidden="true">
          <span>级别</span><span>对象</span><span>角色</span><span>操作</span>
        </div>
        {#each newUserGrants as grant, grantIndex}
          <section class="new-user-grant-row">
            <div class="new-user-grant-fields">
              <label
                ><span class="sr-only">授权级别</span><DropdownSelect
                  value={grant.scopeType}
                  options={['platform', 'team', 'project']
                    .filter(
                      (type) =>
                        newUserGrantScopes(
                          type as NewUserGrant['scopeType'],
                          grantIndex
                        ).length > 0
                    )
                    .map((type) => ({
                      value: type,
                      label: grantScopeLabel(type as NewUserGrant['scopeType']),
                      icon:
                        type === 'platform'
                          ? 'lucide:PanelsTopLeft'
                          : type === 'team'
                            ? 'lucide:Building'
                            : 'lucide:Boxes'
                    }))}
                  showIcons
                  iconTone="scope"
                  ariaLabel="授权级别"
                  on:change={(event) =>
                    chooseNewUserGrantType(
                      grantIndex,
                      String(event.detail) as NewUserGrant['scopeType']
                    )}
                /></label
              >
              <label
                ><span class="sr-only">授权对象</span>
                {#if grant.scopeType === 'platform'}
                  <span class="new-user-no-object">无需选择</span>
                {:else}
                  <DropdownSelect
                    value={grant.scopeID}
                    options={[
                      {
                        value: '',
                        label: `选择${grant.scopeType === 'team' ? '团队' : '项目'}`
                      },
                      ...newUserGrantScopes(grant.scopeType, grantIndex).map(
                        (scope) => ({ value: scope.id, label: scope.name })
                      )
                    ]}
                    ariaLabel="授权对象"
                    on:change={(event) =>
                      updateNewUserGrant(grantIndex, {
                        scopeID: String(event.detail),
                        roleID: '',
                        resourceGrants: []
                      })}
                  />
                {/if}
              </label>
              <label
                ><span class="sr-only">角色</span><DropdownSelect
                  value={grant.roleID}
                  options={[
                    { value: '', label: '选择角色' },
                    ...newUserGrantRoles(grant).map((role) => ({
                      value: role.id,
                      label: grantRoleLabel(role.name)
                    }))
                  ]}
                  disabled={!grant.scopeID}
                  ariaLabel="角色"
                  on:change={(event) =>
                    updateNewUserGrant(grantIndex, {
                      roleID: String(event.detail),
                      resourceGrants: []
                    })}
                /></label
              >
              <button
                class="icon-button delete-action"
                type="button"
                data-tooltip="移除此授权"
                aria-label="移除此授权"
                disabled={busy || newUserGrants.length === 1}
                on:click={() => removeNewUserGrant(grantIndex)}
                ><Trash2 size={15} aria-hidden="true" /></button
              >
            </div>
            {#if newUserGrantIsScopeViewer(grant)}
              <div class="new-user-resource-grants">
                <div>
                  <strong>范围资源权限</strong>
                  <small
                    >{grantScopeLabel(
                      grant.scopeType
                    )}观察员默认可读取该范围资源；可为指定资源追加操作或管理权限。</small
                  >
                </div>
                {#each grant.resourceGrants as resourceGrant, resourceIndex}
                  <div class="new-user-resource-grant-row">
                    <label
                      >资源<DropdownSelect
                        value={resourceGrant.resourceID}
                        options={[
                          { value: '', label: '选择范围内资源' },
                          ...newUserGrantResources(grant, resourceIndex).map(
                            (resource) => ({
                              value: resource.id,
                              label: `${resource.name} · ${resource.kind}`
                            })
                          )
                        ]}
                        ariaLabel="资源"
                        on:change={(event) =>
                          updateNewUserResourceGrant(
                            grantIndex,
                            resourceIndex,
                            { resourceID: String(event.detail) }
                          )}
                      />
                      ></label
                    >
                    <label
                      >资源权限<DropdownSelect
                        value={resourceGrant.roleID}
                        options={[
                          { value: '', label: '选择资源权限' },
                          ...newUserGrantResourceRoles(grant).map(
                            (resourceRole) => ({
                              value: resourceRole.id,
                              label: roleLabel(resourceRole.name)
                            })
                          )
                        ]}
                        ariaLabel="资源权限"
                        on:change={(event) =>
                          updateNewUserResourceGrant(
                            grantIndex,
                            resourceIndex,
                            { roleID: String(event.detail) }
                          )}
                      />
                      ></label
                    >
                    <button
                      class="icon-button delete-action"
                      type="button"
                      data-tooltip="移除资源权限"
                      aria-label="移除资源权限"
                      on:click={() =>
                        removeNewUserResourceGrant(grantIndex, resourceIndex)}
                      ><Trash2 size={15} aria-hidden="true" /></button
                    >
                  </div>
                {/each}
                <button
                  class="secondary"
                  type="button"
                  on:click={() => addNewUserResourceGrant(grantIndex)}
                  disabled={busy || newUserGrantResources(grant).length === 0}
                  ><Plus size={14} aria-hidden="true" />新增资源权限</button
                >
              </div>
            {/if}
          </section>
        {:else}
          <p class="form-help">当前账号没有可授权的范围。</p>
        {/each}
      </section>
    </form>
  </ModalDialog>
{/if}
{#if editingTeam}
  <ModalDialog
    title="编辑团队"
    description="更新团队的名称、图标、标签和描述。"
    confirmLabel="保存"
    confirmForm="edit-team-form"
    {busy}
    onCancel={() => (editingTeam = null)}
  >
    <form
      id="edit-team-form"
      class="stack-form"
      novalidate
      on:submit|preventDefault={saveTeam}
    >
      <div class="team-identity-field">
        <div class="team-icon-selection">
          <label>
            <FieldLabel text="图标" /><IconPicker
              value={editTeamIcon}
              onSelect={(icon) => (editTeamIcon = icon)}
              ariaLabel="选择团队图标"
            />
          </label>
        </div>
        <div class="team-name-owner-fields">
          <FormField
            label="名称"
            required
            invalid={Boolean(editTeamNameError)}
            error={editTeamNameError}
          >
            <TextInput
              bind:value={editTeamName}
              required
              maxlength={120}
              placeholder="例如：支付平台"
              ariaLabel="团队名称"
              on:input={() => {
                if (editTeamName.trim()) editTeamNameError = '';
              }}
            />
          </FormField>
          <FormField label="负责人" asLabel={false}
            ><DropdownSelect
              options={ownerOptions}
              bind:value={editTeamOwnerIds}
              multiple
              taggedSelection
              reorderableSelection
              searchable
              placeholder="选择负责人(主备排序)"
              ariaLabel="选择团队负责人"
            /></FormField
          >
        </div>
      </div>
      <FormField label="团队标签" asLabel={false}
        ><TextInput
          bind:value={editTeamLabels}
          tagged
          placeholder="填写 key=value、key:value 或 key，按回车确认"
          autocomplete="off"
        /></FormField
      >
      <FormField label="描述"
        ><TextArea
          bind:value={editTeamDescription}
          rows={3}
          maxlength={1000}
          placeholder="描述团队的职责或用途"
        /></FormField
      >
    </form>
  </ModalDialog>
{/if}
{#if disableTarget}
  <ModalDialog
    dialogClass="confirm-dialog"
    size="small"
    title={`禁用 ${disableTarget.ids.length} 个用户？`}
    description="禁用后用户将无法继续登录。"
    confirmLabel="确认禁用"
    busyLabel="正在处理"
    confirmVariant="danger"
    {busy}
    closeOnBackdrop={false}
    onCancel={() => (disableTarget = null)}
    onConfirm={confirmDisable}
  >
    <p class="confirm-copy">
      用户将被禁用并无法继续登录，现有角色绑定与审计记录会保留。
    </p>
  </ModalDialog>
{/if}
