<script lang="ts">
  import { api } from '../../lib/api';
  import type {
    DiagnosisCausalChain,
    DiagnosisEvidence,
    DiagnosisSnapshot,
    Resource,
    Application,
    Project
  } from '../../lib/api';
  import ResourceBrandIcon from '../../components/ResourceBrandIcon.svelte';
  import ApplicationRuntimeIcon from '../../components/ApplicationRuntimeIcon.svelte';
  import ScopeLevelBadge from '../../components/ScopeLevelBadge.svelte';
  import Tabs from '../../components/Tabs.svelte';
  import SelectableList from '../../components/SelectableList.svelte';
  import SearchInput from '../../components/SearchInput.svelte';
  import {
    ArrowDown,
    ArrowUp,
    ArrowUpDown,
    ChevronLeft,
    ChevronRight,
    ListFilter
  } from 'lucide-svelte';
  import {
    resourceDomainFor,
    resourceCatalogDomainOrder
  } from '../resource/resourceCatalog';
  import { diagnosisApplicationRuntimeLabel } from './diagnosisUtils';

  let details: Partial<Record<string, Promise<DiagnosisEvidence>>> = {};
  let detailSession = '';
  $: if (detailSession !== (diagnosisSnapshot?.session.id ?? '')) {
    detailSession = diagnosisSnapshot?.session.id ?? '';
    details = {};
  }
  function toggleEvidence(open: boolean, evidence: DiagnosisEvidence) {
    if (!open) {
      delete details[evidence.id];
      return;
    }
    details[evidence.id] = api.diagnosisEvidence(
      evidence.session_id,
      evidence.id
    );
  }

  type DiagnosisEvidenceTimelineItem = {
    id: string;
    kind:
      | 'turn'
      | 'analysis'
      | 'observation'
      | 'phase'
      | 'tool-group'
      | 'knowledge-group'
      | 'tool'
      | 'status';
    title: string;
    detail?: string;
    status?: string;
    tool?: string;
    input?: string;
    output?: string;
    duration?: string;
    children?: DiagnosisEvidenceTimelineItem[];
    evidenceIds?: string[];
  };

  export let diagnosisSnapshot: DiagnosisSnapshot | null = null;
  export let diagnosisTargets: Resource[] = [];
  export let diagnosisApplications: Application[] = [];
  export let applicationProjects: Project[] = [];
  export let applicationTeams: Array<{ id: string; name: string }> = [];
  export let diagnosisApplicationIds: string[] = [];
  export let diagnosisTargetIds: string[] = [];
  export let diagnosisContextTab: 'context' | 'evidence' = 'context';
  export let toggleDiagnosisContext: (resourceID: string) => void;
  export let replaceDiagnosisTargets:
    ((resourceIDs: string[]) => void | Promise<void>) | undefined = undefined;
  export let toggleDiagnosisApplication: (application: Application) => void;
  export let contextUsage = { used: 0, total: 0 };
  export let resourceIcon: (kind: string) => string;
  export let resourceSchemaName: (kind: string) => string;
  export let scopeName: (id: string) => string;
  export let scopeType: (id: string) => string;
  export let applicationProjectName: (application: Application) => string;
  export let applicationScopeType: (application: Application) => string;
  export let diagnosisActiveCausalChain: (
    snapshot: DiagnosisSnapshot | null
  ) => DiagnosisCausalChain | null;
  export let diagnosisCausalNodes: (
    chain: DiagnosisCausalChain
  ) => DiagnosisCausalChain['nodes'];
  export let diagnosisCausalEvidenceIDs: (
    chain: DiagnosisCausalChain,
    nodeID: string
  ) => string[];
  export let scrollToDiagnosisEvidence: (id: string) => void;
  export let diagnosisEvidenceTimeline: (
    snapshot: DiagnosisSnapshot | null
  ) => DiagnosisEvidenceTimelineItem[];
  export let diagnosisEvidenceSourceTools: (
    snapshot: DiagnosisSnapshot,
    evidence: DiagnosisEvidence
  ) => string[];
  export let diagnosisEvidenceSummary: (evidence: DiagnosisEvidence) => string;
  export let loadMoreDiagnosisEvidence: () => void;
  export let diagnosisEvidenceLoading = false;
  export let diagnosisResourceName: (resourceID?: string) => string;
  export let formatDate: (value: string) => string;

  type ContextLayout = 'grouped' | 'navigation' | 'table';
  type ContextSortColumn = 'name' | 'kind' | 'ownership';
  type ContextTableRow = {
    id: string;
    name: string;
    kind: string;
    ownershipName: string;
    ownershipType: string;
    selected: boolean;
    category: 'application' | 'resource';
    application?: Application;
    resource?: Resource;
  };

  let contextLayout: ContextLayout = 'navigation';
  let contextTableSearch = '';
  let contextTableSort: ContextSortColumn = 'name';
  let contextTableSortDirection: 'ascending' | 'descending' = 'ascending';
  let selectedFirst = false;
  let contextScrollHasOverflow = false;
  let contextTableScrollHasOverflow = false;

  function trackOverflow(
    node: HTMLDivElement,
    onChange: (hasOverflow: boolean) => void
  ) {
    const updateOverflow = () => {
      onChange(node.scrollHeight > node.clientHeight + 1);
    };
    const mutationObserver = new MutationObserver(updateOverflow);
    mutationObserver.observe(node, { childList: true, subtree: true });
    const resizeObserver =
      typeof ResizeObserver === 'undefined'
        ? undefined
        : new ResizeObserver(updateOverflow);
    resizeObserver?.observe(node);
    updateOverflow();

    return {
      destroy() {
        mutationObserver.disconnect();
        resizeObserver?.disconnect();
      }
    };
  }

  function trackContextScroll(node: HTMLDivElement) {
    return trackOverflow(node, (hasOverflow) => {
      contextScrollHasOverflow = hasOverflow;
    });
  }

  function trackContextTableScroll(node: HTMLDivElement) {
    return trackOverflow(node, (hasOverflow) => {
      contextTableScrollHasOverflow = hasOverflow;
    });
  }

  const contextLayoutOptions: ContextLayout[] = [
    'grouped',
    'navigation',
    'table'
  ];

  function stepContextLayout(direction: -1 | 1) {
    const currentIndex = contextLayoutOptions.findIndex(
      (option) => option === contextLayout
    );
    const nextIndex =
      (currentIndex + direction + contextLayoutOptions.length) %
      contextLayoutOptions.length;
    contextLayout = contextLayoutOptions[nextIndex];
  }

  $: coverageTargets = diagnosisSnapshot?.runs?.at(-1)?.target_states ?? [];
  $: observedTargetCount = coverageTargets.filter(
    (target) =>
      target.status === 'context_loaded' ||
      target.status === 'observed' ||
      target.status === 'succeeded'
  ).length;

  function targetStatusLabel(status: string) {
    return (
      {
        context_loaded: '已加载上下文',
        observed: '已有读取结果',
        succeeded: '读取完成',
        running: '读取中',
        pending: '尚未读取',
        not_checked: '尚未读取',
        forbidden: '无权限',
        cancelled: '已取消'
      }[status] ?? '读取失败'
    );
  }

  function scopeLevelLabel(type: string) {
    return type === 'platform' ? '平台' : type === 'team' ? '团队' : '项目';
  }

  function contextRowScopeType(row: ContextTableRow) {
    return row.application
      ? applicationScopeType(row.application)
      : row.resource
        ? scopeType(row.resource.scope_id)
        : 'project';
  }

  type ResourceGroup = {
    domain: string;
    resources: Resource[];
    selectedCount: number;
  };

  type ApplicationListGroup = {
    id: string;
    teamName: string;
    projectName: string;
    applications: Application[];
  };

  $: resourceGroups = groupResourcesByDomain(
    diagnosisTargets,
    diagnosisTargetIds
  );

  $: applicationTreeTeams = groupApplicationsByTeam(
    diagnosisApplications,
    applicationProjects,
    applicationTeams
  );

  $: applicationListGroups = applicationTreeTeams.flatMap((team) =>
    team.projects.map((project) => ({
      id: `${team.id}:${project.id}`,
      teamName: team.name,
      projectName: project.name,
      applications: project.applications
    }))
  );

  $: contextTableRows = buildContextTableRows(
    diagnosisApplications,
    diagnosisTargets,
    diagnosisApplicationIds,
    diagnosisTargetIds,
    applicationProjectName,
    resourceSchemaName,
    scopeName,
    scopeType
  );

  $: filteredContextTableRows = sortContextTableRows(
    contextTableRows.filter((row) =>
      `${row.name} ${row.kind} ${row.ownershipName} ${row.ownershipType}`
        .toLocaleLowerCase()
        .includes(contextTableSearch.trim().toLocaleLowerCase())
    ),
    contextTableSort,
    contextTableSortDirection,
    selectedFirst
  );

  function groupApplicationsByTeam(
    applications: Application[],
    projects: Project[],
    teams: Array<{ id: string; name: string }>
  ) {
    const projectByID = new Map(
      projects.map((project) => [project.id, project])
    );
    const teamByID = new Map(teams.map((team) => [team.id, team]));
    const grouped = new Map<
      string,
      {
        id: string;
        name: string;
        projects: Array<{
          id: string;
          name: string;
          applications: Application[];
        }>;
      }
    >();

    for (const application of applications) {
      const project = projectByID.get(application.project_id);
      const teamID = project?.team_id ?? 'unknown-team';
      let team = grouped.get(teamID);
      if (!team) {
        team = {
          id: teamID,
          name: teamByID.get(teamID)?.name ?? '未归属团队',
          projects: []
        };
        grouped.set(teamID, team);
      }
      let projectGroup = team.projects.find(
        (item) => item.id === application.project_id
      );
      if (!projectGroup) {
        projectGroup = {
          id: application.project_id,
          name: project?.name ?? '所属项目未知',
          applications: []
        };
        team.projects.push(projectGroup);
      }
      projectGroup.applications.push(application);
    }

    return [...grouped.values()];
  }

  function buildContextTableRows(
    applications: Application[],
    resources: Resource[],
    applicationIDs: string[],
    resourceIDs: string[],
    projectName: (application: Application) => string,
    schemaName: (kind: string) => string,
    resourceScopeName: (id: string) => string,
    resourceScopeType: (id: string) => string
  ): ContextTableRow[] {
    const selectedApplications = new Set(applicationIDs);
    const selectedResources = new Set(resourceIDs);
    return [
      ...applications.map((application) => ({
        id: `application:${application.id}`,
        name: application.name,
        kind: diagnosisApplicationRuntimeLabel(application.runtime_kind),
        ownershipName: projectName(application),
        ownershipType: '项目',
        selected: selectedApplications.has(application.id),
        category: 'application' as const,
        application
      })),
      ...resources.map((resource) => ({
        id: `resource:${resource.id}`,
        name: resource.name,
        kind: schemaName(resource.kind),
        ownershipName: resourceScopeName(resource.scope_id),
        ownershipType: scopeLevelLabel(resourceScopeType(resource.scope_id)),
        selected: selectedResources.has(resource.id),
        category: 'resource' as const,
        resource
      }))
    ];
  }

  function sortContextTableRows(
    rows: ContextTableRow[],
    column: ContextSortColumn,
    direction: 'ascending' | 'descending',
    prioritizeSelected: boolean
  ) {
    const directionFactor = direction === 'ascending' ? 1 : -1;
    return [...rows].sort((left, right) => {
      if (prioritizeSelected && left.selected !== right.selected)
        return left.selected ? -1 : 1;
      const leftValue =
        column === 'name'
          ? left.name
          : column === 'kind'
            ? left.kind
            : left.ownershipName;
      const rightValue =
        column === 'name'
          ? right.name
          : column === 'kind'
            ? right.kind
            : right.ownershipName;
      return (
        leftValue.localeCompare(rightValue, 'zh-CN', {
          sensitivity: 'base'
        }) * directionFactor
      );
    });
  }

  function toggleContextTableSort(column: ContextSortColumn) {
    if (contextTableSort === column) {
      contextTableSortDirection =
        contextTableSortDirection === 'ascending' ? 'descending' : 'ascending';
      return;
    }
    contextTableSort = column;
    contextTableSortDirection = 'ascending';
  }

  function contextSortDescription(column: ContextSortColumn) {
    if (contextTableSort !== column) return '未排序';
    return contextTableSortDirection === 'ascending' ? '升序' : '降序';
  }

  function groupResourcesByDomain(resources: Resource[], targetIds: string[]) {
    const selected = new Set(targetIds);
    const byDomain = new Map<string, Resource[]>();
    for (const resource of resources) {
      const domain = resourceDomainFor(resource);
      const group = byDomain.get(domain);
      if (group) group.push(resource);
      else byDomain.set(domain, [resource]);
    }
    const domains = [...byDomain.keys()].sort((a, b) => {
      const indexA = resourceCatalogDomainOrder.indexOf(a);
      const indexB = resourceCatalogDomainOrder.indexOf(b);
      return (
        (indexA === -1 ? resourceCatalogDomainOrder.length : indexA) -
        (indexB === -1 ? resourceCatalogDomainOrder.length : indexB)
      );
    });
    return domains.map((domain) => {
      const groupResources = byDomain.get(domain) ?? [];
      return {
        domain,
        resources: groupResources,
        selectedCount: groupResources.filter((resource) =>
          selected.has(resource.id)
        ).length
      };
    });
  }

  function groupResourcesByType(resources: Resource[]) {
    const byType = new Map<string, Resource[]>();
    for (const resource of resources) {
      const group = byType.get(resource.kind);
      if (group) group.push(resource);
      else byType.set(resource.kind, [resource]);
    }
    return [...byType].map(([kind, groupedResources]) => ({
      kind,
      resources: groupedResources
    }));
  }

  function toggleApplicationGroup(applications: Application[]) {
    const ids = new Set(applications.map((application) => application.id));
    const allSelected = applications.every((application) =>
      diagnosisApplicationIds.includes(application.id)
    );
    const nextIDs = allSelected
      ? diagnosisApplicationIds.filter((id) => !ids.has(id))
      : [...new Set([...diagnosisApplicationIds, ...ids])];
    for (const application of applications) {
      const isSelected = diagnosisApplicationIds.includes(application.id);
      if (isSelected === allSelected) toggleDiagnosisApplication(application);
    }
    diagnosisApplicationIds = nextIDs;
  }

  function toggleResourceGroup(resources: Resource[]) {
    const ids = new Set(resources.map((resource) => resource.id));
    const allSelected = resources.every((resource) =>
      diagnosisTargetIds.includes(resource.id)
    );
    const nextIDs = allSelected
      ? diagnosisTargetIds.filter((id) => !ids.has(id))
      : [...new Set([...diagnosisTargetIds, ...ids])];
    if (replaceDiagnosisTargets) {
      void replaceDiagnosisTargets(nextIDs);
    } else {
      for (const resource of resources) {
        const isSelected = diagnosisTargetIds.includes(resource.id);
        if (isSelected === allSelected) toggleDiagnosisContext(resource.id);
      }
      diagnosisTargetIds = nextIDs;
    }
  }
