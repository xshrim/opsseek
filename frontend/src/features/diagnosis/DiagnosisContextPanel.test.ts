import { afterEach, expect, it, vi } from 'vitest';
import { flushSync, mount, unmount } from 'svelte';
import DiagnosisContextPanel from './DiagnosisContextPanel.svelte';
import type {
  Application,
  DiagnosisSnapshot,
  Project,
  Resource
} from '../../lib/api';

let component: ReturnType<typeof mount>;
afterEach(async () => {
  if (component) await unmount(component);
  document.body.innerHTML = '';
  vi.restoreAllMocks();
});

function resource(id: string, kind: string, name: string): Resource {
  return {
    id,
    scope_id: 'scope',
    kind,
    schema_version: 1,
    name,
    status: 'active',
    labels: {},
    config: {},
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z'
  };
}

function application(
  id: string,
  name: string,
  projectID = 'project'
): Application {
  return {
    id,
    project_id: projectID,
    name,
    description: '',
    runtime_kind: 'container',
    status: 'active',
    labels: {},
    critical: false,
    technical_owner_ids: [],
    operations_owner_ids: [],
    instances: [],
    dependencies: [],
    relations: [],
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z'
  };
}

function project(id: string, name: string, teamID: string): Project {
  return {
    id,
    platform_id: 'platform',
    team_id: teamID,
    scope: {
      id: `scope-${id}`,
      type: 'project',
      parent_id: `scope-${teamID}`,
      status: 'active'
    },
    name,
    description: '',
    icon: '',
    labels: {},
    importance_level: 'ITP3',
    technical_owner_ids: [],
    operations_owner_ids: [],
    summary: {
      applications: 0,
      applications_healthy: 0,
      instances: 0,
      instances_healthy: 0,
      resources: 0,
      events: 0,
      dependencies: 0
    },
    status: 'active',
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z'
  };
}

function mountPanel(props: {
  targets: Resource[];
  applications: Application[];
  targetIds: string[];
  applicationIds: string[];
  snapshot?: DiagnosisSnapshot | null;
  projects?: Project[];
  teams?: Array<{ id: string; name: string }>;
  toggleApplication?: (application: Application) => void;
  toggleResource?: (resourceID: string) => void;
}) {
  component = mount(DiagnosisContextPanel, {
    target: document.body,
    props: {
      diagnosisSnapshot: props.snapshot ?? null,
      diagnosisTargets: props.targets,
      diagnosisApplications: props.applications,
      applicationProjects: props.projects ?? [],
      applicationTeams: props.teams ?? [],
      diagnosisApplicationIds: props.applicationIds,
      diagnosisTargetIds: props.targetIds,
      diagnosisContextTab: 'context',
      toggleDiagnosisContext: props.toggleResource ?? (() => {}),
      replaceDiagnosisTargets: vi.fn(),
      replaceDiagnosisApplications: vi.fn(),
      toggleDiagnosisApplication: props.toggleApplication ?? (() => {}),
      contextUsage: { used: 0, total: 0 },
      resourceIcon: () => 'lucide:Circle',
      resourceSchemaName: (kind: string) => kind,
      scopeName: () => '平台',
      scopeType: () => 'platform',
      applicationProjectName: () => '默认项目',
      applicationScopeType: () => 'project',
      diagnosisActiveCausalChain: () => null,
      diagnosisCausalNodes: () => [],
      diagnosisCausalEvidenceIDs: () => [],
      scrollToDiagnosisEvidence: () => {},
      diagnosisEvidenceTimeline: () => [],
      diagnosisEvidenceSourceTools: () => [],
      diagnosisEvidenceSummary: () => '',
      loadMoreDiagnosisEvidence: () => {},
      diagnosisEvidenceLoading: false,
      diagnosisResourceName: () => '未知资源',
      formatDate: () => '—'
    }
  });
  flushSync();
}

