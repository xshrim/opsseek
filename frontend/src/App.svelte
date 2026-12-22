<script lang="ts">
  import { onMount, setContext, tick } from 'svelte';
  import { syncFavicon } from './lib/favicon';
  import {
    Bell,
    Boxes,
    Bot,
    ClipboardCheck,
    Copy,
    Eye,
    EyeOff,
    FolderKanban,
    Gauge,
    LayoutDashboard,
    LogOut,
    Network,
    ChevronLeft,
    ChevronRight,
    Pencil,
    PlugZap,
    Plus,
    RefreshCw,
    ScanSearch,
    Search,
    Sparkles,
    Stethoscope,
    Trash2,
    UserRound,
    UserRoundCog
  } from 'lucide-svelte';
  import {
    resourceHasConnector,
    resourceIcon as getResourceIcon,
    resourceSchemaName as getResourceSchemaName
  } from './lib/resources';
  import {
    buildScopeChoices,
    scopesInWorkspace,
    scopeName as getScopeName,
    scopeType as getScopeType,
    type ScopeChoice
  } from './lib/scope';
  import {
    viewBreadcrumb as getViewBreadcrumb,
    viewTitle as getViewTitle
  } from './lib/navigation';
  import {
    initialWorkspaceSelection,
    projectSelection,
    resourceInWorkspace,
    teamSelection
  } from './lib/workspace';
  import {
    actorPermissionsAtScope as getActorPermissionsAtScope,
    canManageResource,
    userRoleBindings as getUserRoleBindings,
    memberIDsAtScopes
  } from './features/access/accessUtils';
  import { formatDate } from './lib/format';
  import { fetchLiveness, type BuildInfo } from './lib/health';
  import MessageBanner from './components/MessageBanner.svelte';
  import OpsSeekLogo from './components/OpsSeekLogo.svelte';
  import TooltipPortal from './components/TooltipPortal.svelte';
  import ProfilePage from './features/profile/ProfilePage.svelte';
  import AuthGate from './features/auth/AuthGate.svelte';
  import type OverviewPageComponent from './features/overview/OverviewPage.svelte';
  import type ProjectPageComponent from './features/project/ProjectPage.svelte';
  import type ResourcePageComponent from './features/resource/ResourcePage.svelte';
  import type LLMPageComponent from './features/llm/LLMPage.svelte';
  import type ObservabilityPageComponent from './features/observability/ObservabilityPage.svelte';
  import type SkillRegistryPageComponent from './features/skill/SkillRegistryPage.svelte';
  import type ExpertsPageComponent from './features/expert/ExpertsPage.svelte';
  import type DiagnosisPageComponent from './features/diagnosis/DiagnosisPage.svelte';
  import type InspectionPageComponent from './features/inspection/InspectionPage.svelte';
  import type NotificationPageComponent from './features/notification/NotificationPage.svelte';
  import type AccessPageComponent from './features/access/AccessPage.svelte';
  import Topbar from './layouts/Topbar.svelte';
  import AppShell from './layouts/AppShell.svelte';
  import {
    api,
    ApiError,
    type ConnectionCheck,
    type ConnectorCapability,
    type Group,
    type Platform,
    type Project,
    type Resource,
    type ResourceRoleBinding,
    type ResourceRoleDefinition,
    type ResourceSchema,
    type RoleBinding,
    type RoleDefinition,
    type Team,
    type SkillVersion,
    type ExpertVersion,
    type SkillCatalogItem,
    type ExpertCatalogItem,
    type ExpertGroupCatalogItem,
    type User,
    type UserPreferences,
    type Provider
  } from './lib/api';
  import { errorMessage as formatErrorMessage } from './lib/errorMessage';
  import {
    autoLoadMorePreference,
    pageSizePreference,
    paginationPreferencesContext,
    type PaginationPreferencesContext
  } from './lib/paginationPreferences';
  import type {
    ApplicationResourceCreationRequest,
    ApplicationResourceCreationResult
  } from './features/project/projectTypes';

  type View =
    | 'overview'
    | 'project'
    | 'resource'
    | 'llm'
    | 'observability'
    | 'skill'
    | 'expert'
    | 'diagnosis'
    | 'inspection'
    | 'notification'
    | 'access';
  type Theme = UserPreferences['theme'];
  type SidebarMode = UserPreferences['sidebar_mode'];
  type AccessTab = 'teams' | 'users' | 'roles';
  type FeaturePage = any;
  let OverviewPage: typeof OverviewPageComponent | null = null;
  let ProjectPage: typeof ProjectPageComponent | null = null;
  let ResourcePage: typeof ResourcePageComponent | null = null;
  let LLMPage: typeof LLMPageComponent | null = null;
  let ObservabilityPage: typeof ObservabilityPageComponent | null = null;
  let SkillRegistryPage: typeof SkillRegistryPageComponent | null = null;
  let ExpertsPage: typeof ExpertsPageComponent | null = null;
  let DiagnosisPage: typeof DiagnosisPageComponent | null = null;
  let InspectionPage: typeof InspectionPageComponent | null = null;
  let NotificationPage: typeof NotificationPageComponent | null = null;
  let AccessPage: typeof AccessPageComponent | null = null;
  const pageLoading: Partial<Record<View, Promise<void>>> = {};
  const staleBundleReloadKey = 'opsseek:stale-bundle-reloaded';
  const pageLoaders: Record<View, () => Promise<{ default: FeaturePage }>> = {
    overview: () => import('./features/overview/OverviewPage.svelte'),
    project: () => import('./features/project/ProjectPage.svelte'),
    resource: () => import('./features/resource/ResourcePage.svelte'),
    llm: () => import('./features/llm/LLMPage.svelte'),
    observability: () =>
      import('./features/observability/ObservabilityPage.svelte'),
    skill: () => import('./features/skill/SkillRegistryPage.svelte'),
    expert: () => import('./features/expert/ExpertsPage.svelte'),
    diagnosis: () => import('./features/diagnosis/DiagnosisPage.svelte'),
    inspection: () => import('./features/inspection/InspectionPage.svelte'),
    notification: () =>
      import('./features/notification/NotificationPage.svelte'),
    access: () => import('./features/access/AccessPage.svelte')
  };
  let authState: 'loading' | 'login' | 'ready' = 'loading';
  let currentUser: User | null = null;
  let memberDataAvailable = false;
  let notice = '';
  let noticeTimer: number | null = null;
  let errorMessage = '';
  let errorTimer: number | null = null;
  let describedErrorMessage = '';
  let describedErrorType = '';
  let mockErrorMessage = '';
  let mockErrorHTTPStatus: number | undefined;
  let mockErrorCode = '';
  let mockErrorType = '';
  let mockErrorTimer: number | null = null;
  let mockErrorBusy = false;
  let providers: Provider[] = [];
  let skills: SkillCatalogItem[] = [];
  let experts: ExpertCatalogItem[] = [];
  let expertGroups: ExpertGroupCatalogItem[] = [];
  let expertCount = 0;
  let expertOptionsScopeID = '';
  let expertOptionsGeneration = 0;
  let catalogGeneration = 0;
  let workspaceGeneration = 0;
  let resourceGeneration = 0;
  let contextGeneration = 0;
  let skillGeneration = 0;
  let skillCount = 0;
  let skillOptionsScopeID = '';
  let activeMessage = '';
  let activeMessageTone: 'success' | 'error' = 'success';
  let messageInChildSurface = false;
  let resourceChildSurfaceActive = false;
  let busy = false;
  let view: View = 'overview';
  let preferences: UserPreferences = {
    theme: 'auto',
    sidebar_mode: 'fixed',
    sidebar_collapsed: false,
    page_size: 20,
    auto_load_more: false
  };
  const paginationPreferences: PaginationPreferencesContext = {
    pageSize: pageSizePreference,
    autoLoadMore: autoLoadMorePreference,
    savePageSize: async (pageSize) => {
      try {
        preferences = await api.updatePreferences({
          ...preferences,
          page_size: pageSize as UserPreferences['page_size']
        });
        return true;
      } catch (error) {
        errorMessage = describeError(error, '每页显示条数保存失败');
        return false;
      }
    },
    saveAutoLoadMore: async (enabled) => {
      try {
        preferences = await api.updatePreferences({
          ...preferences,
          auto_load_more: enabled
        });
        return true;
      } catch (error) {
        errorMessage = describeError(error, '自动滚动设置保存失败');
        return false;
      }
    }
  };
  setContext(paginationPreferencesContext, paginationPreferences);
  $: if (preferences.page_size !== $pageSizePreference)
    pageSizePreference.set(preferences.page_size);
  $: if (preferences.auto_load_more !== $autoLoadMorePreference)
    autoLoadMorePreference.set(preferences.auto_load_more);
  let sidebarHovered = false;
  let previousSidebarCompact = false;
  let userMenuOpen = false;
  let profileOpen = false;
  let isPlatformAdmin = false;
  let hasPlatformRole = false;
  let selectedTeamId = '';
  let selectedProjectId = '';
  let projectAreaTab: 'applications' | 'topology' = 'applications';
  let copiedControl:
    'created-password' | 'reset-username' | 'reset-credentials' | null = null;
  let copiedControlTimer: number | null = null;
  let platform: Platform | null = null;
  let teams: Team[] = [];
  let projects: Project[] = [];
  let resources: Resource[] = [];
  let contextResources: Resource[] = [];
  let schemas: ResourceSchema[] = [];
  let selectedScopeId = '';
  let selectedResourceId = '';
  let resourceNavigationToken = 0;
  let resourceNavigationTarget: {
    id: string;
    name: string;
    token: number;
  } | null = null;
  let projectApplicationFocusId = '';
  let selectedApplicationId = '';
  let connectionBusy = false;
  let resourceConnectionChecks: Record<string, ConnectionCheck | null> = {};
  let groups: Group[] = [];
  let groupMembers: Record<string, string[]> = {};
  let roles: RoleDefinition[] = [];
  let bindings: RoleBinding[] = [];
  let resourceRoles: ResourceRoleDefinition[] = [];
  let resourceRoleBindings: ResourceRoleBinding[] = [];
  let accessTab: AccessTab = 'teams';
  let openCreateTeamRequest = 0;
  let applicationResourceRequest: ApplicationResourceCreationRequest | null =
    null;
  let applicationResourceResult: ApplicationResourceCreationResult | null =
    null;
  let applicationResourceCancelledId = '';
  const frontendBuild: BuildInfo = {
    version: import.meta.env.VITE_OPSK_VERSION || 'dev',
    commit: import.meta.env.VITE_OPSK_COMMIT || 'unknown',
    build_time: import.meta.env.VITE_OPSK_BUILD_TIME || 'unknown'
  };
  let backendBuild: BuildInfo = {
    version: '加载中',
    commit: '—',
    build_time: '—'
  };
  let brandTooltip = '';

  $: scopeChoices = buildScopeChoices(platform, teams, projects);
  $: activeScope =
    scopeChoices.find((scope) => scope.id === selectedScopeId) ??
    scopeChoices[0];
  $: selectedTeam = teams.find((team) => team.id === selectedTeamId) ?? null;
  $: selectedTeamProjects = projects.filter(
    (project) => project.team_id === selectedTeamId
  );
  $: selectedProject =
    selectedTeamProjects.find((project) => project.id === selectedProjectId) ??
    null;
  $: brandTooltip = [
    '前端',
    `版本：${frontendBuild.version}`,
    `Commit：${frontendBuild.commit}`,
    `构建时间：${frontendBuild.build_time}`,
    '',
    '后端',
    `版本：${backendBuild.version}`,
    `Commit：${backendBuild.commit}`,
    `构建时间：${backendBuild.build_time}`
  ].join('\n');
  $: visibleProjects = selectedScopeId
    ? activeScope?.type === 'platform'
      ? projects
      : activeScope?.type === 'team'
        ? selectedTeamProjects
        : projects.filter((project) => project.scope.id === selectedScopeId)
    : projects;
  $: visibleResources = selectedScopeId
    ? resources.filter((resource) => resourceInActiveWorkspace(resource))
    : resources;
  $: resourceWorkspaceScopeIDs =
    activeScope?.type === 'platform'
      ? scopeChoices.map((scope) => scope.id)
      : activeScope?.type === 'team'
        ? [
            ...(selectedTeam ? [selectedTeam.scope.id] : []),
            ...selectedTeamProjects.map((project) => project.scope.id)
          ]
        : activeScope?.type === 'project' && selectedProject
          ? [selectedProject.scope.id]
          : scopeChoices.map((scope) => scope.id);
  $: overviewMemberScopeIDs =
    activeScope?.type === 'platform'
      ? scopeChoices.map((scope) => scope.id)
      : activeScope?.type === 'team'
        ? [
            activeScope.id,
            ...visibleProjects.map((project) => project.scope.id)
          ]
        : selectedScopeId
          ? [selectedScopeId]
          : [];
  $: overviewTeamCount =
    activeScope?.type === 'platform'
      ? teams.length
      : selectedScopeId
        ? 1
        : teams.length;
  $: overviewMemberCount = memberDataAvailable
    ? memberIDsAtScopes(overviewMemberScopeIDs, bindings, groups, groupMembers)
        .size
    : null;
  $: selectedResource =
    resources.find((resource) => resource.id === selectedResourceId) ?? null;
  $: selectedResourceCanUpdate = selectedResource
    ? resourceCanManage(selectedResource, 'resource:update')
    : false;
  $: selectedResourceCanDelete = selectedResource
    ? resourceCanManage(selectedResource, 'resource:delete')
    : false;
  $: selectedResourceHasConnector = Boolean(
    selectedResource && resourceHasConnector(selectedResource)
  );
  $: executableTargets = visibleResources;
  $: sidebarCompact =
    preferences.sidebar_mode === 'hover'
      ? !sidebarHovered
      : preferences.sidebar_collapsed;
  $: if (sidebarCompact && !previousSidebarCompact) {
  }
  $: previousSidebarCompact = sidebarCompact;
  $: avatarURL = preferences.avatar_updated_at
    ? api.avatarURL(preferences.avatar_updated_at)
    : '';
  $: if (!currentUser) applySystemTheme();
  $: {
    authState;
    currentUser;
    void tick().then(syncFavicon);
  }
  onMount(() => {
    const media = window.matchMedia('(prefers-color-scheme: dark)');
    applySystemTheme();
    const refreshTheme = () => {
      if (currentUser) {
        applyTheme();
      } else {
        applySystemTheme();
      }
    };
    media.addEventListener('change', refreshTheme);
    document.addEventListener('pointerdown', handleDocumentPointerDown);
    return () => {
      if (noticeTimer !== null) window.clearTimeout(noticeTimer);
      if (errorTimer !== null) window.clearTimeout(errorTimer);
      if (mockErrorTimer !== null) window.clearTimeout(mockErrorTimer);
      media.removeEventListener('change', refreshTheme);
      document.removeEventListener('pointerdown', handleDocumentPointerDown);
    };
  });

  $: if (notice) {
    if (noticeTimer !== null) window.clearTimeout(noticeTimer);
    noticeTimer = window.setTimeout(() => {
      notice = '';
      noticeTimer = null;
    }, 5_000);
  }

  $: if (errorMessage) {
    if (errorTimer !== null) window.clearTimeout(errorTimer);
    errorTimer = window.setTimeout(() => {
      errorMessage = '';
      errorTimer = null;
    }, 5_000);
  }

  $: activeMessage = errorMessage || notice;
  $: activeMessageTone = errorMessage ? 'error' : 'success';
  $: messageInChildSurface = resourceChildSurfaceActive;

  $: if (view === 'diagnosis' && currentUser && selectedScopeId) {
    void refreshDiagnosisContextResources();
  }
  $: if (
    authState === 'ready' &&
    currentUser &&
    !currentUser.must_change_password
  ) {
    void loadPage(view);
  }

  function loadedPage(nextView: View) {
    return {
      overview: OverviewPage,
      project: ProjectPage,
      resource: ResourcePage,
      llm: LLMPage,
      observability: ObservabilityPage,
      skill: SkillRegistryPage,
      expert: ExpertsPage,
      diagnosis: DiagnosisPage,
      inspection: InspectionPage,
      notification: NotificationPage,
      access: AccessPage
    }[nextView];
  }

  function assignPage(nextView: View, component: FeaturePage) {
    if (nextView === 'overview') OverviewPage = component;
    else if (nextView === 'project') ProjectPage = component;
    else if (nextView === 'resource') ResourcePage = component;
    else if (nextView === 'llm') LLMPage = component;
    else if (nextView === 'observability') ObservabilityPage = component;
    else if (nextView === 'skill') SkillRegistryPage = component;
    else if (nextView === 'expert') ExpertsPage = component;
    else if (nextView === 'diagnosis') DiagnosisPage = component;
    else if (nextView === 'inspection') InspectionPage = component;
    else if (nextView === 'notification') NotificationPage = component;
    else AccessPage = component;
  }

  function reloadForStaleBundle(error: unknown) {
    const message = error instanceof Error ? error.message : String(error);
    if (
      !/failed to fetch dynamically imported module|importing a module script failed/i.test(
        message
      )
    ) {
      return false;
    }
    try {
      if (window.sessionStorage.getItem(staleBundleReloadKey) === '1') {
        return false;
      }
      window.sessionStorage.setItem(staleBundleReloadKey, '1');
      window.location.reload();
      return true;
    } catch {
      return false;
    }
  }

  function loadPage(nextView: View) {
    if (loadedPage(nextView)) return Promise.resolve();
    if (!pageLoading[nextView]) {
      const loading = pageLoaders[nextView]().then(
        ({ default: component }) => {
          assignPage(nextView, component);
          window.sessionStorage.removeItem(staleBundleReloadKey);
        },
        (error: unknown) => {
          delete pageLoading[nextView];
          if (reloadForStaleBundle(error)) return;
          if (view === nextView) {
            errorMessage = describeError(error, '页面加载失败，请重试。');
          }
        }
      );
      pageLoading[nextView] = loading;
    }
    return pageLoading[nextView]!;
  }

  async function completeAuthenticatedSession(user: User, sessionNotice = '') {
    currentUser = user;
    await loadPreferences();
    if (user.must_change_password) return;

    const sessionContext = await api.sessionContext();
    isPlatformAdmin = sessionContext.platform_admin;
    hasPlatformRole = sessionContext.platform_role;
    void loadBackendBuild();
    await loadWorkspace();
    if (sessionNotice) notice = sessionNotice;
  }

  async function loadBackendBuild() {
    try {
      backendBuild = await fetchLiveness();
    } catch {
      backendBuild = {
        version: '不可用',
        commit: '—',
        build_time: '—'
      };
    }
  }

  async function loadWorkspace() {
    errorMessage = '';
    const generation = ++workspaceGeneration;
    try {
      const [
        loadedPlatform,
        teamPage,
        loadedSchemas,
        loadedProjects,
        permissionResult
      ] = await Promise.all([
        api.platform(),
        api.teams(),
        api.schemas().catch(() => []),
        api.projects(),
        Promise.allSettled([
          api.groups(),
          api.roles(),
          api.bindings(),
          api.resourceRoles(),
          api.resourceBindings()
        ])
      ]);
      if (generation !== workspaceGeneration) return;
      platform = loadedPlatform;
      teams = teamPage;
      schemas = loadedSchemas;
      projects = loadedProjects;
      resourceRoles =
        permissionResult[3].status === 'fulfilled'
          ? permissionResult[3].value
          : [];
      resourceRoleBindings =
        permissionResult[4].status === 'fulfilled'
          ? permissionResult[4].value
          : [];
      groups =
        permissionResult[0].status === 'fulfilled'
          ? permissionResult[0].value
          : [];
      roles =
        permissionResult[1].status === 'fulfilled'
          ? permissionResult[1].value
          : [];
      bindings =
        permissionResult[2].status === 'fulfilled'
          ? permissionResult[2].value
          : [];
      memberDataAvailable =
        permissionResult[0].status === 'fulfilled' &&
        permissionResult[2].status === 'fulfilled';
      groupMembers = Object.fromEntries(
        groups.map((group) => [group.id, group.member_ids ?? []])
      );
      const initialSelection = initialWorkspaceSelection(
        currentUser
          ? getUserRoleBindings(currentUser.id, groups, groupMembers, bindings)
          : [],
        teams,
        projects,
        platform.scope.id,
        hasPlatformRole || isPlatformAdmin
      );
      selectedTeamId = initialSelection.teamId;
      selectedProjectId = initialSelection.projectId;
      selectedScopeId = initialSelection.scopeId;
      await loadScope(selectedScopeId);
    } catch (error) {
      errorMessage = describeError(error, '工作区数据加载失败');
    }
  }

  let loadedScopeID = '';
  $: if (currentUser && selectedScopeId && selectedScopeId !== loadedScopeID) {
    void loadScope(selectedScopeId);
  }
  $: if (
    currentUser &&
    selectedScopeId &&
    ['skill', 'expert', 'diagnosis', 'inspection'].includes(view) &&
    selectedScopeId !== skillOptionsScopeID
  ) {
    void loadSkillOptions(selectedScopeId);
  }
  $: if (
    currentUser &&
    selectedScopeId &&
    (view === 'diagnosis' || view === 'inspection') &&
    selectedScopeId !== expertOptionsScopeID
  ) {
    void loadExpertOptions(selectedScopeId);
  }

  async function loadScope(scopeID: string) {
    loadedScopeID = scopeID;
    const generation = ++resourceGeneration;
    resources = [];
    resourceConnectionChecks = {};
    providers = [];
    skillCount = expertCount = 0;
    await Promise.all([
      loadDomainCatalogs(scopeID),
      api
        .workspaceResources(scopeID)
        .then((items) => {
          if (generation !== resourceGeneration || selectedScopeId !== scopeID)
            return;
          resources = items;
          resourceConnectionChecks = Object.fromEntries(
            resources.map((resource) => [
              resource.id,
              resource.connection_check ?? null
            ])
          );
        })
        .catch((error) => {
          if (generation === resourceGeneration)
            errorMessage = describeError(error, '工作区资源加载失败');
        })
    ]);
  }

  async function loadDomainCatalogs(scopeID: string) {
    const generation = ++catalogGeneration;
    ++skillGeneration;
    skills = [];
    skillOptionsScopeID = '';
    invalidateExpertOptions();
    try {
      const [providerResult, skillResult, expertCountResult] =
        await Promise.all([
          api.providers(scopeID),
          api.skills(scopeID, '', [], 1, 1),
          api.experts(scopeID, '', 1, 1)
        ]);
      if (generation !== catalogGeneration || selectedScopeId !== scopeID)
        return;
      providers = providerResult.items;
      skillCount = skillResult.total ?? skillResult.items.length;
      expertCount = expertCountResult.total ?? expertCountResult.items.length;
    } catch (error) {
      if (generation === catalogGeneration)
        errorMessage = describeError(error, '大模型与技能目录加载失败');
    }
  }

  async function loadSkillOptions(scopeID: string) {
    const generation = ++skillGeneration;
    try {
      const items = await api.skillOptions(scopeID);
      if (generation !== skillGeneration || selectedScopeId !== scopeID) return;
      skills = items;
      skillOptionsScopeID = scopeID;
    } catch (error) {
      if (generation === skillGeneration)
        errorMessage = describeError(error, '技能选择项加载失败');
    }
  }

  async function loadExpertOptions(scopeID: string) {
    const generation = ++expertOptionsGeneration;
    experts = [];
    expertGroups = [];
    expertOptionsScopeID = '';
    try {
      const [expertResult, groupResult] = await Promise.all([
        api.expertOptions(scopeID),
        api.expertGroupOptions(scopeID)
      ]);
      if (generation !== expertOptionsGeneration || selectedScopeId !== scopeID)
        return;
      experts = expertResult;
      expertGroups = groupResult;
      expertOptionsScopeID = scopeID;
    } catch (error) {
      if (generation === expertOptionsGeneration)
        errorMessage = describeError(error, '专家选择项加载失败');
    }
  }

  function invalidateExpertOptions() {
    expertOptionsGeneration += 1;
    expertOptionsScopeID = '';
    experts = [];
    expertGroups = [];
  }

  async function refreshDiagnosisContextResources() {
    const generation = ++contextGeneration;
    contextResources = [];
    try {
      const page = await api.contextResources();
      if (generation === contextGeneration) contextResources = page.items;
    } catch (error) {
      if (generation === contextGeneration && view === 'diagnosis')
        errorMessage = describeError(error, '诊断资源加载失败');
    }
  }

  async function logout() {
    busy = true;
    try {
      await api.logout();
    } finally {
      ++workspaceGeneration;
      ++contextGeneration;
      ++resourceGeneration;
      ++catalogGeneration;
      ++skillGeneration;
      selectedScopeId = loadedScopeID = skillOptionsScopeID = '';
      contextResources = [];
      resources = [];
      skills = [];
      invalidateExpertOptions();
      currentUser = null;
      memberDataAvailable = false;
      isPlatformAdmin = false;
      hasPlatformRole = false;
      profileOpen = false;
      selectedTeamId = '';
      selectedProjectId = '';
      authState = 'login';
      applySystemTheme();
      view = 'overview';
      userMenuOpen = false;
      busy = false;
    }
  }

  function chooseView(nextView: View) {
    view = nextView;
    void loadPage(nextView);
    if (nextView !== 'diagnosis') selectedApplicationId = '';
    notice = '';
    errorMessage = '';
    userMenuOpen = false;
  }

  function chooseAccessTab(tab: AccessTab) {
    accessTab = tab;
    chooseView('access');
  }

  async function loadPreferences() {
    try {
      preferences = await api.preferences();
      pageSizePreference.set(preferences.page_size);
      autoLoadMorePreference.set(preferences.auto_load_more);
      applyTheme();
    } catch (error) {
      errorMessage = describeError(error, '个人偏好加载失败');
    }
  }

  function applyTheme() {
    if (typeof window === 'undefined') return;
    const isDark =
      preferences.theme === 'dark' ||
      (preferences.theme === 'auto' &&
        window.matchMedia('(prefers-color-scheme: dark)').matches);
    document.documentElement.dataset.theme = isDark ? 'dark' : 'light';
    syncFavicon();
  }

  function applySystemTheme() {
    if (typeof window === 'undefined') return;
    document.documentElement.dataset.theme = window.matchMedia(
      '(prefers-color-scheme: dark)'
    ).matches
      ? 'dark'
      : 'light';
    syncFavicon();
  }

  function openProfile() {
    profileOpen = true;
    userMenuOpen = false;
  }

  function openTeamDialog() {
    openCreateTeamRequest += 1;
    chooseAccessTab('teams');
  }

  function markCopySuccess(control: NonNullable<typeof copiedControl>) {
    copiedControl = control;
    if (copiedControlTimer !== null) window.clearTimeout(copiedControlTimer);
    copiedControlTimer = window.setTimeout(() => {
      copiedControl = null;
      copiedControlTimer = null;
    }, 3000);
  }

  async function toggleSidebar() {
    if (preferences.sidebar_mode === 'hover') {
      preferences = {
        ...preferences,
        sidebar_mode: 'fixed',
        sidebar_collapsed: true
      };
    } else {
      preferences = {
        ...preferences,
        sidebar_collapsed: !preferences.sidebar_collapsed
      };
    }
    try {
      preferences = await api.updatePreferences({
        theme: preferences.theme,
        sidebar_mode: preferences.sidebar_mode,
        sidebar_collapsed: preferences.sidebar_collapsed,
        page_size: preferences.page_size,
        auto_load_more: preferences.auto_load_more
      });
    } catch (error) {
      errorMessage = describeError(error, '侧边导航设置保存失败');
    }
  }

  function handleGlobalKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') {
      userMenuOpen = false;
    }
  }

  function handleDocumentPointerDown(event: PointerEvent) {
    const target = event.target;
    if (!(target instanceof Element)) return;
    if (userMenuOpen && !target.closest('.sidebar-user-menu')) {
      userMenuOpen = false;
    }
  }

  function chooseTeam(teamID: string) {
    const selection = teamSelection(
      teamID,
      hasPlatformRole,
      platform?.scope.id,
      teams
    );
    if (!selection) return;
    selectedTeamId = selection.teamId;
    selectedProjectId = selection.projectId;
    selectedScopeId = selection.scopeId;
    selectedResourceId = '';
  }

  function chooseProject(projectID: string) {
    const selection = projectSelection(
      projectID,
      selectedTeamId,
      selectedTeam?.scope.id,
      platform?.scope.id,
      projects
    );
    selectedTeamId = selection.teamId;
    selectedProjectId = selection.projectId;
    selectedScopeId = selection.scopeId;
    selectedResourceId = '';
  }

  function resourceInActiveWorkspace(resource: Resource) {
    return resourceInWorkspace(
      resource,
      activeScope?.type,
      platform?.scope.id,
      selectedTeam?.scope.id,
      selectedTeamProjects.map((project) => project.scope.id),
      selectedProject?.scope.id
    );
  }

  async function action(operation: () => Promise<void>) {
    busy = true;
    errorMessage = '';
    try {
      await operation();
    } catch (error) {
      errorMessage = describeError(error, '操作失败');
    } finally {
      busy = false;
    }
  }

  async function triggerMockError() {
    if (mockErrorBusy) return;
    mockErrorBusy = true;
    mockErrorMessage = '';
    mockErrorHTTPStatus = undefined;
    mockErrorCode = '';
    mockErrorType = '';
    if (mockErrorTimer !== null) window.clearTimeout(mockErrorTimer);
    try {
      await api.mockError();
    } catch (error) {
      if (error instanceof ApiError) {
        mockErrorMessage = error.message;
        mockErrorHTTPStatus = error.status || undefined;
        mockErrorCode = error.code;
        mockErrorType = error.type || '';
      } else {
        mockErrorMessage = describeError(error, '模拟故障请求失败，请重试');
        mockErrorCode = 'E0045';
      }
      mockErrorTimer = window.setTimeout(() => {
        mockErrorMessage = '';
        mockErrorHTTPStatus = undefined;
        mockErrorCode = '';
        mockErrorType = '';
        mockErrorTimer = null;
      }, 5_000);
    } finally {
      mockErrorBusy = false;
    }
  }

  function describeError(error: unknown, fallback: string) {
    let message: string;
    if (
      error instanceof ApiError &&
      error.status === 409 &&
      error.message === 'Resource conflicts with existing data'
    ) {
      message = '当前级别下已有同名 AI 接入或凭据冲突，请更换名称后重试。';
    } else {
      message = formatErrorMessage(error, fallback, {
        forbidden: '当前账号没有执行此操作的权限。',
        unauthorized: '会话已过期，请重新登录。',
        invalidJson: '配置必须是有效的 JSON 对象。'
      });
    }
    describedErrorMessage = message;
    describedErrorType = error instanceof ApiError ? error.type || '' : '';
    return message;
  }

  const viewTitle = (currentView: View) => getViewTitle(currentView);
  const viewBreadcrumb = (currentView: View) => getViewBreadcrumb(currentView);

  const scopeName = (id: string) => getScopeName(scopeChoices, id);
  const scopeType = (id: string) => getScopeType(scopeChoices, id);

  function resourceScopeChoicesForPermission(
    workspaceScopeId: string,
    scopes: ScopeChoice[],
    permission: 'resource:create' | 'resource:update',
    platformAdmin: boolean,
    userId: string | undefined,
    roleList: RoleDefinition[],
    groupList: Group[],
    memberships: Record<string, string[]>,
    roleBindings: RoleBinding[]
  ): ScopeChoice[] {
    if (!workspaceScopeId) return [];
    return scopesInWorkspace(scopes, workspaceScopeId).filter((scope) => {
      const canManage =
        platformAdmin ||
        getActorPermissionsAtScope(
          scope.id,
          userId,
          platformAdmin,
          roleList,
          groupList,
          memberships,
          roleBindings,
          scopes
        ).includes(permission);
      return canManage;
    });
  }

  $: resourceCreateScopeOptions = resourceScopeChoicesForPermission(
    selectedScopeId,
    scopeChoices,
    'resource:create',
    isPlatformAdmin,
    currentUser?.id,
    roles,
    groups,
    groupMembers,
    bindings
  );
  $: resourceUpdateScopeOptions = resourceScopeChoicesForPermission(
    selectedScopeId,
    scopeChoices,
    'resource:update',
    isPlatformAdmin,
    currentUser?.id,
    roles,
    groups,
    groupMembers,
    bindings
  );

  $: providerManageScopeOptions = scopesInWorkspace(
    scopeChoices,
    selectedScopeId
  ).filter(
    (scope) =>
      isPlatformAdmin ||
      getActorPermissionsAtScope(
        scope.id,
        currentUser?.id,
        isPlatformAdmin,
        roles,
        groups,
        groupMembers,
        bindings,
        scopeChoices
      ).includes('provider:manage')
  );

  function resourceCanManage(resource: Resource, permission: string) {
    return canManageResource(
      resource,
      permission,
      selectedScopeId,
      isPlatformAdmin,
      actorPermissionsAtScope(resource.scope_id)
    );
  }

  function resourcePermissionLabel(resource: Resource) {
    if (isPlatformAdmin) return '可管理';
    const permissions = new Set(actorPermissionsAtScope(resource.scope_id));
    const rolePermissions = new Map(
      resourceRoles.map((role) => [role.id, role.permissions])
    );
    const groupIDs = new Set(
      groups
        .filter((group) =>
          groupMembers[group.id]?.includes(currentUser?.id ?? '')
        )
        .map((group) => group.id)
    );
    for (const binding of resourceRoleBindings) {
      if (
        binding.resource_id !== resource.id ||
        (binding.subject_type === 'user' &&
          binding.subject_id !== currentUser?.id) ||
        (binding.subject_type === 'group' && !groupIDs.has(binding.subject_id))
      )
        continue;
      for (const permission of rolePermissions.get(binding.role_id) ?? [])
        permissions.add(String(permission));
    }
    if (
      ['resource:create', 'resource:update', 'resource:delete'].some(
        (permission) => permissions.has(permission)
      )
    )
      return '可管理';
    if (permissions.has('resource:use')) return '可使用';
    if (permissions.has('resource:read')) return '可查看';
    return '无权限';
  }

  function userRoleBindings(userID: string) {
    return getUserRoleBindings(userID, groups, groupMembers, bindings);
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

  $: providerManage =
    isPlatformAdmin ||
    actorPermissionsAtScope(selectedScopeId).includes('provider:manage');
  $: aiEngineManage =
    isPlatformAdmin ||
    actorPermissionsAtScope(selectedScopeId).includes('engine:manage');
  $: skillManageScopes = scopeChoices.filter((scope) =>
    getActorPermissionsAtScope(
      scope.id,
      currentUser?.id,
      isPlatformAdmin,
      roles,
      groups,
      groupMembers,
      bindings,
      scopeChoices
    ).includes('skill:manage')
  );
  $: expertManageScopes = scopeChoices.filter((scope) =>
    getActorPermissionsAtScope(
      scope.id,
      currentUser?.id,
      isPlatformAdmin,
      roles,
      groups,
      groupMembers,
      bindings,
      scopeChoices
    ).includes('expert:manage')
  );
  $: expertGroupManageScopes = scopeChoices.filter((scope) =>
    getActorPermissionsAtScope(
      scope.id,
      currentUser?.id,
      isPlatformAdmin,
      roles,
      groups,
      groupMembers,
      bindings,
      scopeChoices
    ).includes('expert_group:manage')
  );

  function resourceSchemaName(kind: string) {
    return getResourceSchemaName(kind, schemas);
  }

  function resourceIcon(kind: string) {
    return getResourceIcon(kind, schemas);
  }
</script>

<svelte:head>
  <meta name="description" content="OpsSeek platform control plane" />
</svelte:head>

<svelte:window on:keydown={handleGlobalKeydown} />
<TooltipPortal />

<AuthGate
  bind:authState
  {currentUser}
  onAuthenticated={completeAuthenticatedSession}
/>
{#if authState !== 'loading' && authState !== 'login' && !currentUser?.must_change_password}
  <AppShell
    {sidebarCompact}
    sidebarHoverMode={preferences.sidebar_mode === 'hover'}
  >
    <aside
      class="sidebar"
      class:sidebar-compact={sidebarCompact}
      on:mouseenter={() => (sidebarHovered = true)}
      on:mouseleave={() => (sidebarHovered = false)}
    >
      <button
        type="button"
        class="brand"
        aria-label="返回总览"
        data-tooltip={brandTooltip}
        on:click={() => chooseView('overview')}
      >
        <OpsSeekLogo size={30} /><span class="brand-copy"
          >OpsSeek<small>智能诊断平台</small></span
        >
      </button>
      <button
        type="button"
        class="workspace-label"
        aria-label="触发一次模拟故障，用于自举诊断测试"
        data-tooltip="触发一次模拟故障，用于自举诊断测试"
        disabled={mockErrorBusy}
        aria-busy={mockErrorBusy}
        on:click={triggerMockError}
        >{mockErrorBusy ? '请求中…' : 'WORKSPACE'}</button
      >
      <nav id="main-navigation" aria-label="主导航">
        <button
          aria-label="总览"
          class:active={view === 'overview'}
          class="nav-item"
          on:click={() => chooseView('overview')}
          data-tooltip={sidebarCompact ? '总览' : undefined}
          ><LayoutDashboard
            size={18}
            strokeWidth={1.8}
            aria-hidden="true"
          /><span class="nav-item-label">总览</span></button
        >
        <button
          aria-label="项目"
          class:active={view === 'project'}
          class="nav-item"
          on:click={() => chooseView('project')}
          data-tooltip={sidebarCompact ? '项目' : undefined}
          ><FolderKanban size={18} strokeWidth={1.8} aria-hidden="true" /><span
            class="nav-item-label">项目</span
          ></button
        >
        <button
          aria-label="资源"
          class:active={view === 'resource'}
          class="nav-item"
          on:click={() => chooseView('resource')}
          data-tooltip={sidebarCompact ? '资源' : undefined}
          ><Boxes size={18} strokeWidth={1.8} aria-hidden="true" /><span
            class="nav-item-label">资源</span
          ></button
        >
        <button
          aria-label="模型"
          class:active={view === 'llm'}
          class="nav-item"
          on:click={() => chooseView('llm')}
          data-tooltip={sidebarCompact ? '模型' : undefined}
          ><Bot size={18} strokeWidth={1.8} aria-hidden="true" /><span
            class="nav-item-label">模型</span
          ></button
        >
        <button
          aria-label="技能"
          class:active={view === 'skill'}
          class="nav-item"
          on:click={() => chooseView('skill')}
          data-tooltip={sidebarCompact ? '技能' : undefined}
          ><ClipboardCheck
            size={18}
            strokeWidth={1.8}
            aria-hidden="true"
          /><span class="nav-item-label">技能</span></button
        >
        <button
          aria-label="专家"
          class:active={view === 'expert'}
          class="nav-item"
          on:click={() => chooseView('expert')}
          data-tooltip={sidebarCompact ? '专家' : undefined}
          ><UserRoundCog size={18} strokeWidth={1.8} aria-hidden="true" /><span
            class="nav-item-label">专家</span
          ></button
        >
        <button
          aria-label="诊断"
          class:active={view === 'diagnosis'}
          class="nav-item"
          on:click={() => chooseView('diagnosis')}
          data-tooltip={sidebarCompact ? '诊断' : undefined}
          ><Sparkles size={18} strokeWidth={1.8} aria-hidden="true" /><span
            class="nav-item-label">诊断</span
          ></button
        >
        <button
          aria-label="巡检"
          class:active={view === 'inspection'}
          class="nav-item"
          on:click={() => chooseView('inspection')}
          data-tooltip={sidebarCompact ? '巡检' : undefined}
          ><Stethoscope size={18} strokeWidth={1.8} aria-hidden="true" /><span
            class="nav-item-label">巡检</span
          ></button
        >
        <button
          aria-label="通知"
          class:active={view === 'notification'}
          class="nav-item"
          on:click={() => chooseView('notification')}
          data-tooltip={sidebarCompact ? '通知' : undefined}
          ><Bell size={18} strokeWidth={1.8} aria-hidden="true" /><span
            class="nav-item-label">通知</span
          ></button
        >
        <button
          aria-label="观测"
          class:active={view === 'observability'}
          class="nav-item"
          on:click={() => chooseView('observability')}
          data-tooltip={sidebarCompact ? '观测' : undefined}
          ><Gauge size={18} strokeWidth={1.8} aria-hidden="true" /><span
            class="nav-item-label">观测</span
          ></button
        >
        <div class="nav-group">
          <button
            aria-label="权限"
            class:active={view === 'access'}
            class="nav-item"
            on:click={() => chooseView('access')}
            data-tooltip={sidebarCompact ? '权限' : undefined}
            ><Network size={18} strokeWidth={1.8} aria-hidden="true" /><span
              class="nav-item-label">权限</span
            ></button
          >
        </div>
      </nav>
      <div class="sidebar-footer">
        <div class="user-menu-wrap sidebar-user-menu">
          <button
            class="user-menu-trigger"
            aria-label="打开用户菜单"
            aria-expanded={userMenuOpen}
            on:click={() => (userMenuOpen = !userMenuOpen)}
          >
            {#if avatarURL}<img
                src={avatarURL}
                alt=""
                class="avatar avatar-image"
              />{:else}<span class="avatar"
                >{(currentUser?.name || currentUser?.id || 'U')
                  .slice(0, 1)
                  .toUpperCase()}</span
              >{/if}<span class="user-menu-name"
              >{currentUser?.name || currentUser?.id}</span
            >
          </button>
          {#if userMenuOpen}<div class="user-menu" role="menu">
              <button role="menuitem" on:click={openProfile}
                ><UserRound
                  size={16}
                  strokeWidth={1.8}
                  aria-hidden="true"
                />个人中心</button
              ><button role="menuitem" on:click={logout} disabled={busy}
                ><LogOut
                  size={16}
                  strokeWidth={1.8}
                  aria-hidden="true"
                />退出登录</button
              >
            </div>{/if}
        </div>
        <button
          type="button"
          class="sidebar-toggle"
          class:sidebar-toggle-collapsed={sidebarCompact}
          class:sidebar-toggle-expanded={!sidebarCompact}
          aria-label={sidebarCompact ? '展开导航栏' : '折叠导航栏'}
          aria-controls="main-navigation"
          aria-expanded={!sidebarCompact}
          data-tooltip={sidebarCompact ? '展开导航栏' : '折叠导航栏'}
          on:click={toggleSidebar}
        >
          {#if sidebarCompact}<ChevronRight
              size={18}
              strokeWidth={1}
              aria-hidden="true"
            />{:else}<ChevronLeft
              size={18}
              strokeWidth={1}
              aria-hidden="true"
            />{/if}
        </button>
      </div>
    </aside>

    <main
      class="main-content"
      class:diagnosis-main-content={view === 'diagnosis'}
    >
      <Topbar
        breadcrumb={view === 'access'
          ? viewBreadcrumb(view)
          : `${activeScope?.name ?? '平台'} / ${viewBreadcrumb(view)}`}
        title={viewTitle(view)}
        activeMessage={mockErrorMessage || activeMessage}
        activeMessageTone={mockErrorMessage ? 'error' : activeMessageTone}
        activeMessageHTTPStatus={mockErrorHTTPStatus}
        activeMessageCode={mockErrorCode || undefined}
        activeMessageType={mockErrorType ||
          (errorMessage === describedErrorMessage
            ? describedErrorType
            : undefined)}
        messageInChildSurface={messageInChildSurface && !mockErrorMessage}
        {hasPlatformRole}
        {selectedTeamId}
        {selectedProjectId}
        {teams}
        {projects}
        {chooseTeam}
        {chooseProject}
      />

      {#if view === 'overview'}
        {#if OverviewPage}<OverviewPage
            {teams}
            projects={visibleProjects}
            {visibleResources}
            {resourceConnectionChecks}
            scopeId={selectedScopeId}
            {providers}
            {skillCount}
            {expertCount}
            organizationTeamCount={overviewTeamCount}
            organizationMemberCount={overviewMemberCount}
            {resourceSchemaName}
            onOpenProject={(project) => {
              selectedTeamId = project.team_id;
              selectedProjectId = project.id;
              selectedScopeId = project.scope.id;
              chooseView('project');
            }}
            onOpenDiagnosis={() => chooseView('diagnosis')}
            onOpenInspection={() => chooseView('inspection')}
            onOpenNotifications={() => chooseView('notification')}
            onOpenModels={() => chooseView('llm')}
            onOpenAccess={() => chooseView('access')}
            onOpenResources={() => chooseView('resource')}
            onOpenResource={(resource) => {
              selectedResourceId = resource.id;
              chooseView('resource');
            }}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'project'}
        {#if ProjectPage}<ProjectPage
            {teams}
            allProjects={projects}
            {visibleProjects}
            availableResources={visibleResources}
            bind:selectedProjectId
            bind:selectedScopeId
            bind:projectAreaTab
            focusApplicationId={projectApplicationFocusId}
            allTeamsSelected={!selectedTeamId}
            {busy}
            onSelectTeam={(team) => {
              selectedTeamId = team.id;
              selectedProjectId = '';
              selectedScopeId = team.scope.id;
            }}
            onSelectAllTeams={() => chooseTeam('')}
            onSelectProject={(project) => {
              selectedProjectId = project.id;
              selectedScopeId = project.scope.id;
              selectedTeamId = project.team_id;
            }}
            onOpenTeamDialog={openTeamDialog}
            onProjectCreated={(project) => (projects = [...projects, project])}
            onProjectUpdated={(project) =>
              (projects = projects.map((item) =>
                item.id === project.id ? project : item
              ))}
            onProjectDeleted={(project) =>
              (projects = projects.filter((item) => item.id !== project.id))}
            canManageProject={(project) =>
              isPlatformAdmin ||
              actorPermissionsAtScope(project.scope.id).includes(
                'project:manage'
              )}
            onResourceCreated={(resource) => {
              resources = [
                resource,
                ...resources.filter((item) => item.id !== resource.id)
              ];
            }}
            onRequestResourceCreate={(request) => {
              applicationResourceResult = null;
              applicationResourceCancelledId = '';
              applicationResourceRequest = request;
              void loadPage('resource');
            }}
            resourceCreationResult={applicationResourceResult}
            resourceCreationCancelledId={applicationResourceCancelledId}
            onNotice={(message) => (notice = message)}
            onError={(message) => (errorMessage = message)}
            onOpenDiagnosis={(project) => {
              selectedProjectId = project.id;
              selectedScopeId = project.scope.id;
              selectedApplicationId = '';
              chooseView('diagnosis');
            }}
            onOpenApplicationDiagnosis={(project, application) => {
              selectedProjectId = project.id;
              selectedScopeId = project.scope.id;
              selectedApplicationId = application.id;
              chooseView('diagnosis');
            }}
            onOpenResource={(resource) => {
              selectedResourceId = resource.id;
              selectedScopeId = resource.scope_id;
              const project = projects.find(
                (item) => item.scope.id === resource.scope_id
              );
              const team = teams.find(
                (item) => item.scope.id === resource.scope_id
              );
              selectedTeamId = project?.team_id ?? team?.id ?? '';
              selectedProjectId = project?.id ?? '';
              resourceNavigationToken += 1;
              resourceNavigationTarget = {
                id: resource.id,
                name: resource.name,
                token: resourceNavigationToken
              };
              chooseView('resource');
            }}
            onNavigateToProjectApplication={async (project, applicationRef) => {
              selectedTeamId = project.team_id;
              selectedProjectId = project.id;
              selectedScopeId = project.scope.id;
              projectAreaTab = 'applications';
              projectApplicationFocusId = '';
              try {
                const projectWorkspace = await api.projectWorkspace(project.id);
                const target =
                  projectWorkspace.applications.find(
                    (application) => application.id === applicationRef
                  ) ??
                  projectWorkspace.applications.find(
                    (application) =>
                      application.name === applicationRef ||
                      application.id === applicationRef
                  );
                if (target) projectApplicationFocusId = target.id;
              } catch (error) {
                errorMessage = describeError(error, '读取项目应用失败');
              }
              chooseView('project');
            }}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
        {#if applicationResourceRequest}
          {#if ResourcePage}<ResourcePage
              {visibleResources}
              bind:selectedResourceId
              bind:childSurfaceActive={resourceChildSurfaceActive}
              bind:busy
              onSelectResourceScope={(scopeId) => {
                selectedScopeId = scopeId;
                const project = projects.find(
                  (item) => item.scope.id === scopeId
                );
                const team = teams.find((item) => item.scope.id === scopeId);
                selectedTeamId = project?.team_id ?? team?.id ?? '';
                selectedProjectId = project?.id ?? '';
              }}
              onWorkspaceReload={loadWorkspace}
              {resourceCanManage}
              {resourcePermissionLabel}
              {scopeType}
              {resourceCreateScopeOptions}
              {resourceUpdateScopeOptions}
              {formatDate}
              {resourceIcon}
              {selectedScopeId}
              {scopeName}
              onNotice={(message) => (notice = message)}
              onError={(message) => (errorMessage = message)}
              bind:resources
              {schemas}
              {activeMessage}
              {activeMessageTone}
              workflowOnly
              workflowPositionTarget={applicationResourceRequest.coverageTarget ??
                ''}
              workflowRequest={applicationResourceRequest}
              onWorkflowComplete={(requestId, resource) => {
                const request = applicationResourceRequest;
                if (!request || request.id !== requestId) return;
                applicationResourceResult = resource
                  ? { requestId, instanceId: request.instanceId, resource }
                  : null;
                applicationResourceCancelledId = resource ? '' : requestId;
                applicationResourceRequest = null;
              }}
            />{:else}<div class="page-loading" aria-busy="true">
              正在加载资源配置…
            </div>{/if}
        {/if}
      {:else if view === 'resource'}
        {#if ResourcePage}<ResourcePage
            {visibleResources}
            resourceScopeIDs={resourceWorkspaceScopeIDs}
            bind:selectedResourceId
            {resourceNavigationTarget}
            bind:resourceConnectionChecks
            bind:childSurfaceActive={resourceChildSurfaceActive}
            bind:busy
            bind:connectionBusy
            onSelectResourceScope={(scopeId) => {
              selectedScopeId = scopeId;
              const project = projects.find(
                (item) => item.scope.id === scopeId
              );
              const team = teams.find((item) => item.scope.id === scopeId);
              selectedTeamId = project?.team_id ?? team?.id ?? '';
              selectedProjectId = project?.id ?? '';
            }}
            onWorkspaceReload={loadWorkspace}
            {resourceCanManage}
            {resourcePermissionLabel}
            {scopeType}
            {resourceCreateScopeOptions}
            {resourceUpdateScopeOptions}
            {formatDate}
            {resourceIcon}
            {selectedResource}
            {selectedResourceCanDelete}
            {selectedResourceHasConnector}
            {selectedScopeId}
            {selectedResourceCanUpdate}
            {scopeName}
            onNotice={(message) => (notice = message)}
            onError={(message) => (errorMessage = message)}
            bind:resources
            {schemas}
            {activeMessage}
            {activeMessageTone}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'llm'}
        {#if LLMPage}<LLMPage
            {providers}
            scopeId={selectedScopeId}
            {scopeName}
            {scopeType}
            {scopeChoices}
            {providerManageScopeOptions}
            canManageProvider={providerManage}
            canManageEngine={aiEngineManage}
            onProvidersChanged={(items) => (providers = items)}
            onNotice={(message) => (notice = message)}
            onError={(message) => (errorMessage = message)}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'observability'}
        {#if ObservabilityPage}<ObservabilityPage
            scopeId={selectedScopeId}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'inspection'}
        {#if InspectionPage}<InspectionPage
            scopeId={selectedScopeId}
            {executableTargets}
            {teams}
            {projects}
            {experts}
            {expertGroups}
            {skills}
            {scopeName}
            onNotice={(message) => (notice = message)}
            onError={(message) => (errorMessage = message)}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'notification'}
        {#if NotificationPage}<NotificationPage
            scopeId={selectedScopeId}
            onNotice={(message) => (notice = message)}
            onError={(message) => (errorMessage = message)}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'diagnosis'}
        {#if DiagnosisPage}<DiagnosisPage
            scopeId={selectedScopeId}
            projectId={selectedProjectId}
            applicationProjects={activeScope?.type === 'platform'
              ? projects
              : activeScope?.type === 'team'
                ? selectedTeamProjects
                : selectedProject
                  ? [selectedProject]
                  : []}
            applicationTeams={teams}
            activeScopeType={activeScope?.type ?? ''}
            platformScopeId={platform?.scope.id ?? ''}
            applicationId={selectedApplicationId}
            runAction={action}
            {describeError}
            onError={(message) => (errorMessage = message)}
            {formatDate}
            scopeLabel={activeScope?.name ?? '当前级别'}
            {resources}
            {contextResources}
            {resourceInActiveWorkspace}
            {busy}
            onNotice={(message) => (notice = message)}
            {resourceIcon}
            {resourceSchemaName}
            {scopeName}
            {scopeType}
            {skills}
            {experts}
            {expertGroups}
            currentUserId={currentUser?.id ?? ''}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'expert'}
        {#if ExpertsPage}<ExpertsPage
            {resources}
            {skills}
            scopeId={selectedScopeId}
            {scopeName}
            {expertManageScopes}
            {expertGroupManageScopes}
            onReload={() => loadDomainCatalogs(selectedScopeId)}
            onNotice={(message: string) => (notice = message)}
            onError={(message: string) => (errorMessage = message)}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'skill'}
        {#if SkillRegistryPage}<SkillRegistryPage
            {skills}
            {resources}
            manageScopes={skillManageScopes}
            scopeId={selectedScopeId}
            {scopeName}
            onReload={() => loadDomainCatalogs(selectedScopeId)}
            onNotice={(message) => (notice = message)}
            onError={(message) => (errorMessage = message)}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {:else if view === 'access'}
        {#if AccessPage}<AccessPage
            bind:accessTab
            {openCreateTeamRequest}
            onCreateTeamRequestHandled={() => (openCreateTeamRequest = 0)}
            bind:teams
            {projects}
            onTeamDeleted={(team) => {
              projects = projects.filter(
                (project) => project.team_id !== team.id
              );
              if (selectedTeamId === team.id) chooseTeam('');
            }}
            {resources}
            {scopeChoices}
            preferredScopeId={selectedScopeId}
            {selectedTeamId}
            {selectedProjectId}
            {currentUser}
            {isPlatformAdmin}
            onNotice={(message) => (notice = message)}
            onError={(message) => (errorMessage = message)}
          />{:else}<div class="page-loading" aria-busy="true">
            正在加载页面…
          </div>{/if}
      {/if}
    </main>
    {#if profileOpen}
      <ProfilePage
        bind:currentUser
        {avatarURL}
        bind:preferences
        roleBindings={currentUser ? userRoleBindings(currentUser.id) : []}
        {scopeChoices}
        onApplyTheme={applyTheme}
        onNotice={(message) => (notice = message)}
        onError={(message) => (errorMessage = message)}
        onCancel={() => (profileOpen = false)}
      />
    {/if}
  </AppShell>
{/if}