</script>

<aside class="diagnosis-context-panel-f">
  <div class="diagnosis-panel-top">
    <div>
      <h2>诊断工作台 <small>WORKBENCH</small></h2>
      <small
        >{diagnosisApplicationIds.length} 个应用 · {diagnosisTargetIds.length} 个资源已选</small
      >
    </div>
  </div>
  <Tabs
    className="diagnosis-context-tabs"
    value={diagnosisContextTab}
    ariaLabel="诊断面板"
    items={[
      { value: 'context', label: '上下文' },
      { value: 'evidence', label: '证据链' }
    ]}
    onChange={(value) =>
      (diagnosisContextTab = value as 'context' | 'evidence')}
  />
  {#if diagnosisContextTab === 'context'}
    <div class="diagnosis-context-fixed">
      <div class="diagnosis-context-budget" aria-label="上下文窗口使用量">
        <div class="diagnosis-context-budget-head">
          <strong>上下文窗口</strong><span
            >{contextUsage.used.toLocaleString()} / {contextUsage.total.toLocaleString()}
            Token</span
          >
        </div>
        <div class="diagnosis-context-budget-track">
          <span
            style={`width: ${contextUsage.total ? Math.min(100, (contextUsage.used / contextUsage.total) * 100) : 0}%`}
          ></span>
        </div>
      </div>
      <div class="diagnosis-context-layout-switcher">
        <button
          class="diagnosis-context-layout-arrow"
          type="button"
          aria-label="切换到上一个展示方式"
          data-tooltip="上一个展示方式"
          on:click={() => stepContextLayout(-1)}
          ><ChevronLeft size={14} aria-hidden="true" /></button
        >
        <div
          class="diagnosis-context-layout-tabs"
          role="tablist"
          aria-label="上下文展示方式"
        >
          <button
            type="button"
            role="tab"
            aria-selected={contextLayout === 'grouped'}
            class:active={contextLayout === 'grouped'}
            on:click={() => (contextLayout = 'grouped')}
          >
            列表分组
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={contextLayout === 'navigation'}
            class:active={contextLayout === 'navigation'}
            on:click={() => (contextLayout = 'navigation')}
          >
            分层导航
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={contextLayout === 'table'}
            class:active={contextLayout === 'table'}
            on:click={() => (contextLayout = 'table')}
          >
            紧凑表格
          </button>
        </div>
        <button
          class="diagnosis-context-layout-arrow"
          type="button"
          aria-label="切换到下一个展示方式"
          data-tooltip="下一个展示方式"
          on:click={() => stepContextLayout(1)}
          ><ChevronRight size={14} aria-hidden="true" /></button
        >
      </div>
    </div>
    <div
      class="diagnosis-context-scroll"
      class:has-overflow={contextScrollHasOverflow}
      use:trackContextScroll
    >
      {#if contextLayout === 'grouped'}
        <section
          class="diagnosis-context-section diagnosis-context-layout-enter"
        >
          <div class="diagnosis-context-section-title">
            <strong>应用</strong><small
              >{diagnosisApplicationIds.length} / {diagnosisApplications.length}</small
            >
          </div>
          {#if diagnosisApplications.length}
            {#each applicationListGroups as group (group.id)}
              {@const selectedInGroup = group.applications.filter(
                (application) =>
                  diagnosisApplicationIds.includes(application.id)
              ).length}
              <details
                class="diagnosis-resource-group diagnosis-context-list-group"
                data-context-application-group={group.id}
                open
              >
                <summary>
                  <span class="diagnosis-context-layer-select">
                    <input
                      type="checkbox"
                      checked={selectedInGroup === group.applications.length}
                      aria-checked={selectedInGroup > 0 &&
                      selectedInGroup < group.applications.length
                        ? 'mixed'
                        : selectedInGroup === group.applications.length}
                      aria-label={`全选${group.teamName} ${group.projectName} 下的应用`}
                      on:click={(event) => event.stopPropagation()}
                      on:change={() =>
                        toggleApplicationGroup(group.applications)}
                    />
                    <span class="diagnosis-resource-group-name"
                      ><strong>{group.teamName} · {group.projectName}</strong
                      ></span
                    >
                  </span>
                  <small
                    >{selectedInGroup ? `已选 ${selectedInGroup} / ` : ''}{group
                      .applications.length} 个应用</small
                  >
                  <span class="diagnosis-evidence-chevron" aria-hidden="true"
                    >›</span
                  >
                </summary>
                <SelectableList
                  className="diagnosis-resource-list-f diagnosis-context-grouped-list"
                  ariaLabel={`${group.teamName} ${group.projectName} 可选应用`}
                >
                  {#each group.applications as application (application.id)}
                    <div
                      class:selected={diagnosisApplicationIds.includes(
                        application.id
                      )}
                    >
                      <input
                        type="checkbox"
                        checked={diagnosisApplicationIds.includes(
                          application.id
                        )}
                        aria-label={`选择应用 ${application.name}`}
                        on:change={() =>
                          toggleDiagnosisApplication(application)}
                      />
                      <span class="diagnosis-resource-icon"
                        ><ApplicationRuntimeIcon
                          runtimeKind={application.runtime_kind}
                          size={14}
                        /></span
                      >
                      <span class="diagnosis-resource-copy"
                        ><strong>{application.name}</strong></span
                      >
                      <span
                        class="diagnosis-resource-kind"
                        data-tooltip={diagnosisApplicationRuntimeLabel(
                          application.runtime_kind
                        )}
                        >{diagnosisApplicationRuntimeLabel(
                          application.runtime_kind
                        )}</span
                      >
                      <span class="diagnosis-resource-scope">
                        <ScopeLevelBadge
                          type={applicationScopeType(application) as
                            'platform' | 'team' | 'project'}
                          label={scopeLevelLabel(
                            applicationScopeType(application)
                          )}
                        />
                        <small>{applicationProjectName(application)}</small>
                      </span>
                    </div>
                  {/each}
                </SelectableList>
              </details>
            {/each}
          {:else}
            <p class="diagnosis-empty">当前范围没有可用于诊断的应用。</p>
          {/if}
        </section>
        <section
          class="diagnosis-context-section diagnosis-context-layout-enter"
        >
          <div class="diagnosis-context-section-title">
            <strong>资源</strong><small
              >{diagnosisTargetIds.length} / {diagnosisTargets.length}</small
            >
          </div>
          {#if diagnosisTargets.length}
            {#each resourceGroups as group (group.domain)}
              <details
                class="diagnosis-resource-group diagnosis-context-list-group"
                data-context-domain={group.domain}
                open
              >
                <summary>
                  <span class="diagnosis-context-layer-select">
                    <input
                      type="checkbox"
                      checked={group.selectedCount === group.resources.length}
                      aria-checked={group.selectedCount > 0 &&
                      group.selectedCount < group.resources.length
                        ? 'mixed'
                        : group.selectedCount === group.resources.length}
                      aria-label={`全选${group.domain}资源`}
                      on:click={(event) => event.stopPropagation()}
                      on:change={() => toggleResourceGroup(group.resources)}
                    />
                    <span class="diagnosis-resource-group-name"
                      ><strong>{group.domain}</strong></span
                    >
                  </span>
                  <small
                    >{group.selectedCount
                      ? `已选 ${group.selectedCount} / `
                      : ''}{group.resources.length} 个</small
                  >
                  <span class="diagnosis-evidence-chevron" aria-hidden="true"
                    >›</span
                  >
                </summary>
                <SelectableList
                  className="diagnosis-resource-list-f diagnosis-context-grouped-list"
                  ariaLabel={`${group.domain} 可选资源`}
                >
                  {#each group.resources as resource (resource.id)}
                    <div
                      class:selected={diagnosisTargetIds.includes(resource.id)}
                    >
                      <input
                        type="checkbox"
                        checked={diagnosisTargetIds.includes(resource.id)}
                        aria-label={`选择资源 ${resource.name}`}
                        on:change={() => toggleDiagnosisContext(resource.id)}
                      />
                      <span class="diagnosis-resource-icon"
                        ><ResourceBrandIcon
                          {resource}
                          fallback={resourceIcon(resource.kind)}
                          size={14}
                        /></span
                      >
                      <span class="diagnosis-resource-copy"
                        ><strong>{resource.name}</strong></span
                      >
                      <span
                        class="diagnosis-resource-kind"
                        data-tooltip={resourceSchemaName(resource.kind)}
                        >{resourceSchemaName(resource.kind)}</span
                      >
                      <span class="diagnosis-resource-scope">
                        <ScopeLevelBadge
                          type={scopeType(resource.scope_id) as
                            'platform' | 'team' | 'project'}
                          label={scopeLevelLabel(scopeType(resource.scope_id))}
                        />
                        <small>{scopeName(resource.scope_id)}</small>
                      </span>
                    </div>
                  {/each}
                </SelectableList>
              </details>
            {/each}
          {:else}
            <p class="diagnosis-empty">当前作用域没有可用于诊断的活动资源。</p>
          {/if}
        </section>
      {:else if contextLayout === 'navigation'}
        <section
          class="diagnosis-context-section diagnosis-context-layout-enter"
        >
          <div class="diagnosis-context-section-title">
            <strong>应用</strong><small
              >{diagnosisApplicationIds.length} / {diagnosisApplications.length}</small
            >
          </div>
          {#if diagnosisApplications.length}
            {#each applicationTreeTeams as team (team.id)}
              {@const teamApplications = team.projects.flatMap(
                (project) => project.applications
              )}
              {@const selectedInTeam = teamApplications.filter((application) =>
                diagnosisApplicationIds.includes(application.id)
              ).length}
              <details
                class="diagnosis-resource-group diagnosis-context-cascade-team"
                data-context-team={team.id}
                open
              >
                <summary>
                  <span class="diagnosis-context-layer-select">
                    <input
                      type="checkbox"
                      checked={selectedInTeam === teamApplications.length}
                      aria-checked={selectedInTeam > 0 &&
                      selectedInTeam < teamApplications.length
                        ? 'mixed'
                        : selectedInTeam === teamApplications.length}
                      aria-label={`全选团队 ${team.name} 下的应用`}
                      on:click={(event) => event.stopPropagation()}
                      on:change={() => toggleApplicationGroup(teamApplications)}
                    />
                    <span class="diagnosis-resource-group-name"
                      ><strong>{team.name}</strong></span
                    >
                  </span>
                  <small
                    >{selectedInTeam
                      ? `已选 ${selectedInTeam} / `
                      : ''}{teamApplications.length} 个</small
                  >
                  <span class="diagnosis-evidence-chevron" aria-hidden="true"
                    >›</span
                  >
                </summary>
                <div class="diagnosis-context-layer-projects">
                  {#each team.projects as project (project.id)}
                    {@const selectedInProject = project.applications.filter(
                      (application) =>
                        diagnosisApplicationIds.includes(application.id)
                    ).length}
                    <details
                      class="diagnosis-resource-group diagnosis-context-cascade-project"
                      data-context-project={project.id}
                      open
                    >
                      <summary>
                        <span class="diagnosis-context-layer-select">
                          <input
                            type="checkbox"
                            checked={selectedInProject ===
                              project.applications.length}
                            aria-checked={selectedInProject > 0 &&
                            selectedInProject < project.applications.length
                              ? 'mixed'
                              : selectedInProject ===
                                project.applications.length}
                            aria-label={`全选项目 ${project.name} 下的应用`}
                            on:click={(event) => event.stopPropagation()}
                            on:change={() =>
                              toggleApplicationGroup(project.applications)}
                          />
                          <span class="diagnosis-resource-group-name"
                            ><strong>{project.name}</strong></span
                          >
                        </span>
                        <small
                          >{selectedInProject
                            ? `已选 ${selectedInProject} / `
                            : ''}{project.applications.length} 个应用</small
                        >
                        <span
                          class="diagnosis-evidence-chevron"
                          aria-hidden="true">›</span
                        >
                      </summary>
                      <SelectableList
                        className="diagnosis-resource-list-f"
                        ariaLabel={`${team.name} ${project.name} 可选应用`}
                      >
                        {#each project.applications as application (application.id)}
                          <div
                            class:selected={diagnosisApplicationIds.includes(
                              application.id
                            )}
                          >
                            <input
                              type="checkbox"
                              checked={diagnosisApplicationIds.includes(
                                application.id
                              )}
                              on:change={() =>
                                toggleDiagnosisApplication(application)}
                            />
                            <span class="diagnosis-resource-icon"
                              ><ApplicationRuntimeIcon
                                runtimeKind={application.runtime_kind}
                                size={14}
                              /></span
                            >
                            <span class="diagnosis-resource-copy"
                              ><strong>{application.name}</strong></span
                            >
                            <span class="diagnosis-resource-scope">
                              <ScopeLevelBadge
                                type={applicationScopeType(application) as
                                  'platform' | 'team' | 'project'}
                                label={scopeLevelLabel(
                                  applicationScopeType(application)
                                )}
                              />
                              <small>{project.name}</small>
                            </span>
                          </div>
                        {/each}
                      </SelectableList>
                    </details>
                  {/each}
                </div>
              </details>
            {/each}
          {:else}
            <p class="diagnosis-empty">当前范围没有可用于诊断的应用。</p>
          {/if}
        </section>
        <section
          class="diagnosis-context-section diagnosis-context-layout-enter"
        >
          <div class="diagnosis-context-section-title">
            <strong>资源</strong><small
              >{diagnosisTargetIds.length} / {diagnosisTargets.length}</small
            >
          </div>
          {#if diagnosisTargets.length}
            {#each resourceGroups as group (group.domain)}
              {@const typeGroups = groupResourcesByType(group.resources)}
              <details
                class="diagnosis-resource-group diagnosis-context-cascade-domain"
                data-context-domain={group.domain}
                open
              >
                <summary>
                  <span class="diagnosis-context-layer-select">
                    <input
                      type="checkbox"
                      checked={group.selectedCount === group.resources.length}
                      aria-checked={group.selectedCount > 0 &&
                      group.selectedCount < group.resources.length
                        ? 'mixed'
                        : group.selectedCount === group.resources.length}
                      aria-label={`全选${group.domain}资源`}
                      on:click={(event) => event.stopPropagation()}
                      on:change={() => toggleResourceGroup(group.resources)}
                    />
                    <span class="diagnosis-resource-group-name"
                      ><strong>{group.domain}</strong></span
                    >
                  </span>
                  <small
                    >{group.selectedCount
                      ? `已选 ${group.selectedCount} / `
                      : ''}{group.resources.length} 个</small
                  >
                  <span class="diagnosis-evidence-chevron" aria-hidden="true"
                    >›</span
                  >
                </summary>
                <div class="diagnosis-context-layer-projects">
                  {#each typeGroups as typeGroup (typeGroup.kind)}
                    {@const selectedInType = typeGroup.resources.filter(
                      (resource) => diagnosisTargetIds.includes(resource.id)
                    ).length}
                    <details
                      class="diagnosis-resource-group diagnosis-context-cascade-project"
                      data-context-type={typeGroup.kind}
                      open
                    >
                      <summary>
                        <span class="diagnosis-context-layer-select">
                          <input
                            type="checkbox"
                            checked={selectedInType ===
                              typeGroup.resources.length}
                            aria-checked={selectedInType > 0 &&
                            selectedInType < typeGroup.resources.length
                              ? 'mixed'
                              : selectedInType === typeGroup.resources.length}
                            aria-label={`全选${resourceSchemaName(typeGroup.kind)}资源`}
                            on:click={(event) => event.stopPropagation()}
                            on:change={() =>
                              toggleResourceGroup(typeGroup.resources)}
                          />
                          <span class="diagnosis-resource-group-name"
                            ><strong
                              >{resourceSchemaName(typeGroup.kind)}</strong
                            ></span
                          >
                        </span>
                        <small
                          >{selectedInType
                            ? `已选 ${selectedInType} / `
                            : ''}{typeGroup.resources.length} 个</small
                        >
                        <span
                          class="diagnosis-evidence-chevron"
                          aria-hidden="true">›</span
                        >
                      </summary>
                      <SelectableList
                        className="diagnosis-resource-list-f"
                        ariaLabel={`${group.domain} ${resourceSchemaName(typeGroup.kind)} 可选资源`}
                      >
                        {#each typeGroup.resources as resource (resource.id)}
                          <div
                            class:selected={diagnosisTargetIds.includes(
                              resource.id
                            )}
                          >
                            <input
                              type="checkbox"
                              checked={diagnosisTargetIds.includes(resource.id)}
                              on:change={() =>
                                toggleDiagnosisContext(resource.id)}
                            />
                            <span class="diagnosis-resource-icon"
                              ><ResourceBrandIcon
                                {resource}
                                fallback={resourceIcon(resource.kind)}
                                size={14}
                              /></span
                            >
                            <span class="diagnosis-resource-copy"
                              ><strong>{resource.name}</strong></span
                            >
                            <span class="diagnosis-resource-scope">
                              <ScopeLevelBadge
                                type={scopeType(resource.scope_id) as
                                  'platform' | 'team' | 'project'}
                                label={scopeLevelLabel(
                                  scopeType(resource.scope_id)
                                )}
                              />
                              <small>{scopeName(resource.scope_id)}</small>
                            </span>
                          </div>
                        {/each}
                      </SelectableList>
                    </details>
                  {/each}
                </div>
              </details>
            {/each}
          {:else}
            <p class="diagnosis-empty">当前作用域没有可用于诊断的活动资源。</p>
          {/if}
        </section>
      {:else}
        <section
          class="diagnosis-context-table-panel diagnosis-context-layout-enter"
          aria-label="全部对象"
        >
          <div
            class="diagnosis-context-section-title diagnosis-context-table-toolbar"
          >
            <strong>全部</strong>
            <SearchInput
              className="diagnosis-context-table-search"
              bind:value={contextTableSearch}
              width="100%"
              height="29px"
              placeholder="搜索对象、类型或归属"
              ariaLabel="搜索诊断上下文对象"
            />
            <small class="diagnosis-context-table-count"
              >{filteredContextTableRows.length} / {contextTableRows.length}</small
            >
          </div>
          <div
            class="diagnosis-context-table-scroll"
            class:has-overflow={contextTableScrollHasOverflow}
            use:trackContextTableScroll
          >
            <table class="diagnosis-context-table">
              <thead>
                <tr>
                  <th class="diagnosis-context-table-selection-column">
                    <button
                      class:active={selectedFirst}
                      type="button"
                      aria-label={selectedFirst
                        ? '取消已选优先排序'
                        : '将已选对象排在最前'}
                      aria-pressed={selectedFirst}
                      data-tooltip={selectedFirst
                        ? '取消已选优先排序'
                        : '将已选对象排在最前'}
                      on:click={() => (selectedFirst = !selectedFirst)}
                      ><ListFilter size={13} aria-hidden="true" /></button
                    >
                  </th>
                  <th
                    aria-sort={contextTableSort === 'name'
                      ? contextTableSortDirection
                      : 'none'}
                  >
                    <button
                      type="button"
                      aria-label={`按对象排序，${contextSortDescription('name')}`}
                      on:click={() => toggleContextTableSort('name')}
                      >对象{#if contextTableSort === 'name'}{#if contextTableSortDirection === 'ascending'}<ArrowUp
                            size={11}
                            aria-hidden="true"
                          />{:else}<ArrowDown
                            size={11}
                            aria-hidden="true"
                          />{/if}{:else}<ArrowUpDown
                          size={11}
                          aria-hidden="true"
                        />{/if}</button
                    >
                  </th>
                  <th
                    aria-sort={contextTableSort === 'kind'
                      ? contextTableSortDirection
                      : 'none'}
                  >
                    <button
                      type="button"
                      aria-label={`按类型排序，${contextSortDescription('kind')}`}
                      on:click={() => toggleContextTableSort('kind')}
                      >类型{#if contextTableSort === 'kind'}{#if contextTableSortDirection === 'ascending'}<ArrowUp
                            size={11}
                            aria-hidden="true"
                          />{:else}<ArrowDown
                            size={11}
                            aria-hidden="true"
                          />{/if}{:else}<ArrowUpDown
                          size={11}
                          aria-hidden="true"
                        />{/if}</button
                    >
                  </th>
                  <th
                    aria-sort={contextTableSort === 'ownership'
                      ? contextTableSortDirection
                      : 'none'}
                  >
                    <button
                      type="button"
                      aria-label={`按归属排序，${contextSortDescription('ownership')}`}
                      on:click={() => toggleContextTableSort('ownership')}
                      >归属{#if contextTableSort === 'ownership'}{#if contextTableSortDirection === 'ascending'}<ArrowUp
                            size={11}
                            aria-hidden="true"
                          />{:else}<ArrowDown
                            size={11}
                            aria-hidden="true"
                          />{/if}{:else}<ArrowUpDown
                          size={11}
                          aria-hidden="true"
                        />{/if}</button
                    >
                  </th>
                </tr>
              </thead>
              <tbody>
                {#each filteredContextTableRows as row (row.id)}
                  <tr class:selected={row.selected}>
                    <td class="diagnosis-context-table-selection-column">
                      <input
                        type="checkbox"
                        checked={row.selected}
                        aria-label={`选择${row.category === 'application' ? '应用' : '资源'} ${row.name}`}
                        on:change={() =>
                          row.application
                            ? toggleDiagnosisApplication(row.application)
                            : row.resource &&
                              toggleDiagnosisContext(row.resource.id)}
                      />
                    </td>
                    <td data-tooltip={row.name}>
                      <span class="diagnosis-context-table-object">
                        <span class="diagnosis-context-table-object-icon">
                          {#if row.application}<ApplicationRuntimeIcon
                              runtimeKind={row.application.runtime_kind}
                              size={13}
                              className="diagnosis-context-table-entity-icon"
                            />{:else if row.resource}<ResourceBrandIcon
                              resource={row.resource}
                              fallback={resourceIcon(row.resource.kind)}
                              size={13}
                            />{/if}
                        </span>
                        <span class="diagnosis-context-table-object-name"
                          >{row.name}</span
                        >
                      </span>
                    </td>
                    <td data-tooltip={row.kind}>{row.kind}</td>
                    <td
                      data-tooltip={`${row.ownershipName} · ${row.ownershipType}`}
                    >
                      <span class="diagnosis-context-table-owner">
                        <ScopeLevelBadge
                          type={contextRowScopeType(row) as
                            'platform' | 'team' | 'project'}
                          label={row.ownershipType}
                        />
                        <span class="diagnosis-context-table-owner-level"
                          >{row.ownershipName}</span
                        >
                      </span>
                    </td>
                  </tr>
                {:else}
                  <tr
                    ><td class="diagnosis-context-table-empty" colspan="4"
                      >没有匹配的对象</td
                    ></tr
                  >
                {/each}
              </tbody>
            </table>
          </div>
        </section>
      {/if}
    </div>
  {:else}
    <div class="diagnosis-evidence-pane">
      {#if coverageTargets.length > 0}
        <section class="diagnosis-target-coverage" aria-label="对象覆盖状态">
          <div class="diagnosis-evidence-section-title">
            <span>对象覆盖状态</span>
            <small
              >{observedTargetCount} / {coverageTargets.length} 个本轮对象已加载或读取</small
            >
          </div>
          <ul class="diagnosis-target-state-list">
            {#each coverageTargets as target (target.resource_id)}
              <li>
                <span>{diagnosisResourceName(target.resource_id)}</span><small
                  >{targetStatusLabel(target.status)}</small
                >
              </li>
            {/each}
          </ul>
        </section>
      {/if}
      <section class="diagnosis-causal-chain-panel" aria-label="精选因果证据链">
        <div class="diagnosis-evidence-section-title">
          <span>精选因果证据链</span>
          {#if diagnosisActiveCausalChain(diagnosisSnapshot)}
            <small
              >当前结论 · 第 {diagnosisActiveCausalChain(diagnosisSnapshot)
                ?.version} 轮</small
            >
          {/if}
        </div>
        {#if diagnosisActiveCausalChain(diagnosisSnapshot)}
          <p class="diagnosis-causal-summary">
            {diagnosisActiveCausalChain(diagnosisSnapshot)?.summary}
          </p>
          <div class="diagnosis-causal-path">
            {#each diagnosisCausalNodes(diagnosisActiveCausalChain(diagnosisSnapshot)!) as node, index (node.id)}
              {#if index > 0}<span
                  class="diagnosis-causal-arrow"
                  aria-hidden="true">↓</span
                >{/if}
              {@const evidenceIDs = diagnosisCausalEvidenceIDs(
                diagnosisActiveCausalChain(diagnosisSnapshot)!,
                node.id
              )}
              <article
                class="diagnosis-causal-node {node.kind}"
                class:unverified={node.status === 'unverified'}
              >
                <div>
                  <small
                    >{node.kind === 'cause'
                      ? '原因'
                      : node.kind === 'mechanism'
                        ? '作用机制'
                        : node.kind === 'effect'
                          ? '结果'
                          : node.kind === 'exclusion'
                            ? '已排除'
                            : '待核验'}</small
                  >
                  <strong>{node.statement}</strong>
                </div>
                <span class="diagnosis-causal-status {node.status}"
                  >{node.status === 'confirmed'
                    ? '已确认'
                    : node.status === 'likely'
                      ? '较可能'
                      : node.status === 'refuted'
                        ? '已推翻'
                        : '待核验'}</span
                >
                {#if evidenceIDs.length}
                  <div class="diagnosis-causal-references">
                    {#each evidenceIDs as id (id)}<button
                        type="button"
                        on:click={() => scrollToDiagnosisEvidence(id)}
                        >E{id.slice(0, 8)}</button
                      >{/each}
                  </div>
                {/if}
              </article>
            {/each}
          </div>
        {:else}
          <p class="diagnosis-empty">
            完成一轮带工具证据的诊断后，这里会显示与当前结论直接相关的因果证据链。
          </p>
        {/if}
      </section>
      {#if diagnosisSnapshot?.causal_chains && diagnosisSnapshot.causal_chains.length > 1}
        <details class="diagnosis-causal-history">
          <summary
            >诊断演进 <small
              >{diagnosisSnapshot.causal_chains.length} 个版本</small
            ></summary
          >
          {#each diagnosisSnapshot.causal_chains as chain (chain.id)}
            <div
              class:active={chain.id ===
                diagnosisActiveCausalChain(diagnosisSnapshot)?.id}
            >
              <strong>第 {chain.version} 轮</strong><small
                >{chain.status === 'active'
                  ? '当前结论'
                  : chain.status === 'partial'
                    ? '结论不完整'
                    : '已被后续证据更新'}</small
              >
              <p>{chain.summary}</p>
            </div>
          {/each}
        </details>
      {/if}
      <details class="diagnosis-evidence-record">
        <summary
          >完整取证记录 <small>分析观察、工具调用与环境反馈</small></summary
        >
        <div class="diagnosis-evidence-timeline">
          {#each diagnosisEvidenceTimeline(diagnosisSnapshot) as item (item.id)}
            {#if item.kind === 'turn'}
              <details class="diagnosis-evidence-chain">
                <summary>
                  <span
                    class="diagnosis-evidence-chain-marker"
                    aria-hidden="true"
                  ></span>
                  <span
                    class="diagnosis-evidence-chain-title"
                    data-tooltip={item.title}>{item.title}</span
                  >
                  <small>{item.detail}</small>
                  <span class="diagnosis-evidence-chevron">›</span>
                </summary>
                <div class="diagnosis-evidence-chain-body">
                  {#each item.children ?? [] as child (child.id)}
                    {#if child.kind === 'tool-group' || child.kind === 'knowledge-group'}
                      {@const group = child}
                      <details
                        class="diagnosis-evidence-event tool-event tool-group"
                      >
                        <summary>
                          <span
                            class="diagnosis-evidence-marker {group.kind ===
                            'knowledge-group'
                              ? 'knowledge'
                              : 'tool'}"
                          ></span>
                          <span class="diagnosis-evidence-event-main"
                            ><strong>{group.title}</strong><small
                              >{group.status}{#if group.detail}
                                · {group.detail}{/if}</small
                            ></span
                          >
                          <span class="diagnosis-evidence-chevron">›</span>
                        </summary>
                        <div class="diagnosis-evidence-tool-group">
                          {#each group.children ?? [] as tool (tool.id)}
                            <details
                              class="diagnosis-evidence-event tool-event {group.kind ===
                              'knowledge-group'
                                ? 'knowledge-event'
                                : ''}"
                            >
                              <summary>
                                <span
                                  class="diagnosis-evidence-marker {group.kind ===
                                  'knowledge-group'
                                    ? 'knowledge'
                                    : 'tool'}"
                                ></span>
                                <span class="diagnosis-evidence-event-main"
                                  ><strong>{tool.tool ?? tool.title}</strong
                                  ><small
                                    >{tool.status}{#if tool.duration}
                                      · {tool.duration}{/if}{#if tool.evidenceIds?.length}
                                      · 已生成证据 {tool.evidenceIds.length} 条{/if}</small
                                  ></span
                                >
                                <span class="diagnosis-evidence-chevron">›</span
                                >
                              </summary>
                              <div class="diagnosis-evidence-tool-detail">
                                {#if tool.evidenceIds?.length}<small
                                    class="diagnosis-evidence-links"
                                    >关联证据：{tool.evidenceIds.join(
                                      '、'
                                    )}</small
                                  >{/if}
                                <div>
                                  <small>入参 JSON</small>
                                  <pre>{tool.input ?? '暂无入参'}</pre>
                                </div>
                                <div>
                                  <small>出参 JSON</small>
                                  <pre>{tool.output ?? '暂无出参'}</pre>
                                </div>
                              </div>
                            </details>
                          {/each}
                        </div>
                      </details>
                    {:else if child.kind === 'tool'}
                      <details class="diagnosis-evidence-event tool-event">
                        <summary>
                          <span class="diagnosis-evidence-marker tool"></span>
                          <span class="diagnosis-evidence-event-main"
                            ><strong>{child.tool}</strong><small
                              >{child.status}{#if child.duration}
                                · {child.duration}{/if}{#if child.evidenceIds?.length}
                                · 已生成证据 {child.evidenceIds.length} 条{/if}</small
                            ></span
                          >
                          <span class="diagnosis-evidence-chevron">›</span>
                        </summary>
                        <div class="diagnosis-evidence-tool-detail">
                          {#if child.evidenceIds?.length}<small
                              class="diagnosis-evidence-links"
                              >关联证据：{child.evidenceIds.join('、')}</small
                            >{/if}
                          <div>
                            <small>入参 JSON</small>
                            <pre>{child.input ?? '暂无入参'}</pre>
                          </div>
                          <div>
                            <small>出参 JSON</small>
                            <pre>{child.output ?? '暂无出参'}</pre>
                          </div>
                        </div>
                      </details>
                    {:else if child.kind === 'observation' && child.detail}
                      <details
                        class="diagnosis-evidence-event tool-event observation-event"
                      >
                        <summary>
                          <span class="diagnosis-evidence-marker observation"
                          ></span>
                          <span class="diagnosis-evidence-event-main"
                            ><strong>{child.title}</strong><small
                              >环境反馈</small
                            ></span
                          >
                          <span class="diagnosis-evidence-chevron">›</span>
                        </summary>
                        <div
                          class="diagnosis-evidence-tool-detail observation-detail"
                        >
                          <pre>{child.detail}</pre>
                        </div>
                      </details>
                    {:else}
                      <div class="diagnosis-evidence-event">
                        <span class="diagnosis-evidence-marker {child.kind}"
                        ></span>
                        <div class="diagnosis-evidence-event-main">
                          <strong>{child.title}</strong>{#if child.detail}<p>
                              {child.detail}
                            </p>{/if}
                        </div>
                      </div>
                    {/if}
                  {/each}
                </div>
              </details>
            {:else}
              <p class="diagnosis-empty">
                开始诊断后，模型思考、工具调用和环境观察会按时间顺序显示在这里。
              </p>
            {/if}
          {/each}
        </div>
      </details>
      {#if diagnosisSnapshot?.evidence?.length || diagnosisSnapshot?.evidence_next}
        <div class="diagnosis-evidence-snapshots">
          <div class="diagnosis-evidence-section-title">
            <span>证据快照（原始结果）</span><small
              >可由上方因果链直接引用</small
            ><b>{diagnosisSnapshot.evidence.length} 条</b>
          </div>
          {#each diagnosisSnapshot.evidence as evidence (evidence.id)}
            {@const sourceTools = diagnosisEvidenceSourceTools(
              diagnosisSnapshot,
              evidence
            )}
            <details
              on:toggle={(event) =>
                toggleEvidence(event.currentTarget.open, evidence)}
              class="diagnosis-evidence-snapshot"
              id={`evidence-${evidence.id}`}
            >
              <summary>
                <span
                  class="diagnosis-evidence-snapshot-marker"
                  aria-hidden="true"
                ></span>
                <span class="diagnosis-evidence-snapshot-main">
                  <strong>Evidence {evidence.id.slice(0, 8)}</strong>
                  <small
                    >{evidence.capability || 'Connector 只读结果'} · {diagnosisResourceName(
                      evidence.source_resource_id ?? evidence.target_resource_id
                    )} · {formatDate(evidence.collected_at)} · {evidence.partial
                      ? '部分结果'
                      : '完整结果'}{#if evidence.untrusted}
                      · 外部结果，需核验{/if}</small
                  >
                </span>
                <span class="diagnosis-evidence-chevron">›</span>
              </summary>
              <div class="diagnosis-evidence-snapshot-detail">
                <p>{diagnosisEvidenceSummary(evidence)}</p>
                {#if evidence.window_start || evidence.window_end}<small
                    class="diagnosis-evidence-window"
                    >时间窗口：{evidence.window_start
                      ? formatDate(evidence.window_start)
                      : '—'} 至 {evidence.window_end
                      ? formatDate(evidence.window_end)
                      : '—'}</small
                  >{/if}
                <small class="diagnosis-evidence-source"
                  >来源工具：{sourceTools.length
                    ? sourceTools.join('、')
                    : '未关联具体调用'}</small
                >
                <small class="diagnosis-evidence-id"
                  >Evidence ID：{evidence.id}</small
                >
                {#if details[evidence.id]}
                  {#await details[evidence.id]!}
                    <span>正在加载证据…</span>
                  {:then detail}
                    <pre>{JSON.stringify(detail.content, null, 2)}</pre>
                  {:catch}
                    <span>证据读取失败，请重新展开重试。</span>
                  {/await}
                {/if}
              </div>
            </details>
          {/each}
          {#if diagnosisSnapshot.evidence_next}
            <button
              class="diagnosis-evidence-load-more"
              type="button"
              disabled={diagnosisEvidenceLoading}
              on:click={loadMoreDiagnosisEvidence}
              >{diagnosisEvidenceLoading ? '正在加载…' : '加载更多证据'}</button
            >
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</aside>