it('renders the context list inside a scroll container so long lists stay reachable', () => {
  mountPanel({
    targets: [resource('r1', 'Host', '主机一')],
    applications: [application('a1', '应用一')],
    targetIds: ['r1'],
    applicationIds: ['a1']
  });

  const scroll = document.querySelector<HTMLElement>(
    '.diagnosis-context-scroll'
  );
  expect(scroll).not.toBeNull();
  // 应用与资源列表都应位于滚动容器内
  const applicationList = document.querySelector('[aria-label*="可选应用"]');
  const resourceList = document.querySelector('[aria-label*="可选资源"]');
  expect(applicationList).not.toBeNull();
  expect(resourceList).not.toBeNull();
  expect(scroll!.contains(applicationList!)).toBe(true);
  expect(scroll!.contains(resourceList!)).toBe(true);
  expect(
    document.querySelector('.diagnosis-context-fixed')?.contains(scroll!)
  ).toBe(false);
  expect(
    document.querySelector('.diagnosis-context-fixed .diagnosis-context-budget')
  ).not.toBeNull();
  expect(
    document.querySelector(
      '.diagnosis-context-fixed .diagnosis-context-layout-switcher'
    )
  ).not.toBeNull();
});

it('presents context layouts as compact selectable tabs', () => {
  mountPanel({
    targets: [resource('r1', 'Host', '主机一')],
    applications: [application('a1', '应用一')],
    targetIds: [],
    applicationIds: []
  });
  const layoutTabs = document.querySelectorAll<HTMLButtonElement>(
    '.diagnosis-context-layout-tabs [role="tab"]'
  );
  expect(layoutTabs).toHaveLength(3);
  expect(
    document.querySelectorAll(
      '.diagnosis-context-layout-tabs svg, .diagnosis-context-layout-tabs small'
    )
  ).toHaveLength(0);
  expect(layoutTabs[0].textContent).toContain('列表分组');
  expect(layoutTabs[0].getAttribute('aria-selected')).toBe('false');
  expect(layoutTabs[1].textContent).toContain('分层导航');
  expect(layoutTabs[1].getAttribute('aria-selected')).toBe('true');
  expect(
    [...document.querySelectorAll('.diagnosis-context-section-title')]
      .find((title) => title.querySelector('strong')?.textContent === '应用')
      ?.querySelector('small')?.textContent
  ).toBe('0 / 1');
  expect(
    [...document.querySelectorAll('.diagnosis-context-section-title')]
      .find((title) => title.querySelector('strong')?.textContent === '资源')
      ?.querySelector('small')?.textContent
  ).toBe('0 / 1');
  expect(layoutTabs[2].textContent).toContain('紧凑表格');
  layoutTabs[2].click();
  flushSync();
  expect(layoutTabs[2].getAttribute('aria-selected')).toBe('true');
  expect(document.querySelector('.diagnosis-context-table')).not.toBeNull();
  expect(
    document.querySelector('.diagnosis-context-table-toolbar > strong')
      ?.textContent
  ).toBe('全部');
  expect(
    document
      .querySelector('.diagnosis-context-table-toolbar')
      ?.classList.contains('diagnosis-context-section-title')
  ).toBe(true);
  layoutTabs[1].click();
  flushSync();
  expect(
    document.querySelector('.diagnosis-context-section-title > strong')
      ?.textContent
  ).toBe('应用');
  expect(
    document
      .querySelector('.diagnosis-context-section-title')
      ?.classList.contains('diagnosis-context-table-toolbar')
  ).toBe(false);
});

it('cycles grouped, navigation, and table layouts with the arrow controls', () => {
  mountPanel({
    targets: [resource('r1', 'Host', '主机一')],
    applications: [application('a1', '应用一')],
    targetIds: [],
    applicationIds: []
  });

  const arrows = document.querySelectorAll<HTMLButtonElement>(
    '.diagnosis-context-layout-arrow'
  );
  expect(arrows).toHaveLength(2);
  arrows[0].click();
  flushSync();
  expect(
    document.querySelectorAll('[data-context-application-group]')
  ).toHaveLength(1);
  expect(document.querySelectorAll('[data-context-domain]')).toHaveLength(1);

  arrows[1].click();
  flushSync();
  expect(document.querySelector('.diagnosis-context-table')).toBeNull();
  arrows[1].click();
  flushSync();
  expect(document.querySelector('.diagnosis-context-table')).not.toBeNull();
});

it('uses scheme 01 list groups for applications and resources', () => {
  mountPanel({
    targets: [
      resource('r1', 'Host', '主机一'),
      resource('r2', 'PostgreSQL', '主库')
    ],
    applications: [
      application('a1', '应用一', 'p1'),
      application('a2', '应用二', 'p1'),
      application('a3', '应用三', 'p2')
    ],
    targetIds: [],
    applicationIds: [],
    projects: [
      project('p1', '智能诊断平台', 't1'),
      project('p2', '支付平台', 't1')
    ],
    teams: [{ id: 't1', name: '运维团队' }]
  });

  document
    .querySelector<HTMLButtonElement>('.diagnosis-context-layout-arrow')!
    .click();
  flushSync();

  const applicationGroups = [
    ...document.querySelectorAll<HTMLElement>(
      '[data-context-application-group]'
    )
  ];
  expect(applicationGroups).toHaveLength(2);
  expect(
    applicationGroups.map(
      (group) =>
        group.querySelector('.diagnosis-resource-group-name strong')
          ?.textContent
    )
  ).toEqual(['运维团队 · 智能诊断平台', '运维团队 · 支付平台']);
  expect(
    applicationGroups[0].querySelectorAll('.diagnosis-resource-list-f > div')
  ).toHaveLength(2);

  const resourceGroups = [
    ...document.querySelectorAll<HTMLElement>('[data-context-domain]')
  ];
  expect(
    resourceGroups.map(
      (group) =>
        group.querySelector('.diagnosis-resource-group-name strong')
          ?.textContent
    )
  ).toEqual(['运行时', '数据库']);
  expect(
    resourceGroups[0].querySelectorAll('.diagnosis-resource-list-f > div')
  ).toHaveLength(1);
});

it('uses scheme 04 domain groups with visible type-level selection lists', () => {
  mountPanel({
    targets: [
      resource('r1', 'Host', '主机一'),
      resource('r2', 'PostgreSQL', '主库'),
      resource('r3', 'MySQL', '从库'),
      resource('r4', 'Kubernetes', '集群一')
    ],
    applications: [],
    targetIds: ['r2'],
    applicationIds: []
  });

  const groups = [
    ...document.querySelectorAll<HTMLElement>('[data-context-domain]')
  ];
  const names = groups.map(
    (group) =>
      group.querySelector('.diagnosis-resource-group-name strong')?.textContent
  );
  // 按域分组：运行时（Host+Kubernetes）、数据库（PostgreSQL+MySQL）
  expect(names).toEqual(['运行时', '数据库']);
  // Resource domains and type sections are expanded by default.
  expect(groups[0].hasAttribute('open')).toBe(true);
  expect(groups[1].hasAttribute('open')).toBe(true);
  const runtimeTypes = [
    ...groups[0].querySelectorAll<HTMLElement>('[data-context-type]')
  ];
  expect(runtimeTypes).toHaveLength(2);
  expect(runtimeTypes.every((type) => type.tagName === 'DETAILS')).toBe(true);
  expect(
    runtimeTypes[0].querySelector('input[aria-label^="全选"]')
  ).not.toBeNull();
  expect(runtimeTypes.every((type) => type.hasAttribute('open'))).toBe(true);
  expect(
    runtimeTypes.every(
      (type) =>
        type.classList.contains('diagnosis-resource-group') &&
        type.classList.contains('diagnosis-context-cascade-project') &&
        type.querySelector('.diagnosis-evidence-chevron') &&
        type.querySelector(':scope > summary > small')
    )
  ).toBe(true);

  // 已选资源计入组头
  const databaseGroup = groups.find(
    (group) =>
      group.querySelector('.diagnosis-resource-group-name strong')
        ?.textContent === '数据库'
  );
  expect(
    databaseGroup!.querySelector(':scope > summary')?.textContent
  ).toContain('已选 1 / 2');
  expect(
    databaseGroup!
      .querySelector<HTMLInputElement>(':scope > summary input')
      ?.getAttribute('aria-checked')
  ).toBe('mixed');

  // 默认展开的组仍然可以单独折叠
  databaseGroup!
    .querySelector('summary')!
    .dispatchEvent(
      new MouseEvent('click', { bubbles: true, cancelable: true })
    );
  flushSync();
  expect(databaseGroup!.hasAttribute('open')).toBe(false);

  // Collapsing one domain leaves the other domain expanded.
  const runtimeGroup = groups.find(
    (group) =>
      group.querySelector('.diagnosis-resource-group-name strong')
        ?.textContent === '运行时'
  );
  expect(runtimeGroup!.hasAttribute('open')).toBe(true);
  expect(document.body.textContent).toContain('集群一');
});

it('marks partially selected application and resource groups as mixed', () => {
  mountPanel({
    targets: [
      resource('r1', 'PostgreSQL', '主库'),
      resource('r2', 'PostgreSQL', '从库')
    ],
    applications: [
      application('a1', '应用一', 'p1'),
      application('a2', '应用二', 'p1')
    ],
    targetIds: ['r1'],
    applicationIds: ['a1'],
    projects: [project('p1', '项目一', 't1')],
    teams: [{ id: 't1', name: '团队一' }]
  });

  const mixedCheckboxes = [
    ...document.querySelectorAll<HTMLInputElement>(
      'input[type="checkbox"][aria-checked="mixed"]'
    )
  ];
  expect(mixedCheckboxes).toHaveLength(4);
});

it('shows empty hints when there are no applications or resources', () => {
  mountPanel({
    targets: [],
    applications: [],
    targetIds: [],
    applicationIds: []
  });

  expect(document.body.textContent).toContain('当前范围没有可用于诊断的应用。');
  expect(document.body.textContent).toContain(
    '当前作用域没有可用于诊断的活动资源。'
  );
  expect(document.querySelector('.diagnosis-resource-group')).toBeNull();
});

it('uses scheme 04 team and project groups and shows all visible objects in both layouts', () => {
  const applications = [
    application('a1', '应用一', 'p1'),
    application('a2', '应用二', 'p2')
  ];
  const targets = [
    resource('r1', 'Host', '主机一'),
    resource('r2', 'PostgreSQL', '主库')
  ];
  mountPanel({
    targets,
    applications,
    targetIds: [],
    applicationIds: [],
    projects: [project('p1', '项目一', 't1'), project('p2', '项目二', 't2')],
    teams: [
      { id: 't1', name: '团队一' },
      { id: 't2', name: '团队二' }
    ]
  });

  expect(document.body.textContent).toContain('应用一');
  expect(document.body.textContent).toContain('应用二');
  expect(document.body.textContent).toContain('主机一');
  expect(document.body.textContent).toContain('主库');
  const teams = [
    ...document.querySelectorAll<HTMLElement>('[data-context-team]')
  ];
  expect(
    teams[0].querySelector('.diagnosis-context-layer-select input')
  ).not.toBeNull();
  expect(teams.every((team) => team.hasAttribute('open'))).toBe(true);
  const projects = [
    ...document.querySelectorAll<HTMLElement>('[data-context-project]')
  ];
  expect(
    projects[0].querySelector('.diagnosis-context-layer-select input')
  ).not.toBeNull();
  expect(projects.every((project) => project.hasAttribute('open'))).toBe(true);

  document
    .querySelector<HTMLButtonElement>(
      '.diagnosis-context-layout-tabs button:nth-child(3)'
    )!
    .click();
  flushSync();

  const rows = [
    ...document.querySelectorAll<HTMLTableRowElement>(
      '.diagnosis-context-table tbody tr'
    )
  ];
  expect(rows).toHaveLength(4);
  expect(
    document.querySelectorAll('.diagnosis-context-table-object-icon')
  ).toHaveLength(4);
  expect(
    document.querySelector('.diagnosis-context-table-entity-icon')
  ).not.toBeNull();
  expect(
    document.querySelectorAll(
      '.diagnosis-context-table-owner .scope-level-badge'
    )
  ).toHaveLength(4);
  expect(
    rows
      .map(
        (row) =>
          row.querySelector<HTMLElement>('.diagnosis-context-table-object-name')
            ?.textContent
      )
      .sort()
  ).toEqual(['主库', '主机一', '应用一', '应用二'].sort());
  expect(
    document.querySelector('.diagnosis-context-table-search')
  ).not.toBeNull();
});

it('keeps navigation row names non-selectable and uses checkboxes for selection', () => {
  const toggleApplication = vi.fn();
  const toggleResource = vi.fn();
  mountPanel({
    targets: [resource('r1', 'Host', '主机一')],
    applications: [application('a1', '应用一', 'p1')],
    targetIds: [],
    applicationIds: [],
    projects: [project('p1', '项目一', 't1')],
    teams: [{ id: 't1', name: '团队一' }],
    toggleApplication,
    toggleResource
  });

  const team = document.querySelector<HTMLElement>('[data-context-team]')!;
  team.querySelector<HTMLElement>('summary strong')!.click();
  flushSync();
  expect(team.hasAttribute('open')).toBe(false);
  expect(toggleApplication).not.toHaveBeenCalled();
  team.querySelector<HTMLElement>('summary strong')!.click();
  flushSync();
  const projectDetails = team.querySelector<HTMLElement>(
    '[data-context-project]'
  )!;
  projectDetails.querySelector<HTMLElement>('summary strong')!.click();
  flushSync();
  expect(projectDetails.hasAttribute('open')).toBe(false);
  expect(toggleApplication).not.toHaveBeenCalled();
  projectDetails.querySelector<HTMLElement>('summary strong')!.click();
  flushSync();

  const applicationRow = document.querySelector<HTMLElement>(
    '[aria-label="团队一 项目一 可选应用"] > div'
  )!;
  applicationRow.querySelector('strong')!.click();
  expect(toggleApplication).not.toHaveBeenCalled();
  applicationRow
    .querySelector<HTMLInputElement>('input')!
    .dispatchEvent(new Event('change', { bubbles: true }));
  expect(toggleApplication).toHaveBeenCalledWith(
    expect.objectContaining({ id: 'a1' })
  );

  const resourceGroup = document.querySelector<HTMLElement>(
    '[data-context-domain]'
  )!;
  resourceGroup
    .querySelector('summary')!
    .dispatchEvent(
      new MouseEvent('click', { bubbles: true, cancelable: true })
    );
  flushSync();
  const resourceType = resourceGroup.querySelector<HTMLElement>(
    '[data-context-type]'
  )!;
  resourceType
    .querySelector('summary')!
    .dispatchEvent(
      new MouseEvent('click', { bubbles: true, cancelable: true })
    );
  flushSync();
  const resourceRow = resourceType.querySelector<HTMLElement>(
    '.diagnosis-resource-list-f > div'
  )!;
  resourceRow.querySelector('strong')!.click();
  expect(toggleResource).not.toHaveBeenCalled();
  resourceRow
    .querySelector<HTMLInputElement>('input')!
    .dispatchEvent(new Event('change', { bubbles: true }));
  expect(toggleResource).toHaveBeenCalledWith('r1');
});

it('filters and sorts compact rows and can prioritize selected objects', () => {
  const toggleApplication = vi.fn();
  mountPanel({
    targets: [resource('r1', 'Host', '主机一')],
    applications: [application('a1', '应用乙'), application('a2', '应用甲')],
    targetIds: [],
    applicationIds: ['a1'],
    toggleApplication
  });
  document
    .querySelector<HTMLButtonElement>(
      '.diagnosis-context-layout-tabs button:nth-child(3)'
    )!
    .click();
  flushSync();

  const objectHeader = document.querySelector<HTMLButtonElement>(
    '.diagnosis-context-table th:nth-child(2) button'
  )!;
  objectHeader.click();
  flushSync();
  const rows = () => [
    ...document.querySelectorAll<HTMLTableRowElement>(
      '.diagnosis-context-table tbody tr'
    )
  ];
  expect(
    rows()[0].querySelector<HTMLElement>('.diagnosis-context-table-object-name')
      ?.textContent
  ).toBe('主机一');

  const typeHeader = document.querySelector<HTMLButtonElement>(
    '.diagnosis-context-table th:nth-child(3) button'
  )!;
  typeHeader.click();
  flushSync();
  expect(
    document
      .querySelector('.diagnosis-context-table th:nth-child(3)')
      ?.getAttribute('aria-sort')
  ).toBe('ascending');
  expect(typeHeader.textContent?.trim()).toBe('类型');
  expect(typeHeader.querySelector('svg')).not.toBeNull();
  const ownershipHeader = document.querySelector<HTMLButtonElement>(
    '.diagnosis-context-table th:nth-child(4) button'
  )!;
  ownershipHeader.click();
  flushSync();
  expect(
    document
      .querySelector('.diagnosis-context-table th:nth-child(4)')
      ?.getAttribute('aria-sort')
  ).toBe('ascending');

  document
    .querySelector<HTMLButtonElement>(
      '.diagnosis-context-table-selection-column button'
    )!
    .click();
  flushSync();
  expect(
    rows()[0].querySelector<HTMLElement>('.diagnosis-context-table-object-name')
      ?.textContent
  ).toBe('应用乙');

  const search = document.querySelector<HTMLInputElement>(
    '[aria-label="搜索诊断上下文对象"]'
  )!;
  search.value = '应用甲';
  search.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
  expect(rows()).toHaveLength(1);
  expect(
    rows()[0].querySelector<HTMLElement>('.diagnosis-context-table-object-name')
      ?.textContent
  ).toBe('应用甲');

  rows()[0].querySelector('input')!.click();
  flushSync();
  expect(toggleApplication).toHaveBeenCalledWith(
    expect.objectContaining({ id: 'a2' })
  );
});

it('shows actual resource read results without requiring every target to be read', () => {
  mountPanel({
    targets: [
      resource('r1', 'Host', '主机一'),
      resource('r2', 'PostgreSQL', '数据库一')
    ],
    applications: [],
    targetIds: ['r1', 'r2'],
    applicationIds: [],
    snapshot: {
      session: {
        id: 'session-1',
        scope_id: 'scope',
        status: 'succeeded',
        title: '诊断',
        error_code: '',
        error_message: '',
        started_at: '',
        created_at: '',
        updated_at: ''
      },
      targets: [],
      messages: [],
      evidence: [],
      runs: [
        {
          id: 'run-1',
          session_id: 'session-1',
          sequence: 1,
          status: 'succeeded',
          started_at: '',
          target_states: [
            {
              resource_id: 'r1',
              status: 'context_loaded',
              tool_calls: 1,
              evidence_ids: ['evidence-1']
            },
            { resource_id: 'r2', status: 'not_checked', tool_calls: 0 }
          ]
        }
      ],
      causal_chains: []
    }
  });

  expect(document.body.textContent).not.toContain('对象覆盖状态');
  const tabs = document.querySelectorAll<HTMLButtonElement>(
    '.diagnosis-context-tabs [role="tab"]'
  );
  tabs[1].click();
  flushSync();

  const coverage = document.querySelector('[aria-label="对象覆盖状态"]');
  expect(coverage?.nextElementSibling?.getAttribute('aria-label')).toBe(
    '精选因果证据链'
  );
  expect(coverage?.textContent).toContain('1 / 2 个本轮对象已加载或读取');
  expect(coverage?.textContent).toContain('已加载上下文');
  expect(coverage?.textContent).toContain('尚未读取');
});
